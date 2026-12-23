package pdfinfo

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Reasons a PDF's text cannot be taken out (ADR 0076).
var (
	ErrScanned   = errors.New("pdfinfo: pages are pictures, without a text")
	ErrLocked    = errors.New("pdfinfo: the file asks for a password")
	ErrNoLetters = errors.New("pdfinfo: the file does not say which letters it draws")
	ErrDirection = errors.New("pdfinfo: a script written from right to left")
	ErrTooLong   = errors.New("pdfinfo: past the size allowed")
)

// Block is a paragraph, a heading (Level 1 to 3) or a picture.
type Block struct {
	Page    int // from 0
	Text    string
	Level   int
	Picture []byte
	Media   string
	// Marked: the text holds <i> and <b>, as a model wrote them.
	Marked bool

	size, top, left, right float64
	bold, open             bool // open: its last line runs to the edge
	hyphen                 bool
}

// Mark is a line of the file's own table of contents.
type Mark struct {
	Title string
	Page  int
}

// Doc is the text of a PDF, in reading order.
type Doc struct {
	Title, Author, Language string
	Pages                   int
	Blocks                  []Block
	Marks                   []Mark // first level
	// Hidden: the pages are scans, over a text some machine read off them. A stamp or a
	// stain left nonsense in it.
	Hidden bool
}

const (
	maxPages      = 5000
	maxPicture    = 24 << 20
	maxPictures   = 128 << 20 // in all
	maxPhotoSide  = 12000
	maxTextLetter = 20_000_000 // letters of a book
)

// every page: far more is read than for a glance.
var whole = bounds{loads: 400_000, packs: 4096, unpacked: 1 << 30}

// openPages opens a PDF anyone may read, and lists its pages.
func openPages(r io.ReaderAt, size int64) (*file, []page, dict, error) {
	f, err := openAt(r, size, 4<<30, whole)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := f.sections(); err != nil {
		return nil, nil, nil, ErrInvalid
	}
	if enc, ok := f.get(f.trailer["Encrypt"]).(dict); ok {
		if n, _ := f.get(enc["Filter"]).(name); n != "Standard" {
			return nil, nil, nil, &ProtectedError{Scheme: "unknown"}
		}
		return nil, nil, nil, ErrLocked
	}
	root, _ := f.get(f.trailer["Root"]).(dict)
	pages := f.pages(root["Pages"])
	if len(pages) == 0 {
		return nil, nil, nil, ErrInvalid
	}
	if len(pages) > maxPages {
		return nil, nil, nil, ErrTooLong
	}
	return f, pages, root, nil
}

// book is a PDF of which every page was gone through.
type book struct {
	f      *file
	root   dict
	pages  []page
	sheets []sheet
	photos [][]photo
	doc    Doc
	// letters told, those nobody can tell, those that run to the left, and pictures.
	known, unknown, rtl, pictures int
}

func openBook(ctx context.Context, r io.ReaderAt, size int64) (*book, error) {
	f, pages, root, err := openPages(r, size)
	if err != nil {
		return nil, err
	}
	b := &book{f: f, root: root, pages: pages, sheets: make([]sheet, len(pages)), photos: make([][]photo, len(pages)),
		doc: Doc{Language: f.text(root["Lang"]), Pages: len(pages)}}
	if info, ok := f.get(f.trailer["Info"]).(dict); ok {
		b.doc.Title, b.doc.Author = f.text(info["Title"]), f.text(info["Author"])
	}
	fonts, ops, letters := map[int]*font{}, 0, 0
	for i, pg := range pages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ops = 0
		f.values = 0 // the bound is a page's: a book has many
		p := &painter{f: f, fonts: fonts, ops: &ops}
		p.run(f.contents(pg.dict), pg.res, identity, 0)
		b.unknown += p.unknown
		b.pictures += len(p.photos)
		for _, l := range p.letters {
			for _, r := range l.text {
				if unicode.IsLetter(r) {
					b.known++
					if unicode.In(r, unicode.Hebrew, unicode.Arabic, unicode.Syriac, unicode.Thaana) {
						b.rtl++
					}
				}
			}
		}
		if letters += len(p.letters); letters > maxTextLetter {
			return nil, ErrTooLong
		}
		b.photos[i] = p.photos
		b.sheets[i] = layOut(p, i)
		x, y, x2, y2, _ := f.box(pg)
		b.sheets[i].area = (x2 - x) * (y2 - y)
	}
	return b, nil
}

