package examples

import (
	"protoflix/server/internal/blueprint/build"
)

// Transmission does what server/modules/transmission does, as a graph: the
// magnets go to a Transmission the administrator runs, which joins the network
// and keeps its files; the server copies the finished ones. A test runs both on
// the same answers (modules/transmission).
func Transmission() *build.B {
	b := build.New()
	// The session number Transmission gives on a 409: in memory, never on disk.
	b.Var("session", "text", "session", "")
	b.Var("files", "list<record>", "run", []any{})

	// One RPC call: the session number asked again once on a 409. Gives whether it
	// went through, else the kind of refusal and why; and the answer's arguments.
	answerOut := []blueprintParam{build.P("ok", "bool"), build.P("kind", "text"), build.P("message", "text"), build.P("arguments", "json")}
	b.Func("finish", []blueprintParam{build.P("status", "number"), build.P("body", "text")}, answerOut, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("is401", "number.compare", M{"op": "eq"}, M{"a": "←entry.status", "b": 401})
		f.N("is403", "number.compare", M{"op": "eq"}, M{"a": "←entry.status", "b": 403})
		f.N("denied", "bool.logic", M{"op": "or"}, M{"a": "←is401.result", "b": "←is403.result"})
		f.N("if_denied", "flow.if", nil, M{"condition": "←denied.result"})
		f.N("ret_denied", "function.return", nil, M{"ok": false, "kind": "refused", "message": "Transmission refuse cet identifiant ou ce mot de passe, ou cette adresse.", "arguments": M{}})
		f.N("is200", "number.compare", M{"op": "eq"}, M{"a": "←entry.status", "b": 200})
		f.N("if200", "flow.if", nil, M{"condition": "←is200.result"})
		f.N("code", "number.format", M{"style": "plain"}, M{"number": "←entry.status"})
		f.N("http", "text.format", M{"template": "Transmission a répondu HTTP {code}."}, M{"code": "←code.text"})
		f.N("ret_http", "function.return", nil, M{"ok": false, "kind": "unavailable", "message": "←http.text", "arguments": M{}})
		f.N("try", "flow.try", nil, nil)
		f.N("doc", "json.parse", nil, M{"text": "←entry.body"})
		f.N("result_j", "json.get", M{"path": "result"}, M{"json": "←doc.json"})
		f.N("result", "json.text", nil, M{"json": "←result_j.json"})
		f.N("success", "text.equals", nil, M{"a": "←result.text", "b": "success"})
		f.N("if_success", "flow.if", nil, M{"condition": "←success.result"})
		f.N("args", "json.get", M{"path": "arguments"}, M{"json": "←doc.json"})
		f.N("ret_ok", "function.return", nil, M{"ok": true, "kind": "", "message": "", "arguments": "←args.json"})
		f.N("short", "text.slice", nil, M{"text": "←result.text", "start": 0, "count": 200})
		f.N("why", "text.format", M{"template": "Transmission refuse : {why}"}, M{"why": "←short.text"})
		f.N("ret_refused", "function.return", nil, M{"ok": false, "kind": "refused", "message": "←why.text", "arguments": M{}})
		f.N("ret_unreadable", "function.return", nil, M{"ok": false, "kind": "unavailable", "message": "réponse illisible de Transmission", "arguments": M{}})
		f.Then("entry", "if_denied.true", "ret_denied")
		f.Then("if_denied.false", "if200.false", "ret_http")
		f.Then("if200.true", "try.body", "if_success.true", "ret_ok")
		f.Then("if_success.false", "ret_refused")
		f.Then("try.catch", "ret_unreadable")
	})

	b.Func("rpc", []blueprintParam{build.P("body", "text")}, answerOut, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("url", "settings.get", M{"key": "url"}, nil)
		f.N("url_trim", "text.transform", M{"op": "trim"}, M{"text": "←url.value"})
		f.N("no_url", "value.is_empty", nil, M{"value": "←url_trim.text"})
		f.N("if_url", "flow.if", nil, M{"condition": "←no_url.result"})
		f.N("ret_no_url", "function.return", nil, M{"ok": false, "kind": "refused", "message": "Adresse de Transmission non réglée.", "arguments": M{}})
		// A Basic sign-in only when there is a user: an empty header is not sent.
		f.N("user", "settings.get", M{"key": "username"}, nil)
		f.N("password", "settings.get", M{"key": "password"}, nil)
		f.N("pair", "secret.format", M{"template": "{u}:{p}"}, M{"u": "←user.value", "p": "←password.value"})
		f.N("b64", "secret.encode", M{"op": "base64"}, M{"secret": "←pair.secret"})
		f.N("basic", "secret.format", M{"template": "Basic {b}"}, M{"b": "←b64.secret"})
		f.N("no_user", "value.is_empty", nil, M{"value": "←user.value"})
		f.N("has_user", "bool.not", nil, M{"a": "←no_user.result"})
		f.N("auth", "secret.if", nil, M{"condition": "←has_user.result", "secret": "←basic.secret"})
		f.N("session", "var.get", M{"name": "session"}, nil)
		ask := func(id string) {
			f.N(id, "http.request", M{"method": "POST", "setting": "url", "path": "/transmission/rpc", "headers": []string{"Content-Type", "X-Transmission-Session-Id", "Authorization"}},
				M{"header_1": "application/json", "header_2": "←session.value", "header_3": "←auth.secret", "body": "←entry.body"})
		}
		f.N("try", "flow.try", nil, nil)
		ask("first")
		f.N("is409", "number.compare", M{"op": "eq"}, M{"a": "←first.status", "b": 409})
		f.N("if409", "flow.if", nil, M{"condition": "←is409.result"})
		f.N("headers", "convert.to", M{"to": "json"}, M{"value": "←first.headers"})
		f.N("given_j", "json.get", M{"path": "x-transmission-session-id"}, M{"json": "←headers.value"})
		f.N("given", "json.text", nil, M{"json": "←given_j.json"})
		f.N("keep", "var.set", M{"name": "session"}, M{"value": "←given.text"})
		ask("second")
		f.N("end_first", "function.call", M{"function": "finish"}, M{"status": "←first.status", "body": "←first.body"})
		f.N("ret_first", "function.return", nil, M{"ok": "←end_first.ok", "kind": "←end_first.kind", "message": "←end_first.message", "arguments": "←end_first.arguments"})
		f.N("end_second", "function.call", M{"function": "finish"}, M{"status": "←second.status", "body": "←second.body"})
		f.N("ret_second", "function.return", nil, M{"ok": "←end_second.ok", "kind": "←end_second.kind", "message": "←end_second.message", "arguments": "←end_second.arguments"})
		f.N("why", "text.format", M{"template": "Transmission est injoignable : {e}"}, M{"e": "←try.error"})
		f.N("ret_down", "function.return", nil, M{"ok": false, "kind": "unavailable", "message": "←why.text", "arguments": M{}})
		f.Then("entry", "if_url.true", "ret_no_url")
		f.Then("if_url.false", "try.body", "first", "if409.true", "keep", "second", "end_second", "ret_second")
		f.Then("if409.false", "end_first", "ret_first")
		f.Then("try.catch", "ret_down")
	})

	// Where a torrent stands; its files once everything is on disk, in its place.
	b.Func("status", []blueprintParam{build.P("ref", "text")}, []blueprintParam{
		build.P("ok", "bool"), build.P("kind", "text"), build.P("message", "text"), build.P("missing", "bool"), build.P("name", "text"),
		build.P("size", "number"), build.P("ratio", "number"), build.P("peers", "number"), build.P("rate", "number"), build.P("done", "bool"),
		build.P("files", "list<record>"),
	}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("ids", "list.make", M{"count": 1, "type": "text"}, M{"item_1": "←entry.ref"})
		f.N("fields", "list.make", M{"count": 11, "type": "text"}, M{"item_1": "name", "item_2": "sizeWhenDone", "item_3": "percentDone", "item_4": "leftUntilDone",
			"item_5": "metadataPercentComplete", "item_6": "rateDownload", "item_7": "peersSendingToUs", "item_8": "status", "item_9": "error", "item_10": "errorString", "item_11": "files"})
		f.N("args", "record.make", M{"fields": []string{"ids", "fields"}}, M{"ids": "←ids.list", "fields": "←fields.list"})
		f.N("req", "record.make", M{"fields": []string{"method", "arguments"}}, M{"method": "torrent-get", "arguments": "←args.record"})
		f.N("body", "json.stringify", nil, M{"value": "←req.record"})
		f.N("call", "function.call", M{"function": "rpc"}, M{"body": "←body.text"})
		f.N("if_ok", "flow.if", nil, M{"condition": "←call.ok"})
		f.N("ret_fail", "function.return", nil, M{"ok": false, "kind": "←call.kind", "message": "←call.message", "missing": false, "name": "", "size": 0, "ratio": 0, "peers": 0, "rate": 0, "done": false, "files": []any{}})
		f.N("torrents_j", "json.get", M{"path": "torrents"}, M{"json": "←call.arguments"})
		f.N("torrents", "json.items", nil, M{"json": "←torrents_j.json"})
		f.N("none", "value.is_empty", nil, M{"value": "←torrents.list"})
		f.N("if_none", "flow.if", nil, M{"condition": "←none.result"})
		f.N("ret_missing", "function.return", nil, M{"ok": true, "kind": "", "message": "", "missing": true, "name": "", "size": 0, "ratio": 0, "peers": 0, "rate": 0, "done": false, "files": []any{}})
		f.N("t", "list.get", M{"type": "json"}, M{"list": "←torrents.list", "index": 0})
		num := func(id, path string) {
			f.N(id+"_j", "json.get", M{"path": path}, M{"json": "←t.item"})
			f.N(id+"_t", "json.text", nil, M{"json": "←" + id + "_j.json"})
			f.N(id, "number.parse", nil, M{"text": "←" + id + "_t.text"})
		}
		num("size", "sizeWhenDone")
		num("done", "percentDone")
		num("left", "leftUntilDone")
		num("meta", "metadataPercentComplete")
		num("rate", "rateDownload")
		num("peers", "peersSendingToUs")
		num("state", "status")
		num("error", "error")
		f.N("name_j", "json.get", M{"path": "name"}, M{"json": "←t.item"})
		f.N("name", "json.text", nil, M{"json": "←name_j.json"})
		// 3 is a local error, such as a full disk; 1 and 2 are the tracker's, and pass.
		f.N("is_error", "number.compare", M{"op": "eq"}, M{"a": "←error.number", "b": 3})
		f.N("if_error", "flow.if", nil, M{"condition": "←is_error.result"})
		f.N("error_s_j", "json.get", M{"path": "errorString"}, M{"json": "←t.item"})
		f.N("error_s", "json.text", nil, M{"json": "←error_s_j.json"})
		f.N("error_why", "text.format", M{"template": "Transmission signale une erreur sur ce torrent : {e}"}, M{"e": "←error_s.text"})
		f.N("ret_error", "function.return", nil, M{"ok": false, "kind": "refused", "message": "←error_why.text", "missing": false, "name": "", "size": 0, "ratio": 0, "peers": 0, "rate": 0, "done": false, "files": []any{}})
		// 1 and 2: waiting for a check, or checking. The files are not proved whole yet.
		f.N("c_meta", "number.compare", M{"op": "lt"}, M{"a": "←meta.number", "b": 1})
		f.N("c_left", "number.compare", M{"op": "gt"}, M{"a": "←left.number", "b": 0})
		f.N("c_done", "number.compare", M{"op": "lt"}, M{"a": "←done.number", "b": 1})
		f.N("c_s1", "number.compare", M{"op": "eq"}, M{"a": "←state.number", "b": 1})
		f.N("c_s2", "number.compare", M{"op": "eq"}, M{"a": "←state.number", "b": 2})
		f.N("o1", "bool.logic", M{"op": "or"}, M{"a": "←c_meta.result", "b": "←c_left.result"})
		f.N("o2", "bool.logic", M{"op": "or"}, M{"a": "←o1.result", "b": "←c_done.result"})
		f.N("o3", "bool.logic", M{"op": "or"}, M{"a": "←o2.result", "b": "←c_s1.result"})
		f.N("pending", "bool.logic", M{"op": "or"}, M{"a": "←o3.result", "b": "←c_s2.result"})
		f.N("if_pending", "flow.if", nil, M{"condition": "←pending.result"})
		f.N("ret_pending", "function.return", nil, M{"ok": true, "kind": "", "message": "", "files": []any{}, "missing": false, "name": "←name.text", "size": "←size.number", "ratio": "←done.number",
			"peers": "←peers.number", "rate": "←rate.number", "done": false})
		// A file left out of this torrent is not on the disk.
		f.N("clear", "var.set", M{"name": "files"}, M{"value": "←empty.list"})
		f.N("empty", "list.make", M{"count": 0, "type": "record"}, nil)
		f.N("files_j", "json.get", M{"path": "files"}, M{"json": "←t.item"})
		f.N("files", "json.items", nil, M{"json": "←files_j.json"})
		f.N("each", "flow.for_each", M{"type": "json"}, M{"list": "←files.list"})
		f.N("f_len_j", "json.get", M{"path": "length"}, M{"json": "←each.item"})
		f.N("f_len_t", "json.text", nil, M{"json": "←f_len_j.json"})
		f.N("f_len", "number.parse", nil, M{"text": "←f_len_t.text"})
		f.N("f_got_j", "json.get", M{"path": "bytesCompleted"}, M{"json": "←each.item"})
		f.N("f_got_t", "json.text", nil, M{"json": "←f_got_j.json"})
		f.N("f_got", "number.parse", nil, M{"text": "←f_got_t.text"})
		f.N("whole", "number.compare", M{"op": "ge"}, M{"a": "←f_got.number", "b": "←f_len.number"})
		f.N("if_whole", "flow.if", nil, M{"condition": "←whole.result"})
		f.N("f_name_j", "json.get", M{"path": "name"}, M{"json": "←each.item"})
		f.N("f_name", "json.text", nil, M{"json": "←f_name_j.json"})
		f.N("file", "record.make", M{"fields": []string{"path", "size"}}, M{"path": "←f_name.text", "size": "←f_len.number"})
		f.N("so_far", "var.get", M{"name": "files"}, nil)
		f.N("more", "list.append", M{"type": "record"}, M{"list": "←so_far.value", "item": "←file.record"})
		f.N("add", "var.set", M{"name": "files"}, M{"value": "←more.list"})
		f.N("all", "var.get", M{"name": "files"}, nil)
		f.N("ret_done", "function.return", nil, M{"ok": true, "kind": "", "message": "", "missing": false, "name": "←name.text", "size": "←size.number", "ratio": "←done.number",
			"peers": "←peers.number", "rate": "←rate.number", "done": true, "files": "←all.value"})
		f.Then("entry", "call", "if_ok.false", "ret_fail")
		f.Then("if_ok.true", "if_none.true", "ret_missing")
		f.Then("if_none.false", "if_error.true", "ret_error")
		f.Then("if_error.false", "if_pending.true", "ret_pending")
		f.Then("if_pending.false", "clear", "each.body", "if_whole.true", "add")
		f.Then("each.done", "ret_done")
	})

	// A magnet goes to the client; a torrent it already holds comes back as it is.
	b.N("ev_add", "event.transfer_add", nil, nil)
	b.N("hash", "text.magnet_hash", nil, M{"magnet": "←ev_add.magnet"})
	b.N("if_hash", "flow.if", nil, M{"condition": "←hash.ok"})
	b.N("no_hash", "return.refusal", M{"kind": "refused"}, M{"message": "ce lien magnet n'a pas d'empreinte btih"})
	b.N("a_args", "record.make", M{"fields": []string{"filename"}}, M{"filename": "←ev_add.magnet"})
	b.N("a_req", "record.make", M{"fields": []string{"method", "arguments"}}, M{"method": "torrent-add", "arguments": "←a_args.record"})
	b.N("a_body", "json.stringify", nil, M{"value": "←a_req.record"})
	b.N("a_call", "function.call", M{"function": "rpc"}, M{"body": "←a_body.text"})
	b.N("if_added", "flow.if", nil, M{"condition": "←a_call.ok"})
	b.N("a_refused", "return.refusal", nil, M{"message": "←a_call.message", "kind": "←a_call.kind"})
	b.N("a_status", "function.call", M{"function": "status"}, M{"ref": "←hash.hash"})
	b.N("if_a_ok", "flow.if", nil, M{"condition": "←a_status.ok"})
	b.N("a_failed", "return.refusal", nil, M{"message": "←a_status.message", "kind": "←a_status.kind"})
	b.N("a_ret", "return.transfer", nil, M{"ref": "←hash.hash", "name": "←a_status.name", "size": "←a_status.size", "ratio": "←a_status.ratio",
		"peers": "←a_status.peers", "rate": "←a_status.rate", "missing": "←a_status.missing", "done": "←a_status.done", "files": "←a_status.files"})
	b.Then("ev_add", "if_hash.false", "no_hash")
	b.Then("if_hash.true", "a_call", "if_added.false", "a_refused")
	b.Then("if_added.true", "a_status", "if_a_ok.false", "a_failed")
	b.Then("if_a_ok.true", "a_ret")

	b.N("ev_status", "event.transfer_status", nil, nil)
	b.N("s_status", "function.call", M{"function": "status"}, M{"ref": "←ev_status.ref"})
	b.N("if_s_ok", "flow.if", nil, M{"condition": "←s_status.ok"})
	b.N("s_failed", "return.refusal", nil, M{"message": "←s_status.message", "kind": "←s_status.kind"})
	b.N("s_ret", "return.transfer", nil, M{"ref": "←ev_status.ref", "name": "←s_status.name", "size": "←s_status.size", "ratio": "←s_status.ratio",
		"peers": "←s_status.peers", "rate": "←s_status.rate", "missing": "←s_status.missing", "done": "←s_status.done", "files": "←s_status.files"})
	b.Then("ev_status", "s_status", "if_s_ok.false", "s_failed")
	b.Then("if_s_ok.true", "s_ret")

	// The check asks for the session: a wrong address or password shows at once.
	// Setup, even unreachable: a client switched off says nothing of this module.
	b.N("ev_check", "event.check", nil, nil)
	b.N("c_fields", "list.make", M{"count": 1, "type": "text"}, M{"item_1": "version"})
	b.N("c_args", "record.make", M{"fields": []string{"fields"}}, M{"fields": "←c_fields.list"})
	b.N("c_req", "record.make", M{"fields": []string{"method", "arguments"}}, M{"method": "session-get", "arguments": "←c_args.record"})
	b.N("c_body", "json.stringify", nil, M{"value": "←c_req.record"})
	b.N("c_call", "function.call", M{"function": "rpc"}, M{"body": "←c_body.text"})
	b.N("if_c_ok", "flow.if", nil, M{"condition": "←c_call.ok"})
	b.N("c_ok", "return.check", M{"state": "ok"}, nil)
	b.N("c_setup", "return.check", M{"state": "setup_needed"}, M{"message": "←c_call.message"})
	b.Then("ev_check", "c_call", "if_c_ok.true", "c_ok")
	b.Then("if_c_ok.false", "c_setup")
	return b
}
