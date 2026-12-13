// Command torznab searches through Torznab indexers the administrator adds himself
// (ADR 0024), such as Jackett or Prowlarr. None is supplied or suggested: this program
// reaches only the addresses he sets, through the server.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/indexsearch"
	"protoflix/server/internal/modules/protocol"
	"protoflix/server/modules/internal/kit"
)

const moduleID = "search.torznab"

// version is set at build time, from the manifest.
var version = "dev"

type feed struct {
	Items []struct {
		Title string `xml:"title"`
		Size  int64  `xml:"size"`
		Link  string `xml:"link"`
		GUID  string `xml:"guid"`
		Date  string `xml:"pubDate"`
		Attrs []struct {
			Name  string `xml:"name,attr"`
			Value string `xml:"value,attr"`
		} `xml:"attr"`
		Enclosure struct {
			URL    string `xml:"url,attr"`
			Length int64  `xml:"length,attr"`
		} `xml:"enclosure"`
	} `xml:"channel>item"`
	// What the indexer says of the whole: without it, a full page has a next one.
	Response struct {
		Total int `xml:"total,attr"`
	} `xml:"channel>response"`
}

type searcher struct {
	fetch    kit.Fetcher
	settings func(key string) string
}

// indexers are the addresses set by the administrator, in order. Each comes with
// its backups: the same site, at the same path, under another domain ending.
func (s *searcher) indexers() [][]string {
	var out [][]string
	at := map[string]int{}
	for _, raw := range strings.Fields(s.settings("indexers")) {
		key := raw
		if u, err := url.Parse(raw); err == nil && indexsearch.Site(u.Hostname()) != "" {
			h := u.Hostname()
			key = h[:strings.LastIndex(h, ".")] + ":" + u.Port() + strings.TrimSuffix(u.Path, "/")
		}
		if i, ok := at[key]; ok {
			out[i] = append(out[i], raw)
			continue
		}
		at[key] = len(out)
		out = append(out, []string{raw})
	}
	return out
}

// askFirst asks an indexer, then its backups while none answers.
func (s *searcher) askFirst(ctx context.Context, addresses []string, params url.Values) (body []byte, from string, err error) {
	for i, ix := range addresses {
		body, e := s.ask(ctx, ix, params)
		if e == nil {
			return body, ix, nil
		}
		// What the site itself refused says more than a backup nobody reaches.
		if i == 0 || errors.As(e, new(refused)) {
			err, from = e, ix
		}
		if errors.As(e, new(refused)) {
			break // the same site would refuse the same key
		}
	}
	return nil, from, err
}

// refused is the indexer's own answer: no.
type refused struct{ why string }

func (r refused) Error() string { return r.why }

func nameOf(indexer string) string {
	if u, err := url.Parse(indexer); err == nil && u.Host != "" {
		return u.Host
	}
	return "indexeur"
}

func (s *searcher) ask(ctx context.Context, indexer string, params url.Values) ([]byte, error) {
	u, err := url.Parse(indexer)
	if err != nil {
		return nil, errors.New("adresse illisible")
	}
	q := u.Query()
	for k, v := range params {
		q[k] = v
	}
	if key := s.settings("api_key"); key != "" {
		q.Set("apikey", key)
	}
	u.RawQuery = q.Encode()
	r, err := s.fetch(ctx, "GET", u.String(), nil, nil)
	if err != nil {
		return nil, err
	}
	// A refusal is a document of its own, often with a 200.
	var refusal struct {
		XMLName     xml.Name
		Description string `xml:"description,attr"`
	}
	if xml.Unmarshal(r.Body, &refusal) == nil && refusal.XMLName.Local == "error" {
		if strings.Contains(strings.ToLower(refusal.Description), "api key") {
			return nil, refused{"clé API refusée"}
		}
		return nil, refused{"refus : " + protocol.Text(refusal.Description)}
	}
	switch {
	case r.Status == 401 || r.Status == 403:
		return nil, refused{"accès refusé (HTTP " + strconv.Itoa(r.Status) + "), vérifiez la clé API"}
	case r.Status != 200:
		return nil, errors.New("réponse HTTP " + strconv.Itoa(r.Status))
	}
	return r.Body, nil
}