// judge says why the text cannot be taken as it is.
func (b *book) judge() error {
	switch {
	case b.unknown > (b.known+b.unknown)/5 && b.unknown > 50:
		return ErrNoLetters
	case b.known < 20*min(len(b.pages), 5) && b.known < 100 && b.pictures > 0:
		return ErrScanned
	case b.known == 0:
		return ErrScanned
	case b.rtl*3 > b.known:
		return ErrDirection
	}
	// Scans among typed pages: a book missing half its pages is no translation of it.
	blank := 0
	for _, s := range b.sheets {
		if s.scan {
			blank++
		}
	}
	if blank*4 > len(b.sheets) {
		return ErrScanned
	}
	return nil
}

// ReadText takes the text out of a PDF. What the page draws that is no letter nor
// photograph is lost: rules, tables' borders, drawings.
func ReadText(ctx context.Context, r io.ReaderAt, size int64) (Doc, error) {
	b, err := openBook(ctx, r, size)
	if err != nil {
		return Doc{}, err
	}
	if err := b.judge(); err != nil {
		return Doc{}, err
	}
	under := 0
	for _, s := range b.sheets {
		if s.covered() {
			under++
		}
	}
	b.doc.Hidden = under*2 > len(b.sheets)
	b.doc.Blocks = compose(b.sheets)
	b.f.pictures(b.sheets, &b.doc)
	b.doc.Marks = b.f.marks(b.root, b.pages)
	return b.doc, nil
}

type page struct {
	num int
	dict
	res dict
	box dict // its boxes and its turn, which a page may leave to its parents
}

// pages lists the pages in order.
func (f *file) pages(v any) []page {
	var out []page
	seen := map[int]bool{}
	var walk func(v any, res, box dict, depth int)
	walk = func(v any, res, box dict, depth int) {
		num := 0
		if r, ok := v.(ref); ok {
			if num = r.num; seen[num] {
				return
			}
			seen[num] = true
		}
		n, _ := f.get(v).(dict)
		if n == nil || depth > 40 || len(out) > maxPages {
			return
		}
		if own, ok := f.get(n["Resources"]).(dict); ok {
			res = own
		}
		own := dict{}
		for _, k := range []name{"MediaBox", "CropBox", "Rotate"} {
			if own[k] = n[k]; own[k] == nil {
				own[k] = box[k]
			}
		}
		if kids, ok := f.get(n["Kids"]).([]any); ok {
			for _, k := range kids {
				walk(k, res, own, depth+1)
			}
			return
		}
		out = append(out, page{num, n, res, own})
	}
	walk(v, dict{}, dict{}, 0)
	return out
}

/* ---------- a page ---------- */

// chunk is a text without a wide gap, on one line.
type chunk struct {
	text     string
	x, x2, y float64
	size     float64
	bold     bool
	n        int
}

// row is a line of a column.
type row struct {
	chunk
	column int
	left   float64 // the column's edges
	right  float64
}

type sheet struct {
	n      int
	rows   []row
	photos []photo
	turned int
	scan   bool // a picture for the whole page, and no text
	area   float64
}

// covered: one picture lies over the page.
func (s sheet) covered() bool {
	return slices.ContainsFunc(s.photos, s.over)
}

func (s sheet) over(ph photo) bool {
	return s.area > 0 && (ph.x2-ph.x)*(ph.y2-ph.y) >= 0.8*s.area
}

