package downloads

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/indexsearch"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/transfer"
)

// The modules with a place in this service (ADR 0024). Another program cannot take
// these names: its identifier starts with "x.".
const (
	QBittorrentModuleID  = "client.qbittorrent"
	TransmissionModuleID = "client.transmission"
	SearchModuleID       = "search.torznab"
)

// IsClientModule says whether an installed module is a download client.
func IsClientModule(id string) bool { return id == QBittorrentModuleID || id == TransmissionModuleID }

// attachedClient is a client whose program runs, and the folder that holds its files.
type attachedClient struct {
	id       string
	owner    *ClientModule
	provider transfer.Provider
	folder   string
}

// ClientModule sits around a client's program in the catalogue: the folder is the
// administrator's, read by the server. The program never names a place on this disk.
type ClientModule struct {
	DebridProgram
	S *Service
}

// Notices of the program, when it has some.
func (m *ClientModule) Notices() []modules.Notice { return programNotices(m.DebridProgram) }

func programNotices(p DebridProgram) []modules.Notice {
	if n, ok := p.(modules.Noticer); ok {
		return n.Notices()
	}
	return nil
}

// Configure starts or stops the program, and routes magnets to it.
func (m *ClientModule) Configure(ctx context.Context, enabled bool, settings map[string]any) {
	m.DebridProgram.Configure(ctx, enabled, settings)
	id := m.Manifest().ID
	m.S.mu.Lock()
	defer m.S.mu.Unlock()
	if m.S.clients == nil {
		m.S.clients = map[string]attachedClient{}
	}
	if !enabled {
		delete(m.S.clients, id)
		return
	}
	folder, _ := settings["local_folder"].(string)
	address, _ := settings["url"].(string)
	// Incomplete, it would take magnets it cannot bring back, ahead of a client that can.
	delete(m.S.clients, id)
	if folder = strings.TrimSpace(folder); folder != "" && strings.TrimSpace(address) != "" {
		m.S.clients[id] = attachedClient{id: id, owner: m, provider: transfer.Remote{Call: m.DebridProgram.Call}, folder: folder}
	}
}

// Check asks the program, then looks at the folder: without it nothing can come in.
// Only the settings can be wrong here, which is no reason to go back on an update.
func (m *ClientModule) Check(ctx context.Context) error {
	if err := m.DebridProgram.Check(ctx); err != nil {
		return err
	}
	m.S.mu.RLock()
	c, ok := m.S.clients[m.Manifest().ID]
	m.S.mu.RUnlock()
	if !ok {
		return nil
	}
	root, err := os.OpenRoot(c.folder)
	if err != nil {
		return modules.SetupNeeded("Ce serveur ne peut pas lire le dossier des téléchargements.")
	}
	root.Close()
	return nil
}

// Close ends the program: nothing may be routed to it any more.
func (m *ClientModule) Close() {
	m.DebridProgram.Close()
	m.detach()
}

// Purge removes the program's data.
func (m *ClientModule) Purge(ctx context.Context) error {
	if err := m.DebridProgram.Purge(ctx); err != nil {
		return err
	}
	m.detach()
	return nil
}

// detach does nothing once another version has taken over.
func (m *ClientModule) detach() {
	id := m.Manifest().ID
	m.S.mu.Lock()
	defer m.S.mu.Unlock()
	if m.S.clients[id].owner == m {
		delete(m.S.clients, id)
	}
}

// client returns the client to use: qBittorrent before Transmission, if there are both.
func (s *Service) client() (attachedClient, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.enabled {
		return attachedClient{}, false
	}
	for _, id := range []string{QBittorrentModuleID, TransmissionModuleID} {
		if c, ok := s.clients[id]; ok {
			return c, true
		}
	}
	return attachedClient{}, false
}

