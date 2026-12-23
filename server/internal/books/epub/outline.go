package epub

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Outline is what a reader needs before the first page.
type Outline struct {
	Lengths []int // of each chapter's text, in UTF-16 units
	TOC     []Place
}

// Place is a line of the table of contents and where it leads.
type Place struct {
	Title    string  `json:"title"`
	Chapter  int     `json:"chapter"`
	Offset   int     `json:"offset"`
	Children []Place `json:"children,omitempty"`
}

// bounded says whether the whole text may be read. An entry never gives more than its
// header says: archive/zip stops there.
func (b *Book) bounded() bool {
	left := uint64(maxBookText)
	for _, n := range b.spine {
		size := b.files[b.items[n].path].UncompressedSize64
		if size > left {
			return false
		}
		left -= size
	}
	return true
}

// Outline reads every chapter once. One that cannot be read counts for nothing.
func (b *Book) Outline() (Outline, error) {
	o := Outline{Lengths: make([]int, len(b.spine)), TOC: []Place{}}
	anchors := make([]map[string]int, len(b.spine))
	if !b.bounded() {
		return Outline{}, ErrTooLarge
	}
	for i := range b.spine {
		c, err := b.clean(i, true)
		if _, disk := errors.AsType[*fs.PathError](err); disk {
			return Outline{}, err // the disk, not the chapter: read again later
		}
		if err != nil {
			continue
		}
		o.Lengths[i], anchors[i] = c.Length, c.Anchors
	}
	var conv func([]TOCEntry) []Place
	conv = func(in []TOCEntry) []Place {
		var out []Place
		for _, e := range in {
			p := Place{Title: e.Title, Chapter: e.Chapter, Children: conv(e.Children)}
			if e.Chapter >= 0 {
				p.Offset = anchors[e.Chapter][e.Anchor]
			}
			out = append(out, p)
		}
		return out
	}
	if t := conv(b.TOC); t != nil {
		o.TOC = t
	}
	return o, nil
}

// Hit is a passage found.
type Hit struct {
	Chapter int    `json:"chapter"`
	Offset  int    `json:"offset"` // UTF-16 units from the chapter's start
	Length  int    `json:"length"`
	Before  string `json:"before"`
	Match   string `json:"match"`
	After   string `json:"after"`
}

// foldAll is fold, where a letter written as two counts for both: "coeur" finds "cœur", as in the
// catalogue (books.Fold).
func foldAll(r rune) []rune {
	switch r {
	case 'œ', 'Œ':
		return []rune("oe")
	case 'æ', 'Æ':
		return []rune("ae")
	case 'ß', 'ẞ':
		return []rune("ss")
	}
	return []rune{fold(r)}
}

// fold lowers a letter and drops its accents.
func fold(r rune) rune {
	if r < 0x80 {
		if 'A' <= r && r <= 'Z' {
			return r + 32
		}
		return r
	}
	switch r {
	case '’', '‘', 'ʼ':
		return '\''
	case '\u00a0', '\u202f', '\u2009':
		return ' '
	}
	d := norm.NFD.String(string(unicode.ToLower(r)))
	for _, x := range d {
		return x
	}
	return r
}

// Search finds a text in the book, whatever its case and accents, at most limit times.
func (b *Book) Search(ctx context.Context, q string, limit int) (hits []Hit, more bool, err error) {
	var want []rune
	for _, r := range strings.Join(strings.Fields(norm.NFC.String(q)), " ") {
		want = append(want, foldAll(r)...)
	}
	if len(want) == 0 {
		return nil, false, nil
	}
	if !b.bounded() {
		return nil, false, ErrTooLarge
	}
	for n := range b.spine {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		c, err := b.clean(n, true)
		if err != nil {
			continue
		}
		text := []rune(c.Text)
		// Runs of blanks count for one, wherever a line was cut; soft hyphens for none.
		folded, at := make([]rune, 0, len(text)), make([]int, 0, len(text))
		for i, r := range text {
			f := fold(r)
			if r == '\u00ad' {
				continue
			}
			if unicode.IsSpace(f) {
				f = ' '
				if len(folded) > 0 && folded[len(folded)-1] == ' ' {
					continue
				}
			}
			if r < 0x80 || f == ' ' {
				folded, at = append(folded, f), append(at, i)
				continue
			}
			for _, x := range foldAll(r) {
				folded, at = append(folded, x), append(at, i)
			}
		}
		units, done := 0, 0 // UTF-16 units before text[done]
		for _, i := range occurrences(folded, want) {
			if len(hits) >= limit {
				return hits, true, nil
			}
			from, to := at[i], at[i+len(want)-1]+1
			units += UTF16Len(string(text[done:from]))
			done = from
			hits = append(hits, Hit{Chapter: n, Offset: units, Length: UTF16Len(string(text[from:to])),
				Before: excerpt(text[max(0, from-60):from], from > 60, false), Match: oneLine(string(text[from:to]), 200),
				After: excerpt(text[to:min(len(text), to+90)], false, to+90 < len(text))})
		}
	}
	return hits, false, nil
}

// occurrences finds want in text without overlap (Knuth, Morris and Pratt: a book of one
// repeated letter costs no more than another).
func occurrences(text, want []rune) []int {
	fail := make([]int, len(want))
	for i, k := 1, 0; i < len(want); i++ {
		for k > 0 && want[i] != want[k] {
			k = fail[k-1]
		}
		if want[i] == want[k] {
			k++
		}
		fail[i] = k
	}
	var out []int
	for i, k := 0, 0; i < len(text); i++ {
		for k > 0 && text[i] != want[k] {
			k = fail[k-1]
		}
		if text[i] == want[k] {
			k++
		}
		if k == len(want) {
			out = append(out, i-len(want)+1)
			k = 0
		}
	}
	return out
}

func excerpt(r []rune, cutBefore, cutAfter bool) string {
	s := string(r)
	lead, trail := s != strings.TrimLeftFunc(s, unicode.IsSpace), s != strings.TrimRightFunc(s, unicode.IsSpace)
	s = strings.Join(strings.Fields(s), " ")
	if lead && !cutBefore {
		s = " " + s
	}
	if trail && !cutAfter {
		s += " "
	}
	if cutBefore {
		s = "…" + s
	}
	if cutAfter {
		s += "…"
	}
	return s
}
