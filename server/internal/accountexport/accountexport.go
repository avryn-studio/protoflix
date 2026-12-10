// Package accountexport gives an account a copy of its data (audit V1, 7.6; the
// right of access): what the database keeps on it, and the files of its private
// space, in one ZIP archive. The archive is made in the background, kept a week
// for the account alone, then removed (decided by the owner, 2026-12-10).
package accountexport

import (
	"archive/zip"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// Keep is how long an archive stays to be downloaded.
const Keep = 7 * 24 * time.Hour

// Error is a refusal with its API code.
type Error struct {
	Code    string
	Status  int
	Message string
}

func (e *Error) Error() string     { return e.Message }
func (e *Error) ErrorCode() string { return e.Code }
func (e *Error) HTTPStatus() int   { return e.Status }

// ErrNotReady: no archive to download.
var ErrNotReady = &Error{"export_not_ready", 404, "no archive of your data is ready"}

// Reserve is what an archive leaves free on the disk, as downloads and
// conversions do: the database lives there too.
const Reserve = 10 << 30

// ErrNoRoom: the archive would leave the disk too full.
var ErrNoRoom = errors.New("accountexport: not enough free space for the archive")

// ErrBusy: an archive is being made already.
var ErrBusy = &Error{"export_busy", 409, "an archive of your data is being made"}

type Options struct {
	// Dir keeps the archives: only the server's account reads it.
	Dir string
	// Rows reads what the database keeps on an account.
	Rows func(ctx context.Context, account id.ID) (map[string][]map[string]any, error)
	// Files is the folder of an account's private space ("" for none).
	Files   func(account id.ID) string
	Version string
	Now     func() time.Time
	Log     *slog.Logger
}

// State is where an account's archive stands.
type State struct {
	State     string    `json:"state"` // none, preparing, ready, failed
	Size      int64     `json:"size,omitempty"`
	ReadyAt   time.Time `json:"ready_at,omitzero"`
	ExpiresAt time.Time `json:"expires_at,omitzero"`
	// Reason says why it failed: no_room, or error.
	Reason string `json:"reason,omitempty"`
}

type Service struct {
	o       Options
	mu      sync.Mutex
	running map[id.ID]bool
	failed  map[id.ID]string
	sem     chan struct{} // one archive at a time: they read the whole disk
}

func New(o Options) (*Service, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, err
	}
	s := &Service{o: o, running: map[id.ID]bool{}, failed: map[id.ID]string{}, sem: make(chan struct{}, 1)}
	// What a stop cut short is not an archive.
	parts, _ := filepath.Glob(filepath.Join(o.Dir, "*.part"))
	for _, p := range parts {
		_ = os.Remove(p)
	}
	s.Purge()
	return s, nil
}

func (s *Service) file(account id.ID) string {
	return filepath.Join(s.o.Dir, hex.EncodeToString(account.Bytes())+".zip")
}

// Purge removes the archives older than Keep.
func (s *Service) Purge() int {
	n := 0
	list, _ := filepath.Glob(filepath.Join(s.o.Dir, "*.zip"))
	for _, p := range list {
		if st, err := os.Stat(p); err == nil && s.o.Now().Sub(st.ModTime()) > Keep {
			if os.Remove(p) == nil {
				n++
			}
		}
	}
	return n
}

