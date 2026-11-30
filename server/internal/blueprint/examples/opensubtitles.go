package examples

import (
	"protoflix/server/internal/blueprint/build"
)

// OpenSubtitles does what server/modules/opensubtitles does, as a graph: the
// search of subtitles for a work, and one file fetched. The account's token
// stays in memory, the day's quota is followed, requests are spaced and tried
// once more after a short "too many requests". The application key, compiled
// into the module in Go, is a setting here. A test runs both on the same
// answers (modules/opensubtitles).
func OpenSubtitles() *build.B {
	b := build.New()
	const (
		api   = "https://api.opensubtitles.com/api/v1"
		vip   = "https://vip-api.opensubtitles.com/api/v1"
		agent = "ProtoFlix v1.0.0"
	)
	// In memory only: the account's token, whether it is VIP, the day's quota,
	// and the last request (OpenSubtitles asks for 4 requests a second at most).
	b.Var("token", "secret", "session", nil)
	b.Var("vip", "bool", "session", false)
	b.Var("remaining", "number", "session", -1)
	b.Var("reset", "date", "session", nil)
	b.Var("last", "date", "session", nil)
	b.Var("results", "list<record>", "run", []any{})

	failure := []blueprintParam{build.P("ok", "bool"), build.P("kind", "text"), build.P("message", "text"), build.P("retry_after", "number")}
	fail := func(kind, message string) M {
		return M{"ok": false, "kind": kind, "message": message, "retry_after": 0}
	}
	okay := M{"ok": true, "kind": "", "message": "", "retry_after": 0}
	with := func(base M, extra M) M {
		out := M{}
		for k, v := range base {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}

	// The next midnight, UTC: when an account's quota comes back.
	b.Func("midnight", nil, []blueprintParam{build.P("at", "date")}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("now", "date.now", nil, nil)
		f.N("day", "date.format", M{"format": "date"}, M{"date": "←now.date"})
		f.N("start", "date.parse", nil, M{"text": "←day.text"})
		f.N("next", "date.add", M{"unit": "days"}, M{"date": "←start.date", "amount": 1})
		f.N("ret", "function.return", nil, M{"at": "←next.date"})
		f.Then("entry", "ret")
	})

	// The quota known, while it is: none once its reset is past.
	b.Func("known", nil, []blueprintParam{build.P("has", "bool"), build.P("quota", "record")}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("remaining", "var.get", M{"name": "remaining"}, nil)
		f.N("reset", "var.get", M{"name": "reset"}, nil)
		f.N("now", "date.now", nil, nil)
		f.N("left", "date.diff", M{"unit": "seconds"}, M{"from": "←now.date", "to": "←reset.value"})
		f.N("set", "number.compare", M{"op": "ge"}, M{"a": "←remaining.value", "b": 0})
		f.N("ahead", "number.compare", M{"op": "ge"}, M{"a": "←left.amount", "b": 0})
		f.N("has", "bool.logic", M{"op": "and"}, M{"a": "←set.result", "b": "←ahead.result"})
		f.N("quota", "record.make", M{"fields": []string{"remaining", "reset_at"}}, M{"remaining": "←remaining.value", "reset_at": "←reset.value"})
		f.N("ret", "function.return", nil, M{"has": "←has.result", "quota": "←quota.record"})
		f.Then("entry", "ret")
	})

	// A pause since the last request: 250 ms between two.
	b.Func("pace", nil, nil, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("last", "var.get", M{"name": "last"}, nil)
		f.N("now", "date.now", nil, nil)
		f.N("since", "date.diff", M{"unit": "seconds"}, M{"from": "←last.value", "to": "←now.date"})
		f.N("since_ms", "number.math", M{"op": "mul"}, M{"a": "←since.amount", "b": 1000})
		f.N("left", "number.math", M{"op": "sub"}, M{"a": 250, "b": "←since_ms.result"})
		f.N("soon", "number.compare", M{"op": "gt"}, M{"a": "←left.result", "b": 0})
		f.N("if_soon", "flow.if", nil, M{"condition": "←soon.result"})
		f.N("wait", "flow.wait", nil, M{"ms": "←left.result"})
		f.N("then", "date.now", nil, nil)
		f.N("keep", "var.set", M{"name": "last"}, M{"value": "←then.date"})
		f.N("ret", "function.return", nil, nil)
		f.Then("entry", "if_soon.true", "wait", "keep", "ret")
		f.Then("if_soon.false", "keep")
	})

	// The pause a 429 asks for, in seconds: Retry-After or RateLimit-Reset, 1 at least.
	b.Func("pause", []blueprintParam{build.P("headers", "record")}, []blueprintParam{build.P("seconds", "number")}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("h", "convert.to", M{"to": "json"}, M{"value": "←entry.headers"})
		f.N("ra_j", "json.get", M{"path": "retry-after"}, M{"json": "←h.value"})
		f.N("rr_j", "json.get", M{"path": "ratelimit-reset"}, M{"json": "←h.value"})
		f.N("ra_t", "json.text", nil, M{"json": "←ra_j.json"})
		f.N("rr_t", "json.text", nil, M{"json": "←rr_j.json"})
		f.N("pick", "value.select", M{"type": "text"}, M{"condition": "←ra_j.ok", "if_true": "←ra_t.text", "if_false": "←rr_t.text"})
		f.N("whole", "text.regex", M{"pattern": `^\s*[0-9]+\s*$`, "op": "match"}, M{"text": "←pick.value"})
		f.N("n", "number.parse", nil, M{"text": "←pick.value"})
		f.N("at_least", "number.math", M{"op": "max"}, M{"a": "←n.number", "b": 1})
		f.N("s", "value.select", M{"type": "number"}, M{"condition": "←whole.result", "if_true": "←at_least.result", "if_false": 1})
		f.N("ret", "function.return", nil, M{"seconds": "←s.value"})
		f.Then("entry", "ret")
	})

	// What a refusal says: "message", or the first of "errors".
	b.Func("said", []blueprintParam{build.P("body", "text")}, []blueprintParam{build.P("text", "text")}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("ret_none", "function.return", nil, M{"text": ""})
		f.N("try", "flow.try", nil, nil)
		f.N("doc", "json.parse", nil, M{"text": "←entry.body"})
		f.N("msg_j", "json.get", M{"path": "message"}, M{"json": "←doc.json"})
		f.N("msg", "json.text", nil, M{"json": "←msg_j.json"})
		f.N("err_j", "json.get", M{"path": "errors.0"}, M{"json": "←doc.json"})
		f.N("err", "json.text", nil, M{"json": "←err_j.json"})
		f.N("no_msg", "value.is_empty", nil, M{"value": "←msg.text"})
		f.N("text", "value.select", M{"type": "text"}, M{"condition": "←no_msg.result", "if_true": "←err.text", "if_false": "←msg.text"})
		f.N("short", "text.slice", nil, M{"text": "←text.value", "start": 0, "count": 300})
		f.N("ret", "function.return", nil, M{"text": "←short.text"})
		f.Then("entry", "try.body", "ret")
		f.Then("try.catch", "ret_none")
	})

	// A status other than 200, as the module in Go reads it.
	b.Func("refusal", []blueprintParam{build.P("status", "number"), build.P("body", "text")}, failure, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("said", "function.call", M{"function": "said"}, M{"body": "←entry.body"})
		f.N("code", "number.format", M{"style": "plain"}, M{"number": "←entry.status"})
		f.N("which", "flow.switch", M{"cases": []string{"401", "403", "406", "429"}}, M{"value": "←code.text"})
		f.N("empty", "value.is_empty", nil, M{"value": "←said.text"})
		f.N("bare", "text.format", M{"template": "OpenSubtitles refuse (HTTP {c})."}, M{"c": "←code.text"})
		f.N("text", "value.select", M{"type": "text"}, M{"condition": "←empty.result", "if_true": "←bare.text", "if_false": "←said.text"})
		f.N("why", "text.format", M{"template": "OpenSubtitles : {t}"}, M{"t": "←text.value"})
		f.N("ret_refused", "function.return", nil, M{"ok": false, "kind": "refused", "message": "←why.text", "retry_after": 0})
		f.N("other", "text.format", M{"template": "OpenSubtitles a répondu HTTP {c}"}, M{"c": "←code.text"})
		f.N("ret_other", "function.return", nil, M{"ok": false, "kind": "unavailable", "message": "←other.text", "retry_after": 0})
		f.Then("entry", "said", "which.case_1", "ret_refused")
		f.Then("which.case_2", "ret_refused")
		f.Then("which.case_3", "ret_refused")
		f.Then("which.case_4", "ret_refused")
		f.Then("which.default", "ret_other")
	})

	headers := []string{"Api-Key", "Accept", "Content-Type", "X-User-Agent", "Authorization"}
	headerValues := func(auth string) M {
		return M{"header_1": "←key.value", "header_2": "application/json", "header_3": "application/json", "header_4": agent, "header_5": auth}
	}

	// One kind of request, on the account's host (VIP or not), paced, and tried
	// once more after a short "too many requests". Gives its status and body.
	answer := append(append([]blueprintParam{}, failure...), build.P("status", "number"), build.P("body", "text"))
	request := func(name, method, path string, params []blueprintParam, values M, body string, anyHost bool) {
		b.Func("http_"+name, params, []blueprintParam{build.P("status", "number"), build.P("body", "text"), build.P("headers", "record")}, func(f *build.B) {
			f.N("entry", "function.entry", nil, nil)
			f.N("key", "settings.get", M{"key": "api_key"}, nil)
			f.N("token", "var.get", M{"name": "token"}, nil)
			f.N("bearer", "secret.format", M{"template": "Bearer {t}"}, M{"t": "←token.value"})
			f.N("signed", "secret.is_set", nil, M{"secret": "←token.value"})
			f.N("auth", "secret.if", nil, M{"condition": "←signed.result", "secret": "←bearer.secret"})
			in := headerValues("")
			if !anyHost {
				in = headerValues("←auth.secret")
			}
			for k, v := range values {
				in[k] = v
			}
			if body != "" {
				in["body"] = body
			}
			ask := func(id, base string) {
				f.N(id, "http.request", M{"method": method, "url": base + path, "headers": headers}, in)
				f.N("ret_"+id, "function.return", nil, M{"status": "←" + id + ".status", "body": "←" + id + ".body", "headers": "←" + id + ".headers"})
			}
			ask("api", api)
			if anyHost {
				f.Then("entry", "api", "ret_api")
				return
			}
			f.N("vip", "var.get", M{"name": "vip"}, nil)
			f.N("if_vip", "flow.if", nil, M{"condition": "←vip.value"})
			ask("vip_api", vip)
			f.Then("entry", "if_vip.true", "vip_api", "ret_vip_api")
			f.Then("if_vip.false", "api", "ret_api")
		})
		args := M{}
		for _, p := range params {
			args[p.Name] = "←entry." + p.Name
		}
		b.Func("call_"+name, params, answer, func(f *build.B) {
			f.N("entry", "function.entry", nil, nil)
			f.N("try", "flow.try", nil, nil)
			f.N("pace1", "function.call", M{"function": "pace"}, nil)
			f.N("first", "function.call", M{"function": "http_" + name}, args)
			f.N("is429", "number.compare", M{"op": "eq"}, M{"a": "←first.status", "b": 429})
			f.N("if429", "flow.if", nil, M{"condition": "←is429.result"})
			f.N("ret_first", "function.return", nil, with(okay, M{"status": "←first.status", "body": "←first.body"}))
			f.N("p1", "function.call", M{"function": "pause"}, M{"headers": "←first.headers"})
			f.N("long", "number.compare", M{"op": "gt"}, M{"a": "←p1.seconds", "b": 3})
			f.N("if_long", "flow.if", nil, M{"condition": "←long.result"})
			busy := "OpenSubtitles reçoit trop de demandes de ce serveur : réessayez dans un instant."
			f.N("ret_busy1", "function.return", nil, M{"ok": false, "kind": "busy", "message": busy, "retry_after": "←p1.seconds", "status": 0, "body": ""})
			f.N("ms", "number.math", M{"op": "mul"}, M{"a": "←p1.seconds", "b": 1000})
			f.N("wait", "flow.wait", nil, M{"ms": "←ms.result"})
			f.N("pace2", "function.call", M{"function": "pace"}, nil)
			f.N("second", "function.call", M{"function": "http_" + name}, args)
			f.N("again429", "number.compare", M{"op": "eq"}, M{"a": "←second.status", "b": 429})
			f.N("if_again", "flow.if", nil, M{"condition": "←again429.result"})
			f.N("p2", "function.call", M{"function": "pause"}, M{"headers": "←second.headers"})
			f.N("ret_busy2", "function.return", nil, M{"ok": false, "kind": "busy", "message": busy, "retry_after": "←p2.seconds", "status": 0, "body": ""})
			f.N("ret_second", "function.return", nil, with(okay, M{"status": "←second.status", "body": "←second.body"}))
			f.N("down", "text.format", M{"template": "OpenSubtitles est injoignable : {e}"}, M{"e": "←try.error"})
			f.N("ret_down", "function.return", nil, M{"ok": false, "kind": "unavailable", "message": "←down.text", "retry_after": 0, "status": 0, "body": ""})
			f.Then("entry", "try.body", "pace1", "first", "if429.false", "ret_first")
			f.Then("if429.true", "p1", "if_long.true", "ret_busy1")
			f.Then("if_long.false", "wait", "pace2", "second", "if_again.true", "p2", "ret_busy2")
			f.Then("if_again.false", "ret_second")
			f.Then("try.catch", "ret_down")
		})
	}
	request("login", "POST", "/login", []blueprintParam{build.P("body", "secret")}, nil, "←entry.body", true)
	request("user", "GET", "/infos/user", nil, nil, "", false)
	request("search", "GET", "/subtitles?{+q}", []blueprintParam{build.P("q", "text")}, M{"q": "←entry.q"}, "", false)
	request("download", "POST", "/download", []blueprintParam{build.P("body", "text")}, nil, "←entry.body", false)

	// Forget the account: another one, or none, from now on.
	b.Func("forget", nil, nil, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("t", "var.set", M{"name": "token"}, M{"value": ""})
		f.N("v", "var.set", M{"name": "vip"}, M{"value": false})
		f.N("q", "var.set", M{"name": "remaining"}, M{"value": -1})
		f.N("ret", "function.return", nil, nil)
		f.Then("entry", "t", "v", "q", "ret")
	})

	// Signing in, when an account is set and no token is held: the token in
	// memory, VIP or not, and the quota the account has left today.
	b.Func("login", nil, failure, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("user_raw", "settings.get", M{"key": "username"}, nil)
		f.N("user", "text.transform", M{"op": "trim"}, M{"text": "←user_raw.value"})
		f.N("no_user", "value.is_empty", nil, M{"value": "←user.text"})
		f.N("token", "var.get", M{"name": "token"}, nil)
		f.N("held", "secret.is_set", nil, M{"secret": "←token.value"})
		f.N("nothing_to_do", "bool.logic", M{"op": "or"}, M{"a": "←no_user.result", "b": "←held.result"})
		f.N("if_nothing", "flow.if", nil, M{"condition": "←nothing_to_do.result"})
		f.N("ret_ok", "function.return", nil, okay)
		f.N("password", "settings.get", M{"key": "password"}, nil)
		f.N("user_json", "json.stringify", nil, M{"value": "←user.text"})
		f.N("password_json", "secret.encode", M{"op": "json"}, M{"secret": "←password.value"})
		f.N("body", "secret.format", M{"template": `{"password":{p},"username":{u}}`}, M{"p": "←password_json.secret", "u": "←user_json.text"})
		f.N("post", "function.call", M{"function": "call_login"}, M{"body": "←body.secret"})
		f.N("if_sent", "flow.if", nil, M{"condition": "←post.ok"})
		f.N("ret_sent", "function.return", nil, M{"ok": false, "kind": "←post.kind", "message": "←post.message", "retry_after": "←post.retry_after"})
		f.N("is401", "number.compare", M{"op": "eq"}, M{"a": "←post.status", "b": 401})
		f.N("is403", "number.compare", M{"op": "eq"}, M{"a": "←post.status", "b": 403})
		f.N("denied", "bool.logic", M{"op": "or"}, M{"a": "←is401.result", "b": "←is403.result"})
		f.N("if_denied", "flow.if", nil, M{"condition": "←denied.result"})
		f.N("ret_denied", "function.return", nil, fail("login", "OpenSubtitles refuse cet identifiant ou ce mot de passe."))
		f.N("is200", "number.compare", M{"op": "eq"}, M{"a": "←post.status", "b": 200})
		f.N("if200", "flow.if", nil, M{"condition": "←is200.result"})
		f.N("code", "number.format", M{"style": "plain"}, M{"number": "←post.status"})
		f.N("http", "text.format", M{"template": "OpenSubtitles a répondu HTTP {c} à la connexion"}, M{"c": "←code.text"})
		f.N("ret_http", "function.return", nil, M{"ok": false, "kind": "unavailable", "message": "←http.text", "retry_after": 0})
		f.N("try", "flow.try", nil, nil)
		f.N("doc", "json.parse", nil, M{"text": "←post.body"})
		f.N("t_j", "json.get", M{"path": "token"}, M{"json": "←doc.json"})
		f.N("t", "json.text", nil, M{"json": "←t_j.json"})
		f.N("t_empty", "value.is_empty", nil, M{"value": "←t.text"})
		f.N("if_t_empty", "flow.if", nil, M{"condition": "←t_empty.result"})
		f.N("ret_unreadable", "function.return", nil, fail("unavailable", "réponse illisible d'OpenSubtitles"))
		f.N("base_j", "json.get", M{"path": "base_url"}, M{"json": "←doc.json"})
		f.N("base", "json.text", nil, M{"json": "←base_j.json"})
		f.N("is_vip", "text.equals", nil, M{"a": "←base.text", "b": "vip-api.opensubtitles.com"})
		f.N("keep_token", "var.set", M{"name": "token"}, M{"value": "←t.text"})
		f.N("keep_vip", "var.set", M{"name": "vip"}, M{"value": "←is_vip.result"})
		// The quota of the account: asked once, at sign-in.
		f.N("info", "function.call", M{"function": "call_user"}, nil)
		f.N("info200", "number.compare", M{"op": "eq"}, M{"a": "←info.status", "b": 200})
		f.N("info_ok", "bool.logic", M{"op": "and"}, M{"a": "←info.ok", "b": "←info200.result"})
		f.N("if_info", "flow.if", nil, M{"condition": "←info_ok.result"})
		f.N("i_try", "flow.try", nil, nil)
		f.N("i_doc", "json.parse", nil, M{"text": "←info.body"})
		f.N("i_rem_j", "json.get", M{"path": "data.remaining_downloads"}, M{"json": "←i_doc.json"})
		f.N("if_rem", "flow.if", nil, M{"condition": "←i_rem_j.ok"})
		f.N("i_rem_t", "json.text", nil, M{"json": "←i_rem_j.json"})
		f.N("i_rem", "number.parse", nil, M{"text": "←i_rem_t.text"})
		f.N("i_rem_pos", "number.math", M{"op": "max"}, M{"a": "←i_rem.number", "b": 0})
		f.N("midnight", "function.call", M{"function": "midnight"}, nil)
		f.N("keep_rem", "var.set", M{"name": "remaining"}, M{"value": "←i_rem_pos.result"})
		f.N("keep_reset", "var.set", M{"name": "reset"}, M{"value": "←midnight.at"})
		f.N("ret_signed", "function.return", nil, okay)
		f.Then("entry", "if_nothing.true", "ret_ok")
		f.Then("if_nothing.false", "post", "if_sent.false", "ret_sent")
		f.Then("if_sent.true", "if_denied.true", "ret_denied")
		f.Then("if_denied.false", "if200.false", "ret_http")
		f.Then("if200.true", "try.body", "if_t_empty.true", "ret_unreadable")
		f.Then("if_t_empty.false", "keep_token", "keep_vip", "info", "if_info.true", "i_try.body", "if_rem.true", "midnight", "keep_rem", "keep_reset", "ret_signed")
		f.Then("if_info.false", "ret_signed")
		f.Then("if_rem.false", "ret_signed")
		f.Then("i_try.catch", "ret_signed")
		f.Then("try.catch", "ret_unreadable")
	})

	// A request with the account: signed in again once, when its token expired.
	retried := func(name string, params []blueprintParam) {
		args := M{}
		for _, p := range params {
			args[p.Name] = "←entry." + p.Name
		}
		b.Func("signed_"+name, params, answer, func(f *build.B) {
			f.N("entry", "function.entry", nil, nil)
			f.N("first", "function.call", M{"function": "call_" + name}, args)
			f.N("is401", "number.compare", M{"op": "eq"}, M{"a": "←first.status", "b": 401})
			f.N("user_raw", "settings.get", M{"key": "username"}, nil)
			f.N("user", "text.transform", M{"op": "trim"}, M{"text": "←user_raw.value"})
			f.N("no_user", "value.is_empty", nil, M{"value": "←user.text"})
			f.N("has_user", "bool.not", nil, M{"a": "←no_user.result"})
			f.N("expired", "bool.logic", M{"op": "and"}, M{"a": "←is401.result", "b": "←has_user.result"})
			f.N("again", "bool.logic", M{"op": "and"}, M{"a": "←expired.result", "b": "←first.ok"})
			f.N("if_again", "flow.if", nil, M{"condition": "←again.result"})
			f.N("ret_first", "function.return", nil, M{"ok": "←first.ok", "kind": "←first.kind", "message": "←first.message", "retry_after": "←first.retry_after",
				"status": "←first.status", "body": "←first.body"})
			f.N("forget", "function.call", M{"function": "forget"}, nil)
			f.N("login", "function.call", M{"function": "login"}, nil)
			f.N("if_login", "flow.if", nil, M{"condition": "←login.ok"})
			f.N("ret_login", "function.return", nil, M{"ok": false, "kind": "←login.kind", "message": "←login.message", "retry_after": "←login.retry_after",
				"status": 0, "body": ""})
			f.N("second", "function.call", M{"function": "call_" + name}, args)
			f.N("ret_second", "function.return", nil, M{"ok": "←second.ok", "kind": "←second.kind", "message": "←second.message", "retry_after": "←second.retry_after",
				"status": "←second.status", "body": "←second.body"})
			f.Then("entry", "first", "if_again.false", "ret_first")
			f.Then("if_again.true", "forget", "login", "if_login.false", "ret_login")
			f.Then("if_login.true", "second", "ret_second")
		})
	}
	retried("search", []blueprintParam{build.P("q", "text")})
	retried("download", []blueprintParam{build.P("body", "text")})

	// An id as OpenSubtitles reads it: digits only, without "tt" nor leading zeros.
	b.Func("numeric", []blueprintParam{build.P("id", "text")}, []blueprintParam{build.P("n", "text")}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("trim", "text.transform", M{"op": "trim"}, M{"text": "←entry.id"})
		f.N("lower", "text.transform", M{"op": "lower"}, M{"text": "←trim.text"})
		f.N("no_tt", "text.regex", M{"pattern": `^tt`, "op": "replace"}, M{"text": "←lower.text", "replacement": ""})
		f.N("no_zero", "text.regex", M{"pattern": `^0+`, "op": "replace"}, M{"text": "←no_tt.text", "replacement": ""})
		f.N("digits", "text.regex", M{"pattern": `^[0-9]{1,19}$`, "op": "match"}, M{"text": "←no_zero.text"})
		f.N("n", "value.select", M{"type": "text"}, M{"condition": "←digits.result", "if_true": "←no_zero.text", "if_false": ""})
		f.N("ret", "function.return", nil, M{"n": "←n.value"})
		f.Then("entry", "ret")
	})

	// One parameter of the search, "key=value", or nothing when the value is empty.
	b.Func("param", []blueprintParam{build.P("key", "text"), build.P("value", "text")}, []blueprintParam{build.P("pair", "text")}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("lower", "text.transform", M{"op": "lower"}, M{"text": "←entry.value"})
		f.N("esc", "text.transform", M{"op": "url"}, M{"text": "←lower.text"})
		f.N("commas", "text.replace", nil, M{"text": "←esc.text", "old": "%2C", "new": ","})
		f.N("pair", "text.format", M{"template": "{k}={v}"}, M{"k": "←entry.key", "v": "←commas.text"})
		f.N("empty", "value.is_empty", nil, M{"value": "←entry.value"})
		f.N("out", "value.select", M{"type": "text"}, M{"condition": "←empty.result", "if_true": "", "if_false": "←pair.text"})
		f.N("ret", "function.return", nil, M{"pair": "←out.value"})
		f.Then("entry", "ret")
	})

	// The search: the work's ids first, its title and year only without any.
	b.N("ev_search", "event.subtitles_search", nil, nil)
	b.N("s_login", "function.call", M{"function": "login"}, nil)
	b.N("if_s_login", "flow.if", nil, M{"condition": "←s_login.ok"})
	b.N("s_login_failed", "return.refusal", nil, M{"message": "←s_login.message", "kind": "←s_login.kind", "retry_after": "←s_login.retry_after"})
	num := func(id, of string) { b.N(id, "function.call", M{"function": "numeric"}, M{"id": "←ev_search." + of}) }
	num("imdb", "imdb_id")
	num("tmdb", "tmdb_id")
	num("p_imdb", "parent_imdb_id")
	num("p_tmdb", "parent_tmdb_id")
	b.N("episode", "text.equals", nil, M{"a": "←ev_search.kind", "b": "episode"})
	b.N("has_imdb", "value.is_empty", nil, M{"value": "←imdb.n"})
	b.N("ep_own", "bool.logic", M{"op": "and"}, M{"a": "←episode.result", "b": "←has_imdb_not.result"})
	b.N("has_imdb_not", "bool.not", nil, M{"a": "←has_imdb.result"})
	b.N("ep_parent", "bool.logic", M{"op": "and"}, M{"a": "←episode.result", "b": "←has_imdb.result"})
	b.N("movie", "bool.not", nil, M{"a": "←episode.result"})
	b.N("movie_tmdb", "bool.logic", M{"op": "and"}, M{"a": "←movie.result", "b": "←has_imdb.result"})
	sel := func(id, cond, value string) {
		b.N(id, "value.select", M{"type": "text"}, M{"condition": cond, "if_true": value, "if_false": ""})
	}
	b.N("use_imdb", "bool.logic", M{"op": "or"}, M{"a": "←movie.result", "b": "←ep_own.result"})
	sel("v_imdb", "←use_imdb.result", "←imdb.n")
	sel("v_tmdb", "←movie_tmdb.result", "←tmdb.n")
	sel("v_p_imdb", "←ep_parent.result", "←p_imdb.n")
	sel("v_p_tmdb", "←ep_parent.result", "←p_tmdb.n")
	numberText := func(id, of string) {
		b.N(id+"_pos", "number.compare", M{"op": "gt"}, M{"a": "←ev_search." + of, "b": 0})
		b.N(id+"_t", "number.format", M{"style": "plain"}, M{"number": "←ev_search." + of})
		b.N(id+"_ok", "bool.logic", M{"op": "and"}, M{"a": "←" + id + "_pos.result", "b": "←ep_parent.result"})
		sel(id, "←"+id+"_ok.result", "←"+id+"_t.text")
	}
	numberText("v_season", "season")
	numberText("v_episode", "episode")
	// Without any id: the title and the year.
	b.N("ids", "text.format", M{"template": "{a}{b}{c}{d}"}, M{"a": "←v_imdb.value", "b": "←v_tmdb.value", "c": "←v_p_imdb.value", "d": "←v_p_tmdb.value"})
	b.N("no_ids", "value.is_empty", nil, M{"value": "←ids.text"})
	sel("v_query", "←no_ids.result", "←ev_search.title")
	b.N("year_pos", "number.compare", M{"op": "gt"}, M{"a": "←ev_search.year", "b": 0})
	b.N("year_t", "number.format", M{"style": "plain"}, M{"number": "←ev_search.year"})
	b.N("year_ok", "bool.logic", M{"op": "and"}, M{"a": "←year_pos.result", "b": "←no_ids.result"})
	sel("v_year", "←year_ok.result", "←year_t.text")
	b.N("langs", "text.join", nil, M{"list": "←ev_search.languages", "separator": ","})
	// The languages go as they are; the other values in lower case.
	b.N("langs_esc", "text.transform", M{"op": "url"}, M{"text": "←langs.text"})
	b.N("langs_commas", "text.replace", nil, M{"text": "←langs_esc.text", "old": "%2C", "new": ","})
	b.N("p_langs", "text.format", M{"template": "languages={l}"}, M{"l": "←langs_commas.text"})
	pairs := []string{}
	for _, x := range []struct{ id, key, value string }{
		{"pr_imdb", "imdb_id", "←v_imdb.value"}, {"pr_tmdb", "tmdb_id", "←v_tmdb.value"}, {"pr_p_imdb", "parent_imdb_id", "←v_p_imdb.value"},
		{"pr_p_tmdb", "parent_tmdb_id", "←v_p_tmdb.value"}, {"pr_season", "season_number", "←v_season.value"}, {"pr_episode", "episode_number", "←v_episode.value"},
		{"pr_hash", "moviehash", "←ev_search.moviehash"}, {"pr_query", "query", "←v_query.value"}, {"pr_year", "year", "←v_year.value"},
	} {
		b.N(x.id, "function.call", M{"function": "param"}, M{"key": x.key, "value": x.value})
		pairs = append(pairs, x.id)
	}
	items := M{"item_1": "←p_langs.text"}
	for i, id := range pairs {
		items["item_"+itoa(i+2)] = "←" + id + ".pair"
	}
	b.N("all", "list.make", M{"count": len(pairs) + 1, "type": "text"}, items)
	b.N("given", "list.filter", M{"type": "text", "op": "not_empty"}, M{"list": "←all.list"})
	b.N("sorted", "list.sort", M{"type": "text", "order": "asc"}, M{"list": "←given.list"})
	b.N("q", "text.join", nil, M{"list": "←sorted.list", "separator": "&"})
	b.N("s_call", "function.call", M{"function": "signed_search"}, M{"q": "←q.text"})
	b.N("if_s_call", "flow.if", nil, M{"condition": "←s_call.ok"})
	b.N("s_failed", "return.refusal", nil, M{"message": "←s_call.message", "kind": "←s_call.kind", "retry_after": "←s_call.retry_after"})
	b.N("s200", "number.compare", M{"op": "eq"}, M{"a": "←s_call.status", "b": 200})
	b.N("if_s200", "flow.if", nil, M{"condition": "←s200.result"})
	b.N("s_refusal", "function.call", M{"function": "refusal"}, M{"status": "←s_call.status", "body": "←s_call.body"})
	b.N("s_refused", "return.refusal", nil, M{"message": "←s_refusal.message", "kind": "←s_refusal.kind"})
	b.N("s_try", "flow.try", nil, nil)
	b.N("s_doc", "json.parse", nil, M{"text": "←s_call.body"})
	b.N("data_j", "json.get", M{"path": "data"}, M{"json": "←s_doc.json"})
	b.N("data", "json.items", nil, M{"json": "←data_j.json"})
	b.N("clear", "var.set", M{"name": "results"}, M{"value": "←none.list"})
	b.N("none", "list.make", M{"count": 0, "type": "record"}, nil)
	b.N("each", "flow.for_each", M{"type": "json"}, M{"list": "←data.list"})
	attr := func(id, path string) {
		b.N(id+"_j", "json.get", M{"path": "attributes." + path}, M{"json": "←each.item"})
		b.N(id, "json.text", nil, M{"json": "←" + id + "_j.json"})
	}
	b.N("files_j", "json.get", M{"path": "attributes.files"}, M{"json": "←each.item"})
	b.N("files", "json.items", nil, M{"json": "←files_j.json"})
	b.N("files_count", "list.count", nil, M{"list": "←files.list"})
	// In several parts: no single file to play.
	b.N("single", "number.compare", M{"op": "eq"}, M{"a": "←files_count.count", "b": 1})
	b.N("if_single", "flow.if", nil, M{"condition": "←single.result"})
	attr("a_id", "files.0.file_id")
	attr("a_lang", "language")
	attr("a_release", "release")
	attr("a_dl", "download_count")
	attr("a_hi", "hearing_impaired")
	attr("a_hash", "moviehash_match")
	attr("a_ai", "ai_translated")
	attr("a_mt", "machine_translated")
	attr("a_fps", "fps")
	truth := func(id, of string) { b.N(id, "text.equals", nil, M{"a": "←" + of + ".text", "b": "true"}) }
	truth("hi", "a_hi")
	truth("hash", "a_hash")
	truth("ai", "a_ai")
	truth("mt", "a_mt")
	b.N("machine", "bool.logic", M{"op": "or"}, M{"a": "←ai.result", "b": "←mt.result"})
	b.N("dl", "number.parse", nil, M{"text": "←a_dl.text"})
	b.N("fps", "number.parse", nil, M{"text": "←a_fps.text"})
	b.N("result", "record.make", M{"fields": []string{"id", "language", "release", "downloads", "hearing_impaired", "hash_match", "machine_made", "fps"}},
		M{"id": "←a_id.text", "language": "←a_lang.text", "release": "←a_release.text", "downloads": "←dl.number", "hearing_impaired": "←hi.result",
			"hash_match": "←hash.result", "machine_made": "←machine.result", "fps": "←fps.number"})
	b.N("so_far", "var.get", M{"name": "results"}, nil)
	b.N("more", "list.append", M{"type": "record"}, M{"list": "←so_far.value", "item": "←result.record"})
	b.N("add", "var.set", M{"name": "results"}, M{"value": "←more.list"})
	b.N("found", "var.get", M{"name": "results"}, nil)
	b.N("s_known", "function.call", M{"function": "known"}, nil)
	b.N("if_s_known", "flow.if", nil, M{"condition": "←s_known.has"})
	credit := "Subtitles provided by OpenSubtitles.com"
	b.N("s_ret_quota", "return.subtitles", nil, M{"results": "←found.value", "credit": credit, "quota": "←s_known.quota"})
	b.N("s_ret", "return.subtitles", nil, M{"results": "←found.value", "credit": credit})
	b.N("s_unreadable", "return.refusal", M{"kind": "unavailable"}, M{"message": "réponse illisible d'OpenSubtitles"})
	b.Then("ev_search", "s_login", "if_s_login.false", "s_login_failed")
	b.Then("if_s_login.true", "imdb", "tmdb", "p_imdb", "p_tmdb", "pr_imdb", "pr_tmdb", "pr_p_imdb", "pr_p_tmdb", "pr_season", "pr_episode", "pr_hash", "pr_query", "pr_year",
		"s_call", "if_s_call.false", "s_failed")
	b.Then("if_s_call.true", "if_s200.false", "s_refusal", "s_refused")
	b.Then("if_s200.true", "s_try.body", "clear", "each.body", "if_single.true", "add")
	b.Then("each.done", "s_known", "if_s_known.true", "s_ret_quota")
	b.Then("if_s_known.false", "s_ret")
	b.Then("s_try.catch", "s_unreadable")

	// One file: its link asked for, then the file itself.
	b.N("ev_fetch", "event.subtitles_fetch", nil, nil)
	b.N("f_digits", "text.regex", M{"pattern": `^0*[1-9][0-9]{0,17}$`, "op": "match"}, M{"text": "←ev_fetch.id"})
	b.N("if_f_id", "flow.if", nil, M{"condition": "←f_digits.result"})
	b.N("f_unknown", "return.refusal", M{"kind": "refused"}, M{"message": "Référence de sous-titres inconnue."})
	b.N("f_login", "function.call", M{"function": "login"}, nil)
	b.N("if_f_login", "flow.if", nil, M{"condition": "←f_login.ok"})
	b.N("f_login_failed", "return.refusal", nil, M{"message": "←f_login.message", "kind": "←f_login.kind", "retry_after": "←f_login.retry_after"})
	b.N("f_n", "number.parse", nil, M{"text": "←ev_fetch.id"})
	b.N("f_n_t", "number.format", M{"style": "plain"}, M{"number": "←f_n.number"})
	b.N("f_body", "text.format", M{"template": `{"file_id":{n},"sub_format":"srt"}`}, M{"n": "←f_n_t.text"})
	b.N("f_call", "function.call", M{"function": "signed_download"}, M{"body": "←f_body.text"})
	b.N("if_f_call", "flow.if", nil, M{"condition": "←f_call.ok"})
	b.N("f_failed", "return.refusal", nil, M{"message": "←f_call.message", "kind": "←f_call.kind", "retry_after": "←f_call.retry_after"})
	b.N("f_doc_try", "flow.try", nil, nil)
	b.N("f_doc", "json.parse", nil, M{"text": "←f_call.body"})
	b.N("keep_doc", "var.set", M{"name": "doc"}, M{"value": "←f_doc.json"})
	b.Var("doc", "json", "run", nil)
	b.N("doc", "var.get", M{"name": "doc"}, nil)
	dget := func(id, path string) {
		b.N(id+"_j", "json.get", M{"path": path}, M{"json": "←doc.value"})
		b.N(id, "json.text", nil, M{"json": "←" + id + "_j.json"})
	}
	dget("link", "link")
	dget("file_name", "file_name")
	dget("rem_t", "remaining")
	dget("reset_t", "reset_time_utc")
	b.N("rem", "number.parse", nil, M{"text": "←rem_t.text"})
	b.N("reset_given", "date.parse", nil, M{"text": "←reset_t.text"})
	b.N("f_midnight", "function.call", M{"function": "midnight"}, nil)
	b.N("reset", "value.select", M{"type": "date"}, M{"condition": "←reset_given.ok", "if_true": "←reset_given.date", "if_false": "←f_midnight.at"})
	b.N("is406", "number.compare", M{"op": "eq"}, M{"a": "←f_call.status", "b": 406})
	b.N("negative", "number.compare", M{"op": "lt"}, M{"a": "←rem.number", "b": 0})
	b.N("neg_given", "bool.logic", M{"op": "and"}, M{"a": "←negative.result", "b": "←rem_t_j.ok"})
	b.N("spent", "bool.logic", M{"op": "or"}, M{"a": "←is406.result", "b": "←neg_given.result"})
	b.N("if_spent", "flow.if", nil, M{"condition": "←spent.result"})
	b.N("q_zero", "var.set", M{"name": "remaining"}, M{"value": 0})
	b.N("q_reset", "var.set", M{"name": "reset"}, M{"value": "←reset.value"})
	b.N("now", "date.now", nil, nil)
	b.N("until", "date.diff", M{"unit": "seconds"}, M{"from": "←now.date", "to": "←reset.value"})
	b.N("when", "date.format", M{"format": "time"}, M{"date": "←reset.value"})
	b.N("user_raw", "settings.get", M{"key": "username"}, nil)
	b.N("has_account", "value.is_empty", nil, M{"value": "←user_raw.value"})
	b.N("if_account", "flow.if", nil, M{"condition": "←has_account.result"})
	b.N("spent_mine", "text.format", M{"template": "OpenSubtitles : les téléchargements du jour de ce compte sont épuisés. Ils reviennent à {w} UTC."}, M{"w": "←when.text"})
	b.N("spent_free", "text.format", M{"template": "OpenSubtitles : les téléchargements gratuits du jour sont épuisés pour ce serveur. Ils reviennent à {w} UTC. Un compte OpenSubtitles, même gratuit, en donne davantage : renseignez-le dans les réglages du module."},
		M{"w": "←when.text"})
	b.N("f_quota_mine", "return.refusal", M{"kind": "quota"}, M{"message": "←spent_mine.text", "retry_after": "←until.amount"})
	b.N("f_quota_free", "return.refusal", M{"kind": "quota"}, M{"message": "←spent_free.text", "retry_after": "←until.amount"})
	b.N("f200", "number.compare", M{"op": "eq"}, M{"a": "←f_call.status", "b": 200})
	b.N("if_f200", "flow.if", nil, M{"condition": "←f200.result"})
	b.N("f_refusal", "function.call", M{"function": "refusal"}, M{"status": "←f_call.status", "body": "←f_call.body"})
	b.N("f_refused", "return.refusal", nil, M{"message": "←f_refusal.message", "kind": "←f_refusal.kind"})
	b.N("no_link", "value.is_empty", nil, M{"value": "←link.text"})
	b.N("if_no_link", "flow.if", nil, M{"condition": "←no_link.result"})
	b.N("f_unreadable", "return.refusal", M{"kind": "unavailable"}, M{"message": "réponse illisible d'OpenSubtitles"})
	b.N("if_rem", "flow.if", nil, M{"condition": "←rem_t_j.ok"})
	b.N("q_left", "var.set", M{"name": "remaining"}, M{"value": "←rem.number"})
	b.N("q_left_reset", "var.set", M{"name": "reset"}, M{"value": "←reset.value"})
	// The file is on the service's own host: only its path comes from the answer.
	b.N("path", "text.regex", M{"pattern": `^https://www\.opensubtitles\.com(/[^#\s]*)$`, "op": "find"}, M{"text": "←link.text"})
	b.N("if_path", "flow.if", nil, M{"condition": "←path.ok"})
	b.N("f_elsewhere", "return.refusal", M{"kind": "unavailable"}, M{"message": "le fichier de sous-titres est injoignable : il n'est pas sur www.opensubtitles.com"})
	b.N("g_try", "flow.try", nil, nil)
	b.N("file", "http.request", M{"method": "GET", "url": "https://www.opensubtitles.com{+path}", "headers": []string{"X-User-Agent"}},
		M{"path": "←path.found", "header_1": agent})
	b.N("g200", "number.compare", M{"op": "eq"}, M{"a": "←file.status", "b": 200})
	b.N("if_g200", "flow.if", nil, M{"condition": "←g200.result"})
	b.N("g_code", "number.format", M{"style": "plain"}, M{"number": "←file.status"})
	b.N("g_why", "text.format", M{"template": "le fichier de sous-titres a répondu HTTP {c}"}, M{"c": "←g_code.text"})
	b.N("f_http", "return.refusal", M{"kind": "unavailable"}, M{"message": "←g_why.text"})
	b.N("g_down", "text.format", M{"template": "le fichier de sous-titres est injoignable : {e}"}, M{"e": "←g_try.error"})
	b.N("f_down", "return.refusal", M{"kind": "unavailable"}, M{"message": "←g_down.text"})
	b.N("f_known", "function.call", M{"function": "known"}, nil)
	b.N("if_f_known", "flow.if", nil, M{"condition": "←f_known.has"})
	b.N("f_ret_quota", "return.subtitle_file", nil, M{"name": "←file_name.text", "data": "←file.body", "quota": "←f_known.quota"})
	b.N("f_ret", "return.subtitle_file", nil, M{"name": "←file_name.text", "data": "←file.body"})
	b.Then("ev_fetch", "if_f_id.false", "f_unknown")
	b.Then("if_f_id.true", "f_login", "if_f_login.false", "f_login_failed")
	b.Then("if_f_login.true", "f_call", "if_f_call.false", "f_failed")
	b.Then("if_f_call.true", "f_doc_try.body", "keep_doc", "f_midnight", "if_spent.true", "q_zero", "q_reset", "if_account.false", "f_quota_mine")
	b.Then("if_account.true", "f_quota_free")
	b.Then("f_doc_try.catch", "f_midnight")
	b.Then("if_spent.false", "if_f200.false", "f_refusal", "f_refused")
	b.Then("if_f200.true", "if_no_link.true", "f_unreadable")
	b.Then("if_no_link.false", "if_rem.true", "q_left", "q_left_reset", "if_path.true", "g_try.body", "file", "if_g200.false", "f_http")
	b.Then("if_rem.false", "if_path.true")
	b.Then("if_path.false", "f_elsewhere")
	b.Then("if_g200.true", "f_known", "if_f_known.true", "f_ret_quota")
	b.Then("if_f_known.false", "f_ret")
	b.Then("g_try.catch", "f_down")

	// New settings, another account: its token is no longer valid.
	b.N("ev_settings", "event.settings_changed", nil, nil)
	b.N("c_forget", "function.call", M{"function": "forget"}, nil)
	b.Then("ev_settings", "c_forget")

	// The check signs in with the settings as they are.
	b.N("ev_check", "event.check", nil, nil)
	b.N("c_key", "settings.get", M{"key": "api_key"}, nil)
	b.N("c_has_key", "secret.is_set", nil, M{"secret": "←c_key.value"})
	b.N("if_c_key", "flow.if", nil, M{"condition": "←c_has_key.result"})
	b.N("c_setup_key", "return.check", M{"state": "setup_needed"}, M{"message": "Renseignez la clé d'application OpenSubtitles dans les réglages du module."})
	b.N("c_login", "function.call", M{"function": "login"}, nil)
	b.N("if_c_ok", "flow.if", nil, M{"condition": "←c_login.ok"})
	b.N("c_ok", "return.check", M{"state": "ok"}, nil)
	b.N("c_setup", "return.check", M{"state": "setup_needed"}, M{"message": "←c_login.message"})
	b.Then("ev_check", "if_c_key.false", "c_setup_key")
	b.Then("if_c_key.true", "c_login", "if_c_ok.true", "c_ok")
	b.Then("if_c_ok.false", "c_setup")
	return b
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}
