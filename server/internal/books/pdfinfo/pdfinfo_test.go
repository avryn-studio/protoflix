package pdfinfo

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/books/booktest"
)

func read(data []byte) (Info, error) { return Read(bytes.NewReader(data), int64(len(data))) }

func TestInfo(t *testing.T) {
	for _, packed := range []bool{false, true} {
		i, err := read(booktest.PDF{Title: `L\351t\351 \(1\)`, Author: "Jules Verne", Packed: packed}.Build())
		if err != nil || i.Title != "Lété (1)" || i.Author != "Jules Verne" || i.Pages != 3 || i.Created != "2003" || i.Cover != nil || i.Encrypted {
			t.Errorf("packed %v: %+v %v", packed, i, err)
		}
	}
	scan := booktest.JPEG(612, 792)
	if i, err := read(booktest.PDF{Scan: scan}.Build()); err != nil || !bytes.Equal(i.Cover, scan) {
		t.Errorf("scan: %d bytes, %v", len(i.Cover), err)
	}
}

func TestProtection(t *testing.T) {
	if i, err := read(booktest.PDF{Title: "x", Encrypt: "/Filter /Standard /V 2"}.Build()); err != nil || !i.Encrypted || i.Title != "" || i.Pages != 3 {
		t.Errorf("password: %+v %v", i, err)
	}
	for filter, scheme := range map[string]string{"EBX_HANDLER": "adobe", "FOPN_fLock": "unknown"} {
		_, err := read(booktest.PDF{Encrypt: "/Filter /" + filter}.Build())
		if p, ok := errors.AsType[*ProtectedError](err); !ok || p.Scheme != scheme {
			t.Errorf("%s: %v", filter, err)
		}
	}
}

// A hostile file costs little and never panics.
func TestHostile(t *testing.T) {
	start := time.Now()
	if _, err := read([]byte("hello")); !errors.Is(err, ErrInvalid) {
		t.Error(err)
	}
	for name, data := range map[string]string{
		"empty":     "%PDF-1.4",
		"loop":      "%PDF-1.4\nxref\n0 1\n0000000000 65535 f \ntrailer << /Prev 9 /Root 1 0 R >>\nstartxref\n9\n%%EOF",
		"far":       "%PDF-1.4\nstartxref\n99999999999999999\n",
		"negative":  "%PDF-1.4\nstartxref\n-5\n",
		"nested":    "%PDF-1.4\nxref\ntrailer " + strings.Repeat("[", 200000) + "\nstartxref\n9\n",
		"huge rows": "%PDF-1.4\nxref\n0 999999999\ntrailer <<>>\nstartxref\n9\n",
		"self":      "%PDF-1.4\n1 0 obj 1 0 R endobj\nxref\n1 1\n0000000009 00000 n \ntrailer << /Root 1 0 R /Encrypt 1 0 R >>\nstartxref\n31\n",
	} {
		if i, err := read([]byte(data)); err != nil || i.Pages != 0 {
			t.Errorf("%s: %+v %v", name, i, err)
		}
	}
	// A page tree that holds itself.
	loop := bytes.ReplaceAll(booktest.PDF{}.Build(), []byte("[10 0 R 12"), []byte("[ 2 0 R 12"))
	if i, err := read(loop); err != nil || i.Cover != nil {
		t.Errorf("%+v %v", i, err)
	}
	if time.Since(start) > 10*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}

// Thousands of damaged files, the same at each run: none may panic nor take long.
func TestDamaged(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	start := time.Now()
	for _, seed := range [][]byte{booktest.PDF{Title: "a"}.Build(), booktest.PDF{Title: "a", Packed: true, Scan: booktest.JPEG(400, 500)}.Build()} {
		for range 3000 {
			b := bytes.Clone(seed)
			for range 1 + rnd.IntN(8) {
				i := rnd.IntN(len(b))
				switch rnd.IntN(4) {
				case 0:
					b[i] = byte(rnd.Uint32())
				case 1:
					b = append(b[:i], b[min(len(b), i+rnd.IntN(40)):]...)
				case 2:
					b = slices.Insert(b, i, []byte("999999999 0 R")...)
				default:
					if '0' <= b[i] && b[i] <= '9' {
						b[i] = '0' + byte(rnd.IntN(10))
					}
				}
				if len(b) == 0 {
					break
				}
			}
			_, _ = read(b)
		}
	}
	if time.Since(start) > 2*time.Minute {
		t.Errorf("took %v", time.Since(start))
	}
}
