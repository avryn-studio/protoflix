package external

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// guarded makes a module that looks running, with a data folder of size bytes.
func guarded(t *testing.T, id, category string, size int64) *Module {
	t.Helper()
	m := &Module{def: Definition{ID: id, Category: category}, dataDir: t.TempDir()}
	m.log = slog.New(slog.DiscardHandler)
	_, m.stop = context.WithCancel(context.Background())
	f, err := os.Create(filepath.Join(m.dataDir, "blob"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(size); err != nil { // sparse: the size is what counts
		t.Fatal(err)
	}
	return m
}

// Audit V1, 5.2: a module that brings no files stops past its quota; one that
// does (torrent) may hold a film, until the disk runs short, when the running
// module with the largest folder stops, and stays stopped.
func TestDiskGuardStopsWhatFillsTheDisk(t *testing.T) {
	small := guarded(t, "lyrics", "metadata", 10<<20)
	fat := guarded(t, "subs", "metadata", dataQuota+1)
	film := guarded(t, "torrent", "acquisition", 8<<30)
	mods := func() []*Module { return []*Module{small, fat, film} }
	free, total := uint64(500<<30), uint64(1<<40)
	g := DiskGuard{Modules: mods, Free: func(string) (uint64, uint64, error) { return free, total, nil }}

	g.Check()
	if fat.running() || !strings.Contains(fat.failure, "2 Gio") {
		t.Errorf("over its quota: running %v, %q", fat.running(), fat.failure)
	}
	if !small.running() || !film.running() {
		t.Error("a module within its bounds stopped")
	}

	free = 15 << 30 // under 2 % of 1 TiB
	g.Check()
	if film.running() || !strings.Contains(film.failure, "presque plein") {
		t.Errorf("largest folder on a full disk: running %v, %q", film.running(), film.failure)
	}
	if !small.running() {
		t.Error("only the largest stops, one a round")
	}

	// Its run ending after the halt keeps the halt's reason.
	if film.halted == "" {
		t.Error("halt not kept")
	}

	free = 600 << 30
	g.Check()
	if !small.running() {
		t.Error("plenty of room, yet stopped")
	}
}

// A torrent's files are bounded by the free space, other modules' by 1 GiB.
func TestFileLimitFollowsWhatTheModuleBrings(t *testing.T) {
	if !(Definition{Category: "acquisition"}).bringsFiles() {
		t.Error("acquisition brings files")
	}
	if (Definition{Category: "music"}).bringsFiles() {
		t.Error("music modules stream; they bring no files")
	}
}
