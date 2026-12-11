package sqlstore_test

import (
	"bytes"
	"crypto/sha256"
	"testing"
	"time"

	"protoflix/server/internal/identity"
)

// The devices announced at the meeting point (ADR 0067) are those of the apps, under the names they sign in with:
// the phone's android-mobile and the TV's androidtv. A browser has no way through the boxes.
func TestAwayDevicesAreThePhonesAndTVs(t *testing.T) {
	e := newEnv(t)
	e.setupAdmin(t)
	login := func(client string) []byte {
		g, err := e.svc.Login(e.ctx, "admin@example.test", "correct horse battery", identity.DeviceInfo{Name: client, Client: client}, "", local)
		if err != nil || g.DeviceSecret == "" {
			t.Fatalf("%s: %v", client, err)
		}
		h := sha256.Sum256([]byte(g.DeviceSecret))
		return h[:]
	}
	phone, tvh := login("android-mobile"), login("androidtv")
	login("protoflix-web")

	now := e.clock.now()
	got, err := e.store.AwayDeviceHashes(e.ctx, now.Add(-30*24*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	has := func(h []byte) bool {
		for _, g := range got {
			if bytes.Equal(g, h) {
				return true
			}
		}
		return false
	}
	if len(got) != 2 || !has(phone) || !has(tvh) {
		t.Fatalf("announced %d devices, phone %v, TV %v", len(got), has(phone), has(tvh))
	}
}
