package app

import (
	"context"
	"sync"

	"protoflix/server/internal/metadata"
	"protoflix/server/internal/metadata/remote"
	"protoflix/server/internal/modules"
)

// A module made without code may take the role of the films and series source
// (ADR 0038, role "metadata"): it speaks TMDB's ids, which the catalogue keeps,
// and its answers go through the same checks as any module's (metadata/remote).
// The TMDB built into the server comes first when it is set up; the module
// takes its place otherwise.

// metadataProgram is what the store runs for such a module.
type metadataProgram interface {
	modules.Module
	modules.Purger
	Close()
	Call(ctx context.Context, method string, params, result any) error
}

// metadataGraph is the source a module gives, while it is on.
type metadataGraph struct {
	mu       sync.RWMutex
	owner    *metadataModule
	provider metadata.Provider
	videos   bool
	// music is the albums' source a module in the role "music" gives.
	musicOwner *metadataModule
	music      metadata.MusicSource
}

func (g *metadataGraph) albums() metadata.MusicSource {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.music
}

func (g *metadataGraph) get() (metadata.Provider, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.provider, g.videos
}

// metadataModule sits around the program in the catalogue of modules.
type metadataModule struct {
	metadataProgram
	graph *metadataGraph
	// changed asks for every library to be matched again with this source.
	changed func(enabled bool)
	// music: the module gives albums (role "music"), not films and series.
	music bool
}

// Notices of the program, when it has some.
func (m *metadataModule) Notices() []modules.Notice {
	if n, ok := m.metadataProgram.(modules.Noticer); ok {
		return n.Notices()
	}
	return nil
}

// Configure starts or stops the program, and offers it as the source.
func (m *metadataModule) Configure(ctx context.Context, enabled bool, settings map[string]any) {
	m.metadataProgram.Configure(ctx, enabled, settings)
	videos, set := settings["external_videos"].(bool)
	m.graph.mu.Lock()
	if m.music {
		if enabled {
			m.graph.musicOwner, m.graph.music = m, remote.MusicProvider{Call: m.metadataProgram.Call}
		} else if m.graph.musicOwner == m {
			m.graph.musicOwner, m.graph.music = nil, nil
		}
	} else if enabled {
		m.graph.owner, m.graph.provider, m.graph.videos = m, remote.Provider{Call: m.metadataProgram.Call}, videos || !set
	} else if m.graph.owner == m {
		m.graph.owner, m.graph.provider, m.graph.videos = nil, nil, false
	}
	m.graph.mu.Unlock()
	if m.changed != nil {
		m.changed(enabled)
	}
}

// Close ends the program.
func (m *metadataModule) Close() {
	m.metadataProgram.Close()
	m.detach()
}

// Purge removes the program's data. The catalogue keeps what it matched.
func (m *metadataModule) Purge(ctx context.Context) error {
	if err := m.metadataProgram.Purge(ctx); err != nil {
		return err
	}
	m.detach()
	return nil
}

func (m *metadataModule) detach() {
	m.graph.mu.Lock()
	defer m.graph.mu.Unlock()
	if m.graph.owner == m {
		m.graph.owner, m.graph.provider, m.graph.videos = nil, nil, false
	}
	if m.graph.musicOwner == m {
		m.graph.musicOwner, m.graph.music = nil, nil
	}
}
