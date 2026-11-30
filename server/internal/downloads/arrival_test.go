package downloads

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

func box(kind string, size int) []byte {
	b := make([]byte, size)
	binary.BigEndian.PutUint32(b, uint32(size))
	copy(b[4:], kind)
	return b
}

// ADR 0048, §1: what can be read from its start as it arrives.
func TestStreamableContainers(t *testing.T) {
	ts := make([]byte, 400)
	ts[0], ts[188], ts[376] = 0x47, 0x47, 0x47
	big := make([]byte, 16)
	binary.BigEndian.PutUint32(big, 1)
	copy(big[4:], "mdat")
	binary.BigEndian.PutUint64(big[8:], 1<<32)
	for name, c := range map[string]struct {
		data []byte
		want bool
	}{
		"matroska":       {append([]byte{0x1A, 0x45, 0xDF, 0xA3}, make([]byte, 60)...), true},
		"mpeg-ts":        {ts, true},
		"mp4 faststart":  {bytes.Join([][]byte{box("ftyp", 24), box("free", 8), box("moov", 200), box("mdat", 100)}, nil), true},
		"mp4 moov last":  {bytes.Join([][]byte{box("ftyp", 24), box("mdat", 100), box("moov", 200)}, nil), false},
		"mp4 large mdat": {bytes.Join([][]byte{box("ftyp", 24), big}, nil), false},
		"avi":            {append([]byte("RIFF\x00\x00\x00\x00AVI LIST"), make([]byte, 60)...), false},
		"short":          {[]byte{0x1A, 0x45}, false},
	} {
		if got := streamable(bytes.NewReader(c.data), int64(len(c.data))); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	// moov not arrived yet: not known to be first.
	head := bytes.Join([][]byte{box("ftyp", 24), box("free", 8)}, nil)
	if streamable(bytes.NewReader(head), int64(len(head))) {
		t.Error("moov not there yet")
	}
}

type arrivalLog struct {
	declared []ArrivalNote
	progress int
	arrived  []string // root|rel
	withdraw int
}

func (l *arrivalLog) Declare(_ context.Context, n ArrivalNote) error {
	l.declared = append(l.declared, n)
	return nil
}
func (l *arrivalLog) Progress(context.Context, id.ID, int64, int64, bool) error {
	l.progress++
	return nil
}
func (l *arrivalLog) Arrived(_ context.Context, _ id.ID, root, rel string) error {
	l.arrived = append(l.arrived, root+"|"+rel)
	return nil
}
func (l *arrivalLog) Withdraw(context.Context, id.ID) error { l.withdraw++; return nil }

// A film served slowly is declared once its head has arrived, where it is
// written (the library's .protoflix), and moved with its row at the end; one
// that cannot be read as it comes is not.
func TestAFilmIsDeclaredWhileItArrives(t *testing.T) {
	for name, head := range map[string][]byte{"matroska": {0x1A, 0x45, 0xDF, 0xA3}, "avi": []byte("RIFF")} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			log := &arrivalLog{}
			e.s.o.Arrivals = log
			body := append(append([]byte{}, head...), make([]byte, 20<<20)...)
			base := serve(t, func(rw http.ResponseWriter, r *http.Request) {
				rw.Header().Set("Content-Type", "video/x-matroska")
				rw.Header().Set("Content-Length", strconv.Itoa(len(body)))
				fl := rw.(http.Flusher)
				for off := 0; off < len(body); off += 9 << 20 {
					rw.Write(body[off:min(off+9<<20, len(body))])
					fl.Flush()
					time.Sleep(1100 * time.Millisecond) // past a second: the progress is saved
				}
			})
			d, err := e.fetch(base+"/Inception.2010.mkv", 1)
			if err != nil || d.State != Completed {
				t.Fatalf("%+v %v", d, err)
			}
			if name == "avi" {
				if len(log.declared) != 0 || len(log.arrived) != 1 {
					t.Fatalf("avi: %+v", log)
				}
				return
			}
			if len(log.declared) != 1 {
				t.Fatalf("declared: %+v", log)
			}
			n := log.declared[0]
			if n.Name != "Inception.2010.mkv" || n.Total != int64(len(body)) || n.Done < arrivalAt ||
				filepath.Dir(n.Part) != filepath.Join(e.root, stagingDir) {
				t.Fatalf("note: %+v", n)
			}
			if len(log.arrived) != 1 || log.arrived[0] != e.root+"|"+d.ImportedAs || log.withdraw != 0 {
				t.Fatalf("end: %+v (%s)", log, d.ImportedAs)
			}
		})
	}
}

// A debrid link names its file only in its answer: the episode is written
// beside the series, where that name points, not beside the films the bare
// link pointed to. Otherwise it is declared and identified as a film.
func TestAnEpisodeNamedByItsAnswerArrivesBesideTheSeries(t *testing.T) {
	e, series := autoEnv(t, true)
	log := &arrivalLog{}
	e.s.o.Arrivals = log
	name := "Surveillant.S01E01.FRENCH.1080p.WEB.H264-GL0P.mkv"
	body := append([]byte{0x1A, 0x45, 0xDF, 0xA3}, make([]byte, 20<<20)...)
	base := serve(t, func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "application/octet-stream")
		rw.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		rw.Header().Set("Content-Length", strconv.Itoa(len(body)))
		fl := rw.(http.Flusher)
		for off := 0; off < len(body); off += 9 << 20 {
			rw.Write(body[off:min(off+9<<20, len(body))])
			fl.Flush()
			time.Sleep(1100 * time.Millisecond)
		}
	})
	d := e.addAuto(base + "/dl/cc65971fc7e5de70cded9898e2ce78e9")
	if d.State != Completed || d.Library != series.ID {
		t.Fatalf("%+v", d)
	}
	if len(log.declared) != 1 || filepath.Dir(log.declared[0].Part) != filepath.Join(series.Sources[0].Root, stagingDir) {
		t.Fatalf("declared: %+v", log.declared)
	}
	if got := files(t, e.root); len(got) != 0 {
		t.Fatalf("left beside the films: %v", got)
	}
}
