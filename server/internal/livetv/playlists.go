package livetv

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// PlaylistView is an IPTV playlist as the admin sees it.
type PlaylistView struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	URL        string     `json:"url"`
	Enabled    bool       `json:"enabled"`
	AllowLocal bool       `json:"allow_local"`
	XMLTVURL   string     `json:"xmltv_url"`
	MaxStreams int        `json:"max_streams"` // 0: no limit
	Channels   int        `json:"channels"`
	LastSyncAt *time.Time `json:"last_sync_at,omitempty"`
	LastError  string     `json:"last_error,omitempty"`
}

// PlaylistInput creates or changes a playlist; nil fields stay.
type PlaylistInput struct {
	Name       *string `json:"name,omitempty"`
	URL        *string `json:"url,omitempty"`
	Enabled    *bool   `json:"enabled,omitempty"`
	AllowLocal *bool   `json:"allow_local,omitempty"`
	XMLTVURL   *string `json:"xmltv_url,omitempty"`
	MaxStreams *int    `json:"max_streams,omitempty"`
}

const (
	maxPlaylists      = 20
	maxPlaylistBytes  = 32 << 20
	maxLogoBytes      = 512 << 10
	defaultListStream = 0 // IPTV streams: no limit by default (the provider's)
)

// ErrPlaylistFetch: the playlist could not be read.
var ErrPlaylistFetch = &Error{Code: "tv_playlist_unavailable", Status: statusBadGateway, Message: "la liste M3U n'a pas pu être lue"}

func (s *Service) playlistView(ctx context.Context, src Source) (PlaylistView, error) {
	chs, err := s.cfg.Store.Channels(ctx)
	if err != nil {
		return PlaylistView{}, err
	}
	v := PlaylistView{
		ID: id.Encode(id.TVSource, src.ID), Name: src.Name, URL: src.URL, Enabled: src.State == StateActive,
		AllowLocal: src.AllowLocal, XMLTVURL: src.XMLTVURL, MaxStreams: src.MaxStreams, LastError: src.LastError,
	}
	for _, c := range chs {
		if c.SourceID == src.ID {
			v.Channels++
		}
	}
	if !src.LastSyncAt.IsZero() {
		t := src.LastSyncAt
		v.LastSyncAt = &t
	}
	return v, nil
}

// Playlists lists the IPTV playlists (admin).
func (s *Service) Playlists(ctx context.Context, p identity.Principal) ([]PlaylistView, error) {
	if err := s.adminIPTV(p); err != nil {
		return nil, err
	}
	all, err := s.cfg.Store.Sources(ctx)
	if err != nil {
		return nil, err
	}
	out := []PlaylistView{}
	for _, src := range all {
		if src.Kind != KindM3U || moduleOf(src) != "" {
			continue
		}
		v, err := s.playlistView(ctx, src)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Service) playlist(ctx context.Context, playlistID string) (Source, error) {
	sid, err := id.Decode(id.TVSource, playlistID)
	if err != nil {
		return Source{}, ErrNotFound
	}
	src, ok, err := s.cfg.Store.Source(ctx, sid)
	if err != nil {
		return Source{}, err
	}
	// A module's source is its module's: not a playlist the administrator edits.
	if !ok || src.Kind != KindM3U || moduleOf(src) != "" {
		return Source{}, ErrNotFound
	}
	return src, nil
}

func applyPlaylist(src *Source, in PlaylistInput) error {
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 80 {
			return invalid("name", "un nom de 1 à 80 caractères")
		}
		src.Name = n
	}
	if in.URL != nil {
		u := strings.TrimSpace(*in.URL)
		if !httpURL(u) || len(u) > 2000 {
			return invalid("url", "l'adresse http(s) d'une liste M3U")
		}
		src.URL = u
	}
	if in.XMLTVURL != nil {
		u := strings.TrimSpace(*in.XMLTVURL)
		if err := validGuideURL(u); err != nil {
			return err
		}
		src.XMLTVURL = u
	}
	if in.Enabled != nil {
		src.State = StateDisabled
		if *in.Enabled {
			src.State = StateActive
		}
	}
	if in.AllowLocal != nil {
		src.AllowLocal = *in.AllowLocal
	}
	if in.MaxStreams != nil {
		if *in.MaxStreams < 0 || *in.MaxStreams > 16 {
			return invalid("max_streams", "entre 0 (sans limite) et 16")
		}
		src.MaxStreams = *in.MaxStreams
	}
	return nil
}