// Remove forgets an account's archive: the account is deleted.
func (s *Service) Remove(account id.ID) error {
	err := os.Remove(s.file(account))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Status says where the account's archive stands.
func (s *Service) Status(account id.ID) State {
	s.mu.Lock()
	running, failed := s.running[account], s.failed[account]
	s.mu.Unlock()
	if running {
		return State{State: "preparing"}
	}
	st, err := os.Stat(s.file(account))
	if err == nil {
		if s.o.Now().Sub(st.ModTime()) > Keep {
			_ = os.Remove(s.file(account))
		} else {
			return State{State: "ready", Size: st.Size(), ReadyAt: st.ModTime().UTC(), ExpiresAt: st.ModTime().Add(Keep).UTC()}
		}
	}
	if failed != "" {
		return State{State: "failed", Reason: failed}
	}
	return State{State: "none"}
}

// Start makes a new archive in the background; the previous one goes.
func (s *Service) Start(ctx context.Context, account id.ID) (State, error) {
	s.mu.Lock()
	if s.running[account] {
		s.mu.Unlock()
		return State{State: "preparing"}, ErrBusy
	}
	s.running[account] = true
	delete(s.failed, account)
	s.mu.Unlock()
	_ = s.Remove(account)
	go func() {
		ctx := context.WithoutCancel(ctx)
		s.sem <- struct{}{}
		err := s.make(ctx, account)
		<-s.sem
		s.mu.Lock()
		delete(s.running, account)
		switch {
		case errors.Is(err, ErrNoRoom):
			s.failed[account] = "no_room"
		case err != nil:
			s.failed[account] = "error"
		}
		s.mu.Unlock()
		if err != nil {
			s.o.Log.WarnContext(ctx, "account export failed", slog.Any("error", err))
		}
	}()
	return State{State: "preparing"}, nil
}

// Open gives the ready archive, to be closed by the caller.
func (s *Service) Open(account id.ID) (*os.File, State, error) {
	st := s.Status(account)
	if st.State != "ready" {
		return nil, st, ErrNotReady
	}
	f, err := os.Open(s.file(account))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, State{State: "none"}, ErrNotReady
	}
	return f, st, err
}

const readme = `Vos données sur ce serveur ProtoFlix
=====================================

data.json   ce que la base de données garde sur votre compte, table par table :
            profil, préférences, appareils et sessions, historique, listes,
            progression, notifications, liens entre serveurs, journal de vos actions.
            Les entrées « _named/… » nomment ce que vos lignes désignent hors de
            vos données (le titre d'un film regardé, par exemple).
            Ne sont pas copiés : ce qui prouve votre identité (empreinte du mot de
            passe, jetons, clés, secrets chiffrés), qui ne servirait qu'à un voleur.
files/      les fichiers de votre espace privé, tels que vous les avez envoyés.

Dates : millisecondes depuis le 1er janvier 1970 (UTC). Identifiants en hexadécimal.
`

func (s *Service) make(ctx context.Context, account id.ID) (err error) {
	rows, err := s.o.Rows(ctx, account)
	if err != nil {
		return err
	}
	final := s.file(account)
	part := final + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			_ = os.Remove(part)
		}
	}()
	z := zip.NewWriter(f)
	now := s.o.Now().UTC()
	add := func(name string, method uint16) (io.Writer, error) {
		return z.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: now})
	}
	w, err := add("LISEZMOI.txt", zip.Deflate)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, readme); err != nil {
		return err
	}
	if w, err = add("data.json", zip.Deflate); err != nil {
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{"exported_at": now, "server_version": s.o.Version,
		"account": hex.EncodeToString(account.Bytes()), "tables": rows}); err != nil {
		return err
	}
	if s.o.Files != nil {
		if dir := s.o.Files(account); dir != "" {
			if free, ok := storage.FreeBytes(s.o.Dir); ok && free-dirSize(dir) < Reserve {
				return ErrNoRoom
			}
			if err := addFiles(z, dir, now); err != nil {
				return err
			}
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(part, final)
}

// addFiles copies the private space through an os.Root: a link there leads
// nowhere else.
func addFiles(z *zip.Writer, dir string, now time.Time) error {
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() || strings.HasSuffix(name, ".part") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		src, err := root.Open(name)
		if err != nil {
			return err
		}
		defer src.Close()
		h := &zip.FileHeader{Name: path.Join("files", filepath.ToSlash(name)), Method: zip.Store, Modified: info.ModTime()}
		if h.Modified.IsZero() {
			h.Modified = now
		}
		w, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		if _, err := io.Copy(w, src); err != nil {
			return fmt.Errorf("accountexport: %s: %w", name, err)
		}
		return nil
	})
}

func dirSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if st, err := d.Info(); err == nil {
				n += st.Size()
			}
		}
		return nil
	})
	return n
}
