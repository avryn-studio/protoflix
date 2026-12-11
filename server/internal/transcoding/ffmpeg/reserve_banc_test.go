package ffmpeg

// Seeks with and without a reserve, through Engine.Start as the manager calls
// it: the time from Start to the first segment and the playlist written.
// Skipped unless RESERVE_CLIPS is set:
//
//   go test -c -o reserve.test ./internal/transcoding/ffmpeg
//   RESERVE_CLIPS=dir RESERVE_FFMPEG=… RESERVE_FFPROBE=… [RESERVE_RUNS=3] ./reserve.test -test.run TestReserveSeeks -test.v
//
// RESERVE_LAUNCHER=…/protoflix-engine confines the engines as the server does
// (Landlock, seccomp); with RESERVE_SERVICE=1 too, they start through a media
// service run here (same account).
//
// Each line: clip, position, then the seek relaunched and on a reserve, and
// whether their first segments are the same bytes.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"protoflix/server/internal/mediaanalysis/ffprobe"
	"protoflix/server/internal/platform/mediaexec"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/transcoding"
)

func TestReserveSeeks(t *testing.T) {
	clips := os.Getenv("RESERVE_CLIPS")
	if clips == "" {
		t.Skip("RESERVE_CLIPS not set")
	}
	ctx := context.Background()
	e := Engine{Path: os.Getenv("RESERVE_FFMPEG")}
	prober := ffprobe.New(ctx, os.Getenv("RESERVE_FFPROBE"))
	root, err := storage.OpenRoot(clips)
	if err != nil {
		t.Fatal(err)
	}
	mode := "unconfined"
	if l := os.Getenv("RESERVE_LAUNCHER"); l != "" {
		if err := mediaexec.Configure(l); err != nil {
			t.Fatal(err)
		}
		mode = "confined"
		if os.Getenv("RESERVE_SERVICE") == "1" {
			reserveTestService(t, e.Path, os.Getenv("RESERVE_FFPROBE"))
			mode = "media service"
		}
	}
	fmt.Printf("MODE %s\n", mode)
	hw := e.Hardware(ctx)
	if hw.Name != hardwareNVIDIA {
		t.Skipf("no Nvidia card here (%q)", hw.Name)
	}
	work := t.TempDir()
	runs, _ := strconv.Atoi(os.Getenv("RESERVE_RUNS"))
	runs = max(runs, 3)
	names, _ := filepath.Glob(filepath.Join(clips, "*.mkv"))
	slices.Sort(names)
	rs := reservesFor(e.Path)
	gen := 0
	// mode: "cold", no other process on the card; "warm", a reserve there but
	// not used (the driver kept open); "reserve", the seek on it.
	seek := func(spec transcoding.Spec, mode string) (time.Duration, []byte) {
		gen++
		dir := filepath.Join(work, "s", strconv.Itoa(gen))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		rs.mu.Lock()
		rs.refused = false
		old := rs.spare
		if mode == "cold" {
			rs.spare = nil
		}
		rs.mu.Unlock()
		if mode == "cold" {
			if old != nil {
				old.discard()
			}
			rs.mu.Lock()
			rs.refused = true
			rs.mu.Unlock()
		} else {
			rs.refill(e.Path, work)
			rs.mu.Lock()
			r := rs.spare
			rs.refused = mode == "warm"
			rs.mu.Unlock()
			if r == nil {
				t.Fatal("no reserve")
			}
			<-r.ready
			if !r.ok {
				t.Fatal("the reserve did not open its card (an FFmpeg without 0102?)")
			}
		}
		time.Sleep(time.Second)
		start := time.Now()
		run, err := e.Start(ctx, spec, dir)
		if err != nil {
			t.Fatal(err)
		}
		var took time.Duration
		for {
			if m, _ := filepath.Glob(filepath.Join(dir, "seg*.m4s")); len(m) > 0 {
				if _, err := os.Stat(filepath.Join(dir, transcoding.PlaylistName)); err == nil {
					took = time.Since(start)
					break
				}
			}
			select {
			case <-run.Done():
				t.Fatalf("ended before its first segment: %v", run.Err())
			case <-time.After(5 * time.Millisecond):
			}
		}
		run.Stop()
		<-run.Done()
		first, _ := filepath.Glob(filepath.Join(dir, "seg*.m4s"))
		slices.Sort(first)
		b, _ := os.ReadFile(first[0])
		return took, b
	}
	for _, name := range names {
		rel := filepath.Base(name)
		a, err := prober.Probe(ctx, root, rel)
		if err != nil {
			t.Fatal(err)
		}
		plan := playback.Decide(playback.Input{Container: a.Container, BitRate: a.BitRate, Streams: a.Streams,
			Client: playback.ClientCaps{Profile: "web-chromium@1"}, MaxHeight: 1080, MaxHeightSource: "quality",
			AllowExperimental: true, CanConvert: true, CanEncodeVideo: true, Hardware: hw})
		spec := bancSpec(plan, clips, rel)
		if spec.Encode == nil {
			continue
		}
		enc := *spec.Encode
		enc.Hardware = hw.Name
		enc.CardTones = hw.ToneFilterCUDA || hw.ToneFilterVulkan
		enc.CardTonesDoVi = hw.CardToneDoVi
		spec.Encode = &enc
		seek(spec, "cold") // the card awake, the file read once
		seek(spec, "reserve")
		secs := a.Duration.Seconds()
		for i := 0; i < runs; i++ {
			spec.Seek = time.Duration((0.2 + 0.6*float64(i)/float64(max(runs-1, 1))) * secs * float64(time.Second))
			cold, cb := seek(spec, "cold")
			warm, wb := seek(spec, "warm")
			res, rb := seek(spec, "reserve")
			fmt.Printf("SEEK %-30s %6.1f s  cold %4d ms  driver kept open %4d ms  reserve %4d ms  same first segment: %v\n",
				rel, spec.Seek.Seconds(), cold.Milliseconds(), warm.Milliseconds(), res.Milliseconds(), bytes.Equal(cb, rb) && bytes.Equal(cb, wb))
		}
	}
	rs.mu.Lock()
	r := rs.spare
	rs.spare, rs.refused = nil, true
	rs.mu.Unlock()
	if r != nil {
		r.discard()
	}
}