// AddPlaylist adds an IPTV playlist and imports it right away. A list that
// cannot be read is refused, with the reason.
func (s *Service) AddPlaylist(ctx context.Context, p identity.Principal, in PlaylistInput) (PlaylistView, error) {
	if err := s.adminIPTV(p); err != nil {
		return PlaylistView{}, err
	}
	if in.Name == nil || in.URL == nil {
		return PlaylistView{}, invalid("url", "un nom et l'adresse de la liste sont requis")
	}
	all, err := s.cfg.Store.Sources(ctx)
	if err != nil {
		return PlaylistView{}, err
	}
	n := 0
	for _, src := range all {
		if src.Kind == KindM3U {
			n++
		}
	}
	if n >= maxPlaylists {
		return PlaylistView{}, invalid("url", fmt.Sprintf("%d listes au plus", maxPlaylists))
	}
	now := s.now()
	src := Source{ID: id.New(), Kind: KindM3U, State: StateActive, Scope: ScopeAll, EPG: true, MaxStreams: defaultListStream, CreatedAt: now, UpdatedAt: now}
	if err := applyPlaylist(&src, in); err != nil {
		return PlaylistView{}, err
	}
	// Read it before saving: a wrong address is answered at once.
	pl, err := s.fetchPlaylist(ctx, src)
	if err != nil {
		return PlaylistView{}, err
	}
	if len(pl.Entries) == 0 {
		return PlaylistView{}, invalid("url", "la liste ne contient aucune chaîne lisible (flux http ou https)")
	}
	if src.XMLTVURL == "" && validGuideURL(pl.GuideURL) == nil {
		src.XMLTVURL = pl.GuideURL
	}
	if err := s.cfg.Store.SaveSource(ctx, src); err != nil {
		return PlaylistView{}, err
	}
	if err := s.storePlaylist(ctx, src, pl); err != nil {
		return PlaylistView{}, err
	}
	s.guideSoon(src)
	s.notifySources(ctx)
	return s.reloadPlaylist(ctx, src.ID)
}

// UpdatePlaylist changes a playlist; a new address is re-imported.
func (s *Service) UpdatePlaylist(ctx context.Context, p identity.Principal, playlistID string, in PlaylistInput) (PlaylistView, error) {
	if err := s.adminIPTV(p); err != nil {
		return PlaylistView{}, err
	}
	src, err := s.playlist(ctx, playlistID)
	if err != nil {
		return PlaylistView{}, err
	}
	oldURL, oldGuide, oldLocal := src.URL, src.XMLTVURL, src.AllowLocal
	if err := applyPlaylist(&src, in); err != nil {
		return PlaylistView{}, err
	}
	src.UpdatedAt = s.now()
	if err := s.cfg.Store.SaveSource(ctx, src); err != nil {
		return PlaylistView{}, err
	}
	if src.URL != oldURL || src.AllowLocal != oldLocal || src.State == StateDisabled {
		// What its streams were allowed to read may no longer be: they end, and open again by the new
		// rules if watched (audit V1, 4.3).
		s.stopPlaylistStreams(src.ID)
	}
	if src.URL != oldURL || src.AllowLocal != oldLocal {
		if err := s.importPlaylist(ctx, src.ID); err != nil {
			return PlaylistView{}, err
		}
	}
	if src.XMLTVURL != oldGuide {
		s.guideSoon(src)
	}
	return s.reloadPlaylist(ctx, src.ID)
}

// DeletePlaylist removes a playlist with its channels and guide.
func (s *Service) DeletePlaylist(ctx context.Context, p identity.Principal, playlistID string) error {
	if err := s.adminIPTV(p); err != nil {
		return err
	}
	src, err := s.playlist(ctx, playlistID)
	if err != nil {
		return err
	}
	if err := s.cfg.Store.DeleteSource(ctx, src.ID); err != nil {
		return err
	}
	s.stopPlaylistStreams(src.ID)
	s.notifySources(ctx)
	return nil
}

// stopPlaylistStreams ends the streams a playlist opened.
func (s *Service) stopPlaylistStreams(sourceID id.ID) {
	if s.cfg.Hub == nil {
		return
	}
	group := hubGroupPlaylist + sourceID.String()
	s.cfg.Hub.StopWhere(func(g string) bool { return g == group })
}

// RefreshPlaylist re-imports a playlist and its guide now.
func (s *Service) RefreshPlaylist(ctx context.Context, p identity.Principal, playlistID string) (PlaylistView, error) {
	if err := s.adminIPTV(p); err != nil {
		return PlaylistView{}, err
	}
	src, err := s.playlist(ctx, playlistID)
	if err != nil {
		return PlaylistView{}, err
	}
	if err := s.importPlaylist(ctx, src.ID); err != nil {
		return PlaylistView{}, err
	}
	if src, ok, _ := s.cfg.Store.Source(ctx, src.ID); ok && src.EPG && src.XMLTVURL != "" {
		if err := s.refreshGuideFor(ctx, src); err != nil {
			s.recordSourceError(ctx, src.ID, err)
		}
	}
	return s.reloadPlaylist(ctx, src.ID)
}

