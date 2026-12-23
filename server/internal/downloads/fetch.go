package downloads

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"protoflix/server/internal/debrid"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/transfer"
)

type fetchPayload struct {
	DownloadID string `json:"download_id"`
}

// errStopped ends a handler that noticed a pause or a deletion.
var errStopped = errors.New("downloads: stopped")

// Handlers returns the job handlers (local: they update the database).
func (s *Service) Handlers() []jobs.HandlerSpec {
	s.mu.RLock()
	concurrency := s.maxActive
	s.mu.RUnlock()
	return []jobs.HandlerSpec{{Type: JobFetch, LocalOnly: true, Concurrency: max(concurrency, 1), Timeout: 24 * time.Hour,
		Held: s.o.Pace.Down().Slowing, Handler: s.handleFetch},
		{Type: JobFollows, LocalOnly: true, Timeout: 30 * time.Minute, Handler: func(ctx context.Context, _ jobs.Lease, _ jobs.Progress) (json.RawMessage, error) {
			n, err := s.SyncFollows(ctx)
			if err != nil {
				return nil, err
			}
			return json.Marshal(map[string]int{"asked": n})
		}}}
}

func (s *Service) handleFetch(ctx context.Context, l jobs.Lease, prog jobs.Progress) (json.RawMessage, error) {
	var in fetchPayload
	if err := json.Unmarshal(l.Payload, &in); err != nil {
		return nil, jobs.Permanent("bad_payload", err)
	}
	dID, err := id.Decode(id.Download, in.DownloadID)
	if err != nil {
		return nil, jobs.Permanent("bad_payload", err)
	}
	d, sealed, err := s.o.Store.Get(ctx, dID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil // deleted meanwhile
	}
	if err != nil {
		return nil, err
	}
	if d.State == Paused || d.State == Completed || d.State == Failed {
		return nil, nil
	}
	if !s.isEnabled() {
		return nil, s.fail(ctx, d, "module_disabled", "Le module Téléchargements est désactivé.")
	}
	if err := s.checkRight(ctx, d); err != nil {
		var je *jobs.JobError
		if errors.As(err, &je) && !je.Retryable {
			return nil, s.fail(ctx, d, je.Code, je.Message)
		}
		return nil, errors.New(s.public(err))
	}
	plain, err := s.o.Box.Open(sealed, sourceAD(d.ID))
	if err != nil {
		return nil, s.fail(ctx, d, "source_unreadable", "Le lien enregistré est illisible (clé du serveur changée ?).")
	}
	d.Source = string(plain)

	err = s.run(ctx, &d, prog, l.Attempt >= l.MaxAttempts)
	switch {
	case errors.Is(err, errNeedsChoice), errors.Is(err, errNeedsAlbum):
		// Waits, file kept, until someone says what it is (ADR 0036, §1 bis, §3 bis).
		d.State, d.RateBps, d.ErrCode, d.ErrMsg, d.UpdatedAt = Paused, 0, needsChoiceCode, needsChoiceText, s.now()
		if errors.Is(err, errNeedsAlbum) {
			d.ErrCode, d.ErrMsg = needsAlbumCode, needsAlbumText
		}
		if serr := s.save(ctx, d); serr != nil && !errors.Is(serr, errStopped) {
			return nil, serr
		}
		return nil, nil
	case errors.Is(err, errStopped):
		// Deleted meanwhile: the file may have appeared after its removal.
		if _, _, gerr := s.o.Store.Get(context.WithoutCancel(ctx), d.ID); errors.Is(gerr, ErrNotFound) {
			s.dropStaged(ctx, d)
		}
		return nil, nil
	case err == nil:
		return nil, nil
	case ctx.Err() != nil:
		return nil, ctx.Err() // shutdown or lost lease: the job runs again
	}
	var je *jobs.JobError
	if errors.As(err, &je) && !je.Retryable {
		return nil, s.fail(ctx, d, je.Code, je.Message)
	}
	if errors.Is(err, syscall.EROFS) || writeRefused(err) && s.cannotFile(ctx, &d) != nil {
		// The library's folder is read-only for the server (the unit's
		// ProtectSystem=strict without ReadWritePaths= for it, a disk
		// mounted read-only) or not its own: another try changes nothing
		// (audit V1, 10.1).
		s.log.WarnContext(ctx, "download: the library's folder is read-only for the server", slog.Any("error", err))
		return nil, s.fail(ctx, d, "library_read_only", "Le serveur ne peut pas écrire dans le dossier de la bibliothèque : il est en lecture seule pour lui.")
	}
	// Both the download and its job are read by the owner: only words meant
	// for them leave here, the detail goes to the logs.
	msg := s.public(err)
	if l.Attempt >= l.MaxAttempts {
		code := "download_failed"
		if je != nil {
			code = je.Code
		}
		if errors.As(err, new(*hostBusyError)) {
			code = hostBusyCode
		}
		return nil, s.fail(ctx, d, code, msg)
	}
	var busy *hostBusyError
	if errors.As(err, &busy) {
		// The host, not the link: asked again over a day. Going direct would
		// only fetch the host's waiting page.
		wait := hostBusyWait(l.Attempt - max(l.MaxAttempts-fetchTries, 0))
		at := s.now().Add(wait)
		d.State, d.RetryAt = Queued, &at
		d.RateBps, d.ErrCode, d.ErrMsg, d.UpdatedAt = 0, hostBusyCode, short(msg), s.now()
		_ = s.save(ctx, d)
		return nil, &jobs.JobError{Code: hostBusyCode, Message: short(msg), Retryable: true, After: wait}
	}
	// Transient: shown, then retried by the queue with backoff.
	d.RateBps, d.ErrCode, d.ErrMsg, d.UpdatedAt = 0, "retrying", "Nouvel essai bientôt : "+short(msg), s.now()
	_ = s.save(ctx, d)
	return nil, jobs.Retryable("download_retry", errors.New(short(msg)))
}

