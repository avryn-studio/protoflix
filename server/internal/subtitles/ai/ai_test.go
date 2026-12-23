package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/llm"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/outbound"
	"protoflix/server/internal/subtitles"
	"protoflix/server/internal/subtitles/burned"
	"protoflix/server/internal/transcoding"
)

const secret = "sk-very-secret-0123"

/* ---------- A provider that is not one ---------- */

type provider struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []map[string]any
	heads  []http.Header
	// answer gives the status and the body of a request.
	answer func(n int, body map[string]any) (int, string)
}

func newProvider(t *testing.T, answer func(n int, body map[string]any) (int, string)) *provider {
	p := &provider{answer: answer}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			if strings.HasSuffix(r.URL.Path, "/models") {
				fmt.Fprint(w, `{"data":[{"id":"seeing:latest"}]}`)
			}
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		p.mu.Lock()
		p.bodies, p.heads = append(p.bodies, body), append(p.heads, r.Header)
		n := len(p.bodies)
		p.mu.Unlock()
		code, text := p.answer(n, body)
		w.WriteHeader(code)
		fmt.Fprint(w, text)
	}))
	t.Cleanup(p.Close)
	return p
}

// items lists the numbers asked in a request.
func items(body map[string]any) []int {
	b, _ := json.Marshal(body["messages"])
	var out []int
	for _, part := range strings.Split(string(b), "Item ")[1:] {
		var n int
		if _, err := fmt.Sscanf(part, "%d:", &n); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// translated answers each item asked: "FR <n>", and nothing for those skipped.
func translated(body map[string]any, none ...int) string {
	var rs []Reply
	for _, n := range items(body) {
		r := Reply{N: n, Read: fmt.Sprint("EN ", n), Text: fmt.Sprint("FR ", n)}
		for _, s := range none {
			if s == n {
				r.Read, r.Text = "", ""
			}
		}
		rs = append(rs, r)
	}
	b, _ := json.Marshal(map[string]any{"lines": rs})
	return string(b)
}

func claudeSays(text, stop string) string {
	b, _ := json.Marshal(map[string]any{"stop_reason": stop, "content": []map[string]string{{"type": "thinking", "thinking": ""}, {"type": "text", "text": text}},
		"usage": map[string]int{"input_tokens": 1000, "output_tokens": 100}})
	return string(b)
}

func openaiSays(text string) string {
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": text}}},
		"usage": map[string]int{"prompt_tokens": 500, "completion_tokens": 50}})
	return string(b)
}

func (p *provider) claude() translator {
	return translator{llm.NewClaude(secret, defaultClaude).Through(p.URL, outbound.New(outbound.Options{AnyHost: true, AllowPrivate: true, AllowHTTP: true}))}
}

/* ---------- The rest of the server ---------- */

type engine struct {
	cues   []transcoding.Cue
	burned int // passages
}

func (e engine) SubtitleCues(context.Context, string, string, int, time.Duration) ([]transcoding.Cue, error) {
	return e.cues, nil
}

func (e engine) SubtitlePictures(_ context.Context, _, _ string, _, w, h int, _ time.Duration, add func(int, []byte)) ([]transcoding.Cue, error) {
	f := make([]byte, w*h)
	add(0, f) // nothing yet
	for x := 400; x < 800; x++ {
		f[600*w+x] = 200
	}
	add(1, f)
	add(2, f) // the same, sent again
	add(3, make([]byte, w*h))
	return []transcoding.Cue{{StartMs: 0, EndMs: 1000}, {StartMs: 1000, EndMs: 2000}, {StartMs: 2000, EndMs: 3000}, {StartMs: 3000, EndMs: 9000}}, nil
}

// BottomPictures shows e.burned lines of bars, two seconds each, one apart.
func (e engine) BottomPictures(_ context.Context, _, _ string, _, w, h, per int, _ float64, _ time.Duration, add func([]byte)) error {
	for n := range (e.burned*3 + 1) * per {
		f := bytes.Repeat([]byte{byte(40 + n%20)}, w*h)
		if line := n / per / 3; n/per%3 != 0 && line < e.burned {
			for b := range 12 + line%3 {
				for y := 190; y < 214; y++ {
					for x := range 4 {
						f[y*w+w/2-100+b*16+x] = 235
					}
				}
			}
		}
		add(f)
	}
	return nil
}

type queue struct {
	steps []Step
	works []Work
	dead  bool
}

