package sqlstore_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
)

// ADR 0048: a film still downloading is in the catalogue from its first
// megabytes, identified by its download's name, and keeps its row when it
// moves to its place.
func TestAFilmStillDownloadingIsInTheCatalogue(t *testing.T) {
	e := newEnv(t)
	src := e.srcs["Films"]
	e.write("Films", ".protoflix/0001.part", "the first megabytes")
	download := id.New()
	fileID, err := e.store.DeclareArrival(e.ctx, catalog.Arrival{DownloadID: download, SourceID: src.ID, RelPath: ".protoflix/0001.part",
		Name: "Inception.2010.1080p.BluRay.x264.mkv", Total: 8 << 30, Done: 1 << 30, RateBps: 20 << 20}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	// Declared again (a retry): the same file.
	if again, err := e.store.DeclareArrival(e.ctx, catalog.Arrival{DownloadID: download, SourceID: src.ID, RelPath: ".protoflix/0001.part",
		Name: "Inception.2010.1080p.BluRay.x264.mkv", Total: 8 << 30}, time.Now()); err != nil || again != fileID {
		t.Fatalf("declared again: %v %v", again, err)
	}
	// A scan does not take it for missing, the analysis and identification take it.
	e.sync("Films")
	sums := e.list(e.admin, catalog.Query{})
	if len(sums) != 1 || sums[0].Title != "Inception" || *sums[0].Year != 2010 || sums[0].Availability != catalog.AvailArriving ||
		sums[0].Arrival == nil || sums[0].Arrival.Percent != 12 {
		t.Fatalf("listed: %+v", sums)
	}
	itemID := decode(t, id.Item, sums[0].ID)
	d, err := e.svc.Get(e.ctx, e.admin, itemID)
	if err != nil {
		t.Fatal(err)
	}
	v := d.Editions[0].Versions[0]
	if v.Availability != catalog.AvailArriving || v.Arrival == nil || v.Arrival.Percent != 12 || v.Arrival.WatchableInS != 0 {
		t.Fatalf("version: %+v %+v", v, v.Arrival)
	}
	p, err := e.svc.Playable(e.ctx, e.admin, itemID, nil)
	if err != nil || p.Arrival == nil || p.FileID != fileID || p.Arrival.Total != 8<<30 {
		t.Fatalf("playable: %+v %v", p, err)
	}
	// Progress, then the end: moved to its place, the same row.
	if err := e.store.UpdateArrival(e.ctx, download, 4<<30, 10<<20, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	if a, ok, err := e.store.Arrival(e.ctx, fileID); err != nil || !ok || a.Done != 4<<30 || !a.Paused {
		t.Fatalf("progress: %+v %v %v", a, ok, err)
	}
	final := filepath.Join(e.dirs["Films"], "Inception (2010)", "Inception.2010.1080p.BluRay.x264.mkv")
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(e.dirs["Films"], ".protoflix", "0001.part"), final); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(final, old, old)
	st, _ := os.Stat(final)
	if got, ok, err := e.store.FinishArrival(e.ctx, download, src.ID, "Inception (2010)/Inception.2010.1080p.BluRay.x264.mkv", st.Size(),
		st.ModTime().UnixMilli(), time.Now()); err != nil || !ok || got != fileID {
		t.Fatalf("finish: %v %v %v", got, ok, err)
	}
	e.sync("Films")
	sums = e.list(e.admin, catalog.Query{})
	if len(sums) != 1 || sums[0].Availability != catalog.AvailAvailable || sums[0].Arrival != nil || decode(t, id.Item, sums[0].ID) != itemID {
		t.Fatalf("after the end: %+v", sums)
	}
	if p, err := e.svc.Playable(e.ctx, e.admin, itemID, nil); err != nil || p.FileID != fileID || p.Arrival != nil {
		t.Fatalf("playable whole: %+v %v", p, err)
	}
	if _, ok, _ := e.store.Arrival(e.ctx, fileID); ok {
		t.Fatal("still arriving")
	}
}

// A download that will not arrive takes its film out of the catalogue.
func TestAWithdrawnArrivalLeavesTheCatalogue(t *testing.T) {
	e := newEnv(t)
	src := e.srcs["Films"]
	e.write("Films", ".protoflix/0002.part", "x")
	download := id.New()
	if _, err := e.store.DeclareArrival(e.ctx, catalog.Arrival{DownloadID: download, SourceID: src.ID, RelPath: ".protoflix/0002.part",
		Name: "Heat.1995.mkv", Total: 1 << 30}, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.sync("Films")
	if got := titles(e.list(e.admin, catalog.Query{})); !slices.Equal(got, []string{"Heat"}) {
		t.Fatalf("listed: %v", got)
	}
	if err := e.store.WithdrawArrival(e.ctx, download, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := titles(e.list(e.admin, catalog.Query{})); len(got) != 0 {
		t.Fatalf("still listed: %v", got)
	}
}

// An episode that arrived beside the films (its download had no name yet when
// its place was chosen) and ends in the series is not kept as a film: its
// arriving row is retired and the scan takes it as the series library reads it.
func TestAnArrivalFiledInAnotherLibraryIsTakenAnew(t *testing.T) {
	e := newEnv(t)
	e.write("Films", ".protoflix/0003.part", "the first megabytes")
	download := id.New()
	name := "Surveillant.S01E01.FRENCH.1080p.WEB.H264-GL0P.mkv"
	if _, err := e.store.DeclareArrival(e.ctx, catalog.Arrival{DownloadID: download, SourceID: e.srcs["Films"].ID, RelPath: ".protoflix/0003.part",
		Name: name, Total: 1 << 30}, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.sync("Films")
	if got := e.list(e.admin, catalog.Query{}); len(got) != 1 || got[0].Kind != catalog.Movie {
		t.Fatalf("while arriving: %+v", got)
	}
	_ = os.Remove(filepath.Join(e.dirs["Films"], ".protoflix", "0003.part"))
	e.write("Séries", "Surveillant/Saison 1/"+name, "the whole episode")
	final := filepath.Join(e.dirs["Séries"], "Surveillant", "Saison 1", name)
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(final, old, old)
	st, _ := os.Stat(final)
	if _, ok, err := e.store.FinishArrival(e.ctx, download, e.srcs["Séries"].ID, "Surveillant/Saison 1/"+name, st.Size(),
		st.ModTime().UnixMilli(), time.Now()); err != nil || ok {
		t.Fatalf("finish: ok %v, %v", ok, err)
	}
	e.sync("Films")
	e.sync("Séries")
	got := e.list(e.admin, catalog.Query{})
	if len(got) != 1 || got[0].Kind != catalog.Series || got[0].Title != "Surveillant" {
		t.Fatalf("after the end: %+v", got)
	}
	// Neither found by the provider: only the work that still has its file
	// waits to be identified, not the film left without it.
	if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE media_items SET match_state = 'unmatched', provider_checked_at = 1 WHERE parent_id IS NULL`); err != nil {
		t.Fatal(err)
	}
	if queue, err := e.store.PendingReview(e.ctx, 10); err != nil || len(queue) != 1 || queue[0].Kind != catalog.Series {
		t.Fatalf("queue: %+v %v", queue, err)
	}
}

// A download whose work the provider did not find is told to the
// administrator, from the moment it arrives until someone identifies it, and
// the work waits in the review queue.
func TestADownloadsUnrecognisedWorkWaitsToBeIdentified(t *testing.T) {
	e := newEnv(t)
	src := e.srcs["Films"]
	e.write("Films", ".protoflix/0004.part", "the first megabytes")
	download := id.New()
	if _, err := e.store.DeclareArrival(e.ctx, catalog.Arrival{DownloadID: download, SourceID: src.ID, RelPath: ".protoflix/0004.part",
		Name: "Inconnu.Total.2031.mkv", Total: 1 << 30}, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.sync("Films")
	// Not yet asked to the provider: nothing to say.
	if _, _, ok, err := e.store.WorkToIdentify(e.ctx, download, src.LibraryID, ""); err != nil || ok {
		t.Fatalf("before the provider: %v %v", ok, err)
	}
	if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE media_items SET match_state = 'unmatched', provider_checked_at = 1 WHERE parent_id IS NULL`); err != nil {
		t.Fatal(err)
	}
	item, title, ok, err := e.store.WorkToIdentify(e.ctx, download, src.LibraryID, "")
	if err != nil || !ok || title != "Inconnu Total" {
		t.Fatalf("while arriving: %v %q %v", ok, title, err)
	}
	queue, err := e.store.PendingReview(e.ctx, 10)
	if err != nil || len(queue) != 1 || queue[0].ID != item {
		t.Fatalf("queue: %+v %v", queue, err)
	}
	// Filed: found at its place.
	final := filepath.Join(e.dirs["Films"], "Inconnu Total (2031)", "Inconnu.Total.2031.mkv")
	_ = os.MkdirAll(filepath.Dir(final), 0o755)
	if err := os.Rename(filepath.Join(e.dirs["Films"], ".protoflix", "0004.part"), final); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(final)
	rel := "Inconnu Total (2031)/Inconnu.Total.2031.mkv"
	if _, ok, err := e.store.FinishArrival(e.ctx, download, src.ID, rel, st.Size(), st.ModTime().UnixMilli(), time.Now()); err != nil || !ok {
		t.Fatalf("finish: %v %v", ok, err)
	}
	if got, _, ok, err := e.store.WorkToIdentify(e.ctx, download, src.LibraryID, rel); err != nil || !ok || got != item {
		t.Fatalf("filed: %v %v %v", got, ok, err)
	}
	// Left as it is by the administrator: no longer asked.
	if done, err := e.store.DismissReview(e.ctx, item, time.Now()); err != nil || !done {
		t.Fatalf("dismiss: %v %v", done, err)
	}
	if _, _, ok, _ := e.store.WorkToIdentify(e.ctx, download, src.LibraryID, rel); ok {
		t.Fatal("still asked after being left")
	}
}

// A download shows its work, and the work's best picture, from the moment its
// file is in the catalogue: while it arrives, then filed.
func TestADownloadShowsItsWorkAndPicture(t *testing.T) {
	e := newEnv(t)
	src := e.srcs["Films"]
	download := id.New()
	if _, _, _, _, _, ok, err := e.store.WorkOfDownload(e.ctx, download, src.LibraryID, ""); err != nil || ok {
		t.Fatalf("before anything: %v %v", ok, err)
	}
	e.write("Films", ".protoflix/0005.part", "the first megabytes")
	if _, err := e.store.DeclareArrival(e.ctx, catalog.Arrival{DownloadID: download, SourceID: src.ID, RelPath: ".protoflix/0005.part",
		Name: "Mon.Film.2031.mkv", Total: 1 << 30}, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.sync("Films")
	item, kind, title, art, _, ok, err := e.store.WorkOfDownload(e.ctx, download, src.LibraryID, "")
	if err != nil || !ok || kind != "movie" || title != "Mon Film" || art != nil {
		t.Fatalf("while arriving: %v %q %q %v %v", ok, kind, title, art, err)
	}
	// Pictures: a backdrop without text wins over a poster and a titled backdrop; a logo never.
	for i, a := range []struct{ kind, lang string }{{"logo", ""}, {"poster", "fr"}, {"backdrop", "fr"}, {"backdrop", ""}} {
		if _, err := e.db.Writer().ExecContext(e.ctx, `INSERT INTO artwork_assets (id, item_id, kind, source, remote_path, language, created_at)
			VALUES (?, ?, ?, ?, '/x.jpg', ?, 0)`, id.New().Bytes(), item.Bytes(), a.kind, fmt.Sprintf("s%d", i), a.lang); err != nil {
			t.Fatal(err)
		}
	}
	_, _, _, art, _, _, _ = e.store.WorkOfDownload(e.ctx, download, src.LibraryID, "")
	var kindOf, lang string
	if art == nil {
		t.Fatal("no picture")
	}
	if err := e.db.Reader().QueryRowContext(e.ctx, `SELECT kind, language FROM artwork_assets WHERE id = ?`, art.Bytes()).Scan(&kindOf, &lang); err != nil || kindOf != "backdrop" || lang != "" {
		t.Fatalf("picture: %q %q %v", kindOf, lang, err)
	}
}

// A download whose file was deleted from its folder since says so: it leads nowhere.
func TestADownloadWhoseFileIsGone(t *testing.T) {
	e := newEnv(t)
	src := e.srcs["Films"]
	rel := "Mon Film (2031)/Mon.Film.2031.mkv"
	e.write("Films", rel, "a film")
	e.write("Films", "Autre Film (2030)/Autre.Film.2030.mkv", "another film") // one vanishing alone looks like an unplugged disk
	e.sync("Films")
	if _, _, _, _, gone, ok, err := e.store.WorkOfDownload(e.ctx, id.New(), src.LibraryID, rel); err != nil || !ok || gone {
		t.Fatalf("filed: %v %v %v", ok, gone, err)
	}
	if err := os.Remove(filepath.Join(e.dirs["Films"], filepath.FromSlash(rel))); err != nil {
		t.Fatal(err)
	}
	e.sync("Films")
	if _, _, _, _, gone, ok, err := e.store.WorkOfDownload(e.ctx, id.New(), src.LibraryID, rel); err != nil || !ok || !gone {
		t.Fatalf("deleted: %v %v %v", ok, gone, err)
	}
}
