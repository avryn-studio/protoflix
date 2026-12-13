// Package megadebrid is the Mega-Debrid provider (ADR 0017), after the
// public API page https://www.mega-debrid.eu/index.php?page=api (read on
// 2026-11-05): every call is api.php?action=…, answers JSON with
// "response_code" ("ok" or an error) and "response_text". Only premium
// accounts may use it; more than 4 failed logins or 50 requests a second
// ban the IP for some minutes, so calls are spaced and logins never retried.
package megadebrid

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/debrid"
)

// Host is the API host.
const Host = "www.mega-debrid.eu"

const base = "https://" + Host + "/api.php"

// Transport makes the calls: net.fetch in the confined module. A nil form is a
// GET. Errors must not carry the query, which holds the password.
type Transport func(ctx context.Context, rawURL string, form url.Values) (status int, body []byte, err error)

// Client calls the Mega-Debrid API.
type Client struct {
	do Transport
	// Base overrides the API URL (tests).
	Base string
	// MinInterval spaces the calls: too many in a second ban the address.
	MinInterval time.Duration

	mu   sync.Mutex
	next time.Time
}

// New returns a client.
func New(do Transport) *Client { return &Client{do: do, MinInterval: 250 * time.Millisecond} }

var _ debrid.Provider = (*Client)(nil)

// call waits for its turn, then calls.
func (c *Client) call(ctx context.Context, rawURL string, form url.Values) (int, []byte, error) {
	c.mu.Lock()
	now := time.Now()
	at := c.next
	if at.Before(now) {
		at = now
	}
	c.next = at.Add(c.MinInterval)
	c.mu.Unlock()
	if d := time.Until(at); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		}
	}
	return c.do(ctx, rawURL, form)
}

func (c *Client) url(action string, q url.Values) string {
	b := base
	if c.Base != "" {
		b = c.Base
	}
	if q == nil {
		q = url.Values{}
	}
	q.Set("action", action)
	return b + "?" + q.Encode()
}

// answer is the common envelope; other fields are decoded per action.
type answer struct {
	Code string `json:"response_code"`
	Text string `json:"response_text"`
}

func (c *Client) decode(status int, body []byte, v any) error {
	if status >= 500 {
		return &debrid.Error{Code: debrid.CodeUnavailable, Msg: fmt.Sprintf("Mega-Debrid ne répond pas (HTTP %d)", status)}
	}
	var a answer
	if err := json.Unmarshal(body, &a); err != nil {
		return &debrid.Error{Code: debrid.CodeUnavailable, Msg: "réponse illisible de Mega-Debrid"}
	}
	if a.Code != "ok" {
		return refusal(a)
	}
	if v != nil {
		if err := json.Unmarshal(body, v); err != nil {
			return &debrid.Error{Code: debrid.CodeUnavailable, Msg: "réponse inattendue de Mega-Debrid"}
		}
	}
	return nil
}

func refusal(a answer) error {
	text := strings.TrimSpace(a.Text)
	if text == "" {
		text = a.Code
	}
	lower := strings.ToLower(text + " " + a.Code)
	switch {
	case strings.Contains(lower, "token"):
		return &debrid.Error{Code: debrid.CodeTokenExpired, Msg: "Session Mega-Debrid expirée : reliez le compte."}
	case strings.Contains(lower, "login") || strings.Contains(lower, "password"):
		return &debrid.Error{Code: debrid.CodeBadCredentials, Msg: "Identifiant ou mot de passe Mega-Debrid refusé."}
	case strings.Contains(lower, "vip") || strings.Contains(lower, "premium"):
		return &debrid.Error{Code: debrid.CodeNotPremium, Msg: "Ce compte Mega-Debrid n’est pas premium."}
	case strings.Contains(lower, "no server available") || strings.Contains(lower, "aucun serveur disponible") ||
		strings.Contains(lower, "try again later") || strings.Contains(lower, "réessayez plus tard"):
		// Its servers for this host are busy for now, while it lists the
		// host as up: tried again later, not refused for good (2026-12-11).
		return &debrid.Error{Code: debrid.CodeUnavailable, Reason: debrid.ReasonHostBusy,
			Msg: "Mega-Debrid n’a pas de serveur libre pour cet hébergeur pour l’instant : nouvel essai plus tard."}
	}
	if len(text) > 200 {
		text = text[:200]
	}
	return &debrid.Error{Code: debrid.CodeRefused, Msg: "Mega-Debrid : " + text}
}

func transport(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return &debrid.Error{Code: debrid.CodeUnavailable, Msg: "Mega-Debrid injoignable : " + err.Error()}
}

// Connect logs in (connectUser). The API takes the login and password in
// the query string; the transport strips queries from its errors, and nothing
// here logs the URL.
func (c *Client) Connect(ctx context.Context, login, password string) (string, debrid.Account, error) {
	status, body, err := c.call(ctx, c.url("connectUser", url.Values{"login": {login}, "password": {password}}), nil)
	if err != nil {
		return "", debrid.Account{}, transport(err)
	}
	var out struct {
		Token  string          `json:"token"`
		VIPEnd json.RawMessage `json:"vip_end"`
		Email  string          `json:"email"`
	}
	if err := c.decode(status, body, &out); err != nil {
		return "", debrid.Account{}, err
	}
	if out.Token == "" {
		return "", debrid.Account{}, &debrid.Error{Code: debrid.CodeUnavailable, Msg: "Mega-Debrid n’a pas donné de jeton"}
	}
	a := debrid.Account{Name: login}
	if ts := number(out.VIPEnd); ts > 0 {
		t := time.Unix(int64(ts), 0).UTC()
		a.PremiumUntil = &t
		if t.Before(time.Now()) {
			return "", a, &debrid.Error{Code: debrid.CodeNotPremium, Msg: "L’abonnement premium de ce compte Mega-Debrid a expiré."}
		}
	}
	return out.Token, a, nil
}

