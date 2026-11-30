package downloads

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync/atomic"
	"time"

	"protoflix/server/internal/downloads/archivewire"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/protocol"
)

// ArchiveProgram is the archives module's program, installed from the
// repository (ADR 0035, §6): it opens what the standard library cannot.
type ArchiveProgram interface {
	modules.Module
	modules.Purger
	Close()
	Call(ctx context.Context, method string, params, result any) error
	Serve(method string, h protocol.Handler)
}

// RarModule sits around that program in the catalogue: RAR archives go to it.
type RarModule struct {
	ArchiveProgram
	S *Service
}

// Notices of the program, when it has some.
func (m *RarModule) Notices() []modules.Notice {
	if n, ok := m.ArchiveProgram.(modules.Noticer); ok {
		return n.Notices()
	}
	return nil
}

// Configure starts or stops the program, and lets it read the archives it is given.
func (m *RarModule) Configure(ctx context.Context, enabled bool, settings map[string]any) {
	m.ArchiveProgram.Serve(archivewire.MethodSource, m.S.serveSource)
	m.ArchiveProgram.Configure(ctx, enabled, settings)
	m.S.attachRar(m, enabled)
}

// Close ends the program: no archive may be sent to it any more.
func (m *RarModule) Close() {
	m.ArchiveProgram.Close()
	m.S.attachRar(m, false)
}

func (s *Service) attachRar(m *RarModule, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if on {
		s.rar = m
	} else if s.rar == m {
		s.rar = nil
	}
}

func (s *Service) rarProgram() *RarModule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rar
}

const (
	// rarReadBudget: how many times its size the module may read an archive, for
	// one extraction. The list, the files in order, and a few new starts (a pause,
	// a decoder dropped) fit; a module going round in circles does not.
	rarReadBudget = 8
	rarListTime   = 5 * time.Minute // to read all of an archive's headers
	rarReadTime   = 2 * time.Minute // for one piece of a file
)

// rarSource is an archive the module may read, while it is taken out.
type rarSource struct {
	f      *os.File
	size   int64
	budget int64
	served atomic.Int64
	grow   *growing // while it is still arriving: wait for its bytes
}

// serveSource gives the module bytes of an archive the server opened for it,
// and nothing else: a reference names the archive, never a path.
func (s *Service) serveSource(ctx context.Context, _ string, params json.RawMessage) (any, error) {
	var in archivewire.SourceRequest
	if err := json.Unmarshal(params, &in); err != nil {
		return nil, protocol.Errorf(protocol.CodeBadRequest, "source")
	}
	v, ok := s.sources.Load(in.Ref)
	if !ok {
		return nil, protocol.Errorf(archivewire.CodeUnknown, "no archive under this reference")
	}
	src := v.(*rarSource)
	if in.Offset < 0 || in.Length <= 0 || in.Length > archivewire.MaxSourceChunk {
		return nil, protocol.Errorf(protocol.CodeBadRequest, "outside the archive")
	}
	if in.Offset >= src.size {
		return archivewire.SourceResult{}, nil
	}
	n := min(int64(in.Length), src.size-in.Offset)
	if src.grow != nil {
		// What is there, as soon as there is some: the module reads in order.
		have := src.grow.past(ctx, in.Offset)
		if have <= in.Offset {
			return nil, protocol.Errorf(archivewire.CodeUnknown, "the archive stopped arriving")
		}
		n = min(n, have-in.Offset)
	}
	if src.served.Add(n) > src.budget {
		return nil, protocol.Errorf(archivewire.CodeOverread, "archive read too many times")
	}
	buf := make([]byte, n)
	got, err := src.f.ReadAt(buf, in.Offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, protocol.Errorf(protocol.CodeUnavailable, "archive unreadable")
	}
	return archivewire.SourceResult{Data: buf[:got]}, nil
}

// moduleDown: the module is not there, or broke while it read. Worth another try.
func moduleDown(err error) error {
	return errors.Join(say("Le module Archives RAR ne répond pas : nouvel essai bientôt."), err)
}

