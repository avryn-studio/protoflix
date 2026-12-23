package logging

import (
	"fmt"
	"hash/fnv"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"
)

// Recent keeps the latest warnings and errors in memory, grouped by what
// they are (level, component, message, call site), so the admin can read
// them from the web interface without journalctl. It holds what the journal
// holds, already bounded: at most MaxGroups groups of MaxSamples lines each,
// every value cut to maxValue bytes. Keys that name a secret are masked.
// Nothing survives a restart: the journal stays the record.
type Recent struct {
	mu      sync.Mutex
	groups  map[string]*Group
	max     int
	samples int
	started time.Time
	dropped int
	now     func() time.Time
	onNew   func(Group)
	seq     uint64
}

// OnNew sets f, called with each group at its first counted line (see
// Group.Counted: requests their client gave up tell nobody), outside the
// store's lock: f may log. One callback; a later call replaces it.
func (s *Recent) OnNew(f func(Group)) {
	s.mu.Lock()
	s.onNew = f
	s.mu.Unlock()
}

// Group is one kind of problem, with its count and its latest lines.
type Group struct {
	ID        string    `json:"id"`
	Level     string    `json:"level"`
	Component string    `json:"component,omitempty"`
	Message   string    `json:"message"`
	Source    string    `json:"source,omitempty"`
	Count     int       `json:"count"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	// Samples are the latest lines, the most recent first.
	Samples []Sample `json:"samples"`
	// Counted: the lines that are the server's own trouble, without those
	// of a request its client gave up (canceled, connection closed). What
	// the repeated-error alert counts (ADR 0053).
	Counted int    `json:"-"`
	seq     uint64 // order of the latest line: times can tie
}

// Sample is one log line, its attributes flattened to text.
type Sample struct {
	Time          time.Time         `json:"time"`
	CorrelationID string            `json:"correlation_id,omitempty"`
	Error         string            `json:"error,omitempty"`
	Attrs         map[string]string `json:"attrs,omitempty"`
}

// Snapshot is what the admin reads.
type Snapshot struct {
	Since time.Time `json:"since"`
	// Dropped counts the groups pushed out by newer ones.
	Dropped int     `json:"dropped"`
	Groups  []Group `json:"groups"`
}

const (
	defaultGroups  = 200
	defaultSamples = 5
	maxValue       = 4 << 10
	maxAttrs       = 40
)

// NewRecent returns an empty store. Zero or negative sizes take defaults
// (200 groups of 5 lines).
func NewRecent(maxGroups, maxSamples int) *Recent {
	if maxGroups <= 0 {
		maxGroups = defaultGroups
	}
	if maxSamples <= 0 {
		maxSamples = defaultSamples
	}
	return &Recent{groups: map[string]*Group{}, max: maxGroups, samples: maxSamples, started: time.Now(), now: time.Now}
}

func (s *Recent) add(r slog.Record, loggerAttrs []slog.Attr, prefix string, gone bool) {
	sm := Sample{Time: r.Time, Attrs: map[string]string{}}
	if sm.Time.IsZero() {
		sm.Time = s.now()
	}
	var component, src string
	put := func(key string, v slog.Value) {
		switch key {
		case KeyComponent:
			component = v.String()
			return
		case KeyCorrelationID:
			sm.CorrelationID = v.String()
			return
		case KeyError:
			sm.Error = cut(key, v.String())
			return
		case KeySource:
			src = sourceText(v)
			return
		}
		if len(sm.Attrs) >= maxAttrs {
			return
		}
		if secretKey(key) {
			sm.Attrs[key] = "[masked]"
			return
		}
		sm.Attrs[key] = cut(key, v.String())
	}
	for _, a := range loggerAttrs {
		flatten("", a, put)
	}
	r.Attrs(func(a slog.Attr) bool {
		flatten(prefix, a, put)
		return true
	})
	if len(sm.Attrs) == 0 {
		sm.Attrs = nil
	}

	level := r.Level.String()
	key := level + "\x00" + component + "\x00" + r.Message + "\x00" + src
	s.mu.Lock()
	g := s.groups[key]
	if g == nil {
		if len(s.groups) >= s.max {
			s.evict()
		}
		h := fnv.New64a()
		h.Write([]byte(key))
		g = &Group{ID: fmt.Sprintf("%016x", h.Sum64()), Level: level, Component: component,
			Message: r.Message, Source: src, FirstSeen: sm.Time}
		s.groups[key] = g
	}
	g.Count++
	if !gone {
		g.Counted++
	}
	g.LastSeen = sm.Time
	s.seq++
	g.seq = s.seq
	g.Samples = append([]Sample{sm}, g.Samples...)
	if len(g.Samples) > s.samples {
		g.Samples = g.Samples[:s.samples]
	}
	var notify func(Group)
	var copied Group
	if !gone && g.Counted == 1 && s.onNew != nil {
		notify, copied = s.onNew, *g
		copied.Samples = append([]Sample(nil), g.Samples...)
	}
	s.mu.Unlock()
	if notify != nil {
		notify(copied)
	}
}

// Get returns the group with this id, if the store still holds it.
func (s *Recent) Get(id string) (Group, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range s.groups {
		if g.ID == id {
			c := *g
			c.Samples = append([]Sample(nil), g.Samples...)
			return c, true
		}
	}
	return Group{}, false
}

// evict drops the group seen least recently. Called with mu held.
func (s *Recent) evict() {
	var oldKey string
	var old uint64
	for k, g := range s.groups {
		if oldKey == "" || g.seq < old {
			oldKey, old = k, g.seq
		}
	}
	delete(s.groups, oldKey)
	s.dropped++
}

// Snapshot returns the groups at minLevel or above, the most recent first.
func (s *Recent) Snapshot(minLevel slog.Level) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := Snapshot{Since: s.started, Dropped: s.dropped, Groups: []Group{}}
	for _, g := range s.groups {
		var l slog.Level
		if l.UnmarshalText([]byte(g.Level)) == nil && l < minLevel {
			continue
		}
		c := *g
		c.Samples = append([]Sample(nil), g.Samples...)
		out.Groups = append(out.Groups, c)
	}
	sort.Slice(out.Groups, func(i, j int) bool { return out.Groups[i].seq > out.Groups[j].seq })
	return out
}

// Clear empties the store: the admin has read what was there.
func (s *Recent) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.groups = map[string]*Group{}
	s.dropped = 0
	s.started = s.now()
}

func flatten(prefix string, a slog.Attr, put func(string, slog.Value)) {
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup {
		if a.Key == KeySource && prefix == "" {
			put(KeySource, v)
			return
		}
		p := prefix
		if a.Key != "" {
			p += a.Key + "."
		}
		for _, g := range v.Group() {
			flatten(p, g, put)
		}
		return
	}
	if a.Key == "" {
		return
	}
	put(prefix+a.Key, v)
}

func sourceText(v slog.Value) string {
	if v.Kind() != slog.KindGroup {
		return v.String()
	}
	var fn, file, line string
	for _, a := range v.Group() {
		switch a.Key {
		case "function":
			fn = a.Value.String()
		case "file":
			file = a.Value.String()
		case "line":
			line = a.Value.String()
		}
	}
	return fn + " (" + file + ":" + line + ")"
}

// secretKey: a value under this name is never kept, whatever the caller
// logged (the journal's own rules forbid it; this is a second lock).
func secretKey(key string) bool {
	k := strings.ToLower(key)
	if i := strings.LastIndexByte(k, '.'); i >= 0 {
		k = k[i+1:]
	}
	for _, w := range []string{"token", "secret", "password", "passwd", "setup_code", "api_key", "apikey", "cookie", "authorization"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

// cut bounds a value. A stderr says the most at its end, anything else
// (a message, a stack) at its start.
func cut(key, s string) string {
	if len(s) <= maxValue {
		return s
	}
	if strings.Contains(key, "stderr") {
		return "…" + strings.ToValidUTF8(s[len(s)-maxValue:], "")
	}
	return strings.ToValidUTF8(s[:maxValue], "") + "…"
}
