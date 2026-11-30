package engine

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/catalog/rating"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"protoflix/server/internal/blueprint"
)

type pureFunc func(r *run, fr *frame, n *blueprint.CNode) ([]any, error)

// pureCards computes the cards without effects. Each reads its inputs through the
// run, which counts them against the budget.
var pureCards = map[string]pureFunc{}

func init() {
	for k, f := range map[string]pureFunc{
		"text.format": textFormat, "text.join": textJoin, "text.split": textSplit, "text.replace": textReplace,
		"text.transform": textTransform, "text.contains": textContains, "text.equals": textEquals, "text.length": textLength,
		"text.slice": textSlice, "text.repeat": textRepeat, "text.regex": textRegex, "text.unique_id": textUniqueID,
		"number.math": numberMath, "number.round": numberRound, "number.compare": numberCompare, "number.parse": numberParse,
		"number.format": numberFormat, "bool.logic": boolLogic, "bool.not": boolNot, "value.select": valueSelect,
		"value.is_empty": valueIsEmpty, "convert.to": convertTo,
		"date.now": dateNow, "date.parse": dateParse, "date.format": dateFormat, "date.add": dateAdd, "date.diff": dateDiff,
		"list.make": listMake, "list.count": listCount, "list.get": listGet, "list.append": listAppend, "list.concat": listConcat,
		"list.slice": listSlice, "list.reverse": listReverse, "list.contains": listContains, "list.filter": listFilter, "list.sort": listSort, "list.unique": listUnique,
		"record.make": recordMake, "record.get": recordGet, "record.set": recordSet,
		"json.parse": jsonParse, "json.get": jsonGet, "json.key": jsonKey, "json.items": jsonItems, "json.text": jsonText, "json.stringify": jsonStringify,
		"xml.parse": xmlParse, "rss.parse": rssParse,
		"settings.get": settingsGet, "secret.format": secretFormat, "secret.encode": secretEncode, "secret.hmac": secretHMAC, "secret.if": secretIf, "m3u.parse": m3uParse, "text.title_key": titleKey, "text.age_min": ageMin, "secret.is_set": secretIsSet, "secret.matches": secretMatches, "text.magnet_hash": magnetHash,
		"store.get": storeGet, "store.keys": storeKeys, "var.get": varGet,
	} {
		pureCards[k] = f
	}
	for k, f := range uiCards {
		pureCards[k] = f
	}
}

func one(v any) ([]any, error) { return []any{v}, nil }

// textOf writes a value as text, as “Texte à trous” and “Convertir” do.
func textOf(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case time.Time:
		return x.UTC().Format(time.RFC3339)
	case blueprint.ItemID:
		return string(x)
	case blueprint.JSONValue:
		if s, ok := x.V.(string); ok {
			return s
		}
		if f, ok := x.V.(float64); ok {
			return strconv.FormatFloat(f, 'f', -1, 64)
		}
		b, _ := json.Marshal(x.V)
		return string(b)
	}
	j, err := blueprint.ToJSON(v)
	if err != nil {
		return ""
	}
	b, _ := json.Marshal(j)
	return string(b)
}

var holePattern = regexp.MustCompile(`\{([a-z][a-z0-9_]{0,31})\}`)

// fill writes the holes of a template; the result stays under limit bytes,
// checked hole by hole, before anything larger is built.
func fill(template string, limit int, value func(name string) (string, error)) (string, error) {
	var ferr error
	total := len(template)
	out := holePattern.ReplaceAllStringFunc(template, func(m string) string {
		if ferr != nil {
			return ""
		}
		v, err := value(m[1 : len(m)-1])
		if err != nil {
			ferr = err
			return ""
		}
		if total += len(v); total > limit {
			ferr = budget("a text of more than %d bytes", limit)
			return ""
		}
		return v
	})
	return out, ferr
}

// boundedText writes a value as text, refusing one whose size could pass the limit.
func (r *run) boundedText(v any) (string, error) {
	if _, ok := v.(string); !ok && sizeOf(v, int64(r.lim.Text)) > int64(r.lim.Text) {
		return "", budget("a text of more than %d bytes", r.lim.Text)
	}
	return textOf(v), nil
}

func textFormat(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	s, err := fill(n.Cfg.Texts("template").Pick(r.locale), r.lim.Text, func(name string) (string, error) {
		v, err := r.arg(fr, n, name)
		if err != nil {
			return "", err
		}
		return r.boundedText(v)
	})
	if err != nil {
		return nil, err
	}
	return one(s)
}

