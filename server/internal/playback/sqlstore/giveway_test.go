package sqlstore_test

import (
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/yield"
	"protoflix/server/internal/playback"
)

// « Priorité à la lecture » (ADR 0068): a playback from outside slows the
// background at once, one at home does not, a stop gives all back, and the
// administrator's switch is kept and applies to what runs.
func TestPlaybackComesFirst(t *testing.T) {
	e := newEnv(t)
	pace := yield.New(yield.Options{Now: e.clk.now})
	e.svc = playback.NewService(e.store, e.cat.Playable, e.signer, playback.Options{AllowExperimental: true, Now: e.clk.now, Pace: pace})
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	if err := e.svc.ApplyTranscodeSettings(e.ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := e.svc.TranscodeSettings(e.ctx, admin); err != nil || !got.PlaybackFirst {
		t.Fatalf("on by default: %+v %v", got, err)
	}

	home := e.start(e.alice, playback.Request{ItemID: e.itemID})
	if r := pace.Down().Rate(); r != 0 {
		t.Errorf("at home, nothing suffers yet: held to %d", r)
	}
	hid, _ := id.Decode(id.Session, home.ID)
	if err := e.svc.Stop(e.ctx, e.alice, hid); err != nil {
		t.Fatal(err)
	}

	away := e.alice
	away.Network, away.Policy.RemoteMaxQuality = identity.NetworkRemote, identity.QualityOriginal
	v := e.start(away, playback.Request{ItemID: e.itemID})
	if pace.Down().Rate() == 0 || pace.Up().Rate() == 0 || pace.Heavy().Open() {
		t.Errorf("from outside: down %d, up %d, heavy open %v", pace.Down().Rate(), pace.Up().Rate(), pace.Heavy().Open())
	}
	first := pace.Down().Rate()
	sid, _ := id.Decode(id.Session, v.ID)
	for i := range 8 { // it fills up: the background takes the rest
		e.clk.t = e.clk.t.Add(10 * time.Second)
		ahead := int64(45_000)
		if _, err := e.svc.ProgressAdvice(e.ctx, away, sid, playback.ProgressEvent{PositionMs: int64(i+1) * 10_000, State: "playing", Seq: int64(i + 1),
			ClientEventAt: e.clk.t, BufferMs: &ahead, ThroughputBps: 200_000_000}); err != nil {
			t.Fatal(err)
		}
		pace.Down().Moved(pace.Down().Rate() * 10) // a download takes all it is given
		pace.Tick()
	}
	if r := pace.Down().Rate(); r != 0 && r <= first {
		t.Errorf("with room to spare: still %d, %d at the start", r, first)
	}

	off, on := false, true
	if got, err := e.svc.SetTranscodeSettings(e.ctx, admin, playback.TranscodeChange{PlaybackFirst: &off}); err != nil || got.PlaybackFirst {
		t.Fatalf("turned off: %+v %v", got, err)
	}
	if pace.Down().Rate() != 0 || pace.Up().Rate() != 0 || !pace.Heavy().Open() {
		t.Error("turned off, something is still held")
	}
	if _, err := e.svc.SetTranscodeSettings(e.ctx, admin, playback.TranscodeChange{PlaybackFirst: &on}); err != nil {
		t.Fatal(err)
	}
	again := e.start(away, playback.Request{ItemID: e.itemID})
	if pace.Down().Rate() == 0 {
		t.Error("turned on again, nothing is held")
	}
	for _, s := range []string{v.ID, again.ID} {
		n, _ := id.Decode(id.Session, s)
		if err := e.svc.Stop(e.ctx, away, n); err != nil {
			t.Logf("stop: %v", err)
		}
	}
	if pace.Down().Rate() != 0 || pace.Up().Rate() != 0 || !pace.Heavy().Open() {
		t.Error("nobody watches any more, something is still held")
	}
}
