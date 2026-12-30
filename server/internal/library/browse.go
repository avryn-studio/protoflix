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
	"protoflix/server/internal/platform/mounts"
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
	// Disk: a starting point that is a disk or a share, with its name and
	// size (V2); only among the roots.
	Disk *Disk `json:"disk,omitempty"`
}

// Disk is a mounted disk or share offered as a starting point.
type Disk struct {
	// Label: the name its owner gave it; "" when it has none.
	Label      string `json:"label"`
	TotalBytes int64  `json:"total_bytes"`
	FreeBytes  int64  `json:"free_bytes"`
	Network    bool   `json:"network,omitempty"`
	// System: the disk the system runs from ("/", or the Windows drive).
	System bool `json:"system,omitempty"`
}

// Listing is one level of the folder browser.
type Listing struct {
	Path    string        `json:"path"` // "" for the roots
	Parent  *string       `json:"parent"`
	Current *BrowseEntry  `json:"current"` // nil for the roots
	Entries []BrowseEntry `json:"entries"`
	// Truncated: more folders than listed (type the path, or narrow down).
	Truncated bool `json:"truncated"`
	// Why the server could not make a folder here, and how to open it (WriteCheck).
	WriteProblem string `json:"write_problem,omitempty"`
	WriteDocker  bool   `json:"write_docker,omitempty"`
	WriteAccount string `json:"write_account,omitempty"`
	WriteFix     string `json:"write_fix,omitempty"`
	// RemoveProblem: why this folder cannot be removed; absent when it can.
	RemoveProblem string `json:"remove_problem,omitempty"`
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
		for _, r := range append(s.placeRoots(), browseRoots(s.dataDir)...) {
			e := s.browseEntry(r.path, r.path, sources, time.Time{})
			e.Disk = r.disk
			out.Entries = append(out.Entries, e)
		}
		return out, nil
	}
	if !filepath.IsAbs(path) {
		return Listing{}, ErrBadBrowsePath
	}
	clean := filepath.Clean(path)
	real, err := storage.RealPath(clean)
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
	w := s.folderWrite(clean)
	out.WriteProblem, out.WriteDocker, out.WriteAccount, out.WriteFix = w.Problem, w.Docker, w.Account, w.Fix
	out.RemoveProblem = s.removeProblem(clean, real, sources)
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
	real, err := storage.RealPath(path)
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

// root is a starting point of the folder choice.
type root struct {
	path string
	disk *Disk
}

// placeRoots are the folders and shares given beforehand (Options.Places) that
// answer, first in the list: they are where the films are.
func (s *Service) placeRoots() []root {
	if s.places == nil {
		return nil
	}
	var out []root
	for _, p := range s.places() {
		if st, err := os.Stat(p.Path); err != nil || !st.IsDir() {
			continue
		}
		r := root{path: p.Path}
		if p.Network {
			if total, free, ok := mounts.Space(p.Path); ok {
				r.disk = &Disk{TotalBytes: total, FreeBytes: free, Network: true}
			}
		}
		out = append(out, r)
	}
	return out
}

// listMounts is mounts.List; a variable so tests can give their own.
var listMounts = mounts.List

// browseRoots are the starting points (V2): the drives on Windows, with
// their label and size; elsewhere the root, the disks and shares mounted
// here with theirs, then the usual places of disks and shares that exist
// here. /mnt and /media are left out once a disk under them is offered:
// the disk says more than the folder that holds it.
func browseRoots(dataDir string) []root {
	all := listMounts()
	if runtime.GOOS == "windows" {
		var out []root
		sys := strings.ToUpper(filepath.VolumeName(os.Getenv("SystemRoot")))
		for _, m := range all {
			out = append(out, root{m.Point, &Disk{Label: m.Label, TotalBytes: m.Total, FreeBytes: m.Free, Network: m.Network,
				System: sys != "" && strings.HasPrefix(strings.ToUpper(m.Point), sys)}})
		}
		if len(out) > 0 {
			return out
		}
		for c := 'A'; c <= 'Z'; c++ { // the drives could not be asked: the letters that answer
			d := string(c) + `:\`
			if st, err := os.Stat(d); err == nil && st.IsDir() {
				out = append(out, root{path: d})
			}
		}
		return out
	}
	out := []root{{path: "/"}}
	if total, free, ok := mounts.Space("/"); ok {
		out[0].disk = &Disk{TotalBytes: total, FreeBytes: free, System: true}
	}
	seen := map[string]bool{"/": true}
	for _, m := range all {
		if seen[m.Point] || !storage.BrowseAllowed(m.Point, dataDir) || under(m.Point, "/var", "/usr", "/opt", "/snap", "/tmp") {
			continue
		}
		seen[m.Point] = true
		out = append(out, root{m.Point, &Disk{Label: m.Label, TotalBytes: m.Total, FreeBytes: m.Free, Network: m.Network}})
	}
	candidates := []string{"/mnt", "/media", "/srv", "/data", "/volume1", "/share", "/nas", "/home"}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, home)
	}
	for _, c := range candidates {
		if seen[c] {
			continue
		}
		seen[c] = true
		if (c == "/mnt" || c == "/media") && holdsDisk(out, c) {
			continue
		}
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			out = append(out, root{path: c})
		}
	}
	return out
}

// under: path is one of dirs or inside one.
func under(path string, dirs ...string) bool {
	for _, d := range dirs {
		if path == d || strings.HasPrefix(path, d+"/") {
			return true
		}
	}
	return false
}

// holdsDisk: a disk already offered lies under dir.
func holdsDisk(roots []root, dir string) bool {
	for _, r := range roots {
		if r.disk != nil && strings.HasPrefix(r.path, dir+"/") {
			return true
		}
	}
	return false
}

// Errors of the folder browser.
var (
	ErrBadBrowsePath = &Error{"validation_failed", 422, "an absolute path is required"}
	ErrBrowseRefused = &Error{"forbidden", 403, "this folder is not browsable: system area or the server's own data"}
	ErrBrowseDenied  = &Error{"permission_denied", 403, "the server's account cannot read this folder"}
	ErrBrowseMissing = &Error{"not_found", 404, "no such folder"}
)
