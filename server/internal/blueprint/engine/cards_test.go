package engine

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/build"
)

type M = build.M

// impure are the cards run along execution links, by exec.
var impure = []string{"flow.sequence", "flow.if", "flow.switch", "flow.for_each", "flow.try", "flow.fail", "flow.wait", "function.return",
	"function.call", "var.set", "store.set", "store.delete", "log.write", "http.request", "http.public"}

// Every card of version 1 has its computation in the engine.
func TestEveryCardRuns(t *testing.T) {
	for _, c := range blueprint.Cards() {
		switch {
		case c.Event, strings.HasPrefix(c.Kind, "return."):
		case c.Pure:
			if pureCards[c.Kind] == nil {
				t.Errorf("%s: no computation", c.Kind)
			}
		default:
			found := false
			for _, k := range impure {
				found = found || k == c.Kind
			}
			if !found {
				t.Errorf("%s: not run", c.Kind)
			}
		}
	}
}

// eval computes one pure card, its inputs given as literals.
func eval(t *testing.T, card string, cfg, values M, settings map[string]any) ([]any, error) {
	t.Helper()
	b := build.New()
	b.N("ev", "event.check", nil, nil)
	b.N("x", card, cfg, values)
	b.N("ret", "return.check", M{"state": "ok"}, nil)
	b.Then("ev", "ret")
	g, err := blueprint.ParseBytes(b.JSON())
	if err != nil {
		t.Fatal(err)
	}
	env := blueprint.Env{Settings: map[string]string{"n": "int", "key": "secret", "flag": "bool", "name": "text"}}
	p, err := blueprint.Check(g, env)
	if err != nil {
		t.Fatalf("%s: %v", card, err)
	}
	e := New(p, Options{Host: &fakeHost{}, Dir: t.TempDir(), Now: func() time.Time { return time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC) }})
	e.settings = settings
	r := &run{e: e, ctx: context.Background(), lim: DefaultLimits, vars: map[string]any{}, locale: "fr", now: e.o.Now()}
	defer r.release()
	var node *blueprint.CNode
	for _, n := range p.Main.Nodes {
		if n.ID == "x" {
			node = n
		}
	}
	return r.pure(&frame{unit: p.Main, outs: map[*blueprint.CNode][]any{}}, node)
}

func date(s string) time.Time {
	d, _ := time.Parse(time.RFC3339, s)
	return d
}

