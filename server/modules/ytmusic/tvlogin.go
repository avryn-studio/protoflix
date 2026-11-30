package main

// Signing in as a TV does (RFC 8628): the module page shows a code, the
// administrator types it on google.com/device. A listener links their own
// account the same way, from the music page (viewers.go, ADR 0059). The tokens stay in the data
// folder sealed by the server (secret.seal, bound to this module: another
// module under the same system account cannot open them), are never shown,
// and are erased with the module's purge.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// The YouTube for TV application's, as yt-dlp 2024.10.22 used them.
const (
	tvClientID     = "861556708454-d6dlm3lh05idd8npek18k6be8ba3oc68.apps.googleusercontent.com"
	tvClientSecret = "SboVhoG9s0rNafixCSGGKXAT"
	tvScope        = "http://gdata.youtube.com https://www.googleapis.com/auth/youtube-paid-content"

	deviceEndpoint = "https://oauth2.googleapis.com/device/code"
	tokenEndpoint  = "https://oauth2.googleapis.com/token"
	// sealedFile holds the sign-in, sealed; accountFile is the clear copy
	// of modules before 1.0.8, sealed and removed at the first start.
	sealedFile  = "account.sealed"
	accountFile = "account.json"
)

// keeper seals and opens the sign-in through the server.
type keeper interface {
	seal(ctx context.Context, b []byte) ([]byte, error)
	open(ctx context.Context, b []byte) ([]byte, error)
}

// signIn is a signed-in account: refreshed before it expires.
type signIn struct {
	Access  string    `json:"access_token"`
	Type    string    `json:"token_type"`
	Refresh string    `json:"refresh_token"`
	Expires time.Time `json:"expires"`
	// Owner: the module's own account only, the server's account (its
	// pseudonym) whose suggestions it draws (ADR 0059). "" until one claims it.
	Owner string `json:"owner,omitempty"`
}

// pending is a sign-in under way: the code shown, until it is typed or expires.
type pending struct {
	Code, URL string
	Until     time.Time
	Err       string // the last attempt's failure, for the page
}

type accounts struct {
	dir  string
	http *http.Client
	// file is the sealed file's name: sealedFile for the module's own
	// account, the pseudonym's for a listener's (viewers.go).
	file string
	// parent gives the keeper: a listener's sign-in is sealed as the
	// module's own is.
	parent *accounts

	keepMu sync.Mutex
	keep   keeper // nil until the server answers: nothing is read or saved before

	mu      sync.Mutex
	pending *pending
	stop    context.CancelFunc
	asking  bool   // a code is being asked of Google
	failed  string // why the last ask failed, until the next
}

// ask starts a sign-in without waiting for Google: an action has 2 s, Google
// may take longer. The page shows the code when it comes.
func (a *accounts) ask(done func()) {
	a.mu.Lock()
	if a.asking {
		a.mu.Unlock()
		return
	}
	a.asking, a.failed = true, ""
	a.mu.Unlock()
	go func() {
		_, err := a.start(done)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.asking = false
		if err != nil {
			a.failed = err.Error()
		}
	}()
}

