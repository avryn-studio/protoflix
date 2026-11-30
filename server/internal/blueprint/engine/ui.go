package engine

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/blueprint"
)

// The interface cards build blocks of api/surfaces/schema.json, and nothing else:
// fields known to version 1, texts cut to their limits, tones and icons of their
// lists. The server checks again what it receives.

// Limits of the blocks (x-limits of the schema).
const (
	limTitle = 120
	limShort = 200
	limText  = 600
	limValue = 40
	limLabel = 60
	limItems = 200
	limSmall = 12
)

type obj = map[string]any

var uiCards = map[string]pureFunc{
	"ui.section": uiSection, "ui.text": uiText, "ui.notice": uiNotice, "ui.empty": uiEmpty, "ui.list": uiList, "ui.cards": uiCardsBlock,
	"ui.stats": uiStats, "ui.actions": uiActions, "ui.form": uiForm, "ui.join": uiJoin,
	"ui.row": uiRow, "ui.card": uiCard, "ui.stat": uiStat, "ui.button": uiButton, "ui.field": uiField, "ui.choice": uiChoice,
	"ui.image_asset": uiImageAsset, "ui.image_item": uiImageItem,
	"ui.action_invoke": uiActionInvoke, "ui.action_open_surface": uiActionOpenSurface, "ui.action_open_item": uiActionItem("open_item"),
	"ui.action_play": uiActionItem("play"),
}

// fields reads a card's optional inputs into a record: only those given.
func (r *run) fields(fr *frame, n *blueprint.CNode, names ...string) (blueprint.Rec, error) {
	out := blueprint.Rec{}
	for _, name := range names {
		i := n.In(name)
		if i < 0 || (n.Ins[i].From == nil && !n.Ins[i].HasLiteral) {
			continue
		}
		v, err := r.input(fr, n, i)
		if err != nil {
			return nil, err
		}
		out[name] = v
	}
	return out, nil
}

func cut(s string, n int) string { return truncate(s, n) }

func tone(v any) (string, error) {
	s, _ := v.(string)
	if !slices.Contains(blueprint.Tones, s) {
		return "", fmt.Errorf("tone %q: one of %s", s, strings.Join(blueprint.Tones, ", "))
	}
	return s, nil
}

func blocksOf(v any) blueprint.BlockList {
	b, _ := v.(blueprint.BlockList)
	return b
}

func block(m obj) []any { return []any{blueprint.BlockList{m}} }

func uiSection(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	f, err := r.fields(fr, n, "title", "subtitle", "blocks")
	if err != nil {
		return nil, err
	}
	b := obj{"type": "section", "blocks": jsonBlocks(blocksOf(f["blocks"]))}
	if t, ok := f["title"].(string); ok {
		b["title"] = cut(t, limTitle)
	}
	if t, ok := f["subtitle"].(string); ok {
		b["subtitle"] = cut(t, limShort)
	}
	return block(b), nil
}

// jsonBlocks gives blocks as the page writes them, 200 at most.
func jsonBlocks(b blueprint.BlockList) []any {
	if len(b) > limItems {
		b = b[:limItems]
	}
	out := make([]any, len(b))
	for i, x := range b {
		out[i] = x
	}
	return out
}

func uiText(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	s, err := r.text(fr, n, "text")
	if err != nil {
		return nil, err
	}
	return block(obj{"type": "text", "text": cut(s, limText)}), nil
}

func uiNotice(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	f, err := r.fields(fr, n, "text", "tone")
	if err != nil {
		return nil, err
	}
	s, _ := f["text"].(string)
	b := obj{"type": "notice", "text": cut(s, limText)}
	if v, ok := f["tone"]; ok {
		if b["tone"], err = tone(v); err != nil {
			return nil, err
		}
	}
	return block(b), nil
}

func uiEmpty(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	f, err := r.fields(fr, n, "title", "text")
	if err != nil {
		return nil, err
	}
	s, _ := f["title"].(string)
	b := obj{"type": "empty", "title": cut(s, limTitle)}
	if t, ok := f["text"].(string); ok {
		b["text"] = cut(t, limText)
	}
	return block(b), nil
}