// hostBusyError is the provider having no server for the link's host.
type hostBusyError struct{ err error }

func (e *hostBusyError) Error() string { return e.err.Error() }
func (e *hostBusyError) Unwrap() error { return e.err }

// remoteError is a failure of the remote server or of the way to it.
type remoteError struct{ err error }

func (e *remoteError) Error() string { return e.err.Error() }
func (e *remoteError) Unwrap() error { return e.err }

// public gives the words a person may read about a failure. Local errors
// name paths of the server, which only an administrator may see.
func (s *Service) public(err error) string {
	var m say
	if errors.As(err, &m) {
		return string(m)
	}
	var de *debrid.Error
	if errors.As(err, &de) {
		return de.Msg
	}
	var te *transfer.Error
	if errors.As(err, &te) {
		return te.Msg
	}
	s.log.Warn("download error", slog.Any("error", err))
	var re *remoteError
	if errors.As(err, &re) {
		return "Le serveur distant ne répond pas correctement."
	}
	return "Erreur du serveur pendant le téléchargement : le détail est dans ses journaux."
}

// checkRight sees whether the owner may still download to this library: a
// right withdrawn stops what was queued, not only what comes next.
func (s *Service) checkRight(ctx context.Context, d Download) error {
	if s.o.MayDownload == nil {
		return nil
	}
	ok, err := s.o.MayDownload(context.WithoutCancel(ctx), d.Owner, d.Library)
	if err != nil {
		return err
	}
	if !ok {
		return jobs.Permanent("download_forbidden", say("Ce compte ne peut plus télécharger vers cette bibliothèque : droit retiré, ou bibliothèque fermée aux téléchargements."))
	}
	return nil
}

// checkRoom keeps the disk's reserve, counting what is still to come. The
// database shares this disk: a full one would stop the whole server.
func (s *Service) checkRoom(need int64) error { return s.checkRoomIn(s.o.Incoming, need) }

// checkRoomIn is checkRoom on the disk of dir: where a file is being written.
func (s *Service) checkRoomIn(dir string, need int64) error {
	_, reserve := s.limits()
	free, known := s.free(dir)
	if known && free-max(need, 0) < reserve {
		return jobs.Permanent("disk_full", say(fmt.Sprintf("Espace disque insuffisant : le serveur doit garder %s libres (réglage du module).", sizeText(reserve))))
	}
	return nil
}

// sizeLimit is the largest file this download may become: the module's limit
// and, on the way to a private space, what its quota still leaves.
func (s *Service) sizeLimit(ctx context.Context, d *Download) (int64, error) {
	limit, _ := s.limits()
	private, err := s.isPrivate(ctx, d.Library)
	if err != nil || !private {
		return limit, err
	}
	room := s.privateSpace().Room
	if room == nil {
		return 0, nil
	}
	left, err := room(context.WithoutCancel(ctx), d.Owner)
	if err != nil {
		return 0, err
	}
	return max(min(limit, left), 0), nil
}

