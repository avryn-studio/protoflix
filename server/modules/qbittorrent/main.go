// Command qbittorrent connects to a qBittorrent the administrator runs (ADR 0024):
// the magnet goes to it, and it does the rest. This program reaches only the address
// set by the administrator, through the server.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"strings"
	"sync"

	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/transfer"
	"protoflix/server/modules/internal/kit"
)

const moduleID = "client.qbittorrent"

// version is set at build time, from the manifest.
var version = "dev"

// client speaks the WebUI API v2.
type client struct {
	fetch    kit.Fetcher
	settings func(key string) string

	mu     sync.Mutex
	cookie string
}

func refused(format string, a ...any) error {
	return &transfer.Error{Code: transfer.CodeRefused, Msg: fmt.Sprintf(format, a...)}
}

func unavailable(format string, a ...any) error {
	return &transfer.Error{Code: transfer.CodeUnavailable, Msg: fmt.Sprintf(format, a...)}
}

func (c *client) base() (string, error) {
	u := strings.TrimRight(strings.TrimSpace(c.settings("url")), "/")
	if u == "" {
		return "", refused("Adresse de qBittorrent non réglée.")
	}
	return u, nil
}

// login opens a session. qBittorrent answers 200 "Fails." to a bad password.
func (c *client) login(ctx context.Context) error {
	base, err := c.base()
	if err != nil {
		return err
	}
	form := url.Values{"username": {c.settings("username")}, "password": {c.settings("password")}}
	r, err := c.fetch(ctx, "POST", base+"/api/v2/auth/login", map[string][]string{
		"Content-Type": {"application/x-www-form-urlencoded"}, "Referer": {base}}, []byte(form.Encode()))
	if err != nil {
		return unavailable("qBittorrent est injoignable : %v", err)
	}
	switch {
	case r.Status == 403:
		return refused("qBittorrent a bloqué cette adresse après trop d'essais.")
	// 200 "Ok." or, on recent versions, 204 without a body.
	case (r.Status != 200 && r.Status != 204) || strings.TrimSpace(string(r.Body)) == "Fails.":
		return refused("qBittorrent refuse cet identifiant ou ce mot de passe.")
	}
	// Named SID, or QBT_SID_<port> on recent versions: what it set goes back as it is.
	var cookies []string
	for k, vs := range r.Headers {
		if strings.EqualFold(k, "Set-Cookie") {
			for _, v := range vs {
				pair, _, _ := strings.Cut(v, ";")
				cookies = append(cookies, strings.TrimSpace(pair))
			}
		}
	}
	sid := strings.Join(cookies, "; ")
	c.mu.Lock()
	c.cookie = sid // none: the client lets this address in without a password
	c.mu.Unlock()
	return nil
}

// call opens a session when there is none, and once more when it has expired.
func (c *client) call(ctx context.Context, method, endpoint string, form url.Values) (kit.Response, error) {
	base, err := c.base()
	if err != nil {
		return kit.Response{}, err
	}
	for attempt := 0; ; attempt++ {
		c.mu.Lock()
		cookie := c.cookie
		c.mu.Unlock()
		headers := map[string][]string{"Referer": {base}}
		if cookie != "" {
			headers["Cookie"] = []string{cookie}
		}
		var body []byte
		if form != nil {
			headers["Content-Type"] = []string{"application/x-www-form-urlencoded"}
			body = []byte(form.Encode())
		}
		r, err := c.fetch(ctx, method, base+endpoint, headers, body)
		if err != nil {
			return kit.Response{}, unavailable("qBittorrent est injoignable : %v", err)
		}
		if (r.Status == 401 || r.Status == 403) && attempt == 0 {
			if err := c.login(ctx); err != nil {
				return kit.Response{}, err
			}
			continue
		}
		return r, nil
	}
}

type info struct {
	Hash     string  `json:"hash"`
	Name     string  `json:"name"`
	Size     int64   `json:"total_size"`
	Progress float64 `json:"progress"`
	Rate     int64   `json:"dlspeed"`
	Seeds    int     `json:"num_seeds"`
	State    string  `json:"state"`
}

