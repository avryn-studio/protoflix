package engine

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/blueprint"
)

// What a module keeps: one file for the module, one per person, in its data folder.
// A run reads them when it first needs them, holds them while it runs, and writes
// them only if it succeeds: a run that fails changes nothing.

const maxKeys = 1000

var subjectPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

type store struct {
	dir                   string
	subjectMax, moduleMax int
	mu                    sync.Mutex
	locks                 map[string]*sync.Mutex
	module                sync.Mutex
}

func newStore(dir string, subjectMax, moduleMax int) *store {
	return &store{dir: dir, subjectMax: subjectMax, moduleMax: moduleMax, locks: map[string]*sync.Mutex{}}
}

func (s *store) lockFor(subject string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.locks[subject]
	if l == nil {
		l = &sync.Mutex{}
		s.locks[subject] = l
	}
	return l
}

// stored is a value with its kind, to read it back as it was.
type stored struct {
	Kind string `json:"t"`
	V    any    `json:"v"`
}

// txn is what one run reads and changes.
type txn struct {
	s       *store
	subject string
	unlock  []func()
	files   map[string]map[string]stored // scope → key → value
	changed map[string]bool
}

func (s *store) path(scope, subject string) string {
	if scope == blueprint.ScopeModule {
		return filepath.Join(s.dir, "blueprint", "module.json")
	}
	return filepath.Join(s.dir, "blueprint", "subjects", subject+".json")
}

// txn begins, or continues, the run's access. Both locks are taken at once, the
// person's first, so two runs never wait on each other in a circle.
func (r *run) txn(scope string) (*txn, error) {
	if scope == blueprint.ScopeSubject && !subjectPattern.MatchString(r.subject) {
		return nil, errors.New("no person here: a value kept per person needs a surface")
	}
	if r.tx == nil {
		s := r.e.store
		tx := &txn{s: s, subject: r.subject, files: map[string]map[string]stored{}, changed: map[string]bool{}}
		if subjectPattern.MatchString(r.subject) {
			l := s.lockFor(r.subject)
			l.Lock()
			tx.unlock = append(tx.unlock, l.Unlock)
		}
		s.module.Lock()
		tx.unlock = append(tx.unlock, s.module.Unlock)
		r.tx = tx
	}
	return r.tx, r.tx.load(scope)
}

func (t *txn) load(scope string) error {
	if _, ok := t.files[scope]; ok {
		return nil
	}
	m := map[string]stored{}
	b, err := os.ReadFile(t.s.path(scope, t.subject))
	switch {
	case err == nil:
		if err := json.Unmarshal(b, &m); err != nil {
			return fmt.Errorf("kept values unreadable: %v", err)
		}
	case !os.IsNotExist(err):
		return fmt.Errorf("kept values unreadable: %v", err)
	}
	t.files[scope] = m
	return nil
}

func (t *txn) get(scope, key string) (stored, bool) {
	v, ok := t.files[scope][key]
	return v, ok
}

func (t *txn) set(scope, key string, v any) error {
	kind := kindOf(v)
	var j any
	if sv, ok := v.(sealedValue); ok {
		kind, j = "sealed", base64.StdEncoding.EncodeToString(sv.b)
	} else {
		var err error
		if j, err = blueprint.ToJSON(v); err != nil {
			return err
		}
	}
	m := t.files[scope]
	if _, ok := m[key]; !ok && len(m) >= maxKeys {
		return fmt.Errorf("%d kept values at most", maxKeys)
	}
	m[key] = stored{Kind: kind, V: j}
	t.changed[scope] = true
	return nil
}

func (t *txn) delete(scope, key string) {
	if _, ok := t.files[scope][key]; ok {
		delete(t.files[scope], key)
		t.changed[scope] = true
	}
}

func (r *run) release() {
	if r.tx != nil {
		for i := len(r.tx.unlock) - 1; i >= 0; i-- {
			r.tx.unlock[i]()
		}
		r.tx = nil
	}
}

