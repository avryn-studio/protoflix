package remote

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/remote/androidtv"
)

type fakeSystem struct{ keys map[id.ID]SystemKey }

func (f *fakeSystem) SystemKeys(context.Context) (out []SystemKey, _ error) {
	for _, k := range f.keys {
		out = append(out, k)
	}
	return out, nil
}
func (f *fakeSystem) SaveSystemKey(_ context.Context, k SystemKey, _ time.Time) error {
	f.keys[k.Device] = k
	return nil
}
func (f *fakeSystem) DropSystemKey(_ context.Context, d id.ID) error { delete(f.keys, d); return nil }

type fakeLink struct {
	did    []string
	done   chan struct{}
	opened func()
}

func (l *fakeLink) Key(k string) error            { l.did = append(l.did, k); return nil }
func (l *fakeLink) Type(s string, sub bool) error { l.did = append(l.did, "«"+s+"»"); return nil }
func (l *fakeLink) Done() <-chan struct{}         { return l.done }
func (l *fakeLink) Close()                        {}

func (l *fakeLink) OpenApp(link string) error {
	l.did = append(l.did, link)
	if l.opened != nil {
		go l.opened()
	}
	return nil
}

type fakePairing struct{}

func (fakePairing) Finish(code string) (androidtv.Credential, error) {
	if code != "A1B2C3" {
		return androidtv.Credential{}, androidtv.ErrCode
	}
	return androidtv.Credential{Cert: []byte("c")}, nil
}
func (fakePairing) Close() {}

func TestDrivingTheWholeTV(t *testing.T) {
	ctx := context.Background()
	fs := newFake()
	s := New(fs, nil, nil)
	store := &fakeSystem{keys: map[id.ID]SystemKey{}}
	if err := s.DriveSystem(ctx, store); err != nil {
		t.Fatal(err)
	}
	link := &fakeLink{done: make(chan struct{})}
	var openErr error
	var dialled string
	s.system.open = func(_ context.Context, host string, _ androidtv.Credential, _ func(androidtv.Field)) (systemLink, error) {
		dialled = host
		return link, openErr
	}
	s.system.pair = func(context.Context, string, string) (systemPairing, error) { return fakePairing{}, nil }

	alice, bob, carol := id.New(), id.New(), id.New()
	tv, phone, bobs := id.New(), id.New(), id.New()
	onTV, me := principal(alice, tv, "Alice"), principal(alice, phone, "Alice")
	fs.grants[[2]id.ID{tv, bob}] = alice
	guest, stranger := principal(bob, bobs, "Bob"), principal(carol, id.New(), "Carol")
	announce := func(state string) {
		t.Helper()
		if err := s.Announce(ctx, onTV, Announce{State: []byte(state)}); err != nil {
			t.Fatal(err)
		}
	}
	key := Command{Type: "key", Key: "home", System: true}
	system := func() string { return s.Targets(guest)[0].System }

	announce(`{"address":"8.8.8.8"}`) // not at home: never called
	if system() != "" || !errors.Is(s.PairSystem(ctx, me, tv), ErrNoService) {
		t.Fatal("a public address is offered")
	}
	announce(`{"address":"192.168.1.9"}`)
	if system() != SystemAvailable {
		t.Fatal("not offered")
	}
	if _, err := s.Send(ctx, me, tv, key); !errors.Is(err, ErrNotPaired) {
		t.Fatalf("before the pairing: %v", err)
	}
	if err := s.PairSystem(ctx, stranger, tv); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("a stranger pairs: %v", err)
	}
	if err := s.PairSystem(ctx, guest, tv); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishSystem(ctx, me, tv, "A1B2C3"); !errors.Is(err, ErrNoPairing) {
		t.Fatalf("another account's pairing: %v", err)
	}
	if err := s.FinishSystem(ctx, guest, tv, "000000"); !errors.Is(err, ErrPairingCode) {
		t.Fatalf("wrong code: %v", err)
	}
	if err := s.FinishSystem(ctx, guest, tv, "A1B2C3"); !errors.Is(err, ErrNoPairing) {
		t.Fatalf("a second guess at the same code: %v", err)
	}
	if err := s.PairSystem(ctx, guest, tv); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishSystem(ctx, guest, tv, "A1B2C3"); err != nil || system() != SystemReady {
		t.Fatalf("pairing: %v, %q", err, system())
	}

	text := "netflix"
	for _, c := range []Command{key, {Type: "text", Text: &text, System: true}, {Type: "listen", System: true}} {
		if _, err := s.Send(ctx, guest, tv, c); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"home", "«netflix»"}; !reflect.DeepEqual(link.did, want) || dialled != "192.168.1.9" {
		t.Fatalf("%v at %s", link.did, dialled)
	}
	if _, err := s.Send(ctx, stranger, tv, key); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("a stranger drives: %v", err)
	}
	announce(`{"address":"192.168.1.20"}`)
	if store.keys[tv].Address != "192.168.1.20" {
		t.Fatal("the TV's new address is not followed")
	}

	// Off: still turned on from the phone.
	s.Leave(onTV)
	fs.known = []KnownTV{{Device: tv, Name: "TV", SameAccount: true}}
	known, err := s.Known(ctx, me)
	if err != nil || len(known) != 1 || known[0].System != SystemReady {
		t.Fatalf("off: %+v, %v", known, err)
	}
	if _, err := s.Send(ctx, me, tv, Command{Type: "key", Key: "power", System: true}); err != nil {
		t.Fatal(err)
	}

	// ProtoFlix closed there, and even the TV not heard of: opened, then the film goes to it.
	link.did = nil
	link.opened = func() {
		_ = s.Announce(ctx, onTV, Announce{State: []byte(`{"front":true}`)}) // not listening yet
		time.Sleep(150 * time.Millisecond)
		_ = s.Announce(ctx, onTV, Announce{State: []byte(`{"front":true,"hears":true}`)})
	}
	play := Command{Type: "play", ItemID: id.Encode(id.Item, id.New())}
	if r, err := s.Send(ctx, me, tv, play); err != nil || r.Status != "sent" {
		t.Fatalf("to a closed ProtoFlix: %+v, %v", r, err)
	}
	if _, err := s.Send(ctx, me, tv, play); err != nil || !reflect.DeepEqual(link.did, []string{"protoflix://open"}) {
		t.Fatalf("opened %v, %v", link.did, err)
	}

	// The TV forgot this server: so does it, and the pairing is offered again.
	announce(`{"address":"192.168.1.20"}`)
	close(link.done)
	openErr = androidtv.ErrUnpaired
	if _, err := s.Send(ctx, me, tv, key); !errors.Is(err, ErrNotPaired) || system() != SystemAvailable || len(store.keys) != 0 {
		t.Fatalf("forgotten by the TV: %v, %q", err, system())
	}
	if err := s.ForgetSystem(ctx, guest, tv); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("a guest forgets: %v", err)
	}
}

