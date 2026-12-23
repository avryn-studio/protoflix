package downloads

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/downloads/archivewire"
	"protoflix/server/internal/platform/id"
)

// Extraction while the archive arrives (ADR 0035, §7).
//
// The download writes the archive as always, so a stop is resumed the same
// way. Behind it, files are taken out as soon as their bytes are there, into
// their library's staging folder, and analysed. Nothing is filed: at the end,
// unpack runs as it would have, on what the archive says once whole, and
// takes a file already out instead of extracting it again when it is the same
// entry (same place in the archive, name, size, and for a ZIP the checksum the
// directory gives). Whatever goes wrong here only stops the early work: unpack
// does it again, with its own refusals.

// growing is a file being written: how much is there, and whether more comes.
type growing struct {
	mu    sync.Mutex
	cond  *sync.Cond
	size  int64
	ended bool
}

func newGrowing(have int64) *growing {
	g := &growing{size: have}
	g.cond = sync.NewCond(&g.mu)
	return g
}

func (g *growing) add(n int) {
	g.mu.Lock()
	g.size += int64(n)
	g.cond.Broadcast()
	g.mu.Unlock()
}

// end says nothing more comes: complete, failed or stopped.
func (g *growing) end() {
	g.mu.Lock()
	g.ended = true
	g.cond.Broadcast()
	g.mu.Unlock()
}

// past waits until there are bytes beyond off, and says how many are there in
// all; off itself when none will come.
func (g *growing) past(ctx context.Context, off int64) int64 {
	stop := context.AfterFunc(ctx, func() {
		g.mu.Lock()
		g.cond.Broadcast()
		g.mu.Unlock()
	})
	defer stop()
	g.mu.Lock()
	defer g.mu.Unlock()
	for g.size <= off && !g.ended && ctx.Err() == nil {
		g.cond.Wait()
	}
	return max(g.size, off)
}

// follow reads a growing file in order, waiting for what is not there yet.
type follow struct {
	ctx context.Context
	f   *os.File
	g   *growing
	off int64
}

func (r *follow) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	have := r.g.past(r.ctx, r.off)
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if have <= r.off || r.off < 0 {
		return 0, io.EOF
	}
	n, err := r.f.ReadAt(p[:min(int64(len(p)), have-r.off)], r.off)
	r.off += int64(n)
	if errors.Is(err, io.EOF) && n > 0 {
		err = nil
	}
	return n, err
}

// stagedFile is a file taken out early, analysed or not.
type stagedFile struct {
	name   string
	size   uint64
	crc    uint32 // ZIP: as the local header says, and as checked
	path   string
	tags   map[string]string
	probed bool
}

// early is the extraction following one download.
type early struct {
	g      *growing
	cancel context.CancelFunc
	done   chan struct{}

	mu     sync.Mutex
	staged map[string]stagedFile
}

