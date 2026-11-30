package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/downloads/ytmusicwire"
)

func TestParseLink(t *testing.T) {
	for raw, want := range map[string]link{
		"https://music.youtube.com/watch?v=dQw4w9WgXcQ&list=OLAK5uy_x": {videoID: "dQw4w9WgXcQ"},
		"https://music.youtube.com/playlist?list=OLAK5uy_l1m0thk3g31N": {listID: "OLAK5uy_l1m0thk3g31N"},
		"https://music.youtube.com/browse/MPREb_dcYZhAh5urI":           {albumID: "MPREb_dcYZhAh5urI"},
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=42":             {videoID: "dQw4w9WgXcQ"},
		"https://youtu.be/dQw4w9WgXcQ?si=abc":                          {videoID: "dQw4w9WgXcQ"},
		"https://www.youtube.com/shorts/abcDEF123":                     {videoID: "abcDEF123"},
		"https://youtube.com/playlist?list=PLRBp0Fe2Gpgmgo":            {listID: "PLRBp0Fe2Gpgmgo"},
	} {
		got, err := parseLink(raw)
		if err != nil || got != want {
			t.Errorf("%s: %+v %v", raw, got, err)
		}
	}
	for _, raw := range []string{
		"https://music.youtube.com/",
		"https://music.youtube.com/browse/UC9ALqqC4aIeG5iDs7i90Bfw", // an artist's page
		"https://music.youtube.com/watch?v=../../etc",
		"https://www.youtube.com/watch?v=" + strings.Repeat("a", 80),
		"https://example.com/watch?v=dQw4w9WgXcQ",
		"magnet:?xt=urn:btih:00",
	} {
		if _, err := parseLink(raw); !errors.Is(err, errBadLink) {
			t.Errorf("%s accepted", raw)
		}
	}
	a, _ := parseLink("https://music.youtube.com/watch?v=dQw4w9WgXcQ")
	b, _ := parseLink("https://www.youtube.com/watch?v=dQw4w9WgXcQ&feature=share")
	if refOf(a) != refOf(b) || len(refOf(a)) != 16 {
		t.Errorf("one track, two fetches: %s %s", refOf(a), refOf(b))
	}
}

func TestRelPath(t *testing.T) {
	for _, c := range []struct {
		t    Track
		want string
	}{
		{Track{Title: "Never Gonna Give You Up", AlbumArtist: "Rick Astley", Album: "Whenever You Need Somebody", Number: 1},
			"Rick Astley/Whenever You Need Somebody/01 - Never Gonna Give You Up.opus"},
		{Track{Title: "AC/DC: Live?", AlbumArtist: "AC/DC", Album: "Live <1992>"}, "AC_DC/Live _1992_/AC_DC_ Live_.opus"},
		{Track{Title: "..", AlbumArtist: "", Album: "."}, "_/_/_.opus"},
	} {
		if got := relPath(c.t); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
	if long := clean(strings.Repeat("é", 200)); len(long) > 150 || !strings.HasPrefix(long, "é") {
		t.Errorf("%d bytes", len(long))
	}
}

func TestAdWait(t *testing.T) {
	skippable := `{"adPlacements":[{"adPlacementRenderer":{"config":{"adPlacementConfig":{"kind":"AD_PLACEMENT_KIND_START"}},
		"renderer":{"instreamVideoAdRenderer":{"skipOffsetMilliseconds":5000,"playerVars":"length_seconds=15"}}}}]}`
	fixed := `{"adPlacements":[{"adPlacementRenderer":{"config":{"adPlacementConfig":{"kind":"AD_PLACEMENT_KIND_START"}},
		"renderer":{"instreamVideoAdRenderer":{"playerVars":"a=1&length_seconds=6"}}}},
		{"adPlacementRenderer":{"config":{"adPlacementConfig":{"kind":"AD_PLACEMENT_KIND_MILLISECONDS"}},
		"renderer":{"instreamVideoAdRenderer":{"playerVars":"length_seconds=30"}}}}]}`
	for raw, want := range map[string]time.Duration{skippable: 5 * time.Second, fixed: 6 * time.Second, `{}`: 0, `nonsense`: 0} {
		if got := adWait([]byte(raw)); got != want {
			t.Errorf("%v, want %v", got, want)
		}
	}
}

// fakeMusic answers YouTube Music's API with fixed pages.
func fakeMusic(t *testing.T, pages map[string]any) *Client {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		key := strings.TrimPrefix(r.URL.Path, "/youtubei/v1/")
		for _, k := range []string{"browseId", "videoId", "continuation"} {
			if v, ok := body[k].(string); ok {
				key += ":" + v
			}
		}
		page, ok := pages[key]
		if !ok {
			http.Error(w, key, 404)
			return
		}
		_ = json.NewEncoder(w).Encode(page)
	}))
	t.Cleanup(srv.Close)
	c := newClient(t.TempDir())
	c.http = srv.Client()
	c.http.Transport = rewrite{target: strings.TrimPrefix(srv.URL, "https://"), rt: srv.Client().Transport}
	return c
}

