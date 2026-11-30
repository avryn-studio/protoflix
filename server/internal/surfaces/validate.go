package surfaces

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The bounds of api/surfaces/schema.json (x-limits). Text is cut to them;
// lists keep their first items. A field or block the vocabulary does not
// have is an error: the module is out of contract.
const (
	maxTitle    = 120
	maxText     = 600
	maxShort    = 200
	maxValue    = 40
	maxLabel    = 60
	maxItems    = 200
	maxDepth    = 4
	maxResponse = 256 << 10
	maxParams   = 10
	maxParamLen = 200
)

// BlocksVersion is the version of the vocabulary this server knows.
const BlocksVersion = 2

// MaxFileBytes bounds a file sent with an action (version 2).
const MaxFileBytes = 2 << 20

var (
	namePattern   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	iconPattern   = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)
	itemPattern   = regexp.MustCompile(`^itm_[0-9A-HJKMNP-TV-Z]{26}$`)
	urlPattern    = regexp.MustCompile(`^/api/v1/[A-Za-z0-9._~/?=&%-]{1,400}$`)
	tones         = []string{"neutral", "ok", "progress", "warning", "error"}
	shapes        = []string{"poster", "wide", "square"}
	buttonStyles  = []string{"primary", "secondary", "selected"}
	fieldTypes    = []string{"bool", "int", "text", "choice", "file"}
	extPattern    = regexp.MustCompile(`^\.[a-z0-9]{1,8}$`)
	errNotAnArray = errors.New("not an array")
)

// invalid says where a response breaks the contract.
type invalid struct{ where, why string }

func (e *invalid) Error() string { return e.where + ": " + e.why }

func bad(where, format string, a ...any) error {
	return &invalid{where, fmt.Sprintf(format, a...)}
}

// object is a JSON object being checked: each field read is ticked off, and
// what is left at the end is unknown.
type object struct {
	where string
	m     map[string]any
	seen  map[string]bool
}

func asObject(where string, v any) (*object, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, bad(where, "an object is expected")
	}
	return &object{where: where, m: m, seen: map[string]bool{}}, nil
}

func (o *object) get(k string) (any, bool) {
	o.seen[k] = true
	v, ok := o.m[k]
	return v, ok && v != nil
}

func (o *object) done() error {
	for k := range o.m {
		if !o.seen[k] {
			return bad(o.where, "unknown field %q", k)
		}
	}
	return nil
}

// cut shortens s to max characters, on a character boundary.
func cut(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max-1]) + "…"
}

func (o *object) text(out map[string]any, k string, max int, required bool) error {
	v, ok := o.get(k)
	if !ok {
		if required {
			return bad(o.where, "%s is required", k)
		}
		return nil
	}
	s, isStr := v.(string)
	if !isStr {
		return bad(o.where, "%s: a string is expected", k)
	}
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		// No control characters (a line break is fine), nor the invisible ones that turn text around or
		// hide it (U+202E and the like), as for a manifest's texts (audit V1, 5.3).
		if r == '\n' {
			return r
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "")))
	if s == "" && required {
		return bad(o.where, "%s is empty", k)
	}
	out[k] = cut(s, max)
	return nil
}

func (o *object) match(out map[string]any, k string, re *regexp.Regexp, required bool) error {
	v, ok := o.get(k)
	if !ok {
		if required {
			return bad(o.where, "%s is required", k)
		}
		return nil
	}
	s, isStr := v.(string)
	if !isStr || !re.MatchString(s) {
		return bad(o.where, "%s: not a valid value", k)
	}
	out[k] = s
	return nil
}

func (o *object) oneOf(out map[string]any, k string, choices []string, required bool) error {
	v, ok := o.get(k)
	if !ok {
		if required {
			return bad(o.where, "%s is required", k)
		}
		return nil
	}
	s, isStr := v.(string)
	if !isStr {
		return bad(o.where, "%s: a string is expected", k)
	}
	for _, c := range choices {
		if s == c {
			out[k] = s
			return nil
		}
	}
	return bad(o.where, "%s: %q is not one of %v", k, s, choices)
}

func (o *object) boolean(out map[string]any, k string) error {
	v, ok := o.get(k)
	if !ok {
		return nil
	}
	b, isBool := v.(bool)
	if !isBool {
		return bad(o.where, "%s: a boolean is expected", k)
	}
	out[k] = b
	return nil
}