func layOut(p *painter, n int) sheet {
	letters, way := upright(p.letters)
	s := sheet{n: n, turned: way}
	chunks := chunksOf(letters)
	s.rows = rowsOf(chunks)
	words := 0
	for _, r := range s.rows {
		words += r.n
	}
	for _, ph := range p.photos {
		x, y := turn(ph.x, ph.y, way)
		x2, y2 := turn(ph.x2, ph.y2, way)
		ph.x, ph.x2, ph.y, ph.y2 = min(x, x2), max(x, x2), min(y, y2), max(y, y2)
		s.photos = append(s.photos, ph)
	}
	if words < 20 {
		for _, ph := range s.photos {
			s.scan = s.scan || ph.x2-ph.x > 300 && ph.y2-ph.y > 400
		}
	}
	return s
}

func wide(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana)
}

func lastRune(s string) rune  { r, _ := utf8.DecodeLastRuneInString(s); return r }
func firstRune(s string) rune { r, _ := utf8.DecodeRuneInString(s); return r }

// chunksOf joins the letters in the order they are drawn, which is nearly always that
// of the line.
func chunksOf(l []letter) []chunk {
	var out []chunk
	var c chunk
	var text strings.Builder
	space := false
	flush := func() {
		if c.text = strings.TrimSpace(text.String()); c.text != "" {
			out = append(out, c)
		}
		text.Reset()
		c, space = chunk{}, false
	}
	for _, a := range l {
		if strings.TrimSpace(a.text) == "" {
			if text.Len() > 0 {
				space = true
			}
			continue
		}
		gap := a.x - c.x2
		if text.Len() > 0 && (math.Abs(a.y-c.y) > 0.5*max(a.size, c.size) || gap > 1.3*c.size || gap < -0.6*c.size) {
			flush()
		}
		if text.Len() == 0 {
			c = chunk{x: a.x, x2: a.x2, y: a.y, size: a.size, bold: a.bold}
		} else if (space || gap > 0.17*c.size) && !strings.HasSuffix(text.String(), " ") {
			text.WriteByte(' ')
		}
		space = false
		text.WriteString(a.text)
		if a.size > c.size { // a small raised figure does not set the line
			c.size, c.y = a.size, a.y
		}
		c.x2, c.bold = max(c.x2, a.x2), c.bold && a.bold
		c.n++
	}
	flush()
	return out
}

// rowsOf puts the chunks of a page in reading order: top to bottom, but one column
// after the other where there are some.
func rowsOf(chunks []chunk) []row {
	slices.SortStableFunc(chunks, func(a, b chunk) int {
		switch {
		case a.y > b.y:
			return -1
		case a.y < b.y:
			return 1
		}
		return 0
	})
	var lines [][]chunk
	for _, c := range chunks {
		if n := len(lines); n > 0 {
			if l := lines[n-1][0]; math.Abs(l.y-c.y) < 0.45*max(l.size, c.size) {
				lines[n-1] = append(lines[n-1], c)
				continue
			}
		}
		lines = append(lines, []chunk{c})
	}
	for _, l := range lines {
		slices.SortStableFunc(l, func(a, b chunk) int {
			if a.x < b.x {
				return -1
			}
			return 1
		})
	}
	var out []row
	column := 0
	columns(lines, 0, &column, &out)
	return out
}

// gutter is the widest band no chunk crosses, with enough text on each side.
func gutter(lines [][]chunk) (at float64, ok bool) {
	type span struct{ x, x2 float64 }
	var spans []span
	size := 0.0
	for _, l := range lines {
		for _, c := range l {
			spans = append(spans, span{c.x, c.x2})
			size = max(size, c.size)
		}
	}
	slices.SortFunc(spans, func(a, b span) int {
		if a.x < b.x {
			return -1
		}
		return 1
	})
	left, end := spans[0].x, spans[0].x2
	right := end
	for _, s := range spans {
		right = max(right, s.x2)
	}
	best := 0.0
	for _, s := range spans[1:] {
		if w := s.x - end; w > best && w >= 0.7*size && end-left > 0.2*(right-left) && right-s.x > 0.2*(right-left) {
			best, at = w, (s.x+end)/2
		}
		end = max(end, s.x2)
	}
	if best == 0 {
		return 0, false
	}
	a, b := 0, 0
	for _, l := range lines {
		if l[0].x < at {
			a++
		}
		if l[len(l)-1].x > at {
			b++
		}
	}
	return at, a >= 4 && b >= 4
}

