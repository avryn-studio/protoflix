// Package musicplayer is the music player's server side (ADR 0057): one
// queue per device of an account, its settings, the "same tastes" radio that
// follows what was launched, and "J'aime" / "Pas ce titre".
//
// The clients show and play the queue; the server decides what comes next.
// A client holds a window of the next five songs and reports afterwards what
// it played (advance), late or in a batch when the network comes back.
package musicplayer

import (
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/catalog"
)

// Sizes of a queue.
const (
	// Window: the songs after the current one a client holds and plays alone.
	Window = 5
	// radioPack: the radio adds this many songs at a time, when fewer than
	// Window remain after the current one.
	radioPack = 10
	// keptPlayed: songs already played kept at the head, for "Précédent"
	// and the resume.
	keptPlayed = 200
	// maxItems bounds a queue (a playlist holds 5000 tracks at most).
	maxItems = 6000
	// maxNextUp bounds "À suivre".
	maxNextUp = 500
	// earlySkip: a song skipped before this is "not this one" for the
	// rest of the listening.
	earlySkip = 30 * time.Second
	// avoidFor: after an early skip, the radio leaves out its artist for
	// this many songs.
	avoidFor = 10
)

// Parts of a queue, read in this order after the current song.
const (
	PartNextUp  = "next_up" // added by hand
	PartContext = "context" // what was launched
	PartAuto    = "auto"    // the radio
	// PartOffline: played away from the queue, as the phone reported when the
	// network came back. Only among what was played.
	PartOffline = "offline"
)

// Sources of a song.
const (
	SourceLibrary = "library"
	SourceYouTube = "youtube"
)

// Repeat modes.
const (
	RepeatOff = "off"
	RepeatAll = "all"
	RepeatOne = "one"
)

// Kinds of context.
const (
	KindTrack    = "track"
	KindAlbum    = "album"
	KindPlaylist = "playlist"
	KindArtist   = "artist"
	KindRadio    = "radio"
	KindLiked    = "liked"
)

// Reason says why the radio chose a song, ready to show.
type Reason struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

// Reason codes.
const (
	ReasonSeed          = "seed"
	ReasonSameArtist    = "same_artist"
	ReasonListenedAfter = "listened_after"
	ReasonSameGenre     = "same_genre"
	ReasonTaste         = "taste"
	ReasonYouTubeRadio  = "youtube_radio"
)

// Song is what an item plays: a track of the library or a YouTube song.
type Song struct {
	Source     string               `json:"source"`
	TrackID    string               `json:"track_id,omitempty"`
	AlbumID    string               `json:"album_id,omitempty"`
	VideoID    string               `json:"video_id,omitempty"`
	Title      string               `json:"title"`
	Artist     string               `json:"artist"`
	Album      string               `json:"album,omitempty"`
	DurationMs int64                `json:"duration_ms,omitempty"`
	CoverURL   string               `json:"cover_url,omitempty"`
	Format     *catalog.AudioFormat `json:"format,omitempty"`
	Gain       *catalog.ReplayGain  `json:"replaygain,omitempty"`
	// What the radio weighs, not shown.
	Genres []string `json:"genres,omitempty"`
}

// Key identifies a song within a listening: never twice the same.
func (s Song) Key() string {
	if s.Source == SourceLibrary && s.TrackID != "" {
		return "t:" + s.TrackID
	}
	return "v:" + s.VideoID
}

// keys are all the ways a song is the same: its track, and its video.
func (s Song) keys() []string {
	var out []string
	if s.TrackID != "" {
		out = append(out, "t:"+s.TrackID)
	}
	if s.VideoID != "" {
		out = append(out, "v:"+s.VideoID)
	}
	if k := titleKey(s.Artist, s.Title); k != "" {
		out = append(out, "n:"+k)
	}
	return out
}

// titleKey: the same artist and title, what is between brackets aside.
func titleKey(artist, title string) string {
	if i := strings.IndexAny(title, "([{"); i > 0 {
		title = title[:i]
	}
	a, t := catalog.ArtistKey(artist), catalog.ArtistKey(title)
	if t == "" {
		return ""
	}
	return a + "|" + t
}

// artistOf groups songs by artist: never two in a row.
func artistOf(s Song) string { return catalog.ArtistKey(s.Artist) }

