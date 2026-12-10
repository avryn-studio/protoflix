package catalog

import (
	"context"
	"hash/crc32"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// Kinds of music (ADR 0025). They stay out of /items and its views.
const (
	Album Kind = "album"
	Track Kind = "track"
)

// SourceTags: metadata the audio file carries. The name fits the CHECK on
// metadata_values, which knows no other prefix; priority() ranks it apart.
const SourceTags = "provider:tags"

// VariousArtists is the artist of an album with several.
const VariousArtists = "Artistes variés"

const (
	unknownAlbum  = "Sans album"
	unknownArtist = "Artiste inconnu"
)

// audioExt are the files of a music library; anything else is left aside.
var audioExt = map[string]bool{
	".mp3": true, ".flac": true, ".m4a": true, ".m4b": true, ".aac": true, ".ogg": true, ".oga": true, ".opus": true,
	".wav": true, ".wma": true, ".alac": true, ".aiff": true, ".aif": true, ".ape": true, ".wv": true, ".mka": true,
	".dsf": true, ".dff": true, ".mpc": true, ".tta": true,
	// Read by our FFmpeg since 2026-11-30 (scanner.mediaExt says the same).
	".tak": true, ".shn": true, ".oma": true, ".aea": true, ".wsd": true, ".vqf": true, ".spx": true,
	".mp2": true, ".ac3": true, ".eac3": true, ".dts": true, ".thd": true, ".amr": true, ".au": true,
	".caf": true, ".w64": true,
}

// IsAudio reports whether a file name is one of the audio files a music library keeps.
func IsAudio(name string) bool { return audioExt[strings.ToLower(path.Ext(name))] }

// MusicLink is what a track adds to the catalogue link.
type MusicLink struct {
	Artist       string // of the track
	AlbumArtist  string
	ArtistTagged bool // the files name the artist of the album
	Compilation  bool
	Disc, Number int
	MBAlbum      string
	MBArtist     string
	MBTrack      string
}

var (
	firstNumber = regexp.MustCompile(`\d+`)
	aYear       = regexp.MustCompile(`\b(1[89]\d{2}|2[01]\d{2})\b`)
)

// planMusic reads a track from its tags, else from its path.
func planMusic(req LinkRequest, f FileRef) (LinkRequest, IdentifyState) {
	rel := f.RelPath
	if !audioExt[strings.ToLower(path.Ext(rel))] {
		return req, StateExtra
	}
	t, p := f.Tags, naming.ParseTrack(rel)
	source := SourceFilename
	if t["title"] != "" || t["album"] != "" {
		source = SourceTags
	}
	first := func(vals ...string) string {
		for _, v := range vals {
			if v = strings.TrimSpace(v); v != "" {
				return clipTitle(v)
			}
		}
		return ""
	}
	title := first(t["title"], p.Title, "?")
	album := first(t["album"], p.Album, unknownAlbum)
	trackArtist := first(t["artist"], t["album_artist"], p.Artist, unknownArtist)
	albumArtist := first(t["album_artist"])
	compilation := t["compilation"] == "1"
	tagged := albumArtist != ""
	if !tagged && compilation {
		albumArtist, tagged = VariousArtists, true
	}
	dir, _ := path.Split(rel)
	var key string
	switch {
	case tagged:
		key = "a:" + artistKey(albumArtist) + "|" + naming.Key(album)
	case album == unknownAlbum:
		// Loose files: their artist's, wherever they lie.
		albumArtist, tagged = trackArtist, true
		key = "a:" + artistKey(trackArtist) + "|" + naming.Key(album)
	default:
		// No artist for the album: its folder keeps a compilation together.
		albumArtist = trackArtist
		key = "d:" + strings.ToLower(strings.TrimSuffix(dir, "/")) + "|" + naming.Key(album)
	}
	disc := firstInt(t["disc"])
	if disc == 0 {
		disc = p.Disc
	}
	if disc == 0 {
		disc = 1
	}
	number := firstInt(t["track"])
	if number == 0 {
		number = p.Number
	}
	year := p.Year
	if m := aYear.FindString(t["date"]); m != "" {
		year, _ = strconv.Atoi(m)
	}
	albumValues := values(source, album, year)
	if g := splitGenres(t["genre"]); len(g) > 0 {
		if v := V(FieldGenres, SourceTags, g); v != nil {
			albumValues = append(albumValues, *v)
		}
	}
	req.Chain = []Level{
		{Kind: Album, Key: key, Title: album, Values: albumValues},
		{Kind: Track, Index: trackIndex(disc, number, title), Title: title, Values: values(source, title, 0)},
	}
	req.Music = &MusicLink{Artist: trackArtist, AlbumArtist: albumArtist, ArtistTagged: tagged, Compilation: compilation,
		Disc: disc, Number: number, MBAlbum: t["musicbrainz_album"], MBArtist: t["musicbrainz_artist"], MBTrack: t["musicbrainz_track"]}
	return req, StateLinked
}

// trackIndex is the place of a track on its album and its title: wrong or
// repeated numbers in the tags do not make a song disappear into another.
func trackIndex(disc, number int, title string) int {
	sum := crc32.ChecksumIEEE([]byte(naming.Key(title))) & (1<<20 - 1)
	return (min(disc, 999)*10000+min(number, 9999))<<20 | int(sum)
}

func clipTitle(s string) string {
	r := []rune(s)
	if len(r) > 300 {
		return string(r[:300])
	}
	return s
}

func firstInt(s string) int {
	n, _ := strconv.Atoi(firstNumber.FindString(s)) // "3/12" is track 3
	if n > 1_000_000 {
		return 0
	}
	return n
}

func splitGenres(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, g := range strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == '/' || r == ',' || r == '\x00' }) {
		g = strings.TrimSpace(g)
		if k := strings.ToLower(g); g != "" && !seen[k] && len(out) < 8 {
			seen[k] = true
			out = append(out, g)
		}
	}
	return out
}

