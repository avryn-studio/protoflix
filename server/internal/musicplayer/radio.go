package musicplayer

import (
	"context"
	"math"
	"math/rand/v2"
	"sort"
	"strings"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// The "same tastes" radio (ADR 0057 §4): the library first, YouTube Music's
// radio of the song, and the account's tastes weighing on the choice.

// Weights of tastes, by artist (ADR 0051): a play here 3, a liked song 1.
const (
	weightPlay    = 3.0
	weightLike    = 1.0
	weightNotThis = -2.0
	// tasteful: an account with this many artists played has tastes, and
	// the radio keeps unknown artists to discoveryMax songs in a pack.
	tasteful     = 10
	discoveryMax = 2
	// perArtistMax: songs of one artist in a pack at most.
	perArtistMax = 3
	// libraryBonus: what is here plays first when it fits.
	libraryBonus = 1.6
	// afterGap: two plays this close are "one after the other".
	afterGap = 20 * time.Minute
)

// tastes are an account's, from what it played and liked here.
type tastes struct {
	score map[string]float64        // by artist key
	name  map[string]string         // artist key → a name
	after map[string]map[string]int // artist key → artists played right after
	known int                       // artists played or liked
}

func newTastes() *tastes {
	return &tastes{score: map[string]float64{}, name: map[string]string{}, after: map[string]map[string]int{}}
}

// Play is a song an account played, kept for its tastes.
type Play struct {
	Song     string // its key
	Artist   string
	PlayedMs int64
	Skipped  bool
	At       time.Time
}

// counts: a play heard for 30 s at least, or to its end.
func (p Play) counts() bool {
	return !p.Skipped || time.Duration(p.PlayedMs)*time.Millisecond >= earlySkip
}

func (t *tastes) add(artist string, w float64) {
	k := catalog.ArtistKey(artist)
	if k == "" || k == "various artists" {
		return
	}
	if _, ok := t.name[k]; !ok {
		t.name[k] = strings.TrimSpace(artist)
	}
	t.score[k] += w
}

// build reads plays, the latest first, and what the account liked or refused.
func (t *tastes) build(plays []Play, likes, refused []Song) {
	for _, p := range plays {
		if p.counts() {
			t.add(p.Artist, weightPlay)
		}
	}
	for _, s := range likes {
		t.add(s.Artist, weightLike)
	}
	for _, s := range refused {
		t.add(s.Artist, weightNotThis)
	}
	// One after the other, in time order.
	sorted := append([]Play{}, plays...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].At.Before(sorted[j].At) })
	for i := 1; i < len(sorted); i++ {
		a, b := sorted[i-1], sorted[i]
		ka, kb := catalog.ArtistKey(a.Artist), catalog.ArtistKey(b.Artist)
		if ka == "" || kb == "" || ka == kb || !b.counts() || b.At.Sub(a.At) > afterGap {
			continue
		}
		if t.after[ka] == nil {
			t.after[ka] = map[string]int{}
		}
		t.after[ka][kb]++
	}
	for _, s := range t.score {
		if s > 0 {
			t.known++
		}
	}
}

// weight of an artist for the account: from 1, more for what it plays.
func (t *tastes) weight(artistKey string) float64 {
	s := t.score[artistKey]
	if s <= 0 {
		return 1 + s/10 // refused songs pull an artist down, never to nothing
	}
	return 1 + math.Log1p(s)/3
}

func (t *tastes) top(n int, without string) []string {
	type kv struct {
		k string
		v float64
	}
	var all []kv
	for k, v := range t.score {
		if v > 0 && k != without {
			all = append(all, kv{k, v})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].v > all[j].v || all[i].v == all[j].v && all[i].k < all[j].k })
	var out []string
	for i := 0; i < len(all) && i < n; i++ {
		out = append(out, all[i].k)
	}
	return out
}

// candidate is a song the radio may choose.
type candidate struct {
	song   Song
	reason Reason
	score  float64
}

// radioInput is what a draw starts from and must leave out.
type radioInput struct {
	seed       Song
	seen       map[string]bool // every key of the listening, skipped ones
	refused    map[string]bool // "Pas ce titre", for good
	avoid      map[string]int  // artists left out for a few songs
	lastArtist string
	n          int
}

// Library is what the player reads of the music library (*catalog.Service).
type Library interface {
	RadioTracks(ctx context.Context, p identity.Principal, r catalog.RadioQuery) ([]catalog.RadioTrack, error)
	RadioTracksByID(ctx context.Context, p identity.Principal, ids []id.ID) (map[id.ID]catalog.RadioTrack, error)
	TracksOfVideos(ctx context.Context, p identity.Principal, refs []catalog.SongRef) (map[int]catalog.RadioTrack, error)
	TrackPlays(ctx context.Context, p identity.Principal, before time.Time, limit int) ([]catalog.TrackPlay, error)
	AlbumOf(ctx context.Context, p identity.Principal, albumID id.ID) (catalog.AlbumDetail, error)
	PlaylistOf(ctx context.Context, p identity.Principal, playlistID id.ID) (catalog.PlaylistDetail, error)
	ArtistOf(ctx context.Context, p identity.Principal, artistID id.ID) (catalog.ArtistDetail, error)
}

