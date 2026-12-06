package discovery

import (
	"crypto/ed25519"
	"net"
	"slices"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

// The announcement carries the fingerprint of the installation key, so that a phone or TV that
// pinned this server sees another one holding the address (audit V1, 6.6).
func TestAnnouncementCarriesTheFingerprint(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	r := records
	r.Fingerprint = Fingerprint(pub)
	if len(r.Fingerprint) != 32 {
		t.Fatalf("fingerprint %q", r.Fingerprint)
	}
	var m dnsmessage.Message
	if err := m.Unpack(r.answer(query(t, ServiceType, dnsmessage.TypePTR), net.IPv4(192, 168, 1, 134))); err != nil {
		t.Fatal(err)
	}
	var txt []string
	for _, a := range m.Answers {
		if b, ok := a.Body.(*dnsmessage.TXTResource); ok {
			txt = b.TXT
		}
	}
	if !slices.Contains(txt, "api=v1") || !slices.Contains(txt, "fp="+r.Fingerprint) {
		t.Fatalf("TXT %v", txt)
	}
	nonce := []byte("0123456789abcdef")
	proof := Proof(priv, nonce)
	if !VerifyProof(pub, nonce, proof) {
		t.Fatal("a proof does not verify")
	}
	other, _, _ := ed25519.GenerateKey(nil)
	if VerifyProof(other, nonce, proof) || VerifyProof(pub, []byte("another nonce..."), proof) {
		t.Fatal("a proof verifies for another key or nonce")
	}
}
