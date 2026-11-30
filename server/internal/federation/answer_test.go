package federation

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A refusal is signed over the request it answers, and only for a request
// its key really signed: someone on the way who saw B's request go by cannot
// get from A a refusal B would believe (security review, 2026-11-29, R1).
func TestRefusalBoundToTheRequest(t *testing.T) {
	_, aKey, _ := ed25519.GenerateKey(rand.Reader)
	a := New(nil, Options{Key: aKey})
	srv := httptest.NewServer(a.PeerHandler())
	defer srv.Close()
	aPub := aKey.Public().(ed25519.PublicKey)
	_, bKey, _ := ed25519.GenerateKey(rand.Reader)
	const path = "/api/v1/federation/peer/catalog?page=0"

	send := func(h http.Header) (*http.Response, []byte) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		req.Header = h
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp, body
	}

	// B's own request, on a link A does not know: the refusal is signed for it.
	bh := http.Header{}
	bound := Sign(bh, bKey, http.MethodGet, path, "lnk_unknown", nil, time.Now())
	resp, body := send(bh.Clone())
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if err := VerifyAnswer(resp.Header, aPub, bound, body); err != nil {
		t.Fatalf("B's own refusal: %v", err)
	}

	// Someone with B's nonce and a signature of nothing: refused unsigned.
	junk := bh.Clone()
	junk.Set(HeaderSignature, "AAAA"+bh.Get(HeaderSignature)[4:])
	resp, body = send(junk)
	if resp.Header.Get(HeaderSignature) != "" {
		t.Fatal("a request of no valid signature got a signed refusal")
	}
	if VerifyAnswer(resp.Header, aPub, bound, body) == nil {
		t.Fatal("B believes it")
	}

	// Someone signing with a key of their own and B's nonce: signed for their
	// request, which is not B's.
	_, eKey, _ := ed25519.GenerateKey(rand.Reader)
	eh := bh.Clone()
	eh.Set(HeaderKey, base64.RawURLEncoding.EncodeToString(eKey.Public().(ed25519.PublicKey)))
	eh.Set(HeaderSignature, base64.RawURLEncoding.EncodeToString(ed25519.Sign(eKey,
		requestMessage(http.MethodGet, path, "lnk_unknown", bh.Get(HeaderDate), bh.Get(HeaderNonce), nil))))
	resp, body = send(eh)
	if resp.Header.Get(HeaderSignature) == "" {
		t.Fatal("expected a refusal signed for the stranger's own request")
	}
	if VerifyAnswer(resp.Header, aPub, bound, body) == nil {
		t.Fatal("a refusal got with B's nonce is believed by B")
	}

	// B's clock off: told so, signed for its request.
	sh := http.Header{}
	stale := Sign(sh, bKey, http.MethodGet, path, "lnk_unknown", nil, time.Now().Add(-10*time.Minute))
	resp, body = send(sh)
	if resp.StatusCode != http.StatusUnauthorized || VerifyAnswer(resp.Header, aPub, stale, body) != nil {
		t.Fatalf("clock_skew not signed: %d %s", resp.StatusCode, body)
	}
}