func number(v any) (float64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	f, err := n.Float64()
	return f, err == nil
}

func integer(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	return i, err == nil
}

func (o *object) progress(out map[string]any) error {
	v, ok := o.get("progress")
	if !ok {
		return nil
	}
	f, isNum := number(v)
	if !isNum || f < 0 || f > 1 {
		return bad(o.where, "progress: a number from 0 to 1 is expected")
	}
	out["progress"] = f
	return nil
}

func (o *object) array(k string, required bool) ([]any, error) {
	v, ok := o.get(k)
	if !ok {
		if required {
			return nil, bad(o.where, "%s is required", k)
		}
		return nil, nil
	}
	a, isArr := v.([]any)
	if !isArr {
		return nil, bad(o.where, "%s: %v", k, errNotAnArray)
	}
	return a, nil
}

// checker checks one response. open_surface names a surface of the same
// module: the client asks for it under that module.
type checker struct {
	module string
	// trusted: a built-in, which may give an image's server path itself.
	trusted bool
	// itemImage gives the path of a work's image of that kind (poster,
	// backdrop), "" when there is none.
	itemImage func(itemID, kind string) string
	// live holds the ids of the live elements seen on the page.
	live map[string]bool
}

var assetPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

func (c *checker) image(o *object, out map[string]any) error {
	return c.picture(o, out, "image", "poster")
}

// picture reads an image under key; a work gives its image of that kind.
func (c *checker) picture(o *object, out map[string]any, key, kind string) error {
	v, ok := o.get(key)
	if !ok {
		return nil
	}
	img, err := asObject(o.where+"."+key, v)
	if err != nil {
		return err
	}
	// A module names a file of its own or a work; the server makes it a path
	// of its own. Only a built-in gives a path.
	res := map[string]any{}
	if err := first(img.match(res, "asset", assetPattern, false), img.match(res, "item_id", itemPattern, false)); err != nil {
		return err
	}
	if c.trusted {
		if err := img.match(res, "url", urlPattern, false); err != nil {
			return err
		}
	}
	if err := img.done(); err != nil {
		return err
	}
	if len(res) != 1 {
		return bad(img.where, "one of asset, item_id or url is expected")
	}
	url := ""
	switch {
	case res["asset"] != nil:
		url = "/api/v1/surface-assets/" + c.module + "/" + res["asset"].(string)
	case res["item_id"] != nil:
		if c.itemImage != nil {
			url = c.itemImage(res["item_id"].(string), kind)
		}
	default:
		url = res["url"].(string)
		if strings.Contains(url, "..") {
			return bad(img.where, "url: not a valid value")
		}
	}
	if url != "" { // a work without an image shows without one
		out[key] = map[string]any{"url": url}
	}
	return nil
}

func (c *checker) params(where string, v any) (map[string]any, error) {
	p, err := asObject(where, v)
	if err != nil {
		return nil, err
	}
	if len(p.m) > maxParams {
		return nil, bad(where, "more than %d parameters", maxParams)
	}
	out := map[string]any{}
	for k := range p.m {
		if !namePattern.MatchString(k) {
			return nil, bad(where, "parameter %q: not a valid name", k)
		}
		if err := p.text(out, k, maxParamLen, false); err != nil {
			return nil, err
		}
	}
	return out, p.done()
}

func (c *checker) action(where string, v any) (map[string]any, error) {
	a, err := asObject(where, v)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if err := a.oneOf(out, "type", []string{"open_item", "play", "open_surface", "invoke"}, true); err != nil {
		return nil, err
	}
	switch out["type"] {
	case "open_item", "play":
		if err := a.match(out, "item_id", itemPattern, true); err != nil {
			return nil, err
		}
	case "open_surface":
		if err := a.match(out, "surface", namePattern, true); err != nil {
			return nil, err
		}
		if p, ok := a.get("params"); ok {
			if out["params"], err = c.params(where+".params", p); err != nil {
				return nil, err
			}
		}
	case "invoke":
		if err := a.match(out, "action", namePattern, true); err != nil {
			return nil, err
		}
		if p, ok := a.get("params"); ok {
			if out["params"], err = c.params(where+".params", p); err != nil {
				return nil, err
			}
		}
		if err := a.text(out, "confirm", maxShort, false); err != nil {
			return nil, err
		}
		if err := a.boolean(out, "destructive"); err != nil {
			return nil, err
		}
		if out["destructive"] == true && out["confirm"] == nil {
			return nil, bad(where, "a destructive action asks first (confirm)")
		}
	}
	return out, a.done()
}

