package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"protoflix/server/internal/transfer"
	"protoflix/server/modules/internal/kit"
)

const magnet = "magnet:?xt=urn:btih:0123456789ABCDEF0123456789ABCDEF01234567&dn=x"
const hash = "0123456789abcdef0123456789abcdef01234567"

func fetcher(srv *httptest.Server) kit.Fetcher {
	return func(ctx context.Context, method, url string, headers map[string][]string, body []byte) (kit.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(string(body)))
		if err != nil {
			return kit.Response{}, err
		}
		req.Header = headers
		resp, err := srv.Client().Do(req)
		if err != nil {
			return kit.Response{}, err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return kit.Response{Status: resp.StatusCode, Headers: resp.Header, Body: b}, nil
	}
}

func TestSessionAddAndFiles(t *testing.T) {
	logins, added := 0, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/auth/login" {
			logins++
			_ = r.ParseForm()
			if r.PostForm.Get("password") != "pw" {
				io.WriteString(w, "Fails.")
				return
			}
			w.Header().Set("Set-Cookie", "SID=abc; HttpOnly; path=/")
			io.WriteString(w, "Ok.")
			return
		}
		if !strings.Contains(r.Header.Get("Cookie"), "SID=abc") {
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/api/v2/torrents/add":
			_ = r.ParseForm()
			added = r.PostForm.Get("urls")
			io.WriteString(w, "Ok.")
		case "/api/v2/torrents/info":
			if r.URL.Query().Get("hashes") != hash {
				t.Errorf("hashes %q", r.URL.RawQuery)
			}
			io.WriteString(w, `[{"hash":"`+hash+`","name":"Film","total_size":30,"progress":1,"dlspeed":0,"num_seeds":2,"state":"uploading"}]`)
		case "/api/v2/torrents/files":
			io.WriteString(w, `[{"name":"Film/a.mkv","size":10,"priority":1,"progress":1},{"name":"Film/skipped.mkv","size":20,"priority":0,"progress":0}]`)
		}
	}))
	defer srv.Close()
	settings := map[string]string{"url": srv.URL + "/", "username": "me", "password": "pw"}
	c := &client{fetch: fetcher(srv), settings: func(k string) string { return settings[k] }}
	st, err := c.Add(context.Background(), magnet)
	if err != nil {
		t.Fatal(err)
	}
	if added != magnet || logins != 1 {
		t.Errorf("added %q, %d logins", added, logins)
	}
	if st.Ref != hash || !st.Done || st.Name != "Film" {
		t.Fatalf("%+v", st)
	}
	if len(st.Files) != 1 || st.Files[0].Path != "Film/a.mkv" {
		t.Errorf("files %+v", st.Files)
	}

	settings["password"] = "wrong"
	if err := c.login(context.Background()); transfer.CodeOf(err) != transfer.CodeRefused {
		t.Errorf("bad password: %v", err)
	}
}
