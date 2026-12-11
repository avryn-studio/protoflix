// Package diagnostic builds the diagnostic bundle the admin copies or
// downloads in one click to describe a problem (ADR 0053): the build, the
// machine, the conversion chains, the modules, the disks, the recent errors
// and the last lines of the log.
//
// Nothing in it is taken as it is: each value is chosen field by field and
// every text passes through the reducer of the error reports. Ids, paths,
// titles, names, addresses, host names and secrets stay out, as in a
// report. The bundle says more than a report only by holding more of them.
package diagnostic

import (
	"context"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"time"

	"protoflix/server/internal/errorreport"
	"protoflix/server/internal/platform/logging"
)

// Schema is the bundle's format version.
const Schema = 1

// Limits of the bundle.
const (
	DefaultLines = 400
	maxLogBytes  = 512 << 10
	maxErrors    = 40
)

// Options wire the bundle to the server. Every source is optional: a
// missing one leaves its part empty.
type Options struct {
	Build   func() Build
	Engine  func(context.Context) Engine
	Storage func(context.Context) []Storage
	Chains  func(context.Context) []Chain
	Modules func(context.Context) []Module
	Disks   func(context.Context) []Disk
	// Recent and Report give the recent errors, each as its report.
	Recent *logging.Recent
	Report func(context.Context, logging.Group) errorreport.Report
	// Files holds the log; nil when the server writes none.
	Files   *logging.Files
	Started time.Time
	Now     func() time.Time
}

// Bundle is what the admin copies or downloads.
type Bundle struct {
	Schema   int                  `json:"schema"`
	Made     string               `json:"made"`
	Software Build                `json:"software"`
	Machine  Machine              `json:"machine"`
	Engine   *Engine              `json:"engine,omitempty"`
	Storage  []Storage            `json:"storage"`
	Chains   []Chain              `json:"chains"`
	Modules  []Module             `json:"modules"`
	Disks    []Disk               `json:"disks"`
	Errors   []errorreport.Report `json:"errors"`
	// Log: the last lines, each rebuilt from its allowed parts.
	Log []string `json:"log"`
	// LogNote says why the log is short or empty.
	LogNote string `json:"log_note,omitempty"`
}

// Build is the server's software.
type Build struct {
	Version   string `json:"version"`
	Commit    string `json:"commit,omitempty"`
	Date      string `json:"date,omitempty"`
	GoVersion string `json:"go_version,omitempty"`
}

// Machine is what runs it.
type Machine struct {
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	CPUs    int    `json:"cpus"`
	UptimeS int64  `json:"uptime_s"`
}

// Engine is the media engine and what it can encode.
type Engine struct {
	State    string `json:"state"`
	Version  string `json:"version,omitempty"`
	Software string `json:"software,omitempty"`
	Hardware string `json:"hardware,omitempty"`
	Database string `json:"database,omitempty"`
}

// Storage is a server folder, by its id: never its path.
type Storage struct {
	ID         string `json:"id"`
	UsedBytes  int64  `json:"used_bytes"`
	FreeBytes  *int64 `json:"free_bytes,omitempty"`
	TotalBytes *int64 `json:"total_bytes,omitempty"`
}

// Chain is a conversion chain found at start.
type Chain struct {
	Name       string   `json:"name"`
	Label      string   `json:"label,omitempty"`
	Kind       string   `json:"kind,omitempty"`
	Driver     string   `json:"driver,omitempty"`
	Integrated bool     `json:"integrated"`
	Enabled    bool     `json:"enabled"`
	Abilities  []string `json:"abilities,omitempty"`
	MaxRuns    int      `json:"max_runs"`
	Runs       int      `json:"runs"`
	Load       float64  `json:"load"`
}

// Module is a module and its state.
type Module struct {
	ID      string `json:"id"`
	State   string `json:"state"`
	Version string `json:"version,omitempty"`
	Support string `json:"support,omitempty"`
}

// Disk is a disk the guardian watches, without its name or serial.
type Disk struct {
	Kind       string `json:"kind,omitempty"`
	State      string `json:"state"`
	Model      string `json:"model,omitempty"`
	SizeBytes  int64  `json:"size_bytes,omitempty"`
	Rotational bool   `json:"rotational"`
	Removable  bool   `json:"removable"`
	ReadOnly   bool   `json:"read_only"`
	ServerData bool   `json:"server_data"`
	Redundant  bool   `json:"redundant"`
	IOErrors   *int64 `json:"io_errors,omitempty"`
	Smart      *Smart `json:"smart,omitempty"`
	Alerts     int    `json:"alerts"`
	Volumes    int    `json:"volumes"`
}