// Add implements transfer.Provider. A torrent the client already holds is not an
// error: qBittorrent says "Fails." to a duplicate, so its presence decides.
func (c *client) Add(ctx context.Context, magnet string) (transfer.Status, error) {
	hash, err := kit.InfoHash(magnet)
	if err != nil {
		return transfer.Status{}, refused("%v", err)
	}
	r, err := c.call(ctx, "POST", "/api/v2/torrents/add", url.Values{"urls": {magnet}})
	if err != nil {
		return transfer.Status{}, err
	}
	if r.Status >= 400 {
		return transfer.Status{}, refused("qBittorrent n'accepte pas ce torrent (HTTP %d).", r.Status)
	}
	// The client may take a moment to list it: the server asks again.
	st, err := c.Status(ctx, hash)
	if err != nil && transfer.CodeOf(err) != transfer.CodeRefused {
		return transfer.Status{}, err
	}
	st.Ref = hash
	return st, nil
}

// Status implements transfer.Provider.
func (c *client) Status(ctx context.Context, ref string) (transfer.Status, error) {
	r, err := c.call(ctx, "GET", "/api/v2/torrents/info?"+url.Values{"hashes": {ref}}.Encode(), nil)
	if err != nil {
		return transfer.Status{}, err
	}
	if r.Status != 200 {
		return transfer.Status{}, unavailable("qBittorrent a répondu HTTP %d.", r.Status)
	}
	var list []info
	if err := json.Unmarshal(r.Body, &list); err != nil {
		return transfer.Status{}, unavailable("réponse illisible de qBittorrent")
	}
	if len(list) == 0 {
		return transfer.Status{Ref: ref, Missing: true}, nil // listed soon, or removed by hand
	}
	t := list[0]
	if t.State == "error" || t.State == "missingFiles" {
		return transfer.Status{}, refused("qBittorrent signale une erreur sur ce torrent (%s).", t.State)
	}
	st := transfer.Status{Ref: ref, Name: t.Name, Size: t.Size, Ratio: t.Progress, Peers: t.Seeds, Rate: t.Rate}
	// "moving" and "checking" also say 1: the files are not whole in their place yet.
	if t.Progress < 1 || t.State == "moving" || strings.HasPrefix(t.State, "checking") {
		return st, nil
	}
	r, err = c.call(ctx, "GET", "/api/v2/torrents/files?"+url.Values{"hash": {ref}}.Encode(), nil)
	if err != nil {
		return transfer.Status{}, err
	}
	if r.Status != 200 {
		return transfer.Status{}, unavailable("qBittorrent a répondu HTTP %d.", r.Status)
	}
	var files []struct {
		Name     string  `json:"name"`
		Size     int64   `json:"size"`
		Priority int     `json:"priority"`
		Progress float64 `json:"progress"`
	}
	if err := json.Unmarshal(r.Body, &files); err != nil {
		return transfer.Status{}, unavailable("réponse illisible de qBittorrent")
	}
	for _, f := range files {
		// A file the administrator left out of this torrent is not on the disk.
		if f.Priority != 0 && f.Progress >= 1 {
			st.Files = append(st.Files, transfer.File{Path: path.Clean(f.Name), Size: f.Size})
		}
	}
	st.Done = true
	return st, nil
}

type module struct {
	kit.Base
	c *client
}

// Check signs in with the settings as they are: a wrong password shows at once.
func (m *module) Check(ctx context.Context) protocol.CheckResult {
	// Setup, even unreachable: a client switched off says nothing of this module, and
	// must not undo one of its updates.
	if err := m.c.login(ctx); err != nil {
		return protocol.CheckResult{State: protocol.CheckSetup, Message: err.Error()}
	}
	return protocol.CheckResult{State: protocol.CheckOK}
}

func main() {
	m := &module{}
	m.c = &client{fetch: m.Fetch, settings: m.Text}
	kit.Run(moduleID, version, m, func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		return transfer.Handle(ctx, m.c, method, params)
	})
}
