package app

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// castHeader adds the pass a TV plays with to every request of a client.
type castHeader struct{ pass string }

func (c castHeader) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("X-Cast-Pass", c.pass)
	return http.DefaultTransport.RoundTrip(r)
}

// asLent makes one request from s with a pass and gives its status and body.
func (s *e2eServer) asLent(pass, method, path, body string) (int, string) {
	s.t.Helper()
	r, _ := http.NewRequest(method, s.base+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+s.token)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Transport: castHeader{pass}}).Do(r)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			return resp.StatusCode, b.String()
		}
	}
}

var mediaLink = regexp.MustCompile(`/api/v1/media/s/[^"\\]+`)

// fetchMedia asks for the first bytes of a session's file, as a player does: the link only, no account.
func fetchMedia(t *testing.T, base, session string) int {
	t.Helper()
	r, _ := http.NewRequest("GET", base+mediaLink.FindString(session), nil)
	r.Header.Set("Range", "bytes=0-99")
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// Two people, one TV: what Marie sends to Alice's TV counts for Alice, whose « Reprendre » goes on to
// the next episode; sent with her own profile, it counts for Marie and leaves Alice's place alone.
func TestCastingOnSomeoneElsesTV(t *testing.T) {
	if testing.Short() {
		t.Skip("a whole server")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("no ffprobe")
	}
	alice := startLinkedServer(t, "alice")
	shows, films := filepath.Join(t.TempDir(), "series"), filepath.Join(t.TempDir(), "films")
	for _, e := range []string{"S01E06", "S01E07", "S01E08"} {
		makeClip(t, ffmpeg, filepath.Join(shows, "La Maison Vide (2021)", "Saison 1", "La Maison Vide "+e+".mp4"), 2)
	}
	makeClip(t, ffmpeg, filepath.Join(films, "Le Film Seul (2020)", "Le Film Seul (2020).mp4"), 2)
	alice.do("POST", "/api/v1/libraries", map[string]any{"name": "Séries", "kind": "series", "paths": []string{shows}}, 201)
	alice.do("POST", "/api/v1/libraries", map[string]any{"name": "Films", "kind": "movies", "paths": []string{films}}, 201)

	type item struct {
		ID    string `json:"id"`
		Kind  string `json:"kind"`
		Index *int   `json:"index_number"`
	}
	var page struct {
		Items []item `json:"items"`
	}
	var serie, film string
	episodes := map[int]string{}
	waitFor(t, "the series and the film", 90*time.Second, func() bool {
		alice.get("/api/v1/items?limit=20", &page)
		for _, it := range page.Items {
			switch it.Kind {
			case "series":
				serie = it.ID
			case "movie":
				film = it.ID
			}
		}
		if serie == "" || film == "" {
			return false
		}
		alice.get("/api/v1/items/"+serie+"/children", &page)
		if len(page.Items) != 1 {
			return false
		}
		alice.get("/api/v1/items/"+page.Items[0].ID+"/children", &page)
		for _, it := range page.Items {
			if it.Index != nil {
				episodes[*it.Index] = it.ID
			}
		}
		return len(episodes) == 3
	})

	// Alice's TV, and Marie's account and phone.
	signIn := func(path string, body map[string]any) *e2eServer {
		var g struct {
			Token string `json:"token"`
		}
		anon := &e2eServer{t: t, base: alice.base}
		_ = json.Unmarshal(anon.do("POST", path, body, 201), &g)
		return &e2eServer{t: t, base: alice.base, token: g.Token}
	}
	tv := signIn("/api/v1/auth/login", map[string]any{"email": "alice@example.test", "password": "correct horse battery alice", "session_mode": "token",
		"device": map[string]string{"name": "Salon", "client": "androidtv"}})
	var inv struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(alice.do("POST", "/api/v1/invitations", map[string]any{"role": "adult"}, 201), &inv)
	marie := signIn("/api/v1/invitations/by-code/"+url.PathEscape(inv.Code)+"/accept", map[string]any{"email": "marie@example.test",
		"password": "correct horse battery marie", "display_name": "Marie", "session_mode": "token",
		"device": map[string]string{"name": "Téléphone de Marie", "client": "android-mobile"}})

	announce := func() {
		tv.do("PUT", "/api/v1/remote/devices/current", map[string]any{"can_launch": true, "state": map[string]any{"screen": "home", "passes": true}}, 204)
	}
	announce()
	type target struct {
		ID      string `json:"device_id"`
		Allowed bool   `json:"allowed"`
		AsMe    bool   `json:"as_me"`
		Offline bool   `json:"offline"`
	}
	tvOf := func(s *e2eServer, query string) target {
		t.Helper()
		var ts []target
		s.get("/api/v1/remote/devices"+query, &ts)
		if len(ts) != 1 {
			t.Fatalf("%d TVs, want 1", len(ts))
		}
		return ts[0]
	}
	salon := tvOf(marie, "").ID

	// The TV hears its commands on its stream.
	commands := listenCommands(t, tv)
	send := func(body map[string]any, want int) string {
		return string(marie.do("POST", "/api/v1/remote/devices/"+salon+"/commands", body, want))
	}
	// First time: the TV's viewer accepts her.
	var res struct {
		Status    string `json:"status"`
		RequestID string `json:"request_id"`
	}
	_ = json.Unmarshal([]byte(send(map[string]any{"type": "play", "item_id": episodes[6], "parent_id": serie}, 202)), &res)
	if res.Status != "pending" {
		t.Fatalf("sent without Alice's accord: %+v", res)
	}
	tv.do("POST", "/api/v1/remote/requests/"+res.RequestID, map[string]any{"accept": true}, 204)
	if c := <-commands; c.ItemID != episodes[6] || c.Pass != "" {
		t.Fatalf("command without a profile: %+v", c)
	}
	if got := tvOf(marie, ""); !got.Allowed || !got.AsMe {
		t.Fatalf("after accepting: %+v", got)
	}

	// Plays an episode to its end, with or without a pass.
	watch := func(pass, item string) {
		t.Helper()
		var code int
		var body string
		waitFor(t, "the file's analysis", 90*time.Second, func() bool {
			code, body = tv.asLent(pass, "POST", "/api/v1/playback/sessions", `{"item_id":"`+item+`","quality":"original","capabilities":{"profile":"androidtv@1"}}`)
			return !strings.Contains(body, "analysis_pending")
		})
		if code != 201 {
			t.Fatalf("session: %d %s", code, body)
		}
		var s struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal([]byte(body), &s)
		// What the player fetches: refused once, on the first real TV (the device had no session of the sender's).
		if code := fetchMedia(t, alice.base, body); code != 206 {
			t.Fatalf("the file: %d", code)
		}
		for i, p := range []string{`{"position_ms":100,"state":"playing","seq":1,`, `{"position_ms":2000,"state":"paused","seq":2,`} {
			code, body = tv.asLent(pass, "PUT", "/api/v1/playback/sessions/"+s.ID+"/progress", p+`"client_event_at":"`+time.Now().UTC().Add(time.Duration(i)*time.Millisecond).Format(time.RFC3339Nano)+`"}`)
			if code/100 != 2 {
				t.Fatalf("progress: %d %s", code, body)
			}
		}
		if code, body = tv.asLent(pass, "DELETE", "/api/v1/playback/sessions/"+s.ID, ""); code/100 != 2 {
			t.Fatalf("end: %d %s", code, body)
		}
	}
	next := func(s *e2eServer) string {
		t.Helper()
		var d struct {
			Next string `json:"next_episode_id"`
		}
		s.get("/api/v1/items/"+serie, &d)
		return d.Next
	}
	resumes := func(s *e2eServer) string { return string(s.do("GET", "/api/v1/me/continue", nil, 200)) }

	watch("", episodes[6])
	if next(alice) != episodes[7] || !strings.Contains(resumes(alice), episodes[7]) {
		t.Fatalf("Alice goes on at %s, want episode 7 (%s): %s", next(alice), episodes[7], resumes(alice))
	}
	if strings.Contains(resumes(marie), episodes[7]) {
		t.Fatalf("counted for Marie too: %s", resumes(marie))
	}

	// With her own profile: the same TV, her place, Alice's untouched.
	send(map[string]any{"type": "play", "item_id": episodes[7], "parent_id": serie, "as": "me"}, 202)
	c := <-commands
	if c.Pass == "" {
		t.Fatal("no pass with her own profile")
	}
	watch(c.Pass, episodes[7])
	if next(marie) != episodes[8] || next(alice) != episodes[7] {
		t.Fatalf("Marie at %s, Alice at %s", next(marie), next(alice))
	}

	// The series sent without choosing an episode: each goes on where the account that plays is.
	send(map[string]any{"type": "play", "item_id": episodes[8], "parent_id": serie, "up_next": true}, 202)
	if c := <-commands; c.ItemID != episodes[7] || c.Pass != "" {
		t.Errorf("the TV's account goes on at episode 7, got %+v", c)
	}

	// The pass opens that series and nothing else, on that TV only.
	for _, path := range []string{"/api/v1/items/" + serie, "/api/v1/items/" + episodes[8], "/api/v1/items/" + serie + "/children"} {
		if code, body := tv.asLent(c.Pass, "GET", path, ""); code != 200 {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
	if code, _ := tv.asLent(c.Pass, "GET", "/api/v1/items/"+film, ""); code != 404 {
		t.Errorf("another title opened: %d", code)
	}
	if code, _ := tv.asLent(c.Pass, "POST", "/api/v1/playback/sessions", `{"item_id":"`+film+`","capabilities":{"profile":"androidtv@1"}}`); code != 404 {
		t.Errorf("another title played: %d", code)
	}
	if _, body := tv.asLent(c.Pass, "GET", "/api/v1/me", ""); strings.Contains(body, "marie@") || !strings.Contains(body, "alice@") {
		t.Errorf("the TV became Marie: %s", body)
	}
	if code, body := alice.asLent(c.Pass, "GET", "/api/v1/items/"+serie, ""); code != 403 || !strings.Contains(body, "pass_ended") {
		t.Errorf("from another device: %d %s", code, body)
	}

	// Off, the TV stays in the list for those who ask for it.
	tv.do("DELETE", "/api/v1/remote/devices/current", nil, 204)
	if got := tvOf(marie, "?known=true"); !got.Offline || got.ID != salon {
		t.Errorf("known TV: %+v", got)
	}
	var none []target
	if marie.get("/api/v1/remote/devices", &none); len(none) != 0 {
		t.Errorf("an app already published sees a TV that is off: %+v", none)
	}

	// No longer accepted: the pass closes with it.
	announce()
	var gs []struct {
		AccountID string `json:"account_id"`
	}
	tv.get("/api/v1/remote/devices/current/grants", &gs)
	if len(gs) != 1 {
		t.Fatalf("grants: %+v", gs)
	}
	var playing string
	waitFor(t, "the analysis of the episode", 60*time.Second, func() bool {
		_, playing = tv.asLent(c.Pass, "POST", "/api/v1/playback/sessions", `{"item_id":"`+episodes[8]+`","quality":"original","capabilities":{"profile":"androidtv@1"}}`)
		return !strings.Contains(playing, "analysis_pending")
	})
	if code := fetchMedia(t, alice.base, playing); code != 206 {
		t.Errorf("before removing Marie: %d", code)
	}
	tv.do("DELETE", "/api/v1/remote/devices/current/grants/"+gs[0].AccountID, nil, 204)
	if code := fetchMedia(t, alice.base, playing); code/100 == 2 {
		t.Errorf("the file still flows after removing Marie: %d", code)
	}
	if code, body := tv.asLent(c.Pass, "GET", "/api/v1/items/"+serie, ""); code != 403 {
		t.Errorf("after removing Marie: %d %s", code, body)
	}
}

type heardCommand struct {
	ItemID string `json:"item_id"`
	Pass   string `json:"pass"`
}

func listenCommands(t *testing.T, tv *e2eServer) <-chan heardCommand {
	t.Helper()
	r, _ := http.NewRequest("GET", tv.base+"/api/v1/events?topics=remote", nil)
	r.Header.Set("Authorization", "Bearer "+tv.token)
	resp, err := http.DefaultClient.Do(r)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("stream: %v", err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	out := make(chan heardCommand, 8)
	go func() {
		defer close(out)
		var line strings.Builder
		event := ""
		buf := make([]byte, 1)
		for {
			if _, err := resp.Body.Read(buf); err != nil {
				return
			}
			if buf[0] != '\n' {
				line.WriteByte(buf[0])
				continue
			}
			l := line.String()
			line.Reset()
			if e, ok := strings.CutPrefix(l, "event: "); ok {
				event = e
			}
			if d, ok := strings.CutPrefix(l, "data: "); ok && event == "remote.command" {
				var c heardCommand
				if json.Unmarshal([]byte(d), &c) == nil {
					out <- c
				}
			}
		}
	}()
	return out
}
