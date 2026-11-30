package privatespace

import (
	"encoding/binary"
	"testing"
	"time"
)

// Audit V1, 3.6: an iloc box whose fields have size zero, each item claiming 65535 extents, used to cost
// billions of turns for a file of one megabyte. It must take as long as the bytes it holds.
func TestAForgedIlocCostsNothing(t *testing.T) {
	const items = 120_000
	b := []byte{2, 0, 0, 0, 0, 0} // version 2, flags, every size zero
	b = binary.BigEndian.AppendUint32(b, items)
	for i := range items {
		b = binary.BigEndian.AppendUint32(b, uint32(i+2)) // id, never the one asked
		b = append(b, 0, 0, 0, 0)                         // method, data reference
		b = binary.BigEndian.AppendUint16(b, 0xFFFF)      // extents
	}
	start := time.Now()
	if _, _, ok := itemPlace(b, 1); ok {
		t.Fatal("found an item that is not there")
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("took %v", d)
	}
}