func (c *checker) optAction(o *object, out map[string]any) error {
	v, ok := o.get("action")
	if !ok {
		return nil
	}
	a, err := c.action(o.where+".action", v)
	if err != nil {
		return err
	}
	out["action"] = a
	return nil
}

// items checks the elements of a list, cards, stats or actions block.
func (c *checker) items(o *object, max int, each func(*object, map[string]any) error) ([]any, error) {
	arr, err := o.array("items", true)
	if err != nil {
		return nil, err
	}
	if len(arr) > max {
		arr = arr[:max]
	}
	out := make([]any, 0, len(arr))
	for i, v := range arr {
		it, err := asObject(fmt.Sprintf("%s.items[%d]", o.where, i), v)
		if err != nil {
			return nil, err
		}
		res := map[string]any{}
		if err := each(it, res); err != nil {
			return nil, err
		}
		if err := it.done(); err != nil {
			return nil, err
		}
		out = append(out, res)
	}
	return out, nil
}

func (c *checker) blocks(where string, v []any, depth int) ([]any, error) {
	if depth > maxDepth {
		return nil, bad(where, "sections nested deeper than %d", maxDepth)
	}
	if len(v) > maxItems {
		v = v[:maxItems]
	}
	out := make([]any, 0, len(v))
	for i, b := range v {
		res, err := c.block(fmt.Sprintf("%s[%d]", where, i), b, depth)
		if err != nil {
			return nil, err
		}
		out = append(out, res)
	}
	return out, nil
}

// blockTypes are the blocks this server knows, by the version that brought them.
var blockTypes = map[string]int{"section": 1, "list": 1, "cards": 1, "stats": 1, "text": 1, "actions": 1, "form": 1, "empty": 1,
	"notice": 1, "header": 2, "feature": 2, "tabs": 2, "search": 2, "input": 2, "chart": 2}

var accents = []string{"blue", "teal", "green", "amber", "orange", "red", "pink", "violet", "gray"}

