// Package pdfinfo reads what a PDF says of itself: title, author, number of pages, and
// the picture its first page is made of, for scanned books (ADR 0073).
//
// It draws nothing and runs nothing. Every read is bounded; a file it cannot follow
// gives an empty Info, for the reader in the browser may still open it.
package pdfinfo

import (
	"bytes"
	"compress/zlib"
	"encoding/ascii85"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Bounds.
const (
	maxObject   = 4 << 20  // one object, without its stream
	maxStream   = 32 << 20 // one stream, decompressed or raw
	maxSections = 512      // of the cross-reference table
	maxXref     = 1 << 20  // objects
	maxLoads    = 4000     // objects read for one file
	maxNesting  = 64
	maxRead     = 256 << 20 // bytes read in all
	maxDecoded  = 64 << 20  // bytes decompressed in all
	maxValues   = 2_000_000 // values read in all, but for the tables
	maxRows     = 4_000_000 // rows of the tables, one section after the other
)

// ErrInvalid: not a PDF.
var ErrInvalid = errors.New("pdfinfo: not a PDF")

// ProtectedError: locked by its seller, with a scheme no reader here opens.
type ProtectedError struct{ Scheme string }

func (e *ProtectedError) Error() string { return "pdfinfo: protected (" + e.Scheme + ")" }

// Info of a file. Everything may be empty.
type Info struct {
	Title, Author, Created string
	Pages                  int
	// Encrypted: under the standard scheme, which may ask for a password. Its texts are
	// not read.
	Encrypted bool
	// Cover is the JPEG that fills the first page, if one does.
	Cover []byte
}

type (
	name   string
	ref    struct{ num, gen int }
	dict   map[name]any
	stream struct {
		dict
		at int64
	}
	keyword string
)

var errSyntax = errors.New("pdfinfo: syntax")

type entry struct {
	at     int64 // of the object, or its place in the stream
	stream int   // the object stream that holds it, 0: none
}

type file struct {
	r       io.ReaderAt
	size    int64
	base    int64 // where %PDF starts
	xref    map[int]entry
	trailer dict
	loads   int
	bounds  bounds
	// What was spent of the bounds above.
	unpacked         int64
	values, rowsRead int
	packs            map[int]map[int]any
}

// bounds that depend on what is read: a glance, or every page.
type bounds struct {
	loads, packs int
	unpacked     int64
}

var glance = bounds{loads: maxLoads, packs: 64, unpacked: maxDecoded}

// budget gives up past a number of bytes read.
type budget struct {
	r    io.ReaderAt
	left int64
}

func (b *budget) ReadAt(p []byte, at int64) (int, error) {
	if b.left -= int64(len(p)); b.left < 0 {
		return 0, errSyntax
	}
	return b.r.ReadAt(p, at)
}

// openAt finds where the PDF starts.
func openAt(r io.ReaderAt, size, read int64, b bounds) (*file, error) {
	head := make([]byte, min(size, 1024))
	if _, err := r.ReadAt(head, 0); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	i := bytes.Index(head, []byte("%PDF-"))
	if i < 0 {
		return nil, ErrInvalid
	}
	return &file{r: &budget{r: r, left: read}, size: size, base: int64(i), xref: map[int]entry{}, trailer: dict{}, packs: map[int]map[int]any{}, bounds: b}, nil
}

// Read reads r.
func Read(r io.ReaderAt, size int64) (Info, error) {
	f, err := openAt(r, size, maxRead, glance)
	if err != nil {
		return Info{}, err
	}
	var out Info
	if f.sections() != nil {
		return out, nil
	}
	if enc, ok := f.get(f.trailer["Encrypt"]).(dict); ok {
		switch n, _ := f.get(enc["Filter"]).(name); {
		case n == "Standard":
			out.Encrypted = true
		case strings.HasPrefix(string(n), "EBX") || strings.HasPrefix(string(n), "Adobe") || strings.HasPrefix(string(n), "ADEPT"):
			return out, &ProtectedError{Scheme: "adobe"}
		default:
			return out, &ProtectedError{Scheme: "unknown"}
		}
	}
	root, _ := f.get(f.trailer["Root"]).(dict)
	pages, _ := f.get(root["Pages"]).(dict)
	if n, ok := f.get(pages["Count"]).(int); ok && n > 0 && n < 1<<20 {
		out.Pages = n
	}
	if out.Encrypted {
		return out, nil
	}
	if info, ok := f.get(f.trailer["Info"]).(dict); ok {
		out.Title, out.Author = f.text(info["Title"]), f.text(info["Author"])
		if d := strings.TrimPrefix(f.text(info["CreationDate"]), "D:"); len(d) >= 4 && allDigits(d[:4]) {
			out.Created = d[:4]
		}
	}
	out.Cover = f.cover(pages)
	return out, nil
}

func allDigits(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' }) < 0
}

func (f *file) text(v any) string {
	b, _ := f.get(v).([]byte)
	if len(b) > 4096 {
		b = b[:4096]
	}
	var s string
	switch {
	case len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF:
		var u []uint16
		for i := 2; i+1 < len(b); i += 2 {
			u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
		}
		s = string(utf16.Decode(u))
	case bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}):
		s = strings.ToValidUTF8(string(b[3:]), "")
	case utf8.Valid(b):
		s = string(b)
	default: // PDFDocEncoding: Latin-1 for the letters
		r := make([]rune, len(b))
		for i, c := range b {
			r[i] = rune(c)
		}
		s = string(r)
	}
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r <= ' ' || r == 0x7F }), " ")
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300])
	}
	return s
}

