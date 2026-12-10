package sqlstore_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/mediaanalysis/ffprobe"
	masqlstore "protoflix/server/internal/mediaanalysis/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/scanner"
	"protoflix/server/internal/transcoding/ffmpeg"
)

type musicEnv struct {
	*env
	dir      string
	src      library.Source
	coverDir string
	ff       string
}

func newMusicEnv(t *testing.T) *musicEnv {
	t.Helper()
	ffPath, err1 := exec.LookPath("ffmpeg")
	probe, err2 := exec.LookPath("ffprobe")
	if err1 != nil || err2 != nil {
		if os.Getenv("PROTOFLIX_REQUIRE_MEDIA_TESTS") != "" {
			t.Fatal("ffmpeg and ffprobe are required")
		}
		t.Skip("ffmpeg or ffprobe not found")
	}
	e := newEnv(t)
	dir := filepath.Join(t.TempDir(), "Musique")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	l, err := e.libs.Create(e.ctx, e.admin, "Musique", library.Music, []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	e.an = ma.NewAnalyzer(masqlstore.New(e.db), ffprobe.New(context.Background(), probe), ma.Options{})
	e.ident = catalog.NewIdentifier(e.store, catalog.IdentifierOptions{Analyses: true})
	m := &musicEnv{env: e, dir: dir, src: l.Sources[0], coverDir: filepath.Join(t.TempDir(), "covers"), ff: ffPath}
	e.svc.EnableMusic(catalog.MusicOptions{Store: e.store, CoverDir: m.coverDir, ExtractCover: ffmpeg.Engine{Path: ffPath}.ExtractCover})
	return m
}

// tone writes an audio file with tags; extra are more ffmpeg output arguments.
func (m *musicEnv) tone(rel string, tags map[string]string, extra ...string) {
	m.t.Helper()
	p := filepath.Join(m.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		m.t.Fatal(err)
	}
	args := []string{"-v", "error", "-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=2"}
	for k, v := range tags {
		args = append(args, "-metadata", k+"="+v)
	}
	args = append(append(args, extra...), p)
	if out, err := exec.Command(m.ff, args...).CombinedOutput(); err != nil {
		m.t.Fatalf("ffmpeg %s: %v: %s", rel, err, out)
	}
	_ = os.Chtimes(p, old, old)
}

func (m *musicEnv) sync() {
	m.t.Helper()
	if _, err := m.sc.Scan(m.ctx, scanner.SourceInfo{ID: m.src.ID, Root: m.src.Root}, true, false, nil); err != nil {
		m.t.Fatal(err)
	}
	// Before the analysis nothing is linked: tracks wait for their tags.
	src := catalog.SourceInfo{ID: m.src.ID, LibraryID: m.src.LibraryID, LibraryKind: "music", Root: m.dir}
	c, err := m.ident.IdentifySource(m.ctx, src, nil)
	if err != nil {
		m.t.Fatal(err)
	}
	if c.Linked != 0 {
		m.t.Fatalf("%d tracks linked before their analysis", c.Linked)
	}
	if _, err := m.an.AnalyseSource(m.ctx, m.src.ID, m.src.Root, nil); err != nil {
		m.t.Fatal(err)
	}
	if _, err := m.ident.IdentifySource(m.ctx, src, nil); err != nil {
		m.t.Fatal(err)
	}
}

func TestMusicFromTagsAndPaths(t *testing.T) {
	m := newMusicEnv(t)
	// Tagged album, high resolution.
	m.tone("Rangé n'importe où/a.flac", map[string]string{"title": "Angel", "artist": "Massive Attack", "album_artist": "Massive Attack",
		"album": "Mezzanine", "track": "1/11", "date": "1998-04-20", "genre": "Trip-hop; Electronic"}, "-ar", "96000", "-sample_fmt", "s32")
	m.tone("Ailleurs/b.flac", map[string]string{"title": "Teardrop", "artist": "Massive Attack", "album_artist": "Massive Attack",
		"album": "Mezzanine", "track": "3", "disc": "1/1"})
	// No album artist, two artists in a folder: one album, various artists.
	m.tone("Compil/01.mp3", map[string]string{"title": "Un", "artist": "Alpha", "album": "Été 2000", "track": "1"})
	m.tone("Compil/02.mp3", map[string]string{"title": "Deux", "artist": "Beta", "album": "Été 2000", "track": "2"})
	// Wrong numbers: nothing disappears.
	m.tone("Faux/x.mp3", map[string]string{"title": "Premier", "artist": "Gamma", "album_artist": "Gamma", "album": "Faux", "track": "1"})
	m.tone("Faux/y.mp3", map[string]string{"title": "Second", "artist": "Gamma", "album_artist": "Gamma", "album": "Faux", "track": "1"})
	// No tags at all.
	m.tone("Nina Simone/Pastel Blues (1965)/CD2/04 - Sinnerman.ogg", nil)

	m.sync()
	ctx := context.Background()
	page, err := m.svc.Albums(ctx, m.admin, catalog.MusicQuery{Sort: "title"}, "")
	if err != nil {
		t.Fatal(err)
	}
	byTitle := map[string]catalog.AlbumSummary{}
	for _, a := range page.Items {
		byTitle[a.Title] = a
	}
	if page.Total != 4 || len(byTitle) != 4 {
		t.Fatalf("albums: %+v", page.Items)
	}
	mez := byTitle["Mezzanine"]
	if mez.Artist.Name != "Massive Attack" || mez.Artist.Various || mez.TrackCount != 2 || mez.Year == nil || *mez.Year != 1998 {
		t.Fatalf("tags over folders: %+v", mez)
	}
	if strings.Join(mez.Genres, ",") != "Trip-hop,Electronic" {
		t.Fatalf("genres: %v", mez.Genres)
	}
	if byTitle["Été 2000"].Artist.Name != catalog.VariousArtists || !byTitle["Été 2000"].Artist.Various || byTitle["Été 2000"].TrackCount != 2 || !byTitle["Été 2000"].Compilation {
		t.Fatalf("compilation: %+v", byTitle["Été 2000"])
	}
	if byTitle["Faux"].TrackCount != 2 {
		t.Fatalf("a track disappeared behind a repeated number: %+v", byTitle["Faux"])
	}
	blues := byTitle["Pastel Blues"]
	if blues.Artist.Name != "Nina Simone" || blues.Year == nil || *blues.Year != 1965 {
		t.Fatalf("from the path: %+v", blues)
	}

	mezID, _ := id.Decode(id.Item, mez.ID)
	d, err := m.svc.AlbumOf(ctx, m.admin, mezID)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Tracks) != 2 || d.Tracks[0].Title != "Angel" || d.Tracks[0].Number != 1 || d.Tracks[1].Title != "Teardrop" || d.Tracks[1].Number != 3 {
		t.Fatalf("tracks: %+v", d.Tracks)
	}
	f := d.Tracks[0].Format
	if f == nil || f.Codec != "flac" || !f.Lossless || !f.HiRes || f.SampleRate != 96000 {
		t.Fatalf("format: %+v", f)
	}
	bluesID, _ := id.Decode(id.Item, blues.ID)
	bd, err := m.svc.AlbumOf(ctx, m.admin, bluesID)
	if err != nil || bd.Tracks[0].Title != "Sinnerman" || bd.Tracks[0].Disc != 2 || bd.Tracks[0].Number != 4 {
		t.Fatalf("from the path: %+v, %v", bd.Tracks, err)
	}

	// A track starts like a film; an album does not.
	track, _ := id.Decode(id.Item, d.Tracks[0].ID)
	if pl, err := m.svc.Playable(ctx, m.admin, track, nil); err != nil || pl.Container != "flac" {
		t.Fatalf("playable: %+v, %v", pl, err)
	}
	if _, err := m.svc.Playable(ctx, m.admin, mezID, nil); !errors.Is(err, catalog.ErrNotPlayable) {
		t.Fatalf("album playable: %v", err)
	}

	// Music stays out of the views of films.
	list, err := m.svc.List(ctx, m.admin, catalog.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 0 {
		t.Fatalf("albums in /items: %+v", list.Items)
	}
	if _, err := m.svc.Get(ctx, m.admin, mezID); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("album in /items/{id}: %v", err)
	}
	if _, err := m.svc.Children(ctx, m.admin, mezID); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("children of an album: %v", err)
	}

	// Artists and search.
	artists, err := m.svc.Artists(ctx, m.admin, catalog.MusicQuery{}, "")
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, a := range artists.Items {
		names = append(names, a.Name)
	}
	if got := strings.Join(names, "|"); got != "Artistes variés|Gamma|Massive Attack|Nina Simone" {
		t.Fatalf("artists: %s", got)
	}
	found, err := m.svc.SearchMusic(ctx, m.admin, "téardr", 10) // accents do not matter
	if err != nil || len(found.Tracks) != 1 {
		t.Fatalf("search: %+v, %v", found, err)
	}
	found, err = m.svc.SearchMusic(ctx, m.admin, "TEARDR", 10)
	if err != nil || len(found.Tracks) != 1 || found.Tracks[0].AlbumTitle != "Mezzanine" {
		t.Fatalf("search: %+v, %v", found, err)
	}
	found, err = m.svc.SearchMusic(ctx, m.admin, "ete 20", 10)
	if err != nil || len(found.Albums) != 1 {
		t.Fatalf("search without accents: %+v, %v", found, err)
	}
	found, err = m.svc.SearchMusic(ctx, m.admin, "%", 10)
	if err != nil || len(found.Tracks)+len(found.Albums)+len(found.Artists) != 0 {
		t.Fatalf("wildcards are not text: %+v, %v", found, err)
	}
}

