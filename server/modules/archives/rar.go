package main

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/nwaples/rardecode/v2"

	"protoflix/server/internal/downloads/archivewire"
	"protoflix/server/internal/modules/protocol"
)

// Bounds of the module's own memory. The launcher caps what it may allocate
// (1 GiB): a decoder holds its dictionary, so at most two are kept, each with
// at most maxDictionary. A bigger dictionary is refused, not attempted.
const (
	maxDictionary = 256 << 20
	maxDecoders   = 2
	maxArchives   = 8                // known archives, their lists kept
	idleAfter     = 10 * time.Minute // an archive the server stopped asking about
	readAhead     = 256 << 10        // asked of the server at least, for small reads
)

type fetcher func(ctx context.Context, ref string, off int64, n int) ([]byte, error)

// archives are the ones the server opened for the module, by reference.
type archives struct {
	fetch fetcher
	work  chan struct{} // one slot per decoder at work

	mu    sync.Mutex
	known map[string]*archive
}

func newArchives(f fetcher) *archives {
	return &archives{fetch: f, work: make(chan struct{}, maxDecoders), known: map[string]*archive{}}
}

// archive is one archive: its list once read, and where its decoder is.
type archive struct {
	mu      sync.Mutex // one call at a time on it
	ref     string
	size    int64
	used    time.Time
	entries []archivewire.Entry
	listed  bool              // all of them: the archive's end was read
	lister  *rardecode.Reader // where the list stopped, while it is not whole
	listSrc *source

	rd  *rardecode.Reader // nil until a read, or once dropped
	src *source           // what rd reads
	cur int               // entry rd is on, -1 before the first
	off int64             // bytes of it already given
}

