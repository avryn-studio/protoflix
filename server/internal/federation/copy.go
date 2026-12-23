package federation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/guard"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// CopyTitle copies a film or a whole series another server shares into a
// library of this one (ADR 0050, section 5). The other server decides: a
// refusal is kept, and returned.
func (s *Service) CopyTitle(ctx context.Context, p identity.Principal, itemID, libraryID id.ID) (Copy, error) {
	if ok, err := s.sees(ctx, p, itemID); err != nil {
		return Copy{}, err
	} else if !ok {
		return Copy{}, ErrNotFound // over its age limit, or not let into the link
	}
	rem, err := s.store.RemoteOf(ctx, "item", itemID)
	if err != nil {
		return Copy{}, err
	}
	l, err := s.store.Link(ctx, rem.LinkID)
	if err != nil {
		return Copy{}, err
	}
	if l.State != StateActive {
		return Copy{}, ErrSuspended
	}
	if l.AccountID != p.AccountID && !p.IsAdmin() {
		vs, err := s.store.Viewers(ctx, l.ID)
		if err != nil {
			return Copy{}, err
		}
		found := false
		for _, v := range vs {
			found = found || v == p.AccountID
		}
		if !found {
			return Copy{}, ErrNotFound
		}
	}
	if s.o.Destination == nil {
		return Copy{}, ErrForbidden
	}
	root, kind, ok, err := s.o.Destination(ctx, p, libraryID)
	if err != nil {
		return Copy{}, err
	}
	if !ok {
		return Copy{}, newErr(http.StatusForbidden, "forbidden", "This account may not add titles to this library")
	}
	body, _ := json.Marshal(map[string]string{"item": id.Encode(id.Item, rem.RemoteID)})
	cctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	now := s.now()
	c := Copy{ID: id.New(), LinkID: l.ID, AccountID: p.AccountID, RemoteItem: rem.RemoteID, LibraryID: libraryID, State: "queued", CreatedAt: now, UpdatedAt: now}
	var man CopyManifest
	if _, err := s.call(cctx, l, http.MethodPost, "/api/v1/federation/peer/copies", body, &man); err != nil {
		if errors.Is(err, ErrCopyDenied) || errors.Is(err, ErrNotShared) {
			c.State, c.Title, c.Error = "refused", "—", err.(*Error).Code
			_ = s.store.CreateCopy(ctx, c)
			s.audit(ctx, p, "federation.copy_refused", map[string]any{"link": id.Encode(id.Link, l.ID), "item": id.Encode(id.Item, itemID)})
		}
		return Copy{}, err
	}
	if (man.Kind == "movie" && kind != "movies") || (man.Kind == "series" && kind != "series") {
		return Copy{}, ErrInvalid("this library does not take this kind of title")
	}
	if len(man.Files) == 0 || len(man.Files) > 2000 {
		return Copy{}, ErrInvalid("nothing to copy")
	}
	for _, f := range man.Files {
		if _, err := cleanDest(f.Path); err != nil || f.Size < 0 || f.Size > math.MaxInt64-c.BytesTotal {
			return Copy{}, ErrPeerRefused
		}
		c.BytesTotal += f.Size
	}
	// Room for it, with some left: a copy never fills the disk.
	if free, ok := storage.FreeBytes(root); ok && c.BytesTotal > free-2<<30 {
		return Copy{}, newErr(http.StatusInsufficientStorage, "no_room", "Not enough room on the disk of this library for the copy")
	}
	c.Title = clip(man.Title, 200, "?")
	if man.Label != "" {
		c.Title = clip(man.Label, 200, "?")
	}
	if err := s.store.CreateCopy(ctx, c); err != nil {
		return Copy{}, err
	}
	s.audit(ctx, p, "federation.copy_started", map[string]any{"link": id.Encode(id.Link, l.ID), "item": id.Encode(id.Item, itemID)})
	go guard.Do(s.log, "federation copy", func() { s.runCopy(l, c, man, root) })
	return c, nil
}

// cleanDest checks a path a manifest gives: relative, inside, plain names.
func cleanDest(p string) (string, error) {
	if p == "" || len(p) > 1024 || strings.ContainsAny(p, "\\:\x00") || path.IsAbs(p) {
		return "", ErrInvalid("bad path")
	}
	c := path.Clean(p)
	if c != p || c == "." || strings.HasPrefix(c, "../") || c == ".." {
		return "", ErrInvalid("bad path")
	}
	for _, part := range strings.Split(c, "/") {
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, ".") || len(part) > 255 {
			return "", ErrInvalid("bad path")
		}
	}
	return c, nil
}

