package megadebrid

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"protoflix/server/internal/debrid"
	"protoflix/server/internal/platform/outbound"
)

func fake(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	web := outbound.New(outbound.Options{Hosts: []string{host}, AllowPrivate: true, AllowHTTP: true})
	c := New(func(ctx context.Context, rawURL string, form url.Values) (int, []byte, error) {
		var r outbound.Response
		var err error
		if form == nil {
			r, err = web.Get(ctx, rawURL, nil)
		} else {
			r, err = web.PostForm(ctx, rawURL, form)
		}
		return r.Status, r.Body, err
	})
	c.Base = srv.URL + "/api.php"
	return c
}

func TestConnectAndUnlock(t *testing.T) {
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("action") {
		case "connectUser":
			if r.URL.Query().Get("password") != "pw" {
				w.Write([]byte(`{"response_code":"UNKNOWN_USER","response_text":"Bad login or password"}`))
				return
			}
			w.Write([]byte(`{"response_code":"ok","response_text":"User logged","token":"tok","vip_end":"4102444800","email":"a@b.c"}`))
		case "getLink":
			r.ParseForm()
			if r.URL.Query().Get("token") != "tok" {
				w.Write([]byte(`{"response_code":"TOKEN_ERROR","response_text":"Token error, please log-in"}`))
				return
			}
			w.Write([]byte(`{"response_code":"ok","debridLink":"\"https://dl.example/f.mkv\""}`))
		case "uploadTorrent":
			w.Write([]byte(`{"response_code":"ok","newTorrent":{"name":"Film","size":"1000","hash":"abc"}}`))
		case "getTorrent":
			w.Write([]byte(`{"response_code":"ok","status":{"name":"Film","size":1000,"progress":"42","speed":"10","peers":3,"ub_link":""}}`))
		}
	})
	ctx := context.Background()
	if _, _, err := c.Connect(ctx, "me", "bad"); debrid.CodeOf(err) != debrid.CodeBadCredentials {
		t.Fatalf("bad password: %v", err)
	}
	tok, acc, err := c.Connect(ctx, "me", "pw")
	if err != nil || tok != "tok" || acc.PremiumUntil == nil || acc.Name != "me" {
		t.Fatalf("connect: %q %+v %v", tok, acc, err)
	}
	if l, err := c.Unlock(ctx, "tok", "https://1fichier.com/?x"); err != nil || l != "https://dl.example/f.mkv" {
		t.Fatalf("unlock: %q %v", l, err)
	}
	if _, err := c.Unlock(ctx, "old", "https://1fichier.com/?x"); debrid.CodeOf(err) != debrid.CodeTokenExpired {
		t.Fatalf("expired token: %v", err)
	}
	ref, tr, err := c.SubmitMagnet(ctx, "tok", "magnet:?xt=urn:btih:abc")
	if err != nil || ref != "abc" || tr.Size != 1000 {
		t.Fatalf("submit: %q %+v %v", ref, tr, err)
	}
	st, err := c.Torrent(ctx, "tok", "abc")
	if err != nil || st.Ratio != 0.42 || st.Peers != 3 || st.Link != "" {
		t.Fatalf("torrent: %+v %v", st, err)
	}
}

func TestPasswordNeverInErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		conn.Close() // the connection drops: a transport error
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	web := outbound.New(outbound.Options{Hosts: []string{host}, AllowPrivate: true, AllowHTTP: true})
	c := New(func(ctx context.Context, rawURL string, _ url.Values) (int, []byte, error) {
		r, err := web.Get(ctx, rawURL, nil)
		return r.Status, r.Body, err
	})
	c.Base = srv.URL + "/api.php"
	_, _, err := c.Connect(context.Background(), "me", "s3cr3t-PW")
	if err == nil || strings.Contains(err.Error(), "s3cr3t") {
		t.Fatalf("error leaks the password or is missing: %v", err)
	}
}

// The answer's shape, as Mega-Debrid gave it on 2026-11-10 (cut down).
func TestHostersListsTheDomains(t *testing.T) {
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.php" { // the quotas' page (quotas_test.go)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("action") != "getHostersList" {
			t.Errorf("action %q", r.URL.Query().Get("action"))
		}
		w.Write([]byte(`{"response_code":"ok","hosters":[
			{"name":"turbobit","url":"Turbobit","img":"x","domains":["turbobit.net","trbt.cc","turb.to"],"status":"up","regexps":["#x#"],"type":"hoster"},
			{"name":"acast","domains":["acast.com"],"status":"up","type":"stream"},
			{"name":"rapidgator","url":"Rapidgator","domains":["rapidgator.net"],"status":"down","type":"hoster"},
			{"name":"unfichier","url":"1Fichier","domains":["1fichier.com"],"status":"Maintenance","type":"hoster"},
			{"name":"older","domains":["older.example"]}]}`))
	})
	hs, err := c.Hosters(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(hs) != 4 || hs[0].Name != "Turbobit" || len(hs[0].Domains) != 3 || hs[0].Domains[1] != "trbt.cc" || hs[0].Down {
		t.Fatalf("%+v", hs)
	}
	// Any state but "up" is a host Mega-Debrid does not serve now; none at all
	// (an older answer) is one it does. The name shown is its "url" field.
	if !hs[1].Down || !hs[2].Down || hs[2].Name != "1Fichier" || hs[3].Down || hs[3].Name != "older" {
		t.Fatalf("%+v", hs)
	}
}

// "No server available" is Mega-Debrid busy for a host it lists as up
// (2026-12-11, dailyuploads): tried again later, not refused for good.
func TestNoServerIsRetried(t *testing.T) {
	for text, want := range map[string]string{
		"No server available for this hoster. Please try again later.": debrid.CodeUnavailable,
		"Aucun serveur disponible pour cet hébergeur.":                 debrid.CodeUnavailable,
		"Lien invalide": debrid.CodeRefused,
	} {
		err := refusal(answer{Code: "UNAVAILABLE", Text: text})
		if got := debrid.CodeOf(err); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
}

func TestTorrentFileIsSentInBase64(t *testing.T) {
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.URL.Query().Get("action") != "uploadTorrent" || r.PostForm.Get("file") != "ZDQ6aW5mb2RlZQ==" || r.PostForm.Has("magnet") {
			t.Errorf("%s %v", r.URL.Query().Get("action"), r.PostForm)
		}
		w.Write([]byte(`{"response_code":"ok","newTorrent":{"name":"Film","size":"1000","hash":"abc"}}`))
	})
	ref, st, err := c.SubmitTorrentFile(context.Background(), "tok", []byte("d4:infodee"))
	if err != nil || ref != "abc" || st.Name != "Film" {
		t.Fatalf("%q %+v %v", ref, st, err)
	}
}
