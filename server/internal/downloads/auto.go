package downloads

import (
	"context"
	"errors"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/id"
)

// The « Automatique » destination (ADR 0036, §1, §1 bis, §2): the server reads
// what each file is and picks a library of that kind among those the owner may
// download to. A file it cannot read stops the download until someone says
// whether it is a film or a series.

type nature int

const (
	natUnknown nature = iota
	natFilm
	natEpisode
	natAudio
)

// natureOf reads a file's nature from the path it arrived with.
func natureOf(rel string) nature {
	rel = strings.ReplaceAll(rel, `\`, "/")
	// The music library's own list: a .tak or a .dff is music here as there.
	if catalog.IsAudio(rel) {
		return natAudio
	}
	if _, ok := naming.ParseEpisode(path.Base(rel)); ok {
		return natEpisode
	}
	if _, ok := naming.ParseEpisode(rel); ok {
		return natEpisode
	}
	// In a set of films, one whose name has no year is a film too: no question for the whole set.
	if naming.ParseMovie(rel).Year > 0 || naming.InFilmSet(rel) {
		return natFilm
	}
	return natUnknown
}

func (n nature) kind() library.Kind {
	switch n {
	case natEpisode:
		return library.Series
	case natAudio:
		return library.Music
	}
	return library.Movies
}

// errNeedsChoice stops a download until its owner says what it is.
var errNeedsChoice = errors.New("downloads: film or series?")

const needsChoiceCode = "needs_choice"

const needsChoiceText = "Film ou série ? ProtoFlix n’a pas su le dire d’après le nom : choisissez, et le téléchargement reprend."

// bonuses tells which of these files are trailers, samples or bonuses: not brought in
// beside the works they come with. Alone, such a file is what was asked for.
func bonuses(rels []string) func(rel string) bool {
	extra := func(rel string) bool {
		rel = strings.ReplaceAll(rel, `\`, "/")
		return !catalog.IsAudio(rel) && naming.IsExtra(rel)
	}
	for _, rel := range rels {
		if !extra(rel) {
			return extra
		}
	}
	return func(string) bool { return false }
}

// checkChoice runs before anything is imported: a download in automatic mode
// with a file nobody can classify waits for a choice, whole.
func checkChoice(d *Download, rels []string) error {
	if !d.DestinationAuto {
		return nil
	}
	for _, rel := range rels {
		if natureOf(rel) == natUnknown {
			return errNeedsChoice
		}
	}
	return nil
}

// pickLibrary returns the oldest library of kind that may take the download,
// any one of them when none has that kind; ok is false when there is none.
func pickLibrary(all []library.Library, kind library.Kind, may func(library.Library) bool) (id.ID, bool) {
	sort.SliceStable(all, func(i, j int) bool { return all[i].CreatedAt.Before(all[j].CreatedAt) })
	var fallback *library.Library
	for i, l := range all {
		if l.Kind == library.Private || l.Kind == library.Books || !may(l) {
			continue
		}
		if l.Kind == kind {
			return l.ID, true
		}
		if fallback == nil {
			fallback = &all[i]
		}
	}
	if fallback != nil {
		return fallback.ID, true
	}
	return id.ID{}, false
}

// libraryFor picks, while a download runs, the library of one of its files.
func (s *Service) libraryFor(ctx context.Context, d *Download, rel string) (id.ID, error) {
	all, err := s.o.Libraries.All(ctx)
	if err != nil {
		return id.ID{}, err
	}
	var failure error
	lib, ok := pickLibrary(all, natureOf(rel).kind(), func(l library.Library) bool {
		if s.o.MayDownload == nil || failure != nil {
			return failure == nil
		}
		yes, err := s.o.MayDownload(context.WithoutCancel(ctx), d.Owner, l.ID)
		if err != nil {
			failure = err
		}
		return yes
	})
	if failure != nil {
		return id.ID{}, failure
	}
	if !ok {
		return id.ID{}, say("Aucune bibliothèque ne peut recevoir ce téléchargement : l’administrateur doit en ouvrir une aux téléchargements.")
	}
	return lib, nil
}

// libraryOf picks for p, when a download is added, the library its name points to.
func (s *Service) libraryOf(ctx context.Context, p identity.Principal, kind library.Kind) (id.ID, error) {
	all, err := s.o.Libraries.List(ctx, p)
	if err != nil {
		return id.ID{}, err
	}
	lib, ok := pickLibrary(all, kind, func(l library.Library) bool { return MayDownloadTo(p, l) })
	if !ok {
		return id.ID{}, errDestination
	}
	return lib, nil
}

var tmdbLink = regexp.MustCompile(`themoviedb\.org/(?:[a-z]{2}(?:-[A-Z]{2})?/)?(?:movie|tv)/(\d{1,10})`)

// parseTMDB reads an id typed by a person: digits, or a themoviedb.org link. Empty: none.
func parseTMDB(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	if m := tmdbLink.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 || n > 9_999_999_999 {
		return 0, invalid("tmdb: un numéro TMDB ou un lien themoviedb.org est attendu")
	}
	return n, nil
}

// Classify answers the question of a download that waits for it: film or
// series. The library is then chosen once, and the download resumes.
// tmdb, optional, is the work's TMDB id or its themoviedb.org link.
func (s *Service) Classify(ctx context.Context, p identity.Principal, downloadID id.ID, kind, tmdb string) (Download, error) {
	d, err := s.mine(ctx, p, downloadID)
	if err != nil {
		return Download{}, err
	}
	tmdbID, err := parseTMDB(tmdb)
	if err != nil {
		return Download{}, err
	}
	var k library.Kind
	switch kind {
	case "movie":
		k = library.Movies
	case "series":
		k = library.Series
	default:
		return Download{}, invalid(`kind: "movie" or "series"`)
	}
	if d.State != Paused || d.ErrCode != needsChoiceCode {
		return d, nil
	}
	if !p.IsAdmin() && !p.Policy.DownloadsAllowed {
		return Download{}, errForbidden
	}
	// The owner's libraries, not the caller's: an administrator answers for them.
	all, err := s.o.Libraries.All(ctx)
	if err != nil {
		return Download{}, err
	}
	var failure error
	lib, ok := pickLibrary(all, k, func(l library.Library) bool {
		if l.Kind != k || failure != nil {
			return false
		}
		if s.o.MayDownload == nil {
			return true
		}
		yes, err := s.o.MayDownload(ctx, d.Owner, l.ID)
		failure = err
		return yes
	})
	if failure != nil {
		return Download{}, failure
	}
	if !ok {
		return Download{}, errDestination
	}
	d.Library, d.DestinationAuto, d.TMDB, d.UpdatedAt = lib, false, tmdbID, s.now()
	if err := s.o.Store.Update(ctx, d); err != nil {
		return Download{}, err
	}
	return s.Resume(ctx, p, downloadID)
}
