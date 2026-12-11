package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/federation"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/transcoding"
	"protoflix/server/internal/transcoding/ffmpeg"
)

// jobPreviews makes the seek bar images of a source whose library asks for them.
const jobPreviews = "media.previews"

// enqueuePreviews queues them (one live per source).
func enqueuePreviews(ctx context.Context, q *jobs.Queue, src library.Source) error {
	_, _, err := q.Enqueue(ctx, jobs.EnqueueRequest{
		Type: jobPreviews, Label: "Aperçus des fichiers de " + src.Root, LabelParams: map[string]string{"path": src.Root}, Priority: 20, MaxAttempts: 3,
		IdempotencyKey: "previews:" + src.ID.String(),
		Payload:        analysePayload{SourceID: id.Encode(id.Source, src.ID)},
		Subject:        sourceSubject(src),
	})
	return err
}

// previewFiles is what the catalogue knows of the files to read.
type previewFiles interface {
	PreviewFiles(ctx context.Context, sourceID id.ID) ([]catalog.PreviewFile, error)
	PreviewKeys(ctx context.Context) ([]catalog.PreviewFile, error)
}

// previewLayouts lets the catalogue read previews without knowing how they are made.
type previewLayouts struct {
	store *transcoding.PreviewStore
	// fed brings the sheets of files a linked server shares (ADR 0050).
	fed *federation.Service
}

func (p previewLayouts) Layout(fileID id.ID, size, mtime int64) *catalog.PreviewLayout {
	l := p.store.Layout(fileID, size, mtime)
	if l == nil {
		return nil
	}
	v := catalog.PreviewLayout(*l)
	return &v
}

func (p previewLayouts) SheetPath(fileID id.ID, size, mtime int64, n int) (string, bool) {
	path, ok := p.store.SheetPath(fileID, size, mtime, n)
	if !ok || p.fed == nil {
		return path, ok
	}
	if _, err := os.Stat(path); err == nil {
		return path, true
	}
	// Not here: a sheet of a received file, fetched once from its holder.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if received, err := p.fed.FetchPreviewSheet(ctx, fileID, size, mtime, n); received && err != nil {
		return "", false
	}
	return path, true
}

// fedPreviews is the preview store as the links see it.
type fedPreviews struct{ store *transcoding.PreviewStore }

func (p fedPreviews) Layout(fileID id.ID, size, mtime int64) *federation.PreviewLayout {
	l := p.store.Layout(fileID, size, mtime)
	if l == nil {
		return nil
	}
	v := federation.PreviewLayout(*l)
	return &v
}

func (p fedPreviews) Put(fileID id.ID, size, mtime int64, l federation.PreviewLayout) error {
	return p.store.PutLayout(fileID, size, mtime, transcoding.PreviewLayout(l))
}

func (p fedPreviews) SheetFile(fileID id.ID, size, mtime int64, n int) string {
	return p.store.SheetFile(fileID, size, mtime, n)
}

func previewHandlers(libs *library.Service, files previewFiles, store *transcoding.PreviewStore) []jobs.HandlerSpec {
	if libs == nil || store == nil {
		return nil
	}
	return []jobs.HandlerSpec{{Type: jobPreviews, LocalOnly: true, Timeout: 24 * time.Hour,
		Handler: func(ctx context.Context, l jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
			var in analysePayload
			if err := json.Unmarshal(l.Payload, &in); err != nil {
				return nil, jobs.Permanent("bad_payload", err)
			}
			srcID, err := id.Decode(id.Source, in.SourceID)
			if err != nil {
				return nil, jobs.Permanent("bad_payload", err)
			}
			_, src, err := libs.LibraryOf(ctx, srcID)
			if err != nil {
				return nil, jobs.Permanent("source_gone", err)
			}
			if src.State != storage.Online {
				return nil, jobs.Permanent("source_offline", errors.New("the source is offline: previews follow the next scan"))
			}
			list, err := files.PreviewFiles(ctx, src.ID)
			if err != nil {
				return nil, err
			}
			out := struct {
				Made    int  `json:"made"`
				Failed  int  `json:"failed"`
				NoRoom  bool `json:"no_room,omitempty"`
				Skipped int  `json:"skipped,omitempty"`
			}{}
			for i, f := range list {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				// Switched off meanwhile: what is made stays, nothing new.
				if cur, _, err := libs.LibraryOf(ctx, srcID); err != nil || !cur.PreviewsEnabled {
					return json.Marshal(out)
				}
				// Profile 5 has no picture without Dolby Vision processing:
				// ProtoFlix's tone filter gives it, or the file gets none.
				s := transcoding.PreviewSource{FileID: f.FileID, Size: f.Size, MTime: f.MTime, Root: src.Root, RelPath: f.RelPath,
					VideoIndex: f.VideoIndex, Width: f.Width, Height: f.Height, DurationMs: f.DurationMs,
					ToneMap: f.HDR == string(ma.HDR10) || f.HDR == string(ma.HLG) || f.HDR == string(ma.DolbyVision),
					HLG:     f.HDR == string(ma.HLG), DoVi: f.HDR == string(ma.DolbyVision) && f.DVProfile == 5}
				if store.Settled(s) {
					continue
				}
				err := store.Generate(ctx, s)
				switch {
				case errors.Is(err, transcoding.ErrPreviewsFull):
					out.NoRoom = true
				case ctx.Err() != nil:
					return nil, ctx.Err()
				case err != nil:
					out.Failed++
				default:
					out.Made++
				}
				if out.NoRoom {
					return json.Marshal(out)
				}
				if p != nil {
					p(float64(i+1) / float64(len(list)))
				}
			}
			all, err := files.PreviewKeys(ctx)
			if err != nil {
				return nil, err
			}
			keep := make(map[string]bool, len(all))
			for _, f := range all {
				keep[transcoding.PreviewKey(f.FileID, f.Size, f.MTime)] = true
			}
			if err := store.Purge(keep); err != nil {
				return nil, err
			}
			return json.Marshal(out)
		}}}
}

// withoutOldEngines sets aside an FFmpeg too old to work with: used anyway, it would
// mark every file of a library unreadable. Files stay as they are until it is updated.
func withoutOldEngines(ctx context.Context, cfg config.Config, log *slog.Logger) config.Config {
	for _, tool := range []struct {
		name string
		path *string
	}{{"ffmpeg", &cfg.FFmpegPath}, {"ffprobe", &cfg.FFprobePath}} {
		if *tool.path == "" {
			continue
		}
		if v, old := ffmpeg.TooOld(ctx, *tool.path); old {
			log.ErrorContext(ctx, "media engine too old: nothing is analysed or converted until it is updated", slog.String("tool", tool.name),
				slog.String("version", v), slog.String("minimum", ffmpeg.MinimumVersion), slog.String("path", *tool.path))
			*tool.path = ""
		}
	}
	return cfg
}
