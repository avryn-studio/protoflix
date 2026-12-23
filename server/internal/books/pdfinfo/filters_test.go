package pdfinfo

import (
	"bytes"
	"testing"
)

func TestOlderFilters(t *testing.T) {
	// The example of ISO 32000-1, 7.4.4.2.
	got := unLZW([]byte{0x80, 0x0B, 0x60, 0x50, 0x22, 0x0C, 0x0C, 0x85, 0x01}, 1, 100)
	if !bytes.Equal(got, []byte{45, 45, 45, 45, 45, 65, 45, 45, 45, 66}) {
		t.Error(got)
	}
	if n := len(unLZW(bytes.Repeat([]byte{0x80, 0x55, 0xAA}, 5000), 1, 64)); n > 64 {
		t.Error("past the limit", n)
	}
	if got, err := ascii85Text([]byte("<~87cURDZ~>")); err != nil || string(got) != "Hello" {
		t.Errorf("%q %v", got, err)
	}
}
