package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"protoflix/server/internal/books"
	"protoflix/server/internal/catalog"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/scanner"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/storage"
)

// Maintenance job types run by the coordinator's own worker.
const (
	jobPurgeJobs    = "maintenance.purge_jobs"
	jobProbeSources = "library.probe_sources"
)

// probeSourcesEvery: a disk or share going down shows in the admin within
// two minutes; probing is a stat and a short directory read per source.
const probeSourcesEvery = 2 * time.Minute

// Retention of finished jobs: successes and cancellations are kept a week
// for the admin history; failures as long as the administrator chose, a month
// by default, so they can be investigated (jobs.KeepFailedDays).
const (
	keepDoneJobs = 7 * 24 * time.Hour
	reapEvery    = 15 * time.Second
)

// maintenanceHandlers are local-only: they need the coordinator's database.
func maintenanceHandlers(q *jobs.Queue, db *sqlitedb.DB) []jobs.HandlerSpec {
	return []jobs.HandlerSpec{{
		Type:      jobPurgeJobs,
		LocalOnly: true,
		Timeout:   10 * time.Minute,
		Handler: func(ctx context.Context, l jobs.Lease, _ jobs.Progress) (json.RawMessage, error) {
			now := time.Now()
			keepFailed, err := q.KeepFailed(ctx)
			if err != nil {
				return nil, err
			}
			n, err := q.Purge(ctx, now.Add(-keepDoneJobs), now.Add(-keepFailed))
			if err != nil {
				return nil, err
			}
			out := map[string]int64{"purged": int64(n)}
			// The rest of the history, the same day (retention.go).
			gone, err := purgeHistory(ctx, db, now)
			for k, v := range gone {
				out[k] = v
			}
			if err != nil {
				return nil, err
			}
			return json.Marshal(out)
		},
	}}
}

