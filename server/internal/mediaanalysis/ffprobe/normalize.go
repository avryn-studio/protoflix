package ffprobe

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	ma "protoflix/server/internal/mediaanalysis"
)

// output mirrors the parts of ffprobe's JSON we read.
type output struct {
	Streams []struct {
		Index            int               `json:"index"`
		CodecType        string            `json:"codec_type"`
		CodecName        string            `json:"codec_name"`
		Profile          string            `json:"profile"`
		Level            int               `json:"level"`
		Width            int               `json:"width"`
		Height           int               `json:"height"`
		PixFmt           string            `json:"pix_fmt"`
		FieldOrder       string            `json:"field_order"`
		ColorRange       string            `json:"color_range"`
		ColorSpace       string            `json:"color_space"`
		ColorTransfer    string            `json:"color_transfer"`
		ColorPrimaries   string            `json:"color_primaries"`
		RFrameRate       string            `json:"r_frame_rate"`
		AvgFrameRate     string            `json:"avg_frame_rate"`
		BitsPerRawSample string            `json:"bits_per_raw_sample"`
		SampleRate       string            `json:"sample_rate"`
		Channels         int               `json:"channels"`
		ChannelLayout    string            `json:"channel_layout"`
		BitRate          string            `json:"bit_rate"`
		Disposition      map[string]int    `json:"disposition"`
		Tags             map[string]string `json:"tags"`
		SideDataList     []struct {
			SideDataType string `json:"side_data_type"`
			DVProfile    int    `json:"dv_profile"`
		} `json:"side_data_list"`
	} `json:"streams"`
	Format struct {
		FormatName string            `json:"format_name"`
		Duration   string            `json:"duration"`
		BitRate    string            `json:"bit_rate"`
		Tags       map[string]string `json:"tags"`
	} `json:"format"`
	Chapters []struct {
		StartTime string            `json:"start_time"`
		EndTime   string            `json:"end_time"`
		Tags      map[string]string `json:"tags"`
	} `json:"chapters"`
}

// bitmapSubtitles are image-based subtitle codecs (burn-in or client render).
var bitmapSubtitles = map[string]bool{"hdmv_pgs_subtitle": true, "dvd_subtitle": true, "dvb_subtitle": true, "xsub": true}

