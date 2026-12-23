package remote

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// fakeStore keeps (TV, account) → the TV account that accepted, like the table.
type fakeStore struct {
	grants map[[2]id.ID]id.ID
	names  map[id.ID]string
	known  []KnownTV
}

func newFake() *fakeStore { return &fakeStore{grants: map[[2]id.ID]id.ID{}, names: map[id.ID]string{}} }

func (f *fakeStore) Granted(_ context.Context, d, by id.ID) ([]id.ID, error) {
	var out []id.ID
	for k, b := range f.grants {
		if k[0] == d && b == by {
			out = append(out, k[1])
		}
	}
	return out, nil
}
func (f *fakeStore) Grant(_ context.Context, d, a, by id.ID, _ time.Time) error {
	f.grants[[2]id.ID{d, a}] = by
	return nil
}
func (f *fakeStore) Revoke(_ context.Context, d, a, by id.ID) (bool, error) {
	k := [2]id.ID{d, a}
	b, ok := f.grants[k]
	if !ok || b != by {
		return false, nil
	}
	delete(f.grants, k)
	return true, nil
}
func (f *fakeStore) Grants(_ context.Context, d, by id.ID) ([]Grant, error) {
	var out []Grant
	for k, b := range f.grants {
		if k[0] == d && b == by {
			out = append(out, Grant{Account: k[1]})
		}
	}
	return out, nil
}
func (f *fakeStore) KnownTVs(context.Context, id.ID, time.Time) ([]KnownTV, error) {
	return f.known, nil
}
func (f *fakeStore) DeviceName(_ context.Context, d id.ID) (string, error) { return f.names[d], nil }

func principal(acc, dev id.ID, name string) identity.Principal {
	return identity.Principal{AccountID: acc, DeviceID: dev, DisplayName: name}
}

// drain returns the events published so far on sub.
func drain(sub *events.Subscription) []events.Event {
	var out []events.Event
	for {
		select {
		case ev := <-sub.C():
			out = append(out, ev)
		default:
			return out
		}
	}
}

func TestSameAccountDrivesWithoutAsking(t *testing.T) {
	ctx := context.Background()
	bus := events.NewBus(64)
	st := newFake()
	s := New(st, bus, nil)
	alice, tvDev, phone := id.New(), id.New(), id.New()
	st.names[tvDev], st.names[phone] = "Salon", "Pixel 9 Pro"

	if _, err := s.Send(ctx, principal(alice, phone, "Alice"), tvDev, Command{Type: "pause"}); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("absent TV: %v", err)
	}
	if err := s.Announce(ctx, principal(alice, tvDev, "Alice"), Announce{State: json.RawMessage(`{"screen":"home"}`)}); err != nil {
		t.Fatal(err)
	}
	ts := s.Targets(principal(alice, phone, "Alice"))
	if len(ts) != 1 || !ts[0].Allowed || !ts[0].SameAccount || ts[0].Name != "Salon" || string(ts[0].State) != `{"screen":"home"}` {
		t.Fatalf("targets = %+v", ts)
	}
	if got := s.Targets(principal(alice, tvDev, "Alice")); len(got) != 0 {
		t.Fatalf("a TV lists itself: %+v", got)
	}

	sub, _, _ := bus.Subscribe(0)
	defer sub.Close()
	pos := int64(60000)
	res, err := s.Send(ctx, principal(alice, phone, "Alice"), tvDev, Command{Type: "play", ItemID: id.Encode(id.Item, id.New()), PositionMs: &pos})
	if err != nil || res.Status != "sent" {
		t.Fatalf("send: %+v %v", res, err)
	}
	evs := drain(sub)
	if len(evs) != 1 || evs[0].Type != "command" || evs[0].Audience.Device == nil || *evs[0].Audience.Device != tvDev {
		t.Fatalf("events = %+v", evs)
	}
	d := evs[0].Data.(Delivered)
	if d.From.DeviceName != "Pixel 9 Pro" || d.From.AccountName != "Alice" || *d.PositionMs != pos {
		t.Fatalf("delivered = %+v", d)
	}
	if _, err := s.Send(ctx, principal(alice, tvDev, "Alice"), tvDev, Command{Type: "pause"}); !errors.Is(err, ErrSelf) {
		t.Fatalf("self: %v", err)
	}
}

