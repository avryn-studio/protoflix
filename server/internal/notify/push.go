package notify

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"protoflix/server/internal/installkey"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
)

// Target is a phone that receives push: its handle at the relay and its key.
type Target struct {
	Device  id.ID
	Account id.ID
	Handle  string
	Key     []byte // 32 bytes, AES-256-GCM
}

// Targets keeps the phones' registrations; the key is sealed at rest by the implementation.
type Targets interface {
	Put(ctx context.Context, t Target) error
	Remove(ctx context.Context, device id.ID) error
	// For returns the phones of an account, or of every active administrator when account is nil.
	For(ctx context.Context, account *id.ID) ([]Target, error)
}

// Pusher sends notifications through the relay (ADR 0034): encrypted for the
// phone, signed by this installation. The relay reads neither.
type Pusher struct {
	relay   string
	install ed25519.PrivateKey
	targets Targets
	client  *http.Client
	log     *slog.Logger
	now     func() time.Time
	// succession: the acts of succession of the installation key, as a header (ADR 0066).
	succession string

	mu   sync.Mutex
	last map[string]time.Time // device/kind → last push, for the ten-minute pause
}

// Coalesce is the pause between two pushes of the same kind to the same
// phone: a disk that flaps is one notification, the rest is read on opening.
const Coalesce = 10 * time.Minute

// NewPusher sends to the relay at url (https://push.example), signing with install.
func NewPusher(url string, install ed25519.PrivateKey, targets Targets, log *slog.Logger) *Pusher {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Pusher{relay: strings.TrimRight(url, "/"), install: install, targets: targets, log: log, now: time.Now,
		client: &http.Client{Timeout: 15 * time.Second}, last: map[string]time.Time{}}
}

// Message is what the phone decrypts: the notification as the API gives it.
type Message = View

// Push sends n to every phone that should hear of it. Errors are logged: the
// phones' periodic check is still there.
func (p *Pusher) Push(ctx context.Context, n Notification) {
	targets, err := p.targets.For(ctx, n.Account)
	if err != nil {
		p.log.WarnContext(ctx, "push: targets unread", slog.Any("error", err))
		return
	}
	plain, err := json.Marshal(Message{ID: id.Encode(id.Notification, n.ID), Kind: n.Kind, Params: n.Params, At: n.At})
	if err != nil {
		return
	}
	for _, t := range targets {
		if !p.due(t.Device, n.Kind) {
			continue
		}
		err := p.send(ctx, t, plain)
		if err == nil {
			p.sent(t.Device, n.Kind)
		}
		switch {
		case errors.Is(err, errGone):
			// The phone left (app removed, token renewed): it registers again when it comes back.
			if err := p.targets.Remove(ctx, t.Device); err != nil {
				p.log.WarnContext(ctx, "push: target not removed", slog.Any("error", err))
			}
		case err != nil:
			p.log.WarnContext(ctx, "push: not sent", slog.String("kind", n.Kind), slog.Any("error", err))
		}
	}
}

// due: nothing of this kind reached this phone in the last ten minutes. Only
// a delivered push counts: one the relay could not pass on blocks nothing.
func (p *Pusher) due(device id.ID, kind string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	at, ok := p.last[device.String()+"/"+kind]
	return !ok || p.now().Sub(at) >= Coalesce
}

func (p *Pusher) sent(device id.ID, kind string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.last[device.String()+"/"+kind] = p.now()
}

var errGone = errors.New("push: handle gone")

// Seal encrypts plain for a phone: AES-256-GCM under its key, the handle as
// associated data, the nonce first. Base64 for the relay.
func Seal(key []byte, handle string, plain []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(aead.Seal(nonce, nonce, plain, []byte(handle))), nil
}

// SignedBytes is what the relay checks the signature over (relay/relay.go).
func SignedBytes(stamp string, body []byte) []byte {
	return append([]byte("protoflix-relay-v1\n"+stamp+"\n"), body...)
}

func (p *Pusher) send(ctx context.Context, t Target, plain []byte) error {
	payload, err := Seal(t.Key, t.Handle, plain)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]string{"handle": t.Handle, "payload": payload})
	stamp := strconv.FormatInt(p.now().Unix(), 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.relay+"/v1/send", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Protoflix-Install", base64.StdEncoding.EncodeToString(p.install.Public().(ed25519.PublicKey)))
	req.Header.Set("X-Protoflix-Time", stamp)
	req.Header.Set("X-Protoflix-Signature", base64.StdEncoding.EncodeToString(ed25519.Sign(p.install, SignedBytes(stamp, body))))
	if p.succession != "" {
		// The relay ties a phone bound to an older key to this one (ADR 0066).
		req.Header.Set("X-Protoflix-Succession", p.succession)
	}
	res, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(res.Body, 4<<10))
	switch res.StatusCode {
	case http.StatusNoContent, http.StatusOK:
		return nil
	case http.StatusGone, http.StatusForbidden: // forbidden: the handle belongs to another installation
		return errGone
	}
	return fmt.Errorf("relay: %d %s", res.StatusCode, strings.TrimSpace(string(answer)))
}

// LoadOrCreateInstallKey returns this installation's signing key, kept in
// dir/push-install.key (an Ed25519 seed, readable by the server only). The
// relay ties each phone to the first installation that writes to it: a new
// key means phones register again.
func LoadOrCreateInstallKey(dir string) (ed25519.PrivateKey, error) {
	if err := installkey.CheckPending(dir); err != nil {
		return nil, err
	}
	// As the secrets key: written whole then put in place, readable by the server only (audit V1, 7.2).
	seed, err := secretbox.LoadOrCreateFile(dir, installkey.File, ed25519.SeedSize)
	if err != nil {
		return nil, fmt.Errorf("push: installation key: %w", err)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// SetSuccession gives the acts of succession of the installation key, in
// the form of the header (installkey.Header), sent with each push.
func (p *Pusher) SetSuccession(h string) { p.succession = h }