var variousKeys = map[string]bool{"various artists": true, "various": true, "va": true, "v a": true, "artistes varies": true, "divers": true, "compilation": true}

// ArtistKey groups the spellings of an artist's name.
func ArtistKey(name string) string { return artistKey(name) }

func artistKey(name string) string {
	k := naming.Key(name)
	if k == "" {
		k = strings.ToLower(strings.TrimSpace(name))
	}
	if variousKeys[k] {
		return "various artists"
	}
	return k
}

// ---------- reading ----------

// MusicStore reads the music of the catalogue (sqlstore).
type MusicStore interface {
	PlaylistStore
	EnrichStore
	MusicAlbums(ctx context.Context, q MusicQuery) ([]AlbumRow, int, error)
	MusicAlbum(ctx context.Context, albumID id.ID) (AlbumRow, error)
	MusicTracks(ctx context.Context, albumIDs []id.ID) (map[id.ID][]TrackRow, error)
	MusicArtists(ctx context.Context, q MusicQuery) ([]ArtistRow, int, error)
	MusicArtistVisible(ctx context.Context, q MusicQuery, artistID id.ID) (ArtistRow, error)
	RecentAlbums(ctx context.Context, account id.ID, q MusicQuery) ([]AlbumRow, error)
	SearchTracks(ctx context.Context, q MusicQuery) ([]TrackHit, error)
	AlbumCoverSource(ctx context.Context, albumID id.ID) (CoverSource, error)
	TrackFile(ctx context.Context, trackID id.ID) (TrackFile, error)
}

// MusicOptions switch music on.
type MusicOptions struct {
	Store    MusicStore
	CoverDir string
	// ExtractCover reads the picture inside an audio file (stream index).
	ExtractCover func(ctx context.Context, root, rel string, stream int) ([]byte, error)
}

// EnableMusic switches music on.
func (s *Service) EnableMusic(o MusicOptions) { s.music = &o }

// MusicEnabled reports whether the music routes exist.
func (s *Service) MusicEnabled() bool { return s.music != nil }

