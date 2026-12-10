// Package system reports the state of the machine running ProtoFlix for
// the admin (GET /api/v1/admin/server): build, media engine, database and
// the space each server folder uses. Only measured facts: no hardware
// acceleration is listed until one is tested end to end.
package system

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/platform/buildinfo"
)

// Options wires the report to the running server.
type Options struct {
	DataDir, CacheDir, TranscodeDir string
	// FFmpegPath is the media engine; empty when none was found.
	FFmpegPath string
	// EngineVersion asks the engine its version: the media engine runs
	// processes, not this package.
	EngineVersion func(context.Context) (string, error)
	// DBVersion returns the embedded SQLite version.
	DBVersion func(context.Context) (string, error)
	// CanEncode reports the software encoder's self-test; nil without engine.
	CanEncode func() bool
	// HardwareEncoder names the hardware chain's encoder ("": none); nil without engine.
	HardwareEncoder func() string
	Started         time.Time
}

// Report is the server state (schema ServerHealth).
type Report struct {
	Version   string    `json:"version"`
	Build     string    `json:"build"`
	UptimeMs  int64     `json:"uptime_ms"`
	OS        string    `json:"os"`
	Arch      string    `json:"arch"`
	CPUs      int       `json:"cpus"`
	GoVersion string    `json:"go_version"`
	Engine    Engine    `json:"engine"`
	Database  Database  `json:"database"`
	Encoding  Encoding  `json:"encoding"`
	Accel     []any     `json:"accel"`
	Storage   []Storage `json:"storage"`
}

// Engine is the media engine (FFmpeg).
type Engine struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	// State: ok, missing (no path configured) or broken (does not answer).
	State string `json:"state"`
	Path  string `json:"path,omitempty"`
}

// Database is the embedded database.
type Database struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	State   string `json:"state"` // ok, down
}

// Encoding is what the server can produce when a file must be converted.
type Encoding struct {
	// Software: available (self-test passed), unavailable, or no_engine.
	Software string `json:"software"`
	// Hardware is the encoder of the hardware chain, once used at startup.
	Hardware string `json:"hardware,omitempty"`
}

// Storage is a server folder, distinct from the libraries.
type Storage struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Path  string `json:"path"`
	// UsedBytes: what ProtoFlix keeps there.
	UsedBytes int64 `json:"used_bytes"`
	// FreeBytes and TotalBytes: the disk holding it (absent when unknown).
	FreeBytes  *int64 `json:"free_bytes,omitempty"`
	TotalBytes *int64 `json:"total_bytes,omitempty"`
	QuotaBytes *int64 `json:"quota_bytes"`
	Note       string `json:"note,omitempty"`
}

// Service builds reports; folder sizes are kept a minute (walking a large
// artwork cache on every request would be wasteful).
type Service struct {
	o Options

	engineOnce sync.Once
	engine     Engine

	mu      sync.Mutex
	sizedAt time.Time
	sizes   []Storage
}

// New returns the service.
func New(o Options) *Service {
	if o.Started.IsZero() {
		o.Started = time.Now()
	}
	return &Service{o: o}
}

// Report returns the current state.
func (s *Service) Report(ctx context.Context) Report {
	b := buildinfo.Get()
	build := b.Commit
	if len(build) > 7 {
		build = build[:7]
	}
	if b.Date != "" {
		build = strings.TrimSpace(build + " · " + b.Date)
	}
	r := Report{
		Version: b.Version, Build: build, UptimeMs: time.Since(s.o.Started).Milliseconds(),
		OS: runtime.GOOS, Arch: runtime.GOARCH, CPUs: runtime.NumCPU(), GoVersion: b.GoVersion,
		Engine: s.engineInfo(ctx), Database: Database{Name: "SQLite", State: "ok"},
		Accel: []any{}, Storage: s.storage(),
	}
	if s.o.DBVersion != nil {
		v, err := s.o.DBVersion(ctx)
		if err != nil {
			r.Database.State = "down"
		}
		r.Database.Version = v
	}
	switch {
	case s.o.CanEncode == nil:
		r.Encoding.Software = "no_engine"
	case s.o.CanEncode():
		r.Encoding.Software = "available"
	default:
		r.Encoding.Software = "unavailable"
	}
	if s.o.HardwareEncoder != nil {
		r.Encoding.Hardware = s.o.HardwareEncoder()
	}
	return r
}

