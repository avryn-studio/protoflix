package errorreport

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ReduceLine is the reducer of the reports, for other texts that may leave
// the server (the diagnostic bundle): quoted parts, URLs, e-mails, IPs,
// memory addresses and long numbers are replaced; a line that still names a
// path gives "".
func ReduceLine(s string) string { return reduceLine(s) }

// Word keeps a single short token (an encoder, a state, a version) and
// drops anything else.
func Word(s string) string { return word(s) }

var (
	logKeyRe = regexp.MustCompile(`^[a-z0-9_.]{1,64}$`)
	// The free texts of a line, reduced like a report's; any other text
	// stays only when it is a single short token.
	freeKeys = map[string]bool{"msg": true, "error": true, "why": true, "reason": true}
)

// dropKey: the ids that would link a line to a person or a request, what
// names a place, and what names a secret never leave, whatever the value.
func dropKey(k string) bool {
	last := k
	if i := strings.LastIndexByte(k, '.'); i >= 0 {
		last = k[i+1:]
	}
	if last == "id" || strings.HasSuffix(last, "_id") || strings.HasPrefix(k, "route.") {
		return true
	}
	// A file or a folder, not a count of them ("files", "dirs").
	for _, w := range []string{"file", "dir", "folder"} {
		if last == w || strings.HasSuffix(last, "_"+w) || strings.HasPrefix(last, w+"_") || strings.HasPrefix(last, w+"name") {
			return true
		}
	}
	for _, w := range []string{"token", "secret", "password", "passwd", "setup_code", "api_key", "apikey", "cookie", "authorization",
		"path", "url", "host", "addr", "ip", "email", "user", "login", "title", "name", "label", "query", "remote",
		// What a household named or chose: titles, people, places, searches.
		"item", "album", "artist", "track", "series", "episode", "library", "show", "person", "account",
		"device", "client", "owner", "tag", "text", "search", "word", "lang"} {
		if strings.Contains(last, w) {
			return true
		}
	}
	return false
}

// ReduceLogLine rebuilds one line of the JSON log from its allowed parts,
// as a report is built: its time to the second, level, message, component
// and code site; its error and other free texts reduced; numbers, booleans
// and single short tokens as they are. Every id, every key that names a
// place, a person or a secret, and any other text stay out. ok is false for
// a line that is not a log record.
func ReduceLogLine(line []byte) (string, bool) {
	d := json.NewDecoder(bytes.NewReader(line))
	d.UseNumber()
	var rec map[string]any
	if d.Decode(&rec) != nil || rec == nil {
		return "", false
	}
	msg, _ := rec["msg"].(string)
	level, _ := rec["level"].(string)
	if msg == "" || level == "" {
		return "", false
	}
	out := map[string]any{}
	if ts, ok := rec["time"].(string); ok {
		if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
			out["time"] = t.UTC().Format(time.RFC3339)
		}
	}
	out["level"] = word(level)
	if m := reduceLine(msg); m != "" {
		out["msg"] = m
	}
	if src, ok := rec["source"].(map[string]any); ok {
		fn, _ := src["function"].(string)
		file, _ := src["file"].(string)
		line, _ := src["line"].(json.Number)
		if s := codeSite(fn + " (" + file + ":" + line.String() + ")"); s != "" {
			out["source"] = s
		}
	}
	delete(rec, "time")
	delete(rec, "level")
	delete(rec, "msg")
	delete(rec, "source")
	var walk func(prefix string, v any)
	walk = func(k string, v any) {
		if !logKeyRe.MatchString(k) || dropKey(k) {
			return
		}
		switch x := v.(type) {
		case map[string]any:
			for sub, sv := range x {
				walk(k+"."+sub, sv)
			}
		case json.Number, bool:
			out[k] = x
		case string:
			last := k[strings.LastIndexByte(k, '.')+1:]
			switch {
			case k == "error_types":
				if t := typeList(x); t != "" {
					out[k] = t
				}
			case last == "command":
				if c := reduceCommand(x); c != "" {
					out[k] = c
				}
			case last == "stderr":
				if s := reduceStderr(x); len(s) > 0 {
					out[k] = s
				}
			case freeKeys[last]:
				if r := reduceLine(x); r != "" {
					out[k] = r
				}
			default:
				if w := word(x); w != "" {
					out[k] = w
				}
			}
		}
	}
	for k, v := range rec {
		walk(k, v)
	}
	return encodeOrdered(out), true
}

// encodeOrdered writes time, level, message and code site first, then the
// rest by key.
func encodeOrdered(m map[string]any) string {
	var b strings.Builder
	b.WriteByte('{')
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	first := []string{"time", "level", "msg", "component", "source"}
	slices.SortFunc(keys, func(a, b string) int {
		ia, ib := slices.Index(first, a), slices.Index(first, b)
		switch {
		case ia >= 0 && ib >= 0:
			return ia - ib
		case ia >= 0:
			return -1
		case ib >= 0:
			return 1
		}
		return strings.Compare(a, b)
	})
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(plainJSON(k))
		b.WriteByte(':')
		b.Write(plainJSON(m[k]))
	}
	b.WriteByte('}')
	return b.String()
}

// plainJSON encodes v without escaping <, > and &: the lines are read by a
// person, and "<ip>" says more than "\u003cip\u003e".
func plainJSON(v any) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.Encode(v)
	return bytes.TrimRight(b.Bytes(), "\n")
}
