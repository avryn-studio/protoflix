package federation

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
	"unicode"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// maxAnswer bounds what is read of a JSON answer from another server (a
// catalogue of a large library included).
const maxAnswer = 16 << 20

// problem is the error body of the API.
type problem struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

var peerCodes = map[string]*Error{
	"not_shared": ErrNotShared, "federation_copy_denied": ErrCopyDenied, "federation_play_denied": ErrPlayDenied,
	"link_suspended": ErrSuspended, "peer_unknown": ErrPeerUnknown, "too_many_streams": ErrTooManyRuns,
	"clock_skew": ErrClock, "replayed": ErrReplay,
	"rate_limited": ErrRateLimited, "invite_unusable": ErrInviteUsed, "transcode_not_allowed": ErrNoTranscode,
	"catalog_changed": ErrCatalogChanged,
}

// checkAddress applies the transport rule: HTTPS, or plain HTTP to a local
// address only (ADR 0050, section 8).
func (s *Service) checkAddress(ctx context.Context, addr string) error {
	u, err := url.Parse(addr)
	if err != nil {
		return ErrUnreachable
	}
	host := u.Hostname()
	ips := []netip.Addr{}
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = append(ips, ip)
	} else {
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		found, err := net.DefaultResolver.LookupNetIP(rctx, "ip", host)
		if err != nil || len(found) == 0 {
			return ErrUnreachable
		}
		ips = found
	}
	for _, ip := range ips {
		if forbiddenIP(ip, s.o.AllowLoopback) {
			return ErrForbiddenAddress
		}
	}
	if u.Scheme == "https" || u.Scheme == "https+pin" || s.o.AllowPlainHTTP {
		return nil
	}
	for _, ip := range ips {
		if !isLocalIP(ip.Unmap(), s.o.LocalNetworks) {
			return ErrInsecure
		}
	}
	return nil
}