// spec says how a field of a row, a card… is written.
type spec struct {
	limit    int    // a text's limit; 0 for another kind
	kind     string // "", "progress", "tone", "image", "action", "icon", "style", "invoke"
	required bool
}

var (
	rowSpec = map[string]spec{"id": {limit: 64}, "title": {limit: limTitle, required: true}, "detail": {limit: limShort},
		"value": {limit: limValue}, "progress": {kind: "progress"}, "tone": {kind: "tone"}, "image": {kind: "image"}, "action": {kind: "action"}}
	cardSpec = map[string]spec{"id": {limit: 64}, "title": {limit: limTitle, required: true}, "subtitle": {limit: limShort},
		"badge": {limit: limValue}, "progress": {kind: "progress"}, "tone": {kind: "tone"}, "image": {kind: "image"}, "action": {kind: "action"}}
	statSpec   = map[string]spec{"label": {limit: limLabel, required: true}, "value": {limit: limValue, required: true}, "tone": {kind: "tone"}}
	buttonSpec = map[string]spec{"label": {limit: limLabel, required: true}, "icon": {kind: "icon"}, "style": {kind: "style"},
		"action": {kind: "action", required: true}}
	choiceSpec = map[string]spec{"value": {limit: 64, required: true}, "label": {limit: limLabel, required: true}}
)

// write turns a record into a block's element, checking each field.
func write(rec blueprint.Rec, sp map[string]spec, what string) (obj, error) {
	out := obj{}
	for k, v := range rec {
		s, ok := sp[k]
		if !ok {
			return nil, fmt.Errorf("%s: no field %q in version 1", what, k)
		}
		switch s.kind {
		case "":
			t, ok := v.(string)
			if !ok {
				t = textOf(v)
			}
			out[k] = cut(t, s.limit)
		case "progress":
			f, ok := v.(float64)
			if !ok {
				return nil, fmt.Errorf("%s: progress is a number from 0 to 1", what)
			}
			out[k] = min(max(f, 0), 1)
		case "tone":
			t, err := tone(v)
			if err != nil {
				return nil, fmt.Errorf("%s: %v", what, err)
			}
			out[k] = t
		case "icon":
			t, _ := v.(string)
			if !slices.Contains(blueprint.Icons, t) {
				return nil, fmt.Errorf("%s: unknown icon %q", what, t)
			}
			out[k] = t
		case "style":
			t, _ := v.(string)
			if !slices.Contains([]string{"primary", "secondary", "selected"}, t) {
				return nil, fmt.Errorf("%s: unknown style %q", what, t)
			}
			out[k] = t
		case "image":
			img, err := image(v)
			if err != nil {
				return nil, fmt.Errorf("%s: %v", what, err)
			}
			out[k] = img
		case "action":
			a, err := action(v)
			if err != nil {
				return nil, fmt.Errorf("%s: %v", what, err)
			}
			out[k] = a
		}
	}
	for k, s := range sp {
		if _, ok := out[k]; s.required && !ok {
			return nil, fmt.Errorf("%s: %s is required", what, k)
		}
	}
	return out, nil
}

func image(v any) (obj, error) {
	m, ok := v.(blueprint.Rec)
	if !ok || len(m) != 1 {
		return nil, fmt.Errorf("an image is made by “Image du module” or “Image d'une œuvre”")
	}
	if a, ok := m["asset"].(string); ok {
		return obj{"asset": a}, nil
	}
	switch id := m["item_id"].(type) {
	case blueprint.ItemID:
		return obj{"item_id": string(id)}, nil
	case string:
		return obj{"item_id": id}, nil
	}
	return nil, fmt.Errorf("an image is made by “Image du module” or “Image d'une œuvre”")
}

// params gives an action's or a page's parameters: short texts.
func params(v any) (obj, error) {
	m, ok := v.(blueprint.Rec)
	if !ok {
		return nil, fmt.Errorf("parameters are a record")
	}
	if len(m) > 10 {
		return nil, fmt.Errorf("10 parameters at most")
	}
	out := obj{}
	for k, x := range m {
		if !validName(k) {
			return nil, fmt.Errorf("parameter %q: a name in lower case", k)
		}
		out[k] = cut(textOf(x), limShort)
	}
	return out, nil
}

func validName(s string) bool {
	if s == "" || len(s) > 32 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}

