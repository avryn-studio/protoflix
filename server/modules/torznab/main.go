// Command torznab searches through Torznab indexers the administrator adds himself
// (ADR 0024), such as Jackett or Prowlarr. None is supplied or suggested: this program
// reaches only the addresses he sets, through the server.
package main

import (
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
		Attrs []struct {
			Name  string `xml:"name,attr"`
			Value string `xml:"value,attr"`
		} `xml:"attr"`
		Enclosure struct {
			URL    string `xml:"url,attr"`
			Length int64  `xml:"length,attr"`
		} `xml:"enclosure"`
	} `xml:"channel>item"`
}

type searcher struct {
	fetch    kit.Fetcher
	settings func(key string) string
}

// indexers are the addresses set by the administrator, in order.
func (s *searcher) indexers() []string { return strings.Fields(s.settings("indexers")) }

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
	if r.Status != 200 {
		return nil, errors.New("réponse HTTP " + strconv.Itoa(r.Status))
	}
	// A refusal comes with a 200, as a document of its own.
	var refusal struct {
		XMLName     xml.Name
		Description string `xml:"description,attr"`
	}
	if xml.Unmarshal(r.Body, &refusal) == nil && refusal.XMLName.Local == "error" {
		return nil, errors.New("refus : " + refusal.Description)
	}
	return r.Body, nil
}

// read turns a feed into results. What has no magnet is left out: nothing here
// fetches a file from an indexer.
func read(body []byte, source string) ([]indexsearch.Result, error) {
	var f feed
	if err := xml.Unmarshal(body, &f); err != nil {
		return nil, errors.New("réponse illisible")
	}
	var out []indexsearch.Result
	for _, it := range f.Items {
		r := indexsearch.Result{Title: it.Title, Size: it.Size, Source: source}
		if r.Size == 0 {
			r.Size = it.Enclosure.Length
		}
		for _, a := range it.Attrs {
			switch a.Name {
			case "magneturl":
				r.Magnet = a.Value
			case "seeders":
				r.Seeders, _ = strconv.Atoi(a.Value)
			case "size":
				if r.Size == 0 {
					r.Size, _ = strconv.ParseInt(a.Value, 10, 64)
				}
			}
		}
		for _, candidate := range []string{r.Magnet, it.Link, it.GUID, it.Enclosure.URL} {
			if indexsearch.ValidMagnet(candidate) {
				r.Magnet = candidate
				break
			}
		}
		if indexsearch.ValidMagnet(r.Magnet) {
			out = append(out, r)
		}
	}
	return out, nil
}

// Query implements indexsearch.Provider: each indexer in turn answers for itself,
// at most four at a time, the limit of net.fetch.
func (s *searcher) Query(ctx context.Context, query string) (indexsearch.Answer, error) {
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
			body, err := s.ask(ctx, ix, url.Values{"t": {"search"}, "q": {query}})
			var found []indexsearch.Result
			if err == nil {
				found, err = read(body, nameOf(ix))
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				a.Failed = append(a.Failed, nameOf(ix))
				return
			}
			a.Results = append(a.Results, found...)
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	a.Results = slices.DeleteFunc(a.Results, func(r indexsearch.Result) bool {
		dup := seen[r.Magnet]
		seen[r.Magnet] = true
		return dup
	})
	sort.SliceStable(a.Results, func(i, j int) bool { return a.Results[i].Seeders > a.Results[j].Seeders })
	if len(a.Results) > indexsearch.MaxResults {
		a.Results = a.Results[:indexsearch.MaxResults]
	}
	return a, nil
}

type module struct {
	kit.Base
	s *searcher
}

// Check asks each indexer what it can do, which any Torznab indexer answers.
func (m *module) Check(ctx context.Context) protocol.CheckResult {
	list := m.s.indexers()
	if len(list) == 0 {
		return protocol.CheckResult{State: protocol.CheckSetup, Message: "Aucun indexeur ajouté."}
	}
	for _, ix := range list {
		if _, err := m.s.ask(ctx, ix, url.Values{"t": {"caps"}}); err != nil {
			// Setup: an indexer down says nothing of this module, and must not undo an update.
			return protocol.CheckResult{State: protocol.CheckSetup, Message: nameOf(ix) + " : " + err.Error()}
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
