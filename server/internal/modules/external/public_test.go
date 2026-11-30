package external

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"protoflix/server/internal/modules/protocol"
)

const publicManifest = `{"protocol": 1, "id": "x.covers", "version": "1", "name": "T", "category": "music",
  "support": "experimental", "program": "p",
  "capabilities": {"network_hosts": [{"host": "api.example.org", "why": "search"}], "network_public": {"why": "the covers, wherever they are"}}}`

// Any public address: never this machine nor the local network, the named
// hosts keep their own client, and it is shown at install.
func TestAnyPublicAddress(t *testing.T) {
	d, err := ParseDefinition(strings.NewReader(publicManifest))
	if err != nil {
		t.Fatal(err)
	}
	m := New(d, t.TempDir(), Options{DataDir: t.TempDir()})
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Errorf("reached %s", r.URL) }))
	defer local.Close()
	b := &broker{m: m, greeted: true}
	params, _ := json.Marshal(protocol.FetchRequest{Method: "GET", URL: local.URL + "/cover.jpg"})
	if _, err := b.fetch(context.Background(), params); !protocol.IsCode(err, protocol.CodeHostRefused) {
		t.Errorf("this machine reached: %v", err)
	}
	for _, raw := range []string{"https://192.168.1.2/x", "https://169.254.169.254/latest", "https://[::1]/x"} {
		params, _ := json.Marshal(protocol.FetchRequest{Method: "GET", URL: raw})
		if _, err := b.fetch(context.Background(), params); err == nil || protocol.IsCode(err, protocol.CodeBadRequest) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	named, _ := url.Parse("https://api.example.org/search")
	other, _ := url.Parse("https://covers.example.net/a.jpg")
	if c, _ := m.fetchClient(named); c != m.client {
		t.Error("a named host went through the public client")
	}
	if c, restricted := m.fetchClient(other); c != m.public || !restricted {
		t.Error("another public host has no client")
	}
	if man := d.Manifest("/data"); len(man.Network) != 2 || man.Network[1].Host != PublicHost {
		t.Errorf("shown as %+v", man.Network)
	}
	if _, err := ParseDefinition(strings.NewReader(strings.Replace(publicManifest, `"why": "the covers, wherever they are"`, `"why": ""`, 1))); err == nil {
		t.Error("accepted without a reason")
	}
}
