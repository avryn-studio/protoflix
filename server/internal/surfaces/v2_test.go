package surfaces

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestV2ExamplesPass(t *testing.T) {
	for _, name := range []string{"downloads-v2.json", "search.json"} {
		pg, err := checkPage(trusted, readExample(t, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if name == "downloads-v2.json" && pg.LiveS != 2 {
			t.Fatalf("live_s %d", pg.LiveS)
		}
	}
}

func asJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestForStripsByClientAndVersion(t *testing.T) {
	pg, err := checkPage(trusted, readExample(t, "downloads-v2.json"))
	if err != nil {
		t.Fatal(err)
	}
	web := asJSON(pg.For("web", 2))
	tv := asJSON(pg.For("tv", 2))
	old := asJSON(pg.For("tv", 1))
	if !strings.Contains(web, `"type":"input"`) || strings.Contains(web, "L'envoi d'un fichier") || strings.Contains(web, `"clients"`) {
		t.Errorf("web: %s", web)
	}
	if strings.Contains(tv, `"type":"input"`) || !strings.Contains(tv, "L'envoi d'un fichier") || !strings.Contains(tv, `"type":"feature"`) {
		t.Errorf("tv: %s", tv)
	}
	for _, never := range []string{`"header"`, `"feature"`, `"tabs"`, `"chart"`, `"input"`, `"meta"`, `"actions":[{"label":"Pause"`, `"live"`, `"media"`, "live_s"} {
		if strings.Contains(old, never) {
			t.Errorf("version 1 gets %s", never)
		}
	}
	if !strings.Contains(old, "Lost.S01.1080p") {
		t.Errorf("version 1 lost the rows: %s", old)
	}
	// The phone gets the web's blocks, the file input included.
	if mobile := asJSON(pg.For(Mobile, 2)); mobile != web {
		t.Errorf("mobile: %s", mobile)
	}
	// The cached page is not touched by what one client gets.
	if !strings.Contains(asJSON(pg), `"clients"`) {
		t.Error("stripping changed the shared page")
	}
	// An essential block of a later version becomes a notice for an old client.
	pg2, _ := checkPage(trusted, page(`{"type":"chart","id":"c","label":"Débit","points":[1,2],"essential":true}`))
	if s := asJSON(pg2.For("tv", 1)); !strings.Contains(s, "Mettez l'application à jour") {
		t.Errorf("essential: %s", s)
	}
	// A form keeps the fields an old client can fill; with none left, it goes.
	pg3, err := checkPage(trusted, page(`{"type":"form","id":"f","fields":[{"key":"t","label":"Fichier","type":"file","accept":[".torrent"]}],
		"submit":{"label":"OK","action":{"type":"invoke","action":"send"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if b := pg3.For("web", 1).Blocks; len(b) != 0 {
		t.Errorf("a file form for version 1: %v", b)
	}
}

func TestV2OutOfContract(t *testing.T) {
	for name, raw := range map[string]string{
		"destructive without question": `{"blocks":[{"type":"actions","items":[{"label":"x","action":{"type":"invoke","action":"del","destructive":true}}]}]}`,
		"live id twice":                `{"blocks":[{"type":"stats","items":[{"id":"a","label":"A","value":"1","live":true}]},{"type":"list","items":[{"id":"a","title":"t","live":true}]}]}`,
		"live without id":              `{"blocks":[{"type":"stats","items":[{"label":"A","value":"1","live":true}]}]}`,
		"unknown accent":               `{"blocks":[{"type":"header","title":"t","accent":"chartreuse"}]}`,
		"one tab":                      `{"blocks":[{"type":"tabs","param":"p","selected":"a","items":[{"value":"a","label":"A"}]}]}`,
		"chart without id":             `{"blocks":[{"type":"chart","label":"x","points":[1]}]}`,
		"chart with words":             `{"blocks":[{"type":"chart","id":"c","label":"x","points":["a"]}]}`,
		"bad clients":                  `{"blocks":[{"type":"text","text":"x","clients":["radio"]}]}`,
		"choice not a choice":          `{"blocks":[{"type":"input","id":"i","field":{"key":"a","label":"A","type":"text"},"choice":{"key":"b","label":"B","type":"text"},"submit":{"label":"OK","action":{"type":"invoke","action":"go"}}}]}`,
		"bad extension":                `{"blocks":[{"type":"input","id":"i","field":{"key":"a","label":"A","type":"file","accept":["torrent"]},"submit":{"label":"OK","action":{"type":"invoke","action":"go"}}}]}`,
		"live_s too fast":              `{"live_s":1,"blocks":[]}`,
		"media without shape":          `{"blocks":[{"type":"list","items":[{"id":"a","title":"t","media":{"image":{"url":"/api/v1/x"}}}]}]}`,
	} {
		if _, err := checkPage(trusted, []byte(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A row keeps its first four actions.
	five, err := checkPage(trusted, []byte(`{"blocks":[{"type":"list","items":[{"id":"a","title":"t","actions":[`+
		strings.Repeat(`{"label":"x","action":{"type":"invoke","action":"a"}},`, 4)+`{"label":"5","action":{"type":"invoke","action":"a"}}]}]}]}`))
	if err != nil || len(five.Blocks[0].(map[string]any)["items"].([]any)[0].(map[string]any)["actions"].([]any)) != 4 {
		t.Fatalf("five actions: %v", err)
	}
	// A chart keeps its most recent 120 points.
	pts := make([]string, 150)
	for i := range pts {
		pts[i] = "1"
	}
	pts[149] = "9"
	pg, err := checkPage(trusted, page(`{"type":"chart","id":"c","label":"x","points":[`+strings.Join(pts, ",")+`]}`))
	if err != nil {
		t.Fatal(err)
	}
	got := pg.Blocks[0].(map[string]any)["points"].([]any)
	if len(got) != 120 || got[119] != 9.0 {
		t.Fatalf("points: %d, last %v", len(got), got[119])
	}
}

func TestFileValues(t *testing.T) {
	ok := base64.StdEncoding.EncodeToString([]byte("d8:announce"))
	if v, err := cleanValues(map[string]any{"torrent": map[string]any{"name": "ubuntu.torrent", "data_base64": ok}}); err != nil ||
		v["torrent"].(map[string]any)["name"] != "ubuntu.torrent" {
		t.Fatalf("%v %v", err, v)
	}
	big := base64.StdEncoding.EncodeToString(make([]byte, MaxFileBytes+1))
	for name, v := range map[string]any{
		"too big":   map[string]any{"name": "a.torrent", "data_base64": big},
		"not b64":   map[string]any{"name": "a.torrent", "data_base64": "%%%"},
		"empty":     map[string]any{"name": "a.torrent", "data_base64": ""},
		"path":      map[string]any{"name": "../a.torrent", "data_base64": ok},
		"no name":   map[string]any{"data_base64": ok},
		"extra key": map[string]any{"name": "a", "data_base64": ok, "path": "/etc"},
	} {
		if _, err := cleanValues(map[string]any{"f": v}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// changing stands for a module whose page moves while it is watched.
type changing struct {
	outside
	progress float64
	rows     int
}

func (c *changing) Render(ctx context.Context, r Request) (json.RawMessage, error) {
	c.renders.Add(1)
	rows := []string{}
	for i := range c.rows {
		rows = append(rows, fmt.Sprintf(`{"id":"r%d","title":"Ligne","progress":%g,"live":true}`, i, c.progress))
	}
	return json.RawMessage(fmt.Sprintf(`{"blocks":[{"type":"stats","items":[{"id":"n","label":"Lignes","value":"%d","live":true}]},`, c.rows) + `
		{"type":"list","items":[` + strings.Join(rows, ",") + `]}]}`), nil
}

func TestLive(t *testing.T) {
	ctx := context.Background()
	r, _, now := setup(t, nil)
	m := &changing{outside: outside{decls: []Decl{{Module: "live.module", Name: "page", Placement: "nav", Clients: map[string]bool{"tv": true},
		Audience: Everyone, RefreshS: 30}}}, progress: 0.25, rows: 1}
	r.Add(m)
	p := member(false)
	pg, _, err := r.Read(ctx, p, "tv", 2, "live.module", "page", nil, Context{}, "fr")
	if err != nil || pg.LiveS != 2 {
		t.Fatalf("%v %+v", err, pg)
	}
	if _, _, err := r.Live(ctx, p, "tv", 1, "live.module", "page", nil, Context{}, "fr"); err != ErrNotFound {
		t.Fatalf("version 1 has no live: %v", err)
	}
	// Within live_s: the same answer, no new render.
	live, etag, err := r.Live(ctx, p, "tv", 2, "live.module", "page", nil, Context{}, "fr")
	if err != nil || live.Reload || len(live.Patches) != 2 {
		t.Fatalf("%v %+v", err, live)
	}
	before := m.renders.Load()
	// Past it: the module is asked again, and the new values come.
	m.progress = 0.5
	*now = now.Add(3 * time.Second)
	live, etag2, _ := r.Live(ctx, p, "tv", 2, "live.module", "page", nil, Context{}, "fr")
	if m.renders.Load() != before+1 || etag2 == etag || live.Reload || asJSON(live.Patches[1]["progress"]) != "0.5" {
		t.Fatalf("renders %d→%d, %+v", before, m.renders.Load(), live)
	}
	// A row more: read the page again, which is now the new one.
	m.rows = 2
	*now = now.Add(3 * time.Second)
	live, _, _ = r.Live(ctx, p, "tv", 2, "live.module", "page", nil, Context{}, "fr")
	if !live.Reload {
		t.Fatalf("a row came and no reload: %+v", live)
	}
	pg, _, _ = r.Read(ctx, p, "tv", 2, "live.module", "page", nil, Context{}, "fr")
	if n := len(pg.Blocks[1].(map[string]any)["items"].([]any)); n != 2 {
		t.Fatalf("the page read again has %d rows", n)
	}
	// A row goes through an action, which empties the cache: still a reload,
	// at once, though nothing live changed.
	m.rows = 1
	r.Changed("live.module", "page")
	live, _, _ = r.Live(ctx, p, "tv", 2, "live.module", "page", nil, Context{}, "fr")
	if !live.Reload {
		t.Fatalf("a row went and no reload: %+v", live)
	}
	// The site, which read the old page too, is told as well; the TV, which
	// read the new one, no more.
	if _, _, err := r.Read(ctx, p, "tv", 2, "live.module", "page", nil, Context{}, "fr"); err != nil {
		t.Fatal(err)
	}
	if live, _, _ = r.Live(ctx, p, "tv", 2, "live.module", "page", nil, Context{}, "fr"); live.Reload {
		t.Fatalf("reload again after reading the page: %+v", live)
	}
}
