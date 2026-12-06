package federation

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Where a linked server never is: this machine (unless allowed), link-local
// (a cloud's metadata), and no redirect is followed.
func TestAddressGuards(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	s := New(nil, Options{Key: key})
	for _, a := range []string{"http://169.254.169.254/latest", "https://[fe80::1]:8097", "http://127.0.0.1:2375", "http://localhost:8097", "http://0.0.0.0:80"} {
		if err := s.checkAddress(context.Background(), a); !errors.Is(err, ErrForbiddenAddress) {
			t.Errorf("%s: %v", a, err)
		}
	}
	if err := s.checkAddress(context.Background(), "http://192.168.1.20:8097"); err != nil {
		t.Errorf("a home address: %v", err)
	}
	allowed := New(nil, Options{Key: key, AllowLoopback: true})
	if err := allowed.checkAddress(context.Background(), "http://127.0.0.1:8097"); err != nil {
		t.Errorf("this machine, allowed: %v", err)
	}

	// Dialled anyway (a name resolved elsewhere when checked): refused there too.
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer target.Close()
	if _, err := s.o.HTTP.Get(target.URL); err == nil {
		t.Fatal("this machine dialled without being allowed")
	}

	// A redirect is not followed: the signed request, its method and body
	// stay where they were sent.
	hit := false
	inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hit = true }))
	defer inside.Close()
	out := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, inside.URL+"/admin", http.StatusTemporaryRedirect)
	}))
	defer out.Close()
	resp, err := allowed.o.HTTP.Post(out.URL, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if hit || resp.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("redirect followed: %d, reached %v", resp.StatusCode, hit)
	}
}

// A stranger sending fast is stopped before any signature is checked; others
// are not.
func TestPerAddressLimit(t *testing.T) {
	served := 0
	stopped := time.Now()
	h := perAddressLimit(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { served++ }), func(r *http.Request) string { return r.Header.Get("X-Test") },
		func() time.Time { return stopped })
	refused := 0
	for range perAddressBurst + 50 {
		r := httptest.NewRequest("GET", "/api/v1/federation/peer/catalog", nil)
		r.Header.Set("X-Test", "203.0.113.9")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code == http.StatusTooManyRequests {
			refused++
		}
	}
	if refused == 0 || served > perAddressBurst+5 {
		t.Fatalf("served %d, refused %d", served, refused)
	}
	r := httptest.NewRequest("GET", "/api/v1/federation/peer/catalog", nil)
	r.Header.Set("X-Test", "198.51.100.4")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code == http.StatusTooManyRequests {
		t.Fatal("another address is refused too")
	}
}