// A TV reinstalled is a new device: the old one, same name and same account, is not listed as a second TV turned off.
func TestKnownHidesTheOldSelfOfATV(t *testing.T) {
	ctx := context.Background()
	acc := id.New()
	me, onTV := principal(acc, id.New(), "Marie"), principal(acc, id.New(), "Marie")
	now := time.Now()
	old := KnownTV{Device: id.New(), Name: "Salon", AccountName: "Marie", SameAccount: true, SeenAt: now.Add(-48 * time.Hour)}
	recent := KnownTV{Device: onTV.DeviceID, Name: "Salon", AccountName: "Marie", SameAccount: true, SeenAt: now.Add(-time.Hour)}
	other := KnownTV{Device: id.New(), Name: "Chambre", AccountName: "Marie", SameAccount: true, SeenAt: now.Add(-72 * time.Hour)}
	st := &fakeStore{names: map[id.ID]string{onTV.DeviceID: "Salon"}, known: []KnownTV{old, recent, other}}
	s := New(st, nil, nil)
	check := func(when string) {
		t.Helper()
		got, err := s.Known(ctx, me)
		if err != nil {
			t.Fatal(err)
		}
		names := map[string]string{}
		for _, k := range got {
			names[k.Name] = k.DeviceID
		}
		if len(got) != 2 || names["Salon"] != id.Encode(id.Device, onTV.DeviceID) || names["Chambre"] == "" {
			t.Fatalf("%s: %+v", when, got)
		}
	}
	check("turned off")
	if err := s.Announce(ctx, onTV, Announce{}); err != nil {
		t.Fatal(err)
	}
	check("on")
}
