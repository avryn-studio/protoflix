package downloads

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"

	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/library"
	"protoflix/server/internal/storage"
)

// Filing in a library (ADR 0036, §3): a film goes into "Title (Year)/", an
// episode into "Series (Year)/Saison N/". The file keeps its own name: only the
// folders are chosen here. An existing folder for the same title is taken over.

var seasonDir = regexp.MustCompile(`(?i)^(?:saison|season|series|s[ée]rie|livre|book|staffel|temporada|s)[ ._-]*0*(\d{1,3})$`)
var specialsDir = regexp.MustCompile(`(?i)^(?:specials?|sp[ée]ciaux|[ée]pisodes? sp[ée]ciaux|hors[ -]saison)$`)

// arrivedAs is the path a file came with, as the namer reads it: the archive's
// or the torrent's folder, then the file's name.
func arrivedAs(container, rel string) string {
	rel = strings.Trim(strings.ReplaceAll(rel, `\`, "/"), "/")
	if container == "" {
		return rel
	}
	return container + "/" + rel
}

// folderFor says where a file goes in a library of this kind, relative to the
// source's root ("" for the root itself).
func folderFor(root string, kind library.Kind, rel string) string {
	switch kind {
	case library.Series:
		e, ok := naming.ParseEpisode(path.Base(rel)) // the file's own name first: a pack's folder says less
		if !ok {
			if e, ok = naming.ParseEpisode(rel); !ok {
				// Said to be a series, with no number in the name: its title, season 1.
				e = naming.Episode{Series: naming.ParseMovie(rel).Title, Season: 1}
			}
		}
		show := existingFolder(root, "", e.Series, e.SeriesYear)
		if show == "" {
			show = titled(e.Series, e.SeriesYear)
		}
		if show == "" {
			return ""
		}
		return show + "/" + seasonFolder(root, show, e.Season)
	case library.Movies:
		m := naming.ParseFilmOf(rel)
		if strings.TrimSpace(m.Title) == "" {
			return ""
		}
		if f := existingFolder(root, "", m.Title, m.Year); f != "" {
			return f
		}
		return titled(m.Title, m.Year)
	}
	return "" // music, personal, private: at the root, as before
}

func titled(title string, year int) string {
	title = storage.SafeName(strings.TrimSpace(title))
	if title == "" {
		return ""
	}
	if year > 0 {
		return fmt.Sprintf("%s (%d)", title, year)
	}
	return title
}

// existingFolder finds a folder of dir (relative to root) that names the same
// title: same catalogue key, and the same year when both have one.
func existingFolder(root, dir, title string, year int) string {
	key := naming.Key(title)
	if key == "" {
		return ""
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return ""
	}
	defer r.Close()
	if dir == "" {
		dir = "."
	}
	f, err := r.Open(dir)
	if err != nil {
		return ""
	}
	defer f.Close()
	entries, err := f.ReadDir(-1)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		m := naming.ParseMovie(e.Name() + ".mkv")
		if naming.Key(m.Title) == key && (year == 0 || m.Year == 0 || m.Year == year) {
			return e.Name()
		}
	}
	return ""
}

// seasonFolder takes the series' folder for that season when there is one
// ("Season 02", "Saison 2"…), else names a new one like the libraries of this
// server ("Saison 2", "Spéciaux").
func seasonFolder(root, show string, season int) string {
	if r, err := os.OpenRoot(root); err == nil {
		defer r.Close()
		if f, err := r.Open(show); err == nil {
			entries, _ := f.ReadDir(-1)
			f.Close()
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				if m := seasonDir.FindStringSubmatch(e.Name()); m != nil {
					if n, _ := strconv.Atoi(m[1]); n == season {
						return e.Name()
					}
				} else if season == 0 && specialsDir.MatchString(e.Name()) {
					return e.Name()
				}
			}
		}
	}
	if season == 0 {
		return "Spéciaux"
	}
	return "Saison " + strconv.Itoa(season)
}

// writeNFO leaves the TMDB id an owner gave beside what was imported, as the
// one-line NFO the catalogue reads (docs/media/naming.md, §5): the film's own
// <name>.nfo, or the series' tvshow.nfo. An NFO already there is kept.
func (s *Service) writeNFO(root string, kind library.Kind, final string, tmdb int64) {
	var at, link string
	switch dir := path.Dir(final); kind {
	case library.Movies:
		at, link = strings.TrimSuffix(final, path.Ext(final))+".nfo", fmt.Sprintf("https://www.themoviedb.org/movie/%d", tmdb)
	case library.Series:
		if dir == "." {
			return
		}
		show, _, _ := strings.Cut(dir, "/")
		at, link = show+"/tvshow.nfo", fmt.Sprintf("https://www.themoviedb.org/tv/%d", tmdb)
	default:
		return
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return
	}
	defer r.Close()
	f, err := r.OpenFile(at, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if !errors.Is(err, os.ErrExist) {
			s.log.Warn("nfo not written", slog.Any("error", err))
		}
		return
	}
	_, werr := f.WriteString(link + "\n")
	if cerr := f.Close(); werr != nil || cerr != nil {
		s.log.Warn("nfo not written", slog.Any("error", errors.Join(werr, cerr)))
	}
}

// containerName is the folder a download's own name stands for: an archive's
// or a torrent's name without its extension, nor the sharing site's name
// ("Lova-Wawacity.top.rar" → "Lova").
func containerName(name string) string {
	name = strings.TrimSpace(name)
	switch strings.ToLower(path.Ext(name)) {
	case ".zip", ".rar", ".7z", ".torrent":
		name = strings.TrimSuffix(name, path.Ext(name))
	}
	if clean := stripSite(name); clean != "" {
		name = clean
	}
	return storage.SafeName(name)
}