func TestOtherAccountNeedsTheTVsAccept(t *testing.T) {
	ctx := context.Background()
	bus := events.NewBus(64)
	st := newFake()
	s := New(st, bus, nil)
	alice, bob, tvDev, phone := id.New(), id.New(), id.New(), id.New()
	if err := s.Announce(ctx, principal(alice, tvDev, "Alice"), Announce{State: json.RawMessage(`{"screen":"player"}`)}); err != nil {
		t.Fatal(err)
	}
	ts := s.Targets(principal(bob, phone, "Bob"))
	if len(ts) != 1 || ts[0].Allowed || ts[0].State != nil {
		t.Fatalf("bob sees %+v", ts)
	}

	sub, _, _ := bus.Subscribe(0)
	defer sub.Close()
	res, err := s.Send(ctx, principal(bob, phone, "Bob"), tvDev, Command{Type: "pause"})
	if err != nil || res.Status != "pending" || res.RequestID == "" {
		t.Fatalf("send: %+v %v", res, err)
	}
	// A second command replaces the one held: one request per account and TV.
	res2, _ := s.Send(ctx, principal(bob, phone, "Bob"), tvDev, Command{Type: "stop"})
	if res2.RequestID != res.RequestID {
		t.Fatalf("second request %q != %q", res2.RequestID, res.RequestID)
	}
	evs := drain(sub)
	if len(evs) != 1 || evs[0].Type != "request" || *evs[0].Audience.Device != tvDev {
		t.Fatalf("events = %+v", evs)
	}
	// Only the TV answers.
	if err := s.Answer(ctx, principal(bob, phone, "Bob"), res.RequestID, true); !errors.Is(err, ErrNoRequest) {
		t.Fatalf("phone answered: %v", err)
	}
	if err := s.Answer(ctx, principal(alice, tvDev, "Alice"), res.RequestID, true); err != nil {
		t.Fatal(err)
	}
	if st.grants[[2]id.ID{tvDev, bob}] != alice {
		t.Fatal("grant not kept")
	}
	var cmd *Delivered
	var answered bool
	for _, ev := range drain(sub) {
		switch ev.Type {
		case "command":
			d := ev.Data.(Delivered)
			cmd = &d
		case "answer":
			answered = ev.Data.(Answer).Accepted && *ev.Audience.Account == bob
		}
	}
	if cmd == nil || cmd.Type != "stop" || !answered {
		t.Fatalf("after accept: cmd=%+v answered=%v", cmd, answered)
	}
	if res, _ := s.Send(ctx, principal(bob, phone, "Bob"), tvDev, Command{Type: "pause"}); res.Status != "sent" {
		t.Fatalf("after grant: %+v", res)
	}

	// Revoked: asking again.
	if err := s.Revoke(ctx, principal(alice, tvDev, "Alice"), bob); err != nil {
		t.Fatal(err)
	}
	if res, _ := s.Send(ctx, principal(bob, phone, "Bob"), tvDev, Command{Type: "pause"}); res.Status != "pending" {
		t.Fatalf("after revoke: %+v", res)
	}
}

func TestRefusedAndExpired(t *testing.T) {
	ctx := context.Background()
	st := newFake()
	s := New(st, events.NewBus(64), nil)
	now := time.Now()
	s.now = func() time.Time { return now }
	alice, bob, tvDev, phone := id.New(), id.New(), id.New(), id.New()
	_ = s.Announce(ctx, principal(alice, tvDev, "Alice"), Announce{})
	res, _ := s.Send(ctx, principal(bob, phone, "Bob"), tvDev, Command{Type: "pause"})
	if err := s.Answer(ctx, principal(alice, tvDev, "Alice"), res.RequestID, false); err != nil {
		t.Fatal(err)
	}
	if len(st.grants) != 0 {
		t.Fatal("refused but kept")
	}
	// Refused: the same account cannot ask this TV again for a while (audit V1, 6.5).
	if _, err := s.Send(ctx, principal(bob, phone, "Bob"), tvDev, Command{Type: "pause"}); !errors.Is(err, ErrRefused) {
		t.Fatalf("asked again right after a refusal: %v", err)
	}
	now = now.Add(RefusedFor + time.Second)
	_ = s.Announce(ctx, principal(alice, tvDev, "Alice"), Announce{})
	res, _ = s.Send(ctx, principal(bob, phone, "Bob"), tvDev, Command{Type: "pause"})
	if res.Status != "pending" {
		t.Fatalf("after the pause: %+v", res)
	}
	now = now.Add(RequestTTL + time.Second)
	_ = s.Announce(ctx, principal(alice, tvDev, "Alice"), Announce{})
	if err := s.Answer(ctx, principal(alice, tvDev, "Alice"), res.RequestID, true); !errors.Is(err, ErrNoRequest) {
		t.Fatalf("expired: %v", err)
	}
	// A TV silent for too long is gone.
	now = now.Add(PresenceTTL + time.Second)
	if got := s.Targets(principal(alice, phone, "Alice")); len(got) != 0 {
		t.Fatalf("stale TV listed: %+v", got)
	}
}