func textJoin(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	l, err := r.list(fr, n, "list")
	if err != nil {
		return nil, err
	}
	sep, err := r.text(fr, n, "separator")
	if err != nil {
		return nil, err
	}
	// The size first: a list may hold the same long text many times over.
	parts := make([]string, len(l))
	total := len(sep) * max(0, len(l)-1)
	for i, e := range l {
		t, err := r.boundedText(e)
		if err != nil {
			return nil, err
		}
		if total += len(t); total > r.lim.Text {
			return nil, budget("a text of more than %d bytes, at %s", r.lim.Text, n.ID)
		}
		parts[i] = t
	}
	return one(strings.Join(parts, sep))
}

func textSplit(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	s, err := r.text(fr, n, "text")
	if err != nil {
		return nil, err
	}
	sep, err := r.text(fr, n, "separator")
	if err != nil {
		return nil, err
	}
	parts := strings.SplitN(s, sep, r.lim.List+1)
	if len(parts) > r.lim.List {
		return nil, budget("a list of more than %d elements, at %s", r.lim.List, n.ID)
	}
	out := make(blueprint.List, len(parts))
	for i, p := range parts {
		out[i] = p
	}
	return one(out)
}

func textReplace(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	s, err := r.text(fr, n, "text")
	if err != nil {
		return nil, err
	}
	old, err := r.text(fr, n, "old")
	if err != nil {
		return nil, err
	}
	nw, err := r.text(fr, n, "new")
	if err != nil {
		return nil, err
	}
	if old == "" {
		return one(s)
	}
	if c := strings.Count(s, old); len(s)+c*(len(nw)-len(old)) > r.lim.Text {
		return nil, budget("a text of more than %d bytes, at %s", r.lim.Text, n.ID)
	}
	return one(strings.ReplaceAll(s, old, nw))
}

func textTransform(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	s, err := r.text(fr, n, "text")
	if err != nil {
		return nil, err
	}
	switch n.Cfg.Str("op") {
	case "lower":
		s = strings.ToLower(s)
	case "upper":
		s = strings.ToUpper(s)
	case "url":
		s = url.QueryEscape(s)
	case "unescape_path":
		if u, err := url.PathUnescape(s); err == nil {
			s = u
		}
	case "unescape_query":
		if u, err := url.QueryUnescape(s); err == nil {
			s = u
		}
	default:
		s = strings.TrimSpace(s)
	}
	return one(s)
}

func textContains(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	s, err := r.text(fr, n, "text")
	if err != nil {
		return nil, err
	}
	p, err := r.text(fr, n, "part")
	if err != nil {
		return nil, err
	}
	return one(strings.Contains(s, p))
}

func textEquals(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	a, err := r.text(fr, n, "a")
	if err != nil {
		return nil, err
	}
	b, err := r.text(fr, n, "b")
	if err != nil {
		return nil, err
	}
	return one(a == b)
}

func textLength(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	s, err := r.text(fr, n, "text")
	if err != nil {
		return nil, err
	}
	return one(float64(utf8.RuneCountInString(s)))
}

// span turns a start (negative from the end) and an optional count into bounds.
func span(length int, start float64, count any) (int, int) {
	s := int(start)
	if s < 0 {
		s = max(length+s, 0)
	}
	s = min(s, length)
	e := length
	if c, ok := count.(float64); ok {
		e = min(s+max(int(c), 0), length)
	}
	return s, e
}

func textSlice(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	s, err := r.text(fr, n, "text")
	if err != nil {
		return nil, err
	}
	start, err := r.number(fr, n, "start")
	if err != nil {
		return nil, err
	}
	count, err := r.arg(fr, n, "count")
	if err != nil {
		return nil, err
	}
	runes := []rune(s)
	a, b := span(len(runes), start, count)
	return one(string(runes[a:b]))
}

func textRepeat(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	s, err := r.text(fr, n, "text")
	if err != nil {
		return nil, err
	}
	c, err := r.number(fr, n, "count")
	if err != nil {
		return nil, err
	}
	k := int(c)
	if k < 0 || k > 1000 {
		return nil, fmt.Errorf("repeat from 0 to 1000 times, not %v", c)
	}
	if len(s)*k > r.lim.Text {
		return nil, budget("a text of more than %d bytes, at %s", r.lim.Text, n.ID)
	}
	return one(strings.Repeat(s, k))
}

