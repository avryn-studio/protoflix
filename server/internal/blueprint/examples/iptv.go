package examples

import (
	"protoflix/server/internal/blueprint/build"
)

// IPTV does what the playlists of server/internal/livetv do, as a graph: the
// channels of an M3U list the administrator names, read by the server's own
// parser, and the guide it names; the server stores them, reads the guide,
// checks every stream before opening it and repackages it itself. Unlike the
// playlists built in, it may keep only some groups of channels. A test compares
// it with a playlist of the same list (internal/livetv).
func IPTV() *build.B {
	b := build.New()
	b.Var("kept", "list<record>", "run", []any{})

	// The list, read: or why not.
	b.Func("read", nil, []blueprintParam{build.P("ok", "bool"), build.P("message", "text"), build.P("channels", "list<record>"), build.P("guide_url", "text")}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("try", "flow.try", nil, nil)
		f.N("get", "http.request", M{"method": "GET", "setting": "playlist", "headers": []string{"Accept"}}, M{"header_1": "*/*"})
		f.N("is200", "number.compare", M{"op": "eq"}, M{"a": "←get.status", "b": 200})
		f.N("if200", "flow.if", nil, M{"condition": "←is200.result"})
		f.N("code", "number.format", M{"style": "plain"}, M{"number": "←get.status"})
		f.N("why", "text.format", M{"template": "la liste M3U répond HTTP {c}"}, M{"c": "←code.text"})
		f.N("ret_http", "function.return", nil, M{"ok": false, "message": "←why.text", "channels": []any{}, "guide_url": ""})
		f.N("parse", "m3u.parse", nil, M{"text": "←get.body"})
		f.N("ret_ok", "function.return", nil, M{"ok": true, "message": "", "channels": "←parse.channels", "guide_url": "←parse.guide_url"})
		f.N("down", "text.format", M{"template": "la liste M3U ne répond pas : {e}"}, M{"e": "←try.error"})
		f.N("ret_down", "function.return", nil, M{"ok": false, "message": "←down.text", "channels": []any{}, "guide_url": ""})
		f.Then("entry", "try.body", "get", "if200.false", "ret_http")
		f.Then("if200.true", "ret_ok")
		f.Then("try.catch", "ret_down")
	})

	b.N("ev", "event.tv_channels", nil, nil)
	b.N("read", "function.call", M{"function": "read"}, nil)
	b.N("if_read", "flow.if", nil, M{"condition": "←read.ok"})
	b.N("failed", "return.refusal", M{"kind": "unavailable"}, M{"message": "←read.message"})
	// Only some groups, when the administrator names them.
	b.N("groups_set", "settings.get", M{"key": "groups"}, nil)
	b.N("groups_all", "text.split", nil, M{"text": "←groups_set.value", "separator": ","})
	b.N("groups", "list.filter", M{"type": "text", "op": "not_empty"}, M{"list": "←groups_trimmed.value"})
	b.Var("trimmed", "list<text>", "run", []any{})
	b.N("groups_trimmed", "var.get", M{"name": "trimmed"}, nil)
	b.N("t_each", "flow.for_each", M{"type": "text"}, M{"list": "←groups_all.list"})
	b.N("t_one", "text.transform", M{"op": "trim"}, M{"text": "←t_each.item"})
	b.N("t_lower", "text.transform", M{"op": "lower"}, M{"text": "←t_one.text"})
	b.N("t_so_far", "var.get", M{"name": "trimmed"}, nil)
	b.N("t_more", "list.append", M{"type": "text"}, M{"list": "←t_so_far.value", "item": "←t_lower.text"})
	b.N("t_add", "var.set", M{"name": "trimmed"}, M{"value": "←t_more.list"})
	b.N("all", "value.is_empty", nil, M{"value": "←groups.list"})
	b.N("if_all", "flow.if", nil, M{"condition": "←all.result"})
	b.N("each", "flow.for_each", M{"type": "record"}, M{"list": "←read.channels"})
	b.N("group", "record.get", M{"field": "group", "type": "text"}, M{"record": "←each.item"})
	b.N("group_lower", "text.transform", M{"op": "lower"}, M{"text": "←group.value"})
	b.N("wanted", "list.contains", M{"type": "text"}, M{"list": "←groups.list", "value": "←group_lower.text"})
	b.N("if_wanted", "flow.if", nil, M{"condition": "←wanted.result"})
	b.N("so_far", "var.get", M{"name": "kept"}, nil)
	b.N("more", "list.append", M{"type": "record"}, M{"list": "←so_far.value", "item": "←each.item"})
	b.N("add", "var.set", M{"name": "kept"}, M{"value": "←more.list"})
	b.N("kept", "var.get", M{"name": "kept"}, nil)
	// The guide: the one set, else the one the list names.
	b.N("guide_set", "settings.get", M{"key": "guide"}, nil)
	b.N("guide_trim", "text.transform", M{"op": "trim"}, M{"text": "←guide_set.value"})
	b.N("guide_none", "value.is_empty", nil, M{"value": "←guide_trim.text"})
	b.N("guide", "value.select", M{"type": "text"}, M{"condition": "←guide_none.result", "if_true": "←read.guide_url", "if_false": "←guide_trim.text"})
	b.N("ret_all", "return.tv_channels", nil, M{"channels": "←read.channels", "guide_url": "←guide.value"})
	b.N("ret_some", "return.tv_channels", nil, M{"channels": "←kept.value", "guide_url": "←guide.value"})
	b.Then("ev", "read", "if_read.false", "failed")
	b.Then("if_read.true", "t_each.body", "t_add")
	b.Then("t_each.done", "if_all.true", "ret_all")
	b.Then("if_all.false", "each.body", "if_wanted.true", "add")
	b.Then("each.done", "ret_some")

	// The check: the list answers, and holds channels.
	b.N("ev_check", "event.check", nil, nil)
	b.N("c_read", "function.call", M{"function": "read"}, nil)
	b.N("if_c", "flow.if", nil, M{"condition": "←c_read.ok"})
	b.N("c_bad", "return.check", M{"state": "setup_needed"}, M{"message": "←c_read.message"})
	b.N("c_none", "value.is_empty", nil, M{"value": "←c_read.channels"})
	b.N("if_c_none", "flow.if", nil, M{"condition": "←c_none.result"})
	b.N("c_empty", "return.check", M{"state": "setup_needed"}, M{"message": "la liste ne contient aucune chaîne lisible (flux http ou https)"})
	b.N("c_ok", "return.check", M{"state": "ok"}, nil)
	b.Then("ev_check", "c_read", "if_c.false", "c_bad")
	b.Then("if_c.true", "if_c_none.true", "c_empty")
	b.Then("if_c_none.false", "c_ok")
	return b
}
