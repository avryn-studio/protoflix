package catalog

import (
	"hash/fnv"
	"io/fs"
	"path"
	"slices"
	"strings"
	"unicode"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/storage"
)

// Subtitle files beside a media file (docs/media/naming.md §8). They are
// looked for when asked, not by the scanner: a file added next to a film is
// there at once, without a scan, and nothing is stored.
const (
	// Their stream numbers cannot meet those of a real file. They derive from
	// the name, so that a track keeps its id from one session to the next.
	sidecarBase = 100000
	sidecarSpan = 800000
	maxSidecars = 32
	// SidecarMaxBytes bounds a subtitle file: real ones are far smaller.
	SidecarMaxBytes = 16 << 20
)

var sidecarCodecs = map[string]string{".srt": "subrip", ".ass": "ass", ".ssa": "ssa", ".vtt": "webvtt"}

var sidecarFolders = map[string]bool{"subs": true, "subtitles": true, "sous-titres": true, "st": true}

// Languages in the form the analysis stores them (ISO 639-2/B when tagged so
// by the usual muxers).
var sidecarLanguages = map[string]string{
	"fr": "fre", "fre": "fre", "fra": "fre", "french": "fre", "francais": "fre", "français": "fre", "vf": "fre", "vff": "fre", "vfq": "fre", "vfi": "fre",
	"en": "eng", "eng": "eng", "english": "eng", "anglais": "eng",
	"es": "spa", "spa": "spa", "spanish": "spa", "espagnol": "spa",
	"de": "ger", "ger": "ger", "deu": "ger", "german": "ger", "allemand": "ger",
	"it": "ita", "ita": "ita", "italian": "ita", "italien": "ita",
	"pt": "por", "por": "por", "portuguese": "por", "portugais": "por",
	"nl": "dut", "dut": "dut", "nld": "dut", "dutch": "dut", "néerlandais": "dut",
	"ru": "rus", "rus": "rus", "russian": "rus", "russe": "rus",
	"ja": "jpn", "jpn": "jpn", "japanese": "jpn", "japonais": "jpn",
	"zh": "chi", "chi": "chi", "zho": "chi", "chinese": "chi", "chinois": "chi",
	"ko": "kor", "kor": "kor", "korean": "kor", "coréen": "kor",
	"ar": "ara", "ara": "ara", "arabic": "ara", "arabe": "ara",
	"pl": "pol", "pol": "pol", "polish": "pol",
	"sv": "swe", "swe": "swe", "da": "dan", "dan": "dan", "no": "nor", "nor": "nor", "fi": "fin", "fin": "fin",
	"tr": "tur", "tur": "tur", "el": "gre", "gre": "gre", "ell": "gre", "he": "heb", "heb": "heb",
	"cs": "cze", "cze": "cze", "ces": "cze", "hu": "hun", "hun": "hun", "ro": "rum", "rum": "rum", "ron": "rum",
}

// Sidecar is a subtitle file of a media file, seen as one more track.
type Sidecar struct {
	Stream  ma.Stream
	RelPath string
	// Root is set for a subtitle saved by the server, outside the library: its
	// folder, which RelPath is relative to.
	Root string
	// Translated: made by a language model from another track or from the picture
	// (ADR 0069).
	Translated bool
}

// FindSidecars lists the subtitle files of a media file: "<name>.srt",
// "<name>.fr.forced.srt", beside it or in a Subs folder. All access goes
// through the source's confined root; a problem means no sidecar, never a
// failed playback.
func FindSidecars(root *storage.Root, rel string) []Sidecar {
	dir := path.Dir(rel)
	base := path.Base(rel)
	stem := strings.TrimSuffix(base, path.Ext(base))
	entries, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		return nil
	}
	others := map[string]bool{} // stems of other files: "Film.2.mkv" owns "Film.2.srt"
	for _, e := range entries {
		if n := e.Name(); !e.IsDir() && sidecarCodecs[strings.ToLower(path.Ext(n))] == "" {
			others[strings.ToLower(strings.TrimSuffix(n, path.Ext(n)))] = true
		}
	}
	var out []Sidecar
	used := map[int]bool{}
	add := func(folder string, list []fs.DirEntry) {
		for _, e := range list {
			if len(out) == maxSidecars {
				return
			}
			st, ok := parseSidecar(e.Name(), stem)
			if !ok || e.IsDir() {
				continue
			}
			if st.Language == "" && st.Title != "" && others[strings.ToLower(strings.TrimSuffix(e.Name(), path.Ext(e.Name())))] {
				continue // belongs to another film of this folder
			}
			p := path.Join(folder, e.Name())
			info, err := root.Stat(p) // follows links, inside the root only
			if err != nil || !info.Mode().IsRegular() || info.Size() > SidecarMaxBytes {
				continue
			}
			st.Index = sidecarIndex(strings.ToLower(p), used)
			out = append(out, Sidecar{Stream: st, RelPath: p})
		}
	}
	add(dir, entries)
	for _, e := range entries {
		if e.IsDir() && sidecarFolders[strings.ToLower(e.Name())] {
			folder := path.Join(dir, e.Name())
			if list, err := fs.ReadDir(root.FS(), folder); err == nil {
				add(folder, list)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Sidecar) int { return strings.Compare(a.Stream.Language, b.Stream.Language) })
	return out
}

func sidecarIndex(name string, used map[int]bool) int {
	h := fnv.New32a()
	h.Write([]byte(name))
	i := sidecarBase + int(h.Sum32()%sidecarSpan)
	for used[i] {
		i = sidecarBase + (i-sidecarBase+1)%sidecarSpan
	}
	used[i] = true
	return i
}

// parseSidecar reads "<stem>[.tag…].<ext>". Unknown tags become the title.
func parseSidecar(name, stem string) (ma.Stream, bool) {
	ext := path.Ext(name)
	codec := sidecarCodecs[strings.ToLower(ext)]
	if codec == "" {
		return ma.Stream{}, false
	}
	rest := strings.TrimSuffix(name, ext)
	lower, lowerStem := strings.ToLower(rest), strings.ToLower(stem)
	if !strings.HasPrefix(lower, lowerStem) {
		return ma.Stream{}, false
	}
	tags := lower[len(lowerStem):]
	if tags != "" && tags[0] != '.' {
		return ma.Stream{}, false // "Film 2.srt" is not a subtitle of "Film.mkv"
	}
	st := ma.Stream{Kind: ma.Subtitle, Codec: codec, SubtitleFormat: "text"}
	var unknown []string
	for _, tag := range strings.Split(strings.TrimPrefix(tags, "."), ".") {
		switch tag {
		case "":
		case "forced", "forcé", "force", "forces", "forcés", "foreign":
			st.Forced = true
		case "sdh", "hi", "cc", "hoh", "sme", "malentendants":
			st.HearingImpaired = true
		case "default":
			st.Default = true
		default:
			head, _, _ := strings.Cut(tag, "-") // fr-CA
			if lang := sidecarLanguages[head]; lang != "" && st.Language == "" {
				st.Language = lang
				continue
			}
			unknown = append(unknown, tag)
		}
	}
	st.Title = sidecarTitle(strings.Join(unknown, " "))
	return st, true
}

// sidecarTitle keeps a name from the disk printable and short.
func sidecarTitle(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 64 {
		return string(r[:64])
	}
	return s
}
