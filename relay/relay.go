// Package main is the ProtoFlix push relay (ADR 0034).
//
// A self-hosted server cannot write to a phone through FCM or APNs: that takes
// the key of the project that publishes the app, which no server may hold. The
// relay holds it, and carries what servers send without being able to read it:
//
//   - a phone gives the relay its FCM token and gets an opaque handle back;
//   - it gives that handle, and a key of its own, to its ProtoFlix server;
//   - the server encrypts each notification with that key, signs the request
//     with its installation key, and sends it here; the first installation key
//     that writes to a handle is the only one that ever may;
//   - the relay hands the ciphertext to FCM; the phone decrypts it.
//
// The relay sees a handle, an installation's public key, a size and a time.
// It keeps the table handle → (token, platform, installation key) and counters,
// never a message. Standard library only.
package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Limits. A notification is a kind and a few parameters: 3 KiB of ciphertext is plenty.
const (
	maxPayload    = 3 << 10
	maxBody       = 8 << 10
	clockSkew     = 5 * time.Minute
	sendPerMinute = 60 // per installation
	toPerMinute   = 20 // per handle
	regPerMinute  = 30 // per address
	// Requests of any kind per address, counted before a signature is checked: checking costs, and
	// every valid one is remembered against replays (audit V1, 6.4).
	addrPerMinute = 600
	// maxSeen bounds the signatures remembered: beyond, sends wait for older ones to expire. Handles made
	// less than a day ago share half of it: whoever fills it with handles of their own does not stop the
	// phones already there (audit 2026-12).
	maxSeen    = 200_000
	newHandles = 24 * time.Hour
	// maxBuckets bounds the counters; expired ones go first.
	maxBuckets   = 100_000
	signedPrefix = "protoflix-relay-v1\n"
)

// Platform delivers a payload to a device token.
type Platform interface {
	// Send delivers payload to token. ErrGone means the token is dead: the handle is dropped.
	Send(ctx context.Context, token, payload string) error
}

// ErrGone: the platform says the token no longer exists (app removed, token rotated).
var ErrGone = errors.New("relay: token gone")

// Relay serves the two routes.
type Relay struct {
	store     *Store
	platforms map[string]Platform
	log       *slog.Logger
	now       func() time.Time

	mu       sync.Mutex
	buckets  map[string]*bucket
	seen     map[[32]byte]time.Time // signatures already used, against replays
	sweptAt  time.Time
	bucketAt time.Time
	maxSeen  int
}

// NewRelay returns a relay over store, delivering through platforms ("fcm", later "apns").
func NewRelay(store *Store, platforms map[string]Platform, log *slog.Logger) *Relay {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Relay{store: store, platforms: platforms, log: log, now: time.Now, buckets: map[string]*bucket{}, seen: map[[32]byte]time.Time{}, maxSeen: maxSeen}
}

// Handler routes /v1/handles, /v1/send and /healthz.
func (r *Relay) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/handles", r.register)
	mux.HandleFunc("POST /v1/send", r.send)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	return mux
}

type registerRequest struct {
	Platform string `json:"platform"`
	Token    string `json:"token"`
}

