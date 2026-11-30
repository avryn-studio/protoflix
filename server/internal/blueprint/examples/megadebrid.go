package examples

import (
	"protoflix/server/internal/blueprint/build"
)

// MegaDebrid does what server/internal/debrid/megadebrid does, as a graph: the
// account linked, host links unlocked, torrents sent and followed. The server
// keeps the token, sealed, and downloads the direct link itself. A test runs
// both on the same answers (modules/megadebrid).
func MegaDebrid() *build.B {
	b := build.New()
	const api = "https://www.mega-debrid.eu/api.php"

	// Every answer says "ok" or why not; a refusal is read for what it means.
	answer := []blueprintParam{build.P("ok", "bool"), build.P("kind", "text"), build.P("message", "text"), build.P("doc", "json")}
	b.Func("decode", []blueprintParam{build.P("status", "number"), build.P("body", "text")}, answer, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("is5xx", "number.compare", M{"op": "ge"}, M{"a": "←entry.status", "b": 500})
		f.N("if5xx", "flow.if", nil, M{"condition": "←is5xx.result"})
		f.N("code", "number.format", M{"style": "plain"}, M{"number": "←entry.status"})
		f.N("down", "text.format", M{"template": "Mega-Debrid ne répond pas (HTTP {code})"}, M{"code": "←code.text"})
		f.N("ret_down", "function.return", nil, M{"ok": false, "kind": "unavailable", "message": "←down.text", "doc": M{}})
		f.N("try", "flow.try", nil, nil)
		f.N("doc", "json.parse", nil, M{"text": "←entry.body"})
		f.N("rc_j", "json.get", M{"path": "response_code"}, M{"json": "←doc.json"})
		f.N("rc", "json.text", nil, M{"json": "←rc_j.json"})
		f.N("is_ok", "text.equals", nil, M{"a": "←rc.text", "b": "ok"})
		f.N("if_ok", "flow.if", nil, M{"condition": "←is_ok.result"})
		f.N("ret_ok", "function.return", nil, M{"ok": true, "kind": "", "message": "", "doc": "←doc.json"})
		f.N("ret_unreadable", "function.return", nil, M{"ok": false, "kind": "unavailable", "message": "réponse illisible de Mega-Debrid", "doc": M{}})
		// What the refusal says, or its code when it says nothing.
		f.N("rt_j", "json.get", M{"path": "response_text"}, M{"json": "←doc.json"})
		f.N("rt_raw", "json.text", nil, M{"json": "←rt_j.json"})
		f.N("rt", "text.transform", M{"op": "trim"}, M{"text": "←rt_raw.text"})
		f.N("rt_empty", "value.is_empty", nil, M{"value": "←rt.text"})
		f.N("text", "value.select", M{"type": "text"}, M{"condition": "←rt_empty.result", "if_true": "←rc.text", "if_false": "←rt.text"})
		f.N("both", "text.format", M{"template": "{t} {c}"}, M{"t": "←text.value", "c": "←rc.text"})
		f.N("lower", "text.transform", M{"op": "lower"}, M{"text": "←both.text"})
		f.N("says_token", "text.contains", nil, M{"text": "←lower.text", "part": "token"})
		f.N("says_login", "text.contains", nil, M{"text": "←lower.text", "part": "login"})
		f.N("says_password", "text.contains", nil, M{"text": "←lower.text", "part": "password"})
		f.N("says_account", "bool.logic", M{"op": "or"}, M{"a": "←says_login.result", "b": "←says_password.result"})
		f.N("says_vip", "text.contains", nil, M{"text": "←lower.text", "part": "vip"})
		f.N("says_premium", "text.contains", nil, M{"text": "←lower.text", "part": "premium"})
		f.N("says_paid", "bool.logic", M{"op": "or"}, M{"a": "←says_vip.result", "b": "←says_premium.result"})
		f.N("if_token", "flow.if", nil, M{"condition": "←says_token.result"})
		f.N("if_account", "flow.if", nil, M{"condition": "←says_account.result"})
		f.N("if_paid", "flow.if", nil, M{"condition": "←says_paid.result"})
		f.N("ret_token", "function.return", nil, M{"ok": false, "kind": "token_expired", "message": "Session Mega-Debrid expirée : reliez le compte.", "doc": M{}})
		f.N("ret_account", "function.return", nil, M{"ok": false, "kind": "bad_credentials", "message": "Identifiant ou mot de passe Mega-Debrid refusé.", "doc": M{}})
		f.N("ret_paid", "function.return", nil, M{"ok": false, "kind": "not_premium", "message": "Ce compte Mega-Debrid n’est pas premium.", "doc": M{}})
		f.N("short", "text.slice", nil, M{"text": "←text.value", "start": 0, "count": 200})
		f.N("other", "text.format", M{"template": "Mega-Debrid : {t}"}, M{"t": "←short.text"})
		f.N("ret_other", "function.return", nil, M{"ok": false, "kind": "refused", "message": "←other.text", "doc": M{}})
		f.Then("entry", "if5xx.true", "ret_down")
		f.Then("if5xx.false", "try.body", "if_ok.true", "ret_ok")
		f.Then("if_ok.false", "if_token.true", "ret_token")
		f.Then("if_token.false", "if_account.true", "ret_account")
		f.Then("if_account.false", "if_paid.true", "ret_paid")
		f.Then("if_paid.false", "ret_other")
		f.Then("try.catch", "ret_unreadable")
	})

	// A number as Mega-Debrid writes it: a number, or a text holding one.
	b.Func("number", []blueprintParam{build.P("value", "json")}, []blueprintParam{build.P("n", "number")}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("text", "json.text", nil, M{"json": "←entry.value"})
		f.N("n", "number.parse", nil, M{"text": "←text.text"})
		f.N("ret", "function.return", nil, M{"n": "←n.number"})
		f.Then("entry", "ret")
	})

	refuse := func(id, of string) {
		b.N(id, "return.refusal", nil, M{"message": "←" + of + ".message", "kind": "←" + of + ".kind"})
	}
	// A request that does not go through is "unavailable", in Mega-Debrid's words.
	unreachable := func(id, try string) {
		b.N(id+"_why", "text.format", M{"template": "Mega-Debrid injoignable : {e}"}, M{"e": "←" + try + ".error"})
		b.N(id, "return.refusal", M{"kind": "unavailable"}, M{"message": "←" + id + "_why.text"})
	}

	// The account: the password goes once, the server keeps the token.
	b.N("ev_connect", "event.debrid_connect", nil, nil)
	b.N("c_try", "flow.try", nil, nil)
	b.N("c_ask", "http.request", M{"method": "GET", "url": api + "?action=connectUser&login={login}", "secret_params": []string{"password"}},
		M{"login": "←ev_connect.login", "param_1": "←ev_connect.password"})
	b.N("c_decode", "function.call", M{"function": "decode"}, M{"status": "←c_ask.status", "body": "←c_ask.body"})
	b.N("if_c_ok", "flow.if", nil, M{"condition": "←c_decode.ok"})
	refuse("c_refused", "c_decode")
	b.N("token_j", "json.get", M{"path": "token"}, M{"json": "←c_decode.doc"})
	b.N("token", "json.text", nil, M{"json": "←token_j.json"})
	b.N("no_token", "value.is_empty", nil, M{"value": "←token.text"})
	b.N("if_no_token", "flow.if", nil, M{"condition": "←no_token.result"})
	b.N("c_no_token", "return.refusal", M{"kind": "unavailable"}, M{"message": "Mega-Debrid n’a pas donné de jeton"})
	b.N("vip_j", "json.get", M{"path": "vip_end"}, M{"json": "←c_decode.doc"})
	b.N("vip", "function.call", M{"function": "number"}, M{"value": "←vip_j.json"})
	b.N("has_vip", "number.compare", M{"op": "gt"}, M{"a": "←vip.n", "b": 0})
	b.N("if_vip", "flow.if", nil, M{"condition": "←has_vip.result"})
	b.N("now", "date.now", nil, nil)
	b.N("now_s", "convert.to", M{"to": "number"}, M{"value": "←now.date"})
	b.N("ended", "number.compare", M{"op": "lt"}, M{"a": "←vip.n", "b": "←now_s.value"})
	b.N("if_ended", "flow.if", nil, M{"condition": "←ended.result"})
	b.N("c_ended", "return.refusal", M{"kind": "not_premium"}, M{"message": "L’abonnement premium de ce compte Mega-Debrid a expiré."})
	b.N("until", "convert.to", M{"to": "date"}, M{"value": "←vip.n"})
	b.N("c_account", "return.debrid_account", nil, M{"token": "←token.text", "name": "←ev_connect.login", "premium_until": "←until.value"})
	b.N("c_account_plain", "return.debrid_account", nil, M{"token": "←token.text", "name": "←ev_connect.login"})
	unreachable("c_down", "c_try")
	b.Then("ev_connect", "c_try.body", "c_ask", "c_decode", "if_c_ok.false", "c_refused")
	b.Then("if_c_ok.true", "vip", "if_no_token.true", "c_no_token")
	b.Then("if_no_token.false", "if_vip.true", "if_ended.true", "c_ended")
	b.Then("if_ended.false", "c_account")
	b.Then("if_vip.false", "c_account_plain")
	b.Then("c_try.catch", "c_down")

	// A host's link, unlocked: a direct link the server downloads itself.
	b.N("ev_unlock", "event.debrid_unlock", nil, nil)
	b.N("u_link", "text.transform", M{"op": "url"}, M{"text": "←ev_unlock.link"})
	b.N("u_form", "text.format", M{"template": "link={l}"}, M{"l": "←u_link.text"})
	b.N("u_try", "flow.try", nil, nil)
	b.N("u_ask", "http.request", M{"method": "POST", "url": api + "?action=getLink", "headers": []string{"Content-Type"}, "secret_params": []string{"token"}},
		M{"header_1": "application/x-www-form-urlencoded", "param_1": "←ev_unlock.token", "body": "←u_form.text"})
	b.N("u_decode", "function.call", M{"function": "decode"}, M{"status": "←u_ask.status", "body": "←u_ask.body"})
	b.N("if_u_ok", "flow.if", nil, M{"condition": "←u_decode.ok"})
	refuse("u_refused", "u_decode")
	b.N("direct_j", "json.get", M{"path": "debridLink"}, M{"json": "←u_decode.doc"})
	b.N("direct_raw", "json.text", nil, M{"json": "←direct_j.json"})
	b.N("direct_trim", "text.transform", M{"op": "trim"}, M{"text": "←direct_raw.text"})
	b.N("direct", "text.regex", M{"pattern": `^"+|"+$`, "op": "replace"}, M{"text": "←direct_trim.text", "replacement": ""})
	b.N("is_web", "text.regex", M{"pattern": `^https?://[^/?#@\s]+`, "op": "match"}, M{"text": "←direct.text"})
	b.N("if_web", "flow.if", nil, M{"condition": "←is_web.result"})
	b.N("u_no_link", "return.refusal", M{"kind": "refused"}, M{"message": "Mega-Debrid n’a pas renvoyé de lien direct"})
	b.N("u_ret", "return.debrid_link", nil, M{"link": "←direct.text"})
	unreachable("u_down", "u_try")
	b.Then("ev_unlock", "u_try.body", "u_ask", "u_decode", "if_u_ok.false", "u_refused")
	b.Then("if_u_ok.true", "if_web.true", "u_ret")
	b.Then("if_web.false", "u_no_link")
	b.Then("u_try.catch", "u_down")

	// A torrent sent: Mega-Debrid fetches it, and says by which hash to follow it.
	b.N("ev_submit", "event.debrid_submit", nil, nil)
	b.N("s_magnet", "text.transform", M{"op": "url"}, M{"text": "←ev_submit.magnet"})
	b.N("s_form", "text.format", M{"template": "magnet={m}"}, M{"m": "←s_magnet.text"})
	b.N("s_try", "flow.try", nil, nil)
	b.N("s_ask", "http.request", M{"method": "POST", "url": api + "?action=uploadTorrent", "headers": []string{"Content-Type"}, "secret_params": []string{"token"}},
		M{"header_1": "application/x-www-form-urlencoded", "param_1": "←ev_submit.token", "body": "←s_form.text"})
	b.N("s_decode", "function.call", M{"function": "decode"}, M{"status": "←s_ask.status", "body": "←s_ask.body"})
	b.N("if_s_ok", "flow.if", nil, M{"condition": "←s_decode.ok"})
	refuse("s_refused", "s_decode")
	b.N("new_hash_j", "json.get", M{"path": "newTorrent.hash"}, M{"json": "←s_decode.doc"})
	b.N("new_hash", "json.text", nil, M{"json": "←new_hash_j.json"})
	b.N("no_hash", "value.is_empty", nil, M{"value": "←new_hash.text"})
	b.N("if_no_hash", "flow.if", nil, M{"condition": "←no_hash.result"})
	b.N("s_not", "return.refusal", M{"kind": "refused"}, M{"message": "Mega-Debrid n’a pas accepté ce torrent"})
	b.N("new_name_j", "json.get", M{"path": "newTorrent.name"}, M{"json": "←s_decode.doc"})
	b.N("new_name", "json.text", nil, M{"json": "←new_name_j.json"})
	b.N("new_size_j", "json.get", M{"path": "newTorrent.size"}, M{"json": "←s_decode.doc"})
	b.N("new_size", "function.call", M{"function": "number"}, M{"value": "←new_size_j.json"})
	b.N("s_ret", "return.debrid_torrent", nil, M{"ref": "←new_hash.text", "name": "←new_name.text", "size": "←new_size.n"})
	unreachable("s_down", "s_try")
	b.Then("ev_submit", "s_try.body", "s_ask", "s_decode", "if_s_ok.false", "s_refused")
	b.Then("if_s_ok.true", "new_size", "if_no_hash.true", "s_not")
	b.Then("if_no_hash.false", "s_ret")
	b.Then("s_try.catch", "s_down")

	// A torrent followed: its progress, and its direct link once it is ready.
	b.N("ev_torrent", "event.debrid_torrent", nil, nil)
	b.N("t_hash", "text.transform", M{"op": "url"}, M{"text": "←ev_torrent.ref"})
	b.N("t_form", "text.format", M{"template": "hash={h}"}, M{"h": "←t_hash.text"})
	b.N("t_try", "flow.try", nil, nil)
	b.N("t_ask", "http.request", M{"method": "POST", "url": api + "?action=getTorrent", "headers": []string{"Content-Type"}, "secret_params": []string{"token"}},
		M{"header_1": "application/x-www-form-urlencoded", "param_1": "←ev_torrent.token", "body": "←t_form.text"})
	b.N("t_decode", "function.call", M{"function": "decode"}, M{"status": "←t_ask.status", "body": "←t_ask.body"})
	b.N("if_t_ok", "flow.if", nil, M{"condition": "←t_decode.ok"})
	refuse("t_refused", "t_decode")
	field := func(id, path string) {
		b.N(id+"_j", "json.get", M{"path": "status." + path}, M{"json": "←t_decode.doc"})
	}
	field("t_name", "name")
	b.N("t_name", "json.text", nil, M{"json": "←t_name_j.json"})
	for _, x := range []struct{ id, path string }{{"t_size", "size"}, {"t_progress", "progress"}, {"t_speed", "speed"}, {"t_peers", "peers"}} {
		field(x.id, x.path)
		b.N(x.id, "function.call", M{"function": "number"}, M{"value": "←" + x.id + "_j.json"})
	}
	// A progress may be written out of 100.
	b.N("over_one", "number.compare", M{"op": "gt"}, M{"a": "←t_progress.n", "b": 1})
	b.N("hundredth", "number.math", M{"op": "div"}, M{"a": "←t_progress.n", "b": 100})
	b.N("ratio", "value.select", M{"type": "number"}, M{"condition": "←over_one.result", "if_true": "←hundredth.result", "if_false": "←t_progress.n"})
	field("t_link", "ub_link")
	b.N("t_link_raw", "json.text", nil, M{"json": "←t_link_j.json"})
	b.N("t_link", "text.transform", M{"op": "trim"}, M{"text": "←t_link_raw.text"})
	b.N("ready", "text.regex", M{"pattern": `^https?://`, "op": "match"}, M{"text": "←t_link.text"})
	b.N("if_ready", "flow.if", nil, M{"condition": "←ready.result"})
	b.N("t_ready", "return.debrid_torrent", nil, M{"name": "←t_name.text", "size": "←t_size.n", "ratio": 1, "peers": "←t_peers.n", "rate": "←t_speed.n", "link": "←t_link.text"})
	b.N("t_going", "return.debrid_torrent", nil, M{"name": "←t_name.text", "size": "←t_size.n", "ratio": "←ratio.value", "peers": "←t_peers.n", "rate": "←t_speed.n"})
	unreachable("t_down", "t_try")
	b.Then("ev_torrent", "t_try.body", "t_ask", "t_decode", "if_t_ok.false", "t_refused")
	b.Then("if_t_ok.true", "t_size", "t_progress", "t_speed", "t_peers", "if_ready.true", "t_ready")
	b.Then("if_ready.false", "t_going")
	b.Then("t_try.catch", "t_down")
	return b
}
