package translate_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"protoflix/server/internal/books"
	"protoflix/server/internal/books/booktest"
	"protoflix/server/internal/books/translate"
	"protoflix/server/internal/llm"
	"protoflix/server/internal/platform/id"
)

func says(blocks string) string { return `{"language":"en","picture":false,"blocks":[` + blocks + `]}` }

func scanned(pages int) []byte {
	return booktest.PDF{Title: "A Scan", Scan: booktest.JPEG(612, 792), Scans: pages, Pages: make([]string, pages)}.Build()
}

func (e *env) text(r books.Record, tr id.ID) string {
	e.Helper()
	var b strings.Builder
	for i := 0; ; i++ {
		c, err := e.shelf.Chapter(e.ctx, e.boss, r.ID, tr, i)
		if err != nil {
			return b.String()
		}
		b.WriteString(c.HTML)
	}
}

// A scanned book, read by the model page after page, then translated.
func TestPictures(t *testing.T) {
	e := newEnv(t)
	e.pictures = true
	r := e.add(e.lib, "scan.pdf", scanned(4))
	e.m.look = func(n int) (string, error) {
		switch n {
		case 1:
			return says(`{"text":"The Manual","level":1,"continues":false},{"text":"It be-","level":0,"continues":false}`), nil
		case 2:
			return says(`{"text":"gins <i>here</i> & <b>now</i>.","level":0,"continues":true}`), nil
		case 3:
			return "", &llm.Fault{Code: llm.FaultCredit}
		case 4:
			return says(`{"text":"A <i>third</i> […] page.","level":0,"continues":false}`), nil
		case 5:
			return `{"language":"en","picture":true,"blocks":[]}`, nil
		}
		t.Errorf("page %d asked", n)
		return says(""), nil
	}
	v, err := e.tr.Prepare(e.ctx, e.boss, r.ID, r.Files[0].ID, "fre", true)
	if err != nil {
		t.Fatal(err)
	}
	if d := v.Items[0].Admin; !d.Pictures || d.Pages != 4 || d.PagesRead != 0 || d.Estimate.Input < 4*2500 || e.m.looks != 0 {
		t.Fatalf("%+v", d)
	}
	tr := e.start(r, "fre")
	if err := e.run(false); code(err) != "ai_no_credit" && err.Error() != "ai_no_credit" {
		t.Fatal(err)
	}
	if d := e.row(r).Admin; d.PagesRead != 2 || d.Used.Input != 9000 { // the failed call counts, as it may be billed
		t.Fatalf("%+v", d)
	}
	// The other way to read would lose nothing here, no passage being translated; and back.
	first := e.row(r).Admin.Estimate
	e.restart()
	e.start(r, "fre")
	if d := e.row(r).Admin; d.Estimate.Input >= first.Input {
		t.Fatalf("the pages read are counted again: %+v", d)
	}
	if err := e.run(true); err != nil {
		t.Fatal(err)
	}
	got := e.text(r, tr)
	for _, want := range []string{"THE MANUAL", "IT BEGINS HERE &amp; NOW.", "A <i>THIRD</i> […] PAGE.", "<img"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q not in %s", want, got)
		}
	}
	if d := e.row(r).Admin; e.row(r).Status != translate.Done || d.Kept != 0 || e.m.looks != 5 {
		t.Fatalf("%d %+v", e.m.looks, d)
	}

	// Another language, and the book's own words: nothing is looked at again.
	calls := len(e.m.calls)
	own := e.start(r, translate.AsRead)
	if err := e.run(true); err != nil {
		t.Fatal(err)
	}
	if got := e.text(r, own); !strings.Contains(got, "It begins here &amp; now.") || !strings.Contains(got, "<i>third</i>") {
		t.Fatal(got)
	}
	if e.m.looks != 5 || len(e.m.calls) != calls {
		t.Fatal("asked again", e.m.looks)
	}
	if err := e.tr.Delete(e.ctx, e.boss, r.ID, tr); err != nil {
		t.Fatal(err)
	}
	e.start(r, "ger")
	if d := e.row2(r, "ger"); d.PagesRead != 4 {
		t.Fatalf("%+v", d)
	}
	v, _ = e.tr.View(e.ctx, e.boss, r.ID)
	for _, x := range v.Items {
		x, _ := id.Decode(id.File, x.ID)
		if err := e.tr.Delete(e.ctx, e.boss, r.ID, x); err != nil {
			t.Fatal(err)
		}
	}
	if v, _ = e.tr.Prepare(e.ctx, e.boss, r.ID, r.Files[0].ID, "fre", true); v.Items[0].Admin.PagesRead != 0 {
		t.Fatal("kept with no translation left")
	}
}

