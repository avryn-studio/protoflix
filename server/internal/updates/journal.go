package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// An update cut short (power, a kill) must not leave half a server (audit V1,
// 8.1). Before anything is replaced, a journal says which version was being
// left for which; it goes once the installation is healthy or undone. Found at
// the next start (protoflix-update-recover.service at boot, and Main), it is
// finished: the new version is kept if it is whole and answers, else the old one
// comes back. For a .deb, the package of the version in place is kept, so that
// going back goes through dpkg and leaves its records right, not files copied
// under a package that says otherwise.

const (
	journalFile = "journal.json"
	// keptDeb: the .deb of the version installed; keptVersion its version.
	keptDeb     = "installed.deb"
	keptVersion = "installed.version"
)

type journal struct {
	From    string    `json:"from"`
	To      string    `json:"to"`
	Started time.Time `json:"started"`
}

// journaled: whether this installation keeps a journal (not a container: its
// updater recreates it whole).
func (a *Applier) journaled() bool { return a.Keep != "" && a.Layout != LayoutDocker }

// writeSynced writes a small file whole or not at all, and makes it last.
func writeSynced(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if serr := f.Sync(); err == nil {
		err = serr
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	return syncDir(dir)
}

func syncFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	err = f.Sync()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	_ = d.Sync() // not every system syncs a folder (Windows); the rename stands
	return nil
}

func (a *Applier) writeJournal(to string) error {
	if !a.journaled() {
		return nil
	}
	b, err := json.Marshal(journal{From: a.Version, To: to, Started: a.Now().UTC()})
	if err != nil {
		return err
	}
	return writeSynced(filepath.Join(a.Keep, journalFile), b)
}

func (a *Applier) readJournal() (journal, bool, error) {
	var j journal
	if !a.journaled() {
		return j, false, nil
	}
	b, err := os.ReadFile(filepath.Join(a.Keep, journalFile))
	if errors.Is(err, fs.ErrNotExist) {
		return j, false, nil
	}
	if err != nil {
		return j, false, err
	}
	if err := json.Unmarshal(b, &j); err != nil || j.From == "" || j.To == "" {
		// Unreadable: nothing can be decided from it, and it must not block every start.
		_ = a.clearJournal()
		return j, false, fmt.Errorf("updates: the journal of an interrupted update is unreadable: %v", err)
	}
	return j, true, nil
}

func (a *Applier) clearJournal() error {
	if !a.journaled() {
		return nil
	}
	err := os.Remove(filepath.Join(a.Keep, journalFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return syncDir(a.Keep)
}

// keepDeb keeps the package just installed, the one to go back to next time.
func (a *Applier) keepDeb(file, version string) error {
	if !a.journaled() || a.Layout != LayoutDeb {
		return nil
	}
	tmp := filepath.Join(a.Keep, keptDeb+".tmp")
	if err := copyFile(file, tmp, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(a.Keep, keptDeb)); err != nil {
		return err
	}
	return writeSynced(filepath.Join(a.Keep, keptVersion), []byte(version))
}

// keptDebOf gives the kept package when it is of this version, "" otherwise.
func (a *Applier) keptDebOf(version string) string {
	if !a.journaled() || a.Layout != LayoutDeb {
		return ""
	}
	v, err := os.ReadFile(filepath.Join(a.Keep, keptVersion))
	if err != nil || strings.TrimSpace(string(v)) != version {
		return ""
	}
	p := filepath.Join(a.Keep, keptDeb)
	if st, err := os.Lstat(p); err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return p
}

// Recover finishes an update cut short, if the journal says there was one: it
// keeps the new version when it is in place and answers, else goes back to the
// old one. It reports whether there was one.
func (a *Applier) Recover(ctx context.Context) (bool, error) {
	j, ok, err := a.readJournal()
	if !ok {
		return false, err
	}
	r := Result{From: j.From, To: j.To}
	defer func() {
		r.FinishedAt = a.Now().UTC()
		if werr := a.writeResult(r); werr != nil {
			fmt.Fprintln(os.Stderr, "updates: result:", werr)
		}
	}()
	a.Version, a.installing = j.From, j.To
	if a.Layout == LayoutDeb {
		// dpkg refuses everything after an interruption until this has run.
		_ = a.Run(ctx, "dpkg", "--configure", "-a")
	}
	if a.Installed != nil {
		switch v, verr := a.Installed(ctx); {
		case verr != nil: // half there
		case v == j.To:
			if a.Healthy(ctx, j.To) == nil {
				r.OK = true
				// What comes next starts from there, its way back included.
				a.Version = j.To
				err := a.clearJournal()
				_ = os.RemoveAll(a.Work)
				return true, err
			}
		case v == j.From:
			// The old version, and it answers: the base in place is its own, maybe
			// used for weeks since going back failed. The copy is older: only the
			// files are settled, the base is not touched.
			_ = a.start(ctx)
			if a.Healthy(ctx, j.From) != nil {
				break
			}
			if ferr := a.putFilesBack(ctx); ferr != nil {
				fmt.Fprintln(os.Stderr, "updates: files of", j.From, "left as they are:", ferr)
			}
			if err := a.start(ctx); err != nil {
				return true, err // the journal stays, the base too
			}
			r.RolledBack = true
			r.Error = fmt.Sprintf("updates: the update to %s did not end; %s stays, with its database", j.To, j.From)
			err := a.clearJournal()
			_ = os.RemoveAll(a.Work)
			return true, err
		default:
			// Another version was installed by hand since: there is nothing to go back to.
			r.Error = fmt.Sprintf("updates: the update to %s did not end; %s was installed since", j.To, v)
			err := a.clearJournal()
			_ = os.RemoveAll(a.Work)
			return true, err
		}
	}
	a.setAside = true
	err = a.rollBack(ctx)
	if err != nil {
		r.Error = fmt.Sprintf("updates: the update to %s was interrupted, and going back to %s failed: %v", j.To, j.From, err)
		return true, errors.New(r.Error)
	}
	r.RolledBack = true
	r.Error = fmt.Sprintf("updates: the update to %s was interrupted; %s is back", j.To, j.From)
	err = a.clearJournal()
	_ = os.RemoveAll(a.Work)
	return true, err
}