func TestMusicFollowsTheRights(t *testing.T) {
	m := newMusicEnv(t)
	m.tone("A/B/01 - C.mp3", map[string]string{"title": "C", "artist": "A", "album_artist": "A", "album": "B"})
	m.sync()
	ctx := context.Background()
	page, err := m.svc.Albums(ctx, m.admin, catalog.MusicQuery{}, "")
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("%+v %v", page, err)
	}
	album, _ := id.Decode(id.Item, page.Items[0].ID)
	artist, _ := id.Decode(id.Artist, page.Items[0].Artist.ID)
	d, err := m.svc.AlbumOf(ctx, m.admin, album)
	if err != nil {
		t.Fatal(err)
	}
	track, _ := id.Decode(id.Item, d.Tracks[0].ID)

	// No right on any library.
	out := identity.Principal{AccountID: id.New(), Role: identity.RoleAdult}
	if got, err := m.svc.Albums(ctx, out, catalog.MusicQuery{}, ""); err != nil || got.Total != 0 {
		t.Fatalf("albums: %+v, %v", got, err)
	}
	if got, err := m.svc.Artists(ctx, out, catalog.MusicQuery{}, ""); err != nil || got.Total != 0 {
		t.Fatalf("artists: %+v, %v", got, err)
	}
	if _, err := m.svc.AlbumOf(ctx, out, album); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("album: %v", err)
	}
	if _, err := m.svc.ArtistOf(ctx, out, artist); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("artist: %v", err)
	}
	if _, err := m.svc.AlbumCover(ctx, out, album); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("cover: %v", err)
	}
	if _, err := m.svc.Playable(ctx, out, track, nil); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("playable: %v", err)
	}
	if got, err := m.svc.SearchMusic(ctx, out, "c", 10); err != nil || len(got.Tracks)+len(got.Albums)+len(got.Artists) != 0 {
		t.Fatalf("search: %+v, %v", got, err)
	}

	// An age limit does not hide music: nothing rates it.
	kid := identity.Principal{AccountID: id.New(), Role: identity.RoleChild, Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.Age10}}
	if got, err := m.svc.Albums(ctx, kid, catalog.MusicQuery{}, ""); err != nil || got.Total != 1 {
		t.Fatalf("under an age limit: %+v, %v", got, err)
	}
}