// Unlock debrids a hoster link (getLink).
func (c *Client) Unlock(ctx context.Context, token, link string) (string, error) {
	status, body, err := c.call(ctx, c.url("getLink", url.Values{"token": {token}}), url.Values{"link": {link}})
	if err != nil {
		return "", transport(err)
	}
	var out struct {
		Link string `json:"debridLink"`
	}
	if err := c.decode(status, body, &out); err != nil {
		return "", err
	}
	// Some answers quote the link; keep only a plain http(s) URL.
	l := strings.Trim(strings.TrimSpace(out.Link), `"`)
	if u, err := url.Parse(l); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", &debrid.Error{Code: debrid.CodeRefused, Msg: "Mega-Debrid n’a pas renvoyé de lien direct"}
	}
	return l, nil
}

var _ debrid.HosterLister = (*Client)(nil)

// Hosters lists the file hosts Mega-Debrid unlocks (getHostersList, no
// account needed), with their domains and state. Streaming sites are left
// out: the route they would take is the hosters'. A state other than "up"
// (none: an older answer) is a host Mega-Debrid does not serve now; "up"
// proves little: every host was "up" on 2026-12-12 while it had no server for
// one. The quotas come from its public page (quotas.go), unknown without it.
func (c *Client) Hosters(ctx context.Context) ([]debrid.Hoster, error) {
	status, body, err := c.call(ctx, c.url("getHostersList", nil), nil)
	if err != nil {
		return nil, transport(err)
	}
	var out struct {
		Hosters []struct {
			Name    string   `json:"name"`
			Label   string   `json:"url"` // despite its key, the name shown ("1Fichier")
			Type    string   `json:"type"`
			Domains []string `json:"domains"`
			Status  string   `json:"status"`
		} `json:"hosters"`
	}
	if err := c.decode(status, body, &out); err != nil {
		return nil, err
	}
	quotas := c.quotas(ctx)
	var hs []debrid.Hoster
	for _, h := range out.Hosters {
		if h.Type != "" && h.Type != "hoster" {
			continue
		}
		st := strings.ToLower(strings.TrimSpace(h.Status))
		name := strings.TrimSpace(h.Label)
		if name == "" || strings.Contains(name, "://") {
			name = h.Name
		}
		hs = append(hs, debrid.Hoster{Name: name, Domains: h.Domains, Down: st != "" && st != "up",
			Quota: quotas[strings.ToLower(h.Name)]})
	}
	return hs, nil
}

// SubmitMagnet uploads a magnet (uploadTorrent).
func (c *Client) SubmitMagnet(ctx context.Context, token, magnet string) (string, debrid.Torrent, error) {
	return c.uploadTorrent(ctx, token, url.Values{"magnet": {magnet}})
}

// SubmitTorrentFile uploads a .torrent file, in base64 (uploadTorrent).
func (c *Client) SubmitTorrentFile(ctx context.Context, token string, file []byte) (string, debrid.Torrent, error) {
	return c.uploadTorrent(ctx, token, url.Values{"file": {base64.StdEncoding.EncodeToString(file)}})
}

func (c *Client) uploadTorrent(ctx context.Context, token string, form url.Values) (string, debrid.Torrent, error) {
	status, body, err := c.call(ctx, c.url("uploadTorrent", url.Values{"token": {token}}), form)
	if err != nil {
		return "", debrid.Torrent{}, transport(err)
	}
	var out struct {
		New struct {
			Name string          `json:"name"`
			Size json.RawMessage `json:"size"`
			Hash string          `json:"hash"`
		} `json:"newTorrent"`
	}
	if err := c.decode(status, body, &out); err != nil {
		return "", debrid.Torrent{}, err
	}
	if out.New.Hash == "" {
		return "", debrid.Torrent{}, &debrid.Error{Code: debrid.CodeRefused, Msg: "Mega-Debrid n’a pas accepté ce torrent"}
	}
	return out.New.Hash, debrid.Torrent{Name: out.New.Name, Size: int64(number(out.New.Size))}, nil
}

// Torrent reports a torrent (getTorrent).
func (c *Client) Torrent(ctx context.Context, token, ref string) (debrid.Torrent, error) {
	status, body, err := c.call(ctx, c.url("getTorrent", url.Values{"token": {token}}), url.Values{"hash": {ref}})
	if err != nil {
		return debrid.Torrent{}, transport(err)
	}
	var out struct {
		Status struct {
			Name     string          `json:"name"`
			Size     json.RawMessage `json:"size"`
			Status   json.RawMessage `json:"status"`
			Progress json.RawMessage `json:"progress"`
			Speed    json.RawMessage `json:"speed"`
			Peers    json.RawMessage `json:"peers"`
			Link     string          `json:"ub_link"`
		} `json:"status"`
	}
	if err := c.decode(status, body, &out); err != nil {
		return debrid.Torrent{}, err
	}
	s := out.Status
	t := debrid.Torrent{Name: s.Name, Size: int64(number(s.Size)), Peers: int(number(s.Peers)), Rate: int64(number(s.Speed))}
	// The page does not say whether progress is a percentage or a ratio.
	p := number(s.Progress)
	if p > 1 {
		p /= 100
	}
	t.Ratio = min(max(p, 0), 1)
	if l := strings.TrimSpace(s.Link); strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") {
		t.Link = l
		t.Ratio = 1
	}
	return t, nil
}

// number reads a JSON number that may come as a string ("12", "12.5").
func number(raw json.RawMessage) float64 {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return f
}
