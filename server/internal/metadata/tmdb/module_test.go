package tmdb

import (
	"context"
	"testing"
)

const projectKey = "00000000000000000000000000000001"

// A release carries the project's key: TMDB is on and has nothing to set. A
// build from the sources needs the administrator's key.
func TestTheProjectsKeyIsEnough(t *testing.T) {
	ctx := context.Background()
	with := &Module{BuiltInKey: projectKey}
	man := with.Manifest()
	if !man.On || len(man.Settings) != 0 {
		t.Fatalf("with a key: on %v, %d settings", man.On, len(man.Settings))
	}
	with.Configure(ctx, true, map[string]any{})
	if c := with.Provider(); c == nil || c.o.Key != projectKey || !with.ByDefault() {
		t.Fatalf("no client on the project's key")
	}
	if !with.VideosAllowed() {
		t.Fatal("no trailers")
	}
	with.Configure(ctx, false, map[string]any{})
	if with.Provider() != nil || with.ByDefault() {
		t.Fatal("turned off, it still works")
	}

	without := &Module{}
	man = without.Manifest()
	if man.On || len(man.Settings) == 0 || man.Settings[0].Key != "api_key" || !man.Settings[0].Required {
		t.Fatalf("without a key: on %v, asks for %v", man.On, man.Settings)
	}
	without.Configure(ctx, true, map[string]any{})
	if without.Provider() != nil {
		t.Fatal("a client without any key")
	}
}

// The records follow the server's language, even set after the first start,
// unless the administrator chose one.
func TestRecordsFollowTheServersLanguage(t *testing.T) {
	server := "fr"
	m := &Module{BuiltInKey: projectKey, ServerLanguage: func() string { return server }}
	m.Configure(context.Background(), true, map[string]any{"language": languageAuto})
	if got := m.Provider().o.Language; got != "fr-FR" {
		t.Fatalf("first: %s", got)
	}
	server = "en"
	m.Follow()
	if c := m.Provider(); c.o.Language != "en-US" || c.country != "US" || c.o.Key != projectKey {
		t.Fatalf("after: %s %s", c.o.Language, c.country)
	}
	m.Configure(context.Background(), true, map[string]any{"language": "de-DE"})
	m.Follow()
	if got := m.Provider().o.Language; got != "de-DE" {
		t.Fatalf("chosen: %s", got)
	}
}