// register gives a device token its handle; the same token keeps the same handle.
func (r *Relay) register(w http.ResponseWriter, req *http.Request) {
	if !r.allow("any:"+clientIP(req), addrPerMinute) || !r.allow("addr:"+clientIP(req), regPerMinute) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	var in registerRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, maxBody)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	if _, ok := r.platforms[in.Platform]; !ok || len(in.Token) < 16 || len(in.Token) > 4096 {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	h, err := r.store.Register(in.Platform, in.Token, r.now())
	if errors.Is(err, ErrFull) {
		fail(w, http.StatusServiceUnavailable, "full")
		return
	}
	if err != nil {
		r.log.Error("relay: register", slog.Any("error", err))
		fail(w, http.StatusInternalServerError, "internal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"handle": h})
}

type sendRequest struct {
	Handle  string `json:"handle"`
	Payload string `json:"payload"` // base64 ciphertext, opaque here
}

// send checks who is writing, then hands the ciphertext to the platform.
func (r *Relay) send(w http.ResponseWriter, req *http.Request) {
	if !r.allow("any:"+clientIP(req), addrPerMinute) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, maxBody))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, "too_large")
		return
	}
	install, sig, ok := r.verify(req, body)
	if !ok {
		fail(w, http.StatusUnauthorized, "bad_signature")
		return
	}
	if !r.allow("install:"+base64.StdEncoding.EncodeToString(install), sendPerMinute) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	var in sendRequest
	if err := json.Unmarshal(body, &in); err != nil || in.Handle == "" {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	if raw, err := base64.StdEncoding.DecodeString(in.Payload); err != nil || len(raw) == 0 || len(raw) > maxPayload {
		fail(w, http.StatusBadRequest, "bad_payload")
		return
	}
	if !r.allow("handle:"+in.Handle, toPerMinute) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	target, err := r.store.Bind(in.Handle, install, parseSuccession(req.Header.Get("X-Protoflix-Succession")), r.now())
	switch {
	case errors.Is(err, ErrUnknown):
		fail(w, http.StatusGone, "gone")
		return
	case errors.Is(err, ErrNotYours):
		fail(w, http.StatusForbidden, "not_yours")
		return
	case err != nil:
		r.log.Error("relay: bind", slog.Any("error", err))
		fail(w, http.StatusInternalServerError, "internal")
		return
	}
	// Remembered only now: a signature for a handle that is not its writer's leaves nothing here.
	if !r.remember(sig, r.now().Sub(target.Created) < newHandles) {
		fail(w, http.StatusUnauthorized, "bad_signature")
		return
	}
	err = r.platforms[target.Platform].Send(req.Context(), target.Token, in.Payload)
	if errors.Is(err, ErrGone) {
		_ = r.store.Drop(in.Handle)
		fail(w, http.StatusGone, "gone")
		return
	}
	if err != nil {
		r.log.Warn("relay: delivery failed", slog.String("platform", target.Platform), slog.Any("error", err))
		fail(w, http.StatusBadGateway, "delivery_failed")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// verify checks the installation's signature over the time and the body, the
// time against the clock, and that this very signature was never used; remember keeps it.
func (r *Relay) verify(req *http.Request, body []byte) (install ed25519.PublicKey, seen [32]byte, ok bool) {
	key, err := base64.StdEncoding.DecodeString(req.Header.Get("X-Protoflix-Install"))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, seen, false
	}
	sig, err := base64.StdEncoding.DecodeString(req.Header.Get("X-Protoflix-Signature"))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return nil, seen, false
	}
	stamp := req.Header.Get("X-Protoflix-Time")
	secs, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil {
		return nil, seen, false
	}
	now := r.now()
	if d := now.Sub(time.Unix(secs, 0)); d > clockSkew || d < -clockSkew {
		return nil, seen, false
	}
	if !ed25519.Verify(key, SignedBytes(stamp, body), sig) {
		return nil, seen, false
	}
	h := sha256.Sum256(sig)
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, used := r.seen[h]; used {
		return nil, h, false
	}
	return key, h, true
}

// remember keeps a signature against replays: false when it was used meanwhile, or when there is no room.
func (r *Relay) remember(h [32]byte, fresh bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	if _, used := r.seen[h]; used {
		return false
	}
	// Swept at most every 30 s, not at each send under the lock every request takes (audit V1, 6.4).
	// Older than the skew cannot pass the clock check anyway.
	if now.Sub(r.sweptAt) > 30*time.Second {
		r.sweptAt = now
		for k, at := range r.seen {
			if now.Sub(at) > 2*clockSkew {
				delete(r.seen, k)
			}
		}
	}
	if len(r.seen) >= r.maxSeen || fresh && len(r.seen) >= r.maxSeen/2 {
		return false
	}
	r.seen[h] = now
	return true
}

// SignedBytes is what an installation signs: a fixed prefix, the time, the body.
func SignedBytes(stamp string, body []byte) []byte {
	return bytes.Join([][]byte{[]byte(signedPrefix + stamp + "\n"), body}, nil)
}

type bucket struct {
	start time.Time
	count int
}

// allow counts per minute under key.
func (r *Relay) allow(key string, perMinute int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	b := r.buckets[key]
	if b == nil || now.Sub(b.start) >= time.Minute {
		// Expired counters go, never the live ones: wiping them all would lift every limit at once.
		if b == nil && len(r.buckets) >= maxBuckets && now.Sub(r.bucketAt) > time.Second {
			r.bucketAt = now
			for k, o := range r.buckets {
				if now.Sub(o.start) >= time.Minute {
					delete(r.buckets, k)
				}
			}
		}
		if b == nil && len(r.buckets) >= maxBuckets {
			return false
		}
		b = &bucket{start: now}
		r.buckets[key] = b
	}
	b.count++
	return b.count <= perMinute
}

// clientIP is the caller's address. Behind the reverse proxy on this machine every request comes from
// 127.0.0.1: the proxy's X-Forwarded-For says who called it (Caddy sets it to the address it saw, and
// replaces whatever the caller sent). Trusted from the loopback only (audit V1, 6.4).
func clientIP(req *http.Request) string {
	host, _, err := net.SplitHostPort(req.RemoteAddr)
	if err != nil {
		host = req.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip != nil && ip.IsLoopback() {
		if fwd := req.Header.Values("X-Forwarded-For"); len(fwd) > 0 {
			last := fwd[len(fwd)-1]
			if i := strings.LastIndexByte(last, ','); i >= 0 {
				last = last[i+1:]
			}
			if p := net.ParseIP(strings.TrimSpace(last)); p != nil {
				ip = p
			}
		}
	}
	if ip == nil {
		return host
	}
	if ip.To4() == nil { // one machine gets a whole /64
		return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
	}
	return ip.String()
}

func newHandle() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"code": code})
}
