package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakePlatform struct {
	mu   sync.Mutex
	sent []string // token|payload
	gone map[string]bool
}

func (f *fakePlatform) Send(_ context.Context, token, payload string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.gone[token] {
		return ErrGone
	}
	f.sent = append(f.sent, token+"|"+payload)
	return nil
}

type env struct {
	t    *testing.T
	srv  *httptest.Server
	fake *fakePlatform
	r    *Relay
	dir  string
}

func newEnv(t *testing.T) *env {
	dir := t.TempDir()
	store, err := OpenStore(filepath.Join(dir, "handles.json"))
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakePlatform{gone: map[string]bool{}}
	r := NewRelay(store, map[string]Platform{"fcm": fake}, nil)
	srv := httptest.NewServer(r.Handler())
	t.Cleanup(srv.Close)
	return &env{t: t, srv: srv, fake: fake, r: r, dir: dir}
}

func (e *env) register(token string) string {
	res, err := http.Post(e.srv.URL+"/v1/handles", "application/json", strings.NewReader(`{"platform":"fcm","token":"`+token+`"}`))
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	var out struct{ Handle string }
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&out) != nil {
		e.t.Fatalf("register: %d", res.StatusCode)
	}
	return out.Handle
}

type install struct {
	pub  ed25519.PublicKey
	priv ed25519.PrivateKey
}

func newInstall(t *testing.T) install {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return install{pub, priv}
}

// send signs as an installation does; at shifts the clock it claims.
func (e *env) send(in install, handle, payload string, at time.Time) int {
	return e.sendWith(in, handle, payload, at, "")
}

