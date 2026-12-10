package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding/ffmpeg"
)

// jobMarkers finds the recaps, openings and credits of a library's seasons.
const jobMarkers = catalog.JobMarkers

type markersPayload struct {
	LibraryID string `json:"library_id"`
}

// enqueueMarkers queues them (one live per library).
func enqueueMarkers(ctx context.Context, q *jobs.Queue, l library.Library) error {
	lid := id.Encode(id.Library, l.ID)
	_, _, err := q.Enqueue(ctx, jobs.EnqueueRequest{Type: jobMarkers, Label: "Génériques de " + l.Name, LabelParams: map[string]string{"library": l.Name},
		Priority: 20, MaxAttempts: 3, IdempotencyKey: "markers:" + l.ID.String(), Payload: markersPayload{LibraryID: lid},
		Subject: &jobs.Subject{Kind: "library", ID: lid, LibraryID: lid}})
	return err
}

// recapCues reads the subtitles a recap is looked for in.
func recapCues(e ffmpeg.Engine) catalog.CueReader {
	return func(ctx context.Context, root, rel string, stream int, length time.Duration) ([]catalog.Cue, error) {
		read, err := e.SubtitleCues(ctx, root, rel, stream, length)
		if err != nil {
			return nil, err
		}
		cues := make([]catalog.Cue, len(read))
		for i, c := range read {
			cues[i] = catalog.Cue{StartMs: c.StartMs, EndMs: c.EndMs, Text: c.Text}
		}
		return cues, nil
	}
}

func markerHandlers(libs *library.Service, store catalog.MarkerStore, fp catalog.Fingerprinter, cues catalog.CueReader, log *slog.Logger) []jobs.HandlerSpec {
	if libs == nil || fp == nil {
		return nil
	}
	return []jobs.HandlerSpec{{Type: jobMarkers, LocalOnly: true, Timeout: 12 * time.Hour,
		Handler: func(ctx context.Context, l jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
			var in markersPayload
			if err := json.Unmarshal(l.Payload, &in); err != nil {
				return nil, jobs.Permanent("bad_payload", err)
			}
			lid, err := id.Decode(id.Library, in.LibraryID)
			if err != nil {
				return nil, jobs.Permanent("bad_payload", err)
			}
			found, err := catalog.MarkLibrary(ctx, store, fp, cues, lid, log, func(f float64) {
				if p != nil {
					p(f)
				}
			})
			if err != nil {
				return nil, err
			}
			if found > 0 {
				libs.CatalogChanged(lid)
			}
			return json.Marshal(map[string]int{"markers": found})
		}}}
}
