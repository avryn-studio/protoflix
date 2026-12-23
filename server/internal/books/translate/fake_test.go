package translate_test

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"protoflix/server/internal/llm"
)

// loud is a model that puts everything in capitals, marks and all.
type loud struct {
	mu    sync.Mutex
	asked []string // the passages sent, in order
	calls []string // the whole questions
	// answer changes what the call gives: nil texts for nothing.
	answer func(call int, texts []string) ([]string, error)
	terms  func(call int) []map[string]string
	// look gives what a page says; looks counts the pages shown.
	look   func(n int) (string, error)
	looks  int
	system string
}

var numbered = regexp.MustCompile(`(?m)^\[(\d+)\].*\n`)

func passagesIn(q string) []string {
	_, q, _ = strings.Cut(q, "\nPassages to translate:\n")
	at := numbered.FindAllStringIndex(q, -1)
	var out []string
	for i, m := range at {
		end := len(q)
		if i+1 < len(at) {
			end = at[i+1][0]
		}
		out = append(out, strings.TrimSpace(q[m[1]:end]))
	}
	return out
}

func (l *loud) Ask(_ context.Context, q llm.Question) (string, llm.Usage, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if q.Parts[0].JPEG != nil {
		l.looks++
		text, err := l.look(l.looks)
		return text, llm.Usage{Input: 3000, Output: 300}, err
	}
	l.system = q.System
	texts := passagesIn(q.Parts[0].Text)
	l.calls = append(l.calls, q.Parts[0].Text)
	l.asked = append(l.asked, texts...)
	use := llm.Usage{Input: 100, Output: 50}
	out := make([]string, len(texts))
	for i, t := range texts {
		out[i] = strings.ToUpper(t)
	}
	if l.answer != nil {
		var err error
		if out, err = l.answer(len(l.calls), texts); err != nil {
			return "", use, err
		}
		if out == nil {
			for _, t := range texts {
				out = append(out, strings.ToUpper(t))
			}
		}
	}
	ans := map[string]any{"terms": []any{}}
	var ps []map[string]any
	for i, t := range out {
		ps = append(ps, map[string]any{"n": i + 1, "text": t})
	}
	ans["passages"] = ps
	if l.terms != nil {
		ans["terms"] = l.terms(len(l.calls))
	}
	b, _ := json.Marshal(ans)
	return "<think>" + strconv.Itoa(len(l.calls)) + "</think>" + string(b), use, nil
}

func (l *loud) Check(context.Context) error { return nil }
