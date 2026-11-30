package notify_test

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/notify"
	"protoflix/server/internal/platform/id"
)

// The relay (relay/relay_test.go) checks the same vector: both ends sign and
// verify the same bytes.
func TestSignatureVectorMatchesTheRelay(t *testing.T) {
	key := ed25519.NewKeyFromSeed(make([]byte, 32))
	sig := ed25519.Sign(key, notify.SignedBytes("1700000000", []byte(`{"handle":"h","payload":"cA=="}`)))
	if got := hex.EncodeToString(sig); got != signatureVector {
		t.Fatalf("signature vector changed: %s", got)
	}
}

const signatureVector = "6d1f1561dc0b6874d843be886574c341bb8ffe8ac47b8188c6c0859afe291990e875086d44c40195f0eb14d07cb7282e55f4797d4d32500fa7c706271065f00b"

type fakeTargets struct {
	mu      sync.Mutex
	list    []notify.Target
	removed []id.ID
}

func (f *fakeTargets) Put(context.Context, notify.Target) error { return nil }
func (f *fakeTargets) Remove(_ context.Context, d id.ID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, d)
	return nil
}
func (f *fakeTargets) For(context.Context, *id.ID) ([]notify.Target, error) { return f.list, nil }

// A relay as relay/relay.go checks: the installation's signature over the time
// and the body. It answers 410 for the handle "gone".
type fakeRelay struct {
	mu   sync.Mutex
	got  map[string][]string // handle → payloads
	keys map[string]bool     // installation keys seen
	down bool                // answers 502, as when FCM cannot be reached
}

func (f *fakeRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	pub, _ := base64.StdEncoding.DecodeString(r.Header.Get("X-Protoflix-Install"))
	sig, _ := base64.StdEncoding.DecodeString(r.Header.Get("X-Protoflix-Signature"))
	if len(pub) != ed25519.PublicKeySize || !ed25519.Verify(pub, notify.SignedBytes(r.Header.Get("X-Protoflix-Time"), body), sig) {
		http.Error(w, "bad signature", http.StatusUnauthorized)
		return
	}
	var in struct{ Handle, Payload string }
	json.Unmarshal(body, &in)
	f.mu.Lock()
	down := f.down
	f.mu.Unlock()
	if down {
		http.Error(w, `{"code":"delivery_failed"}`, http.StatusBadGateway)
		return
	}
	if in.Handle == "gone-handle-01" {
		w.WriteHeader(http.StatusGone)
		return
	}
	f.mu.Lock()
	f.got[in.Handle] = append(f.got[in.Handle], in.Payload)
	f.keys[string(pub)] = true
	f.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// open decrypts as the phone does.
func open(t *testing.T, key []byte, handle, payload string) notify.Message {
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := aes.NewCipher(key)
	aead, _ := cipher.NewGCM(block)
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], []byte(handle))
	if err != nil {
		t.Fatalf("the phone cannot open it: %v", err)
	}
	var m notify.Message
	if err := json.Unmarshal(plain, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestPushIsSealedForThePhoneAndSignedForTheRelay(t *testing.T) {
	relay := &fakeRelay{got: map[string][]string{}, keys: map[string]bool{}}
	srv := httptest.NewServer(relay)
	defer srv.Close()
	phoneKey := make([]byte, 32)
	for i := range phoneKey {
		phoneKey[i] = byte(i)
	}
	phone := notify.Target{Device: id.New(), Account: id.New(), Handle: "phone-handle-01", Key: phoneKey}
	gone := notify.Target{Device: id.New(), Account: id.New(), Handle: "gone-handle-01", Key: phoneKey}
	targets := &fakeTargets{list: []notify.Target{phone, gone}}
	install, err := notify.LoadOrCreateInstallKey(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := notify.NewPusher(srv.URL, install, targets, nil)

	n := notify.Notification{ID: id.New(), Kind: notify.GuardianAlert, Params: map[string]string{"kind": "disk_absent", "severity": "critical"}, At: time.Now().UTC()}
	p.Push(context.Background(), n)
	if len(relay.got[phone.Handle]) != 1 {
		t.Fatalf("payloads for the phone: %d", len(relay.got[phone.Handle]))
	}
	m := open(t, phoneKey, phone.Handle, relay.got[phone.Handle][0])
	if m.Kind != notify.GuardianAlert || m.Params["kind"] != "disk_absent" || m.ID != id.Encode(id.Notification, n.ID) {
		t.Fatalf("the phone reads: %+v", m)
	}
	// Under another handle, the same ciphertext does not open: the handle is bound in.
	raw, _ := base64.StdEncoding.DecodeString(relay.got[phone.Handle][0])
	block, _ := aes.NewCipher(phoneKey)
	aead, _ := cipher.NewGCM(block)
	if _, err := aead.Open(nil, raw[:12], raw[12:], []byte("another-handle")); err == nil {
		t.Fatal("the payload opened under another handle")
	}
	if len(targets.removed) != 1 || targets.removed[0] != gone.Device {
		t.Fatalf("a gone handle must be forgotten: %v", targets.removed)
	}

	// The same kind again within ten minutes: one notification is enough.
	targets.list = []notify.Target{phone}
	p.Push(context.Background(), notify.Notification{ID: id.New(), Kind: notify.GuardianAlert, At: time.Now()})
	p.Push(context.Background(), notify.Notification{ID: id.New(), Kind: notify.JobFailed, At: time.Now()})
	if len(relay.got[phone.Handle]) != 2 {
		t.Fatalf("after a second alert and a failed task: %d payloads, want 2", len(relay.got[phone.Handle]))
	}
	// A push the relay refused does not count toward the pause: the next one goes.
	relay.mu.Lock()
	relay.down = true
	relay.mu.Unlock()
	p.Push(context.Background(), notify.Notification{ID: id.New(), Kind: notify.UpdateAvailable, At: time.Now()})
	relay.mu.Lock()
	relay.down = false
	relay.mu.Unlock()
	p.Push(context.Background(), notify.Notification{ID: id.New(), Kind: notify.UpdateAvailable, At: time.Now()})
	if len(relay.got[phone.Handle]) != 3 {
		t.Fatalf("after a refused then a delivered update: %d payloads, want 3", len(relay.got[phone.Handle]))
	}
	if len(relay.keys) != 1 {
		t.Fatal("one installation, one key")
	}
}

func TestTheInstallationKeyIsKept(t *testing.T) {
	dir := t.TempDir()
	a, err := notify.LoadOrCreateInstallKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := notify.LoadOrCreateInstallKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Equal(b) {
		t.Fatal("a second start made another key: every phone would have to register again")
	}
}