// get finds an archive, or starts one. The oldest goes when there are too many;
// a decoder beyond the first maxDecoders is dropped, to be opened again if asked.
func (a *archives) get(ref string, size int64) (*archive, error) {
	if ref == "" || size <= 0 {
		return nil, &protocol.Error{Code: protocol.CodeBadRequest, Message: "archive sans référence ou vide"}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	for r, x := range a.known {
		if now.Sub(x.used) > idleAfter {
			delete(a.known, r)
		}
	}
	x := a.known[ref]
	if x == nil || x.size != size {
		x = &archive{ref: ref, size: size, cur: -1}
		a.known[ref] = x
	}
	x.used = now
	for len(a.known) > maxArchives {
		var oldest *archive
		for _, y := range a.known {
			if oldest == nil || y.used.Before(oldest.used) {
				oldest = y
			}
		}
		delete(a.known, oldest.ref)
	}
	return x, nil
}

func (a *archives) close(ref string) {
	a.mu.Lock()
	delete(a.known, ref)
	a.mu.Unlock()
}

// begin takes a decoder's slot, and drops the decoders of other archives beyond
// the allowed number: their memory goes back before this one takes some.
func (a *archives) begin(ctx context.Context, x *archive) (func(), error) {
	select {
	case a.work <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	a.mu.Lock()
	var open []*archive
	for _, y := range a.known {
		if y != x && y.rd != nil && y.mu.TryLock() {
			open = append(open, y)
		}
	}
	for len(open) >= maxDecoders {
		oldest := 0
		for i, y := range open {
			if y.used.Before(open[oldest].used) {
				oldest = i
			}
		}
		open[oldest].rd, open[oldest].src, open[oldest].cur, open[oldest].off = nil, nil, -1, 0
		open[oldest].mu.Unlock()
		open = append(open[:oldest], open[oldest+1:]...)
	}
	for _, y := range open {
		y.mu.Unlock()
	}
	a.mu.Unlock()
	return func() { <-a.work }, nil
}

func (a *archives) open(ctx context.Context, x *archive) (*rardecode.Reader, *source, error) {
	src := &source{ctx: ctx, fetch: a.fetch, ref: x.ref, size: x.size}
	rd, err := rardecode.NewReader(src, rardecode.MaxDictionarySize(maxDictionary), rardecode.BufferSize(archivewire.MaxChunk))
	if err != nil {
		return nil, nil, refusal(err)
	}
	return rd, src, nil
}

// list reads the archive's headers, skipping the data, only as far as the page
// asked needs: an archive still arriving gives its first entries before the
// rest (its headers come each before its data). Read once, they are kept.
func (a *archives) list(ctx context.Context, in archivewire.ListRequest) (archivewire.ListResult, error) {
	x, err := a.get(in.Ref, in.Size)
	if err != nil {
		return archivewire.ListResult{}, err
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	n := in.Max
	if n <= 0 || n > archivewire.PageSize {
		n = archivewire.PageSize
	}
	if in.From < 0 || in.From > archivewire.MaxEntries {
		return archivewire.ListResult{}, &protocol.Error{Code: protocol.CodeBadRequest, Message: "page hors de la liste"}
	}
	if !x.listed && len(x.entries) < in.From+n {
		done, err := a.begin(ctx, x)
		if err != nil {
			return archivewire.ListResult{}, err
		}
		err = a.scan(ctx, x, in.From+n)
		done()
		if err != nil {
			x.entries, x.lister, x.listSrc = nil, nil, nil // the next list starts clean
			return archivewire.ListResult{}, err
		}
	}
	if in.From > len(x.entries) {
		return archivewire.ListResult{}, &protocol.Error{Code: protocol.CodeBadRequest, Message: "page hors de la liste"}
	}
	end := min(in.From+n, len(x.entries))
	return archivewire.ListResult{Entries: x.entries[in.From:end], More: end < len(x.entries) || !x.listed}, nil
}

// scan reads headers until want entries are known, or the archive ends.
func (a *archives) scan(ctx context.Context, x *archive, want int) error {
	if x.lister == nil {
		rd, src, err := a.open(ctx, x)
		if err != nil {
			return err
		}
		x.lister, x.listSrc, x.entries = rd, src, nil
	}
	x.listSrc.ctx = ctx
	for len(x.entries) < want {
		h, err := x.lister.Next()
		if errors.Is(err, io.EOF) {
			x.listed, x.lister, x.listSrc = true, nil, nil
			return nil
		}
		if err != nil {
			return refusal(err)
		}
		i := len(x.entries)
		if i >= archivewire.MaxEntries {
			return &protocol.Error{Code: archivewire.CodeTooMany, Message: "trop d'entrées"}
		}
		if len(h.Name) > archivewire.MaxName {
			return &protocol.Error{Code: archivewire.CodeCorrupt, Message: "nom trop long"}
		}
		x.entries = append(x.entries, archivewire.Entry{
			Index: i, Name: h.Name, Size: h.UnPackedSize,
			Regular:   !h.IsDir && h.LinkType == 0 && h.Mode().IsRegular(),
			Encrypted: h.Encrypted, UnknownSize: h.UnKnownSize,
		})
	}
	return nil
}

// read gives the next bytes of an entry. The decoder stays where it is between
// two reads; going back, or a lost decoder, starts again from the archive's
// beginning (a solid archive cannot do otherwise).
func (a *archives) read(ctx context.Context, in archivewire.ReadRequest) (archivewire.ReadResult, error) {
	if in.Index < 0 || in.Index >= archivewire.MaxEntries || in.Offset < 0 || in.Max <= 0 {
		return archivewire.ReadResult{}, &protocol.Error{Code: protocol.CodeBadRequest, Message: "lecture hors de l'archive"}
	}
	x, err := a.get(in.Ref, in.Size)
	if err != nil {
		return archivewire.ReadResult{}, err
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	done, err := a.begin(ctx, x)
	if err != nil {
		return archivewire.ReadResult{}, err
	}
	defer done()
	res, err := x.readAt(ctx, a, in)
	if err != nil {
		x.rd, x.src, x.cur, x.off = nil, nil, -1, 0 // whatever happened, the next read starts clean
	}
	return res, err
}

func (x *archive) readAt(ctx context.Context, a *archives, in archivewire.ReadRequest) (archivewire.ReadResult, error) {
	if x.rd == nil || x.cur > in.Index || (x.cur == in.Index && x.off > in.Offset) {
		rd, src, err := a.open(ctx, x)
		if err != nil {
			return archivewire.ReadResult{}, err
		}
		x.rd, x.src, x.cur, x.off = rd, src, -1, 0
	}
	x.src.ctx = ctx // the source answers for the call being served
	for x.cur < in.Index {
		if _, err := x.rd.Next(); err != nil {
			if errors.Is(err, io.EOF) {
				return archivewire.ReadResult{}, &protocol.Error{Code: archivewire.CodeCorrupt, Message: "pas d'entrée à cet index"}
			}
			return archivewire.ReadResult{}, refusal(err)
		}
		x.cur, x.off = x.cur+1, 0
	}
	if x.off < in.Offset {
		n, err := io.CopyN(io.Discard, x.rd, in.Offset-x.off)
		x.off += n
		if err != nil {
			if errors.Is(err, io.EOF) {
				return archivewire.ReadResult{EOF: true}, nil
			}
			return archivewire.ReadResult{}, refusal(err)
		}
	}
	buf := make([]byte, min(in.Max, archivewire.MaxChunk))
	n, err := io.ReadFull(x.rd, buf)
	x.off += int64(n)
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return archivewire.ReadResult{Data: buf[:n], EOF: true}, nil
	case err != nil:
		return archivewire.ReadResult{}, refusal(err)
	}
	return archivewire.ReadResult{Data: buf[:n]}, nil
}

// refusal names what went wrong for the server. What the server said while
// the archive was read (gone, stopped) goes back as it came.
func refusal(err error) error {
	var se *sourceError
	if errors.As(err, &se) {
		return se.err
	}
	code, msg := archivewire.CodeCorrupt, "archive abîmée ou incomplète"
	switch {
	case errors.Is(err, rardecode.ErrArchiveEncrypted), errors.Is(err, rardecode.ErrArchivedFileEncrypted),
		errors.Is(err, rardecode.ErrBadPassword):
		code, msg = archivewire.CodeEncrypted, "archive protégée par un mot de passe"
	case errors.Is(err, rardecode.ErrMultiVolume), errors.Is(err, rardecode.ErrBadVolumeNumber):
		code, msg = archivewire.CodeVolumes, "archive en plusieurs parties"
	case errors.Is(err, rardecode.ErrDictionaryTooLarge), errors.Is(err, rardecode.ErrPlatformIntSize),
		errors.Is(err, rardecode.ErrUnknownDecoder), errors.Is(err, rardecode.ErrUnsupportedDecoder),
		errors.Is(err, rardecode.ErrMultipleDecoders), errors.Is(err, rardecode.ErrUnknownVersion),
		errors.Is(err, rardecode.ErrUnknownEncryptMethod):
		code, msg = archivewire.CodeUnsupported, "variante de RAR non prise en charge"
	}
	return &protocol.Error{Code: code, Message: msg + " : " + protocol.Text(err.Error())}
}

// sourceError carries what the server said, through the decoder.
type sourceError struct{ err error }

func (e *sourceError) Error() string { return e.err.Error() }

// source reads the archive through the server, seeking where the decoder skips.
type source struct {
	ctx   context.Context
	fetch fetcher
	ref   string
	size  int64
	off   int64
	buf   []byte // bytes from bufAt on, already received
	bufAt int64
}

func (s *source) Read(p []byte) (int, error) {
	if s.off >= s.size {
		return 0, io.EOF
	}
	if s.off < s.bufAt || s.off >= s.bufAt+int64(len(s.buf)) {
		n := min(max(len(p), readAhead), archivewire.MaxSourceChunk)
		data, err := s.fetch(s.ctx, s.ref, s.off, n)
		if err != nil {
			return 0, &sourceError{err}
		}
		if len(data) == 0 || len(data) > n {
			return 0, io.ErrUnexpectedEOF
		}
		s.buf, s.bufAt = data, s.off
	}
	n := copy(p, s.buf[s.off-s.bufAt:])
	s.off += int64(n)
	return n, nil
}

func (s *source) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += s.off
	case io.SeekEnd:
		offset += s.size
	default:
		return 0, errors.New("seek: whence")
	}
	if offset < 0 {
		return 0, errors.New("seek: before the start")
	}
	s.off = offset
	return offset, nil
}