// engineInfo asks ffmpeg its version once: it does not change while running.
func (s *Service) engineInfo(ctx context.Context) Engine {
	s.engineOnce.Do(func() {
		s.engine = Engine{Name: "FFmpeg", State: "missing"}
		if s.o.FFmpegPath == "" {
			return
		}
		s.engine.Path, s.engine.State = s.o.FFmpegPath, "broken"
		if s.o.EngineVersion == nil {
			return
		}
		if v, err := s.o.EngineVersion(context.WithoutCancel(ctx)); err == nil && v != "" {
			s.engine.Version, s.engine.State = v, "ok"
		}
	})
	return s.engine
}

// storageEnglish is each place's label and note in English; French, above, is the reference.
var storageEnglish = map[string][2]string{
	"data":      {"Database and settings", "Back this up: accounts, catalog, history."},
	"artwork":   {"Posters and pictures", "Cache, downloaded again if erased."},
	"subtitles": {"Extracted subtitles", "Cache, trimmed beyond the quota."},
	"transcode": {"Conversions in progress", "Emptied at start-up; one conversion can take up to 40 GB."},
	"downloads": {"Downloads in progress", "Partial files, filed in a library once finished."},
}

// In is the report with its words in this language (a locale, "en-GB"):
// English, else French. The sizes, measured once a minute, are shared: copied.
func (r Report) In(locale string) Report {
	if !strings.HasPrefix(strings.ToLower(locale), "en") {
		return r
	}
	st := slices.Clone(r.Storage)
	for i := range st {
		if w, ok := storageEnglish[st[i].ID]; ok {
			st[i].Label, st[i].Note = w[0], w[1]
		}
	}
	r.Storage = st
	return r
}

func (s *Service) storage() []Storage {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sizes != nil && time.Since(s.sizedAt) < time.Minute {
		return s.sizes
	}
	gib := int64(1) << 30
	subQuota := gib
	dl := filepath.Join(s.o.DataDir, "downloads")
	art := filepath.Join(s.o.CacheDir, "artwork")
	subs := filepath.Join(s.o.CacheDir, "subtitles")
	skip := []string{s.o.CacheDir, s.o.TranscodeDir, dl}
	out := []Storage{
		{ID: "data", Label: "Base de données et réglages", Path: s.o.DataDir, UsedBytes: size(s.o.DataDir, skip...),
			Note: "À sauvegarder : comptes, catalogue, historique."},
		{ID: "artwork", Label: "Affiches et images", Path: art, UsedBytes: size(art), Note: "Cache, retéléchargé si effacé."},
		{ID: "subtitles", Label: "Sous-titres extraits", Path: subs, UsedBytes: size(subs), QuotaBytes: &subQuota, Note: "Cache, purgé au-delà du quota."},
		{ID: "transcode", Label: "Conversions en cours", Path: s.o.TranscodeDir, UsedBytes: size(s.o.TranscodeDir),
			Note: "Vidé au démarrage ; une conversion peut occuper jusqu’à 40 Go."},
		{ID: "downloads", Label: "Téléchargements en cours", Path: dl, UsedBytes: size(dl), Note: "Fichiers partiels, rangés dans une bibliothèque une fois terminés."},
	}
	for i := range out {
		if abs, err := filepath.Abs(out[i].Path); err == nil {
			out[i].Path = abs // the admin sees where it really is
		}
		if free, total, ok := disk(existing(out[i].Path)); ok {
			out[i].FreeBytes, out[i].TotalBytes = &free, &total
		}
	}
	s.sizes, s.sizedAt = out, time.Now()
	return out
}

// size sums the regular files under root, skipping the given subtrees.
func size(root string, skip ...string) int64 {
	var n int64
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) || p != root {
				return nil
			}
			return err
		}
		if d.IsDir() {
			for _, sk := range skip {
				if sk != "" && p != root && samePath(p, sk) {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// existing returns the closest existing folder (a cache not created yet
// still lives on the disk of its parent).
func existing(p string) string {
	for {
		if _, err := os.Stat(p); err == nil {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return p
		}
		p = parent
	}
}
