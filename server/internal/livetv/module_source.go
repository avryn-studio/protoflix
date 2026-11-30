package livetv

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"protoflix/server/internal/livetv/m3u"
	"regexp"
	"slices"
	"strings"
	"time"

	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/id"
)

// A module made without code may be a source of channels (role "tv"): it gives
// the channels, their streams and the address of their guide; the server keeps
// the rest, as for a playlist (ADR 0038): it stores them, reads the guide,
// checks every stream before FFmpeg opens it, and repackages them itself. Such
// a source is kept as a playlist whose address names its module ("module:<id>"):
// the playlists' storage and rules apply, without another kind of source.

// MethodChannels is the call a TV module answers.
const MethodChannels = "tv.channels"

const moduleScheme = "module:"

// moduleCall reaches a TV module.
type moduleCall func(ctx context.Context, method string, params, result any) error

type tvModule struct {
	call       moduleCall
	allowLocal bool
	recordings bool // it answers tv.recordings and tv.recording
}

// Methods of the recordings role.
const (
	MethodRecordings = "tv.recordings"
	MethodRecording  = "tv.recording"
)

// moduleOf names the module a source belongs to, "" for another source.
func moduleOf(src Source) string {
	if src.Kind != KindM3U {
		return ""
	}
	m, _ := strings.CutPrefix(src.URL, moduleScheme)
	if m == src.URL {
		return ""
	}
	return m
}

// sourceOn says whether a source's channels may be shown and played: its
// module's when it has one, else its kind's.
func (s *Service) sourceOn(src Source) bool {
	if m := moduleOf(src); m != "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		_, ok := s.modules[m]
		return ok
	}
	return s.kindOn(src.Kind)
}

func (s *Service) anyModule() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.modules) > 0
}

// channelAnswer is what a TV module gives.
type channelAnswer struct {
	GuideURL string `json:"guide_url"`
	Channels []struct {
		Name     string `json:"name"`
		Number   int    `json:"number"`
		GuideID  string `json:"guide_id"`
		Logo     string `json:"logo"`
		Group    string `json:"group"`
		URL      string `json:"url"`
		Variants []struct {
			Quality string `json:"quality"`
			URL     string `json:"url"`
		} `json:"variants"`
	} `json:"channels"`
}

// moduleStream is a stream a module may give: http, https or rtsp (a box's
// tuner), with no account in it. Where it points is checked when it opens.
func moduleStream(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "rtsp") && u.Host != "" && u.User == nil && len(raw) <= 2000
}

// qualities a stream may have, best first.
var qualities = map[string]int{"uhd": 0, "hd": 1, "sd": 2, "auto": 3, "ld": 4}

const moduleLimit = 60 * time.Second

// fetchModule asks a module its channels, checked as a playlist's entries are.
func (s *Service) fetchModule(ctx context.Context, src Source) (Playlist, error) {
	s.mu.Lock()
	m, ok := s.modules[moduleOf(src)]
	s.mu.Unlock()
	if !ok {
		return Playlist{}, ErrPlaylistFetch.with("le module de cette source n'est pas actif")
	}
	limited, cancel := context.WithTimeout(ctx, moduleLimit)
	defer cancel()
	var a channelAnswer
	if err := m.call(limited, MethodChannels, struct{}{}, &a); err != nil {
		return Playlist{}, ErrPlaylistFetch.with("le module de cette source ne répond pas")
	}
	pl := Playlist{}
	if validGuideURL(a.GuideURL) == nil {
		pl.GuideURL = a.GuideURL
	}
	for _, c := range a.Channels {
		name := clip(c.Name, 128)
		var vs []m3u.Variant
		seen := map[string]bool{}
		for _, v := range c.Variants {
			q := strings.ToLower(strings.TrimSpace(v.Quality))
			if _, ok := qualities[q]; !ok || seen[q] || !moduleStream(v.URL) || len(vs) >= len(qualities) {
				continue
			}
			seen[q] = true
			vs = append(vs, m3u.Variant{Quality: q, URL: v.URL})
		}
		slices.SortStableFunc(vs, func(a, b m3u.Variant) int { return qualities[a.Quality] - qualities[b.Quality] })
		if len(vs) > 0 {
			c.URL = vs[0].URL
		}
		if !moduleStream(c.URL) || name == "" {
			pl.Skipped++
			continue
		}
		if len(pl.Entries) >= MaxPlaylistEntries {
			return Playlist{}, ErrPlaylistFetch.with("le module donne trop de chaînes")
		}
		e := PlaylistEntry{Name: name, GuideID: clip(c.GuideID, 128), Group: clip(c.Group, 64), URL: c.URL, Variants: vs}
		if c.Number > 0 && c.Number < 100000 {
			e.Number = c.Number
		}
		if httpURL(c.Logo) {
			e.Logo = clip(c.Logo, 1000)
		}
		pl.Entries = append(pl.Entries, e)
	}
	return pl, nil
}