// tooLarge removes what was kept: it will never be imported.
func (s *Service) tooLarge(d *Download, limit int64) error {
	s.dropParts(context.Background(), *d)
	if private, err := s.isPrivate(context.Background(), d.Library); err == nil && private {
		return jobs.Permanent("private_quota_exceeded", say("Votre espace privé n'a plus assez de place pour ce fichier."))
	}
	return jobs.Permanent("too_large", say(fmt.Sprintf("Fichier trop volumineux : la limite est de %s (réglage du module).", sizeText(limit))))
}

func sizeText(n int64) string {
	return fmt.Sprintf("%.0f Gio", float64(n)/(1<<30))
}

func short(m string) string {
	if len(m) > 300 {
		return m[:300] + "…"
	}
	return m
}

// fail ends a download for good, keeping its partial file for a retry.
func (s *Service) fail(ctx context.Context, d Download, code, msg string) error {
	now := s.now()
	d.RetryAt = nil
	d.State, d.RateBps, d.ErrCode, d.ErrMsg, d.UpdatedAt, d.FinishedAt = Failed, 0, code, short(msg), now, &now
	if err := s.save(ctx, d); err != nil && !errors.Is(err, errStopped) {
		s.log.WarnContext(ctx, "download failed and not saved", slog.Any("error", err))
	}
	s.arrivalWithdrawn(ctx, d)
	return jobs.Permanent(code, errors.New(short(msg)))
}

// save writes d unless it was paused or deleted meanwhile.
func (s *Service) save(ctx context.Context, d Download) error {
	cur, _, err := s.o.Store.Get(context.WithoutCancel(ctx), d.ID)
	if errors.Is(err, ErrNotFound) {
		return errStopped
	}
	if err != nil {
		return err
	}
	if cur.State == Paused && d.State != Paused {
		return errStopped
	}
	if err := s.o.Store.Update(context.WithoutCancel(ctx), d); err != nil {
		return err
	}
	s.publish(d)
	return nil
}

// run takes a download from its source to the library.
func (s *Service) run(ctx context.Context, d *Download, prog jobs.Progress, _ bool) error {
	if err := s.cannotFile(ctx, d); err != nil {
		return err
	}
	if d.Route == "client" {
		return s.runClient(ctx, d, prog)
	}
	if d.SourceKind == SourceUpload { // dropped on the site (ADR 0047)
		return s.runUpload(ctx, d, prog)
	}
	link := d.Source
	if d.Route == "debrid" {
		acc, err := s.account(ctx)
		if err != nil {
			return err
		}
		if !s.isDebridOn() || acc.Token == "" {
			// An account that stopped working is not a choice: what was to stay off
			// the P2P network does not go there because a session expired.
			if acc.ErrCode != "" && s.isDebridOn() {
				return jobs.Permanent(acc.ErrCode, say("Le compte de débridage ne fonctionne plus : l’administrateur doit le relier."))
			}
			if s.fallsBack(d) {
				return s.runTorrent(ctx, d, prog)
			}
			return jobs.Permanent("debrid_not_linked", say("Aucun compte de débridage lié (ou module désactivé)."))
		}
		if !routeOn(acc, d.SourceKind) {
			return jobs.Permanent(errRouteOff.Code, say("Cette route de débridage a été désactivée par l’administrateur."))
		}
		if isTorrent(d.SourceKind) {
			if link, err = s.cache(ctx, d, acc.Token, prog); err != nil {
				err = s.debridErr(ctx, err)
				var je *jobs.JobError
				if errors.As(err, &je) && !je.Retryable && (je.Code == debrid.CodeRefused || je.Code == "module_too_old" || je.Code == noSourceCode) && s.fallsBack(d) {
					s.log.InfoContext(ctx, "download: the debrid service does not take this torrent, the BitTorrent module does", slog.String("reason", je.Code))
					return s.runTorrent(ctx, d, prog)
				}
				return err
			}
		}
		if d.SourceKind == "url" {
			link = s.providerLink(ctx, link)
			d.Hoster = s.hosterDomain(ctx, link)
		}
		d.RetryAt = nil
		if link, err = s.debrid().Unlock(ctx, acc.Token, link); err != nil {
			if debrid.HostBusy(err) {
				s.hosterRefused(ctx, d.Hoster)
				return &hostBusyError{err}
			}
			return s.debridErr(ctx, err)
		}
	} else if isTorrent(d.SourceKind) {
		return s.runTorrent(ctx, d, prog)
	} else if isYTMusic(*d) { // a YouTube page: only the module can fetch what it names
		return s.runYTMusic(ctx, d, prog)
	} else if d.SourceKind != "url" {
		return jobs.Permanent("torrents_unavailable", say("Ce type de source n'est pas pris en charge."))
	}
	file, err := s.fetch(ctx, d, link, prog)
	if err != nil {
		return err
	}
	if isZip(file) || isRar(file) {
		return s.unpack(ctx, d, file, prog)
	}
	tags, err := s.checkMedia(ctx, file)
	if err != nil {
		return err
	}
	return s.importFile(ctx, d, file, tags)
}

