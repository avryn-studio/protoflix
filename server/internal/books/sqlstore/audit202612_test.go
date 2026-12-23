package sqlstore_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/books"
	"protoflix/server/internal/books/booktest"
)

// The volumes of a comic share its title and author: each stays a book (audit 2026-12).
func TestVolumesOfOneTitleStayApart(t *testing.T) {
	e := newEnv(t)
	for _, n := range []string{"1", "2", "3"} {
		e.write("Tome "+n+"/livre.epub", booktest.EPUB{Title: "La Quête", Authors: []string{"Ana Lu"}, Series: "La Quête", Index: n}.Build())
	}
	e.sync(e.shelf)
	if l := e.list(e.boss, books.Query{}); len(l) != 3 {
		t.Errorf("%d books for three volumes", len(l))
	}
}

// An EPUB and its PDF side by side are one book, whatever their accents and the case of the extension.
func TestAccentedNamesSideBySide(t *testing.T) {
	e := newEnv(t)
	e.write("Été.EPUB", booktest.EPUB{Title: "Un été", Authors: []string{"Ana Lu"}}.Build())
	e.write("Été.pdf", booktest.PDF{Title: "scan 12"}.Build())
	e.sync(e.shelf)
	if l := e.list(e.boss, books.Query{}); len(l) != 1 || len(l[0].Files) != 2 {
		t.Errorf("%d books", len(l))
	}
	// Found by the index of the paths, never by reading every file.
	rows, err := e.db.Reader().QueryContext(e.ctx, `EXPLAIN QUERY PLAN SELECT bf.book_id FROM book_files bf JOIN media_files o ON o.id = bf.file_id
JOIN media_files me ON me.id = ? AND me.source_id = o.source_id
WHERE o.id <> me.id AND o.presence <> 'deleted' AND bf.book_id IS NOT NULL AND o.rel_path IN (?, ?, ?, ?, ?, ?) LIMIT 1`, []byte{1}, "a", "b", "c", "d", "e", "f")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var a, b, c int
		var detail string
		if err := rows.Scan(&a, &b, &c, &detail); err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(detail, "SCAN") {
			t.Error(detail)
		}
	}
}

// Looking at a cover whose cache is gone reads the file, and writes nothing about the book.
func TestACoverMadeAgainChangesNothing(t *testing.T) {
	e := newEnv(t)
	e.write("verne.epub", verne.Build())
	e.sync(e.shelf)
	b := e.list(e.boss, books.Query{})[0]
	if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE books SET title = 'Corrigé entre-temps'`); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(e.cache, "books")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Cover(e.ctx, e.alice, b.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.list(e.boss, books.Query{})[0]; got.Title != "Corrigé entre-temps" {
		t.Errorf("the title became %q", got.Title)
	}
	if left, _ := filepath.Glob(filepath.Join(e.cache, "books", "*.tmp")); len(left) != 0 {
		t.Error(left)
	}
}

// The cover of a book that is gone leaves the cache at the next scan; the others stay (audit 2026-12).
func TestCoversOfGoneBooksAreSwept(t *testing.T) {
	e := newEnv(t)
	e.write("verne.epub", verne.Build())
	other := verne
	other.Title = "Autre"
	e.write("autre/autre.epub", other.Build())
	e.sync(e.shelf)
	covers := func() int {
		l, _ := filepath.Glob(filepath.Join(e.cache, "books", "*.jpg"))
		return len(l)
	}
	if covers() != 2 {
		t.Fatalf("%d covers", covers())
	}
	// What an emptied space or a deleted account leaves of its files.
	if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE media_files SET presence = 'deleted' WHERE rel_path LIKE 'autre/%'`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Index(e.ctx, e.shelf.Sources[0].ID, nil); err != nil {
		t.Fatal(err)
	}
	if covers() != 1 {
		t.Errorf("%d covers left", covers())
	}
}
