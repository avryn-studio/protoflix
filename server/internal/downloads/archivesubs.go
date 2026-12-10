package downloads

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path"
	"strings"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/catalog/naming"
	"protoflix/server/internal/library"
	"protoflix/server/internal/storage"
)

// Subtitle files that come with a video in an archive, a torrent or a drop of
// files (V2, 2026-12-10): a ".srt" beside the film, "Subs/French.srt",
// "Subs/Episode/2_English.srt". They used to be thrown away. They are now
// taken once the videos are in, and put beside their video under its name, where the
// catalog finds them as tracks (catalog.FindSidecars, docs/media/naming.md
// §8): "Film.fr.forced.srt" beside "Film.mkv". Only the formats the catalog
// reads are kept; a ".sup" (PGS on its own) it does not, so it still goes.
const (
	maxArchiveSubtitles     = 64
	maxArchiveSubtitleBytes = 64 << 20 // all of them together
)

// archiveSubtitleExts are the sidecar formats of catalog/sidecar.go.
var archiveSubtitleExts = map[string]bool{".srt": true, ".ass": true, ".ssa": true, ".vtt": true}

// subtitleFolders are the folders the catalog looks into beside a film, and
// that releases put their subtitles in.
var subtitleFolders = map[string]bool{"subs": true, "subtitles": true, "sous-titres": true, "st": true}

// isArchiveSubtitle says whether an archive entry is a subtitle file worth keeping.
func isArchiveSubtitle(e archived) bool {
	return e.regular && !e.encrypted && e.unsupported == "" && isSubtitleFile(e.name, e.size)
}

// placedVideo is a video of the archive now in the library.
type placedVideo struct {
	orig  string // its path in the archive, with slashes
	final string // its path in the library, relative to src's root
	src   *library.Source
}

func stemOf(p string) string {
	b := path.Base(p)
	return strings.TrimSuffix(b, path.Ext(b))
}

// subtitleTarget says which video a subtitle of the archive goes with, and the
// tags its name keeps (".fr.forced"); -1 when none. In order: the video whose
// name it starts with, in the same folder or its Subs folder; the video whose
// name is its folder ("Subs/Episode/2_English.srt"); the archive's only video.
func subtitleTarget(sub string, videos []placedVideo) (int, string) {
	sub = strings.ReplaceAll(sub, `\`, "/")
	dir, stem := path.Dir(sub), stemOf(sub)
	up := path.Dir(dir)
	inSubs := subtitleFolders[strings.ToLower(path.Base(dir))]
	best, tags := -1, ""
	for i, v := range videos {
		vdir, vstem := path.Dir(v.orig), stemOf(v.orig)
		near := dir == vdir || (inSubs && up == vdir)
		if near && len(stem) >= len(vstem) && strings.EqualFold(stem[:len(vstem)], vstem) &&
			(len(stem) == len(vstem) || stem[len(vstem)] == '.') && (best < 0 || len(vstem) > len(stemOf(videos[best].orig))) {
			best, tags = i, stem[len(vstem):]
		}
	}
	if best >= 0 {
		return best, tags
	}
	for i, v := range videos {
		vdir, vstem := path.Dir(v.orig), stemOf(v.orig)
		if strings.EqualFold(path.Base(dir), vstem) && subtitleFolders[strings.ToLower(path.Base(up))] && path.Dir(up) == vdir {
			return i, subtitleTags(stem)
		}
	}
	if len(videos) == 1 {
		return 0, subtitleTags(stem)
	}
	return -1, ""
}

// subtitleTags turns a subtitle's own name into tags the catalog reads:
// "2_English" → ".2.English", which it takes for English.
func subtitleTags(stem string) string {
	f := strings.FieldsFunc(stem, func(r rune) bool { return r == '.' || r == '_' || r == ' ' })
	if len(f) == 0 {
		return ""
	}
	return "." + strings.Join(f, ".")
}

// subtitleFile is a subtitle that came with a download: its path in the
// archive, torrent or drop, and how to get a copy of it in the incoming folder
// that the import may move.
type subtitleFile struct {
	path string
	size uint64
	take func(ctx context.Context) (string, error)
}

// isSubtitleFile says whether a file of a download is a subtitle worth keeping.
func isSubtitleFile(p string, size uint64) bool {
	p = strings.ReplaceAll(p, `\`, "/")
	return size <= catalog.SidecarMaxBytes && archiveSubtitleExts[strings.ToLower(path.Ext(p))] && !naming.IsExtra(p)
}

// unpackSubtitles takes an archive's subtitles out and puts each beside its video.
func (s *Service) unpackSubtitles(ctx context.Context, d *Download, subs []archived, videos []placedVideo) error {
	files := make([]subtitleFile, 0, len(subs))
	for _, e := range subs {
		files = append(files, subtitleFile{path: e.name, size: e.size, take: func(ctx context.Context) (string, error) {
			rc, err := e.open(ctx)
			if err != nil {
				return "", err
			}
			defer rc.Close()
			staged := s.stagePath(ctx, d, arrivedAs(containerName(d.Name), e.name))
			return staged, s.writeOut(ctx, rc, e.size, staged, func(int, bool) error { return nil })
		}})
	}
	return s.placeSubtitles(ctx, files, videos)
}

// placeSubtitles puts each subtitle beside its video, under its name. A
// subtitle is a bonus: one that fails is left, never the download.
func (s *Service) placeSubtitles(ctx context.Context, subs []subtitleFile, videos []placedVideo) error {
	var total uint64
	for n, f := range subs {
		if n == maxArchiveSubtitles {
			return nil
		}
		i, tags := subtitleTarget(f.path, videos)
		if i < 0 {
			continue
		}
		if total += f.size; total > maxArchiveSubtitleBytes {
			return nil
		}
		v := videos[i]
		name := storage.SafeName(stemOf(v.final) + tags + strings.ToLower(path.Ext(f.path)))
		if name == "" {
			continue
		}
		err := s.placeSubtitle(ctx, f, v, name)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			s.log.WarnContext(ctx, "subtitle left out", slog.String("name", path.Base(f.path)), slog.Any("error", err))
		}
	}
	return nil
}

func (s *Service) placeSubtitle(ctx context.Context, f subtitleFile, v placedVideo, name string) error {
	root, err := os.OpenRoot(v.src.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	// Another file has the name (the film came with its own): it stays.
	if _, err := root.Lstat(path.Join(path.Dir(v.final), name)); !errors.Is(err, os.ErrNotExist) {
		return errSubtitleThere
	}
	staged, err := f.take(ctx)
	if staged != "" {
		defer func() { _ = os.Remove(staged) }() // gone once moved; else not left behind
	}
	if err != nil {
		return err
	}
	final, err := storage.ImportInto(v.src.Root, path.Dir(v.final), staged, name)
	if err != nil {
		return err
	}
	if path.Base(final) != name {
		// Taken since the check: under another name it would be no sidecar.
		_ = root.Remove(final)
		return errSubtitleThere
	}
	return nil
}

var errSubtitleThere = errors.New("a file of that name is already beside the video")