// rewrite sends every request to the test server.
type rewrite struct {
	target string
	rt     http.RoundTripper
}

func (r rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Host = r.target
	return r.rt.RoundTrip(req)
}

func text(s string) any { return map[string]any{"runs": []any{map[string]any{"text": s}}} }

func row(id, title, artist, album, clock, index string) any {
	cols := []any{}
	for _, s := range []string{title, artist, album} {
		cols = append(cols, map[string]any{"musicResponsiveListItemFlexColumnRenderer": map[string]any{"text": text(s)}})
	}
	r := map[string]any{"flexColumns": cols, "playlistItemData": map[string]any{"videoId": id},
		"fixedColumns": []any{map[string]any{"musicResponsiveListItemFixedColumnRenderer": map[string]any{"text": text(clock)}}}}
	if index != "" {
		r["index"] = text(index)
	}
	return map[string]any{"musicResponsiveListItemRenderer": r}
}

func header(title, artist, sub string) any {
	return map[string]any{"musicResponsiveHeaderRenderer": map[string]any{"title": text(title), "straplineTextOne": text(artist),
		"subtitle": text(sub), "thumbnail": map[string]any{"musicThumbnailRenderer": map[string]any{"thumbnail": map[string]any{
			"thumbnails": []any{map[string]any{"url": "https://lh3.example/x=w60-h60-l90-rj"}, map[string]any{"url": "https://lh3.example/x=w544-h544-l90-rj"}}}}}}}
}

func albumPage() any {
	return map[string]any{
		"contents": map[string]any{"twoColumnBrowseResultsRenderer": map[string]any{
			"tabs": []any{map[string]any{"tabRenderer": map[string]any{"content": map[string]any{"sectionListRenderer": map[string]any{
				"contents": []any{header("Whenever You Need Somebody", "Rick Astley", "Album • 1987")}}}}}},
			"secondaryContents": map[string]any{"sectionListRenderer": map[string]any{"contents": []any{
				map[string]any{"musicShelfRenderer": map[string]any{"contents": []any{
					row("aaa", "Never Gonna Give You Up", "", "", "3:34", "1"),
					row("", "Not playable here", "", "", "3:00", "2"),
					row("bbb", "Whenever You Need Somebody", "Rick Astley, Guest", "", "1:03:20", "3"),
				}}}}}}}}}
}

func TestAlbumOf(t *testing.T) {
	c := fakeMusic(t, map[string]any{"browse:MPREb_x": albumPage()})
	a, err := c.albumOf(context.Background(), "MPREb_x")
	if err != nil {
		t.Fatal(err)
	}
	if a.Title != "Whenever You Need Somebody" || a.Artist != "Rick Astley" || a.Kind != "Album" || a.Year != "1987" ||
		a.Cover != "https://lh3.example/x=w1200-h1200-l90-rj" || len(a.Tracks) != 2 {
		t.Fatalf("%+v", a)
	}
	t1, t3 := a.Tracks[0], a.Tracks[1]
	if t1.Number != 1 || t1.Artist != "Rick Astley" || t1.Seconds != 214 || t1.AlbumID != "MPREb_x" {
		t.Errorf("%+v", t1)
	}
	if t3.Number != 3 || t3.Artist != "Rick Astley, Guest" || t3.AlbumArtist != "Rick Astley" || t3.Seconds != 3800 {
		t.Errorf("%+v", t3)
	}
}

