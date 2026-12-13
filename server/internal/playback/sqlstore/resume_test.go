package sqlstore_test

import (
	"context"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/transcoding"
)

// device is a player of Alice's on one title, with a clock of its own.
type device struct {
	e    *env
	sid  id.ID
	seq  int64
	skew time.Duration
}

func (e *env) device(p identity.Principal, skew time.Duration) *device {
	e.t.Helper()
	sid, err := id.Decode(id.Session, e.start(p, playback.Request{ItemID: e.itemID}).ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return &device{e: e, sid: sid, skew: skew}
}

func (d *device) beat(pos int64, state string) {
	d.e.t.Helper()
	d.seq++
	if err := d.e.svc.Progress(d.e.ctx, d.e.alice, d.sid, playback.ProgressEvent{PositionMs: pos, State: state, Seq: d.seq,
		ClientEventAt: d.e.clk.t.Add(d.skew)}); err != nil {
		d.e.t.Fatal(err)
	}
}

func (d *device) stop() {
	d.e.t.Helper()
	if err := d.e.svc.Stop(d.e.ctx, d.e.alice, d.sid); err != nil {
		d.e.t.Fatal(err)
	}
}

func (e *env) resumesAt(want int64) {
	e.t.Helper()
	d, err := e.cat.Get(e.ctx, e.alice, e.itemID)
	if err != nil {
		e.t.Fatal(err)
	}
	if d.Progress == nil || d.Progress.PositionMs != want {
		e.t.Fatalf("resumes at %+v, want %d", d.Progress, want)
	}
}

func (e *env) later(d time.Duration) { e.clk.t = e.clk.t.Add(d) }

// The TV left in pause, the film goes on on the phone, then the TV is closed:
// the film resumes where the phone left it. The TV's heartbeats go on in
// pause, and its player says "paused" once more as it closes.
func TestAPlayerLeftInPauseDoesNotRewind(t *testing.T) {
	for _, beats := range []bool{true, false} {
		e := newEnv(t)
		tv := e.device(e.alice, 0)
		tv.beat(15000, "playing")
		e.later(5 * time.Second)
		tv.beat(20000, "paused")
		phone := e.device(e.alice, 0)
		for pos := int64(20000); pos <= 70000; pos += 10000 {
			e.later(10 * time.Second)
			phone.beat(pos, "playing")
			if beats {
				tv.beat(20000, "paused")
			}
		}
		phone.stop()
		e.later(time.Minute)
		if beats {
			tv.beat(20000, "paused")
		}
		e.resumesAt(70000)
		tv.stop()
		e.resumesAt(70000)
	}
}

// What was played last is kept to the last heartbeat, saved or not, and a
// player in pause that is moved is saved where it was moved to.
func TestTheLastPositionIsKept(t *testing.T) {
	e := newEnv(t)
	tv := e.device(e.alice, 0)
	tv.beat(10000, "playing")
	e.later(4 * time.Second)
	tv.beat(14000, "playing") // too soon to be saved
	e.resumesAt(10000)
	e.later(time.Second)
	tv.stop()
	e.resumesAt(14000)

	tv = e.device(e.alice, 0)
	tv.beat(30000, "paused")
	e.later(time.Minute)
	tv.beat(50000, "paused")
	e.resumesAt(50000)
	tv.stop()
	e.resumesAt(50000)
}

// A device's clock says nothing to the others: two days ahead, it would win
// for two days; behind, what it plays would not count.
func TestADeviceWithAWrongClock(t *testing.T) {
	for _, skew := range []time.Duration{48 * time.Hour, -48 * time.Hour} {
		e := newEnv(t)
		phone := e.device(e.alice, 0)
		phone.beat(40000, "playing")
		phone.stop()
		e.later(time.Hour)
		tv := e.device(e.alice, skew)
		tv.beat(20000, "playing")
		e.resumesAt(20000)
		tv.stop()
		e.later(time.Hour)
		phone = e.device(e.alice, 0)
		phone.beat(70000, "playing")
		e.resumesAt(70000)
		phone.stop()
		e.resumesAt(70000)
	}
}

// A position dated in the future by an earlier version does not hold the
// title until that day.
func TestAPositionDatedInTheFutureGivesWay(t *testing.T) {
	e := newEnv(t)
	tv := e.device(e.alice, 0)
	tv.beat(20000, "playing")
	tv.stop()
	if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE playback_progress SET client_event_at = ?`, e.clk.t.Add(48*time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	e.later(time.Hour)
	phone := e.device(e.alice, 0)
	phone.beat(70000, "playing")
	e.resumesAt(70000)
}

// slowPlacer starts placed conversions, and has the minute's cleaning pass in
// the middle of each start, the conversion running and its session not kept yet.
type slowPlacer struct {
	*fakeRunner
	during func()
}

func (p *slowPlacer) Placement() transcoding.Placement {
	pl := transcoding.DefaultPlacement()
	pl.AllCards = true
	return pl
}

func (p *slowPlacer) Chains() []transcoding.ChainState {
	return []transcoding.ChainState{{Chain: transcoding.Chain{Hardware: transcoding.Hardware{Name: "nvidia",
		Decodes: func(transcoding.Source) bool { return true }}, Label: "card"}, Enabled: true, Awake: true, Room: 4, MaxRuns: 8}}
}

func (p *slowPlacer) WakeChain(string) {}

func (p *slowPlacer) StartFirst(ctx context.Context, sid id.ID, specs []transcoding.Spec) (int, error) {
	if err := p.Start(ctx, sid, specs[0]); err != nil {
		return 0, err
	}
	p.during()
	return 0, nil
}

// A placed conversion runs before its session is kept: the cleaning of
// conversions without a session leaves it, and still ends a true orphan.
func TestCleaningLeavesAConversionBeingStarted(t *testing.T) {
	e := newEnv(t)
	e.withRunner()
	clean := func() {
		if _, err := e.svc.ExpireIdle(e.ctx); err != nil {
			t.Error(err)
		}
	}
	passed := false
	e.svc = playback.NewService(e.store, e.cat.Playable, e.signer, playback.Options{AllowExperimental: true, Now: e.clk.now,
		Runner: &slowPlacer{fakeRunner: e.runner, during: func() { passed = true; clean() }}})
	burned := "s4"
	e.start(e.alice, playback.Request{ItemID: e.itemID, SubtitleTrackID: &burned})
	if !passed {
		t.Fatal("not placed")
	}
	clean()
	if len(e.runner.stopped) != 0 || len(e.runner.live) != 1 {
		t.Fatalf("stopped %v, live %d", e.runner.stopped, len(e.runner.live))
	}
	orphan := id.New()
	e.runner.live[orphan] = transcoding.Spec{}
	clean()
	if len(e.runner.stopped) != 1 || e.runner.stopped[0] != orphan {
		t.Fatalf("orphan: stopped %v", e.runner.stopped)
	}
}