// Smart is what the disk's SMART says, in numbers.
type Smart struct {
	Passed        *bool  `json:"passed,omitempty"`
	TemperatureC  *int64 `json:"temperature_c,omitempty"`
	PowerOnHours  *int64 `json:"power_on_hours,omitempty"`
	Reallocated   *int64 `json:"reallocated,omitempty"`
	Pending       *int64 `json:"pending,omitempty"`
	Uncorrectable *int64 `json:"uncorrectable,omitempty"`
	MediaErrors   *int64 `json:"media_errors,omitempty"`
	PercentUsed   *int64 `json:"percent_used,omitempty"`
	// Unavailable: smartctl could not read it (a USB enclosure, often).
	Unavailable bool `json:"unavailable,omitempty"`
}

// Service builds bundles.
type Service struct{ o Options }

// New returns the service.
func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Started.IsZero() {
		o.Started = o.Now()
	}
	return &Service{o: o}
}

// Bundle builds the bundle now, with the last lines lines of the log.
func (s *Service) Bundle(ctx context.Context, lines int) Bundle {
	now := s.o.Now()
	b := Bundle{
		Schema: Schema, Made: now.UTC().Format(time.RFC3339),
		Machine: Machine{OS: runtime.GOOS, Arch: runtime.GOARCH, CPUs: runtime.NumCPU(), UptimeS: int64(now.Sub(s.o.Started) / time.Second)},
		Storage: []Storage{}, Chains: []Chain{}, Modules: []Module{}, Disks: []Disk{}, Errors: []errorreport.Report{}, Log: []string{},
	}
	if s.o.Build != nil {
		v := s.o.Build()
		b.Software = Build{Version: errorreport.Word(v.Version), Commit: errorreport.Word(v.Commit), Date: errorreport.Word(v.Date), GoVersion: errorreport.Word(v.GoVersion)}
	}
	if s.o.Engine != nil {
		e := s.o.Engine(ctx)
		b.Engine = &Engine{State: errorreport.Word(e.State), Version: errorreport.ReduceLine(e.Version), Software: errorreport.Word(e.Software),
			Hardware: errorreport.Word(e.Hardware), Database: errorreport.Word(e.Database)}
	}
	if s.o.Storage != nil {
		for _, st := range s.o.Storage(ctx) {
			st.ID = errorreport.Word(st.ID)
			b.Storage = append(b.Storage, st)
		}
	}
	if s.o.Chains != nil {
		for _, c := range s.o.Chains(ctx) {
			if strings.HasPrefix(c.Name, "worker:") {
				c.Label = "" // it starts with the name the admin gave the worker
			}
			c.Name, c.Label = chainName(c.Name), errorreport.ReduceLine(c.Label)
			c.Kind, c.Driver = errorreport.Word(c.Kind), errorreport.Word(c.Driver)
			c.Abilities = words(c.Abilities)
			b.Chains = append(b.Chains, c)
		}
	}
	if s.o.Modules != nil {
		for _, m := range s.o.Modules(ctx) {
			b.Modules = append(b.Modules, Module{ID: errorreport.Word(m.ID), State: errorreport.Word(m.State),
				Version: errorreport.Word(m.Version), Support: errorreport.Word(m.Support)})
		}
	}
	if s.o.Disks != nil {
		for _, d := range s.o.Disks(ctx) {
			d.Kind, d.State, d.Model = errorreport.Word(d.Kind), errorreport.Word(d.State), errorreport.ReduceLine(d.Model)
			b.Disks = append(b.Disks, d)
		}
	}
	if s.o.Recent != nil && s.o.Report != nil {
		for _, g := range s.o.Recent.Snapshot(slog.LevelWarn).Groups {
			if len(b.Errors) == maxErrors {
				break
			}
			b.Errors = append(b.Errors, s.o.Report(ctx, g))
		}
	}
	b.Log, b.LogNote = s.log(lines)
	return b
}

// log reads and reduces the last lines of the log.
func (s *Service) log(n int) ([]string, string) {
	if s.o.Files == nil {
		return []string{}, "no_files"
	}
	if n <= 0 {
		n = DefaultLines
	}
	raw, err := s.o.Files.Tail(n, maxLogBytes)
	out := make([]string, 0, len(raw))
	for _, l := range raw {
		if r, ok := errorreport.ReduceLogLine([]byte(l)); ok {
			out = append(out, r)
		}
	}
	if err != nil {
		return out, "read_error"
	}
	return out, ""
}

// chainName keeps a chain's kind and device, never another path:
// "vaapi:/dev/dri/renderD128" stays as it is, a worker's chain gives its
// kind only (its id links to an enrolment).
func chainName(n string) string {
	if strings.HasPrefix(n, "worker:") {
		return "worker"
	}
	kind, dev, ok := strings.Cut(n, ":")
	if !ok {
		return errorreport.Word(n)
	}
	if errorreport.Word(kind) == "" || !strings.HasPrefix(dev, "/dev/") || errorreport.Word(strings.TrimPrefix(dev, "/dev/dri/")) == "" {
		return errorreport.Word(kind)
	}
	return n
}

func words(in []string) []string {
	out := make([]string, 0, len(in))
	for _, w := range in {
		if w = errorreport.Word(w); w != "" {
			out = append(out, w)
		}
	}
	return slices.Clip(out)
}
