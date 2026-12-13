package transcoding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/yield"
)

// What a sheet of previews holds: one small image every interval, read along
// the seek bar. A two-hour film takes eight sheets, a few megabytes.
const (
	PreviewInterval = 10 // seconds
	previewWidth    = 320
	previewColumns  = 10
	previewRows     = 10
	previewVersion  = "v1" // changes when the same input gives another output
	previewManifest = "manifest.json"
	previewFailed   = ".failed"
)

// PreviewSource is a video file to read previews from. Size and MTime are part
// of the key: a replaced file gets new previews.
type PreviewSource struct {
	FileID        id.ID
	Size, MTime   int64
	Root, RelPath string
	VideoIndex    int
	Width, Height int
	DurationMs    int64
	ToneMap       bool // HDR source: previews are made for ordinary screens
	// HLG: that HDR is HLG, not PQ.
	HLG bool
	// DoVi: Dolby Vision profile 5, whose picture only exists reshaped by
	// each frame's RPU: ProtoFlix's tone filter or no previews.
	DoVi bool
}

// PreviewLayout says how a sheet is cut.
type PreviewLayout struct {
	IntervalMs int64 `json:"interval_ms"`
	TileWidth  int   `json:"tile_width"`
	TileHeight int   `json:"tile_height"`
	Columns    int   `json:"columns"`
	Rows       int   `json:"rows"`
	Frames     int   `json:"frames"`
	Sheets     int   `json:"sheets"`
}

// PreviewGenerator writes sheet001.jpg, sheet002.jpg… in dir. It blocks until
// the end.
type PreviewGenerator interface {
	GeneratePreviews(ctx context.Context, src PreviewSource, l PreviewLayout, dir string) error
}

// PreviewOptions configure a PreviewStore.
type PreviewOptions struct {
	Dir      string
	MaxTotal int64 // past this, nothing new is generated; default 2 GiB
	Logger   *slog.Logger
}

// ErrPreviewsFull stops generating: the room given to previews is used.
var ErrPreviewsFull = errors.New("transcoding: no room left for previews")

// PreviewStore makes and keeps previews, one file at a time: they read a whole
// film and wait for no one.
type PreviewStore struct {
	gen  PreviewGenerator
	o    PreviewOptions
	slot chan struct{}
}

// NewPreviewStore prepares the directory and removes unfinished work.
func NewPreviewStore(gen PreviewGenerator, o PreviewOptions) (*PreviewStore, error) {
	if o.MaxTotal <= 0 {
		o.MaxTotal = 2 << 30
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("transcoding: %w", err)
	}
	entries, err := os.ReadDir(o.Dir)
	if err != nil {
		return nil, fmt.Errorf("transcoding: %w", err)
	}
	for _, d := range entries {
		if strings.HasSuffix(d.Name(), partSuffix) {
			_ = os.RemoveAll(filepath.Join(o.Dir, d.Name()))
		}
	}
	return &PreviewStore{gen: gen, o: o, slot: make(chan struct{}, 1)}, nil
}

// PreviewKey names what a file's previews are kept under.
func PreviewKey(fileID id.ID, size, mtime int64) string {
	return fmt.Sprintf("%s-%x-%x-%s", fileID, size, mtime, previewVersion)
}

// previewTimeout stops work on one file: only key frames are read, this is
// generous even for a long film from a slow disk.
const previewTimeout = 2 * time.Hour

// previewMaxTileHeight is twice the width: taller is not a real picture, and
// ten rows of a stream announced as 2×8192 would be an enormous frame.
const previewMaxTileHeight = previewWidth * 2

func layoutOf(src PreviewSource) PreviewLayout {
	h := previewWidth * 9 / 16
	if src.Width > 0 && src.Height > 0 {
		h = previewWidth * src.Height / src.Width
	}
	h = min(h, previewMaxTileHeight) // announced by the file: it may be absurd
	h = max(h&^1, 2)                 // even, as video filters want it
	frames := int((src.DurationMs + PreviewInterval*1000 - 1) / (PreviewInterval * 1000))
	return PreviewLayout{IntervalMs: PreviewInterval * 1000, TileWidth: previewWidth, TileHeight: h, Columns: previewColumns, Rows: previewRows, Frames: frames}
}

// Layout returns the previews of a file, nil while it has none.
func (s *PreviewStore) Layout(fileID id.ID, size, mtime int64) *PreviewLayout {
	b, err := os.ReadFile(filepath.Join(s.o.Dir, PreviewKey(fileID, size, mtime), previewManifest))
	if err != nil {
		return nil
	}
	var l PreviewLayout
	if json.Unmarshal(b, &l) != nil || l.Sheets < 1 {
		return nil
	}
	return &l
}

// SheetPath returns the file of sheet n, from 1.
func (s *PreviewStore) SheetPath(fileID id.ID, size, mtime int64, n int) (string, bool) {
	l := s.Layout(fileID, size, mtime)
	if l == nil || n < 1 || n > l.Sheets {
		return "", false
	}
	return filepath.Join(s.o.Dir, PreviewKey(fileID, size, mtime), sheetName(n)), true
}

