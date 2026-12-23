package downloads

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// hostileZip is one local header whose ZIP64 field gives its data an impossible size.
func hostileZip(csize uint64) []byte {
	var b bytes.Buffer
	b.WriteString("PK\x03\x04")
	name, extra := "a.txt", binary.LittleEndian.AppendUint64([]byte{1, 0, 8, 0}, csize)
	h := make([]byte, 26)
	binary.LittleEndian.PutUint16(h[0:], 45)
	binary.LittleEndian.PutUint32(h[14:], 0xFFFFFFFF)
	binary.LittleEndian.PutUint32(h[18:], 1)
	binary.LittleEndian.PutUint16(h[22:], uint16(len(name)))
	binary.LittleEndian.PutUint16(h[24:], uint16(len(extra)))
	b.Write(h)
	b.WriteString(name)
	b.Write(extra)
	b.Write(noise(8 << 10))
	return b.Bytes()
}

// An entry that says its data goes past the archive ends the early work. Its size once made the next read
// start before the file, and the panic, in a goroutine of its own, took the whole server down (audit 2026-12).
func TestZipEntryPastTheArchiveStopsTheEarlyWork(t *testing.T) {
	for _, csize := range []uint64{1 << 63, math.MaxInt64, math.MaxUint64, 1 << 40} {
		e := archivesEnv(t)
		body := hostileZip(csize)
		part := filepath.Join(t.TempDir(), "x.part")
		if err := os.WriteFile(part, body, 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(part)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		g := newGrowing(int64(len(body)))
		g.end()
		func() {
			defer func() {
				if v := recover(); v != nil {
					t.Errorf("size %x: the server would have stopped: %v", csize, v)
				}
			}()
			err = e.s.earlyZip(ctx, &early{g: g, staged: map[string]stagedFile{}}, Download{Name: "x.zip"}, f, int64(len(body)))
			if !errors.Is(err, errEarlyStop) {
				t.Errorf("size %x: %v, want the early work stopped", csize, err)
			}
		}()
		cancel()
		f.Close()
	}
}

// Whatever a hostile archive finds to break the early work, the download fails or goes on: the server stays.
func TestAPanicOfTheEarlyWorkStaysThere(t *testing.T) {
	e := archivesEnv(t)
	part := filepath.Join(t.TempDir(), "x.part")
	if err := os.WriteFile(part, hostileZip(1), 0o600); err != nil {
		t.Fatal(err)
	}
	lib := id.New()
	e.s.privateLibs.Store(lib, "a mistake") // breaks the early work: it stands for any other
	w := e.s.startEarly(context.Background(), Download{Name: "x.zip", Library: lib}, part, "zip", 10, 10)
	select {
	case <-w.done:
	case <-time.After(10 * time.Second):
		t.Fatal("still running")
	}
}
