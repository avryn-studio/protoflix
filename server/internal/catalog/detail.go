package catalog

import (
	"context"
	"time"

	"protoflix/server/internal/identity"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// Detail is the detail view of an item (ItemDetail in the contract).
type Detail struct {
	Summary
	Synopsis      string        `json:"synopsis"`
	OriginalTitle string        `json:"original_title"`
	AgeRating     *string       `json:"age_rating"`
	Editions      []EditionView `json:"editions"`
	NextEpisodeID *string       `json:"next_episode_id"`
	Trailers      []TrailerView `json:"trailers"`
	// Credits and Collection are on the work itself, not its seasons and episodes.
	Credits    []CreditView   `json:"credits"`
	Collection *CollectionRef `json:"collection"`
	// Admin is for administrators only.
	Admin *AdminDetail `json:"admin,omitempty"`
	// Also: the same work elsewhere, on this server or a linked one (ADR 0050).
	Also []Also `json:"also,omitempty"`
}

// EditionView is one edition with its versions, best first.
type EditionView struct {
	ID       string        `json:"id"`
	Label    *string       `json:"label"`
	Versions []VersionView `json:"versions"`
}

// VersionView is one technical version. Never a path.
type VersionView struct {
	ID           string         `json:"id"`
	Label        string         `json:"label"`
	Badges       []string       `json:"badges"`
	Availability string         `json:"availability"`
	Technical    *Technical     `json:"technical"`
	Video        []TrackSummary `json:"video"`
	Audio        []TrackSummary `json:"audio"`
	Subtitles    []TrackSummary `json:"subtitles"`
	Chapters     []ChapterView  `json:"chapters"`
	// Markers are what a viewer may want to skip: opening, credits.
	Markers []Marker `json:"markers"`
	// Previews are the images of the seek bar, nil while there are none.
	Previews *PreviewView `json:"previews"`
	// Arrival: still downloading (availability "arriving"), how far it is.
	Arrival *ArrivalView `json:"arrival,omitempty"`
}

// ChapterView is a navigation point of a version's main file.
type ChapterView struct {
	StartMs int64  `json:"start_ms"`
	EndMs   int64  `json:"end_ms"`
	Title   string `json:"title"`
}

// Technical sheet of a version's main file.
type Technical struct {
	Container  string     `json:"container,omitempty"`
	SizeBytes  int64      `json:"size_bytes"`
	DurationMs int64      `json:"duration_ms,omitempty"`
	BitrateBps int64      `json:"bitrate_bps,omitempty"`
	AnalyzedAt *time.Time `json:"analyzed_at,omitempty"`
}

// TrackSummary is one stream of a version.
type TrackSummary struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	Language       string `json:"language,omitempty"`
	Label          string `json:"label,omitempty"`
	Codec          string `json:"codec"`
	Profile        string `json:"profile,omitempty"`
	Width          int    `json:"width,omitempty"`
	Height         int    `json:"height,omitempty"`
	FrameRate      string `json:"frame_rate,omitempty"`
	BitDepth       int    `json:"bit_depth,omitempty"`
	HDRFormat      string `json:"hdr_format,omitempty"`
	DVProfile      *int   `json:"dv_profile,omitempty"`
	Channels       int    `json:"channels,omitempty"`
	ChannelLayout  string `json:"channel_layout,omitempty"`
	SubtitleFormat string `json:"subtitle_format,omitempty"`
	External       bool   `json:"external"`
	// Saved: fetched by the server, and removable from ProtoFlix.
	Saved bool `json:"saved,omitempty"`
	// Translated: made by a language model (ADR 0069).
	Translated      bool `json:"translated,omitempty"`
	Forced          bool `json:"forced"`
	HearingImpaired bool `json:"hearing_impaired"`
	Default         bool `json:"default"`
}