func TestCards(t *testing.T) {
	rec := M{"title": "B", "n": 2}
	for _, tc := range []struct {
		card     string
		cfg, in  M
		want     []any
		settings map[string]any
	}{
		{"text.format", M{"template": M{"fr": "{a} et {b}", "en": "{a} and {b}"}}, M{"a": 1.5, "b": true}, []any{"1.5 et true"}, nil},
		{"text.join", nil, M{"list": []string{"a", "b"}, "separator": ", "}, []any{"a, b"}, nil},
		{"text.split", nil, M{"text": "a;b;c", "separator": ";"}, []any{blueprint.List{"a", "b", "c"}}, nil},
		{"text.replace", nil, M{"text": "aXbX", "old": "X", "new": "-"}, []any{"a-b-"}, nil},
		{"text.transform", M{"op": "upper"}, M{"text": "été"}, []any{"ÉTÉ"}, nil},
		{"text.transform", M{"op": "trim"}, M{"text": "  x "}, []any{"x"}, nil},
		{"text.contains", nil, M{"text": "abc", "part": "b"}, []any{true}, nil},
		{"text.equals", nil, M{"a": "x", "b": "y"}, []any{false}, nil},
		{"text.length", nil, M{"text": "été"}, []any{3.0}, nil},
		{"text.slice", nil, M{"text": "abcdef", "start": -3, "count": 2}, []any{"de"}, nil},
		{"text.repeat", nil, M{"text": "★", "count": 3}, []any{"★★★"}, nil},
		{"text.regex", M{"pattern": `(\d+)`, "op": "find"}, M{"text": "ep 12 of 30"}, []any{"12", true}, nil},
		{"text.regex", M{"pattern": `\d+`, "op": "find_all"}, M{"text": "1 2 3"}, []any{blueprint.List{"1", "2", "3"}}, nil},
		{"text.regex", M{"pattern": `^a`, "op": "match"}, M{"text": "abc"}, []any{true}, nil},
		{"text.regex", M{"pattern": `o`, "op": "replace"}, M{"text": "foo", "replacement": "0"}, []any{"f00"}, nil},
		{"number.math", M{"op": "mod"}, M{"a": 7, "b": 3}, []any{1.0}, nil},
		{"number.math", M{"op": "max"}, M{"a": 7, "b": 3}, []any{7.0}, nil},
		{"number.round", M{"op": "floor"}, M{"a": 2.7}, []any{2.0}, nil},
		{"number.compare", M{"op": "le"}, M{"a": 2, "b": 2}, []any{true}, nil},
		{"number.parse", nil, M{"text": " 3,5 "}, []any{3.5, true}, nil},
		{"number.parse", nil, M{"text": "x"}, []any{0.0, false}, nil},
		{"number.format", M{"style": "duration"}, M{"number": 754000}, []any{"12:34"}, nil},
		{"number.format", M{"style": "duration"}, M{"number": 3723000}, []any{"1:02:03"}, nil},
		{"number.format", M{"style": "fixed2"}, M{"number": 1.005}, []any{"1.00"}, nil},
		{"number.format", M{"style": "percent"}, M{"number": 0.5}, []any{"50 %"}, nil},
		{"bool.logic", M{"op": "xor"}, M{"a": true, "b": true}, []any{false}, nil},
		{"bool.not", nil, M{"a": false}, []any{true}, nil},
		{"value.select", nil, M{"condition": false, "if_true": "a", "if_false": "b"}, []any{"b"}, nil},
		{"value.is_empty", nil, M{"value": ""}, []any{true}, nil},
		{"convert.to", M{"to": "number"}, M{"value": "42"}, []any{42.0}, nil},
		{"convert.to", M{"to": "bool"}, M{"value": "oui"}, []any{true}, nil},
		{"convert.to", M{"to": "date"}, M{"value": "2026-11-08"}, []any{date("2026-11-08T00:00:00Z")}, nil},
		{"date.now", nil, nil, []any{date("2026-11-08T12:00:00Z")}, nil},
		{"date.parse", nil, M{"text": "Sun, 08 Nov 2026 10:00:00 +0000"}, []any{date("2026-11-08T10:00:00Z"), true}, nil},
		{"date.format", M{"format": "datetime"}, M{"date": "2026-11-08T10:30:00Z"}, []any{"2026-11-08 10:30"}, nil},
		{"date.add", M{"unit": "days"}, M{"date": "2026-11-08T10:30:00Z", "amount": 1}, []any{date("2026-11-09T10:30:00Z")}, nil},
		{"date.diff", M{"unit": "hours"}, M{"from": "2026-11-08T10:00:00Z", "to": "2026-11-08T13:00:00Z"}, []any{3.0}, nil},
		{"list.make", M{"count": 2, "type": "number"}, M{"item_1": 1, "item_2": 2}, []any{blueprint.List{1.0, 2.0}}, nil},
		{"list.count", nil, M{"list": []any{1, 2}}, []any{2.0}, nil},
		{"list.get", M{"type": "text"}, M{"list": []string{"a", "b"}, "index": -1}, []any{"b", true}, nil},
		{"list.get", M{"type": "text"}, M{"list": []string{"a"}, "index": 5}, []any{"", false}, nil},
		{"list.append", M{"type": "text"}, M{"list": []string{"a"}, "item": "b"}, []any{blueprint.List{"a", "b"}}, nil},
		{"list.concat", M{"type": "text"}, M{"a": []string{"a"}, "b": []string{"b"}}, []any{blueprint.List{"a", "b"}}, nil},
		{"list.slice", M{"type": "number"}, M{"list": []int{1, 2, 3, 4}, "start": 1, "count": 2}, []any{blueprint.List{2.0, 3.0}}, nil},
		{"list.reverse", M{"type": "number"}, M{"list": []int{1, 2}}, []any{blueprint.List{2.0, 1.0}}, nil},
		{"list.contains", M{"type": "text"}, M{"list": []string{"a"}, "value": "a"}, []any{true}, nil},
		{"list.filter", M{"type": "record", "field": "n", "op": "gt"}, M{"list": []any{rec, M{"n": 1}}, "value": 1},
			[]any{blueprint.List{blueprint.Rec{"title": "B", "n": 2.0}}}, nil},
		{"list.sort", M{"type": "record", "field": "n", "order": "asc"}, M{"list": []any{rec, M{"n": 1}}},
			[]any{blueprint.List{blueprint.Rec{"n": 1.0}, blueprint.Rec{"title": "B", "n": 2.0}}}, nil},
		{"record.make", M{"fields": []string{"a", "b"}}, M{"a": "x"}, []any{blueprint.Rec{"a": "x"}}, nil},
		{"record.get", M{"field": "n", "type": "number"}, M{"record": rec}, []any{2.0, true}, nil},
		{"record.get", M{"field": "z", "type": "text"}, M{"record": rec}, []any{"", false}, nil},
		{"record.set", M{"field": "n"}, M{"record": rec, "value": 3}, []any{blueprint.Rec{"title": "B", "n": 3.0}}, nil},
		{"json.parse", nil, M{"text": `{"a":[1]}`}, []any{blueprint.JSONValue{V: map[string]any{"a": []any{1.0}}}}, nil},
		{"json.get", M{"path": "a.0.b"}, M{"json": M{"a": []any{M{"b": "x"}}}}, []any{blueprint.JSONValue{V: "x"}, true}, nil},
		{"json.items", nil, M{"json": []any{1, 2}}, []any{blueprint.List{blueprint.JSONValue{V: 1.0}, blueprint.JSONValue{V: 2.0}}}, nil},
		{"json.items", nil, M{"json": M{"a": 1}}, []any{blueprint.List{blueprint.JSONValue{V: map[string]any{"a": 1.0}}}}, nil},
		{"json.text", nil, M{"json": M{"@x": "1", "#text": "t"}}, []any{"t"}, nil},
		{"text.magnet_hash", nil, M{"magnet": "magnet:?xt=urn:btih:0123456789ABCDEF0123456789ABCDEF01234567&dn=x"}, []any{"0123456789abcdef0123456789abcdef01234567", true}, nil},
		{"text.magnet_hash", nil, M{"magnet": "magnet:?xt=urn:btih:AERUKZ4JVPG66AJDIVSYJGAQ7MVTKLAQ"}, []any{"0123456789abcdef01234565849810fb2b352c10", true}, nil},
		{"text.magnet_hash", nil, M{"magnet": "https://x/?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"}, []any{"", false}, nil},
		{"text.transform", M{"op": "url"}, M{"text": "a b&c=d"}, []any{"a+b%26c%3Dd"}, nil},
		{"json.text", nil, M{"json": 12}, []any{"12"}, nil},
		{"json.text", nil, M{"json": []any{1}}, []any{""}, nil},
		{"list.unique", M{"type": "record", "field": "n"}, M{"list": []any{rec, M{"n": 2}, M{"n": "2"}}},
			[]any{blueprint.List{blueprint.Rec{"title": "B", "n": 2.0}, blueprint.Rec{"n": "2"}}}, nil},
		{"json.stringify", nil, M{"value": M{"a": 1}}, []any{`{"a":1}`}, nil},
		{"xml.parse", nil, M{"text": `<a x="1"><b>t</b><b>u</b></a>`},
			[]any{blueprint.JSONValue{V: map[string]any{"a": map[string]any{"@x": "1", "b": []any{"t", "u"}}}}}, nil},
		{"settings.get", M{"key": "n"}, nil, []any{4.0}, map[string]any{"n": 4.0}},
		{"settings.get", M{"key": "name"}, nil, []any{""}, nil},
		{"ui.text", nil, M{"text": "x"}, []any{blueprint.BlockList{{"type": "text", "text": "x"}}}, nil},
		{"ui.stat", nil, M{"label": "L", "value": "1", "tone": "ok"}, []any{blueprint.Rec{"label": "L", "value": "1", "tone": "ok"}}, nil},
		{"ui.image_asset", M{"name": "a.png"}, nil, []any{blueprint.Rec{"asset": "a.png"}}, nil},
		{"ui.action_invoke", M{"action": "go"}, M{"confirm": "Sûr ?"}, []any{blueprint.Rec{"type": "invoke", "action": "go", "confirm": "Sûr ?"}}, nil},
	} {
		got, err := eval(t, tc.card, tc.cfg, tc.in, tc.settings)
		if err != nil {
			t.Errorf("%s %v: %v", tc.card, tc.in, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s %v: %#v, want %#v", tc.card, tc.in, got, tc.want)
		}
	}
}

// What a card refuses at run time is an error of the card, which “try” catches.
func TestCardErrors(t *testing.T) {
	for _, tc := range []struct {
		card    string
		cfg, in M
	}{
		{"number.math", M{"op": "div"}, M{"a": 1, "b": 0}},
		{"text.repeat", nil, M{"text": "x", "count": 5000}},
		{"convert.to", M{"to": "number"}, M{"value": "douze"}},
		{"convert.to", M{"to": "item"}, M{"value": "../etc"}},
		{"record.get", M{"field": "n", "type": "text"}, M{"record": M{"n": 2}}},
		{"json.parse", nil, M{"text": "{"}},
		{"xml.parse", nil, M{"text": "<a>"}},
		{"ui.stat", nil, M{"label": "L", "value": "1", "tone": "pink"}},
	} {
		if _, err := eval(t, tc.card, tc.cfg, tc.in, nil); err == nil {
			t.Errorf("%s %v: accepted", tc.card, tc.in)
		} else if _, ok := caught(err); !ok {
			t.Errorf("%s: %v cannot be caught", tc.card, err)
		}
	}
}

// A secret never becomes text: not in JSON, not printed.
func TestSecretsStayHidden(t *testing.T) {
	got, err := eval(t, "secret.format", M{"template": "Bearer {k}"}, M{"k": "abc"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := got[0].(blueprint.SecretValue)
	if s.Reveal() != "Bearer abc" {
		t.Fatal(s.Reveal())
	}
	if b, err := json.Marshal(map[string]any{"x": s}); err == nil {
		t.Errorf("encoded: %s", b)
	}
	if textOf(s) != "" || strings.Contains(strings.Join([]string{s.String()}, ""), "abc") {
		t.Error("printed")
	}
	if got, _ := eval(t, "settings.get", M{"key": "key"}, nil, map[string]any{"key": "k"}); got[0].(blueprint.SecretValue).Reveal() != "k" {
		t.Error("secret setting")
	}
}