func (q *queue) Enqueue(_ context.Context, s Step, w Work) (string, error) {
	q.steps, q.works = append(q.steps, s), append(q.works, w)
	return fmt.Sprint("job_", len(q.steps)), nil
}
func (q *queue) Live(context.Context, string) bool { return !q.dead }

type films struct{ t catalog.SubtitleTarget }

func (f films) SubtitleTargets(context.Context, identity.Principal, id.ID) ([]catalog.SubtitleTarget, error) {
	return []catalog.SubtitleTarget{f.t}, nil
}

type bench struct {
	*Service
	q     *queue
	logs  *bytes.Buffer
	file  id.ID
	item  id.ID
	store *subtitles.Store
	admin identity.Principal
}

func newBench(t *testing.T, e engine, m Model) *bench {
	t.Helper()
	season, episode := 3, 2
	b := &bench{q: &queue{}, logs: &bytes.Buffer{}, file: id.New(), item: id.New(), store: subtitles.NewStore(t.TempDir()),
		admin: identity.Principal{Role: identity.RoleAdmin}}
	b.Service = New(Options{Store: b.store, Engine: e, Queue: b.q, Log: slog.New(slog.NewTextHandler(b.logs, nil))})
	b.SetCatalog(films{catalog.SubtitleTarget{Kind: catalog.Episode, Title: "Glass", SeriesTitle: "Series", Season: &season, Episode: &episode,
		VersionFileID: b.file, Playable: catalog.Playable{ItemID: b.item, FileID: b.file, Size: 10, MTime: 20, Duration: time.Minute,
			Streams: []ma.Stream{{Index: 0, Kind: ma.Video, Width: 1920, Height: 1080},
				{Index: 2, Kind: ma.Subtitle, Language: "eng", SubtitleFormat: "text"},
				{Index: 3, Kind: ma.Subtitle, Language: "eng", SubtitleFormat: "bitmap"}}}}})
	b.conf, b.on, b.model = llm.Config{Provider: ProviderClaude, Model: defaultClaude, Keyed: true}, true, m
	return b
}

// run does the last step queued.
func (b *bench) run(t *testing.T, last bool) error {
	t.Helper()
	n := len(b.q.steps) - 1
	_, err := b.Run(context.Background(), b.q.steps[n], b.q.works[n], last, nil)
	return err
}

func (b *bench) job(t *testing.T) Job {
	t.Helper()
	v, err := b.View(context.Background(), b.admin, b.item)
	if err != nil || len(v.Items) != 1 || v.Items[0].Job == nil {
		t.Fatalf("view: %+v, %v", v, err)
	}
	return *v.Items[0].Job
}

func (b *bench) prepare(t *testing.T, a Ask) Job {
	t.Helper()
	a.Language = "fr"
	if _, err := b.Prepare(context.Background(), b.admin, b.item, a); err != nil {
		t.Fatal(err)
	}
	if err := b.run(t, true); err != nil {
		t.Fatal(err)
	}
	return b.job(t)
}

func (b *bench) translate(t *testing.T) error {
	t.Helper()
	if _, err := b.Start(context.Background(), b.admin, b.item, b.Setup().Destination); err != nil {
		t.Fatal(err)
	}
	return b.run(t, true)
}

func (b *bench) track(t *testing.T) (catalog.Sidecar, string) {
	t.Helper()
	all := b.store.Saved(b.file)
	if len(all) != 1 {
		t.Fatalf("%d tracks", len(all))
	}
	raw, err := os.ReadFile(all[0].Root + "/" + all[0].RelPath)
	if err != nil {
		t.Fatal(err)
	}
	return all[0], string(raw)
}

/* ---------- Tests ---------- */