// holding returns the client that was given a download. Another one turned on since
// knows nothing of it.
func (s *Service) holding(d *Download) (attachedClient, bool) {
	id, _, found := strings.Cut(d.RemoteRef, refSeparator)
	if !found {
		return s.client()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.clients[id]
	return c, ok && s.enabled
}

const (
	refSeparator = "|"
	// missTolerance: a client may take a moment to list what it was given, then
	// the torrent is given again once, then it is gone (10 s between looks).
	missTolerance = 3
)

// runClient hands a magnet to the client, waits, and brings what it holds.
func (s *Service) runClient(ctx context.Context, d *Download, prog jobs.Progress) error {
	c, ok := s.holding(d)
	if !ok {
		return jobs.Permanent("client_unavailable", say("Le client de téléchargement n’est pas activé."))
	}
	st, err := s.waitClient(ctx, c, d, prog)
	if err != nil {
		if transfer.CodeOf(err) == transfer.CodeRefused {
			return jobs.Permanent(transfer.CodeRefused, err)
		}
		return err
	}
	if err := s.checkRight(ctx, *d); err != nil {
		return err
	}
	return s.bringFiles(ctx, c, d, st)
}

func (s *Service) addToClient(ctx context.Context, c attachedClient, d *Download) (string, error) {
	st, err := c.provider.Add(ctx, d.Source)
	if err != nil {
		return "", err
	}
	if st.Ref == "" {
		return "", &transfer.Error{Code: transfer.CodeUnavailable, Msg: "Le client n’a pas donné de référence."}
	}
	return st.Ref, nil
}

func (s *Service) waitClient(ctx context.Context, c attachedClient, d *Download, prog jobs.Progress) (transfer.Status, error) {
	if d.RemoteRef == "" {
		ref, err := s.addToClient(ctx, c, d)
		if err != nil {
			return transfer.Status{}, err
		}
		d.RemoteRef = c.id + refSeparator + ref
	}
	_, ref, _ := strings.Cut(d.RemoteRef, refSeparator)
	d.State, d.ErrCode, d.ErrMsg, d.UpdatedAt = Caching, "", "", s.now()
	if err := s.save(ctx, *d); err != nil {
		return transfer.Status{}, err
	}
	tick := time.NewTicker(s.clientEvery())
	defer tick.Stop()
	misses, gaveAgain := 0, false
	lastRight := time.Now()
	for {
		st, err := c.provider.Status(ctx, ref)
		if err != nil {
			return transfer.Status{}, err
		}
		if st.Missing {
			misses++
			if misses >= missTolerance {
				if gaveAgain {
					return transfer.Status{}, &transfer.Error{Code: transfer.CodeRefused, Msg: "Le client n’a plus ce torrent, ou ne l’a pas accepté."}
				}
				gaveAgain, misses = true, 0
				if _, err := s.addToClient(ctx, c, d); err != nil {
					return transfer.Status{}, err
				}
			}
		} else {
			misses = 0
			r := st.Ratio
			d.CachedRatio, d.RateBps, d.UpdatedAt = &r, st.Rate, s.now()
			if d.Name == "" && st.Name != "" {
				d.Name = trimName(st.Name)
			}
			if st.Size > 0 {
				d.BytesTotal = &st.Size
			}
			if err := s.save(ctx, *d); err != nil {
				return transfer.Status{}, err
			}
			prog(r * 0.8)
			if st.Done {
				return st, nil
			}
		}
		if time.Since(lastRight) >= rightCheckEvery {
			lastRight = time.Now()
			if err := s.checkRight(ctx, *d); err != nil {
				return transfer.Status{}, err
			}
		}
		select {
		case <-ctx.Done():
			return transfer.Status{}, ctx.Err()
		case <-tick.C:
		}
	}
}

// bringFiles copies what the client finished into the library, each file through
// the same checks as a download. The client keeps its own: it may still be sharing.
// The folder is opened as a root: a path from the program cannot leave it, and a link
// inside it is not followed out.
func (s *Service) bringFiles(ctx context.Context, c attachedClient, d *Download, st transfer.Status) (err error) {
	root, err := os.OpenRoot(c.folder)
	if err != nil {
		return say("Ce serveur ne peut pas lire le dossier des téléchargements du client.")
	}
	defer root.Close()
	sizes := map[string]int64{}
	var names []string
	var subs []subtitleFile
	for _, f := range st.Files {
		if f.Size >= 0 && isSubtitleFile(f.Path, uint64(f.Size)) && !slices.ContainsFunc(subs, func(x subtitleFile) bool { return x.path == f.Path }) {
			subs = append(subs, subtitleFile{path: f.Path, size: uint64(f.Size), take: func(ctx context.Context) (string, error) {
				return s.copyFromClient(ctx, root, d, f.Path, f.Size)
			}})
		}
		if _, seen := sizes[f.Path]; !seen && (s.o.IsMedia == nil || s.o.IsMedia(path.Base(f.Path))) {
			names = append(names, f.Path)
			sizes[f.Path] = f.Size
		}
	}
	slices.Sort(names)
	if len(names) == 0 {
		return jobs.Permanent("not_media", say("Ce torrent ne contient aucun fichier vidéo ou audio reconnu : il reste dans le client."))
	}
	if err := checkChoice(d, names[min(d.ImportDone, len(names)):]); err != nil {
		return err
	}
	var src *library.Source
	// What came in before a failure is in the library: it must be seen there.
	defer func() {
		if err != nil && src != nil && s.o.Scan != nil {
			if serr := s.o.Scan(context.WithoutCancel(ctx), *src); serr != nil {
				s.log.WarnContext(ctx, "scan after download", slog.Any("error", serr))
			}
		}
	}()
	d.BytesDone = 0
	for i, name := range names {
		if i < d.ImportDone {
			d.BytesDone += sizes[name]
		}
	}
	var videos []placedVideo // those in this time: a resumed one's earlier ones are not known
	for i := d.ImportDone; i < len(names); i++ {
		file, err := s.copyFromClient(ctx, root, d, names[i], sizes[names[i]])
		if err != nil {
			return err
		}
		tags, err := s.checkMedia(ctx, file)
		if err != nil {
			return err
		}
		name := storage.SafeName(path.Base(names[i]))
		if name == "" {
			return jobs.Permanent("not_media", say("Un fichier de ce torrent porte un nom inutilisable."))
		}
		// The client keeps its copy: a question costs one file copied again.
		final, placed, err := s.place(ctx, d, file, name, arrival{rel: arrivedAs("", names[i]), tags: tags, count: audioCount(names), ask: true})
		if err != nil {
			return err
		}
		src = placed
		if natureOf(names[i]) != natAudio {
			videos = append(videos, placedVideo{orig: names[i], final: final, src: placed})
		}
		d.ImportDone, d.ImportedAs, d.UpdatedAt = i+1, final, s.now()
		if err := s.o.Store.Update(context.WithoutCancel(ctx), *d); err != nil {
			return err
		}
		s.publish(*d)
	}
	if len(videos) > 0 {
		if err := s.placeSubtitles(ctx, subs, videos); err != nil {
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
	return s.finish(ctx, d, d.ImportedAs, src)
}

// copyFromClient brings one file to the incoming folder, under the same watch as a
// download: pause, room, rights. A file that is not whole does not go further.
func (s *Service) copyFromClient(ctx context.Context, root *os.Root, d *Download, name string, announced int64) (string, error) {
	info, err := root.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", jobs.Permanent("client_file_missing", say("Le client annonce un fichier absent de ce dossier : vérifiez le réglage du dossier."))
	case err != nil:
		// Outside the folder, or unreadable: the same answer, and no more detail.
		return "", jobs.Permanent("client_file_refused", say("Un fichier annoncé par le client n’a pas pu être lu dans le dossier réglé."))
	case !info.Mode().IsRegular():
		return "", jobs.Permanent("client_file_refused", say("Un fichier annoncé par le client n’est pas un fichier ordinaire."))
	case announced > 0 && info.Size() != announced:
		return "", say("Le client n’a pas fini d’écrire ce fichier : nouvel essai bientôt.")
	}
	limit, err := s.sizeLimit(ctx, d)
	if err != nil {
		return "", err
	}
	if info.Size() > limit {
		return "", s.tooLarge(d, limit)
	}
	if err := s.checkRoom(info.Size()); err != nil {
		return "", err
	}
	in, err := root.Open(name)
	if err != nil {
		return "", jobs.Permanent("client_file_refused", say("Un fichier annoncé par le client n’a pas pu être lu dans le dossier réglé."))
	}
	defer in.Close()
	if err := os.MkdirAll(s.o.Incoming, 0o750); err != nil {
		return "", err
	}
	part := s.partPath(d.ID)
	out, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o640)
	if err != nil {
		return "", err
	}
	d.State, d.UpdatedAt = Downloading, s.now()
	if err := s.save(ctx, *d); err != nil {
		out.Close()
		return "", err
	}
	buf := make([]byte, 256<<10)
	copied := int64(0)
	last, lastBytes, lastRight := time.Now(), d.BytesDone, time.Now()
	// One byte more than announced: a file still growing shows, and stops here.
	reader := io.LimitReader(in, info.Size()+1)
	for {
		if err := ctx.Err(); err != nil {
			out.Close()
			return "", err
		}
		n, rerr := reader.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				out.Close()
				return "", err
			}
			copied += int64(n)
			d.BytesDone += int64(n)
		}
		if since := time.Since(last); since >= time.Second || rerr != nil {
			d.RateBps = int64(float64(d.BytesDone-lastBytes) / max(since.Seconds(), 0.001))
			last, lastBytes, d.UpdatedAt = time.Now(), d.BytesDone, s.now()
			if err := s.save(ctx, *d); err != nil {
				out.Close()
				return "", err
			}
			if err := s.checkRoom(0); err != nil {
				out.Close()
				return "", err
			}
			if time.Since(lastRight) >= rightCheckEvery {
				lastRight = time.Now()
				if err := s.checkRight(ctx, *d); err != nil {
					out.Close()
					return "", err
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			return "", rerr
		}
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return "", err
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	if copied != info.Size() {
		_ = os.Remove(part)
		return "", say("Le client n’a pas fini d’écrire ce fichier : nouvel essai bientôt.")
	}
	return part, nil
}

// SearchModule sits around the search program in the catalogue.
type SearchModule struct {
	DebridProgram
	S *Service
}

// Notices of the program, when it has some.
func (m *SearchModule) Notices() []modules.Notice { return programNotices(m.DebridProgram) }

// Configure starts or stops the program, and opens the search to it.
func (m *SearchModule) Configure(ctx context.Context, enabled bool, settings map[string]any) {
	m.DebridProgram.Configure(ctx, enabled, settings)
	m.S.mu.Lock()
	defer m.S.mu.Unlock()
	m.S.searchOwner, m.S.searcher = nil, nil
	if enabled {
		m.S.searchOwner, m.S.searcher = m, indexsearch.Remote{Call: m.DebridProgram.Call}
	}
}

// Close ends the program.
func (m *SearchModule) Close() {
	m.DebridProgram.Close()
	m.detach()
}

// Purge removes the program's data.
func (m *SearchModule) Purge(ctx context.Context) error {
	if err := m.DebridProgram.Purge(ctx); err != nil {
		return err
	}
	m.detach()
	return nil
}

func (m *SearchModule) detach() {
	m.S.mu.Lock()
	defer m.S.mu.Unlock()
	if m.S.searchOwner == m {
		m.S.searchOwner, m.S.searcher = nil, nil
	}
}

var (
	errNoSearch = &Error{"search_unavailable", 409, "no search module is enabled"}
	errSearch   = &Error{"search_failed", 502, "the search module did not answer"}
)

// Search asks the indexers the administrator added. Whoever may add a download may
// search; the terms go to those indexers and are kept nowhere here.
func (s *Service) Search(ctx context.Context, p identity.Principal, query string) (indexsearch.Answer, error) {
	if !s.isEnabled() {
		return indexsearch.Answer{}, errDisabled
	}
	if !p.IsAdmin() && !p.Policy.DownloadsAllowed {
		return indexsearch.Answer{}, errForbidden
	}
	query = strings.TrimSpace(query)
	if query == "" || len(query) > indexsearch.MaxQuery {
		return indexsearch.Answer{}, invalid("query: 1 to 200 characters")
	}
	s.mu.RLock()
	searcher := s.searcher
	s.mu.RUnlock()
	if searcher == nil {
		return indexsearch.Answer{}, errNoSearch
	}
	a, err := searcher.Query(ctx, query)
	if err != nil {
		if ctx.Err() != nil {
			return indexsearch.Answer{}, ctx.Err()
		}
		return indexsearch.Answer{}, errSearch
	}
	return a, nil
}
