package mediaexec

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The file an engine reads is opened by the server and handed over as
// descriptor 3: the engine never sees a path. FFmpeg 6.0 reads it as "fd:",
// and allows no other protocol. Before that version (Debian 12 has 5.1), the
// engine reopens it as /dev/fd/3 with the file protocol. Then it could open
// any other file a crafted playlist names. Either way the formats it may read
// are held to those of media files: none of them opens another file, and a
// crafted file cannot reach the parser of a playlist or of a rarer format
// (audit V1, zone 12.1).

// InputArgs are the options that make an engine read descriptor 3.
func InputArgs(engine string) []string {
	if !readsDescriptors(engine) {
		return []string{"-protocol_whitelist", "file", "-format_whitelist", mediaFormats, "-i", "file:/dev/fd/3"}
	}
	return []string{"-protocol_whitelist", "fd", "-format_whitelist", mediaFormats, "-fd", "3", "-i", "fd:"}
}

// PipeInputArgs are the options that make an engine read a stream the server
// writes into its standard input (a live channel the server fetches). Same
// formats as a file: an HLS playlist is read by the server, never by FFmpeg.
func PipeInputArgs() []string {
	return []string{"-protocol_whitelist", "pipe", "-format_whitelist", mediaFormats, "-i", "pipe:0"}
}

// mediaFormats are FFmpeg's demuxers for files of a library, by their short
// names: video and audio containers, raw streams, images and subtitles. Not
// hls, dash, concat, vobsub and the like: they open the files they name.
// The media ones of ProtoFlix's own build are all here (engine/ffmpeg/components.sh).
const mediaFormats = "matroska,mov,avi,mpegts,mpegtsraw,mpeg,mpegvideo,asf,flv,ogg,nut,mxf,dv,rm,ivf,obu,av1," +
	"h264,hevc,vvc,m4v,vc1," +
	"mp3,flac,wav,w64,aac,ac3,eac3,dts,dtshd,truehd,mlp,aiff,ape,wv,dsf,tta,mpc,mpc8,amr,amrnb,amrwb,au,caf,xwma,opus," +
	"image2,jpeg_pipe,png_pipe,webp_pipe,bmp_pipe,gif,gif_pipe,tiff_pipe," +
	"srt,ass,webvtt,microdvd,subviewer,subviewer1,sami,mpl2,pjs,realtext,stl,jacosub,vplayer,lrc,sup,scc"

var (
	engineVersions sync.Map // path → first line of -version
	versionLine    = regexp.MustCompile(`version n?(\d+)\.(\d+)`)
)

// readsDescriptors: this engine has the fd protocol.
func readsDescriptors(engine string) bool { return EngineAtLeast(engine, 6, 0) }

// EngineAtLeast says whether the engine at this path is this version or later.
// Asked once per path. An engine that does not answer, or a build from Git
// without a number, is taken as recent.
func EngineAtLeast(engine string, major, minor int) bool {
	line, ok := engineVersions.Load(engine)
	if !ok {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, _ := exec.CommandContext(ctx, engine, "-hide_banner", "-version").Output()
		first, _, _ := strings.Cut(string(out), "\n")
		line, _ = engineVersions.LoadOrStore(engine, first)
	}
	return VersionAtLeast(line.(string), major, minor)
}

// VersionAtLeast reads the first line of "ffmpeg -version". A line without a
// version number counts as recent.
func VersionAtLeast(line string, major, minor int) bool {
	m := versionLine.FindStringSubmatch(line)
	if m == nil {
		return true
	}
	ma, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	return ma > major || (ma == major && mi >= minor)
}