// MusicQuery filters and pages music. Libs and AgeLimit are set by the service.
type MusicQuery struct {
	Libs     []id.ID
	AgeLimit int
	Sort     string // recent, title, artist, year
	Library  *id.ID // one library; its owner's own only when asked for
	Artist   *id.ID
	Genre    string
	Text     string
	Offset   int
	Limit    int
	// NoTotal: the caller has the total, or does not need it; the store does not count
	// (audit V1 13.1: a count went with every page and every search).
	NoTotal bool
}

// AlbumRow, TrackRow and ArtistRow are the store's rows.
type AlbumRow struct {
	ID, ArtistID id.ID
	LibraryID    id.ID
	Title        string
	ArtistName   string
	Year         *int
	Genres       []string
	Compilation  bool
	AddedAt      time.Time
}

// TrackRow is a track and its best file.
type TrackRow struct {
	ID, AlbumID, VersionID id.ID
	Title, Artist          string
	Disc, Number           int
	Duration               time.Duration
	Codec                  string
	BitDepth, SampleRate   int
	Channels               int
	BitRate                int64
	Available              bool
	Gain                   *ReplayGain
}

// ArtistRow is an artist with what is visible of it.
type ArtistRow struct {
	ID     id.ID
	Name   string
	Albums int
	Cover  *id.ID // an album of theirs
}

// TrackHit is a track found by a search.
type TrackHit struct {
	Track      TrackRow
	AlbumTitle string
}

// CoverSource is where the picture of an album may be.
type CoverSource struct {
	Root, RelPath string
	Size, MTime   int64
	Stream        *int // attached picture
}

// AudioFormat says what a track really is, as analysed.
type AudioFormat struct {
	Codec      string `json:"codec"`
	BitDepth   int    `json:"bit_depth,omitempty"`
	SampleRate int    `json:"sample_rate,omitempty"`
	Channels   int    `json:"channels,omitempty"`
	BitRate    int64  `json:"bit_rate,omitempty"`
	Lossless   bool   `json:"lossless"`
	HiRes      bool   `json:"hi_res"`
}

// ReplayGain is the gain the file's tags give, in dB (lot 4 of the player,
// ADR 0057): what brings the track, or its whole album, to the same loudness.
// Absent when the tags say nothing; the player then plays it as it is.
type ReplayGain struct {
	TrackDB *float64 `json:"track_db,omitempty"`
	AlbumDB *float64 `json:"album_db,omitempty"`
}

// ParseReplayGain reads "-6.54 dB" tags; nil when neither is usable.
func ParseReplayGain(track, album string) *ReplayGain {
	g := ReplayGain{TrackDB: parseGain(track), AlbumDB: parseGain(album)}
	if g.TrackDB == nil && g.AlbumDB == nil {
		return nil
	}
	return &g
}

func parseGain(v string) *float64 {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && strings.EqualFold(v[len(v)-2:], "db") {
		v = strings.TrimSpace(v[:len(v)-2])
	}
	f, err := strconv.ParseFloat(v, 64)
	// Beyond ±40 dB is a broken tag, not a gain.
	if err != nil || f != f || f < -40 || f > 40 {
		return nil
	}
	f = math.Round(f*100) / 100
	return &f
}

// ArtistRef names an artist.
type ArtistRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Various: the artist of compilations, Name VariousArtists; clients
	// say it in their language.
	Various bool `json:"various,omitempty"`
}

// AlbumSummary is an album in a list.
type AlbumSummary struct {
	ID          string       `json:"id"`
	Title       string       `json:"title"`
	Artist      ArtistRef    `json:"artist"`
	Year        *int         `json:"year,omitempty"`
	Genres      []string     `json:"genres"`
	Compilation bool         `json:"compilation"`
	TrackCount  int          `json:"track_count"`
	DurationMs  int64        `json:"duration_ms"`
	Format      *AudioFormat `json:"format,omitempty"`
	CoverURL    string       `json:"cover_url"`
	AddedAt     time.Time    `json:"added_at"`
}

