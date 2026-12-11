package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"time"

	"protoflix/server/internal/catalog"
	catsqlstore "protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/guardian"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/mediaanalysis"
	masqlstore "protoflix/server/internal/mediaanalysis/sqlstore"
	"protoflix/server/internal/offline"
	offlinestore "protoflix/server/internal/offline/sqlstore"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/transcoding"
	"protoflix/server/internal/workerapi"
)

// remoteParts is what the remote kinds write into.
type remoteParts struct {
	cfg      config.Config
	db       *sqlitedb.DB
	libs     *library.Service
	queue    *jobs.Queue
	catDB    *catsqlstore.Store
	previews *transcoding.PreviewStore
	guard    *guardian.Service
}

// remoteKinds are the jobs remote workers may take, and how their outcome is
// written here (ADR 0020): the conversions for phones (step 3a), the analysis
// of files (3b), previews, markers and the loudness of music (3c). A kind is
// offered only where the same job runs here too.
func remoteKinds(p remoteParts) map[string]workerapi.Kind {
	store := offlinestore.New(p.db)
	dir := offlineDir(p.cfg)
	kinds := map[string]workerapi.Kind{
		offline.JobConvert: {
			Prepare:   offline.PrepareRemote,
			Apply:     offline.ApplyRemote(store, dir, time.Now),
			Failed:    offline.FailedRemote(store),
			MaxOutput: 64 << 30,
			Room:      func(n int64) bool { return offline.RoomFor(dir, n) },
		},
	}
	if p.libs == nil {
		return kinds
	}
	if p.cfg.FFprobePath != "" {
		an := masqlstore.New(p.db)
		kinds[jobAnalyse] = remoteAnalysis(p.libs, an, an, p.queue, p.previews != nil)
	}
	if p.cfg.FFmpegPath != "" && p.catDB != nil {
		kinds[jobMusicLoudness] = remoteLoudness(p.libs, p.catDB, p.guard)
	}
	if p.previews != nil && p.catDB != nil {
		kinds[jobPreviews] = remotePreviews(p.libs, p.catDB, p.previews)
		kinds[jobMarkers] = remoteMarkers(p.libs, p.catDB)
	}
	return kinds
}

// seesAll: the worker sees every online folder of the libraries kept.
func seesAll(ctx context.Context, libs *library.Service, roots []string, keep func(library.Library) bool) bool {
	srcs, err := libs.Sources(ctx)
	if err != nil {
		return false
	}
	for _, s := range srcs {
		if s.State != storage.Online {
			continue
		}
		lib, _, err := libs.LibraryOf(ctx, s.ID)
		if err == nil && keep(lib) && !slices.Contains(roots, s.Root) {
			return false
		}
	}
	return true
}

// remoteLoudness lets a worker that sees every music folder measure tracks.
func remoteLoudness(libs *library.Service, store catalog.LoudnessStore, guard *guardian.Service) workerapi.Kind {
	ex := &catalog.LoudnessExchange{Store: store}
	if guard != nil {
		ex.Busy = guard.Busy
	}
	return workerapi.Kind{
		Prepare: func(ctx context.Context, raw json.RawMessage, roots []string) (json.RawMessage, bool) {
			return raw, seesAll(ctx, libs, roots, func(l library.Library) bool { return l.Kind == library.Music || l.Kind == library.Private })
		},
		Call: func(ctx context.Context, j jobs.Job, c workerapi.Call) (json.RawMessage, error) {
			return ex.Call(ctx, j, c.Op, c.Body)
		},
		Apply: func(_ context.Context, j jobs.Job, result json.RawMessage, _ string) (json.RawMessage, error) {
			ex.Forget(j.ID)
			var r catalog.LoudnessResult
			if err := json.Unmarshal(result, &r); err != nil {
				return nil, jobs.Permanent("bad_result", err)
			}
			return json.Marshal(r)
		},
		Failed: func(_ context.Context, j jobs.Job, _ jobs.JobError) { ex.Forget(j.ID) },
	}
}

