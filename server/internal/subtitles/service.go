package subtitles

import (
	"context"
	"encoding/binary"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// ModuleID is the subtitle module. Another program cannot take this name: its
// identifier starts with "x.".
const ModuleID = "subtitles.opensubtitles"

// Catalog is what the service asks of the catalogue.
type Catalog interface {
	SubtitleTarget(ctx context.Context, p identity.Principal, itemID id.ID, versionID *id.ID) (catalog.SubtitleTarget, error)
}

// Service searches and saves subtitles for what can be played.
type Service struct {
	Store   *Store
	catalog Catalog

	mu       sync.RWMutex
	provider Provider
	owner    *Module
}

// NewService returns a service over a store.
func NewService(store *Store) *Service { return &Service{Store: store} }

// SetCatalog gives the catalogue, once it exists.
func (s *Service) SetCatalog(c Catalog) { s.catalog = c }

var (
	errNoModule  = &Error{Code: "subtitles_unavailable", Status: 409, Msg: "no subtitle module is enabled"}
	errForbidden = &Error{Code: "forbidden", Status: 403, Msg: "adding subtitles is for administrators and accounts allowed to download"}
)

// May says who may search and save: they add a track that every viewer sees.
func May(p identity.Principal) bool { return p.IsAdmin() || p.Policy.DownloadsAllowed }

func (s *Service) current() (Provider, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.provider == nil {
		return nil, errNoModule
	}
	return s.provider, nil
}

// Search asks the module for subtitles of an item, in the given languages (two
// letters). The file's own hash goes along: it finds the exact release.
func (s *Service) Search(ctx context.Context, p identity.Principal, itemID id.ID, versionID *id.ID, languages []string) (Answer, error) {
	if !May(p) {
		return Answer{}, errForbidden
	}
	provider, err := s.current()
	if err != nil {
		return Answer{}, err
	}
	t, err := s.catalog.SubtitleTarget(ctx, p, itemID, versionID)
	if err != nil {
		return Answer{}, err
	}
	q := Query{Kind: "movie", Title: t.Title, Languages: cleanLanguages(languages), FileName: path.Base(t.Playable.RelPath)}
	if len(q.Languages) == 0 {
		return Answer{}, &Error{Code: "validation_failed", Status: 422, Msg: "languages: one or more two-letter codes"}
	}
	if t.Year != nil {
		q.Year = *t.Year
	}
	q.IMDbID, q.TMDbID = t.IDs["imdb"], t.IDs["tmdb"]
	if t.Kind == catalog.Episode {
		q.Kind, q.Title = "episode", t.SeriesTitle
		q.ParentIMDbID, q.ParentTMDbID = t.SeriesIDs["imdb"], t.SeriesIDs["tmdb"]
		if t.Season != nil {
			q.Season = *t.Season
		}
		if t.Episode != nil {
			q.Episode = *t.Episode
		}
	}
	if h, err := movieHash(t.Playable.SourceRoot, t.Playable.RelPath); err == nil {
		q.MovieHash = h
	}
	a, err := provider.Search(ctx, q)
	if err != nil {
		return Answer{}, err
	}
	kept := s.Store.Origins(t.VersionFileID)
	for i := range a.Results {
		a.Results[i].Saved = kept[origin(a.Results[i].ID)]
	}
	return a, nil
}

// origin names a result of the module, as kept beside a saved subtitle.
func origin(resultID string) string { return ModuleID + ":" + resultID }

// Added is a track just saved, with what the service still allows today.
type Added struct {
	catalog.TrackSummary
	Quota *Quota `json:"quota,omitempty"`
}

// Save fetches a subtitle found by Search and keeps it for the version's file.
func (s *Service) Save(ctx context.Context, p identity.Principal, itemID id.ID, versionID *id.ID, resultID, language string, hearingImpaired bool) (Added, error) {
	if !May(p) {
		return Added{}, errForbidden
	}
	provider, err := s.current()
	if err != nil {
		return Added{}, err
	}
	lang := catalog.LanguageCode(language)
	if lang == "" || resultID == "" || len(resultID) > maxID {
		return Added{}, &Error{Code: "validation_failed", Status: 422, Msg: "result_id and a known language are required"}
	}
	t, err := s.catalog.SubtitleTarget(ctx, p, itemID, versionID)
	if err != nil {
		return Added{}, err
	}
	// Before fetching: the service counts every download, even one thrown away.
	if s.Store.Origins(t.VersionFileID)[origin(resultID)] {
		return Added{}, errDuplicate
	}
	f, err := provider.Fetch(ctx, resultID)
	if err != nil {
		return Added{}, err
	}
	sc, err := s.Store.Save(t.VersionFileID, lang, hearingImpaired, f.Data, origin(resultID))
	if err != nil {
		return Added{}, err
	}
	st := sc.Stream
	return Added{TrackSummary: catalog.TrackSummary{ID: catalog.TrackID(st), Kind: string(st.Kind), Language: st.Language, Label: st.Title, Codec: st.Codec,
		SubtitleFormat: st.SubtitleFormat, External: true, Saved: true, HearingImpaired: st.HearingImpaired}, Quota: f.Quota}, nil
}

// Remove deletes a saved subtitle, by its track id ("s900123").
func (s *Service) Remove(ctx context.Context, p identity.Principal, itemID id.ID, versionID *id.ID, trackID string) error {
	if !May(p) {
		return errForbidden
	}
	t, err := s.catalog.SubtitleTarget(ctx, p, itemID, versionID)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(strings.TrimPrefix(trackID, "s"))
	if err != nil || !strings.HasPrefix(trackID, "s") {
		return errNotSaved
	}
	return s.Store.Remove(t.VersionFileID, n)
}

// Two letters, or with a region as the service writes some ("pt-br").
var languagePattern = regexp.MustCompile(`^[a-z]{2}(-[a-z]{2})?$`)

func cleanLanguages(in []string) []string {
	var out []string
	for _, l := range in {
		l = strings.ToLower(strings.TrimSpace(l))
		if languagePattern.MatchString(l) && !slices.Contains(out, l) && len(out) < 5 {
			out = append(out, l)
		}
	}
	slices.Sort(out)
	return out
}

// movieHash is OpenSubtitles' file hash: the size plus the 64-bit little-endian
// words of the first and last 64 KiB. Read through the source's confined root.
func movieHash(rootPath, rel string) (string, error) {
	const chunk = 64 << 10
	root, err := storage.OpenRoot(rootPath)
	if err != nil {
		return "", err
	}
	defer root.Close()
	f, err := root.Open(rel)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	size := info.Size()
	if size < chunk {
		return "", fmt.Errorf("subtitles: file too small for a hash")
	}
	buf := make([]byte, chunk)
	sum := uint64(size)
	for _, at := range []int64{0, size - chunk} {
		if _, err := f.ReadAt(buf, at); err != nil {
			return "", err
		}
		for i := 0; i < chunk; i += 8 {
			sum += binary.LittleEndian.Uint64(buf[i:])
		}
	}
	return fmt.Sprintf("%016x", sum), nil
}

// Program is the subtitle program, installed from the repository.
type Program interface {
	modules.Module
	modules.Purger
	Close()
	Call(ctx context.Context, method string, params, result any) error
}

// Module sits around the program in the catalogue of modules.
type Module struct {
	Program
	S *Service
}

// Notices of the program, when it has some.
func (m *Module) Notices() []modules.Notice {
	if n, ok := m.Program.(modules.Noticer); ok {
		return n.Notices()
	}
	return nil
}

// Configure starts or stops the program, and offers it to searches.
func (m *Module) Configure(ctx context.Context, enabled bool, settings map[string]any) {
	m.Program.Configure(ctx, enabled, settings)
	m.S.mu.Lock()
	defer m.S.mu.Unlock()
	m.S.provider, m.S.owner = nil, nil
	if enabled {
		m.S.provider, m.S.owner = Remote{Call: m.Program.Call}, m
	}
}

// Close ends the program.
func (m *Module) Close() {
	m.Program.Close()
	m.detach()
}

// Purge removes the program's data. Saved subtitles stay: they belong to the files.
func (m *Module) Purge(ctx context.Context) error {
	if err := m.Program.Purge(ctx); err != nil {
		return err
	}
	m.detach()
	return nil
}

func (m *Module) detach() {
	m.S.mu.Lock()
	defer m.S.mu.Unlock()
	if m.S.owner == m {
		m.S.provider, m.S.owner = nil, nil
	}
}