func number(v any) float64 {
	switch x := v.(type) {
	case int:
		return float64(x)
	case float64:
		return x
	}
	return 0
}

// cover finds the first page, and the one JPEG that covers it.
func (f *file) cover(node dict) []byte {
	box, res := any(nil), any(nil)
	for depth := 0; ; depth++ {
		if node == nil || depth > 32 {
			return nil
		}
		if v := node["MediaBox"]; v != nil {
			box = v
		}
		if v := node["Resources"]; v != nil {
			res = v
		}
		kids, ok := f.get(node["Kids"]).([]any)
		if !ok {
			break
		}
		if len(kids) == 0 {
			return nil
		}
		node, _ = f.get(kids[0]).(dict)
	}
	b, _ := f.get(box).([]any)
	if len(b) != 4 {
		return nil
	}
	w, h := number(f.get(b[2]))-number(f.get(b[0])), number(f.get(b[3]))-number(f.get(b[1]))
	r, _ := f.get(res).(dict)
	xo, _ := f.get(r["XObject"]).(dict)
	if w <= 0 || h <= 0 || len(xo) != 1 {
		return nil
	}
	if len(f.fonts(r)) > 0 && f.drawsText(node) {
		return nil
	}
	for _, v := range xo {
		s, ok := f.get(v).(stream)
		if !ok || f.get(s.dict["Subtype"]) != name("Image") || !isDCT(f.get(s.dict["Filter"])) {
			return nil
		}
		iw, ih := number(f.get(s.dict["Width"])), number(f.get(s.dict["Height"]))
		if iw < 300 || ih < 300 || iw/ih < 0.9*w/h || iw/ih > 1.1*w/h {
			return nil
		}
		data, err := f.raw(s)
		if err != nil || !bytes.HasPrefix(data, []byte{0xFF, 0xD8}) {
			return nil
		}
		return data
	}
	return nil
}

func (f *file) fonts(res dict) dict { d, _ := f.get(res["Font"]).(dict); return d }

// drawsText says a page with fonts writes with them: its picture is then an
// illustration, not the page. A scan's hidden text (mode 3) does not count.
func (f *file) drawsText(page dict) bool {
	s, ok := f.get(page["Contents"]).(stream)
	if !ok {
		return true
	}
	data, err := f.decoded(s)
	if err != nil {
		return true
	}
	return bytes.Contains(data, []byte("Tj")) && !bytes.Contains(data, []byte("3 Tr"))
}

func isDCT(v any) bool {
	if l, ok := v.([]any); ok && len(l) == 1 {
		v = l[0]
	}
	return v == name("DCTDecode")
}

func (f *file) raw(s stream) ([]byte, error) {
	n, ok := f.get(s.dict["Length"]).(int)
	if !ok || n < 0 || n > maxStream || s.at+int64(n) > f.size {
		return nil, errSyntax
	}
	data := make([]byte, n)
	if _, err := f.r.ReadAt(data, s.at); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return data, nil
}

