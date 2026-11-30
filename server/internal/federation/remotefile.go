package federation

import (
	"context"
	"errors"
	"io"
	"net/http"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// A received file read whole by this server for one of its accounts: a title
// kept on a phone (ADR 0050). The holder serves it with Range, to a link that
// may copy it: a file on a phone is a copy.

// LinkedFile says whether a local file stands for one a link shares, and what
// the link allows for its work.
func (s *Service) LinkedFile(ctx context.Context, localFile id.ID) (linked bool, lv Level, err error) {
	r, err := s.store.RemoteOf(ctx, "file", localFile)
	if errors.Is(err, ErrNotFound) {
		return false, LevelNone, nil
	}
	if err != nil {
		return false, LevelNone, err
	}
	lv, err = s.store.LevelOfFile(ctx, localFile)
	if err != nil {
		return true, LevelNone, err
	}
	if l, err := s.store.Link(ctx, r.LinkID); err != nil || l.State != StateActive {
		return true, LevelNone, nil
	}
	return true, lv, nil
}

// OpenLinkedFile reads a received file from the server that shares it.
func (s *Service) OpenLinkedFile(ctx context.Context, localFile id.ID, size int64) (io.ReadSeekCloser, error) {
	r, err := s.store.RemoteOf(ctx, "file", localFile)
	if err != nil {
		return nil, err
	}
	l, err := s.store.Link(ctx, r.LinkID)
	if err != nil || l.State != StateActive {
		return nil, ErrNotFound
	}
	return &remoteFile{ctx: ctx, s: s, link: l, path: "/api/v1/federation/peer/files/" + id.Encode(id.File, r.RemoteID), size: size}, nil
}

// handleFileWhole serves a file this server shares, with Range, to a link
// that may copy its work.
func (s *Service) handleFileWhole(w http.ResponseWriter, r *http.Request, c *peerCall) {
	done, ok := s.transfer(r.Context(), c)
	if !ok {
		writePeerError(w, ErrTooManyRuns)
		return
	}
	defer done()
	fid, err := id.Decode(id.File, r.PathValue("file"))
	if err != nil {
		writePeerError(w, ErrNotFound)
		return
	}
	item, _, _, err := s.store.FileState(r.Context(), fid)
	if err != nil {
		writePeerError(w, ErrNotFound)
		return
	}
	if _, lv, err := s.level(r.Context(), c, item); err != nil {
		writePeerError(w, err)
		return
	} else if lv == LevelNone {
		writePeerError(w, ErrNotShared)
		return
	} else if !lv.AtLeast(LevelCopy) {
		writePeerError(w, ErrCopyDenied)
		return
	}
	src, err := s.store.FileSource(r.Context(), fid)
	if err != nil {
		writePeerError(w, ErrNotFound)
		return
	}
	root, err := storage.OpenRoot(src.Root)
	if err != nil {
		writePeerError(w, newErr(http.StatusServiceUnavailable, "storage_offline", "the disk holding this file is offline"))
		return
	}
	defer root.Close()
	file, err := root.Open(src.RelPath)
	if err != nil {
		writePeerError(w, ErrNotFound)
		return
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil {
		writePeerError(w, ErrNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(s.paced(w, r, c.link), r, "", st.ModTime(), file)
}