func textRegex(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	re := n.Extra.(*regexp.Regexp)
	s, err := r.text(fr, n, "text")
	if err != nil {
		return nil, err
	}
	if len(s) > 1<<20 {
		return nil, fmt.Errorf("a regular expression reads 1 MiB at most")
	}
	switch n.Cfg.Str("op") {
	case "match":
		return one(re.MatchString(s))
	case "find":
		m := re.FindStringSubmatch(s)
		switch {
		case m == nil:
			return []any{"", false}, nil
		case len(m) > 1:
			return []any{m[1], true}, nil // the first group, when there is one
		}
		return []any{m[0], true}, nil
	case "find_all":
		all := re.FindAllStringSubmatch(s, r.lim.List)
		out := make(blueprint.List, 0, len(all))
		for _, m := range all {
			if len(m) > 1 {
				out = append(out, m[1])
			} else {
				out = append(out, m[0])
			}
		}
		return one(out)
	}
	rep, err := r.text(fr, n, "replacement")
	if err != nil {
		return nil, err
	}
	out := re.ReplaceAllString(s, rep)
	if len(out) > r.lim.Text {
		return nil, budget("a text of more than %d bytes, at %s", r.lim.Text, n.ID)
	}
	return one(out)
}

func textUniqueID(*run, *frame, *blueprint.CNode) ([]any, error) {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return one(hex.EncodeToString(b))
}

func numberMath(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	a, err := r.number(fr, n, "a")
	if err != nil {
		return nil, err
	}
	b, err := r.number(fr, n, "b")
	if err != nil {
		return nil, err
	}
	var v float64
	switch n.Cfg.Str("op") {
	case "add":
		v = a + b
	case "sub":
		v = a - b
	case "mul":
		v = a * b
	case "div":
		if b == 0 {
			return nil, fmt.Errorf("division by zero")
		}
		v = a / b
	case "mod":
		if b == 0 {
			return nil, fmt.Errorf("division by zero")
		}
		v = math.Mod(a, b)
	case "min":
		v = min(a, b)
	case "max":
		v = max(a, b)
	}
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return nil, fmt.Errorf("the result is not a number")
	}
	return one(v)
}

func numberRound(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	a, err := r.number(fr, n, "a")
	if err != nil {
		return nil, err
	}
	switch n.Cfg.Str("op") {
	case "floor":
		a = math.Floor(a)
	case "ceil":
		a = math.Ceil(a)
	case "abs":
		a = math.Abs(a)
	default:
		a = math.Round(a)
	}
	return one(a)
}

func numberCompare(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	a, err := r.number(fr, n, "a")
	if err != nil {
		return nil, err
	}
	b, err := r.number(fr, n, "b")
	if err != nil {
		return nil, err
	}
	var v bool
	switch n.Cfg.Str("op") {
	case "eq":
		v = a == b
	case "ne":
		v = a != b
	case "lt":
		v = a < b
	case "le":
		v = a <= b
	case "gt":
		v = a > b
	case "ge":
		v = a >= b
	}
	return one(v)
}

func numberParse(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	s, err := r.text(fr, n, "text")
	if err != nil {
		return nil, err
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(strings.ReplaceAll(s, ",", ".")), 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return []any{float64(0), false}, nil
	}
	return []any{f, true}, nil
}

func numberFormat(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	f, err := r.number(fr, n, "number")
	if err != nil {
		return nil, err
	}
	switch n.Cfg.Str("style") {
	case "integer":
		return one(strconv.FormatFloat(math.Round(f), 'f', 0, 64))
	case "fixed1":
		return one(strconv.FormatFloat(f, 'f', 1, 64))
	case "fixed2":
		return one(strconv.FormatFloat(f, 'f', 2, 64))
	case "percent":
		p := strconv.FormatFloat(math.Round(f*100), 'f', 0, 64)
		if strings.HasPrefix(strings.ToLower(r.locale), "fr") {
			return one(p + " %")
		}
		return one(p + "%")
	case "duration":
		d := time.Duration(f) * time.Millisecond
		if d < 0 {
			d = 0
		}
		h, m, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
		if h > 0 {
			return one(fmt.Sprintf("%d:%02d:%02d", h, m, s))
		}
		return one(fmt.Sprintf("%d:%02d", m, s))
	}
	return one(strconv.FormatFloat(f, 'f', -1, 64))
}