func (f *file) decoded(s stream) ([]byte, error) {
	data, err := f.raw(s)
	if err != nil {
		return nil, err
	}
	filter, parms := f.get(s.dict["Filter"]), f.get(s.dict["DecodeParms"])
	filters, ok := filter.([]any)
	each, _ := parms.([]any)
	if !ok && filter != nil {
		filters, each = []any{filter}, []any{parms}
	}
	if len(filters) > 4 {
		return nil, errSyntax
	}
	for i, x := range filters {
		var p dict
		if i < len(each) {
			p, _ = f.get(each[i]).(dict)
		}
		switch f.get(x) {
		case name("FlateDecode"):
			data, err = f.inflate(data, p)
		case name("ASCII85Decode"):
			data, err = ascii85Text(data)
		case name("ASCIIHexDecode"):
			lx := &lexer{b: append([]byte("<"), data...), end: true}
			v, e := lx.value(0)
			data, _ = v.([]byte)
			err = e
		case name("LZWDecode"):
			early := 1
			if n, ok := f.get(p["EarlyChange"]).(int); ok {
				early = n
			}
			if data, err = f.unpack(unLZW(data, early, int(min(maxStream, f.bounds.unpacked-f.unpacked))), p); err != nil {
				return nil, err
			}
		default:
			return nil, errSyntax
		}
		if err != nil {
			return nil, err
		}
	}
	return data, nil
}

func ascii85Text(data []byte) ([]byte, error) {
	data = bytes.TrimPrefix(bytes.TrimSpace(data), []byte("<~"))
	if i := bytes.IndexByte(data, '~'); i >= 0 {
		data = data[:i]
	}
	out := make([]byte, 4*len(data)+4) // « z » stands for four bytes
	n, _, err := ascii85.Decode(out, data, true)
	return out[:n], err
}

// unLZW is the compression of files of the nineties, as TIFF writes it.
func unLZW(data []byte, early, limit int) []byte {
	type entry struct {
		prev int
		last byte
		size int
	}
	table := make([]entry, 258, 4097)
	for i := range 256 {
		table[i] = entry{-1, byte(i), 1}
	}
	var out []byte
	acc, bits, width, prev := 0, 0, 9, -1
	for _, c := range data {
		acc, bits = (acc<<8|int(c))&0xFFFFFF, bits+8
		if bits < width {
			continue
		}
		bits -= width
		code := acc >> bits & (1<<width - 1)
		switch {
		case code == 257:
			return out
		case code == 256:
			table, width, prev = table[:258], 9, -1
			continue
		case prev < 0 && code > 255, prev >= 0 && code > len(table):
			return out
		}
		from := code
		if code == len(table) {
			from = prev
		}
		size := table[from].size
		if len(out)+size+1 > limit {
			return out
		}
		at := len(out)
		out = append(out, make([]byte, size)...)
		for i, k := size-1, from; k >= 0; i, k = i-1, table[k].prev {
			out[at+i] = table[k].last
		}
		if code == len(table) {
			out = append(out, out[at])
		}
		if prev >= 0 && len(table) < 4096 {
			table = append(table, entry{prev, out[at], table[prev].size + 1})
		}
		prev = code
		if n := len(table) + early; n >= 1<<width && width < 12 {
			width++
		}
	}
	return out
}

func (f *file) inflate(data []byte, p dict) ([]byte, error) {
	z, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	// A few kilobytes may hold gigabytes: what one stream gives counts against the file.
	limit := min(maxStream, f.bounds.unpacked-f.unpacked)
	out, err := io.ReadAll(io.LimitReader(z, limit+1))
	if int64(len(out)) > limit || (err != nil && len(out) == 0) {
		f.unpacked += int64(len(out))
		return nil, errSyntax
	}
	return f.unpack(out, p)
}

// unpack counts what a stream gave, and undoes its predictor.
func (f *file) unpack(out []byte, p dict) ([]byte, error) {
	f.unpacked += int64(len(out))
	pred, _ := f.get(p["Predictor"]).(int)
	if pred < 10 {
		if pred > 1 {
			return nil, errSyntax
		}
		return out, nil
	}
	cols, _ := f.get(p["Columns"]).(int)
	if cols <= 0 {
		cols = 1
	}
	if cols > 1<<16 || p["Colors"] != nil && f.get(p["Colors"]) != 1 || p["BitsPerComponent"] != nil && f.get(p["BitsPerComponent"]) != 8 {
		return nil, errSyntax
	}
	return unpredict(out, cols), nil
}