// Item is a place in a queue.
type Item struct {
	ID   string `json:"id"`
	Part string `json:"part"`
	Song
	Reason *Reason `json:"reason,omitempty"`
	// Unavailable: passed without a word (file gone, right withdrawn, refused
	// by YouTube); Why says it.
	Unavailable string `json:"unavailable,omitempty"`
	// Order in its context, to undo a shuffle.
	Ord int `json:"ord,omitempty"`
	// PlayedAt: when it was played (reports).
	PlayedAt *time.Time `json:"played_at,omitempty"`
}

// Context is what was launched.
type Context struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	// Radio: whether the radio may follow it (not a playlist of the user's).
	Radio bool `json:"radio"`
	// Mix: a Mix of YouTube Music, which goes on in its own order instead of
	// the radio (module 1.0.11).
	Mix bool `json:"mix,omitempty"`
}

// Settings of a listening.
type Settings struct {
	Autoplay bool   `json:"autoplay"`
	Shuffle  bool   `json:"shuffle"`
	Repeat   string `json:"repeat"`
}

// Queue is a device's queue.
type Queue struct {
	Context  Context  `json:"context"`
	Settings Settings `json:"settings"`
	Items    []Item   `json:"items"`
	// Current is the index of the song playing, -1 before the first.
	Current int `json:"current"`
	// Next is the number of the next item.
	Next int `json:"next"`
	// Seed is what the radio starts from: the context's seed, then the last
	// song played.
	Seed Song `json:"seed"`
	// Avoid: artists the radio leaves out for a few songs, after an early
	// skip, by artist key and songs left.
	Avoid map[string]int `json:"avoid,omitempty"`
	// Skipped: songs skipped early, left out for the rest of the listening.
	Skipped []string `json:"skipped,omitempty"`
	// Ended: the queue ran out.
	Ended bool `json:"ended,omitempty"`
}

func (q *Queue) newItem(part string, s Song, r *Reason) Item {
	q.Next++
	return Item{ID: strconv.Itoa(q.Next), Part: part, Song: s, Reason: r}
}

// index of an item, -1 if none.
func (q *Queue) index(itemID string) int {
	for i := range q.Items {
		if q.Items[i].ID == itemID {
			return i
		}
	}
	return -1
}

// CurrentItem is the song playing, if any.
func (q *Queue) CurrentItem() (Item, bool) {
	if q.Current < 0 || q.Current >= len(q.Items) {
		return Item{}, false
	}
	return q.Items[q.Current], true
}

// upcoming is the index of the first song after the current one.
func (q *Queue) upcoming() int { return q.Current + 1 }

// remaining counts the playable songs after the current one.
func (q *Queue) remaining() int {
	n := 0
	for i := q.upcoming(); i < len(q.Items); i++ {
		if q.Items[i].Unavailable == "" {
			n++
		}
	}
	return n
}

// seen holds every key of the songs of the queue, played ones included, and
// those skipped early.
func (q *Queue) seen() map[string]bool {
	out := map[string]bool{}
	for _, it := range q.Items {
		for _, k := range it.keys() {
			out[k] = true
		}
	}
	for _, k := range q.Skipped {
		out[k] = true
	}
	return out
}

// lastArtist is the artist of the last song of the queue.
func (q *Queue) lastArtist() string {
	for i := len(q.Items) - 1; i >= 0; i-- {
		if q.Items[i].Unavailable == "" {
			return artistOf(q.Items[i].Song)
		}
	}
	return ""
}

// newQueue launches songs of a context.
func newQueue(c Context, songs []Song, start int, set Settings, seed Song, rng *rand.Rand) Queue {
	q := Queue{Context: c, Settings: set, Current: -1, Seed: seed}
	for i, s := range songs {
		it := q.newItem(PartContext, s, nil)
		it.Ord = i + 1
		q.Items = append(q.Items, it)
	}
	if start < 0 || start >= len(q.Items) {
		start = 0
	}
	if set.Shuffle && len(q.Items) > 1 {
		// The song asked for first, the rest mixed.
		first := q.Items[start]
		rest := append(append([]Item{}, q.Items[:start]...), q.Items[start+1:]...)
		rng.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
		q.Items = append([]Item{first}, rest...)
		start = 0
	}
	if len(q.Items) > 0 {
		q.Current = start
	}
	return q
}