// checkMedia reads what the file really is: a name proves nothing, and what
// is not a film should not enter a library. Same confinement as a scan's
// analysis. An engine that cannot answer leaves the decision to the scan.
// It returns the tags an audio file carries (artist, album…), read on the way.
func (s *Service) checkMedia(ctx context.Context, file string) (map[string]string, error) {
	if s.o.Probe == nil {
		return nil, nil
	}
	root, err := storage.OpenRoot(filepath.Dir(file))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	a, err := s.o.Probe.Probe(ctx, root, filepath.Base(file))
	switch {
	case errors.Is(err, ma.ErrEngineMissing):
		return nil, nil
	case errors.Is(err, ma.ErrUnreadable):
		return nil, jobs.Permanent("not_media", say("Ce fichier n’est pas une vidéo ou un son lisible : il reste dans le dossier d’arrivée."))
	case err != nil:
		return nil, err
	}
	for _, st := range a.Streams {
		if st.Kind == ma.Video || st.Kind == ma.Audio {
			return a.Tags, nil
		}
	}
	return nil, jobs.Permanent("not_media", say("Ce fichier ne contient ni image ni son : il reste dans le dossier d’arrivée."))
}

func (s *Service) debridErr(ctx context.Context, err error) error {
	switch debrid.CodeOf(err) {
	case debrid.CodeTokenExpired, debrid.CodeNotPremium, debrid.CodeBadCredentials:
		s.accountFailed(ctx, err)
		return jobs.Permanent(debrid.CodeOf(err), err)
	case debrid.CodeRefused:
		return jobs.Permanent(debrid.CodeRefused, err)
	}
	return err
}

// fallsBack sends a torrent the debrid service will not take to the BitTorrent
// module, when the administrator installed it and turned it on; never one whose
// owner chose the debrid service, which keeps their address to themself.
func (s *Service) fallsBack(d *Download) bool {
	if d.RouteChosen || !isTorrent(d.SourceKind) || s.torrentProgram() == nil {
		return false
	}
	d.Route, d.RemoteRef, d.CachedRatio, d.BytesTotal = "direct", "", nil, nil
	return true
}

// submit hands a torrent to the debrid service, as a file when it is one.
func (s *Service) submit(ctx context.Context, d *Download, token string) (string, debrid.Torrent, error) {
	if d.SourceKind != KindTorrentFile {
		return s.debrid().SubmitMagnet(ctx, token, d.Source)
	}
	t, file, err := torrentOf(d)
	if err != nil {
		return "", debrid.Torrent{}, jobs.Permanent(errTorrentFile.Code, say("Ce fichier .torrent est illisible."))
	}
	if f, ok := s.debrid().(debrid.TorrentFiler); ok {
		ref, st, err := f.SubmitTorrentFile(ctx, token, file)
		if !errors.Is(err, debrid.ErrNoFile) {
			return ref, st, err
		}
	}
	if m := t.magnet(); m != "" {
		return s.debrid().SubmitMagnet(ctx, token, m)
	}
	return "", debrid.Torrent{}, jobs.Permanent("module_too_old", say("Ce torrent privé demande la version 1.4.0 du module Mega-Debrid : mettez-le à jour."))
}

// noSourceCode: the debrid service took the torrent, then found nobody to get it
// from. Frequent with a private tracker, which chooses who may ask it.
const noSourceCode = "debrid_no_source"

// How long the service may stay without a source: first it is said, or the
// BitTorrent module takes over; then it is given up. Set by the tests.
var (
	cachePoll       = 10 * time.Second
	noSourceAfter   = 10 * time.Minute
	noSourceGivesUp = 24 * time.Hour
)