func action(v any) (obj, error) {
	m, ok := v.(blueprint.Rec)
	if !ok {
		return nil, fmt.Errorf("an action is made by an action card")
	}
	kind, _ := m["type"].(string)
	out := obj{"type": kind}
	allowed := map[string][]string{"open_item": {"item_id"}, "play": {"item_id"}, "open_surface": {"surface", "params"},
		"invoke": {"action", "params", "confirm", "destructive"}}[kind]
	if allowed == nil {
		return nil, fmt.Errorf("unknown action %q", kind)
	}
	for k, x := range m {
		switch {
		case k == "type":
		case !slices.Contains(allowed, k):
			return nil, fmt.Errorf("action %s has no %q", kind, k)
		case k == "params":
			p, err := params(x)
			if err != nil {
				return nil, err
			}
			out[k] = p
		case k == "destructive":
			b, _ := x.(bool)
			out[k] = b
		case k == "confirm":
			out[k] = cut(textOf(x), limShort)
		default:
			out[k] = textOf(x)
		}
	}
	return out, nil
}

// rows writes a list of records, 200 at most (12 for small blocks).
func rows(l blueprint.List, sp map[string]spec, what string, limit int, ids bool) ([]any, error) {
	if len(l) > limit {
		l = l[:limit]
	}
	out := make([]any, 0, len(l))
	for i, e := range l {
		rec, ok := e.(blueprint.Rec)
		if !ok {
			return nil, fmt.Errorf("%s %d is not a record", what, i+1)
		}
		w, err := write(rec, sp, fmt.Sprintf("%s %d", what, i+1))
		if err != nil {
			return nil, err
		}
		if _, ok := w["id"]; ids && !ok {
			w["id"] = strconv.Itoa(i + 1)
		}
		out = append(out, w)
	}
	return out, nil
}

func uiList(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	l, err := r.list(fr, n, "rows")
	if err != nil {
		return nil, err
	}
	items, err := rows(l, rowSpec, "row", limItems, true)
	if err != nil {
		return nil, err
	}
	return block(obj{"type": "list", "items": items}), nil
}

func uiCardsBlock(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	l, err := r.list(fr, n, "cards")
	if err != nil {
		return nil, err
	}
	items, err := rows(l, cardSpec, "card", limItems, true)
	if err != nil {
		return nil, err
	}
	return block(obj{"type": "cards", "shape": n.Cfg.Str("shape"), "items": items}), nil
}

func uiStats(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	l, err := r.list(fr, n, "stats")
	if err != nil {
		return nil, err
	}
	items, err := rows(l, statSpec, "figure", limSmall, false)
	if err != nil {
		return nil, err
	}
	return block(obj{"type": "stats", "items": items}), nil
}

func uiActions(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	l, err := r.list(fr, n, "buttons")
	if err != nil {
		return nil, err
	}
	items, err := rows(l, buttonSpec, "button", limSmall, false)
	if err != nil {
		return nil, err
	}
	return block(obj{"type": "actions", "items": items}), nil
}

func uiForm(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	l, err := r.list(fr, n, "fields")
	if err != nil {
		return nil, err
	}
	if len(l) == 0 || len(l) > 20 {
		return nil, fmt.Errorf("a form has from 1 to 20 fields")
	}
	fields := make([]any, 0, len(l))
	for i, e := range l {
		rec, ok := e.(blueprint.Rec)
		if !ok {
			return nil, fmt.Errorf("field %d is not made by “Champ de formulaire”", i+1)
		}
		f, err := formField(rec)
		if err != nil {
			return nil, fmt.Errorf("field %d: %v", i+1, err)
		}
		fields = append(fields, f)
	}
	label, err := r.text(fr, n, "submit_label")
	if err != nil {
		return nil, err
	}
	act, err := r.arg(fr, n, "submit_action")
	if err != nil {
		return nil, err
	}
	a, err := action(act)
	if err != nil {
		return nil, err
	}
	if a["type"] != "invoke" {
		return nil, fmt.Errorf("a form is sent to an action of the module")
	}
	return block(obj{"type": "form", "id": n.Cfg.Str("id"), "fields": fields, "submit": obj{"label": cut(label, limLabel), "action": a}}), nil
}

