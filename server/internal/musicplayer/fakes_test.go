package musicplayer

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"math/rand/v2"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// memStore keeps everything in memory, as the sqlstore does on disk.
type memStore struct {
	mu       sync.Mutex
	queues   map[[2]id.ID]Stored
	settings map[id.ID]AccountSettings
	feedback map[id.ID]map[string]Feedback
	plays    map[id.ID][]Play
	devices  map[[2]id.ID]string
}

func newMemStore() *memStore {
	return &memStore{queues: map[[2]id.ID]Stored{}, settings: map[id.ID]AccountSettings{},
		feedback: map[id.ID]map[string]Feedback{}, plays: map[id.ID][]Play{}, devices: map[[2]id.ID]string{}}
}

// copyQueue goes through JSON, as the store does.
func copyQueue(q Queue) Queue {
	b, _ := json.Marshal(q)
	var out Queue
	_ = json.Unmarshal(b, &out)
	return out
}

func (m *memStore) Queue(_ context.Context, account, device id.ID) (Stored, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.queues[[2]id.ID{account, device}]
	st.Queue = copyQueue(st.Queue)
	return st, ok, nil
}

func (m *memStore) SaveQueue(_ context.Context, st Stored) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st.Queue = copyQueue(st.Queue)
	m.queues[[2]id.ID{st.Account, st.Device}] = st
	return nil
}

func (m *memStore) SavePosition(_ context.Context, account, device id.ID, item string, ms int64, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.queues[[2]id.ID{account, device}]
	if !ok {
		return ErrNoQueue
	}
	st.PositionItem, st.PositionMs, st.UpdatedAt = item, ms, now
	m.queues[[2]id.ID{account, device}] = st
	return nil
}

func (m *memStore) Queues(_ context.Context, account id.ID) ([]Stored, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Stored
	for k, st := range m.queues {
		if k[0] == account {
			st.DeviceName = m.devices[k]
			out = append(out, st)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

func (m *memStore) AccountDevice(_ context.Context, account, device id.ID) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.devices[[2]id.ID{account, device}]
	return n, ok, nil
}

func (m *memStore) Settings(_ context.Context, account id.ID) (AccountSettings, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.settings[account]
	return s, ok, nil
}

func (m *memStore) SaveSettings(_ context.Context, account id.ID, s AccountSettings, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings[account] = s
	return nil
}

func (m *memStore) SetFeedback(_ context.Context, account id.ID, f Feedback) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.feedback[account] == nil {
		m.feedback[account] = map[string]Feedback{}
	}
	m.feedback[account][f.Song.Key()] = f
	return nil
}

func (m *memStore) DeleteFeedback(_ context.Context, account id.ID, song, kind string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if f, ok := m.feedback[account][song]; ok && f.Kind == kind {
		delete(m.feedback[account], song)
	}
	return nil
}

func (m *memStore) Feedback(_ context.Context, account id.ID, kind string, limit int) ([]Feedback, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Feedback
	for _, f := range m.feedback[account] {
		if f.Kind == kind {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *memStore) FeedbackOf(_ context.Context, account id.ID, songs []string) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]string{}
	for _, s := range songs {
		if f, ok := m.feedback[account][s]; ok {
			out[s] = f.Kind
		}
	}
	return out, nil
}

func (m *memStore) AddPlays(_ context.Context, account id.ID, plays []Play) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.plays[account] = append(plays, m.plays[account]...)
	return nil
}

func (m *memStore) Plays(_ context.Context, account id.ID, limit int) ([]Play, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.plays[account]
	if len(out) > limit {
		out = out[:limit]
	}
	return append([]Play{}, out...), nil
}

func (m *memStore) FirstPlay(_ context.Context, account id.ID) (time.Time, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ps := m.plays[account]
	if len(ps) == 0 {
		return time.Time{}, false, nil
	}
	return ps[len(ps)-1].At, true, nil
}

// fakeLibrary is a library of albums, each of one artist and genre.
type fakeLibrary struct {
	tracks  []catalog.RadioTrack // in album order
	albums  map[id.ID][]id.ID
	titles  map[id.ID]string
	artists map[id.ID]string // artist id → name
	lists   map[id.ID][]id.ID
	plays   []catalog.TrackPlay
	hidden  map[id.ID]bool // not visible to the account
}

func newFakeLibrary() *fakeLibrary {
	return &fakeLibrary{albums: map[id.ID][]id.ID{}, titles: map[id.ID]string{}, artists: map[id.ID]string{}, lists: map[id.ID][]id.ID{}, hidden: map[id.ID]bool{}}
}

