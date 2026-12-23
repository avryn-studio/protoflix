package ffmpeg

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/platform/yield"
	"protoflix/server/internal/transcoding"
)

// What the quality checks read of a file (ADR 0072). Everything goes to a pipe:
// nothing is written, in the library or elsewhere.

const (
	// inspectTime bounds one short look at a file. A film cut before its index
	// is read through to find a place in it: minutes on a hard disk.
	inspectTime = 10 * time.Minute
	// maxInspectText bounds the packet lists: 20 s of every track of a film.
	maxInspectText = 8 << 20
	maxPictureSide = 8192
)

// Heard counts what the engine complained about.
type Heard struct {
	Errors int
	First  string // the first complaint, without paths or addresses
}

// TailEnds is what the last seconds of a file hold: where each track stops, in
// the file's own time. A track that is not there has no entry.
type TailEnds struct {
	Ends map[int]time.Duration
	Heard
}

// Decoded is what decoding a part of a file gave.
type Decoded struct {
	Heard
	// End is how far the engine got, FirstAt about where it first complained:
	// both from the start of what was read.
	End, FirstAt time.Duration
}

// KeyPicture decodes the key picture at, or just before, a time: its luma alone,
// 10 bits in 16. Key pictures only: a 4K film otherwise costs a whole group of
// pictures, sixty times more on the Pixel.
func (e Engine) KeyPicture(ctx context.Context, root, rel string, stream, width, height int, at time.Duration) ([]uint16, error) {
	if width <= 0 || height <= 0 || width > maxPictureSide || height > maxPictureSide {
		return nil, fmt.Errorf("%w: picture of %d x %d", transcoding.ErrUnreadable, width, height)
	}
	out := cappedOutput{max: 2 * width * height}
	before := []string{"-skip_frame", "nokey", "-noaccurate_seek", "-ss", clock(at)}
	after := []string{"-map", "0:" + strconv.Itoa(stream), "-an", "-sn", "-dn", "-frames:v", "1", "-vf", "format=gray10le", "-f", "rawvideo", "pipe:1"}
	if _, err := e.inspect(ctx, root, rel, before, after, &out, inspectTime); err != nil {
		return nil, err
	}
	raw := out.Bytes()
	if len(raw) != out.max {
		return nil, fmt.Errorf("%w: no whole picture there", transcoding.ErrUnreadable)
	}
	picture := make([]uint16, width*height)
	for i := range picture {
		picture[i] = binary.LittleEndian.Uint16(raw[2*i:])
	}
	return picture, nil
}

// TwoSoundtracks decodes the same moment of two audio tracks, each brought to
// one channel at rate, keeping the times the file gives them.
func (e Engine) TwoSoundtracks(ctx context.Context, root, rel string, a, b, rate int, at, length time.Duration) (first, second []float64, err error) {
	out := cappedOutput{max: 4 * rate * int(length/time.Second+2)}
	mono := func(stream int, channel string) string {
		return fmt.Sprintf("[0:%d]aresample=%d:async=1:first_pts=0,aformat=channel_layouts=mono,pan=stereo|%s=c0", stream, rate, channel)
	}
	graph := mono(a, "c0") + "[a];" + mono(b, "c1") + "[b];[a][b]amix=inputs=2:normalize=0,aformat=sample_fmts=s16[o]"
	before := []string{"-ss", clock(at), "-t", clock(length)}
	after := []string{"-filter_complex", graph, "-map", "[o]", "-c:a", "pcm_s16le", "-f", "rawvideo", "pipe:1"}
	if _, err := e.inspect(ctx, root, rel, before, after, &out, inspectTime); err != nil {
		return nil, nil, err
	}
	raw := out.Bytes()
	for i := 0; i+3 < len(raw); i += 4 {
		first = append(first, float64(int16(binary.LittleEndian.Uint16(raw[i:]))))
		second = append(second, float64(int16(binary.LittleEndian.Uint16(raw[i+2:]))))
	}
	return first, second, nil
}