func (e *env) row2(r books.Record, language string) translate.Detail {
	e.Helper()
	v, _ := e.tr.View(e.ctx, e.boss, r.ID)
	for _, x := range v.Items {
		if x.Language == language {
			return *x.Admin
		}
	}
	e.Fatal("no " + language)
	return translate.Detail{}
}

// A page the model will not read stays as its picture, and is told; too many end the run.
func TestPictureRefused(t *testing.T) {
	e := newEnv(t)
	e.pictures = true
	r := e.add(e.lib, "scan.pdf", scanned(6))
	e.m.look = func(n int) (string, error) {
		if n == 2 || n > 6 {
			return "", llm.ErrDeclined
		}
		return says(fmt.Sprintf(`{"text":"Page number %d.","level":0,"continues":false}`, n)), nil
	}
	tr := e.start(r, translate.AsRead)
	if err := e.run(true); err != nil {
		t.Fatal(err)
	}
	if got := e.text(r, tr); !strings.Contains(got, "Page number 3.") || strings.Count(got, "<img") != 1 {
		t.Fatal(got)
	}
	if d := e.row(r).Admin; d.Kept != 1 || d.PagesRead != 5 {
		t.Fatalf("%+v", d)
	}

	blind := e.add(e.lib, "other.pdf", scanned(7))
	e.m.look = func(int) (string, error) { return "", &llm.Fault{Code: llm.FaultRequest} }
	e.start(blind, "fre")
	if err := e.run(true); err == nil || err.Error() != "ai_pictures_refused" || e.row(blind).Admin.Code != "ai_pictures_refused" {
		t.Fatal(err)
	}
}

// Each way to read has its books.
func TestWaysToRead(t *testing.T) {
	e := newEnv(t)
	typed := e.add(e.lib, "typed.pdf", booktest.PDF{Title: "Typed", Pages: []string{"The words of the first page.", "The words of the second page."}}.Build())
	if _, err := e.tr.Prepare(e.ctx, e.boss, typed.ID, typed.Files[0].ID, "fre", true); code(err) != "pdf_no_scan" {
		t.Fatal(err)
	}
	if _, err := e.tr.Prepare(e.ctx, e.boss, typed.ID, typed.Files[0].ID, translate.AsRead, false); code(err) != "validation_failed" {
		t.Fatal(err)
	}
	book := e.add(e.lib, "a.epub", booktest.EPUB{Title: "A"}.Build())
	if _, err := e.tr.Prepare(e.ctx, e.boss, book.ID, book.Files[0].ID, "fre", true); code(err) != "pdf_no_scan" {
		t.Fatal(err)
	}
	// A text hidden under the scans is read as it is, and said to be so.
	pages := []string{"The words a machine read here.", "And those of the second page here."}
	r := e.add(e.lib, "hidden.pdf", booktest.PDF{Title: "Hidden", Scan: booktest.JPEG(612, 792), Scans: 2, Pages: pages}.Build())
	e.start(r, "fre")
	if d := e.row(r).Admin; !d.Scan || d.Pictures {
		t.Fatalf("%+v", d)
	}
	if err := e.run(true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.m.system, "stamp") {
		t.Fatal("the model is not told of the scan")
	}
	if l, _ := os.ReadDir(e.out); len(l) != 1 {
		t.Fatal(l)
	}
}