// album adds an album of n tracks.
func (l *fakeLibrary) album(artist, title, genre string, n int, video func(i int) string) (id.ID, []id.ID) {
	al := id.New()
	l.titles[al] = title
	var ids []id.ID
	for i := 0; i < n; i++ {
		t := id.New()
		r := catalog.RadioTrack{Track: catalog.TrackRow{ID: t, AlbumID: al, Title: fmt.Sprintf("%s %d", title, i+1), Artist: artist,
			Number: i + 1, Duration: 3 * time.Minute, Codec: "flac", Available: true}, AlbumTitle: title, AlbumArtist: artist,
			ArtistKey: catalog.ArtistKey(artist), Genres: []string{genre}}
		if video != nil {
			r.Video = video(i)
		}
		l.tracks = append(l.tracks, r)
		ids = append(ids, t)
	}
	l.albums[al] = ids
	return al, ids
}

func (l *fakeLibrary) byID(t id.ID) (catalog.RadioTrack, bool) {
	for _, r := range l.tracks {
		if r.Track.ID == t && !l.hidden[t] {
			return r, true
		}
	}
	return catalog.RadioTrack{}, false
}

func (l *fakeLibrary) RadioTracks(_ context.Context, _ identity.Principal, q catalog.RadioQuery) ([]catalog.RadioTrack, error) {
	var out []catalog.RadioTrack
	for _, r := range l.tracks {
		if l.hidden[r.Track.ID] {
			continue
		}
		match := false
		for _, a := range q.Artists {
			if catalog.ArtistKey(a) == r.ArtistKey {
				match = true
			}
		}
		for _, g := range q.Genres {
			for _, rg := range r.Genres {
				if strings.EqualFold(g, rg) {
					match = true
				}
			}
		}
		if match {
			out = append(out, r)
		}
	}
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	if len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func (l *fakeLibrary) RadioTracksByID(_ context.Context, _ identity.Principal, ids []id.ID) (map[id.ID]catalog.RadioTrack, error) {
	out := map[id.ID]catalog.RadioTrack{}
	for _, t := range ids {
		if r, ok := l.byID(t); ok {
			out[t] = r
		}
	}
	return out, nil
}

func (l *fakeLibrary) TracksOfVideos(_ context.Context, _ identity.Principal, refs []catalog.SongRef) (map[int]catalog.RadioTrack, error) {
	out := map[int]catalog.RadioTrack{}
	for i, ref := range refs {
		for _, r := range l.tracks {
			if r.Video != "" && r.Video == ref.Video && !l.hidden[r.Track.ID] {
				out[i] = r
			}
		}
	}
	return out, nil
}

func (l *fakeLibrary) TrackPlays(_ context.Context, _ identity.Principal, before time.Time, _ int) ([]catalog.TrackPlay, error) {
	var out []catalog.TrackPlay
	for _, p := range l.plays {
		if p.At.Before(before) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (l *fakeLibrary) AlbumOf(_ context.Context, _ identity.Principal, album id.ID) (catalog.AlbumDetail, error) {
	ids, ok := l.albums[album]
	if !ok {
		return catalog.AlbumDetail{}, catalog.ErrNotFound
	}
	d := catalog.AlbumDetail{AlbumSummary: catalog.AlbumSummary{ID: id.Encode(id.Item, album), Title: l.titles[album]}}
	for _, t := range ids {
		d.Tracks = append(d.Tracks, catalog.TrackView{ID: id.Encode(id.Item, t)})
	}
	return d, nil
}

func (l *fakeLibrary) PlaylistOf(_ context.Context, _ identity.Principal, pl id.ID) (catalog.PlaylistDetail, error) {
	ids, ok := l.lists[pl]
	if !ok {
		return catalog.PlaylistDetail{}, catalog.ErrNotFound
	}
	d := catalog.PlaylistDetail{PlaylistView: catalog.PlaylistView{Name: "Ma playlist"}}
	for _, t := range ids {
		d.Entries = append(d.Entries, catalog.PlaylistEntryView{Track: catalog.TrackView{ID: id.Encode(id.Item, t)}})
	}
	return d, nil
}

func (l *fakeLibrary) ArtistOf(_ context.Context, _ identity.Principal, artist id.ID) (catalog.ArtistDetail, error) {
	name, ok := l.artists[artist]
	if !ok {
		return catalog.ArtistDetail{}, catalog.ErrNotFound
	}
	d := catalog.ArtistDetail{ArtistView: catalog.ArtistView{Name: name}}
	for al, ids := range l.albums {
		if r, ok := l.byID(ids[0]); ok && r.AlbumArtist == name {
			d.Albums = append(d.Albums, catalog.AlbumSummary{ID: id.Encode(id.Item, al)})
		}
	}
	return d, nil
}

// fakeYouTube gives a radio of distinct artists, and keeps what it was asked.
type fakeYouTube struct {
	mu       sync.Mutex
	radios   int
	guests   []bool
	prepared []string
	ready    map[string]bool
	failed   map[string]bool
	liked    []string
	pages    map[string]ytmusicwire.Page
	allowed  bool
	radioOf  func(r ytmusicwire.RadioRequest) ytmusicwire.Radio
}

func newFakeYouTube() *fakeYouTube {
	y := &fakeYouTube{ready: map[string]bool{}, failed: map[string]bool{}, pages: map[string]ytmusicwire.Page{}, allowed: true}
	y.radioOf = func(r ytmusicwire.RadioRequest) ytmusicwire.Radio {
		seed := r.Video
		if seed == "" {
			seed = "vNAME" + fmt.Sprint(len(r.Title))
		}
		out := ytmusicwire.Radio{Video: seed}
		for i := 0; i < 50; i++ {
			v := fmt.Sprintf("y%08x%02d", crc32.ChecksumIEEE([]byte(seed)), i)
			out.Items = append(out.Items, ytmusicwire.Item{Kind: ytmusicwire.KindTrack, ID: v, Title: "Titre " + v,
				Artist: fmt.Sprintf("Artiste YT %d", i%25), Seconds: 200})
		}
		return out
	}
	return y
}

func (y *fakeYouTube) Allowed(identity.Principal) bool { return y.allowed }
func (y *fakeYouTube) Radio(_ context.Context, r ytmusicwire.RadioRequest) (ytmusicwire.Radio, error) {
	y.mu.Lock()
	defer y.mu.Unlock()
	y.radios++
	y.guests = append(y.guests, r.Guest)
	return y.radioOf(r), nil
}
func (y *fakeYouTube) Page(_ context.Context, _ identity.Principal, pid string) (ytmusicwire.Page, error) {
	p, ok := y.pages[pid]
	if !ok {
		return p, ErrNotFound
	}
	return p, nil
}
func (y *fakeYouTube) Prepare(v string) {
	y.mu.Lock()
	defer y.mu.Unlock()
	y.prepared = append(y.prepared, v)
}
func (y *fakeYouTube) State(v string) (bool, bool) {
	y.mu.Lock()
	defer y.mu.Unlock()
	return y.ready[v], y.failed[v]
}
func (y *fakeYouTube) Liked(_ context.Context, _ identity.Principal, v string) {
	y.mu.Lock()
	defer y.mu.Unlock()
	y.liked = append(y.liked, v)
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// env is a player over fakes.
type env struct {
	t     *testing.T
	ctx   context.Context
	store *memStore
	lib   *fakeLibrary
	yt    *fakeYouTube
	bus   *events.Bus
	clk   *clock
	svc   *Service
	admin identity.Principal
	guest identity.Principal
}

func newEnv(t *testing.T) *env {
	e := &env{t: t, ctx: context.Background(), store: newMemStore(), lib: newFakeLibrary(), yt: newFakeYouTube(),
		bus: events.NewBus(256), clk: &clock{t: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)}}
	e.svc = New(Options{Store: e.store, Library: e.lib, YouTube: e.yt, Bus: e.bus, Now: e.clk.now, Rand: rand.New(rand.NewPCG(1, 2))})
	e.admin = identity.Principal{AccountID: id.New(), DeviceID: id.New(), Role: identity.RoleAdmin}
	e.guest = identity.Principal{AccountID: id.New(), DeviceID: id.New(), Role: identity.RoleAdult, Policy: identity.Policy{DownloadsAllowed: true}}
	return e
}

func (e *env) on(p identity.Principal, device id.ID) identity.Principal {
	p.DeviceID = device
	e.store.devices[[2]id.ID{p.AccountID, device}] = "Appareil"
	return p
}

func catalogPlay(track id.ID, artist string, at time.Time) catalog.TrackPlay {
	return catalog.TrackPlay{TrackID: track, Artist: artist, AlbumArt: artist, At: at, PlayedMs: 180000, Completed: true}
}