// commit writes what changed, each file whole, or nothing over its quota.
func (r *run) commit() error {
	t := r.tx
	if t == nil {
		return nil
	}
	type out struct {
		path string
		b    []byte
	}
	var writes []out
	for scope := range t.changed {
		b, err := json.Marshal(t.files[scope])
		if err != nil {
			return err
		}
		limit := t.s.subjectMax
		if scope == blueprint.ScopeModule {
			limit = t.s.moduleMax
		}
		if len(b) > limit {
			return fmt.Errorf("kept values over %d bytes: nothing was kept", limit)
		}
		writes = append(writes, out{t.s.path(scope, t.subject), b})
	}
	for _, w := range writes {
		if err := os.MkdirAll(filepath.Dir(w.path), 0o700); err != nil {
			return err
		}
		tmp := w.path + ".tmp"
		if err := os.WriteFile(tmp, w.b, 0o600); err != nil {
			return err
		}
		if err := os.Rename(tmp, w.path); err != nil {
			return err
		}
	}
	return nil
}

// kindOf names a value's type as it is kept.
func kindOf(v any) string {
	switch v.(type) {
	case bool:
		return "bool"
	case float64:
		return "number"
	case string:
		return "text"
	case time.Time:
		return "date"
	case blueprint.ItemID:
		return "item"
	case blueprint.JSONValue:
		return "json"
	case blueprint.Rec:
		return "record"
	case blueprint.List:
		return "list"
	case blueprint.BlockList:
		return "blocks"
	}
	return "json"
}

// fromStored reads a kept value as type t.
func fromStored(t blueprint.Type, s stored) (any, error) {
	want := string(t)
	if t.IsList() {
		want = "list"
	}
	if s.Kind != want {
		return nil, fmt.Errorf("the value kept is a %s, not a %s", s.Kind, t)
	}
	return fromJSONAs(t, s.V)
}

func fromJSONAs(t blueprint.Type, v any) (any, error) {
	bad := fmt.Errorf("the value kept does not read as %s", t)
	switch t {
	case blueprint.Bool:
		b, ok := v.(bool)
		if !ok {
			return nil, bad
		}
		return b, nil
	case blueprint.Number:
		f, ok := v.(float64)
		if !ok {
			return nil, bad
		}
		return f, nil
	case blueprint.Text:
		s, ok := v.(string)
		if !ok {
			return nil, bad
		}
		return s, nil
	case blueprint.Date:
		s, _ := v.(string)
		d, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return nil, bad
		}
		return d.UTC(), nil
	case blueprint.Item:
		s, ok := v.(string)
		if !ok {
			return nil, bad
		}
		return blueprint.ItemID(s), nil
	case blueprint.JSON:
		return blueprint.JSONValue{V: v}, nil
	case blueprint.Record:
		rec, ok := blueprint.FromJSON(v).(blueprint.Rec)
		if !ok {
			return nil, bad
		}
		return rec, nil
	case blueprint.Blocks:
		l, ok := v.([]any)
		if !ok {
			return nil, bad
		}
		out := make(blueprint.BlockList, 0, len(l))
		for _, b := range l {
			m, ok := b.(map[string]any)
			if !ok {
				return nil, bad
			}
			out = append(out, m)
		}
		return out, nil
	}
	if e := t.Elem(); e != "" {
		l, ok := v.([]any)
		if !ok {
			return nil, bad
		}
		out := make(blueprint.List, 0, len(l))
		for _, x := range l {
			y, err := fromJSONAs(e, x)
			if err != nil {
				return nil, err
			}
			out = append(out, y)
		}
		return out, nil
	}
	return nil, bad
}

