package sqlstore_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/advice"
	advstore "protoflix/server/internal/advice/sqlstore"
	"protoflix/server/internal/catalog"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// adviceHouse is the accounts as the service reads them: their rights are those of the moment.
type adviceHouse map[id.ID]*identity.Principal

func (h adviceHouse) People(context.Context) ([]advice.Person, error) {
	var out []advice.Person
	for a, p := range h {
		out = append(out, advice.Person{ID: a, Name: p.DisplayName, Color: "#112233"})
	}
	return out, nil
}

func (h adviceHouse) Principal(_ context.Context, a id.ID) (identity.Principal, bool, error) {
	p, ok := h[a]
	if !ok {
		return identity.Principal{}, false, nil
	}
	return *p, true, nil
}

type adviceEnv struct {
	*env
	items map[string]id.ID
	adv   *advice.Service
	house adviceHouse
	now   time.Time
	bus   *events.Subscription
	told  []string // "receiver name < sender's name"
}

func newAdviceEnv(t *testing.T) *adviceEnv {
	e, items := personalEnv(t)
	a := &adviceEnv{env: e, items: items, house: adviceHouse{}, now: time.Now()}
	bus := events.NewBus(16)
	a.bus, _, _ = bus.Subscribe(0)
	a.adv = advice.New(advice.Options{Store: advstore.New(e.db), Accounts: a.house, Titles: e.svc, Bus: bus,
		Notify: func(_ context.Context, to, _ id.ID, from string) error {
			a.told = append(a.told, a.house[to].DisplayName+" < "+from)
			return nil
		}, Now: func() time.Time { return a.now }})
	return a
}

func (a *adviceEnv) person(name string, limit identity.AgeLimit) *identity.Principal {
	p := a.account(limit)
	p.DisplayName = name
	a.sql(`UPDATE accounts SET display_name = ? WHERE id = ?`, name, p.AccountID.Bytes())
	a.house[p.AccountID] = &p
	return &p
}

// send advises, waits for the receiver to be told, and moves the clock on.
func (a *adviceEnv) send(from, to *identity.Principal, item id.ID, note string) error {
	err := a.adv.Send(a.ctx, *from, to.AccountID, item, note)
	a.adv.Wait()
	a.now = a.now.Add(time.Second)
	return err
}

func (a *adviceEnv) mustSend(from, to *identity.Principal, item id.ID, note string) {
	a.t.Helper()
	if err := a.send(from, to, item, note); err != nil {
		a.t.Fatal(err)
	}
}

func (a *adviceEnv) received(p *identity.Principal) []advice.View {
	a.t.Helper()
	l, err := a.adv.Received(a.ctx, *p)
	if err != nil {
		a.t.Fatal(err)
	}
	return l
}

func (a *adviceEnv) heard() int {
	n := 0
	for {
		select {
		case <-a.bus.C():
			n++
		default:
			return n
		}
	}
}

