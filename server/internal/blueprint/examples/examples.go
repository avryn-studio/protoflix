// Package examples holds the example graphs of api/blueprints/examples, written in
// Go so that they stay readable here and exact there: a test compares each file
// with what these functions give (go test ./internal/blueprint/examples -update).
package examples

import (
	"encoding/json"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/build"
)

type M = build.M

type blueprintParam = blueprint.Param

var T = build.T

// raw writes a property of a widget.
func raw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// props writes the properties of a widget.
func props(m M) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(m))
	for k, v := range m {
		out[k] = raw(v)
	}
	return out
}

// Surfaces does what server/modules/exemple_surfaces does, screen for screen:
// every block, every placement, a counter and notes per person, a mark per work.
// The screens are drawn (ADR 0037); the logic gives their values and answers
// their actions.
func Surfaces() *build.B {
	b := build.New()
	b.Var("count", "number", "subject", 0)
	b.Var("notes", "list<record>", "subject", []any{})
	b.Var("items", "list<record>", "run", []any{})

	// The note form, shown by the "notes" page and again by an empty note.
	b.Func("note_form", nil, []blueprintParam{build.P("form", "blocks")}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("f_text", "ui.field", M{"key": "text", "type": "text", "required": true, "max_length": 120}, M{"label": T("Note", "Note")})
		f.N("calm", "ui.choice", nil, M{"value": "calm", "label": T("Calme", "Calm")})
		f.N("happy", "ui.choice", nil, M{"value": "happy", "label": T("Joyeuse", "Happy")})
		f.N("moods", "list.make", M{"count": 2}, M{"item_1": "←calm.choice", "item_2": "←happy.choice"})
		f.N("f_mood", "ui.field", M{"key": "mood", "type": "choice"}, M{"label": T("Humeur", "Mood"), "value": "calm", "choices": "←moods.list"})
		f.N("f_stars", "ui.field", M{"key": "stars", "type": "int", "min": 0, "max": 5}, M{"label": T("Étoiles", "Stars"), "value": 3})
		f.N("f_pinned", "ui.field", M{"key": "pinned", "type": "bool"}, M{"label": T("Épinglée", "Pinned"), "value": false})
		f.N("fields", "list.make", M{"count": 4}, M{"item_1": "←f_text.field", "item_2": "←f_mood.field", "item_3": "←f_stars.field", "item_4": "←f_pinned.field"})
		f.N("submit", "ui.action_invoke", M{"action": "add_note"}, nil)
		f.N("form", "ui.form", M{"id": "note"}, M{"fields": "←fields.list", "submit_label": T("Garder", "Keep"), "submit_action": "←submit.action"})
		f.N("ret", "function.return", nil, M{"form": "←form.blocks"})
		f.Then("entry", "ret")
	})

	// A work's mark, put or taken away.
	b.Func("toggle_mark", []blueprintParam{build.P("item", "item")}, nil, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("key", "text.format", M{"template": "mark:{item}"}, M{"item": "←entry.item"})
		f.N("mark", "store.get", M{"scope": "subject", "type": "text"}, M{"key": "←key.text"})
		f.N("none", "value.is_empty", nil, M{"value": "←mark.value"})
		f.N("if", "flow.if", nil, M{"condition": "←none.result"})
		f.N("put", "store.set", M{"scope": "subject"}, M{"key": "←key.text", "value": "★"})
		f.N("take", "store.delete", M{"scope": "subject"}, M{"key": "←key.text"})
		f.Then("entry", "if")
		f.Then("if.true", "put")
		f.Then("if.false", "take")
	})

	b.N("count", "var.get", M{"name": "count"}, nil)
	b.N("notes", "var.get", M{"name": "notes"}, nil)
	b.N("count_text", "number.format", M{"style": "integer"}, M{"number": "←count.value"})
	b.N("newest", "list.reverse", nil, M{"list": "←notes.value"})

	// The page: drawn in the designer; the logic gives the counter, the notes and who looks.
	b.Screen("page", blueprint.Screen{
		Values: []blueprint.Param{{Name: "compteur", Type: "text"}, {Name: "nb_notes", Type: "text"}, {Name: "public", Type: "text"},
			{Name: "progres", Type: "number"}, {Name: "notes", Type: "list<record>"}},
		Title: raw(T("Démonstration", "Demo")),
		Blocks: []blueprint.Widget{
			{ID: "stats_1", Kind: "stats", Children: []blueprint.Widget{
				{ID: "stat_1", Kind: "stat", Props: props(M{"label": T("Compteur", "Counter"), "value": M{"bind": "compteur"}, "tone": "neutral"})},
				{ID: "stat_2", Kind: "stat", Props: props(M{"label": T("Notes", "Notes"), "value": M{"bind": "nb_notes"}, "tone": "ok"})},
				{ID: "stat_3", Kind: "stat", Props: props(M{"label": T("Public", "Audience"), "value": M{"bind": "public"}, "tone": "progress"})},
			}},
			{ID: "text_1", Kind: "text", Props: props(M{"text": T("Ce module de démonstration montre chaque bloc. Ce qu'il garde est à vous seul, sous un pseudonyme.",
				"This demo module shows every block. What it keeps is yours alone, under a pseudonym.")})},
			{ID: "actions_1", Kind: "actions", Children: []blueprint.Widget{
				{ID: "button_1", Kind: "button", Props: props(M{"label": T("Compter", "Count"), "action": M{"invoke": "count"}, "icon": "plus", "style": "primary"})},
				{ID: "button_2", Kind: "button", Props: props(M{"label": T("Écrire une note", "Write a note"), "action": M{"open_surface": "notes"}, "icon": "book-open"})},
				{ID: "button_3", Kind: "button", Props: props(M{"label": T("Tout effacer", "Erase everything"), "icon": "trash-2",
					"action": M{"invoke": "erase", "destructive": true, "confirm": T("Effacer le compteur et les notes ?", "Erase the counter and the notes?")}})},
			}},
			{ID: "notice_1", Kind: "notice", Props: props(M{"text": T("Une démonstration : rien ici ne touche à vos bibliothèques.", "A demo: nothing here touches your libraries."), "tone": "warning"})},
			{ID: "section_1", Kind: "section", Props: props(M{"title": T("Notes", "Notes"), "subtitle": T("Les plus récentes d'abord", "Newest first")}), Children: []blueprint.Widget{
				{ID: "empty_1", Kind: "empty", Visible: &blueprint.Visibility{Bind: "notes", Not: true},
					Props: props(M{"title": T("Aucune note", "No notes"), "text": T("Écrivez-en une pour la voir ici.", "Write one to see it here.")})},
				{ID: "list_1", Kind: "list", Visible: &blueprint.Visibility{Bind: "notes"}, Children: []blueprint.Widget{
					{ID: "row_1", Kind: "row", Repeat: &blueprint.Repeat{Over: "notes", As: "note"}, Props: props(M{
						"id": M{"bind": "note.id"}, "title": M{"bind": "note.text"}, "detail": M{"bind": "note.detail"}, "value": M{"bind": "note.stars"},
						"progress": M{"bind": "note.progress"}, "tone": M{"bind": "note.tone"}, "image": M{"asset": "note.png"},
						"action": M{"invoke": "delete_note", "params": M{"bind": "note.params"}, "destructive": true, "confirm": T("Effacer cette note ?", "Erase this note?")}})},
				}},
			}},
			{ID: "section_2", Kind: "section", Props: props(M{"title": T("Cartes", "Cards")}), Children: []blueprint.Widget{
				{ID: "cards_1", Kind: "cards", Props: props(M{"shape": "square"}), Children: []blueprint.Widget{
					{ID: "card_1", Kind: "card", Props: props(M{"id": "a", "title": T("Compteur", "Counter"), "subtitle": M{"bind": "compteur"}, "badge": "1",
						"image": M{"asset": "logo.png"}, "progress": M{"bind": "progres"}, "tone": "progress", "action": M{"invoke": "count"}})},
					{ID: "card_2", Kind: "card", Props: props(M{"id": "b", "title": T("Notes", "Notes"), "image": M{"asset": "note.png"}, "action": M{"open_surface": "notes"}})},
				}},
			}},
		},
	})
	b.N("ev_page", "event.surface_render", M{"surface": "page"}, nil)
	b.N("each_note", "flow.for_each", nil, M{"list": "←newest.list"})
	b.N("n_id", "record.get", M{"field": "id", "type": "text"}, M{"record": "←each_note.item"})
	b.N("n_text", "record.get", M{"field": "text", "type": "text"}, M{"record": "←each_note.item"})
	b.N("n_mood", "record.get", M{"field": "mood", "type": "text"}, M{"record": "←each_note.item"})
	b.N("n_at", "record.get", M{"field": "at", "type": "text"}, M{"record": "←each_note.item"})
	b.N("n_stars", "record.get", M{"field": "stars", "type": "number"}, M{"record": "←each_note.item"})
	b.N("n_detail", "text.format", M{"template": "{mood} · {at}"}, M{"mood": "←n_mood.value", "at": "←n_at.value"})
	b.N("n_value", "text.repeat", nil, M{"text": "★", "count": "←n_stars.value"})
	b.N("n_progress", "number.math", M{"op": "div"}, M{"a": "←n_stars.value", "b": 5})
	b.N("n_high", "number.compare", M{"op": "ge"}, M{"a": "←n_stars.value", "b": 4})
	b.N("n_low", "number.compare", M{"op": "le"}, M{"a": "←n_stars.value", "b": 1})
	b.N("n_tone_low", "value.select", nil, M{"condition": "←n_low.result", "if_true": "warning", "if_false": "neutral"})
	b.N("n_tone", "value.select", nil, M{"condition": "←n_high.result", "if_true": "ok", "if_false": "←n_tone_low.value"})
	// What erasing a note sends: its id alone.
	b.N("n_params", "record.make", M{"fields": []string{"id"}}, M{"id": "←n_id.value"})
	b.N("n_rec", "record.make", M{"fields": []string{"id", "text", "detail", "stars", "progress", "tone", "params"}},
		M{"id": "←n_id.value", "text": "←n_text.value", "detail": "←n_detail.text", "stars": "←n_value.text", "progress": "←n_progress.result", "tone": "←n_tone.value",
			"params": "←n_params.record"})
	b.N("items", "var.get", M{"name": "items"}, nil)
	b.N("items_more", "list.append", nil, M{"list": "←items.value", "item": "←n_rec.record"})
	b.N("keep_row", "var.set", M{"name": "items"}, M{"value": "←items_more.list"})
	b.N("notes_count", "list.count", nil, M{"list": "←notes.value"})
	b.N("notes_text", "number.format", M{"style": "integer"}, M{"number": "←notes_count.count"})
	b.N("ten", "number.math", M{"op": "div"}, M{"a": "←count.value", "b": 10})
	b.N("ten_max", "number.math", M{"op": "min"}, M{"a": "←ten.result", "b": 1})
	b.N("ret_page", "return.screen", M{"surface": "page"}, M{"compteur": "←count_text.text", "nb_notes": "←notes_text.text",
		"public": "←ev_page.audience", "progres": "←ten_max.result", "notes": "←items.value"})
	b.Then("ev_page", "each_note.body", "keep_row")
	b.Then("each_note.done", "ret_page")

	// A new note: the form, drawn.
	b.Screen("notes", blueprint.Screen{
		Title: raw(T("Nouvelle note", "New note")),
		Blocks: []blueprint.Widget{
			{ID: "form_1", Kind: "form", Props: props(M{"id": "note", "submit_label": T("Garder", "Keep"), "submit_action": M{"invoke": "add_note"}}), Children: []blueprint.Widget{
				{ID: "field_1", Kind: "field", Props: props(M{"key": "text", "type": "text", "label": T("Note", "Note"), "required": true, "max_length": 120})},
				{ID: "field_2", Kind: "field", Props: props(M{"key": "mood", "type": "choice", "label": T("Humeur", "Mood"), "value": "calm"}), Children: []blueprint.Widget{
					{ID: "choice_1", Kind: "choice", Props: props(M{"value": "calm", "label": T("Calme", "Calm")})},
					{ID: "choice_2", Kind: "choice", Props: props(M{"value": "happy", "label": T("Joyeuse", "Happy")})},
				}},
				{ID: "field_3", Kind: "field", Props: props(M{"key": "stars", "type": "int", "label": T("Étoiles", "Stars"), "value": 3, "min": 0, "max": 5})},
				{ID: "field_4", Kind: "field", Props: props(M{"key": "pinned", "type": "bool", "label": T("Épinglée", "Pinned"), "value": false})},
			}},
		},
	})
	b.N("ev_notes", "event.surface_render", M{"surface": "notes"}, nil)
	b.N("ret_notes", "return.screen", M{"surface": "notes"}, nil)
	b.Then("ev_notes", "ret_notes")

	// The row of the home screen: the ten newest notes.
	b.Screen("row", blueprint.Screen{
		Values: []blueprint.Param{{Name: "notes", Type: "list<record>"}},
		Blocks: []blueprint.Widget{
			{ID: "cards_1", Kind: "cards", Visible: &blueprint.Visibility{Bind: "notes"}, Props: props(M{"shape": "wide"}), Children: []blueprint.Widget{
				{ID: "card_1", Kind: "card", Repeat: &blueprint.Repeat{Over: "notes", As: "note"}, Props: props(M{
					"id": M{"bind": "note.id"}, "title": M{"bind": "note.text"}, "subtitle": M{"bind": "note.at"}, "image": M{"asset": "note.png"}, "action": M{"open_surface": "page"}})},
			}},
			{ID: "empty_1", Kind: "empty", Visible: &blueprint.Visibility{Bind: "notes", Not: true}, Props: props(M{"title": T("Pas encore de note", "No note yet")})},
		},
	})
	b.N("ev_row", "event.surface_render", M{"surface": "row"}, nil)
	b.N("ten_newest", "list.slice", nil, M{"list": "←newest.list", "start": 0, "count": 10})
	b.N("ret_row", "return.screen", M{"surface": "row"}, M{"notes": "←ten_newest.list"})
	b.Then("ev_row", "ret_row")

	// A work's section and button.
	b.Screen("title", blueprint.Screen{
		Values: []blueprint.Param{{Name: "marque", Type: "text"}},
		Blocks: []blueprint.Widget{
			{ID: "section_1", Kind: "section", Props: props(M{"title": T("Votre marque", "Your mark")}), Children: []blueprint.Widget{
				{ID: "text_1", Kind: "text", Props: props(M{"text": M{"bind": "marque"}})},
				{ID: "actions_1", Kind: "actions", Children: []blueprint.Widget{
					{ID: "button_1", Kind: "button", Props: props(M{"label": T("Changer", "Change"), "action": M{"invoke": "mark"}, "icon": "star"})},
				}},
			}},
		},
	})
	b.N("ev_title", "event.surface_render", M{"surface": "title"}, nil)
	b.N("mark_key", "text.format", M{"template": "mark:{item}"}, M{"item": "←ev_title.item"})
	b.N("mark", "store.get", M{"scope": "subject", "type": "text"}, M{"key": "←mark_key.text"})
	b.N("no_mark", "value.is_empty", nil, M{"value": "←mark.value"})
	b.N("mark_shown", "value.select", nil, M{"condition": "←no_mark.result", "if_true": T("aucune", "none"), "if_false": "←mark.value"})
	b.N("mark_text", "text.format", M{"template": T("Marque pour cette œuvre : {mark}", "Mark for this work: {mark}")}, M{"mark": "←mark_shown.value"})
	b.N("ret_title", "return.screen", M{"surface": "title"}, M{"marque": "←mark_text.text"})
	b.Then("ev_title", "ret_title")

	b.Screen("button", blueprint.Screen{
		Blocks: []blueprint.Widget{
			{ID: "actions_1", Kind: "actions", Children: []blueprint.Widget{
				{ID: "button_1", Kind: "button", Props: props(M{"label": T("Marquer", "Mark"), "action": M{"invoke": "mark"}, "icon": "star", "style": "secondary"})},
			}},
		},
	})
	b.N("ev_button", "event.surface_render", M{"surface": "button"}, nil)
	b.N("ret_button", "return.screen", M{"surface": "button"}, nil)
	b.Then("ev_button", "ret_button")

	// A line of the player.
	b.Screen("player", blueprint.Screen{
		Values: []blueprint.Param{{Name: "position", Type: "text"}},
		Blocks: []blueprint.Widget{
			{ID: "list_1", Kind: "list", Children: []blueprint.Widget{
				{ID: "row_1", Kind: "row", Props: props(M{"id": "pos", "title": T("Position", "Position"), "value": M{"bind": "position"}, "tone": "neutral"})},
			}},
		},
	})
	b.N("ev_player", "event.surface_render", M{"surface": "player"}, nil)
	b.N("at", "number.format", M{"style": "duration"}, M{"number": "←ev_player.position_ms"})
	b.N("ret_player", "return.screen", M{"surface": "player"}, M{"position": "←at.text"})
	b.Then("ev_player", "ret_player")

	// Actions: count.
	b.N("on_count", "event.surface_action", M{"surface": "page", "action": "count"}, nil)
	b.N("plus_one", "number.math", M{"op": "add"}, M{"a": "←count.value", "b": 1})
	b.N("set_count", "var.set", M{"name": "count"}, M{"value": "←plus_one.result"})
	b.N("new_count", "number.format", M{"style": "integer"}, M{"number": "←set_count.value"})
	b.N("count_msg", "text.format", M{"template": T("Compteur : {n}", "Counter: {n}")}, M{"n": "←new_count.text"})
	b.N("ret_count", "return.toast", nil, M{"text": "←count_msg.text", "tone": "ok"})
	b.Then("on_count", "set_count", "ret_count")

	// Erase everything.
	b.N("on_erase", "event.surface_action", M{"surface": "page", "action": "erase"}, nil)
	b.N("zero", "var.set", M{"name": "count"}, M{"value": 0})
	b.N("no_more", "var.set", M{"name": "notes"}, M{"value": []any{}})
	b.N("mark_keys", "store.keys", M{"scope": "subject"}, M{"prefix": "mark:"})
	b.N("each_mark", "flow.for_each", nil, M{"list": "←mark_keys.keys"})
	b.N("unmark", "store.delete", M{"scope": "subject"}, M{"key": "←each_mark.item"})
	b.N("ret_erase", "return.refresh", nil, nil)
	b.Then("on_erase", "zero", "no_more", "each_mark.body", "unmark")
	b.Then("each_mark.done", "ret_erase")

	// Add a note.
	b.N("on_add", "event.surface_action", M{"surface": "notes", "action": "add_note"}, nil)
	b.N("v_text", "record.get", M{"field": "text", "type": "text"}, M{"record": "←on_add.values"})
	b.N("v_mood", "record.get", M{"field": "mood", "type": "text"}, M{"record": "←on_add.values"})
	b.N("v_stars", "record.get", M{"field": "stars", "type": "number"}, M{"record": "←on_add.values"})
	b.N("trimmed", "text.transform", M{"op": "trim"}, M{"text": "←v_text.value"})
	b.N("blank", "value.is_empty", nil, M{"value": "←trimmed.text"})
	b.N("if_blank", "flow.if", nil, M{"condition": "←blank.result"})
	b.N("again", "function.call", M{"function": "note_form"}, nil)
	b.N("ret_again", "return.form", nil, M{"form": "←again.form"})
	b.N("now", "date.now", nil, nil)
	b.N("now_ns", "date.format", M{"format": "unix_ns"}, M{"date": "←now.date"})
	b.N("now_at", "date.format", M{"format": "datetime"}, M{"date": "←now.date"})
	b.N("note_id", "text.format", M{"template": "n{ns}"}, M{"ns": "←now_ns.text"})
	b.N("whole", "number.round", M{"op": "floor"}, M{"a": "←v_stars.value"})
	b.N("note", "record.make", M{"fields": []string{"id", "text", "mood", "stars", "at"}},
		M{"id": "←note_id.text", "text": "←trimmed.text", "mood": "←v_mood.value", "stars": "←whole.result", "at": "←now_at.text"})
	b.N("with_note", "list.append", nil, M{"list": "←notes.value", "item": "←note.record"})
	b.N("last_200", "list.slice", nil, M{"list": "←with_note.list", "start": -200})
	b.N("keep_notes", "var.set", M{"name": "notes"}, M{"value": "←last_200.list"})
	b.N("ret_added", "return.open_surface", M{"surface": "page"}, nil)
	b.Then("on_add", "if_blank.true", "again", "ret_again")
	b.Then("if_blank.false", "keep_notes", "ret_added")

	// Erase a note.
	b.N("on_delete", "event.surface_action", M{"surface": "page", "action": "delete_note"}, nil)
	b.N("p_id", "record.get", M{"field": "id", "type": "text"}, M{"record": "←on_delete.params"})
	b.N("others", "list.filter", M{"field": "id", "op": "ne"}, M{"list": "←notes.value", "value": "←p_id.value"})
	b.N("keep_others", "var.set", M{"name": "notes"}, M{"value": "←others.list"})
	b.N("ret_deleted", "return.refresh", nil, nil)
	b.Then("on_delete", "keep_others", "ret_deleted")

	// Mark a work, from its section or its button.
	for _, s := range []struct{ surface, answer string }{{"title", "return.refresh"}, {"button", "return.open_item"}} {
		ev := "on_mark_" + s.surface
		b.N(ev, "event.surface_action", M{"surface": s.surface, "action": "mark"}, nil)
		b.N(ev+"_none", "value.is_empty", nil, M{"value": "←" + ev + ".item"})
		b.N(ev+"_if", "flow.if", nil, M{"condition": "←" + ev + "_none.result"})
		b.N(ev+"_no", "return.toast", nil, M{"text": T("Aucune œuvre", "No work"), "tone": "warning"})
		b.N(ev+"_toggle", "function.call", M{"function": "toggle_mark"}, M{"item": "←" + ev + ".item"})
		values := M{}
		if s.answer == "return.open_item" {
			values["item"] = "←" + ev + ".item"
		}
		b.N(ev+"_ret", s.answer, nil, values)
		b.Then(ev, ev+"_if.true", ev+"_no")
		b.Then(ev+"_if.false", ev+"_toggle", ev+"_ret")
	}
	return b
}

