package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"protoflix/server/internal/downloads/archivewire"
)

// FuzzRar: whatever bytes the server hands over as a RAR, the module lists
// them and reads each file without panic, in bounded time and memory, and its
// answers keep the promises the server checks (audit of a major version,
// docs/security/audit-majeur.md; run by sh scripts/fuzz.sh).
func FuzzRar(f *testing.F) {
	stored := []byte("stored movie")
	f.Add(makeRar(rarOpts{}, rfile{name: "Album/01 - Un.flac", data: stored}, rfile{name: "Album", dir: true}, rfile{name: "Album/02.flac", data: []byte("x")}))
	f.Add(makeRar(rarOpts{}, rfile{name: "a.mkv", data: stored, crc: 12345}))
	f.Add(makeRar(rarOpts{}, rfile{name: "a.mkv", data: stored, size: 1000}))
	f.Add(makeRar(rarOpts{}, rfile{name: "a.mkv", data: stored, encrypted: true}))
	f.Add(makeRar(rarOpts{headerEncrypted: true}, rfile{name: "a.mkv", data: stored}))
	f.Add(makeRar(rarOpts{}, rfile{name: "a.mkv", data: stored, comp: 1<<7 | 1<<6 | 15<<10}))
	f.Add(makeRar(rarOpts{volume: true}, rfile{name: "a.mkv", data: stored, hdrFlags: 0x10}))
	f.Add(makeRar(rarOpts{}, rfile{name: "lien", link: "/etc/passwd"}))
	f.Add([]byte("Rar!\x1a\x07\x00")) // RAR 1.5 to 4
	f.Fuzz(func(t *testing.T, data []byte) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		s := &served{data: data}
		a := newArchives(s.fetch)
		ar := archivewire.Archive{Ref: "r1", Size: int64(len(data))}
		var entries []archivewire.Entry
		for {
			page, err := a.list(ctx, archivewire.ListRequest{Archive: ar, From: len(entries)})
			if errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("still listing after 10 s")
			}
			if err != nil {
				break
			}
			if len(page.Entries) > archivewire.PageSize || (page.More && len(page.Entries) == 0) {
				t.Fatalf("page of %d entries, more %v", len(page.Entries), page.More)
			}
			for _, e := range page.Entries {
				if e.Index != len(entries) || len(e.Name) > archivewire.MaxName {
					t.Fatalf("entry %d: index %d, name of %d bytes", len(entries), e.Index, len(e.Name))
				}
				entries = append(entries, e)
			}
			if len(entries) > archivewire.MaxEntries {
				t.Fatalf("%d entries listed", len(entries))
			}
			if !page.More {
				break
			}
		}
		// The server reads at most what an entry announced, plus one chunk to
		// see it lies; so does this.
		for _, e := range entries {
			if !e.Regular || e.Encrypted || e.UnknownSize || e.Size < 0 || e.Size > int64(len(data))*100 {
				continue
			}
			var off int64
			for off <= e.Size {
				r, err := a.read(ctx, archivewire.ReadRequest{Archive: ar, Index: e.Index, Offset: off, Max: archivewire.MaxChunk})
				if errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("entry %d: still reading after 10 s", e.Index)
				}
				if err != nil {
					break
				}
				if len(r.Data) > archivewire.MaxChunk {
					t.Fatalf("entry %d: %d bytes given, %d asked", e.Index, len(r.Data), archivewire.MaxChunk)
				}
				if len(r.Data) == 0 && !r.EOF {
					t.Fatalf("entry %d: neither bytes nor an end at %d", e.Index, off)
				}
				off += int64(len(r.Data))
				if r.EOF {
					break
				}
			}
		}
	})
}
