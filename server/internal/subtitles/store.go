package subtitles

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"protoflix/server/internal/catalog"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
)

// Saved subtitles: DATA_DIR/subtitles/<file id>/<n>.<lang>[.sdh].srt,
// or <n>.<lang>.ai[.forced].vtt for one a model translated (ADR 0069). The name
// says all there is to know; nothing else is stored.
const (
	maxPerFile = 32
	// Stream numbers of saved tracks, past those of files beside a film.
	savedBase = 900000
	savedSpan = 90000
)

var savedName = regexp.MustCompile(`^([0-9]{1,4})\.([a-z]{3})(\.sdh)?(\.ai)?(\.forced)?\.(srt|vtt)$`)

var languageCode = regexp.MustCompile(`^[a-z]{3}$`)

// Store keeps saved subtitles. It is safe for concurrent use.
type Store struct {
	dir string
	mu  sync.Mutex
}

// NewStore opens the folder, creating it when needed.
func NewStore(dir string) *Store { return &Store{dir: dir} }

func (s *Store) fileDir(fileID id.ID) string { return filepath.Join(s.dir, fileID.String()) }

// Saved lists the subtitles saved for a file, as sidecars. A problem means none.
func (s *Store) Saved(fileID id.ID) []catalog.Sidecar {
	dir := s.fileDir(fileID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []catalog.Sidecar
	used := map[int]bool{}
	for _, e := range entries {
		m := savedName.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		codec := "subrip"
		if m[6] == "vtt" {
			codec = "webvtt"
		}
		st := ma.Stream{Kind: ma.Subtitle, Codec: codec, SubtitleFormat: "text", Language: m[2], Title: "OpenSubtitles",
			HearingImpaired: m[3] != "", Forced: m[5] != "", Index: index(e.Name(), used)}
		if m[4] != "" {
			st.Title = translatedTitle(m[2])
		}
		out = append(out, catalog.Sidecar{Stream: st, RelPath: e.Name(), Root: dir, Translated: m[4] != ""})
		if len(out) == maxPerFile {
			break
		}
	}
	slices.SortStableFunc(out, func(a, b catalog.Sidecar) int { return strings.Compare(a.Stream.Language, b.Stream.Language) })
	return out
}

// translatedTitle names a track a model made, for who reads its language.
func translatedTitle(language string) string {
	if language == "fre" {
		return "Traduit par IA"
	}
	return "Translated by AI"
}

func index(name string, used map[int]bool) int {
	h := fnv.New32a()
	h.Write([]byte(name))
	i := savedBase + int(h.Sum32()%savedSpan)
	for used[i] {
		i = savedBase + (i-savedBase+1)%savedSpan
	}
	used[i] = true
	return i
}

// Errors of the store.
var (
	errFull      = &Error{Code: "subtitles_full", Status: 409, Msg: "too many subtitles saved for this file: remove one first"}
	errNotText   = &Error{Code: "subtitles_not_text", Status: 422, Msg: "the file received is not a subtitle file"}
	errNotSaved  = &Error{Code: "not_found", Status: 404, Msg: "no such saved subtitle"}
	errLanguage  = &Error{Code: "validation_failed", Status: 422, Msg: "unknown language"}
	errTooLarge  = &Error{Code: "subtitles_not_text", Status: 422, Msg: "the subtitle file is too large"}
	errDuplicate = &Error{Code: "subtitles_duplicate", Status: 409, Msg: "this subtitle is already saved for this file"}
)

// Save writes a subtitle for a file. language is in the analysis' form ("fre").
// Only text that reads as SubRip or WebVTT is kept: it is shown to every viewer.
// origin names where it came from ("subtitles.opensubtitles:123"), kept beside it
// so that the same result is not fetched twice: each fetch spends a download.
func (s *Store) Save(fileID id.ID, language string, hearingImpaired bool, data []byte, origin string) (catalog.Sidecar, error) {
	if !languageCode.MatchString(language) {
		return catalog.Sidecar{}, errLanguage
	}
	if len(data) > MaxFile {
		return catalog.Sidecar{}, errTooLarge
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	ext, ok := kind(data)
	if !ok {
		return catalog.Sidecar{}, errNotText
	}
	sdh := ""
	if hearingImpaired {
		sdh = ".sdh"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(fileID, language+sdh+"."+ext, data, origin)
}

// SaveTranslated writes a track a model made, as WebVTT, in place of the one it
// made before in this language. forced: it holds only the lines in another
// language than the film's, which a player shows by itself.
func (s *Store) SaveTranslated(fileID id.ID, language string, forced bool, data []byte) (catalog.Sidecar, error) {
	if !languageCode.MatchString(language) {
		return catalog.Sidecar{}, errLanguage
	}
	if len(data) > MaxFile {
		return catalog.Sidecar{}, errTooLarge
	}
	if ext, ok := kind(data); !ok || ext != "vtt" {
		return catalog.Sidecar{}, errNotText
	}
	rest := language + ".ai"
	if forced {
		rest += ".forced"
	}
	rest += ".vtt"
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sc := range s.Saved(fileID) {
		if _, r, _ := strings.Cut(sc.RelPath, "."); r == rest {
			if err := os.Remove(filepath.Join(sc.Root, sc.RelPath)); err != nil {
				return catalog.Sidecar{}, err
			}
		}
	}
	return s.write(fileID, rest, data, "")
}

// WorkDir is where a translation of a file's subtitles keeps what it has done;
// it goes with the file's subtitles.
func (s *Store) WorkDir(fileID id.ID) string { return filepath.Join(s.fileDir(fileID), ".ai") }

// write gives data the next number, under the lock.
func (s *Store) write(fileID id.ID, rest string, data []byte, origin string) (catalog.Sidecar, error) {
	dir := s.fileDir(fileID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return catalog.Sidecar{}, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return catalog.Sidecar{}, err
	}
	// The next number is kept apart: a number freed by a removal is never given
	// again, or a session started before would play another file under its name.
	counter := filepath.Join(dir, ".next")
	next := 1
	if b, err := os.ReadFile(counter); err == nil {
		next, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	count := 0
	for _, e := range entries {
		m := savedName.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		count++
		if n, _ := strconv.Atoi(m[1]); n >= next {
			next = n + 1
		}
		if old, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil && bytes.Equal(old, data) {
			return catalog.Sidecar{}, errDuplicate
		}
	}
	if count >= maxPerFile || next > 9999 {
		return catalog.Sidecar{}, errFull
	}
	name := fmt.Sprintf("%d.%s", next, rest)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return catalog.Sidecar{}, err
	}
	_, werr := tmp.Write(data)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.WriteFile(counter, []byte(strconv.Itoa(next+1)), 0o600)
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), filepath.Join(dir, name))
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
		return catalog.Sidecar{}, werr
	}
	if origin != "" {
		// Only a help against spending downloads: the subtitle stands without it.
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf(".from-%d", next)), []byte(origin), 0o600)
	}
	for _, sc := range s.savedLocked(fileID) {
		if sc.RelPath == name {
			return sc, nil
		}
	}
	return catalog.Sidecar{}, errors.New("subtitles: saved file not found")
}