func TestValidateAndRate(t *testing.T) {
	neg := int64(-1)
	lvl := 101
	bad := []Command{
		{Type: "launch_missiles"},
		{Type: "play"},
		{Type: "play", ItemID: "itm_x"},
		{Type: "play", ItemID: id.Encode(id.Item, id.New()), PositionMs: &neg},
		{Type: "seek"},
		{Type: "audio", Track: "a b"},
		{Type: "volume", Level: &lvl},
		{Type: "volume", Step: "loud"},
		{Type: "key", Key: "power"},
		{Type: "play_music"},
	}
	for _, c := range bad {
		if c.Validate() == nil {
			t.Errorf("%+v accepted", c)
		}
	}
	d := int64(10000)
	for _, c := range []Command{{Type: "seek", DeltaMs: &d}, {Type: "subtitles", Track: "off"}, {Type: "key", Key: "ok"}, {Type: "volume", Step: "up"}} {
		if err := c.Validate(); err != nil {
			t.Errorf("%+v refused: %v", c, err)
		}
	}

	ctx := context.Background()
	s := New(newFake(), nil, nil)
	now := time.Unix(1000, 0)
	s.now = func() time.Time { return now }
	a, tvDev, phone := id.New(), id.New(), id.New()
	_ = s.Announce(ctx, principal(a, tvDev, "A"), Announce{})
	var limited bool
	for i := 0; i < commandsPerSecond+1; i++ {
		if _, err := s.Send(ctx, principal(a, phone, "A"), tvDev, Command{Type: "key", Key: "down"}); errors.Is(err, ErrRateLimited) {
			limited = true
		}
	}
	if !limited {
		t.Fatal("no rate limit")
	}
	if err := s.Announce(ctx, principal(a, tvDev, "A"), Announce{State: json.RawMessage(`{`)}); err == nil {
		t.Fatal("invalid state accepted")
	}
}

// A TV shared by two accounts: what one accepted is not the other's (audit V1, 6.5).
func TestAGrantBelongsToTheTVAccount(t *testing.T) {
	ctx := context.Background()
	st := newFake()
	s := New(st, events.NewBus(64), nil)
	alice, bob, carol, tvDev, phone := id.New(), id.New(), id.New(), id.New(), id.New()
	_ = s.Announce(ctx, principal(alice, tvDev, "Alice"), Announce{})
	res, _ := s.Send(ctx, principal(bob, phone, "Bob"), tvDev, Command{Type: "pause"})
	if err := s.Answer(ctx, principal(alice, tvDev, "Alice"), res.RequestID, true); err != nil {
		t.Fatal(err)
	}
	if res, _ := s.Send(ctx, principal(bob, phone, "Bob"), tvDev, Command{Type: "pause"}); res.Status != "sent" {
		t.Fatalf("Alice's grant: %+v", res)
	}
	// Carol signs in on the same TV: Bob must ask her.
	_ = s.Announce(ctx, principal(carol, tvDev, "Carol"), Announce{})
	if res, _ := s.Send(ctx, principal(bob, phone, "Bob"), tvDev, Command{Type: "pause"}); res.Status != "pending" {
		t.Fatalf("Bob drives Carol's TV on Alice's word: %+v", res)
	}
	if gs, _ := s.Grants(ctx, principal(carol, tvDev, "Carol")); len(gs) != 0 {
		t.Fatalf("Carol sees Alice's grants: %+v", gs)
	}
	if err := s.Revoke(ctx, principal(carol, tvDev, "Carol"), bob); err == nil {
		t.Fatal("Carol withdrew Alice's grant")
	}
}
