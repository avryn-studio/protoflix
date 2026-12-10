package musicplayer

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// parts lists the parts of what comes.
func parts(v View) []string {
	var out []string
	for _, it := range v.Upcoming {
		out = append(out, it.Part)
	}
	return out
}

// rockLibrary: one album of artist A, and albums of B to H, all rock.
func rockLibrary(e *env) (id.ID, []id.ID) {
	al, ids := e.lib.album("Artiste A", "Album A", "Rock", 3, nil)
	for _, a := range []string{"B", "C", "D", "E", "F", "G", "H"} {
		e.lib.album("Artiste "+a, "Album "+a, "Rock", 6, nil)
	}
	return al, ids
}

func (e *env) start(p identity.Principal, kind, cid string) View {
	e.t.Helper()
	v, err := e.svc.Start(e.ctx, p, StartRequest{Context: ContextRef{Kind: kind, ID: cid}})
	if err != nil {
		e.t.Fatalf("start %s %s: %v", kind, cid, err)
	}
	return v
}

// ended reports the current song played to its end.
func (e *env) ended(p identity.Principal, v View) View {
	e.t.Helper()
	e.clk.t = e.clk.t.Add(3 * time.Minute)
	out, err := e.svc.Advance(e.ctx, p, []Report{{ItemID: v.Current.ID, Reason: ReportEnded, PlayedMs: 180000, At: e.clk.t}})
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

func TestAlbumThenItsRadio(t *testing.T) {
	e := newEnv(t)
	e.yt.allowed = false // the library alone
	al, ids := rockLibrary(e)
	v := e.start(e.admin, KindAlbum, id.Encode(id.Item, al))
	if v.Current == nil || v.Current.TrackID != id.Encode(id.Item, ids[0]) {
		t.Fatalf("current: %+v", v.Current)
	}
	got := parts(v)
	if len(got) != 12 || got[0] != PartContext || got[1] != PartContext || got[2] != PartAuto {
		t.Fatalf("album then the radio of 10: %v", got)
	}
	for _, it := range v.Upcoming[2:] {
		if it.Reason == nil || it.Reason.Text == "" || it.Source != SourceLibrary {
			t.Errorf("radio song without its reason: %+v", it)
		}
		for _, a := range ids {
			if it.TrackID == id.Encode(id.Item, a) {
				t.Errorf("the album's own song in its radio: %s", it.Title)
			}
		}
	}
	if !v.Context.Radio || v.WindowSize != 5 || v.Version != 1 {
		t.Errorf("context %+v window %d version %d", v.Context, v.WindowSize, v.Version)
	}

	// Autoplay off: the album, then nothing.
	set := DefaultSettings()
	set.Autoplay = false
	if _, err := e.svc.SetSettings(e.ctx, e.admin, set); err != nil {
		t.Fatal(err)
	}
	v = e.start(e.admin, KindAlbum, id.Encode(id.Item, al))
	if got := parts(v); len(got) != 2 {
		t.Fatalf("autoplay off: %v", got)
	}
	v = e.ended(e.admin, e.ended(e.admin, v))
	v = e.ended(e.admin, v)
	if !v.Ended || len(v.Upcoming) != 0 {
		t.Fatalf("an album without autoplay ends: %+v", v)
	}
	// Autoplay back on from the player: the radio follows, and it is the
	// account's setting again.
	on := true
	v, err := e.svc.Change(e.ctx, e.admin, v.Version, Change{Autoplay: &on})
	if err != nil {
		t.Fatal(err)
	}
	if v.Ended || v.Current == nil || v.Current.Part != PartAuto {
		t.Fatalf("autoplay on after the end: %+v", v.Current)
	}
	if s, _ := e.svc.Settings(e.ctx, e.admin); !s.Autoplay {
		t.Error("the player's switch is the account's setting")
	}
}

func TestUserPlaylistPlaysAlone(t *testing.T) {
	e := newEnv(t)
	_, ids := rockLibrary(e)
	pl := id.New()
	e.lib.lists[pl] = ids[:2]
	v := e.start(e.admin, KindPlaylist, id.Encode(id.Playlist, pl))
	if v.Context.Radio || len(v.Upcoming) != 1 {
		t.Fatalf("a playlist of the user: %+v %v", v.Context, parts(v))
	}
	v = e.ended(e.admin, e.ended(e.admin, v))
	if !v.Ended || len(v.Upcoming) != 0 {
		t.Fatalf("the playlist alone, then nothing: %+v", v)
	}
	if e.yt.radios != 0 {
		t.Errorf("YouTube asked for a radio %d times", e.yt.radios)
	}

	// YouTube: the account's own alone; an editorial one or another's, the radio after.
	tracks := []ytmusicwire.Item{{Kind: ytmusicwire.KindTrack, ID: "aaaaaaaaaa1", Title: "Un", Artist: "X"}, {Kind: ytmusicwire.KindTrack, ID: "aaaaaaaaaa2", Title: "Deux", Artist: "Y"}}
	e.yt.pages["VLmine"] = ytmusicwire.Page{Item: ytmusicwire.Item{Title: "La mienne"}, Tracks: tracks, Owned: true}
	e.yt.pages["VLtop50"] = ytmusicwire.Page{Item: ytmusicwire.Item{Title: "Top 50"}, Tracks: tracks}
	if v := e.start(e.admin, KindPlaylist, "VLmine"); v.Context.Radio || len(v.Upcoming) != 1 {
		t.Errorf("own YouTube playlist: %+v %v", v.Context, parts(v))
	}
	if v := e.start(e.admin, KindPlaylist, "VLtop50"); !v.Context.Radio || len(v.Upcoming) < 5 {
		t.Errorf("editorial YouTube playlist: %+v %v", v.Context, parts(v))
	}
	// A guest never has the YouTube account's own playlists.
	if v := e.start(e.guest, KindPlaylist, "VLmine"); !v.Context.Radio {
		t.Errorf("guest: %+v", v.Context)
	}
}

// The measure of lot 1: no song twice and never the same artist twice in a
// row over 200 songs of radio; advance under 300 ms.
func TestTwoHundredSongsOfRadio(t *testing.T) {
	e := newEnv(t)
	_, ids := rockLibrary(e)
	v := e.start(e.admin, KindTrack, id.Encode(id.Item, ids[0]))
	seen := map[string]bool{}
	prev := ""
	var slowest time.Duration
	for n := 0; n < 200; n++ {
		if v.Current == nil || v.Ended {
			t.Fatalf("the radio stopped after %d songs", n)
		}
		key := v.Current.Source + v.Current.TrackID + v.Current.VideoID
		if seen[key] {
			t.Fatalf("song %d played twice: %s", n, v.Current.Title)
		}
		seen[key] = true
		a := artistOf(Song{Artist: v.Current.Artist})
		if a == prev {
			t.Fatalf("song %d: %s twice in a row", n, v.Current.Artist)
		}
		prev = a
		if len(v.Upcoming) < Window {
			t.Fatalf("song %d: a window of %d", n, len(v.Upcoming))
		}
		began := time.Now()
		v = e.ended(e.admin, v)
		slowest = max(slowest, time.Since(began))
	}
	if slowest > 300*time.Millisecond {
		t.Errorf("advance took %v", slowest)
	}
	t.Logf("200 songs, slowest advance %v, %d radios of YouTube asked", slowest, e.yt.radios)
	if e.yt.radios > 30 {
		t.Errorf("YouTube asked %d times for 200 songs", e.yt.radios)
	}
}

func TestLibraryFirstInYouTubeRadio(t *testing.T) {
	e := newEnv(t)
	// The library holds some songs of the YouTube radio, by their video.
	e.yt.radioOf = func(r ytmusicwire.RadioRequest) ytmusicwire.Radio {
		out := ytmusicwire.Radio{Video: r.Video}
		for i := 0; i < 20; i++ {
			out.Items = append(out.Items, ytmusicwire.Item{Kind: ytmusicwire.KindTrack, ID: fmt.Sprintf("vid%08d", i), Title: fmt.Sprintf("T%d", i), Artist: fmt.Sprintf("Art%d", i)})
		}
		return out
	}
	for i := 0; i < 4; i++ {
		i := i
		e.lib.album(fmt.Sprintf("Art%d", i), fmt.Sprintf("Here %d", i), "Pop", 1, func(int) string { return fmt.Sprintf("vid%08d", i) })
	}
	seedAl, _ := e.lib.album("Seed", "Seed", "Jazz", 1, func(int) string { return "seedvideo01" })
	v := e.start(e.admin, KindRadio, id.Encode(id.Item, seedAl))
	here := 0
	for _, it := range v.Upcoming {
		if it.Source == SourceLibrary {
			here++
			if it.Reason == nil || it.Reason.Code != ReasonYouTubeRadio {
				t.Errorf("a song of YouTube's radio, found here: %+v", it.Reason)
			}
		}
		if it.Source == SourceYouTube && (it.AudioURL == "" || it.Ready == nil) {
			t.Errorf("a passing song without its address: %+v", it)
		}
	}
	if here < 3 {
		t.Errorf("only %d of the 4 songs here played from the library: %v", here, v.Upcoming)
	}
	if e.yt.guests[0] {
		t.Error("an administrator's radio is asked as a guest")
	}
	if _, err := e.svc.Start(e.ctx, e.guest, StartRequest{Context: ContextRef{Kind: KindTrack, ID: "seedvideo02", Song: &SongMeta{Title: "Autre", Artist: "Z"}}}); err != nil {
		t.Fatal(err)
	}
	if !e.yt.guests[len(e.yt.guests)-1] {
		t.Error("a guest's radio must be asked without the YouTube account")
	}
}

func TestOnePassingSongPreparedAtATime(t *testing.T) {
	e := newEnv(t)
	v, err := e.svc.Start(e.ctx, e.admin, StartRequest{Context: ContextRef{Kind: KindTrack, ID: "seedvideo01",
		Song: &SongMeta{Title: "Le départ", Artist: "Quelqu'un"}}})
	if err != nil {
		t.Fatal(err)
	}
	distinct := func() map[string]bool {
		out := map[string]bool{}
		for _, v := range e.yt.prepared {
			out[v] = true
		}
		return out
	}
	if d := distinct(); len(d) != 1 || !d["seedvideo01"] {
		t.Fatalf("prepared: %v", e.yt.prepared)
	}
	e.yt.ready["seedvideo01"] = true
	v = e.ended(e.admin, v)
	_ = v
	if d := distinct(); len(d) != 2 {
		t.Fatalf("the current one ready: only the next comes, %v", e.yt.prepared)
	}
	// A song YouTube refuses is passed without a word.
	next := e.yt.prepared[len(e.yt.prepared)-1]
	e.yt.failed[next] = true
	v = e.ended(e.admin, v)
	if v.Current != nil && v.Current.VideoID == next {
		t.Fatalf("a refused song is current: %+v", v.Current)
	}
}

func TestReportsLateAndInABatch(t *testing.T) {
	e := newEnv(t)
	e.yt.allowed = false
	al, _ := rockLibrary(e)
	v := e.start(e.admin, KindAlbum, id.Encode(id.Item, al))
	first, second := v.Current.ID, v.Upcoming[0].ID
	// Offline: two songs of the window, then a song away from the queue.
	away := id.Encode(id.Item, e.lib.tracks[5].Track.ID)
	v, err := e.svc.Advance(e.ctx, e.admin, []Report{
		{ItemID: first, Reason: ReportEnded, PlayedMs: 180000, At: e.clk.t.Add(-9 * time.Minute)},
		{ItemID: second, Reason: ReportSkipped, PlayedMs: 5000, At: e.clk.t.Add(-6 * time.Minute)},
		{TrackID: away, Reason: ReportEnded, PlayedMs: 180000, At: e.clk.t.Add(-3 * time.Minute)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v.Current == nil || v.Current.TrackID != id.Encode(id.Item, e.lib.albums[al][2]) {
		t.Fatalf("after the batch: %+v", v.Current)
	}
	if v.Counts.Played != 3 {
		t.Errorf("played: %d (the song away from the queue among them)", v.Counts.Played)
	}
	// The same report again, late: nothing moves.
	again, err := e.svc.Advance(e.ctx, e.admin, []Report{{ItemID: first, Reason: ReportEnded, PlayedMs: 180000}})
	if err != nil || again.Current.ID != v.Current.ID {
		t.Fatalf("a late report moved the queue: %+v %v", again.Current, err)
	}
	plays, _ := e.store.Plays(e.ctx, e.admin.AccountID, 10)
	if len(plays) != 4 {
		t.Errorf("plays kept: %d", len(plays))
	}
	// The song skipped in 5 s: its artist is left out for a while.
	st, _, _ := e.store.Queue(e.ctx, e.admin.AccountID, e.admin.DeviceID)
	if st.Queue.Avoid[artistOf(Song{Artist: "Artiste A"})] == 0 || len(st.Queue.Skipped) == 0 {
		t.Errorf("early skip not noted: %+v %v", st.Queue.Avoid, st.Queue.Skipped)
	}
	// Previous: back to the song before.
	before := v.Previous.ID
	v, err = e.svc.Advance(e.ctx, e.admin, []Report{{ItemID: v.Current.ID, Reason: ReportPrevious, PlayedMs: 1000}})
	if err != nil || v.Current.ID != before {
		t.Fatalf("previous: %+v %v", v.Current, err)
	}
}

func TestEditingTheQueue(t *testing.T) {
	e := newEnv(t)
	e.yt.allowed = false
	al, _ := rockLibrary(e)
	v := e.start(e.admin, KindAlbum, id.Encode(id.Item, al))
	t1 := id.Encode(id.Item, e.lib.tracks[10].Track.ID)
	t2 := id.Encode(id.Item, e.lib.tracks[11].Track.ID)
	t3 := id.Encode(id.Item, e.lib.tracks[12].Track.ID)
	v, err := e.svc.Add(e.ctx, e.admin, v.Version, "last", []SongMeta{{TrackID: t1}, {TrackID: t2}})
	if err != nil {
		t.Fatal(err)
	}
	v, err = e.svc.Add(e.ctx, e.admin, 0, "next", []SongMeta{{TrackID: t3}})
	if err != nil {
		t.Fatal(err)
	}
	got := []string{v.Upcoming[0].TrackID, v.Upcoming[1].TrackID, v.Upcoming[2].TrackID}
	if got[0] != t3 || got[1] != t1 || got[2] != t2 || v.Upcoming[3].Part != PartContext {
		t.Fatalf("À suivre first, « Lire ensuite » before the others: %v %v", got, parts(v))
	}
	// A stale version is refused, with the queue as it is.
	if cur, err := e.svc.Remove(e.ctx, e.admin, v.Version-1, v.Upcoming[0].ID); !errors.Is(err, ErrConflict) || cur.Version != v.Version {
		t.Fatalf("stale If-Match: %v %d", err, cur.Version)
	}
	v, err = e.svc.Remove(e.ctx, e.admin, v.Version, v.Upcoming[0].ID)
	if err != nil || v.Upcoming[0].TrackID != t1 {
		t.Fatalf("remove: %v", err)
	}
	v, err = e.svc.Order(e.ctx, e.admin, v.Version, []string{v.Upcoming[1].ID})
	if err != nil || v.Upcoming[0].TrackID != t2 {
		t.Fatalf("order: %v %+v", err, v.Upcoming[0])
	}
	if _, err := e.svc.Order(e.ctx, e.admin, 0, []string{v.Current.ID}); err == nil {
		t.Error("ordering the current song")
	}
	v, err = e.svc.Clear(e.ctx, e.admin, 0, PartNextUp)
	if err != nil || v.Counts.NextUp != 0 {
		t.Fatalf("clear: %v %+v", err, v.Counts)
	}
}

func TestShuffleAndBack(t *testing.T) {
	e := newEnv(t)
	e.yt.allowed = false
	_, ids := e.lib.album("Solo", "Long", "Folk", 30, nil)
	pl := id.New()
	e.lib.lists[pl] = ids
	v := e.start(e.admin, KindPlaylist, id.Encode(id.Playlist, pl))
	on, off := true, false
	v, err := e.svc.Change(e.ctx, e.admin, 0, Change{Shuffle: &on})
	if err != nil {
		t.Fatal(err)
	}
	inOrder := true
	for i, it := range v.Upcoming {
		if it.TrackID != id.Encode(id.Item, ids[i+1]) {
			inOrder = false
		}
	}
	if inOrder {
		t.Fatal("shuffle did not mix the rest")
	}
	v, _ = e.svc.Change(e.ctx, e.admin, 0, Change{Shuffle: &off})
	for i, it := range v.Upcoming {
		if it.TrackID != id.Encode(id.Item, ids[i+1]) {
			t.Fatalf("shuffle off: song %d is %s", i, it.Title)
		}
	}
	// Repeat all: the playlist again at its end.
	all := RepeatAll
	if _, err := e.svc.Change(e.ctx, e.admin, 0, Change{Repeat: &all}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		v = e.ended(e.admin, v)
	}
	if v.Ended || v.Current == nil || v.Current.TrackID != id.Encode(id.Item, ids[0]) {
		t.Fatalf("repeat all: %+v", v.Current)
	}
}

func TestEventsCarryTheVersion(t *testing.T) {
	e := newEnv(t)
	e.yt.allowed = false
	al, _ := rockLibrary(e)
	sub, _, _ := e.bus.Subscribe(0)
	defer sub.Close()
	v := e.start(e.admin, KindAlbum, id.Encode(id.Item, al))
	ev := <-sub.C()
	qe, ok := ev.Data.(QueueEvent)
	if ev.Topic != "music.queue" || ev.Type != "changed" || !ok || qe.Version != v.Version || qe.Reason != EventStarted {
		t.Fatalf("event: %+v", ev)
	}
	if ev.Audience.Account == nil || *ev.Audience.Account != e.admin.AccountID || *ev.Audience.Device != e.admin.DeviceID {
		t.Fatalf("audience: %+v", ev.Audience)
	}
	// The position makes no event.
	if err := e.svc.Position(e.ctx, e.admin, v.Current.ID, 42000); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-sub.C():
		t.Fatalf("position published %+v", ev)
	default:
	}
	if g, _ := e.svc.Get(e.ctx, e.admin, 0); g.PositionMs != 42000 || g.Version != v.Version {
		t.Fatalf("position: %d version %d", g.PositionMs, g.Version)
	}
}

func TestResumeAndListenElsewhere(t *testing.T) {
	e := newEnv(t)
	e.yt.allowed = false
	al, _ := rockLibrary(e)
	phone := e.on(e.admin, id.New())
	tv := e.on(e.admin, id.New())
	v := e.start(phone, KindAlbum, id.Encode(id.Item, al))
	v = e.ended(phone, v)
	if err := e.svc.Position(e.ctx, phone, v.Current.ID, 61000); err != nil {
		t.Fatal(err)
	}
	// Each device its own queue.
	if _, err := e.svc.Get(e.ctx, tv, 0); !errors.Is(err, ErrNoQueue) {
		t.Fatalf("the TV has no queue yet: %v", err)
	}
	list, _ := e.svc.Queues(e.ctx, tv)
	if len(list) != 1 || list[0].DeviceID != id.Encode(id.Device, phone.DeviceID) || list[0].PositionMs != 61000 {
		t.Fatalf("queues: %+v", list)
	}
	// « Reprendre la musique » on the TV.
	got, err := e.svc.Transfer(e.ctx, tv, phone.DeviceID, id.ID{})
	if err != nil || got.Current.TrackID != v.Current.TrackID || got.PositionMs != 61000 {
		t.Fatalf("resume: %v %+v", err, got.Current)
	}
	// « Écouter sur… » from the TV back to the phone: the TV is told to stop.
	sub, _, _ := e.bus.Subscribe(0)
	defer sub.Close()
	if _, err := e.svc.Transfer(e.ctx, tv, id.ID{}, phone.DeviceID); err != nil {
		t.Fatal(err)
	}
	reasons := map[string]string{}
	for i := 0; i < 2; i++ {
		ev := <-sub.C()
		qe := ev.Data.(QueueEvent)
		reasons[qe.DeviceID] = qe.Reason
	}
	if reasons[id.Encode(id.Device, phone.DeviceID)] != EventTransferred || reasons[id.Encode(id.Device, tv.DeviceID)] != EventMovedAway {
		t.Fatalf("events: %v", reasons)
	}
	// Not to a device of someone else.
	if _, err := e.svc.Transfer(e.ctx, tv, id.ID{}, id.New()); !errors.Is(err, ErrNoDevice) {
		t.Fatalf("unknown device: %v", err)
	}
	// The phone moves on: the TV's queue does not.
	pv, _ := e.svc.Get(e.ctx, phone, 0)
	e.ended(phone, pv)
	tvq, _ := e.svc.Get(e.ctx, tv, 0)
	if tvq.Current.ID != got.Current.ID {
		t.Fatal("one device's advance moved another's queue")
	}
}

func TestFeedback(t *testing.T) {
	e := newEnv(t)
	_, ids := rockLibrary(e)
	v := e.start(e.admin, KindTrack, id.Encode(id.Item, ids[0]))
	refused := v.Upcoming[1]
	if err := e.svc.SendFeedback(e.ctx, e.admin, FeedbackRequest{Action: ActionNotThis, ItemID: refused.ID}); err != nil {
		t.Fatal(err)
	}
	v, _ = e.svc.Get(e.ctx, e.admin, 0)
	for _, it := range v.Upcoming {
		if it.ID == refused.ID {
			t.Fatal("« Pas ce titre » stayed in the queue")
		}
	}
	// Never again in a radio of this account.
	for i := 0; i < 40; i++ {
		v = e.ended(e.admin, v)
		if v.Current.TrackID == refused.TrackID && refused.TrackID != "" || v.Current.VideoID == refused.VideoID && refused.VideoID != "" {
			t.Fatalf("refused song back after %d songs", i)
		}
	}
	// A like on a passing song counts towards keeping it.
	var yt *ItemView
	for _, it := range v.Upcoming {
		if it.Source == SourceYouTube {
			yt = &it
			break
		}
	}
	if yt == nil {
		t.Fatal("no passing song to like")
	}
	if err := e.svc.SendFeedback(e.ctx, e.admin, FeedbackRequest{Action: ActionLike, ItemID: yt.ID}); err != nil {
		t.Fatal(err)
	}
	if len(e.yt.liked) != 1 || e.yt.liked[0] != yt.VideoID {
		t.Errorf("liked passing song: %v", e.yt.liked)
	}
	if err := e.svc.SendFeedback(e.ctx, e.admin, FeedbackRequest{Action: ActionLike, TrackID: id.Encode(id.Item, ids[1])}); err != nil {
		t.Fatal(err)
	}
	liked, err := e.svc.Liked(e.ctx, e.admin, 0)
	if err != nil || len(liked) != 2 || !liked[0].Liked {
		t.Fatalf("liked: %v %+v", err, liked)
	}
	// « Titres aimés » plays alone.
	lv := e.start(e.admin, KindLiked, "")
	if lv.Context.Radio || len(lv.Upcoming) != 1 {
		t.Fatalf("liked songs: %+v %v", lv.Context, parts(lv))
	}
	if err := e.svc.SendFeedback(e.ctx, e.admin, FeedbackRequest{Action: ActionUnlike, VideoID: yt.VideoID}); err != nil {
		t.Fatal(err)
	}
	if liked, _ := e.svc.Liked(e.ctx, e.admin, 0); len(liked) != 1 {
		t.Fatalf("unlike: %d left", len(liked))
	}
}

func TestTastesWeighOnTheRadio(t *testing.T) {
	e := newEnv(t)
	e.yt.allowed = false
	_, ids := rockLibrary(e)
	// This account plays Artiste C right after Artiste A, a lot.
	at := e.clk.t.Add(-48 * time.Hour)
	for i := 0; i < 20; i++ {
		e.lib.plays = append(e.lib.plays,
			catalogPlay(ids[0], "Artiste A", at), catalogPlay(e.lib.tracks[9].Track.ID, "Artiste C", at.Add(4*time.Minute)))
		at = at.Add(time.Hour)
	}
	r, err := e.svc.Radio(e.ctx, e.admin, ContextRef{ID: id.Encode(id.Item, ids[0])}, 10)
	if err != nil {
		t.Fatal(err)
	}
	after := 0
	for _, it := range r.Items {
		if it.Reason.Code == ReasonListenedAfter {
			after++
			if it.Reason.Text != "Souvent écouté après Artiste A" {
				t.Errorf("reason: %q", it.Reason.Text)
			}
		}
	}
	if after == 0 {
		t.Errorf("nothing « Souvent écouté après » in %+v", r.Items)
	}
}

// A Mix of YouTube Music plays as it is, then goes on in its own order from
// its last song (module 1.0.11); the radio only when the Mix gives nothing.
func TestYouTubeMixGoesOn(t *testing.T) {
	e := newEnv(t)
	rockLibrary(e)
	var asked []ytmusicwire.RadioRequest
	e.yt.radioOf = func(r ytmusicwire.RadioRequest) ytmusicwire.Radio {
		asked = append(asked, r)
		if r.Mix == "" {
			return ytmusicwire.Radio{Video: r.Video}
		}
		return ytmusicwire.Radio{Video: r.Video, Items: []ytmusicwire.Item{
			{Kind: ytmusicwire.KindTrack, ID: "mmmmmmmmmm2", Title: "Deux", Artist: "Y"}, // already here
			{Kind: ytmusicwire.KindTrack, ID: "mmmmmmmmmm3", Title: "Trois", Artist: "Z"},
			{Kind: ytmusicwire.KindTrack, ID: "mmmmmmmmmm4", Title: "Quatre", Artist: "W"},
		}}
	}
	e.yt.pages["VLRDAMVMmmmmmmmmmm1"] = ytmusicwire.Page{Item: ytmusicwire.Item{Title: "Mix : Un"}, Tracks: []ytmusicwire.Item{
		{Kind: ytmusicwire.KindTrack, ID: "mmmmmmmmmm1", Title: "Un", Artist: "X"},
		{Kind: ytmusicwire.KindTrack, ID: "mmmmmmmmmm2", Title: "Deux", Artist: "Y"},
	}}
	v := e.start(e.admin, KindPlaylist, "VLRDAMVMmmmmmmmmmm1")
	if !v.Context.Mix || !v.Context.Radio {
		t.Fatalf("a Mix: %+v", v.Context)
	}
	if len(asked) == 0 || asked[0].Mix != "RDAMVMmmmmmmmmmm1" || asked[0].Video != "mmmmmmmmmm2" {
		t.Fatalf("the Mix goes on from its last song: %+v", asked)
	}
	var titles []string
	for _, it := range v.Upcoming {
		titles = append(titles, it.Title)
		if it.Part == PartAuto && (it.Reason == nil || it.Reason.Text != "Suite de « Mix : Un »") {
			t.Errorf("reason: %+v", it.Reason)
		}
	}
	if got := strings.Join(titles, ","); got != "Deux,Trois,Quatre" {
		t.Errorf("in the Mix's order, nothing twice: %s", got)
	}
	// An editorial list (RDCLAK…) is a plain playlist.
	e.yt.pages["VLRDCLAKxyz"] = e.yt.pages["VLRDAMVMmmmmmmmmmm1"]
	if v := e.start(e.admin, KindPlaylist, "VLRDCLAKxyz"); v.Context.Mix {
		t.Errorf("RDCLAK is not a Mix: %+v", v.Context)
	}
}