func (s *Service) reloadPlaylist(ctx context.Context, sid id.ID) (PlaylistView, error) {
	src, ok, err := s.cfg.Store.Source(ctx, sid)
	if err != nil {
		return PlaylistView{}, err
	}
	if !ok {
		return PlaylistView{}, ErrNotFound
	}
	return s.playlistView(ctx, src)
}

// guideSoon imports a playlist's guide in the background (tens of MB).
func (s *Service) guideSoon(src Source) {
	if !src.EPG || src.XMLTVURL == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if err := s.refreshGuideFor(ctx, src); err != nil {
			s.recordSourceError(ctx, src.ID, err)
		}
	}()
}

func (s *Service) recordSourceError(ctx context.Context, sid id.ID, err error) {
	s.log.WarnContext(ctx, "tv source refresh failed", slog.Any("error", err))
	src, ok, lerr := s.cfg.Store.Source(ctx, sid)
	if lerr != nil || !ok {
		return
	}
	var de *Error
	msg := "échec de la mise à jour"
	if errors.As(err, &de) {
		msg = de.Message
	}
	src.LastError, src.UpdatedAt = msg, s.now()
	_ = s.cfg.Store.SaveSource(ctx, src)
}

// importPlaylist reads a saved playlist again and replaces its channels.
func (s *Service) importPlaylist(ctx context.Context, sid id.ID) error {
	src, ok, err := s.cfg.Store.Source(ctx, sid)
	if err != nil || !ok {
		return err
	}
	pl, err := s.fetchPlaylist(ctx, src)
	if err != nil {
		s.recordSourceError(ctx, sid, err)
		return err
	}
	return s.storePlaylist(ctx, src, pl)
}

// fetchPlaylist downloads and parses an M3U (gzip accepted). Network only:
// never inside a transaction.
func (s *Service) fetchPlaylist(ctx context.Context, src Source) (Playlist, error) {
	if moduleOf(src) != "" {
		return s.fetchModule(ctx, src)
	}
	if s.publicFetch(src.AllowLocal) == nil {
		return Playlist{}, ErrPlaylistFetch
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return Playlist{}, ErrPlaylistFetch
	}
	req.Header.Set("User-Agent", "ProtoFlix/"+s.cfg.AppVersion)
	resp, err := s.publicFetch(src.AllowLocal).Do(req)
	if err != nil {
		if errors.Is(err, errPrivateAddress) {
			return Playlist{}, ErrPlaylistFetch.with("la liste est sur le réseau local : autorisez le réseau local pour cette liste si c'est voulu")
		}
		return Playlist{}, ErrPlaylistFetch.with("la liste M3U ne répond pas")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Playlist{}, ErrPlaylistFetch.with(fmt.Sprintf("la liste M3U répond HTTP %d", resp.StatusCode))
	}
	body := bufio.NewReader(io.LimitReader(resp.Body, maxPlaylistBytes))
	var r io.Reader = body
	if magic, _ := body.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(body)
		if err != nil {
			return Playlist{}, ErrPlaylistFetch.with("la liste compressée est illisible")
		}
		defer gz.Close()
		r = io.LimitReader(gz, maxPlaylistBytes)
	}
	pl, err := ParseM3U(r)
	if err != nil {
		return Playlist{}, ErrPlaylistFetch.with("la liste M3U est trop grande ou mal formée")
	}
	return pl, nil
}

