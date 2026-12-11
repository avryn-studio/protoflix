package downloads

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/downloads/archivewire"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// ArchivesModuleID is the module that extracts archives (ADR 0035).
const ArchivesModuleID = "downloads.archives"

// Bounds of an archive (ADR 0035, §2).
const (
	maxArchiveEntries = archivewire.MaxEntries // in the archive's directory
	maxArchiveKept    = 500                    // audio and video files taken out
	maxArchiveRatio   = 100                    // what comes out, over the archive's size
	maxArchiveDir     = 32 << 20               // bytes of central directory, read before parsing
)

// ArchivesModule turns the extraction step on (ADR 0022 catalogue entry).
type ArchivesModule struct{ S *Service }

// Manifest declares the module.
func (m *ArchivesModule) Manifest() modules.Manifest {
	return modules.Manifest{
		ID:   ArchivesModuleID,
		Name: "Archives",
		Description: "Un téléchargement qui arrive en ZIP est ouvert, et seuls ses fichiers vidéo et audio vont dans la bibliothèque, " +
			"vérifiés comme tout téléchargement. Rien n’est exécuté ; les chemins de l’archive sont ignorés ; taille, nombre de fichiers " +
			"et place disque sont bornés. Le RAR demande en plus le module « Archives RAR », à installer ; 7z n’est pas pris en charge.",
		Category: "acquisition",
		Support:  "experimental",
		Requires: []string{ModuleID},
		Storage:  []string{"DATA_DIR/downloads (archive et fichier en cours d’extraction)"},
	}
}

// Configure turns extraction on or off; no network.
func (m *ArchivesModule) Configure(_ context.Context, enabled bool, _ map[string]any) {
	m.S.mu.Lock()
	m.S.archives = enabled
	m.S.mu.Unlock()
}

// Check has nothing to verify: the downloads module checks the folder.
func (m *ArchivesModule) Check(context.Context) error { return nil }

// Unavailable has no prerequisite besides the downloads module.
func (m *ArchivesModule) Unavailable() string { return "" }

func (s *Service) archivesOn() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.archives
}

// extractPath is the one file being taken out of a download's archive, when
// its library is not known or not reachable.
func (s *Service) extractPath(downloadID id.ID) string {
	return filepath.Join(s.o.Incoming, downloadID.String()+".x.part")
}

// stagingDir is the hidden folder, at the root of a library, where a file is
// taken out beside the place it goes to. The scanner skips names with a dot.
const stagingDir = ".protoflix"

// stagePath is where the file of an archive that arrived as rel is taken out:
// in its library's own folder, so that it moves in with a link, not a copy. The
// incoming folder and a library may be two mounts of one disk, and then a link
// between them fails as it would between two disks (the Pixel's unit binds the
// incoming folder). A library out of reach, or a folder that is not a plain
// one, and it is the incoming folder.
func (s *Service) stagePath(ctx context.Context, d *Download, rel string) string {
	at, err := s.stageAt(ctx, d, rel)
	if err != nil {
		return s.extractPath(d.ID)
	}
	return at
}

// errNoStaging: the library's staging folder cannot be used.
var errNoStaging = errors.New("no staging folder in the library")

