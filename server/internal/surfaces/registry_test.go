package surfaces

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

type memStore struct {
	mu sync.Mutex
	m  map[string]json.RawMessage
}

func (s *memStore) Settings(_ context.Context, prefix string) (map[string]json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]json.RawMessage{}
	for k, v := range s.m {
		if strings.HasPrefix(k, prefix) {
			out[k] = v
		}
	}
	return out, nil
}

func (s *memStore) Put(_ context.Context, values map[string]json.RawMessage, _ *id.ID, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range values {
		if v == nil {
			delete(s.m, k)
		} else {
			s.m[k] = v
		}
	}
	return nil
}

// outside stands for a module outside the core.
type outside struct {
	decls   []Decl
	renders atomic.Int32
	slow    chan struct{} // when set, Render waits for it
	answer  string
	fail    bool
	seen    Request
	mu      sync.Mutex
}

func (o *outside) Surfaces() []Decl { return o.decls }
func (o *outside) Render(ctx context.Context, r Request) (json.RawMessage, error) {
	o.renders.Add(1)
	o.mu.Lock()
	o.seen = r
	o.mu.Unlock()
	if o.slow != nil {
		select {
		case <-o.slow:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if o.fail {
		return nil, errors.New("down")
	}
	return json.RawMessage(o.answer), nil
}
func (o *outside) Action(_ context.Context, r Request, action string, values map[string]any) (json.RawMessage, error) {
	if action == "boom" {
		return json.RawMessage(`{"type":"navigate"}`), nil
	}
	b, _ := json.Marshal(map[string]any{"type": "toast", "text": "ok " + values["title"].(string)})
	return b, nil
}
func (o *outside) Asset(context.Context, string) ([]byte, string, error) { return nil, "", ErrNoAsset }

func admin() identity.Principal {
	return identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
}

func member(downloads bool) identity.Principal {
	return identity.Principal{AccountID: id.New(), Role: identity.RoleAdult, Policy: identity.Policy{DownloadsAllowed: downloads}}
}

func setup(t *testing.T, on map[string]bool) (*Registry, *outside, *time.Time) {
	t.Helper()
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	m := &outside{answer: `{"title":"Ce qu'il me manque","blocks":[{"type":"text","text":"Bonjour"}]}`, decls: []Decl{
		{Module: "exemple.surfaces", Name: "missing", Placement: "home", Clients: map[string]bool{"tv": true, "web": true},
			Audience: Everyone, RefreshS: 300, Icon: "sparkles", Label: map[string]string{"fr": "Ce qu'il me manque", "en": "What I miss"}},
		{Module: "exemple.surfaces", Name: "queue", Placement: "nav", Clients: map[string]bool{"tv": false, "web": true},
			Audience: DownloadsAllowed, RefreshS: 2, Icon: "not an icon!", Label: map[string]string{"fr": "File"}},
		{Module: "exemple.surfaces", Name: "future", Placement: "home", Clients: map[string]bool{"tv": true}, Audience: Everyone, Since: 2},
		{Module: "another.module", Name: "stolen", Placement: "nav", Clients: map[string]bool{"tv": true}, Audience: Everyone},
	}}
	r := New(Options{Store: &memStore{m: map[string]json.RawMessage{}}, Now: func() time.Time { return now },
		Enabled: func(_ context.Context, module string) bool { return on == nil || on[module] },
		Subject: func(_ context.Context, module string, account id.ID) (string, error) {
			return "subj-" + account.String()[:6], nil
		},
		Timeout: 200 * time.Millisecond})
	r.Add(m)
	return r, m, &now
}

func names(list []Summary) string {
	var out []string
	for _, s := range list {
		out = append(out, s.Name)
	}
	return strings.Join(out, ",")
}

func TestWhoSeesWhat(t *testing.T) {
	ctx := context.Background()
	r, _, _ := setup(t, nil)
	cases := []struct {
		who    identity.Principal
		client string
		want   string
	}{
		{admin(), "tv", "missing"},        // queue is off on the TV by default; future needs blocks 2
		{admin(), "web", "missing,queue"}, // an admin is of every permission audience
		{member(false), "web", "missing"}, // not allowed to download
		{member(true), "web", "missing,queue"},
	}
	for i, c := range cases {
		list, err := r.List(ctx, c.who, c.client, 1, "fr-FR")
		if err != nil {
			t.Fatal(err)
		}
		if got := names(list); got != c.want {
			t.Errorf("case %d: %q, want %q", i, got, c.want)
		}
	}
	// The stolen declaration (another module's name) never shows; an unknown
	// icon becomes a neutral one; refresh is 5 s at least; labels follow the language.
	list, _ := r.List(ctx, admin(), "web", 2, "en-GB")
	if got := names(list); got != "future,missing,queue" && got != "missing,queue" {
		t.Errorf("blocks 2: %q", got)
	}
	for _, s := range list {
		if s.Name == "queue" && (s.Icon != "info" || s.RefreshS != 5 || s.Label != "File") {
			t.Errorf("queue: %+v", s)
		}
		if s.Name == "missing" && s.Label != "What I miss" {
			t.Errorf("label: %+v", s)
		}
	}
	// A module switched off has no surface.
	off, _, _ := setup(t, map[string]bool{})
	if list, _ := off.List(ctx, admin(), "web", 1, ""); len(list) != 0 {
		t.Errorf("module off: %v", names(list))
	}
	if _, _, err := off.Read(ctx, admin(), "web", 1, "exemple.surfaces", "missing", nil, Context{}, ""); err != ErrNotFound {
		t.Errorf("read while off: %v", err)
	}
}

func TestAdministratorChooses(t *testing.T) {
	ctx := context.Background()
	r, _, _ := setup(t, nil)
	yes, everyone, admins := true, Everyone, Admins
	// The TV page appears once turned on.
	a, err := r.Choose(ctx, "exemple.surfaces", "queue", "tv", true, &yes, false, nil, nil, "fr")
	if err != nil || !a.Clients["tv"].Enabled || a.Clients["tv"].Default.Enabled {
		t.Fatalf("%v %+v", err, a)
	}
	if list, _ := r.List(ctx, member(true), "tv", 1, ""); names(list) != "missing,queue" {
		t.Fatalf("turned on: %s", names(list))
	}
	// An audience wider than the module's is refused; a narrower one applies.
	if _, err := r.Choose(ctx, "exemple.surfaces", "queue", "tv", false, nil, true, &everyone, nil, ""); err == nil {
		t.Fatal("audience widened")
	}
	if _, err := r.Choose(ctx, "exemple.surfaces", "queue", "tv", false, nil, true, &admins, nil, ""); err != nil {
		t.Fatal(err)
	}
	if list, _ := r.List(ctx, member(true), "tv", 1, ""); names(list) != "missing" {
		t.Fatalf("admins only: %s", names(list))
	}
	// null goes back to what the module proposes.
	if _, err := r.Choose(ctx, "exemple.surfaces", "queue", "tv", true, nil, true, nil, nil, ""); err != nil {
		t.Fatal(err)
	}
	if list, _ := r.List(ctx, admin(), "tv", 1, ""); names(list) != "missing" {
		t.Fatalf("back to default: %s", names(list))
	}
	if _, err := r.Choose(ctx, "exemple.surfaces", "future", "web", true, &yes, false, nil, nil, ""); err == nil {
		t.Fatal("a client the surface does not offer was accepted")
	}
	if _, err := r.Choose(ctx, "exemple.surfaces", "nothing", "web", true, &yes, false, nil, nil, ""); err != ErrNotFound {
		t.Fatalf("unknown surface: %v", err)
	}
}

func TestReadCachesAndKeepsSecrets(t *testing.T) {
	ctx := context.Background()
	r, m, now := setup(t, nil)
	p := member(false)
	pg, etag, err := r.Read(ctx, p, "tv", 1, "exemple.surfaces", "missing", map[string]string{"x": "1"},
		Context{ItemID: "itm_01JD8XQ3R5V7W9Y1Z3A5C7E9G1", PositionMS: 61_234}, "fr-FR")
	if err != nil || pg.RefreshS != 300 || pg.Stale || etag == "" || len(pg.Blocks) != 1 {
		t.Fatalf("%v %+v %q", err, pg, etag)
	}
	m.mu.Lock()
	seen := m.seen
	m.mu.Unlock()
	if seen.Context.PositionMS != 60_000 || seen.Audience != "member" || !strings.HasPrefix(seen.Subject, "subj-") || seen.Locale != "fr-FR" {
		t.Fatalf("the module was told: %+v", seen)
	}
	// Same page within its refresh: one call to the module, the same ETag.
	_, etag2, _ := r.Read(ctx, p, "tv", 1, "exemple.surfaces", "missing", map[string]string{"x": "1"},
		Context{ItemID: "itm_01JD8XQ3R5V7W9Y1Z3A5C7E9G1", PositionMS: 65_000}, "fr-FR")
	if m.renders.Load() != 1 || etag2 != etag {
		t.Fatalf("%d renders", m.renders.Load())
	}
	// Past it, the module is asked again; down, its last answer is served, said stale.
	*now = now.Add(301 * time.Second)
	m.fail = true
	pg, _, err = r.Read(ctx, p, "tv", 1, "exemple.surfaces", "missing", map[string]string{"x": "1"},
		Context{ItemID: "itm_01JD8XQ3R5V7W9Y1Z3A5C7E9G1", PositionMS: 65_000}, "fr-FR")
	if err != nil || !pg.Stale || m.renders.Load() != 2 {
		t.Fatalf("stale: %v %+v", err, pg)
	}
	// Never answered: a notice instead.
	pg, _, err = r.Read(ctx, p, "tv", 1, "exemple.surfaces", "missing", nil, Context{}, "fr-FR")
	if err != nil || pg.Blocks[0].(map[string]any)["type"] != "notice" {
		t.Fatalf("notice: %v %+v", err, pg)
	}
	// Out of contract: a notice too.
	m.fail = false
	m.answer = `{"blocks":[{"type":"html","html":"<script>"}]}`
	pg, _, _ = r.Read(ctx, p, "tv", 1, "exemple.surfaces", "missing", map[string]string{"other": "1"}, Context{}, "")
	if pg.Blocks[0].(map[string]any)["type"] != "notice" {
		t.Fatalf("out of contract shown: %+v", pg)
	}
	// Bad input from the client.
	if _, _, err := r.Read(ctx, p, "tv", 1, "exemple.surfaces", "missing", map[string]string{"Bad Key": "1"}, Context{}, ""); err == nil {
		t.Fatal("bad parameter accepted")
	}
	if _, _, err := r.Read(ctx, p, "tv", 1, "exemple.surfaces", "missing", nil, Context{ItemID: "../x"}, ""); err == nil {
		t.Fatal("bad item_id accepted")
	}
}

// Two screens on the same page while the module is slow: one call.
func TestOneCallInFlight(t *testing.T) {
	ctx := context.Background()
	r, m, _ := setup(t, nil)
	m.slow = make(chan struct{})
	p := member(false)
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, _ = r.Read(ctx, p, "web", 1, "exemple.surfaces", "missing", nil, Context{}, "fr")
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(m.slow)
	wg.Wait()
	if n := m.renders.Load(); n != 1 {
		t.Fatalf("%d calls", n)
	}
}

func TestSlowModuleGivesANotice(t *testing.T) {
	r, m, _ := setup(t, nil)
	m.slow = make(chan struct{}) // never answers
	t0 := time.Now()
	pg, _, err := r.Read(context.Background(), member(false), "web", 1, "exemple.surfaces", "missing", nil, Context{}, "fr")
	if err != nil || pg.Blocks[0].(map[string]any)["type"] != "notice" || time.Since(t0) > 2*time.Second {
		t.Fatalf("%v %+v after %v", err, pg, time.Since(t0))
	}
}

func TestActions(t *testing.T) {
	ctx := context.Background()
	r, m, _ := setup(t, nil)
	p := member(false)
	// Another page of the module, cached before the action, is read again after it.
	read := func() {
		if _, _, err := r.Read(ctx, admin(), "web", 1, "exemple.surfaces", "queue", nil, Context{}, "fr"); err != nil {
			t.Fatal(err)
		}
	}
	read()
	read()
	before := m.renders.Load()
	res, err := r.Act(ctx, p, "web", 1, "exemple.surfaces", "missing", "send", nil, map[string]any{"title": "Dune", "n": float64(2)}, Context{}, "fr")
	if err != nil || res["type"] != "toast" || res["text"] != "ok Dune" {
		t.Fatalf("%v %+v", err, res)
	}
	read()
	if m.renders.Load() != before+1 {
		t.Fatalf("the module's other page was served from before the action: %d renders", m.renders.Load())
	}
	if _, err := r.Act(ctx, p, "web", 1, "exemple.surfaces", "missing", "send", nil, map[string]any{"n": 1.5}, Context{}, ""); err == nil {
		t.Fatal("a fraction accepted as an integer")
	}
	if _, err := r.Act(ctx, p, "web", 1, "exemple.surfaces", "missing", "send", nil, map[string]any{"o": map[string]any{}}, Context{}, ""); err == nil {
		t.Fatal("an object accepted as a value")
	}
	if _, err := r.Act(ctx, p, "web", 1, "exemple.surfaces", "missing", "boom", nil, nil, Context{}, ""); err != ErrModule {
		t.Fatalf("out of contract result: %v", err)
	}
	// Not of its audience: as if it did not exist.
	if _, err := r.Act(ctx, member(false), "web", 1, "exemple.surfaces", "queue", "send", nil, map[string]any{"title": "x"}, Context{}, ""); err != ErrNotFound {
		t.Fatalf("audience: %v", err)
	}
	// Thirty a minute per account.
	q := member(false)
	var last error
	for range actionsPerMinute + 1 {
		_, last = r.Act(ctx, q, "web", 1, "exemple.surfaces", "missing", "send", nil, map[string]any{"title": "x"}, Context{}, "")
	}
	if last != ErrRate {
		t.Fatalf("action %d: %v", actionsPerMinute+1, last)
	}
}

func TestSlice(t *testing.T) {
	for in, want := range map[int64]int64{-5: 0, 0: 0, 9_999: 0, 10_000: 10_000, 61_234: 60_000} {
		if got := Slice(in); got != want {
			t.Errorf("Slice(%d) = %d", in, got)
		}
	}
}

// The phone app follows the web where a module says nothing of it, and has
// its own choice once the administrator makes one.
func TestPhonesFollowTheWeb(t *testing.T) {
	ctx := context.Background()
	r, _, _ := setup(t, nil)
	if list, _ := r.List(ctx, admin(), Mobile, 1, ""); names(list) != "missing,queue" {
		t.Fatalf("mobile as web: %s", names(list))
	}
	no := false
	a, err := r.Choose(ctx, "exemple.surfaces", "queue", Mobile, true, &no, false, nil, nil, "")
	if err != nil || a.Clients[Mobile].Enabled || !a.Clients["web"].Enabled {
		t.Fatalf("%v %+v", err, a.Clients)
	}
	if list, _ := r.List(ctx, admin(), Mobile, 1, ""); names(list) != "missing" {
		t.Fatalf("turned off on phones: %s", names(list))
	}
	if list, _ := r.List(ctx, admin(), "web", 1, ""); names(list) != "missing,queue" {
		t.Fatalf("the web kept it: %s", names(list))
	}
	// A surface for the TV alone never reaches a phone.
	if _, err := r.Choose(ctx, "exemple.surfaces", "future", Mobile, true, &no, false, nil, nil, ""); err == nil {
		t.Fatal("a TV-only surface was offered on phones")
	}
}

// Audit V1, 5.3: every summary says whose module it is, so that clients can mark its screens.
func TestSummariesNameTheirModule(t *testing.T) {
	ctx := context.Background()
	r, _, _ := setup(t, nil)
	asked := 0
	r.o.Origin = func(_ context.Context, module string) (string, string) {
		asked++
		return "Exemple", "Dépôt de Léa"
	}
	list, err := r.List(ctx, admin(), "web", 1, "fr-FR")
	if err != nil || len(list) == 0 {
		t.Fatalf("%v %v", list, err)
	}
	for _, s := range list {
		if s.ModuleName != "Exemple" || s.ModuleSource != "Dépôt de Léa" {
			t.Errorf("%+v", s)
		}
	}
	if asked != 1 {
		t.Errorf("origin asked %d times for one module", asked)
	}
}
