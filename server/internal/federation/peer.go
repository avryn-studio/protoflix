package federation

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strconv"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/sharedfile"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/transcoding"
)

// PeerPrefix is where the requests of linked servers arrive.
const PeerPrefix = "/api/v1/federation/peer/"

// maxPeerBody bounds a request body from another server.
const maxPeerBody = 1 << 20

// PeerHandler serves the requests of linked servers: every one is signed by
// the key pinned for its link, the handshake by the key it brings.
func (s *Service) PeerHandler() http.Handler {
	return s.signedErrors(s.peerMux())
}

// signedErrors signs the error answers to requests their key really signed,
// over that request's signature: the other server believes a refusal only
// from this server's key, and only for the request it sent. A request of no
// key, or one whose signature does not hold, is refused unsigned: signed, it
// would hand anyone on the way a refusal for a request they saw go by.
func (s *Service) signedErrors(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(HeaderSignature) == "" {
			h.ServeHTTP(w, r)
			return
		}
		// The body as the handler reads it, for the signature to be checked
		// over it once the answer is known.
		var got bytes.Buffer
		if r.Body != nil {
			r.Body = &capturedBody{ReadCloser: r.Body, got: &got}
		}
		sw := &errorSigner{ResponseWriter: w}
		h.ServeHTTP(sw, r)
		if sw.status >= 400 && !sw.hijacked {
			if r.Body != nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, maxPeerBody+1-int64(got.Len())))
			}
			// Signed by its key, the date aside: a server whose clock is off
			// is told so, signed.
			if _, err := Verify(r.Header, r.Method, r.URL.RequestURI(), got.Bytes(), s.o.Now()); err != nil && !errors.Is(err, ErrStale) {
				w.WriteHeader(sw.status)
				_, _ = w.Write(sw.body.Bytes())
				return
			}
			// Said here: the other server sees only the code, and its
			// administrator asks this one why (2026-11-28, a refusal found
			// in neither journal).
			var pb problem
			_ = json.Unmarshal(sw.body.Bytes(), &pb)
			s.log.InfoContext(r.Context(), "federation: refused a request of a linked server", slog.String("method", r.Method),
				slog.String("path", r.URL.Path), slog.Int("status", sw.status), slog.String("code", pb.Code), slog.String("detail", clip(pb.Detail, 200, "")))
			// The key too: a server accepting an invitation has none pinned yet,
			// and checks it against the code.
			w.Header().Set(HeaderKey, base64.RawURLEncoding.EncodeToString(s.pub))
			SignAnswer(w.Header(), s.key, answerTo(r.Header), sw.body.Bytes())
			w.WriteHeader(sw.status)
			_, _ = w.Write(sw.body.Bytes())
		}
	})
}

// capturedBody keeps what is read of a request body, up to what a request of
// another server may carry.
type capturedBody struct {
	io.ReadCloser
	got *bytes.Buffer
}

func (c *capturedBody) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	if n > 0 && c.got.Len() <= maxPeerBody {
		c.got.Write(p[:n])
	}
	return n, err
}

// errorSigner holds an error answer back until it can be signed whole.
type errorSigner struct {
	http.ResponseWriter
	status   int
	body     bytes.Buffer
	hijacked bool
}

func (e *errorSigner) WriteHeader(code int) {
	if e.status != 0 {
		return
	}
	e.status = code
	if code < 400 {
		e.ResponseWriter.WriteHeader(code)
	}
}

func (e *errorSigner) Write(b []byte) (int, error) {
	if e.status == 0 {
		e.WriteHeader(http.StatusOK)
	}
	if e.status >= 400 {
		if e.body.Len()+len(b) > 64<<10 {
			return 0, errors.New("federation: error answer too long")
		}
		return e.body.Write(b)
	}
	return e.ResponseWriter.Write(b)
}

func (e *errorSigner) Unwrap() http.ResponseWriter {
	e.hijacked = true // a tunnel takes the connection: nothing to sign after
	return e.ResponseWriter
}

