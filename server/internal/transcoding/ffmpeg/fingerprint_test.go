package ffmpeg

import (
	"context"
	"fmt"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
)

// Two files that share a real piece of sound, at different places, re-encoded.
func TestFingerprintsFindARealSharedSound(t *testing.T) {
	ff, _ := tools(t)
	// A tune that moves: a fingerprint follows pitch, and noise has none.
	tune := func(seconds int, a, b, c float64) string {
		return fmt.Sprintf("aevalsrc=exprs='0.4*sin(2*PI*(%v+150*sin(%v*t))*t)+0.3*sin(2*PI*(%v+90*sin(%v*t))*t)':d=%d:s=44100", a, b, a*1.5, c, seconds)
	}
	shared := tune(40, 311, 0.73, 1.31)
	a := gen(t, ff, "a.mkv", "-f", "lavfi", "-i", tune(20, 220, 1.1, 0.41), "-f", "lavfi", "-i", shared, "-f", "lavfi", "-i", tune(30, 523, 0.57, 1.9),
		"-filter_complex", "[0][1][2]concat=n=3:v=0:a=1", "-c:a", "aac", "-b:a", "128k")
	b := gen(t, ff, "b.mkv", "-f", "lavfi", "-i", tune(5, 440, 1.7, 0.29), "-f", "lavfi", "-i", shared, "-f", "lavfi", "-i", tune(30, 175, 0.83, 2.3),
		"-filter_complex", "[0][1][2]concat=n=3:v=0:a=1", "-c:a", "ac3", "-b:a", "192k")
	e := Engine{Path: ff}
	ctx := context.Background()
	pa, err := e.AudioFingerprint(ctx, a, "a.mkv", 0, 0, 90*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := e.AudioFingerprint(ctx, b, "b.mkv", 0, 0, 75*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	// One value about every 0.124 s, less the few seconds it takes to start.
	if want := int(90 * time.Second / catalog.FingerprintStep); len(pa) < want-40 || len(pa) > want {
		t.Fatalf("%d values, want about %d", len(pa), want)
	}
	r, ok := catalog.FindCommon(pa, pb)
	if !ok {
		t.Fatal("no common part")
	}
	at := func(n int) time.Duration { return time.Duration(n) * catalog.FingerprintStep }
	t.Logf("common: %v at %v and %v", at(r.Length), at(r.StartA), at(r.StartB))
	if at(r.Length) < 30*time.Second || at(r.Length) > 45*time.Second {
		t.Errorf("length: %v", at(r.Length))
	}
	if d := at(r.StartA) - at(r.StartB); d < 13*time.Second || d > 17*time.Second {
		t.Errorf("offset: %v", d)
	}
	// From a later point, the part is read where asked.
	tail, err := e.AudioFingerprint(ctx, a, "a.mkv", 0, 60*time.Second, 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if want := int(20 * time.Second / catalog.FingerprintStep); len(tail) < want-40 || len(tail) > want {
		t.Fatalf("part: %d values, want about %d", len(tail), want)
	}
}
