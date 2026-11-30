package main

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"

	"protoflix/server/modules/internal/kit"
)

const feedXML = `<?xml version="1.0"?><rss xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>
<item><title>Few</title><size>100</size><torznab:attr name="seeders" value="2"/>
  <torznab:attr name="magneturl" value="magnet:?xt=urn:btih:aaaa"/></item>
<item><title>Many</title><link>magnet:?xt=urn:btih:bbbb</link><enclosure url="https://x/f.torrent" length="50"/>
  <torznab:attr name="seeders" value="9"/></item>
<item><title>A file only</title><link>https://x/f.torrent</link><torznab:attr name="seeders" value="99"/></item>
</channel></rss>`

func TestARefusalIsNotAnEmptyAnswer(t *testing.T) {
	fetch := func(context.Context, string, string, map[string][]string, []byte) (kit.Response, error) {
		return kit.Response{Status: 200, Body: []byte(`<?xml version="1.0"?><error code="100" description="Invalid API Key"/>`)}, nil
	}
	s := &searcher{fetch: fetch, settings: func(k string) string {
		if k == "indexers" {
			return "http://x.example/api"
		}
		return ""
	}}
	a, err := s.Query(context.Background(), "q")
	if err != nil || len(a.Failed) != 1 {
		t.Fatalf("%+v %v", a, err)
	}
}

func TestQuery(t *testing.T) {
	var mu sync.Mutex // indexers are asked at the same time
	var asked []string
	fetch := func(_ context.Context, _, raw string, _ map[string][]string, _ []byte) (kit.Response, error) {
		mu.Lock()
		asked = append(asked, raw)
		mu.Unlock()
		if strings.Contains(raw, "down.example") {
			return kit.Response{}, errors.New("no")
		}
		return kit.Response{Status: 200, Body: []byte(feedXML)}, nil
	}
	settings := map[string]string{"indexers": "http://up.example:9117/api?x=1  https://down.example/api", "api_key": "k"}
	s := &searcher{fetch: fetch, settings: func(k string) string { return settings[k] }}
	a, err := s.Query(context.Background(), "un film")
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Results) != 2 || a.Results[0].Title != "Many" || a.Results[0].Size != 50 || a.Results[1].Seeders != 2 {
		t.Fatalf("%+v", a.Results)
	}
	if a.Results[0].Source != "up.example:9117" {
		t.Errorf("source %q", a.Results[0].Source)
	}
	if len(a.Failed) != 1 || a.Failed[0] != "down.example" {
		t.Errorf("failed %v", a.Failed)
	}
	for _, raw := range asked {
		u, _ := url.Parse(raw)
		if q := u.Query(); q.Get("q") != "un film" || q.Get("t") != "search" || q.Get("apikey") != "k" {
			t.Errorf("asked %s", raw)
		}
	}
}
