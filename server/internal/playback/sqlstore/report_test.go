package sqlstore_test

import (
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
)

type report struct {
	at     time.Duration
	moving bool
}

// reportingRunner remembers what the player said.
type reportingRunner struct {
	*fakeRunner
	got []report
}

func (r *reportingRunner) Report(_ id.ID, at time.Duration, moving bool) {
	r.got = append(r.got, report{at, moving})
}

func TestTheRunnerLearnsWhereThePlayerIs(t *testing.T) {
	e := newEnv(t)
	e.withRunner()
	r := &reportingRunner{fakeRunner: e.runner}
	e.svc = playback.NewService(e.store, e.cat.Playable, e.signer, playback.Options{AllowExperimental: true, Now: e.clk.now, Runner: r})
	v := e.start(e.alice, playback.Request{ItemID: e.mkvID})
	if v.Mode == playback.DirectPlay {
		t.Fatalf("mode: %s", v.Mode)
	}
	sid, err := id.Decode(id.Session, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range []struct {
		state  string
		moving bool
	}{{"playing", true}, {"paused", false}, {"buffering", false}} {
		e.clk.t = e.clk.t.Add(time.Second)
		if err := e.svc.Progress(e.ctx, e.alice, sid, playback.ProgressEvent{PositionMs: int64(1000 * (i + 1)), State: c.state, Seq: int64(i + 1), ClientEventAt: e.clk.t}); err != nil {
			t.Fatal(err)
		}
		if got := r.got[len(r.got)-1]; got != (report{time.Duration(i+1) * time.Second, c.moving}) {
			t.Fatalf("%s: %+v", c.state, got)
		}
	}
	// A file played as it is has nothing working ahead.
	direct := e.start(e.alice, playback.Request{ItemID: e.itemID})
	did, _ := id.Decode(id.Session, direct.ID)
	before := len(r.got)
	if err := e.svc.Progress(e.ctx, e.alice, did, playback.ProgressEvent{PositionMs: 1000, State: "playing", Seq: 1, ClientEventAt: e.clk.t}); err != nil {
		t.Fatal(err)
	}
	if direct.Mode != playback.DirectPlay || len(r.got) != before {
		t.Fatalf("direct play reported: %s, %+v", direct.Mode, r.got[before:])
	}
}
