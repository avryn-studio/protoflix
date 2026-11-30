package examples

import (
	"protoflix/server/internal/blueprint/build"
)

// MusicBrainz does what server/internal/metadata/musicbrainz does, as a graph:
// the albums of a music library found on MusicBrainz (one request every 1.1 s,
// as it asks), and their covers from the Cover Art Archive, which sends them on
// to archive.org's machines: any public address, through the server. A test
// runs both on the same answers (internal/metadata/musicbrainz).
func MusicBrainz() *build.B {
	b := build.New()
	const mbid = `^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`
	b.Var("last", "date", "session", nil)
	b.Var("list", "list<record>", "run", []any{})

	// A phrase of the search syntax: quoted, its special characters escaped.
	b.Func("phrase", []blueprintParam{build.P("text", "text")}, []blueprintParam{build.P("phrase", "text")}, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("esc", "text.regex", M{"pattern": `[+\-&|!(){}\[\]^"~*?:\\/]`, "op": "replace"}, M{"text": "←entry.text", "replacement": `\$0`})
		f.N("q", "text.format", M{"template": `"{t}"`}, M{"t": "←esc.text"})
		f.N("ret", "function.return", nil, M{"phrase": "←q.text"})
		f.Then("entry", "ret")
	})
	// 1.1 s between two searches, as MusicBrainz asks of everyone.
	b.Func("pace", nil, nil, func(f *build.B) {
		f.N("entry", "function.entry", nil, nil)
		f.N("last", "var.get", M{"name": "last"}, nil)
		f.N("now", "date.now", nil, nil)
		f.N("since", "date.diff", M{"unit": "seconds"}, M{"from": "←last.value", "to": "←now.date"})
		f.N("since_ms", "number.math", M{"op": "mul"}, M{"a": "←since.amount", "b": 1000})
		f.N("left", "number.math", M{"op": "sub"}, M{"a": 1100, "b": "←since_ms.result"})
		f.N("soon", "number.compare", M{"op": "gt"}, M{"a": "←left.result", "b": 0})
		f.N("if_soon", "flow.if", nil, M{"condition": "←soon.result"})
		f.N("wait", "flow.wait", nil, M{"ms": "←left.result"})
		f.N("then", "date.now", nil, nil)
		f.N("keep", "var.set", M{"name": "last"}, M{"value": "←then.date"})
		f.N("ret", "function.return", nil, nil)
		f.Then("entry", "if_soon.true", "wait", "keep", "ret")
		f.Then("if_soon.false", "keep")
	})

	// The search: 25 releases at most, by album and artist.
	b.N("ev_search", "event.music_search", nil, nil)
	b.N("album", "function.call", M{"function": "phrase"}, M{"text": "←ev_search.album"})
	b.N("artist", "function.call", M{"function": "phrase"}, M{"text": "←ev_search.artist"})
	b.N("query", "text.format", M{"template": "release:{a} AND artist:{b}"}, M{"a": "←album.phrase", "b": "←artist.phrase"})
	b.N("pace", "function.call", M{"function": "pace"}, nil)
	b.N("try", "flow.try", nil, nil)
	b.N("ask", "http.request", M{"method": "GET", "url": "https://musicbrainz.org/ws/2/release/?fmt=json&limit=25&query={q}", "headers": []string{"Accept"}},
		M{"q": "←query.text", "header_1": "application/json"})
	b.N("code", "number.format", M{"style": "plain"}, M{"number": "←ask.status"})
	b.N("is200", "number.compare", M{"op": "eq"}, M{"a": "←ask.status", "b": 200})
	b.N("if200", "flow.if", nil, M{"condition": "←is200.result"})
	b.N("why", "text.format", M{"template": "MusicBrainz a répondu HTTP {c}"}, M{"c": "←code.text"})
	b.N("failed", "return.refusal", M{"kind": "unavailable"}, M{"message": "←why.text"})
	b.N("doc", "json.parse", nil, M{"text": "←ask.body"})
	b.N("releases_j", "json.get", M{"path": "releases"}, M{"json": "←doc.json"})
	b.N("releases", "json.items", nil, M{"json": "←releases_j.json"})
	b.N("clear", "var.set", M{"name": "list"}, M{"value": "←none.list"})
	b.N("none", "list.make", M{"count": 0, "type": "record"}, nil)
	b.N("each", "flow.for_each", M{"type": "json"}, M{"list": "←releases.list"})
	get := func(id, path string) {
		b.N(id+"_j", "json.get", M{"path": path}, M{"json": "←each.item"})
		b.N(id, "json.text", nil, M{"json": "←" + id + "_j.json"})
	}
	get("r_id", "id")
	get("r_group", "release-group.id")
	get("r_title", "title")
	get("r_date", "date")
	get("r_score_t", "score")
	get("r_tracks_t", "track-count")
	b.N("r_score", "number.parse", nil, M{"text": "←r_score_t.text"})
	b.N("r_tracks", "number.parse", nil, M{"text": "←r_tracks_t.text"})
	// The artists credited, one after the other.
	b.N("credits_j", "json.get", M{"path": "artist-credit"}, M{"json": "←each.item"})
	b.N("credits", "json.items", nil, M{"json": "←credits_j.json"})
	b.N("names", "list.make", M{"count": 0, "type": "text"}, nil)
	b.Var("names", "list<text>", "run", []any{})
	b.N("n_clear", "var.set", M{"name": "names"}, M{"value": "←names.list"})
	b.N("n_each", "flow.for_each", M{"type": "json"}, M{"list": "←credits.list"})
	b.N("n_j", "json.get", M{"path": "name"}, M{"json": "←n_each.item"})
	b.N("n", "json.text", nil, M{"json": "←n_j.json"})
	b.N("n_so_far", "var.get", M{"name": "names"}, nil)
	b.N("n_more", "list.append", M{"type": "text"}, M{"list": "←n_so_far.value", "item": "←n.text"})
	b.N("n_add", "var.set", M{"name": "names"}, M{"value": "←n_more.list"})
	b.N("all_names", "var.get", M{"name": "names"}, nil)
	b.N("artist_text", "text.join", nil, M{"list": "←all_names.value", "separator": " "})
	b.N("rec", "record.make", M{"fields": []string{"id", "group_id", "title", "artist", "date", "score", "tracks"}},
		M{"id": "←r_id.text", "group_id": "←r_group.text", "title": "←r_title.text", "artist": "←artist_text.text", "date": "←r_date.text",
			"score": "←r_score.number", "tracks": "←r_tracks.number"})
	b.N("so_far", "var.get", M{"name": "list"}, nil)
	b.N("more", "list.append", M{"type": "record"}, M{"list": "←so_far.value", "item": "←rec.record"})
	b.N("add", "var.set", M{"name": "list"}, M{"value": "←more.list"})
	b.N("found", "var.get", M{"name": "list"}, nil)
	b.N("ret", "return.music_releases", nil, M{"releases": "←found.value"})
	b.N("down_why", "text.format", M{"template": "MusicBrainz injoignable : {e}"}, M{"e": "←try.error"})
	b.N("down", "return.refusal", M{"kind": "unavailable"}, M{"message": "←down_why.text"})
	b.Then("ev_search", "album", "artist", "pace", "try.body", "ask", "if200.false", "failed")
	b.Then("if200.true", "clear", "each.body", "n_clear", "n_each.body", "n_add")
	b.Then("n_each.done", "add")
	b.Then("each.done", "ret")
	b.Then("try.catch", "down")

	// A cover, 500 pixels wide, wherever the archive keeps it.
	b.N("ev_cover", "event.music_cover", nil, nil)
	b.N("id_ok", "text.regex", M{"pattern": mbid, "op": "match"}, M{"text": "←ev_cover.id"})
	b.N("kind_ok", "text.regex", M{"pattern": `^(release|release-group)$`, "op": "match"}, M{"text": "←ev_cover.kind"})
	b.N("both_ok", "bool.logic", M{"op": "and"}, M{"a": "←id_ok.result", "b": "←kind_ok.result"})
	b.N("if_ok", "flow.if", nil, M{"condition": "←both_ok.result"})
	b.N("unknown", "return.refusal", M{"kind": "not_found"}, M{"message": "pas de pochette"})
	b.N("c_url", "text.format", M{"template": "https://coverartarchive.org/{k}/{i}/front-500"}, M{"k": "←ev_cover.kind", "i": "←ev_cover.id"})
	b.N("c_try", "flow.try", nil, nil)
	b.N("c_ask", "http.public", M{"method": "GET"}, M{"url": "←c_url.text"})
	b.N("c_code", "number.format", M{"style": "plain"}, M{"number": "←c_ask.status"})
	b.N("c_which", "flow.switch", M{"cases": []string{"200", "404", "400"}}, M{"value": "←c_code.text"})
	b.N("c_ret", "return.music_cover", nil, M{"data": "←c_ask.body"})
	b.N("c_none", "return.refusal", M{"kind": "not_found"}, M{"message": "pas de pochette"})
	b.N("c_other_why", "text.format", M{"template": "la pochette a répondu HTTP {c}"}, M{"c": "←c_code.text"})
	b.N("c_other", "return.refusal", M{"kind": "unavailable"}, M{"message": "←c_other_why.text"})
	b.N("c_down_why", "text.format", M{"template": "pochette injoignable : {e}"}, M{"e": "←c_try.error"})
	b.N("c_down", "return.refusal", M{"kind": "unavailable"}, M{"message": "←c_down_why.text"})
	b.Then("ev_cover", "if_ok.false", "unknown")
	b.Then("if_ok.true", "c_try.body", "c_ask", "c_which.case_1", "c_ret")
	b.Then("c_which.case_2", "c_none")
	b.Then("c_which.case_3", "c_none")
	b.Then("c_which.default", "c_other")
	b.Then("c_try.catch", "c_down")
	return b
}