func TestPlaylistOfFollowsItsPages(t *testing.T) {
	more := map[string]any{"continuationItemRenderer": map[string]any{"continuationEndpoint": map[string]any{
		"continuationCommand": map[string]any{"token": "T2"}}}}
	first := map[string]any{"contents": map[string]any{"x": []any{header("Ma liste", "Moi", "Playlist"),
		map[string]any{"musicPlaylistShelfRenderer": map[string]any{"contents": []any{
			row("a1", "Un", "Artiste A", "Album A", "2:00", ""), row("a2", "Deux", "Artiste B", "", "2:10", ""), more}}},
		// Suggestions under the list: not the playlist's.
		map[string]any{"musicShelfRenderer": map[string]any{"contents": []any{row("zz", "Suggéré", "", "", "1:00", "")}}}}}}
	second := map[string]any{"onResponseReceivedActions": []any{map[string]any{"appendContinuationItemsAction": map[string]any{
		"continuationItems": []any{row("a2", "Deux", "Artiste B", "", "2:10", ""), row("a3", "Trois", "Artiste C", "Album C", "2:20", "")}}}}}
	c := fakeMusic(t, map[string]any{"browse:VLPLx": first, "browse:T2": second})
	title, tracks, err := c.playlistOf(context.Background(), "PLx", 100)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, x := range tracks {
		ids = append(ids, x.VideoID)
	}
	if title != "Ma liste" || strings.Join(ids, ",") != "a1,a2,a3" || tracks[0].Album != "Album A" || tracks[2].Artist != "Artiste C" {
		t.Errorf("%q %v %+v", title, ids, tracks)
	}
	_, cut, _ := c.playlistOf(context.Background(), "PLx", 2)
	if len(cut) != 2 {
		t.Errorf("%d tracks, max 2", len(cut))
	}
}

func TestTrackOf(t *testing.T) {
	byline := func(parts ...[3]string) any {
		var rs []any
		for _, p := range parts {
			r := map[string]any{"text": p[0]}
			if p[1] != "" {
				r["navigationEndpoint"] = map[string]any{"browseEndpoint": map[string]any{"browseId": p[1],
					"browseEndpointContextSupportedConfigs": map[string]any{"browseEndpointContextMusicConfig": map[string]any{"pageType": p[2]}}}}
			}
			rs = append(rs, r)
		}
		return map[string]any{"runs": rs}
	}
	next := func(id, title string, by any) any {
		return map[string]any{"contents": []any{map[string]any{"playlistPanelVideoRenderer": map[string]any{
			"videoId": id, "title": text(title), "lengthText": text("4:28"), "longBylineText": by}}}}
	}
	song := next("s1", "The Chill Zone", byline([3]string{"Royalty Free Music", "UC1", "MUSIC_PAGE_TYPE_ARTIST"}, [3]string{" • ", "", ""},
		[3]string{"Library V2", "MPREb_g", "MUSIC_PAGE_TYPE_ALBUM"}, [3]string{" • ", "", ""}, [3]string{"2015", "", ""}))
	video := next("v1", "SELECTA - let it go | Trance", byline([3]string{"NoCopyrightSounds", "UC2", "MUSIC_PAGE_TYPE_USER_CHANNEL"},
		[3]string{" • ", "", ""}, [3]string{"86K views", "", ""}))
	c := fakeMusic(t, map[string]any{"next:s1": song, "next:v1": video})
	s, err := c.trackOf(context.Background(), "s1")
	if err != nil || s.Album != "Library V2" || s.AlbumID != "MPREb_g" || s.Artist != "Royalty Free Music" || s.Year != "2015" || s.Seconds != 268 {
		t.Errorf("%+v %v", s, err)
	}
	v, err := c.trackOf(context.Background(), "v1")
	if err != nil || v.Album != "" || v.Artist != "NoCopyrightSounds" || v.Year != "" {
		t.Errorf("%+v %v", v, err)
	}
}

func TestEstimate(t *testing.T) {
	tracks := []Track{{Seconds: 100}, {}}
	if got := estimate(tracks, false); got != 340*17_000 {
		t.Errorf("%d", got)
	}
	if estimate(tracks, true) != 2*estimate(tracks, false) {
		t.Error("Premium weighs twice as much")
	}
}

func TestTakeTurns(t *testing.T) {
	items := []Item{{ID: "a1", Artist: "A"}, {ID: "a2", Artist: "A"}, {ID: "a3", Artist: "A"}, {ID: "b1", Artist: "B"}, {ID: "c1", Artist: "C"}, {ID: "b2", Artist: "B"}}
	got := takeTurns(items, func(it Item) string { return it.Artist }, 5)
	var ids []string
	for _, it := range got {
		ids = append(ids, it.ID)
	}
	if strings.Join(ids, ",") != "a1,b1,c1,a2,b2" {
		t.Fatalf("got %v", ids)
	}
}

func TestAlbumRelease(t *testing.T) {
	for in, want := range map[string]string{"Album • Nekfeu • 2016": "album", "Single • 2026": "single", "EP • Cozik • 2025": "ep", "2023": ""} {
		var it Item
		albumParts(&it, splitDots(in))
		if it.Release != want {
			t.Errorf("%q: %q, want %q", in, it.Release, want)
		}
	}
}

