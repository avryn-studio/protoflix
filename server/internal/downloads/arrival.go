package downloads

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"log/slog"
	"os"
	"time"

	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/id"
)

// Watching a film while it downloads (ADR 0048). Once enough of a lone video
// file has arrived to read its header, and if its container can be read as it
// comes, it is declared to the catalogue, which identifies it and lets it be
// played up to what has arrived. At the end its catalogue row moves with it.

// Arrivals is the catalogue's side. Each call is best effort: a failure here
// never stops a download.
type Arrivals interface {
	// Declare records the file written at part (an absolute path, in a
	// library's .protoflix folder). Declared again, nothing changes.
	Declare(ctx context.Context, n ArrivalNote) error
	// Progress says how far it has come.
	Progress(ctx context.Context, downloadID id.ID, done, rateBps int64, paused bool) error
	// Arrived moves the row to where the file now is: rel, in the source
	// rooted at root.
	Arrived(ctx context.Context, downloadID id.ID, root, rel string) error
	// Withdraw retires a file that will not arrive.
	Withdraw(ctx context.Context, downloadID id.ID) error
}

// ArrivalNote describes a declared file.
type ArrivalNote struct {
	DownloadID  id.ID
	Part        string
	Name        string
	TMDB        int64
	Total, Done int64
	RateBps     int64
}

const (
	// arrivalAt: bytes there before the file is declared, enough for a
	// container's header and the analysis that reads it.
	arrivalAt = 8 << 20
	// arrivalEvery: how often its progress is told.
	arrivalEvery = 5 * time.Second
)

// arriving follows one download's declared file.
type arriving struct {
	declared bool
	refused  bool // looked at and not declared: not again
	last     time.Time
}

// mayArrive: a lone file of a kind a library plays (not an archive, not music).
func (s *Service) mayArrive(d *Download) bool {
	if s.o.Arrivals == nil || d.BytesTotal == nil || *d.BytesTotal <= arrivalAt {
		return false
	}
	if s.o.IsMedia != nil && !s.o.IsMedia(d.Name) {
		return false
	}
	return natureOf(d.Name).kind() != library.Music
}

// considerArrival declares the file once its head says it can be read as it
// comes, and tells its progress after.
func (s *Service) considerArrival(ctx context.Context, d *Download, part string, a *arriving) {
	if a.refused || !s.mayArrive(d) {
		return
	}
	if !a.declared {
		if d.BytesDone < arrivalAt {
			return
		}
		f, err := os.Open(part)
		if err != nil {
			a.refused = true
			return
		}
		ok := streamable(f, d.BytesDone)
		f.Close()
		if !ok {
			a.refused = true // read once whole, as before
			return
		}
		n := ArrivalNote{DownloadID: d.ID, Part: part, Name: d.Name, TMDB: d.TMDB, Total: *d.BytesTotal, Done: d.BytesDone, RateBps: d.RateBps}
		if err := s.o.Arrivals.Declare(context.WithoutCancel(ctx), n); err != nil {
			s.log.WarnContext(ctx, "download: declare arrival", slog.Any("error", err))
			a.refused = true
			return
		}
		a.declared, a.last = true, time.Now()
		return
	}
	if time.Since(a.last) >= arrivalEvery {
		a.last = time.Now()
		if err := s.o.Arrivals.Progress(context.WithoutCancel(ctx), d.ID, d.BytesDone, d.RateBps, false); err != nil {
			s.log.WarnContext(ctx, "download: arrival progress", slog.Any("error", err))
		}
	}
}

// arrivalPaused, arrivalArrived and arrivalWithdrawn: the other moments of a
// download, for its declared file if any.
func (s *Service) arrivalPaused(ctx context.Context, d Download) {
	if s.o.Arrivals != nil {
		_ = s.o.Arrivals.Progress(context.WithoutCancel(ctx), d.ID, d.BytesDone, 0, true)
	}
}

func (s *Service) arrivalArrived(ctx context.Context, d Download, root, rel string) {
	if s.o.Arrivals == nil {
		return
	}
	if err := s.o.Arrivals.Arrived(context.WithoutCancel(ctx), d.ID, root, rel); err != nil {
		s.log.WarnContext(ctx, "download: arrival end", slog.Any("error", err))
	}
}

func (s *Service) arrivalWithdrawn(ctx context.Context, d Download) {
	if s.o.Arrivals == nil {
		return
	}
	if err := s.o.Arrivals.Withdraw(context.WithoutCancel(ctx), d.ID); err != nil {
		s.log.WarnContext(ctx, "download: arrival withdrawn", slog.Any("error", err))
	}
}

// streamable says whether a file can be read from its start as it arrives,
// from its first have bytes: Matroska and WebM, MPEG-TS, and MP4 or MOV whose
// index (moov) comes before the media (mdat). Not AVI: its index is at the end.
func streamable(r io.ReaderAt, have int64) bool {
	var head [12]byte
	if n, _ := r.ReadAt(head[:], 0); n < len(head) {
		return false
	}
	switch {
	case bytes.Equal(head[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}): // EBML: Matroska, WebM
		return true
	case head[0] == 0x47: // MPEG-TS: a sync byte every 188
		var b [1]byte
		_, err := r.ReadAt(b[:], 188)
		return err == nil && b[0] == 0x47
	case string(head[4:8]) == "ftyp":
		return moovFirst(r, have)
	}
	return false
}

// moovFirst walks an MP4's top-level boxes within what has arrived.
func moovFirst(r io.ReaderAt, have int64) bool {
	var off int64
	for i := 0; i < 64 && off+8 <= have; i++ {
		var h [16]byte
		if _, err := r.ReadAt(h[:8], off); err != nil {
			return false
		}
		size := int64(binary.BigEndian.Uint32(h[:4]))
		kind := string(h[4:8])
		switch kind {
		case "moov":
			return true
		case "mdat":
			return false
		}
		switch size {
		case 0:
			return false // to the end of the file: no moov before
		case 1:
			if _, err := r.ReadAt(h[8:16], off+8); err != nil {
				return false
			}
			size = int64(binary.BigEndian.Uint64(h[8:16]))
		}
		if size < 8 {
			return false
		}
		off += size
	}
	return false
}