// Text burned into the picture: found here, read and translated there, shown on
// a band over it, as a track a player turns on by itself.
func TestBurned(t *testing.T) {
	p := newProvider(t, func(_ int, body map[string]any) (int, string) {
		return 200, claudeSays(translated(body, 2), "end_turn")
	})
	b := newBench(t, engine{burned: 3}, p.claude())
	j := b.prepare(t, Ask{Source: SourceBurned})
	if j.Status != statusReady || j.Lines != 3 || j.EstimateUSD == nil || *j.EstimateUSD <= 0 || j.Estimate.Input < 900 {
		t.Fatalf("prepared: %+v", j)
	}
	if len(p.bodies) != 0 {
		t.Fatal("something was sent before the agreement")
	}
	if err := b.translate(t); err != nil {
		t.Fatal(err)
	}
	j = b.job(t)
	if j.Status != statusDone || j.Done != 3 || j.Used.Input != 1000 || j.UsedUSD == nil || *j.UsedUSD != 0.006 {
		t.Fatalf("done: %+v", j)
	}
	sc, vtt := b.track(t)
	if !sc.Translated || !sc.Stream.Forced || sc.Stream.Language != "fre" || sc.Stream.Title != "Traduit par IA" {
		t.Fatalf("track: %+v", sc)
	}
	if !strings.Contains(vtt, "FR 1") || strings.Contains(vtt, "FR 2") || !strings.Contains(vtt, "FR 3") || strings.Count(vtt, "<c.bg_black.band") != 2 ||
		!strings.Contains(vtt, ",end position:") {
		t.Fatalf("written:\n%s", vtt)
	}
	head, body := p.heads[0], p.bodies[0]
	if head.Get("X-Api-Key") != secret || head.Get("Anthropic-Version") != llm.ClaudeVersion || body["model"] != "claude-opus-5-5" {
		t.Fatalf("sent: %v %v", head, body["model"])
	}
	raw, _ := json.Marshal(body)
	if !strings.Contains(string(raw), `"media_type":"image/jpeg"`) || !strings.Contains(string(raw), "Series S03E02 Glass") {
		t.Fatal("no picture, or no title, in the request")
	}
	entries, _ := os.ReadDir(b.store.WorkDir(b.file))
	if len(entries) != 1 {
		t.Fatalf("pictures left behind: %v", entries)
	}

	// Asked again, the new track takes the old one's place.
	b.prepare(t, Ask{Source: SourceBurned})
	if err := b.translate(t); err != nil {
		t.Fatal(err)
	}
	b.track(t)
}

func TestTextTrack(t *testing.T) {
	p := newProvider(t, func(_ int, body map[string]any) (int, string) { return 200, openaiSays(translated(body)) })
	e := engine{}
	for i := range 100 {
		e.cues = append(e.cues, transcoding.Cue{StartMs: int64(i) * 1000, EndMs: int64(i)*1000 + 900, Text: fmt.Sprintf("<i>Line %d</i>", i+1)})
	}
	b := newBench(t, e, nil)
	(&Module{S: b.Service}).Configure(context.Background(), true, map[string]any{"provider": ProviderOther, "other_url": p.URL + "/v1", "other_model": "seeing"})
	if err := (&Module{S: b.Service}).Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if set := b.Setup(); !set.Ready || !set.Home {
		t.Fatalf("%+v", set)
	}
	if j := b.prepare(t, Ask{Source: "track", From: "en"}); j.Source != SourceText || j.Lines != 100 || j.EstimateUSD == nil || *j.EstimateUSD != 0 {
		t.Fatalf("a model at home costs nothing: %+v", j)
	}
	if err := b.translate(t); err != nil {
		t.Fatal(err)
	}
	sc, vtt := b.track(t)
	if sc.Stream.Forced || !strings.Contains(vtt, "00:01:39.000 --> 00:01:39.900\nFR 100") || strings.Contains(vtt, "band") {
		t.Fatalf("%+v\n%s", sc, vtt)
	}
	if len(p.bodies) != 2 || len(items(p.bodies[0])) != batchTexts {
		t.Fatalf("%d requests", len(p.bodies))
	}
	raw, _ := json.Marshal(p.bodies[1])
	if !strings.Contains(string(raw), "FR 80") || strings.Contains(string(raw), "<i>") || p.heads[0].Get("Authorization") != "" {
		t.Error("the thread of the talk is lost, a tag went, or a key was made up")
	}
}

func TestPictureTrack(t *testing.T) {
	p := newProvider(t, func(_ int, body map[string]any) (int, string) { return 200, claudeSays(translated(body), "end_turn") })
	b := newBench(t, engine{}, p.claude())
	if j := b.prepare(t, Ask{Source: "track", TrackID: "s3"}); j.Source != SourcePicture || j.Lines != 1 {
		t.Fatalf("%+v", j)
	}
	if err := b.translate(t); err != nil {
		t.Fatal(err)
	}
	if _, vtt := b.track(t); !strings.Contains(vtt, "00:00:01.000 --> 00:00:03.000\nFR 1") {
		t.Fatal(vtt)
	}
}

