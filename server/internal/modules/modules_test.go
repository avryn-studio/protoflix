package modules_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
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

func (s *memStore) Put(_ context.Context, vals map[string]json.RawMessage, _ *id.ID, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range vals {
		if v == nil {
			delete(s.m, k)
		} else {
			s.m[k] = v
		}
	}
	return nil
}

func (s *memStore) dump() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, _ := json.Marshal(s.m)
	return string(b)
}

type fakeModule struct {
	id, requires string
	key          string
	checkErr     error
}

func (f *fakeModule) Manifest() modules.Manifest {
	m := modules.Manifest{ID: f.id, Name: f.id, Category: "metadata", Support: "experimental",
		Settings: []modules.Setting{{Key: "api_key", Label: "Clé", Type: modules.Secret, Required: true},
			{Key: "language", Label: "Langue", Type: modules.Choice, Default: "fr-FR",
				Choices: []modules.ChoiceOption{{Value: "fr-FR"}, {Value: "en-US"}}}}}
	if f.requires != "" {
		m.Requires = []string{f.requires}
	}
	return m
}

func (f *fakeModule) Configure(_ context.Context, enabled bool, s map[string]any) {
	f.key, _ = s["api_key"].(string)
	if !enabled {
		f.key = ""
	}
}
func (f *fakeModule) Check(context.Context) error { return f.checkErr }
func (f *fakeModule) Unavailable() string         { return "" }

type purgeableModule struct {
	fakeModule
	purged  int
	failure error
}

func (p *purgeableModule) Purge(context.Context) error {
	p.purged++
	return p.failure
}

