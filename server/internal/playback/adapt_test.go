package playback

import (
	"testing"
	"time"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
)

type adaptSim struct {
	a   *adaptor
	k   adaptKey
	now time.Time
}

func newAdaptSim() *adaptSim {
	s := &adaptSim{a: newAdaptor(), k: adaptKey{id.New(), id.New(), id.New()}, now: time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)}
	s.a.started(s.k, s.now)
	return s
}

func (s *adaptSim) beat(current, ceiling int64, limited bool, o Observation) *Advice {
	s.now = s.now.Add(10 * time.Second)
	o.Moving = true
	limit := int64(0)
	if limited {
		limit = current
	}
	return s.a.observe(s.k, s.now, current, ceiling, limit, o)
}

func TestNothingBeforeTheGrace(t *testing.T) {
	s := newAdaptSim()
	s.now = s.now.Add(-5 * time.Second)
	if a := s.beat(8e6, 8e6, false, Observation{ThroughputBps: 1e6, BufferMs: 0}); a != nil {
		t.Fatalf("advice on the first seconds: %+v", a)
	}
}

func TestASlowLinkGoesDownAtOnceUnderItsSpeed(t *testing.T) {
	s := newAdaptSim()
	s.now = s.now.Add(adaptGrace)
	a := s.beat(8e6, 8e6, false, Observation{ThroughputBps: 3e6, BufferMs: 4000})
	if a == nil || a.Direction != "down" || a.MaxBitrateBps != 2e6 || a.Reason != "throughput_low" {
		t.Fatalf("advice: %+v", a)
	}
	// Once only, until the client has started again.
	if a := s.beat(8e6, 8e6, false, Observation{ThroughputBps: 3e6, BufferMs: 4000}); a != nil {
		t.Fatalf("advised twice: %+v", a)
	}
	note := s.a.started(s.k, s.now)
	if note == nil || note.FromBps != 8e6 || note.ToBps != 2e6 {
		t.Fatalf("the new session does not say why: %+v", note)
	}
}

func TestAFullBufferDoesNotPanic(t *testing.T) {
	s := newAdaptSim()
	s.now = s.now.Add(adaptGrace)
	if a := s.beat(8e6, 8e6, false, Observation{ThroughputBps: 5e6, BufferMs: 40000}); a != nil {
		t.Fatalf("down with 40 s of buffer: %+v", a)
	}
}

func TestStallsAloneGoDownOneStep(t *testing.T) {
	s := newAdaptSim()
	s.now = s.now.Add(adaptGrace)
	if a := s.beat(8e6, 8e6, false, Observation{Buffering: true, BufferMs: -1}); a != nil {
		t.Fatalf("one stall is not enough: %+v", a)
	}
	a := s.beat(8e6, 8e6, false, Observation{Buffering: true, BufferMs: -1})
	if a == nil || a.MaxBitrateBps != 4e6 || a.Reason != "stalls" {
		t.Fatalf("advice: %+v", a)
	}
}

func TestNothingLowerThanTheLastStep(t *testing.T) {
	s := newAdaptSim()
	s.now = s.now.Add(adaptGrace)
	if a := s.beat(12e5, 8e6, true, Observation{ThroughputBps: 3e5, BufferMs: 1000}); a != nil {
		t.Fatalf("below the last step: %+v", a)
	}
}

func TestGoingUpNeedsAStableMarginAndAFullBuffer(t *testing.T) {
	s := newAdaptSim()
	// A session without limit never goes up.
	if a := s.beat(8e6, 8e6, false, Observation{ThroughputBps: 100e6, BufferMs: 60000}); a != nil {
		t.Fatalf("up without a limit: %+v", a)
	}
	s = newAdaptSim()
	good := Observation{ThroughputBps: 20e6, BufferMs: 30000}
	var got *Advice
	var after time.Duration
	start := s.now
	for range 30 {
		if got = s.beat(4e6, 20e6, true, good); got != nil {
			after = s.now.Sub(start)
			break
		}
	}
	if got == nil || got.Direction != "up" || got.MaxBitrateBps != 8e6 {
		t.Fatalf("advice: %+v", got)
	}
	if after < upHoldBase {
		t.Fatalf("up after %s only", after)
	}
	// Short of 1.8× the next step, or of buffer: no.
	s = newAdaptSim()
	for range 30 {
		if a := s.beat(4e6, 20e6, true, Observation{ThroughputBps: 14e6, BufferMs: 30000}); a != nil {
			t.Fatalf("up without the margin: %+v", a)
		}
		if a := s.beat(4e6, 20e6, true, Observation{ThroughputBps: 20e6, BufferMs: 5000}); a != nil {
			t.Fatalf("up with little buffer: %+v", a)
		}
	}
}

// The rate sent is a little under the limit: climbing must not ask for that
// same limit again (seen on a real run).
func TestAClimbLeavesTheCurrentLimit(t *testing.T) {
	s := newAdaptSim()
	var got *Advice
	for range 30 {
		s.now = s.now.Add(10 * time.Second)
		if got = s.a.observe(s.k, s.now, 108e4, 10e6, 12e5, Observation{Moving: true, ThroughputBps: 20e6, BufferMs: 30000}); got != nil {
			break
		}
	}
	if got == nil || got.MaxBitrateBps <= 12e5 {
		t.Fatalf("advice: %+v", got)
	}
}

