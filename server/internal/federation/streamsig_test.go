package federation

import (
	"crypto/ed25519"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A stream's answer is signed for its request, status and range (audit V1,
// 6.1): another key, another request, or the range changed on the way, and
// it is not the linked server's.
func TestStreamAnswersAreSigned(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	serve := func(k ed25519.PrivateKey) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sw := &signingWriter{ResponseWriter: w, key: k, request: answerTo(r.Header)}
			http.ServeContent(sw, r, "", time.Time{}, strings.NewReader("the bytes of a film"))
		}))
	}
	get := func(srv *httptest.Server, rng string) (*http.Response, string) {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/f", nil)
		nonce := Sign(req.Header, other, http.MethodGet, "/f", "link", nil, time.Now())
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp, nonce
	}
	good := serve(key)
	defer good.Close()
	for _, rng := range []string{"", "bytes=4-8"} {
		resp, nonce := get(good, rng)
		if err := VerifyStream(resp, pub, nonce); err != nil {
			t.Fatalf("range %q: %v", rng, err)
		}
		if VerifyStream(resp, pub, nonce+"x") == nil {
			t.Fatal("the answer to another request taken")
		}
		resp.Header.Set("Content-Range", "bytes 0-4/19")
		if VerifyStream(resp, pub, nonce) == nil {
			t.Fatal("a range changed on the way taken")
		}
	}
	impostor := serve(other)
	defer impostor.Close()
	if resp, nonce := get(impostor, ""); VerifyStream(resp, pub, nonce) == nil {
		t.Fatal("an answer signed by another key taken")
	}
	unsigned := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) }))
	defer unsigned.Close()
	if resp, nonce := get(unsigned, ""); VerifyStream(resp, pub, nonce) == nil {
		t.Fatal("an unsigned answer taken")
	}
}
