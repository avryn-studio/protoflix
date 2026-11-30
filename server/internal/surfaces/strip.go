package surfaces

import (
	"fmt"
	"sort"
	"strings"
)

// updateNotice stands for an essential block a client is too old to draw.
var updateNotice = map[string]any{"type": "notice", "tone": "warning", "text": "Mettez l'application à jour pour voir ceci."}

// v2Fields are what version 2 added to existing blocks.
var v2Fields = map[string][]string{
	"list":  {"progress_label", "meta", "media", "actions", "live"},
	"cards": {"progress_label", "meta", "media", "actions", "live"},
	"stats": {"id", "live"},
	"field": {"placeholder", "accept", "max_bytes"},
}

// For gives the page as client sees it: what is for another client goes, and
// what the client's version of the blocks does not know goes too (an
// essential block becomes a notice asking for an update). The page itself is
// not changed: it is shared by every client in the cache.
func (pg Page) For(client string, version int) Page {
	out := pg
	out.Blocks = strip(pg.Blocks, client, version)
	if version < 2 {
		out.LiveS = 0
	}
	return out
}

// forClient says whether a block or field is for client. As for surfaces, a
// list that does not name the phone app gives it what it gives the web.
func forClient(m map[string]any, client string) bool {
	list, ok := m["clients"].([]any)
	if !ok {
		return true
	}
	named := func(c string) bool {
		for _, x := range list {
			if x == c {
				return true
			}
		}
		return false
	}
	return named(client) || (client == Mobile && named("web"))
}

// shallow copies a map without the keys given.
func shallow(m map[string]any, drop ...string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	for _, k := range drop {
		delete(out, k)
	}
	return out
}

func strip(blocks []any, client string, version int) []any {
	out := make([]any, 0, len(blocks))
	for _, v := range blocks {
		b, ok := v.(map[string]any)
		if !ok || !forClient(b, client) {
			continue
		}
		typ, _ := b["type"].(string)
		if blockTypes[typ] > version {
			if b["essential"] == true {
				out = append(out, updateNotice)
			}
			continue
		}
		b = shallow(b, "clients")
		switch typ {
		case "section":
			b["blocks"] = strip(asList(b["blocks"]), client, version)
		case "list", "cards", "stats":
			if version < 2 {
				b["items"] = each(asList(b["items"]), v2Fields[typ])
			}
		case "header":
			if s := asList(b["stats"]); s != nil && version < 2 {
				b["stats"] = each(s, v2Fields["stats"])
			}
		case "form":
			var fields []any
			for _, f := range asList(b["fields"]) {
				fm := f.(map[string]any)
				if !forClient(fm, client) || (version < 2 && fm["type"] == "file") {
					continue
				}
				drop := []string{"clients"}
				if version < 2 {
					drop = append(drop, v2Fields["field"]...)
				}
				fields = append(fields, shallow(fm, drop...))
			}
			if len(fields) == 0 {
				continue // nothing left to fill in
			}
			b["fields"] = fields
		case "input":
			field, _ := b["field"].(map[string]any)
			if !forClient(field, client) {
				continue // its main field is not for this client: nothing to send
			}
			b["field"] = shallow(field, "clients")
			if ch, ok := b["choice"].(map[string]any); ok {
				if forClient(ch, client) {
					b["choice"] = shallow(ch, "clients")
				} else {
					delete(b, "choice")
				}
			}
		}
		out = append(out, b)
	}
	return out
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func each(items []any, drop []string) []any {
	out := make([]any, 0, len(items))
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			out = append(out, shallow(m, drop...))
		}
	}
	return out
}

// liveFields are what /live may change of an element.
var liveFields = []string{"progress", "progress_label", "value", "detail", "tone", "badge", "points"}

// Patch is the state of one live element.
type Patch map[string]any

// Live is the answer of /live.
type Live struct {
	Patches []Patch `json:"patches"`
	Reload  bool    `json:"reload"`
}

// walk calls fn for every element that may be live: rows, cards, stats,
// features, charts, and the figures of a header.
func walk(blocks []any, fn func(map[string]any)) {
	for _, v := range blocks {
		b, ok := v.(map[string]any)
		if !ok {
			continue
		}
		switch b["type"] {
		case "section":
			walk(asList(b["blocks"]), fn)
		case "list", "cards", "stats":
			for _, it := range asList(b["items"]) {
				if m, ok := it.(map[string]any); ok {
					fn(m)
				}
			}
		case "header":
			for _, it := range asList(b["stats"]) {
				if m, ok := it.(map[string]any); ok {
					fn(m)
				}
			}
		case "feature", "chart":
			fn(b)
		}
	}
}

// patches gives the state of every live element of a page.
func patches(blocks []any) []Patch {
	out := []Patch{}
	walk(blocks, func(m map[string]any) {
		if m["live"] != true {
			return
		}
		p := Patch{"id": m["id"]}
		for _, k := range liveFields {
			if v, ok := m[k]; ok {
				p[k] = v
			}
		}
		out = append(out, p)
	})
	return out
}

// shape says what a page holds beyond its live values: which elements, in
// which order. Two pages of the same shape differ only by what /live carries.
func shape(blocks []any) string {
	var b strings.Builder
	var write func([]any)
	write = func(list []any) {
		for _, v := range list {
			m, ok := v.(map[string]any)
			if !ok {
				continue
			}
			keys := make([]string, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			b.WriteString("{")
			for _, k := range keys {
				if m["live"] == true && isLiveField(k) {
					continue
				}
				b.WriteString(k + ":")
				switch x := m[k].(type) {
				case []any:
					b.WriteString("[")
					write(x)
					b.WriteString("]")
				case map[string]any:
					write([]any{x})
				default:
					b.WriteString(strings.ReplaceAll(fmt.Sprint(x), "}", ""))
				}
				b.WriteString(";")
			}
			b.WriteString("}")
		}
	}
	write(blocks)
	return b.String()
}

func isLiveField(k string) bool {
	for _, f := range liveFields {
		if f == k {
			return true
		}
	}
	return false
}
