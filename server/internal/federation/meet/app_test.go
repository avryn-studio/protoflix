package meet

import (
	"bytes"
	"crypto/sha256"
	"testing"
)

// A device's token changes every hour, differs from any other device's, and
// tells nothing of the key it draws for QUIC (ADR 0067).
func TestAppToken(t *testing.T) {
	a := sha256.Sum256([]byte("secret of a phone"))
	b := sha256.Sum256([]byte("secret of a TV"))
	if first, again := AppToken(a[:], 100), AppToken(a[:], 100); first != again {
		t.Fatal("not the same token for the same hour")
	}
	if AppToken(a[:], 100) == AppToken(a[:], 101) {
		t.Fatal("the token does not change with the hour")
	}
	if AppToken(a[:], 100) == AppToken(b[:], 100) {
		t.Fatal("two devices share a token")
	}
	if AppToken(a[:], 100) == InviteToken(a[:], 100) {
		t.Fatal("a device's token is an invitation's")
	}
	if !bytes.Equal(AppKey(a[:]), AppKey(a[:])) || bytes.Equal(AppKey(a[:]), AppKey(b[:])) {
		t.Fatal("the device's key is not its own")
	}
}

func TestAppPort(t *testing.T) {
	hash := []byte("a device's secret hash, 32 bytes")
	p := AppPort(hash, 500000)
	if p < 33000 || p >= 61000 {
		t.Fatalf("port %d out of its range", p)
	}
	if AppPort(hash, 500000) != p {
		t.Fatal("not the same port within the hour")
	}
	same := 0
	for h := int64(500001); h < 500025; h++ {
		if AppPort(hash, h) == p {
			same++
		}
	}
	if same > 1 {
		t.Fatalf("the port hardly changes with the hour (%d of 24)", same)
	}
}
