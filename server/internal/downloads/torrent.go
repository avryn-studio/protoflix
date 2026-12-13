package downloads

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"protoflix/server/internal/downloads/torrentwire"
	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// TorrentProgram is a program that fetches files into its own folder, installed
// from the repository: the BitTorrent one, the YouTube Music one.
type TorrentProgram interface {
	modules.Module
	modules.Purger
	Close()
	Call(ctx context.Context, method string, params, result any) error
	DataDir() string
}

// TorrentModule sits around that program in the catalogue, and routes magnets to it.
type TorrentModule struct {
	TorrentProgram
	S *Service
}

// Notices of the program, when it has some.
func (m *TorrentModule) Notices() []modules.Notice {
	if n, ok := m.TorrentProgram.(modules.Noticer); ok {
		return n.Notices()
	}
	return nil
}

// Configure starts or stops the program; no network.
func (m *TorrentModule) Configure(ctx context.Context, enabled bool, settings map[string]any) {
	m.TorrentProgram.Configure(ctx, enabled, settings)
	m.S.attachTorrent(m, enabled)
}

// Close ends the program: nothing may be routed to it any more.
func (m *TorrentModule) Close() {
	m.TorrentProgram.Close()
	m.S.detachTorrent(m)
}

func (s *Service) attachTorrent(m *TorrentModule, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if on {
		s.torrents = m
	} else if s.torrents == m {
		s.torrents = nil
	}
}

func (s *Service) detachTorrent(m *TorrentModule) { s.attachTorrent(m, false) }

func (s *Service) torrentProgram() *TorrentModule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.torrents
}

// YTMusicModule sits around the YouTube Music program, and routes its links to it.
type YTMusicModule struct {
	TorrentProgram
	S *Service
}

// Notices of the program, when it has some.
func (m *YTMusicModule) Notices() []modules.Notice {
	if n, ok := m.TorrentProgram.(modules.Noticer); ok {
		return n.Notices()
	}
	return nil
}

// Configure starts or stops the program; no network.
func (m *YTMusicModule) Configure(ctx context.Context, enabled bool, settings map[string]any) {
	m.TorrentProgram.Configure(ctx, enabled, settings)
	m.S.attachYTMusic(m, enabled)
}

// Close ends the program: nothing may be routed to it any more.
func (m *YTMusicModule) Close() {
	m.TorrentProgram.Close()
	m.S.attachYTMusic(m, false)
}

func (s *Service) attachYTMusic(m *YTMusicModule, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if on {
		s.ytmusic = m
	} else if s.ytmusic == m {
		s.ytmusic = nil
	}
}

func (s *Service) ytmusicProgram() *YTMusicModule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ytmusic
}

// fetchWire tells one fetching module from another: its calls, its folder, its
// refusals and what the owner reads of them.
type fetchWire struct {
	name              string // for the logs
	add, status, stop string
	folder            string
	addParams         func(source string) any
	badCode, unknown  string
	badAs             string // what a download says for badCode, when not itself
	refusedCode       string // a refusal no retry mends, besides badCode
	unavailable, bad  string
	noMedia           string
}

var (
	torrentWire = fetchWire{name: "torrent", add: torrentwire.MethodAdd, status: torrentwire.MethodStatus, stop: torrentwire.MethodStop,
		folder: torrentwire.Folder, addParams: func(src string) any { return torrentwire.AddRequest{Magnet: src} },
		badCode: torrentwire.CodeBadMagnet, unknown: torrentwire.CodeUnknown,
		unavailable: "Le module BitTorrent n'est pas actif : installez-le, ou passez par un compte de débridage.",
		bad:         "Ce lien magnet est illisible.",
		noMedia:     "Ce torrent ne contient aucun fichier vidéo ou audio."}
	ytmusicWire = fetchWire{name: "ytmusic", add: ytmusicwire.MethodAdd, status: ytmusicwire.MethodStatus, stop: ytmusicwire.MethodStop,
		folder: ytmusicwire.Folder, addParams: func(src string) any { return ytmusicwire.AddRequest{Link: src} },
		badCode: ytmusicwire.CodeBadLink, unknown: ytmusicwire.CodeUnknown, refusedCode: ytmusicwire.CodeRefused,
		unavailable: "Le module YouTube Music n'est pas actif : installez-le depuis les modules.",
		bad:         "Ce lien YouTube ne désigne ni un titre, ni un album, ni une playlist.",
		noMedia:     "YouTube n'a rendu aucun titre lisible pour ce lien."}
)

