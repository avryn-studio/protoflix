package library

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/storage"
)

// Limits of a folder listing: a share with a huge folder or a slow disk
// must not hold the request.
const (
	browseMaxEntries = 2000
	hintMaxFiles     = 500 // files read per folder to count media
	hintMaxFolders   = 200 // folders that get a count
	hintBudget       = 2 * time.Second
)

// BrowseEntry is a folder offered to the administrator. Only names and
// counts: never the content of a file.
type BrowseEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// Refused folders cannot become a library source (Reason says why).
	Refused bool   `json:"refused"`
	Reason  string `json:"reason,omitempty"`
	// ReasonCode is the stable form of Reason, for clients to translate.
	ReasonCode string `json:"reason_code,omitempty"`
	// Browsable is false for what is not listed at all (system areas, the
	// server's data), or could not be read.
	Browsable bool `json:"browsable"`
	// MediaHint counts media files at the first level; nil when not
	// counted. HintCapped: at least that many.
	MediaHint  *int `json:"media_hint,omitempty"`
	HintCapped bool `json:"hint_capped,omitempty"`
}

// Listing is one level of the folder browser.
type Listing struct {
	Path    string        `json:"path"` // "" for the roots
	Parent  *string       `json:"parent"`
	Current *BrowseEntry  `json:"current"` // nil for the roots
	Entries []BrowseEntry `json:"entries"`
	// Truncated: more folders than listed (type the path, or narrow down).
	Truncated bool `json:"truncated"`
}

// Browse lists the folders of a path, or the starting points without one
// (admin). System areas and the server's data are never listed.
func (s *Service) Browse(ctx context.Context, p identity.Principal, path string) (Listing, error) {
	if !p.IsAdmin() {
		return Listing{}, ErrForbidden
	}
	sources, err := s.store.AllSources(ctx)
	if err != nil {
		return Listing{}, err
	}
	deadline := time.Now().Add(hintBudget)
	if strings.TrimSpace(path) == "" {
		out := Listing{Entries: []BrowseEntry{}}
		for _, r := range browseRoots() {
			out.Entries = append(out.Entries, s.browseEntry(r, r, sources, time.Time{}))
		}
		return out, nil
	}
	if !filepath.IsAbs(path) {
		return Listing{}, ErrBadBrowsePath
	}
	clean := filepath.Clean(path)
	real, err := filepath.EvalSymlinks(clean)
	switch {
	case errors.Is(err, fs.ErrPermission):
		return Listing{}, ErrBrowseDenied
	case err != nil:
		return Listing{}, ErrBrowseMissing
	}
	if !storage.BrowseAllowed(clean, s.dataDir) || !storage.BrowseAllowed(real, s.dataDir) {
		return Listing{}, ErrBrowseRefused
	}
	dir, err := os.ReadDir(clean) // sorted by name; files are skipped below
	switch {
	case errors.Is(err, fs.ErrPermission):
		return Listing{}, ErrBrowseDenied
	case err != nil:
		return Listing{}, ErrBrowseMissing
	}
	cur := s.browseEntry(filepath.Base(clean), clean, sources, deadline)
	out := Listing{Path: clean, Current: &cur, Entries: []BrowseEntry{}}
	if parent := filepath.Dir(clean); parent != clean {
		out.Parent = &parent
	}
	counted := 0
	for _, d := range dir {
		name := d.Name()
		if skipBrowse(name) || !isDir(clean, d) {
			continue
		}
		if len(out.Entries) == browseMaxEntries {
			out.Truncated = true
			break
		}
		until := deadline
		if counted >= hintMaxFolders {
			until = time.Time{}
		}
		counted++
		out.Entries = append(out.Entries, s.browseEntry(name, filepath.Join(clean, name), sources, until))
	}
	sort.SliceStable(out.Entries, func(i, j int) bool {
		return strings.ToLower(out.Entries[i].Name) < strings.ToLower(out.Entries[j].Name)
	})
	return out, nil
}