func (s *Service) peerMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/federation/peer/handshake", s.handleHandshake)
	mux.HandleFunc("GET /api/v1/federation/peer/hello", s.handleHello)
	mux.HandleFunc("GET /api/v1/federation/peer/tunnel", s.peer(s.handleTunnel))
	mux.HandleFunc("DELETE /api/v1/federation/peer/link", s.peer(s.handleRevoked))
	mux.HandleFunc("POST /api/v1/federation/peer/changed", s.peer(s.handleChanged))
	mux.HandleFunc("POST "+seedPath, s.peer(s.handleSeed))
	mux.HandleFunc("GET /api/v1/federation/peer/catalog", s.peer(s.handleCatalog))
	mux.HandleFunc("GET /api/v1/federation/peer/artwork/{art}", s.peer(s.handleArtwork))
	mux.HandleFunc("POST /api/v1/federation/peer/playback/sessions", s.peer(s.handlePlay))
	mux.HandleFunc("GET /api/v1/federation/peer/playback/sessions/{sid}", s.peer(s.handleSessionState))
	mux.HandleFunc("PUT /api/v1/federation/peer/playback/sessions/{sid}/heartbeat", s.peer(s.handleHeartbeat))
	mux.HandleFunc("POST /api/v1/federation/peer/playback/sessions/{sid}/seek", s.peer(s.handleSeek))
	mux.HandleFunc("DELETE /api/v1/federation/peer/playback/sessions/{sid}", s.peer(s.handleStop))
	mux.HandleFunc("GET /api/v1/federation/peer/playback/sessions/{sid}/file", s.peer(s.handleFile))
	mux.HandleFunc("GET /api/v1/federation/peer/playback/sessions/{sid}/hls/{name}", s.peer(s.handleHLS))
	mux.HandleFunc("GET /api/v1/federation/peer/playback/sessions/{sid}/subtitles/{name}", s.peer(s.handleSubtitle))
	mux.HandleFunc("POST /api/v1/federation/peer/copies", s.peer(s.handleCopyManifest))
	mux.HandleFunc("GET /api/v1/federation/peer/copies/{item}/files/{n}", s.peer(s.handleCopyFile))
	mux.HandleFunc("GET /api/v1/federation/peer/files/{file}/previews/{n}", s.peer(s.handlePreviewSheet))
	mux.HandleFunc("GET /api/v1/federation/peer/files/{file}", s.peer(s.handleFileWhole))
	return mux
}

// peerCall is a verified request on a link.
type peerCall struct {
	link  Link
	nonce string
	body  []byte
	owner identity.Principal
}

func (s *Service) peer(h func(w http.ResponseWriter, r *http.Request, c *peerCall)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxPeerBody+1))
		if err != nil || len(body) > maxPeerBody {
			writePeerError(w, ErrInvalid("request too large"))
			return
		}
		l, sg, err := s.verifiedPeer(r.Context(), r, body)
		if err != nil {
			writePeerError(w, err)
			return
		}
		c := &peerCall{link: l, nonce: sg.Answer, body: body}
		rights := ""
		if r.URL.Path != "/api/v1/federation/peer/link" {
			// The owner shares in its own rights, and only while allowed to link.
			owner, key, may, err := s.ownerRights(r.Context(), l)
			if err != nil {
				writePeerError(w, err)
				return
			}
			if !may {
				writePeerError(w, ErrSuspended)
				return
			}
			c.owner, rights = owner, key
		}
		// Cut at once if the link is suspended or undone, a share withdrawn,
		// or the owner's rights changed (watchRights).
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		k := s.flight.add(l.ID, cancel, rights)
		defer s.flight.done(l.ID, k)
		r = r.WithContext(ctx)
		w = cutWriter{ResponseWriter: &signingWriter{ResponseWriter: w, key: s.key, request: c.nonce}, ctx: ctx}
		h(w, r, c)
	}
}

func writePeerError(w http.ResponseWriter, err error) {
	var fe *Error
	if !errors.As(err, &fe) {
		var ce interface {
			ErrorCode() string
			HTTPStatus() int
		}
		if errors.As(err, &ce) {
			apierror.Write(w, "", apierror.New(ce.HTTPStatus(), apierror.Code(ce.ErrorCode()), err.Error()))
			return
		}
		if errors.Is(err, catalog.ErrNotFound) || errors.Is(err, playback.ErrNotFound) {
			fe = ErrNotFound
		} else {
			fe = newErr(http.StatusInternalServerError, "internal", "internal error")
		}
	}
	apierror.Write(w, "", apierror.New(fe.Status, apierror.Code(fe.Code), fe.Msg))
}

// answer writes a JSON answer signed for the request's nonce.
func (s *Service) answer(w http.ResponseWriter, nonce string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		writePeerError(w, err)
		return
	}
	SignAnswer(w.Header(), s.key, nonce, b)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

