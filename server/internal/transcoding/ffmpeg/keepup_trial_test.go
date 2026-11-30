package ffmpeg

// The "never pause" trial: a real conversion through the Manager, as a
// session would run it, and a player that plays the playlist at real time
// and waits where it ends. Skipped unless KEEPUP_CLIP is set:
//
//   go test -c -o keepup.test ./internal/transcoding/ffmpeg
//   KEEPUP_CLIP=/path/film.mkv KEEPUP_FFMPEG=… KEEPUP_FFPROBE=… [KEEPUP=1] [KEEPUP_HEIGHT=1080] \
//     [KEEPUP_SECONDS=150] [KEEPUP_RESUME=2] [KEEPUP_NOCAP=1] [KEEPUP_MAXBITRATE=bps] ./keepup.test -test.run TestKeepUpTrial -test.v
//
// KEEPUP=1 turns the setting on. Each line: what the player saw (waits, their
// length), the size the run went to and when, and the production speed
// measured by 10 s of wall time.

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
	m, err := transcoding.NewManager(e, transcoding.Options{Dir: work, Logger: slog.New(slog.NewTextHandler(os.Stdout, nil))})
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
	)
	total := a.Duration
	start := time.Now()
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