func TestAlbumCoverFromTheFolderElseTheFile(t *testing.T) {
	m := newMusicEnv(t)
	ctx := context.Background()
	jpeg := filepath.Join(t.TempDir(), "c.jpg")
	if out, err := exec.Command(m.ff, "-v", "error", "-y", "-f", "lavfi", "-i", "color=red:s=32x32:d=0.1", "-frames:v", "1", jpeg).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	// Inside the file.
	mp3 := filepath.Join(m.dir, "Inside", "Album", "01 - In.mp3")
	if err := os.MkdirAll(filepath.Dir(mp3), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(m.ff, "-v", "error", "-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=2", "-i", jpeg, "-map", "0:a", "-map", "1:v",
		"-c:v", "copy", "-disposition:v", "attached_pic", "-metadata", "title=In", "-metadata", "album=Dedans", "-metadata", "artist=Inside", mp3).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	_ = os.Chtimes(mp3, old, old)
	// In the folder.
	m.tone("Folder/Album/01 - Out.mp3", map[string]string{"title": "Out", "album": "Dehors", "artist": "Folder"})
	b, err := os.ReadFile(jpeg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.dir, "Folder", "Album", "cover.jpg"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	// A page pretending to be a picture, and nothing else.
	m.tone("Fake/Album/01 - Page.mp3", map[string]string{"title": "Page", "album": "Piege", "artist": "Fake"})
	if err := os.WriteFile(filepath.Join(m.dir, "Fake", "Album", "cover.jpg"), []byte("<!doctype html><script>alert(1)</script>"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.sync()
	page, err := m.svc.Albums(ctx, m.admin, catalog.MusicQuery{Sort: "title"}, "")
	if err != nil || len(page.Items) != 3 {
		t.Fatalf("%+v %v", page, err)
	}
	for _, a := range page.Items {
		album, _ := id.Decode(id.Item, a.ID)
		img, err := m.svc.AlbumCover(ctx, m.admin, album)
		switch a.Title {
		case "Dedans", "Dehors":
			if err != nil || img.ContentType != "image/jpeg" {
				t.Fatalf("%s: %+v, %v", a.Title, img, err)
			}
			got, _ := os.ReadFile(img.Path)
			if string(got[:2]) != "\xff\xd8" {
				t.Fatalf("%s: not a JPEG", a.Title)
			}
		case "Piege":
			if !errors.Is(err, catalog.ErrNotFound) {
				t.Fatalf("a page served as a cover: %+v, %v", img, err)
			}
		default:
			t.Fatal(fmt.Sprint("unexpected album ", a.Title))
		}
	}
}

// ReplayGain tags reach the tracks served (lot 4 of the player, ADR 0057).
func TestMusicReplayGain(t *testing.T) {
	m := newMusicEnv(t)
	m.tone("G/1.flac", map[string]string{"title": "Fort", "artist": "G", "album_artist": "G", "album": "Gain", "track": "1",
		"REPLAYGAIN_TRACK_GAIN": "-7.25 dB", "REPLAYGAIN_ALBUM_GAIN": "-6.10 dB"})
	m.tone("G/2.flac", map[string]string{"title": "Nu", "artist": "G", "album_artist": "G", "album": "Gain", "track": "2"})
	m.sync()
	ctx := context.Background()
	page, err := m.svc.Albums(ctx, m.admin, catalog.MusicQuery{Sort: "title"}, "")
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("albums: %+v %v", page.Items, err)
	}
	albumID, _ := id.Decode(id.Item, page.Items[0].ID)
	a, err := m.svc.AlbumOf(ctx, m.admin, albumID)
	if err != nil || len(a.Tracks) != 2 {
		t.Fatalf("album: %+v %v", a, err)
	}
	g := a.Tracks[0].Gain
	if g == nil || g.TrackDB == nil || *g.TrackDB != -7.25 || g.AlbumDB == nil || *g.AlbumDB != -6.1 {
		t.Fatalf("tagged gain: %+v", g)
	}
	if a.Tracks[1].Gain != nil {
		t.Fatalf("an untagged track has no gain: %+v", a.Tracks[1].Gain)
	}
}

func TestParseReplayGain(t *testing.T) {
	for in, want := range map[string]float64{"-6.54 dB": -6.54, "+2.1 db": 2.1, "3": 3} {
		g := catalog.ParseReplayGain(in, "")
		if g == nil || g.TrackDB == nil || *g.TrackDB != want {
			t.Errorf("%q: %+v", in, g)
		}
	}
	for _, bad := range []string{"", "loud", "NaN dB", "-99 dB"} {
		if g := catalog.ParseReplayGain(bad, bad); g != nil {
			t.Errorf("%q gave %+v", bad, g)
		}
	}
}

// Lyrics beside a song are served; a song without any answers not found (lot 6).
func TestMusicLyrics(t *testing.T) {
	m := newMusicEnv(t)
	m.tone("L/1.flac", map[string]string{"title": "Chanté", "artist": "L", "album_artist": "L", "album": "Paroles", "track": "1"})
	m.tone("L/2.flac", map[string]string{"title": "Muet", "artist": "L", "album_artist": "L", "album": "Paroles", "track": "2"})
	if err := os.WriteFile(filepath.Join(m.dir, "L", "1.lrc"), []byte("[00:01.00]Un\n[00:02.50]Deux\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.sync()
	ctx := context.Background()
	page, err := m.svc.Albums(ctx, m.admin, catalog.MusicQuery{Sort: "title"}, "")
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("albums: %+v %v", page.Items, err)
	}
	albumID, _ := id.Decode(id.Item, page.Items[0].ID)
	a, err := m.svc.AlbumOf(ctx, m.admin, albumID)
	if err != nil || len(a.Tracks) != 2 {
		t.Fatalf("album: %+v %v", a, err)
	}
	sung, _ := id.Decode(id.Item, a.Tracks[0].ID)
	l, err := m.svc.TrackLyrics(ctx, m.admin, sung)
	if err != nil || !l.Synced || len(l.Lines) != 2 || *l.Lines[1].AtMs != 2500 || l.Lines[1].Text != "Deux" {
		t.Fatalf("lyrics: %+v %v", l, err)
	}
	mute, _ := id.Decode(id.Item, a.Tracks[1].ID)
	if _, err := m.svc.TrackLyrics(ctx, m.admin, mute); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("a song without lyrics: %v", err)
	}
}
