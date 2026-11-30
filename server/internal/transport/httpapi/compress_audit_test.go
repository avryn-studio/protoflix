package httpapi

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The web and the listings go compressed; an answer that may hold a secret does not (audit V1, 13.4).
func TestListingsAreCompressedSecretsAreNot(t *testing.T) {
	body := strings.Repeat(`{"title":"Le Film","year":2020},`, 200)
	h := withCompression(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Accept-Encoding", "gzip, br")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := get("/api/v1/items?limit=200")
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal("a listing went raw")
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(zr)
	if string(got) != body || w.Body.Len() >= len(body) {
		t.Fatalf("%d bytes for %d", w.Body.Len(), len(body))
	}
	for _, p := range []string{"/api/v1/playback/sessions/x", "/api/v1/auth/login", "/api/v1/me", "/api/v1/music/youtube/link"} {
		if get(p).Header().Get("Content-Encoding") != "" {
			t.Errorf("%s compressed", p)
		}
	}
}
