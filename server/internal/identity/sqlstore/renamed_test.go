package sqlstore_test

import (
	"testing"

	"protoflix/server/internal/identity"
)

// What announces the server (discovery, the Freebox) hears its new name, at setup and in the settings,
// without a restart; a refused name is heard by nobody (V2, administration).
func TestServerRenamedIsHeard(t *testing.T) {
	e := newEnv(t)
	var heard []string
	e.svc.SetServerRenamed(func(name string) { heard = append(heard, name) })
	g, err := e.svc.Setup(e.ctx, identity.NewAccount{Email: "admin@example.test", Password: "correct horse battery",
		DisplayName: "Admin", ServerName: " Salon "}, web, "", local)
	if err != nil {
		t.Fatal(err)
	}
	p := e.principal(t, g)
	if _, err := e.svc.SetServerName(e.ctx, p, "Maison"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SetServerName(e.ctx, p, "Salon\nCuisine"); err == nil {
		t.Fatal("control characters accepted")
	}
	if len(heard) != 2 || heard[0] != "Salon" || heard[1] != "Maison" {
		t.Fatalf("heard %q", heard)
	}
}

// Every app shows the same name: until the administrator names the server, « ProtoFlix (machine) », as
// discovery says it; a given name replaces it whole (decided by the owner, 2026-12-10).
func TestShownServerNameIsTheMachineOneUntilNamed(t *testing.T) {
	e := newEnv(t)
	if n := e.svc.ShownServerName(e.ctx); n != identity.DefaultServerName {
		t.Fatalf("without a default: %q", n)
	}
	e.svc.SetDefaultServerName(func() string { return "ProtoFlix (salon)" })
	if n := e.svc.ShownServerName(e.ctx); n != "ProtoFlix (salon)" {
		t.Fatalf("unnamed: %q", n)
	}
	g, err := e.svc.Setup(e.ctx, identity.NewAccount{Email: "admin@example.test", Password: "correct horse battery",
		DisplayName: "Admin"}, web, "", local)
	if err != nil {
		t.Fatal(err)
	}
	if n := e.svc.ShownServerName(e.ctx); n != "ProtoFlix (salon)" {
		t.Fatalf("set up without a name: %q", n)
	}
	if _, err := e.svc.SetServerName(e.ctx, e.principal(t, g), "Maison"); err != nil {
		t.Fatal(err)
	}
	if n := e.svc.ShownServerName(e.ctx); n != "Maison" {
		t.Fatalf("named: %q", n)
	}
}