// take hands over a file taken out early, if it is this entry.
func (e *early) take(x archived) (stagedFile, bool) {
	if e == nil || x.key == "" {
		return stagedFile{}, false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	f, ok := e.staged[x.key]
	if !ok || f.name != x.name || f.size != x.size || (x.crc != 0 && f.crc != x.crc) {
		return stagedFile{}, false
	}
	delete(e.staged, x.key)
	if _, err := os.Stat(f.path); err != nil {
		return stagedFile{}, false
	}
	return f, true
}

// drop removes what was taken out and not handed over.
func (e *early) drop() {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for k, f := range e.staged {
		_ = os.Remove(f.path)
		delete(e.staged, k)
	}
}

// stop ends the early work for good: the download failed or stopped.
func (e *early) stop() {
	e.g.end()
	e.cancel()
	<-e.done
	e.drop()
}

// earlyKind says which archive the first bytes are, if one this server can
// take out while it arrives; "" otherwise.
func (s *Service) earlyKind(head []byte) string {
	if !s.archivesOn() {
		return ""
	}
	switch {
	case bytes.HasPrefix(head, []byte("PK\x03\x04")):
		return "zip"
	case (bytes.HasPrefix(head, []byte("Rar!\x1a\x07\x00")) || bytes.HasPrefix(head, []byte("Rar!\x1a\x07\x01"))) && s.rarProgram() != nil:
		return "rar"
	}
	return ""
}

// startEarly follows the download of an archive of total bytes, have of them
// already there. d is a copy: the download goes on changing its own.
func (s *Service) startEarly(ctx context.Context, d Download, part, kind string, have, total int64) *early {
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	e := &early{g: newGrowing(have), cancel: cancel, done: make(chan struct{}), staged: map[string]stagedFile{}}
	s.dropExtracted(ctx, d) // what an earlier attempt took out: taken out again
	go func() {
		defer close(e.done)
		// What reads a stranger's archive never takes the server down: the end does the work again.
		defer func() {
			if v := recover(); v != nil {
				s.log.ErrorContext(ctx, "early extraction broke, the end will do it", slog.Any("panic", v), slog.String("stack", string(debug.Stack())))
			}
		}()
		f, err := os.Open(part)
		if err != nil {
			return
		}
		defer f.Close()
		var why error
		if kind == "rar" {
			why = s.earlyRar(ctx, e, d, f, total)
		} else {
			why = s.earlyZip(ctx, e, d, f, total)
		}
		if why != nil && ctx.Err() == nil {
			s.log.InfoContext(ctx, "early extraction stopped, the end will do it", slog.Any("why", why))
		}
	}()
	return e
}

// earlyBounds keeps the early work within what unpack would accept: the same
// counts and sizes, on what is known so far.
type earlyBounds struct {
	s       *Service
	d       Download
	total   int64 // the archive's size
	limit   uint64
	entries int
	kept    int
	out     uint64
}

var errEarlyStop = errors.New("early extraction: left to the end")

func (b *earlyBounds) entry() error {
	if b.entries++; b.entries > maxArchiveEntries {
		return errEarlyStop
	}
	return nil
}

// addSizes adds two sizes an archive declares, stopping at the largest instead of wrapping: entries
// saying nearly 2^64 bytes each would otherwise sum to a small total and pass the ratio and the size
// limit, filling the disk with what came before them (audit V1, 3.4).
func addSizes(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}

func (b *earlyBounds) keep(size uint64) error {
	b.kept++
	b.out = addSizes(b.out, size)
	if b.kept > maxArchiveKept || b.out > uint64(b.total)*maxArchiveRatio || b.out > b.limit {
		return errEarlyStop
	}
	return nil
}

// stage takes one file out early: written beside its library, then analysed.
func (s *Service) stage(ctx context.Context, e *early, d Download, key, name, rel string, size uint64, crc uint32, r io.Reader) error {
	out := stagedName(s.stagePath(ctx, &d, rel), key)
	h := crc32.NewIEEE()
	if crc != 0 {
		r = io.TeeReader(r, h)
	}
	if err := s.writeOut(ctx, r, size, out, func(int, bool) error { return nil }); err != nil {
		return err
	}
	if crc != 0 && h.Sum32() != crc {
		_ = os.Remove(out)
		return errArchiveCorrupt
	}
	f := stagedFile{name: name, size: size, crc: crc, path: out}
	if tags, err := s.checkMedia(ctx, out); err == nil {
		f.tags, f.probed = tags, true
	}
	e.mu.Lock()
	e.staged[key] = f
	e.mu.Unlock()
	return nil
}

func (s *Service) earlyLimit(ctx context.Context, d Download, total int64) (earlyBounds, error) {
	limit, err := s.sizeLimit(ctx, &d)
	if err != nil {
		return earlyBounds{}, err
	}
	return earlyBounds{s: s, d: d, total: total, limit: uint64(limit)}, nil
}

// earlyZip reads a ZIP's local headers as they arrive: each one comes before
// its data. The directory at the end has the last word; this only prepares.
// An entry whose sizes come after its data (bit 3, what a ZIP written as a
// stream does) is taken out when it is deflated, the stream telling its own
// end, and checked against the sizes and checksum that follow it. Stored that
// way, or encrypted, it stops here.
func (s *Service) earlyZip(ctx context.Context, e *early, d Download, f *os.File, total int64) error {
	b, err := s.earlyLimit(ctx, d, total)
	if err != nil {
		return err
	}
	br := &byteFollow{r: &follow{ctx: ctx, f: f, g: e.g}, buf: make([]byte, 64<<10)}
	for {
		var sig [4]byte
		if _, err := io.ReadFull(br, sig[:]); err != nil {
			return err
		}
		if string(sig[:]) != "PK\x03\x04" {
			return nil // the directory, or something else: the end decides
		}
		var h [26]byte
		if _, err := io.ReadFull(br, h[:]); err != nil {
			return err
		}
		flags := binary.LittleEndian.Uint16(h[2:])
		method := binary.LittleEndian.Uint16(h[4:])
		crc := binary.LittleEndian.Uint32(h[10:])
		csize := uint64(binary.LittleEndian.Uint32(h[14:]))
		usize := uint64(binary.LittleEndian.Uint32(h[18:]))
		nameLen, extraLen := int(binary.LittleEndian.Uint16(h[22:])), int(binary.LittleEndian.Uint16(h[24:]))
		if nameLen > archivewire.MaxName {
			return errEarlyStop
		}
		nx := make([]byte, nameLen+extraLen)
		if _, err := io.ReadFull(br, nx); err != nil {
			return err
		}
		name, extra := string(nx[:nameLen]), nx[nameLen:]
		streamed := flags&0x8 != 0
		if flags&0x1 != 0 || (streamed && method != 8) {
			return errEarlyStop
		}
		zip64 := hasZip64(extra)
		if !streamed && (csize == 0xFFFFFFFF || usize == 0xFFFFFFFF) {
			if usize, csize, err = zip64Sizes(extra, usize, csize); err != nil {
				return err
			}
		}
		if err := b.entry(); err != nil {
			return err
		}
		if !localName(name) {
			return errEarlyStop
		}
		dataAt := br.pos()
		// Data said to go past the archive is a lie, and one large enough would make the place of the
		// next entry negative (audit 2026-12).
		if !streamed && (dataAt > total || csize > uint64(total-dataAt)) {
			return errEarlyStop
		}
		key := fmt.Sprintf("z%d", dataAt)
		rel := arrivedAs(containerName(d.Name), name)
		keptAs := s.keptName(archived{name: name, size: usize, regular: !strings.HasSuffix(name, "/")})
		switch {
		case streamed:
			// Its size is known once it is out: the budget left bounds it meanwhile.
			room := min(b.limit, uint64(total)*maxArchiveRatio)
			if room <= b.out {
				return errEarlyStop
			}
			room -= b.out
			fr := flate.NewReader(br) // a byte reader: flate reads no further than its end
			var got stagedFile
			var werr error
			if keptAs != "" {
				got, werr = s.stageStream(ctx, d, key, name, rel, room, fr)
			} else {
				_, werr = io.Copy(io.Discard, io.LimitReader(fr, int64(room)+1))
			}
			fr.Close()
			if werr != nil {
				return werr
			}
			if crc, csize, usize, err = dataDescriptor(br, zip64); err != nil {
				return err
			}
			if csize != uint64(br.pos()-dataAt)-descriptorLen(zip64, br.signed) {
				s.dropFile(got)
				return errEarlyStop
			}
			if keptAs == "" {
				continue
			}
			if got.size != usize || got.crc != crc {
				s.dropFile(got)
				return errEarlyStop
			}
			if err := b.keep(usize); err != nil {
				s.dropFile(got)
				return err
			}
			s.probe(ctx, e, key, got)
		case keptAs == "" || (method != 0 && method != 8) || csize > uint64(total):
			br.seek(dataAt + int64(csize)) // skipped: its bytes need not be there yet
		default:
			if err := b.keep(usize); err != nil {
				return err
			}
			var body io.Reader = io.LimitReader(br, int64(csize))
			var fr io.ReadCloser
			if method == 8 {
				fr = flate.NewReader(body)
				body = fr
			}
			err := s.stage(ctx, e, d, key, name, rel, usize, crc, body)
			if fr != nil {
				fr.Close()
			}
			if err != nil {
				return err
			}
			br.seek(dataAt + int64(csize))
		}
	}
}

// stageStream writes a deflated entry of unknown size, at most room bytes, and
// says what came out: its size and checksum, to check against its descriptor.
func (s *Service) stageStream(ctx context.Context, d Download, key, name, rel string, room uint64, r io.Reader) (stagedFile, error) {
	out := stagedName(s.stagePath(ctx, &d, rel), key)
	h := crc32.NewIEEE()
	var n uint64
	err := s.writeUpTo(ctx, io.TeeReader(r, h), room, out, &n)
	if err != nil {
		return stagedFile{}, err
	}
	// Its size known only now: the reserve as the end would have checked it,
	// counting it twice rather than not at all.
	if err := s.checkRoomIn(filepath.Dir(out), int64(n)); err != nil {
		_ = os.Remove(out)
		return stagedFile{}, err
	}
	return stagedFile{name: name, size: n, crc: h.Sum32(), path: out}, nil
}

func (s *Service) dropFile(f stagedFile) {
	if f.path != "" {
		_ = os.Remove(f.path)
	}
}

// probe analyses a file taken out, and keeps it for the end.
func (s *Service) probe(ctx context.Context, e *early, key string, f stagedFile) {
	if tags, err := s.checkMedia(ctx, f.path); err == nil {
		f.tags, f.probed = tags, true
	}
	e.mu.Lock()
	e.staged[key] = f
	e.mu.Unlock()
}

func hasZip64(extra []byte) bool {
	for len(extra) >= 4 {
		tag, n := binary.LittleEndian.Uint16(extra), int(binary.LittleEndian.Uint16(extra[2:]))
		if tag == 0x0001 {
			return true
		}
		if 4+n > len(extra) {
			return false
		}
		extra = extra[4+n:]
	}
	return false
}

// dataDescriptor reads what follows a streamed entry: an optional mark, its
// checksum and sizes (on 8 bytes in a ZIP64).
func dataDescriptor(br *byteFollow, zip64 bool) (crc uint32, csize, usize uint64, err error) {
	var w [4]byte
	if _, err = io.ReadFull(br, w[:]); err != nil {
		return
	}
	br.signed = string(w[:]) == "PK\x07\x08"
	if br.signed {
		if _, err = io.ReadFull(br, w[:]); err != nil {
			return
		}
	}
	crc = binary.LittleEndian.Uint32(w[:])
	n := 4
	if zip64 {
		n = 8
	}
	var sz [16]byte
	if _, err = io.ReadFull(br, sz[:2*n]); err != nil {
		return
	}
	if zip64 {
		return crc, binary.LittleEndian.Uint64(sz[:8]), binary.LittleEndian.Uint64(sz[8:16]), nil
	}
	return crc, uint64(binary.LittleEndian.Uint32(sz[:4])), uint64(binary.LittleEndian.Uint32(sz[4:8])), nil
}

// descriptorLen is the size of the descriptor just read, to find where the
// compressed data ended.
func descriptorLen(zip64, signed bool) uint64 {
	n := uint64(12)
	if zip64 {
		n = 20
	}
	if signed {
		n += 4
	}
	return n
}

// byteFollow buffers a follow, and says where it is in the file: flate reads
// from it byte by byte, and must not read past the end of its stream.
type byteFollow struct {
	r      *follow
	buf    []byte
	i, n   int
	signed bool // the last descriptor had its mark
}

func (b *byteFollow) pos() int64 { return b.r.off - int64(b.n-b.i) }

func (b *byteFollow) seek(off int64) { b.r.off, b.i, b.n = off, 0, 0 }

func (b *byteFollow) fill() error {
	if b.i < b.n {
		return nil
	}
	n, err := b.r.Read(b.buf)
	b.i, b.n = 0, n
	if n > 0 {
		return nil
	}
	if err == nil {
		err = io.ErrNoProgress
	}
	return err
}

func (b *byteFollow) Read(p []byte) (int, error) {
	if err := b.fill(); err != nil {
		return 0, err
	}
	n := copy(p, b.buf[b.i:b.n])
	b.i += n
	return n, nil
}

func (b *byteFollow) ReadByte() (byte, error) {
	if err := b.fill(); err != nil {
		return 0, err
	}
	c := b.buf[b.i]
	b.i++
	return c, nil
}

// zip64Sizes reads the sizes a ZIP64 extra field gives in place of 0xFFFFFFFF.
func zip64Sizes(extra []byte, usize, csize uint64) (uint64, uint64, error) {
	for len(extra) >= 4 {
		tag, n := binary.LittleEndian.Uint16(extra), int(binary.LittleEndian.Uint16(extra[2:]))
		if 4+n > len(extra) {
			break
		}
		field := extra[4 : 4+n]
		if tag == 0x0001 {
			if usize == 0xFFFFFFFF {
				if len(field) < 8 {
					return 0, 0, errEarlyStop
				}
				usize, field = binary.LittleEndian.Uint64(field), field[8:]
			}
			if csize == 0xFFFFFFFF {
				if len(field) < 8 {
					return 0, 0, errEarlyStop
				}
				csize = binary.LittleEndian.Uint64(field)
			}
			return usize, csize, nil
		}
		extra = extra[4+n:]
	}
	return 0, 0, errEarlyStop
}

// earlyRar has the module read the archive as it arrives, one entry at a time:
// a RAR has no directory, each header comes before its data.
func (s *Service) earlyRar(ctx context.Context, e *early, d Download, f *os.File, total int64) error {
	m := s.rarProgram()
	if m == nil {
		return errEarlyStop
	}
	b, err := s.earlyLimit(ctx, d, total)
	if err != nil {
		return err
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return err
	}
	ar := archivewire.Archive{Ref: hex.EncodeToString(raw[:]), Size: total}
	s.sources.Store(ar.Ref, &rarSource{f: f, size: total, budget: total*rarReadBudget + 64<<20, grow: e.g})
	defer func() {
		s.sources.Delete(ar.Ref)
		cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = m.Call(cctx, archivewire.MethodClose, ar, nil)
	}()
	for i := 0; ; i++ {
		var page archivewire.ListResult
		if err := m.Call(ctx, archivewire.MethodList, archivewire.ListRequest{Archive: ar, From: i, Max: 1}, &page); err != nil {
			return err
		}
		if len(page.Entries) == 0 {
			return nil
		}
		x := page.Entries[0]
		if x.Index != i || len(x.Name) > archivewire.MaxName || x.Size < 0 {
			return errEarlyStop
		}
		if err := b.entry(); err != nil {
			return err
		}
		if !localName(x.Name) {
			return errEarlyStop
		}
		a := archived{name: x.Name, size: uint64(x.Size), regular: x.Regular}
		if s.keptName(a) == "" {
			continue
		}
		if x.Encrypted || x.UnknownSize {
			return errEarlyStop
		}
		if err := b.keep(a.size); err != nil {
			return err
		}
		body := &rarEntry{s: s, m: m, ctx: ctx, ar: ar, index: i, patient: true}
		if err := s.stage(ctx, e, d, fmt.Sprintf("r%d", i), x.Name, arrivedAs(containerName(d.Name), x.Name), a.size, 0, body); err != nil {
			return err
		}
	}
}

// earlyOf takes the early work of a download, once it has ended.
func (s *Service) earlyOf(downloadID id.ID) *early {
	v, ok := s.earlies.LoadAndDelete(downloadID)
	if !ok {
		return nil
	}
	e := v.(*early)
	e.g.end()
	select {
	case <-e.done:
	case <-time.After(earlyGrace):
		// A hostile archive could keep the module busy for ever: the early work stops, and the plain
		// extraction takes over with its own bounds (audit V1, 3.4).
		e.cancel()
		<-e.done
	}
	return e
}

// earlyGrace is how long the early extraction may still run once the download is complete.
var earlyGrace = 10 * time.Minute

// stagedName is a file taken out early: one per entry, as several are ready at once.
func stagedName(path, key string) string {
	return strings.TrimSuffix(path, ".x.part") + ".x" + key + ".part"
}

// stagedGlob names what an archive of a download may leave in a folder.
func stagedGlob(dir string, downloadID id.ID) string {
	return filepath.Join(dir, downloadID.String()+".x*.part")
}
