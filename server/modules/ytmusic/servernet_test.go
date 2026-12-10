package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/platform/outbound"
)

// manifestNet is the network part of this module's manifest. The server's own
// checks read it too (internal/modules/external, icons_test.go).
type manifestNet struct {
	Capabilities struct {
		NetworkHosts []struct {
			Host string `json:"host"`
		} `json:"network_hosts"`
		NetworkRaw json.RawMessage `json:"network_raw"`
	} `json:"capabilities"`
}

func manifest(t *testing.T) manifestNet {
	t.Helper()
	b, err := os.ReadFile("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m manifestNet
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// serverNet gives a client, for the live tests, the network net.fetch would
// give it: the manifest's hosts and suffixes, https on 443, no local address,
// redirects judged, the server's limits. A live test that reaches a host the
// manifest forgot fails here as it would on a server.
func serverNet(t *testing.T, c *Client) {
	t.Helper()
	var hosts, suffixes []string
	for _, u := range manifest(t).Capabilities.NetworkHosts {
		if s, ok := strings.CutPrefix(u.Host, "*."); ok {
			suffixes = append(suffixes, s)
		} else {
			hosts = append(hosts, u.Host)
		}
	}
	o := outbound.New(outbound.Options{Hosts: hosts, Suffixes: suffixes, Timeout: 30e9, MaxBody: protocol.MaxFetchBody,
		UserAgent: "ProtoFlix-module/downloads.ytmusic", KeepUserAgent: true})
	c.http.Transport = outboundTransport{o}
}

type outboundTransport struct{ c *outbound.Client }

func (o outboundTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	ctx := r.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	return o.c.Do(ctx, r)
}