func postForm(ctx context.Context, c *http.Client, u string, body map[string]string) (int, map[string]any, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", u, bytes.NewReader(b))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.Do(req)
	if err != nil {
		return 0, nil, quiet(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var v map[string]any
	_ = json.Unmarshal(raw, &v)
	return res.StatusCode, v, nil
}

func (a *accounts) path() string {
	if a.file != "" {
		return filepath.Join(a.dir, a.file)
	}
	return filepath.Join(a.dir, sealedFile)
}

// own: the module's own account, the only one an older version kept in clear.
func (a *accounts) own() bool { return a.file == "" }

// useKeeper is given the server once it answers.
func (a *accounts) useKeeper(k keeper) {
	a.keepMu.Lock()
	defer a.keepMu.Unlock()
	a.keep = k
}

func (a *accounts) keeper() keeper {
	if a.parent != nil {
		return a.parent.keeper()
	}
	a.keepMu.Lock()
	defer a.keepMu.Unlock()
	return a.keep
}

// saved says whether a sign-in is kept, without opening it.
func (a *accounts) saved() bool {
	_, err := os.Stat(a.path())
	return err == nil
}

// load reads the saved sign-in, nil without one. A clear one left by an
// older version is sealed, and its clear copy removed.
func (a *accounts) load() *signIn {
	k := a.keeper()
	if k == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var b []byte
	clear := filepath.Join(a.dir, accountFile)
	if sealed, err := os.ReadFile(a.path()); err == nil {
		if b, err = k.open(ctx, sealed); err != nil {
			return nil
		}
	} else if !a.own() {
		return nil
	} else if b, err = os.ReadFile(clear); err != nil {
		return nil
	}
	var s signIn
	if json.Unmarshal(b, &s) != nil || s.Refresh == "" {
		return nil
	}
	if _, err := os.Stat(clear); err == nil && a.own() && a.save(&s) == nil {
		_ = os.Remove(clear)
	}
	return &s
}

// save seals the sign-in before it touches the disk.
func (a *accounts) save(s *signIn) error {
	k := a.keeper()
	if k == nil {
		return errors.New("le serveur ne répond pas encore : connexion non gardée")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	b, _ := json.Marshal(s)
	sealed, err := k.seal(ctx, b)
	if err != nil {
		return fmt.Errorf("le serveur ne scelle pas la connexion : %w", err)
	}
	if err := os.MkdirAll(a.dir, 0o700); err != nil {
		return err
	}
	tmp := a.path() + ".tmp"
	if err := os.WriteFile(tmp, sealed, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.path())
}

// forget signs out: the tokens are erased here. The authorisation stays on the
// Google account until it is revoked there.
func (a *accounts) forget() error {
	a.mu.Lock()
	if a.stop != nil {
		a.stop()
	}
	a.pending, a.stop, a.failed = nil, nil, ""
	a.mu.Unlock()
	return a.erase()
}

// erase removes the kept sign-in, sealed or clear.
func (a *accounts) erase() error {
	files := []string{a.path()}
	if a.own() {
		files = append(files, filepath.Join(a.dir, accountFile))
	}
	for _, f := range files {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func fromToken(v map[string]any, old *signIn) *signIn {
	s := &signIn{}
	if old != nil {
		*s = *old
	}
	s.Access, _ = v["access_token"].(string)
	s.Type, _ = v["token_type"].(string)
	if r, ok := v["refresh_token"].(string); ok && r != "" {
		s.Refresh = r
	}
	secs, _ := v["expires_in"].(float64)
	s.Expires = time.Now().Add(time.Duration(secs) * time.Second)
	return s
}

// start asks Google for a code and waits for it in the background. A sign-in
// already under way is shown again rather than replaced. Google is called
// without the lock: the page must render meanwhile.
func (a *accounts) start(done func()) (pending, error) {
	a.mu.Lock()
	if a.pending != nil && time.Now().Before(a.pending.Until) {
		p := *a.pending
		a.mu.Unlock()
		return p, nil
	}
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	st, v, err := postForm(ctx, a.http, deviceEndpoint, map[string]string{"client_id": tvClientID, "scope": tvScope})
	if err != nil {
		cancel()
		return pending{}, err
	}
	if st != 200 {
		cancel()
		return pending{}, fmt.Errorf("Google refuse la connexion (%d %v)", st, v["error"])
	}
	code, _ := v["user_code"].(string)
	device, _ := v["device_code"].(string)
	link, _ := v["verification_url"].(string)
	expires, _ := v["expires_in"].(float64)
	interval, _ := v["interval"].(float64)
	if code == "" || device == "" {
		cancel()
		return pending{}, errors.New("Google n'a pas donné de code")
	}
	if link == "" {
		link = "https://www.google.com/device"
	}
	p := &pending{Code: code, URL: link, Until: time.Now().Add(time.Duration(expires) * time.Second)}
	a.mu.Lock()
	if a.stop != nil {
		a.stop()
	}
	a.pending, a.stop = p, cancel
	a.mu.Unlock()
	go a.wait(ctx, cancel, p, device, time.Duration(max(interval, 5))*time.Second, done)
	return *p, nil
}

func (a *accounts) wait(ctx context.Context, cancel context.CancelFunc, p *pending, device string, every time.Duration, done func()) {
	defer cancel()
	defer done()
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
		if time.Now().After(p.Until) {
			a.finish(p, "le code a expiré sans être saisi")
			return
		}
		st, v, err := postForm(ctx, a.http, tokenEndpoint, map[string]string{"client_id": tvClientID, "client_secret": tvClientSecret,
			"device_code": device, "grant_type": "urn:ietf:params:oauth:grant-type:device_code"})
		if err != nil {
			continue
		}
		if st == 200 {
			if err := a.save(fromToken(v, nil)); err != nil {
				a.finish(p, err.Error())
				return
			}
			a.finish(p, "")
			return
		}
		switch e, _ := v["error"].(string); e {
		case "authorization_pending":
		case "slow_down":
			every += 5 * time.Second
		case "access_denied":
			a.finish(p, "la connexion a été refusée sur le compte Google")
			return
		default:
			a.finish(p, fmt.Sprintf("Google refuse la connexion (%s)", e))
			return
		}
	}
}

func (a *accounts) finish(p *pending, failure string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pending != p {
		return
	}
	if failure == "" {
		a.pending = nil
	} else {
		p.Err = failure
		p.Until = time.Now()
	}
}

// current is the sign-in under way, if any, whether a code is being asked,
// and whether one is saved.
func (a *accounts) current() (p *pending, asking bool, saved bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pending != nil {
		cp := *a.pending
		p = &cp
	} else if a.failed != "" {
		p = &pending{Err: a.failed}
	}
	return p, a.asking, a.saved()
}

// bearer is the Authorization header of a signed-in account, renewed a minute
// before it expires; "" without an account.
func (t *tvAccount) bearer(ctx context.Context, h *http.Client) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.auth == nil {
		return "", nil
	}
	if time.Until(t.auth.Expires) > time.Minute && t.auth.Access != "" {
		return t.auth.Type + " " + t.auth.Access, nil
	}
	st, v, err := postForm(ctx, h, tokenEndpoint, map[string]string{"client_id": tvClientID, "client_secret": tvClientSecret,
		"refresh_token": t.auth.Refresh, "grant_type": "refresh_token"})
	if err != nil {
		return "", err
	}
	if st != 200 {
		if e, _ := v["error"].(string); e == "invalid_grant" {
			// Revoked on the Google account, or too old: back to no account.
			t.auth = nil
			if t.acc != nil {
				_ = t.acc.erase()
			}
			if t.listener {
				return "", errors.New("la liaison à votre compte YouTube a été retirée : liez-le de nouveau depuis la musique")
			}
			return "", errors.New("la connexion au compte YouTube a été retirée : reconnectez-le depuis la page du module")
		}
		return "", fmt.Errorf("Google ne renouvelle pas la connexion (%d %v)", st, v["error"])
	}
	t.auth = fromToken(v, t.auth)
	if t.acc != nil {
		_ = t.acc.save(t.auth)
	}
	return t.auth.Type + " " + t.auth.Access, nil
}

// useAccount loads the saved sign-in of the module's own account, or drops it.
func (c *Client) useAccount(s *signIn) { c.me.set(s) }
