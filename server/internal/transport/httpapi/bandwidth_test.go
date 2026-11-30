package httpapi

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"protoflix/server/internal/identity"
)

func TestBandwidthTestSendsWhatIsAsked(t *testing.T) {
	a := &playbackAPI{}
	call := func(q string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.handleBandwidthTest(w, httptest.NewRequest(http.MethodGet, "/api/v1/playback/bandwidth-test"+q, nil), identity.Principal{})
		return w
	}
	for q, n := range map[string]int{"": defaultBandwidthBytes, "?bytes=1024": 1024, "?bytes=3000000": 3000000, "?bytes=33554432": maxBandwidthBytes} {
		w := call(q)
		if w.Code != http.StatusOK || w.Body.Len() != n || w.Header().Get("Content-Length") != strconv.Itoa(n) || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%q: %d, %d bytes, %v", q, w.Code, w.Body.Len(), w.Header())
		}
	}
	// Not compressible, or a proxy would flatter the link.
	body := call("?bytes=2097152").Body.Bytes()
	if bytes.Equal(body[:1024], body[1024:2048]) {
		t.Error("the bytes repeat")
	}
	for _, q := range []string{"?bytes=0", "?bytes=-1", "?bytes=x", "?bytes=33554433", "?bytes=1023"} {
		if w := call(q); w.Code != http.StatusBadRequest {
			t.Errorf("%q: %d", q, w.Code)
		}
	}
}
