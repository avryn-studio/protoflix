package examples

import (
	"protoflix/server/internal/blueprint/build"
)

// Downloads is the policy of server/internal/downloads, as a graph: the route a
// link takes when the person does not choose (the debrid account for file hosts
// and torrents when the administrator says so, other magnets to a client, the
// rest direct), and the name it starts with. The rest stays the server's. A
// test compares it with the server's own choice (internal/downloads).
func Downloads() *build.B {
	b := build.New()
	const hosters = `1fichier|uptobox|rapidgator|turbobit|nitroflare|uploaded|mega\.nz|mega\.co|mediafire|katfile|ddownload|fikper|hexupload|filefactory|dailyuploads|send\.cm|doodstream|uploady`
	b.N("ev", "event.downloads_route", nil, nil)
	b.N("magnet", "text.equals", nil, M{"a": "←ev.kind", "b": "magnet"})
	b.N("link", "text.equals", nil, M{"a": "←ev.kind", "b": "url"})

	// A file host, by the name of the link's machine.
	b.N("host", "text.regex", M{"pattern": `^[A-Za-z][A-Za-z0-9+.-]*://(?:[^@/?#]*@)?([^/?#:]*)`, "op": "find"}, M{"text": "←ev.source"})
	b.N("host_lower", "text.transform", M{"op": "lower"}, M{"text": "←host.found"})
	b.N("hoster", "text.regex", M{"pattern": hosters, "op": "match"}, M{"text": "←host_lower.text"})
	// Or one of those the debrid provider lists (trbt.cc for turbobit...).
	b.N("hoster_any", "bool.logic", M{"op": "or"}, M{"a": "←hoster.result", "b": "←ev.hoster"})

	// The route.
	b.N("t1", "bool.logic", M{"op": "and"}, M{"a": "←magnet.result", "b": "←ev.route_torrents"})
	b.N("h1", "bool.logic", M{"op": "and"}, M{"a": "←link.result", "b": "←ev.route_hosters"})
	b.N("h2", "bool.logic", M{"op": "and"}, M{"a": "←h1.result", "b": "←hoster_any.result"})
	b.N("worth", "bool.logic", M{"op": "or"}, M{"a": "←t1.result", "b": "←h2.result"})
	b.N("to_debrid", "bool.logic", M{"op": "and"}, M{"a": "←ev.debrid", "b": "←worth.result"})
	b.N("to_client", "bool.logic", M{"op": "and"}, M{"a": "←magnet.result", "b": "←ev.client"})
	b.N("other", "value.select", M{"type": "text"}, M{"condition": "←to_client.result", "if_true": "client", "if_false": "direct"})
	b.N("route", "value.select", M{"type": "text"}, M{"condition": "←to_debrid.result", "if_true": "debrid", "if_false": "←other.value"})

	// The name: a magnet's « dn », or the last part of the link's path.
	b.N("dn", "text.regex", M{"pattern": `[?&]dn=([^&#]*)`, "op": "find"}, M{"text": "←ev.source"})
	b.N("dn_text", "text.transform", M{"op": "unescape_query"}, M{"text": "←dn.found"})
	b.N("dn_trim", "text.transform", M{"op": "trim"}, M{"text": "←dn_text.text"})
	b.N("path", "text.regex", M{"pattern": `^[A-Za-z][A-Za-z0-9+.-]*://[^/?#]*([^?#]*)`, "op": "find"}, M{"text": "←ev.source"})
	// Decoded first, as the server reads an address; its last part decoded once more.
	b.N("path_text", "text.transform", M{"op": "unescape_path"}, M{"text": "←path.found"})
	b.N("base", "text.regex", M{"pattern": `([^/]*)/*$`, "op": "find"}, M{"text": "←path_text.text"})
	b.N("base_text", "text.transform", M{"op": "unescape_path"}, M{"text": "←base.found"})
	b.N("name", "value.select", M{"type": "text"}, M{"condition": "←magnet.result", "if_true": "←dn_trim.text", "if_false": "←base_text.text"})
	b.N("ret", "return.downloads_route", nil, M{"route": "←route.value", "name": "←name.value"})
	b.Then("ev", "ret")
	return b
}