func unpredict(in []byte, cols int) []byte {
	var out []byte
	prev := make([]byte, cols)
	for len(in) > cols {
		kind, row := in[0], append([]byte(nil), in[1:cols+1]...)
		in = in[cols+1:]
		for i := range row {
			var left, corner byte
			if i > 0 {
				left, corner = row[i-1], prev[i-1]
			}
			switch kind {
			case 1:
				row[i] += left
			case 2:
				row[i] += prev[i]
			case 3:
				row[i] += byte((int(left) + int(prev[i])) / 2)
			case 4:
				row[i] += paeth(int(left), int(prev[i]), int(corner))
			}
		}
		out, prev = append(out, row...), row
	}
	return out
}

func paeth(a, b, c int) byte {
	p := a + b - c
	pa, pb, pc := max(p-a, a-p), max(p-b, b-p), max(p-c, c-p)
	switch {
	case pa <= pb && pa <= pc:
		return byte(a)
	case pb <= pc:
		return byte(b)
	}
	return byte(c)
}

// get follows references.
func (f *file) get(v any) any {
	for range 8 {
		r, ok := v.(ref)
		if !ok {
			return v
		}
		v = f.object(r.num)
	}
	return nil
}

func (f *file) object(num int) any {
	e, ok := f.xref[num]
	if !ok {
		return nil
	}
	if e.stream != 0 {
		return f.pack(e.stream)[num]
	}
	if f.loads++; f.loads > f.bounds.loads {
		return nil
	}
	v, n, err := f.at(e.at)
	if err != nil || n != num {
		return nil
	}
	return v
}

// pack reads an object stream.
func (f *file) pack(num int) map[int]any {
	if p, ok := f.packs[num]; ok {
		return p
	}
	out := map[int]any{}
	f.packs[num] = out // also stops a stream that holds itself
	if e := f.xref[num]; e.stream != 0 || len(f.packs) > f.bounds.packs {
		return out
	}
	s, ok := f.object(num).(stream)
	if !ok {
		return out
	}
	data, err := f.decoded(s)
	first, _ := f.get(s.dict["First"]).(int)
	n, _ := f.get(s.dict["N"]).(int)
	if err != nil || first < 0 || first > len(data) {
		return out
	}
	head := &lexer{b: data[:first], end: true, values: &f.values}
	type place struct{ num, at int }
	var places []place
	for range min(n, 1<<16) {
		k, err1 := head.value(0)
		at, err2 := head.value(0)
		ki, ok1 := k.(int)
		ai, ok2 := at.(int)
		if err1 != nil || err2 != nil || !ok1 || !ok2 || ai < 0 || ai > len(data)-first {
			break
		}
		places = append(places, place{ki, ai})
	}
	// Each object ends where the next one starts: objects that overlap would otherwise
	// be read over and over, a small file taking gigabytes (audit 2026-12).
	slices.SortStableFunc(places, func(a, b place) int { return a.at - b.at })
	for i, p := range places {
		end := len(data) - first
		if i+1 < len(places) {
			end = places[i+1].at
		}
		lx := &lexer{b: data[first+p.at : first+end], end: true, values: &f.values}
		if v, err := lx.value(0); err == nil {
			out[p.num] = v
		}
	}
	return out
}

// at reads the object « N G obj » at an offset, with a window that grows.
func (f *file) at(off int64) (v any, num int, err error) {
	off += f.base
	if off < 0 || off >= f.size {
		return nil, 0, errSyntax
	}
	for window := int64(16 << 10); ; window *= 4 {
		window = min(window, maxObject, f.size-off)
		buf := make([]byte, window)
		n, rerr := f.r.ReadAt(buf, off)
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return nil, 0, rerr
		}
		lx := &lexer{b: buf[:n], end: window == f.size-off, values: &f.values}
		v, num, err = lx.object(off)
		if !errors.Is(err, io.ErrUnexpectedEOF) || window == maxObject || window == f.size-off {
			return v, num, err
		}
	}
}