func boolLogic(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	a, err := r.boolean(fr, n, "a")
	if err != nil {
		return nil, err
	}
	// "and" and "or" read b only when it matters.
	switch n.Cfg.Str("op") {
	case "and":
		if !a {
			return one(false)
		}
	case "or":
		if a {
			return one(true)
		}
	}
	b, err := r.boolean(fr, n, "b")
	if err != nil {
		return nil, err
	}
	if n.Cfg.Str("op") == "xor" {
		return one(a != b)
	}
	return one(b)
}

func boolNot(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	a, err := r.boolean(fr, n, "a")
	return []any{!a}, err
}

func valueSelect(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	c, err := r.boolean(fr, n, "condition")
	if err != nil {
		return nil, err
	}
	name := "if_false"
	if c {
		name = "if_true"
	}
	v, err := r.arg(fr, n, name)
	return []any{v}, err
}

func empty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case float64:
		return x == 0
	case bool:
		return !x
	case time.Time:
		return x.IsZero()
	case blueprint.ItemID:
		return x == ""
	case blueprint.List:
		return len(x) == 0
	case blueprint.Rec:
		return len(x) == 0
	case blueprint.BlockList:
		return len(x) == 0
	case blueprint.JSONValue:
		return x.V == nil || empty(blueprint.FromJSON(x.V))
	}
	return false
}

func valueIsEmpty(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	v, err := r.arg(fr, n, "value")
	return []any{empty(v)}, err
}

var dateLayouts = []string{time.RFC3339Nano, time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST",
	"2 Jan 2006 15:04:05 -0700", "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"}

func parseDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, l := range dateLayouts {
		if d, err := time.Parse(l, s); err == nil {
			return d.UTC(), true
		}
	}
	return time.Time{}, false
}

// convert turns a value into type t, or says why it cannot.
func convert(v any, t blueprint.Type) (any, error) {
	if j, ok := v.(blueprint.JSONValue); ok && t != blueprint.JSON {
		v = blueprint.FromJSON(j.V)
	}
	bad := func() error { return fmt.Errorf("%s cannot become %s", kindOf(v), t) }
	switch t {
	case blueprint.Text:
		return textOf(v), nil
	case blueprint.Number:
		switch x := v.(type) {
		case float64:
			return x, nil
		case bool:
			if x {
				return float64(1), nil
			}
			return float64(0), nil
		case string:
			f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
			if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
				return nil, fmt.Errorf("%q is not a number", truncate(x, 40))
			}
			return f, nil
		case time.Time:
			return float64(x.Unix()), nil
		}
	case blueprint.Bool:
		switch x := v.(type) {
		case bool:
			return x, nil
		case float64:
			return x != 0, nil
		case string:
			switch strings.ToLower(strings.TrimSpace(x)) {
			case "true", "1", "yes", "oui":
				return true, nil
			case "false", "0", "no", "non", "":
				return false, nil
			}
			return nil, fmt.Errorf("%q is not true or false", truncate(x, 40))
		}
	case blueprint.Item:
		s := textOf(v)
		if !blueprint.ItemPattern.MatchString(s) {
			return nil, fmt.Errorf("%q is not a catalogue id", truncate(s, 40))
		}
		return blueprint.ItemID(s), nil
	case blueprint.Date:
		switch x := v.(type) {
		case time.Time:
			return x, nil
		case float64:
			return time.Unix(int64(x), 0).UTC(), nil
		case string:
			if d, ok := parseDate(x); ok {
				return d, nil
			}
			return nil, fmt.Errorf("%q is not a date", truncate(x, 40))
		}
	case blueprint.JSON:
		if j, ok := v.(blueprint.JSONValue); ok {
			return j, nil
		}
		j, err := blueprint.ToJSON(v)
		if err != nil {
			return nil, err
		}
		return blueprint.JSONValue{V: j}, nil
	case blueprint.Record:
		if m, ok := v.(blueprint.Rec); ok {
			return m, nil
		}
	}
	return nil, bad()
}

func convertTo(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	v, err := r.arg(fr, n, "value")
	if err != nil {
		return nil, err
	}
	out, err := convert(v, blueprint.Type(n.Cfg.Str("to")))
	if err != nil {
		return nil, err
	}
	return one(out)
}

func dateNow(r *run, _ *frame, _ *blueprint.CNode) ([]any, error) { return one(r.now) }

func dateParse(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	s, err := r.text(fr, n, "text")
	if err != nil {
		return nil, err
	}
	d, ok := parseDate(s)
	return []any{d, ok}, nil
}

