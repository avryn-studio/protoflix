package sqlstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
	"protoflix/server/internal/transcoding/ffmpeg"
)

// Tracks without ReplayGain tags are measured once, get a gain from it, and
// their album a gain once all of it is measured; a tagged track keeps its tags.
func TestMusicLoudness(t *testing.T) {
	m := newMusicEnv(t)
	m.tone("V/1.flac", map[string]string{"title": "Tag", "artist": "V", "album_artist": "V", "album": "Volume", "track": "1",
		"REPLAYGAIN_TRACK_GAIN": "-7.25 dB"})
	m.tone("V/2.flac", map[string]string{"title": "Fort", "artist": "V", "album_artist": "V", "album": "Volume", "track": "2"})
	m.tone("V/3.flac", map[string]string{"title": "Doux", "artist": "V", "album_artist": "V", "album": "Volume", "track": "3"}, "-af", "volume=0.25")
	m.sync()
	ctx := context.Background()
	eng := ffmpeg.Engine{Path: m.ff}
	pass := catalog.LoudnessPass{Store: m.store,
		Measure: func(ctx context.Context, root, rel string) (catalog.LoudnessMeasure, error) {
			l, err := eng.Loudness(ctx, root, rel)
			return catalog.LoudnessMeasure{LUFS: l.LUFS, PeakDB: l.PeakDB}, err
		},
		Unreadable: func(err error) bool { return errors.Is(err, transcoding.ErrUnreadable) },
	}
	r, err := pass.Run(ctx, time.Minute, nil)
	if err != nil || r.Measured != 2 || r.Failed != 0 || r.Left {
		t.Fatalf("first pass: %+v %v", r, err)
	}
	if r, err := pass.Run(ctx, time.Minute, nil); err != nil || r.Measured != 0 {
		t.Fatalf("second pass measured again: %+v %v", r, err)
	}
	page, err := m.svc.Albums(ctx, m.admin, catalog.MusicQuery{Sort: "title"}, "")
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("albums: %+v %v", page.Items, err)
	}
	albumID, _ := id.Decode(id.Item, page.Items[0].ID)
	a, err := m.svc.AlbumOf(ctx, m.admin, albumID)
	if err != nil || len(a.Tracks) != 3 {
		t.Fatalf("album: %+v %v", a, err)
	}
	if g := a.Tracks[0].Gain; g == nil || *g.TrackDB != -7.25 || g.AlbumDB != nil {
		t.Fatalf("tagged: %+v", g)
	}
	loud, soft := a.Tracks[1].Gain, a.Tracks[2].Gain
	if loud == nil || soft == nil || loud.TrackDB == nil || soft.TrackDB == nil || loud.AlbumDB == nil || soft.AlbumDB == nil {
		t.Fatalf("measured: %+v %+v", loud, soft)
	}
	// A quarter of the amplitude is 12 dB softer: 12 dB more gain.
	if d := *soft.TrackDB - *loud.TrackDB; d < 11.5 || d > 12.5 {
		t.Fatalf("track gains %.2f and %.2f", *loud.TrackDB, *soft.TrackDB)
	}
	if *loud.AlbumDB != *soft.AlbumDB || *loud.AlbumDB < *loud.TrackDB || *loud.AlbumDB > *soft.TrackDB {
		t.Fatalf("album gain %.2f / %.2f between %.2f and %.2f", *loud.AlbumDB, *soft.AlbumDB, *loud.TrackDB, *soft.TrackDB)
	}
	t.Logf("gains: %.2f, %.2f, album %.2f", *loud.TrackDB, *soft.TrackDB, *loud.AlbumDB)
}

func TestAlbumLoudness(t *testing.T) {
	if a, ok := catalog.AlbumLoudness([]float64{-20, -20}, []float64{100, 300}); !ok || a != -20 {
		t.Fatalf("%v %v", a, ok)
	}
	// Energy, not decibels, is averaged: the loud track weighs more.
	if a, _ := catalog.AlbumLoudness([]float64{-10, -30}, nil); a < -13.1 || a > -12.9 {
		t.Fatalf("%v", a)
	}
	if _, ok := catalog.AlbumLoudness(nil, nil); ok {
		t.Fatal("an album without measures has a loudness")
	}
}