func (lx *lexer) object(off int64) (any, int, error) {
	n, err := lx.value(0)
	if err != nil {
		return nil, 0, err
	}
	g, err := lx.value(0)
	if err != nil {
		return nil, 0, err
	}
	k, err := lx.value(0)
	if err != nil {
		return nil, 0, err
	}
	num, ok := n.(int)
	if _, ok2 := g.(int); !ok || !ok2 || k != keyword("obj") {
		return nil, 0, errSyntax
	}
	v, err := lx.value(0)
	if err != nil {
		return nil, 0, err
	}
	if d, ok := v.(dict); ok {
		k, err := lx.value(0)
		if errors.Is(err, io.ErrUnexpectedEOF) && !lx.end {
			return nil, 0, err
		}
		if k == keyword("stream") {
			if lx.i+2 > len(lx.b) && !lx.end {
				return nil, 0, io.ErrUnexpectedEOF
			}
			if lx.i < len(lx.b) && lx.b[lx.i] == '\r' {
				lx.i++
			}
			if lx.i < len(lx.b) && lx.b[lx.i] == '\n' {
				lx.i++
			}
			return stream{d, off + int64(lx.i)}, num, nil
		}
	}
	return v, num, nil
}

// sections reads the cross-reference tables from the last one back.
func (f *file) sections() error {
	tail := make([]byte, min(f.size, 2048))
	if _, err := f.r.ReadAt(tail, f.size-int64(len(tail))); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	i := bytes.LastIndex(tail, []byte("startxref"))
	if i < 0 {
		return errSyntax
	}
	lx := &lexer{b: tail[i+9:], end: true}
	v, _ := lx.value(0)
	at, ok := v.(int)
	if !ok {
		return errSyntax
	}
	seen := map[int]bool{}
	queue := []int{at}
	for len(queue) > 0 && len(seen) < maxSections {
		at, queue = queue[0], queue[1:]
		if seen[at] {
			continue
		}
		seen[at] = true
		d, err := f.section(int64(at))
		if err != nil {
			if len(seen) == 1 {
				return err
			}
			continue
		}
		for k, v := range d {
			if _, have := f.trailer[k]; !have {
				f.trailer[k] = v
			}
		}
		for _, k := range []name{"XRefStm", "Prev"} {
			if n, ok := d[k].(int); ok {
				queue = append(queue, n)
			}
		}
	}
	return nil
}

func (f *file) section(at int64) (dict, error) {
	off := at + f.base
	if off < 0 || off >= f.size {
		return nil, errSyntax
	}
	head := make([]byte, min(f.size-off, 64))
	if _, err := f.r.ReadAt(head, off); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if trimmed := bytes.TrimLeft(head, " \t\r\n"); bytes.HasPrefix(trimmed, []byte("xref")) {
		return f.table(off + int64(len(head)-len(trimmed)) + 4)
	}
	v, _, err := f.at(at)
	if err != nil {
		return nil, err
	}
	s, ok := v.(stream)
	if !ok {
		return nil, errSyntax
	}
	data, err := f.decoded(s)
	if err != nil {
		return nil, err
	}
	ws, _ := s.dict["W"].([]any)
	if len(ws) != 3 {
		return nil, errSyntax
	}
	var w [3]int
	for i := range ws {
		w[i], _ = ws[i].(int)
		if w[i] < 0 || w[i] > 8 {
			return nil, errSyntax
		}
	}
	row := w[0] + w[1] + w[2]
	if row == 0 {
		return nil, errSyntax
	}
	index, _ := s.dict["Index"].([]any)
	if len(index) == 0 {
		index = []any{0, s.dict["Size"]}
	}
	for ; len(index) >= 2; index = index[2:] {
		start, _ := index[0].(int)
		n, _ := index[1].(int)
		for i := 0; i < n && len(data) >= row; i++ {
			if f.rowsRead++; f.rowsRead > maxRows {
				return nil, errSyntax
			}
			var c [3]int64
			p := 0
			for k := range c {
				for range w[k] {
					c[k] = c[k]<<8 | int64(data[p])
					p++
				}
			}
			if w[0] == 0 {
				c[0] = 1
			}
			data = data[row:]
			switch c[0] {
			case 1:
				f.add(start+i, entry{at: c[1]})
			case 2:
				if c[1] > 0 && c[1] < 1<<31 {
					f.add(start+i, entry{at: c[2], stream: int(c[1])})
				}
			}
		}
	}
	return s.dict, nil
}

