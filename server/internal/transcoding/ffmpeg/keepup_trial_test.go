package ffmpeg

// The "never pause" trial: a real conversion through the Manager, as a
// session would run it, and a player that plays the playlist at real time
// and waits where it ends. Skipped unless KEEPUP_CLIP is set:
//
//   go test -c -o keepup.test ./internal/transcoding/ffmpeg
//   KEEPUP_CLIP=/path/film.mkv KEEPUP_FFMPEG=… KEEPUP_FFPROBE=… [KEEPUP=1] [KEEPUP_HEIGHT=1080] \
//     [KEEPUP_CPU=1] [KEEPUP_COMPETE_AT=12] [KEEPUP_SECONDS=150] [KEEPUP_RESUME=2] [KEEPUP_NOCAP=1] [KEEPUP_MAXBITRATE=bps] [KEEPUP_RESTART=1] \
//     ./keepup.test -test.run TestKeepUpTrial -test.v
//
// KEEPUP_COMPETE_AT=s: from s seconds of playback on, a competing x264 (a
// 1080p test picture, superfast, 2 threads) runs on the same processors as
// the trial until its end: the same moment in every pass, whatever the
// detection took. KEEPUP=1 turns the setting on. KEEPUP_RESTART=1: the run is restarted at a
// lower size even with an FFmpeg that can lower it in place (patches 0090,
// 0091), to compare both. At each decision, the time until 6 s of film more
// than was listed then are ready. Each line: what the player saw (waits, their
// length), the size the run went to and when, and the production speed
// measured by 10 s of wall time.

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/mediaanalysis/ffprobe"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/transcoding"
)

func TestKeepUpTrial(t *testing.T) {
	clip := os.Getenv("KEEPUP_CLIP")
	if clip == "" {
		t.Skip("KEEPUP_CLIP not set")
	}
	ctx := context.Background()
	e := Engine{Path: os.Getenv("KEEPUP_FFMPEG")}
	dir, rel := filepath.Dir(clip), filepath.Base(clip)
	root, err := storage.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ffprobe.New(ctx, os.Getenv("KEEPUP_FFPROBE")).Probe(ctx, root, rel)
	if err != nil {
		t.Fatal(err)
	}
	height := envInt("KEEPUP_HEIGHT", 1080)
	seconds := envInt("KEEPUP_SECONDS", 150)
	resume := time.Duration(envInt("KEEPUP_RESUME", 2)) * time.Second

	work := t.TempDir()
	if ms := envInt("KEEPUP_MARGIN_MS", 0); ms > 0 {
		resizeMargin = time.Duration(ms) * time.Millisecond
	}
	var engine transcoding.Engine = trialEngine{e, os.Getenv("KEEPUP_RESTART") == "1", os.Getenv("KEEPUP_CPU") == "1"}
	sw := &switchClock{}
	m, err := transcoding.NewManager(engine, transcoding.Options{Dir: work, Logger: slog.New(switchHook{slog.NewTextHandler(os.Stdout, nil), sw})})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	hw := m.Hardware()
	if os.Getenv("KEEPUP_NOCAP") == "1" {
		// As a server whose start-up timing was too hopeful, or that is busy
		// since: the planned size is beyond what the processor holds.
		hw.MaxHeight = 0
	}
	plan := playback.Decide(playback.Input{Container: a.Container, BitRate: a.BitRate, Streams: a.Streams,
		Client: playback.ClientCaps{Profile: "web-chromium@1", MaxBitrate: int64(envInt("KEEPUP_MAXBITRATE", 0))}, MaxHeight: height, MaxHeightSource: "quality",
		AllowExperimental: true, CanConvert: true, CanEncodeVideo: true, Hardware: hw})
	spec := bancSpec(plan, dir, rel)
	if spec.Encode == nil {
		t.Fatalf("not converted: %s", reasons(plan))
	}
	var rungs []transcoding.Rung
	for _, tr := range plan.Tracks {
		if tr.Kind == "video" {
			rungs = tr.KeepUp
		}
	}
	if os.Getenv("KEEPUP") == "1" {
		spec.KeepUp = &transcoding.KeepUp{Rungs: rungs}
	}
	fmt.Printf("TRIAL %s %dx%d faster=%d keep_up=%v rungs=%v %s\n", rel, spec.Encode.Width, spec.Encode.Height, spec.Encode.Faster, spec.KeepUp != nil, rungs, reasons(plan))

	sid := id.New()
	t0 := time.Now()
	if err := m.Start(ctx, sid, spec); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("TRIAL first segment after %.2f s\n", time.Since(t0).Seconds())

	// The player: from the first segment, real time; waits where the playlist
	// ends, and goes on once `resume` more is there (or the end).
	var (
		pos, waited, longest time.Duration
		waits                int
		waiting              bool
		waitFrom             time.Time
		lowered              int
		lastProduced         time.Duration
		lastSample           = time.Now()
		switches             []pendingSwitch
	)
	total := a.Duration
	start := time.Now()
	if at := envInt("KEEPUP_COMPETE_AT", 0); at > 0 {
		cctx, stop := context.WithCancel(ctx)
		defer stop()
		time.AfterFunc(time.Duration(at)*time.Second, func() {
			c := exec.CommandContext(cctx, e.Path, "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=1920x1080:r=24",
				"-c:v", "libx264", "-preset", "superfast", "-threads", "2", "-f", "null", "-")
			if c.Start() == nil {
				fmt.Printf("TRIAL   competing x264 from %d s of playback\n", at)
				go c.Wait() //nolint:errcheck
			}
		})
	}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	prev := time.Now()
	for range tick.C {
		now := time.Now()
		dt := now.Sub(prev)
		prev = now
		avail, ended := playlistMedia(m, sid)
		if waiting {
			if avail >= pos+resume || ended {
				waiting = false
				d := now.Sub(waitFrom)
				waited += d
				longest = max(longest, d)
				fmt.Printf("TRIAL   wait %d ended at %.1f s of film, %.2f s long\n", waits, pos.Seconds(), d.Seconds())
			}
		} else if pos+dt <= avail {
			pos += dt
		} else {
			pos = avail
			if !ended {
				waiting, waitFrom = true, now
				waits++
				fmt.Printf("TRIAL   wait %d at %.1f s of film (%.1f s of playback)\n", waits, pos.Seconds(), now.Sub(start).Seconds())
			}
		}
		m.Report(sid, pos, !waiting)
		if at, ok := sw.take(); ok {
			switches = append(switches, pendingSwitch{at: at, target: avail + 6*time.Second})
			fmt.Printf("TRIAL   decision at %.1f s of playback, %.1f s of film listed\n", at.Sub(start).Seconds(), avail.Seconds())
		}
		for i := range switches {
			if s := &switches[i]; !s.done && avail >= s.target {
				s.done = true
				fmt.Printf("TRIAL   switch: 6 s of film past the decision ready %.2f s after it\n", now.Sub(s.at).Seconds())
			}
		}
		in, _ := m.Info(sid)
		if in.LoweredHeight != lowered {
			lowered = in.LoweredHeight
			fmt.Printf("TRIAL   lowered to %dx%d at %.1f s of film, %.1f s of playback\n", in.LoweredWidth, in.LoweredHeight, pos.Seconds(), now.Sub(start).Seconds())
		}
		if now.Sub(lastSample) >= 10*time.Second {
			fmt.Printf("TRIAL   speed %.2fx over the last %.0f s (produced %.1f s, played %.1f s)\n",
				(in.Produced-lastProduced).Seconds()/now.Sub(lastSample).Seconds(), now.Sub(lastSample).Seconds(), in.Produced.Seconds(), pos.Seconds())
			lastProduced, lastSample = in.Produced, now
		}
		if (ended && pos >= avail) || pos >= total || now.Sub(start) > time.Duration(seconds)*time.Second {
			break
		}
	}
	if waiting {
		d := time.Since(waitFrom)
		waited += d
		longest = max(longest, d)
	}
	fmt.Printf("RESULT %s keep_up=%v played %.1f s of film in %.1f s: %d waits, %.1f s in all, longest %.1f s, final size %d\n",
		rel, spec.KeepUp != nil, pos.Seconds(), time.Since(start).Seconds(), waits, waited.Seconds(), longest.Seconds(), lowered)
	if p, ok := m.File(sid, transcoding.PlaylistName); ok {
		if b, err := os.ReadFile(p); err == nil && os.Getenv("KEEPUP_PLAYLIST") == "1" {
			fmt.Println(string(b))
		}
	}
}