// TrackView is a track of an album. id starts a playback session.
type TrackView struct {
	ID         string       `json:"id"`
	AlbumID    string       `json:"album_id"`
	Title      string       `json:"title"`
	Artist     string       `json:"artist"`
	Disc       int          `json:"disc"`
	Number     int          `json:"number"`
	DurationMs int64        `json:"duration_ms"`
	Format     *AudioFormat `json:"format,omitempty"`
	Gain       *ReplayGain  `json:"replaygain,omitempty"`
	Available  bool         `json:"available"`
}

// AlbumDetail is an album and its tracks.
type AlbumDetail struct {
	AlbumSummary
	Tracks []TrackView `json:"tracks"`
}

// ArtistView is an artist in a list.
type ArtistView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Various: the artist of compilations (see ArtistRef).
	Various    bool   `json:"various,omitempty"`
	AlbumCount int    `json:"album_count"`
	CoverURL   string `json:"cover_url,omitempty"`
}

// ArtistDetail is an artist and its albums.
type ArtistDetail struct {
	ArtistView
	Albums []AlbumSummary `json:"albums"`
}

// AlbumPage, ArtistPage are pages of a list.
type AlbumPage struct {
	Items      []AlbumSummary `json:"items"`
	NextCursor string         `json:"next_cursor,omitempty"`
	Total      int            `json:"total"`
}

// ArtistPage is a page of artists.
type ArtistPage struct {
	Items      []ArtistView `json:"items"`
	NextCursor string       `json:"next_cursor,omitempty"`
	Total      int          `json:"total"`
}

// TrackResult is a track found by a search.
type TrackResult struct {
	TrackView
	AlbumTitle string `json:"album_title"`
	CoverURL   string `json:"cover_url"`
}

// MusicSearch is the answer of a search.
type MusicSearch struct {
	Artists []ArtistView   `json:"artists"`
	Albums  []AlbumSummary `json:"albums"`
	Tracks  []TrackResult  `json:"tracks"`
}

func clampLimit(n, def int) int {
	if n <= 0 {
		return def
	}
	return min(n, 200)
}

func (s *Service) musicQuery(ctx context.Context, p identity.Principal, q MusicQuery) (MusicQuery, error) {
	if s.music == nil {
		return q, ErrNotFound
	}
	libs, err := s.visible(ctx, p)
	if err != nil {
		return q, err
	}
	if q.Library != nil { // narrows, never widens
		if !slices.Contains(libs, *q.Library) {
			libs = []id.ID{}
		} else {
			libs = []id.ID{*q.Library}
		}
	} else {
		libs = s.withoutOwn(ctx, p, libs)
	}
	q.Libs, q.AgeLimit = libs, int(AgeLimitValue(string(p.Policy.AgeLimit)))
	return q, nil
}

func parseOffset(cursor string) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(cursor)
	if err != nil || n < 0 {
		return 0, ErrBadQuery
	}
	return n, nil
}

func nextCursor(offset, got, total int) string {
	if offset+got >= total {
		return ""
	}
	return strconv.Itoa(offset + got)
}

// Albums lists the albums the account may see.
func (s *Service) Albums(ctx context.Context, p identity.Principal, q MusicQuery, cursor string) (AlbumPage, error) {
	q, err := s.musicQuery(ctx, p, q)
	if err != nil {
		return AlbumPage{}, err
	}
	switch q.Sort {
	case "", "recent", "title", "artist", "year":
	default:
		return AlbumPage{}, ErrBadQuery
	}
	if q.Offset, err = parseOffset(cursor); err != nil {
		return AlbumPage{}, err
	}
	q.Limit = clampLimit(q.Limit, 60)
	key := musicTotalKey("albums", q)
	kept, gen, ok := s.totals.get(key)
	q.NoTotal = ok
	rows, total, err := s.music.Store.MusicAlbums(ctx, q)
	if err != nil {
		return AlbumPage{}, err
	}
	if ok {
		total = kept
	} else if key != "" {
		s.totals.put(key, total, gen)
	}
	items, err := s.albumSummaries(ctx, rows)
	if err != nil {
		return AlbumPage{}, err
	}
	return AlbumPage{Items: items, Total: total, NextCursor: nextCursor(q.Offset, len(rows), total)}, nil
}