// Accept takes an invitation code from another server: this server's side of
// the handshake (ADR 0050, section 1). origin is the address the account
// reaches this server at, given to the other one when no public address is set.
func (s *Service) Accept(ctx context.Context, p identity.Principal, codeText, label, origin string) (Link, error) {
	if err := mustAdmin(p); err != nil {
		return Link{}, err
	}
	c, err := ParseCode(codeText)
	if errors.Is(err, ErrOldCode) {
		return Link{}, ErrOutdated
	}
	if err != nil {
		return Link{}, newErr(http.StatusUnprocessableEntity, "bad_invitation_code", "This is not an invitation code of ProtoFlix")
	}
	if bytes.Equal(c.KeyHash, KeyHash(s.pub)) {
		return Link{}, ErrSelf
	}
	inviteID, err := id.FromBytes(c.Invite)
	if err != nil {
		return Link{}, newErr(http.StatusUnprocessableEntity, "bad_invitation_code", "This is not an invitation code of ProtoFlix")
	}
	invite := id.Encode(id.LinkInvite, inviteID)
	label = strings.TrimSpace(label)
	if len([]rune(label)) > maxLabel {
		return Link{}, ErrInvalid("label: at most 80 characters")
	}
	now := s.now()
	l := Link{ID: id.New(), AccountID: p.AccountID, PeerName: "ProtoFlix",
		Label: label, State: StateActive, MaxStreams: 2, Transcode: true, CreatedAt: now}
	for _, a := range c.Addresses {
		if ca, err := CleanAddress(a); err == nil {
			l.Addresses = append(l.Addresses, ca)
		}
	}
	mine := s.ownAddresses(ctx, origin, nil)
	h := secretHash(c.Secret)
	meetKey, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return Link{}, err
	}
	hs := Handshake{MeetKey: meetKey.PublicKey().Bytes(), Version: ProtocolVersion, Invite: invite, Proof: InviteProof(h, s.pub, id.Encode(id.Link, l.ID), invite), Key: s.pub, Link: id.Encode(id.Link, l.ID),
		Name: s.name(ctx), Account: s.o.Accounts.DisplayName(ctx, p.AccountID), Addresses: mine}
	body, _ := json.Marshal(hs)
	var ans HandshakeAnswer
	// The key comes in the answer: it must be the one of the code, and have
	// signed the answer.
	pin := func(h http.Header, nonce string, data []byte) error {
		var key []byte
		var a HandshakeAnswer
		if json.Unmarshal(data, &a) == nil && len(a.Key) > 0 {
			key = a.Key
		} else {
			key, _ = base64.RawURLEncoding.DecodeString(h.Get(HeaderKey)) // a refusal carries it there
		}
		if len(key) != ed25519.PublicKeySize || !bytes.Equal(KeyHash(key), c.KeyHash) {
			return ErrBadSignature
		}
		return VerifyAnswer(h, ed25519.PublicKey(key), nonce, data)
	}
	// The inviter's own HTTPS shows the key whose hash the code carries.
	_, err = s.send(withPin(ctx, nil, c.KeyHash), l, http.MethodPost, "/api/v1/federation/peer/handshake", invite, body, &ans, pin)
	if err != nil && (errors.Is(err, ErrUnreachable) || errors.Is(err, ErrForbiddenAddress)) {
		// No address answers: through the meeting point, when it is on here
		// (and over there). The code's key hash pins the inviter's key.
		key, perr := s.punch.awaitInvite(ctx, c.KeyHash, h)
		switch {
		case perr == nil:
			via := l
			via.PeerKey, via.Addresses = key, nil
			// The way handed over may be one of two that met, closed a moment
			// later for the other, which both servers keep: asked again on it.
			for try := 0; ; try++ {
				_, err = s.send(ctx, via, http.MethodPost, "/api/v1/federation/peer/handshake", invite, body, &ans, pin)
				if err == nil || !errors.Is(err, ErrUnreachable) || try == 2 || ctx.Err() != nil {
					break
				}
				time.Sleep(300 * time.Millisecond)
			}
		case errors.Is(perr, ErrPunchFailed):
			err = ErrPunchFailed
		}
	}
	if err != nil {
		// Only addresses of its own network, or of its own machine (a server
		// in Docker knows no other, 2026-11-28): the answer is to turn it round.
		if (errors.Is(err, ErrUnreachable) || errors.Is(err, ErrForbiddenAddress)) && onlyLocal(c.Addresses) {
			return Link{}, ErrLocalOnly
		}
		return Link{}, err
	}
	l.PeerKey = ed25519.PublicKey(ans.Key)
	shared, err := meetShared(meetKey, ans.MeetKey)
	if err != nil {
		return Link{}, ErrOutdated // a server of before M1: no key of the handshake
	}
	l.MeetSeed = LinkSeed(h, shared)
	peerLink, err := id.Decode(id.Link, ans.Link)
	if err != nil {
		return Link{}, ErrPeerRefused
	}
	l.PeerLinkID, l.PeerAccount = peerLink, clip(ans.Account, 64, "")
	if n := clip(ans.Name, maxLabel, ""); n != "" {
		l.PeerName = n
	}
	if err := s.store.CreateLink(ctx, l); err != nil {
		return Link{}, err
	}
	s.tunnelsNow()
	s.audit(ctx, p, "federation.link_accepted", map[string]any{"link": id.Encode(id.Link, l.ID), "peer": Fingerprint(l.PeerKey)})
	go s.syncNow(l.ID)
	return l, nil
}