// YouTube is what the player asks of the YouTube Music module (downloads).
type YouTube interface {
	// Allowed: the module runs and p may use it (an administrator, or an
	// adult who may download).
	Allowed(p identity.Principal) bool
	Radio(ctx context.Context, r ytmusicwire.RadioRequest) (ytmusicwire.Radio, error)
	// Page opens an account's own playlists to it only (ADR 0059).
	Page(ctx context.Context, p identity.Principal, pageID string) (ytmusicwire.Page, error)
	// Prepare starts bringing a passing song, without waiting.
	Prepare(video string)
	// State says whether a passing song is here, or YouTube refused it.
	State(video string) (ready, failed bool)
	// Liked counts a like as a listen of a passing song (ADR 0051).
	Liked(ctx context.Context, p identity.Principal, video string)
}

// songOfTrack is a library track as a queue plays it.
func songOfTrack(r catalog.RadioTrack) Song {
	t := r.Track
	return Song{Source: SourceLibrary, TrackID: id.Encode(id.Item, t.ID), AlbumID: id.Encode(id.Item, t.AlbumID), VideoID: r.Video,
		Title: t.Title, Artist: firstNonEmpty(t.Artist, r.AlbumArtist), Album: r.AlbumTitle, DurationMs: t.Duration.Milliseconds(),
		CoverURL: catalog.MusicCoverURL(t.AlbumID), Format: catalog.TrackFormat(t), Gain: t.Gain, Genres: r.Genres}
}

// songOfYouTube is a song of YouTube Music, played in passing.
func songOfYouTube(it ytmusicwire.Item) Song {
	return Song{Source: SourceYouTube, VideoID: it.ID, Title: it.Title, Artist: firstNonEmpty(it.Artist, it.Subtitle), Album: it.Album,
		DurationMs: int64(it.Seconds) * 1000, CoverURL: it.Image}
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

// pick chooses n songs of the candidates: weighted at random, never the same
// artist twice in a row, perArtistMax of one artist, and when the account has
// tastes, discoveryMax songs of artists it never played. The rule on unknown
// artists gives way rather than end the radio.
func pick(cands []candidate, in radioInput, t *tastes, rng *rand.Rand) []candidate {
	// The same song from several sources once, by its best score.
	best := map[string]int{}
	var pool []candidate
	for _, c := range cands {
		dup := false
		for _, k := range c.song.keys() {
			if in.seen[k] || in.refused[k] {
				dup = true
				break
			}
		}
		if dup || in.avoid[artistOf(c.song)] > 0 || c.score <= 0 {
			continue
		}
		j, ok := -1, false
		for _, k := range c.song.keys() {
			if j, ok = best[k]; ok {
				break
			}
		}
		if ok {
			if c.score > pool[j].score {
				pool[j] = c
			}
			continue
		}
		for _, k := range c.song.keys() {
			best[k] = len(pool)
		}
		pool = append(pool, c)
	}
	var out []candidate
	last := in.lastArtist
	perArtist := map[string]int{}
	discovered := 0
	strict := t.known >= tasteful
	for len(out) < in.n && len(pool) > 0 {
		chosen := -1
		for _, relax := range []bool{false, true} {
			total := 0.0
			ok := make([]bool, len(pool))
			for i, c := range pool {
				a := artistOf(c.song)
				if a == last && a != "" || perArtist[a] >= perArtistMax {
					continue
				}
				if !relax && strict && t.score[a] <= 0 && a != artistOf(in.seed) && discovered >= discoveryMax {
					continue
				}
				ok[i] = true
				total += c.score
			}
			if total == 0 {
				continue
			}
			x := rng.Float64() * total
			for i, c := range pool {
				if !ok[i] {
					continue
				}
				if x -= c.score; x <= 0 {
					chosen = i
					break
				}
			}
			if chosen < 0 { // rounding
				for i := len(pool) - 1; i >= 0; i-- {
					if ok[i] {
						chosen = i
						break
					}
				}
			}
			break
		}
		if chosen < 0 {
			break // only the last artist is left: better stop than repeat
		}
		c := pool[chosen]
		pool = append(pool[:chosen], pool[chosen+1:]...)
		a := artistOf(c.song)
		if strict && t.score[a] <= 0 && a != artistOf(in.seed) {
			discovered++
		}
		perArtist[a]++
		last = a
		out = append(out, c)
	}
	return out
}