func dateFormat(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	v, err := r.arg(fr, n, "date")
	if err != nil {
		return nil, err
	}
	d, _ := v.(time.Time)
	d = d.UTC()
	switch n.Cfg.Str("format") {
	case "date":
		return one(d.Format("2006-01-02"))
	case "datetime":
		return one(d.Format("2006-01-02 15:04"))
	case "time":
		return one(d.Format("15:04"))
	case "unix_s":
		return one(strconv.FormatInt(d.Unix(), 10))
	case "unix_ms":
		return one(strconv.FormatInt(d.UnixMilli(), 10))
	case "unix_ns":
		return one(strconv.FormatInt(d.UnixNano(), 10))
	}
	return one(d.Format(time.RFC3339))
}

var units = map[string]time.Duration{"seconds": time.Second, "minutes": time.Minute, "hours": time.Hour, "days": 24 * time.Hour}

func dateAdd(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	v, err := r.arg(fr, n, "date")
	if err != nil {
		return nil, err
	}
	d, _ := v.(time.Time)
	a, err := r.number(fr, n, "amount")
	if err != nil {
		return nil, err
	}
	return one(d.Add(time.Duration(a * float64(units[n.Cfg.Str("unit")]))))
}

func dateDiff(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	a, err := r.arg(fr, n, "from")
	if err != nil {
		return nil, err
	}
	b, err := r.arg(fr, n, "to")
	if err != nil {
		return nil, err
	}
	da, _ := a.(time.Time)
	db, _ := b.(time.Time)
	return one(float64(db.Sub(da)) / float64(units[n.Cfg.Str("unit")]))
}

func listMake(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	out := make(blueprint.List, 0, len(n.Ins))
	for i := range n.Ins {
		if n.Ins[i].From == nil && !n.Ins[i].HasLiteral {
			continue
		}
		v, err := r.input(fr, n, i)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return one(out)
}

func listCount(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	l, err := r.list(fr, n, "list")
	return []any{float64(len(l))}, err
}

func listGet(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	l, err := r.list(fr, n, "list")
	if err != nil {
		return nil, err
	}
	i, err := r.number(fr, n, "index")
	if err != nil {
		return nil, err
	}
	k := int(i)
	if k < 0 {
		k += len(l)
	}
	if k < 0 || k >= len(l) {
		return []any{blueprint.Zero(n.Outs[0].Type), false}, nil
	}
	return []any{l[k], true}, nil
}

func listAppend(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	l, err := r.list(fr, n, "list")
	if err != nil {
		return nil, err
	}
	v, err := r.arg(fr, n, "item")
	if err != nil {
		return nil, err
	}
	out := make(blueprint.List, len(l), len(l)+1)
	copy(out, l)
	return one(append(out, v))
}

func listConcat(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	a, err := r.list(fr, n, "a")
	if err != nil {
		return nil, err
	}
	b, err := r.list(fr, n, "b")
	if err != nil {
		return nil, err
	}
	if len(a)+len(b) > r.lim.List {
		return nil, budget("a list of more than %d elements, at %s", r.lim.List, n.ID)
	}
	return one(append(append(make(blueprint.List, 0, len(a)+len(b)), a...), b...))
}

func listSlice(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	l, err := r.list(fr, n, "list")
	if err != nil {
		return nil, err
	}
	start, err := r.number(fr, n, "start")
	if err != nil {
		return nil, err
	}
	count, err := r.arg(fr, n, "count")
	if err != nil {
		return nil, err
	}
	a, b := span(len(l), start, count)
	return one(slices.Clone(l[a:b]))
}

func listReverse(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	l, err := r.list(fr, n, "list")
	if err != nil {
		return nil, err
	}
	out := slices.Clone(l)
	slices.Reverse(out)
	return one(out)
}

// same compares two values as the cards do: numbers as numbers, the rest as text.
func same(a, b any) bool {
	fa, oka := a.(float64)
	fb, okb := b.(float64)
	if oka && okb {
		return fa == fb
	}
	return textOf(a) == textOf(b)
}

// less orders two values: numbers, dates, then texts.
func less(a, b any) bool {
	if fa, ok := a.(float64); ok {
		if fb, ok := b.(float64); ok {
			return fa < fb
		}
	}
	if da, ok := a.(time.Time); ok {
		if db, ok := b.(time.Time); ok {
			return da.Before(db)
		}
	}
	return textOf(a) < textOf(b)
}

func listContains(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	l, err := r.list(fr, n, "list")
	if err != nil {
		return nil, err
	}
	v, err := r.arg(fr, n, "value")
	if err != nil {
		return nil, err
	}
	return one(slices.ContainsFunc(l, func(e any) bool { return same(e, v) }))
}

// field reads what a filter or a sort looks at: the element, or one of its fields.
func field(e any, name string) any {
	if name == "" {
		return e
	}
	switch x := e.(type) {
	case blueprint.Rec:
		return x[name]
	case blueprint.JSONValue:
		if m, ok := x.V.(map[string]any); ok {
			return blueprint.FromJSON(m[name])
		}
	}
	return nil
}

func listFilter(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	l, err := r.list(fr, n, "list")
	if err != nil {
		return nil, err
	}
	v, err := r.arg(fr, n, "value")
	if err != nil {
		return nil, err
	}
	name, op := n.Cfg.Str("field"), n.Cfg.Str("op")
	out := blueprint.List{}
	for _, e := range l {
		f := field(e, name)
		keep := false
		switch op {
		case "eq":
			keep = same(f, v)
		case "ne":
			keep = !same(f, v)
		case "contains":
			keep = strings.Contains(textOf(f), textOf(v))
		case "lt":
			keep = less(f, v)
		case "gt":
			keep = less(v, f)
		case "empty":
			keep = empty(f)
		case "not_empty":
			keep = !empty(f)
		}
		if keep {
			out = append(out, e)
		}
	}
	return one(out)
}

func listUnique(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	l, err := r.list(fr, n, "list")
	if err != nil {
		return nil, err
	}
	name := n.Cfg.Str("field")
	seen := map[string]bool{}
	out := blueprint.List{}
	for _, e := range l {
		f := field(e, name)
		key := textOf(f)
		if _, isNum := f.(float64); isNum {
			key = "n:" + key
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, e)
		}
	}
	r.steps += len(l) / 64
	return one(out)
}