// stageAt is stagePath, saying why the library's folder cannot be used: a
// folder read-only for the server (EROFS) is not one that is offline.
func (s *Service) stageAt(ctx context.Context, d *Download, rel string) (string, error) {
	lib := d.Library
	if d.DestinationAuto {
		l, err := s.libraryFor(ctx, d, rel)
		if err != nil {
			return "", err
		}
		lib = l
	}
	private, err := s.isPrivate(ctx, lib)
	if err != nil {
		return "", err
	}
	at := *d
	at.Library = lib
	src, err := s.destination(ctx, &at, private)
	if err != nil {
		return "", err
	}
	if src == nil {
		return "", errNoStaging
	}
	root, err := os.OpenRoot(src.Root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := root.Mkdir(stagingDir, 0o750); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	if st, err := root.Lstat(stagingDir); err != nil || !st.IsDir() {
		return "", errNoStaging // a link planted there would lead the file elsewhere
	}
	return filepath.Join(src.Root, stagingDir, d.ID.String()+".x.part"), nil
}

// newPart is where a download is written: beside the library its name points
// to, or the incoming folder when that library is out of reach.
func (s *Service) newPart(ctx context.Context, d *Download) string {
	return strings.TrimSuffix(s.stagePath(ctx, d, d.Name), ".x.part") + ".part"
}

// stagingDirs are the staging folders where a download of owner may have
// written: every shared library's, and owner's private space.
func (s *Service) stagingDirs(ctx context.Context, owner id.ID) []string {
	if s.o.Libraries == nil {
		return nil
	}
	ctx = context.WithoutCancel(ctx)
	var out []string
	if all, err := s.o.Libraries.All(ctx); err == nil {
		for _, l := range all {
			for _, src := range l.Sources {
				if realStaging(src.Root) {
					out = append(out, filepath.Join(src.Root, stagingDir))
				}
			}
		}
	}
	if owner != (id.ID{}) {
		if _, src, ok, err := s.o.Libraries.PrivateOf(ctx, owner); err == nil && ok && realStaging(src.Root) {
			out = append(out, filepath.Join(src.Root, stagingDir))
		}
	}
	return out
}

// realStaging: the staging folder of a library root is a real folder, not a link. A
// .protoflix replaced by a link (someone with write access to the share) would otherwise
// lead the clean-ups to remove *.part files elsewhere (audit V1, 3.5).
func realStaging(libRoot string) bool {
	st, err := os.Lstat(filepath.Join(libRoot, stagingDir))
	return err == nil && st.IsDir()
}

// removeStaged removes, from a staging folder, the files whose name match keeps. It goes
// through the library root (os.Root): a .protoflix swapped for a link after the check
// cannot lead outside the library. The folder itself goes once empty.
func removeStaged(dir string, match func(name string) bool) {
	root, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return
	}
	defer root.Close()
	if st, err := root.Lstat(stagingDir); err != nil || !st.IsDir() {
		return
	}
	f, err := root.Open(stagingDir)
	if err != nil {
		return
	}
	entries, _ := f.ReadDir(-1)
	f.Close()
	for _, e := range entries {
		if e.Type().IsRegular() && match(e.Name()) {
			_ = root.Remove(filepath.Join(stagingDir, e.Name()))
		}
	}
	_ = root.Remove(stagingDir) // only once empty
}

// named matches one of names exactly.
func named(names ...string) func(string) bool {
	return func(n string) bool {
		for _, x := range names {
			if n == x {
				return true
			}
		}
		return false
	}
}

// globbed matches a filepath.Match pattern.
func globbed(pattern string) func(string) bool {
	return func(n string) bool {
		ok, _ := filepath.Match(pattern, n)
		return ok
	}
}

// findPart finds a download's partial file wherever an earlier attempt wrote
// it; "" when there is none.
func (s *Service) findPart(ctx context.Context, d Download) string {
	if _, err := os.Lstat(s.partPath(d.ID)); err == nil {
		return s.partPath(d.ID)
	}
	for _, dir := range s.stagingDirs(ctx, d.Owner) {
		p := filepath.Join(dir, d.ID.String()+".part")
		if st, err := os.Lstat(p); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// dropParts removes a download's partial file, wherever it is.
func (s *Service) dropParts(ctx context.Context, d Download) {
	_ = os.Remove(s.partPath(d.ID))
	for _, dir := range s.stagingDirs(ctx, d.Owner) {
		removeStaged(dir, named(d.ID.String()+".part"))
	}
}

// dropOrphans removes, from the shared libraries' staging folders, what no
// download owns any more.
func (s *Service) dropOrphans(ctx context.Context, known map[string]bool) {
	for _, dir := range s.stagingDirs(ctx, id.ID{}) {
		removeStaged(dir, func(name string) bool {
			owner, _, _ := strings.Cut(name, ".")
			return strings.HasSuffix(name, ".part") && !known[owner]
		})
	}
}

// dropStaged removes what a download left: its partial file and what its
// archive had taken out, in the incoming folder and beside the libraries.
func (s *Service) dropStaged(ctx context.Context, d Download) {
	s.dropParts(ctx, d)
	s.dropExtracted(ctx, d)
}

// dropExtracted removes what a download's archive had taken out, and only that.
func (s *Service) dropExtracted(ctx context.Context, d Download) {
	_ = os.Remove(s.extractPath(d.ID))
	removeGlob(stagedGlob(s.o.Incoming, d.ID))
	for _, dir := range s.stagingDirs(ctx, d.Owner) {
		removeStaged(dir, globbed(filepath.Base(stagedGlob(dir, d.ID)))) // .x.part and .x*.part
	}
}

// isZip reads the file's first bytes: a name proves nothing.
func isZip(file string) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	var head [4]byte
	if _, err := io.ReadFull(f, head[:]); err != nil {
		return false
	}
	return bytes.Equal(head[:], []byte("PK\x03\x04")) || bytes.Equal(head[:], []byte("PK\x05\x06"))
}

// isRar reads a RAR's mark, of version 1.5 to 4 or of version 5.
func isRar(file string) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	var head [7]byte
	if _, err := io.ReadFull(f, head[:]); err != nil {
		return false
	}
	return bytes.HasPrefix(head[:], []byte("Rar!\x1a\x07\x00")) || bytes.HasPrefix(head[:], []byte("Rar!\x1a\x07\x01"))
}