// Normalize converts ffprobe's JSON into an Analysis.
func Normalize(raw []byte, engine string) (ma.Analysis, error) {
	var o output
	if err := json.Unmarshal(raw, &o); err != nil {
		return ma.Analysis{}, fmt.Errorf("ffprobe: unexpected output: %w", err)
	}
	a := ma.Analysis{
		Container:     container(o.Format.FormatName),
		Duration:      seconds(o.Format.Duration),
		BitRate:       atoi64(o.Format.BitRate),
		ParserVersion: ma.ParserVersion,
		Engine:        engine,
	}
	for _, s := range o.Streams[:min(len(o.Streams), maxStreams)] {
		st := ma.Stream{
			Index: s.Index, Codec: s.CodecName, Profile: s.Profile, Level: s.Level, BitRate: atoi64(s.BitRate),
			Language: tag(s.Tags, "language"), Title: tag(s.Tags, "title"),
			Default: s.Disposition["default"] == 1, Forced: s.Disposition["forced"] == 1,
			HearingImpaired: s.Disposition["hearing_impaired"] == 1,
		}
		if st.Language == "und" {
			st.Language = ""
		}
		switch s.CodecType {
		case "video":
			if s.Disposition["attached_pic"] == 1 {
				st.Kind = ma.Attachment // cover art, not a video track
				break
			}
			st.Kind = ma.Video
			st.Width, st.Height, st.PixFmt = s.Width, s.Height, s.PixFmt
			st.FrameRate = frameRate(s.AvgFrameRate, s.RFrameRate)
			st.BitDepth = bitDepth(s.BitsPerRawSample, s.PixFmt)
			st.ColorPrimaries, st.ColorTransfer = known(s.ColorPrimaries), known(s.ColorTransfer)
			st.ColorSpace, st.ColorRange = known(s.ColorSpace), known(s.ColorRange)
			st.HDR, st.DVProfile = hdr(st.ColorTransfer, s.SideDataList)
			switch s.FieldOrder {
			case "tt", "bb", "tb", "bt":
				st.Interlaced = true
			}
		case "audio":
			st.Kind = ma.Audio
			st.Channels, st.ChannelLayout = s.Channels, s.ChannelLayout
			st.SampleRate = int(atoi64(s.SampleRate))
			st.BitDepth = int(atoi64(s.BitsPerRawSample))
		case "subtitle":
			st.Kind = ma.Subtitle
			st.SubtitleFormat = "text"
			if bitmapSubtitles[s.CodecName] {
				st.SubtitleFormat = "bitmap"
			}
		case "attachment":
			st.Kind = ma.Attachment
			st.Codec = fontCodec(s.CodecName, tag(s.Tags, "mimetype"), tag(s.Tags, "filename"))
		default:
			st.Kind = ma.Data
		}
		a.Streams = append(a.Streams, st)
	}
	if !slices.ContainsFunc(a.Streams, func(st ma.Stream) bool { return st.Kind == ma.Video }) {
		sets := []map[string]string{o.Format.Tags}
		for _, st := range o.Streams[:min(len(o.Streams), maxStreams)] {
			if st.CodecType == "audio" {
				sets = append(sets, st.Tags)
				break
			}
		}
		a.Tags = collectTags(sets...)
	}
	for _, c := range o.Chapters[:min(len(o.Chapters), maxChapters)] {
		a.Chapters = append(a.Chapters, ma.Chapter{Start: seconds(c.StartTime), End: seconds(c.EndTime), Title: tag(c.Tags, "title")})
	}
	return a, nil
}

// container maps ffprobe's demuxer list to one container name.
func container(formatName string) string {
	switch {
	case strings.Contains(formatName, "matroska"):
		if strings.Contains(formatName, "webm") {
			return "matroska" // "matroska,webm": the demuxer cannot tell; webm is a matroska subset
		}
		return "matroska"
	case strings.HasPrefix(formatName, "mov,mp4"):
		return "mp4"
	case formatName == "mpegts":
		return "mpegts"
	}
	if i := strings.IndexByte(formatName, ','); i > 0 {
		return formatName[:i]
	}
	return formatName
}

// hdr classifies the dynamic range from the transfer function and the
// Dolby Vision configuration record. Bare BT.2020 primaries are not HDR.
func hdr(transfer string, side []struct {
	SideDataType string `json:"side_data_type"`
	DVProfile    int    `json:"dv_profile"`
}) (ma.HDR, int) {
	for _, sd := range side {
		if strings.Contains(strings.ToLower(sd.SideDataType), "dovi") || strings.Contains(sd.SideDataType, "DOVI") {
			return ma.DolbyVision, sd.DVProfile
		}
	}
	switch transfer {
	case "smpte2084":
		return ma.HDR10, 0
	case "arib-std-b67":
		return ma.HLG, 0
	}
	return ma.SDR, 0
}

func frameRate(avg, r string) string {
	for _, v := range []string{avg, r} {
		if v != "" && v != "0/0" {
			return v
		}
	}
	return ""
}

func bitDepth(raw, pixFmt string) int {
	if n := atoi64(raw); n > 0 {
		return int(n)
	}
	switch {
	case pixFmt == "":
		return 0
	case strings.Contains(pixFmt, "p10") || strings.Contains(pixFmt, "10le") || strings.Contains(pixFmt, "10be"):
		return 10
	case strings.Contains(pixFmt, "p12") || strings.Contains(pixFmt, "12le"):
		return 12
	}
	return 8
}

func known(v string) string {
	if v == "unknown" || v == "reserved" {
		return ""
	}
	return v
}