// A refusal, or an answer cut short, costs one line at most.
func TestDeclined(t *testing.T) {
	p := newProvider(t, func(_ int, body map[string]any) (int, string) {
		for _, n := range items(body) {
			if n == 3 {
				return 200, claudeSays("", "refusal")
			}
		}
		return 200, claudeSays(translated(body), "end_turn")
	})
	b := newBench(t, engine{burned: 5}, p.claude())
	b.prepare(t, Ask{Source: SourceBurned})
	if err := b.translate(t); err != nil {
		t.Fatal(err)
	}
	if j := b.job(t); j.Status != statusDone || j.Done != 4 || j.Unsolved != 1 {
		t.Fatalf("%+v", j)
	}
}

// A failure keeps what was paid for, says no more than a code, and goes on later.
func TestResume(t *testing.T) {
	broke := true
	p := newProvider(t, func(n int, body map[string]any) (int, string) {
		if n > 1 && broke {
			return 401, `{"error":{"type":"authentication_error","message":"invalid x-api-key ` + secret + `"}}`
		}
		return 200, claudeSays(translated(body), "end_turn")
	})
	b := newBench(t, engine{burned: 50}, p.claude())
	b.prepare(t, Ask{Source: SourceBurned})
	err := b.translate(t)
	if err == nil || err.Error() != llm.FaultKey {
		t.Fatalf("got %v", err)
	}
	if j := b.job(t); j.Status != statusFailed || j.Code != llm.FaultKey || j.Done != batchPictures || j.Used.Input != 1000 {
		t.Fatalf("%+v", j)
	}
	if strings.Contains(b.logs.String(), secret) {
		t.Fatal("the key is in the log")
	}
	broke = false
	if err := b.translate(t); err != nil {
		t.Fatal(err)
	}
	if got := items(p.bodies[2]); len(got) != 10 || got[0] != 41 {
		t.Fatalf("paid twice: %v", got)
	}
	if j := b.job(t); j.Status != statusDone || j.Done != 50 {
		t.Fatalf("%+v", j)
	}
}

// The agreement is for one provider and one model.
func TestAgreement(t *testing.T) {
	p := newProvider(t, func(_ int, body map[string]any) (int, string) { return 200, claudeSays(translated(body), "end_turn") })
	b := newBench(t, engine{burned: 2}, p.claude())
	b.prepare(t, Ask{Source: SourceBurned})
	if _, err := b.Start(context.Background(), b.admin, b.item, "other"); !errors.Is(err, errChanged) {
		t.Fatal(err)
	}
	if _, err := b.Start(context.Background(), b.admin, b.item, b.Setup().Destination); err != nil {
		t.Fatal(err)
	}
	b.conf.Model = "claude-fable-5-2"
	if err := b.run(t, true); err == nil || err.Error() != "ai_changed" || len(p.bodies) != 0 {
		t.Fatalf("%v, %d requests", err, len(p.bodies))
	}
	if _, err := b.View(context.Background(), identity.Principal{Role: "member"}, b.item); !errors.Is(err, errAdmin) {
		t.Fatal("not for administrators alone")
	}
}

func TestForgotten(t *testing.T) {
	p := newProvider(t, func(_ int, body map[string]any) (int, string) { return 200, claudeSays(translated(body), "end_turn") })
	b := newBench(t, engine{burned: 2}, p.claude())
	b.prepare(t, Ask{Source: SourceBurned})
	if _, err := b.Start(context.Background(), b.admin, b.item, b.Setup().Destination); err != nil {
		t.Fatal(err)
	}
	if err := b.Forget(context.Background(), b.admin, b.item); err != nil {
		t.Fatal(err)
	}
	if err := b.run(t, true); err != nil || len(p.bodies) != 0 || len(b.store.Saved(b.file)) != 0 {
		t.Fatalf("%v, %d requests", err, len(p.bodies))
	}
}