// contextLeft is the range of context songs after the current one.
func (q *Queue) contextAfterCurrent() []int {
	var out []int
	for i := q.upcoming(); i < len(q.Items); i++ {
		if q.Items[i].Part == PartContext {
			out = append(out, i)
		}
	}
	return out
}

// setShuffle mixes the rest of the context, or gives it back its order.
// "À suivre" stays where it is; the radio is always mixed.
func (q *Queue) setShuffle(on bool, rng *rand.Rand) {
	q.Settings.Shuffle = on
	idx := q.contextAfterCurrent()
	if len(idx) < 2 {
		return
	}
	items := make([]Item, len(idx))
	for i, j := range idx {
		items[i] = q.Items[j]
	}
	if on {
		rng.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
	} else {
		sortByOrd(items)
	}
	for i, j := range idx {
		q.Items[j] = items[i]
	}
}

func sortByOrd(items []Item) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j].Ord < items[j-1].Ord; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

// addNextUp places songs added by hand: "next" right after the current song
// (before what was added before), "last" after the last of "À suivre".
func (q *Queue) addNextUp(songs []Song, next bool) []Item {
	at := q.upcoming()
	if !next {
		for at < len(q.Items) && q.Items[at].Part == PartNextUp {
			at++
		}
	}
	added := make([]Item, len(songs))
	for i, s := range songs {
		added[i] = q.newItem(PartNextUp, s, nil)
	}
	tail := append([]Item{}, q.Items[at:]...)
	q.Items = append(append(q.Items[:at], added...), tail...)
	q.settle()
	return added
}

// remove takes an upcoming item away; the current or a played one stays.
func (q *Queue) remove(itemID string) bool {
	i := q.index(itemID)
	if i <= q.Current || i < 0 {
		return false
	}
	q.Items = append(q.Items[:i], q.Items[i+1:]...)
	return true
}

// order puts these upcoming items first, in this order; the others follow in
// theirs. An item moved into "À suivre" territory takes its part.
func (q *Queue) order(itemIDs []string) bool {
	up := q.upcoming()
	if up > len(q.Items) {
		return len(itemIDs) == 0
	}
	rest := q.Items[up:]
	byID := map[string]Item{}
	for _, it := range rest {
		byID[it.ID] = it
	}
	used := map[string]bool{}
	var first []Item
	for _, s := range itemIDs {
		it, ok := byID[s]
		if !ok || used[s] {
			return false
		}
		used[s] = true
		first = append(first, it)
	}
	var others []Item
	for _, it := range rest {
		if !used[it.ID] {
			others = append(others, it)
		}
	}
	q.Items = append(append(q.Items[:up], first...), others...)
	return true
}

// clear empties what comes, or one part of it.
func (q *Queue) clear(part string) {
	up := q.upcoming()
	if up > len(q.Items) {
		return
	}
	var keep []Item
	for _, it := range q.Items[up:] {
		if part != "" && it.Part != part {
			keep = append(keep, it)
		}
	}
	q.Items = append(q.Items[:up], keep...)
}

// trim forgets the oldest songs played, beyond keptPlayed.
func (q *Queue) trim() {
	if extra := q.Current - keptPlayed; extra > 0 {
		q.Items = append([]Item{}, q.Items[extra:]...)
		q.Current -= extra
	}
	if len(q.Items) > maxItems {
		q.Items = q.Items[:maxItems]
	}
}

// repeatContext appends the context again, when it ran out and repeat all is
// on: in its order, or mixed.
func (q *Queue) repeatContext(rng *rand.Rand) bool {
	var ctx []Item
	for _, it := range q.Items {
		if it.Part == PartContext {
			ctx = append(ctx, it)
		}
	}
	if len(ctx) == 0 {
		return false
	}
	sortByOrd(ctx)
	if q.Settings.Shuffle {
		rng.Shuffle(len(ctx), func(i, j int) { ctx[i], ctx[j] = ctx[j], ctx[i] })
	}
	for _, it := range ctx {
		n := q.newItem(PartContext, it.Song, nil)
		n.Ord = it.Ord
		q.Items = append(q.Items, n)
	}
	return true
}