// Tail lists the packets of these tracks from a time on, without decoding
// anything. No -t here: with -copyts, the engine takes it for passed at the first
// packet of a file without a start time, and says nothing.
func (e Engine) Tail(ctx context.Context, root, rel string, streams []int, from time.Duration) (TailEnds, error) {
	out := cappedOutput{max: maxInspectText}
	before := []string{"-copyts", "-ss", clock(from)}
	var after []string
	for _, s := range streams {
		after = append(after, "-map", "0:"+strconv.Itoa(s))
	}
	after = append(after, "-c", "copy", "-f", "framecrc", "pipe:1")
	h, err := e.inspect(ctx, root, rel, before, after, &out, inspectTime)
	if err != nil && ctx.Err() != nil {
		return TailEnds{}, ctx.Err()
	}
	if err != nil && (out.over || h.Errors == 0) {
		return TailEnds{}, err // the engine, not what it read
	}
	return TailEnds{Ends: packetEnds(out.String(), streams), Heard: h}, nil
}

// packetEnds reads where each track of a framecrc output stops.
func packetEnds(text string, streams []int) map[int]time.Duration {
	base := map[int]float64{}
	ends := map[int]time.Duration{}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "#tb "); ok {
			n, tb, _ := strings.Cut(rest, ": ")
			num, den, _ := strings.Cut(tb, "/")
			i, err := strconv.Atoi(n)
			x, err1 := strconv.ParseFloat(num, 64)
			y, err2 := strconv.ParseFloat(den, 64)
			if err == nil && err1 == nil && err2 == nil && y > 0 {
				base[i] = x / y
			}
			continue
		}
		f := strings.Split(line, ",")
		if strings.HasPrefix(line, "#") || len(f) < 4 {
			continue
		}
		i, err := strconv.Atoi(strings.TrimSpace(f[0]))
		pts, err1 := strconv.ParseInt(strings.TrimSpace(f[2]), 10, 64)
		if err1 != nil { // an AVI says when to decode a picture, not when to show it
			pts, err1 = strconv.ParseInt(strings.TrimSpace(f[1]), 10, 64)
		}
		lasts, err2 := strconv.ParseInt(strings.TrimSpace(f[3]), 10, 64)
		if err != nil || err1 != nil || err2 != nil || i < 0 || i >= len(streams) {
			continue
		}
		end := time.Duration(float64(pts+max(lasts, 0)) * base[i] * float64(time.Second))
		if old, ok := ends[streams[i]]; !ok || end > old {
			ends[streams[i]] = end
		}
	}
	return ends
}

