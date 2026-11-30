package catalog

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

var (
	// ErrNeedConfirm: deleting needs X-Confirm-Delete: item.
	ErrNeedConfirm = &Error{"confirmation_required", 428, "deleting needs X-Confirm-Delete: item"}
	errNotAMovie   = &Error{"not_a_movie", 422, "only a film can be deleted"}
	errArriving    = &Error{"still_arriving", 409, "the film is still downloading"}
	// A film a linked server shares is its own: removed there (ADR 0050).
	errShared = &Error{"shared_by_link", 409, "this title is shared by a linked server: its file is changed there"}
)

// Delete removes a film from the disk, every file of every edition, and so
// from the library (admin). It cannot be undone: the caller confirmed with
// confirm == "item". A file already gone is not an error; a source that
// cannot be written stops the deletion, and what was removed stays removed.
func (s *Service) Delete(ctx context.Context, p identity.Principal, itemID id.ID, confirm string) error {
	if !p.IsAdmin() {
		return errForbidden
	}
	it, err := s.adminItem(ctx, p, itemID)
	if err != nil {
		return err
	}
	if it.Kind != Movie {
		return errNotAMovie
	}
	if _, shared := s.originsOf(ctx)[it.LibraryID]; shared {
		return errShared
	}
	if confirm != "item" {
		return ErrNeedConfirm
	}
	files, err := s.store.FilesUnder(ctx, []id.ID{itemID})
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.Arriving {
			return errArriving
		}
	}
	done := make([]id.ID, 0, len(files))
	var failed error
	for _, f := range files {
		if err := removeFile(f.SourceRoot, f.RelPath); err != nil {
			failed = err
			break
		}
		done = append(done, f.FileID)
	}
	if len(done) > 0 {
		if err := s.store.MarkFilesDeleted(ctx, done, time.Now().UTC().Truncate(time.Millisecond)); err != nil {
			return err
		}
		if s.onChange != nil {
			s.onChange(it.LibraryID)
		}
	}
	return failed
}

func removeFile(root, rel string) error {
	r, err := storage.OpenRoot(root)
	if err != nil {
		return err
	}
	defer r.Close()
	if err := r.Remove(path.Clean(rel)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