// musicTags names what is kept of an audio file's tags, whatever a format calls it.
var musicTags = map[string]string{
	"title": "title", "artist": "artist", "album": "album",
	"album_artist": "album_artist", "albumartist": "album_artist", "album artist": "album_artist",
	"track": "track", "tracknumber": "track", "disc": "disc", "discnumber": "disc",
	"date": "date", "year": "date", "tdrc": "date", "originaldate": "date", "tdor": "date",
	"genre": "genre", "compilation": "compilation", "tcmp": "compilation",
	"musicbrainz_albumid": "musicbrainz_album", "musicbrainz album id": "musicbrainz_album",
	"musicbrainz_artistid": "musicbrainz_artist", "musicbrainz artist id": "musicbrainz_artist",
	"musicbrainz_trackid": "musicbrainz_track", "musicbrainz track id": "musicbrainz_track",
	"replaygain_track_gain": "replaygain_track_gain", "replaygain_album_gain": "replaygain_album_gain",
	// The YouTube video a song came from (ADR 0051): no song twice in a library.
	"youtube": "youtube",
}

var ytComment = regexp.MustCompile(`^YouTube ([A-Za-z0-9_-]{11})$`)

// collectTags merges tag sets, the first ones winning. Ogg and Opus carry them
// on the stream, most others on the file.
func collectTags(sets ...map[string]string) map[string]string {
	var out map[string]string
	video := "" // from a comment, when no tag says it
	for _, set := range sets {
		for k, v := range set {
			name, ok := musicTags[strings.ToLower(k)]
			v = strings.TrimSpace(v)
			if !ok && strings.EqualFold(k, "comment") && video == "" {
				// The YouTube Music module's first songs said their video
				// only there (ADR 0051).
				if m := ytComment.FindStringSubmatch(v); m != nil {
					video = m[1]
				}
			}
			if !ok || v == "" {
				continue
			}
			if len(v) > maxTagBytes {
				v = strings.ToValidUTF8(v[:maxTagBytes], "")
			}
			if out == nil {
				out = map[string]string{}
			}
			if _, set := out[name]; !set {
				out[name] = v
			}
		}
	}
	if _, set := out["youtube"]; video != "" && !set {
		if out == nil {
			out = map[string]string{}
		}
		out["youtube"] = video
	}
	return out
}

const (
	maxTagBytes = 1024
	maxStreams  = 256
	maxChapters = 1000
)

// fontCodec names a font attachment as FFmpeg would ("ttf", "otf") when
// FFmpeg did not: it knows the MIME types Matroska files have long used
// (application/x-truetype-font, application/vnd.ms-opentype), not the ones
// registered since (font/ttf, font/otf, font/sfnt, font/collection, RFC 8081),
// which it calls "unknown". A font so tagged, or named .ttf, .ttc or .otf,
// was not seen and its styled subtitle went out plain (N100, 2026-12-11).
// Any other attachment keeps FFmpeg's codec.
func fontCodec(codec, mime, name string) string {
	if codec == "ttf" || codec == "otf" {
		return codec
	}
	mime = strings.ToLower(mime)
	switch mime {
	case "font/ttf", "font/sfnt", "font/collection", "application/x-font-ttf", "application/font-sfnt", "application/x-font-truetype":
		return "ttf"
	case "font/otf", "application/x-font-otf", "application/x-font-opentype", "application/font-otf":
		return "otf"
	}
	if mime == "" || mime == "application/octet-stream" || mime == "binary" {
		switch strings.ToLower(filepath.Ext(name)) {
		case ".ttf", ".ttc":
			return "ttf"
		case ".otf":
			return "otf"
		}
	}
	return codec
}

func tag(tags map[string]string, key string) string {
	for k, v := range tags {
		if strings.EqualFold(k, key) {
			v = strings.TrimSpace(v)
			if len(v) > maxTagBytes { // tags come from the file, and reach the database and clients
				v = strings.ToValidUTF8(v[:maxTagBytes], "")
			}
			return v
		}
	}
	return ""
}

func atoi64(s string) int64 {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func seconds(s string) time.Duration {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return 0
	}
	return time.Duration(f * float64(time.Second)).Round(time.Millisecond)
}
