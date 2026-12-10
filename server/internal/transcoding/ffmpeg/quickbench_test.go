package ffmpeg

// The quick bench on a real machine (ADR 0062 § 4), the server's own code
// from end to end. Skipped unless BANC_RAPIDE_FFMPEG is set:
//
//   go test -c -o rapide.test ./internal/transcoding/ffmpeg
//   BANC_RAPIDE_FFMPEG=/path/to/ffmpeg ./rapide.test -test.run TestQuickBench -test.v -test.timeout 30m
//
// To check it against films, BANC_RAPIDE_FILM4K and BANC_RAPIDE_FILM1080 name
// a 4K HDR10 HEVC film and a 1080p H.264 one: the bench then runs on their
// first video stream, BANC_RAPIDE_DEBUT seconds in (600 by default),
// BANC_RAPIDE_DUREE long (240), each step timing BANC_RAPIDE_FENETRE
// seconds (20) rather than 3. FFmpeg then reads at 1.5 times real time past
// its first minute, as for a viewer.
//
// It prints the fingerprint, how long each part took, the bench as JSON and
// each mode's estimate.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"testing"
	"time"

	"protoflix/server/internal/playback"
	"protoflix/server/internal/transcoding"
)

// filmBench is the engine with films for samples.
type filmBench struct {
	Engine
	films      map[string]string // by source name
	from, span string
}

func (f filmBench) BenchSamples(ctx context.Context, dir string, _ []transcoding.Chain, sources []transcoding.BenchSource) (map[string]string, error) {
	out := map[string]string{}
	for _, s := range sources {
		film, ok := f.films[s.Name]
		if !ok {
			continue
		}
		name := s.Name + ".mkv"
		if err := f.selfTestIn(ctx, dir, []string{"-ss", f.from, "-i", film, "-map", "0:v:0", "-c", "copy", "-t", f.span}, "-y", name); err != nil {
			return nil, err
		}
		out[s.Name] = name
	}
	return out, nil
}

func TestQuickBench(t *testing.T) {
	path := os.Getenv("BANC_RAPIDE_FFMPEG")
	if path == "" {
		t.Skip("BANC_RAPIDE_FFMPEG not set")
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	var engine transcoding.Engine = Engine{Path: path}
	o := transcoding.Options{Dir: t.TempDir(), Logger: log}
	if f4, f10 := os.Getenv("BANC_RAPIDE_FILM4K"), os.Getenv("BANC_RAPIDE_FILM1080"); f4 != "" || f10 != "" {
		films := map[string]string{}
		if f4 != "" {
			films[transcoding.Bench4K.Name] = f4
		}
		if f10 != "" {
			films[transcoding.Bench1080.Name] = f10
		}
		engine = filmBench{Engine: Engine{Path: path}, films: films,
			from: cmp.Or(os.Getenv("BANC_RAPIDE_DEBUT"), "600"), span: cmp.Or(os.Getenv("BANC_RAPIDE_DUREE"), "240")}
		w, _ := strconv.Atoi(cmp.Or(os.Getenv("BANC_RAPIDE_FENETRE"), "20"))
		o.BenchWindow = time.Duration(w) * time.Second
		fmt.Printf("FILMS %v from %s s, window %v\n", films, cmp.Or(os.Getenv("BANC_RAPIDE_DEBUT"), "600"), o.BenchWindow)
	}
	start := time.Now()
	m, err := transcoding.NewManager(engine, o)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	m.SetBenchPlanner(playback.BenchPlan)
	m.Hardware()
	fmt.Printf("DETECTION %.1f s\n", time.Since(start).Seconds())
	fmt.Printf("FINGERPRINT %s\n", m.Fingerprint())
	start = time.Now()
	b, err := m.RunBench(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("BENCH %.1f s\n", time.Since(start).Seconds())
	out, _ := json.MarshalIndent(b, "", "  ")
	fmt.Println(string(out))
	m.SetBench(b)
	chains := m.Chains()
	for _, mode := range transcoding.Modes {
		p := transcoding.Preset(mode, chains, b)
		e, _ := json.Marshal(m.Estimate(p))
		fmt.Printf("ESTIMATE %s %s\n", mode, e)
	}
}
