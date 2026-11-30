// Command transmission connects to a Transmission the administrator runs (ADR 0024):
// the magnet goes to it, and it does the rest. This program reaches only the address
// set by the administrator, through the server.
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"strings"
	"sync"

	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/transfer"
	"protoflix/server/modules/internal/kit"
)

const moduleID = "client.transmission"

// version is set at build time, from the manifest.
var version = "dev"

const sessionHeader = "X-Transmission-Session-Id"

// client speaks the RPC protocol.
type client struct {
	fetch    kit.Fetcher
	settings func(key string) string

	mu      sync.Mutex
	session string
}

func refused(format string, a ...any) error {
	return &transfer.Error{Code: transfer.CodeRefused, Msg: fmt.Sprintf(format, a...)}
}

func unavailable(format string, a ...any) error {
	return &transfer.Error{Code: transfer.CodeUnavailable, Msg: fmt.Sprintf(format, a...)}
}

// call sends one request. Transmission answers 409 with a session number to a
// request without the right one: it is then sent again, once.
func (c *client) call(ctx context.Context, method string, args, result any) error {
	base := strings.TrimRight(strings.TrimSpace(c.settings("url")), "/")
	if base == "" {
		return refused("Adresse de Transmission non réglée.")
	}
	body, err := json.Marshal(map[string]any{"method": method, "arguments": args})
	if err != nil {
		return err
	}
	for attempt := 0; ; attempt++ {
		c.mu.Lock()
		session := c.session
		c.mu.Unlock()
		headers := map[string][]string{"Content-Type": {"application/json"}, sessionHeader: {session}}
		if user := c.settings("username"); user != "" {
			token := base64.StdEncoding.EncodeToString([]byte(user + ":" + c.settings("password")))
			headers["Authorization"] = []string{"Basic " + token}
		}
		r, err := c.fetch(ctx, "POST", base+"/transmission/rpc", headers, body)
		if err != nil {
			return unavailable("Transmission est injoignable : %v", err)
		}
		switch {
		case r.Status == http.StatusConflict && attempt == 0:
			got := ""
			for k, vs := range r.Headers {
				if strings.EqualFold(k, sessionHeader) && len(vs) > 0 {
					got = vs[0]
				}
			}
			c.mu.Lock()
			c.session = got
			c.mu.Unlock()
			continue
		case r.Status == http.StatusUnauthorized || r.Status == http.StatusForbidden:
			return refused("Transmission refuse cet identifiant ou ce mot de passe, ou cette adresse.")
		case r.Status != http.StatusOK:
			return unavailable("Transmission a répondu HTTP %d.", r.Status)
		}
		var out struct {
			Result    string          `json:"result"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(r.Body, &out); err != nil {
			return unavailable("réponse illisible de Transmission")
		}
		if out.Result != "success" {
			text := out.Result
			if len(text) > 200 {
				text = text[:200]
			}
			return refused("Transmission refuse : %s", text)
		}
		if result == nil {
			return nil
		}
		if err := json.Unmarshal(out.Arguments, result); err != nil {
			return unavailable("réponse illisible de Transmission")
		}
		return nil
	}
}

// Add implements transfer.Provider. A torrent already held comes back as a duplicate.
func (c *client) Add(ctx context.Context, magnet string) (transfer.Status, error) {
	hash, err := kit.InfoHash(magnet)
	if err != nil {
		return transfer.Status{}, refused("%v", err)
	}
	if err := c.call(ctx, "torrent-add", map[string]any{"filename": magnet}, nil); err != nil {
		return transfer.Status{}, err
	}
	st, err := c.Status(ctx, hash)
	if err != nil {
		return transfer.Status{}, err
	}
	st.Ref = hash
	return st, nil
}

// Status implements transfer.Provider.
func (c *client) Status(ctx context.Context, ref string) (transfer.Status, error) {
	var out struct {
		Torrents []struct {
			Name     string  `json:"name"`
			Size     int64   `json:"sizeWhenDone"`
			Done     float64 `json:"percentDone"`
			Left     int64   `json:"leftUntilDone"`
			Meta     float64 `json:"metadataPercentComplete"`
			Rate     int64   `json:"rateDownload"`
			Peers    int     `json:"peersSendingToUs"`
			Status   int     `json:"status"`
			Error    int     `json:"error"`
			ErrorStr string  `json:"errorString"`
			Files    []struct {
				Name      string `json:"name"`
				Length    int64  `json:"length"`
				Completed int64  `json:"bytesCompleted"`
			} `json:"files"`
		} `json:"torrents"`
	}
	fields := []string{"name", "sizeWhenDone", "percentDone", "leftUntilDone", "metadataPercentComplete", "rateDownload",
		"peersSendingToUs", "status", "error", "errorString", "files"}
	if err := c.call(ctx, "torrent-get", map[string]any{"ids": []string{ref}, "fields": fields}, &out); err != nil {
		return transfer.Status{}, err
	}
	if len(out.Torrents) == 0 {
		return transfer.Status{Ref: ref, Missing: true}, nil
	}
	t := out.Torrents[0]
	// 3 is a local error, such as a full disk; 1 and 2 are the tracker's, and pass.
	if t.Error == 3 {
		return transfer.Status{}, refused("Transmission signale une erreur sur ce torrent : %s", t.ErrorStr)
	}
	st := transfer.Status{Ref: ref, Name: t.Name, Size: t.Size, Ratio: t.Done, Peers: t.Peers, Rate: t.Rate}
	// 1 and 2: waiting for a check, or checking. The files are not proved whole yet.
	if t.Meta < 1 || t.Left > 0 || t.Done < 1 || t.Status == 1 || t.Status == 2 {
		return st, nil
	}
	for _, f := range t.Files {
		// A file left out of this torrent is not on the disk.
		if f.Completed >= f.Length {
			st.Files = append(st.Files, transfer.File{Path: path.Clean(f.Name), Size: f.Length})
		}
	}
	st.Done = true
	return st, nil
}

type module struct {
	kit.Base
	c *client
}

// Check asks for the session: a wrong address or password shows at once.
func (m *module) Check(ctx context.Context) protocol.CheckResult {
	// Setup, even unreachable: a client switched off says nothing of this module, and
	// must not undo one of its updates.
	if err := m.c.call(ctx, "session-get", map[string]any{"fields": []string{"version"}}, nil); err != nil {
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
