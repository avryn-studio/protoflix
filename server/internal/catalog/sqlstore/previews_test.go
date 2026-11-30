package sqlstore_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

type fakeSheets struct{ asked []id.ID }

func (f *fakeSheets) Layout(fileID id.ID, _, _ int64) *catalog.PreviewLayout {
	f.asked = append(f.asked, fileID)
	return &catalog.PreviewLayout{IntervalMs: 10000, TileWidth: 320, TileHeight: 180, Columns: 10, Rows: 10, Frames: 150, Sheets: 2}
}

func (f *fakeSheets) SheetPath(_ id.ID, _, _ int64, n int) (string, bool) {
	if n < 1 || n > 2 {
		return "", false
	}
	return "/cache/sheet.jpg", true
}

func TestPreviewsAreReadThroughTheRights(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Heat (1995).mkv", "heat")
	e.sync("Films")
	heat := e.byTitle()["Heat"]

	// No previews yet: the field says so.
	d, err := e.svc.Get(e.ctx, e.admin, heat)
	if err != nil || d.Editions[0].Versions[0].Previews != nil {
		t.Fatalf("without previews: %+v, %v", d.Editions[0].Versions[0].Previews, err)
	}
	if _, err := e.svc.PreviewSheet(e.ctx, e.admin, heat, id.New(), 1); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("no source: %v", err)
	}

	e.svc.SetPreviews(&fakeSheets{})
	if d, err = e.svc.Get(e.ctx, e.admin, heat); err != nil {
		t.Fatal(err)
	}
	v := d.Editions[0].Versions[0]
	pv := v.Previews
	if pv == nil || pv.Frames != 150 || len(pv.Sheets) != 2 || !strings.Contains(pv.Sheets[1], "/previews/"+v.ID+"/2?k=") {
		t.Fatalf("previews: %+v", pv)
	}
	version := decode(t, id.Version, v.ID)
	if img, err := e.svc.PreviewSheet(e.ctx, e.admin, heat, version, 2); err != nil || img.Path != "/cache/sheet.jpg" || img.ContentType != "image/jpeg" {
		t.Fatalf("sheet: %+v, %v", img, err)
	}
	for name, c := range map[string]struct {
		version id.ID
		n       int
	}{"past the end": {version, 3}, "before the start": {version, 0}, "another version": {id.New(), 1}} {
		if _, err := e.svc.PreviewSheet(e.ctx, e.admin, heat, c.version, c.n); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Not the account's library: as if it did not exist.
	other := identity.Principal{AccountID: id.New(), Role: identity.RoleAdult, Policy: identity.Policy{LibraryIDs: []id.ID{e.srcs["Perso"].LibraryID}, AgeLimit: identity.AgeNone}}
	if _, err := e.svc.PreviewSheet(e.ctx, other, heat, version, 1); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("other account: %v", err)
	}

	// The job finds the file with what it needs, and every key to keep.
	films := e.srcs["Films"].ID
	list, err := e.store.PreviewFiles(e.ctx, films)
	if err != nil || len(list) != 1 || list[0].RelPath != "Heat (1995).mkv" || list[0].Width != 1920 || list[0].DurationMs != 7200000 {
		t.Fatalf("files: %+v, %v", list, err)
	}
	keys, err := e.store.PreviewKeys(e.ctx)
	if err != nil || !slices.ContainsFunc(keys, func(f catalog.PreviewFile) bool { return f.FileID == list[0].FileID }) {
		t.Fatalf("keys: %+v, %v", keys, err)
	}
}