// Get returns the detail of an item visible to p.
func (s *Service) Get(ctx context.Context, p identity.Principal, itemID id.ID) (Detail, error) {
	it, root, err := s.visibleRoot(ctx, p, itemID)
	if err != nil {
		return Detail{}, err
	}
	if it.Kind == Album || it.Kind == Track {
		return Detail{}, ErrNotFound // /api/v1/music
	}
	sums, err := s.summaries(ctx, p, []Item{it})
	if err != nil {
		return Detail{}, err
	}
	if sums[0].Availability == "" {
		return Detail{}, ErrNotFound // nothing left on disk
	}
	d := Detail{Summary: sums[0], Synopsis: it.Synopsis, OriginalTitle: it.OriginalTitle,
		AgeRating: AgeRatingLabel(root.AgeMin), Editions: []EditionView{}}
	if d.Trailers, err = s.trailersOf(ctx, p, it); err != nil {
		return Detail{}, err
	}
	if err := s.creditsOf(ctx, it, &d); err != nil {
		return Detail{}, err
	}
	if it.ID == root.ID {
		if libs, err := s.visible(ctx, p); err == nil {
			d.Also = s.alsoOf(ctx, libs, it.ID)
		}
	}
	if p.IsAdmin() {
		a, err := s.adminDetail(ctx, it)
		if err != nil {
			return Detail{}, err
		}
		if it.ID == root.ID {
			if libs, err := s.visible(ctx, p); err == nil {
				a.Card = s.cardOf(ctx, libs, it.ID)
			}
		}
		d.Admin = a
	}
	wakeItem := it.ID // the file most likely played next
	if it.Kind == Series || it.Kind == Season {
		next, err := s.nextEpisodeOf(ctx, p, it.RootID)
		if err != nil {
			return Detail{}, err
		}
		if next != nil {
			nid := id.Encode(id.Item, *next)
			d.NextEpisodeID = &nid
			wakeItem = *next
		}
	}

	files, err := s.store.FilesUnder(ctx, []id.ID{it.RootID})
	if err != nil {
		return Detail{}, err
	}
	var own []FileInfo
	for _, f := range files {
		if f.ItemID == it.ID {
			own = append(own, f)
		}
	}
	editions := map[id.ID]*EditionView{}
	var order []id.ID
	for _, v := range versions(own) {
		e := editions[v.edition]
		if e == nil {
			e = &EditionView{ID: id.Encode(id.Edition, v.edition), Versions: []VersionView{}}
			if v.editionLabel != "" {
				l := v.editionLabel
				e.Label = &l
			}
			editions[v.edition] = e
			order = append(order, v.edition)
		}
		vv := versionView(v)
		chapters, err := s.store.Chapters(ctx, v.main.FileID)
		if err != nil {
			return Detail{}, err
		}
		vv.Chapters = chapters
		if vv.Markers, err = s.store.Markers(ctx, v.main.FileID); err != nil {
			return Detail{}, err
		}
		vv.Previews = s.previewsOf(it.ID, v)
		if vv.Availability == AvailArriving && v.main.Arriving {
			arr, err := s.store.Arrivals(ctx, []id.ID{v.main.FileID})
			if err != nil {
				return Detail{}, err
			}
			if a, ok := arr[v.main.FileID]; ok {
				av := a.View(v.main.Duration.Milliseconds())
				vv.Arrival = &av
			}
		}
		if vv.Availability == AvailAvailable {
			vv.Subtitles = append(vv.Subtitles, sidecarTracks(ctx, v.main)...)
			for _, sc := range s.savedOf(v.main.FileID) {
				st := sc.Stream
				vv.Subtitles = append(vv.Subtitles, TrackSummary{ID: TrackID(st), Kind: string(st.Kind), Language: st.Language, Label: st.Title,
					Codec: st.Codec, SubtitleFormat: st.SubtitleFormat, External: true, Saved: true, Translated: sc.Translated,
					Forced: st.Forced, HearingImpaired: st.HearingImpaired})
			}
		}
		e.Versions = append(e.Versions, vv)
	}
	s.wakeDisk(files, wakeItem)
	// The default edition first, then by label.
	for _, eid := range order {
		if editions[eid].Label == nil {
			d.Editions = append(d.Editions, *editions[eid])
		}
	}
	for _, eid := range order {
		if editions[eid].Label != nil {
			d.Editions = append(d.Editions, *editions[eid])
		}
	}
	return d, nil
}

// SetWake plugs the discreet wake-up of slow disks (ADR 0029): opening a
// page reads a little of the file in the background.
func (s *Service) SetWake(f func(root, rel string)) { s.wake = f }

// wakeDisk wakes the disk of item's first file there, if any.
func (s *Service) wakeDisk(files []FileInfo, item id.ID) {
	if s.wake == nil {
		return
	}
	for _, f := range files {
		if f.ItemID == item && f.SourceOnline && f.Presence == "present" {
			s.wake(f.SourceRoot, f.RelPath)
			return
		}
	}
}

// sidecarBudget: a slow share must not hold a detail page for this.
const sidecarBudget = time.Second

// sidecarTracks lists the subtitle files of a version for its detail view.
// Past the budget the page goes without them; playback looks again.
func sidecarTracks(ctx context.Context, m FileInfo) []TrackSummary {
	found := make(chan []Sidecar, 1)
	go func() {
		root, err := storage.OpenRoot(m.SourceRoot)
		if err != nil {
			found <- nil
			return
		}
		defer root.Close()
		found <- FindSidecars(root, m.RelPath)
	}()
	wait := time.NewTimer(sidecarBudget)
	defer wait.Stop()
	var list []Sidecar
	select {
	case list = <-found:
	case <-wait.C:
	case <-ctx.Done():
	}
	out := make([]TrackSummary, 0, len(list))
	for _, s := range list {
		st := s.Stream
		out = append(out, TrackSummary{ID: TrackID(st), Kind: string(st.Kind), Language: st.Language, Label: st.Title, Codec: st.Codec,
			SubtitleFormat: st.SubtitleFormat, External: true, Forced: st.Forced, HearingImpaired: st.HearingImpaired, Default: st.Default})
	}
	return out
}

func versionView(v *version) VersionView {
	m := v.main
	out := VersionView{ID: id.Encode(id.Version, v.id), Label: v.label(), Badges: v.badges(),
		Availability: availability(v.files), Video: []TrackSummary{}, Audio: []TrackSummary{}, Subtitles: []TrackSummary{},
		Technical: &Technical{Container: m.Container, SizeBytes: m.Size, DurationMs: m.Duration.Milliseconds(),
			BitrateBps: m.BitRate, AnalyzedAt: m.AnalyzedAt}}
	for _, st := range m.Streams {
		t := TrackSummary{ID: TrackID(st), Kind: string(st.Kind), Language: st.Language,
			Label: st.Title, Codec: st.Codec, Profile: st.Profile, Forced: st.Forced, HearingImpaired: st.HearingImpaired,
			Default: st.Default}
		switch st.Kind {
		case ma.Video:
			t.Width, t.Height, t.FrameRate, t.BitDepth, t.HDRFormat = st.Width, st.Height, st.FrameRate, st.BitDepth, string(st.HDR)
			if st.DVProfile > 0 {
				dv := st.DVProfile
				t.DVProfile = &dv
			}
			out.Video = append(out.Video, t)
		case ma.Audio:
			t.Channels, t.ChannelLayout = st.Channels, st.ChannelLayout
			out.Audio = append(out.Audio, t)
		case ma.Subtitle:
			t.SubtitleFormat = st.SubtitleFormat
			out.Subtitles = append(out.Subtitles, t)
		}
	}
	return out
}
