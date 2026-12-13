package federation

import (
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
)

// What servers say to each other (ADR 0050). Every field is named here, not
// borrowed from an internal type: two servers of different versions still
// understand each other, and an unknown field is ignored.

// Version of the protocol, sent at the handshake and in each catalogue.
// 2: links v2, a proof of the invitation instead of its secret (InviteProof),
// and tokens of the meeting point that change every hour.
const ProtocolVersion = 2

// Handshake is the other server accepting an invitation.
type Handshake struct {
	Version int    `json:"version"`
	Invite  string `json:"invite"`
	// Proof: InviteProof of the secret, for the key and link below. A server
	// of version 1 sent the secret itself ("secret"), refused now.
	Proof     []byte   `json:"proof"`
	Key       []byte   `json:"key"`
	Link      string   `json:"link"` // the link's id over there
	Name      string   `json:"name"`
	Account   string   `json:"account"`
	Addresses []string `json:"addresses"`
	// MeetKey: an X25519 key of this handshake only. With the other side's,
	// it makes the seed of the link's tokens (LinkSeed), which the code alone
	// does not give.
	MeetKey []byte `json:"meet_key"`
}

// HandshakeAnswer is this server's side of the new link, with its key: the
// other server checks it against the hash the code carries.
type HandshakeAnswer struct {
	Version int    `json:"version"`
	Key     []byte `json:"key"`
	Link    string `json:"link"`
	Name    string `json:"name"`
	Account string `json:"account"`
	MeetKey []byte `json:"meet_key"` // the inviter's X25519 key of this handshake
}

// Level of a share, each including the one before.
type Level string

// Levels.
const (
	LevelNone Level = "none"
	LevelView Level = "view"
	LevelPlay Level = "play"
	LevelCopy Level = "copy"
)

var levelRank = map[Level]int{LevelNone: 0, LevelView: 1, LevelPlay: 2, LevelCopy: 3}

// Valid reports a known level.
func (l Level) Valid() bool { _, ok := levelRank[l]; return ok }

// AtLeast compares levels.
func (l Level) AtLeast(o Level) bool { return levelRank[l] >= levelRank[o] }

// Catalog is what a server shares on a link.
type Catalog struct {
	Version   int              `json:"version"`
	Libraries []CatalogLibrary `json:"libraries"`
	Items     []CatalogItem    `json:"items"`
	// Page of Pages, from 0: a large catalogue comes in pages, a work always
	// with its seasons and episodes. Pages 0: a server that sends it whole.
	Page  int `json:"page"`
	Pages int `json:"pages"`
	// Name of the server that shares, as it calls itself now: a server
	// renamed after the link was made says so here. Empty from older servers.
	Name string `json:"name,omitempty"`
}

// ImportState follows a catalogue read in pages: what its pages brought, so
// that what is no longer shared goes after the last one.
type ImportState struct {
	Items, Files map[id.ID]bool
	// Prior: what the store knew of the link before the first page, read once for all
	// the pages (audit V1 13.1: each page read it again, a cost in pages × entries).
	// The store's own; nil until the first page.
	Prior any
}

// NewImportState starts the reading of a catalogue.
func NewImportState() *ImportState {
	return &ImportState{Items: map[id.ID]bool{}, Files: map[id.ID]bool{}}
}

// CatalogPage is about how many entries (works, seasons, episodes) a page
// holds: some hundreds of kilobytes, one transaction of a few seconds over there. Tests
// lower it to read a small catalogue in several pages.
var CatalogPage = 500

// workOrder puts each work's seasons and episodes right after it, parents
// first, so that a page holds whole works.
func workOrder(items []CatalogItem) []CatalogItem {
	kids := map[string][]int{}
	for i, it := range items {
		if it.Parent != "" {
			kids[it.Parent] = append(kids[it.Parent], i)
		}
	}
	out := make([]CatalogItem, 0, len(items))
	var walk func(i int)
	walk = func(i int) {
		out = append(out, items[i])
		for _, k := range kids[items[i].ID] {
			walk(k)
		}
	}
	for i, it := range items {
		if it.Parent == "" {
			walk(i)
		}
	}
	return out // an entry whose parent is not there is left out: it could not be written
}

// pageBounds cuts items into pages, at a work only.
func pageBounds(items []CatalogItem, size int) [][2]int {
	var out [][2]int
	start := 0
	for i := range items {
		if i-start >= size && items[i].Parent == "" {
			out = append(out, [2]int{start, i})
			start = i
		}
	}
	return append(out, [2]int{start, len(items)})
}

