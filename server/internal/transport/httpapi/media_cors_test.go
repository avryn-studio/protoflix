package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The Cast receiver (a web page of Google's) reads the tokened media addresses with
// fetch: every answer says any origin may read it, a refusal too, and a preflight
// for a Range is answered without reaching the handler.
func TestMediaAddressesAreReadableFromTheCastReceiver(t *testing.T) {
	mux := http.NewServeMux()
	reached := 0
	mux.HandleFunc("GET /api/v1/media/s/{playbackToken}/hls/{name}", mediaCORS(func(w http.ResponseWriter, _ *http.Request) {
		reached++
		w.WriteHeader(http.StatusForbidden)
	}))
	mux.HandleFunc("OPTIONS /api/v1/media/s/{playbackToken}/hls/{name}", mediaPreflight)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/v1/media/s/tok/hls/main.m3u8", nil)
	r.Header.Set("Origin", "https://www.gstatic.com")
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden || w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("GET: %d, allow-origin %q", w.Code, w.Header().Get("Access-Control-Allow-Origin"))
	}
	if w.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatal("credentials must never be allowed")
	}

	w = httptest.NewRecorder()
	r = httptest.NewRequest("OPTIONS", "/api/v1/media/s/tok/hls/seg-3.m4s", nil)
	r.Header.Set("Origin", "https://www.gstatic.com")
	r.Header.Set("Access-Control-Request-Method", "GET")
	r.Header.Set("Access-Control-Request-Headers", "range")
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Headers") != "Range" || reached != 1 {
		t.Fatalf("preflight: %d %v, handler reached %d", w.Code, w.Header(), reached)
	}
}
