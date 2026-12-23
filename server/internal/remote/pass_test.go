package remote

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

type fakeAccounts map[id.ID]identity.Principal

func (f fakeAccounts) Principal(_ context.Context, a id.ID) (identity.Principal, bool, error) {
	p, ok := f[a]
	return p, ok, nil
}

// fakeWorks: a title, the age it is for, and the one account that has its library (nil: everyone).
type fakeWorks map[id.ID]struct {
	age  int64
	only *id.ID
}

func (f fakeWorks) WorkOf(_ context.Context, p identity.Principal, item id.ID) (id.ID, error) {
	w, ok := f[item]
	if !ok || catalog.AgeLimitValue(string(p.Policy.AgeLimit)) < w.age || (w.only != nil && *w.only != p.AccountID) {
		return id.ID{}, catalog.ErrNotFound
	}
	return item, nil
}

func (f fakeWorks) UpNext(context.Context, identity.Principal, id.ID) (*id.ID, error) {
	return nil, nil
}

func TestLendingATitle(t *testing.T) {
	ctx := context.Background()
	st := newFake()
	s := New(st, events.NewBus(64), nil)
	now := time.Now()
	s.now = func() time.Time { return now }
	child, parent, tvDev, phone := id.New(), id.New(), id.New(), id.New()
	who := func(a, d id.ID, age identity.AgeLimit) identity.Principal {
		return identity.Principal{AccountID: a, DeviceID: d, Network: identity.NetworkLocal, Policy: identity.Policy{AgeLimit: age}}
	}
	tv, sender := who(child, tvDev, identity.Age10), who(parent, phone, identity.AgeNone)
	accounts := fakeAccounts{child: tv, parent: sender}
	open, hers, adult := id.New(), id.New(), id.New()
	s.LendTitles([]byte("secret"), accounts, fakeWorks{open: {}, hers: {age: 10, only: &parent}, adult: {age: 16}})
	st.grants[[2]id.ID{tvDev, parent}] = child

	say := func(state string) {
		t.Helper()
		if err := s.Announce(ctx, tv, Announce{State: []byte(state)}); err != nil {
			t.Fatal(err)
		}
	}
	bus, _, _ := s.bus.Subscribe(0)
	pass := func(item id.ID, as string) (string, error) {
		t.Helper()
		drain(bus)
		_, err := s.Send(ctx, sender, tvDev, Command{Type: "play", ItemID: id.Encode(id.Item, item), As: as})
		if err != nil {
			return "", err
		}
		for _, e := range drain(bus) {
			if d, ok := e.Data.(Delivered); ok {
				return d.Pass, nil
			}
		}
		t.Fatal("not delivered")
		return "", nil
	}

	// A TV of before: never with a pass, and her own profile is refused rather than ignored.
	say(`{"screen":"home"}`)
	if p, err := pass(hers, ""); p != "" || err != nil {
		t.Fatalf("older TV: %q %v", p, err)
	}
	if _, err := pass(open, AsMe); !errors.Is(err, ErrTVTooOld) {
		t.Fatalf("older TV, own profile: %v", err)
	}

	say(`{"screen":"home","passes":true}`)
	if p, err := pass(open, ""); p != "" || err != nil {
		t.Fatalf("a title the TV sees: %q %v", p, err)
	}
	if p, err := pass(hers, ""); p == "" || err != nil {
		t.Fatalf("a title only the sender sees: %q %v", p, err)
	}
	for _, as := range []string{"", AsMe} {
		if _, err := pass(adult, as); !errors.Is(err, ErrNotForTV) {
			t.Fatalf("above the TV's age limit (as %q): %v", as, err)
		}
	}

	p, err := pass(open, AsMe)
	if err != nil {
		t.Fatal(err)
	}
	l, err := s.OpenPass(ctx, tv, p)
	if err != nil || l.As.AccountID != parent || l.As.DeviceID != tvDev || l.Work != open || l.As.Policy.AgeLimit != identity.Age10 {
		t.Fatalf("opened: %+v %v", l, err)
	}
	if ok, _ := s.Covers(ctx, l, hers); ok {
		t.Fatal("it opens another title")
	}
	closed := func(what string, tv identity.Principal, p string) {
		t.Helper()
		if _, err := s.OpenPass(ctx, tv, p); !errors.Is(err, ErrPassOver) {
			t.Errorf("%s: %v", what, err)
		}
	}
	closed("another TV", who(child, id.New(), identity.Age10), p)
	closed("another account on the TV", who(id.New(), tvDev, identity.AgeNone), p)
	closed("changed", tv, p[:len(p)-2]+"AA")
	closed("empty", tv, "")
	now = now.Add(PassTTL + time.Minute)
	closed("expired", tv, p)
	now = now.Add(-PassTTL)
	delete(accounts, parent)
	closed("account disabled", tv, p)
	accounts[parent] = sender
	delete(st.grants, [2]id.ID{tvDev, parent})
	closed("no longer accepted", tv, p)
}

func TestWelcomeLiftsARefusal(t *testing.T) {
	ctx := context.Background()
	s := New(newFake(), events.NewBus(8), nil)
	tv, guest := principal(id.New(), id.New(), "A"), principal(id.New(), id.New(), "B")
	_ = s.Announce(ctx, tv, Announce{})
	r, err := s.Send(ctx, guest, tv.DeviceID, Command{Type: "pause"})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Answer(ctx, tv, r.RequestID, false)
	if _, err := s.Send(ctx, guest, tv.DeviceID, Command{Type: "pause"}); !errors.Is(err, ErrRefused) {
		t.Fatalf("after a refusal: %v", err)
	}
	s.Welcome(tv)
	if _, err := s.Send(ctx, guest, tv.DeviceID, Command{Type: "pause"}); err != nil {
		t.Fatalf("after the TV's welcome: %v", err)
	}
}

func TestTypingOnTheTV(t *testing.T) {
	text := func(s string) Command { return Command{Type: "text", Text: &s} }
	for s, ok := range map[string]bool{"": true, "La Maison Vide été": true, "a\nb": false, strings.Repeat("é", maxText): true, strings.Repeat("e", maxText+1): false} {
		if err := text(s).Validate(); (err == nil) != ok {
			t.Errorf("%d characters: %v", len(s), err)
		}
	}
	if (Command{Type: "text"}).Validate() == nil {
		t.Error("no text at all")
	}
	if a := abilities([]byte(`{"keyboard":true}`)); !a.Keyboard || a.Passes {
		t.Errorf("%+v", a)
	}
}