func TestPurge(t *testing.T) {
	ctx := context.Background()
	box, err := secretbox.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	store := &memStore{m: map[string]json.RawMessage{}}
	a := &purgeableModule{fakeModule: fakeModule{id: "metadata.a"}}
	svc := modules.NewService(store, box, nil, a)
	if err := svc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	on, off := true, false
	if _, err := svc.Update(ctx, "metadata.a", &on, map[string]json.RawMessage{"api_key": json.RawMessage(`"s3cr3t"`)}, nil); err != nil {
		t.Fatal(err)
	}
	recorded := 0
	record := func(context.Context) error { recorded++; return nil }

	if err := svc.Purge(ctx, "metadata.none", "metadata.none", nil, record); !errors.Is(err, modules.ErrNotFound) {
		t.Errorf("unknown module: %v", err)
	}
	if err := svc.Purge(ctx, "metadata.a", "metadata.a", nil, record); !errors.Is(err, modules.ErrEnabled) {
		t.Errorf("enabled module: %v", err)
	}
	if _, err := svc.Update(ctx, "metadata.a", &off, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, confirm := range []string{"", "metadata", "metadata.b"} {
		if err := svc.Purge(ctx, "metadata.a", confirm, nil, record); !errors.Is(err, modules.ErrConfirm) {
			t.Errorf("confirmation %q: %v", confirm, err)
		}
	}
	if a.purged != 0 || recorded != 0 {
		t.Fatalf("refused purges went through: purged %d, recorded %d", a.purged, recorded)
	}

	// Not recorded, not erased.
	refused := errors.New("audit down")
	if err := svc.Purge(ctx, "metadata.a", "metadata.a", nil, func(context.Context) error { return refused }); !errors.Is(err, refused) || a.purged != 0 {
		t.Fatalf("without a record: %v, purged %d", err, a.purged)
	}
	// A failure keeps the settings, so the admin can ask again.
	a.failure = errors.New("disk")
	if err := svc.Purge(ctx, "metadata.a", "metadata.a", nil, record); !errors.Is(err, a.failure) {
		t.Fatalf("failing purge: %v", err)
	}
	if !strings.Contains(store.dump(), "api_key") {
		t.Fatal("settings erased by a failed purge")
	}

	a.failure = nil
	if err := svc.Purge(ctx, "metadata.a", "metadata.a", nil, record); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(store.dump(), "metadata.a") {
		t.Fatalf("settings left: %s", store.dump())
	}
	if a.key != "" {
		t.Fatalf("the module kept its key: %q", a.key)
	}
	v, err := svc.Get(ctx, "metadata.a")
	if err != nil || v.State != "disabled" {
		t.Fatalf("after purge: %+v, %v", v, err)
	}
}

// A module's id can start like another's: its purge must not reach the other.
func TestPurgeLeavesAModuleWithALongerIDAlone(t *testing.T) {
	ctx := context.Background()
	box, err := secretbox.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	store := &memStore{m: map[string]json.RawMessage{}}
	short := &fakeModule{id: "metadata"}
	long := &fakeModule{id: "metadata.b"}
	svc := modules.NewService(store, box, nil, short, long)
	on := true
	if _, err := svc.Update(ctx, "metadata.b", &on, map[string]json.RawMessage{"api_key": json.RawMessage(`"s3cr3t"`)}, nil); err != nil {
		t.Fatal(err)
	}
	if err := svc.Purge(ctx, "metadata", "metadata", nil, nil); err != nil {
		t.Fatal(err)
	}
	v, err := svc.Get(ctx, "metadata.b")
	if err != nil || v.State != "enabled" || !*v.Settings[0].HasValue {
		t.Fatalf("the other module lost its settings: %+v, %v", v, err)
	}
}

func TestModuleLifecycle(t *testing.T) {
	ctx := context.Background()
	box, err := secretbox.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	store := &memStore{m: map[string]json.RawMessage{}}
	a := &fakeModule{id: "metadata.a"}
	b := &fakeModule{id: "metadata.b", requires: "metadata.a"}
	svc := modules.NewService(store, box, nil, a, b)
	if err := svc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	on, off := true, false
	v, err := svc.Update(ctx, "metadata.a", &on, nil, nil)
	if err != nil || v.State != "needs_setup" {
		t.Fatalf("enabled without key: %+v, %v", v, err)
	}
	if _, err := svc.Update(ctx, "metadata.b", &on, map[string]json.RawMessage{"api_key": json.RawMessage(`"k"`)}, nil); err != nil {
		t.Fatalf("dependency enabled: %v", err)
	}
	v, err = svc.Update(ctx, "metadata.a", nil, map[string]json.RawMessage{"api_key": json.RawMessage(`"s3cr3t"`)}, nil)
	if err != nil || v.State != "enabled" || a.key != "s3cr3t" {
		t.Fatalf("with key: %+v, %v, key %q", v, err, a.key)
	}
	// The secret is stored sealed and never shown.
	shown, _ := json.Marshal(v)
	if strings.Contains(store.dump(), "s3cr3t") || strings.Contains(string(shown), "s3cr3t") || !*v.Settings[0].HasValue {
		t.Fatalf("secret exposed: %s / %s", shown, store.dump())
	}
	// A refused key shows as an error with its message.
	a.checkErr = errors.New("Clé API refusée")
	v, _ = svc.Update(ctx, "metadata.a", nil, map[string]json.RawMessage{"language": json.RawMessage(`"en-US"`)}, nil)
	if v.State != "error" || v.StateDetail == nil || *v.StateDetail != "Clé API refusée" {
		t.Fatalf("error state: %+v", v)
	}
	if active, _ := svc.Active(ctx); len(active) != 1 || active[0] != "metadata.b" {
		t.Fatalf("active = %v", active)
	}
	for _, bad := range []map[string]json.RawMessage{{"language": json.RawMessage(`"xx"`)}, {"nope": json.RawMessage(`1`)}, {"api_key": json.RawMessage(`"  "`)}} {
		if _, err := svc.Update(ctx, "metadata.a", nil, bad, nil); !modules.Is(err, "validation_failed") {
			t.Errorf("%v accepted: %v", bad, err)
		}
	}
	// A set-up left to finish (an account to link) is not an error.
	a.checkErr = modules.SetupNeeded("Aucun compte relié")
	v, _ = svc.Update(ctx, "metadata.a", nil, map[string]json.RawMessage{"language": json.RawMessage(`"fr-FR"`)}, nil)
	if v.State != "needs_setup" || v.StateDetail == nil || *v.StateDetail != "Aucun compte relié" {
		t.Fatalf("setup state: %+v", v)
	}
	// Once done on the module's own screen, a recheck clears it.
	a.checkErr = nil
	svc.Recheck(ctx, "metadata.a")
	for i := 0; ; i++ {
		if v, _ = svc.Get(ctx, "metadata.a"); v.State == "enabled" {
			break
		}
		if i == 100 {
			t.Fatalf("after recheck: %+v", v)
		}
		time.Sleep(10 * time.Millisecond)
	}
	a.checkErr = nil
	v, _ = svc.Update(ctx, "metadata.a", nil, map[string]json.RawMessage{"api_key": json.RawMessage(`null`)}, nil)
	if v.State != "needs_setup" || a.key != "" {
		t.Fatalf("secret removal: %+v", v)
	}
	// A dependency must be enabled first.
	svc.Update(ctx, "metadata.a", &off, nil, nil)
	svc.Update(ctx, "metadata.b", &off, nil, nil)
	if _, err := svc.Update(ctx, "metadata.b", &on, nil, nil); !modules.Is(err, "module_dependency") {
		t.Fatalf("dependency not enforced: %v", err)
	}
	if _, err := svc.Get(ctx, "nope"); !errors.Is(err, modules.ErrNotFound) {
		t.Fatalf("unknown module: %v", err)
	}
}