func (c *checker) block(where string, v any, depth int) (map[string]any, error) {
	o, err := asObject(where, v)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	names := make([]string, 0, len(blockTypes))
	for k := range blockTypes {
		names = append(names, k)
	}
	if err := o.oneOf(out, "type", names, true); err != nil {
		return nil, err
	}
	if s, ok := o.get("since"); ok {
		if n, isInt := integer(s); !isInt || n < 1 || n > BlocksVersion {
			return nil, bad(where, "since: this server knows blocks up to version %d", BlocksVersion)
		}
	}
	if err := first(o.boolean(out, "essential"), c.clients(o, out)); err != nil {
		return nil, err
	}
	o.where = where + "(" + out["type"].(string) + ")"
	switch out["type"] {
	case "section":
		if err := first(o.text(out, "title", maxTitle, false), o.text(out, "subtitle", maxShort, false)); err != nil {
			return nil, err
		}
		inner, err := o.array("blocks", true)
		if err != nil {
			return nil, err
		}
		if out["blocks"], err = c.blocks(o.where+".blocks", inner, depth+1); err != nil {
			return nil, err
		}
	case "list":
		out["items"], err = c.items(o, maxItems, func(it *object, r map[string]any) error {
			return first(it.text(r, "id", 64, true), it.text(r, "title", maxTitle, true), it.text(r, "detail", maxShort, false),
				it.text(r, "value", maxValue, false), it.progress(r), it.oneOf(r, "tone", tones, false), c.image(it, r), c.optAction(it, r),
				c.rich(it, r))
		})
	case "cards":
		if err := o.oneOf(out, "shape", shapes, true); err != nil {
			return nil, err
		}
		out["items"], err = c.items(o, maxItems, func(it *object, r map[string]any) error {
			return first(it.text(r, "id", 64, true), it.text(r, "title", maxTitle, true), it.text(r, "subtitle", maxShort, false),
				it.text(r, "badge", maxValue, false), it.progress(r), it.oneOf(r, "tone", tones, false), c.image(it, r), c.optAction(it, r),
				c.rich(it, r))
		})
	case "stats":
		out["items"], err = c.items(o, 12, c.stat)
	case "text":
		err = o.text(out, "text", maxText, true)
	case "actions":
		out["items"], err = c.items(o, 12, func(it *object, r map[string]any) error {
			if err := first(it.text(r, "label", maxLabel, true), it.match(r, "icon", iconPattern, false),
				it.oneOf(r, "style", buttonStyles, false)); err != nil {
				return err
			}
			return c.reqAction(it, r)
		})
	case "form":
		err = c.form(o, out)
	case "empty":
		err = first(o.text(out, "title", maxTitle, true), o.text(out, "text", maxText, false))
	case "notice":
		err = first(o.text(out, "text", maxText, true), o.oneOf(out, "tone", tones, false))
	case "header":
		err = first(o.text(out, "title", maxTitle, true), o.text(out, "subtitle", maxShort, false), o.match(out, "icon", iconPattern, false),
			c.picture(o, out, "art", "backdrop"), o.oneOf(out, "accent", accents, false), c.rowActions(o, out))
		if err == nil {
			if arr, aerr := o.array("stats", false); aerr != nil {
				err = aerr
			} else if arr != nil {
				out["stats"], err = c.list(o.where+".stats", arr, 6, c.stat)
			}
		}
	case "feature":
		err = first(c.liveID(o, out, true), o.text(out, "title", maxTitle, true), o.text(out, "subtitle", maxShort, false),
			o.text(out, "text", maxText, false), c.picture(o, out, "art", "backdrop"), c.media(o, out), o.text(out, "badge", maxValue, false),
			o.progress(out), o.text(out, "progress_label", maxValue, false), o.oneOf(out, "tone", tones, false), c.meta(o, out),
			c.rowActions(o, out), c.optAction(o, out))
	case "tabs":
		err = c.tabs(o, out)
	case "search":
		err = first(o.match(out, "param", namePattern, true), o.text(out, "value", maxParamLen, false), o.text(out, "placeholder", maxShort, false),
			o.bounded(out, "min_length", 0, 10), o.bounded(out, "debounce_ms", 200, 3000))
	case "input":
		err = c.input(o, out)
	case "chart":
		err = first(c.liveID(o, out, true), o.text(out, "label", maxLabel, true), o.text(out, "unit", 12, false), o.bounded(out, "step_s", 1, 3600),
			o.text(out, "value", maxValue, false), o.oneOf(out, "accent", accents, false), c.points(o, out))
	}
	if err != nil {
		return nil, err
	}
	return out, o.done()
}

// clients reads which clients a block or field is for.
func (c *checker) clients(o *object, out map[string]any) error {
	v, ok := o.get("clients")
	if !ok {
		return nil
	}
	arr, isArr := v.([]any)
	if !isArr || len(arr) == 0 || len(arr) > len(Clients) {
		return bad(o.where, "clients: a list of tv, web and mobile")
	}
	seen := map[string]bool{}
	for _, x := range arr {
		s, _ := x.(string)
		if !IsClient(s) || seen[s] {
			return bad(o.where, "clients: a list of tv, web and mobile")
		}
		seen[s] = true
	}
	out["clients"] = append([]any(nil), arr...)
	return nil
}

// bounded reads an optional integer within bounds.
func (o *object) bounded(out map[string]any, k string, lo, hi int64) error {
	v, ok := o.get(k)
	if !ok {
		return nil
	}
	n, isInt := integer(v)
	if !isInt || n < lo || n > hi {
		return bad(o.where, "%s: an integer from %d to %d is expected", k, lo, hi)
	}
	out[k] = n
	return nil
}

// liveID reads the id of something /live may change, and keeps it unique on
// the page. live without an id is refused.
func (c *checker) liveID(o *object, out map[string]any, required bool) error {
	if err := first(o.text(out, "id", 64, required), o.boolean(out, "live")); err != nil {
		return err
	}
	if out["live"] != true {
		return nil
	}
	id, _ := out["id"].(string)
	if id == "" {
		return bad(o.where, "a live element has an id")
	}
	if c.live == nil {
		c.live = map[string]bool{}
	}
	if c.live[id] {
		return bad(o.where, "live id %q is used twice on the page", id)
	}
	c.live[id] = true
	return nil
}