// A job cancelled elsewhere is not shown at work for ever.
func TestStopped(t *testing.T) {
	b := newBench(t, engine{burned: 2}, newProvider(t, nil).claude())
	if _, err := b.Prepare(context.Background(), b.admin, b.item, Ask{Source: SourceBurned, Language: "fr"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Prepare(context.Background(), b.admin, b.item, Ask{Source: SourceBurned, Language: "fr"}); !errors.Is(err, errRunning) {
		t.Fatal(err)
	}
	b.q.dead = true
	if j := b.job(t); j.Status != statusFailed || j.Code != "ai_stopped" {
		t.Fatalf("%+v", j)
	}
}

func TestFaults(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		code   string
		again  bool
	}{
		{400, `{"error":{"message":"Your credit balance is too low"}}`, llm.FaultCredit, false},
		{400, `{"error":{"message":"bad"}}`, llm.FaultRequest, false},
		{403, ``, llm.FaultKey, false},
		{404, ``, llm.FaultModel, false},
		{429, `{"error":{"code":"insufficient_quota"}}`, llm.FaultCredit, false},
		{529, ``, llm.FaultBusy, true},
		{200, `{"stop_reason":"end_turn","content":[{"type":"text","text":"no"}]}`, llm.FaultAnswer, true},
	} {
		p := newProvider(t, func(int, map[string]any) (int, string) { return c.status, c.body })
		_, _, err := p.claude().Translate(context.Background(), Request{To: "French", Lines: []Line{{N: 1, Text: "x"}}})
		var f *Fault
		if !errors.As(err, &f) || f.Code != c.code || f.Again != c.again {
			t.Errorf("%d %s: %v", c.status, c.body, err)
		}
	}
}

// A server that knows no answer schemas, with a model that thinks aloud.
func TestSmallServer(t *testing.T) {
	p := newProvider(t, func(_ int, body map[string]any) (int, string) {
		if body["response_format"] != nil {
			return 400, `{"error":"unknown field"}`
		}
		return 200, openaiSays("<think>{hm}</think>```json\n" + translated(body) + "\n```")
	})
	u, why := llm.OtherURL(p.URL + "/v1/")
	if why != "" {
		t.Fatal(why)
	}
	got, use, err := translator{llm.NewOpenAI(u, "", "seeing")}.Translate(context.Background(), Request{To: "French", Lines: []Line{{N: 7, Text: "x"}}})
	if err != nil || len(got) != 1 || got[0].Text != "FR 7" || use.Input != 500 {
		t.Fatalf("%v %v %v", got, use, err)
	}
	if err := llm.NewOpenAI(u, "", "absent").Check(context.Background()); err == nil || err.(*Fault).Code != llm.FaultModel {
		t.Fatal(err)
	}
}

func TestTrial(t *testing.T) {
	p := newProvider(t, func(_ int, _ map[string]any) (int, string) {
		return 200, claudeSays(`{"lines":[{"n":1,"read":"Where are they going?","text":"Où vont-ils ?"}]}`, "end_turn")
	})
	b := newBench(t, engine{}, p.claude())
	got, err := b.Try(context.Background(), "fr")
	if err != nil || got.Read != trialLine || got.Text != "Où vont-ils ?" {
		t.Fatalf("%+v %v", got, err)
	}
}

// Where a model is, by its address: what is said to stay home does.
func TestHome(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://localhost:11434/v1": true, "http://192.168.1.20:11434/v1": true, "http://ollama:11434/v1": true,
		"http://[fd00::5]:1234/v1": true, "https://pc.local/v1": true, "https://api.example.com/v1": false, "https://8.8.8.8/v1": false,
	} {
		u, why := llm.OtherURL(raw)
		if why != "" || (llm.Config{Base: u, Model: "m"}).Home() != want {
			t.Errorf("%s: %q", raw, why)
		}
	}
	if u, _ := llm.OtherURL("http://localhost:11434/v1"); (llm.Config{Base: u, Model: "gpt-oss:120b-cloud"}).Home() {
		t.Error("a model Ollama hands to its makers is not at home")
	}
	for _, raw := range []string{"http://api.example.com/v1", "ftp://x/v1", "http://me:pw@localhost/v1", "localhost:11434"} {
		if _, why := llm.OtherURL(raw); why == "" {
			t.Errorf("%s was taken", raw)
		}
	}
}

func TestTrackJoins(t *testing.T) {
	at := &place{Top: 85, Bottom: 90, Left: 30, Right: 70}
	got := string(track([]entry{
		{StartMs: 1000, EndMs: 2000, Place: at, Done: true, Out: "Tom & <Ana>"},
		{StartMs: 2250, EndMs: 3000, Place: &place{Top: 85, Bottom: 91, Left: 30, Right: 71}, Done: true, Out: "Tom & <Ana>"},
		{StartMs: 5000, EndMs: 6000, Place: at},
	}))
	want := "WEBVTT\n\n00:00:01.000 --> 00:00:03.000 line:93.4%,end position:50.5%,center size:45.0% align:center\n" +
		"<c.bg_black.band104>Tom &amp; &lt;Ana&gt;</c>\n\n"
	if got != want {
		t.Fatalf("got\n%s", got)
	}
	if burned.Share*100 != 22.5 {
		t.Fatal("the band's height is told in shares of the picture")
	}
}