// cache hands a torrent to the debrid service and waits until it holds the
// files, then returns the link to unlock.
func (s *Service) cache(ctx context.Context, d *Download, token string, prog jobs.Progress) (string, error) {
	if d.RemoteRef == "" {
		ref, t, err := s.submit(ctx, d, token)
		if err != nil {
			return "", err
		}
		d.RemoteRef = ref
		if d.Name == "" {
			d.Name = trimName(t.Name)
		}
	}
	d.State, d.ErrCode, d.ErrMsg, d.UpdatedAt = Caching, "", "", s.now()
	if err := s.save(ctx, *d); err != nil {
		return "", err
	}
	tick := time.NewTicker(cachePoll)
	defer tick.Stop()
	defer s.peers.forget(d.ID)
	moved, best := time.Now(), -1.0
	for {
		t, err := s.debrid().Torrent(ctx, token, d.RemoteRef)
		if err != nil {
			return "", err
		}
		r := t.Ratio
		d.CachedRatio, d.RateBps, d.UpdatedAt = &r, t.Rate, s.now()
		s.peers.set(d.ID, t.Peers)
		// Its first answer gives the size in another unit (2026-12-13): only this one counts.
		if t.Size >= 1<<20 {
			d.BytesTotal = &t.Size
		}
		if r > best || t.Peers > 0 || t.Rate > 0 || t.Link != "" {
			moved, best = time.Now(), max(r, best)
			d.ErrCode, d.ErrMsg = "", ""
		} else if idle := time.Since(moved); idle >= noSourceAfter {
			if s.torrentProgram() != nil || idle >= noSourceGivesUp {
				return "", jobs.Permanent(noSourceCode, say("Mega-Debrid n’a trouvé aucune source pour ce torrent."))
			}
			d.ErrCode, d.ErrMsg = noSourceCode, "Mega-Debrid ne trouve aucune source pour ce torrent."
		}
		if d.Name == "" && t.Name != "" {
			d.Name = trimName(t.Name)
		}
		if err := s.save(ctx, *d); err != nil {
			return "", err
		}
		prog(r * 0.5)
		if t.Link != "" {
			return t.Link, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-tick.C:
		}
	}
}

// firstAnswer asks for the file. While another download holds connections of
// the same server, a refusal says "one too many", not "dead link": it is asked
// again for a while. A *refusedError: still refused.
func (s *Service) firstAnswer(ctx context.Context, req *http.Request) (*http.Response, error) {
	for turned := 1; ; turned++ {
		resp, err := s.http.Do(ctx, req)
		if err != nil {
			return nil, err
		}
		switch resp.StatusCode {
		case http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable:
		default:
			return resp, nil
		}
		gate := s.gateOf(resp.Request.URL.String()) // only asked a question: left at once
		gate.leave()
		if gate.busy() == 0 {
			return resp, nil
		}
		resp.Body.Close()
		no := &refusedError{resp.StatusCode, resp.Proto, retryAfter(resp.Header.Get("Retry-After"))}
		if turned >= sharedTries {
			return nil, no
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(max(time.Duration(turned)*time.Second, min(no.after, retryAfterMax))):
		}
	}
}

