package livetv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/platform/mediaexec"
)

// FFmpegRunner turns a stream into HLS with FFmpeg. Audio always becomes AAC
// (sources often send MPEG audio or AC-3, which browsers may not play).
//
// Video depends on the source. The box's multiposte is interlaced H.264
// (1080i) with damaged frames after UDP losses: browsers' decoders fail on
// it now and then (PIPELINE_ERROR_DECODE) and show combing when they don't,
// so it is deinterlaced and re-encoded to progressive H.264. IPTV streams
// are made for the web: their video is copied, at no CPU cost.
type FFmpegRunner struct {
	// Path is the absolute path of the ffmpeg binary, checked at startup.
	Path string
	// Encoder is the H.264 encoder for sources that need one (see
	// DetectEncoder). Default libx264.
	Encoder string

	feedLimits *feedLimits // tests: shorter delays for IPTV fetches
}

// The encoders, as Encoder names them. VAAPI carries its render node
// ("h264_vaapi:/dev/dri/renderD128"); the Pixel 6's MFC is h264_v4l2m2m.
const (
	encoderVAAPI = "h264_vaapi"
	encoderMFC   = "h264_v4l2m2m"
)

// Hardware H.264 encoders worth trying, best first. VAAPI is tried on each
// render node, between them.
var hardwareEncoders = []string{"h264_nvenc", "h264_qsv", "h264_amf"}

// renderNodes lists the machine's graphics (a variable for tests).
var renderNodes = func() []string {
	nodes, _ := filepath.Glob("/dev/dri/renderD*")
	return nodes
}

// DetectEncoder returns the first hardware H.264 encoder that really works
// on this machine (a build may list one the hardware cannot run: each is
// tried on a few frames), else the software one.
func DetectEncoder(ctx context.Context, ffmpegPath string) string {
	try := func(args ...string) bool {
		tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		a := append([]string{"-nostdin", "-hide_banner", "-loglevel", "error"}, args...)
		return exec.CommandContext(tctx, ffmpegPath, append(a, "-frames:v", "5", "-f", "null", "-")...).Run() == nil
	}
	const black = "color=black:s=640x360:r=25"
	if try("-f", "lavfi", "-i", black, "-c:v", "h264_nvenc") {
		return "h264_nvenc"
	}
	for _, dev := range renderNodes() {
		if try("-init_hw_device", "vaapi=va:"+dev, "-filter_hw_device", "va", "-f", "lavfi", "-i", black,
			"-vf", "format=nv12,hwupload", "-c:v", encoderVAAPI) {
			return encoderVAAPI + ":" + dev
		}
	}
	if try("-f", "lavfi", "-i", black, "-vf", "format=nv12", "-c:v", encoderMFC) {
		return encoderMFC
	}
	for _, enc := range hardwareEncoders[1:] {
		if try("-f", "lavfi", "-i", black, "-c:v", enc) {
			return enc
		}
	}
	return "libx264"
}

// keyframes: one every 2 s at 25 images/s, on segment boundaries, so that
// a player can start (or zap) on any segment.
const gop = "50"

// deinterlace: bwdif rather than yadif. As costly on x86, half as costly on
// ARM, where yadif has no vector code (the Pixel 6, 1080i: 22 s of processor
// for 30 s of channel against 52 s, 2026-11-14); at least as sharp.
const deinterlace = "bwdif=mode=send_frame:deint=interlaced"

// encodeArgs deinterlaces and encodes video for browsers: the arguments
// before the input (hardware decoding) and after it.
//
// VAAPI and the Pixel's MFC also decode, so that the processor only carries
// the stream: on OVH's UHD 750, 1.2 s of processor for 20 s of 1080i against
// 17.2 s with x264; on the Pixel, the MFC decodes the box's H.264 as the
// processor does, bit for bit. The MFC's encoder gives its stream parameters
// once, in the global header: HLS's TS segments need them at each keyframe
// (dump_extra), or a player cannot start on one. It writes no aspect ratio
// either: the box's 1440x1080 in 4:3 pixels would show squeezed, so the G2D
// makes square pixels first (1920x1080), at no processor cost.
func encodeArgs(encoder string) (input, output []string) {
	if dev, ok := strings.CutPrefix(encoder, encoderVAAPI+":"); ok {
		return []string{"-init_hw_device", "vaapi=va:" + dev, "-hwaccel", "vaapi", "-hwaccel_device", "va", "-hwaccel_output_format", "vaapi"},
			[]string{"-vf", "deinterlace_vaapi=rate=frame:auto=1", "-g", gop, "-c:v", encoderVAAPI, "-rc_mode", "VBR", "-b:v", "6M", "-maxrate", "10M", "-bufsize", "20M"}
	}
	if encoder == encoderMFC {
		return []string{"-c:v", encoderMFC, "-num_capture_buffers", "16"},
			[]string{"-vf", deinterlace + ",scale_g2d=w=trunc(iw*sar/2)*2:h=ih:format=nv12,setsar=1", "-g", gop, "-c:v", encoderMFC, "-num_capture_buffers", "16",
				"-b:v", "8M", "-maxrate", "8M", "-bufsize", "16M", "-bsf:v", "dump_extra=freq=keyframe"}
	}
	args := []string{"-vf", deinterlace, "-pix_fmt", "yuv420p", "-g", gop}
	switch encoder {
	case "h264_nvenc":
		return nil, append(args, "-c:v", encoder, "-preset", "p4", "-tune", "ll", "-rc", "vbr", "-cq", "23", "-b:v", "0", "-maxrate", "10M", "-bufsize", "20M", "-forced-idr", "1")
	case "h264_qsv", "h264_amf":
		return nil, append(args, "-c:v", encoder, "-b:v", "6M", "-maxrate", "10M", "-bufsize", "20M")
	}
	return nil, append(args, "-c:v", "libx264", "-preset", "veryfast", "-tune", "zerolatency", "-crf", "23", "-maxrate", "8M", "-bufsize", "16M", "-sc_threshold", "0")
}

