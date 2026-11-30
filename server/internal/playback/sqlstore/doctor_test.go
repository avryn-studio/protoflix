package sqlstore_test

import (
	"errors"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
)

func TestDoctorThroughTheDatabase(t *testing.T) {
	e := newEnv(t)
	doc := playback.NewDoctor(e.store)
	e.svc = playback.NewService(e.store, e.cat.Playable, e.signer, playback.Options{AllowExperimental: true, Now: e.clk.now, Doctor: doc})
	v := e.start(e.alice, playback.Request{ItemID: e.itemID, Client: playback.ClientCaps{Profile: "web"}})
	sid, _ := id.Decode(id.Session, v.ID)

	if _, err := e.svc.Diagnose(e.ctx, e.alice, sid); !errors.Is(err, playback.ErrDoctorOff) {
		t.Fatalf("module off: %v", err)
	}
	doc.Module().Configure(e.ctx, true, nil)
	beat := func(seq int64, state string, tp int64) {
		t.Helper()
		e.clk.t = e.clk.t.Add(10 * time.Second)
		if err := e.svc.Progress(e.ctx, e.alice, sid, playback.ProgressEvent{PositionMs: seq * 10_000, State: state, Seq: seq,
			ClientEventAt: e.clk.t, ThroughputBps: tp}); err != nil {
			t.Fatal(err)
		}
	}
	beat(1, "playing", 400)
	beat(2, "playing", 300)
	beat(3, "buffering", 200)
	beat(4, "playing", 500)

	d, err := e.svc.Diagnose(e.ctx, e.alice, sid)
	if err != nil {
		t.Fatal(err)
	}
	if d.Verdict != playback.VerdictStalled || d.Stalls != 1 || !d.Live || d.Measures.Samples != 4 {
		t.Fatalf("diagnosis: %+v", d)
	}
	if _, err := e.svc.Diagnose(e.ctx, e.bob, sid); !errors.Is(err, playback.ErrNotFound) {
		t.Fatalf("another account: %v", err)
	}
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	if _, err := e.svc.Diagnose(e.ctx, admin, sid); err != nil {
		t.Fatalf("administrator: %v", err)
	}

	// Ended, the summary is read back from the database.
	if err := e.svc.Stop(e.ctx, e.alice, sid); err != nil {
		t.Fatal(err)
	}
	h, ok, err := e.store.Health(e.ctx, sid)
	if err != nil || !ok || h.Samples != 4 || h.TpN != 4 || h.TpMin != 200 {
		t.Fatalf("stored: %+v %v %v", h, ok, err)
	}
	d, err = e.svc.Diagnose(e.ctx, e.alice, sid)
	if err != nil || d.Live || d.Stalls != 1 || d.Measures.Samples != 4 {
		t.Fatalf("after the end: %+v %v", d, err)
	}
	if err := doc.Module().Purge(e.ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := e.store.Health(e.ctx, sid); ok {
		t.Fatal("purge kept the summary")
	}
}