// CatalogLibrary is a shared library, or the library of a shared work.
type CatalogLibrary struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"` // movies, series
	Level Level  `json:"level"`
}

// CatalogItem is a work, a season or an episode.
type CatalogItem struct {
	ID            string            `json:"id"`
	Library       string            `json:"library"`
	Kind          string            `json:"kind"` // movie, series, season, episode
	Parent        string            `json:"parent,omitempty"`
	Index         *int64            `json:"index,omitempty"`
	Title         string            `json:"title"`
	SortTitle     string            `json:"sort_title"`
	OriginalTitle string            `json:"original_title,omitempty"`
	Year          *int64            `json:"year,omitempty"`
	Synopsis      string            `json:"synopsis,omitempty"`
	AgeMin        *int64            `json:"age_min"`
	Genres        []string          `json:"genres"`
	AddedAt       int64             `json:"added_at"` // Unix ms
	Level         Level             `json:"level,omitempty"`
	IDs           map[string]string `json:"ids,omitempty"`
	Artwork       []CatalogArtwork  `json:"artwork,omitempty"`
	Files         []CatalogFile     `json:"files,omitempty"`
}

// CatalogArtwork is an image of a work, fetched when shown.
type CatalogArtwork struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

// CatalogFile is a file of a film or an episode, with its analysis.
type CatalogFile struct {
	ID         string   `json:"id"`
	Size       int64    `json:"size"`
	MTime      int64    `json:"mtime"`
	Container  string   `json:"container"`
	DurationMs int64    `json:"duration_ms"`
	BitRate    int64    `json:"bit_rate"`
	Streams    []Stream `json:"streams"`
	// The chapters of the file, and what a viewer may skip (opening,
	// credits, recap): the player of the receiving server offers them.
	Chapters []CatalogChapter `json:"chapters,omitempty"`
	Markers  []CatalogMarker  `json:"markers,omitempty"`
	// Previews: the layout of its seek bar images, when the holder made them.
	Previews *PreviewLayout `json:"previews,omitempty"`
}

// CatalogChapter is a chapter of a file.
type CatalogChapter struct {
	StartMs int64  `json:"start_ms"`
	EndMs   int64  `json:"end_ms"`
	Title   string `json:"title,omitempty"`
}

// CatalogMarker is a part of a file a viewer may skip.
type CatalogMarker struct {
	Kind    string `json:"kind"` // intro, credits, recap
	StartMs int64  `json:"start_ms"`
	EndMs   int64  `json:"end_ms"`
}

// Stream is a track of a file.
type Stream struct {
	Index           int     `json:"index"`
	Kind            string  `json:"kind"`
	Codec           string  `json:"codec,omitempty"`
	Profile         string  `json:"profile,omitempty"`
	Level           int     `json:"level,omitempty"`
	BitRate         int64   `json:"bit_rate,omitempty"`
	Width           int     `json:"width,omitempty"`
	Height          int     `json:"height,omitempty"`
	FrameRate       string  `json:"frame_rate,omitempty"`
	BitDepth        int     `json:"bit_depth,omitempty"`
	PixFmt          string  `json:"pix_fmt,omitempty"`
	ColorPrimaries  string  `json:"color_primaries,omitempty"`
	ColorTransfer   string  `json:"color_transfer,omitempty"`
	ColorSpace      string  `json:"color_space,omitempty"`
	ColorRange      string  `json:"color_range,omitempty"`
	HDR             string  `json:"hdr,omitempty"`
	DVProfile       int     `json:"dv_profile,omitempty"`
	HDRPeakNits     float64 `json:"hdr_peak_nits,omitempty"`
	Interlaced      bool    `json:"interlaced,omitempty"`
	Channels        int     `json:"channels,omitempty"`
	ChannelLayout   string  `json:"channel_layout,omitempty"`
	SampleRate      int     `json:"sample_rate,omitempty"`
	Language        string  `json:"language,omitempty"`
	Title           string  `json:"title,omitempty"`
	Default         bool    `json:"default,omitempty"`
	Forced          bool    `json:"forced,omitempty"`
	HearingImpaired bool    `json:"hearing_impaired,omitempty"`
	SubtitleFormat  string  `json:"subtitle_format,omitempty"`
}

