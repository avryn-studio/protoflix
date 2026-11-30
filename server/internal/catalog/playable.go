package catalog

import (
	"context"
	"strconv"
	"time"

	"protoflix/server/internal/identity"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// Playable is the file chosen to play an item: internal (it holds the
// location), handed to the playback layer, never shown to clients.
type Playable struct {
	ItemID, VersionID, FileID id.ID
	Kind                      Kind
	SourceRoot, RelPath       string
	Size, MTime               int64
	Container                 string
	Duration                  time.Duration
	BitRate                   int64
	Streams                   []ma.Stream
	// Sidecars are the subtitle files beside it, looked for now.
	Sidecars []Sidecar
	// Arrival: the file is still downloading (ADR 0048); nil when whole.
	Arrival *Arrival
}

// Errors of playback preparation.
var (
	ErrNotPlayable      = &Error{"validation_failed", 422, "only films, episodes and personal videos can be played"}
	ErrMediaUnavailable = &Error{"media_unavailable", 409, "no file of this version is on disk"}
	ErrStorageOffline   = &Error{"storage_offline", 503, "the disk or share holding this file is offline"}
	ErrNotAnalysed      = &Error{"analysis_pending", 409, "the file has not been analysed yet"}
)

// Playable picks the file to play: the given version (or the best one),
// its available file. Rights are checked as for the detail view.
func (s *Service) Playable(ctx context.Context, p identity.Principal, itemID id.ID, versionID *id.ID) (Playable, error) {
	it, _, err := s.visibleRoot(ctx, p, itemID)
	if err != nil {
		return Playable{}, err
	}
	if it.Kind != Movie && it.Kind != Episode && it.Kind != PersonalVideo && it.Kind != Track {
		return Playable{}, ErrNotPlayable
	}
	files, err := s.store.FilesUnder(ctx, []id.ID{it.RootID})
	if err != nil {
		return Playable{}, err
	}
	var own []FileInfo
	for _, f := range files {
		if f.ItemID == it.ID {
			own = append(own, f)
		}
	}
	var v *version
	for _, cand := range versions(own) {
		if versionID != nil {
			if cand.id == *versionID {
				v = cand
				break
			}
			continue
		}
		if availability(cand.files) == AvailAvailable {
			v = cand
			break
		}
		if availability(cand.files) == AvailArriving && (v == nil || availability(v.files) != AvailArriving) {
			v = cand // the arriving one, unless a whole one comes after
			continue
		}
		if v == nil {
			v = cand
		}
	}
	if v == nil {
		return Playable{}, ErrNotFound
	}
	switch availability(v.files) {
	case AvailOffline:
		return Playable{}, ErrStorageOffline
	case AvailMissing, "":
		return Playable{}, ErrMediaUnavailable
	}
	m := v.main
	if !m.Analysed {
		return Playable{}, ErrNotAnalysed
	}
	out := Playable{ItemID: it.ID, VersionID: v.id, FileID: m.FileID, Kind: it.Kind, SourceRoot: m.SourceRoot, RelPath: m.RelPath,
		Size: m.Size, MTime: m.MTime, Container: m.Container, Duration: m.Duration, BitRate: m.BitRate, Streams: m.Streams}
	if m.Arriving && availability([]FileInfo{m}) == AvailArriving {
		arr, err := s.store.Arrivals(ctx, []id.ID{m.FileID})
		if err != nil {
			return Playable{}, err
		}
		a, ok := arr[m.FileID]
		if !ok {
			return Playable{}, ErrMediaUnavailable // arrived meanwhile: asked again, it is whole
		}
		out.Arrival = &a
		return out, nil // nothing lies beside it in .protoflix
	}
	if it.Kind != Track { // subtitles beside a file: not for music
		if root, err := storage.OpenRoot(m.SourceRoot); err == nil {
			out.Sidecars = FindSidecars(root, m.RelPath)
			root.Close()
		}
		out.Sidecars = append(out.Sidecars, s.savedOf(m.FileID)...)
	}
	return out, nil
}

// TrackID is the public id of a stream within a version ("a1"), as in
// TrackSummary.
func TrackID(st ma.Stream) string { return string(st.Kind[0]) + strconv.Itoa(st.Index) }

// ParseTrackID finds a stream of a kind by its public id.
func ParseTrackID(streams []ma.Stream, kind ma.Kind, tid string) (int, bool) {
	for _, st := range streams {
		if st.Kind == kind && TrackID(st) == tid {
			return st.Index, true
		}
	}
	return 0, false
}
