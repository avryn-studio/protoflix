package transcoding

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
)

// Previews on a remote worker (ADR 0020, V2 step 3c). The worker makes a
// file's sheets in its own folder, sends them packed in one tar, and the
// coordinator checks them against what it knows of the file before keeping
// them: the layout it would have made, real JPEG sheets, no other name.

// JobPreviews makes the previews of one source's files.
const JobPreviews = "media.previews"

// RemotePreviewsJob is what a worker is given for previews.
type RemotePreviewsJob struct {
	SourceID string `json:"source_id"`
	Root     string `json:"root"`
}

// RemotePreviewsNext is the coordinator's answer to "next": the files whose
// previews are to be made, with its folder; Skipped could give none.
type RemotePreviewsNext struct {
	Files   []PreviewSource `json:"files"`
	Skipped int             `json:"skipped"`
}

// RemotePreviewsAnswer tells the worker to go on or to stop.
type RemotePreviewsAnswer struct {
	Stop   bool `json:"stop,omitempty"`    // switched off meanwhile, or no room left
	NoRoom bool `json:"no_room,omitempty"` // the coordinator's room for previews is used
}

// RemotePreviewsResult counts a worker's pass, as the local one does.
type RemotePreviewsResult struct {
	Made    int  `json:"made"`
	Failed  int  `json:"failed"`
	NoRoom  bool `json:"no_room,omitempty"`
	Skipped int  `json:"skipped,omitempty"`
}

// RemotePreviewFile names a file in a call.
type RemotePreviewFile struct {
	FileID id.ID `json:"file_id"`
}

// HasRoom reports whether n more bytes of previews fit.
func (s *PreviewStore) HasRoom(n int64) bool { return s.used()+n <= s.o.MaxTotal }

// MarkFailed notes a file that gives no previews: not asked again until it changes.
func (s *PreviewStore) MarkFailed(src PreviewSource) error {
	return os.WriteFile(filepath.Join(s.o.Dir, PreviewKey(src.FileID, src.Size, src.MTime)+previewFailed), nil, 0o600)
}

// Remove forgets a file's previews.
func (s *PreviewStore) Remove(src PreviewSource) {
	_ = os.RemoveAll(filepath.Join(s.o.Dir, PreviewKey(src.FileID, src.Size, src.MTime)))
}

// PackPreviews writes the made previews of src (manifest and sheets) as a tar at path.
func (s *PreviewStore) PackPreviews(src PreviewSource, path string) error {
	dir := filepath.Join(s.o.Dir, PreviewKey(src.FileID, src.Size, src.MTime))
	l := s.Layout(src.FileID, src.Size, src.MTime)
	if l == nil {
		return errors.New("transcoding: no previews to pack")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("transcoding: %w", err)
	}
	tw := tar.NewWriter(f)
	names := []string{previewManifest}
	for n := 1; n <= l.Sheets; n++ {
		names = append(names, sheetName(n))
	}
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err == nil {
			err = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(b)), Typeflag: tar.TypeReg})
		}
		if err == nil {
			_, err = tw.Write(b)
		}
		if err != nil {
			f.Close()
			return fmt.Errorf("transcoding: pack previews: %w", err)
		}
	}
	if err := tw.Close(); err != nil {
		f.Close()
		return fmt.Errorf("transcoding: pack previews: %w", err)
	}
	return f.Close()
}

// ErrBadPreviews: what a worker sent is not previews of this file.
var ErrBadPreviews = errors.New("transcoding: the previews sent do not match the file")

var sheetRe = regexp.MustCompile(`^sheet(\d{3})\.jpg$`)

// maxSheet bounds one sheet: a hundred tiles of 320 px wide, as JPEG.
const maxSheet = 32 << 20

