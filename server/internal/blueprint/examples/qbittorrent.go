package examples

import (
	"protoflix/server/internal/blueprint/build"
)

// QBittorrent does what server/modules/qbittorrent does, as a graph: the magnets
// go to a qBittorrent the administrator runs, through its WebUI API, signed in
// with a session cookie kept in memory and asked again when it expires. A test
// runs both on the same answers (modules/qbittorrent).
func QBittorrent() *build.B {
	b := build.New()
	// The cookie qBittorrent gives at sign-in: in memory, never on disk.
	b.Var("cookie", "text", "session", "")
	b.Var("files", "list<record>", "run", []any{})

	failure := []blueprintParam{build.P("ok", "bool"), build.P("kind", "text"), build.P("message", "text")}
	fail := func(kind, message string) M { return M{"ok": false, "kind": kind, "message": message} }

	// The address, without its last slash, and whether it is set.
	b.Func("base", nil, []blueprintParam{build.P("url", "text"), build.P("set", "bool")}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("url", "settings.get", M{"key": "url"}, nil)
		f.N("trim", "text.transform", M{"op": "trim"}, M{"text": "←url.value"})
		f.N("strip", "text.regex", M{"pattern": `/+$`, "op": "replace"}, M{"text": "←trim.text", "replacement": ""})
		f.N("empty", "value.is_empty", nil, M{"value": "←strip.text"})
		f.N("set", "bool.not", nil, M{"a": "←empty.result"})
		f.N("ret", "function.return", nil, M{"url": "←strip.text", "set": "←set.result"})
		f.Then("entry", "ret")
	})

	// Sign-in opens a session. qBittorrent answers 200 "Fails." to a bad password.
	b.Func("login", nil, failure, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("base", "function.call", M{"function": "base"}, nil)
		f.N("if_set", "flow.if", nil, M{"condition": "←base.set"})
		f.N("ret_unset", "function.return", nil, fail("refused", "Adresse de qBittorrent non réglée."))
		f.N("user", "settings.get", M{"key": "username"}, nil)
		f.N("user_url", "text.transform", M{"op": "url"}, M{"text": "←user.value"})
		f.N("password", "settings.get", M{"key": "password"}, nil)
		f.N("password_url", "secret.encode", M{"op": "url"}, M{"secret": "←password.value"})
		f.N("form", "secret.format", M{"template": "password={p}&username={u}"}, M{"p": "←password_url.secret", "u": "←user_url.text"})
		f.N("try", "flow.try", nil, nil)
		f.N("post", "http.request", M{"method": "POST", "setting": "url", "path": "/api/v2/auth/login", "headers": []string{"Content-Type", "Referer"}},
			M{"header_1": "application/x-www-form-urlencoded", "header_2": "←base.url", "body": "←form.secret"})
		f.N("is403", "number.compare", M{"op": "eq"}, M{"a": "←post.status", "b": 403})
		f.N("if403", "flow.if", nil, M{"condition": "←is403.result"})
		f.N("ret_blocked", "function.return", nil, fail("refused", "qBittorrent a bloqué cette adresse après trop d'essais."))
		// 200 "Ok." or, on recent versions, 204 without a body.
		f.N("is200", "number.compare", M{"op": "eq"}, M{"a": "←post.status", "b": 200})
		f.N("is204", "number.compare", M{"op": "eq"}, M{"a": "←post.status", "b": 204})
		f.N("good_status", "bool.logic", M{"op": "or"}, M{"a": "←is200.result", "b": "←is204.result"})
		f.N("said", "text.transform", M{"op": "trim"}, M{"text": "←post.body"})
		f.N("fails", "text.equals", nil, M{"a": "←said.text", "b": "Fails."})
		f.N("not_fails", "bool.not", nil, M{"a": "←fails.result"})
		f.N("signed", "bool.logic", M{"op": "and"}, M{"a": "←good_status.result", "b": "←not_fails.result"})
		f.N("if_signed", "flow.if", nil, M{"condition": "←signed.result"})
		f.N("ret_refused", "function.return", nil, fail("refused", "qBittorrent refuse cet identifiant ou ce mot de passe."))
		// Named SID, or QBT_SID_<port> on recent versions: what it set goes back as it is.
		f.N("headers", "convert.to", M{"to": "json"}, M{"value": "←post.headers"})
		f.N("set_cookie_j", "json.get", M{"path": "set-cookie"}, M{"json": "←headers.value"})
		f.N("set_cookie", "json.text", nil, M{"json": "←set_cookie_j.json"})
		f.N("pair", "text.regex", M{"pattern": `^[^;]*`, "op": "find"}, M{"text": "←set_cookie.text"})
		f.N("pair_trim", "text.transform", M{"op": "trim"}, M{"text": "←pair.found"})
		f.N("keep", "var.set", M{"name": "cookie"}, M{"value": "←pair_trim.text"})
		f.N("ret_ok", "function.return", nil, M{"ok": true, "kind": "", "message": ""})
		f.N("down", "text.format", M{"template": "qBittorrent est injoignable : {e}"}, M{"e": "←try.error"})
		f.N("ret_down", "function.return", nil, M{"ok": false, "kind": "unavailable", "message": "←down.text"})
		f.Then("entry", "base", "if_set.false", "ret_unset")
		f.Then("if_set.true", "try.body", "post", "if403.true", "ret_blocked")
		f.Then("if403.false", "if_signed.false", "ret_refused")
		f.Then("if_signed.true", "keep", "ret_ok")
		f.Then("try.catch", "ret_down")
	})

	// A call opens a session when there is none, and once more when it has
	// expired. Gives the answer's status and body, or the refusal.
	answer := append(append([]blueprintParam{}, failure...), build.P("status", "number"), build.P("body", "text"))
	call := func(name, method, path string, params []blueprintParam, values M, body string) {
		b.Func(name, params, answer, func(f *build.B) {
			f.N("entry", "function.entry", nil, nil)
			f.N("base", "function.call", M{"function": "base"}, nil)
			f.N("if_set", "flow.if", nil, M{"condition": "←base.set"})
			f.N("ret_unset", "function.return", nil, M{"ok": false, "kind": "refused", "message": "Adresse de qBittorrent non réglée.", "status": 0, "body": ""})
			ask := func(id string) {
				f.N(id+"_cookie", "var.get", M{"name": "cookie"}, nil)
				headers := []string{"Referer", "Cookie"}
				in := M{"header_1": "←base.url", "header_2": "←" + id + "_cookie.value"}
				if body != "" {
					headers = append(headers, "Content-Type")
					in["header_3"] = "application/x-www-form-urlencoded"
					in["body"] = body
				}
				for k, v := range values {
					in[k] = v
				}
				f.N(id, "http.request", M{"method": method, "setting": "url", "path": path, "headers": headers}, in)
			}
			f.N("try", "flow.try", nil, nil)
			ask("first")
			f.N("is401", "number.compare", M{"op": "eq"}, M{"a": "←first.status", "b": 401})
			f.N("is403", "number.compare", M{"op": "eq"}, M{"a": "←first.status", "b": 403})
			f.N("expired", "bool.logic", M{"op": "or"}, M{"a": "←is401.result", "b": "←is403.result"})
			f.N("if_expired", "flow.if", nil, M{"condition": "←expired.result"})
			f.N("ret_first", "function.return", nil, M{"ok": true, "kind": "", "message": "", "status": "←first.status", "body": "←first.body"})
			f.N("login", "function.call", M{"function": "login"}, nil)
			f.N("if_login", "flow.if", nil, M{"condition": "←login.ok"})
			f.N("ret_login", "function.return", nil, M{"ok": false, "kind": "←login.kind", "message": "←login.message", "status": 0, "body": ""})
			ask("second")
			f.N("ret_second", "function.return", nil, M{"ok": true, "kind": "", "message": "", "status": "←second.status", "body": "←second.body"})
			f.N("down", "text.format", M{"template": "qBittorrent est injoignable : {e}"}, M{"e": "←try.error"})
			f.N("ret_down", "function.return", nil, M{"ok": false, "kind": "unavailable", "message": "←down.text", "status": 0, "body": ""})
			f.Then("entry", "base", "if_set.false", "ret_unset")
			f.Then("if_set.true", "try.body", "first", "if_expired.false", "ret_first")
			f.Then("if_expired.true", "login", "if_login.false", "ret_login")
			f.Then("if_login.true", "second", "ret_second")
			f.Then("try.catch", "ret_down")
		})
	}
	call("info", "GET", "/api/v2/torrents/info?hashes={ref}", []blueprintParam{build.P("ref", "text")}, M{"ref": "←entry.ref"}, "")
	call("files_of", "GET", "/api/v2/torrents/files?hash={ref}", []blueprintParam{build.P("ref", "text")}, M{"ref": "←entry.ref"}, "")
	call("add", "POST", "/api/v2/torrents/add", []blueprintParam{build.P("form", "text")}, nil, "←entry.form")

	// Where a torrent stands; its files once everything is whole, in its place.
	statusOut := append(append([]blueprintParam{}, failure...), build.P("missing", "bool"), build.P("name", "text"), build.P("size", "number"),
		build.P("ratio", "number"), build.P("peers", "number"), build.P("rate", "number"), build.P("done", "bool"), build.P("files", "list<record>"))
	empty := func(m M) M {
		for k, v := range (M{"missing": false, "name": "", "size": 0, "ratio": 0, "peers": 0, "rate": 0, "done": false, "files": []any{}}) {
			if _, ok := m[k]; !ok {
				m[k] = v
			}
		}
		return m
	}
	b.Func("status", []blueprintParam{build.P("ref", "text")}, statusOut, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("info", "function.call", M{"function": "info"}, M{"ref": "←entry.ref"})
		f.N("if_info", "flow.if", nil, M{"condition": "←info.ok"})
		f.N("ret_info", "function.return", nil, empty(M{"ok": false, "kind": "←info.kind", "message": "←info.message"}))
		http := func(id, of string) {
			f.N(id+"_is200", "number.compare", M{"op": "eq"}, M{"a": "←" + of + ".status", "b": 200})
			f.N(id+"_if200", "flow.if", nil, M{"condition": "←" + id + "_is200.result"})
			f.N(id+"_code", "number.format", M{"style": "plain"}, M{"number": "←" + of + ".status"})
			f.N(id+"_why", "text.format", M{"template": "qBittorrent a répondu HTTP {code}."}, M{"code": "←" + id + "_code.text"})
			f.N(id+"_ret", "function.return", nil, empty(M{"ok": false, "kind": "unavailable", "message": "←" + id + "_why.text"}))
		}
		http("i", "info")
		f.N("unreadable", "function.return", nil, empty(fail("unavailable", "réponse illisible de qBittorrent")))
		f.N("try", "flow.try", nil, nil)
		f.N("list_j", "json.parse", nil, M{"text": "←info.body"})
		f.N("list", "json.items", nil, M{"json": "←list_j.json"})
		f.N("none", "value.is_empty", nil, M{"value": "←list.list"})
		f.N("if_none", "flow.if", nil, M{"condition": "←none.result"})
		f.N("ret_missing", "function.return", nil, empty(M{"ok": true, "kind": "", "message": "", "missing": true}))
		f.N("t", "list.get", M{"type": "json"}, M{"list": "←list.list", "index": 0})
		get := func(id, path string) {
			f.N(id+"_j", "json.get", M{"path": path}, M{"json": "←t.item"})
			f.N(id, "json.text", nil, M{"json": "←" + id + "_j.json"})
		}
		num := func(id, path string) {
			get(id+"_t", path)
			f.N(id, "number.parse", nil, M{"text": "←" + id + "_t.text"})
		}
		get("name", "name")
		get("state", "state")
		num("size", "total_size")
		num("progress", "progress")
		num("rate", "dlspeed")
		num("seeds", "num_seeds")
		f.N("is_error", "text.equals", nil, M{"a": "←state.text", "b": "error"})
		f.N("is_missing_files", "text.equals", nil, M{"a": "←state.text", "b": "missingFiles"})
		f.N("bad", "bool.logic", M{"op": "or"}, M{"a": "←is_error.result", "b": "←is_missing_files.result"})
		f.N("if_bad", "flow.if", nil, M{"condition": "←bad.result"})
		f.N("bad_why", "text.format", M{"template": "qBittorrent signale une erreur sur ce torrent ({s})."}, M{"s": "←state.text"})
		f.N("ret_bad", "function.return", nil, empty(M{"ok": false, "kind": "refused", "message": "←bad_why.text"}))
		// "moving" and "checking" also say 1: the files are not whole in their place yet.
		f.N("c_progress", "number.compare", M{"op": "lt"}, M{"a": "←progress.number", "b": 1})
		f.N("c_moving", "text.equals", nil, M{"a": "←state.text", "b": "moving"})
		f.N("c_checking", "text.regex", M{"pattern": `^checking`, "op": "match"}, M{"text": "←state.text"})
		f.N("p1", "bool.logic", M{"op": "or"}, M{"a": "←c_progress.result", "b": "←c_moving.result"})
		f.N("pending", "bool.logic", M{"op": "or"}, M{"a": "←p1.result", "b": "←c_checking.result"})
		f.N("if_pending", "flow.if", nil, M{"condition": "←pending.result"})
		state := func(m M) M {
			m["ok"], m["kind"], m["message"], m["missing"] = true, "", "", false
			m["name"], m["size"], m["ratio"], m["peers"], m["rate"] = "←name.text", "←size.number", "←progress.number", "←seeds.number", "←rate.number"
			return m
		}
		f.N("ret_pending", "function.return", nil, state(M{"done": false, "files": []any{}}))
		f.N("files_of", "function.call", M{"function": "files_of"}, M{"ref": "←entry.ref"})
		f.N("if_files", "flow.if", nil, M{"condition": "←files_of.ok"})
		f.N("ret_files", "function.return", nil, empty(M{"ok": false, "kind": "←files_of.kind", "message": "←files_of.message"}))
		http("f", "files_of")
		f.N("clear", "var.set", M{"name": "files"}, M{"value": "←no_files.list"})
		f.N("no_files", "list.make", M{"count": 0, "type": "record"}, nil)
		f.N("f_try", "flow.try", nil, nil)
		f.N("f_list_j", "json.parse", nil, M{"text": "←files_of.body"})
		f.N("f_list", "json.items", nil, M{"json": "←f_list_j.json"})
		f.N("each", "flow.for_each", M{"type": "json"}, M{"list": "←f_list.list"})
		fnum := func(id, path string) {
			f.N(id+"_j", "json.get", M{"path": path}, M{"json": "←each.item"})
			f.N(id+"_t", "json.text", nil, M{"json": "←" + id + "_j.json"})
			f.N(id, "number.parse", nil, M{"text": "←" + id + "_t.text"})
		}
		fnum("f_priority", "priority")
		fnum("f_progress", "progress")
		fnum("f_size", "size")
		// A file the administrator left out of this torrent is not on the disk.
		f.N("kept", "number.compare", M{"op": "ne"}, M{"a": "←f_priority.number", "b": 0})
		f.N("whole", "number.compare", M{"op": "ge"}, M{"a": "←f_progress.number", "b": 1})
		f.N("on_disk", "bool.logic", M{"op": "and"}, M{"a": "←kept.result", "b": "←whole.result"})
		f.N("if_on_disk", "flow.if", nil, M{"condition": "←on_disk.result"})
		f.N("f_name_j", "json.get", M{"path": "name"}, M{"json": "←each.item"})
		f.N("f_name", "json.text", nil, M{"json": "←f_name_j.json"})
		f.N("file", "record.make", M{"fields": []string{"path", "size"}}, M{"path": "←f_name.text", "size": "←f_size.number"})
		f.N("so_far", "var.get", M{"name": "files"}, nil)
		f.N("more", "list.append", M{"type": "record"}, M{"list": "←so_far.value", "item": "←file.record"})
		f.N("add", "var.set", M{"name": "files"}, M{"value": "←more.list"})
		f.N("all", "var.get", M{"name": "files"}, nil)
		f.N("ret_done", "function.return", nil, state(M{"done": true, "files": "←all.value"}))
		f.N("f_unreadable", "function.return", nil, empty(fail("unavailable", "réponse illisible de qBittorrent")))
		f.Then("entry", "info", "if_info.false", "ret_info")
		f.Then("if_info.true", "i_if200.false", "i_ret")
		f.Then("i_if200.true", "try.body", "if_none.true", "ret_missing")
		f.Then("if_none.false", "if_bad.true", "ret_bad")
		f.Then("if_bad.false", "if_pending.true", "ret_pending")
		f.Then("if_pending.false", "files_of", "if_files.false", "ret_files")
		f.Then("if_files.true", "f_if200.false", "f_ret")
		f.Then("f_if200.true", "clear", "f_try.body", "each.body", "if_on_disk.true", "add")
		f.Then("each.done", "ret_done")
		f.Then("f_try.catch", "f_unreadable")
		f.Then("try.catch", "unreadable")
	})

	ret := func(id, ref, of string) {
		b.N(id, "return.transfer", nil, M{"ref": ref, "name": "←" + of + ".name", "size": "←" + of + ".size", "ratio": "←" + of + ".ratio",
			"peers": "←" + of + ".peers", "rate": "←" + of + ".rate", "missing": "←" + of + ".missing", "done": "←" + of + ".done", "files": "←" + of + ".files"})
	}

	// A torrent the client already holds is not an error: qBittorrent says
	// "Fails." to a duplicate, so its presence decides.
	b.N("ev_add", "event.transfer_add", nil, nil)
	b.N("hash", "text.magnet_hash", nil, M{"magnet": "←ev_add.magnet"})
	b.N("if_hash", "flow.if", nil, M{"condition": "←hash.ok"})
	b.N("no_hash", "return.refusal", M{"kind": "refused"}, M{"message": "ce lien magnet n'a pas d'empreinte btih"})
	b.N("magnet_url", "text.transform", M{"op": "url"}, M{"text": "←ev_add.magnet"})
	b.N("form", "text.format", M{"template": "urls={m}"}, M{"m": "←magnet_url.text"})
	b.N("a_add", "function.call", M{"function": "add"}, M{"form": "←form.text"})
	b.N("if_added", "flow.if", nil, M{"condition": "←a_add.ok"})
	b.N("a_failed", "return.refusal", nil, M{"message": "←a_add.message", "kind": "←a_add.kind"})
	b.N("a_400", "number.compare", M{"op": "ge"}, M{"a": "←a_add.status", "b": 400})
	b.N("if_a_400", "flow.if", nil, M{"condition": "←a_400.result"})
	b.N("a_code", "number.format", M{"style": "plain"}, M{"number": "←a_add.status"})
	b.N("a_why", "text.format", M{"template": "qBittorrent n'accepte pas ce torrent (HTTP {code})."}, M{"code": "←a_code.text"})
	b.N("a_not", "return.refusal", M{"kind": "refused"}, M{"message": "←a_why.text"})
	// The client may take a moment to list it: the server asks again.
	b.N("a_status", "function.call", M{"function": "status"}, M{"ref": "←hash.hash"})
	b.N("a_refused", "text.equals", nil, M{"a": "←a_status.kind", "b": "refused"})
	b.N("a_ok_or_refused", "bool.logic", M{"op": "or"}, M{"a": "←a_status.ok", "b": "←a_refused.result"})
	b.N("if_a_status", "flow.if", nil, M{"condition": "←a_ok_or_refused.result"})
	b.N("a_status_failed", "return.refusal", nil, M{"message": "←a_status.message", "kind": "←a_status.kind"})
	ret("a_ret", "←hash.hash", "a_status")
	b.Then("ev_add", "if_hash.false", "no_hash")
	b.Then("if_hash.true", "a_add", "if_added.false", "a_failed")
	b.Then("if_added.true", "if_a_400.true", "a_not")
	b.Then("if_a_400.false", "a_status", "if_a_status.false", "a_status_failed")
	b.Then("if_a_status.true", "a_ret")

	b.N("ev_status", "event.transfer_status", nil, nil)
	b.N("s_status", "function.call", M{"function": "status"}, M{"ref": "←ev_status.ref"})
	b.N("if_s_ok", "flow.if", nil, M{"condition": "←s_status.ok"})
	b.N("s_failed", "return.refusal", nil, M{"message": "←s_status.message", "kind": "←s_status.kind"})
	ret("s_ret", "←ev_status.ref", "s_status")
	b.Then("ev_status", "s_status", "if_s_ok.false", "s_failed")
	b.Then("if_s_ok.true", "s_ret")

	// The check signs in with the settings as they are: a wrong password shows at
	// once. Setup, even unreachable: a client switched off says nothing of this module.
	b.N("ev_check", "event.check", nil, nil)
	b.N("c_login", "function.call", M{"function": "login"}, nil)
	b.N("if_c_ok", "flow.if", nil, M{"condition": "←c_login.ok"})
	b.N("c_ok", "return.check", M{"state": "ok"}, nil)
	b.N("c_setup", "return.check", M{"state": "setup_needed"}, M{"message": "←c_login.message"})
	b.Then("ev_check", "c_login", "if_c_ok.true", "c_ok")
	b.Then("if_c_ok.false", "c_setup")
	return b
}
