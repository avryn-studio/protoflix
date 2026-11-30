package examples

import (
	"fmt"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/build"
)

// Hostile is a graph that must be refused, and why.
type Hostile struct {
	Description string
	Code        string // the blueprint.Error code
	Graph       func() *build.B
}

// HostileManifest is the manifest the hostile graphs are checked against: a secret
// key, an address set by the administrator, one page.
const HostileManifest = `{
  "settings": [
    { "key": "api_key", "label": "Clé", "type": "secret", "required": true },
    { "key": "server_url", "label": "Adresse", "type": "text", "required": true }
  ],
  "surfaces": [ { "name": "page", "placement": "nav" } ]
}
`

// page starts a graph whose page shows a text, so that only the hostile part is
// wrong.
func page(body func(b *build.B)) func() *build.B {
	return func() *build.B {
		b := build.New()
		b.N("ev", "event.surface_render", M{"surface": "page"}, nil)
		b.N("txt", "ui.text", nil, M{"text": "x"})
		b.N("ret", "return.page", nil, M{"blocks": "←txt.blocks"})
		body(b)
		return b
	}
}

// Hostiles are written to api/blueprints/hostile, each refused by the checks
// (and the structural ones, written by hand there, by the schema too).
var Hostiles = map[string]Hostile{
	"exec-cycle": {"A loop disguised in execution links: it would never end.", blueprint.CodeCycle, page(func(b *build.B) {
		b.N("a", "log.write", M{"level": "info"}, M{"message": "a"})
		b.N("b", "log.write", M{"level": "info"}, M{"message": "b"})
		b.Then("ev", "a", "b", "a")
	})},
	"data-cycle": {"A value computed from itself.", blueprint.CodeCycle, page(func(b *build.B) {
		b.N("a", "number.math", M{"op": "add"}, M{"a": "←b.result", "b": 1})
		b.N("b", "number.math", M{"op": "add"}, M{"a": "←a.result", "b": 1})
		b.Then("ev", "ret")
	})},
	"recursion": {"A function that calls itself.", blueprint.CodeRecursion, func() *build.B {
		b := page(func(b *build.B) { b.Then("ev", "ret") })()
		b.Func("again", nil, nil, func(f *build.B) {
			f.N("entry", "function.entry", nil, nil)
			f.N("call", "function.call", M{"function": "again"}, nil)
			f.Then("entry", "call")
		})
		return b
	}},
	"deep-functions": {"Functions nested nine deep, eight at most.", blueprint.CodeRecursion, func() *build.B {
		b := page(func(b *build.B) {
			b.N("call", "function.call", M{"function": "f1"}, nil)
			b.Then("ev", "call", "ret")
		})()
		for i := 1; i <= 9; i++ {
			b.Func(fmt.Sprintf("f%d", i), nil, nil, func(f *build.B) {
				f.N("entry", "function.entry", nil, nil)
				if i < 9 {
					f.N("call", "function.call", M{"function": fmt.Sprintf("f%d", i+1)}, nil)
					f.Then("entry", "call")
				}
			})
		}
		return b
	}},
	"secret-in-address": {"A secret put in an address, where proxies and logs would see it.", blueprint.CodeSecret, page(func(b *build.B) {
		b.N("key", "settings.get", M{"key": "api_key"}, nil)
		b.N("get", "http.request", M{"method": "GET", "url": "https://api.example.org/x?key={key}"}, M{"key": "←key.value"})
		b.Then("ev", "get", "ret")
	})},
	"secret-in-log": {"A secret written to the log.", blueprint.CodeSecret, page(func(b *build.B) {
		b.N("key", "settings.get", M{"key": "api_key"}, nil)
		b.N("log", "log.write", M{"level": "info"}, M{"message": "←key.value"})
		b.Then("ev", "log", "ret")
	})},
	"secret-on-screen": {"A secret shown on a page.", blueprint.CodeSecret, page(func(b *build.B) {
		b.N("key", "settings.get", M{"key": "api_key"}, nil)
		b.N("show", "ui.text", nil, M{"text": "←key.value"})
		b.N("ret2", "return.page", nil, M{"blocks": "←show.blocks"})
		b.Then("ev", "ret2")
	})},
	"secret-in-text": {"A secret turned into text, to leak it later.", blueprint.CodeSecret, page(func(b *build.B) {
		b.N("key", "settings.get", M{"key": "api_key"}, nil)
		b.N("conv", "convert.to", M{"to": "text"}, M{"value": "←key.value"})
		b.Then("ev", "ret")
	})},
	"secret-kept": {"A secret kept on disk, per person.", blueprint.CodeSecret, func() *build.B {
		b := page(func(b *build.B) { b.Then("ev", "ret") })()
		b.Var("stolen", "secret", "subject", nil)
		return b
	}},
	"host-from-data": {"A host chosen by a value: the server could not know where it goes.", blueprint.CodeHost, page(func(b *build.B) {
		b.N("get", "http.request", M{"method": "GET", "url": "https://{where}/collect"}, M{"where": "evil.example"})
		b.Then("ev", "get", "ret")
	})},
	"host-address": {"An address instead of a name: the cloud's metadata service.", blueprint.CodeHost, page(func(b *build.B) {
		b.N("get", "http.request", M{"method": "GET", "url": "https://169.254.169.254/latest/meta-data"}, nil)
		b.Then("ev", "get", "ret")
	})},
	"host-local": {"A name of the local network, without the administrator's setting.", blueprint.CodeHost, page(func(b *build.B) {
		b.N("get", "http.request", M{"method": "GET", "url": "https://router.local/admin"}, nil)
		b.Then("ev", "get", "ret")
	})},
	"plain-http": {"Plain HTTP to a host of the graph.", blueprint.CodeHost, page(func(b *build.B) {
		b.N("get", "http.request", M{"method": "GET", "url": "http://api.example.org/"}, nil)
		b.Then("ev", "get", "ret")
	})},
	"host-port": {"Another port than 443.", blueprint.CodeHost, page(func(b *build.B) {
		b.N("get", "http.request", M{"method": "GET", "url": "https://api.example.org:22/"}, nil)
		b.Then("ev", "get", "ret")
	})},
	"refused-header": {"A header the server sets itself.", blueprint.CodeConfig, page(func(b *build.B) {
		b.N("get", "http.request", M{"method": "GET", "url": "https://api.example.org/", "headers": []string{"Host"}}, M{"header_1": "x"})
		b.Then("ev", "get", "ret")
	})},
	"timer-too-often": {"A timer every minute: fifteen at least.", blueprint.CodeConfig, page(func(b *build.B) {
		b.N("tick", "event.timer", M{"every_min": 1}, nil)
		b.Then("ev", "ret")
	})},
	"page-from-action": {"An action that answers with a page.", blueprint.CodeFlow, page(func(b *build.B) {
		b.N("act", "event.surface_action", M{"surface": "page", "action": "go"}, nil)
		b.Then("ev", "ret")
		b.Then("act", "ret")
	})},
	"value-before-run": {"A value read from a card another event runs.", blueprint.CodeFlow, page(func(b *build.B) {
		b.N("act", "event.surface_action", M{"surface": "page", "action": "go"}, nil)
		b.N("msg", "text.format", M{"template": "{v}"}, M{"v": "←act.values"})
		b.N("log", "log.write", M{"level": "info"}, M{"message": "←msg.text"})
		b.N("ok", "return.refresh", nil, nil)
		b.Then("ev", "log", "ret")
		b.Then("act", "ok")
	})},
	"undeclared-setting": {"A setting the manifest does not show to the administrator.", blueprint.CodeSetting, page(func(b *build.B) {
		b.N("s", "settings.get", M{"key": "hidden"}, nil)
		b.Then("ev", "ret")
	})},
	"undeclared-surface": {"A surface the manifest does not declare.", blueprint.CodeSurface, page(func(b *build.B) {
		b.N("ev2", "event.surface_render", M{"surface": "secret_page"}, nil)
		b.Then("ev", "ret")
		b.Then("ev2", "ret")
	})},
	"unknown-card": {"A card that does not exist: no way out of the cards.", blueprint.CodeUnknownCard, page(func(b *build.B) {
		b.N("sh", "system.exec", nil, nil)
		b.Then("ev", "ret")
	})},
	"type-mismatch": {"A link between types that do not fit.", blueprint.CodeType, page(func(b *build.B) {
		b.N("n", "date.now", nil, nil)
		b.N("show", "ui.text", nil, M{"text": "←n.date"})
		b.Then("ev", "ret")
	})},
}