// formField checks a field made by ui.field: it carries its own description.
func formField(rec blueprint.Rec) (obj, error) {
	out := obj{}
	for k, v := range rec {
		switch k {
		case "key", "type":
			out[k] = textOf(v)
		case "label":
			out[k] = cut(textOf(v), limLabel)
		case "help":
			out[k] = cut(textOf(v), limShort)
		case "required":
			b, _ := v.(bool)
			out[k] = b
		case "min", "max", "max_length":
			f, _ := v.(float64)
			out[k] = int(f)
		case "value":
			switch x := v.(type) {
			case bool, string, nil:
				out[k] = x
			case float64:
				out[k] = int(x)
			default:
				return nil, fmt.Errorf("a value is true or false, a number or a text")
			}
		case "choices":
			l, _ := v.(blueprint.List)
			ch, err := rows(l, choiceSpec, "choice", 50, false)
			if err != nil {
				return nil, err
			}
			out[k] = ch
		default:
			return nil, fmt.Errorf("no %q in a field", k)
		}
	}
	if !validName(textOf(out["key"])) || !slices.Contains([]string{"bool", "int", "text", "choice"}, textOf(out["type"])) || out["label"] == "" {
		return nil, fmt.Errorf("a field has a key, a type and a label")
	}
	return out, nil
}

func uiJoin(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	out := blueprint.BlockList{}
	for i := range n.Ins {
		v, err := r.input(fr, n, i)
		if err != nil {
			return nil, err
		}
		out = append(out, blocksOf(v)...)
	}
	return []any{out}, nil
}

func recordOf(r *run, fr *frame, n *blueprint.CNode, sp map[string]spec, what string, names ...string) ([]any, error) {
	f, err := r.fields(fr, n, names...)
	if err != nil {
		return nil, err
	}
	// Checked now, so that a mistake points to this card.
	if _, err := write(f, sp, what); err != nil {
		return nil, err
	}
	return []any{f}, nil
}

func uiRow(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	return recordOf(r, fr, n, rowSpec, "row", "id", "title", "detail", "value", "progress", "tone", "image", "action")
}

func uiCard(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	return recordOf(r, fr, n, cardSpec, "card", "id", "title", "subtitle", "badge", "progress", "tone", "image", "action")
}

func uiStat(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	return recordOf(r, fr, n, statSpec, "figure", "label", "value", "tone")
}

func uiButton(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	f, err := r.fields(fr, n, "label", "action")
	if err != nil {
		return nil, err
	}
	if icon := n.Cfg.Str("icon"); icon != "" {
		f["icon"] = icon
	}
	if style := n.Cfg.Str("style"); style != "" {
		f["style"] = style
	}
	if _, err := write(f, buttonSpec, "button"); err != nil {
		return nil, err
	}
	return []any{f}, nil
}

func uiField(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	f, err := r.fields(fr, n, "label", "help", "value", "choices")
	if err != nil {
		return nil, err
	}
	f["key"], f["type"] = n.Cfg.Str("key"), n.Cfg.Str("type")
	if n.Cfg.Bool("required") {
		f["required"] = true
	}
	for _, k := range []string{"min", "max", "max_length"} {
		if _, ok := n.Cfg[k]; ok {
			f[k] = float64(n.Cfg.Int(k))
		}
	}
	if _, err := formField(f); err != nil {
		return nil, err
	}
	return []any{f}, nil
}

func uiChoice(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	return recordOf(r, fr, n, choiceSpec, "choice", "value", "label")
}

func uiImageAsset(_ *run, _ *frame, n *blueprint.CNode) ([]any, error) {
	return []any{blueprint.Rec{"asset": n.Cfg.Str("name")}}, nil
}

func uiImageItem(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	v, err := r.arg(fr, n, "item")
	if err != nil {
		return nil, err
	}
	id, _ := v.(blueprint.ItemID)
	if id == "" {
		return nil, fmt.Errorf("no work: its image cannot be shown")
	}
	return []any{blueprint.Rec{"item_id": id}}, nil
}

func uiActionInvoke(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	f, err := r.fields(fr, n, "params", "confirm")
	if err != nil {
		return nil, err
	}
	f["type"], f["action"] = "invoke", n.Cfg.Str("action")
	if n.Cfg.Bool("destructive") {
		f["destructive"] = true
	}
	return []any{f}, nil
}