// handleHandshake: another server accepts an invitation of this one.
func (s *Service) handleHandshake(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		writePeerError(w, ErrInvalid("bad request"))
		return
	}
	// No nonce kept here: the invitation is used once, in a transaction.
	sg, err := Verify(r.Header, r.Method, r.URL.RequestURI(), body, s.o.Now())
	if errors.Is(err, ErrStale) {
		writePeerError(w, ErrClock)
		return
	}
	if err != nil {
		writePeerError(w, ErrPeerUnknown)
		return
	}
	var hs Handshake
	if json.Unmarshal(body, &hs) != nil || !bytes.Equal(hs.Key, sg.Key) || sg.Link != hs.Invite {
		writePeerError(w, ErrPeerUnknown)
		return
	}
	if len(hs.Proof) != sha256.Size {
		// A server before links v2 sends the secret itself (audit V1, 6.1).
		writePeerError(w, ErrOutdated)
		return
	}
	inviteID, err := id.Decode(id.LinkInvite, hs.Invite)
	if err != nil {
		writePeerError(w, ErrInviteUsed)
		return
	}
	peerLink, err := id.Decode(id.Link, hs.Link)
	if err != nil {
		writePeerError(w, ErrInvalid("bad link"))
		return
	}
	if bytes.Equal(hs.Key, s.pub) {
		writePeerError(w, ErrSelf)
		return
	}
	now := s.now()
	l := Link{ID: id.New(), PeerKey: ed25519.PublicKey(hs.Key), PeerLinkID: peerLink, PeerName: clip(hs.Name, maxLabel, "ProtoFlix"),
		PeerAccount: clip(hs.Account, 64, ""), State: StateActive, MaxStreams: 2, Transcode: true, CreatedAt: now}
	// An address of its own machine (127.0.0.1, localhost) means this one only
	// if the request comes from here: a server in Docker knows no other
	// address of itself, and sends that one (2026-11-28). The link then goes
	// through the connection the other server keeps open (tunnel.go).
	local := fromThisMachine(r)
	for _, a := range hs.Addresses {
		if ca, err := CleanAddress(a); err == nil && len(l.Addresses) < 8 && (local || !loopback(ca)) {
			l.Addresses = append(l.Addresses, ca)
		}
	}
	// The proof binds the secret to the key that signed this request and to
	// its link: one seen on the way serves no other server.
	known, err := s.store.Invite(ctx, inviteID)
	if err != nil || len(known.SecretHash) != sha256.Size || !hmac.Equal(hs.Proof, InviteProof(known.SecretHash, hs.Key, hs.Link, hs.Invite)) {
		writePeerError(w, ErrInviteUsed)
		return
	}
	meetKey, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		writePeerError(w, err)
		return
	}
	shared, err := meetShared(meetKey, hs.MeetKey)
	if err != nil {
		writePeerError(w, ErrOutdated)
		return
	}
	l.MeetSeed = LinkSeed(known.SecretHash, shared)
	inv, err := s.store.UseInvite(ctx, inviteID, known.SecretHash, l, now)
	if err != nil {
		writePeerError(w, ErrInviteUsed)
		return
	}
	s.tunnelsNow()
	s.log.InfoContext(r.Context(), "federation: invitation accepted", slog.String("peer", Fingerprint(l.PeerKey)), slog.String("link", id.Encode(id.Link, l.ID)))
	if owner, ok, _ := s.o.Accounts.Principal(ctx, inv.AccountID); ok {
		s.audit(ctx, owner, "federation.link_created", map[string]any{"link": id.Encode(id.Link, l.ID), "peer": Fingerprint(l.PeerKey)})
	}
	s.answer(w, sg.Answer, HandshakeAnswer{Version: ProtocolVersion, Key: s.pub, Link: id.Encode(id.Link, l.ID), Name: s.name(ctx),
		Account: s.o.Accounts.DisplayName(ctx, inv.AccountID), MeetKey: meetKey.PublicKey().Bytes()})
}

// handleRevoked: the other server undid the link.
func (s *Service) handleRevoked(w http.ResponseWriter, r *http.Request, c *peerCall) {
	s.endSessions(c.link.ID)
	l := c.link
	l.State = StateRevokedByPeer
	if err := s.store.UpdateLink(r.Context(), l, s.now()); err != nil {
		writePeerError(w, err)
		return
	}
	s.tunnels.drop(l.ID)
	s.tunnelsNow()
	s.log.InfoContext(r.Context(), "federation: the other server undid the link", slog.String("peer", Fingerprint(l.PeerKey)))
	s.answer(w, c.nonce, map[string]bool{"ok": true})
	// The way through closes after this answer, which may be going out on it.
	time.AfterFunc(2*time.Second, func() { s.punch.dropKey(l.PeerKey) })
}

// handleChanged: what the other server shares changed; read it again.
func (s *Service) handleChanged(w http.ResponseWriter, _ *http.Request, c *peerCall) {
	go s.syncNow(c.link.ID)
	s.answer(w, c.nonce, map[string]bool{"ok": true})
}

// shared computes what a link may do with works: the grants against what the
// owner sees now.
type shared struct {
	visible []id.ID
	libs    map[id.ID]Level
	items   map[id.ID]Level
	age     int64
}

func (s *Service) sharedOf(ctx context.Context, c *peerCall) (shared, error) {
	visible, err := s.o.Visible(ctx, c.owner)
	if err != nil {
		return shared{}, err
	}
	gs, err := s.store.Grants(ctx, c.link.ID)
	if err != nil {
		return shared{}, err
	}
	gs = withinPolicy(c.owner, gs)
	sh := shared{visible: visible, libs: map[id.ID]Level{}, items: map[id.ID]Level{}, age: catalog.AgeLimitValue(string(c.owner.Policy.AgeLimit))}
	for _, g := range gs {
		if g.Scope == ScopeLibrary {
			sh.libs[g.Target] = g.Level
		} else {
			sh.items[g.Target] = g.Level
		}
	}
	return sh, nil
}