// StreamOf is the wire form of an analysed stream.
func StreamOf(s ma.Stream) Stream {
	return Stream{Index: s.Index, Kind: string(s.Kind), Codec: s.Codec, Profile: s.Profile, Level: s.Level, BitRate: s.BitRate,
		Width: s.Width, Height: s.Height, FrameRate: s.FrameRate, BitDepth: s.BitDepth, PixFmt: s.PixFmt,
		ColorPrimaries: s.ColorPrimaries, ColorTransfer: s.ColorTransfer, ColorSpace: s.ColorSpace, ColorRange: s.ColorRange,
		HDR: string(s.HDR), DVProfile: s.DVProfile, HDRPeakNits: s.HDRPeakNits, Interlaced: s.Interlaced, Channels: s.Channels,
		ChannelLayout: s.ChannelLayout, SampleRate: s.SampleRate, Language: s.Language, Title: s.Title, Default: s.Default,
		Forced: s.Forced, HearingImpaired: s.HearingImpaired, SubtitleFormat: s.SubtitleFormat}
}

// PlayRequest asks the other server for a session on one of its files.
type PlayRequest struct {
	Item            string  `json:"item"`
	StartPositionMs int64   `json:"start_position_ms"`
	AudioTrackID    string  `json:"audio_track_id,omitempty"`
	SubtitleTrackID *string `json:"subtitle_track_id,omitempty"`
	Quality         string  `json:"quality,omitempty"`
	// Client is the player's capabilities, as the playback contract has them
	// (playback.ClientCaps).
	Client []byte `json:"client"`
	// Receiver: the asking server could convert the file itself, reading it
	// from here (ADR 0050, conversion where it is received). A server of
	// before ignores it.
	Receiver *ReceiverOffer `json:"receiver,omitempty"`
}

// ReceiverOffer is what the asking server says of the conversion it would
// make.
type ReceiverOffer struct {
	Hardware   bool  `json:"hardware"`    // with a card
	MaxBitrate int64 `json:"max_bitrate"` // bits/s: the most an original may weigh to come in time
}

// PlayAnswer is the session over there: its plan (playback.Plan, as JSON) and
// the state of its conversion.
type PlayAnswer struct {
	Session    string     `json:"session"`
	Plan       []byte     `json:"plan"`
	PositionMs int64      `json:"position_ms"`
	DurationMs int64      `json:"duration_ms"`
	Conversion Conversion `json:"conversion"`
	// Source: the file goes as it is (a Direct Play session), and the asking
	// server converts it (it sent Receiver).
	Source bool `json:"source,omitempty"`
}

// Conversion is what the player's server needs of a conversion over there.
type Conversion struct {
	OffsetMs         int64   `json:"offset_ms"`
	Ended            bool    `json:"ended"`
	Failed           bool    `json:"failed"`
	Capped           bool    `json:"capped"`
	Speed            float64 `json:"speed"`
	SoftwareFallback bool    `json:"software_fallback"`
	Known            bool    `json:"known"`
}

// Heartbeat keeps a session alive over there, and tells where the player is.
type Heartbeat struct {
	PositionMs int64  `json:"position_ms"`
	State      string `json:"state"`
	Seq        int64  `json:"seq"`
	// What the player measures (ADR 0068); absent from older servers.
	BufferMs      *int64 `json:"buffer_ms,omitempty"`
	ThroughputBps int64  `json:"throughput_bps,omitempty"`
}

// SeekRequest restarts a conversion over there.
type SeekRequest struct {
	PositionMs int64 `json:"position_ms"`
}

// CopyManifest lists the files of a work the other server may copy.
type CopyManifest struct {
	Copy  string `json:"copy"`
	Title string `json:"title"`
	// Label names what is copied, for the list of copies: "Tulsa King · S03E01".
	// The title stays the folder's name. Empty from older servers.
	Label string     `json:"label,omitempty"`
	Year  *int64     `json:"year,omitempty"`
	Kind  string     `json:"kind"` // movie, series
	Files []CopyFile `json:"files"`
}

// CopyFile is one file of a copy. Path is where it goes, relative to the
// work's folder ("Saison 01/x.mkv" for a series), checked on arrival.
type CopyFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	MTime  int64  `json:"mtime,omitempty"`  // Unix ms: the copy keeps the date of the file
	SHA256 string `json:"sha256,omitempty"` // empty while the guardian has not read it
}

// PageBoundsForTest is pageBounds, for the measures of the store.
func PageBoundsForTest(items []CatalogItem, size int) [][2]int { return pageBounds(items, size) }

// WorkOrderForTest is workOrder, for the measures of the store.
func WorkOrderForTest(items []CatalogItem) []CatalogItem { return workOrder(items) }
