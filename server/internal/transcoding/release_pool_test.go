package transcoding

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// poolPace is paceEngine on two cards, like the laptop's RTX and iGPU, each
// holding places conversions at once.
type poolPace struct {
	*paceEngine
	rtx, igpu int
}

func (e poolPace) Hardware(ctx context.Context) Hardware { return e.Chains(ctx)[0].Hardware }
func (e poolPace) Chains(context.Context) []Chain {
	return []Chain{
		{Hardware: Hardware{Name: "rtx", MaxEncodes: e.rtx}, Kind: "nvidia", Label: "RTX"},
		{Hardware: Hardware{Name: "igpu", MaxEncodes: e.igpu}, Kind: "vaapi", Label: "iGPU", Integrated: true},
	}
}

// poolManager: a manager using both cards, its conversions released at lead
// ahead of their players.
func poolManager(t *testing.T, rtx, igpu int, speeds map[int]float64, lead time.Duration) (*Manager, *paceEngine) {
	t.Helper()
	saved, savedMem := releaseAhead, memAvailable
	releaseAhead, memAvailable = lead, func() int64 { return 0 }
	t.Cleanup(func() { releaseAhead, memAvailable = saved, savedMem })
	e := &paceEngine{speeds: speeds}
	m, err := NewManager(poolPace{e, rtx, igpu}, Options{Dir: filepath.Join(t.TempDir(), "t"), WatchEvery: 10 * time.Millisecond,
		Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { time.Sleep(50 * time.Millisecond) })
	t.Cleanup(m.Shutdown)
	p := DefaultPlacement()
	p.AllCards, p.Processor = true, false
	m.SetPlacement(p)
	m.Hardware() // the chains found
	return m, e
}

func pooledSpec(chain string, height int) Spec {
	return Spec{VideoIndex: 0, AudioIndex: -1, Chain: chain, Load: 1, Memory: 400 << 20,
		Encode: &VideoEncode{Width: height * 16 / 9, Height: height, Bitrate: 8e6, HWDecode: true, ToneMap: true, ToneFilter: true}}
}

// parts: the runs that continue a playlist.
func (e *paceEngine) parts() []Spec {
	var out []Spec
	for i := 0; i < e.count(); i++ {
		if r := e.run(i); r.spec.Part != nil {
			out = append(out, r.spec)
		}
	}
	return out
}

// A conversion stopped ahead, its own card taken meanwhile, goes on on the
// other card where it stopped: its segments numbered and timed on, across
// one discontinuity, the picture the same. A seek then stays on that card.
func TestPooledGoesOnOnTheOtherCard(t *testing.T) {
	m, e := poolManager(t, 1, 1, map[int]float64{1080: 20, 720: 1}, 2*time.Second)
	a := id.New()
	if i, err := m.StartFirst(context.Background(), a, []Spec{pooledSpec("rtx", 1080), pooledSpec("igpu", 1080)}); err != nil || i != 0 {
		t.Fatalf("start: %d %v", i, err)
	}
	m.Report(a, 0, false)
	first := e.run(0)
	until(t, "not stopped ahead", func() bool { in, _ := m.Info(a); return first.stopped.Load() && in.Produced > 0 && in.Speed == 0 })
	in, _ := m.Info(a)

	// Its place on the RTX is free: another takes it.
	if i, err := m.StartFirst(context.Background(), id.New(), []Spec{pooledSpec("rtx", 720)}); err != nil || i != 0 {
		t.Fatalf("on the RTX given back: %d %v", i, err)
	}

	m.Report(a, in.Produced-300*time.Millisecond, true)
	until(t, "not started again", func() bool { return len(e.parts()) > 0 })
	next := e.parts()[0]
	if next.Chain != "igpu" || next.Encode.Hardware != "igpu" || next.Encode.Height != 1080 || next.Encode.Bitrate != 8e6 {
		t.Fatalf("next part: %+v %+v", next, next.Encode)
	}
	if next.Seek != in.Produced || next.Part.N != 1 || time.Duration(next.Part.FirstSegment)*segEvery != next.Seek || next.Part.TimeOffset != next.Seek {
		t.Fatalf("next part: seek %v (stopped at %v), %+v", next.Seek, in.Produced, next.Part)
	}
	if in, _ := m.Info(a); in.Chain != "igpu" {
		t.Fatalf("info: %+v", in)
	}
	until(t, "the new part not in the playlist", func() bool {
		p, _ := m.File(a, PlaylistName)
		b, _ := os.ReadFile(p)
		return strings.Contains(string(b), `URI="init1.mp4"`)
	})
	p, _ := m.File(a, PlaylistName)
	b, _ := os.ReadFile(p)
	pl := string(b)
	if strings.Count(pl, "#EXT-X-DISCONTINUITY") != 1 {
		t.Fatalf("playlist:\n%s", pl)
	}
	seen := map[string]bool{}
	for _, l := range strings.Split(pl, "\n") {
		if strings.HasPrefix(l, "seg") {
			if seen[l] {
				t.Fatalf("%s twice:\n%s", l, pl)
			}
			seen[l] = true
		}
	}

	// A seek, planned for the RTX it started on, runs on the iGPU it went on to.
	seek := pooledSpec("rtx", 1080)
	seek.Seek = 30 * time.Second
	if err := m.Start(context.Background(), a, seek); err != nil {
		t.Fatalf("seek: %v", err)
	}
	if last := e.run(e.count() - 1); last.spec.Chain != "igpu" || last.spec.Encode.Hardware != "igpu" || last.spec.Seek != 30*time.Second {
		t.Fatalf("seek ran: %+v", last.spec)
	}
}

// A card that would make another picture is no place to go on: the
// conversion waits for its own.
func TestPooledKeepsThePicture(t *testing.T) {
	m, e := poolManager(t, 2, 1, map[int]float64{1080: 20, 540: 1}, 2*time.Second)
	a := id.New()
	if _, err := m.StartFirst(context.Background(), a, []Spec{pooledSpec("rtx", 1080), pooledSpec("igpu", 540)}); err != nil {
		t.Fatal(err)
	}
	m.Report(a, 0, false)
	first := e.run(0)
	until(t, "not stopped ahead", func() bool { return first.stopped.Load() })
	in, _ := m.Info(a)
	b := id.New()
	for _, sid := range []id.ID{b, id.New()} {
		if _, err := m.StartFirst(context.Background(), sid, []Spec{pooledSpec("rtx", 540)}); err != nil {
			t.Fatal(err)
		}
	}
	m.Report(a, in.Produced-300*time.Millisecond, true)
	time.Sleep(200 * time.Millisecond)
	if p := e.parts(); len(p) != 0 {
		t.Fatalf("went on elsewhere: %+v", p[0])
	}
	m.Stop(b)
	until(t, "not started again on its card", func() bool { return len(e.parts()) > 0 })
	if p := e.parts()[0]; p.Chain != "rtx" || p.Encode.Height != 1080 {
		t.Fatalf("next part: %+v", p)
	}
}

// Both cards full, a new playback is refused while none is far enough
// ahead, then takes the place one lends, whichever card it is on.
func TestPooledLendsOnEitherCard(t *testing.T) {
	m, e := poolManager(t, 1, 1, map[int]float64{1080: 1.2, 720: 1}, 4*time.Second)
	a := id.New()
	if _, err := m.StartFirst(context.Background(), a, []Spec{pooledSpec("rtx", 1080), pooledSpec("igpu", 1080)}); err != nil {
		t.Fatal(err)
	}
	m.Report(a, 0, false)
	if _, err := m.StartFirst(context.Background(), id.New(), []Spec{pooledSpec("igpu", 720)}); err != nil {
		t.Fatal(err)
	}
	both := []Spec{pooledSpec("igpu", 1080), pooledSpec("rtx", 1080)}
	until(t, "no progress", func() bool { in, _ := m.Info(a); return in.Produced >= time.Second })
	if _, err := m.StartFirst(context.Background(), id.New(), both); !errors.Is(err, ErrBusy) {
		t.Fatalf("lent too soon: %v", err)
	}
	until(t, "no progress", func() bool { in, _ := m.Info(a); return in.Produced >= 3*time.Second })
	i, err := m.StartFirst(context.Background(), id.New(), both)
	if err != nil || i != 1 {
		t.Fatalf("not lent on the RTX: %d %v", i, err)
	}
	if !e.run(0).stopped.Load() {
		t.Fatal("the lender still runs beside the new one")
	}
}

// Working or stopped ahead, the cards' playbacks are half as many again as
// their places together; those only one card does, half as many again as
// its own; and a new one comes after one waiting for a card it could take.
func TestPooledShare(t *testing.T) {
	m, _ := poolManager(t, 2, 2, map[int]float64{1080: 1}, 10*time.Minute)
	t.Cleanup(func() {
		m.mu.Lock()
		clear(m.sessions)
		m.mu.Unlock()
	})
	both := alternatives([]Spec{pooledSpec("rtx", 1080), pooledSpec("igpu", 1080)}, 0)
	igpuOnly := alternatives([]Spec{pooledSpec("igpu", 1080)}, 0)
	add := func(chain string, alts []chainPlan, parked bool) *entry {
		e := &entry{encode: true, releasable: true, chain: chain, load: 1, alts: alts, parked: parked, released: parked}
		m.mu.Lock()
		m.sessions[id.New()] = e
		m.mu.Unlock()
		return e
	}
	full := func(chain string, alts []chainPlan) bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.poolFull(pooledSpec(chain, 1080), alts)
	}
	add("rtx", both, false)
	add("rtx", both, true)
	add("igpu", igpuOnly, false)
	add("igpu", igpuOnly, true)
	add("igpu", igpuOnly, true)
	if full("rtx", both) {
		t.Fatal("a sixth on four places")
	}
	if !full("igpu", igpuOnly) {
		t.Fatal("a fourth on the iGPU alone, of two places")
	}
	w := add("rtx", both, true)
	if !full("rtx", both) {
		t.Fatal("a seventh on four places")
	}
	m.mu.Lock()
	delete(m.sessions, func() id.ID {
		for k, v := range m.sessions {
			if v == w {
				return k
			}
		}
		return id.ID{}
	}())
	m.mu.Unlock()
	add("rtx", alternatives([]Spec{pooledSpec("rtx", 1080)}, 0), true).due = true
	if !full("rtx", both) {
		t.Fatal("before one waiting for the RTX")
	}
}

