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
	bus := events.NewBus(64)
	const every = 300 * time.Millisecond
	libs := library.NewService(libstore.New(e.db), library.Options{Bus: bus, CatalogEventEvery: every})
	films, perso := e.srcs["Films"].LibraryID, e.srcs["Perso"].LibraryID
	sub, _, _ := bus.Subscribe(0)
	defer sub.Close()

	next := func(topic string, within time.Duration) *events.Event {
		t.Helper()
		limit := time.After(within)
		for {
			select {
			case ev := <-sub.C():
				if ev.Topic == topic {
					return &ev
				}
			case <-limit:
				return nil
			}
		}
	}

	// A burst: the first change at once, the others as one event at the end.
	start := time.Now()
	for range 5 {
		libs.CatalogChanged(films)
	}
	first := next("catalog", every/2)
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
	second := next("catalog", 3*every)
	if second == nil {
		t.Fatal("the end of the burst was not told")
	}
	if d := time.Since(start); d < every-50*time.Millisecond {
		t.Fatalf("second event after %s", d)
	}
	if extra := next("catalog", 2*every); extra != nil {
		t.Fatalf("more than two events: %+v", extra)
	}

	// Another library does not wait for this one.
	libs.CatalogChanged(films)
	libs.CatalogChanged(perso)
	got := []id.ID{}
	for range 2 {
		ev := next("catalog", every/2)
		if ev == nil {
			t.Fatalf("libraries seen: %v", got)
		}
		got = append(got, *ev.Audience.Library)
	}
	if !slices.Contains(got, films) || !slices.Contains(got, perso) {
		t.Fatalf("libraries: %v", got)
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