// attachModule makes a module a source, created at its first start.
func (s *Service) attachModule(ctx context.Context, moduleID, name string, call moduleCall, allowLocal, recordings bool) {
	s.mu.Lock()
	if s.modules == nil {
		s.modules = map[string]tvModule{}
	}
	s.modules[moduleID] = tvModule{call: call, allowLocal: allowLocal, recordings: recordings}
	s.mu.Unlock()
	all, err := s.cfg.Store.Sources(ctx)
	if err != nil {
		s.log.WarnContext(ctx, "tv module: sources", slog.Any("error", err))
		return
	}
	now := s.now()
	var src Source
	for _, x := range all {
		if moduleOf(x) == moduleID {
			src = x
		}
	}
	if src.ID == (id.ID{}) {
		src = Source{ID: id.New(), Kind: KindM3U, URL: moduleScheme + moduleID, Scope: ScopeAll, EPG: true, MaxStreams: defaultListStream, CreatedAt: now}
	}
	src.Name, src.State, src.AllowLocal, src.UpdatedAt = clip(name, 80), StateActive, allowLocal, now
	if err := s.cfg.Store.SaveSource(ctx, src); err != nil {
		s.log.WarnContext(ctx, "tv module: saving its source", slog.Any("error", err))
		return
	}
	// Its channels at once, its guide soon after.
	go func() {
		ctx := context.WithoutCancel(ctx)
		if err := s.importPlaylist(ctx, src.ID); err != nil {
			return
		}
		if cur, ok, err := s.cfg.Store.Source(ctx, src.ID); err == nil && ok {
			s.guideSoon(cur)
		}
	}()
}

func (s *Service) detachModule(moduleID string) {
	s.mu.Lock()
	delete(s.modules, moduleID)
	s.mu.Unlock()
}

// forgetModule removes a module's source, with its channels and guide.
func (s *Service) forgetModule(ctx context.Context, moduleID string) error {
	s.detachModule(moduleID)
	all, err := s.cfg.Store.Sources(ctx)
	if err != nil {
		return err
	}
	for _, x := range all {
		if moduleOf(x) == moduleID {
			return s.cfg.Store.DeleteSource(ctx, x.ID)
		}
	}
	return nil
}

// ModuleProgram is what the store runs for a TV module.
type ModuleProgram interface {
	modules.Module
	modules.Purger
	Close()
	Call(ctx context.Context, method string, params, result any) error
}

// SourceModule sits around a TV module in the catalogue of modules.
type SourceModule struct {
	ModuleProgram
	S *Service
	// Recordings: it takes the role recordings too.
	Recordings bool
}

// Notices of the program, when it has some.
func (m *SourceModule) Notices() []modules.Notice {
	if n, ok := m.ModuleProgram.(modules.Noticer); ok {
		return n.Notices()
	}
	return nil
}

// Configure starts or stops the program, and its source with it. The streams of
// a module whose address is on the local network may be there too: the
// administrator said so (the setting the server adds).
func (m *SourceModule) Configure(ctx context.Context, enabled bool, settings map[string]any) {
	m.ModuleProgram.Configure(ctx, enabled, settings)
	man := m.Manifest()
	if !enabled {
		m.S.detachModule(man.ID)
		return
	}
	local, _ := settings["local_network"].(bool)
	m.S.attachModule(ctx, man.ID, man.Name, m.ModuleProgram.Call, local, m.Recordings)
}

// Close ends the program.
func (m *SourceModule) Close() {
	m.ModuleProgram.Close()
	m.S.detachModule(m.Manifest().ID)
}

// Purge removes the program's data, and its source.
func (m *SourceModule) Purge(ctx context.Context) error {
	if err := m.ModuleProgram.Purge(ctx); err != nil {
		return err
	}
	return m.S.forgetModule(ctx, m.Manifest().ID)
}

// ---------- a module's recordings ----------