// sendWith sends the acts of succession too (X-Protoflix-Succession).
func (e *env) sendWith(in install, handle, payload string, at time.Time, succession string) int {
	body := `{"handle":"` + handle + `","payload":"` + payload + `"}`
	stamp := strconv.FormatInt(at.Unix(), 10)
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/v1/send", strings.NewReader(body))
	req.Header.Set("X-Protoflix-Install", base64.StdEncoding.EncodeToString(in.pub))
	req.Header.Set("X-Protoflix-Time", stamp)
	req.Header.Set("X-Protoflix-Signature", base64.StdEncoding.EncodeToString(ed25519.Sign(in.priv, SignedBytes(stamp, []byte(body)))))
	if succession != "" {
		req.Header.Set("X-Protoflix-Succession", succession)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

var payload = base64.StdEncoding.EncodeToString([]byte("ciphertext the relay cannot read"))

func TestAHandleBelongsToTheFirstInstallationThatWrites(t *testing.T) {
	e := newEnv(t)
	h := e.register("token-of-a-phone-0001")
	mine, other := newInstall(t), newInstall(t)
	if code := e.send(mine, h, payload, time.Now()); code != http.StatusNoContent {
		t.Fatalf("first send: %d", code)
	}
	if code := e.send(other, h, payload, time.Now()); code != http.StatusForbidden {
		t.Fatalf("another installation wrote to the handle: %d", code)
	}
	if len(e.fake.sent) != 1 || e.fake.sent[0] != "token-of-a-phone-0001|"+payload {
		t.Fatalf("delivered: %v", e.fake.sent)
	}
	// The binding survives a restart of the relay.
	store, err := OpenStore(filepath.Join(e.dir, "handles.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Bind(h, other.pub, nil, time.Now()); err != ErrNotYours {
		t.Fatalf("after a restart: %v", err)
	}
}

func TestSignaturesAreChecked(t *testing.T) {
	e := newEnv(t)
	h := e.register("token-of-a-phone-0002")
	in := newInstall(t)
	if code := e.send(in, h, payload, time.Now().Add(-10*time.Minute)); code != http.StatusUnauthorized {
		t.Fatalf("an old request passed: %d", code)
	}
	// A body changed after signing.
	body := `{"handle":"` + h + `","payload":"` + payload + `"}`
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/v1/send", strings.NewReader(strings.Replace(body, payload, base64.StdEncoding.EncodeToString([]byte("other")), 1)))
	req.Header.Set("X-Protoflix-Install", base64.StdEncoding.EncodeToString(in.pub))
	req.Header.Set("X-Protoflix-Time", stamp)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(in.priv, SignedBytes(stamp, []byte(body))))
	req.Header.Set("X-Protoflix-Signature", sig)
	res, _ := http.DefaultClient.Do(req)
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a changed body passed: %d", res.StatusCode)
	}
	// The same signed request, twice: the second is a replay.
	send := func() int {
		req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/v1/send", strings.NewReader(body))
		req.Header.Set("X-Protoflix-Install", base64.StdEncoding.EncodeToString(in.pub))
		req.Header.Set("X-Protoflix-Time", stamp)
		req.Header.Set("X-Protoflix-Signature", sig)
		res, _ := http.DefaultClient.Do(req)
		res.Body.Close()
		return res.StatusCode
	}
	if code := send(); code != http.StatusNoContent {
		t.Fatalf("signed request: %d", code)
	}
	if code := send(); code != http.StatusUnauthorized {
		t.Fatalf("replay passed: %d", code)
	}
}

func TestLimits(t *testing.T) {
	e := newEnv(t)
	h := e.register("token-of-a-phone-0003")
	in := newInstall(t)
	big := base64.StdEncoding.EncodeToString(make([]byte, maxPayload+1))
	if code := e.send(in, h, big, time.Now()); code != http.StatusBadRequest {
		t.Fatalf("an oversized payload passed: %d", code)
	}
	sent := 0
	for i := 0; i < toPerMinute+5; i++ {
		// Each real message differs (a fresh nonce): so do these, or the second would be a replay.
		p := base64.StdEncoding.EncodeToString([]byte("message " + strconv.Itoa(i)))
		if e.send(in, h, p, time.Now()) == http.StatusNoContent {
			sent++
		}
	}
	if sent != toPerMinute {
		t.Fatalf("a handle got %d messages in a minute, limit %d", sent, toPerMinute)
	}
}

func TestADeadTokenIsForgotten(t *testing.T) {
	e := newEnv(t)
	h := e.register("token-of-a-phone-0004")
	e.fake.gone["token-of-a-phone-0004"] = true
	in := newInstall(t)
	if code := e.send(in, h, payload, time.Now()); code != http.StatusGone {
		t.Fatalf("dead token: %d", code)
	}
	if code := e.send(in, h, base64.StdEncoding.EncodeToString([]byte("next")), time.Now()); code != http.StatusGone {
		t.Fatalf("after: %d", code)
	}
	if e.r.store.Len() != 0 {
		t.Fatal("the handle was kept")
	}
}

func TestUnknownPlatformsAreRefused(t *testing.T) {
	e := newEnv(t)
	res, _ := http.Post(e.srv.URL+"/v1/handles", "application/json", strings.NewReader(`{"platform":"apns","token":"0123456789abcdef0123"}`))
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("apns before it exists: %d", res.StatusCode)
	}
}