// withinPolicy lowers "copy" to "play" for an owner who may not take originals out of the server's
// reach: no offline copies, or a quality cap away from home. A link to a second server of their own
// would otherwise carry the originals out (audit V1, 6.1).
func withinPolicy(owner identity.Principal, gs []Grant) []Grant {
	if mayCopy(owner) {
		return gs
	}
	out := make([]Grant, len(gs))
	for i, g := range gs {
		if g.Level == LevelCopy {
			g.Level = LevelPlay
		}
		out[i] = g
	}
	return out
}

func mayCopy(owner identity.Principal) bool {
	return owner.Role == identity.RoleAdmin ||
		(owner.Policy.OfflineAllowed && (owner.Policy.RemoteMaxQuality == "" || owner.Policy.RemoteMaxQuality == identity.QualityOriginal))
}

// level of a work (any item under it) for the link.
func (s *Service) level(ctx context.Context, c *peerCall, itemID id.ID) (Place, Level, error) {
	pl, err := s.store.Place(ctx, itemID)
	if err != nil {
		return Place{}, LevelNone, err
	}
	sh, err := s.sharedOf(ctx, c)
	if err != nil {
		return Place{}, LevelNone, err
	}
	if pl.Federated || !slices.Contains(sh.visible, pl.LibraryID) {
		return pl, LevelNone, nil
	}
	root, err := s.store.Place(ctx, pl.RootID)
	if err != nil {
		return Place{}, LevelNone, err
	}
	if sh.age < 99 && (root.AgeMin == nil || *root.AgeMin > sh.age) {
		return pl, LevelNone, nil
	}
	if lv, ok := sh.items[pl.RootID]; ok {
		return pl, lv, nil
	}
	if lv, ok := sh.libs[pl.LibraryID]; ok {
		return pl, lv, nil
	}
	return pl, LevelNone, nil
}

