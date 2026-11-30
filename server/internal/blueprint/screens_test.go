package blueprint

import (
	"encoding/json"
	"strings"
	"testing"
)

func j(s string) json.RawMessage { return json.RawMessage(s) }

func screenEnv() Env {
	return Env{Surfaces: map[string]string{"page": "nav"}, Settings: map[string]string{}, Assets: []string{"logo.png"}}
}

// A graph of format 2 with one screen, shown by « Donner les valeurs de l'écran ».
func withScreen(s Screen, extra string) []byte {
	b, _ := json.Marshal(map[string]any{"page": s})
	return []byte(`{"format": 2, "screens": ` + string(b) + `,
	"nodes": [
	  {"id": "ev", "card": "event.surface_render", "config": {"surface": "page"}},
	  {"id": "ret", "card": "return.screen", "config": {"surface": "page"}` + extra + `}
	],
	"links": [{"from": "ev.then", "to": "ret.exec"}]}`)
}

func checkScreen(t *testing.T, g []byte) (*Program, error) {
	t.Helper()
	graph, err := ParseBytes(g)
	if err != nil {
		return nil, err
	}
	return Check(graph, screenEnv())
}

func TestScreenChecks(t *testing.T) {
	ok := Screen{
		Values: []Param{{Name: "items", Type: "list<record>"}},
		Blocks: []Widget{{ID: "c", Kind: "cards", Props: map[string]json.RawMessage{"shape": j(`"wide"`)}, Children: []Widget{
			{ID: "card", Kind: "card", Repeat: &Repeat{Over: "items", As: "it"}, Props: map[string]json.RawMessage{
				"title": j(`{"bind": "it.name"}`), "image": j(`{"asset": "logo.png"}`)}}}}},
	}
	p, err := checkScreen(t, withScreen(ok, `, "values": {"items": []}`))
	if err != nil {
		t.Fatal(err)
	}
	if p.Screens["page"] == nil || p.Main.byID["ret"].In("items") < 0 {
		t.Fatal("the screen's values are not the card's pins")
	}

	for name, c := range map[string]struct {
		s    Screen
		code string
	}{
		"unknown value": {Screen{Blocks: []Widget{{ID: "t", Kind: "text", Props: map[string]json.RawMessage{"text": j(`{"bind": "nope"}`)}}}}, CodeUnlinked},
		"wrong type": {Screen{Values: []Param{{Name: "n", Type: "number"}}, Blocks: []Widget{{ID: "t", Kind: "stats", Children: []Widget{
			{ID: "s", Kind: "stat", Props: map[string]json.RawMessage{"label": j(`"x"`), "value": j(`"1"`), "tone": j(`"loud"`)}}}}}}, CodeConfig},
		"a card at the top":   {Screen{Blocks: []Widget{{ID: "c", Kind: "card", Props: map[string]json.RawMessage{"title": j(`"x"`)}}}}, CodeFlow},
		"a missing title":     {Screen{Blocks: []Widget{{ID: "e", Kind: "empty"}}}, CodeUnlinked},
		"an unknown property": {Screen{Blocks: []Widget{{ID: "t", Kind: "text", Props: map[string]json.RawMessage{"text": j(`"x"`), "color": j(`"red"`)}}}}, CodeConfig},
		"a missing image": {Screen{Blocks: []Widget{{ID: "c", Kind: "cards", Props: map[string]json.RawMessage{"shape": j(`"wide"`)}, Children: []Widget{
			{ID: "x", Kind: "card", Props: map[string]json.RawMessage{"title": j(`"x"`), "image": j(`{"asset": "nope.png"}`)}}}}}}, CodeConfig},
		"a list shown as text": {Screen{Values: []Param{{Name: "l", Type: "list<text>"}}, Blocks: []Widget{{ID: "t", Kind: "text", Props: map[string]json.RawMessage{"text": j(`{"bind": "l"}`)}}}}, CodeType},
		"an action nobody handles": {Screen{Blocks: []Widget{{ID: "a", Kind: "actions", Children: []Widget{
			{ID: "b", Kind: "button", Props: map[string]json.RawMessage{"label": j(`"Go"`), "action": j(`{"invoke": "go"}`)}}}}}}, CodeEvent},
		"a secret shown": {Screen{Values: []Param{{Name: "s", Type: "secret"}}, Blocks: []Widget{}}, CodeSecret},
		"repeated ids":   {Screen{Blocks: []Widget{{ID: "t", Kind: "text", Props: map[string]json.RawMessage{"text": j(`"a"`)}}, {ID: "t", Kind: "text", Props: map[string]json.RawMessage{"text": j(`"b"`)}}}}, CodeName},
	} {
		_, err := checkScreen(t, withScreen(c.s, ""))
		e, ok := err.(*Error)
		if !ok || e.Code != c.code {
			t.Errorf("%s: %v, want %s", name, err, c.code)
		}
	}

	// Screens need format 2.
	g := strings.Replace(string(withScreen(Screen{Blocks: []Widget{}}, "")), `"format": 2`, `"format": 1`, 1)
	if _, err := checkScreen(t, []byte(g)); err == nil || !strings.Contains(err.Error(), "format 2") {
		t.Errorf("format 1 with screens: %v", err)
	}
}

// The points a wire passes through are for the reader, in format 2 only.
func TestWirePoints(t *testing.T) {
	graph := func(format int, via string) []byte {
		return []byte(`{"format": ` + string(rune('0'+format)) + `, "nodes": [
		  {"id": "ev", "card": "event.surface_render", "config": {"surface": "page"}},
		  {"id": "msg", "card": "ui.notice", "values": {"text": "Bonjour"}},
		  {"id": "ret", "card": "return.page"}],
		 "links": [{"from": "ev.then", "to": "ret.exec"}, {"from": "msg.blocks", "to": "ret.blocks", "via": ` + via + `}]}`)
	}
	if _, err := checkScreen(t, graph(2, `[[10, 20], [30, 40]]`)); err != nil {
		t.Fatalf("format 2: %v", err)
	}
	_, err := checkScreen(t, graph(1, `[[10, 20]]`))
	if e, ok := err.(*Error); !ok || e.Code != CodeFormat {
		t.Errorf("format 1 took points on a wire: %v", err)
	}
	many := "[" + strings.Repeat("[1, 1],", MaxVia) + "[1, 1]]"
	if _, err := checkScreen(t, graph(2, many)); err == nil {
		t.Error("too many points passed")
	}
}