// FCM: the relay signs its own OAuth assertion, exchanges it, and sends a data message.
func TestFCMSendsADataMessage(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	var tokens, messages int
	var last map[string]any
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			r.ParseForm()
			parts := strings.Split(r.Form.Get("assertion"), ".")
			if len(parts) != 3 || r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
				http.Error(w, "bad", 400)
				return
			}
			tokens++
			fmt.Fprint(w, `{"access_token":"access-1","expires_in":3600}`)
		case r.URL.Path == "/v1/projects/protoflix-test/messages:send":
			if r.Header.Get("Authorization") != "Bearer access-1" {
				http.Error(w, "no", 401)
				return
			}
			raw, _ := io.ReadAll(r.Body)
			json.Unmarshal(raw, &last)
			if strings.Contains(string(raw), "dead-token") {
				w.WriteHeader(404)
				fmt.Fprint(w, `{"error":{"status":"NOT_FOUND","details":[{"errorCode":"UNREGISTERED"}]}}`)
				return
			}
			messages++
			fmt.Fprint(w, `{"name":"projects/protoflix-test/messages/1"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer google.Close()
	account := map[string]string{"project_id": "protoflix-test", "client_email": "relay@protoflix-test.iam.gserviceaccount.com",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), "token_uri": google.URL + "/token"}
	raw, _ := json.Marshal(account)
	path := filepath.Join(t.TempDir(), "sa.json")
	os.WriteFile(path, raw, 0o600)
	fcm, err := NewFCM(path, google.Client())
	if err != nil {
		t.Fatal(err)
	}
	fcm.Endpoint = google.URL
	for i := 0; i < 2; i++ {
		if err := fcm.Send(context.Background(), "live-token", "c2VjcmV0"); err != nil {
			t.Fatal(err)
		}
	}
	if tokens != 1 || messages != 2 {
		t.Fatalf("oauth exchanges %d (want 1, then reused), messages %d", tokens, messages)
	}
	msg := last["message"].(map[string]any)
	if msg["token"] != "live-token" || msg["data"].(map[string]any)["p"] != "c2VjcmV0" || msg["android"].(map[string]any)["priority"] != "high" {
		t.Fatalf("message: %v", msg)
	}
	if err := fcm.Send(context.Background(), "dead-token", "c2VjcmV0"); err != ErrGone {
		t.Fatalf("unregistered token: %v", err)
	}
}

// The server (server/internal/notify/push_test.go) signs the same vector: both
// ends sign and verify the same bytes.
func TestSignatureVectorMatchesTheServer(t *testing.T) {
	key := ed25519.NewKeyFromSeed(make([]byte, 32))
	sig := ed25519.Sign(key, SignedBytes("1700000000", []byte(`{"handle":"h","payload":"cA=="}`)))
	if got := hex.EncodeToString(sig); got != "6d1f1561dc0b6874d843be886574c341bb8ffe8ac47b8188c6c0859afe291990e875086d44c40195f0eb14d07cb7282e55f4797d4d32500fa7c706271065f00b" {
		t.Fatalf("signature vector changed: %s", got)
	}
}

// successionHeader: the act by which from gave its place to to, as the
// server sends it (its installkey package).
func successionHeader(from install, to ed25519.PublicKey) string {
	var at [8]byte
	binary.BigEndian.PutUint64(at[:], 1797000000)
	sig := ed25519.Sign(from.priv, append(append(append([]byte(successionDomain), from.pub...), to...), at[:]...))
	b, _ := json.Marshal([]map[string]any{{"from": "ed25519:" + base64.StdEncoding.EncodeToString(from.pub),
		"to": "ed25519:" + base64.StdEncoding.EncodeToString(to), "at": 1797000000, "sig": base64.StdEncoding.EncodeToString(sig)}})
	return base64.RawURLEncoding.EncodeToString(b)
}

// An installation that changed its key keeps its phones: the act of
// succession, signed by the key the handle is bound to, passes the handle to
// the new key. Without it, or with an act signed by another key, refused.
func TestAHandleFollowsTheInstallationsNewKey(t *testing.T) {
	e := newEnv(t)
	h := e.register("token-of-a-phone-0009")
	old, next, thief := newInstall(t), newInstall(t), newInstall(t)
	if code := e.send(old, h, payloadN(1), time.Now()); code != http.StatusNoContent {
		t.Fatalf("first send: %d", code)
	}
	if code := e.send(next, h, payloadN(2), time.Now()); code != http.StatusForbidden {
		t.Fatalf("a new key without its act: %d", code)
	}
	if code := e.sendWith(thief, h, payloadN(3), time.Now(), successionHeader(next, thief.pub)); code != http.StatusForbidden {
		t.Fatalf("an act signed by a key the handle is not bound to: %d", code)
	}
	if code := e.sendWith(next, h, payloadN(4), time.Now(), successionHeader(old, next.pub)); code != http.StatusNoContent {
		t.Fatalf("the new key with its act: %d", code)
	}
	if code := e.send(old, h, payloadN(5), time.Now()); code != http.StatusForbidden {
		t.Fatalf("the old key after the handle passed on: %d", code)
	}
	store, err := OpenStore(filepath.Join(e.dir, "handles.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Bind(h, next.pub, nil, time.Now()); err != nil {
		t.Fatalf("kept over a restart: %v", err)
	}
}

func payloadN(n int) string {
	return base64.StdEncoding.EncodeToString([]byte("ciphertext " + strconv.Itoa(n)))
}
