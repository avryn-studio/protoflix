package federation

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// handshakeStore holds one invitation, for the handshake alone.
type handshakeStore struct {
	Store
	inv  Invite
	made *Link
}

func (h *handshakeStore) Invite(_ context.Context, inviteID id.ID) (Invite, error) {
	if inviteID != h.inv.ID {
		return Invite{}, ErrNotFound
	}
	return h.inv, nil
}

func (h *handshakeStore) UseInvite(_ context.Context, inviteID id.ID, secretHash []byte, l Link, now time.Time) (Invite, error) {
	if inviteID != h.inv.ID || !bytes.Equal(secretHash, h.inv.SecretHash) || h.inv.UsedAt != nil {
		return Invite{}, ErrInviteUsed
	}
	h.inv.UsedAt = &now
	l.AccountID = h.inv.AccountID
	h.made = &l
	return h.inv, nil
}

func (h *handshakeStore) Links(context.Context, *id.ID) ([]Link, error) { return nil, nil }

type noAccounts struct{}

func (noAccounts) Principal(context.Context, id.ID) (identity.Principal, bool, error) {
	return identity.Principal{}, false, nil
}
func (noAccounts) DisplayName(context.Context, id.ID) string   { return "Alice" }
func (noAccounts) Household(context.Context) ([]Member, error) { return nil, nil }

// Links v2 (audit V1, 6.1): the secret of an invitation never travels. The
// server that accepts proves it holds it, for its own key and link; a proof
// seen on the way serves no other key, and the old form, the secret itself,
// is refused with a word that says to update.
func TestInvitationProof(t *testing.T) {
	_, aKey, _ := ed25519.GenerateKey(rand.Reader)
	secret := bytes.Repeat([]byte{7}, 16)
	inv := Invite{ID: id.New(), AccountID: id.New(), ExpiresAt: time.Now().Add(time.Hour), SecretHash: secretHash(secret)}
	st := &handshakeStore{inv: inv}
	a := New(st, Options{Key: aKey, Accounts: noAccounts{}})
	srv := httptest.NewServer(a.PeerHandler())
	defer srv.Close()
	invite := id.Encode(id.LinkInvite, inv.ID)
	const path = "/api/v1/federation/peer/handshake"

	var answer []byte
	shake := func(key ed25519.PrivateKey, body any) (int, string, []byte) {
		t.Helper()
		b, _ := json.Marshal(body)
		h := http.Header{}
		Sign(h, key, http.MethodPost, path, invite, b, time.Now())
		req, _ := http.NewRequest(http.MethodPost, srv.URL+path, bytes.NewReader(b))
		req.Header = h
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		answer = out
		var e struct{ Code string }
		_ = json.Unmarshal(out, &e)
		return resp.StatusCode, e.Code, b
	}

	// A server before links v2: the secret itself. Refused, and told why.
	_, oldKey, _ := ed25519.GenerateKey(rand.Reader)
	oldPub := oldKey.Public().(ed25519.PublicKey)
	if st, code, _ := shake(oldKey, map[string]any{"version": 1, "invite": invite, "secret": secret, "key": oldPub, "link": id.Encode(id.Link, id.New())}); st != http.StatusUpgradeRequired || code != "peer_outdated" {
		t.Fatalf("the secret itself: %d %s", st, code)
	}

	// B's proof, for its key and link.
	_, bKey, _ := ed25519.GenerateKey(rand.Reader)
	bPub := bKey.Public().(ed25519.PublicKey)
	bLink := id.Encode(id.Link, id.New())
	proof := InviteProof(secretHash(secret), bPub, bLink, invite)
	hs := Handshake{Version: ProtocolVersion, Invite: invite, Proof: proof, Key: bPub, Link: bLink}
	// Without a key of the handshake (a server of before M1): told to update,
	// and the invitation is not used.
	if st, code, _ := shake(bKey, hs); st != http.StatusUpgradeRequired || code != "peer_outdated" {
		t.Fatalf("no key of the handshake: %d %s", st, code)
	}
	bMeet, _ := ecdh.X25519().GenerateKey(rand.Reader)
	hs.MeetKey = bMeet.PublicKey().Bytes()

	// Someone who saw it go by, with a key of their own: refused, and the invitation still serves.
	_, eKey, _ := ed25519.GenerateKey(rand.Reader)
	stolen := hs
	stolen.Key = eKey.Public().(ed25519.PublicKey)
	if st, code, _ := shake(eKey, stolen); st != http.StatusConflict || code != "invite_unusable" {
		t.Fatalf("a proof for another key: %d %s", st, code)
	}
	// Nor for another link of the same key.
	other := hs
	other.Link = id.Encode(id.Link, id.New())
	if st, _, _ := shake(bKey, other); st != http.StatusConflict {
		t.Fatalf("a proof for another link: %d", st)
	}
	if st.made != nil {
		t.Fatal("a link was made")
	}

	st2, code, body := shake(bKey, hs)
	if st2 != http.StatusOK {
		t.Fatalf("B's own proof: %d %s", st2, code)
	}
	if bytes.Contains(body, secret) || strings.Contains(string(body), base64.StdEncoding.EncodeToString(secret)) {
		t.Fatal("the secret went out")
	}
	var ans HandshakeAnswer
	_ = json.Unmarshal(answer, &ans)
	shared, err := meetShared(bMeet, ans.MeetKey)
	if err != nil {
		t.Fatalf("the answer's key of the handshake: %v", err)
	}
	// Both sides draw the same seed, and the code alone does not give it
	// (security review of links v2, M1).
	if st.made == nil || !bytes.Equal(st.made.PeerKey, bPub) || !bytes.Equal(st.made.MeetSeed, LinkSeed(secretHash(secret), shared)) {
		t.Fatalf("link made: %+v", st.made)
	}
	if bytes.Equal(st.made.MeetSeed, LinkSeed(secretHash(secret), nil)) {
		t.Fatal("the seed comes from the code alone")
	}
	// Once.
	if st3, _, _ := shake(bKey, hs); st3 != http.StatusConflict {
		t.Fatalf("again: %d", st3)
	}
}

// A code of version 2 (a server before links v2) is known as such, so the
// page can say to update rather than "not a code".
func TestOldCodeSaysToUpdate(t *testing.T) {
	c := Code{KeyHash: make([]byte, 16), Secret: make([]byte, 16), Invite: make([]byte, 16), Addresses: []string{"https://a.example"}}
	code := c.Encode()
	if _, err := ParseCode("Rejoins-moi : " + code); err != nil {
		t.Fatalf("version 3: %v", err)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(code[len(codePrefix):])
	raw[0] = 2
	old := codePrefix + base64.RawURLEncoding.EncodeToString(raw)
	if _, err := ParseCode(old); err != ErrOldCode {
		t.Fatalf("version 2: %v", err)
	}
}