// storePlaylist replaces a playlist's channels, keeping IDs stable (matched
// on the stream address, then the guide id).
func (s *Service) storePlaylist(ctx context.Context, src Source, pl Playlist) error {
	existing, err := s.cfg.Store.Channels(ctx)
	if err != nil {
		return err
	}
	byURL := map[string]id.ID{}
	byGuide := map[string]id.ID{}
	for _, c := range existing {
		if c.SourceID != src.ID {
			continue
		}
		if len(c.Variants) > 0 {
			byURL[c.Variants[0].URL] = c.ID
		}
		if c.GuideID != "" {
			byGuide[c.GuideID] = c.ID
		}
	}
	now := s.now()
	used := map[id.ID]bool{}
	chs := make([]Channel, 0, len(pl.Entries))
	for i, e := range pl.Entries {
		cid, ok := byURL[e.URL]
		if !ok && e.GuideID != "" {
			cid, ok = byGuide[e.GuideID]
		}
		if !ok || used[cid] {
			cid = id.New()
		}
		used[cid] = true
		n := e.Number
		if n <= 0 {
			n = i + 1 // the playlist's order
		}
		chs = append(chs, Channel{
			ID: cid, SourceID: src.ID, Number: n, Name: e.Name, Logo: e.Logo, Group: e.Group, GuideID: e.GuideID,
			Variants: []Variant{{Quality: "auto", URL: e.URL}}, UpdatedAt: now,
		})
		if len(e.Variants) > 0 {
			vs := make([]Variant, len(e.Variants))
			for i, v := range e.Variants {
				vs[i] = Variant{Quality: v.Quality, URL: v.URL}
			}
			chs[len(chs)-1].Variants = vs
		}
	}
	sort.SliceStable(chs, func(i, j int) bool { return chs[i].Number < chs[j].Number })
	if err := s.cfg.Store.ReplaceChannels(ctx, src.ID, chs); err != nil {
		return err
	}
	cur, ok, err := s.cfg.Store.Source(ctx, src.ID)
	if err != nil || !ok {
		return err
	}
	cur.LastSyncAt, cur.LastError, cur.UpdatedAt = now, "", now
	if moduleOf(cur) != "" {
		// A module names its guide each time: it may change it.
		cur.XMLTVURL = pl.GuideURL
	}
	s.log.InfoContext(ctx, "tv playlist imported", slog.String("name", cur.Name), slog.Int("channels", len(chs)), slog.Int("skipped", pl.Skipped))
	return s.cfg.Store.SaveSource(ctx, cur)
}

// publicFetch returns the HTTP client for playlist content.
func (s *Service) publicFetch(allowLocal bool) *http.Client {
	if allowLocal {
		return s.localClient
	}
	return s.publicClient
}

// refreshPlaylists re-imports every active playlist and its guide (jobs).
func (s *Service) refreshPlaylists(ctx context.Context, guides bool) error {
	if !s.kindOn(KindM3U) && !s.anyModule() {
		return nil
	}
	all, err := s.cfg.Store.Sources(ctx)
	if err != nil {
		return err
	}
	var first error
	for _, src := range all {
		if src.Kind != KindM3U || src.State != StateActive || !s.sourceOn(src) {
			continue
		}
		if guides {
			if src.EPG && src.XMLTVURL != "" {
				if err := s.refreshGuideFor(ctx, src); err != nil {
					s.recordSourceError(ctx, src.ID, err)
					first = errors.Join(first, err)
				}
			}
			continue
		}
		if err := s.importPlaylist(ctx, src.ID); err != nil {
			first = errors.Join(first, err)
		}
	}
	return first
}

// playlistLogo fetches a playlist channel's logo (public addresses only,
// images only, bounded size), cached in memory.
func (s *Service) playlistLogo(ctx context.Context, src Source, logoURL string) ([]byte, string, error) {
	s.mu.Lock()
	cached, ok := s.remoteLogos[logoURL]
	s.mu.Unlock()
	if ok {
		if cached.body == nil {
			return nil, "", ErrNotFound
		}
		return cached.body, cached.ctype, nil
	}
	remember := func(b []byte, ct string) {
		s.mu.Lock()
		if s.remoteLogos == nil {
			s.remoteLogos = map[string]logoEntry{}
		}
		if len(s.remoteLogos) > 4000 || s.logoBytes+len(b) > maxLogoCacheBytes {
			// Crude bound, by count and size; logos are small and re-fetched.
			s.remoteLogos, s.logoBytes = map[string]logoEntry{}, 0
		}
		s.remoteLogos[logoURL] = logoEntry{body: b, ctype: ct}
		s.logoBytes += len(b)
		s.mu.Unlock()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, logoURL, nil)
	if err != nil {
		return nil, "", ErrNotFound
	}
	req.Header.Set("User-Agent", "ProtoFlix/"+s.cfg.AppVersion)
	resp, err := s.publicFetch(src.AllowLocal).Do(req)
	if err != nil {
		return nil, "", ErrNotFound // not cached: the host may come back
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		remember(nil, "")
		return nil, "", ErrNotFound
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxLogoBytes+1))
	if err != nil || len(b) > maxLogoBytes {
		remember(nil, "")
		return nil, "", ErrNotFound
	}
	// The type comes from the bytes: what the remote host announces could make
	// a browser run a document from the server's own address.
	ct := http.DetectContentType(b)
	if _, ok := programmeImageExt[ct]; !ok {
		remember(nil, "")
		return nil, "", ErrNotFound
	}
	remember(b, ct)
	return b, ct, nil
}

// maxLogoCacheBytes bounds the logos kept in memory.
const maxLogoCacheBytes = 64 << 20

type logoEntry struct {
	body  []byte
	ctype string
}