func listSort(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	l, err := r.list(fr, n, "list")
	if err != nil {
		return nil, err
	}
	name, desc := n.Cfg.Str("field"), n.Cfg.Str("order") == "desc"
	out := slices.Clone(l)
	sort.SliceStable(out, func(i, j int) bool {
		if desc {
			return less(field(out[j], name), field(out[i], name))
		}
		return less(field(out[i], name), field(out[j], name))
	})
	// Sorting costs more than one card.
	r.steps += len(out) / 64
	return one(out)
}

func recordMake(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	out := blueprint.Rec{}
	for i, in := range n.Ins {
		if in.From == nil && !in.HasLiteral {
			continue
		}
		v, err := r.input(fr, n, i)
		if err != nil {
			return nil, err
		}
		out[in.Name] = v
	}
	return one(out)
}

func recordGet(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	m, err := r.record(fr, n, "record")
	if err != nil {
		return nil, err
	}
	t := n.Outs[0].Type
	v, ok := m[n.Cfg.Str("field")]
	if !ok || v == nil {
		return []any{blueprint.Zero(t), false}, nil
	}
	out, err := as(v, t)
	if err != nil {
		return nil, fmt.Errorf("field %s: %v", n.Cfg.Str("field"), err)
	}
	return []any{out, true}, nil
}

// as reads a field of a record as type t: what the record holds must be of that
// type, read from a document or made by the graph.
func as(v any, t blueprint.Type) (any, error) {
	if e := t.Elem(); e != "" {
		l, ok := v.(blueprint.List)
		if !ok {
			return nil, fmt.Errorf("%s is not a list", kindOf(v))
		}
		out := make(blueprint.List, len(l))
		for i, x := range l {
			y, err := as(x, e)
			if err != nil {
				return nil, err
			}
			out[i] = y
		}
		return out, nil
	}
	switch t {
	case blueprint.Text, blueprint.Number, blueprint.Bool:
		if kindOf(v) != string(t) {
			return nil, fmt.Errorf("%s is not %s: convert it", kindOf(v), t)
		}
		return v, nil
	case blueprint.Item, blueprint.Date, blueprint.JSON, blueprint.Record:
		return convert(v, t)
	}
	return nil, fmt.Errorf("no field of type %s", t)
}

func recordSet(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	m, err := r.record(fr, n, "record")
	if err != nil {
		return nil, err
	}
	v, err := r.arg(fr, n, "value")
	if err != nil {
		return nil, err
	}
	out := make(blueprint.Rec, len(m)+1)
	for k, x := range m {
		out[k] = x
	}
	out[n.Cfg.Str("field")] = v
	return one(out)
}