func (f *file) add(num int, e entry) {
	if _, have := f.xref[num]; !have && len(f.xref) < maxXref {
		f.xref[num] = e
	}
}

// table reads a classic table, and its trailer.
func (f *file) table(off int64) (dict, error) {
	buf := make([]byte, min(f.size-off, 21*maxXref))
	if len(buf) > 1<<20 {
		// Large only when the file is: most tables hold in the first megabyte.
		small := buf[:1<<20]
		if _, err := f.r.ReadAt(small, off); err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if d, err := f.rows(small, false); !errors.Is(err, io.ErrUnexpectedEOF) {
			return d, err
		}
	}
	n, err := f.r.ReadAt(buf, off)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return f.rows(buf[:n], true)
}

func (f *file) rows(buf []byte, end bool) (dict, error) {
	lx := &lexer{b: buf, end: end}
	for {
		v, err := lx.value(0)
		if err != nil {
			return nil, err
		}
		if v == keyword("trailer") {
			t, err := lx.value(0)
			if err != nil {
				return nil, err
			}
			d, ok := t.(dict)
			if !ok {
				return nil, errSyntax
			}
			return d, nil
		}
		start, ok := v.(int)
		c, err := lx.value(0)
		if err != nil {
			return nil, err
		}
		count, ok2 := c.(int)
		if !ok || !ok2 || count < 0 || count > maxXref {
			return nil, errSyntax
		}
		for i := range count {
			if f.rowsRead++; f.rowsRead > maxRows {
				return nil, errSyntax
			}
			at, err := lx.value(0)
			if err != nil {
				return nil, err
			}
			if _, err := lx.value(0); err != nil {
				return nil, err
			}
			kind, err := lx.value(0)
			if err != nil {
				return nil, err
			}
			if n, ok := at.(int); ok && kind == keyword("n") {
				f.add(start+i, entry{at: int64(n)})
			}
		}
	}
}

// lexer reads values. io.ErrUnexpectedEOF: the window was too short.
type lexer struct {
	b   []byte
	i   int
	end bool // nothing follows the window
	// values counts those read for the file; nil: not counted.
	values *int
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' || c == 0
}

func isDelim(c byte) bool { return strings.IndexByte("()<>[]{}/%", c) >= 0 }

func (lx *lexer) skip() {
	for lx.i < len(lx.b) {
		if c := lx.b[lx.i]; c == '%' {
			for lx.i < len(lx.b) && lx.b[lx.i] != '\n' && lx.b[lx.i] != '\r' {
				lx.i++
			}
		} else if isSpace(c) {
			lx.i++
		} else {
			return
		}
	}
}

func (lx *lexer) word() string {
	start := lx.i
	for lx.i < len(lx.b) && !isSpace(lx.b[lx.i]) && !isDelim(lx.b[lx.i]) {
		lx.i++
	}
	return string(lx.b[start:lx.i])
}