// Install keeps previews a worker made of src, packed by PackPreviews, once
// checked: the layout this server would make, every sheet a JPEG, nothing
// else. It returns ErrPreviewsFull past the room given to previews.
func (s *PreviewStore) Install(src PreviewSource, packed string) error {
	s.slot <- struct{}{}
	defer func() { <-s.slot }()
	info, err := os.Stat(packed)
	if err != nil {
		return fmt.Errorf("transcoding: %w", err)
	}
	if info.Size() > maxPreviewsPerFile {
		return fmt.Errorf("%w: %d bytes", ErrBadPreviews, info.Size())
	}
	if !s.HasRoom(info.Size()) {
		return ErrPreviewsFull
	}
	f, err := os.Open(packed)
	if err != nil {
		return fmt.Errorf("transcoding: %w", err)
	}
	defer f.Close()
	key := PreviewKey(src.FileID, src.Size, src.MTime)
	part := filepath.Join(s.o.Dir, key+partSuffix)
	_ = os.RemoveAll(part)
	if err := os.MkdirAll(part, 0o700); err != nil {
		return fmt.Errorf("transcoding: %w", err)
	}
	defer os.RemoveAll(part)

	var got *PreviewLayout
	sheets := map[int]bool{}
	tr := tar.NewReader(f)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("%w: %v", ErrBadPreviews, err)
		}
		if h.Typeflag != tar.TypeReg || h.Size < 0 || h.Size > maxSheet {
			return fmt.Errorf("%w: entry %q", ErrBadPreviews, h.Name)
		}
		b, err := io.ReadAll(io.LimitReader(tr, h.Size))
		if err != nil || int64(len(b)) != h.Size {
			return fmt.Errorf("%w: short entry %q", ErrBadPreviews, h.Name)
		}
		switch m := sheetRe.FindStringSubmatch(h.Name); {
		case h.Name == previewManifest && got == nil:
			var l PreviewLayout
			if err := json.Unmarshal(b, &l); err != nil {
				return fmt.Errorf("%w: manifest: %v", ErrBadPreviews, err)
			}
			got = &l
		case m != nil:
			var n int
			fmt.Sscanf(m[1], "%d", &n)
			if n < 1 || sheets[n] || !bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}) {
				return fmt.Errorf("%w: sheet %q", ErrBadPreviews, h.Name)
			}
			sheets[n] = true
		default:
			return fmt.Errorf("%w: entry %q", ErrBadPreviews, h.Name)
		}
		if err := os.WriteFile(filepath.Join(part, h.Name), b, 0o600); err != nil {
			return fmt.Errorf("transcoding: %w", err)
		}
	}
	want := layoutOf(src)
	if got == nil || got.IntervalMs != want.IntervalMs || got.TileWidth != want.TileWidth || got.TileHeight != want.TileHeight ||
		got.Columns != want.Columns || got.Rows != want.Rows || got.Sheets < 1 || got.Sheets != len(sheets) ||
		got.Frames < 1 || got.Frames > want.Frames || got.Frames > got.Sheets*got.Columns*got.Rows ||
		(got.Sheets-1)*got.Columns*got.Rows >= got.Frames {
		return fmt.Errorf("%w: layout", ErrBadPreviews)
	}
	for n := 1; n <= got.Sheets; n++ {
		if !sheets[n] {
			return fmt.Errorf("%w: sheet %d missing", ErrBadPreviews, n)
		}
	}
	final := filepath.Join(s.o.Dir, key)
	_ = os.RemoveAll(final)
	if err := os.Rename(part, final); err != nil {
		return fmt.Errorf("transcoding: %w", err)
	}
	return nil
}

// RemotePreviewsHandler makes previews on a worker. store is the worker's own,
// a work folder: each file's previews leave it once sent.
func RemotePreviewsHandler(store *PreviewStore, mapRoot func(string) (string, bool), dir string,
	upload func(ctx context.Context, job id.ID, path string) error,
	call func(ctx context.Context, job id.ID, op string, in, out any) error) jobs.Handler {
	return func(ctx context.Context, l jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
		var rj RemotePreviewsJob
		if err := json.Unmarshal(l.Payload, &rj); err != nil {
			return nil, jobs.Permanent("bad_payload", err)
		}
		local, ok := mapRoot(rj.Root)
		if !ok {
			return nil, jobs.Retryable("source_not_here", fmt.Errorf("no local folder for %s", rj.Root))
		}
		var next RemotePreviewsNext
		if err := call(ctx, l.JobID, "next", struct{}{}, &next); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		packed := filepath.Join(dir, l.JobID.String()+".tar")
		defer os.Remove(packed)
		out := RemotePreviewsResult{Skipped: next.Skipped}
		for i, src := range next.Files {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			mine := src
			mine.Root = local
			err := store.Generate(ctx, mine)
			var ans RemotePreviewsAnswer
			switch {
			case ctx.Err() != nil:
				return nil, ctx.Err()
			case errors.Is(err, ErrUnreadable):
				out.Failed++
				store.Remove(mine)
				_ = os.Remove(filepath.Join(store.o.Dir, PreviewKey(mine.FileID, mine.Size, mine.MTime)+previewFailed))
				if err := call(ctx, l.JobID, "failed", RemotePreviewFile{FileID: src.FileID}, &ans); err != nil {
					return nil, err
				}
			case err != nil:
				// Out of room here, or FFmpeg stopped: this file only.
				out.Failed++
			default:
				err := store.PackPreviews(mine, packed)
				store.Remove(mine)
				if err == nil {
					err = upload(ctx, l.JobID, packed)
				}
				if err == nil {
					err = call(ctx, l.JobID, "sheets", RemotePreviewFile{FileID: src.FileID}, &ans)
				}
				if err != nil {
					return nil, err
				}
				if !ans.NoRoom {
					out.Made++
				}
			}
			if ans.NoRoom {
				out.NoRoom = true
			}
			if ans.Stop {
				return json.Marshal(out)
			}
			if p != nil {
				p(float64(i+1) / float64(len(next.Files)))
			}
		}
		return json.Marshal(out)
	}
}
