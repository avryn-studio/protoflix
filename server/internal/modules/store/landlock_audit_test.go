package store

import (
	"context"
	"testing"
)

// Without Landlock, an update is offered and waits for the administrator's click
// (decided by the owner, 2026-12-10; audit V1, 5.2).
func TestNoLandlockNoUpdateOnItsOwn(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.unconfined = true
	v1 := definition(modID, "1.0")
	w.publish(v1, 1, "ok")
	w.mustInstall(v1)
	w.enable()

	v2 := definition(modID, "2.0")
	w.publish(v2, 2, "ok")
	w.store.autoOnce(ctx, AutoPolicy{Check: true, Install: true})
	if got := w.installedVersion(); got != "1.0" {
		t.Fatalf("installed on its own without Landlock: %s", got)
	}
	offered := false
	for _, o := range w.store.Overview().Offers {
		offered = offered || o.ID == modID && o.Update
	}
	if !offered {
		t.Fatal("the update is not offered")
	}
	// The click.
	w.mustInstall(v2)
	if got := w.installedVersion(); got != "2.0" {
		t.Fatalf("by hand: %s", got)
	}
}