// trialEngine: this FFmpeg, as if it could not lower a run's size in place
// (restart, KEEPUP_RESTART=1: "never pause" then restarts the run, as before
// 0090), or without its cards (cpu, KEEPUP_CPU=1: the processor's chain
// alone, where they cannot be hidden from the account running the trial).
type trialEngine struct {
	Engine
	restart, cpu bool
}

func (e trialEngine) Hardware(ctx context.Context) transcoding.Hardware {
	return e.Chains(ctx)[0].Hardware
}

func (e trialEngine) Chains(ctx context.Context) []transcoding.Chain {
	c := e.Engine.Chains(ctx)
	if e.cpu {
		c = []transcoding.Chain{{Hardware: e.Processor(ctx), Kind: transcoding.ChainProcessor}}
	}
	for i := range c {
		if e.restart {
			c[i].Hardware.ResizeInRun = false
		}
	}
	return c
}

// switchClock notes when the Manager decides to lower the size (its log).
type switchClock struct {
	mu sync.Mutex
	at []time.Time
}

func (c *switchClock) take() (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.at) == 0 {
		return time.Time{}, false
	}
	t := c.at[0]
	c.at = c.at[1:]
	return t, true
}

type pendingSwitch struct {
	at     time.Time
	target time.Duration
	done   bool
}

type switchHook struct {
	slog.Handler
	c *switchClock
}

func (h switchHook) Handle(ctx context.Context, r slog.Record) error {
	if strings.Contains(r.Message, "does not keep up, lower size") {
		h.c.mu.Lock()
		h.c.at = append(h.c.at, time.Now())
		h.c.mu.Unlock()
	}
	return h.Handler.Handle(ctx, r)
}

func (h switchHook) WithAttrs(a []slog.Attr) slog.Handler {
	return switchHook{h.Handler.WithAttrs(a), h.c}
}
func (h switchHook) WithGroup(n string) slog.Handler { return switchHook{h.Handler.WithGroup(n), h.c} }

// playlistMedia is the media time the session's playlist holds, and whether it is whole.
func playlistMedia(m *transcoding.Manager, sid id.ID) (time.Duration, bool) {
	p, ok := m.File(sid, transcoding.PlaylistName)
	if !ok {
		return 0, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return 0, false
	}
	var d time.Duration
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "#EXTINF:"); ok {
			v, _, _ = strings.Cut(v, ",")
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				d += time.Duration(f * float64(time.Second))
			}
		}
	}
	return d, strings.Contains(string(b), "#EXT-X-ENDLIST")
}

func envInt(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n > 0 {
		return n
	}
	return def
}