// runReaper takes back expired leases until ctx ends.
func runReaper(ctx context.Context, q *jobs.Queue, log *slog.Logger) error {
	t := time.NewTicker(reapEvery)
	defer t.Stop()
	for {
		if _, err := q.Reap(ctx); err != nil && ctx.Err() == nil {
			log.WarnContext(ctx, "job reaper failed", slog.Any("error", err))
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

// runLocalWorker runs the job handlers in the coordinator's process.
func runLocalWorker(ctx context.Context, q *jobs.Queue, specs []jobs.HandlerSpec, log *slog.Logger) error {
	r, err := jobs.NewRunner(q, specs, jobs.RunnerOptions{
		Worker: jobs.WorkerInfo{ID: jobs.NewWorkerID("local"), Kind: "local"},
		Wake:   q.Wake(),
		Logger: log,
		// Heartbeat at a third of the lease, so one lost beat is harmless.
		HeartbeatEvery: q.LeaseDuration() / 3,
	})
	if err != nil {
		return fmt.Errorf("job runner: %w", err)
	}
	return r.Run(ctx)
}

// libraryHandlers watch the library sources (local: they read the disks).
func libraryHandlers(libs *library.Service) []jobs.HandlerSpec {
	if libs == nil {
		return nil
	}
	return []jobs.HandlerSpec{{
		Type:      jobProbeSources,
		LocalOnly: true,
		Timeout:   time.Minute,
		Handler: func(ctx context.Context, _ jobs.Lease, _ jobs.Progress) (json.RawMessage, error) {
			n, err := libs.ProbeSources(ctx)
			if err != nil {
				return nil, err
			}
			return json.Marshal(map[string]int{"changed": n})
		},
	}}
}

// Scan job types.
const (
	jobScan    = "library.scan"
	jobScanAll = "library.scan_all"
	// scanAllEvery: the full reconciliation is the source of truth
	// (flows.md §2); watchers, later, only speed things up.
	scanAllEvery = 24 * time.Hour
)

type scanPayload struct {
	SourceID string `json:"source_id"`
	Full     bool   `json:"full"`
	Force    bool   `json:"force"`
}

// scanRequester enqueues scans; at most one live scan per source.
func scanRequester(q *jobs.Queue) library.ScanRequest {
	return func(ctx context.Context, src library.Source, full, force bool) (string, error) {
		return enqueueScan(ctx, q, src, full, force, "scan:"+src.ID.String(), time.Time{})
	}
}

// scanLabel says what a scan is: one type, three things to read.
func scanLabel(root string, full, pending bool) (label, key string) {
	switch {
	case pending:
		return "Fichiers tout juste modifiés, nouveau scan à venir : " + root, jobScan + ".pending"
	case full:
		return "Scan complet de " + root, jobScan + ".full"
	}
	return "Scan incrémental de " + root, jobScan + ".incremental"
}

func enqueueScan(ctx context.Context, q *jobs.Queue, src library.Source, full, force bool, key string, runAt time.Time) (string, error) {
	label, labelKey := scanLabel(src.Root, full, !runAt.IsZero())
	j, _, err := q.Enqueue(ctx, jobs.EnqueueRequest{
		Type: jobScan, Label: label, LabelKey: labelKey, LabelParams: map[string]string{"path": src.Root}, Priority: 60, MaxAttempts: 3, IdempotencyKey: key, RunAt: runAt,
		Payload: scanPayload{SourceID: id.Encode(id.Source, src.ID), Full: full, Force: force},
		Subject: sourceSubject(src),
	})
	if err != nil {
		return "", err
	}
	return id.Encode(id.Job, j.ID), nil
}

// newSourceWatcher asks for a scan when files change on a local disk.
func newSourceWatcher(libs *library.Service, q *jobs.Queue, log *slog.Logger) *scanner.Watcher {
	log = log.With(slog.String("component", "scanner"))
	return scanner.NewWatcher(scanner.WatcherOptions{Logger: log,
		Sources: func(ctx context.Context) ([]scanner.WatchedSource, error) {
			all, err := libs.Sources(ctx)
			if err != nil {
				return nil, err
			}
			var out []scanner.WatchedSource
			for _, s := range all {
				if s.State == storage.Online && strings.HasPrefix(s.Filesystem, "local") {
					out = append(out, scanner.WatchedSource{ID: s.ID, Root: s.Root})
				}
			}
			return out, nil
		},
		Changed: func(ctx context.Context, source id.ID) {
			src, err := libs.Source(ctx, source)
			if err == nil {
				_, err = enqueueScan(ctx, q, src, false, false, "scan:"+src.ID.String(), time.Time{})
			}
			if err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "file watching: asking for a scan", slog.Any("error", err))
			}
		}})
}

// abortMessages explain an aborted scan to the administrator.
var abortMessages = map[string]string{
	scanner.AbortEmptyRoot:  "the folder lists no file although files were known: the disk or share is probably not mounted. Nothing was changed.",
	scanner.AbortMassVanish: "most files vanished at once: check the disk or share. If they were really removed, run a scan with force.",
}

// scanHandlers run scans and the daily reconciliation (local: they read
// the disks and write the catalogue).
func scanHandlers(libs *library.Service, sc *scanner.Scanner, q *jobs.Queue, shelf *books.Service, analysis bool) []jobs.HandlerSpec {
	if libs == nil || sc == nil {
		return nil
	}
	return []jobs.HandlerSpec{
		{Type: jobScan, LocalOnly: true, Timeout: 6 * time.Hour,
			Handler: func(ctx context.Context, l jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
				var in scanPayload
				if err := json.Unmarshal(l.Payload, &in); err != nil {
					return nil, jobs.Permanent("bad_payload", err)
				}
				srcID, err := id.Decode(id.Source, in.SourceID)
				if err != nil {
					return nil, jobs.Permanent("bad_payload", err)
				}
				lib, src, err := libs.LibraryOf(ctx, srcID)
				if err != nil {
					return nil, jobs.Permanent("source_gone", err) // removed meanwhile
				}
				keep := scanner.Indexable
				switch lib.Kind {
				case library.Books:
					keep = scanner.IndexableBook
				case library.Private:
					keep = scanner.IndexableAny
				}
				// An account's own folder is no mount point: files gone from it,
				// all of them at once included, were removed (by hand, outside the app).
				force := in.Force || libs.IsPrivateSource(ctx, src)
				run, err := sc.Scan(ctx, scanner.SourceInfo{ID: src.ID, Root: src.Root, Keep: keep}, in.Full, force, nil)
				if errors.Is(err, scanner.ErrSourceOffline) {
					return nil, jobs.Permanent("source_offline", err) // the next reconciliation retries
				}
				if err != nil {
					return nil, err
				}
				if run.State == "aborted" {
					msg := abortMessages[run.AbortReason]
					if msg == "" {
						msg = "the scan was aborted"
					}
					return nil, jobs.Permanent(run.AbortReason, errors.New(msg))
				}
				if run.Counters.Settling > 0 {
					// Files still being copied: look again once they should be stable.
					_, _ = enqueueScan(ctx, q, src, false, false, "settle:"+src.ID.String(),
						time.Now().Add(scanner.DefaultRules.Settle+30*time.Second))
				}
				if c := run.Counters; c.New+c.Changed+c.Moved+c.Missing+c.Deleted > 0 {
					libs.CatalogChanged(src.LibraryID)
				}
				if lib.Kind == library.Books || lib.Kind == library.Private {
					// Before the analysis and the identification below: they must not see the books.
					n, err := shelf.Claim(ctx, src.ID)
					if err != nil {
						return nil, err
					}
					if n > 0 {
						_, _ = enqueueBooks(ctx, q, src)
					}
				}
				if lib.Kind == library.Books {
					return json.Marshal(map[string]any{"run": id.Encode(id.Job, run.ID), "counters": run.Counters, "errors": run.Errors})
				}
				_, _ = enqueueIdentify(ctx, q, src)
				if analysis {
					// Every completed scan: new or changed files, and files left
					// by an older parser version (cheap when nothing is pending).
					_, _ = enqueueAnalysis(ctx, q, src)
				}
				return json.Marshal(map[string]any{"run": id.Encode(id.Job, run.ID), "counters": run.Counters, "errors": run.Errors})
			}},
		{Type: jobScanAll, LocalOnly: true, Timeout: 5 * time.Minute,
			Handler: func(ctx context.Context, _ jobs.Lease, _ jobs.Progress) (json.RawMessage, error) {
				sources, err := libs.Sources(ctx)
				if err != nil {
					return nil, err
				}
				n := 0
				for _, src := range sources {
					if src.State != storage.Online {
						continue // probed every 2 minutes; scanned once back online
					}
					if _, err := enqueueScan(ctx, q, src, true, false, "scan:"+src.ID.String(), time.Time{}); err != nil {
						return nil, err
					}
					n++
				}
				return json.Marshal(map[string]int{"scans_enqueued": n})
			}},
	}
}

// jobAnalyse analyses the pending files of one source with ffprobe.
const jobAnalyse = mediaanalysis.JobType

type analysePayload struct {
	SourceID string `json:"source_id"`
}

// enqueueAnalysis queues the analysis of a source; at most one live
// analysis per source. A file indexed while it runs is picked up if the
// run has not finished its last batch, else by the analysis that follows
// the next scan (at the latest the daily reconciliation).
func enqueueAnalysis(ctx context.Context, q *jobs.Queue, src library.Source) (string, error) {
	j, _, err := q.Enqueue(ctx, jobs.EnqueueRequest{
		Type: jobAnalyse, Label: "Analyse des fichiers de " + src.Root, LabelParams: map[string]string{"path": src.Root}, Priority: 40, MaxAttempts: 3,
		IdempotencyKey: "analyze:" + src.ID.String(),
		Payload:        analysePayload{SourceID: id.Encode(id.Source, src.ID)},
		Subject:        sourceSubject(src),
	})
	if err != nil {
		return "", err
	}
	return id.Encode(id.Job, j.ID), nil
}

// pendingCounter counts what is left to analyse, for progress.
type pendingCounter interface {
	Pending(ctx context.Context, sourceID id.ID) (int, error)
}

// analysisHandlers run media analysis (local: they read the disks). With no
// analyzer (ffprobe not found) there is no handler and no job is queued.
func analysisHandlers(libs *library.Service, an *mediaanalysis.Analyzer, pending pendingCounter, q *jobs.Queue, previews bool) []jobs.HandlerSpec {
	if libs == nil || an == nil {
		return nil
	}
	return []jobs.HandlerSpec{{Type: jobAnalyse, LocalOnly: true, Timeout: 12 * time.Hour,
		Handler: func(ctx context.Context, l jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
			var in analysePayload
			if err := json.Unmarshal(l.Payload, &in); err != nil {
				return nil, jobs.Permanent("bad_payload", err)
			}
			srcID, err := id.Decode(id.Source, in.SourceID)
			if err != nil {
				return nil, jobs.Permanent("bad_payload", err)
			}
			src, err := libs.Source(ctx, srcID)
			if err != nil {
				return nil, jobs.Permanent("source_gone", err)
			}
			if src.State != storage.Online {
				return nil, jobs.Permanent("source_offline", errors.New("the source is offline: analysed after the next scan"))
			}
			total, err := pending.Pending(ctx, src.ID)
			if err != nil {
				return nil, err
			}
			c, err := an.AnalyseSource(ctx, src.ID, src.Root, func(done int) {
				if total > 0 && p != nil {
					p(min(float64(done)/float64(total), 1))
				}
			})
			if errors.Is(err, mediaanalysis.ErrEngineMissing) {
				return nil, jobs.Permanent("engine_missing", err)
			}
			if err != nil {
				return nil, err
			}
			afterAnalysis(ctx, libs, q, src, c, previews)
			return json.Marshal(c)
		}}}
}

// afterAnalysis is what follows an analysis, here or on a remote worker.
func afterAnalysis(ctx context.Context, libs *library.Service, q *jobs.Queue, src library.Source, c mediaanalysis.Counters, previews bool) {
	if c.Analysed > 0 {
		libs.CatalogChanged(src.LibraryID) // badges, durations
	}
	if lib, _, err := libs.LibraryOf(ctx, src.ID); err == nil {
		if lib.Kind == library.Music || lib.Kind == library.Private {
			_, _ = enqueueIdentify(ctx, q, src) // tracks were waiting for their tags
		}
		if previews && lib.PreviewsEnabled && lib.Kind != library.Music {
			_ = enqueuePreviews(ctx, q, src) // what is settled costs nothing
		}
		if previews && lib.Kind == library.Series {
			_ = enqueueMarkers(ctx, q, lib) // nor does a season already compared
		}
	}
}

// sourceSubject lets clients link a source job to its library.
func sourceSubject(src library.Source) *jobs.Subject {
	return &jobs.Subject{Kind: "source", ID: id.Encode(id.Source, src.ID), LibraryID: id.Encode(id.Library, src.LibraryID)}
}

// jobIdentify links the new files of a source to the catalogue.
const jobIdentify = "catalog.identify"

// enqueueIdentify queues the identification of a source (one live per
// source), after every completed scan.
func enqueueIdentify(ctx context.Context, q *jobs.Queue, src library.Source) (string, error) {
	j, _, err := q.Enqueue(ctx, jobs.EnqueueRequest{
		Type: jobIdentify, Label: "Identification des fichiers de " + src.Root, LabelParams: map[string]string{"path": src.Root}, Priority: 50, MaxAttempts: 3,
		IdempotencyKey: "identify:" + src.ID.String(),
		Payload:        analysePayload{SourceID: id.Encode(id.Source, src.ID)},
		Subject:        sourceSubject(src),
	})
	if err != nil {
		return "", err
	}
	return id.Encode(id.Job, j.ID), nil
}

type identifyPending interface {
	PendingIdentification(ctx context.Context, sourceID id.ID) (int, error)
}

// catalogHandlers identify files (local: they read NFO files on the disks).
func catalogHandlers(libs *library.Service, ident *catalog.Identifier, pending identifyPending, after func(context.Context, library.Library)) []jobs.HandlerSpec {
	if libs == nil || ident == nil {
		return nil
	}
	return []jobs.HandlerSpec{{Type: jobIdentify, LocalOnly: true, Timeout: 6 * time.Hour,
		Handler: func(ctx context.Context, l jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
			var in analysePayload
			if err := json.Unmarshal(l.Payload, &in); err != nil {
				return nil, jobs.Permanent("bad_payload", err)
			}
			srcID, err := id.Decode(id.Source, in.SourceID)
			if err != nil {
				return nil, jobs.Permanent("bad_payload", err)
			}
			lib, src, err := libs.LibraryOf(ctx, srcID)
			if err != nil {
				return nil, jobs.Permanent("source_gone", err)
			}
			if src.State != storage.Online {
				return nil, jobs.Permanent("source_offline", errors.New("the source is offline: identified after the next scan"))
			}
			total, err := pending.PendingIdentification(ctx, src.ID)
			if err != nil {
				return nil, err
			}
			c, err := ident.IdentifySource(ctx, catalog.SourceInfo{ID: src.ID, LibraryID: lib.ID, LibraryKind: string(lib.Kind),
				Root: src.Root}, func(done int) {
				if total > 0 && p != nil {
					p(min(float64(done)/float64(total), 1))
				}
				libs.CatalogChanged(lib.ID) // a long import shows up as it goes
			})
			if err != nil {
				return nil, err
			}
			if c.Linked > 0 || c.Artwork > 0 {
				libs.CatalogChanged(lib.ID)
			}
			if after != nil && c.Linked > 0 {
				after(ctx, lib)
			}
			return json.Marshal(c)
		}}}
}