func (c *checker) stat(it *object, r map[string]any) error {
	return first(it.text(r, "label", maxLabel, true), it.text(r, "value", maxValue, true), it.oneOf(r, "tone", tones, false), c.liveID(it, r, false))
}

// rich reads the version 2 fields of a list row or a card. Their id is
// already read; live reuses it.
func (c *checker) rich(it *object, r map[string]any) error {
	if err := first(it.text(r, "progress_label", maxValue, false), c.meta(it, r), c.media(it, r), c.rowActions(it, r),
		it.boolean(r, "live")); err != nil {
		return err
	}
	if r["live"] == true {
		id := r["id"].(string)
		if c.live == nil {
			c.live = map[string]bool{}
		}
		if c.live[id] {
			return bad(it.where, "live id %q is used twice on the page", id)
		}
		c.live[id] = true
	}
	return nil
}

func (c *checker) meta(o *object, out map[string]any) error {
	arr, err := o.array("meta", false)
	if err != nil || arr == nil {
		return err
	}
	out["meta"], err = c.list(o.where+".meta", arr, 6, func(m *object, r map[string]any) error {
		return first(m.text(r, "label", maxLabel, true), m.text(r, "value", maxValue, true), m.match(r, "icon", iconPattern, false))
	})
	return err
}

func (c *checker) media(o *object, out map[string]any) error {
	v, ok := o.get("media")
	if !ok {
		return nil
	}
	m, err := asObject(o.where+".media", v)
	if err != nil {
		return err
	}
	r := map[string]any{}
	if err := m.oneOf(r, "shape", shapes, true); err != nil {
		return err
	}
	kind := "poster"
	if r["shape"] == "wide" {
		kind = "backdrop"
	}
	if err := first(c.picture(m, r, "image", kind), m.done()); err != nil {
		return err
	}
	if r["image"] == nil { // a work without that image: no media at all
		return nil
	}
	out["media"] = r
	return nil
}

// rowActions reads what can be done with a row, a card, a header or a feature.
func (c *checker) rowActions(o *object, out map[string]any) error {
	arr, err := o.array("actions", false)
	if err != nil || arr == nil {
		return err
	}
	out["actions"], err = c.list(o.where+".actions", arr, 4, func(a *object, r map[string]any) error {
		if err := first(a.text(r, "label", maxLabel, true), a.match(r, "icon", iconPattern, false)); err != nil {
			return err
		}
		return c.reqAction(a, r)
	})
	return err
}

func (c *checker) reqAction(o *object, r map[string]any) error {
	a, ok := o.get("action")
	if !ok {
		return bad(o.where, "action is required")
	}
	var err error
	r["action"], err = c.action(o.where+".action", a)
	return err
}

