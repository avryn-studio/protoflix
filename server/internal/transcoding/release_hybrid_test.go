package transcoding

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// hybridPace is paceEngine on a card that takes hybrid conversions, like the
// GTX 1080 (one NVDEC, eight NVENC sessions), and an iGPU beside it.
type hybridPace struct {
	*paceEngine
	card int
}

func (e hybridPace) Hardware(ctx context.Context) Hardware { return e.Chains(ctx)[0].Hardware }
func (e hybridPace) Chains(context.Context) []Chain {
	return []Chain{
		{Hardware: Hardware{Name: "gtx", MaxEncodes: e.card, HybridDecode: true}, Kind: "nvidia", Label: "GTX"},
		{Hardware: Hardware{Name: "igpu", MaxEncodes: 1}, Kind: "vaapi", Label: "iGPU", Integrated: true},
	}
}

func hybridManager(t *testing.T, card int, speeds map[int]float64, lead time.Duration) (*Manager, *paceEngine) {
	t.Helper()
	saved, savedMem := releaseAhead, memAvailable
	releaseAhead, memAvailable = lead, func() int64 { return 0 }
	t.Cleanup(func() { releaseAhead, memAvailable = saved, savedMem })
	e := &paceEngine{speeds: speeds}
	m, err := NewManager(hybridPace{e, card}, Options{Dir: filepath.Join(t.TempDir(), "t"), WatchEvery: 10 * time.Millisecond, Hybrid: true,
		Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { time.Sleep(50 * time.Millisecond) })
	t.Cleanup(m.Shutdown)
	p := DefaultPlacement()
	p.AllCards, p.Processor = true, false
	m.SetPlacement(p)
	m.Hardware()
	return m, e
}

// hybridOf is what playback places beside a card's plan: the same picture,
// decoded on the processor.
func hybridOf(s Spec) Spec {
	h := hybridSpec(s)
	h.Hybrid, h.Memory = true, 157<<20
	return h
}

// With every chain, a hybrid conversion far ahead of its player stops and
// gives its encoder and its share of the processor back; when its player
// comes near, it goes on decoded on its card if the card has room, else
// hybrid again.
func TestHybridWithEveryChainGivesItsPlaceBack(t *testing.T) {
	m, e := hybridManager(t, 1, map[int]float64{1080: 20, 720: 1}, 2*time.Second)
	// The card's decoder is taken by a slow one, never ahead.
	c := id.New()
	if _, err := m.StartFirst(context.Background(), c, []Spec{pooledSpec("gtx", 720)}); err != nil {
		t.Fatal(err)
	}
	a := id.New()
	card := pooledSpec("gtx", 1080)
	i, err := m.StartFirst(context.Background(), a, []Spec{card, hybridOf(card)})
	if err != nil || i != 1 {
		t.Fatalf("hybrid not placed: %d %v", i, err)
	}
	first := e.run(1)
	if !first.spec.Hybrid || first.spec.Encode.HWDecode || !first.spec.Encode.Hybrid {
		t.Fatalf("ran: %+v %+v", first.spec, first.spec.Encode)
	}
	m.Report(a, 0, false)
	until(t, "the hybrid one not stopped ahead", func() bool { in, _ := m.Info(a); return first.stopped.Load() && in.Produced > 0 && in.Speed == 0 })
	m.mu.Lock()
	held := len(m.sessions) > 0 && m.holdsPlace(m.sessions[a])
	m.mu.Unlock()
	if held {
		t.Fatal("stopped ahead, it still holds its place")
	}

	// Its player comes near, the card still full: hybrid again.
	in, _ := m.Info(a)
	m.Report(a, in.Produced-300*time.Millisecond, true)
	until(t, "not started again", func() bool { return len(e.parts()) > 0 })
	if p := e.parts()[0]; p.Chain != "gtx" || !p.Hybrid || p.Encode.HWDecode || p.Encode.Height != 1080 {
		t.Fatalf("next part: %+v %+v", p, p.Encode)
	}

	// Stopped ahead again, the card free now: decoded on the card.
	m.Report(a, in.Produced, false)
	until(t, "not stopped ahead again", func() bool { return e.run(e.count() - 1).stopped.Load() })
	m.Stop(c)
	in, _ = m.Info(a)
	m.Report(a, in.Produced-300*time.Millisecond, true)
	until(t, "not started a third time", func() bool { return len(e.parts()) > 1 })
	if p := e.parts()[1]; p.Chain != "gtx" || p.Hybrid || !p.Encode.HWDecode || p.Encode.Hybrid {
		t.Fatalf("third part: %+v %+v", p, p.Encode)
	}
	m.mu.Lock()
	hybrid := m.sessions[a].hybrid
	m.mu.Unlock()
	if hybrid {
		t.Fatal("decoded on the card, still counted hybrid")
	}
}

// A conversion decoded on its card, stopped ahead, goes on hybrid on that
// card when its decoder is taken meanwhile: the same picture, no wait.
func TestStoppedAheadGoesOnHybrid(t *testing.T) {
	m, e := hybridManager(t, 1, map[int]float64{1080: 20, 720: 1}, 2*time.Second)
	a := id.New()
	card := pooledSpec("gtx", 1080)
	if i, err := m.StartFirst(context.Background(), a, []Spec{card, hybridOf(card)}); err != nil || i != 0 {
		t.Fatalf("start: %d %v", i, err)
	}
	m.Report(a, 0, false)
	first := e.run(0)
	until(t, "not stopped ahead", func() bool { in, _ := m.Info(a); return first.stopped.Load() && in.Produced > 0 && in.Speed == 0 })
	if _, err := m.StartFirst(context.Background(), id.New(), []Spec{pooledSpec("gtx", 720)}); err != nil {
		t.Fatal(err)
	}
	in, _ := m.Info(a)
	m.Report(a, in.Produced-300*time.Millisecond, true)
	until(t, "not started again", func() bool { return len(e.parts()) > 0 })
	if p := e.parts()[0]; p.Chain != "gtx" || !p.Hybrid || p.Encode.HWDecode || !p.Encode.Hybrid || p.Encode.Height != 1080 {
		t.Fatalf("next part: %+v %+v", p, p.Encode)
	}

	// A seek planned decoded on the card stays hybrid: the decoder is still taken.
	seek := pooledSpec("gtx", 1080)
	seek.Seek = 30 * time.Second
	if err := m.Start(context.Background(), a, seek); err != nil {
		t.Fatalf("seek: %v", err)
	}
	if last := e.run(e.count() - 1); !last.spec.Hybrid || last.spec.Encode.HWDecode || last.spec.Seek != 30*time.Second {
		t.Fatalf("seek ran: %+v %+v", last.spec, last.spec.Encode)
	}
}

// The processor's share full of hybrid ones, a new one is refused while none
// is far enough ahead, then takes the place the lightest far ahead lends.
func TestHybridLendsTheLightestFirst(t *testing.T) {
	share := processorShare()
	m, e := hybridManager(t, 16, map[int]float64{1080: 1.2, 720: 1.5, 540: 1}, 4*time.Second)
	card := pooledSpec("gtx", 1080)
	// The card's places full in loads, so that a new one goes hybrid.
	full := pooledSpec("gtx", 540)
	full.Load = 16
	if _, err := m.StartFirst(context.Background(), id.New(), []Spec{full}); err != nil {
		t.Fatal(err)
	}
	var heavy, light id.ID
	for i := range share {
		sid := id.New()
		s := card
		if i == 0 {
			s, light = pooledSpec("gtx", 720), sid
		} else if i == 1 {
			heavy = sid
		}
		if j, err := m.StartFirst(context.Background(), sid, []Spec{s, hybridOf(s)}); err != nil || j != 1 {
			t.Fatalf("hybrid %d: %d %v", i, j, err)
		}
		m.Report(sid, 0, false)
	}
	if _, err := m.StartFirst(context.Background(), id.New(), []Spec{card, hybridOf(card)}); !errors.Is(err, ErrBusy) {
		t.Fatalf("beyond the processor's share, lent too soon: %v", err)
	}
	until(t, "no progress", func() bool { in, _ := m.Info(light); return in.Produced >= 3*time.Second })
	i, err := m.StartFirst(context.Background(), id.New(), []Spec{card, hybridOf(card)})
	if err != nil || i != 1 {
		t.Fatalf("not lent: %d %v", i, err)
	}
	if !e.run(1).stopped.Load() {
		t.Fatal("the lightest did not lend")
	}
	if share > 1 {
		if in, _ := m.Info(heavy); in.Speed == 0 {
			t.Fatal("a heavier one lent")
		}
	}
}

// sharedPace: the card's conversions share one video engine
// (Hardware.EncodeCost), as on the N100.
type sharedPace struct{ hybridPace }

func (e sharedPace) Hardware(ctx context.Context) Hardware { return e.Chains(ctx)[0].Hardware }
func (e sharedPace) Chains(ctx context.Context) []Chain {
	cs := e.hybridPace.Chains(ctx)
	cs[0].Hardware.EncodeCost = func(Spec) float64 { return 0.25 }
	return cs
}

// On a card sharing one engine, a hybrid conversion neither stops ahead nor
// lends its place, as the card's own do not (Manager.releases).
func TestHybridOnASharedEngineKeepsItsPlace(t *testing.T) {
	saved, savedMem := releaseAhead, memAvailable
	releaseAhead, memAvailable = 2*time.Second, func() int64 { return 0 }
	t.Cleanup(func() { releaseAhead, memAvailable = saved, savedMem })
	e := &paceEngine{speeds: map[int]float64{1080: 20, 720: 1}}
	m, err := NewManager(sharedPace{hybridPace{e, 1}}, Options{Dir: filepath.Join(t.TempDir(), "t"), WatchEvery: 10 * time.Millisecond, Hybrid: true,
		Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { time.Sleep(50 * time.Millisecond) })
	t.Cleanup(m.Shutdown)
	p := DefaultPlacement()
	p.AllCards, p.Processor = true, false
	m.SetPlacement(p)
	m.Hardware()
	if _, err := m.StartFirst(context.Background(), id.New(), []Spec{pooledSpec("gtx", 720)}); err != nil {
		t.Fatal(err)
	}
	a := id.New()
	card := pooledSpec("gtx", 1080)
	if i, err := m.StartFirst(context.Background(), a, []Spec{card, hybridOf(card)}); err != nil || i != 1 {
		t.Fatalf("hybrid not placed: %d %v", i, err)
	}
	m.Report(a, 0, false)
	until(t, "no progress", func() bool { in, _ := m.Info(a); return in.Produced >= 4*time.Second })
	time.Sleep(200 * time.Millisecond)
	m.mu.Lock()
	rel := m.sessions[a].releasable
	m.mu.Unlock()
	if rel || e.run(1).stopped.Load() {
		t.Fatal("a hybrid on a shared engine released its place")
	}
}

// A hybrid plan's alternatives are the cards' plans decoded there, its own
// card's first, at the same picture only.
func TestHybridAlternatives(t *testing.T) {
	gtx, igpu, small := pooledSpec("gtx", 1080), pooledSpec("igpu", 1080), pooledSpec("igpu", 720)
	alts := alternatives([]Spec{igpu, gtx, small, hybridOf(gtx)}, 3)
	if len(alts) != 2 || alts[0].chain != "gtx" || alts[1].chain != "igpu" || !alts[0].enc.HWDecode {
		t.Fatalf("alternatives: %+v", alts)
	}
	if !releasable(hybridOf(withHardware(gtx)), true, false, false, false) {
		t.Fatal("a hybrid with every chain is not releasable")
	}
	if releasable(hybridOf(withHardware(gtx)), true, true, false, false) {
		t.Fatal("all on the processor is releasable")
	}
}

func withHardware(s Spec) Spec {
	enc := *s.Encode
	enc.Hardware = s.Chain
	s.Encode = &enc
	return s
}

// A hybrid playback beyond parkedShare times the processor's share, working
// or stopped ahead, is refused, and so is one before a stopped one waiting.
func TestHybridPoolFull(t *testing.T) {
	m, _ := hybridManager(t, 8, map[int]float64{1080: 1}, 10*time.Minute)
	t.Cleanup(func() {
		m.mu.Lock()
		clear(m.sessions)
		m.mu.Unlock()
	})
	m.mu.Lock()
	defer m.mu.Unlock()
	// The rule is n >= 1.5 × share: with 12 threads (share 3) that is 4.5, so 5.
	most := int(math.Ceil(parkedShare * float64(processorShare())))
	for range most - 1 {
		m.sessions[id.New()] = &entry{encode: true, hybrid: true, chain: "gtx", released: true, parked: true}
	}
	if m.hybridPoolFull() {
		t.Fatal("full too soon")
	}
	w := &entry{encode: true, hybrid: true, chain: "gtx", released: true, parked: true, due: true}
	m.sessions[id.New()] = w
	if !m.hybridPoolFull() {
		t.Fatal("came before one waiting")
	}
	w.due = false
	if !m.hybridPoolFull() {
		t.Fatalf("more than %d", most)
	}
}
