package transcoding

import (
	"context"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// sleepyEngine is an engine whose card sleeps: it counts the wakes.
type sleepyEngine struct{ woken chan string }

func (sleepyEngine) Start(context.Context, Spec, string) (Run, error) { return nil, ErrStart }
func (sleepyEngine) SelfTest(context.Context) error                   { return nil }
func (sleepyEngine) Hardware(context.Context) Hardware                { return Hardware{Name: "nvidia"} }
func (s sleepyEngine) Wake(_ context.Context, hw string)              { s.woken <- hw }

// A wake runs in the background, at most once per wakeEvery; nothing without
// hardware.
func TestWakeOncePerPeriod(t *testing.T) {
	woken := make(chan string, 4)
	m, err := NewManager(sleepyEngine{woken: woken}, Options{Dir: t.TempDir(), Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	got := func(want bool, what string) {
		t.Helper()
		select {
		case hw := <-woken:
			if !want || hw != "nvidia" {
				t.Fatalf("%s: woke %q", what, hw)
			}
		case <-time.After(map[bool]time.Duration{true: 5 * time.Second, false: 100 * time.Millisecond}[want]):
			if want {
				t.Fatalf("%s: not woken", what)
			}
		}
	}
	m.Hardware() // waits for the detection, which skips wakes (the card is awake)
	m.Wake()
	m.Wake()
	got(true, "first")
	got(false, "second within wakeEvery")
	m.woken.Store(time.Now().Add(-wakeEvery).UnixNano())
	m.Wake()
	got(true, "after wakeEvery")
	m.hardware.Name = ""
	m.woken.Store(0)
	m.Wake()
	got(false, "without hardware")
}

// recordingEngine keeps the specs it is asked to start, and starts none.
type recordingEngine struct {
	hw    Hardware
	specs *[]Spec
}

func (r recordingEngine) Start(_ context.Context, s Spec, _ string) (Run, error) {
	*r.specs = append(*r.specs, s)
	return nil, ErrUnreadable
}
func (recordingEngine) SelfTest(context.Context) error      { return nil }
func (r recordingEngine) Hardware(context.Context) Hardware { return r.hw }

// A card whose HEVC is right only at heights that are multiples of 16 gets
// them, rounded down; H.264 and other cards keep the height asked for.
func TestHEVCHeightRoundedTo16(t *testing.T) {
	for _, c := range []struct {
		name   string
		hw     Hardware
		enc    VideoEncode
		height int
	}{
		{"hevc", Hardware{Name: "vaapi:x", HEVCHeight16: true}, VideoEncode{Height: 802, HEVC: true}, 800},
		{"hdr kept", Hardware{Name: "vaapi:x", HEVCHeight16: true}, VideoEncode{Height: 1080, HEVC: true, KeepHDR: true}, 1072},
		{"h264", Hardware{Name: "vaapi:x", HEVCHeight16: true}, VideoEncode{Height: 802}, 802},
		{"other card", Hardware{Name: "nvidia"}, VideoEncode{Height: 802, HEVC: true}, 802},
	} {
		var specs []Spec
		m, err := NewManager(recordingEngine{hw: c.hw, specs: &specs}, Options{Dir: t.TempDir(), Free: func(string) (int64, bool) { return 1 << 40, true }})
		if err != nil {
			t.Fatal(err)
		}
		enc := c.enc
		_ = m.Start(context.Background(), id.New(), Spec{VideoIndex: 0, AudioIndex: -1, Encode: &enc})
		m.Shutdown()
		if len(specs) == 0 || specs[0].Encode.Height != c.height {
			t.Errorf("%s: %+v", c.name, specs)
		}
	}
}
