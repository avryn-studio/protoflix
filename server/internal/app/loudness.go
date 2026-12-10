package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"protoflix/server/internal/catalog"
	catsqlstore "protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/guardian"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/transcoding"
	"protoflix/server/internal/transcoding/ffmpeg"
)

// The loudness of music without ReplayGain tags, measured in the background
// (ADR 0057, lot 4; the owner's choice of 2026-12-10): an hourly pass of at
// most loudnessBudget of FFmpeg time, at low priority, paused while someone
// watches or listens. A library goes through once; then only new files.
const (
	jobMusicLoudness   = catalog.JobLoudness
	musicLoudnessLabel = "Volume des titres sans ReplayGain"
	musicLoudnessEvery = time.Hour
	loudnessBudget     = 20 * time.Minute
)

// ensureLoudnessJob schedules the pass when there is an FFmpeg to measure with.
func ensureLoudnessJob(ctx context.Context, q *jobs.Queue, ffmpegPath string) error {
	if ffmpegPath == "" {
		return nil
	}
	return q.EnsureRecurring(ctx, jobMusicLoudness, musicLoudnessLabel, musicLoudnessEvery)
}

// loudnessHandlers measure on this machine: they read the libraries' files.
func loudnessHandlers(ffmpegPath string, store *catsqlstore.Store, guard *guardian.Service) []jobs.HandlerSpec {
	if ffmpegPath == "" || store == nil {
		return nil
	}
	eng := ffmpeg.Engine{Path: ffmpegPath}
	pass := catalog.LoudnessPass{Store: store,
		Measure: func(ctx context.Context, root, rel string) (catalog.LoudnessMeasure, error) {
			l, err := eng.Loudness(ctx, root, rel)
			return catalog.LoudnessMeasure{LUFS: l.LUFS, PeakDB: l.PeakDB}, err
		},
		// A file FFmpeg cannot read is noted, not measured again until it
		// changes; but a file gone with its disk is a machine's failure.
		Unreadable: func(err error) bool {
			return errors.Is(err, transcoding.ErrUnreadable)
		},
	}
	if guard != nil {
		pass.Busy = guard.Busy
	}
	return []jobs.HandlerSpec{{Type: jobMusicLoudness, LocalOnly: true, Timeout: loudnessBudget + 30*time.Minute,
		Handler: func(ctx context.Context, _ jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
			measure := pass.Measure
			pass := pass
			pass.Measure = func(ctx context.Context, root, rel string) (catalog.LoudnessMeasure, error) {
				if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
					return catalog.LoudnessMeasure{}, err // the disk went: not the file's fault
				}
				return measure(ctx, root, rel)
			}
			r, err := pass.Run(ctx, loudnessBudget, p)
			if err != nil {
				return nil, err
			}
			return json.Marshal(r)
		}}}
}
