package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/subtitles"
	"protoflix/server/modules/internal/kit"
)

func TestSearchURL(t *testing.T) {
	movie := searchURL("https://h/api/v1", subtitles.Query{Kind: "movie", IMDbID: "tt0133093", TMDbID: "603", Languages: []string{"en", "fr"},
		MovieHash: "8E245D9679D31E12", Title: "The Matrix"})
	if movie != "https://h/api/v1/subtitles?imdb_id=133093&languages=en,fr&moviehash=8e245d9679d31e12" {
		t.Errorf("movie: %s", movie)
	}
	ep := searchURL("https://h/api/v1", subtitles.Query{Kind: "episode", ParentIMDbID: "tt0944947", Season: 1, Episode: 2, Languages: []string{"fr"}})
	if ep != "https://h/api/v1/subtitles?episode_number=2&languages=fr&parent_imdb_id=944947&season_number=1" {
		t.Errorf("episode: %s", ep)
	}
	byName := searchURL("https://h/api/v1", subtitles.Query{Kind: "movie", Title: "Un Film", Year: 2001, Languages: []string{"fr"}})
	if byName != "https://h/api/v1/subtitles?languages=fr&query=un+film&year=2001" {
		t.Errorf("by name: %s", byName)
	}
}

func TestLoginSearchFetch(t *testing.T) {
	var calls []string
	fetch := func(_ context.Context, method, raw string, h map[string][]string, body []byte) (kit.Response, error) {
		calls = append(calls, method+" "+raw)
		if h != nil && h["Api-Key"] != nil && h["Api-Key"][0] != "key" {
			t.Errorf("api key %v", h["Api-Key"])
		}
		switch {
		case strings.HasSuffix(raw, "/login"):
			var in map[string]string
			_ = json.Unmarshal(body, &in)
			if in["password"] != "pw" {
				return kit.Response{Status: 401, Body: []byte(`{"message":"bad"}`)}, nil
			}
			return kit.Response{Status: 200, Body: []byte(`{"token":"tok","base_url":"vip-api.opensubtitles.com"}`)}, nil
		case strings.Contains(raw, "/subtitles?"):
			if !strings.HasPrefix(raw, "https://vip-api.opensubtitles.com/") || h["Authorization"][0] != "Bearer tok" {
				t.Errorf("search %s %v", raw, h["Authorization"])
			}
			return kit.Response{Status: 200, Body: []byte(`{"data":[
				{"attributes":{"language":"fr","release":"R1","download_count":5,"moviehash_match":true,"files":[{"file_id":42}]}},
				{"attributes":{"language":"fr","release":"two cds","files":[{"file_id":1},{"file_id":2}]}}]}`)}, nil
		case strings.HasSuffix(raw, "/infos/user"):
			return kit.Response{Status: 200, Body: []byte(`{"data":{"allowed_downloads":20,"remaining_downloads":20}}`)}, nil
		case strings.HasSuffix(raw, "/download"):
			return kit.Response{Status: 200, Body: []byte(`{"link":"https://www.opensubtitles.com/download/x/subfile/a.srt","file_name":"a.srt",
				"remaining":19,"reset_time_utc":"2099-01-01T23:59:59.999Z"}`)}, nil
		case strings.HasPrefix(raw, "https://www.opensubtitles.com/download/"):
			return kit.Response{Status: 200, Body: []byte("1\n00:00:01,000 --> 00:00:02,000\nBonjour\n")}, nil
		}
		t.Errorf("unexpected %s", raw)
		return kit.Response{Status: 500}, nil
	}
	settings := map[string]string{"username": "me", "password": "pw"}
	c := &client{fetch: fetch, settings: func(k string) string { return settings[k] }, key: "key"}
	a, err := c.Search(context.Background(), subtitles.Query{Kind: "movie", IMDbID: "tt1", Languages: []string{"fr"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Results) != 1 || a.Results[0].ID != "42" || !a.Results[0].HashMatch || a.Credit == "" || a.Quota == nil || a.Quota.Remaining != 20 {
		t.Fatalf("%+v", a)
	}
	f, err := c.Fetch(context.Background(), "42")
	if err != nil || !strings.Contains(string(f.Data), "Bonjour") || f.Quota == nil || f.Quota.Remaining != 19 || f.Quota.ResetAt != "2099-01-01T23:59:59Z" {
		t.Fatalf("%+v %v", f, err)
	}
	logins := 0
	for _, call := range calls {
		if strings.HasSuffix(call, "/login") {
			logins++
		}
	}
	if logins != 1 {
		t.Errorf("%d logins", logins)
	}

	// Checking again with the same settings keeps the session.
	m := &module{c: c}
	if r := m.Check(context.Background()); r.State != "ok" || countLogins(calls) != 1 {
		t.Errorf("check: %+v, %d logins", r, countLogins(calls))
	}

	// A new password: a new session.
	settings["password"] = "wrong"
	if _, err := c.Search(context.Background(), subtitles.Query{Languages: []string{"fr"}}); err == nil || !strings.Contains(err.Error(), "refuse") {
		t.Errorf("bad password: %v", err)
	}
}

func countLogins(calls []string) int {
	n := 0
	for _, call := range calls {
		if strings.HasSuffix(call, "/login") {
			n++
		}
	}
	return n
}

// The free key: 5 requests a second per address, a few downloads a day.
func TestFreeTier(t *testing.T) {
	var at []time.Time
	status := []int{429, 200}
	fetch := func(_ context.Context, method, raw string, h map[string][]string, body []byte) (kit.Response, error) {
		at = append(at, time.Now())
		s := status[0]
		if len(status) > 1 {
			status = status[1:]
		}
		switch {
		case s == 429:
			return kit.Response{Status: 429, Headers: map[string][]string{"Ratelimit-Reset": {"1"}}}, nil
		case strings.HasSuffix(raw, "/download"):
			return kit.Response{Status: s, Body: []byte(`{"message":"You have downloaded your allowed 5 subtitles for 24h","remaining":0,
				"reset_time_utc":"2099-01-01T23:59:59.999Z"}`)}, nil
		}
		return kit.Response{Status: 200, Body: []byte(`{"data":[]}`)}, nil
	}
	c := &client{fetch: fetch, settings: func(string) string { return "" }, key: "key"}
	if _, err := c.Search(context.Background(), subtitles.Query{Languages: []string{"fr"}}); err != nil {
		t.Fatalf("after one 429: %v", err)
	}
	if len(at) != 2 || at[1].Sub(at[0]) < time.Second {
		t.Fatalf("waited %v over %d calls", at[len(at)-1].Sub(at[0]), len(at))
	}
	// Paced: never two requests closer than the gap.
	at = nil
	for range 3 {
		_, _ = c.Search(context.Background(), subtitles.Query{Languages: []string{"fr"}})
	}
	for i := 1; i < len(at); i++ {
		if d := at[i].Sub(at[i-1]); d < gap-10*time.Millisecond {
			t.Errorf("calls %v apart", d)
		}
	}
	// Twice too fast: given up, with words for it.
	status = []int{429, 429, 200}
	if _, err := c.Search(context.Background(), subtitles.Query{Languages: []string{"fr"}}); err == nil || !strings.Contains(err.Error(), "trop de demandes") {
		t.Errorf("twice 429: %v", err)
	}
	// The day's downloads spent.
	status = []int{406}
	_, err := c.Fetch(context.Background(), "42")
	var e *subtitles.Error
	if !errors.As(err, &e) || e.Code != subtitles.CodeRefused || !strings.Contains(e.Msg, "épuisés") || !strings.Contains(e.Msg, "compte") ||
		e.Reason != subtitles.ReasonQuota || e.Wait < time.Hour {
		t.Errorf("quota: %v", err)
	}
	if q := c.known(); q == nil || q.Remaining != 0 {
		t.Errorf("quota known: %+v", q)
	}
}
