package external

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"sync"
	"time"
)

// What a module may take of the disk (audit V1, 5.2). A module writes only in
// its data folder, which sits on the volume of the database: one that filled
// it would stop the whole server. Each file it writes is bounded by the
// launcher (RLIMIT_FSIZE, fileLimitMiB); the guard watches the rest.
const (
	// dataQuota is the data folder of a module that brings in no files.
	dataQuota = 2 << 30
	// minReserve, or reservePart of the volume if more, is kept free for the
	// database: below it, the running module with the largest folder stops.
	minReserve  = 2 << 30
	reservePart = 50 // 2 %
	// guardEvery: a torrent at 100 MB/s writes 3 GB in this time.
	guardEvery = 30 * time.Second
	// walkBudget bounds one folder's walk: past it, the size found so far is used.
	walkBudget = 200_000
)

// bringsFiles says a module fetches files for the library (a torrent, a
// track): its folder may legitimately grow to a film's size.
func (d Definition) bringsFiles() bool { return d.Category == "acquisition" }

// live holds the modules of this process, for the guard: they are made in
// several places (development folder, store), all through New.
var live sync.Map // *Module → struct{}

func liveModules() []*Module {
	var out []*Module
	live.Range(func(k, _ any) bool {
		out = append(out, k.(*Module))
		return true
	})
	return out
}

// DiskGuard stops a module that fills the disk.
type DiskGuard struct {
	// DataDir is the server's: the volume watched is the one of its modules folder.
	DataDir string
	Log     *slog.Logger
	// Every defaults to 30 s.
	Every time.Duration
	// Modules defaults to every module of this process (tests give theirs).
	Modules func() []*Module
	// Free replaces the volume's figures (tests only).
	Free func(path string) (free, total uint64, err error)
}

// Run checks until ctx ends.
func (g DiskGuard) Run(ctx context.Context) {
	every := g.Every
	if every <= 0 {
		every = guardEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			g.Check()
		}
	}
}

// Check stops what goes over: a module that brings no files past its quota,
// and, when the volume runs short, the running module with the largest folder.
// One a round: the next round sees what stopping it gave back.
func (g DiskGuard) Check() {
	mods, free := g.Modules, g.Free
	if mods == nil {
		mods = liveModules
	}
	if free == nil {
		free = diskFree
	}
	if g.Log == nil {
		g.Log = slog.New(slog.DiscardHandler)
	}
	var running []*Module
	for _, m := range mods() {
		if m.running() {
			running = append(running, m)
		}
	}
	for _, m := range running {
		if m.def.bringsFiles() {
			continue
		}
		if n := folderSize(m.dataDir); n > dataQuota {
			m.halt(fmt.Sprintf("arrêté : son dossier de données dépasse %d Gio (%s). Videz-le ou purgez le module, puis rallumez-le.", dataQuota>>30, gib(n)))
			return
		}
	}
	avail, total, err := free(filepath.Join(g.DataDir, "modules"))
	if err != nil || len(running) == 0 {
		return
	}
	if avail >= max(uint64(minReserve), total/reservePart) {
		return
	}
	var biggest *Module
	var size int64
	for _, m := range running {
		if n := folderSize(m.dataDir); biggest == nil || n > size {
			biggest, size = m, n
		}
	}
	g.Log.Warn("modules: the disk is nearly full, a module stops", slog.String("module", biggest.def.ID),
		slog.Uint64("free_bytes", avail), slog.Int64("folder_bytes", size))
	biggest.halt(fmt.Sprintf("arrêté : le disque des données est presque plein (%s libres) et ce module y prend %s. Faites de la place, puis rallumez-le.", gib(int64(avail)), gib(size)))
}

func gib(n int64) string { return fmt.Sprintf("%.1f Gio", float64(n)/(1<<30)) }

// folderSize adds up the files under dir, links not followed, within walkBudget.
func folderSize(dir string) int64 {
	var n int64
	seen := 0
	_ = filepath.WalkDir(dir, func(_ string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if seen++; seen > walkBudget {
			return filepath.SkipAll
		}
		if e.Type().IsRegular() {
			if info, err := e.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

// running says the module's program should be running now.
func (m *Module) running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stop != nil && !m.closed
}

// halt stops the program and keeps why, as its failure, until the
// administrator switches it on again (or the server restarts).
func (m *Module) halt(why string) {
	m.mu.Lock()
	if m.stop == nil || m.closed {
		m.mu.Unlock()
		return
	}
	m.halted, m.failure = why, why
	m.stop()
	m.stop = nil
	m.peer = nil
	m.offer(false)
	m.mu.Unlock()
	m.log.Warn("module halted", slog.String("reason", why))
	m.changed()
}
