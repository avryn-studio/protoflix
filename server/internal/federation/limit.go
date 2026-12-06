package federation

import (
	"net/http"
	"net/netip"
	"sync"
	"time"
)

// What one address may send to the routes of linked servers before any
// signature is checked (ADR 0050): checking costs, and a stranger has no link
// to be bounded by. A linked server stays far below (60 requests a second per
// link, segments included); many links behind one address share it.
const (
	perAddressRate  = 200 // requests a second
	perAddressBurst = 400
	// maxFollowed: addresses followed at once. Past it, those that have
	// filled up again are forgotten (they are as new); if none has, the new
	// ones share one bucket, and those already followed keep theirs.
	maxFollowed = 10_000
)

// overflowKey is the bucket the new addresses share while maxFollowed are busy.
const overflowKey = "*"

// limitKey is what one sender is counted by: its IPv4 address, or the /64 of
// its IPv6 one (a home or a server gets a whole /64, and changes address in it
// at will).
func limitKey(addr string) string {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return addr
	}
	ip = ip.Unmap()
	if ip.Is4() {
		return ip.String()
	}
	p, err := ip.WithZone("").Prefix(64)
	if err != nil {
		return addr
	}
	return p.String()
}

type addrBucket struct {
	tokens float64
	at     time.Time
}

// PerAddressLimit bounds what each address sends to h; key names the address
// a request comes from (the client's, behind a trusted proxy). Requests that
// come through a connection a linked server opened (key "") are not counted.
func PerAddressLimit(h http.Handler, key func(*http.Request) string) http.Handler {
	return perAddressLimit(h, key, time.Now)
}

// perAddressLimit is PerAddressLimit on a given clock (tests: a stopped one,
// so that a slow run, under the race detector, does not refill the buckets).
func perAddressLimit(h http.Handler, key func(*http.Request) string, clock func() time.Time) http.Handler {
	var mu sync.Mutex
	buckets := map[string]*addrBucket{}
	var swept time.Time
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := key(r)
		if k != "" {
			now := clock()
			mu.Lock()
			k = limitKey(k)
			b := buckets[k]
			if b == nil {
				if len(buckets) >= maxFollowed && now.Sub(swept) >= time.Second {
					swept = now
					for kk, bb := range buckets {
						if now.Sub(bb.at).Seconds()*perAddressRate >= perAddressBurst {
							delete(buckets, kk)
						}
					}
				}
				if len(buckets) >= maxFollowed {
					k = overflowKey
					b = buckets[k]
				}
				if b == nil {
					b = &addrBucket{tokens: perAddressBurst, at: now}
					buckets[k] = b
				}
			}
			b.tokens = min(perAddressBurst, b.tokens+now.Sub(b.at).Seconds()*perAddressRate)
			b.at = now
			ok := b.tokens >= 1
			if ok {
				b.tokens--
			}
			mu.Unlock()
			if !ok {
				w.Header().Set("Retry-After", "1")
				writePeerError(w, ErrRateLimited)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}