// recordingAnswer is one recording a module lists.
type recordingAnswer struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Subtitle string    `json:"subtitle"`
	Channel  string    `json:"channel"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Size     int64     `json:"size"`
	State    string    `json:"state"`
}

const maxModuleRecordings = 5000

// moduleSources are the sources of the active modules that have recordings.
func (s *Service) moduleSources(ctx context.Context) ([]Source, map[string]tvModule, error) {
	s.mu.Lock()
	mods := map[string]tvModule{}
	for id, m := range s.modules {
		if m.recordings {
			mods[id] = m
		}
	}
	s.mu.Unlock()
	if len(mods) == 0 {
		return nil, nil, nil
	}
	all, err := s.cfg.Store.Sources(ctx)
	if err != nil {
		return nil, nil, err
	}
	var out []Source
	for _, src := range all {
		if _, ok := mods[moduleOf(src)]; ok && src.State == StateActive {
			out = append(out, src)
		}
	}
	return out, mods, nil
}

// listModule asks a module its recordings, checked.
func listModule(ctx context.Context, m tvModule) ([]recordingAnswer, error) {
	limited, cancel := context.WithTimeout(ctx, moduleLimit)
	defer cancel()
	var a struct {
		Recordings []recordingAnswer `json:"recordings"`
	}
	if err := m.call(limited, MethodRecordings, struct{}{}, &a); err != nil {
		return nil, err
	}
	out := make([]recordingAnswer, 0, len(a.Recordings))
	for _, r := range a.Recordings {
		r.ID, r.Title = clip(r.ID, 200), clip(r.Title, 300)
		if r.ID == "" || len(out) == maxModuleRecordings {
			continue
		}
		r.Subtitle, r.Channel, r.State = clip(r.Subtitle, 300), clip(r.Channel, 128), clip(r.State, 32)
		r.Size = max(r.Size, 0)
		out = append(out, r)
	}
	return out, nil
}

// moduleRecordings lists the recordings of the modules; one that fails is
// left out, and logged.
func (s *Service) moduleRecordings(ctx context.Context) []RecordingView {
	srcs, mods, err := s.moduleSources(ctx)
	if err != nil {
		s.log.WarnContext(ctx, "tv module: sources", slog.Any("error", err))
		return nil
	}
	var out []RecordingView
	for _, src := range srcs {
		recs, err := listModule(ctx, mods[moduleOf(src)])
		if err != nil {
			s.log.InfoContext(ctx, "tv module: recordings unavailable", slog.String("module", moduleOf(src)), slog.Any("error", err))
			continue
		}
		for _, r := range recs {
			out = append(out, RecordingView{ID: recordingIDOf(src, r.ID), Title: r.Title, Subtitle: r.Subtitle, Channel: r.Channel,
				Start: r.Start.UTC(), End: r.End.UTC(), Size: r.Size, State: r.State})
		}
	}
	return out
}

// openModuleRecording finds a recording among the modules' and has the server
// open it: at the address the module gives, checked as its streams are, with
// the header it names, no redirect followed.
func (s *Service) openModuleRecording(ctx context.Context, recordingID, rangeHeader string) (RecordingFile, bool, error) {
	srcs, mods, err := s.moduleSources(ctx)
	if err != nil {
		return RecordingFile{}, false, err
	}
	for _, src := range srcs {
		m := mods[moduleOf(src)]
		recs, err := listModule(ctx, m)
		if err != nil {
			continue
		}
		for _, r := range recs {
			if recordingIDOf(src, r.ID) != recordingID {
				continue
			}
			f, err := s.fetchModuleRecording(ctx, src, m, r.ID, rangeHeader)
			return f, true, err
		}
	}
	return RecordingFile{}, false, nil
}

var headerName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,63}$`)

// refusedRecordingHeaders are the server's to set.
var refusedRecordingHeaders = []string{"Host", "Connection", "Content-Length", "Transfer-Encoding", "Range", "Cookie", "Upgrade", "Te", "Trailer"}

func (s *Service) fetchModuleRecording(ctx context.Context, src Source, m tvModule, boxID, rangeHeader string) (RecordingFile, error) {
	limited, cancel := context.WithTimeout(ctx, moduleLimit)
	var a struct {
		URL    string `json:"url"`
		Header string `json:"header"`
		Value  string `json:"value"`
	}
	err := m.call(limited, MethodRecording, struct {
		ID string `json:"id"`
	}{boxID}, &a)
	cancel()
	if err != nil {
		return RecordingFile{}, ErrStreamFailed.with("le module ne donne pas cet enregistrement")
	}
	u, err := url.Parse(a.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || len(a.URL) > 2000 {
		return RecordingFile{}, ErrStreamFailed.with("l'adresse de cet enregistrement est refusée")
	}
	if err := streamAllowed(ctx, src, a.URL); err != nil {
		return RecordingFile{}, ErrStreamFailed.with("l'adresse de cet enregistrement est refusée (réseau local)")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return RecordingFile{}, ErrStreamFailed
	}
	if a.Header != "" && a.Value != "" {
		if !headerName.MatchString(a.Header) || slices.Contains(refusedRecordingHeaders, http.CanonicalHeaderKey(a.Header)) ||
			strings.ContainsFunc(a.Value, isControl) || len(a.Value) > 4096 {
			return RecordingFile{}, ErrStreamFailed.with("l'en-tête de cet enregistrement est refusé")
		}
		req.Header.Set(a.Header, a.Value)
	}
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	c := s.recordingClients[0]
	if src.AllowLocal {
		c = s.recordingClients[1]
	}
	resp, err := c.Do(req)
	if err != nil {
		return RecordingFile{}, ErrStreamFailed.with("l'enregistrement ne répond pas")
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		resp.Body.Close()
		return RecordingFile{}, ErrStreamFailed.with(fmt.Sprintf("l'enregistrement répond HTTP %d", resp.StatusCode))
	}
	h := http.Header{}
	for _, k := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := resp.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	// What a box records: an MPEG transport stream; nothing a browser would run.
	h.Set("Content-Type", "video/mp2t")
	return RecordingFile{Body: resp.Body, Status: resp.StatusCode, Header: h}, nil
}

// isControl: a header's value holds no control character (no line break).
func isControl(r rune) bool { return r < 0x20 || r == 0x7f }
