// Package mediaanalysis describes the technical content of a media file
// (container, streams, colour, chapters) in engine-neutral types, so that
// the playback decision never depends on ffprobe's output format
// (ADR 0010). The ffprobe adapter lives in mediaanalysis/ffprobe.
//
// Only what was actually found is reported: an unknown field stays empty,
// it is never guessed (PRODUCT.md: honest capabilities).
package mediaanalysis

import (
	"context"
	"errors"
	"time"

	"protoflix/server/internal/storage"
)

// ParserVersion changes when the normalisation changes meaningfully;
// files analysed with an older version are analysed again.
const ParserVersion = 7 // 2: interlacing; 3: colours from the first frame; 4: HDR peak; 5: tags of audio files; 6: WPP of HEVC; 7: fonts by MIME type and name

// Kind of stream.
type Kind string

// Stream kinds.
const (
	Video      Kind = "video"
	Audio      Kind = "audio"
	Subtitle   Kind = "subtitle"
	Data       Kind = "data"
	Attachment Kind = "attachment" // fonts, cover art
)

// HDR format of a video stream.
type HDR string

// HDR formats. HDR10+ dynamic metadata lives in frames, not in stream
// headers: it is not detected by a header probe (documented limit).
const (
	SDR         HDR = "none"
	HDR10       HDR = "hdr10"
	HLG         HDR = "hlg"
	DolbyVision HDR = "dolby_vision"
)

// Stream is one track.
type Stream struct {
	Index   int
	Kind    Kind
	Codec   string // e.g. h264, hevc, av1, aac, eac3, truehd, subrip, hdmv_pgs_subtitle
	Profile string
	Level   int
	BitRate int64

	// Video
	Width, Height  int
	FrameRate      string // rational, e.g. "24000/1001"
	BitDepth       int
	PixFmt         string
	ColorPrimaries string
	ColorTransfer  string
	ColorSpace     string // matrix coefficients
	ColorRange     string // tv (limited) or pc (full)
	HDR            HDR
	DVProfile      int     // Dolby Vision profile, 0 when none
	HDRPeakNits    float64 // what the frames say of their brightest, 0 when unknown
	Interlaced     bool    // field_order says fields, not frames (TV recordings)
	WPP            bool    // HEVC whose rows decode in parallel (entropy_coding_sync in every PPS)

	// Audio
	Channels      int
	ChannelLayout string
	SampleRate    int

	// Text and dispositions
	Language        string // ISO 639-2 as tagged (e.g. "fre", "eng"); empty when untagged
	Title           string
	Default         bool
	Forced          bool
	HearingImpaired bool
	SubtitleFormat  string // "text" or "bitmap" for subtitles
}

// Chapter is a navigation point.
type Chapter struct {
	Start, End time.Duration
	Title      string
}

// Analysis is the technical description of a file.
type Analysis struct {
	Container string // e.g. "matroska", "mp4"
	Duration  time.Duration
	BitRate   int64
	Streams   []Stream
	Chapters  []Chapter
	// Tags: what an audio file says of itself, under the names of musicTags.
	Tags          map[string]string
	ParserVersion int
	Engine        string // e.g. "ffprobe 7.1.5-0+deb13u1"
}

// Errors.
var (
	// ErrUnreadable: the engine could not parse the file (corrupt,
	// truncated, not media). Permanent until the file changes.
	ErrUnreadable = errors.New("mediaanalysis: the file could not be read as media")
	// ErrSourceGone: the source's folder went away during the analysis.
	ErrSourceGone = errors.New("mediaanalysis: the source cannot be read any more")
	// ErrEngineMissing: no analysis engine is installed or configured.
	ErrEngineMissing = errors.New("mediaanalysis: ffprobe is not available")
)

// Prober analyses a file inside a library source. Implementations must
// open the file through root (confinement, ADR 0010 and storage).
type Prober interface {
	Probe(ctx context.Context, root *storage.Root, rel string) (Analysis, error)
}
