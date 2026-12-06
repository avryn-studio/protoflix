package sqlstore_test

import (
	"errors"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
)

// A session opened at home and renewed from outside, above the account's quality away from
// home, ends: the player starts a new one, which gets the cap (audit V1, 11.1).
func TestRenewalFromOutsideKeepsTheRemoteCap(t *testing.T) {
	e := newEnv(t)
	v := e.start(e.alice, playback.Request{ItemID: e.itemID, AudioTrackID: "a1"})
	sid, _ := id.Decode(id.Session, v.ID)

	away := e.alice
	away.Network = identity.NetworkRemote
	away.Policy.RemoteMaxQuality = identity.QualityOriginal
	if _, err := e.svc.Get(e.ctx, away, sid); err != nil {
		t.Fatalf("no cap away: %v", err)
	}
	away.Policy.RemoteMaxQuality = "480p"
	if _, err := e.svc.Get(e.ctx, away, sid); !errors.Is(err, playback.ErrEnded) {
		t.Fatalf("renewed away above the cap: %v", err)
	}
	if w := e.serve(v.Delivery.URL, nil); w.Code != 409 {
		t.Fatalf("the ended session still serves: %d", w.Code)
	}
}