// fetch downloads link, resuming a partial file. The file is written beside
// its library, where it moves in with a link (ADR 0035, §7): the incoming
// folder may be another mount of the same disk, and then the end would copy it.
func (s *Service) fetch(ctx context.Context, d *Download, link string, prog jobs.Progress) (string, error) {
	if err := os.MkdirAll(s.o.Incoming, 0o750); err != nil {
		return "", err
	}
	part := s.findPart(ctx, *d)
	if part == "" {
		part = s.newPart(ctx, d)
	}
	dir := filepath.Dir(part)
	var have int64
	if st, err := os.Stat(part); err == nil {
		have = st.Size()
	}
	maxFile, err := s.sizeLimit(ctx, d)
	if err != nil {
		return "", err
	}
	if have > maxFile {
		return "", s.tooLarge(d, maxFile)
	}
	if err := s.checkRoomIn(dir, 0); err != nil {
		return "", err
	}
	req, err := http.NewRequest(http.MethodGet, link, nil)
	if err != nil {
		return "", jobs.Permanent("bad_link", say("Ce lien est illisible."))
	}
	req.Header.Set("Accept-Encoding", "identity")
	if have > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(have, 10)+"-")
	}
	resp, err := s.firstAnswer(ctx, req)
	if err != nil {
		if errors.As(err, new(*refusedError)) {
			return "", say("Le serveur distant donne déjà toutes ses connexions à un autre téléchargement.")
		}
		if strings.Contains(err.Error(), "private or local") || strings.Contains(err.Error(), "scheme") {
			return "", jobs.Permanent("link_refused", say("Lien refusé : il mène à une adresse privée ou locale, ou n'est pas en http(s). "+
				"Un site connu qui mène à la machine elle-même est souvent bloqué par la box ou le fournisseur d'accès : pour un hébergeur, passez par le débrideur."))
		}
		return "", &remoteError{err}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && have > 0:
		// Already whole (a previous attempt stopped before importing).
		return part, nil
	case resp.StatusCode == http.StatusPartialContent && have > 0:
	case resp.StatusCode == http.StatusOK:
		have = 0 // no resume: start again
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized:
		return "", jobs.Permanent("link_dead", say(fmt.Sprintf("Le lien ne répond plus (HTTP %d).", resp.StatusCode)))
	default:
		return "", say(fmt.Sprintf("Le serveur distant a répondu HTTP %d.", resp.StatusCode))
	}
	if enc := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding"))); enc != "" && enc != "identity" {
		return "", jobs.Permanent("compressed_response", say("Le serveur distant envoie ce fichier compressé : il ne serait pas lisible."))
	}
	ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if ct == "text/html" && have == 0 {
		return "", jobs.Permanent("not_a_file", say("Le lien mène à une page web, pas à un fichier (lien expiré ou page d’attente de l’hébergeur ?)."))
	}
	if name := dispositionName(resp.Header.Get("Content-Disposition")); name != "" {
		d.Name = trimName(name)
	} else if final := trimName(nameFromURL(resp.Request.URL)); d.Name == "" || s.betterName(d.Name, final) {
		d.Name = final // after a redirect, the last address names the file
	}
	if have == 0 {
		// The place was chosen from the name known before asking, often a
		// debrid hash: now that the file has its own name, written from the
		// start, it goes beside the library that name points to. Otherwise
		// an episode arrives in the films, declared and identified there.
		if p := s.newPart(ctx, d); p != part {
			_ = os.Remove(part)
			part, dir = p, filepath.Dir(p)
		}
	}
	if resp.ContentLength >= 0 {
		total := have + resp.ContentLength
		if total > maxFile {
			return "", s.tooLarge(d, maxFile)
		}
		if err := s.checkRoomIn(dir, resp.ContentLength); err != nil {
			return "", err
		}
		d.BytesTotal = &total
	}
	flags := os.O_WRONLY | os.O_CREATE
	if have > 0 {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(part, flags, 0o640)
	if err != nil {
		return "", err
	}
	d.State, d.BytesDone, d.CachedRatio, d.ErrCode, d.ErrMsg, d.UpdatedAt = Downloading, have, nil, "", "", s.now()
	if err := s.save(ctx, *d); err != nil {
		f.Close()
		return "", err
	}

	// An archive is taken out while it arrives (ADR 0035, §7): its size must be
	// known, and the early work stops with the download unless it completes.
	var pre *early
	var looked, whole bool
	defer func() {
		if pre != nil && !whole {
			s.earlies.Delete(d.ID)
			pre.stop()
		}
	}()
	// Several connections when the server gives ranges (parallel.go): the
	// blocks still come in order.
	var body io.Reader = resp.Body
	received := func() int64 { return d.BytesDone }
	if d.BytesTotal != nil && rangedOrNot(resp, have, *d.BytesTotal, s.connections()) {
		resp.Body.Close() // first: the server would count it with the others
		rb := s.newRangedBody(ctx, d.ID, resp.Request.URL.String(), have, *d.BytesTotal, s.connections())
		defer rb.Close()
		body = rb
		received = rb.received.Load
	}
	buf := make([]byte, 256<<10)
	out := newStreamWriter(f, have) // its pages do not pile up in memory
	last, lastBytes := time.Now(), received()
	meter := s.meterOf(d, lastBytes)
	defer func() { meter.save(ctx) }()
	var arr arriving // watched while it arrives (ADR 0048)
	lastRight := time.Now()
	var sniffed bool
	for {
		n, rerr := body.Read(buf)
		if n > 0 {
			if d.BytesDone+int64(n) > maxFile { // the announced size proves nothing
				f.Close()
				return "", s.tooLarge(d, maxFile)
			}
			if !sniffed && have == 0 {
				sniffed = true
				if strings.HasPrefix(http.DetectContentType(buf[:n]), "text/html") {
					f.Close()
					_ = os.Remove(part)
					return "", jobs.Permanent("not_a_file", say("Le lien renvoie une page web, pas un fichier."))
				}
			}
			if _, err := out.Write(buf[:n]); err != nil {
				f.Close()
				return "", err // disk full and the like: retried, then failed with the message
			}
			d.BytesDone += int64(n)
			if pre != nil {
				pre.g.add(n)
			} else if !looked && d.BytesTotal != nil && d.BytesDone >= 8 {
				looked = true
				var head [8]byte
				if hf, err := os.Open(part); err == nil {
					_, _ = hf.ReadAt(head[:], 0)
					hf.Close()
				}
				if kind := s.earlyKind(head[:]); kind != "" {
					pre = s.startEarly(ctx, *d, part, kind, d.BytesDone, *d.BytesTotal)
					s.earlies.Store(d.ID, pre)
				}
			}
			if body == resp.Body { // several connections wait on their own
				s.holdBack(ctx, d.ID, n)
			}
		}
		if since := time.Since(last); since >= time.Second || rerr != nil {
			now := received()
			d.RateBps = int64(float64(now-lastBytes) / since.Seconds())
			last, lastBytes, d.UpdatedAt = time.Now(), now, s.now()
			meter.saw(ctx, now)
			if err := s.save(ctx, *d); err != nil {
				f.Close()
				return "", err
			}
			if d.BytesTotal != nil && *d.BytesTotal > 0 {
				base := 0.0
				if d.Route == "debrid" && isTorrent(d.SourceKind) {
					base = 0.5
				}
				prog(base + (1-base)*float64(d.BytesDone)/float64(*d.BytesTotal))
			}
			if pre == nil {
				s.considerArrival(ctx, d, part, &arr)
			}
			if err := s.checkRoomIn(dir, 0); err != nil {
				f.Close()
				return "", err
			}
			if time.Since(lastRight) >= rightCheckEvery {
				lastRight = time.Now()
				if err := s.checkRight(ctx, *d); err != nil {
					f.Close()
					return "", err
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			return "", &remoteError{rerr}
		}
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if d.BytesTotal != nil && d.BytesDone < *d.BytesTotal {
		return "", say(fmt.Sprintf("Transfert incomplet (%d sur %d octets).", d.BytesDone, *d.BytesTotal))
	}
	whole = true // what was taken out early waits for unpack
	return part, nil
}

// betterName: the name so far would not be imported, the new one would.
func (s *Service) betterName(cur, next string) bool {
	return s.o.IsMedia != nil && !s.o.IsMedia(storage.SafeName(cur)) && s.o.IsMedia(storage.SafeName(next))
}

func dispositionName(h string) string {
	if h == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(h)
	if err != nil {
		return ""
	}
	n := params["filename"]
	if n == "" {
		return ""
	}
	return path.Base(strings.ReplaceAll(n, `\`, "/"))
}

// importFile moves the finished file into the destination library and
// asks a scan of its source.
// settledFile: how old a file must look for the scanner to take it at once.
const settledFile = 10 * time.Minute

func (s *Service) destination(ctx context.Context, d *Download, private bool) (*library.Source, error) {
	src, _, err := s.destinationKind(ctx, d, private)
	return src, err
}

// destinationKind is destination with the library's kind, which says how files are filed.
func (s *Service) destinationKind(ctx context.Context, d *Download, private bool) (*library.Source, library.Kind, error) {
	if private {
		_, src, ok, err := s.o.Libraries.PrivateOf(ctx, d.Owner)
		if err != nil || !ok || src.LibraryID != d.Library {
			return nil, "", err
		}
		return &src, library.Private, nil
	}
	all, err := s.o.Libraries.All(ctx)
	if err != nil {
		return nil, "", err
	}
	for _, l := range all {
		if l.ID != d.Library {
			continue
		}
		for i := range l.Sources {
			if l.Sources[i].State == storage.Online {
				return &l.Sources[i], l.Kind, nil
			}
		}
	}
	return nil, "", nil
}

func (s *Service) importFile(ctx context.Context, d *Download, file string, tags map[string]string) error {
	final, src, err := s.placed(ctx, d, file, arrival{rel: d.Name, tags: tags, count: 1, ask: true})
	if err != nil {
		return err
	}
	return s.finish(ctx, d, final, src)
}

// finish records that a download reached its library, and asks for a scan.
func (s *Service) finish(ctx context.Context, d *Download, final string, src *library.Source) error {
	now := s.now()
	d.State, d.ImportedAs, d.BytesDone, d.UpdatedAt, d.FinishedAt = Completed, final, max(d.BytesDone, 0), now, &now
	if d.BytesTotal != nil {
		d.BytesDone = *d.BytesTotal
	}
	if err := s.o.Store.Update(context.WithoutCancel(ctx), *d); err != nil {
		return err
	}
	// A file watched while it arrived keeps its catalogue row, moved here.
	s.arrivalArrived(ctx, *d, src.Root, final)
	s.publish(*d)
	if s.o.Scan != nil {
		if err := s.o.Scan(context.WithoutCancel(ctx), *src); err != nil {
			s.log.WarnContext(ctx, "scan after download", slog.Any("error", err))
		}
	}
	return nil
}

// placed imports a download's one file; a.rel is the path it arrived with,
// which says where it is filed.
func (s *Service) placed(ctx context.Context, d *Download, file string, a arrival) (string, *library.Source, error) {
	name := storage.SafeName(d.Name)
	if name == "" {
		name = d.ID.String()
	}
	if s.o.IsMedia != nil && !s.o.IsMedia(name) {
		return "", nil, jobs.Permanent("not_media", say(fmt.Sprintf("« %s » n’est pas un fichier vidéo ou audio reconnu : il reste dans le dossier d’arrivée.", name)))
	}
	if err := checkChoice(d, []string{a.rel}); err != nil {
		return "", nil, err
	}
	return s.place(ctx, d, file, name, a)
}

// place moves one file into the library under a given name, within its limits.
func (s *Service) place(ctx context.Context, d *Download, file, name string, a arrival) (string, *library.Source, error) {
	if d.DestinationAuto {
		lib, err := s.libraryFor(ctx, d, a.rel)
		if err != nil {
			return "", nil, err
		}
		d.Library = lib
	}
	d.State, d.RateBps, d.UpdatedAt = Importing, 0, s.now()
	if err := s.save(ctx, *d); err != nil {
		return "", nil, err
	}
	private, err := s.isPrivate(ctx, d.Library)
	if err != nil {
		return "", nil, err
	}
	src, kind, err := s.destinationKind(ctx, d, private)
	if err != nil {
		return "", nil, err
	}
	if src == nil {
		return "", nil, say("Aucun dossier de la bibliothèque n’est en ligne.")
	}
	if private {
		// Others may have filled the space since the download began.
		limit, err := s.sizeLimit(ctx, d)
		if err != nil {
			return "", nil, err
		}
		st, err := os.Stat(file)
		if err != nil {
			return "", nil, err
		}
		if st.Size() > limit {
			return "", nil, s.tooLarge(d, limit)
		}
	}
	folder := folderFor(src.Root, kind, a.rel)
	if kind == library.Music {
		if folder, err = s.musicFolder(ctx, d, src.Root, a); err != nil {
			return "", nil, err
		}
	}
	if a.once {
		if rel, where, ok := s.sameSong(ctx, d.Library, src, folder, name, file, a.tags); ok {
			_ = os.Remove(file)
			s.log.InfoContext(ctx, "download: song already in the library", slog.String("file", rel))
			return rel, where, nil
		}
	}
	final, err := storage.ImportInto(src.Root, folder, file, name)
	if err != nil {
		return "", nil, err
	}
	if dir := filepath.Dir(file); filepath.Base(dir) == stagingDir {
		_ = os.Remove(dir) // only once empty: other downloads may be using it
	}
	if d.TMDB > 0 {
		s.writeNFO(src.Root, kind, final, d.TMDB)
	}
	// Moved in whole, not being written: the scan need not wait for it.
	past := s.now().Add(-settledFile)
	_ = os.Chtimes(filepath.Join(src.Root, final), past, past)
	return final, src, nil
}

// holdBack waits until n more bytes fit: under the module's own cap, and beside
// what is being watched (ADR 0068). The download that brings the film watched
// is not slowed for it.
func (s *Service) holdBack(ctx context.Context, download id.ID, n int) {
	s.limiter.wait(ctx, n)
	if !s.o.Pace.Spares(download) {
		_ = s.o.Pace.Down().Wait(ctx, n)
	}
}

// slowed says whether d is held back now for what is being watched.
func (s *Service) slowed(d Download) bool {
	return d.State == Downloading && d.SourceKind != SourceUpload && d.Route != "client" && !fromYTMusic(d) &&
		s.o.Pace.Down().Slowing() && !s.o.Pace.Spares(d.ID)
}

// limiter spreads a global byte rate over every running download.
type limiter struct {
	mu   sync.Mutex
	rate int64
	next time.Time
}

func (l *limiter) set(rate int64) {
	l.mu.Lock()
	l.rate = rate
	l.mu.Unlock()
}

func (l *limiter) wait(ctx context.Context, n int) {
	l.mu.Lock()
	if l.rate <= 0 {
		l.mu.Unlock()
		return
	}
	now := time.Now()
	if l.next.Before(now) {
		l.next = now
	}
	l.next = l.next.Add(time.Duration(float64(n) / float64(l.rate) * float64(time.Second)))
	d := time.Until(l.next)
	l.mu.Unlock()
	if d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
		}
	}
}