// A link forty times the file's rate: straight to the file, not one step a
// minute; one that carries the next step only takes that one.
func TestAFastLinkClimbsAtOnce(t *testing.T) {
	climb := func(throughput int64) *Advice {
		s := newAdaptSim()
		for range 30 {
			if a := s.beat(834560, 5001111, true, Observation{ThroughputBps: throughput, BufferMs: 30000}); a != nil {
				return a
			}
		}
		return nil
	}
	if a := climb(207e6); a == nil || a.Direction != "up" || a.MaxBitrateBps != 0 {
		t.Fatalf("fast link: %+v", a)
	}
	if a := climb(9e6); a == nil || a.MaxBitrateBps != 2e6 {
		t.Fatalf("modest link: %+v", a)
	}
}

// Told to play without a limit: the next session's is an old measure, for a
// minute and for that title only.
func TestAnOldLimitIsNotTakenUpAgain(t *testing.T) {
	s := newAdaptSim()
	for range 30 {
		if s.beat(2e6, 5e6, true, Observation{ThroughputBps: 200e6, BufferMs: 30000}) != nil {
			break
		}
	}
	if !s.a.lifted(s.k, s.now.Add(time.Second)) {
		t.Fatal("the limit is taken up again")
	}
	if s.a.lifted(s.k, s.now.Add(2*adviceFollowed)) || s.a.lifted(adaptKey{s.k.account, s.k.device, id.New()}, s.now) {
		t.Fatal("a limit the device measured since, or for another title, is dropped")
	}
	s.a.started(s.k, s.now)
	if s.a.lifted(s.k, s.now) {
		t.Fatal("still lifted once followed")
	}
}

func TestNoClimbWhenTheFileIsSentAsItIs(t *testing.T) {
	s := newAdaptSim()
	for range 60 {
		if a := s.beat(10e6, 10e6, true, Observation{ThroughputBps: 100e6, BufferMs: 60000}); a != nil {
			t.Fatalf("a restart that would change nothing: %+v", a)
		}
	}
}

func TestPastTheFilesRateTheLimitGoes(t *testing.T) {
	s := newAdaptSim()
	var got *Advice
	for range 30 {
		if got = s.beat(4e6, 6e6, true, Observation{ThroughputBps: 20e6, BufferMs: 30000}); got != nil {
			break
		}
	}
	if got == nil || got.MaxBitrateBps != 0 || got.Direction != "up" {
		t.Fatalf("advice: %+v", got)
	}
}

// A link that holds 5 Mb/s, then falls whenever asked for more: each failure
// makes the next try wait twice as long.
func TestItDoesNotOscillate(t *testing.T) {
	s := newAdaptSim()
	current := int64(4e6)
	var changes []time.Time
	for range 360 { // an hour of heartbeats
		var o Observation
		if current > 4e6 {
			o = Observation{ThroughputBps: 3e6, BufferMs: 3000} // above what the link holds
		} else {
			o = Observation{ThroughputBps: 15e6, BufferMs: 30000} // bursts look fast
		}
		if a := s.beat(current, 20e6, true, o); a != nil {
			current = a.MaxBitrateBps
			changes = append(changes, s.now)
			s.a.started(s.k, s.now)
		}
	}
	if len(changes) > 12 {
		t.Fatalf("%d changes in an hour", len(changes))
	}
	for i := 3; i < len(changes); i += 2 {
		if changes[i].Sub(changes[i-2]) < changes[i-2].Sub(changes[i-4+boolInt(i < 4)*2]) {
			t.Errorf("attempts do not get rarer: %v", changes)
			break
		}
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestAPauseSaysNothing(t *testing.T) {
	s := newAdaptSim()
	s.now = s.now.Add(time.Minute)
	if a := s.a.observe(s.k, s.now, 8e6, 8e6, 0, Observation{ThroughputBps: 1e5, BufferMs: 0}); a != nil {
		t.Fatalf("advice during a pause: %+v", a)
	}
}

func TestALimitLowersThePictureToo(t *testing.T) {
	v := []ma.Stream{{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Width: 1920, Height: 1080, BitDepth: 10, BitRate: 15e6},
		{Index: 1, Kind: ma.Audio, Codec: "aac", Channels: 2}}
	plan := func(limit int64) (int, int64) {
		p := Decide(Input{Container: "matroska", Streams: v, BitRate: 15e6, AllowExperimental: true, CanConvert: true, CanEncodeVideo: true,
			Client: ClientCaps{Profile: "web-chromium@1", MaxBitrate: limit}})
		for _, t := range p.Tracks {
			if t.Kind == "video" {
				return t.OutHeight, t.OutBitrate
			}
		}
		return 0, 0
	}
	for _, tc := range []struct {
		limit  int64
		height int
	}{{0, 1080}, {12e6, 1080}, {4e6, 1080}, {3e6, 1080}, {2e6, 720}, {15e5, 720}, {12e5, 480}, {7e5, 360}} {
		h, rate := plan(tc.limit)
		if h != tc.height {
			t.Errorf("limit %d: height %d, want %d", tc.limit, h, tc.height)
		}
		// The budget goes to the picture, but for the sound's share (stereo AAC,
		// 192 kb/s): x264 under its CRF takes what it needs of the rest.
		if tc.limit > 0 && (rate > tc.limit || tc.limit < 8e6 && rate != tc.limit*9/10-192000) {
			t.Errorf("limit %d: rate %d", tc.limit, rate)
		}
	}
}