// rarRefusal turns what the module says into the server's own refusal. The
// module's words go to the logs only.
func (s *Service) rarRefusal(err error) error {
	var pe *protocol.Error
	if !errors.As(err, &pe) {
		if errors.Is(err, context.Canceled) || errors.Is(err, errStopped) {
			return err
		}
		return moduleDown(err)
	}
	s.log.Info("archive refused by the module", slog.String("code", pe.Code), slog.String("detail", protocol.Text(pe.Message)))
	switch pe.Code {
	case archivewire.CodeCorrupt, archivewire.CodeOverread:
		return errArchiveCorrupt
	case archivewire.CodeEncrypted:
		return errArchiveLocked
	case archivewire.CodeUnsupported:
		return archiveRefused("archive_unsupported", "Cette archive RAR utilise une variante que ProtoFlix ne sait pas lire.")
	case archivewire.CodeVolumes:
		return archiveRefused("archive_unsupported", "Cette archive RAR continue dans d’autres fichiers (.part2.rar, .r00…) : les archives en plusieurs parties ne sont pas encore prises en charge.")
	case archivewire.CodeTooMany:
		return errArchiveMany
	}
	return moduleDown(err)
}

// openRar lists a RAR through the module. The list is checked as it comes:
// numbered in order, names and counts bounded, before anything is believed.
func (s *Service) openRar(ctx context.Context, f *os.File, size int64) (*openedArchive, error) {
	m := s.rarProgram()
	if m == nil {
		return nil, jobs.Permanent("archive_unsupported", say("Cette archive est un RAR : installez et activez le module « Archives RAR » pour en extraire les vidéos et les sons. Elle reste dans le dossier d’arrivée."))
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	ar := archivewire.Archive{Ref: hex.EncodeToString(raw[:]), Size: size}
	s.sources.Store(ar.Ref, &rarSource{f: f, size: size, budget: size*rarReadBudget + 64<<20})
	closed := false
	a := &openedArchive{close: func() {
		if closed {
			return
		}
		closed = true
		s.sources.Delete(ar.Ref)
		cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = m.Call(cctx, archivewire.MethodClose, ar, nil)
	}}
	fail := func(err error) (*openedArchive, error) {
		a.close()
		return nil, err
	}
	for {
		var page archivewire.ListResult
		lctx, cancel := context.WithTimeout(ctx, rarListTime)
		err := m.Call(lctx, archivewire.MethodList, archivewire.ListRequest{Archive: ar, From: len(a.entries)}, &page)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return fail(ctx.Err())
			}
			return fail(s.rarRefusal(err))
		}
		if len(page.Entries) > archivewire.PageSize || (page.More && len(page.Entries) == 0) {
			return fail(errArchiveCorrupt)
		}
		for _, e := range page.Entries {
			if e.Index != len(a.entries) || len(e.Name) > archivewire.MaxName || e.Size < 0 {
				return fail(errArchiveCorrupt)
			}
			x := archived{name: e.Name, size: uint64(e.Size), regular: e.Regular, encrypted: e.Encrypted}
			if e.UnknownSize {
				x.unsupported = "Cette archive RAR ne dit pas la taille de ses fichiers : elle ne peut pas être extraite sans risque."
			}
			index := e.Index
			x.key = fmt.Sprintf("r%d", index)
			x.open = func(ctx context.Context) (io.ReadCloser, error) {
				return &rarEntry{s: s, m: m, ctx: ctx, ar: ar, index: index}, nil
			}
			a.entries = append(a.entries, x)
			if len(a.entries) > maxArchiveEntries {
				return fail(errArchiveMany)
			}
		}
		if !page.More {
			return a, nil
		}
	}
}

// rarEntry reads one file of a RAR from the module, a piece at a time.
type rarEntry struct {
	s     *Service
	m     *RarModule
	ctx   context.Context
	ar    archivewire.Archive
	index int
	off   int64
	eof   bool
	// patient: the archive is still arriving, a piece may wait for it.
	patient bool
}

func (r *rarEntry) Read(p []byte) (int, error) {
	if r.eof {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	ask := min(len(p), archivewire.MaxChunk)
	var res archivewire.ReadResult
	ctx, cancel := r.ctx, context.CancelFunc(func() {})
	if !r.patient {
		ctx, cancel = context.WithTimeout(r.ctx, rarReadTime)
	}
	err := r.m.Call(ctx, archivewire.MethodRead, archivewire.ReadRequest{Archive: r.ar, Index: r.index, Offset: r.off, Max: ask}, &res)
	cancel()
	if err != nil {
		if r.ctx.Err() != nil {
			return 0, r.ctx.Err()
		}
		return 0, r.s.rarRefusal(err)
	}
	if len(res.Data) > ask {
		return 0, errArchiveBomb // more than asked: what it says of sizes is worth nothing
	}
	if len(res.Data) == 0 && !res.EOF {
		return 0, errArchiveCorrupt // neither bytes nor an end: it would go round forever
	}
	n := copy(p, res.Data)
	r.off += int64(n)
	if res.EOF {
		r.eof = true
		if n == 0 {
			return 0, io.EOF
		}
	}
	return n, nil
}

func (r *rarEntry) Close() error { return nil }