// folderName is the folder of a work: "Titre (Année)", without characters a
// file system refuses.
func folderName(title string, year *int64) string {
	clean := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || unicode.IsControl(r) {
			return ' '
		}
		return r
	}, title)
	clean = strings.Trim(strings.Join(strings.Fields(clean), " "), ". ")
	if clean == "" {
		clean = "Titre"
	}
	if r := []rune(clean); len(r) > 120 {
		clean = string(r[:120])
	}
	if year != nil {
		clean += " (" + strconv.FormatInt(*year, 10) + ")"
	}
	return clean
}

func (s *Service) runCopy(l Link, c Copy, man CopyManifest, root string) {
	ctx := context.Background()
	c.State = "running"
	_ = s.store.UpdateCopy(ctx, c)
	staging := filepath.Join(root, ".protoflix", "federation", hex.EncodeToString(c.ID.Bytes()))
	ended := false
	fail := func(err error) {
		ended = true
		// A copy asked again starts a new one: what this one brought would stay on the disk (audit V1, 6.7).
		_ = os.RemoveAll(staging)
		c.State, c.Error, c.UpdatedAt = "failed", clip(err.Error(), 200, "error"), s.now()
		var fe *Error
		if errors.As(err, &fe) {
			c.Error = fe.Code
			if fe == ErrCopyDenied || fe == ErrNotShared {
				c.State = "refused"
			}
		}
		_ = s.store.UpdateCopy(ctx, c)
		s.log.Info("federation: copy stopped", slog.String("copy", id.Encode(id.Copy, c.ID)), slog.Any("error", err))
		if s.o.CopyDone != nil {
			s.o.CopyDone(ctx, c, c.Error)
		}
	}
	defer func() {
		if !ended { // it broke: said failed, not running for ever
			fail(errors.New("internal"))
		}
	}()
	if err := os.MkdirAll(staging, 0o750); err != nil {
		fail(err)
		return
	}
	var done int64
	for n, f := range man.Files {
		rel, _ := cleanDest(f.Path)
		part := filepath.Join(staging, filepath.FromSlash(rel)+".part")
		if err := os.MkdirAll(filepath.Dir(part), 0o750); err != nil {
			fail(err)
			return
		}
		if err := s.fetchFile(ctx, l, c, man, n, f, part, done); err != nil {
			fail(err)
			return
		}
		done += f.Size
		c.BytesDone, c.UpdatedAt = done, s.now()
		_ = s.store.UpdateCopy(ctx, c)
	}
	// Into the library: the work's folder, never over a file already there.
	folder := filepath.Join(root, folderName(man.Title, man.Year))
	for _, f := range man.Files {
		rel, _ := cleanDest(f.Path)
		dst := filepath.Join(folder, filepath.FromSlash(rel))
		if _, err := os.Stat(dst); err == nil {
			fail(fmt.Errorf("%s is already in the library", rel))
			return
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			fail(err)
			return
		}
		if err := os.Rename(filepath.Join(staging, filepath.FromSlash(rel)+".part"), dst); err != nil {
			fail(err)
			return
		}
		// The date of the file over there: a copy is the same file, and a
		// complete one, checked; the scan takes it at once.
		if at := time.UnixMilli(f.MTime); f.MTime > 0 && at.Before(time.Now()) {
			_ = os.Chtimes(dst, at, at)
		}
	}
	os.RemoveAll(staging)
	ended = true
	c.State, c.UpdatedAt = "done", s.now()
	_ = s.store.UpdateCopy(ctx, c)
	if s.o.Scan != nil {
		if err := s.o.Scan(ctx, c.LibraryID, folder); err != nil {
			s.log.Warn("federation: copy arrived, scan not started", slog.Any("error", err))
		}
	}
	s.log.Info("federation: copy done", slog.String("copy", id.Encode(id.Copy, c.ID)), slog.Int64("bytes", done))
	paths := make([]string, 0, len(man.Files))
	for _, f := range man.Files {
		paths = append(paths, path.Join(folderName(man.Title, man.Year), f.Path))
	}
	go guard.Do(s.log, "federation copy: progress", func() { s.carryProgress(c, paths) })
	if s.o.CopyDone != nil {
		s.o.CopyDone(ctx, c, "")
	}
}