// fetcher is a running fetching module, and its words.
type fetcher struct {
	m    TorrentProgram
	wire fetchWire
}

// isYTMusic says whether d goes to the YouTube Music module.
func isYTMusic(d Download) bool {
	return d.Route == "direct" && d.SourceKind == "url" && ytmusicwire.IsLink(d.Source)
}

// fromYTMusic says it without the link, which lists do not open (it is
// sealed): a plain link that went to a module can only have gone to YouTube
// Music (BitTorrent takes magnets; debrid and clients have their own routes).
func fromYTMusic(d Download) bool {
	if d.Source != "" {
		return isYTMusic(d)
	}
	return d.Route == "direct" && d.SourceKind == "url" && d.RemoteRef != ""
}

// remoteOf finds the running module that fetches d, if a module fetches it.
func (s *Service) remoteOf(d Download) (fetcher, bool) {
	switch {
	case d.Route == "direct" && isTorrent(d.SourceKind):
		if m := s.torrentProgram(); m != nil {
			return fetcher{m, torrentWire}, true
		}
	case isYTMusic(d):
		if m := s.ytmusicProgram(); m != nil {
			return fetcher{m, ytmusicWire}, true
		}
	}
	return fetcher{}, false
}

const torrentPoll = 2 * time.Second

// runTorrent has the BitTorrent module fetch a magnet.
func (s *Service) runTorrent(ctx context.Context, d *Download, prog jobs.Progress) error {
	m := s.torrentProgram()
	if m == nil {
		return jobs.Permanent("torrents_unavailable", say(torrentWire.unavailable))
	}
	w := torrentWire
	q := torrentwire.AddRequest{Magnet: d.Source}
	if d.SourceKind == KindTorrentFile {
		t, file, err := torrentOf(d)
		if err != nil {
			return jobs.Permanent(errTorrentFile.Code, say("Ce fichier .torrent est illisible."))
		}
		q.Magnet, q.File = t.magnet(), file
		w.bad = "Ce fichier .torrent est illisible."
		if t.private { // an older module only sees that there is no magnet
			w.badAs = "module_too_old"
			w.bad = "Ce torrent privé demande la version 1.2.0 du module BitTorrent : mettez-le à jour."
		}
	}
	for _, a := range s.o.DNS {
		q.DNS = append(q.DNS, a.String())
	}
	w.addParams = func(string) any { return q }
	return s.runRemote(ctx, d, prog, fetcher{m, w})
}

// runYTMusic has the YouTube Music module fetch a link.
func (s *Service) runYTMusic(ctx context.Context, d *Download, prog jobs.Progress) error {
	m := s.ytmusicProgram()
	if m == nil {
		return jobs.Permanent(errYTMusic.Code, say(ytmusicWire.unavailable))
	}
	// A playlist may be an account's own: the module opens it to its owner
	// only, the download's (ADR 0059).
	w := ytmusicWire
	viewer, admin := s.youTubeWho(ctx, d.Owner)
	w.addParams = func(src string) any { return ytmusicwire.AddRequest{Link: src, Viewer: viewer, Guest: !admin} }
	return s.runRemote(ctx, d, prog, fetcher{m, w})
}