func uiActionOpenSurface(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	f, err := r.fields(fr, n, "params")
	if err != nil {
		return nil, err
	}
	f["type"], f["surface"] = "open_surface", n.Cfg.Str("surface")
	return []any{f}, nil
}

func uiActionItem(kind string) pureFunc {
	return func(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
		v, err := r.arg(fr, n, "item")
		if err != nil {
			return nil, err
		}
		id, _ := v.(blueprint.ItemID)
		if id == "" {
			return nil, fmt.Errorf("no work to open")
		}
		return []any{blueprint.Rec{"type": kind, "item_id": id}}, nil
	}
}

// answer builds what a return card gives the server.
func (r *run) answer(fr *frame, n *blueprint.CNode) (map[string]any, error) {
	switch n.Card.Kind {
	case "return.screen":
		return r.screenAnswer(fr, n)
	case "return.page":
		f, err := r.fields(fr, n, "title", "blocks")
		if err != nil {
			return nil, err
		}
		page := obj{"blocks": jsonBlocks(blocksOf(f["blocks"]))}
		if t, ok := f["title"].(string); ok {
			page["title"] = cut(t, limTitle)
		}
		return page, nil
	case "return.toast":
		f, err := r.fields(fr, n, "text", "tone")
		if err != nil {
			return nil, err
		}
		out := obj{"type": "toast", "text": cut(textOf(f["text"]), limShort)}
		if v, ok := f["tone"]; ok {
			if out["tone"], err = tone(v); err != nil {
				return nil, fail(n, "%v", err)
			}
		}
		return out, nil
	case "return.refresh":
		return obj{"type": "refresh"}, nil
	case "return.open_surface":
		out := obj{"type": "open_surface", "surface": n.Cfg.Str("surface")}
		f, err := r.fields(fr, n, "params")
		if err != nil {
			return nil, err
		}
		if v, ok := f["params"]; ok {
			if out["params"], err = params(v); err != nil {
				return nil, fail(n, "%v", err)
			}
		}
		return out, nil
	case "return.open_item":
		v, err := r.arg(fr, n, "item")
		if err != nil {
			return nil, err
		}
		id, _ := v.(blueprint.ItemID)
		if id == "" {
			return nil, fail(n, "no work to open")
		}
		return obj{"type": "open_item", "item_id": string(id)}, nil
	case "return.form":
		v, err := r.arg(fr, n, "form")
		if err != nil {
			return nil, err
		}
		for _, b := range blocksOf(v) {
			if b["type"] == "form" {
				return obj{"type": "form", "form": b}, nil
			}
		}
		return nil, fail(n, "no form in these blocks")
	case "return.results":
		return r.results(fr, n)
	case "return.transfer", "return.debrid_torrent", "return.debrid_link", "return.debrid_account", "return.subtitles", "return.subtitle_file",
		"return.metadata_candidates", "return.metadata_details", "return.metadata_season", "return.metadata_found", "return.metadata_images",
		"return.metadata_image", "return.metadata_videos", "return.downloads_route", "return.music_releases", "return.music_cover", "return.tv_channels", "return.tv_recordings", "return.tv_recording":
		return r.roleAnswer(fr, n)
	case "return.refusal":
		msg, err := r.text(fr, n, "message")
		if err != nil {
			return nil, err
		}
		kind := n.Cfg.Str("kind")
		if n.In("kind") >= 0 {
			if k, err := r.text(fr, n, "kind"); err == nil && k != "" {
				kind = k
			}
		}
		out := obj{"type": "refusal", "kind": kind, "message": cut(msg, 500)}
		if n.In("retry_after") >= 0 {
			if v, err := r.arg(fr, n, "retry_after"); err == nil {
				out["retry_after"] = v
			}
		}
		return out, nil
	case "return.check":
		out := obj{"state": n.Cfg.Str("state")}
		msg, err := r.text(fr, n, "message")
		if err != nil {
			return nil, err
		}
		if msg != "" {
			out["message"] = cut(msg, 500)
		}
		return out, nil
	}
	return nil, fail(n, "unknown answer")
}

