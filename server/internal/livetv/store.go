package livetv

import (
	"context"
	"sort"
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
)

// Store persists live TV data. The SQL adapter lives in livetv/sqlstore;
// MemStore serves tests.
type Store interface {
	// Freebox returns the Freebox source, ok=false when none is saved.
	Freebox(ctx context.Context) (Source, bool, error)
	// Sources lists every source (the Freebox and the playlists).
	Sources(ctx context.Context) ([]Source, error)
	// Source returns one source.
	Source(ctx context.Context, sourceID id.ID) (Source, bool, error)
	// SaveSource inserts or updates a source.
	SaveSource(ctx context.Context, s Source) error
	// DeleteSource removes a source with its channels and programmes.
	DeleteSource(ctx context.Context, sourceID id.ID) error
	// ReplaceChannels sets the channels of a source (IDs chosen by the
	// caller, so they stay stable across imports); others are removed with
	// their programmes.
	ReplaceChannels(ctx context.Context, sourceID id.ID, chs []Channel) error
	// Channels lists every channel, by number.
	Channels(ctx context.Context) ([]Channel, error)
	// Channel returns one channel.
	Channel(ctx context.Context, channelID id.ID) (Channel, bool, error)
	// ReplaceGuide replaces the programmes of a source's channels.
	ReplaceGuide(ctx context.Context, sourceID id.ID, ps []Programme) error
	// Programme returns one programme.
	Programme(ctx context.Context, programmeID id.ID) (Programme, bool, error)
	// Programmes lists programmes overlapping [from, to), by start.
	Programmes(ctx context.Context, from, to time.Time) ([]Programme, error)
}

// MemStore is an in-memory Store.
type MemStore struct {
	mu       sync.Mutex
	sources  map[id.ID]Source
	channels map[id.ID]Channel
	progs    []Programme
}

// NewMemStore returns an empty store.
func NewMemStore() *MemStore {
	return &MemStore{sources: map[id.ID]Source{}, channels: map[id.ID]Channel{}}
}

func (m *MemStore) Freebox(context.Context) (Source, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sources {
		if s.Kind == KindFreebox || s.Kind == "" {
			return s, true, nil
		}
	}
	return Source{}, false, nil
}

func (m *MemStore) Sources(context.Context) ([]Source, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Source, 0, len(m.sources))
	for _, s := range m.sources {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (m *MemStore) Source(_ context.Context, sid id.ID) (Source, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sources[sid]
	return s, ok, nil
}

func (m *MemStore) SaveSource(_ context.Context, s Source) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s.AppTokenSealed = append([]byte(nil), s.AppTokenSealed...)
	m.sources[s.ID] = s
	return nil
}

func (m *MemStore) DeleteSource(_ context.Context, sid id.ID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sources, sid)
	m.dropChannels(func(c Channel) bool { return c.SourceID == sid })
	return nil
}

func (m *MemStore) dropChannels(match func(Channel) bool) {
	gone := map[id.ID]bool{}
	for cid, c := range m.channels {
		if match(c) {
			gone[cid] = true
			delete(m.channels, cid)
		}
	}
	kept := m.progs[:0]
	for _, p := range m.progs {
		if !gone[p.ChannelID] {
			kept = append(kept, p)
		}
	}
	m.progs = kept
}

func (m *MemStore) ReplaceChannels(_ context.Context, sid id.ID, chs []Channel) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	keep := map[id.ID]bool{}
	for _, c := range chs {
		keep[c.ID] = true
	}
	m.dropChannels(func(c Channel) bool { return c.SourceID == sid && !keep[c.ID] })
	for _, c := range chs {
		c.SourceID = sid
		m.channels[c.ID] = c
	}
	return nil
}

func (m *MemStore) Channels(context.Context) ([]Channel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Channel, 0, len(m.channels))
	for _, c := range m.channels {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

func (m *MemStore) Channel(_ context.Context, cid id.ID) (Channel, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.channels[cid]
	return c, ok, nil
}

func (m *MemStore) ReplaceGuide(_ context.Context, sid id.ID, ps []Programme) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.progs[:0]
	for _, p := range m.progs {
		if c, ok := m.channels[p.ChannelID]; ok && c.SourceID != sid {
			kept = append(kept, p)
		}
	}
	m.progs = append(kept, ps...)
	return nil
}

func (m *MemStore) Programme(_ context.Context, programmeID id.ID) (Programme, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.progs {
		if p.ID == programmeID {
			return p, true, nil
		}
	}
	return Programme{}, false, nil
}

func (m *MemStore) Programmes(_ context.Context, from, to time.Time) ([]Programme, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Programme
	for _, p := range m.progs {
		if p.End.After(from) && p.Start.Before(to) {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}