func TestSquareJPEG(t *testing.T) {
	// 480×360 with 45-pixel black bands, as YouTube's hqdefault.
	img := image.NewRGBA(image.Rect(0, 0, 480, 360))
	draw.Draw(img, image.Rect(0, 45, 480, 315), image.NewUniform(color.RGBA{200, 30, 30, 255}), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	out := squareJPEG(buf.Bytes(), true)
	got, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if b := got.Bounds(); b.Dx() != 270 || b.Dy() != 270 {
		t.Fatalf("%v", b)
	}
	// No black band left: the corners are the picture's red.
	if r, _, _, _ := got.At(2, 2).RGBA(); r < 150<<8 {
		t.Errorf("corner still black: %v", got.At(2, 2))
	}
	if squareJPEG([]byte("not a picture"), false) != nil {
		t.Error("garbage became a cover")
	}
}

func TestVideoTitle(t *testing.T) {
	for _, c := range []struct{ title, artist, want string }{
		{"Ren X Chinchilla - Chalk Outlines (Official Lyrics Video)", "Ren", "Chalk Outlines (feat. Chinchilla)"},
		{"Teddy Swims - Valerie (Amy Winehouse Cover)", "Teddy Swims", "Valerie (Amy Winehouse Cover)"},
		{"Marine - Plan B [Clip Officiel]", "Marine", "Plan B"},
		{"Plan B (Live à l'Olympia)", "Marine", "Plan B (Live à l'Olympia)"},
		{"Song | Official Music Video", "Someone", "Song"},
		{"Bambins", "Cozik", "Bambins"},
		{"Other Artist - Song (Official Video)", "Someone", "Other Artist - Song"},
		{"(Official Video)", "X", "(Official Video)"},
		{"Daft Punk - One More Time (Official Video) [HD]", "Daft Punk", "One More Time"},
	} {
		if got := videoTitle(c.title, c.artist); got != c.want {
			t.Errorf("%q: %q, want %q", c.title, got, c.want)
		}
	}
	for in, want := range map[string]string{"TeddySwimsVEVO": "TeddySwims", "Marine - Topic": "Marine", "VEVO": "VEVO", "Ren": "Ren"} {
		if got := videoArtist(in); got != want {
			t.Errorf("artist %q: %q", in, got)
		}
	}
}

// The account's lists, read through the TV client, show the song's name of a
// video, as the library does.
func TestTVTileTitle(t *testing.T) {
	tile := map[string]any{
		"metadata": map[string]any{"tileMetadataRenderer": map[string]any{
			"title": map[string]any{"simpleText": "The Big Push - Wade in the water (Official Video)"},
			"lines": []any{map[string]any{"lineRenderer": map[string]any{"items": []any{
				map[string]any{"lineItemRenderer": map[string]any{"text": map[string]any{"simpleText": "The Big Push"}}},
			}}}},
		}},
		"onSelectCommand": map[string]any{"watchEndpoint": map[string]any{"videoId": "aaaaaaaaaa1"}},
	}
	it, ok := tvTile(tile)
	if !ok || it.Title != "Wade in the water" || it.Artist != "The Big Push" {
		t.Fatalf("%v %+v", ok, it)
	}
}

// The account made a playlist when its tile shows views, not an author
// (ADR 0057); an artist line names the one wanted alone or among others.
func TestOwnedTileAndArtists(t *testing.T) {
	for s, want := range map[string]bool{
		"Playlist • 121 vues • 26 titres":              true,
		"Playlist • 1 view • 1 track":                  true,
		"Playlist • 1,2 k vues • 40 titres":            true,
		"Playlist • Quelqu'un d'autre • 26 titres":     false,
		"Playlist automatique • Quelqu'un • 84 titres": false,
		"Playlist • 12 titres":                         false,
	} {
		if got := reOwnTile.MatchString(s); got != want {
			t.Errorf("%q: %v", s, got)
		}
	}
	for line, want := range map[string]bool{"Georgio": true, "Georgio & BEN plg": true, "BEN plg, Georgio": true, "Georgiou": false, "Ren x Georgio": true} {
		if got := sameArtist(line, fold("Georgio")); got != want {
			t.Errorf("%q: %v", line, got)
		}
	}
	if _, err := (&Client{}).radioOf(t.Context(), ytmusicwire.RadioRequest{Video: "../etc"}); err == nil {
		t.Error("a path taken for a video")
	}
}
