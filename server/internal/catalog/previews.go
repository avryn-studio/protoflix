package catalog

import (
	"context"
	"fmt"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// PreviewFile is a file previews can be read from.
type PreviewFile struct {
	FileID        id.ID
	RelPath       string
	Size, MTime   int64
	DurationMs    int64
	VideoIndex    int
	Width, Height int
	HDR           string
	DVProfile     int
}

// PreviewLayout says how the sheets of a version are cut.
type PreviewLayout struct {
	IntervalMs int64
	TileWidth  int
	TileHeight int
	Columns    int
	Rows       int
	Frames     int
	Sheets     int
}

// PreviewSource finds the previews of a state of a file.
type PreviewSource interface {
	Layout(fileID id.ID, size, mtime int64) *PreviewLayout
	SheetPath(fileID id.ID, size, mtime int64, n int) (string, bool)
}

// PreviewView tells a player how to read the images of its seek bar: image
// i is on sheet i / (columns × rows), at its place on that sheet.
type PreviewView struct {
	IntervalMs int64    `json:"interval_ms"`
	TileWidth  int      `json:"tile_width"`
	TileHeight int      `json:"tile_height"`
	Columns    int      `json:"columns"`
	Rows       int      `json:"rows"`
	Frames     int      `json:"frames"`
	Sheets     []string `json:"sheets"`
}

// SetPreviews gives where previews are found.
func (s *Service) SetPreviews(src PreviewSource) { s.previews = src }

func (s *Service) previewsOf(itemID id.ID, v *version) *PreviewView {
	if s.previews == nil {
		return nil
	}
	m := v.main
	l := s.previews.Layout(m.FileID, m.Size, m.MTime)
	if l == nil {
		return nil
	}
	out := &PreviewView{IntervalMs: l.IntervalMs, TileWidth: l.TileWidth, TileHeight: l.TileHeight, Columns: l.Columns, Rows: l.Rows, Frames: l.Frames, Sheets: make([]string, l.Sheets)}
	for i := range out.Sheets {
		// The address changes with the file: a player may keep a sheet for good.
		out.Sheets[i] = fmt.Sprintf("/api/v1/items/%s/previews/%s/%d?k=%x-%x", id.Encode(id.Item, itemID), id.Encode(id.Version, v.id), i+1, m.Size, m.MTime)
	}
	return out
}

// PreviewSheet returns a sheet of a version of a work p may see.
func (s *Service) PreviewSheet(ctx context.Context, p identity.Principal, itemID, versionID id.ID, n int) (Image, error) {
	it, _, err := s.visibleRoot(ctx, p, itemID)
	if err != nil {
		return Image{}, err
	}
	if s.previews == nil {
		return Image{}, ErrNotFound
	}
	files, err := s.store.FilesUnder(ctx, []id.ID{it.RootID})
	if err != nil {
		return Image{}, err
	}
	var own []FileInfo
	for _, f := range files {
		if f.ItemID == it.ID {
			own = append(own, f)
		}
	}
	for _, v := range versions(own) {
		if v.id == versionID {
			path, ok := s.previews.SheetPath(v.main.FileID, v.main.Size, v.main.MTime, n)
			if !ok {
				return Image{}, ErrNotFound
			}
			return Image{Path: path, ContentType: "image/jpeg"}, nil
		}
	}
	return Image{}, ErrNotFound
}