// RecentlyPlayed lists the albums this account listened to last.
func (s *Service) RecentlyPlayed(ctx context.Context, p identity.Principal, limit int) ([]AlbumSummary, error) {
	q, err := s.musicQuery(ctx, p, MusicQuery{Limit: clampLimit(limit, 20)})
	if err != nil {
		return nil, err
	}
	rows, err := s.music.Store.RecentAlbums(ctx, p.AccountID, q)
	if err != nil {
		return nil, err
	}
	return s.albumSummaries(ctx, rows)
}

func (s *Service) albumSummaries(ctx context.Context, rows []AlbumRow) ([]AlbumSummary, error) {
	out := make([]AlbumSummary, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]id.ID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	tracks, err := s.music.Store.MusicTracks(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i, r := range rows {
		out[i] = albumSummary(r, tracks[r.ID])
	}
	return out, nil
}

func albumSummary(r AlbumRow, tracks []TrackRow) AlbumSummary {
	enc := id.Encode(id.Item, r.ID)
	a := AlbumSummary{ID: enc, Title: r.Title, Artist: ArtistRef{ID: id.Encode(id.Artist, r.ArtistID), Name: r.ArtistName, Various: r.ArtistName == VariousArtists},
		Year: r.Year, Genres: r.Genres, Compilation: r.Compilation, TrackCount: len(tracks),
		CoverURL: "/api/v1/music/albums/" + enc + "/cover", AddedAt: r.AddedAt}
	if a.Genres == nil {
		a.Genres = []string{}
	}
	for _, t := range tracks {
		a.DurationMs += t.Duration.Milliseconds()
		if a.Format == nil && t.Codec != "" {
			a.Format = audioFormat(t)
		}
	}
	return a
}

// losslessCodecs keep every bit of the source.
func lossless(codec string) bool {
	switch codec {
	case "flac", "alac", "ape", "wavpack", "tta", "mlp", "truehd":
		return true
	}
	return strings.HasPrefix(codec, "pcm_") || strings.HasPrefix(codec, "dsd_")
}

func audioFormat(t TrackRow) *AudioFormat {
	f := &AudioFormat{Codec: t.Codec, BitDepth: t.BitDepth, SampleRate: t.SampleRate, Channels: t.Channels, BitRate: t.BitRate, Lossless: lossless(t.Codec)}
	f.HiRes = f.Lossless && (t.BitDepth > 16 || t.SampleRate > 48000)
	return f
}

func trackView(t TrackRow) TrackView {
	v := TrackView{ID: id.Encode(id.Item, t.ID), AlbumID: id.Encode(id.Item, t.AlbumID), Title: t.Title, Artist: t.Artist, Disc: t.Disc,
		Number: t.Number, DurationMs: t.Duration.Milliseconds(), Gain: t.Gain, Available: t.Available}
	if t.Codec != "" {
		v.Format = audioFormat(t)
	}
	return v
}

// visibleAlbum checks the rights on an album.
func (s *Service) visibleAlbum(ctx context.Context, p identity.Principal, albumID id.ID) error {
	if s.music == nil {
		return ErrNotFound
	}
	it, _, err := s.visibleRoot(ctx, p, albumID)
	if err != nil {
		return err
	}
	if it.Kind != Album {
		return ErrNotFound
	}
	return nil
}

// AlbumOf returns an album with its tracks.
func (s *Service) AlbumOf(ctx context.Context, p identity.Principal, albumID id.ID) (AlbumDetail, error) {
	if err := s.visibleAlbum(ctx, p, albumID); err != nil {
		return AlbumDetail{}, err
	}
	r, err := s.music.Store.MusicAlbum(ctx, albumID)
	if err != nil {
		return AlbumDetail{}, err
	}
	tracks, err := s.music.Store.MusicTracks(ctx, []id.ID{albumID})
	if err != nil {
		return AlbumDetail{}, err
	}
	rows := tracks[albumID]
	if len(rows) == 0 {
		return AlbumDetail{}, ErrNotFound // nothing left on disk
	}
	d := AlbumDetail{AlbumSummary: albumSummary(r, rows), Tracks: make([]TrackView, len(rows))}
	for i, t := range rows {
		d.Tracks[i] = trackView(t)
	}
	return d, nil
}

func artistView(a ArtistRow) ArtistView {
	v := ArtistView{ID: id.Encode(id.Artist, a.ID), Name: a.Name, Various: a.Name == VariousArtists, AlbumCount: a.Albums}
	if a.Cover != nil {
		v.CoverURL = "/api/v1/music/albums/" + id.Encode(id.Item, *a.Cover) + "/cover"
	}
	return v
}

// Artists lists the artists with an album the account may see.
func (s *Service) Artists(ctx context.Context, p identity.Principal, q MusicQuery, cursor string) (ArtistPage, error) {
	q, err := s.musicQuery(ctx, p, q)
	if err != nil {
		return ArtistPage{}, err
	}
	if q.Offset, err = parseOffset(cursor); err != nil {
		return ArtistPage{}, err
	}
	q.Limit = clampLimit(q.Limit, 60)
	key := musicTotalKey("artists", q)
	kept, gen, ok := s.totals.get(key)
	q.NoTotal = ok
	rows, total, err := s.music.Store.MusicArtists(ctx, q)
	if err != nil {
		return ArtistPage{}, err
	}
	if ok {
		total = kept
	} else if key != "" {
		s.totals.put(key, total, gen)
	}
	items := make([]ArtistView, len(rows))
	for i, a := range rows {
		items[i] = artistView(a)
	}
	return ArtistPage{Items: items, Total: total, NextCursor: nextCursor(q.Offset, len(rows), total)}, nil
}

// ArtistOf returns an artist and its albums, the latest first. An artist
// without any visible album does not exist for this account.
func (s *Service) ArtistOf(ctx context.Context, p identity.Principal, artistID id.ID) (ArtistDetail, error) {
	q, err := s.musicQuery(ctx, p, MusicQuery{})
	if err != nil {
		return ArtistDetail{}, err
	}
	a, err := s.music.Store.MusicArtistVisible(ctx, q, artistID)
	if err != nil {
		return ArtistDetail{}, err
	}
	q.Artist, q.Sort, q.Limit, q.NoTotal = &artistID, "year", 200, true
	rows, _, err := s.music.Store.MusicAlbums(ctx, q)
	if err != nil {
		return ArtistDetail{}, err
	}
	albums, err := s.albumSummaries(ctx, rows)
	if err != nil {
		return ArtistDetail{}, err
	}
	return ArtistDetail{ArtistView: artistView(a), Albums: albums}, nil
}

// SearchMusic finds artists, albums and tracks by name.
func (s *Service) SearchMusic(ctx context.Context, p identity.Principal, text string, limit int) (MusicSearch, error) {
	q, err := s.musicQuery(ctx, p, MusicQuery{Limit: clampLimit(limit, 20)})
	if err != nil {
		return MusicSearch{}, err
	}
	out := MusicSearch{Artists: []ArtistView{}, Albums: []AlbumSummary{}, Tracks: []TrackResult{}}
	q.Text, q.NoTotal = naming.Key(text), true
	if q.Text == "" {
		return out, nil
	}
	artists, _, err := s.music.Store.MusicArtists(ctx, q)
	if err != nil {
		return out, err
	}
	for _, a := range artists {
		out.Artists = append(out.Artists, artistView(a))
	}
	q.Sort = "title"
	rows, _, err := s.music.Store.MusicAlbums(ctx, q)
	if err != nil {
		return out, err
	}
	if out.Albums, err = s.albumSummaries(ctx, rows); err != nil {
		return out, err
	}
	hits, err := s.music.Store.SearchTracks(ctx, q)
	if err != nil {
		return out, err
	}
	for _, h := range hits {
		v := trackView(h.Track)
		out.Tracks = append(out.Tracks, TrackResult{TrackView: v, AlbumTitle: h.AlbumTitle, CoverURL: "/api/v1/music/albums/" + v.AlbumID + "/cover"})
	}
	return out, nil
}