// Only the cards giving the same picture are alternatives, the own first.
func TestAlternativesKeepThePicture(t *testing.T) {
	hybrid := pooledSpec("rtx", 1080)
	hybrid.Hybrid = true
	hdr := pooledSpec("rtx", 1080)
	hdr.Encode.KeepHDR = true
	got := alternatives([]Spec{pooledSpec("igpu", 1080), hdr, pooledSpec("igpu", 720), hybrid, pooledSpec("rtx", 1080)}, 0)
	if len(got) != 2 || got[0].chain != "igpu" || got[1].chain != "rtx" {
		t.Fatalf("%+v", got)
	}
	if a := alternatives([]Spec{hybrid}, 0); a != nil {
		t.Fatalf("hybrid: %+v", a)
	}
}

// The card giving the best picture full, a place lent there comes before
// another card's lesser picture.
func TestPooledLendsBeforeALesserPicture(t *testing.T) {
	m, e := poolManager(t, 1, 1, map[int]float64{1080: 1.2}, 4*time.Second)
	a := id.New()
	if _, err := m.StartFirst(context.Background(), a, []Spec{pooledSpec("rtx", 1080)}); err != nil {
		t.Fatal(err)
	}
	m.Report(a, 0, false)
	lesser := pooledSpec("igpu", 1080)
	lesser.Encode.ToneDynamic = false
	best := pooledSpec("rtx", 1080)
	best.Encode.ToneDynamic = true
	until(t, "no progress", func() bool { in, _ := m.Info(a); return in.Produced >= 3*time.Second })
	i, err := m.StartFirst(context.Background(), id.New(), []Spec{best, lesser})
	if err != nil || i != 0 {
		t.Fatalf("took %d: %v", i, err)
	}
	if !e.run(0).stopped.Load() {
		t.Fatal("not lent")
	}
}

// A conversion toned on its card does not go on on a card that would tone it
// on the processor.
func TestPooledKeepsTheTonesOnACard(t *testing.T) {
	m, _ := poolManager(t, 1, 1, map[int]float64{1080: 1}, time.Hour)
	m.Hardware()
	for _, c := range m.chains {
		if c.Hardware.Name == "rtx" {
			c.Hardware.ToneFilterCUDA = true
		}
	}
	spec := pooledSpec("rtx", 1080)
	spec.Encode.SoftToneMap = true
	enc := *spec.Encode
	applyHardware(&enc, m.chains[0].Hardware)
	spec.Encode = &enc
	if !enc.CardTones {
		t.Fatal("the RTX tones on its card")
	}
	plan := alternatives([]Spec{pooledSpec("igpu", 1080)}, 0)[0]
	plan.enc.SoftToneMap = true
	if _, ok := m.onto(spec, plan); ok {
		t.Fatal("moved to the processor's tones")
	}
	m.chains[1].Hardware.ToneFilterVulkan = true
	if s, ok := m.onto(spec, plan); !ok || !s.Encode.CardTones || s.Chain != "igpu" {
		t.Fatalf("not moved to the iGPU's tones: %v %+v", ok, s.Encode)
	}
}