// remoteMarkers lets a worker that sees a series library's folders compare its episodes.
func remoteMarkers(libs *library.Service, store catalog.MarkerStore) workerapi.Kind {
	ex := &catalog.MarkerExchange{Store: store}
	libraryOf := func(raw json.RawMessage) (id.ID, error) {
		var in markersPayload
		if err := json.Unmarshal(raw, &in); err != nil {
			return id.ID{}, err
		}
		return id.Decode(id.Library, in.LibraryID)
	}
	return workerapi.Kind{
		Prepare: func(ctx context.Context, raw json.RawMessage, roots []string) (json.RawMessage, bool) {
			lid, err := libraryOf(raw)
			return raw, err == nil && seesAll(ctx, libs, roots, func(l library.Library) bool { return l.ID == lid })
		},
		Call: func(ctx context.Context, j jobs.Job, c workerapi.Call) (json.RawMessage, error) {
			lid, err := libraryOf(j.Payload)
			if err != nil {
				return nil, jobs.Permanent("bad_payload", err)
			}
			return ex.Call(ctx, j, lid, c.Op, c.Body)
		},
		Apply: func(_ context.Context, j jobs.Job, result json.RawMessage, _ string) (json.RawMessage, error) {
			ex.Forget(j.ID)
			var r struct {
				Markers int `json:"markers"`
			}
			if err := json.Unmarshal(result, &r); err != nil {
				return nil, jobs.Permanent("bad_result", err)
			}
			if lid, err := libraryOf(j.Payload); err == nil && r.Markers > 0 {
				libs.CatalogChanged(lid)
			}
			return json.Marshal(r)
		},
		Failed: func(_ context.Context, j jobs.Job, _ jobs.JobError) { ex.Forget(j.ID) },
	}
}

// remotePreviews lets a worker that sees a source's folder make its previews;
// each file's sheets are checked here before they are kept.
func remotePreviews(libs *library.Service, files previewFiles, store *transcoding.PreviewStore) workerapi.Kind {
	var handed jobs.Handed[id.ID, transcoding.PreviewSource]
	source := func(ctx context.Context, raw json.RawMessage) (library.Library, library.Source, error) {
		var in analysePayload
		if err := json.Unmarshal(raw, &in); err != nil {
			return library.Library{}, library.Source{}, err
		}
		sid, err := id.Decode(id.Source, in.SourceID)
		if err != nil {
			return library.Library{}, library.Source{}, err
		}
		return libs.LibraryOf(ctx, sid)
	}
	answer := func(a transcoding.RemotePreviewsAnswer) (json.RawMessage, error) { return json.Marshal(a) }
	return workerapi.Kind{
		Prepare: func(ctx context.Context, raw json.RawMessage, roots []string) (json.RawMessage, bool) {
			lib, src, err := source(ctx, raw)
			// Offline or switched off here: the local handler ends it, with its reason.
			if err != nil || src.State != storage.Online || !lib.PreviewsEnabled || !slices.Contains(roots, src.Root) {
				return nil, false
			}
			out, err := json.Marshal(transcoding.RemotePreviewsJob{SourceID: id.Encode(id.Source, src.ID), Root: src.Root})
			return out, err == nil
		},
		MaxOutput: 512<<20 + 1<<20,
		Room:      store.HasRoom,
		Call: func(ctx context.Context, j jobs.Job, c workerapi.Call) (json.RawMessage, error) {
			_, src, err := source(ctx, j.Payload)
			if err != nil {
				return nil, jobs.Permanent("source_gone", err)
			}
			switch c.Op {
			case "next":
				list, err := files.PreviewFiles(ctx, src.ID)
				if err != nil {
					return nil, err
				}
				next := transcoding.RemotePreviewsNext{Files: []transcoding.PreviewSource{}}
				for _, f := range list {
					// Profile 5 has no picture without Dolby Vision processing,
					// which a worker of an older version would not ask for:
					// it would make sheets of wrong colours. Not handed out.
					if f.DVProfile == 5 {
						next.Skipped++
						continue
					}
					s := transcoding.PreviewSource{FileID: f.FileID, Size: f.Size, MTime: f.MTime, Root: src.Root, RelPath: f.RelPath,
						VideoIndex: f.VideoIndex, Width: f.Width, Height: f.Height, DurationMs: f.DurationMs,
						ToneMap: f.HDR == string(mediaanalysis.HDR10) || f.HDR == string(mediaanalysis.HLG) || f.HDR == string(mediaanalysis.DolbyVision),
						HLG:     f.HDR == string(mediaanalysis.HLG)}
					if store.Settled(s) {
						continue
					}
					handed.Give(j.ID, s.FileID, s)
					next.Files = append(next.Files, s)
				}
				return json.Marshal(next)
			case "sheets", "failed":
				var req transcoding.RemotePreviewFile
				if err := json.Unmarshal(c.Body, &req); err != nil {
					return nil, jobs.Permanent("bad_call", err)
				}
				s, ok := handed.Take(j.ID, req.FileID)
				if !ok {
					return nil, jobs.Retryable("not_issued", errors.New("this file was not handed to this job"))
				}
				// Switched off meanwhile: what is made stays, nothing new.
				if cur, _, err := libs.LibraryOf(ctx, src.ID); err != nil || !cur.PreviewsEnabled {
					return answer(transcoding.RemotePreviewsAnswer{Stop: true})
				}
				if c.Op == "failed" {
					if err := store.MarkFailed(s); err != nil {
						return nil, err
					}
					return answer(transcoding.RemotePreviewsAnswer{})
				}
				if c.Upload == "" {
					return nil, jobs.Permanent("bad_call", errors.New("no sheets sent"))
				}
				switch err := store.Install(s, c.Upload); {
				case errors.Is(err, transcoding.ErrPreviewsFull):
					return answer(transcoding.RemotePreviewsAnswer{Stop: true, NoRoom: true})
				case errors.Is(err, transcoding.ErrBadPreviews):
					return nil, jobs.Permanent("bad_previews", err)
				case err != nil:
					return nil, err
				}
				return answer(transcoding.RemotePreviewsAnswer{})
			}
			return nil, jobs.Permanent("bad_call", errors.New("unknown call"))
		},
		Apply: func(ctx context.Context, j jobs.Job, result json.RawMessage, _ string) (json.RawMessage, error) {
			handed.Forget(j.ID)
			var r transcoding.RemotePreviewsResult
			if err := json.Unmarshal(result, &r); err != nil {
				return nil, jobs.Permanent("bad_result", err)
			}
			// As the local pass ends: what belongs to no file any more goes.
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
			return json.Marshal(r)
		},
		Failed: func(_ context.Context, j jobs.Job, _ jobs.JobError) { handed.Forget(j.ID) },
	}
}