func (s *Service) handleCatalog(w http.ResponseWriter, r *http.Request, c *peerCall) {
	sh, err := s.sharedOf(r.Context(), c)
	if err != nil {
		writePeerError(w, err)
		return
	}
	gs, err := s.store.Grants(r.Context(), c.link.ID)
	if err != nil {
		writePeerError(w, err)
		return
	}
	gs = withinPolicy(c.owner, gs)
	// What is shared, in a few numbers: the same, and the catalogue already
	// made serves again; the same as the other server holds, and nothing goes.
	// Looked at for the first page of a reading; the next ones, coming
	// right after, take the catalogue made for it (its tag says so).
	s.mu.Lock()
	cached, ok := s.exports[c.link.ID]
	s.mu.Unlock()
	fp := cached.fingerprint
	name := s.name(r.Context())
	// What may be shared now: a share withdrawn, an age limit set or a library taken from the owner
	// makes the catalogue again at once, the next pages included (audit V1, 6.1).
	scope := fmt.Sprint(sh.visible, gs, sh.age)
	if ok && cached.scope != scope {
		ok = false
	}
	if p := r.URL.Query().Get("page"); !ok || p == "" || p == "0" || time.Since(cached.checked) > 5*time.Minute {
		if fp, err = s.store.Fingerprint(r.Context(), sh.visible, gs, sh.age); err != nil {
			writePeerError(w, err)
			return
		}
		if ok && fp == cached.fingerprint {
			cached.checked = time.Now()
			s.mu.Lock()
			s.exports[c.link.ID] = cached
			s.mu.Unlock()
		}
	}
	// Seek bar images are made after the files and are not in the
	// fingerprint: a catalogue older than half an hour is made again.
	// A renamed server makes it again too: the name is in its pages.
	if !ok || cached.fingerprint != fp || cached.name != name || time.Since(cached.at) > 30*time.Minute {
		cat, err := s.store.Export(r.Context(), sh.visible, gs, sh.age)
		if err != nil {
			writePeerError(w, err)
			return
		}
		cat.Version, cat.Name = ProtocolVersion, name
		s.withPreviews(&cat)
		// In pages: a large library is not one answer of tens of megabytes,
		// nor one long transaction over there.
		cat.Items = workOrder(cat.Items)
		bounds := pageBounds(cat.Items, CatalogPage)
		cached = export{at: time.Now(), checked: time.Now(), fingerprint: fp, name: name, scope: scope, pages: make([][]byte, len(bounds))}
		sum := sha256.New()
		for i, b := range bounds {
			pc := cat
			pc.Items, pc.Page, pc.Pages = cat.Items[b[0]:b[1]], i, len(bounds)
			body, err := json.Marshal(pc)
			if err != nil {
				writePeerError(w, err)
				return
			}
			cached.pages[i] = body
			sum.Write(body)
		}
		cached.etag = `"` + hex.EncodeToString(sum.Sum(nil)[:12]) + `"`
		s.mu.Lock()
		s.exports[c.link.ID] = cached
		s.mu.Unlock()
	}
	q := r.URL.Query()
	if !q.Has("page") {
		// A server of before the pages: the catalogue whole.
		s.serveWholeCatalog(w, r, c, cached)
		return
	}
	page, err := strconv.Atoi(q.Get("page"))
	if err != nil || page < 0 || page >= len(cached.pages) {
		writePeerError(w, ErrNotFound)
		return
	}
	// The pages after the first are of the same catalogue, or none.
	if page > 0 && q.Get("tag") != cached.etag {
		writePeerError(w, ErrCatalogChanged)
		return
	}
	w.Header().Set("ETag", cached.etag)
	if page == 0 && r.Header.Get("If-None-Match") == cached.etag {
		SignAnswer(w.Header(), s.key, c.nonce, nil)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	body := cached.pages[page]
	SignAnswer(w.Header(), s.key, c.nonce, body)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

// wholeCatalog is a catalogue made whole once, kept while its pages hold.
type wholeCatalog struct {
	etag string
	body []byte
}

// serveWholeCatalog answers a server that does not read pages.
func (s *Service) serveWholeCatalog(w http.ResponseWriter, r *http.Request, c *peerCall, cached export) {
	w.Header().Set("ETag", cached.etag)
	if r.Header.Get("If-None-Match") == cached.etag {
		SignAnswer(w.Header(), s.key, c.nonce, nil)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	s.mu.Lock()
	kept := s.wholes[c.link.ID]
	s.mu.Unlock()
	if kept.etag == cached.etag {
		SignAnswer(w.Header(), s.key, c.nonce, kept.body)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(kept.body)
		return
	}
	var whole Catalog
	for i, p := range cached.pages {
		var pc Catalog
		if err := json.Unmarshal(p, &pc); err != nil {
			writePeerError(w, err)
			return
		}
		if i == 0 {
			whole = pc
			continue
		}
		whole.Items = append(whole.Items, pc.Items...)
	}
	whole.Page, whole.Pages = 0, 0
	body, err := json.Marshal(whole)
	if err != nil {
		writePeerError(w, err)
		return
	}
	s.mu.Lock()
	s.wholes[c.link.ID] = wholeCatalog{etag: cached.etag, body: body}
	s.mu.Unlock()
	SignAnswer(w.Header(), s.key, c.nonce, body)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

// export is a catalogue made for a link, kept while what it says holds.
type export struct {
	pages             [][]byte
	checked           time.Time // when the fingerprint was last read
	at                time.Time
	fingerprint, etag string
	name              string // the server's name it carries
	scope             string // what the owner shared and saw when it was made
}

func (s *Service) handleArtwork(w http.ResponseWriter, r *http.Request, c *peerCall) {
	artID, err := id.Decode(id.Artwork, r.PathValue("art"))
	if err != nil {
		writePeerError(w, ErrNotFound)
		return
	}
	item, err := s.store.ArtworkItem(r.Context(), artID)
	if err != nil {
		writePeerError(w, err)
		return
	}
	if _, lv, err := s.level(r.Context(), c, item); err != nil {
		writePeerError(w, err)
		return
	} else if !lv.AtLeast(LevelView) {
		writePeerError(w, ErrNotShared)
		return
	}
	width, _ := strconv.Atoi(r.URL.Query().Get("w"))
	if s.o.ArtworkFetch == nil {
		writePeerError(w, ErrNotFound)
		return
	}
	path, ct, err := s.o.ArtworkFetch(r.Context(), c.owner, artID, width)
	if err != nil {
		writePeerError(w, err)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writePeerError(w, ErrNotFound)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.Copy(w, io.LimitReader(f, 16<<20))
}

// ---------- Playback served to a link ----------

func (s *Service) handlePlay(w http.ResponseWriter, r *http.Request, c *peerCall) {
	ctx := r.Context()
	if s.o.Playback == nil {
		writePeerError(w, ErrPlayDenied)
		return
	}
	var in PlayRequest
	if json.Unmarshal(c.body, &in) != nil {
		writePeerError(w, ErrInvalid("bad request"))
		return
	}
	itemID, err := id.Decode(id.Item, in.Item)
	if err != nil {
		writePeerError(w, ErrNotFound)
		return
	}
	if _, lv, err := s.level(ctx, c, itemID); err != nil {
		writePeerError(w, err)
		return
	} else if lv == LevelNone {
		writePeerError(w, ErrNotShared)
		return
	} else if !lv.AtLeast(LevelPlay) {
		writePeerError(w, ErrPlayDenied)
		return
	}
	var caps playback.ClientCaps
	if len(in.Client) > 0 && json.Unmarshal(in.Client, &caps) != nil {
		writePeerError(w, ErrInvalid("bad client capabilities"))
		return
	}
	live, release, ok := s.reserve(ctx, c)
	if !ok {
		writePeerError(w, ErrTooManyRuns)
		return
	}
	defer release()
	// The link's bandwidth cap, shared with what already plays on it: a file
	// above it is converted here rather than stalling over there.
	if c.link.MaxMbps > 0 {
		share := int64(c.link.MaxMbps) * 1_000_000 / int64(live+1)
		if caps.MaxBitrate == 0 || caps.MaxBitrate > share {
			caps.MaxBitrate = share
		}
	}
	req := playback.Request{ItemID: itemID, StartPositionMs: in.StartPositionMs, AudioTrackID: in.AudioTrackID,
		SubtitleTrackID: in.SubtitleTrackID, Quality: in.Quality, Client: caps}
	if in.Receiver != nil && s.sendsAsIs(ctx, c, in, req) && s.asIsFits(ctx, c, in, req, live) {
		req.AsIs = true
	}
	if !c.link.Transcode && !req.AsIs {
		plan, err := s.o.Playback.Preview(ctx, c.owner, req)
		if err != nil {
			writePeerError(w, err)
			return
		}
		if plan.Mode == playback.Transcode {
			writePeerError(w, ErrNoTranscode)
			return
		}
	}
	v, err := s.o.Playback.Start(ctx, c.owner, req)
	if err != nil && !req.AsIs && in.Receiver != nil && busy(err) && s.asIsFits(ctx, c, in, req, live) {
		// No room here for the conversion: the other server makes it.
		req.AsIs = true
		v, err = s.o.Playback.Start(ctx, c.owner, req)
	}
	if err != nil {
		writePeerError(w, err)
		return
	}
	sid, err := id.Decode(id.Session, v.ID)
	if err != nil {
		writePeerError(w, err)
		return
	}
	s.mu.Lock()
	s.sessions[sid] = peerSession{link: c.link.ID, account: c.owner.AccountID}
	s.mu.Unlock()
	s.answerState(w, r, c, sid)
}

// sendsAsIs: the asking server offered to convert (ADR 0050, conversion where
// it is received), and this one would rather it did: it does not convert for
// this link, cannot convert now, or would decode or encode the picture on its
// processor while the other has a card (a 4K HEVC film on a card that does not
// decode it: 1.1 times real time on Zetta's, 6.5 on the laptop's RTX,
// 2026-12-11). A file the player reads as it is, or after a remux, is served
// from here as before.
func (s *Service) sendsAsIs(ctx context.Context, c *peerCall, in PlayRequest, req playback.Request) bool {
	plan, err := s.o.Playback.Preview(ctx, c.owner, req)
	if err != nil || plan.Mode != playback.Transcode {
		return false
	}
	return !c.link.Transcode || !s.o.Playback.CanRun(plan) || (in.Receiver.Hardware && !plan.AllOnCard())
}

// asIsFits: the original goes under the link's cap, shared with what already
// plays on it, and under what the asking server says it can take in time.
func (s *Service) asIsFits(ctx context.Context, c *peerCall, in PlayRequest, req playback.Request, live int) bool {
	req.AsIs = true
	plan, err := s.o.Playback.Preview(ctx, c.owner, req)
	if err != nil || plan.MediaBitrate <= 0 {
		return false
	}
	b := plan.MediaBitrate
	if in.Receiver.MaxBitrate > 0 && b > in.Receiver.MaxBitrate {
		return false
	}
	return c.link.MaxMbps == 0 || b <= int64(c.link.MaxMbps)*1_000_000/int64(live+1)
}

// busy: no room for a conversion on this server now.
func busy(err error) bool {
	var pe *playback.Error
	var te *transcoding.Error
	return (errors.As(err, &pe) && pe.Code == "resources_exhausted") || (errors.As(err, &te) && te.Code == "resources_exhausted")
}

// session loads a session served to this link, the title still shared to play.
func (s *Service) session(w http.ResponseWriter, r *http.Request, c *peerCall) (id.ID, bool) {
	sid, err := id.Decode(id.Session, r.PathValue("sid"))
	if err != nil {
		writePeerError(w, ErrNotFound)
		return id.ID{}, false
	}
	s.mu.Lock()
	ps, ok := s.sessions[sid]
	s.mu.Unlock()
	if !ok || ps.link != c.link.ID {
		writePeerError(w, ErrNotFound)
		return id.ID{}, false
	}
	return sid, true
}

// stillShared ends a session whose title is no longer shared to play.
func (s *Service) stillShared(ctx context.Context, w http.ResponseWriter, c *peerCall, sid id.ID) bool {
	st, err := s.o.Playback.Get(ctx, c.owner, sid)
	if err != nil {
		writePeerError(w, err)
		return false
	}
	_ = st
	item, err := s.sessionItem(ctx, c, sid)
	if err != nil {
		writePeerError(w, err)
		return false
	}
	if _, lv, err := s.level(ctx, c, item); err != nil {
		writePeerError(w, err)
		return false
	} else if !lv.AtLeast(LevelPlay) {
		_ = s.o.Playback.Stop(ctx, c.owner, sid)
		s.mu.Lock()
		delete(s.sessions, sid)
		s.mu.Unlock()
		writePeerError(w, ErrNotShared)
		return false
	}
	return true
}

func (s *Service) sessionItem(ctx context.Context, c *peerCall, sid id.ID) (id.ID, error) {
	return s.o.Playback.SessionItem(ctx, c.owner, sid)
}

func (s *Service) answerState(w http.ResponseWriter, r *http.Request, c *peerCall, sid id.ID) {
	plan, in, known, err := s.o.Playback.SessionState(r.Context(), c.owner, sid)
	if err != nil {
		writePeerError(w, err)
		return
	}
	v, err := s.o.Playback.Get(r.Context(), c.owner, sid)
	if err != nil {
		writePeerError(w, err)
		return
	}
	pb, _ := json.Marshal(plan)
	s.answer(w, c.nonce, PlayAnswer{Session: id.Encode(id.Session, sid), Plan: pb, PositionMs: v.PositionMs, DurationMs: v.DurationMs,
		Source: plan.Mode == playback.DirectPlay && slices.ContainsFunc(plan.Reasons, func(r playback.Reason) bool { return r.Code == playback.ReasonConvertedByLink }),
		Conversion: Conversion{OffsetMs: in.Offset.Milliseconds(), Ended: in.Ended, Failed: in.Failed, Capped: in.Capped, Speed: in.Speed,
			SoftwareFallback: in.SoftwareFallback, Known: known}})
}

func (s *Service) handleSessionState(w http.ResponseWriter, r *http.Request, c *peerCall) {
	if sid, ok := s.session(w, r, c); ok {
		s.answerState(w, r, c, sid)
	}
}

func (s *Service) handleHeartbeat(w http.ResponseWriter, r *http.Request, c *peerCall) {
	sid, ok := s.session(w, r, c)
	if !ok || !s.stillShared(r.Context(), w, c, sid) {
		return
	}
	var hb Heartbeat
	if json.Unmarshal(c.body, &hb) != nil {
		writePeerError(w, ErrInvalid("bad heartbeat"))
		return
	}
	if hb.State != "playing" && hb.State != "paused" && hb.State != "buffering" {
		hb.State = "playing"
	}
	if hb.BufferMs != nil && *hb.BufferMs < 0 {
		hb.BufferMs = nil
	}
	if _, err := s.o.Playback.ProgressAdvice(r.Context(), c.owner, sid, playback.ProgressEvent{PositionMs: hb.PositionMs, State: hb.State,
		Seq: hb.Seq, ClientEventAt: s.o.Now(), BufferMs: hb.BufferMs, ThroughputBps: max(hb.ThroughputBps, 0)}); err != nil {
		writePeerError(w, err)
		return
	}
	s.answerState(w, r, c, sid)
}

func (s *Service) handleSeek(w http.ResponseWriter, r *http.Request, c *peerCall) {
	sid, ok := s.session(w, r, c)
	if !ok || !s.stillShared(r.Context(), w, c, sid) {
		return
	}
	var in SeekRequest
	if json.Unmarshal(c.body, &in) != nil {
		writePeerError(w, ErrInvalid("bad seek"))
		return
	}
	if _, err := s.o.Playback.Seek(r.Context(), c.owner, sid, in.PositionMs); err != nil {
		writePeerError(w, err)
		return
	}
	s.answerState(w, r, c, sid)
}

func (s *Service) handleStop(w http.ResponseWriter, r *http.Request, c *peerCall) {
	sid, ok := s.session(w, r, c)
	if !ok {
		return
	}
	_ = s.o.Playback.Stop(r.Context(), c.owner, sid)
	s.mu.Lock()
	delete(s.sessions, sid)
	s.mu.Unlock()
	s.answer(w, c.nonce, map[string]bool{"ok": true})
}

func (s *Service) handleFile(w http.ResponseWriter, r *http.Request, c *peerCall) {
	sid, ok := s.session(w, r, c)
	if !ok || !s.stillShared(r.Context(), w, c, sid) {
		return
	}
	m, err := s.o.Playback.OpenFile(r.Context(), s.o.Playback.MediaToken(sid))
	if err != nil {
		writePeerError(w, err)
		return
	}
	defer m.File.Close()
	w.Header().Set("Content-Type", m.ContentType)
	w.Header().Set("ETag", m.ETag)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(s.paced(w, r, c.link), r, "", m.ModTime, m.Body)
}

func (s *Service) handleHLS(w http.ResponseWriter, r *http.Request, c *peerCall) {
	sid, ok := s.session(w, r, c)
	if !ok || !s.stillShared(r.Context(), w, c, sid) {
		return
	}
	out, err := s.o.Playback.OpenHLS(r.Context(), s.o.Playback.MediaToken(sid), r.PathValue("name"))
	if err != nil {
		writePeerError(w, err)
		return
	}
	f, err := sharedfile.Open(out.Path)
	if err != nil {
		writePeerError(w, ErrNotFound) // removed by a seek meanwhile
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", out.ContentType)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.Copy(s.paced(w, r, c.link), f)
}

func (s *Service) handleSubtitle(w http.ResponseWriter, r *http.Request, c *peerCall) {
	sid, ok := s.session(w, r, c)
	if !ok || !s.stillShared(r.Context(), w, c, sid) {
		return
	}
	off, _ := strconv.ParseInt(r.URL.Query().Get("offset_ms"), 10, 64)
	out, err := s.o.Playback.OpenSubtitle(r.Context(), s.o.Playback.MediaToken(sid), r.PathValue("name"), max(0, off))
	if err != nil {
		writePeerError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Subtitles-Complete", strconv.FormatBool(out.Complete))
	_, _ = w.Write(out.Body)
}

// ---------- Copies served to a link ----------

func (s *Service) copyable(ctx context.Context, c *peerCall, itemID id.ID) (Place, error) {
	pl, lv, err := s.level(ctx, c, itemID)
	if err != nil {
		return Place{}, err
	}
	if lv == LevelNone {
		return Place{}, ErrNotShared
	}
	if !lv.AtLeast(LevelCopy) {
		return Place{}, ErrCopyDenied
	}
	// A film, a whole series, a season or an episode: the share is the work's.
	return pl, nil
}

func (s *Service) handleCopyManifest(w http.ResponseWriter, r *http.Request, c *peerCall) {
	var in struct {
		Item string `json:"item"`
	}
	if json.Unmarshal(c.body, &in) != nil {
		writePeerError(w, ErrInvalid("bad request"))
		return
	}
	itemID, err := id.Decode(id.Item, in.Item)
	if err != nil {
		writePeerError(w, ErrNotFound)
		return
	}
	if _, err := s.copyable(r.Context(), c, itemID); err != nil {
		writePeerError(w, err)
		return
	}
	_, man, err := s.store.CopyFiles(r.Context(), itemID)
	if err != nil {
		writePeerError(w, err)
		return
	}
	s.log.InfoContext(r.Context(), "federation: a copy was asked", slog.String("peer", Fingerprint(c.link.PeerKey)), slog.String("item", in.Item), slog.Int("files", len(man.Files)))
	s.answer(w, c.nonce, man)
}

func (s *Service) handleCopyFile(w http.ResponseWriter, r *http.Request, c *peerCall) {
	done, ok := s.transfer(r.Context(), c)
	if !ok {
		writePeerError(w, ErrTooManyRuns)
		return
	}
	defer done()
	itemID, err := id.Decode(id.Item, r.PathValue("item"))
	if err != nil {
		writePeerError(w, ErrNotFound)
		return
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 0 {
		writePeerError(w, ErrNotFound)
		return
	}
	if _, err := s.copyable(r.Context(), c, itemID); err != nil {
		writePeerError(w, err)
		return
	}
	files, _, err := s.store.CopyFiles(r.Context(), itemID)
	if err != nil {
		writePeerError(w, err)
		return
	}
	if n >= len(files) {
		writePeerError(w, ErrNotFound)
		return
	}
	f := files[n]
	root, err := storage.OpenRoot(f.Root)
	if err != nil {
		writePeerError(w, newErr(http.StatusServiceUnavailable, "storage_offline", "the disk holding this file is offline"))
		return
	}
	defer root.Close()
	file, err := root.Open(f.RelPath)
	if err != nil {
		writePeerError(w, ErrNotFound)
		return
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil {
		writePeerError(w, ErrNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(giveWay{ResponseWriter: s.paced(w, r, c.link), ctx: r.Context(), lane: s.o.Pace.Up()}, r, "", st.ModTime(), file)
}

// notifyChanged tells the other server to read the shares again.
func (s *Service) notifyChanged(l Link) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := s.call(ctx, l, http.MethodPost, "/api/v1/federation/peer/changed", []byte("{}"), nil); err != nil {
		s.log.Info("federation: the other server was not told of the new shares", slog.String("peer", Fingerprint(l.PeerKey)), slog.Any("error", err))
	}
}
