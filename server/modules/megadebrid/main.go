// Command megadebrid is the Mega-Debrid module (ADR 0024): the debrid port, as a
// separate confined program. It reaches the service through the server's net.fetch
// only, and keeps nothing: the server holds the token, sealed.
package main

import (
	"context"
	"encoding/json"
	"net/url"

	"protoflix/server/internal/debrid/megadebrid"
	"protoflix/server/internal/debrid/remote"
	"protoflix/server/internal/modules/protocol"
	"protoflix/server/modules/internal/kit"
)

const moduleID = "debrid.megadebrid"

// version is set at build time, from the manifest.
var version = "dev"

type module struct{ kit.Base }

// Check has nothing to ask: the account is the server's, and the API has no call
// that verifies a token without debriding a link.
func (m *module) Check(context.Context) protocol.CheckResult {
	return protocol.CheckResult{State: protocol.CheckOK}
}

func main() {
	m := &module{}
	service := megadebrid.New(func(ctx context.Context, rawURL string, form url.Values) (int, []byte, error) {
		method, headers, body := "GET", map[string][]string(nil), []byte(nil)
		if form != nil {
			method = "POST"
			headers = map[string][]string{"Content-Type": {"application/x-www-form-urlencoded"}}
			body = []byte(form.Encode())
		}
		r, err := m.Fetch(ctx, method, rawURL, headers, body)
		return r.Status, r.Body, err
	})
	kit.Run(moduleID, version, m, func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		return remote.Handle(ctx, service, method, params)
	})
}