// maxResults bounds a search's answer before the server reads it (it keeps 100).
const maxResults = 1000

// results writes a search's answer as indexsearch reads it.
func (r *run) results(fr *frame, n *blueprint.CNode) (obj, error) {
	l, err := r.list(fr, n, "results")
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, e := range l {
		rec, ok := e.(blueprint.Rec)
		if !ok {
			continue
		}
		if len(out) == maxResults {
			break
		}
		num := func(k string) int64 {
			f, _ := rec[k].(float64)
			if !(f > 0) || f > 1<<62 {
				return 0
			}
			return int64(f)
		}
		out = append(out, obj{"title": cut(textOf(rec["title"]), 500), "size": num("size"), "seeders": num("seeders"),
			"magnet": textOf(rec["magnet"]), "source": cut(textOf(rec["source"]), 200)})
	}
	answer := obj{"results": out}
	if n.In("failed") >= 0 {
		f, err := r.list(fr, n, "failed")
		if err != nil {
			return nil, err
		}
		var failed []any
		for _, x := range f {
			if len(failed) < 32 {
				failed = append(failed, cut(textOf(x), 200))
			}
		}
		if len(failed) > 0 {
			answer["failed"] = failed
		}
	}
	return answer, nil
}

// roleAnswer writes a role's answer as the server reads it from a module in Go
// (transfer.Status, debrid/remote): the pins given, by name, in their JSON shape.
func (r *run) roleAnswer(fr *frame, n *blueprint.CNode) (obj, error) {
	out := obj{}
	for i, in := range n.Ins {
		if in.From == nil && !in.HasLiteral {
			continue
		}
		v, err := r.input(fr, n, i)
		if err != nil {
			return nil, err
		}
		if in.Name == "data" {
			// A file's bytes, as they came: the server checks and keeps them.
			out[in.Name] = []byte(textOf(v))
			continue
		}
		switch x := v.(type) {
		case blueprint.SecretValue:
			// The server keeps it, sealed: it is the only one to see it.
			out[in.Name] = x.Reveal()
		case float64:
			if in.Name == "popularity" {
				out[in.Name] = max(x, 0)
			} else if in.Name == "ratio" {
				out[in.Name] = min(max(x, 0), 1)
			} else if x > 0 && x < 1<<62 {
				out[in.Name] = int64(x)
			} else if x == 0 {
				out[in.Name] = 0
			}
			// A negative number says "unknown": the field is left out.
		case time.Time:
			if !x.IsZero() {
				out[in.Name] = x.UTC().Format(time.RFC3339)
			}
		case bool:
			out[in.Name] = x
		case blueprint.List:
			items := []any{}
			for _, e := range x {
				if rec, ok := e.(blueprint.Rec); ok {
					items = append(items, plainRecord(rec))
				} else {
					items = append(items, cut(textOf(e), 8<<10))
				}
			}
			out[in.Name] = items
		case blueprint.Rec:
			out[in.Name] = plainRecord(x)
		default:
			out[in.Name] = cut(textOf(v), 8<<10)
		}
	}
	return out, nil
}

// plainRecord writes a record of a role's answer as JSON reads it: whole numbers
// as integers, dates in RFC 3339, nested records and lists the same way.
func plainRecord(rec blueprint.Rec) obj {
	out := obj{}
	for k, v := range rec {
		switch x := v.(type) {
		case float64:
			if x == float64(int64(x)) {
				out[k] = int64(x)
			} else {
				out[k] = x
			}
		case time.Time:
			out[k] = x.UTC().Format(time.RFC3339)
		case blueprint.Rec:
			out[k] = plainRecord(x)
		case blueprint.List:
			// A channel's qualities, for one: records and texts, as above.
			items := make([]any, 0, len(x))
			for _, e := range x {
				if r, ok := e.(blueprint.Rec); ok {
					items = append(items, plainRecord(r))
				} else if _, secret := e.(blueprint.SecretValue); !secret {
					items = append(items, cut(textOf(e), 8<<10))
				}
			}
			out[k] = items
		case blueprint.SecretValue:
			// Never in a record the server reads back.
		case bool:
			out[k] = x
		default:
			out[k] = cut(textOf(v), 8<<10)
		}
	}
	return out
}