// radioWanted: the radio follows when the context allows it, autoplay is on,
// repeat is not, and few songs remain.
func (q *Queue) radioWanted() bool {
	return q.Context.Radio && q.Settings.Autoplay && q.Settings.Repeat == RepeatOff && q.remaining() < Window
}

// Report is what a client says it played.
type Report struct {
	ItemID  string `json:"item_id,omitempty"`
	TrackID string `json:"track_id,omitempty"`
	VideoID string `json:"video_id,omitempty"`
	// Reason: ended, skipped, previous, jump.
	Reason   string    `json:"reason"`
	PlayedMs int64     `json:"played_ms"`
	At       time.Time `json:"at"`
	// NextItemID: the song the client went on with, when it knows.
	NextItemID string `json:"next_item_id,omitempty"`
}

// Report reasons.
const (
	ReportEnded    = "ended"
	ReportSkipped  = "skipped"
	ReportPrevious = "previous"
	ReportJump     = "jump"
)

// played is what a report leaves for the account's tastes.
type played struct {
	Song    Song
	Ms      int64
	Skipped bool
	At      time.Time
}

// apply reconciles a report with the queue. It never refuses: a report about
// an item no longer there, or a song away from the queue (offline), is noted
// among what was played.
func (q *Queue) apply(r Report, now time.Time) (p *played) {
	at := r.At
	if at.IsZero() || at.After(now) {
		at = now
	}
	i := -1
	if r.ItemID != "" {
		i = q.index(r.ItemID)
	}
	if i < 0 && (r.TrackID != "" || r.VideoID != "") {
		// Away from the queue: put it among what was played, before the
		// current song.
		s := Song{Source: SourceLibrary, TrackID: r.TrackID}
		if r.TrackID == "" {
			s = Song{Source: SourceYouTube, VideoID: r.VideoID}
		}
		it := q.newItem(PartOffline, s, nil)
		it.PlayedAt = &at
		pos := max(q.Current, 0)
		q.Items = append(q.Items[:pos], append([]Item{it}, q.Items[pos:]...)...)
		if q.Current >= 0 {
			q.Current++
		}
		return &played{Song: s, Ms: r.PlayedMs, Skipped: r.Reason == ReportSkipped, At: at}
	}
	if i >= 0 && r.Reason != ReportPrevious {
		it := &q.Items[i]
		it.PlayedAt = &at
		p = &played{Song: it.Song, Ms: r.PlayedMs, Skipped: r.Reason == ReportSkipped, At: at}
		if r.Reason == ReportSkipped && time.Duration(r.PlayedMs)*time.Millisecond < earlySkip {
			q.Skipped = append(q.Skipped, it.keys()...)
			if a := artistOf(it.Song); a != "" {
				if q.Avoid == nil {
					q.Avoid = map[string]int{}
				}
				q.Avoid[a] = avoidFor
			}
		}
		if it.Part != PartOffline && (it.Unavailable == "") && r.Reason != ReportSkipped {
			q.Seed = it.Song
		}
	}
	// Where the client is now.
	if n := q.index(r.NextItemID); r.NextItemID != "" && n >= 0 {
		q.Current = n
	} else {
		switch {
		case r.Reason == ReportPrevious:
			base := q.Current
			if i >= 0 {
				base = i
			}
			q.Current = max(base-1, 0)
		case i >= 0 && i >= q.Current:
			q.Current = q.nextPlayable(i + 1)
		}
	}
	q.settle()
	return p
}

// settle: past the last song, the queue has ended on it; songs added after
// it start again.
func (q *Queue) settle() {
	switch {
	case len(q.Items) == 0:
		q.Current, q.Ended = -1, true
	case q.Current >= len(q.Items):
		q.Current, q.Ended = len(q.Items)-1, true
	case q.Ended && q.remaining() > 0:
		q.Current, q.Ended = q.nextPlayable(q.Current+1), false
	}
}

// nextPlayable is the first available song from i on, len(Items) if none.
func (q *Queue) nextPlayable(i int) int {
	for ; i < len(q.Items); i++ {
		if q.Items[i].Unavailable == "" {
			return i
		}
	}
	return len(q.Items)
}

// tickAvoid counts down the artists left out after a song played.
func (q *Queue) tickAvoid() {
	for a, n := range q.Avoid {
		if n <= 1 {
			delete(q.Avoid, a)
		} else {
			q.Avoid[a] = n - 1
		}
	}
}