// remoteAnalysis lets a worker that sees a source's folder analyse its files;
// what it finds is written here, file by file (ADR 0020, step 3b).
func remoteAnalysis(libs *library.Service, store mediaanalysis.Store, pending pendingCounter, q *jobs.Queue, previews bool) workerapi.Kind {
	ex := mediaanalysis.NewExchange(store)
	source := func(ctx context.Context, raw json.RawMessage) (library.Source, error) {
		var in analysePayload
		if err := json.Unmarshal(raw, &in); err != nil {
			return library.Source{}, err
		}
		sid, err := id.Decode(id.Source, in.SourceID)
		if err != nil {
			return library.Source{}, err
		}
		return libs.Source(ctx, sid)
	}
	return workerapi.Kind{
		Prepare: func(ctx context.Context, raw json.RawMessage, roots []string) (json.RawMessage, bool) {
			src, err := source(ctx, raw)
			// Offline here: the local handler ends it, with its reason.
			if err != nil || src.State != storage.Online || !slices.Contains(roots, src.Root) {
				return nil, false
			}
			n, _ := pending.Pending(ctx, src.ID)
			out, err := json.Marshal(mediaanalysis.RemoteJob{SourceID: id.Encode(id.Source, src.ID), Root: src.Root, Pending: n})
			return out, err == nil
		},
		Call: func(ctx context.Context, j jobs.Job, c workerapi.Call) (json.RawMessage, error) {
			src, err := source(ctx, j.Payload)
			if err != nil {
				return nil, jobs.Permanent("source_gone", err)
			}
			return ex.Call(ctx, j, src.ID, c.Op, c.Body)
		},
		Apply: func(ctx context.Context, j jobs.Job, result json.RawMessage, _ string) (json.RawMessage, error) {
			ex.Forget(j.ID)
			var c mediaanalysis.Counters
			if err := json.Unmarshal(result, &c); err != nil {
				return nil, jobs.Permanent("bad_result", err)
			}
			if src, err := source(ctx, j.Payload); err == nil {
				afterAnalysis(ctx, libs, q, src, c, previews)
			}
			return json.Marshal(c)
		},
		Failed: func(_ context.Context, j jobs.Job, _ jobs.JobError) { ex.Forget(j.ID) },
	}
}

func newOffline(cfg config.Config, db *sqlitedb.DB, queue *jobs.Queue, o offline.Options, log *slog.Logger) *offline.Service {
	o.Store = offlinestore.New(db)
	o.Jobs = queue
	o.Dir = offlineDir(cfg)
	o.CanConvert = cfg.FFmpegPath != ""
	o.Logger = log.With(slog.String("component", "offline"))
	return offline.New(o)
}
