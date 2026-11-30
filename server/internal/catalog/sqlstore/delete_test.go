package sqlstore_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

func status(err error) int {
	var ce *catalog.Error
	if errors.As(err, &ce) {
		return ce.Status
	}
	return 0
}

func TestOnlyAnAdministratorDeletesAFilm(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Dune (2021)/Dune (2021).mkv", "x")
	e.sync("Films")
	file := filepath.Join(e.dirs["Films"], "Dune (2021)", "Dune (2021).mkv")
	items := e.list(e.admin, catalog.Query{})
	if len(items) != 1 {
		t.Fatalf("listed: %+v", items)
	}
	itemID := decode(t, id.Item, items[0].ID)
	all := identity.Policy{AllLibraries: true, AgeLimit: identity.AgeNone}
	others := map[string]identity.Principal{
		"adult":          {AccountID: id.New(), Role: identity.RoleAdult, Policy: all},
		"child":          {AccountID: id.New(), Role: identity.RoleChild, Policy: all},
		"admin by code":  {AccountID: e.admin.AccountID, Role: identity.RoleAdmin, Policy: all, QuickUnlocked: true},
		"no role at all": {AccountID: id.New(), Policy: all},
	}
	for name, p := range others {
		if err := e.svc.Delete(e.ctx, p, itemID, "item"); status(err) != 403 {
			t.Errorf("%s: %v, want 403", name, err)
		}
	}
	if err := e.svc.Delete(e.ctx, e.admin, itemID, ""); status(err) != 428 {
		t.Errorf("without confirmation: %v, want 428", err)
	}
	if err := e.svc.Delete(e.ctx, e.admin, id.New(), "item"); status(err) != 404 {
		t.Errorf("unknown item: %v, want 404", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the file left before an allowed deletion: %v", err)
	}

	if err := e.svc.Delete(e.ctx, e.admin, itemID, "item"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("file still on disk: %v", err)
	}
	if got := e.list(e.admin, catalog.Query{}); len(got) != 0 {
		t.Errorf("still listed: %+v", got)
	}
	// A new scan does not bring it back.
	e.sync("Films")
	if got := e.list(e.admin, catalog.Query{}); len(got) != 0 {
		t.Errorf("back after a scan: %+v", got)
	}
}

func TestOnlyAFilmIsDeleted(t *testing.T) {
	e := newEnv(t)
	e.write("Séries", "Dark/Saison 1/Dark S01E01.mkv", "x")
	e.sync("Séries")
	items := e.list(e.admin, catalog.Query{})
	if len(items) != 1 {
		t.Fatalf("listed: %+v", items)
	}
	if err := e.svc.Delete(e.ctx, e.admin, decode(t, id.Item, items[0].ID), "item"); status(err) != 422 {
		t.Errorf("series: %v, want 422", err)
	}
	if _, err := os.Stat(filepath.Join(e.dirs["Séries"], "Dark", "Saison 1", "Dark S01E01.mkv")); err != nil {
		t.Errorf("episode removed: %v", err)
	}
}
