package federation

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

// Addresses of one IPv6 /64 are one sender; IPv4 ones each their own.
func TestLimitKey(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"203.0.113.9", "203.0.113.9"},
		{"::ffff:203.0.113.9", "203.0.113.9"},
		{"2001:db8:1:2:aaaa::1", "2001:db8:1:2::/64"},
		{"2001:db8:1:2:ffff:ffff:ffff:ffff", "2001:db8:1:2::/64"},
		{"fe80::1%eth0", "fe80::/64"},
	} {
		if got := limitKey(c.in); got != c.want {
			t.Errorf("%s: %s, want %s", c.in, got, c.want)
		}
	}
}

// A sender changing address in its /64 is stopped like one address; many
// senders at once share one bucket rather than make the others start again
// (security review, R4).
func TestPerAddressLimitIPv6AndOverflow(t *testing.T) {
	stopped := time.Now()
	h := perAddressLimit(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), func(r *http.Request) string { return r.Header.Get("X-Test") },
		func() time.Time { return stopped })
	send := func(addr string) int {
		r := httptest.NewRequest("GET", "/api/v1/federation/peer/catalog", nil)
		r.Header.Set("X-Test", addr)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	refused := 0
	for i := range perAddressBurst + 50 {
		if send("2001:db8:1:2::"+strconv.FormatInt(int64(i+1), 16)) == http.StatusTooManyRequests {
			refused++
		}
	}
	if refused == 0 {
		t.Fatal("a /64 changing address is never stopped")
	}
	// A known sender, then a flood of new ones: the known one keeps its bucket.
	send("198.51.100.4")
	for i := range maxFollowed + 2*perAddressBurst {
		send("10." + strconv.Itoa(i>>16&255) + "." + strconv.Itoa(i>>8&255) + "." + strconv.Itoa(i&255))
	}
	if send("198.51.100.4") == http.StatusTooManyRequests {
		t.Fatal("a sender already followed was made to start again, or refused")
	}
	if send("192.0.2.200") != http.StatusTooManyRequests {
		t.Fatal("past maxFollowed, a new sender is not in the shared bucket")
	}
}

// One link filling its share of the nonce cache leaves the others' requests
// accepted (security review, R5).
func TestNonceSharePerLink(t *testing.T) {
	c := NewNonceCache(100).PerOwner(10)
	now := time.Now()
	for i := range 10 {
		if !c.UseFor("busy", strconv.Itoa(i), now) {
			t.Fatalf("nonce %d of the busy link refused", i)
		}
	}
	if c.UseFor("busy", "more", now) {
		t.Fatal("the busy link went past its share")
	}
	if !c.UseFor("quiet", "0", now) {
		t.Fatal("another link is refused")
	}
	if c.UseFor("quiet", "0", now) {
		t.Fatal("a replay is accepted")
	}
	// A new window: the busy link has its share again, old nonces still known.
	later := now.Add(2*ClockSkew + time.Second)
	if c.UseFor("busy", "0", later) || !c.UseFor("busy", "new", later) {
		t.Fatal("window turn")
	}
}