func archiveRefused(code, msg string) error { return jobs.Permanent(code, say(msg)) }

var (
	errArchiveCorrupt = archiveRefused("archive_corrupt", "Cette archive est abîmée ou incomplète.")
	errArchiveUnsafe  = archiveRefused("archive_unsafe", "Cette archive contient des chemins qui sortent de son dossier : elle est refusée en entier.")
	errArchiveBomb    = archiveRefused("archive_bomb", "Cette archive se décompresse en bien plus que ce qu’elle annonce : elle est refusée.")
	errArchiveMany    = archiveRefused("archive_too_many", fmt.Sprintf("Cette archive contient trop de fichiers (%d entrées, ou %d vidéos et sons, au plus).", maxArchiveEntries, maxArchiveKept))
	errArchiveLocked  = archiveRefused("archive_encrypted", "Cette archive est protégée par un mot de passe : elle ne peut pas être ouverte.")
)

// archived is one entry of an archive, whatever its format. Nothing in it is
// believed: the name is checked, and the size is what may come out, no more.
type archived struct {
	name        string // in the archive, any separator
	size        uint64 // announced
	regular     bool
	encrypted   bool
	unsupported string // why its method cannot be read; "" when it can
	key         string // where it is in the archive, to find it taken out early
	crc         uint32 // the checksum the archive gives, when it gives one
	// open gives its bytes. Its errors are final: a refusal (jobs.Permanent),
	// or a failure worth trying again.
	open func(ctx context.Context) (io.ReadCloser, error)
}

// openedArchive is an archive ready to be taken out.
type openedArchive struct {
	entries []archived
	byName  bool // taken in the order of their names, else in the archive's
	close   func()
}

// directoryBounds reads the end of a ZIP for its entry count and directory size,
// so that a forged directory is refused before archive/zip loads it in memory.
func directoryBounds(f *os.File, size int64) (entries, dirSize uint64, err error) {
	const eocdLen = 22
	if size < eocdLen {
		return 0, 0, errArchiveCorrupt
	}
	tail := min(size, eocdLen+65535)
	buf := make([]byte, tail)
	if _, err := f.ReadAt(buf, size-tail); err != nil {
		return 0, 0, err
	}
	at := bytes.LastIndex(buf, []byte("PK\x05\x06"))
	if at < 0 || len(buf)-at < eocdLen {
		return 0, 0, errArchiveCorrupt
	}
	eocd := buf[at:]
	entries = uint64(binary.LittleEndian.Uint16(eocd[10:]))
	dirSize = uint64(binary.LittleEndian.Uint32(eocd[12:]))
	if entries != 0xFFFF && dirSize != 0xFFFFFFFF {
		return entries, dirSize, nil
	}
	// ZIP64: the locator sits just before, and names the real record.
	loc := size - tail + int64(at) - 20
	if loc < 0 {
		return 0, 0, errArchiveCorrupt
	}
	var l [20]byte
	if _, err := f.ReadAt(l[:], loc); err != nil || !bytes.Equal(l[:4], []byte("PK\x06\x07")) {
		return 0, 0, errArchiveCorrupt
	}
	off := binary.LittleEndian.Uint64(l[8:])
	var r [56]byte
	if off > uint64(size)-56 {
		return 0, 0, errArchiveCorrupt
	}
	if _, err := f.ReadAt(r[:], int64(off)); err != nil || !bytes.Equal(r[:4], []byte("PK\x06\x06")) {
		return 0, 0, errArchiveCorrupt
	}
	return binary.LittleEndian.Uint64(r[32:]), binary.LittleEndian.Uint64(r[40:]), nil
}

