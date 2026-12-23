package downloads

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// writeRefused: the system does not let the server write there. The folder is
// read-only for it (the unit's ProtectSystem=strict without ReadWritePaths=, a
// Docker volume mounted « :ro »), or belongs to another account.
func writeRefused(err error) bool {
	return errors.Is(err, syscall.EROFS) || errors.Is(err, fs.ErrPermission)
}

// tryWriting writes an empty hidden file where a download would go in a library's
// root, and removes it: the only sure way to know, the rights shown by a share or by the
// unit's sandbox saying nothing.
func tryWriting(libRoot string, downloadID id.ID) error {
	root, err := os.OpenRoot(libRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	// Beside the staging folder when there is none yet: one made here and then
	// removed could be the one another download has just found.
	name := stagingDir + "-" + downloadID.String() + ".try"
	if st, err := root.Lstat(stagingDir); err == nil && st.IsDir() {
		name = filepath.Join(stagingDir, downloadID.String()+".try")
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	f.Close()
	return root.Remove(name)
}

// cannotFile says, before anything is fetched, that the download could not be
// filed at its end: a film took hours to come, then stopped on this (seen at a
// colleague's, 2026-12-17). Anything else (offline, unknown) is left to the
// steps that already deal with it. Where ProtoFlix chooses the library itself,
// the name may still change the choice: it stops only when none can be written.
func (s *Service) cannotFile(ctx context.Context, d *Download) error {
	if s.o.Libraries == nil {
		return nil
	}
	private, err := s.isPrivate(ctx, d.Library)
	if err != nil {
		return nil
	}
	if private || !d.DestinationAuto {
		src, err := s.destination(ctx, d, private)
		if err != nil || src == nil {
			return nil
		}
		if err := tryWriting(src.Root, d.ID); writeRefused(err) {
			return err
		}
		return nil
	}
	all, err := s.o.Libraries.All(ctx)
	if err != nil {
		return nil
	}
	var refused error
	for _, l := range all {
		if l.Kind == library.Private || l.Kind == library.Books || s.o.MayDownload == nil && !l.AcceptsDownloads {
			continue
		}
		if s.o.MayDownload != nil {
			if yes, err := s.o.MayDownload(context.WithoutCancel(ctx), d.Owner, l.ID); err != nil || !yes {
				continue
			}
		}
		for _, src := range l.Sources {
			if src.State != storage.Online {
				continue
			}
			err := tryWriting(src.Root, d.ID)
			if !writeRefused(err) {
				return nil
			}
			refused = err
			break // a library files in its first folder online
		}
	}
	return refused
}
