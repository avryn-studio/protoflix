package sqlstore_test

import (
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

// The administrator's choices for several chains are kept and read back
// (ADR 0061 § 6); only an administrator sees or changes them.
func TestPlacementChoicesAreKept(t *testing.T) {
	e := newEnv(t)
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	v, err := e.svc.PlacementSettings(e.ctx, admin)
	if err != nil || v.Saved || v.Chains == nil {
		t.Fatalf("by default: %+v, %v", v, err)
	}
	if _, err := e.svc.PlacementSettings(e.ctx, e.alice); err == nil {
		t.Fatal("an adult read them")
	}
	set := transcoding.Placement{AllCards: true, Disabled: []string{"nvidia"}, Order: []string{"vaapi:/dev/dri/renderD129"},
		MaxEncodes: map[string]int{"vaapi:/dev/dri/renderD129": 3}, Reserve: true, Processor: true}
	if _, err := e.svc.SetPlacementSettings(e.ctx, e.alice, set); err == nil {
		t.Fatal("an adult changed them")
	}
	for _, bad := range []transcoding.Placement{{MaxEncodes: map[string]int{"x": 0}}, {MaxEncodes: map[string]int{"x": 65}}, {Disabled: []string{""}}} {
		if _, err := e.svc.SetPlacementSettings(e.ctx, admin, bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	if v, err := e.svc.SetPlacementSettings(e.ctx, admin, set); err != nil || !v.Saved {
		t.Fatalf("set: %+v, %v", v, err)
	}
	if v, err := e.svc.PlacementSettings(e.ctx, admin); err != nil || !v.Saved {
		t.Fatalf("read back: %+v, %v", v, err)
	}
	if err := e.svc.LoadPlacement(e.ctx); err != nil {
		t.Fatal(err)
	}
}