// getVar reads a variable: a run variable from the run, a kept one from its file.
func (r *run) getVar(v *blueprint.CVar) (any, error) {
	if x, ok := r.vars[v.Name]; ok {
		return x, nil
	}
	if v.Scope == blueprint.ScopeRun {
		return v.Default, nil
	}
	if v.Scope == blueprint.ScopeSession {
		r.e.mu.Lock()
		x, ok := r.e.session[v.Name]
		r.e.mu.Unlock()
		if !ok {
			return v.Default, nil
		}
		return x, nil
	}
	tx, err := r.txn(v.Scope)
	if err != nil {
		return nil, err
	}
	s, ok := tx.get(v.Scope, "v:"+v.Name)
	if !ok {
		return v.Default, nil
	}
	if v.Type == blueprint.Secret {
		x, err := r.unseal(s)
		if err != nil {
			return nil, err
		}
		r.vars[v.Name] = x
		return x, nil
	}
	x, err := fromStored(v.Type, s)
	if err != nil {
		// A graph whose variable changed type starts it again.
		return v.Default, nil
	}
	r.vars[v.Name] = x
	return x, nil
}

func (r *run) setVar(v *blueprint.CVar, x any) error {
	if x == nil {
		x = blueprint.Zero(v.Type)
	}
	r.vars[v.Name] = x
	if v.Scope == blueprint.ScopeRun {
		return nil
	}
	// At once, not with the run's other writes: a session number given by a
	// service holds even if this run then fails.
	if v.Scope == blueprint.ScopeSession {
		r.e.mu.Lock()
		if r.e.session == nil {
			r.e.session = map[string]any{}
		}
		r.e.session[v.Name] = x
		r.e.mu.Unlock()
		return nil
	}
	tx, err := r.txn(v.Scope)
	if err != nil {
		return err
	}
	if v.Type == blueprint.Secret {
		sealed, err := r.seal(x)
		if err != nil {
			return err
		}
		x = sealed
	}
	return tx.set(v.Scope, "v:"+v.Name, x)
}

// sealedValue is a kept secret, as the server sealed it.
type sealedValue struct{ b []byte }

// seal has the server seal a secret before it is kept; an empty one is kept empty.
func (r *run) seal(x any) (any, error) {
	s, _ := x.(blueprint.SecretValue)
	if s.Reveal() == "" {
		return "", nil
	}
	sl, ok := r.e.o.Host.(Sealer)
	if !ok {
		return nil, errors.New("this place keeps no secret")
	}
	b, err := sl.Seal(r.ctx, []byte(s.Reveal()))
	if err != nil {
		return nil, errors.New("the server did not seal the secret")
	}
	return sealedValue{b}, nil
}

// unseal reads a kept secret back. One the server no longer opens (another
// key, another module) is as if it were not kept.
func (r *run) unseal(s stored) (any, error) {
	text, _ := s.V.(string)
	if s.Kind != "sealed" || text == "" {
		return blueprint.NewSecret(""), nil
	}
	b, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return blueprint.NewSecret(""), nil
	}
	sl, ok := r.e.o.Host.(Sealer)
	if !ok {
		return nil, errors.New("this place keeps no secret")
	}
	plain, err := sl.Open(r.ctx, b)
	if err != nil {
		return blueprint.NewSecret(""), nil
	}
	return blueprint.NewSecret(string(plain)), nil
}

// storedKeys lists the keys kept under a prefix, sorted.
func (t *txn) keys(scope, prefix string) []string {
	var out []string
	for k := range t.files[scope] {
		if rest, ok := strings.CutPrefix(k, "k:"); ok && strings.HasPrefix(rest, prefix) {
			out = append(out, rest)
		}
	}
	sort.Strings(out)
	return out
}

// Forget erases what is kept for a pseudonym: its account is gone (subject.forget).
// A run of that person waits; one that starts after finds nothing.
func (e *Engine) Forget(subject string) error {
	if !subjectPattern.MatchString(subject) {
		return errors.New("bad subject")
	}
	s := e.store
	l := s.lockFor(subject)
	l.Lock()
	defer l.Unlock()
	if err := os.Remove(s.path(blueprint.ScopeSubject, subject)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