// clip bounds what another server sends to n runes, def when nothing is left.
// It is shown on one line: control characters become
// spaces, the marks that turn text around (bidi overrides) go, and runs of
// spaces are one (V2, administration: names of peers cleaned).
func clip(s string, n int, def string) string {
	s = strings.Join(strings.Fields(strings.Map(oneLine, strings.ToValidUTF8(s, ""))), " ")
	if s == "" {
		return def
	}
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// oneLine is clip's rune filter.
func oneLine(r rune) rune {
	switch {
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0x200E, r == 0x200F, r == 0x061C:
		return -1
	case unicode.IsControl(r):
		return ' '
	}
	return r
}

// call sends a signed request on a link and decodes its signed JSON answer.
func (s *Service) call(ctx context.Context, l Link, method, path string, body []byte, out any) ([]byte, error) {
	return s.send(ctx, l, method, path, id.Encode(id.Link, l.PeerLinkID), body, out, func(h http.Header, nonce string, data []byte) error {
		return VerifyAnswer(h, l.PeerKey, nonce, data)
	})
}

// send tries the link's addresses in turn: the first that answers serves.
func (s *Service) send(ctx context.Context, l Link, method, path, linkHeader string, body []byte, out any,
	verify func(h http.Header, nonce string, data []byte) error) ([]byte, error) {
	ctx = withPin(ctx, l.PeerKey, nil)
	var lastErr error = ErrUnreachable
	for _, rt := range s.routes(l) {
		addr := rt.base
		if err := rt.check(ctx, s); err != nil {
			lastErr = err
			continue
		}
		tctx, u := target(ctx, addr)
		req, err := http.NewRequestWithContext(tctx, method, u+path, bytes.NewReader(body))
		if err != nil {
			continue
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Accept", "application/json")
		nonce := Sign(req.Header, s.key, method, path, linkHeader, body, s.o.Now())
		s.addSuccession(req.Header)
		resp, err := rt.client.Do(req)
		if err != nil {
			rt.failed(s, l)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = ErrUnreachable
			continue
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
		resp.Body.Close()
		if err != nil || len(data) > maxAnswer {
			lastErr = ErrUnreachable
			continue
		}
		if resp.StatusCode >= 300 {
			// Believed only signed by the server of the link: anyone else on
			// the way, or at an address that is no longer its, is not it.
			if verify(resp.Header, nonce, data) != nil {
				lastErr = ErrUnreachable
				continue
			}
			return nil, s.peerError(ctx, l, resp.StatusCode, data)
		}
		if err := verify(resp.Header, nonce, data); err != nil {
			// Not the server of the code, or something on the way changed it.
			// Said as for an address that does not answer: a pasted code must
			// not tell whether something listens at an address of the home
			// network, and the invitation goes on through the meeting point
			// (audit V1, 6.1).
			s.log.WarnContext(ctx, "federation: answer not signed by the linked server", slog.String("peer", Fingerprint(l.PeerKey)), slog.String("address", addr))
			lastErr = ErrUnreachable
			continue
		}
		rt.worked(s, l)
		if out != nil && len(data) > 0 {
			if err := json.Unmarshal(data, out); err != nil {
				return nil, ErrPeerRefused
			}
		}
		return data, nil
	}
	return nil, lastErr
}

// read is a signed GET with If-None-Match: the answer's ETag, or "" when the
// other server said nothing changed (out untouched).
func (s *Service) read(ctx context.Context, l Link, path, etag string, out any) (string, error) {
	ctx = withPin(ctx, l.PeerKey, nil)
	var lastErr error = ErrUnreachable
	for _, rt := range s.routes(l) {
		addr := rt.base
		if err := rt.check(ctx, s); err != nil {
			lastErr = err
			continue
		}
		tctx, u := target(ctx, addr)
		req, err := http.NewRequestWithContext(tctx, http.MethodGet, u+path, nil)
		if err != nil {
			continue
		}
		req.Header.Set("Accept", "application/json")
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		nonce := Sign(req.Header, s.key, http.MethodGet, path, id.Encode(id.Link, l.PeerLinkID), nil, s.o.Now())
		s.addSuccession(req.Header)
		resp, err := rt.client.Do(req)
		if err != nil {
			rt.failed(s, l)
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			continue
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
		resp.Body.Close()
		if err != nil || len(data) > maxAnswer {
			continue
		}
		if resp.StatusCode == http.StatusNotModified {
			if VerifyAnswer(resp.Header, l.PeerKey, nonce, nil) != nil {
				lastErr = ErrPeerRefused
				continue
			}
			rt.worked(s, l)
			return "", nil
		}
		if resp.StatusCode >= 300 {
			if VerifyAnswer(resp.Header, l.PeerKey, nonce, data) != nil {
				lastErr = ErrUnreachable
				continue
			}
			return "", s.peerError(ctx, l, resp.StatusCode, data)
		}
		if VerifyAnswer(resp.Header, l.PeerKey, nonce, data) != nil {
			lastErr = ErrPeerRefused
			continue
		}
		rt.worked(s, l)
		if err := json.Unmarshal(data, out); err != nil {
			return "", ErrPeerRefused
		}
		tag := resp.Header.Get("ETag")
		if tag == "" {
			tag = "-"
		}
		return tag, nil
	}
	return "", lastErr
}

// route is a way to the other server: the connections it opened here
// (tunnel), or one of its addresses.
type route struct {
	base    string
	client  *http.Client
	tunnel  bool
	punched bool // through the boxes, by the meeting point (ADR 0052)
}

// routes lists the ways to a link's server: its tunnel first, when it keeps
// one here, then its addresses, the one that last answered first.
func (s *Service) routes(l Link) []route {
	var out []route
	if ti := s.tunnels.get(l.ID); ti != nil {
		out = append(out, route{base: "http://protoflix-tunnel", client: ti.client, tunnel: true})
	}
	// The way through the boxes: after the addresses, unless it is the one
	// that answered last (each address may cost seconds before it).
	var pr []route
	if pc := s.punch.peer(l.PeerKey); pc != nil {
		pr = []route{{base: "http://protoflix-punch", client: pc.client, punched: true}}
	}
	if pr != nil && s.routeLog.get(l.ID).Via == ViaPunched {
		out = append(out, pr...)
		pr = nil
	}
	for _, a := range s.remote.order(l) {
		out = append(out, route{base: a, client: s.o.HTTP})
	}
	return append(out, pr...)
}

func (rt route) check(ctx context.Context, s *Service) error {
	if rt.tunnel || rt.punched {
		return nil // the other server opened it: its transport is its own
	}
	return s.checkAddress(ctx, rt.base)
}

// failed: a tunnel that failed has gone stale; its waiting connections go,
// and the other server opens new ones.
func (rt route) failed(s *Service, l Link) {
	if rt.tunnel {
		s.tunnels.drop(l.ID)
	}
	s.routeFailed(l.ID)
}

func (rt route) worked(s *Service, l Link) {
	if rt.punched {
		s.routeWorked(l.ID, ViaPunched, "")
		return
	}
	if rt.tunnel {
		s.routeWorked(l.ID, ViaReverse, "")
		return
	}
	s.remote.worked(l.ID, rt.base)
	s.routeWorked(l.ID, ViaDirect, rt.base)
}

// stream sends a signed request whose answer is media: read by the caller.
func (s *Service) stream(ctx context.Context, l Link, method, path string, h http.Header) (*http.Response, error) {
	ctx = withPin(ctx, l.PeerKey, nil)
	var lastErr error = ErrUnreachable
	for _, rt := range s.routes(l) {
		addr := rt.base
		if err := rt.check(ctx, s); err != nil {
			lastErr = err
			continue
		}
		tctx, u := target(ctx, addr)
		req, err := http.NewRequestWithContext(tctx, method, u+path, nil)
		if err != nil {
			continue
		}
		for k, v := range h {
			req.Header[k] = v
		}
		nonce := Sign(req.Header, s.key, method, path, id.Encode(id.Link, l.PeerLinkID), nil, s.o.Now())
		s.addSuccession(req.Header)
		resp, err := rt.client.Do(req)
		if err != nil {
			rt.failed(s, l)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		if resp.StatusCode >= 300 {
			data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			if VerifyAnswer(resp.Header, l.PeerKey, nonce, data) != nil {
				lastErr = ErrUnreachable
				continue
			}
			if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
				// Read by the caller, as before: the end of a file.
				resp.Body = io.NopCloser(bytes.NewReader(data))
				rt.worked(s, l)
				return resp, nil
			}
			return nil, s.peerError(ctx, l, resp.StatusCode, data)
		}
		if VerifyStream(resp, l.PeerKey, nonce) != nil {
			// Not the linked server: an address that changed hands, or
			// something on the way.
			resp.Body.Close()
			s.log.WarnContext(ctx, "federation: stream not signed by the linked server", slog.String("peer", Fingerprint(l.PeerKey)), slog.String("address", addr))
			lastErr = ErrUnreachable
			continue
		}
		rt.worked(s, l)
		return resp, nil
	}
	if errors.Is(lastErr, ErrUnreachable) && !l.Offline() {
		s.recheck(l.ID)
	}
	return nil, lastErr
}

// peerError maps the other server's refusal; a link it no longer knows is
// marked undone by it.
func (s *Service) peerError(ctx context.Context, l Link, status int, data []byte) error {
	var pb problem
	_ = json.Unmarshal(data, &pb)
	if e, ok := peerCodes[pb.Code]; ok {
		// Not in the link's first minute: the server that accepted records
		// it only once the answer is back, and this one may ask before.
		if e == ErrPeerUnknown && l.PeerLinkID != (id.ID{}) && l.State == StateActive && s.now().Sub(l.CreatedAt) > newLinkGrace {
			l.State = StateRevokedByPeer
			if err := s.store.UpdateLink(context.WithoutCancel(ctx), l, s.now()); err == nil {
				s.log.InfoContext(ctx, "federation: the other server no longer knows this link", slog.String("peer", Fingerprint(l.PeerKey)))
			}
		}
		return e
	}
	if status == http.StatusNotFound {
		return ErrNotFound
	}
	s.log.WarnContext(ctx, "federation: the other server refused", slog.String("peer", Fingerprint(l.PeerKey)),
		slog.Int("status", status), slog.String("code", clip(pb.Code, 40, "")), slog.String("detail", clip(pb.Detail, 200, "")))
	return fmt.Errorf("%w (%d %s)", ErrPeerRefused, status, clip(pb.Code, 40, "error"))
}

// verifiedPeer checks a request from another server and returns its link.
func (s *Service) verifiedPeer(ctx context.Context, r *http.Request, body []byte) (Link, Signed, error) {
	sg, err := Verify(r.Header, r.Method, r.URL.RequestURI(), body, s.o.Now())
	if errors.Is(err, ErrStale) {
		return Link{}, Signed{}, ErrClock
	}
	if err != nil {
		return Link{}, Signed{}, ErrPeerUnknown
	}
	linkID, err := id.Decode(id.Link, sg.Link)
	if err != nil {
		return Link{}, Signed{}, ErrPeerUnknown
	}
	l, err := s.store.Link(ctx, linkID)
	if errors.Is(err, ErrNotFound) {
		return Link{}, Signed{}, ErrPeerUnknown
	}
	if err != nil {
		return Link{}, Signed{}, err
	}
	if !bytes.Equal(l.PeerKey, sg.Key) && !s.succeeded(ctx, &l, r.Header, sg.Key) {
		return Link{}, Signed{}, ErrPeerUnknown
	}
	// The key is the link's: within its rate, now the nonce counts, in the
	// link's share of the cache.
	if !s.allow(l.ID) {
		return Link{}, Signed{}, ErrRateLimited
	}
	if !s.nonces.UseFor(l.ID.String(), sg.Nonce, s.o.Now()) {
		return Link{}, Signed{}, ErrReplay
	}
	if l.State == StateRevokedByPeer {
		return Link{}, Signed{}, ErrPeerUnknown
	}
	if l.State != StateActive {
		return Link{}, Signed{}, ErrSuspended
	}
	if l.LastSeen == nil || s.o.Now().Sub(*l.LastSeen) > time.Minute {
		_ = s.store.Seen(ctx, l.ID, s.now())
	}
	if l.Offline() {
		s.recheck(l.ID) // it calls: back, no doubt
	}
	return l, sg, nil
}

func (s *Service) allow(linkID id.ID) bool {
	now := s.o.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.rates[linkID]
	if r == nil || now.Sub(r.window) >= time.Second {
		s.rates[linkID] = &rate{window: now, n: 1}
		return true
	}
	r.n++
	return r.n <= requestsPerSecond
}

func secretHash(b []byte) []byte {
	h := sha256.Sum256(b)
	return h[:]
}