// DecodePart decodes the picture and every sound of a moment of the file, or
// all of it when length is 0, and counts the engine's complaints. progress is
// told how far it is.
func (e Engine) DecodePart(ctx context.Context, root, rel string, streams []int, at, length, whole time.Duration, progress func(time.Duration)) (Decoded, error) {
	var before []string
	limit := inspectTime
	if length > 0 {
		before = []string{"-ss", clock(at), "-t", clock(length)}
	} else {
		// Slower than an eighth of real time, no machine plays it.
		limit = engineDeadline(max(whole, time.Hour) * 8)
	}
	after := []string{}
	for _, s := range streams {
		after = append(after, "-map", "0:"+strconv.Itoa(s))
	}
	after = append(after, "-f", "null", "-progress", "pipe:1", "-stats_period", "1", "-")
	w := &progressReader{told: progress}
	h, err := e.inspectTold(ctx, root, rel, before, after, w, limit, w.complained)
	if err != nil && (ctx.Err() != nil || h.Errors == 0) {
		return Decoded{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return Decoded{Heard: h, End: w.at, FirstAt: w.first}, nil
}

// progressReader follows -progress, and remembers where the first complaint came.
type progressReader struct {
	mu     sync.Mutex
	line   []byte
	at     time.Duration
	first  time.Duration
	marked bool
	told   func(time.Duration)
}

func (p *progressReader) Write(b []byte) (int, error) {
	for _, c := range b {
		if c != '\n' {
			if len(p.line) < 200 {
				p.line = append(p.line, c)
			}
			continue
		}
		if v, ok := bytes.CutPrefix(p.line, []byte("out_time_us=")); ok {
			if us, err := strconv.ParseInt(strings.TrimSpace(string(v)), 10, 64); err == nil && us > 0 {
				p.mu.Lock()
				p.at = time.Duration(us) * time.Microsecond
				at := p.at
				p.mu.Unlock()
				if p.told != nil {
					p.told(at)
				}
			}
		}
		p.line = p.line[:0]
	}
	return len(b), nil
}

func (p *progressReader) complained() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.marked {
		p.first, p.marked = p.at, true
	}
}

func clock(d time.Duration) string {
	return strconv.FormatFloat(max(d, 0).Seconds(), 'f', 3, 64)
}

func (e Engine) inspect(ctx context.Context, root, rel string, before, after []string, out io.Writer, limit time.Duration) (Heard, error) {
	return e.inspectTold(ctx, root, rel, before, after, out, limit, nil)
}

// inspectTold runs the engine on a file, at low priority and on two threads. It
// gives way to what is watched.
func (e Engine) inspectTold(ctx context.Context, root, rel string, before, after []string, out io.Writer, limit time.Duration, complained func()) (Heard, error) {
	if e.Path == "" {
		return Heard{}, transcoding.ErrStart
	}
	run, cancel := yield.Timeout(ctx, limit, yield.Held(ctx))
	defer cancel()
	head := append([]string{"-nostdin", "-hide_banner", "-nostats", "-loglevel", "error", "-max_alloc", maxPreviewAlloc, "-threads", "2"}, before...)
	cmd, closeInput, err := command(run, e.Path, transcoding.Spec{Root: root, RelPath: rel}, head, after)
	if err != nil {
		return Heard{}, fmt.Errorf("%w: %v", transcoding.ErrUnreadable, err)
	}
	defer closeInput()
	cmd.Env = environment()
	cmd.WaitDelay = stopGrace
	setProcessOptions(cmd)
	var stderr tail
	heard := &complaints{told: complained}
	cmd.Stdout, cmd.Stderr = out, io.MultiWriter(&stderr, heard)
	if err := cmd.Start(); err != nil {
		return Heard{}, fmt.Errorf("%w: %v", transcoding.ErrStart, err)
	}
	lowerPriority(cmd)
	defer giveWay(ctx, cmd)()
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return Heard{}, ctx.Err()
		}
		if run.Err() != nil {
			return heard.sum(), fmt.Errorf("%w: engine still running after %s", transcoding.ErrFailed, limit)
		}
		return heard.sum(), failure(err, cmd, &stderr, true)
	}
	return heard.sum(), nil
}

// harmless are complaints of sound files: a decoder that starts in the middle of
// a film misses the pictures before, and says so (measured, ADR 0072).
var harmless = regexp.MustCompile(`(?i)could not find ref with poc|duplicate poc|unref short failure|number of reference frames|co located pocs unavailable|reference picture missing during reorder|missing reference picture|first slice in a coded picture|illegal short term buffer state|error constructing the frame rps|skipping invalid undecodable nalu|last message repeated|timestamps are unset|non monoton|non-increasing dts|starting new cluster`)

var (
	engineAddress = regexp.MustCompile(` @ (0x)?[0-9a-fA-F]+`)
	enginePath    = regexp.MustCompile(`(file|fd|pipe):\S.*$|/dev/fd/\d+`)
)

// complaints counts the lines of an engine's error output.
type complaints struct {
	mu   sync.Mutex
	line []byte
	h    Heard
	told func()
}

func (c *complaints) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, x := range b {
		if x != '\n' && x != '\r' {
			if len(c.line) < 300 {
				c.line = append(c.line, x)
			}
			continue
		}
		c.end()
	}
	return len(b), nil
}

func (c *complaints) end() {
	s := strings.TrimSpace(string(c.line))
	c.line = c.line[:0]
	if s == "" || harmless.MatchString(s) {
		return
	}
	c.h.Errors++
	if c.h.First == "" {
		s = engineAddress.ReplaceAllString(s, "")
		c.h.First = enginePath.ReplaceAllString(s, "<file>")
	}
	if c.told != nil {
		c.told()
	}
}

func (c *complaints) sum() Heard {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.line) > 0 {
		c.end()
	}
	return c.h
}