func jsonParse(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	s, err := r.text(fr, n, "text")
	if err != nil {
		return nil, err
	}
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return nil, fmt.Errorf("not JSON")
	}
	r.alloc += int64(len(s)) * 2
	return one(blueprint.JSONValue{V: v})
}

func jsonGet(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	v, err := r.arg(fr, n, "json")
	if err != nil {
		return nil, err
	}
	cur, _ := v.(blueprint.JSONValue)
	x := cur.V
	path := n.Cfg.Str("path")
	if path != "" {
		for _, seg := range strings.Split(path, ".") {
			switch c := x.(type) {
			case map[string]any:
				var ok bool
				if x, ok = c[seg]; !ok {
					return []any{blueprint.JSONValue{}, false}, nil
				}
			case []any:
				i, err := strconv.Atoi(seg)
				if err != nil || i < 0 || i >= len(c) {
					return []any{blueprint.JSONValue{}, false}, nil
				}
				x = c[i]
			default:
				return []any{blueprint.JSONValue{}, false}, nil
			}
		}
	}
	return []any{blueprint.JSONValue{V: x}, x != nil}, nil
}

// jsonKey reads an object's value at a key the graph computes.
func jsonKey(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	v, err := r.arg(fr, n, "json")
	if err != nil {
		return nil, err
	}
	k, err := r.text(fr, n, "key")
	if err != nil {
		return nil, err
	}
	j, _ := v.(blueprint.JSONValue)
	if m, ok := j.V.(map[string]any); ok {
		if x, ok := m[k]; ok {
			return []any{blueprint.JSONValue{V: x}, x != nil}, nil
		}
	}
	return []any{blueprint.JSONValue{}, false}, nil
}

func jsonItems(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	v, err := r.arg(fr, n, "json")
	if err != nil {
		return nil, err
	}
	j, _ := v.(blueprint.JSONValue)
	arr, isArr := j.V.([]any)
	if !isArr && j.V != nil {
		// A lone XML element is not an array: a list of one, all the same.
		arr = []any{j.V}
	}
	if len(arr) > r.lim.List {
		return nil, budget("a list of more than %d elements, at %s", r.lim.List, n.ID)
	}
	out := make(blueprint.List, len(arr))
	for i, e := range arr {
		out[i] = blueprint.JSONValue{V: e}
	}
	return one(out)
}

func jsonText(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	v, err := r.arg(fr, n, "json")
	if err != nil {
		return nil, err
	}
	j, _ := v.(blueprint.JSONValue)
	switch x := j.V.(type) {
	case string, float64, bool:
		return one(textOf(j))
	case map[string]any:
		s, _ := x["#text"].(string)
		return one(s)
	}
	return one("")
}

func jsonStringify(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	v, err := r.arg(fr, n, "value")
	if err != nil {
		return nil, err
	}
	// The size first, then the text: escapes may make it larger, still bounded.
	if sizeOf(v, int64(r.lim.Text)) > int64(r.lim.Text) {
		return nil, budget("a text of more than %d bytes, at %s", r.lim.Text, n.ID)
	}
	j, err := blueprint.ToJSON(v)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(j)
	if err != nil {
		return nil, err
	}
	if len(b) > r.lim.Text {
		return nil, budget("a text of more than %d bytes, at %s", r.lim.Text, n.ID)
	}
	return one(string(b))
}

func settingsGet(r *run, _ *frame, n *blueprint.CNode) ([]any, error) {
	v, ok := r.e.setting(n.Cfg.Str("key"))
	t := n.Outs[0].Type
	if !ok || v == nil {
		return one(blueprint.Zero(t))
	}
	switch t {
	case blueprint.Secret:
		s, _ := v.(string)
		return one(blueprint.NewSecret(s))
	case blueprint.Number:
		f, _ := v.(float64)
		return one(f)
	case blueprint.Bool:
		b, _ := v.(bool)
		return one(b)
	}
	s, _ := v.(string)
	return one(s)
}

func secretFormat(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	s, err := fill(n.Cfg.Str("template"), r.lim.Text, func(name string) (string, error) {
		v, err := r.arg(fr, n, name)
		sec, _ := v.(blueprint.SecretValue)
		return sec.Reveal(), err
	})
	if err != nil {
		return nil, err
	}
	return one(blueprint.NewSecret(s))
}