// fetchFile brings one file, resuming a part already there, and checks its
// SHA-256 when the other server knows it.
func (s *Service) fetchFile(ctx context.Context, l Link, c Copy, man CopyManifest, n int, f CopyFile, part string, before int64) error {
	for attempt := 0; ; attempt++ {
		have := int64(0)
		if st, err := os.Stat(part); err == nil {
			have = st.Size()
		}
		if have > f.Size {
			os.Remove(part)
			have = 0
		}
		if have < f.Size {
			err := s.fetchFrom(ctx, l, c, n, part, have, f.Size, before)
			if err != nil {
				var fe *Error
				if errors.As(err, &fe) && fe != ErrUnreachable || attempt >= 5 {
					return err
				}
				time.Sleep(time.Duration(attempt+1) * 5 * time.Second)
				continue
			}
		}
		if f.SHA256 == "" {
			return nil
		}
		sum, err := fileSum(part)
		if err != nil {
			return err
		}
		if sum == strings.ToLower(f.SHA256) {
			return nil
		}
		os.Remove(part)
		if attempt >= 2 {
			return errors.New("the copy does not match the original (SHA-256)")
		}
	}
}

func (s *Service) fetchFrom(ctx context.Context, l Link, c Copy, n int, part string, have, size, before int64) error {
	h := http.Header{}
	if have > 0 {
		h.Set("Range", "bytes="+strconv.FormatInt(have, 10)+"-")
	}
	resp, err := s.stream(ctx, l, http.MethodGet, "/api/v1/federation/peer/copies/"+id.Encode(id.Item, c.RemoteItem)+"/files/"+strconv.Itoa(n), h)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// Appended only where it was cut: a range that starts elsewhere, or an error answer (416), would be
	// written into the file without anything noticing when no checksum is known (audit V1, 6.7).
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusPartialContent:
		if !strings.HasPrefix(resp.Header.Get("Content-Range"), "bytes "+strconv.FormatInt(have, 10)+"-") {
			return ErrPeerRefused
		}
	default:
		return ErrPeerRefused
	}
	flag := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if have == 0 || resp.StatusCode == http.StatusOK {
		flag = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		have = 0
	}
	out, err := os.OpenFile(part, flag, 0o640)
	if err != nil {
		return err
	}
	buf := make([]byte, 256<<10)
	last := time.Now()
	for have < size {
		k, rerr := resp.Body.Read(buf)
		if k > 0 {
			if int64(k) > size-have {
				k = int(size - have)
			}
			if _, err := out.Write(buf[:k]); err != nil {
				out.Close()
				return err
			}
			have += int64(k)
			if err := s.o.Pace.Down().Wait(ctx, k); err != nil { // gives way to what is watched
				out.Close()
				return err
			}
			if time.Since(last) > 2*time.Second {
				last = time.Now()
				c.BytesDone, c.UpdatedAt = before+have, s.now()
				_ = s.store.UpdateCopy(ctx, c)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			return ErrUnreachable
		}
	}
	if err := out.Close(); err != nil {
		return err
	}
	if have < size {
		return ErrUnreachable
	}
	return nil
}

func fileSum(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// carryProgress: who had started the title here, through the link, goes on
// where they were in the copy (asked by the user, 2026-11-28). The copy's
// files enter the catalogue with the scan: waited for, 15 minutes at most.
func (s *Service) carryProgress(c Copy, paths []string) {
	ctx := context.Background()
	deadline := time.Now().Add(15 * time.Minute)
	for time.Now().Before(deadline) {
		moved, found, err := s.store.CarryProgress(ctx, c.LinkID, c.RemoteItem, c.LibraryID, paths)
		if err != nil {
			s.log.Warn("federation: progress not carried to the copy", slog.String("copy", id.Encode(id.Copy, c.ID)), slog.Any("error", err))
			return
		}
		if found {
			if moved > 0 {
				s.log.Info("federation: progress carried to the copy", slog.String("copy", id.Encode(id.Copy, c.ID)), slog.Int64("positions", moved))
			}
			return
		}
		time.Sleep(5 * time.Second)
	}
}
