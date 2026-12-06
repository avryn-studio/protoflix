package sqlstore_test

import (
	"errors"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
)

// "Never pause" is off until an administrator turns it on; then the engine
// is given the sizes it may step down to, at the start and after a seek, and
// what it did reaches the view, the heartbeat's answer and the timeline.
func TestNeverPauseSetting(t *testing.T) {
	e := newEnv(t)
	e.withRunner()
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	got, err := e.svc.TranscodeSettings(e.ctx, admin)
	if err != nil || got.WhenTooSlow != playback.WhenSlowBestQuality {
		t.Fatalf("by default: %+v, %v", got, err)
	}
	if _, err := e.svc.TranscodeSettings(e.ctx, e.alice); !errors.Is(err, playback.ErrForbidden) {
		t.Fatalf("read by a user: %v", err)
	}
	never, bad := playback.WhenSlowNeverPause, "sometimes"
	if _, err := e.svc.SetTranscodeSettings(e.ctx, e.alice, playback.TranscodeChange{WhenTooSlow: &never}); !errors.Is(err, playback.ErrForbidden) {
		t.Fatalf("set by a user: %v", err)
	}
	if _, err := e.svc.SetTranscodeSettings(e.ctx, admin, playback.TranscodeChange{WhenTooSlow: &bad}); err == nil {
		t.Fatal("unknown value accepted")
	}

	// Off: a conversion (1080p, a subtitle burnt in) gets no rungs.
	burn := "s4"
	v := e.start(e.alice, playback.Request{ItemID: e.itemID, SubtitleTrackID: &burn})
	sid, _ := id.Decode(id.Session, v.ID)
	if v.Mode != playback.Transcode || e.runner.live[sid].KeepUp != nil {
		t.Fatalf("off: %+v", e.runner.live[sid])
	}

	if got, err := e.svc.SetTranscodeSettings(e.ctx, admin, playback.TranscodeChange{WhenTooSlow: &never}); err != nil || got.WhenTooSlow != playback.WhenSlowNeverPause || got.HybridDecode {
		t.Fatalf("set: %+v, %v", got, err)
	}
	if got, _ := e.svc.TranscodeSettings(e.ctx, admin); got.WhenTooSlow != playback.WhenSlowNeverPause {
		t.Fatalf("read back: %+v", got)
	}
	// A seek in the session under way takes it.
	if _, err := e.svc.Seek(e.ctx, e.alice, sid, 40000); err != nil {
		t.Fatal(err)
	}
	ku := e.runner.live[sid].KeepUp
	if ku == nil || len(ku.Rungs) != 3 || ku.Rungs[0].Height != 1080 || ku.Rungs[1].Height != 720 || ku.Rungs[2].Height != 540 {
		t.Fatalf("on, after a seek: %+v", ku)
	}

	// The engine lowered it: said once in the timeline, each time in the answer.
	e.runner.lowered = [2]int{1280, 720}
	for seq := int64(1); seq <= 3; seq++ {
		reply, err := e.svc.ProgressAdvice(e.ctx, e.alice, sid, playback.ProgressEvent{PositionMs: 40000 + seq*1000, State: "playing", Seq: seq, ClientEventAt: e.clk.t})
		if err != nil || reply.Lowered == nil || reply.Lowered.Height != 720 {
			t.Fatalf("heartbeat %d: %+v, %v", seq, reply, err)
		}
	}
	if v, err := e.svc.Get(e.ctx, e.alice, sid); err != nil || v.Lowered == nil || v.Output == nil || v.Output.Height != 720 || v.Output.Width != 1280 {
		t.Fatalf("view: %+v, %v", v, err)
	}
	events, err := e.svc.SessionEvents(e.ctx, admin, sid)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, ev := range events {
		if ev.Kind == playback.EventLowered {
			n++
			if ev.Detail != "1280x720" {
				t.Errorf("detail %q", ev.Detail)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d lowered events: %+v", n, events)
	}
}

// The lead past which a card's conversion gives its place back: 10 minutes
// until an administrator chooses, within 2 to 30, and kept.
func TestReleaseAheadSetting(t *testing.T) {
	e := newEnv(t)
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	if got, err := e.svc.TranscodeSettings(e.ctx, admin); err != nil || got.ReleaseAheadMinutes != 10 {
		t.Fatalf("by default: %+v, %v", got, err)
	}
	for _, bad := range []int{1, 31} {
		if _, err := e.svc.SetTranscodeSettings(e.ctx, admin, playback.TranscodeChange{ReleaseAheadMinutes: &bad}); err == nil {
			t.Fatalf("%d minutes accepted", bad)
		}
	}
	fifteen := 15
	if _, err := e.svc.SetTranscodeSettings(e.ctx, e.alice, playback.TranscodeChange{ReleaseAheadMinutes: &fifteen}); !errors.Is(err, playback.ErrForbidden) {
		t.Fatalf("set by a user: %v", err)
	}
	if got, err := e.svc.SetTranscodeSettings(e.ctx, admin, playback.TranscodeChange{ReleaseAheadMinutes: &fifteen}); err != nil || got.ReleaseAheadMinutes != 15 {
		t.Fatalf("set: %+v, %v", got, err)
	}
	if got, _ := e.svc.TranscodeSettings(e.ctx, admin); got.ReleaseAheadMinutes != 15 {
		t.Fatalf("read back: %+v", got)
	}
}
