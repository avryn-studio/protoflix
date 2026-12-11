package downloads

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// Files dropped on the site (ADR 0047). A drop is a download of source
// "upload": the browser announces its files, sends their bytes in pieces at
// their offset (the protocol of ADR 0018), and once they are all there the
// download's job takes them where it would have taken a fetched file.

// SourceUpload is the source kind of a drop.
const SourceUpload = "upload"

// Bounds of a drop.
const (
	maxUploadFiles   = 500
	maxUploadPath    = 1024
	maxUploadDepth   = 32
	uploadIdleAfter  = 10 * time.Minute
	uploadWaitCode   = "upload_waiting"
	uploadWaitText   = "Envoi interrompu : redéposez les mêmes fichiers pour reprendre."
	uploadPieceSlack = 256 << 10
)

var (
	errUploadUnsafe   = &Error{"upload_unsafe", 422, "a path of the drop leaves its folder (absolute, .., drive or NUL): the whole drop is refused"}
	errUploadEmpty    = &Error{"validation_failed", 422, "files: one to 500 files, each of at least one byte"}
	errUploadOffset   = &Error{"upload_offset_mismatch", 409, "Upload-Offset is not where the server stands: ask HEAD and go on from there"}
	errUploadBusy     = &Error{"upload_busy", 409, "this file is already being sent"}
	errUploadPaused   = &Error{"download_paused", 409, "this drop is paused: resume it in the downloads"}
	errUploadDone     = &Error{"upload_complete", 409, "this drop has all its bytes"}
	errUploadTooLong  = &Error{"upload_too_long", 413, "more bytes than announced"}
	errUploadNotFound = &Error{"not_found", 404, "no such file in this drop"}
	errUploadOffline  = &Error{"library_offline", 409, "no folder of this library is online"}
	errUploadReadOnly = &Error{"library_read_only", 409, "the server may not write to this library's folder"}
	errNotUpload      = &Error{"not_an_upload", 409, "this download is not a drop"}
)

// UploadFile is one file announced: its path in what was dropped (a folder's
// name first), and its size.
type UploadFile struct {
	Path string `json:"path"`
	Size int64  `json:"size_bytes"`
}

// UploadRequest announces a drop.
type UploadRequest struct {
	Library id.ID
	// Private sends it to the caller's own space (ADR 0018), not to Library.
	Private bool
	Files   []UploadFile
}

// manifest is what a drop keeps, sealed, as its source.
type manifest struct {
	Files []UploadFile `json:"files"`
}

// UploadState is where one file of a drop stands.
type UploadState struct {
	Index  int    `json:"index"`
	Path   string `json:"path"`
	Size   int64  `json:"size_bytes"`
	Offset int64  `json:"offset_bytes"`
}

// uploads holds what the receiving side keeps in memory: who is sending, and
// when a silent drop is paused.
type uploads struct {
	busy   sync.Map // downloadID → struct{}
	timers sync.Map // downloadID → *time.Timer
}

var uploadsOf sync.Map // *Service → *uploads

func (s *Service) ups() *uploads {
	v, _ := uploadsOf.LoadOrStore(s, &uploads{})
	return v.(*uploads)
}