func columns(lines [][]chunk, depth int, column *int, out *[]row) {
	single := func(l [][]chunk) {
		if len(l) == 0 {
			return
		}
		*column++
		first := len(*out)
		left, right := math.Inf(1), math.Inf(-1)
		for _, cs := range l {
			r := row{chunk: cs[0], column: *column}
			for _, c := range cs[1:] {
				if c.x-r.x2 > 0.17*max(r.size, c.size) {
					r.text += " "
				}
				r.text += c.text
				if c.size > r.size {
					r.size, r.y = c.size, c.y
				}
				r.x2, r.bold, r.n = max(r.x2, c.x2), r.bold && c.bold, r.n+c.n
			}
			left, right = min(left, r.x), max(right, r.x2)
			*out = append(*out, r)
		}
		for i := first; i < len(*out); i++ {
			(*out)[i].left, (*out)[i].right = left, right
		}
	}
	if depth > 3 || len(lines) < 4 || len(lines) > 400 {
		single(lines)
		return
	}
	from := 0 // of the lines that run across the page
	for i := 0; i+4 <= len(lines); {
		// Lines that share a gutter, as far down as they do.
		end := 0
		var at float64
		for j := i + 4; j <= len(lines); j++ {
			x, ok := gutter(lines[i:j])
			if !ok {
				if end > 0 || j > i+12 {
					break
				}
				continue
			}
			end, at = j, x
		}
		if end == 0 {
			i++
			continue
		}
		single(lines[from:i])
		var a, b [][]chunk
		for _, l := range lines[i:end] {
			k := slices.IndexFunc(l, func(c chunk) bool { return c.x > at })
			if k < 0 {
				k = len(l)
			}
			if k > 0 {
				a = append(a, l[:k])
			}
			if k < len(l) {
				b = append(b, l[k:])
			}
		}
		columns(a, depth+1, column, out)
		columns(b, depth+1, column, out)
		i, from = end, end
	}
	single(lines[from:])
}

/* ---------- the book ---------- */

// folio is a line that only tells the page.
func folio(s string) bool {
	n := 0
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		switch {
		case w == "page" || w == "p" || w == "of" || w == "sur" || w == "seite":
		case allDigits(w) && len(w) <= 4, strings.Trim(w, "ivxlc") == "" && len(w) <= 7:
			n++
		default:
			return false
		}
	}
	return n == 1 || n == 2
}

