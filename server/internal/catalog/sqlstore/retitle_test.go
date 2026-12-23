package sqlstore_test

import (
	"testing"
	"time"
)

// Titles read from file names before naming learnt dashes and capitals are
// read again once (revue V1, 2.9); others stay as they are.
func TestRetitleFromFileNames(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "interstellar-4k-hdr10.mkv", "i")
	e.write("Films", "le.grand.bleu.1988.mkv", "g")
	e.write("Films", "Dune (2021).mkv", "d")
	e.write("Films", "spider-man-no-way-home-2021.mkv", "s")
	e.sync("Films")
	// As the old reading left them.
	for title, old := range map[string]string{"Interstellar": "interstellar-4k-hdr10", "Le grand bleu": "le grand bleu", "Spider man no way home": "spider-man-no-way-home-2021"} {
		e.sql(`UPDATE metadata_values SET value = json_quote(?) WHERE field = 'title' AND source = 'filename' AND json_extract(value, '$') = ?`, old, title)
		e.sql(`UPDATE media_items SET title = ?, provider_checked_at = 1 WHERE title = ?`, old, title)
	}
	n, err := e.store.RetitleFromFileNames(e.ctx, time.Now())
	if err != nil || n != 3 {
		t.Fatalf("retitled %d, %v", n, err)
	}
	got := e.byTitle()
	for _, want := range []string{"Interstellar", "Le grand bleu", "Spider man no way home", "Dune"} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing %q among %v", want, got)
		}
	}
	var unchecked int
	if err := e.db.Reader().QueryRowContext(e.ctx, `SELECT count(*) FROM media_items WHERE provider_checked_at IS NULL AND title = 'Interstellar'`).Scan(&unchecked); err != nil || unchecked != 1 {
		t.Fatalf("not asked again: %d, %v", unchecked, err)
	}
	if got := e.search(e.admin, "interstellar"); len(got) != 1 || got[0] != "Interstellar" {
		t.Fatalf("search: %v", got)
	}
	if n, err := e.store.RetitleFromFileNames(e.ctx, time.Now()); err != nil || n != 0 {
		t.Fatalf("second run: %d, %v", n, err)
	}
}

// A title kept with a web page's codes is read again after the update, and what
// nothing was found for is asked again.
func TestRetitleUndoesTheCodesOfAWebPage(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "L&#039;inspecteur Harry (1971).mkv", "h")
	e.write("Films", "La Quatrieme Dimension (1983).mkv", "q")
	e.sync("Films")
	old := "L&#039;inspecteur Harry"
	e.sql(`UPDATE metadata_values SET value = json_quote(?) WHERE field = 'title' AND source = 'filename' AND json_extract(value, '$') = ?`, old, "L'inspecteur Harry")
	e.sql(`UPDATE media_items SET title = ? WHERE title = ?`, old, "L'inspecteur Harry")
	e.sql(`UPDATE media_items SET provider_checked_at = 1, match_state = 'unmatched'`)
	if n, err := e.store.RetitleFromFileNames(e.ctx, time.Now()); err != nil || n != 1 {
		t.Fatalf("retitled %d, %v", n, err)
	}
	if _, ok := e.byTitle()["L'inspecteur Harry"]; !ok {
		t.Errorf("titles: %v", e.byTitle())
	}
	var waiting int
	if err := e.db.Reader().QueryRowContext(e.ctx, `SELECT count(*) FROM media_items WHERE provider_checked_at IS NULL`).Scan(&waiting); err != nil || waiting != 2 {
		t.Fatalf("asked again: %d, %v", waiting, err)
	}
}