// runRemote has a module fetch a source, watches it, then takes in what it
// holds. The module is not trusted with anything: the sizes are checked here,
// and what it hands over is read as it would be from anywhere else.
func (s *Service) runRemote(ctx context.Context, d *Download, prog jobs.Progress, r fetcher) error {
	var st torrentwire.Status
	if err := r.m.Call(ctx, r.wire.add, r.wire.addParams(d.Source), &st); err != nil {
		return r.wire.err(err)
	}
	d.RemoteRef = st.Ref
	d.State, d.ErrCode, d.ErrMsg, d.UpdatedAt = Downloading, "", "", s.now()
	if err := s.save(ctx, *d); err != nil {
		return s.remoteStopped(d, r, err)
	}
	tick := time.NewTicker(torrentPoll)
	defer tick.Stop()
	defer s.peers.forget(d.ID)
	defer s.spareTorrent(d.ID, false)
	pace := torrentPace{s: s, m: r.m, sent: torrentwire.PaceRequest{Down: -1}, done: -1}
	for {
		if r.wire.name == torrentWire.name {
			s.peers.set(d.ID, st.Peers)
			pace.follow(ctx, d.ID, st)
		}
		if st.HasInfo {
			if st.Name != "" {
				d.Name = trimName(st.Name)
			}
			total := st.Size
			d.BytesTotal, d.BytesDone, d.RateBps = &total, st.Done, st.Rate
			// A torrent's files are known with its description; a YouTube
			// fetch's, file after file, until it completes.
			if len(st.Files) == 0 && (st.Complete || r.wire.name == torrentWire.name) {
				s.dropRemote(d, r, true)
				return jobs.Permanent("not_media", say(r.wire.noMedia))
			}
			limit, err := s.sizeLimit(ctx, d)
			if err != nil {
				return err
			}
			if total > limit {
				s.dropRemote(d, r, true)
				return s.tooLarge(d, limit)
			}
			if err := s.checkRoom(total - st.Done); err != nil {
				s.dropRemote(d, r, true)
				return err
			}
			if total > 0 {
				prog(float64(st.Done) / float64(total))
			}
		}
		d.UpdatedAt = s.now()
		if err := s.save(ctx, *d); err != nil {
			return s.remoteStopped(d, r, err)
		}
		if st.Complete {
			break
		}
		select {
		case <-ctx.Done():
			s.dropRemote(d, r, false)
			return ctx.Err()
		case <-tick.C:
		}
		err := r.m.Call(ctx, r.wire.status, torrentwire.RefRequest{Ref: d.RemoteRef}, &st)
		if r.wire.isUnknown(err) { // the module restarted: it picks up what it has
			if err = r.m.Call(ctx, r.wire.add, r.wire.addParams(d.Source), &st); err == nil && st.Ref != "" {
				d.RemoteRef = st.Ref // a newer module may name it otherwise
				pace.again()
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return r.wire.err(err)
		}
	}
	return s.takeRemote(ctx, d, r, st.Files)
}

// torrentPace keeps the module beside what is being watched (ADR 0068): its
// bytes do not go through this program, so it is told what it may take.
type torrentPace struct {
	s    *Service
	m    TorrentProgram
	sent torrentwire.PaceRequest
	done int64 // at the last status; -1: none yet
	old  bool  // a module from before torrent.pace
}

// again: the module restarted, it has been told nothing.
func (t *torrentPace) again() {
	t.sent, t.done, t.old = torrentwire.PaceRequest{Down: -1}, -1, false
}

// spareTorrent notes whether download is watched as it arrives, and says
// whether any torrent is.
func (s *Service) spareTorrent(download id.ID, on bool) bool {
	s.sparedMu.Lock()
	defer s.sparedMu.Unlock()
	switch {
	case !on:
		delete(s.spared, download)
	case s.spared == nil:
		s.spared = map[id.ID]bool{download: true}
	default:
		s.spared[download] = true
	}
	return len(s.spared) > 0
}

func (t *torrentPace) follow(ctx context.Context, download id.ID, st torrentwire.Status) {
	down, up := t.s.o.Pace.Down(), t.s.o.Pace.Up()
	spared := t.s.o.Pace.Spares(download)
	// One pace for the whole module: a film watched as it arrives frees them all.
	free := t.s.spareTorrent(download, spared)
	if t.done >= 0 && !spared {
		down.Moved(st.Done - t.done)
	}
	t.done = st.Done
	up.Moved(st.Up * int64(torrentPoll/time.Second))
	want := torrentwire.PaceRequest{Down: down.Rate(), Up: up.Rate()}
	if free {
		want.Down = 0
	}
	if t.old || want == t.sent {
		return
	}
	err := t.m.Call(ctx, torrentwire.MethodPace, want, nil)
	var e *protocol.Error
	switch {
	case err == nil:
		t.sent = want
	case errors.As(err, &e) && e.Code == protocol.CodeUnknown:
		t.old = true
		t.s.log.InfoContext(ctx, "torrent: this version of the module cannot give way to what is watched, update it")
	case ctx.Err() == nil:
		t.s.log.WarnContext(ctx, "torrent: pace not given", slog.Any("error", err))
	}
}

func (w fetchWire) isUnknown(err error) bool {
	var e *protocol.Error
	return errors.As(err, &e) && e.Code == w.unknown
}

// err says what a module's refusal means for the job: one no retry mends is
// permanent, the rest may pass later.
func (w fetchWire) err(err error) error {
	var e *protocol.Error
	if errors.As(err, &e) {
		switch {
		case e.Code == w.badCode:
			return jobs.Permanent(cmp.Or(w.badAs, w.badCode), say(w.bad))
		case w.refusedCode != "" && e.Code == w.refusedCode:
			return jobs.Permanent(w.refusedCode, say(protocol.Text(e.Message)))
		}
	}
	return &remoteError{err}
}

func torrentError(err error) error { return torrentWire.err(err) }

// remoteStopped: paused or deleted while it ran. A pause keeps what is there.
func (s *Service) remoteStopped(d *Download, r fetcher, err error) error {
	if errors.Is(err, errStopped) {
		_, _, gerr := s.o.Store.Get(context.WithoutCancel(context.Background()), d.ID)
		s.dropRemote(d, r, errors.Is(gerr, ErrNotFound))
	}
	return err
}

// dropRemote stops a module's fetch, its files with it if erase. A failure only
// leaves files for the module's purge.
func (s *Service) dropRemote(d *Download, r fetcher, erase bool) {
	if d.RemoteRef == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := r.m.Call(ctx, r.wire.stop, torrentwire.RefRequest{Ref: d.RemoteRef, Delete: erase}, nil); err != nil {
		s.log.Warn(r.wire.name+": not stopped", "error", err)
	}
}

// takeRemote brings what the module fetched into the library, one file at a time.
func (s *Service) takeRemote(ctx context.Context, d *Download, r fetcher, files []torrentwire.File) error {
	var media []string
	for _, f := range files {
		if name := storage.SafeName(path.Base(f.Path)); name != "" && (s.o.IsMedia == nil || s.o.IsMedia(name)) {
			media = append(media, f.Path)
		}
	}
	bonus := bonuses(media)
	var rels []string
	for _, p := range media {
		if !bonus(p) {
			rels = append(rels, arrivedAs(containerName(d.Name), p))
		}
	}
	if err := checkChoice(d, rels); err != nil {
		return err // what was fetched stays as it is, whole, until the answer
	}
	s.dropRemote(d, r, false) // nothing moves under the module's feet, nothing more is exchanged
	base := filepath.Join(r.m.DataDir(), r.wire.folder)
	album := d.Name
	defer func() { d.Name = album }()
	var final string
	var src *library.Source
	var videos []placedVideo
	for n, f := range files {
		name := storage.SafeName(path.Base(f.Path))
		if name == "" || (s.o.IsMedia != nil && !s.o.IsMedia(name)) || bonus(f.Path) {
			continue
		}
		part, err := s.claim(base, f, d.ID, n)
		if errors.Is(err, errTaking) {
			return err // the server's own trouble: the job tries again
		}
		if err != nil {
			s.log.Warn(r.wire.name+": file refused", "error", err)
			continue
		}
		tags, err := s.checkMedia(ctx, part)
		if err != nil {
			_ = os.Remove(part)
			var je *jobs.JobError
			if errors.As(err, &je) && !je.Retryable {
				continue // this one is no film; the others may be
			}
			return err
		}
		d.Name = name
		// The fetch is gone from the module: no question now, the best guess.
		placed, where, err := s.placed(ctx, d, part, arrival{rel: arrivedAs(containerName(album), f.Path), tags: tags, count: audioCount(rels),
			once: r.wire.name == ytmusicWire.name})
		d.Name = album
		if err != nil {
			return err
		}
		final, src = placed, where
		if natureOf(f.Path) != natAudio {
			videos = append(videos, placedVideo{orig: f.Path, final: placed, src: where})
		}
	}
	if len(videos) > 0 {
		var subs []subtitleFile
		for n, f := range files {
			if f.Size >= 0 && isSubtitleFile(f.Path, uint64(f.Size)) {
				subs = append(subs, subtitleFile{path: f.Path, size: uint64(f.Size), take: func(context.Context) (string, error) {
					return s.claim(base, f, d.ID, n)
				}})
			}
		}
		if err := s.placeSubtitles(ctx, subs, videos); err != nil {
			return err
		}
	}
	s.dropRemote(d, r, true)
	if src == nil {
		return jobs.Permanent("not_media", say(r.wire.noMedia))
	}
	return s.finish(ctx, d, final, src)
}

func (s *Service) claimed(downloadID id.ID, n int) string {
	return fmt.Sprintf("%s.%d", s.partPath(downloadID), n)
}

// claim moves a file out of the module's folder into the incoming one. The
// module may be hostile: the path must stay inside its folder, through real
// folders, and end on a plain file of the announced size that nothing else
// refers to. A link or a second name could otherwise make the server move
// something of its own.
func (s *Service) claim(base string, f torrentwire.File, downloadID id.ID, n int) (string, error) {
	rel := path.Clean(f.Path)
	if rel == "." || path.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, "../") || strings.ContainsRune(rel, 0) {
		return "", fmt.Errorf("path %q refused", f.Path)
	}
	cur := base
	var file os.FileInfo
	segments := strings.Split(rel, "/")
	for i, seg := range segments {
		cur = filepath.Join(cur, seg)
		st, err := os.Lstat(cur)
		if err != nil {
			return "", err
		}
		last := i == len(segments)-1
		switch {
		case !last && !st.IsDir():
			return "", fmt.Errorf("%q: not a folder", seg)
		case last && (!st.Mode().IsRegular() || st.Size() != f.Size || !singleName(st)):
			return "", errors.New("not the announced plain file")
		}
		file = st
	}
	if err := os.MkdirAll(s.o.Incoming, 0o750); err != nil {
		return "", fmt.Errorf("%w: %w", errTaking, err)
	}
	to := s.claimed(downloadID, n)
	err := os.Rename(cur, to)
	if errors.Is(err, syscall.EXDEV) {
		// The module's folder and the downloads are on two disks (the Pixel's
		// downloads are on its SSD): copied instead.
		err = copyClaimed(cur, file, to)
	}
	if err != nil && !errors.Is(err, errChanged) {
		err = fmt.Errorf("%w: %w", errTaking, err)
	}
	if err != nil {
		return "", err
	}
	return to, nil
}

var (
	// errTaking: a checked file the server could not move (disk full, a
	// folder it cannot write): worth trying again, nothing to blame on the module.
	errTaking = errors.New("taking the file")
	// errChanged: the module changed a file while the server was taking it.
	errChanged = errors.New("the file changed while it was being taken")
)

// copyClaimed copies the file checked as st to `to`, then removes it. What is
// opened must be that very file: the module could swap a folder of the path for
// a link meanwhile, but it cannot give a second name to a file that had one.
func copyClaimed(from string, st os.FileInfo, to string) (err error) {
	in, err := os.OpenFile(from, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return err
	}
	defer in.Close()
	got, err := in.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(st, got) || !got.Mode().IsRegular() || got.Size() != st.Size() {
		return errChanged
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(to)
		}
	}()
	n, err := io.Copy(out, io.LimitReader(in, st.Size()+1))
	if err == nil && n != st.Size() {
		err = errChanged
	}
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	_ = in.Close()
	return os.Remove(from)
}