func storeGet(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	key, err := r.text(fr, n, "key")
	if err != nil {
		return nil, err
	}
	tx, err := r.txn(n.Cfg.Str("scope"))
	if err != nil {
		return nil, err
	}
	t := n.Outs[0].Type
	s, ok := tx.get(n.Cfg.Str("scope"), "k:"+key)
	if !ok {
		return []any{blueprint.Zero(t), false}, nil
	}
	v, err := fromStored(t, s)
	if err != nil {
		return nil, err
	}
	return []any{v, true}, nil
}

func storeKeys(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	prefix, err := r.text(fr, n, "prefix")
	if err != nil {
		return nil, err
	}
	tx, err := r.txn(n.Cfg.Str("scope"))
	if err != nil {
		return nil, err
	}
	keys := tx.keys(n.Cfg.Str("scope"), prefix)
	out := make(blueprint.List, len(keys))
	for i, k := range keys {
		out[i] = k
	}
	return one(out)
}

func varGet(r *run, _ *frame, n *blueprint.CNode) ([]any, error) {
	v, err := r.getVar(n.Var)
	return []any{v}, err
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func secretEncode(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	v, err := r.arg(fr, n, "secret")
	if err != nil {
		return nil, err
	}
	s, _ := v.(blueprint.SecretValue)
	switch n.Cfg.Str("op") {
	case "url":
		return one(blueprint.NewSecret(url.QueryEscape(s.Reveal())))
	case "json":
		b, _ := json.Marshal(s.Reveal())
		return one(blueprint.NewSecret(string(b)))
	}
	return one(blueprint.NewSecret(base64.StdEncoding.EncodeToString([]byte(s.Reveal()))))
}

// secretHMAC signs a text with a secret as key: the answer to a challenge.
func secretHMAC(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	v, err := r.arg(fr, n, "secret")
	if err != nil {
		return nil, err
	}
	t, err := r.text(fr, n, "text")
	if err != nil {
		return nil, err
	}
	s, _ := v.(blueprint.SecretValue)
	h := sha1.New
	if n.Cfg.Str("algo") == "sha256" {
		h = sha256.New
	}
	m := hmac.New(h, []byte(s.Reveal()))
	m.Write([]byte(t))
	return one(blueprint.NewSecret(hex.EncodeToString(m.Sum(nil))))
}

// magnetHash reads a magnet's btih hash as the modules in Go do (kit.InfoHash):
// 40 hexadecimal digits, or 32 in base 32, given in lower-case hexadecimal.
func magnetHash(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	m, err := r.text(fr, n, "magnet")
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(m)
	if err != nil || u.Scheme != "magnet" {
		return []any{"", false}, nil
	}
	for _, xt := range u.Query()["xt"] {
		h, ok := strings.CutPrefix(xt, "urn:btih:")
		if !ok {
			continue
		}
		switch len(h) {
		case 40:
			if _, err := hex.DecodeString(h); err == nil {
				return []any{strings.ToLower(h), true}, nil
			}
		case 32:
			if b, err := base32.StdEncoding.DecodeString(strings.ToUpper(h)); err == nil {
				return []any{hex.EncodeToString(b), true}, nil
			}
		}
	}
	return []any{"", false}, nil
}

func secretIf(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	c, err := r.arg(fr, n, "condition")
	if err != nil {
		return nil, err
	}
	if ok, _ := c.(bool); !ok {
		return one(blueprint.NewSecret(""))
	}
	v, err := r.arg(fr, n, "secret")
	if err != nil {
		return nil, err
	}
	return one(v)
}

func secretIsSet(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	v, err := r.arg(fr, n, "secret")
	if err != nil {
		return nil, err
	}
	s, _ := v.(blueprint.SecretValue)
	return one(s.Reveal() != "")
}

func titleKey(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	t, err := r.text(fr, n, "title")
	if err != nil {
		return nil, err
	}
	return one(naming.Key(t))
}

func ageMin(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	t, err := r.text(fr, n, "rating")
	if err != nil {
		return nil, err
	}
	if a := rating.Normalize(t); a != nil {
		return []any{float64(*a), true}, nil
	}
	return []any{0.0, false}, nil
}

func secretMatches(r *run, fr *frame, n *blueprint.CNode) ([]any, error) {
	v, err := r.arg(fr, n, "secret")
	if err != nil {
		return nil, err
	}
	s, _ := v.(blueprint.SecretValue)
	re, _ := n.Extra.(*regexp.Regexp)
	return one(re != nil && re.MatchString(s.Reveal()))
}
