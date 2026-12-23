package pdfinfo

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// overlapping is a small PDF whose object stream declares n objects, each holding all
// that follow it.
func overlapping(n, tail int) []byte {
	var head, body strings.Builder
	for i := range n {
		fmt.Fprintf(&head, "%d %d ", 100+i, i)
	}
	// n offsets inside one long run of spaces, then one large array.
	body.WriteString(strings.Repeat(" ", n))
	body.WriteString("[" + strings.Repeat("0 ", tail) + "]")
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	_, _ = w.Write([]byte(head.String() + body.String()))
	_ = w.Close()
	var out bytes.Buffer
	out.WriteString("%PDF-1.5\n")
	at := out.Len()
	fmt.Fprintf(&out, "5 0 obj\n<< /Type /ObjStm /N %d /First %d /Filter /FlateDecode /Length %d >>\nstream\n", n, head.Len(), z.Len())
	out.Write(z.Bytes())
	out.WriteString("\nendstream\nendobj\n")
	xr := out.Len()
	// xref stream, uncompressed: W [1 4 2]
	var rows bytes.Buffer
	rows.Write([]byte{1, byte(at >> 24), byte(at >> 16), byte(at >> 8), byte(at), 0, 0})
	rows.Write([]byte{2, 0, 0, 0, 5, 0, 0})
	fmt.Fprintf(&out, "6 0 obj\n<< /Type /XRef /W [1 4 2] /Index [5 1 100 1] /Size 200 /Root 100 0 R /Length %d >>\nstream\n", rows.Len())
	out.Write(rows.Bytes())
	fmt.Fprintf(&out, "\nendstream\nendobj\nstartxref\n%d\n%%%%EOF", xr)
	return out.Bytes()
}

// Objects of a stream that overlap must not be read over and over.
func TestOverlappingObjects(t *testing.T) {
	data := overlapping(400, 50000)
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	if _, err := read(data); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&b)
	got := (b.TotalAlloc - a.TotalAlloc) >> 20
	t.Logf("file of %d bytes: %d MB allocated", len(data), got)
	if got > 60 {
		t.Errorf("a file of %d bytes took %d MB", len(data), got)
	}
}

// One object per offset is still what a PDF of the usual sort holds.
func TestObjectsOutOfOrder(t *testing.T) {
	f := &file{values: 0}
	lx := &lexer{b: []byte("[1 2 [3]]"), end: true, values: &f.values}
	if v, err := lx.value(0); err != nil || len(v.([]any)) != 3 || f.values == 0 {
		t.Errorf("%v %v, %d values", v, err, f.values)
	}
	f.values = maxValues
	if _, err := (&lexer{b: []byte("1"), end: true, values: &f.values}).value(0); err == nil {
		t.Error("the values are not bounded")
	}
}