// browseEntry judges one folder, with the same rules as a new source.
// A zero hint deadline means no count.
func (s *Service) browseEntry(name, path string, sources []Source, hintUntil time.Time) BrowseEntry {
	e := BrowseEntry{Name: name, Path: path}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		real = path
	}
	e.Browsable = storage.BrowseAllowed(path, s.dataDir) && storage.BrowseAllowed(real, s.dataDir)
	for _, candidate := range []string{path, real} {
		if _, err := storage.NormalizeRoot(candidate, s.dataDir); err != nil {
			e.Refused = true
			e.ReasonCode, e.Reason = pathRefusal(err)
			break
		}
	}
	if !e.Refused {
		for _, src := range sources {
			if storage.Overlaps(path, src.Root) || storage.Overlaps(real, src.Root) {
				e.Refused, e.Reason, e.ReasonCode = true, "this folder overlaps a source already used by a library", ReasonOverlapsSource
				break
			}
		}
	}
	if e.Browsable && !hintUntil.IsZero() && time.Now().Before(hintUntil) && s.isMedia != nil {
		e.MediaHint, e.HintCapped = s.countMedia(path, hintUntil)
		if e.MediaHint == nil {
			// Could not be read with this account: say it now, not after a click.
			e.Browsable, e.Refused = false, true
			e.Reason, e.ReasonCode = "the server's account cannot read this folder", ReasonPermissionDenied
		}
	}
	return e
}

// countMedia counts media files at the first level, bounded in files and
// time; it reads names only.
func (s *Service) countMedia(path string, until time.Time) (*int, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	n, read := 0, 0
	for read < hintMaxFiles && time.Now().Before(until) {
		names, err := f.Readdirnames(100)
		read += len(names)
		for _, name := range names {
			if s.isMedia(name) {
				n++
			}
		}
		if errors.Is(err, io.EOF) || len(names) == 0 {
			return &n, false
		}
		if err != nil {
			if read == 0 {
				return nil, false
			}
			return &n, true
		}
	}
	return &n, true
}

// skipBrowse hides what is never a library: hidden folders and the
// housekeeping folders of NAS and operating systems.
func skipBrowse(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch name {
	case "@eaDir", "#recycle", "#snapshot", "@Recycle", "@Recently-Snapshot", "$RECYCLE.BIN", "System Volume Information", "lost+found":
		return true
	}
	return false
}

// isDir follows links: a link to a folder is a folder.
func isDir(parent string, d fs.DirEntry) bool {
	if d.IsDir() {
		return true
	}
	if d.Type()&fs.ModeSymlink == 0 {
		return false
	}
	st, err := os.Stat(filepath.Join(parent, d.Name()))
	return err == nil && st.IsDir()
}

// browseRoots are the starting points: the drives on Windows; elsewhere
// the root and the usual places of disks and shares that exist here.
func browseRoots() []string {
	var out []string
	if runtime.GOOS == "windows" {
		for c := 'A'; c <= 'Z'; c++ {
			d := string(c) + `:\`
			if st, err := os.Stat(d); err == nil && st.IsDir() {
				out = append(out, d)
			}
		}
		return out
	}
	out = append(out, "/")
	candidates := []string{"/mnt", "/media", "/srv", "/data", "/volume1", "/share", "/nas", "/home"}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, home)
	}
	seen := map[string]bool{"/": true}
	for _, c := range candidates {
		if seen[c] {
			continue
		}
		seen[c] = true
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			out = append(out, c)
		}
	}
	return out
}

// Errors of the folder browser.
var (
	ErrBadBrowsePath = &Error{"validation_failed", 422, "an absolute path is required"}
	ErrBrowseRefused = &Error{"forbidden", 403, "this folder is not browsable: system area or the server's own data"}
	ErrBrowseDenied  = &Error{"permission_denied", 403, "the server's account cannot read this folder"}
	ErrBrowseMissing = &Error{"not_found", 404, "no such folder"}
)
