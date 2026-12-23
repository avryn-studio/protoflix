package pdfinfo_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"protoflix/server/internal/books/booktest"
	"protoflix/server/internal/books/pdfinfo"
)

func readText(t *testing.T, p booktest.PDF) (pdfinfo.Doc, error) {
	t.Helper()
	b := p.Build()
	return pdfinfo.ReadText(context.Background(), bytes.NewReader(b), int64(len(b)))
}

// at writes a line at a place.
func at(x, y, size float64, s string) string {
	return fmt.Sprintf("BT /F1 %g Tf %g %g Td (%s) Tj ET\n", size, x, y, s)
}

func texts(d pdfinfo.Doc) []string {
	var out []string
	for _, b := range d.Blocks {
		out = append(out, strings.Repeat("#", b.Level)+b.Text)
	}
	return out
}

func TestReadText(t *testing.T) {
	lines := []string{"The first line of a paragraph that runs", "to the edge of the page and cuts a won-", "derful word, then a well-known one that", "ends here."}
	page := func(n int, body string) string {
		return at(200, 760, 9, "My Book "+strings.Repeat("I", n)) + body + at(300, 30, 9, fmt.Sprint(n))
	}
	var one, two strings.Builder
	one.WriteString(at(72, 700, 24, "Chapter One"))
	for i, l := range lines {
		one.WriteString(at(72, 660-14*float64(i), 11, l))
	}
	one.WriteString(at(72, 560, 11, "This sentence goes on after the page is"))
	two.WriteString(at(72, 700, 11, "turned, and the page number is no part."))
	header := func(n int, b string) string { return strings.Replace(page(n, b), strings.Repeat("I", n), "", 1) }
	d, err := readText(t, booktest.PDF{Title: "T", Author: "A", Packed: true, Draw: []string{header(1, one.String()), header(2, two.String()), header(3, at(72, 700, 11, "The end of the book."))}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"#Chapter One", "The first line of a paragraph that runs to the edge of the page and cuts a wonderful word, then a well-known one that ends here.",
		"This sentence goes on after the page is turned, and the page number is no part.", "The end of the book."}
	if got := texts(d); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("%q", got)
	}
	if d.Title != "T" || d.Pages != 3 {
		t.Errorf("%+v", d)
	}
}

func TestReadColumns(t *testing.T) {
	var b strings.Builder
	b.WriteString(at(72, 740, 20, "A title across the whole of this page"))
	for i := range 8 {
		y := 700 - 13*float64(i)
		b.WriteString(at(72, y, 10, fmt.Sprintf("left column of the page, line %c", 'a'+i)))
		b.WriteString(at(320, y, 10, fmt.Sprintf("right column of the page, line %c", 'a'+i)))
	}
	d, err := readText(t, booktest.PDF{Draw: []string{b.String()}})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(texts(d), "|")
	if l, r := strings.Index(got, "left column of the page, line h"), strings.Index(got, "right column of the page, line a"); l < 0 || r < l || !strings.HasPrefix(got, "#A title") {
		t.Error(got)
	}
}

func TestReadGlyphs(t *testing.T) {
	// An accent drawn by its name, a ligature, a kerned word, spaces made by moving.
	d, err := readText(t, booktest.PDF{Font: "/Subtype /Type1 /BaseFont /ABCDEF+CMR10 /FirstChar 1 /Widths [500 500] /Encoding << /Differences [1 /eacute /f_i] >>",
		Draw: []string{"BT /F1 12 Tf 72 700 Td [(L) 20 (\\001t\\001) -400 (de) -350 (\\002n)] TJ ET\n" + at(72, 600, 12, strings.Repeat("mots du livre ", 5))}})
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Blocks[0].Text; got != "Lété de fin" {
		t.Errorf("%q", got)
	}
}

func TestReadRotatedPage(t *testing.T) {
	d, err := readText(t, booktest.PDF{Draw: []string{"BT /F1 12 Tf 0 1 -1 0 300 72 Tm (A page laid on its side, read all the same) Tj ET BT /F1 12 Tf 0 1 -1 0 314 72 Tm (and its second line, below the first one.) Tj ET"}})
	if err != nil || len(d.Blocks) != 1 || !strings.HasPrefix(d.Blocks[0].Text, "A page laid") {
		t.Fatalf("%v %q", err, texts(d))
	}
}

func TestReadRefusals(t *testing.T) {
	long := strings.Repeat("words enough to be a page ", 6)
	for name, c := range map[string]struct {
		pdf  booktest.PDF
		want error
	}{
		"scanned":   {booktest.PDF{Scan: booktest.JPEG(612, 792), Pages: []string{""}}, pdfinfo.ErrScanned},
		"password":  {booktest.PDF{Encrypt: "/Filter /Standard /V 2"}, pdfinfo.ErrLocked},
		"no letter": {booktest.PDF{Font: "/Subtype /Type0 /BaseFont /X /Encoding /Identity-H", Pages: []string{long}}, pdfinfo.ErrNoLetters},
	} {
		if _, err := readText(t, c.pdf); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := readText(t, booktest.PDF{Encrypt: "/Filter /EBX_HANDLER"}); err == nil {
		t.Error("protected")
	}
	if _, err := pdfinfo.ReadText(context.Background(), strings.NewReader("hello"), 5); !errors.Is(err, pdfinfo.ErrInvalid) {
		t.Error(err)
	}
}

func TestReadOutline(t *testing.T) {
	d, err := readText(t, booktest.PDF{Pages: []string{"First page of the book", "Second page of the book", "Third page of the book"}, Catalog: "/Outlines 100 0 R /Names << /Dests << /Names [(b) << /D [14 0 R /Fit] >>] >> >>",
		Extra: []string{"<< /First 101 0 R >>", "<< /Title (One) /Dest [10 0 R /Fit] /Next 102 0 R >>", "<< /Title (Two) /A << /S /GoTo /D (b) >> /Next 101 0 R >>"}})
	if err != nil || len(d.Marks) != 2 || d.Marks[1] != (pdfinfo.Mark{Title: "Two", Page: 2}) {
		t.Fatalf("%v %+v", err, d.Marks)
	}
}

// A file cut or scrambled anywhere gives an error or a text, never a crash.
func TestReadBroken(t *testing.T) {
	b := booktest.PDF{Packed: true, Pages: []string{"One page of words", "Another page"}}.Build()
	for i := 0; i < len(b); i += 7 {
		c := bytes.Clone(b)
		c[i] ^= 0x5A
		_, _ = pdfinfo.ReadText(context.Background(), bytes.NewReader(c), int64(len(c)))
		_, _ = pdfinfo.ReadText(context.Background(), bytes.NewReader(b[:i]), int64(i))
	}
}
