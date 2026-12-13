package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"protoflix/server/internal/indexsearch"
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
	a, err := s.Query(context.Background(), indexsearch.Ask{Query: "q"})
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
	a, err := s.Query(context.Background(), indexsearch.Ask{Query: "un film"})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Results) != 3 || a.Results[0].Torrent != "https://x/f.torrent" || a.Results[1].Title != "Many" || a.Results[1].Size != 50 || a.Results[2].Seeders != 2 {
		t.Fatalf("%+v", a.Results)
	}
	if a.Results[0].Source != "up.example:9117" {
		t.Errorf("source %q", a.Results[0].Source)
	}
	if len(a.Failed) != 1 || a.Failed[0] != "down.example (no)" {
		t.Errorf("failed %v", a.Failed)
	}
	for _, raw := range asked {
		u, _ := url.Parse(raw)
		if q := u.Query(); q.Get("q") != "un film" || q.Get("t") != "search" || q.Get("apikey") != "k" {
			t.Errorf("asked %s", raw)
		}
	}
}

func TestFilesAndBackups(t *testing.T) {
	settings := map[string]string{"indexers": "https://site.org/api https://site.tw/api http://jackett.lan:9117/a http://jackett.lan:9117/b", "trackers": "https://tk.site.tw/announce/k"}
	var asked []string
	var mu sync.Mutex
	refuse := false
	s := &searcher{settings: func(k string) string { return settings[k] }, fetch: func(_ context.Context, _, raw string, _ map[string][]string, _ []byte) (kit.Response, error) {
		mu.Lock()
		asked = append(asked, raw)
		mu.Unlock()
		u, _ := url.Parse(raw)
		switch {
		case u.Path == "/f.torrent":
			return kit.Response{Status: 200, Body: []byte("d4:infodee")}, nil
		case u.Path == "/magnet":
			return kit.Response{Status: 302, Headers: map[string][]string{"Location": {"magnet:?xt=urn:btih:cccc"}}}, nil
		case u.Host == "site.org" && refuse:
			return kit.Response{Status: 401, Body: []byte(`<error code="100" description="Invalid API Key" />`)}, nil
		case u.Host == "site.org":
			return kit.Response{}, errors.New("injoignable")
		case u.Host == "site.tw":
			return kit.Response{Status: 200, Body: []byte(feedXML)}, nil
		}
		return kit.Response{Status: 200, Body: []byte(`<rss><channel/></rss>`)}, nil
	}}
	if got := s.indexers(); len(got) != 3 || len(got[0]) != 2 {
		t.Fatalf("%v", got)
	}
	a, err := s.Query(context.Background(), indexsearch.Ask{Query: "q"})
	if err != nil || len(a.Failed) != 0 || len(a.Results) != 3 || a.Results[0].Torrent != "https://x/f.torrent" || a.Results[0].Source != "site.tw" {
		t.Fatalf("%+v %v", a, err)
	}
	refuse, asked = true, nil
	a, _ = s.Query(context.Background(), indexsearch.Ask{Query: "q"})
	if len(a.Failed) != 1 || a.Failed[0] != "site.org (clé API refusée)" {
		t.Fatalf("%v", a.Failed)
	}
	for _, raw := range asked {
		if strings.Contains(raw, "site.tw") {
			t.Error("a refused key was tried on the backup")
		}
	}
	f, err := s.FetchTorrent(context.Background(), "https://site.tw/f.torrent")
	if err != nil || len(f.File) == 0 || len(f.Trackers) != 1 {
		t.Fatalf("%+v %v", f, err)
	}
	if f, err := s.FetchTorrent(context.Background(), "https://site.tw/magnet"); err != nil || f.Magnet == "" {
		t.Fatalf("%+v %v", f, err)
	}
}

// An indexer gives a page at a time, sometimes less than asked: nothing is skipped,
// and the next page exists only while there is more.
func TestPages(t *testing.T) {
	const all, most = 130, 40 // 130 results, at most 40 an answer
	items := func(from, n int) string {
		var b strings.Builder
		fmt.Fprintf(&b, `<rss xmlns:n="x"><channel><n:response offset="%d" total="%d"/>`, from, all)
		for i := from; i < min(from+n, all); i++ {
			fmt.Fprintf(&b, `<item><title>t%d</title><pubDate>Sat, 12 Dec 2026 10:00:00 +0100</pubDate><link>magnet:?xt=urn:btih:%040d</link>
<n:attr name="seeders" value="3"/><n:attr name="peers" value="5"/><n:attr name="grabs" value="7"/><n:attr name="category" value="2000"/><n:attr name="category" value="102045"/></item>`, i, i)
		}
		return b.String() + "</channel></rss>"
	}
	s := &searcher{settings: func(k string) string { return map[string]string{"indexers": "https://a.example/api"}[k] },
		fetch: func(_ context.Context, _, raw string, _ map[string][]string, _ []byte) (kit.Response, error) {
			u, _ := url.Parse(raw)
			from, _ := strconv.Atoi(u.Query().Get("offset"))
			n, _ := strconv.Atoi(u.Query().Get("limit"))
			return kit.Response{Status: 200, Body: []byte(items(from, min(n, most)))}, nil
		}}
	seen := map[string]bool{}
	for page, want := range []struct {
		n    int
		more bool
	}{{100, true}, {30, false}, {0, false}} {
		a, err := s.Query(context.Background(), indexsearch.Ask{Query: "q", Page: page})
		if err != nil || len(a.Failed) > 0 || len(a.Results) != want.n || a.More != want.more {
			t.Fatalf("page %d: %d results, more %v, %v %v", page, len(a.Results), a.More, a.Failed, err)
		}
		for _, r := range a.Results {
			seen[r.Title] = true
			if r.Seeders != 3 || r.Leechers == nil || *r.Leechers != 2 || r.Grabs != 7 || r.Kind != "movie" || r.Published != "2026-12-12T09:00:00Z" {
				t.Fatalf("%+v", r)
			}
		}
	}
	if len(seen) != all {
		t.Errorf("%d titles of %d", len(seen), all)
	}
}
