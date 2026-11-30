package examples

import (
	"protoflix/server/internal/blueprint/build"
)

// Torznab does what server/modules/torznab does, as a graph: the search of the
// downloads page through the Torznab indexers the administrator adds himself
// (Jackett, Prowlarr), and their check. ProtoFlix supplies and suggests none.
// A test runs both on the same answers (modules/torznab).
func Torznab() *build.B {
	b := build.New()
	b.Var("found", "list<record>", "run", []any{})
	b.Var("failed", "list<text>", "run", []any{})
	b.Var("out", "list<record>", "run", []any{})
	b.Var("magnet", "text", "run", "")
	b.Var("seeders", "number", "run", 0)
	b.Var("size", "number", "run", 0)

	// The name shown for an indexer: its host, as the module in Go writes it.
	b.Func("name_of", []blueprintParam{build.P("address", "text")}, []blueprintParam{build.P("name", "text")}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("host", "text.regex", M{"pattern": `^[A-Za-z][A-Za-z0-9+.-]*://(?:[^@/?#]*@)?([^/?#]+)`, "op": "find"}, M{"text": "←entry.address"})
		f.N("name", "value.select", M{"type": "text"}, M{"condition": "←host.ok", "if_true": "←host.found", "if_false": "indexeur"})
		f.N("ret", "function.return", nil, M{"name": "←name.value"})
		f.Then("entry", "ret")
	})

	// A magnet the rest of the server accepts (indexsearch.ValidMagnet).
	b.Func("is_magnet", []blueprintParam{build.P("text", "text")}, []blueprintParam{build.P("ok", "bool")}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("start", "text.regex", M{"pattern": `^magnet:\?`, "op": "match"}, M{"text": "←entry.text"})
		f.N("hash", "text.contains", nil, M{"text": "←entry.text", "part": "xt=urn:btih:"})
		f.N("len", "text.length", nil, M{"text": "←entry.text"})
		f.N("short", "number.compare", M{"op": "le"}, M{"a": "←len.length", "b": 8192})
		f.N("both", "bool.logic", M{"op": "and"}, M{"a": "←start.result", "b": "←hash.result"})
		f.N("all", "bool.logic", M{"op": "and"}, M{"a": "←both.result", "b": "←short.result"})
		f.N("ret", "function.return", nil, M{"ok": "←all.result"})
		f.Then("entry", "ret")
	})

	// An indexer's answer: a 200, and not a refusal (which comes with a 200, as a
	// document of its own). Gives the document.
	b.Func("answer", []blueprintParam{build.P("status", "number"), build.P("body", "text")}, []blueprintParam{build.P("doc", "json")}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("is200", "number.compare", M{"op": "eq"}, M{"a": "←entry.status", "b": 200})
		f.N("if200", "flow.if", nil, M{"condition": "←is200.result"})
		f.N("code", "number.format", M{"style": "integer"}, M{"number": "←entry.status"})
		f.N("http", "text.format", M{"template": "réponse HTTP {code}"}, M{"code": "←code.text"})
		f.N("bad", "flow.fail", nil, M{"message": "←http.text"})
		f.N("doc", "xml.parse", nil, M{"text": "←entry.body"})
		f.N("error", "json.get", M{"path": "error"}, M{"json": "←doc.json"})
		f.N("if_error", "flow.if", nil, M{"condition": "←error.ok"})
		f.N("desc", "json.get", M{"path": "error.@description"}, M{"json": "←doc.json"})
		f.N("desc_text", "json.text", nil, M{"json": "←desc.json"})
		f.N("refusal", "text.format", M{"template": "refus : {why}"}, M{"why": "←desc_text.text"})
		f.N("refused", "flow.fail", nil, M{"message": "←refusal.text"})
		f.N("ret", "function.return", nil, M{"doc": "←doc.json"})
		f.Then("entry", "if200.false", "bad")
		f.Then("if200.true", "if_error.true", "refused")
		f.Then("if_error.false", "ret")
	})

	// A feed's results: what has no magnet is left out, nothing here fetches a file.
	b.Func("read", []blueprintParam{build.P("doc", "json"), build.P("source", "text")}, []blueprintParam{build.P("results", "list<record>")}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("clear", "var.set", M{"name": "out"}, M{"value": "←none.list"})
		f.N("none", "list.make", M{"count": 0, "type": "record"}, nil)
		f.N("items_json", "json.get", M{"path": "rss.channel.item"}, M{"json": "←entry.doc"})
		f.N("items", "json.items", nil, M{"json": "←items_json.json"})
		f.N("each", "flow.for_each", M{"type": "json"}, M{"list": "←items.list"})

		get := func(id, path string) {
			f.N(id+"_j", "json.get", M{"path": path}, M{"json": "←each.item"})
			f.N(id, "json.text", nil, M{"json": "←" + id + "_j.json"})
		}
		get("title", "title")
		get("size_t", "size")
		get("len_t", "enclosure.@length")
		get("enc_url", "enclosure.@url")
		get("link", "link")
		get("guid", "guid")
		f.N("size_n", "number.parse", nil, M{"text": "←size_t.text"})
		f.N("len_n", "number.parse", nil, M{"text": "←len_t.text"})
		f.N("has_size", "number.compare", M{"op": "ne"}, M{"a": "←size_n.number", "b": 0})
		f.N("base_size", "value.select", M{"type": "number"}, M{"condition": "←has_size.result", "if_true": "←size_n.number", "if_false": "←len_n.number"})
		f.N("set_size", "var.set", M{"name": "size"}, M{"value": "←base_size.value"})
		f.N("set_magnet", "var.set", M{"name": "magnet"}, M{"value": ""})
		f.N("set_seeders", "var.set", M{"name": "seeders"}, M{"value": 0})

		// The Torznab attributes: the magnet, the seeders, the size if none yet.
		f.N("attrs_j", "json.get", M{"path": "attr"}, M{"json": "←each.item"})
		f.N("attrs", "json.items", nil, M{"json": "←attrs_j.json"})
		f.N("attr", "flow.for_each", M{"type": "json"}, M{"list": "←attrs.list"})
		f.N("name_j", "json.get", M{"path": "@name"}, M{"json": "←attr.item"})
		f.N("name", "json.text", nil, M{"json": "←name_j.json"})
		f.N("value_j", "json.get", M{"path": "@value"}, M{"json": "←attr.item"})
		f.N("value", "json.text", nil, M{"json": "←value_j.json"})
		f.N("which", "flow.switch", M{"cases": []string{"magneturl", "seeders", "size"}}, M{"value": "←name.text"})
		f.N("a_magnet", "var.set", M{"name": "magnet"}, M{"value": "←value.text"})
		f.N("value_n", "number.parse", nil, M{"text": "←value.text"})
		f.N("a_seeders", "var.set", M{"name": "seeders"}, M{"value": "←value_n.number"})
		f.N("cur_size", "var.get", M{"name": "size"}, nil)
		f.N("no_size", "number.compare", M{"op": "eq"}, M{"a": "←cur_size.value", "b": 0})
		f.N("if_no_size", "flow.if", nil, M{"condition": "←no_size.result"})
		f.N("a_size", "var.set", M{"name": "size"}, M{"value": "←value_n.number"})

		// The magnet: the attribute, the link, the guid or the enclosure, the first valid.
		f.N("magnet", "var.get", M{"name": "magnet"}, nil)
		pick := func(id, cand, prev string) {
			f.N(id+"_ok", "function.call", M{"function": "is_magnet"}, M{"text": cand})
			f.N(id, "value.select", M{"type": "text"}, M{"condition": "←" + id + "_ok.ok", "if_true": cand, "if_false": prev})
		}
		pick("p4", "←enc_url.text", "")
		pick("p3", "←guid.text", "←p4.value")
		pick("p2", "←link.text", "←p3.value")
		pick("p1", "←magnet.value", "←p2.value")
		f.N("valid", "function.call", M{"function": "is_magnet"}, M{"text": "←p1.value"})
		f.N("if_valid", "flow.if", nil, M{"condition": "←valid.ok"})
		f.N("size", "var.get", M{"name": "size"}, nil)
		f.N("seeders", "var.get", M{"name": "seeders"}, nil)
		f.N("result", "record.make", M{"fields": []string{"title", "size", "seeders", "magnet", "source"}},
			M{"title": "←title.text", "size": "←size.value", "seeders": "←seeders.value", "magnet": "←p1.value", "source": "←entry.source"})
		f.N("out", "var.get", M{"name": "out"}, nil)
		f.N("more", "list.append", M{"type": "record"}, M{"list": "←out.value", "item": "←result.record"})
		f.N("keep", "var.set", M{"name": "out"}, M{"value": "←more.list"})
		f.N("ret", "function.return", nil, M{"results": "←out.value"})

		f.Then("entry", "clear", "each.body", "set_size", "set_magnet", "set_seeders", "attr.body", "which.case_1", "a_magnet")
		f.Then("which.case_2", "a_seeders")
		f.Then("which.case_3", "if_no_size.true", "a_size")
		f.Then("attr.done", "p4_ok", "p3_ok", "p2_ok", "p1_ok", "valid", "if_valid.true", "keep")
		f.Then("each.done", "ret")
	})

	// The addresses the administrator set, in order.
	b.N("indexers", "settings.get", M{"key": "indexers"}, nil)
	b.N("key", "settings.get", M{"key": "api_key"}, nil)
	b.N("addresses", "text.regex", M{"pattern": `\S+`, "op": "find_all"}, M{"text": "←indexers.value"})

	// The search: each indexer in turn answers for itself; the results without
	// duplicates, the most seeded first, 100 at most.
	b.N("ev_search", "event.search", nil, nil)
	b.N("each", "flow.for_each", M{"type": "text"}, M{"list": "←addresses.list"})
	b.N("name", "function.call", M{"function": "name_of"}, M{"address": "←each.item"})
	b.N("try", "flow.try", nil, nil)
	b.N("ask", "http.request", M{"method": "GET", "setting": "indexers", "path": "?t=search&q={q}", "secret_params": []string{"apikey"}},
		M{"q": "←ev_search.query", "address": "←each.item", "param_1": "←key.value"})
	b.N("answer", "function.call", M{"function": "answer"}, M{"status": "←ask.status", "body": "←ask.body"})
	b.N("read", "function.call", M{"function": "read"}, M{"doc": "←answer.doc", "source": "←name.name"})
	b.N("found", "var.get", M{"name": "found"}, nil)
	b.N("all", "list.concat", M{"type": "record"}, M{"a": "←found.value", "b": "←read.results"})
	b.N("keep", "var.set", M{"name": "found"}, M{"value": "←all.list"})
	b.N("failed", "var.get", M{"name": "failed"}, nil)
	b.N("more_failed", "list.append", M{"type": "text"}, M{"list": "←failed.value", "item": "←name.name"})
	b.N("keep_failed", "var.set", M{"name": "failed"}, M{"value": "←more_failed.list"})
	b.N("unique", "list.unique", M{"field": "magnet", "type": "record"}, M{"list": "←found.value"})
	b.N("sorted", "list.sort", M{"field": "seeders", "type": "record", "order": "desc"}, M{"list": "←unique.list"})
	b.N("top", "list.slice", M{"type": "record"}, M{"list": "←sorted.list", "start": 0, "count": 100})
	b.N("ret", "return.results", nil, M{"results": "←top.list", "failed": "←failed.value"})
	b.Then("ev_search", "each.body", "name", "try.body", "ask", "answer", "read", "keep")
	b.Then("try.catch", "keep_failed")
	b.Then("each.done", "ret")

	// The check: each indexer says what it can do, which any Torznab indexer answers.
	// An indexer down says nothing of this module: setup, never an error.
	b.N("ev_check", "event.check", nil, nil)
	b.N("none", "value.is_empty", nil, M{"value": "←addresses.list"})
	b.N("if_none", "flow.if", nil, M{"condition": "←none.result"})
	b.N("setup", "return.check", M{"state": "setup_needed"}, M{"message": "Aucun indexeur ajouté."})
	b.N("c_each", "flow.for_each", M{"type": "text"}, M{"list": "←addresses.list"})
	b.N("c_try", "flow.try", nil, nil)
	b.N("caps", "http.request", M{"method": "GET", "setting": "indexers", "path": "?t=caps", "secret_params": []string{"apikey"}},
		M{"address": "←c_each.item", "param_1": "←key.value"})
	b.N("c_answer", "function.call", M{"function": "answer"}, M{"status": "←caps.status", "body": "←caps.body"})
	b.N("c_name", "function.call", M{"function": "name_of"}, M{"address": "←c_each.item"})
	b.N("c_why", "text.format", M{"template": "{name} : {error}"}, M{"name": "←c_name.name", "error": "←c_try.error"})
	b.N("c_down", "return.check", M{"state": "setup_needed"}, M{"message": "←c_why.text"})
	b.N("c_ok", "return.check", M{"state": "ok"}, nil)
	b.Then("ev_check", "if_none.true", "setup")
	b.Then("if_none.false", "c_each.body", "c_try.body", "caps", "c_answer")
	b.Then("c_try.catch", "c_name", "c_down")
	b.Then("c_each.done", "c_ok")
	return b
}
