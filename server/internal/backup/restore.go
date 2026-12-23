package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Folders of the data folder a restore uses; never in a backup.
const (
	StagePrefix  = ".restore-"
	BeforePrefix = "before-restore-"
	// KeepBefore: how many restores keep the files they replaced. Each holds
	// a whole database, with the data of accounts deleted since.
	KeepBefore = 3
)

// PutInPlace moves what stage holds into dataDir; what had the same names goes
// into a before-restore folder, returned. gone are files that must not outlive
// those they went with (the old database's -wal and -shm). An error puts
// everything back as it was. The server must be stopped.
func PutInPlace(stage, dataDir string, gone []string, now time.Time) (before string, err error) {
	entries, err := os.ReadDir(stage)
	if err != nil {
		return "", err
	}
	before = filepath.Join(dataDir, BeforePrefix+now.UTC().Format(stampFormat))
	if err := os.Mkdir(before, 0o700); err != nil {
		return "", err
	}
	type move struct{ from, to string }
	var done []move
	defer func() {
		if err == nil {
			return
		}
		for i := len(done) - 1; i >= 0; i-- {
			if rerr := os.Rename(done[i].to, done[i].from); rerr != nil {
				err = errors.Join(err, fmt.Errorf("putting %s back: %w", done[i].from, rerr))
			}
		}
		_ = os.Remove(before)
	}()
	rename := func(from, to string) error {
		if err := os.Rename(from, to); err != nil {
			return err
		}
		done = append(done, move{from, to})
		return nil
	}
	aside := append([]string(nil), gone...)
	for _, e := range entries {
		aside = append(aside, e.Name())
	}
	for _, name := range aside {
		from := filepath.Join(dataDir, name)
		if _, serr := os.Lstat(from); errors.Is(serr, os.ErrNotExist) {
			continue
		}
		if err = rename(from, filepath.Join(before, name)); err != nil {
			return "", err
		}
	}
	for _, e := range entries {
		if err = rename(filepath.Join(stage, e.Name()), filepath.Join(dataDir, e.Name())); err != nil {
			return "", err
		}
	}
	if os.Remove(before) == nil {
		return "", nil // a new machine: nothing was replaced
	}
	return before, nil
}

// PruneBefore keeps the folders of the latest KeepBefore restores.
func PruneBefore(dataDir string) {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return
	}
	var all []string
	for _, e := range entries {
		stamp, ok := strings.CutPrefix(e.Name(), BeforePrefix)
		if _, perr := time.Parse(stampFormat, stamp); ok && perr == nil && e.IsDir() {
			all = append(all, e.Name())
		}
	}
	sort.Strings(all) // UTC timestamps sort in time order
	for len(all) > KeepBefore {
		_ = os.RemoveAll(filepath.Join(dataDir, all[0]))
		all = all[1:]
	}
}