func sheetName(n int) string { return fmt.Sprintf("sheet%03d.jpg", n) }

// Settled reports a file with nothing left to do: previews made, or the file
// could not give any and is not asked again until it changes.
func (s *PreviewStore) Settled(src PreviewSource) bool {
	key := PreviewKey(src.FileID, src.Size, src.MTime)
	if _, err := os.Stat(filepath.Join(s.o.Dir, key+previewFailed)); err == nil {
		return true
	}
	return s.Layout(src.FileID, src.Size, src.MTime) != nil
}

// Generate makes the previews of a file.
func (s *PreviewStore) Generate(ctx context.Context, src PreviewSource) error {
	select {
	case s.slot <- struct{}{}:
		defer func() { <-s.slot }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := yield.Wait(ctx, 0); err != nil { // someone is watching and needs the machine
		return err
	}
	used := s.used()
	if used >= s.o.MaxTotal {
		return ErrPreviewsFull
	}
	key := PreviewKey(src.FileID, src.Size, src.MTime)
	part := filepath.Join(s.o.Dir, key+partSuffix)
	_ = os.RemoveAll(part)
	if err := os.MkdirAll(part, 0o700); err != nil {
		return fmt.Errorf("transcoding: %w", err)
	}
	defer os.RemoveAll(part)
	ctx, cancel := yield.Timeout(ctx, previewTimeout, yield.Held(ctx))
	defer cancel()
	// The room is checked while FFmpeg writes too, not only before (audit V1, 3.6): a hostile
	// file could make sheets far past it in one go.
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	go watchRoom(ctx, part, min(s.o.MaxTotal-used, maxPreviewsPerFile), stop)
	l := layoutOf(src)
	if err := s.gen.GeneratePreviews(ctx, src, l, part); err != nil {
		if errors.Is(context.Cause(ctx), ErrPreviewsFull) {
			return ErrPreviewsFull
		}
		if errors.Is(err, ErrUnreadable) && ctx.Err() == nil {
			// The same file would fail the same way: not asked again until it changes.
			_ = os.WriteFile(filepath.Join(s.o.Dir, key+previewFailed), nil, 0o600)
		}
		return err
	}
	for l.Sheets = 0; ; l.Sheets++ {
		if _, err := os.Stat(filepath.Join(part, sheetName(l.Sheets+1))); err != nil {
			break
		}
	}
	if l.Sheets == 0 {
		_ = os.WriteFile(filepath.Join(s.o.Dir, key+previewFailed), nil, 0o600)
		return fmt.Errorf("%w: no preview came out", ErrUnreadable)
	}
	l.Frames = min(l.Frames, l.Sheets*l.Columns*l.Rows)
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(part, previewManifest), b, 0o600); err != nil {
		return fmt.Errorf("transcoding: %w", err)
	}
	final := filepath.Join(s.o.Dir, key)
	_ = os.RemoveAll(final)
	if err := os.Rename(part, final); err != nil {
		return fmt.Errorf("transcoding: %w", err)
	}
	return nil
}

// maxPreviewsPerFile bounds one file's previews, whatever room is left: a film's sheets take a
// few tens of MB.
const maxPreviewsPerFile = 512 << 20

// roomCheck is how often the work folder is measured while previews are made.
var roomCheck = 2 * time.Second

// watchRoom stops the work when dir grows past room.
func watchRoom(ctx context.Context, dir string, room int64, stop context.CancelCauseFunc) {
	t := time.NewTicker(roomCheck)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if dirSize(dir) > room {
				stop(ErrPreviewsFull)
				return
			}
		}
	}
}

func (s *PreviewStore) used() int64 { return dirSize(s.o.Dir) }

// Purge forgets what belongs to no key given: files removed or replaced.
func (s *PreviewStore) Purge(keep map[string]bool) error {
	s.slot <- struct{}{}
	defer func() { <-s.slot }()
	entries, err := os.ReadDir(s.o.Dir)
	if err != nil {
		return fmt.Errorf("transcoding: %w", err)
	}
	for _, d := range entries {
		if !keep[strings.TrimSuffix(d.Name(), previewFailed)] {
			_ = os.RemoveAll(filepath.Join(s.o.Dir, d.Name()))
		}
	}
	return nil
}

// PutLayout keeps the layout of images made by another server (a linked one,
// ADR 0050): its sheets arrive later, one by one, at SheetFile.
func (s *PreviewStore) PutLayout(fileID id.ID, size, mtime int64, l PreviewLayout) error {
	dir := filepath.Join(s.o.Dir, PreviewKey(fileID, size, mtime))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("transcoding: %w", err)
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, previewManifest+".tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("transcoding: %w", err)
	}
	return os.Rename(tmp, filepath.Join(dir, previewManifest))
}

// SheetFile is where sheet n of a file is kept, whether it is there or not.
func (s *PreviewStore) SheetFile(fileID id.ID, size, mtime int64, n int) string {
	return filepath.Join(s.o.Dir, PreviewKey(fileID, size, mtime), sheetName(n))
}