// running is a header as it repeats: its figures aside.
func running(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsDigit(r), unicode.IsSpace(r):
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// edges drops the headers and footers.
func edges(sheets []sheet) {
	count := map[string]int{}
	each := func(s *sheet, do func(i int, key string)) {
		order := make([]int, len(s.rows))
		for i := range order {
			order[i] = i
		}
		slices.SortStableFunc(order, func(a, b int) int {
			if s.rows[a].y > s.rows[b].y {
				return -1
			}
			return 1
		})
		n := len(order)
		for k := range min(2, n) {
			do(order[k], "a"+running(s.rows[order[k]].text))
			if n-1-k >= 2 {
				do(order[n-1-k], "z"+running(s.rows[order[n-1-k]].text))
			}
		}
	}
	for i := range sheets {
		each(&sheets[i], func(_ int, key string) {
			if len(key) > 1 {
				count[key]++
			}
		})
	}
	for i := range sheets {
		s := &sheets[i]
		if len(s.rows) < 3 && len(sheets) < 3 {
			continue
		}
		drop := map[int]bool{}
		each(s, func(k int, key string) {
			if count[key] >= 3 || folio(s.rows[k].text) {
				drop[k] = true
			}
		})
		var kept []row
		for k, r := range s.rows {
			if !drop[k] {
				kept = append(kept, r)
			}
		}
		s.rows = kept
	}
}

func ends(s string) bool {
	s = strings.TrimRight(s, "»”\"’')] ")
	return s == "" || strings.ContainsRune(".!?…:;。！？", lastRune(s))
}

// compose makes paragraphs of the lines.
func compose(sheets []sheet) []Block {
	edges(sheets)
	sizes, words := map[int]int{}, map[string]bool{}
	leads := map[int]int{}
	for _, s := range sheets {
		for i, r := range s.rows {
			sizes[int(math.Round(r.size*4))] += r.n
			if i > 0 && s.rows[i-1].column == r.column && math.Abs(s.rows[i-1].size-r.size) < 0.1*r.size {
				leads[int(math.Round((s.rows[i-1].y-r.y)/r.size*20))]++
			}
			for _, w := range strings.Fields(r.text) {
				words[strings.ToLower(strings.Trim(w, ".,;:!?«»“”\"()"))] = true
			}
		}
	}
	most := func(m map[int]int, by float64, usual float64) float64 {
		best, n := 0, 0
		for k, v := range m {
			if v > n || v == n && k < best {
				best, n = k, v
			}
		}
		if n == 0 {
			return usual
		}
		return float64(best) / by
	}
	body, lead := most(sizes, 4, 10), min(2, most(leads, 20, 1.2)) // few lines say little of it

	var out []Block
	for _, s := range sheets {
		var last row
		for i, r := range s.rows {
			fresh := i == 0 || r.column != last.column
			if !fresh {
				gap := (last.y - r.y) / max(r.size, last.size)
				ind := r.x - r.left
				switch {
				case math.Abs(r.size-last.size) > 0.08*max(r.size, last.size), r.bold != last.bold && (r.size > 1.04*body || ends(last.text) || last.bold && last.x2 < last.right-3*last.size):
					fresh = true
				case gap > max(1.35*lead, lead+0.35):
					fresh = true
				case ind > 0.8*r.size && last.x-last.left < 0.4*r.size && ind < 6*r.size: // a first line set in
					fresh = true
				case last.x2 < last.right-2.5*last.size && ends(last.text):
					fresh = true
				}
			}
			last = r
			if fresh {
				out = append(out, Block{Page: s.n, Text: r.text, size: r.size, bold: r.bold, top: r.y + r.size, left: r.left, right: r.right})
			} else {
				b := &out[len(out)-1]
				b.join(r.text, words)
				b.bold = b.bold && r.bold
			}
			b := &out[len(out)-1]
			b.open = r.x2 > r.right-2.5*r.size
		}
	}
	// Headings: larger than the text, or short and bold.
	var large []int
	level := func(b Block) bool {
		n := utf8.RuneCountInString(b.Text)
		return n <= 200 && strings.IndexFunc(b.Text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0 && b.size >= 1.15*body
	}
	for _, b := range out {
		if k := int(math.Round(b.size)); level(b) && !slices.Contains(large, k) {
			large = append(large, k)
		}
	}
	slices.Sort(large)
	slices.Reverse(large)
	for i := range out {
		b := &out[i]
		if level(*b) {
			b.Level = min(3, slices.Index(large, int(math.Round(b.size)))+1)
		} else if b.bold && utf8.RuneCountInString(b.Text) <= 100 && !ends(b.Text) && !b.open && hasLetter(b.Text) {
			b.Level = 3
		}
	}
	// A sentence that goes on in the next column or page.
	joined := out[:0]
	for _, b := range out {
		if n := len(joined); n > 0 && b.Level == 0 {
			p := &joined[n-1]
			if p.Level == 0 && (p.Page != b.Page || p.left != b.left) && b.Page <= p.Page+1 && math.Abs(p.size-b.size) < 0.08*b.size &&
				!ends(p.Text) && (unicode.IsLower(firstRune(b.Text)) || strings.HasSuffix(p.Text, "-")) {
				p.join(b.Text, words)
				p.left, p.open = b.left, b.open
				p.Page = min(p.Page, b.Page)
				continue
			}
		}
		joined = append(joined, b)
	}
	return joined
}

func hasLetter(s string) bool { return strings.IndexFunc(s, unicode.IsLetter) >= 0 }

// join adds a line, a word cut at its end made whole again.
func (b *Block) join(line string, words map[string]bool) {
	prev := b.Text
	switch lastRune(prev) {
	case '\u00ad':
		b.Text = strings.TrimSuffix(prev, "\u00ad") + line
		return
	case '-', '‐':
		cut := strings.TrimRight(prev, "-‐")
		if cut != prev && hasLetter(string(lastRune(cut))) && unicode.IsLower(firstRune(line)) {
			head, tail := cut[strings.LastIndexAny(cut, " '’")+1:], line
			if i := strings.IndexAny(tail, " .,;:!?»”)"); i >= 0 {
				tail = tail[:i]
			}
			// « peut-être », written so elsewhere, keeps its hyphen.
			whole := strings.ToLower(head + tail)
			if words[strings.ToLower(head+"-"+tail)] && !words[whole] {
				b.Text = prev + line
			} else {
				b.Text = cut + line
			}
			return
		}
		b.Text = prev + line
		return
	}
	if wide(lastRune(prev)) && wide(firstRune(line)) {
		b.Text = prev + line
		return
	}
	b.Text = prev + " " + line
}

/* ---------- pictures and table of contents ---------- */

// pictures puts the photographs back near where they stood.
func (f *file) pictures(sheets []sheet, d *Doc) {
	uses := map[int]int{}
	for _, s := range sheets {
		for _, ph := range s.photos {
			uses[ph.num]++
		}
	}
	total := 0
	add := map[int][]Block{} // before this block
	first := map[int]int{}
	for i := len(d.Blocks) - 1; i >= 0; i-- {
		first[d.Blocks[i].Page] = i
	}
	next := len(d.Blocks)
	start := make([]int, len(sheets)+1)
	start[len(sheets)] = next
	for p := len(sheets) - 1; p >= 0; p-- {
		if i, ok := first[p]; ok {
			next = i
		}
		start[p] = next
	}
	for _, s := range sheets {
		text := 0
		for _, r := range s.rows {
			text += r.n
		}
		for _, ph := range s.photos {
			w, h := ph.x2-ph.x, ph.y2-ph.y
			// A rule, a logo on every page, the scan under a hidden text: no illustration.
			if w < 40 || h < 40 || ph.num != 0 && uses[ph.num] >= 3 || text > 200 && s.over(ph) {
				continue
			}
			data, media := f.photo(ph.s)
			if data == nil || total+len(data) > maxPictures {
				continue
			}
			total += len(data)
			at := start[s.n+1]
			for i := start[s.n]; i < start[s.n+1]; i++ {
				if b := d.Blocks[i]; b.top <= ph.y+0.3*h && b.left < ph.x2 && b.right > ph.x {
					at = i
					break
				}
			}
			add[at] = append(add[at], Block{Page: s.n, Picture: data, Media: media})
		}
	}
	if len(add) == 0 {
		return
	}
	var out []Block
	for i := range len(d.Blocks) + 1 {
		out = append(out, add[i]...)
		if i < len(d.Blocks) {
			out = append(out, d.Blocks[i])
		}
	}
	d.Blocks = out
}

// photo gives a picture browsers read: a JPEG as it is, plain colours as a PNG.
func (f *file) photo(s stream) ([]byte, string) {
	if isDCT(f.get(s.dict["Filter"])) {
		data, err := f.raw(s)
		if err != nil || len(data) > maxPicture || !bytes.HasPrefix(data, []byte{0xFF, 0xD8}) {
			return nil, ""
		}
		return data, "image/jpeg"
	}
	w, _ := f.get(s.dict["Width"]).(int)
	h, _ := f.get(s.dict["Height"]).(int)
	if w < 1 || h < 1 || w > maxPhotoSide || h > maxPhotoSide || w*h > 8_000_000 || f.get(s.dict["BitsPerComponent"]) != 8 || f.get(s.dict["ImageMask"]) == true {
		return nil, ""
	}
	n := 0
	switch cs := f.get(s.dict["ColorSpace"]).(type) {
	case name:
		n = map[name]int{"DeviceRGB": 3, "DeviceGray": 1}[cs]
	case []any:
		if len(cs) == 2 && f.get(cs[0]) == name("ICCBased") {
			if p, ok := f.get(cs[1]).(stream); ok {
				n, _ = f.get(p.dict["N"]).(int)
			}
		} else if len(cs) > 0 {
			n = map[name]int{"CalRGB": 3, "CalGray": 1}[nameOf(f.get(cs[0]))]
		}
	}
	if n != 1 && n != 3 {
		return nil, ""
	}
	p, _ := f.get(s.dict["DecodeParms"]).(dict)
	if p != nil && n == 3 { // the predictor counts in whole points: not read
		if pred, _ := f.get(p["Predictor"]).(int); pred > 1 {
			return nil, ""
		}
	}
	data, err := f.decoded(s)
	if err != nil || len(data) < w*h*n {
		return nil, ""
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range w * h {
		c := color.NRGBA{A: 255}
		if n == 1 {
			c.R, c.G, c.B = data[i], data[i], data[i]
		} else {
			c.R, c.G, c.B = data[3*i], data[3*i+1], data[3*i+2]
		}
		img.SetNRGBA(i%w, i/w, c)
	}
	var out bytes.Buffer
	if png.Encode(&out, img) != nil || out.Len() > maxPicture {
		return nil, ""
	}
	return out.Bytes(), "image/png"
}

func nameOf(v any) name { n, _ := v.(name); return n }

// marks reads the first level of the outline.
func (f *file) marks(root dict, pages []page) []Mark {
	at := map[int]int{}
	for i, p := range pages {
		if p.num != 0 {
			at[p.num] = i
		}
	}
	f.values = 0
	outline, _ := f.get(root["Outlines"]).(dict)
	var out []Mark
	seen := map[int]bool{}
	for v := outline["First"]; v != nil && len(out) < 1000; {
		r, ok := v.(ref)
		if !ok || seen[r.num] {
			break
		}
		seen[r.num] = true
		d, _ := f.get(r).(dict)
		dest := f.get(d["Dest"])
		if a, ok := f.get(d["A"]).(dict); ok && dest == nil && f.get(a["S"]) == name("GoTo") {
			dest = f.get(a["D"])
		}
		if p, ok := f.dest(root, dest, at); ok {
			if t := f.text(d["Title"]); t != "" {
				out = append(out, Mark{t, p})
			}
		}
		v = d["Next"]
	}
	if !slices.IsSortedFunc(out, func(a, b Mark) int { return a.Page - b.Page }) {
		return nil
	}
	return out
}

// dest finds the page a destination leads to.
func (f *file) dest(root dict, v any, at map[int]int) (int, bool) {
	var key string
	switch x := v.(type) {
	case name:
		key = string(x)
	case []byte:
		key = string(x)
	}
	if key != "" {
		if d, ok := f.get(root["Dests"]).(dict); ok {
			v = f.get(d[name(key)])
		} else if names, ok := f.get(root["Names"]).(dict); ok {
			v = f.named(names["Dests"], key, 0)
		}
	}
	if d, ok := v.(dict); ok {
		v = f.get(d["D"])
	}
	l, _ := v.([]any)
	if len(l) == 0 {
		return 0, false
	}
	if r, ok := l[0].(ref); ok {
		p, ok := at[r.num]
		return p, ok
	}
	return 0, false
}

func (f *file) named(v any, key string, depth int) any {
	n, _ := f.get(v).(dict)
	if n == nil || depth > 20 {
		return nil
	}
	l, _ := f.get(n["Names"]).([]any)
	for i := 0; i+1 < len(l); i += 2 {
		if b, _ := f.get(l[i]).([]byte); string(b) == key {
			return f.get(l[i+1])
		}
	}
	kids, _ := f.get(n["Kids"]).([]any)
	for _, k := range kids {
		d, _ := f.get(k).(dict)
		if lim, _ := f.get(d["Limits"]).([]any); len(lim) == 2 {
			from, _ := f.get(lim[0]).([]byte)
			to, _ := f.get(lim[1]).([]byte)
			if key < string(from) || key > string(to) {
				continue
			}
		}
		if got := f.named(k, key, depth+1); got != nil {
			return got
		}
	}
	return nil
}
