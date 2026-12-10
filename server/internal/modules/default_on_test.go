package modules_test

import (
	"context"
	"encoding/json"
	"testing"

	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/secretbox"
)

// onModule is a core module on until the administrator says otherwise (looking for updates).
type onModule struct{ purgeableModule }

func (o *onModule) Manifest() modules.Manifest {
	return modules.Manifest{ID: "system.look", Name: "look", Category: "system", Core: true, On: true}
}

// A server that never chose looks; an explicit « off » is kept, even through an erase.
func TestOnByDefaultKeepsAnExplicitOff(t *testing.T) {
	ctx := context.Background()
	box, err := secretbox.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	store := &memStore{m: map[string]json.RawMessage{}}
	m := &onModule{}
	svc := modules.NewService(store, box, nil, m)
	if err := svc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if v, err := svc.Get(ctx, "system.look"); err != nil || v.State != "enabled" {
		t.Fatalf("never chosen: %+v, %v", v, err)
	}
	off := false
	if v, err := svc.Update(ctx, "system.look", &off, nil, nil); err != nil || v.State != "disabled" {
		t.Fatalf("turned off: %+v, %v", v, err)
	}
	if err := svc.Purge(ctx, "system.look", "system.look", nil, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if v, err := svc.Get(ctx, "system.look"); err != nil || v.State != "disabled" {
		t.Fatalf("erased while off: %+v, %v", v, err)
	}
}
