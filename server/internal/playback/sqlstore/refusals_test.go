package sqlstore_test

import (
	"crypto/rand"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
)

// A device that took a picture and showed nothing says so once: the server
// keeps it for that device (ADR 0065), the administrator sees it and can
// clear it. Another kind of failure teaches nothing.
func TestANoPictureIsLearntForTheDevice(t *testing.T) {
	e := newEnv(t)
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	dev := id.New()
	secret := make([]byte, 32)
	rand.Read(secret)
	if _, err := e.db.Writer().ExecContext(e.ctx, `INSERT INTO devices (id, secret_hash, name, client, created_at, last_seen_at, last_network)
		VALUES (?, ?, 'Salon', 'androidtv', 0, 0, 'local')`, dev.Bytes(), secret); err != nil {
		t.Fatal(err)
	}
	p := e.alice
	p.DeviceID = dev
	v := e.start(p, playback.Request{ItemID: e.itemID})
	sid := sid2(t, v)
	beat := func(seq int64, fail *playback.ClientError) {
		t.Helper()
		e.clk.t = e.clk.t.Add(time.Second)
		if err := e.svc.Progress(e.ctx, p, sid, playback.ProgressEvent{PositionMs: 12000, State: "playing", Seq: seq, ClientEventAt: e.clk.t, Error: fail}); err != nil {
			t.Fatal(err)
		}
	}
	beat(1, &playback.ClientError{Code: "decoder_failed", Decoder: "OMX.realtek.video.decoder"})
	if all, err := e.svc.AllRefusals(e.ctx, admin); err != nil || len(all) != 0 {
		t.Fatalf("a decoder error is not a refusal: %+v, %v", all, err)
	}
	beat(2, &playback.ClientError{Code: "no_picture", Decoder: "OMX.realtek.video.decoder"})
	beat(3, &playback.ClientError{Code: "no_picture", Decoder: "OMX.realtek.video.decoder"})
	if _, err := e.svc.AllRefusals(e.ctx, e.alice); err == nil {
		t.Fatal("read by a user")
	}
	all, err := e.svc.AllRefusals(e.ctx, admin)
	if err != nil || len(all) != 1 || all[0].DeviceID != dev || all[0].DeviceName != "Salon" || len(all[0].Refusals) != 1 {
		t.Fatalf("kept: %+v, %v", all, err)
	}
	r := all[0].Refusals[0]
	if r.Chain != "" || r.Codec == "" || r.Decoder != "OMX.realtek.video.decoder" || r.Times != 2 {
		t.Fatalf("refusal: %+v", r)
	}
	if err := e.svc.ClearRefusals(e.ctx, e.alice, dev); err == nil {
		t.Fatal("cleared by a user")
	}
	if err := e.svc.ClearRefusals(e.ctx, admin, dev); err != nil {
		t.Fatal(err)
	}
	if all, _ := e.svc.AllRefusals(e.ctx, admin); len(all) != 0 {
		t.Fatalf("after clearing: %+v", all)
	}
}