// FFmpegArgs builds the argument list for spec. Exported for tests and
// diagnostics; no value comes from a client: the input URL was validated
// against the box host at import and the output names are fixed.
func FFmpegArgs(spec StreamSpec) ([]string, error) {
	u, err := url.Parse(spec.InputURL)
	if err != nil || strings.HasPrefix(spec.InputURL, "-") {
		return nil, errors.New("livetv: invalid input URL")
	}
	// Each source gets only what it needs: RTSP/RTP for the box's multiposte,
	// which FFmpeg reads itself (RTP comes over UDP, on ports it opens). An
	// IPTV channel (HLS, or MPEG-TS over HTTP) is fetched by the server and
	// written into FFmpeg's standard input (feed.go): FFmpeg has no network
	// for it, and no protocol but the pipe (audit V1, zone 12.4).
	var input, videoArgs []string
	switch u.Scheme {
	case "rtsp":
		// A larger UDP buffer loses fewer packets while the encoder warms up.
		input = []string{"-protocol_whitelist", "rtsp,rtp,udp,tcp", "-buffer_size", "4M"}
		decode, encode := encodeArgs(spec.Encoder)
		input = append(input, decode...)
		input = append(input, "-fflags", "+genpts+discardcorrupt", "-i", spec.InputURL)
		videoArgs = encode
	case "http", "https":
		input = append([]string{"-fflags", "+genpts+discardcorrupt"}, mediaexec.PipeInputArgs()...)
		videoArgs = []string{"-c:v", "copy"}
	default:
		return nil, errors.New("livetv: input must be rtsp, http or https")
	}
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	args = append(args, input...)
	args = append(args, "-map", "0:v:0?", "-map", "0:a:0?")
	args = append(args, videoArgs...)
	return append(args,
		"-c:a", "aac", "-b:a", "192k", "-ac", "2",
		"-f", "hls",
		"-hls_time", "2",
		// Three minutes kept: pausing or rewinding stays possible ("différé").
		"-hls_list_size", "90",
		"-hls_flags", "delete_segments+independent_segments+omit_endlist",
		"-hls_segment_filename", "seg%d.ts",
		PlaylistName,
	), nil
}

// Start launches ffmpeg in spec.Dir.
func (r FFmpegRunner) Start(start context.Context, spec StreamSpec) (Process, error) {
	if r.Path == "" || !filepath.IsAbs(r.Path) {
		return nil, ErrTVUnavailable
	}
	spec.Encoder = r.Encoder
	spec.InputURL = localBoxInput(start, spec.InputURL, findLocalBox)
	args, err := FFmpegArgs(spec)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, r.Path, args...)
	cmd.Dir = spec.Dir
	cmd.Stdin = nil
	cmd.Stdout = nil
	tail := &ringBuffer{max: 4 << 10}
	cmd.Stderr = tail
	cmd.Cancel = func() error { return interrupt(cmd) }
	cmd.WaitDelay = 5 * time.Second
	// An IPTV channel comes by a pipe the server fills: FFmpeg's standard
	// input, which the launcher hands on to the media service.
	u, _ := url.Parse(spec.InputURL) // valid: FFmpegArgs took it
	piped := u.Scheme == "http" || u.Scheme == "https"
	var feedIn, feedOut *os.File
	if piped {
		if feedIn, feedOut, err = os.Pipe(); err != nil {
			cancel()
			return nil, fmt.Errorf("livetv: pipe: %w", err)
		}
		cmd.Stdin = feedIn
	}
	setProcAttr(cmd, !piped) // confined; dies with the server where the OS allows it
	if err := cmd.Start(); err != nil {
		cancel()
		if piped {
			feedIn.Close()
			feedOut.Close()
		}
		return nil, fmt.Errorf("livetv: start ffmpeg: %w", err)
	}
	fed := make(chan error, 1)
	if piped {
		feedIn.Close() // FFmpeg's now
		f := newFeeder(spec.AllowLocal)
		if r.feedLimits != nil {
			f.limits = *r.feedLimits
		}
		go func() {
			err := f.run(ctx, spec.InputURL, feedOut)
			feedOut.Close() // the source ended: FFmpeg finishes its output
			fed <- err
		}()
	} else {
		fed <- nil
	}
	p := &ffmpegProcess{cancel: cancel, done: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		stopped := ctx.Err() != nil
		cancel() // FFmpeg gone: its feed stops too
		feedErr := <-fed
		var pe pipeError
		switch {
		case stopped:
		case err != nil:
			p.err = fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(tail.String()))
		case feedErr != nil && !errors.As(feedErr, &pe) && !errors.Is(feedErr, context.Canceled):
			p.err = feedErr // the source failed; FFmpeg ended its output cleanly
		}
		close(p.done)
	}()
	return p, nil
}

type ffmpegProcess struct {
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

func (p *ffmpegProcess) Done() <-chan struct{} { return p.done }
func (p *ffmpegProcess) Err() error            { <-p.done; return p.err }
func (p *ffmpegProcess) Stop()                 { p.cancel(); <-p.done }

// ringBuffer keeps the last max bytes written (FFmpeg's stderr), so a full
// pipe never blocks FFmpeg and a failure can be diagnosed.
type ringBuffer struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (b *ringBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if over := len(b.buf) - b.max; over > 0 {
		b.buf = bytes.Clone(b.buf[over:])
	}
	return len(p), nil
}

func (b *ringBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}
