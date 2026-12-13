package store

import (
	"context"
	"testing"
)

// The administrator of the machine asks: without Landlock too, but never for a new
// right, and a version left by hand only when named.
func TestUpdateAskedOnTheMachine(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.unconfined = true
	v1 := definition(modID, "1.0")
	w.publish(v1, 1, "ok")
	w.mustInstall(v1)
	w.enable()
	ask := func(want string, ids ...string) {
		t.Helper()
		got, err := w.store.UpdateOfficial(ctx, ids)
		if err != nil {
			t.Fatal(err)
		}
		outcome := ""
		if len(got) == 1 {
			outcome = got[0].Outcome
		}
		if len(got) > 1 || outcome != want {
			t.Fatalf("got %+v, want %q", got, want)
		}
	}
	ask("")
	w.publish(definition(modID, "2.0"), 2, "ok")
	ask(LocalUpdated)
	if v := w.installedVersion(); v != "2.0" {
		t.Fatalf("version %s", v)
	}
	if err := w.store.Rollback(ctx, modID); err != nil {
		t.Fatal(err)
	}
	ask(LocalLeft)
	ask(LocalUpdated, modID)
	w.publish(definition(modID, "3.0", "new.example"), 3, "ok")
	ask(LocalNeedsClick, modID)
	if v := w.installedVersion(); v != "2.0" {
		t.Fatalf("a new right went in: %s", v)
	}
	if _, err := w.store.UpdateOfficial(ctx, []string{"not.here"}); !isCode(err, ErrNotInstalled) {
		t.Fatalf("unknown module: %v", err)
	}
}
