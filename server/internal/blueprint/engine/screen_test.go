package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/build"
)

func rawJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// A screen drawn in the designer, filled with the values the logic gives (ADR 0037).
func screenGraph() *build.B {
	b := pageGraph(func(b *build.B) {
		b.Screen("page", blueprint.Screen{
			Values: []blueprint.Param{{Name: "noms", Type: "list<text>"}, {Name: "titre", Type: "text"}},
			Title:  rawJSON(M{"bind": "titre"}),
			Blocks: []blueprint.Widget{
				{ID: "sec", Kind: "section", Props: map[string]json.RawMessage{"title": rawJSON(M{"fr": "Mes noms", "en": "My names"})},
					Children: []blueprint.Widget{
						{ID: "row", Kind: "cards", Props: map[string]json.RawMessage{"shape": rawJSON("wide")}, Children: []blueprint.Widget{
							{ID: "card", Kind: "card", Repeat: &blueprint.Repeat{Over: "noms", As: "nom"}, Props: map[string]json.RawMessage{
								"title": rawJSON(M{"bind": "nom"}), "badge": rawJSON("Nouveau")}},
						}},
					}},
				{ID: "btns", Kind: "actions", Children: []blueprint.Widget{
					{ID: "add", Kind: "button", Props: map[string]json.RawMessage{"label": rawJSON("Ajouter"), "action": rawJSON(M{"invoke": "add"}), "icon": rawJSON("plus")}},
				}},
			},
		})
		b.N("l", "text.split", nil, M{"text": "Ada,Bob", "separator": ","})
		b.N("ret", "return.screen", M{"surface": "page"}, M{"noms": "←l.list", "titre": "Bonjour"})
		b.Then("ev", "ret")
		b.N("act", "event.surface_action", M{"surface": "page", "action": "add"}, nil)
		b.N("ok", "return.toast", nil, M{"text": "Ajouté"})
		b.Then("act", "ok")
	})
	return b
}

func TestScreenFilledWithValues(t *testing.T) {
	e := New(compile(t, screenGraph(), pageEnv), Options{Host: &fakeHost{}, Dir: t.TempDir()})
	page, err := render(t, e)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(page)
	got := string(b)
	for _, want := range []string{
		`"title":"Bonjour"`,
		`"type":"section"`, `"title":"Mes noms"`,
		`"type":"cards"`, `"shape":"wide"`, `"title":"Ada"`, `"title":"Bob"`, `"badge":"Nouveau"`,
		`"type":"actions"`, `"label":"Ajouter"`, `"action":{"action":"add","type":"invoke"}`, `"icon":"plus"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
}

func TestScreenAsTheBlockCardsWriteIt(t *testing.T) {
	// The same limit as « Carte »: a title of 120 characters at most.
	b := pageGraph(func(b *build.B) {
		b.Screen("page", blueprint.Screen{
			Values: []blueprint.Param{{Name: "t", Type: "text"}},
			Blocks: []blueprint.Widget{{ID: "c", Kind: "cards", Props: map[string]json.RawMessage{"shape": rawJSON("poster")}, Children: []blueprint.Widget{
				{ID: "x", Kind: "card", Props: map[string]json.RawMessage{"title": rawJSON(M{"bind": "t"})}}}}},
		})
		b.N("ret", "return.screen", M{"surface": "page"}, M{"t": strings.Repeat("é", 300)})
		b.Then("ev", "ret")
	})
	e := New(compile(t, b, pageEnv), Options{Host: &fakeHost{}, Dir: t.TempDir()})
	page, err := render(t, e)
	if err != nil {
		t.Fatal(err)
	}
	title := page["blocks"].([]any)[0].(map[string]any)["items"].([]any)[0].(map[string]any)["title"].(string)
	if n := len([]rune(title)); n > 120 {
		t.Errorf("a title of %d characters", n)
	}
}

// A widget shows only when its value is set; « not » shows it when the value is not.
func TestScreenWidgetsShownWhenAValueIsSet(t *testing.T) {
	b := pageGraph(func(b *build.B) {
		b.Screen("page", blueprint.Screen{
			Values: []blueprint.Param{{Name: "noms", Type: "list<text>"}, {Name: "vide", Type: "list<text>"}},
			Blocks: []blueprint.Widget{
				{ID: "none", Kind: "empty", Visible: &blueprint.Visibility{Bind: "vide", Not: true}, Props: map[string]json.RawMessage{"title": rawJSON("Personne")}},
				{ID: "never", Kind: "empty", Visible: &blueprint.Visibility{Bind: "vide"}, Props: map[string]json.RawMessage{"title": rawJSON("Jamais")}},
				{ID: "row", Kind: "cards", Props: map[string]json.RawMessage{"shape": rawJSON("wide")}, Children: []blueprint.Widget{
					{ID: "card", Kind: "card", Repeat: &blueprint.Repeat{Over: "noms", As: "nom"}, Visible: &blueprint.Visibility{Bind: "nom"},
						Props: map[string]json.RawMessage{"title": rawJSON(M{"bind": "nom"})}},
				}},
			},
		})
		b.N("l", "text.split", nil, M{"text": "Ada,,Bob", "separator": ","})
		b.N("e", "text.split", nil, M{"text": "", "separator": ","})
		b.N("f", "list.filter", M{"op": "ne"}, M{"list": "←e.list", "value": ""})
		b.N("ret", "return.screen", M{"surface": "page"}, M{"noms": "←l.list", "vide": "←f.list"})
		b.Then("ev", "ret")
	})
	e := New(compile(t, b, pageEnv), Options{Host: &fakeHost{}, Dir: t.TempDir()})
	page, err := render(t, e)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(page)
	got := string(raw)
	for _, want := range []string{`"title":"Personne"`, `"title":"Ada"`, `"title":"Bob"`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
	if strings.Contains(got, "Jamais") || strings.Count(got, `"title":""`) > 0 {
		t.Errorf("a hidden widget shows: %s", got)
	}
}

// A graph cannot make the engine build more than its budget: a long text held
// many times in a list is counted as many times, before anything is joined.
func TestTheSameLongTextManyTimesIsRefused(t *testing.T) {
	b := pageGraph(func(b *build.B) {
		b.N("big", "text.repeat", nil, M{"text": strings.Repeat("x", 16000), "count": 250})
		b.N("l0", "list.make", M{"count": 1, "type": "text"}, M{"item_1": "←big.text"})
		prev := "l0"
		for i := 1; i <= 13; i++ {
			id := "l" + string(rune('a'+i))
			b.N(id, "list.concat", M{"type": "text"}, M{"a": "←" + prev + ".list", "b": "←" + prev + ".list"})
			prev = id
		}
		b.N("all", "text.join", nil, M{"list": "←" + prev + ".list", "separator": ""})
		b.N("par", "ui.text", nil, M{"text": "←all.text"})
		b.N("ret", "return.page", nil, M{"blocks": "←par.blocks"})
		b.Then("ev", "ret")
	})
	e := New(compile(t, b, pageEnv), Options{Host: &fakeHost{}, Dir: t.TempDir()})
	if _, err := render(t, e); err == nil || !strings.Contains(err.Error(), "bytes") {
		t.Fatalf("the long text went through: %v", err)
	}
}