// RSS shows a feed chosen by the administrator in a row of the home screen, and
// on a page: a module made without code, whose only address is the one set.
func RSS() *build.B {
	b := build.New()
	b.Var("cards", "list<record>", "run", []any{})

	b.Func("fetch_feed", nil, []blueprintParam{build.P("title", "text"), build.P("items", "list<record>")}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("get", "http.request", M{"method": "GET", "setting": "feed_url", "headers": []string{"Accept"}},
			M{"header_1": "application/rss+xml, application/atom+xml, application/xml;q=0.9, */*;q=0.1"})
		f.N("if_ok", "flow.if", nil, M{"condition": "←get.ok"})
		f.N("status", "number.format", M{"style": "integer"}, M{"number": "←get.status"})
		f.N("why", "text.format", M{"template": T("le flux répond {status}", "the feed answers {status}")}, M{"status": "←status.text"})
		f.N("fail", "flow.fail", nil, M{"message": "←why.text"})
		f.N("feed", "rss.parse", nil, M{"text": "←get.body"})
		f.N("count", "settings.get", M{"key": "count"}, nil)
		f.N("first", "list.slice", nil, M{"list": "←feed.items", "start": 0, "count": "←count.value"})
		f.N("ret", "function.return", nil, M{"title": "←feed.title", "items": "←first.list"})
		f.Then("entry", "get", "if_ok.true", "ret")
		f.Then("if_ok.false", "fail")
	})

	// What each article shows: its date, or the feed's name.
	b.Func("article", []blueprintParam{build.P("item", "record"), build.P("feed", "text")},
		[]blueprintParam{build.P("id", "text"), build.P("title", "text"), build.P("when", "text"), build.P("summary", "text")}, func(f *build.B) {
			f.N("entry", "function.entry", nil, nil)
			f.N("id", "record.get", M{"field": "id", "type": "text"}, M{"record": "←entry.item"})
			f.N("title", "record.get", M{"field": "title", "type": "text"}, M{"record": "←entry.item"})
			f.N("summary", "record.get", M{"field": "summary", "type": "text"}, M{"record": "←entry.item"})
			f.N("date", "record.get", M{"field": "published", "type": "date"}, M{"record": "←entry.item"})
			f.N("day", "date.format", M{"format": "date"}, M{"date": "←date.value"})
			f.N("when", "value.select", nil, M{"condition": "←date.ok", "if_true": "←day.text", "if_false": "←entry.feed"})
			f.N("ret", "function.return", nil, M{"id": "←id.value", "title": "←title.value", "when": "←when.value", "summary": "←summary.value"})
			f.Then("entry", "ret")
		})

	// Each article as the screens read it: its id, title, date (or the feed's name) and summary.
	article := func(prefix, each, load string) {
		b.N(prefix+"art", "function.call", M{"function": "article"}, M{"item": "←" + each + ".item", "feed": "←" + load + ".title"})
		b.N(prefix+"rec", "record.make", M{"fields": []string{"id", "title", "when", "summary"}},
			M{"id": "←" + prefix + "art.id", "title": "←" + prefix + "art.title", "when": "←" + prefix + "art.when", "summary": "←" + prefix + "art.summary"})
		b.N(prefix+"more", "list.append", nil, M{"list": "←cards.value", "item": "←" + prefix + "rec.record"})
		b.N(prefix+"keep", "var.set", M{"name": "cards"}, M{"value": "←" + prefix + "more.list"})
		b.Then(prefix+"art", prefix+"keep")
	}
	b.N("cards", "var.get", M{"name": "cards"}, nil)

	// The row: drawn in the designer, the articles given by the logic.
	b.Screen("row", blueprint.Screen{
		Values: []blueprint.Param{{Name: "articles", Type: "list<record>"}},
		Blocks: []blueprint.Widget{
			{ID: "cards_1", Kind: "cards", Visible: &blueprint.Visibility{Bind: "articles"}, Props: props(M{"shape": "wide"}), Children: []blueprint.Widget{
				{ID: "card_1", Kind: "card", Repeat: &blueprint.Repeat{Over: "articles", As: "article"}, Props: props(M{
					"id": M{"bind": "article.id"}, "title": M{"bind": "article.title"}, "subtitle": M{"bind": "article.when"}, "action": M{"open_surface": "page"}})},
			}},
			{ID: "empty_1", Kind: "empty", Visible: &blueprint.Visibility{Bind: "articles", Not: true}, Props: props(M{"title": T("Aucun article", "No article")})},
		},
	})
	b.N("ev_row", "event.surface_render", M{"surface": "row"}, nil)
	b.N("try", "flow.try", nil, nil)
	b.N("load", "function.call", M{"function": "fetch_feed"}, nil)
	b.N("each", "flow.for_each", nil, M{"list": "←load.items"})
	article("", "each", "load")
	b.N("ret_row", "return.screen", M{"surface": "row"}, M{"articles": "←cards.value"})
	b.N("broken", "ui.notice", nil, M{"text": T("Le flux ne répond pas.", "The feed does not answer."), "tone": "warning"})
	b.N("log", "log.write", M{"level": "warn"}, M{"message": "←try.error"})
	b.N("ret_broken", "return.page", nil, M{"blocks": "←broken.blocks"})
	b.Then("ev_row", "try.body", "load", "each.body", "art")
	b.Then("each.done", "ret_row")
	b.Then("try.catch", "log", "ret_broken")

	// The page: the feed's title, a button to read it again, every article.
	b.Screen("page", blueprint.Screen{
		Values: []blueprint.Param{{Name: "titre", Type: "text"}, {Name: "articles", Type: "list<record>"}},
		Title:  raw(M{"bind": "titre"}),
		Blocks: []blueprint.Widget{
			{ID: "actions_1", Kind: "actions", Children: []blueprint.Widget{
				{ID: "button_1", Kind: "button", Props: props(M{"label": T("Relire", "Reload"), "action": M{"invoke": "reload"}, "icon": "refresh-cw"})},
			}},
			{ID: "list_1", Kind: "list", Visible: &blueprint.Visibility{Bind: "articles"}, Children: []blueprint.Widget{
				{ID: "row_1", Kind: "row", Repeat: &blueprint.Repeat{Over: "articles", As: "article"}, Props: props(M{
					"id": M{"bind": "article.id"}, "title": M{"bind": "article.title"}, "detail": M{"bind": "article.summary"}, "value": M{"bind": "article.when"}})},
			}},
			{ID: "empty_1", Kind: "empty", Visible: &blueprint.Visibility{Bind: "articles", Not: true}, Props: props(M{"title": T("Aucun article", "No article")})},
		},
	})
	b.N("ev_page", "event.surface_render", M{"surface": "page"}, nil)
	b.N("p_load", "function.call", M{"function": "fetch_feed"}, nil)
	b.N("p_each", "flow.for_each", nil, M{"list": "←p_load.items"})
	article("p_", "p_each", "p_load")
	b.N("ret_page", "return.screen", M{"surface": "page"}, M{"titre": "←p_load.title", "articles": "←cards.value"})
	b.Then("ev_page", "p_load", "p_each.body", "p_art")
	b.Then("p_each.done", "ret_page")
	b.N("on_reload", "event.surface_action", M{"surface": "page", "action": "reload"}, nil)
	b.N("ret_reload", "return.refresh", nil, nil)
	b.Then("on_reload", "ret_reload")

	// The check: an address is set, and it answers with a feed.
	b.N("ev_check", "event.check", nil, nil)
	b.N("url", "settings.get", M{"key": "feed_url"}, nil)
	b.N("no_url", "value.is_empty", nil, M{"value": "←url.value"})
	b.N("if_url", "flow.if", nil, M{"condition": "←no_url.result"})
	b.N("setup", "return.check", M{"state": "setup_needed"}, M{"message": "Réglez l'adresse du flux"})
	b.N("c_try", "flow.try", nil, nil)
	b.N("c_load", "function.call", M{"function": "fetch_feed"}, nil)
	b.N("c_ok", "return.check", M{"state": "ok"}, nil)
	b.N("c_bad", "return.check", M{"state": "error"}, M{"message": "←c_try.error"})
	b.Then("ev_check", "if_url.true", "setup")
	b.Then("if_url.false", "c_try.body", "c_load", "c_ok")
	b.Then("c_try.catch", "c_bad")
	return b
}