func (lx *lexer) value(depth int) (any, error) {
	if depth > maxNesting {
		return nil, errSyntax
	}
	if lx.values != nil {
		if *lx.values++; *lx.values > maxValues {
			return nil, errSyntax
		}
	}
	lx.skip()
	if lx.i >= len(lx.b) {
		return nil, io.ErrUnexpectedEOF
	}
	switch c := lx.b[lx.i]; {
	case c == '/':
		lx.i++
		w := lx.word()
		if lx.i >= len(lx.b) && !lx.end {
			return nil, io.ErrUnexpectedEOF
		}
		if strings.Contains(w, "#") {
			var out []byte
			for i := 0; i < len(w); i++ {
				if w[i] == '#' && i+2 < len(w) {
					if n, err := strconv.ParseUint(w[i+1:i+3], 16, 8); err == nil {
						out = append(out, byte(n))
						i += 2
						continue
					}
				}
				out = append(out, w[i])
			}
			w = string(out)
		}
		return name(w), nil
	case c == '(':
		return lx.str()
	case c == '<' && lx.i+1 < len(lx.b) && lx.b[lx.i+1] == '<':
		lx.i += 2
		d := dict{}
		for {
			lx.skip()
			if lx.i+1 >= len(lx.b) {
				return nil, io.ErrUnexpectedEOF
			}
			if lx.b[lx.i] == '>' && lx.b[lx.i+1] == '>' {
				lx.i += 2
				return d, nil
			}
			k, err := lx.value(depth + 1)
			if err != nil {
				return nil, err
			}
			key, ok := k.(name)
			if !ok {
				return nil, errSyntax
			}
			v, err := lx.value(depth + 1)
			if err != nil {
				return nil, err
			}
			d[key] = v
		}
	case c == '<':
		j := bytes.IndexByte(lx.b[lx.i:], '>')
		if j < 0 {
			return nil, io.ErrUnexpectedEOF
		}
		var digits []byte
		for _, x := range lx.b[lx.i+1 : lx.i+j] {
			if !isSpace(x) {
				digits = append(digits, x)
			}
		}
		lx.i += j + 1
		if len(digits)%2 == 1 {
			digits = append(digits, '0')
		}
		out := make([]byte, 0, len(digits)/2)
		for k := 0; k+1 < len(digits); k += 2 {
			n, err := strconv.ParseUint(string(digits[k:k+2]), 16, 8)
			if err != nil {
				return nil, errSyntax
			}
			out = append(out, byte(n))
		}
		return out, nil
	case c == '[':
		lx.i++
		l := []any{}
		for {
			lx.skip()
			if lx.i >= len(lx.b) {
				return nil, io.ErrUnexpectedEOF
			}
			if lx.b[lx.i] == ']' {
				lx.i++
				return l, nil
			}
			v, err := lx.value(depth + 1)
			if err != nil {
				return nil, err
			}
			l = append(l, v)
		}
	case isDelim(c):
		return nil, errSyntax
	}
	w := lx.word()
	if lx.i >= len(lx.b) && !lx.end {
		return nil, io.ErrUnexpectedEOF
	}
	switch w {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "null":
		return nil, nil
	}
	if n, err := strconv.Atoi(w); err == nil {
		if n >= 0 && n < 1<<31 {
			if r, ok := lx.reference(n); ok {
				return r, nil
			}
		}
		return n, nil
	}
	if x, err := strconv.ParseFloat(w, 64); err == nil {
		return x, nil
	}
	return keyword(w), nil
}

// reference looks ahead for « G R » after a number.
func (lx *lexer) reference(num int) (ref, bool) {
	save := lx.i
	lx.skip()
	g, err := strconv.Atoi(lx.word())
	if err == nil && g >= 0 {
		lx.skip()
		if lx.i < len(lx.b) && lx.b[lx.i] == 'R' && lx.word() == "R" {
			return ref{num, g}, true
		}
	}
	lx.i = save
	return ref{}, false
}

func (lx *lexer) str() (any, error) {
	var out []byte
	depth := 0
	for ; lx.i < len(lx.b); lx.i++ {
		switch c := lx.b[lx.i]; c {
		case '(':
			if depth++; depth == 1 {
				continue
			}
			out = append(out, c)
		case ')':
			if depth--; depth == 0 {
				lx.i++
				return out, nil
			}
			out = append(out, c)
		case '\\':
			if lx.i++; lx.i >= len(lx.b) {
				return nil, io.ErrUnexpectedEOF
			}
			switch e := lx.b[lx.i]; {
			case e >= '0' && e <= '7':
				n := 0
				for k := 0; k < 3 && lx.i < len(lx.b) && lx.b[lx.i] >= '0' && lx.b[lx.i] <= '7'; k++ {
					n = n*8 + int(lx.b[lx.i]-'0')
					lx.i++
				}
				lx.i--
				out = append(out, byte(n))
			case e == '\r' || e == '\n':
				if e == '\r' && lx.i+1 < len(lx.b) && lx.b[lx.i+1] == '\n' {
					lx.i++
				}
			case strings.IndexByte("nrtbf", e) >= 0:
				out = append(out, "\n\r\t\b\f"[strings.IndexByte("nrtbf", e)])
			default:
				out = append(out, e)
			}
		default:
			out = append(out, c)
		}
	}
	return nil, io.ErrUnexpectedEOF
}