// list checks the objects of an array, keeping its first max.
func (c *checker) list(where string, arr []any, max int, each func(*object, map[string]any) error) ([]any, error) {
	if len(arr) > max {
		arr = arr[:max]
	}
	out := make([]any, 0, len(arr))
	for i, v := range arr {
		it, err := asObject(fmt.Sprintf("%s[%d]", where, i), v)
		if err != nil {
			return nil, err
		}
		r := map[string]any{}
		if err := first(each(it, r), it.done()); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func (c *checker) tabs(o *object, out map[string]any) error {
	if err := first(o.match(out, "param", namePattern, true), o.text(out, "selected", 64, true)); err != nil {
		return err
	}
	arr, err := o.array("items", true)
	if err != nil {
		return err
	}
	if len(arr) < 2 || len(arr) > 8 {
		return bad(o.where, "tabs have 2 to 8 items")
	}
	out["items"], err = c.list(o.where+".items", arr, 8, func(t *object, r map[string]any) error {
		return first(t.text(r, "value", 64, true), t.text(r, "label", maxLabel, true), t.match(r, "icon", iconPattern, false),
			t.text(r, "badge", maxValue, false))
	})
	return err
}

func (c *checker) points(o *object, out map[string]any) error {
	arr, err := o.array("points", true)
	if err != nil {
		return err
	}
	if len(arr) > 120 {
		arr = arr[len(arr)-120:] // the most recent
	}
	pts := make([]any, 0, len(arr))
	for _, v := range arr {
		f, ok := number(v)
		if !ok {
			return bad(o.where, "points: numbers are expected")
		}
		pts = append(pts, f)
	}
	out["points"] = pts
	return nil
}

func (c *checker) input(o *object, out map[string]any) error {
	if err := o.match(out, "id", namePattern, true); err != nil {
		return err
	}
	fv, ok := o.get("field")
	if !ok {
		return bad(o.where, "field is required")
	}
	f, err := c.field(o.where+".field", fv)
	if err != nil {
		return err
	}
	out["field"] = f
	if cv, ok := o.get("choice"); ok {
		ch, err := c.field(o.where+".choice", cv)
		if err != nil {
			return err
		}
		if ch["type"] != "choice" {
			return bad(o.where, "choice is a field of type choice")
		}
		out["choice"] = ch
	}
	return c.submit(o, out)
}

func (c *checker) form(o *object, out map[string]any) error {
	if err := o.match(out, "id", namePattern, true); err != nil {
		return err
	}
	fields, err := o.array("fields", true)
	if err != nil {
		return err
	}
	if len(fields) == 0 || len(fields) > 20 {
		return bad(o.where, "a form has 1 to 20 fields")
	}
	list := make([]any, 0, len(fields))
	for i, v := range fields {
		r, err := c.field(fmt.Sprintf("%s.fields[%d]", o.where, i), v)
		if err != nil {
			return err
		}
		list = append(list, r)
	}
	out["fields"] = list
	return c.submit(o, out)
}

// field checks one field of a form or an input.
func (c *checker) field(where string, v any) (map[string]any, error) {
	f, err := asObject(where, v)
	if err != nil {
		return nil, err
	}
	r := map[string]any{}
	if err := first(f.match(r, "key", namePattern, true), f.text(r, "label", maxLabel, true), f.text(r, "help", maxShort, false),
		f.oneOf(r, "type", fieldTypes, true), f.boolean(r, "required"), f.text(r, "placeholder", maxShort, false), c.clients(f, r),
		f.bounded(r, "max_length", 1, maxText), f.bounded(r, "max_bytes", 1, MaxFileBytes)); err != nil {
		return nil, err
	}
	for _, k := range []string{"min", "max"} {
		if n, ok := f.get(k); ok {
			i, isInt := integer(n)
			if !isInt {
				return nil, bad(f.where, "%s: an integer is expected", k)
			}
			r[k] = i
		}
	}
	if acc, err := f.array("accept", false); err != nil {
		return nil, err
	} else if acc != nil {
		if len(acc) > 8 {
			return nil, bad(f.where, "at most 8 extensions")
		}
		for _, a := range acc {
			if s, _ := a.(string); !extPattern.MatchString(s) {
				return nil, bad(f.where, "accept: extensions such as .torrent")
			}
		}
		r["accept"] = append([]any(nil), acc...)
	}
	if ch, err := f.array("choices", r["type"] == "choice"); err != nil {
		return nil, err
	} else if ch != nil {
		if len(ch) > 50 {
			return nil, bad(f.where, "at most 50 choices")
		}
		if r["choices"], err = c.list(f.where+".choices", ch, 50, func(co *object, cr map[string]any) error {
			return first(co.text(cr, "value", 64, true), co.text(cr, "label", maxLabel, true))
		}); err != nil {
			return nil, err
		}
	}
	if v, ok := f.get("value"); ok {
		switch x := v.(type) {
		case bool:
			r["value"] = x
		case string:
			r["value"] = cut(x, maxText)
		case json.Number:
			i, err := x.Int64()
			if err != nil {
				return nil, bad(f.where, "value: an integer is expected")
			}
			r["value"] = i
		default:
			return nil, bad(f.where, "value: not a valid value")
		}
	}
	return r, f.done()
}

func (c *checker) submit(o *object, out map[string]any) error {
	sv, ok := o.get("submit")
	if !ok {
		return bad(o.where, "submit is required")
	}
	s, err := asObject(o.where+".submit", sv)
	if err != nil {
		return err
	}
	sub := map[string]any{}
	if err := first(s.text(sub, "label", maxLabel, true), c.reqAction(s, sub)); err != nil {
		return err
	}
	if sub["action"].(map[string]any)["type"] != "invoke" {
		return bad(s.where, "a form is sent with an invoke action")
	}
	if err := s.done(); err != nil {
		return err
	}
	out["submit"] = sub
	return nil
}

func first(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

func decode(raw []byte) (any, error) {
	if len(raw) > maxResponse {
		return nil, bad("response", "larger than %d bytes", maxResponse)
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, bad("response", "not JSON: %v", err)
	}
	if d.More() {
		return nil, bad("response", "trailing data")
	}
	return v, nil
}

// checkPage validates what a module rendered for a surface, and returns it
// cut to the bounds: title and blocks only, the server adds the rest.
func checkPage(c *checker, raw []byte) (Page, error) {
	c.live = nil
	v, err := decode(raw)
	if err != nil {
		return Page{}, err
	}
	o, err := asObject("page", v)
	if err != nil {
		return Page{}, err
	}
	out := map[string]any{}
	if err := o.text(out, "title", maxTitle, false); err != nil {
		return Page{}, err
	}
	o.get("refresh_s") // the declaration decides; a module may repeat it
	o.get("stale")     // the server's to say
	if err := o.bounded(out, "live_s", 2, 60); err != nil {
		return Page{}, err
	}
	arr, err := o.array("blocks", true)
	if err != nil {
		return Page{}, err
	}
	blocks, err := c.blocks("blocks", arr, 1)
	if err != nil {
		return Page{}, err
	}
	if err := o.done(); err != nil {
		return Page{}, err
	}
	title, _ := out["title"].(string)
	pg := Page{Title: title, Blocks: blocks}
	if len(c.live) > 0 { // something to read again: 2 s unless the module says
		pg.LiveS = 2
		if n, ok := out["live_s"].(int64); ok {
			pg.LiveS = int(n)
		}
	}
	return pg, nil
}

// checkResult validates what a module answered to an action.
func checkResult(c *checker, raw []byte) (map[string]any, error) {
	v, err := decode(raw)
	if err != nil {
		return nil, err
	}
	o, err := asObject("result", v)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if err := o.oneOf(out, "type", []string{"toast", "refresh", "open_surface", "open_item", "form"}, true); err != nil {
		return nil, err
	}
	switch out["type"] {
	case "toast":
		err = first(o.text(out, "text", maxShort, true), o.oneOf(out, "tone", tones, false))
	case "open_surface":
		if err = o.match(out, "surface", namePattern, true); err == nil {
			if p, ok := o.get("params"); ok {
				out["params"], err = c.params("result.params", p)
			}
		}
	case "open_item":
		err = o.match(out, "item_id", itemPattern, true)
	case "form":
		fv, ok := o.get("form")
		if !ok {
			return nil, bad("result", "form is required")
		}
		out["form"], err = c.block("result.form", fv, 1)
		if err == nil && out["form"].(map[string]any)["type"] != "form" {
			err = bad("result.form", "a form block is expected")
		}
	}
	if err != nil {
		return nil, err
	}
	return out, o.done()
}

// Validate checks a page as the registry checks a built-in's, and returns it
// as clients will get it: for tests of a module's surfaces.
func Validate(raw []byte) (Page, error) { return checkPage(&checker{trusted: true}, raw) }

// Preview checks what a module (never a built-in) gives, as the registry would,
// and returns it as clients get it: a page when action is false, an action's
// result otherwise. The module's images become paths given by asset; a work's
// image, by itemImage ("" leaves it out). For the editor of described modules.
func Preview(module string, raw []byte, action bool, asset func(name string) string, itemImage func(itemID, kind string) string) (any, error) {
	c := &checker{module: module, itemImage: itemImage}
	var out any
	var err error
	if action {
		out, err = checkResult(c, raw)
	} else {
		out, err = checkPage(c, raw)
	}
	if err != nil || asset == nil {
		return out, err
	}
	// The registry's asset path is the installed module's; a draft has its own.
	b, _ := json.Marshal(out)
	prefix := "/api/v1/surface-assets/" + module + "/"
	var walk func(v any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if s, ok := e.(string); ok && k == "url" && strings.HasPrefix(s, prefix) {
					x[k] = asset(strings.TrimPrefix(s, prefix))
					continue
				}
				x[k] = walk(e)
			}
		case []any:
			for i, e := range x {
				x[i] = walk(e)
			}
		}
		return v
	}
	var generic any
	if err := json.Unmarshal(b, &generic); err != nil {
		return nil, err
	}
	return walk(generic), nil
}
