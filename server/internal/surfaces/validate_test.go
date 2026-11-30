package surfaces

import (
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// examples are the files the server, the site and the TV all test against.
const examples = "../../../api/surfaces/examples"

func readExample(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(examples, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// trusted checks as for a built-in: images may already be paths.
var trusted = &checker{module: "exemple.surfaces", trusted: true}

func TestSharedExamplesPass(t *testing.T) {
	for _, name := range []string{"form.json", "title-and-player.json"} {
		pg, err := checkPage(trusted, readExample(t, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(pg.Blocks) == 0 || pg.Title == "" {
			t.Fatalf("%s: %+v", name, pg)
		}
	}
	var results struct{ Results []json.RawMessage }
	if err := json.Unmarshal(readExample(t, "action-results.json"), &results); err != nil {
		t.Fatal(err)
	}
	for i, r := range results.Results {
		if _, err := checkResult(trusted, r); err != nil {
			t.Fatalf("result %d: %v", i, err)
		}
	}
}

// The downloads example holds two blocks of a later version, for the clients
// to skip: this server knows version 1 only, so a module may not send them.
func TestLaterBlocksAreRefused(t *testing.T) {
	_, err := checkPage(trusted, readExample(t, "downloads-queue.json"))
	if err == nil || !strings.Contains(err.Error(), "hologram") {
		t.Fatalf("later block accepted: %v", err)
	}
	var page map[string]any
	_ = json.Unmarshal(readExample(t, "downloads-queue.json"), &page)
	blocks := page["blocks"].([]any)
	page["blocks"] = blocks[:len(blocks)-2]
	delete(page, "refresh_s") // the server's to say
	delete(page, "stale")
	b, _ := json.Marshal(page)
	if _, err := checkPage(trusted, b); err != nil {
		t.Fatalf("without them: %v", err)
	}
}

func page(blocks string) []byte { return []byte(`{"title":"T","blocks":[` + blocks + `]}`) }

func TestModulesNeverGiveAnAddress(t *testing.T) {
	outside := &checker{module: "exemple.surfaces", itemImage: func(id, kind string) string { return "/api/v1/artwork/art_X?w=360" }}
	// A path, even of this server, is the core's to give.
	if _, err := checkPage(outside, page(`{"type":"list","items":[{"id":"a","title":"t","image":{"url":"/api/v1/admin/accounts"}}]}`)); err == nil {
		t.Fatal("a module gave a path")
	}
	for _, img := range []string{`{"url":"https://evil.example/x.png"}`, `{"asset":"../x"}`, `{"asset":"a","item_id":"itm_01JD8XQ3R5V7W9Y1Z3A5C7E9G1"}`, `{}`, `"x"`} {
		if _, err := checkPage(trusted, page(`{"type":"list","items":[{"id":"a","title":"t","image":`+img+`}]}`)); err == nil {
			t.Errorf("image %s accepted", img)
		}
	}
	pg, err := checkPage(outside, page(`{"type":"cards","shape":"poster","items":[
		{"id":"a","title":"t","image":{"asset":"logo.png"}},
		{"id":"b","title":"u","image":{"item_id":"itm_01JD8XQ3R5V7W9Y1Z3A5C7E9G1"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	items := pg.Blocks[0].(map[string]any)["items"].([]any)
	if u := items[0].(map[string]any)["image"].(map[string]any)["url"]; u != "/api/v1/surface-assets/exemple.surfaces/logo.png" {
		t.Fatalf("asset: %v", u)
	}
	if u := items[1].(map[string]any)["image"].(map[string]any)["url"]; u != "/api/v1/artwork/art_X?w=360" {
		t.Fatalf("work: %v", u)
	}
	// A work without an image, or out of sight: no image, not an error.
	none := &checker{module: "m", itemImage: func(string, string) string { return "" }}
	pg, err = checkPage(none, page(`{"type":"list","items":[{"id":"a","title":"t","image":{"item_id":"itm_01JD8XQ3R5V7W9Y1Z3A5C7E9G1"}}]}`))
	if err != nil || pg.Blocks[0].(map[string]any)["items"].([]any)[0].(map[string]any)["image"] != nil {
		t.Fatalf("%v %+v", err, pg)
	}
}

func TestOutOfContract(t *testing.T) {
	for name, raw := range map[string]string{
		"unknown block":        `{"blocks":[{"type":"html","html":"<script>"}]}`,
		"unknown field":        `{"blocks":[{"type":"text","text":"x","color":"red"}]}`,
		"unknown page field":   `{"blocks":[],"script":"x"}`,
		"later version":        `{"blocks":[{"type":"text","text":"x","since":3}]}`,
		"bad tone":             `{"blocks":[{"type":"notice","text":"x","tone":"red"}]}`,
		"progress over 1":      `{"blocks":[{"type":"list","items":[{"id":"a","title":"t","progress":1.5}]}]}`,
		"no title":             `{"blocks":[{"type":"list","items":[{"id":"a"}]}]}`,
		"bad item id":          `{"blocks":[{"type":"list","items":[{"id":"a","title":"t","action":{"type":"play","item_id":"../x"}}]}]}`,
		"unknown action":       `{"blocks":[{"type":"actions","items":[{"label":"x","action":{"type":"navigate","url":"/"}}]}]}`,
		"form without invoke":  `{"blocks":[{"type":"form","id":"f","fields":[{"key":"a","label":"A","type":"text"}],"submit":{"label":"OK","action":{"type":"play","item_id":"itm_01JD8XQ3R5V7W9Y1Z3A5C7E9G1"}}}]}`,
		"secret field":         `{"blocks":[{"type":"form","id":"f","fields":[{"key":"a","label":"A","type":"secret"}],"submit":{"label":"OK","action":{"type":"invoke","action":"go"}}}]}`,
		"choice without list":  `{"blocks":[{"type":"form","id":"f","fields":[{"key":"a","label":"A","type":"choice"}],"submit":{"label":"OK","action":{"type":"invoke","action":"go"}}}]}`,
		"too deep":             `{"blocks":[{"type":"section","blocks":[{"type":"section","blocks":[{"type":"section","blocks":[{"type":"section","blocks":[{"type":"text","text":"x"}]}]}]}]}]}`,
		"not JSON":             `{"blocks":[`,
		"two values":           `{"blocks":[]} {"blocks":[]}`,
		"too many params":      `{"blocks":[{"type":"actions","items":[{"label":"x","action":{"type":"open_surface","surface":"s","params":{"a":"1","b":"1","c":"1","d":"1","e":"1","f":"1","g":"1","h":"1","i":"1","j":"1","k":"1"}}}]}]}`,
		"numeric param":        `{"blocks":[{"type":"actions","items":[{"label":"x","action":{"type":"open_surface","surface":"s","params":{"a":1}}}]}]}`,
		"blocks not an array":  `{"blocks":{}}`,
		"empty required title": `{"blocks":[{"type":"empty","title":"  "}]}`,
	} {
		if _, err := checkPage(trusted, []byte(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := checkPage(trusted, []byte(`{"blocks":[{"type":"text","text":"`+strings.Repeat("x", maxResponse)+`"}]}`)); err == nil {
		t.Error("an oversized answer was accepted")
	}
	for name, raw := range map[string]string{
		"unknown":      `{"type":"navigate","url":"/"}`,
		"form not one": `{"type":"form","form":{"type":"text","text":"x"}}`,
		"extra":        `{"type":"refresh","then":"x"}`,
	} {
		if _, err := checkResult(trusted, []byte(raw)); err == nil {
			t.Errorf("result %s: accepted", name)
		}
	}
}

func TestBoundsCut(t *testing.T) {
	items := make([]string, 0, 260)
	for range 260 {
		items = append(items, `{"id":"a","title":"`+strings.Repeat("é", 300)+`","detail":"x\u0007y"}`)
	}
	pg, err := checkPage(trusted, page(`{"type":"text","text":"`+strings.Repeat("a", 900)+`"},{"type":"list","items":[`+strings.Join(items, ",")+`]}`))
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(pg.Blocks[0].(map[string]any)["text"].(string))); n != maxText {
		t.Fatalf("text kept %d characters", n)
	}
	list := pg.Blocks[1].(map[string]any)["items"].([]any)
	if len(list) != maxItems {
		t.Fatalf("%d items kept", len(list))
	}
	first := list[0].(map[string]any)
	if n := len([]rune(first["title"].(string))); n != maxTitle {
		t.Fatalf("title kept %d characters", n)
	}
	if first["detail"] != "x y" {
		t.Fatalf("control character kept: %q", first["detail"])
	}
}

// A damaged answer is refused or cut, never a panic; and what passes once
// passes again.
func TestCheckSurvivesDamage(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for _, name := range []string{"form.json", "title-and-player.json"} {
		seed := readExample(t, name)
		for range 5000 {
			b := append([]byte(nil), seed...)
			for range 1 + r.Intn(6) {
				b[r.Intn(len(b))] = byte(r.Intn(256))
			}
			pg, err := checkPage(trusted, b[:r.Intn(len(b))+1])
			if err != nil {
				continue
			}
			out, _ := json.Marshal(map[string]any{"title": pg.Title, "blocks": pg.Blocks})
			if _, err := checkPage(trusted, out); err != nil {
				t.Fatalf("checked output refused: %v\n%s", err, out)
			}
		}
	}
}

func FuzzCheckPage(f *testing.F) {
	for _, name := range []string{"form.json", "title-and-player.json", "downloads-queue.json"} {
		b, err := os.ReadFile(filepath.Join(examples, name))
		if err == nil {
			f.Add(b)
		}
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		pg, err := checkPage(trusted, b)
		if err != nil {
			return
		}
		// What passes once passes again: the output is within the contract.
		out, _ := json.Marshal(map[string]any{"title": pg.Title, "blocks": pg.Blocks})
		if _, err := checkPage(trusted, out); err != nil {
			t.Fatalf("checked output refused: %v\n%s", err, out)
		}
	})
}