func TestAdviceIsSentOnceAndSetAside(t *testing.T) {
	a := newAdviceEnv(t)
	alice, bob := a.person("Alice", identity.AgeNone), a.person("Bob", identity.AgeNone)
	a.mustSend(alice, bob, a.items["Heat"], "  À voir\n\x00ce \u202esoir  ")
	a.mustSend(alice, bob, a.items["Serie"], "")
	got := a.received(bob)
	if len(got) != 2 || got[0].Item.Title != "Serie" || got[1].Item.Title != "Heat" || got[1].Note != "À voir ce soir" || got[1].From.Name != "Alice" {
		t.Fatalf("received: %+v", got)
	}
	if n := len(a.received(alice)); n != 0 {
		t.Fatalf("the sender received %d", n)
	}

	// Again: one entry, the latest note, first again, and no second notification.
	a.mustSend(alice, bob, a.items["Heat"], "Vraiment")
	if got = a.received(bob); len(got) != 2 || got[0].Item.Title != "Heat" || got[0].Note != "Vraiment" {
		t.Fatalf("repeated: %+v", got)
	}
	if !slices.Equal(a.told, []string{"Bob < Alice", "Bob < Alice"}) {
		t.Fatalf("told: %v", a.told)
	}

	// Set aside by its receiver only, twice alike; sent again it stays aside, the sender told nothing.
	heat := decode(t, id.Advice, got[0].ID)
	if err := a.adv.Dismiss(a.ctx, *alice, heat); !errors.Is(err, advice.ErrNotFound) {
		t.Fatalf("the sender set it aside: %v", err)
	}
	for range 2 {
		if err := a.adv.Dismiss(a.ctx, *bob, heat); err != nil {
			t.Fatal(err)
		}
	}
	a.mustSend(alice, bob, a.items["Heat"], "Encore")
	if got = a.received(bob); len(got) != 1 || got[0].Item.Title != "Serie" {
		t.Fatalf("set aside, then sent again: %+v", got)
	}

	// Forgotten with age, it can be advised anew.
	a.now = a.now.Add(advice.Keep + time.Hour)
	if n := len(a.received(bob)); n != 0 {
		t.Fatalf("%d left past their age", n)
	}
	a.mustSend(alice, bob, a.items["Heat"], "")
	if n := len(a.received(bob)); n != 1 {
		t.Fatalf("%d after a new advice", n)
	}
}

// The receiver never gets what its rights hide, before or after, and the sender cannot tell.
func TestAdviceFollowsTheReceiversRights(t *testing.T) {
	a := newAdviceEnv(t)
	alice, child := a.person("Alice", identity.AgeNone), a.person("Léo", identity.Age10)
	if err := a.send(alice, child, a.items["Heat"], ""); err != nil { // not rated: hidden under a limit
		t.Fatalf("the sender learns the limit: %v", err)
	}
	if n := len(a.received(child)); n != 0 || len(a.told) != 0 || a.heard() != 0 {
		t.Fatalf("hidden by age: %d received, told %v", n, a.told)
	}
	child.Policy.AgeLimit = identity.AgeNone // the limit is lifted: it is there
	if n := len(a.received(child)); n != 1 {
		t.Fatalf("%d once the limit is lifted", n)
	}
	child.Policy.AllLibraries = false // no library
	if n := len(a.received(child)); n != 0 {
		t.Fatalf("%d without the library", n)
	}
	if err := a.send(alice, child, a.items["Alien"], ""); err != nil {
		t.Fatalf("the sender learns the libraries: %v", err)
	}
	child.Policy.LibraryIDs = []id.ID{a.srcs["Films"].LibraryID}
	if n := len(a.received(child)); n != 2 {
		t.Fatalf("%d with the library", n)
	}
}

func TestAdviceRefusals(t *testing.T) {
	a := newAdviceEnv(t)
	alice, bob := a.person("Alice", identity.AgeNone), a.person("Bob", identity.AgeNone)
	heat := a.items["Heat"]
	if err := a.send(alice, alice, heat, ""); !errors.Is(err, advice.ErrNoAccount) {
		t.Fatalf("to oneself: %v", err)
	}
	if err := a.send(alice, &identity.Principal{AccountID: id.New()}, heat, ""); !errors.Is(err, advice.ErrNoAccount) {
		t.Fatalf("to nobody: %v", err)
	}
	if err := a.send(alice, bob, id.New(), ""); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("no such title: %v", err)
	}
	if err := a.send(alice, bob, a.episodes(a.items["Serie"])[0], ""); !errors.Is(err, catalog.ErrNotAdvisable) {
		t.Fatalf("an episode: %v", err)
	}
	if err := a.send(alice, bob, heat, strings.Repeat("é", advice.NoteMax+1)); !errors.Is(err, advice.ErrNote) {
		t.Fatalf("a long note: %v", err)
	}
	a.mustSend(alice, bob, heat, strings.Repeat("é", advice.NoteMax))
	limited := *alice
	limited.Policy.AgeLimit = identity.Age10
	if err := a.send(&limited, bob, heat, ""); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("a title the sender does not see: %v", err)
	}

	// The sender's own space: nobody else sees it, so it is refused and nobody is offered.
	if l, err := a.adv.People(a.ctx, *alice, &heat); err != nil || len(l) != 1 || l[0].Name != "Bob" {
		t.Fatalf("people: %+v, %v", l, err)
	}
	a.svc.SetPrivate(func(context.Context, identity.Principal) (id.ID, bool) { return a.srcs["Films"].LibraryID, true })
	if err := a.send(alice, bob, heat, ""); !errors.Is(err, catalog.ErrNotAdvisable) {
		t.Fatalf("a private title: %v", err)
	}
	if l, err := a.adv.People(a.ctx, *alice, &heat); err != nil || l == nil || len(l) != 0 {
		t.Fatalf("people for a private title: %+v, %v", l, err)
	}
}