func (s *Store) savedLocked(fileID id.ID) []catalog.Sidecar { return s.Saved(fileID) }

// Remove deletes a saved subtitle by its track number.
func (s *Store) Remove(fileID id.ID, stream int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sc := range s.Saved(fileID) {
		if sc.Stream.Index == stream {
			if err := os.Remove(filepath.Join(sc.Root, sc.RelPath)); err != nil {
				return err
			}
			if n, _, ok := strings.Cut(sc.RelPath, "."); ok {
				_ = os.Remove(filepath.Join(sc.Root, ".from-"+n))
			}
			return nil
		}
	}
	return errNotSaved
}

// Files lists the files that have saved subtitles.
func (s *Store) Files() []id.ID {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil
	}
	var out []id.ID
	for _, e := range entries {
		raw, err := hex.DecodeString(strings.ReplaceAll(e.Name(), "-", ""))
		if err != nil || !e.IsDir() {
			continue
		}
		f, err := id.FromBytes(raw)
		if err == nil && f.String() == e.Name() {
			out = append(out, f)
		}
	}
	return out
}

// Forget removes everything saved for a file.
func (s *Store) Forget(fileID id.ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return os.RemoveAll(s.fileDir(fileID))
}

// Sweep forgets the subtitles of files the libraries no longer hold. gone says
// which of the files given are gone.
func (s *Store) Sweep(ctx context.Context, gone func(context.Context, []id.ID) ([]id.ID, error)) (int, error) {
	files := s.Files()
	if len(files) == 0 {
		return 0, nil
	}
	drop, err := gone(ctx, files)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, f := range drop {
		if err := s.Forget(f); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// Origins tells which results are kept for a file, by origin.
func (s *Store) Origins(fileID id.ID) map[string]bool {
	out := map[string]bool{}
	for _, sc := range s.Saved(fileID) {
		n, _, ok := strings.Cut(sc.RelPath, ".")
		if !ok {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(sc.Root, ".from-"+n)); err == nil && len(b) <= 200 {
			out[string(b)] = true
		}
	}
	return out
}

// kind tells SubRip from WebVTT, and refuses the rest: valid UTF-8 text with
// timings, no control characters but line breaks and tabs.
func kind(data []byte) (string, bool) {
	if !utf8.Valid(data) {
		return "", false
	}
	for _, b := range data {
		if b < 0x20 && b != '\n' && b != '\r' && b != '\t' {
			return "", false
		}
	}
	if !bytes.Contains(data, []byte("-->")) {
		return "", false
	}
	if bytes.HasPrefix(bytes.TrimLeft(data, " \r\n\t"), []byte("WEBVTT")) {
		return "vtt", true
	}
	return "srt", true
}