// Env reads what a check needs from a manifest: its settings and its surfaces. The
// server reads the whole manifest (internal/modules/external); this is for tests.
func Env(manifest []byte) (blueprint.Env, error) {
	var m struct {
		Settings []struct{ Key, Type string }       `json:"settings"`
		Surfaces []struct{ Name, Placement string } `json:"surfaces"`
	}
	if err := json.Unmarshal(manifest, &m); err != nil {
		return blueprint.Env{}, err
	}
	env := blueprint.Env{Settings: map[string]string{}, Surfaces: map[string]string{}}
	for _, s := range m.Settings {
		env.Settings[s.Key] = s.Type
	}
	for _, s := range m.Surfaces {
		env.Surfaces[s.Name] = s.Placement
	}
	return env, nil
}

// Program checks an example against its manifest.
func Program(manifest []byte, b *build.B) (*blueprint.Program, error) {
	env, err := Env(manifest)
	if err != nil {
		return nil, err
	}
	g, err := blueprint.ParseBytes(b.JSON())
	if err != nil {
		return nil, err
	}
	return blueprint.Check(g, env)
}

// All are the examples, by folder of api/blueprints/examples.
var All = map[string]func() *build.B{"exemple-surfaces": Surfaces, "rss-accueil": RSS, "recherche-torznab": Torznab, "client-transmission": Transmission, "client-qbittorrent": QBittorrent, "debrid-megadebrid": MegaDebrid, "sous-titres-opensubtitles": OpenSubtitles, "fiches-tmdb": TMDB, "routes-telechargements": Downloads, "albums-musicbrainz": MusicBrainz, "tv-iptv": IPTV, "tv-freebox": Freebox}