// A day's sends are bounded, repeats included; an account or a title that goes takes its advice along.
func TestAdviceIsBoundedAndCleaned(t *testing.T) {
	a := newAdviceEnv(t)
	alice, bob, carol := a.person("Alice", identity.AgeNone), a.person("Bob", identity.AgeNone), a.person("Carol", identity.AgeNone)
	for range advice.SendsPerDay {
		a.mustSend(alice, bob, a.items["Heat"], "")
	}
	if err := a.send(alice, carol, a.items["Alien"], ""); !errors.Is(err, advice.ErrTooMany) {
		t.Fatalf("past the bound: %v", err)
	}
	a.mustSend(carol, bob, a.items["Heat"], "") // another account has its own
	a.now = a.now.Add(25 * time.Hour)
	for range 2 { // the count starts again
		a.mustSend(alice, bob, a.items["Heat"], "")
	}
	a.mustSend(alice, bob, a.items["Alien"], "")
	a.mustSend(bob, carol, a.items["Dune"], "")
	if n := len(a.received(bob)); n != 3 {
		t.Fatalf("bob has %d", n)
	}

	left := func() (n int) {
		t.Helper()
		if err := a.db.Reader().QueryRow(`SELECT count(*) FROM account_advice`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	a.sql(`DELETE FROM accounts WHERE id = ?`, carol.AccountID.Bytes()) // sender of one, receiver of another
	if n := left(); n != 2 {
		t.Fatalf("%d left after the account went, want 2", n)
	}
	a.sql(`DELETE FROM media_items WHERE id = ?`, a.items["Alien"].Bytes())
	if n := left(); n != 1 {
		t.Fatalf("%d left after the title went, want 1", n)
	}
}

// No more than OpenPerPair wait from one account on another's home.
func TestAdviceWaitingIsBounded(t *testing.T) {
	a := newAdviceEnv(t)
	alice, bob := a.person("Alice", identity.AgeNone), a.person("Bob", identity.AgeNone)
	st := advstore.New(a.db)
	for i := range advice.OpenPerPair + 2 {
		item := id.New()
		a.sql(`INSERT INTO media_items (id, library_id, kind, root_id, title, sort_title, match_key, match_state, added_at, created_at, updated_at)
			VALUES (?, ?, 'movie', ?, 't', 't', ?, 'unmatched', 1, 1, 1)`, item.Bytes(), a.srcs["Films"].LibraryID.Bytes(), item.Bytes(), item.String())
		at := a.now.Add(time.Duration(i) * time.Hour) // within a day's bound
		if _, _, err := st.Send(a.ctx, advice.Advice{ID: id.NewAt(at), From: alice.AccountID, To: bob.AccountID, Item: item, SentAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := st.Waiting(a.ctx, bob.AccountID, time.Time{})
	if err != nil || len(list) != advice.OpenPerPair || !list[len(list)-1].SentAt.Equal(a.now.Add(2*time.Hour).UTC().Truncate(time.Millisecond)) {
		t.Fatalf("%d waiting, %v", len(list), err)
	}
}