// localName says whether an archive's name stays inside the archive: not
// absolute, no drive, no "..", no NUL, whatever the separator.
func localName(name string) bool {
	n := strings.ReplaceAll(name, `\`, "/")
	if n == "" || strings.ContainsRune(n, 0) || strings.HasPrefix(n, "/") || (len(n) >= 2 && n[1] == ':') {
		return false
	}
	for _, part := range strings.Split(n, "/") {
		if part == ".." {
			return false
		}
	}
	return true
}

// keptName is the name a kept entry is imported under; "" when it is not kept.
func (s *Service) keptName(e archived) string {
	if !e.regular || naming.IsExtra(strings.ReplaceAll(e.name, `\`, "/")) {
		return "" // folder, link, device: never created; a sample or a trailer: not wanted
	}
	name := storage.SafeName(path.Base(strings.ReplaceAll(e.name, `\`, "/")))
	if name == "" || (s.o.IsMedia != nil && !s.o.IsMedia(name)) {
		return ""
	}
	return name
}

// unpack takes the audio and video files out of a ZIP, or of a RAR through the
// archives module, and imports each like a download; the archive goes once
// they are all in the library (ADR 0035).
func (s *Service) unpack(ctx context.Context, d *Download, archive string, prog jobs.Progress) (err error) {
	pre := s.earlyOf(d.ID) // what was taken out while the archive arrived
	defer pre.drop()
	rar := isRar(archive)
	if !s.archivesOn() {
		if rar {
			return jobs.Permanent("not_media", say("Ce fichier est une archive RAR : les modules Archives et Archives RAR, une fois activés, en extraient les vidéos et les sons. Il reste dans le dossier d’arrivée."))
		}
		return jobs.Permanent("not_media", say("Ce fichier est une archive ZIP : le module Archives, une fois activé, en extrait les vidéos et les sons. Il reste dans le dossier d’arrivée."))
	}
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	var a *openedArchive
	if rar {
		a, err = s.openRar(ctx, f, st.Size())
	} else {
		a, err = s.openZip(f, st.Size())
	}
	if err != nil {
		return err
	}
	defer a.close()
	if len(a.entries) > maxArchiveEntries {
		return errArchiveMany
	}
	type kept struct {
		e    archived
		name string
	}
	var keep []kept
	var subs []archived // subtitles, put beside their video at the end
	var total uint64    // declared by the archive: a hostile one may say anything
	for _, e := range a.entries {
		if !localName(e.name) {
			return errArchiveUnsafe
		}
		name := s.keptName(e)
		if name == "" {
			if isArchiveSubtitle(e) && len(subs) < maxArchiveSubtitles {
				subs = append(subs, e)
			}
			continue
		}
		if e.encrypted {
			return errArchiveLocked
		}
		if e.unsupported != "" {
			return archiveRefused("archive_unsupported", e.unsupported)
		}
		keep = append(keep, kept{e, name})
		total = addSizes(total, e.size)
	}
	if len(keep) == 0 {
		return jobs.Permanent("not_media", say("L’archive ne contient aucune vidéo ni aucun son : elle reste dans le dossier d’arrivée."))
	}
	if len(keep) > maxArchiveKept {
		return errArchiveMany
	}
	if total > uint64(st.Size())*maxArchiveRatio {
		return errArchiveBomb
	}
	limit, err := s.sizeLimit(ctx, d)
	if err != nil {
		return err
	}
	if total > uint64(limit) {
		return s.tooLarge(d, limit)
	}
	// A ZIP is taken in the order of its names; a RAR in its own, which a solid
	// one cannot do without. Either way the same at each resumption.
	if a.byName {
		sort.SliceStable(keep, func(i, j int) bool { return keep[i].e.name < keep[j].e.name })
	}
	rels := make([]string, len(keep))
	for i, k := range keep {
		rels[i] = arrivedAs(containerName(d.Name), k.e.name)
	}
	if err := checkChoice(d, rels[min(d.ImportDone, len(rels)):]); err != nil {
		return err
	}
	tracks := audioCount(rels)

	var src *library.Source
	staged := s.extractPath(d.ID)
	// What came in before a failure is in the library: it must be seen there.
	defer func() {
		_ = os.Remove(staged)
		if dir := filepath.Dir(staged); dir != s.o.Incoming {
			_ = os.Remove(dir) // only once empty: another download may be using it
		}
		if err != nil && src != nil && s.o.Scan != nil {
			if serr := s.o.Scan(context.WithoutCancel(ctx), *src); serr != nil {
				s.log.WarnContext(ctx, "scan after extraction", slog.Any("error", serr))
			}
		}
	}()
	t := int64(total)
	d.BytesTotal, d.BytesDone = &t, 0
	for i := range min(d.ImportDone, len(keep)) {
		d.BytesDone += int64(keep[i].e.size)
	}
	s.extracting.Store(d.ID, len(keep))
	defer s.extracting.Delete(d.ID)
	var videos []placedVideo // those in this time: a resumed one's earlier ones are not known
	for i := d.ImportDone; i < len(keep); i++ {
		began := time.Now()
		var file string
		var tags map[string]string
		ready, early := pre.take(keep[i].e)
		if early {
			file, tags, staged = ready.path, ready.tags, ready.path
			d.BytesDone += int64(keep[i].e.size)
		} else {
			staged = s.stagePath(ctx, d, rels[i])
			if file, err = s.extractOne(ctx, d, keep[i].e, staged, prog); err != nil {
				return err
			}
		}
		extracted := time.Now()
		if !early || !ready.probed {
			if tags, err = s.checkMedia(ctx, file); err != nil {
				return err
			}
		}
		probed := time.Now()
		// The archive stays until the end: a question costs one file taken out again.
		final, placed, err := s.place(ctx, d, file, keep[i].name, arrival{rel: rels[i], tags: tags, count: tracks, ask: true})
		if err != nil {
			return err
		}
		src = placed
		if natureOf(rels[i]) != natAudio {
			videos = append(videos, placedVideo{orig: strings.ReplaceAll(keep[i].e.name, `\`, "/"), final: final, src: placed})
		}
		// Where the time goes, file by file: what to make faster is read here.
		s.log.InfoContext(ctx, "archive file in", slog.Int("index", i), slog.Uint64("bytes", keep[i].e.size), slog.Bool("early", early),
			slog.Int64("extract_ms", extracted.Sub(began).Milliseconds()), slog.Int64("probe_ms", probed.Sub(extracted).Milliseconds()),
			slog.Int64("place_ms", time.Since(probed).Milliseconds()))
		d.ImportDone, d.ImportedAs, d.UpdatedAt = i+1, final, s.now()
		if err := s.o.Store.Update(context.WithoutCancel(ctx), *d); err != nil {
			return err
		}
		s.publish(*d)
	}
	if len(subs) > 0 && len(videos) > 0 {
		if err := s.unpackSubtitles(ctx, d, subs, videos); err != nil {
			return err
		}
	}
	if src == nil { // everything came in before a stop
		private, err := s.isPrivate(ctx, d.Library)
		if err != nil {
			return err
		}
		if src, err = s.destination(ctx, d, private); err != nil {
			return err
		}
		if src == nil {
			return say("Aucun dossier de la bibliothèque n’est en ligne.")
		}
	}
	a.close()
	f.Close()
	if err := os.Remove(archive); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.WarnContext(ctx, "archive not removed", slog.Any("error", err))
	}
	return s.finish(ctx, d, d.ImportedAs, src)
}

// extractOne writes one entry to the incoming folder under the server's own
// name, watching what really comes out: the sizes in the archive prove nothing.
func (s *Service) extractOne(ctx context.Context, d *Download, e archived, out string, prog jobs.Progress) (string, error) {
	rc, err := e.open(ctx)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	d.State, d.ErrCode, d.ErrMsg, d.RateBps, d.UpdatedAt = Extracting, "", "", 0, s.now()
	if err := s.save(ctx, *d); err != nil {
		return "", err
	}
	last, lastBytes, lastRight := time.Now(), d.BytesDone, time.Now()
	err = s.writeOut(ctx, rc, e.size, out, func(n int, tick bool) error {
		d.BytesDone += int64(n)
		if !tick {
			return nil
		}
		since := time.Since(last)
		d.RateBps = int64(float64(d.BytesDone-lastBytes) / max(since.Seconds(), 0.001))
		last, lastBytes, d.UpdatedAt = time.Now(), d.BytesDone, s.now()
		if err := s.save(ctx, *d); err != nil {
			return err
		}
		if d.BytesTotal != nil && *d.BytesTotal > 0 {
			prog(float64(d.BytesDone) / float64(*d.BytesTotal))
		}
		if time.Since(lastRight) >= rightCheckEvery {
			lastRight = time.Now()
			return s.checkRight(ctx, *d)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return out, nil
}

// writeOut writes what r gives to out, created anew, and no more than want
// bytes: one more is a bomb, fewer a broken archive. The disk keeps its reserve
// (checked each second, when each is told tick). Nothing stays of a failure.
func (s *Service) writeOut(ctx context.Context, r io.Reader, want uint64, out string, each func(n int, tick bool) error) error {
	return s.write(ctx, r, want, true, out, each, nil)
}

// writeUpTo is writeOut for a file whose size is not known: up to limit bytes,
// how many in got.
func (s *Service) writeUpTo(ctx context.Context, r io.Reader, limit uint64, out string, got *uint64) error {
	return s.write(ctx, r, limit, false, out, func(int, bool) error { return nil }, got)
}

func (s *Service) write(ctx context.Context, r io.Reader, want uint64, exact bool, out string, each func(n int, tick bool) error, got *uint64) error {
	dir := filepath.Dir(out)
	need := int64(want)
	if !exact {
		need = 0 // a bound, not a size: the reserve is watched as it goes
	}
	if err := s.checkRoomIn(dir, need); err != nil {
		return err
	}
	_ = os.Remove(out)
	w, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	fail := func(e error) error {
		w.Close()
		_ = os.Remove(out)
		return e
	}
	sw := newStreamWriter(w, 0) // a big file's pages do not pile up in memory either
	reader := io.LimitReader(r, int64(want)+1)
	buf := make([]byte, 256<<10)
	var written uint64
	last := time.Now()
	for {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		n, rerr := reader.Read(buf)
		if n > 0 {
			written += uint64(n)
			if written > want {
				return fail(errArchiveBomb)
			}
			if _, err := sw.Write(buf[:n]); err != nil {
				return fail(err)
			}
		}
		tick := time.Since(last) >= time.Second || rerr != nil
		if tick {
			last = time.Now()
			if err := s.checkRoomIn(dir, 0); err != nil {
				return fail(err)
			}
		}
		if err := each(n, tick); err != nil {
			return fail(err)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return fail(rerr)
		}
	}
	if exact && written != want {
		return fail(errArchiveCorrupt)
	}
	if got != nil {
		*got = written
	}
	if err := w.Sync(); err != nil {
		return fail(err)
	}
	if err := w.Close(); err != nil {
		_ = os.Remove(out)
		return err
	}
	return nil
}

// openZip reads a ZIP's directory, after its bounds: a forged directory is
// refused before archive/zip loads it in memory.
func (s *Service) openZip(f *os.File, size int64) (*openedArchive, error) {
	entries, dirSize, err := directoryBounds(f, size)
	if err != nil {
		return nil, err
	}
	if entries > maxArchiveEntries {
		return nil, errArchiveMany
	}
	if dirSize > maxArchiveDir {
		return nil, errArchiveCorrupt
	}
	zr, err := zip.NewReader(f, size)
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		s.log.Info("archive refused", slog.Any("error", err))
		return nil, errArchiveCorrupt
	}
	if len(zr.File) > maxArchiveEntries {
		return nil, errArchiveMany
	}
	a := &openedArchive{byName: true, close: func() {}}
	for _, zf := range zr.File {
		e := archived{name: zf.Name, size: zf.UncompressedSize64, regular: zf.Mode().IsRegular(), encrypted: zf.Flags&0x1 != 0, crc: zf.CRC32,
			open: func(context.Context) (io.ReadCloser, error) {
				rc, err := zf.Open()
				if errors.Is(err, zip.ErrAlgorithm) {
					return nil, archiveRefused("archive_unsupported", "Cette archive utilise une compression que ProtoFlix ne sait pas lire.")
				}
				if err != nil {
					return nil, errArchiveCorrupt
				}
				return zipEntry{rc, s.log}, nil
			}}
		if at, err := zf.DataOffset(); err == nil {
			e.key = fmt.Sprintf("z%d", at)
		}
		if zf.Method != zip.Store && zf.Method != zip.Deflate {
			e.unsupported = "Cette archive utilise une compression que ProtoFlix ne sait pas lire (seules « stored » et « deflate » le sont)."
		}
		a.entries = append(a.entries, e)
	}
	return a, nil
}

// zipEntry names what goes wrong while an entry is read.
type zipEntry struct {
	io.ReadCloser
	log *slog.Logger
}

func (z zipEntry) Read(p []byte) (int, error) {
	n, err := z.ReadCloser.Read(p)
	switch {
	case err == nil, err == io.EOF:
	case errors.Is(err, zip.ErrFormat):
		// While reading data, archive/zip says this only of an entry that gives
		// more than it announced.
		err = errArchiveBomb
	default:
		z.log.Info("archive entry unreadable", slog.Any("error", err))
		err = errArchiveCorrupt
	}
	return n, err
}

func removeGlob(pattern string) {
	found, _ := filepath.Glob(pattern)
	for _, f := range found {
		_ = os.Remove(f)
	}
}
