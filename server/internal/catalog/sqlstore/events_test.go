package sqlstore_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/events"
	"protoflix/server/internal/library"
	libstore "protoflix/server/internal/library/sqlstore"
	"protoflix/server/internal/platform/id"
)

func TestCatalogEventsAreSparseAndNameOnlyTheLibrary(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Secret (1999).mkv", "a")
	e.sync("Films")
	films, perso := e.srcs["Films"].LibraryID, e.srcs["Perso"].LibraryID

	// watched gives a service that bounds its events to one per period, and what
	// waits for its next catalogue event.
	watched := func(every time.Duration) (*library.Service, func(within time.Duration) *events.Event) {
		bus := events.NewBus(64)
		sub, _, _ := bus.Subscribe(0)
		t.Cleanup(sub.Close)
		return library.NewService(libstore.New(e.db), library.Options{Bus: bus, CatalogEventEvery: every}), func(within time.Duration) *events.Event {
			limit := time.After(within)
			for {
				select {
				case ev := <-sub.C():
					if ev.Topic == "catalog" {
						return &ev
					}
				case <-limit:
					return nil
				}
			}
		}
	}
	// An event reads the database before it goes out: on a loaded machine under the race
	// detector, that passed the 150 ms this test once allowed (public CI, 2026-12-12).
	const slow = 30 * time.Second

	// The first change goes out without waiting for the period, here far longer than the
	// test, and another library does not wait for this one.
	libs, next := watched(time.Hour)
	libs.CatalogChanged(films)
	first := next(slow)
	if first == nil || first.Type != "changed" {
		t.Fatalf("first change not told at once: %+v", first)
	}
	if first.Audience.Admins || first.Audience.Account != nil || first.Audience.Library == nil || *first.Audience.Library != films {
		t.Fatalf("audience: %+v", first.Audience)
	}
	raw, _ := json.Marshal(first.Data)
	if want := `{"library_id":"` + id.Encode(id.Library, films) + `"}`; string(raw) != want {
		t.Fatalf("data: %s, want %s", raw, want)
	}
	if strings.Contains(string(raw), "Secret") {
		t.Fatalf("a title in the event: %s", raw)
	}
	libs.CatalogChanged(perso)
	if ev := next(slow); ev == nil || *ev.Audience.Library != perso {
		t.Fatalf("another library waits for the first: %+v", ev)
	}

	// A burst: the first change at once, the others as one event at the end.
	const every = time.Second
	libs, next = watched(every)
	start := time.Now()
	for range 5 {
		libs.CatalogChanged(films)
	}
	if next(slow) == nil {
		t.Fatal("the start of the burst was not told")
	}
	if next(slow) == nil {
		t.Fatal("the end of the burst was not told")
	}
	if d := time.Since(start); d < every-50*time.Millisecond {
		t.Fatalf("second event after %s", d)
	}
	if extra := next(every + every/2); extra != nil {
		t.Fatalf("more than two events: %+v", extra)
	}
}

func TestCatalogEventBringsTheCountsToAdministrators(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Heat (1995).mkv", "heat")
	e.sync("Films")
	bus := events.NewBus(64)
	libs := library.NewService(libstore.New(e.db), library.Options{Bus: bus})
	sub, _, _ := bus.Subscribe(0)
	defer sub.Close()
	libs.CatalogChanged(e.srcs["Films"].LibraryID)
	limit := time.After(5 * time.Second)
	for {
		select {
		case ev := <-sub.C():
			if ev.Topic == "libraries" {
				if v := ev.Data.(library.View); v.ItemCount != 1 || !ev.Audience.Admins {
					t.Fatalf("counts: %+v", v)
				}
				return
			}
		case <-limit:
			t.Fatal("no counts")
		}
	}
}

func TestAdministratorChangesAreTold(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Heat (1995).mkv", "heat")
	e.sync("Films")
	var told []id.ID
	e.svc.SetOnChange(func(l id.ID) { told = append(told, l) })
	heat := e.byTitle()["Heat"]
	if _, err := e.svc.Correct(e.ctx, e.admin, heat, catalog.Correction{"year": json.RawMessage(`1996`)}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(told, []id.ID{e.srcs["Films"].LibraryID}) {
		t.Fatalf("told: %v", told)
	}
	// Refused: nothing changed, nothing told.
	if _, err := e.svc.Correct(e.ctx, e.admin, heat, catalog.Correction{"year": json.RawMessage(`1`)}); err == nil {
		t.Fatal("accepted")
	}
	if len(told) != 1 {
		t.Fatalf("told after a refusal: %v", told)
	}
}