// cleanUploadPath checks a path the browser gave: it never becomes a path on
// the server, but a path that tries to leave its folder means a forged drop.
func cleanUploadPath(p string) (string, bool) {
	p = strings.ReplaceAll(p, `\`, "/")
	if strings.HasSuffix(p, "/") || len(p) > maxUploadPath || !localName(p) || strings.HasPrefix(p, "//") {
		return "", false
	}
	var segs []string
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." {
			continue
		}
		segs = append(segs, seg)
	}
	if len(segs) == 0 || len(segs) > maxUploadDepth || storage.SafeName(segs[len(segs)-1]) == "" {
		return "", false
	}
	return strings.Join(segs, "/"), true
}

// dropName names a drop: its one file, or the folder its files share.
func dropName(files []UploadFile) string {
	if len(files) == 1 && !strings.Contains(files[0].Path, "/") {
		return files[0].Path
	}
	first, _, _ := strings.Cut(files[0].Path, "/")
	for _, f := range files {
		top, _, nested := strings.Cut(f.Path, "/")
		if !nested || top != first {
			return "Dépôt"
		}
	}
	return first
}

// Announce creates the download a drop becomes. Every bound is checked here,
// before a byte leaves the browser, then again with each piece.
func (s *Service) Announce(ctx context.Context, p identity.Principal, r UploadRequest) (Download, []UploadState, error) {
	if !s.isEnabled() {
		return Download{}, nil, errDisabled
	}
	if !p.IsAdmin() && !p.Policy.DownloadsAllowed {
		return Download{}, nil, errForbidden
	}
	if len(r.Files) == 0 || len(r.Files) > maxUploadFiles {
		return Download{}, nil, errUploadEmpty
	}
	files := make([]UploadFile, len(r.Files))
	seen := map[string]bool{}
	var total int64
	maxFile, _ := s.limits()
	for i, f := range r.Files {
		clean, ok := cleanUploadPath(f.Path)
		if !ok {
			return Download{}, nil, errUploadUnsafe
		}
		if seen[clean] {
			return Download{}, nil, invalid("files: the same path twice")
		}
		seen[clean] = true
		if f.Size < 1 {
			return Download{}, nil, errUploadEmpty
		}
		if f.Size > maxFile {
			return Download{}, nil, &Error{"too_large", 413, fmt.Sprintf("file %d is larger than the module's limit (%s)", i, sizeText(maxFile))}
		}
		files[i] = UploadFile{Path: clean, Size: f.Size}
		total += f.Size
	}
	if r.Private {
		target := s.privateSpace().Target
		if target == nil {
			return Download{}, nil, errDestination
		}
		lid, err := target(ctx, p)
		if err != nil {
			return Download{}, nil, err
		}
		r.Library = lid
	} else {
		lib, err := s.o.Libraries.Get(ctx, p, r.Library)
		if err != nil {
			return Download{}, nil, err // not found when not visible
		}
		if !MayDownloadTo(p, lib) {
			return Download{}, nil, errDestination
		}
	}
	if !p.IsAdmin() {
		own, err := s.o.Store.List(ctx, &p.AccountID)
		if err != nil {
			return Download{}, nil, err
		}
		held := 0
		for _, d := range own {
			if d.State != Completed {
				held++
			}
		}
		if held >= maxOwnDownloads {
			return Download{}, nil, errTooMany
		}
	}
	now := s.now()
	d := Download{ID: id.New(), Owner: p.AccountID, Library: r.Library, Name: trimName(dropName(files)), SourceKind: SourceUpload,
		Route: "direct", State: Downloading, BytesTotal: &total, CreatedAt: now, UpdatedAt: now}
	if r.Private {
		limit, err := s.sizeLimit(ctx, &d)
		if err != nil {
			return Download{}, nil, err
		}
		// The room left counts what is on disk; the account's other drops still on their way have yet to
		// write theirs: announced together, they must not each take the whole room (audit V1, 3.3).
		open, err := s.o.Store.List(ctx, &p.AccountID)
		if err != nil {
			return Download{}, nil, err
		}
		for _, o := range open {
			if o.SourceKind == SourceUpload && o.Library == d.Library && o.State != Completed && o.State != Failed && o.BytesTotal != nil {
				limit -= max(*o.BytesTotal-o.BytesDone, 0)
			}
		}
		if total > limit {
			return Download{}, nil, &Error{"private_quota_exceeded", 413, "your own space has no room left for this drop"}
		}
	}
	dir, err := s.uploadDir(ctx, &d)
	if err != nil {
		return Download{}, nil, err
	}
	if err := s.checkRoomIn(dir, total); err != nil {
		return Download{}, nil, &Error{"disk_full", 507, refusalText(err)}
	}
	plain, err := json.Marshal(manifest{Files: files})
	if err != nil {
		return Download{}, nil, err
	}
	d.Source = string(plain)
	sealed, err := s.o.Box.Seal(plain, sourceAD(d.ID))
	if err != nil {
		return Download{}, nil, err
	}
	if err := s.o.Store.Insert(ctx, d, sealed); err != nil {
		return Download{}, nil, err
	}
	s.waitFor(d.ID)
	s.publish(d)
	states := make([]UploadState, len(files))
	for i, f := range files {
		states[i] = UploadState{Index: i, Path: f.Path, Size: f.Size}
	}
	return d, states, nil
}

// uploadDir is where a drop's files are written: the hidden folder of its
// library, so that filing it is a link and not a copy (ADR 0047, §4). A
// library out of reach refuses the drop: the incoming folder may be another
// mount, and the end would copy everything.
func (s *Service) uploadDir(ctx context.Context, d *Download) (string, error) {
	at, err := s.stageAt(ctx, d, d.Name)
	if errors.Is(err, syscall.EROFS) {
		// Not offline: the unit's ProtectSystem=strict without ReadWritePaths=
		// for it, or a disk mounted read-only (Zetta, 2026-12-11).
		s.log.WarnContext(ctx, "downloads: the library's folder is read-only for the server", slog.Any("error", err))
		return "", errUploadReadOnly
	}
	if err != nil {
		return "", errUploadOffline
	}
	return filepath.Dir(at), nil
}

func uploadPart(dir string, downloadID id.ID, n int) string {
	return filepath.Join(dir, fmt.Sprintf("%s.%d.up.part", downloadID, n))
}

// findUpload finds file n of a drop wherever it was begun; "" when nowhere.
func (s *Service) findUpload(ctx context.Context, d Download, n int) string {
	for _, dir := range s.stagingDirs(ctx, d.Owner) {
		p := uploadPart(dir, d.ID, n)
		if st, err := os.Lstat(p); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// dropUploads removes the files a drop received and did not file.
func (s *Service) dropUploads(ctx context.Context, d Download) {
	s.stopEarly(d.ID)
	for _, dir := range s.stagingDirs(ctx, d.Owner) {
		removeStaged(dir, globbed(d.ID.String()+".*.up.part"))
	}
}

func (s *Service) stopEarly(downloadID id.ID) {
	if v, ok := s.earlies.LoadAndDelete(downloadID); ok {
		v.(*early).stop()
	}
}

// drop returns a drop of p with its files.
func (s *Service) drop(ctx context.Context, p identity.Principal, downloadID id.ID) (Download, manifest, error) {
	d, err := s.mine(ctx, p, downloadID)
	if err != nil {
		return Download{}, manifest{}, err
	}
	if d.SourceKind != SourceUpload {
		return Download{}, manifest{}, errNotUpload
	}
	m, err := s.manifestOf(d.ID)
	return d, m, err
}

func (s *Service) manifestOf(downloadID id.ID) (manifest, error) {
	_, sealed, err := s.o.Store.Get(context.Background(), downloadID)
	if err != nil {
		return manifest{}, err
	}
	plain, err := s.o.Box.Open(sealed, sourceAD(downloadID))
	if err != nil {
		return manifest{}, err
	}
	var m manifest
	if err := json.Unmarshal(plain, &m); err != nil {
		return manifest{}, err
	}
	return m, nil
}

func sizeOf(p string) int64 {
	if p == "" {
		return 0
	}
	st, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return st.Size()
}

// UploadStates says where each file of a drop stands, for a resumption.
func (s *Service) UploadStates(ctx context.Context, p identity.Principal, downloadID id.ID) ([]UploadState, error) {
	d, m, err := s.drop(ctx, p, downloadID)
	if err != nil {
		return nil, err
	}
	out := make([]UploadState, len(m.Files))
	for i, f := range m.Files {
		out[i] = UploadState{Index: i, Path: f.Path, Size: f.Size, Offset: s.offsetOf(ctx, d, i, f.Size)}
	}
	return out, nil
}

// offsetOf is what the server has of file n: all of it once the drop went on
// to its job, which moves the files away.
func (s *Service) offsetOf(ctx context.Context, d Download, n int, size int64) int64 {
	receiving := d.State == Downloading || (d.State == Paused && (d.ErrCode == uploadWaitCode || d.ErrCode == ""))
	if !receiving {
		return size
	}
	return min(sizeOf(s.findUpload(ctx, d, n)), size)
}

// UploadOffset is UploadStates for one file.
func (s *Service) UploadOffset(ctx context.Context, p identity.Principal, downloadID id.ID, n int) (UploadState, error) {
	all, err := s.UploadStates(ctx, p, downloadID)
	if err != nil {
		return UploadState{}, err
	}
	if n < 0 || n >= len(all) {
		return UploadState{}, errUploadNotFound
	}
	return all[n], nil
}

// Append writes a piece of file n at offset. It returns where the file stands,
// and whether the drop is now whole (its job then takes it).
func (s *Service) Append(ctx context.Context, p identity.Principal, downloadID id.ID, n int, offset int64, body io.Reader) (UploadState, bool, error) {
	d, m, err := s.drop(ctx, p, downloadID)
	if err != nil {
		return UploadState{}, false, err
	}
	if n < 0 || n >= len(m.Files) {
		return UploadState{}, false, errUploadNotFound
	}
	f := m.Files[n]
	st := UploadState{Index: n, Path: f.Path, Size: f.Size}
	switch {
	case d.State == Downloading:
	case d.State == Paused && d.ErrCode == uploadWaitCode:
		// The browser came back: the drop goes on.
	case d.State == Paused && d.ErrCode == "":
		st.Offset = s.offsetOf(ctx, d, n, f.Size)
		return st, false, errUploadPaused
	default:
		st.Offset = f.Size
		return st, false, errUploadDone
	}
	if !p.IsAdmin() && !p.Policy.DownloadsAllowed {
		return st, false, errForbidden
	}
	if err := s.checkRight(ctx, d); err != nil {
		return st, false, &Error{"download_forbidden", 403, refusalText(err)}
	}
	u := s.ups()
	if _, taken := u.busy.LoadOrStore(d.ID, struct{}{}); taken {
		return st, false, errUploadBusy
	}
	defer u.busy.Delete(d.ID)

	part := s.findUpload(ctx, d, n)
	if part == "" {
		dir, err := s.uploadDir(ctx, &d)
		if err != nil {
			return st, false, err
		}
		part = uploadPart(dir, d.ID, n)
	}
	have := sizeOf(part)
	st.Offset = have
	if offset != have {
		return st, false, errUploadOffset
	}
	// What is still to come, for this drop: the disk's reserve counts it.
	var done int64
	for i, g := range m.Files {
		if i == n {
			done += have
		} else {
			done += min(sizeOf(s.findUpload(ctx, d, i)), g.Size)
		}
	}
	if err := s.checkRoomIn(filepath.Dir(part), *d.BytesTotal-done); err != nil {
		return st, false, &Error{"disk_full", 507, refusalText(err)}
	}
	if have < f.Size {
		wasWaiting := d.State == Paused
		d.State, d.BytesDone, d.ErrCode, d.ErrMsg, d.UpdatedAt = Downloading, done, "", "", s.now()
		if wasWaiting {
			// The browser came back: out of the pause it was put in for want of bytes.
			if err := s.o.Store.Update(context.WithoutCancel(ctx), d); err != nil {
				return st, false, err
			}
			s.publish(d)
		} else if err := s.save(ctx, d); err != nil {
			return st, false, errUploadPaused
		}
		got, werr := s.receive(ctx, &d, m, n, part, have, body)
		st.Offset = have + got
		if werr != nil {
			return st, false, werr
		}
		if st.Offset < f.Size {
			return st, false, nil
		}
	}
	var extra [1]byte
	if k, _ := io.ReadFull(body, extra[:]); k > 0 {
		return st, false, errUploadTooLong
	}
	// Whole? Every file must be.
	for i, g := range m.Files {
		if i != n && sizeOf(s.findUpload(ctx, d, i)) < g.Size {
			return st, false, nil
		}
	}
	cur, _, err := s.o.Store.Get(context.WithoutCancel(ctx), d.ID)
	if err != nil {
		return st, false, err
	}
	if cur.State != Downloading {
		return st, false, errUploadPaused
	}
	s.stopWaiting(d.ID)
	cur.State, cur.BytesDone, cur.RateBps, cur.UpdatedAt = Queued, *cur.BytesTotal, 0, s.now()
	if err := s.o.Store.Update(context.WithoutCancel(ctx), cur); err != nil {
		return st, false, err
	}
	if err := s.enqueue(context.WithoutCancel(ctx), cur); err != nil {
		return st, false, err
	}
	s.publish(cur)
	return st, true, nil
}

// receive writes what body brings to file n of a drop, up to its size. A ZIP
// or a RAR dropped alone is followed by the extraction while it arrives
// (ADR 0035, §7): across pieces, until the drop stops.
func (s *Service) receive(ctx context.Context, d *Download, m manifest, n int, part string, have int64, body io.Reader) (int64, error) {
	size := m.Files[n].Size
	fh, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o640)
	if err != nil {
		return 0, err
	}
	var pre *early
	if v, ok := s.earlies.Load(d.ID); ok {
		pre = v.(*early)
	}
	single := len(m.Files) == 1
	out := newStreamWriter(fh, have) // its pages do not pile up in memory
	buf := make([]byte, uploadPieceSlack)
	var got int64
	last, lastBytes := time.Now(), d.BytesDone
	lastRight := time.Now()
	r := io.LimitReader(body, size-have)
	var rerr error
	for {
		var k int
		k, rerr = r.Read(buf)
		if k > 0 {
			if _, err := out.Write(buf[:k]); err != nil {
				fh.Close()
				return got, err
			}
			got += int64(k)
			d.BytesDone += int64(k)
			if pre != nil {
				pre.g.add(k)
			} else if single && have+got >= 8 {
				var head [8]byte
				if hf, err := os.Open(part); err == nil {
					_, _ = hf.ReadAt(head[:], 0)
					hf.Close()
				}
				if kind := s.earlyKind(head[:]); kind != "" {
					pre = s.startEarly(ctx, *d, part, kind, have+got, size)
					s.earlies.Store(d.ID, pre)
				}
				single = false // looked once
			}
			s.waitFor(d.ID)
		}
		if since := time.Since(last); since >= time.Second || rerr != nil {
			d.RateBps = int64(float64(d.BytesDone-lastBytes) / max(since.Seconds(), 0.001))
			last, lastBytes, d.UpdatedAt = time.Now(), d.BytesDone, s.now()
			if rerr == io.EOF || have+got >= size {
				d.RateBps = 0
			}
			if err := s.save(ctx, *d); err != nil {
				fh.Close()
				if errors.Is(err, errStopped) {
					return got, errUploadPaused
				}
				return got, err
			}
			if err := s.checkRoomIn(filepath.Dir(part), 0); err != nil {
				fh.Close()
				return got, &Error{"disk_full", 507, refusalText(err)}
			}
			if time.Since(lastRight) >= rightCheckEvery {
				lastRight = time.Now()
				if err := s.checkRight(ctx, *d); err != nil {
					fh.Close()
					return got, &Error{"download_forbidden", 403, refusalText(err)}
				}
			}
		}
		if rerr != nil {
			break
		}
	}
	if err := fh.Sync(); err != nil {
		fh.Close()
		return got, err
	}
	if err := fh.Close(); err != nil {
		return got, err
	}
	if rerr != io.EOF {
		return got, rerr // the connection broke: the browser resumes
	}
	return got, nil
}

// waitFor (re)arms the pause of a drop that the browser stops feeding.
func (s *Service) waitFor(downloadID id.ID) {
	u := s.ups()
	if v, ok := u.timers.Load(downloadID); ok {
		v.(*time.Timer).Reset(uploadIdleAfter)
		return
	}
	t := time.AfterFunc(uploadIdleAfter, func() { s.idle(downloadID) })
	if prev, loaded := u.timers.LoadOrStore(downloadID, t); loaded {
		t.Stop()
		prev.(*time.Timer).Reset(uploadIdleAfter)
	}
}

func (s *Service) stopWaiting(downloadID id.ID) {
	if v, ok := s.ups().timers.LoadAndDelete(downloadID); ok {
		v.(*time.Timer).Stop()
	}
}

// idle pauses a drop the browser left: what arrived stays, and a new drop of
// the same files goes on from there. Its early extraction stops: it would wait.
func (s *Service) idle(downloadID id.ID) {
	s.ups().timers.Delete(downloadID)
	if _, sending := s.ups().busy.Load(downloadID); sending {
		s.waitFor(downloadID)
		return
	}
	ctx := context.Background()
	d, _, err := s.o.Store.Get(ctx, downloadID)
	if errors.Is(err, ErrNotFound) {
		s.dropUploads(ctx, Download{ID: downloadID}) // its owner's own space: Check's sweep
		return
	}
	if err != nil || d.SourceKind != SourceUpload {
		return
	}
	if d.State == Downloading || (d.State == Paused && d.ErrCode == "") {
		s.stopEarly(downloadID)
	}
	if d.State != Downloading {
		return
	}
	d.State, d.RateBps, d.ErrCode, d.ErrMsg, d.UpdatedAt = Paused, 0, uploadWaitCode, uploadWaitText, s.now()
	if err := s.o.Store.Update(ctx, d); err != nil {
		s.log.Warn("drop not paused", slog.Any("error", err))
		return
	}
	s.publish(d)
}

// sweepUploads pauses the drops that a restart left receiving: no browser
// feeds them any more.
func (s *Service) sweepUploads(rows []Download) {
	for _, d := range rows {
		if d.SourceKind != SourceUpload || d.State != Downloading {
			continue
		}
		if _, armed := s.ups().timers.Load(d.ID); armed || s.now().Sub(d.UpdatedAt) < uploadIdleAfter {
			continue
		}
		s.idle(d.ID)
	}
}

// runUpload is the job of a drop whose bytes are all there: an archive is
// taken out, every other file is checked and filed, as a download's would be.
func (s *Service) runUpload(ctx context.Context, d *Download, prog jobs.Progress) (err error) {
	var m manifest
	if err := json.Unmarshal([]byte(d.Source), &m); err != nil || len(m.Files) == 0 {
		return jobs.Permanent("source_unreadable", say("La liste des fichiers déposés est illisible."))
	}
	parts := make([]string, len(m.Files))
	for i, f := range m.Files {
		parts[i] = s.findUpload(ctx, *d, i)
		if i < d.ImportDone {
			continue // filed already
		}
		if sizeOf(parts[i]) != f.Size {
			// Resumed from the queue before every byte came: the browser sends the rest.
			d.State, d.RateBps, d.ErrCode, d.ErrMsg, d.UpdatedAt = Paused, 0, uploadWaitCode, uploadWaitText, s.now()
			return s.save(ctx, *d)
		}
	}
	if len(m.Files) == 1 && d.ImportDone == 0 && (isZip(parts[0]) || isRar(parts[0])) {
		return s.unpack(ctx, d, parts[0], prog)
	}
	var rels []string
	for _, f := range m.Files {
		if s.o.IsMedia == nil || s.o.IsMedia(storage.SafeName(path.Base(f.Path))) {
			rels = append(rels, f.Path)
		}
	}
	if len(rels) == 0 {
		s.dropUploads(ctx, *d)
		return jobs.Permanent("not_media", say("Aucun des fichiers déposés n’est une vidéo ou un son reconnu."))
	}
	if err := checkChoice(d, rels); err != nil {
		return err // the files wait where they are, until the answer
	}
	tracks := audioCount(rels)
	var src *library.Source
	var final string
	defer func() {
		if err != nil && src != nil && s.o.Scan != nil {
			if serr := s.o.Scan(context.WithoutCancel(ctx), *src); serr != nil {
				s.log.WarnContext(ctx, "scan after drop", slog.Any("error", serr))
			}
		}
	}()
	var refused []string
	var videos []placedVideo // those in this time: a resumed one's earlier ones are not known
	var subs []subtitleFile
	for i := d.ImportDone; i < len(m.Files); i++ {
		f := m.Files[i]
		name := storage.SafeName(path.Base(f.Path))
		keep := slices.Contains(rels, f.Path)
		if keep {
			tags, cerr := s.checkMedia(ctx, parts[i])
			var je *jobs.JobError
			switch {
			case cerr == nil:
				placed, where, perr := s.place(ctx, d, parts[i], name, arrival{rel: f.Path, tags: tags, count: tracks, ask: true})
				if perr != nil {
					return perr
				}
				final, src = placed, where
				if natureOf(f.Path) != natAudio {
					videos = append(videos, placedVideo{orig: f.Path, final: placed, src: where})
				}
			case errors.As(cerr, &je) && !je.Retryable:
				refused = append(refused, name) // this one is no film; the others may be
				keep = false
			default:
				return cerr
			}
		}
		if !keep && f.Size >= 0 && isSubtitleFile(f.Path, uint64(f.Size)) {
			part := parts[i]
			// Kept until the videos are in: then beside its own, or gone with the rest.
			subs = append(subs, subtitleFile{path: f.Path, size: uint64(f.Size), take: func(context.Context) (string, error) { return part, nil }})
		} else if !keep {
			_ = os.Remove(parts[i])
		}
		d.ImportDone, d.UpdatedAt = i+1, s.now()
		if final != "" {
			d.ImportedAs = final
		}
		if err := s.o.Store.Update(context.WithoutCancel(ctx), *d); err != nil {
			return err
		}
		s.publish(*d)
		if len(m.Files) > 0 {
			prog(float64(i+1) / float64(len(m.Files)))
		}
	}
	if len(videos) > 0 {
		if err := s.placeSubtitles(ctx, subs, videos); err != nil {
			return err
		}
	}
	s.dropUploads(ctx, *d)
	if src == nil {
		if final == "" && d.ImportedAs == "" {
			msg := "Aucun des fichiers déposés n’est une vidéo ou un son lisible."
			if len(refused) == 1 && len(m.Files) == 1 {
				msg = "Ce fichier n’est pas une vidéo ou un son lisible."
			}
			return jobs.Permanent("not_media", say(msg))
		}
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
		final = d.ImportedAs
	}
	return s.finish(ctx, d, final, src)
}

// refusalText is what a person may read of a refusal made for a job.
func refusalText(err error) string {
	var je *jobs.JobError
	if errors.As(err, &je) {
		return je.Message
	}
	var m say
	if errors.As(err, &m) {
		return string(m)
	}
	return "Erreur du serveur pendant l’envoi : le détail est dans ses journaux."
}