// published reads the date of a feed, in the forms seen there.
func published(s string) string {
	for _, form := range []string{time.RFC1123Z, time.RFC1123, time.RFC3339, "Mon, 2 Jan 2006 15:04:05 -0700"} {
		if t, err := time.Parse(form, strings.TrimSpace(s)); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return ""
}

// kindOf reads a Torznab category: thousands name the family.
func kindOf(category string) string {
	n, err := strconv.Atoi(category)
	if err != nil || n < 1000 || n > 8999 { // above: the site's own numbers
		return ""
	}
	switch n / 1000 {
	case 2:
		return "movie"
	case 3:
		return "music"
	case 5:
		return "series"
	}
	return "other"
}

// read turns a feed into results: a magnet, or the address of a .torrent file.
// It also gives how many items there were, and how many the indexer has in all.
func read(body []byte, source string) (out []indexsearch.Result, items, total int, err error) {
	var f feed
	if err := xml.Unmarshal(body, &f); err != nil {
		return nil, 0, 0, errors.New("réponse illisible")
	}
	for _, it := range f.Items {
		r := indexsearch.Result{Title: it.Title, Size: it.Size, Source: source, Seeders: indexsearch.UnknownSeeders, Published: published(it.Date)}
		peers := -1
		if r.Size == 0 {
			r.Size = it.Enclosure.Length
		}
		for _, a := range it.Attrs {
			switch a.Name {
			case "magneturl":
				r.Magnet = a.Value
			case "seeders":
				if n, err := strconv.Atoi(a.Value); err == nil {
					r.Seeders = max(n, 0)
				}
			case "peers": // seeders included
				if n, err := strconv.Atoi(a.Value); err == nil {
					peers = n
				}
			case "leechers":
				if n, err := strconv.Atoi(a.Value); err == nil && n >= 0 {
					r.Leechers = &n
				}
			case "grabs":
				r.Grabs, _ = strconv.Atoi(a.Value)
			case "category":
				if k := kindOf(a.Value); r.Kind == "" || r.Kind == "other" {
					r.Kind = cmp.Or(k, r.Kind)
				}
			case "size":
				if r.Size == 0 {
					r.Size, _ = strconv.ParseInt(a.Value, 10, 64)
				}
			}
		}
		if r.Leechers == nil && r.Seeders >= 0 && peers >= r.Seeders {
			n := peers - r.Seeders
			r.Leechers = &n
		}
		for _, candidate := range []string{r.Magnet, it.Link, it.GUID, it.Enclosure.URL} {
			if indexsearch.ValidMagnet(candidate) {
				r.Magnet = candidate
				break
			}
		}
		if !indexsearch.ValidMagnet(r.Magnet) {
			r.Magnet = ""
			for _, candidate := range []string{it.Enclosure.URL, it.Link} {
				if indexsearch.ValidTorrent(candidate) {
					r.Torrent = candidate
					break
				}
			}
		}
		if r.Magnet != "" || r.Torrent != "" {
			out = append(out, r)
		}
	}
	return out, len(f.Items), f.Response.Total, nil
}

// pageSize is the most the Torznab convention lets one answer hold.
const pageSize = 100

// page asks one indexer for a page. One that gives fewer at a time than asked, and
// says it has more, is asked again until the page is full.
func (s *searcher) page(ctx context.Context, addresses []string, ask indexsearch.Ask) (found []indexsearch.Result, more bool, from string, err error) {
	start, got := ask.Page*pageSize, 0
	for range 4 {
		params := url.Values{"t": {"search"}, "q": {ask.Query}, "limit": {strconv.Itoa(pageSize - got)}}
		if start+got > 0 {
			params.Set("offset", strconv.Itoa(start+got))
		}
		var body []byte
		if body, from, err = s.askFirst(ctx, addresses, params); err != nil {
			return found, false, from, err
		}
		rs, items, total, err := read(body, nameOf(from))
		if err != nil {
			return found, false, from, err
		}
		found = append(found, rs...)
		got += items
		more = items > 0 && (total > start+got || total == 0 && got >= pageSize)
		if !more || total == 0 || got >= pageSize {
			break
		}
	}
	return found, more, from, nil
}

// Query implements indexsearch.Provider: each indexer in turn answers for itself,
// at most four at a time, the limit of net.fetch.
func (s *searcher) Query(ctx context.Context, ask indexsearch.Ask) (indexsearch.Answer, error) {
	list := s.indexers()
	a := indexsearch.Answer{Results: []indexsearch.Result{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, ix := range list {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			found, more, from, err := s.page(ctx, ix, ask)
			mu.Lock()
			defer mu.Unlock()
			a.Results = append(a.Results, found...)
			a.More = a.More || more
			if err != nil {
				a.Failed = append(a.Failed, nameOf(from)+" ("+err.Error()+")")
			}
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	a.Results = slices.DeleteFunc(a.Results, func(r indexsearch.Result) bool {
		dup := seen[r.Magnet+r.Torrent]
		seen[r.Magnet+r.Torrent] = true
		return dup
	})
	sort.SliceStable(a.Results, func(i, j int) bool { return a.Results[i].Seeders > a.Results[j].Seeders })
	if len(a.Results) > indexsearch.MaxResults {
		a.Results = a.Results[:indexsearch.MaxResults]
	}
	return a, nil
}

// FetchTorrent implements indexsearch.Fetcher: the file of a result, which only
// the administrator's addresses can give.
func (s *searcher) FetchTorrent(ctx context.Context, address string) (indexsearch.File, error) {
	if !indexsearch.ValidTorrent(address) {
		return indexsearch.File{}, errors.New("adresse illisible")
	}
	r, err := s.fetch(ctx, "GET", address, nil, nil)
	if err != nil {
		return indexsearch.File{}, errors.New(nameOf(address) + " : " + err.Error())
	}
	if r.Status >= 300 && r.Status < 400 { // Jackett and Prowlarr: the file, or a magnet
		for k, v := range r.Headers {
			if !strings.EqualFold(k, "location") || len(v) == 0 {
				continue
			}
			if indexsearch.ValidMagnet(v[0]) {
				return indexsearch.File{Magnet: v[0]}, nil
			}
			here, err := url.Parse(address)
			if err != nil {
				break
			}
			next, err := here.Parse(v[0])
			if err != nil {
				break
			}
			if r, err = s.fetch(ctx, "GET", next.String(), nil, nil); err != nil {
				return indexsearch.File{}, errors.New(nameOf(address) + " : " + err.Error())
			}
			break
		}
	}
	if r.Status != 200 {
		return indexsearch.File{}, errors.New(nameOf(address) + " : réponse HTTP " + strconv.Itoa(r.Status))
	}
	if len(r.Body) == 0 || r.Body[0] != 'd' {
		return indexsearch.File{}, errors.New(nameOf(address) + " n’a pas donné de fichier .torrent (quota atteint ou clé refusée ?)")
	}
	return indexsearch.File{File: r.Body, Trackers: strings.Fields(s.settings("trackers"))}, nil
}

type module struct {
	kit.Base
	s *searcher
}

// Check asks each indexer for a search: what it can do is often told without a key.
func (m *module) Check(ctx context.Context) protocol.CheckResult {
	list := m.s.indexers()
	if len(list) == 0 {
		return protocol.CheckResult{State: protocol.CheckSetup, Message: "Aucun indexeur ajouté."}
	}
	for _, ix := range list {
		if _, from, err := m.s.askFirst(ctx, ix, url.Values{"t": {"search"}, "q": {"2024"}, "limit": {"1"}}); err != nil {
			// Setup: an indexer down says nothing of this module, and must not undo an update.
			return protocol.CheckResult{State: protocol.CheckSetup, Message: nameOf(from) + " : " + err.Error()}
		}
	}
	return protocol.CheckResult{State: protocol.CheckOK}
}

func main() {
	m := &module{}
	m.s = &searcher{fetch: m.Fetch, settings: m.Text}
	kit.Run(moduleID, version, m, func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		return indexsearch.Handle(ctx, m.s, method, params)
	})
}
