package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/modules/external"
	"protoflix/server/internal/modules/protocol"
)

// schema is the shared contract (api/surfaces/schema.json).
type schema struct {
	Defs map[string]def `json:"$defs"`
}

type def struct {
	Required   []string       `json:"required"`
	Properties map[string]def `json:"properties"`
	Items      *def           `json:"items"`
	Ref        string         `json:"$ref"`
	OneOf      []def          `json:"oneOf"`
}

var blockDefs = map[string]string{"section": "SectionBlock", "list": "ListBlock", "cards": "CardsBlock", "stats": "StatsBlock",
	"text": "TextBlock", "actions": "ActionsBlock", "form": "FormBlock", "empty": "EmptyBlock", "notice": "NoticeBlock"}

func loadSchema(t *testing.T) schema {
	t.Helper()
	b, err := os.ReadFile("../../../api/surfaces/schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var s schema
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// check walks a block: its fields must be the schema's, and the required ones there.
// An image is the module's form ({"asset"} or {"item_id"}), resolved by the server.
func (s schema) check(t *testing.T, where string, v any, d def, seen map[string]bool) {
	t.Helper()
	if d.Ref != "" {
		name := strings.TrimPrefix(d.Ref, "#/$defs/")
		if name == "Image" {
			img, _ := v.(map[string]any)
			if len(img) != 1 || (img["asset"] == nil && img["item_id"] == nil) {
				t.Errorf("%s: image %v", where, v)
			}
			return
		}
		if name == "Blocks" {
			for i, b := range v.([]any) {
				s.block(t, fmt.Sprintf("%s[%d]", where, i), b, seen)
			}
			return
		}
		if name == "Action" || name == "InvokeAction" {
			s.action(t, where, v)
			return
		}
		d = s.Defs[name]
	}
	switch x := v.(type) {
	case map[string]any:
		if d.Properties == nil {
			return
		}
		for _, r := range d.Required {
			if _, ok := x[r]; !ok {
				t.Errorf("%s: %s is required", where, r)
			}
		}
		for k, val := range x {
			p, ok := d.Properties[k]
			if !ok {
				t.Errorf("%s: %s is not in the schema", where, k)
				continue
			}
			s.check(t, where+"."+k, val, p, seen)
		}
	case []any:
		if d.Items != nil {
			for i, e := range x {
				s.check(t, fmt.Sprintf("%s[%d]", where, i), e, *d.Items, seen)
			}
		}
	}
}

func (s schema) block(t *testing.T, where string, v any, seen map[string]bool) {
	t.Helper()
	b := v.(map[string]any)
	kind, _ := b["type"].(string)
	name, ok := blockDefs[kind]
	if !ok {
		t.Errorf("%s: block %q", where, kind)
		return
	}
	seen[kind] = true
	s.check(t, where, b, s.Defs[name], seen)
}

func (s schema) action(t *testing.T, where string, v any) {
	t.Helper()
	a := v.(map[string]any)
	switch a["type"] {
	case "open_item", "play":
		if a["item_id"] == nil {
			t.Errorf("%s: no item", where)
		}
	case "open_surface":
		if !slices.Contains([]string{"page", "notes", "row", "title", "button", "player"}, a["surface"].(string)) {
			t.Errorf("%s: unknown surface %v", where, a["surface"])
		}
	case "invoke":
		if a["action"] == nil {
			t.Errorf("%s: no action", where)
		}
	default:
		t.Errorf("%s: action %v", where, a["type"])
	}
}

func roundTrip(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

// Every block and every placement, as the schema writes them, in both languages.
func TestEveryBlockAndPlacement(t *testing.T) {
	sch := loadSchema(t)
	f, err := os.Open("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := external.ParseDefinition(f)
	if err != nil {
		t.Fatal(err)
	}
	placements := map[string]bool{}
	for _, sf := range d.Surfaces {
		placements[sf.Placement] = true
	}
	if len(placements) != 5 {
		t.Errorf("placements %v", placements)
	}
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	s := &store{dir: t.TempDir(), now: func() time.Time { now = now.Add(time.Second); return now }}
	who := "Zm9vYmFyYmF6cXV4"
	seen := map[string]bool{}
	pages := func(locale string) {
		for _, sf := range d.Surfaces {
			r := protocol.SurfaceRequest{Surface: sf.Name, Locale: locale, Audience: "admin", Subject: who,
				Context: protocol.SurfaceContext{ItemID: "itm_x", PositionMS: 754000}}
			page, err := s.render(r)
			if err != nil {
				t.Fatalf("%s: %v", sf.Name, err)
			}
			b, _ := json.Marshal(page)
			if len(b) > 256<<10 {
				t.Errorf("%s: %d bytes", sf.Name, len(b))
			}
			p := roundTrip(t, page).(map[string]any)
			sch.check(t, sf.Name, p, sch.Defs["SurfacePage"], seen)
		}
	}
	pages("fr")
	// With notes, then in English.
	for i, stars := range []float64{1, 5} {
		res, err := s.act(protocol.SurfaceActionRequest{SurfaceRequest: protocol.SurfaceRequest{Surface: "notes", Subject: who},
			Action: "add_note", Values: map[string]any{"text": fmt.Sprintf("note %d", i), "mood": "happy", "stars": stars}})
		if err != nil || res["type"] != "open_surface" {
			t.Fatalf("%v %v", res, err)
		}
	}
	pages("en")
	var kinds []string
	for k := range seen {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	if len(kinds) != len(blockDefs) {
		t.Errorf("blocks used: %v", kinds)
	}
	// Every result of an action is one the schema knows.
	results := map[string]bool{}
	for _, a := range []protocol.SurfaceActionRequest{
		{SurfaceRequest: protocol.SurfaceRequest{Surface: "page", Subject: who}, Action: "count"},
		{SurfaceRequest: protocol.SurfaceRequest{Surface: "notes", Subject: who}, Action: "add_note", Values: map[string]any{"text": " "}},
		{SurfaceRequest: protocol.SurfaceRequest{Surface: "title", Subject: who, Context: protocol.SurfaceContext{ItemID: "itm_x"}}, Action: "mark"},
		{SurfaceRequest: protocol.SurfaceRequest{Surface: "button", Subject: who, Context: protocol.SurfaceContext{ItemID: "itm_x"}}, Action: "mark"},
		{SurfaceRequest: protocol.SurfaceRequest{Surface: "page", Subject: who}, Action: "erase"},
	} {
		res, err := s.act(a)
		if err != nil {
			t.Fatalf("%s: %v", a.Action, err)
		}
		r := roundTrip(t, res).(map[string]any)
		results[r["type"].(string)] = true
		if r["type"] == "form" {
			sch.check(t, a.Action, r["form"], def{Ref: "#/$defs/FormBlock"}, seen)
		}
	}
	for _, want := range []string{"toast", "form", "refresh", "open_item"} {
		if !results[want] {
			t.Errorf("no %s result", want)
		}
	}
	// An account gone: nothing of it stays.
	if _, err := s.act(protocol.SurfaceActionRequest{SurfaceRequest: protocol.SurfaceRequest{Surface: "page", Subject: who}, Action: "count"}); err != nil {
		t.Fatal(err)
	}
	if err := s.forget(who); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.dir + "/people/" + who + ".json"); !os.IsNotExist(err) {
		t.Errorf("still kept: %v", err)
	}
	if err := s.forget(who); err != nil {
		t.Errorf("twice: %v", err)
	}
	// Erased: the person starts again.
	if p, _ := s.load(who); p.Count != 0 || len(p.Notes) != 0 {
		t.Errorf("not erased: %+v", p)
	}
}

func TestPseudonymsStayInTheirFolder(t *testing.T) {
	s := &store{dir: t.TempDir(), now: time.Now}
	for _, bad := range []string{"", "../x", "a/b", "short"} {
		if _, err := s.render(protocol.SurfaceRequest{Surface: "page", Subject: bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// The check above would let nothing through unseen.
func TestTheCheckFindsMistakes(t *testing.T) {
	sch := loadSchema(t)
	for name, page := range map[string]string{
		"unknown field":    `{"blocks":[{"type":"text","text":"x","html":"<b>"}]}`,
		"missing required": `{"blocks":[{"type":"list"}]}`,
		"unknown block":    `{"blocks":[{"type":"video"}]}`,
		"outside image":    `{"blocks":[{"type":"cards","shape":"wide","items":[{"id":"a","title":"t","image":{"url":"https://x"}}]}]}`,
		"bad action":       `{"blocks":[{"type":"actions","items":[{"label":"l","action":{"type":"navigate","url":"x"}}]}]}`,
	} {
		var v any
		_ = json.Unmarshal([]byte(page), &v)
		inner := &testing.T{}
		sch.check(inner, name, v, sch.Defs["SurfacePage"], map[string]bool{})
		if !inner.Failed() {
			t.Errorf("%s: not found", name)
		}
	}
}
