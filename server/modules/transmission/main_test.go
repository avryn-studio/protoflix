package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"protoflix/server/internal/transfer"
	"protoflix/server/modules/internal/kit"
)

const magnet = "magnet:?xt=urn:btih:0123456789ABCDEF0123456789ABCDEF01234567"
const hash = "0123456789abcdef0123456789abcdef01234567"

func TestSessionAddAndFiles(t *testing.T) {
	methods := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(sessionHeader) != "s1" {
			w.Header().Set(sessionHeader, "s1")
			w.WriteHeader(http.StatusConflict)
			return
		}
		if u, p, _ := r.BasicAuth(); u != "me" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var q struct {
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&q)
		methods = append(methods, q.Method)
		switch q.Method {
		case "torrent-add":
			io.WriteString(w, `{"result":"success","arguments":{"torrent-duplicate":{"hashString":"`+hash+`"}}}`)
		case "torrent-get":
			io.WriteString(w, `{"result":"success","arguments":{"torrents":[{"name":"Film","sizeWhenDone":10,"percentDone":1,"leftUntilDone":0,
				"metadataPercentComplete":1,"files":[{"name":"Film/a.mkv","length":10,"bytesCompleted":10},{"name":"Film/skip.mkv","length":9,"bytesCompleted":0}]}]}}`)
		}
	}))
	defer srv.Close()
	fetch := func(ctx context.Context, method, url string, headers map[string][]string, body []byte) (kit.Response, error) {
		req, _ := http.NewRequestWithContext(ctx, method, url, strings.NewReader(string(body)))
		req.Header = headers
		resp, err := srv.Client().Do(req)
		if err != nil {
			return kit.Response{}, err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return kit.Response{Status: resp.StatusCode, Headers: resp.Header, Body: b}, nil
	}
	settings := map[string]string{"url": srv.URL, "username": "me", "password": "pw"}
	c := &client{fetch: fetch, settings: func(k string) string { return settings[k] }}
	st, err := c.Add(context.Background(), magnet)
	if err != nil {
		t.Fatal(err)
	}
	if st.Ref != hash || !st.Done || len(st.Files) != 1 || st.Files[0].Path != "Film/a.mkv" {
		t.Fatalf("%+v", st)
	}
	if strings.Join(methods, ",") != "torrent-add,torrent-get" {
		t.Errorf("methods %v", methods)
	}
	settings["password"] = "wrong"
	if _, err := c.Status(context.Background(), hash); transfer.CodeOf(err) != transfer.CodeRefused {
		t.Errorf("bad password: %v", err)
	}
}
