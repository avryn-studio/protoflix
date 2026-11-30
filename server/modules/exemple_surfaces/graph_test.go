package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"protoflix/server/internal/blueprint/engine"
	"protoflix/server/internal/blueprint/examples"
	"protoflix/server/internal/modules/protocol"
)

type nopHost struct{ t *testing.T }

func (h nopHost) Fetch(context.Context, string, string, map[string][]string, []byte) (engine.Response, error) {
	h.t.Fatal("no request expected")
	return engine.Response{}, nil
}

func (h nopHost) Log(level, msg string) { h.t.Logf("%s: %s", level, msg) }

// The described module (api/blueprints/examples/exemple-surfaces) does what this
// one does: the same pages and the same answers, for the same requests, kept
// apart by person (ADR 0038, lot 2).
func TestTheGraphDoesTheSame(t *testing.T) {
	manifest, err := os.ReadFile("../../../api/blueprints/examples/exemple-surfaces/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	prog, err := examples.Program(manifest, examples.Surfaces())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	goModule := &store{dir: t.TempDir(), now: clock}
	graph := engine.New(prog, engine.Options{Host: nopHost{t}, Dir: t.TempDir(), Now: clock})
	ctx := context.Background()
	sch := loadSchema(t)
	seen := map[string]bool{}

	compare := func(step string, a, b any, errA, errB error) {
		t.Helper()
		if errA != nil || errB != nil {
			t.Fatalf("%s: %v / %v", step, errA, errB)
		}
		ja, jb := roundTrip(t, a), roundTrip(t, b)
		if !reflect.DeepEqual(ja, jb) {
			x, _ := json.MarshalIndent(ja, "", " ")
			y, _ := json.MarshalIndent(jb, "", " ")
			t.Fatalf("%s differs:\nGo module: %s\ngraph: %s", step, x, y)
		}
	}
	surfacesNames := []string{"page", "notes", "row", "title", "button", "player"}
	people := []string{"Zm9vYmFyYmF6cXV4", "YW5vdGhlcnBlcnNvbg"}
	request := func(surface, who, locale string) protocol.SurfaceRequest {
		return protocol.SurfaceRequest{Surface: surface, Locale: locale, Audience: "admin", Subject: who,
			Context: protocol.SurfaceContext{ItemID: "itm_x", PositionMS: 754000}}
	}
	renderAll := func(step, who, locale string) {
		for _, s := range surfacesNames {
			r := request(s, who, locale)
			a, errA := goModule.render(r)
			b, errB := graph.Render(ctx, r)
			compare(step+" "+s, a, b, errA, errB)
			sch.check(t, s, roundTrip(t, b), sch.Defs["SurfacePage"], seen)
		}
	}
	act := func(step, surface, action, who string, values map[string]any, params map[string]string) map[string]any {
		now = now.Add(time.Minute)
		r := protocol.SurfaceActionRequest{SurfaceRequest: request(surface, who, "fr"), Action: action, Values: values}
		r.Params = params
		a, errA := goModule.act(r)
		b, errB := graph.Action(ctx, r)
		compare(step, a, b, errA, errB)
		return b
	}

	renderAll("empty", people[0], "fr")
	act("count", "page", "count", people[0], nil, nil)
	act("count again", "page", "count", people[0], nil, nil)
	act("blank note", "notes", "add_note", people[0], map[string]any{"text": "  "}, nil)
	for i, stars := range []float64{1, 5, 3} {
		act(fmt.Sprint("note ", i), "notes", "add_note", people[0], map[string]any{"text": fmt.Sprintf(" note %d ", i), "mood": "happy", "stars": stars}, nil)
	}
	renderAll("with notes", people[0], "en")
	renderAll("someone else", people[1], "fr")
	act("mark", "title", "mark", people[0], nil, nil)
	renderAll("marked", people[0], "fr")
	act("mark from the button", "button", "mark", people[0], nil, nil)
	renderAll("unmarked", people[0], "fr")
	act("mark again", "title", "mark", people[0], nil, nil)
	p, _ := goModule.load(people[0])
	act("delete a note", "page", "delete_note", people[0], nil, map[string]string{"id": p.Notes[1].ID})
	renderAll("deleted", people[0], "en")
	act("erase", "page", "erase", people[0], nil, nil)
	renderAll("erased", people[0], "fr")
	// Without a work, both say so.
	r := protocol.SurfaceActionRequest{SurfaceRequest: protocol.SurfaceRequest{Surface: "title", Subject: people[0], Locale: "en"}, Action: "mark"}
	a, errA := goModule.act(r)
	b, errB := graph.Action(ctx, r)
	compare("no work", a, b, errA, errB)
	for _, kind := range []string{"section", "list", "cards", "stats", "text", "actions", "form", "empty", "notice"} {
		if kind != "form" && !seen[kind] {
			t.Errorf("block %s never shown", kind)
		}
	}
}
