package federation

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"protoflix/server/internal/platform/id"
)

// The images of the seek bar (ADR 0050): the holder makes them; the catalogue
// carries their layout; the receiving server fetches a sheet the first time a
// player asks for it, and keeps it.

// PreviewLayout is how a file's seek bar images are laid out.
type PreviewLayout struct {
	IntervalMs int64 `json:"interval_ms"`
	TileWidth  int   `json:"tile_width"`
	TileHeight int   `json:"tile_height"`
	Columns    int   `json:"columns"`
	Rows       int   `json:"rows"`
	Frames     int   `json:"frames"`
	Sheets     int   `json:"sheets"`
}

// valid: what a player can lay out, from a server that may be wrong.
func (l PreviewLayout) valid() bool {
	return l.IntervalMs >= 1000 && l.TileWidth > 0 && l.TileWidth <= 640 && l.TileHeight > 0 && l.TileHeight <= 1280 &&
		l.Columns > 0 && l.Columns <= 32 && l.Rows > 0 && l.Rows <= 32 && l.Frames > 0 && l.Frames <= 100_000 &&
		l.Sheets > 0 && l.Sheets <= 2000
}

// Previews is where this server keeps seek bar images.
type Previews interface {
	Layout(fileID id.ID, size, mtime int64) *PreviewLayout
	// Put keeps the layout of a received file; its sheets come later.
	Put(fileID id.ID, size, mtime int64, l PreviewLayout) error
	// SheetFile is where sheet n of a file is kept, whether it is there or not.
	SheetFile(fileID id.ID, size, mtime int64, n int) string
}

// SetPreviews gives where seek bar images are kept; nil: this server has none.
func (s *Service) SetPreviews(p Previews) { s.previews = p }

// withPreviews adds the layouts of the files' images to a catalogue made here.
func (s *Service) withPreviews(c *Catalog) {
	if s.previews == nil {
		return
	}
	for i := range c.Items {
		for j := range c.Items[i].Files {
			f := &c.Items[i].Files[j]
			fid, err := id.Decode(id.File, f.ID)
			if err != nil {
				continue
			}
			f.Previews = s.previews.Layout(fid, f.Size, f.MTime)
		}
	}
}

// keepPreviews notes the layouts of a catalogue received on a link.
func (s *Service) keepPreviews(ctx context.Context, l Link, c Catalog) {
	if s.previews == nil {
		return
	}
	for _, it := range c.Items {
		for _, f := range it.Files {
			if f.Previews == nil || !f.Previews.valid() {
				continue
			}
			rem, err := id.Decode(id.File, f.ID)
			if err != nil {
				continue
			}
			local, err := s.store.LocalOf(ctx, l.ID, "file", rem)
			if err != nil {
				continue
			}
			if s.previews.Layout(local, f.Size, f.MTime) == nil {
				_ = s.previews.Put(local, f.Size, f.MTime, *f.Previews)
			}
		}
	}
}

// FetchPreviewSheet brings sheet n of a received file from the server that
// shares it, into its place here. ok false: not a received file.
func (s *Service) FetchPreviewSheet(ctx context.Context, local id.ID, size, mtime int64, n int) (ok bool, err error) {
	if s.previews == nil {
		return false, nil
	}
	r, err := s.store.RemoteOf(ctx, "file", local)
	if err != nil {
		return false, nil
	}
	// The holder checks the share (play or copy) on each sheet.
	l, err := s.store.Link(ctx, r.LinkID)
	if err != nil || l.State != StateActive {
		return true, ErrNotFound
	}
	resp, err := s.stream(ctx, l, http.MethodGet, "/api/v1/federation/peer/files/"+id.Encode(id.File, r.RemoteID)+"/previews/"+strconv.Itoa(n), nil)
	if err != nil {
		return true, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return true, ErrNotFound
	}
	dst := s.previews.SheetFile(local, size, mtime, n)
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return true, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".sheet-*")
	if err != nil {
		return true, err
	}
	written, err := io.Copy(tmp, io.LimitReader(resp.Body, maxSheet+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil && (written == 0 || written > maxSheet) {
		err = ErrPeerRefused
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return true, err
	}
	return true, os.Rename(tmp.Name(), dst)
}

// maxSheet: a sheet of images is a JPEG of a few hundred kilobytes.
const maxSheet = 8 << 20

// handlePreviewSheet serves a sheet of a file this server shares, to a link
// that may play it.
func (s *Service) handlePreviewSheet(w http.ResponseWriter, r *http.Request, c *peerCall) {
	fid, err := id.Decode(id.File, r.PathValue("file"))
	n, nerr := strconv.Atoi(r.PathValue("n"))
	if err != nil || nerr != nil || n < 1 || s.previews == nil {
		writePeerError(w, ErrNotFound)
		return
	}
	item, size, mtime, err := s.store.FileState(r.Context(), fid)
	if err != nil {
		writePeerError(w, ErrNotFound)
		return
	}
	if _, lv, err := s.level(r.Context(), c, item); err != nil || (lv != LevelPlay && lv != LevelCopy) {
		writePeerError(w, ErrNotFound)
		return
	}
	l := s.previews.Layout(fid, size, mtime)
	if l == nil || n > l.Sheets {
		writePeerError(w, ErrNotFound)
		return
	}
	f, err := os.Open(s.previews.SheetFile(fid, size, mtime, n))
	if err != nil {
		writePeerError(w, ErrNotFound)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.Copy(s.paced(w, r, c.link), io.LimitReader(f, maxSheet))
}
