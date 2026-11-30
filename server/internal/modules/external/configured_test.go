package external

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"protoflix/server/internal/modules/protocol"
)

const configuredManifest = `{"protocol": 1, "id": "client.test", "version": "1", "name": "T", "category": "acquisition",
  "support": "experimental", "program": "p",
  "capabilities": {"network_configured": {"setting": "url", "why": "your client"}},
  "settings": [{"key": "url", "label": "Address", "type": "text", "required": true}]}`

func configuredModule(t *testing.T) *Module {
	t.Helper()
	d, err := ParseDefinition(strings.NewReader(configuredManifest))
	if err != nil {
		t.Fatal(err)
	}
	return New(d, t.TempDir(), Options{DataDir: t.TempDir()})
}

// A module reaches the address the administrator set, on its port and nowhere else:
// no other port of that machine, no other machine, nothing before it is set.
func TestConfiguredAddressOnly(t *testing.T) {
	allowed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "yes") }))
	defer allowed.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("reached %s", r.URL)
	}))
	defer other.Close()

	m := configuredModule(t)
	b := &broker{m: m, greeted: true}
	call := func(u string) (any, error) {
		params, _ := json.Marshal(protocol.FetchRequest{Method: "GET", URL: u})
		return b.fetch(context.Background(), params)
	}
	if _, err := call(allowed.URL + "/x"); !protocol.IsCode(err, protocol.CodeHostRefused) {
		t.Fatalf("before it is set: %v", err)
	}
	// On this machine: refused until the administrator says it is on his network.
	m.settings = map[string]any{"url": allowed.URL + "/ " + "not a url"}
	if _, err := call(allowed.URL + "/x"); err == nil {
		t.Fatal("local network reached without the administrator's word")
	}
	m.settings[LocalNetworkKey] = true
	r, err := call(allowed.URL + "/x")
	if err != nil {
		t.Fatal(err)
	}
	if got := r.(protocol.FetchResponse); got.Status != 200 || string(got.Body) != "yes" {
		t.Fatalf("%+v", got)
	}
	secure := strings.Replace(allowed.URL, "http://", "https://", 1)
	for _, u := range []string{other.URL + "/", "http://127.0.0.1/", "https://example.org/", secure + "/"} {
		if _, err := call(u); !protocol.IsCode(err, protocol.CodeHostRefused) {
			t.Errorf("%s: %v", u, err)
		}
	}
	// The administrator changes it: the old address is gone at once.
	m.settings = map[string]any{"url": other.URL, LocalNetworkKey: true}
	if _, err := call(allowed.URL + "/"); !protocol.IsCode(err, protocol.CodeHostRefused) {
		t.Errorf("old address: %v", err)
	}
}

// The same service however it is written, and never a redirect out of it.
func TestConfiguredAddressKeys(t *testing.T) {
	var target string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		io.WriteString(w, "yes")
	}))
	defer srv.Close()
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("followed a redirect") }))
	defer other.Close()
	target = other.URL

	m := configuredModule(t)
	b := &broker{m: m, greeted: true}
	upper := strings.Replace(srv.URL, "127.0.0.1", "LOCALHOST", 1)
	m.settings = map[string]any{"url": upper, LocalNetworkKey: true}
	params, _ := json.Marshal(protocol.FetchRequest{Method: "GET", URL: strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/x"})
	if _, err := b.fetch(context.Background(), params); err != nil {
		t.Fatalf("written in another case: %v", err)
	}
	params, _ = json.Marshal(protocol.FetchRequest{Method: "GET", URL: strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/moved"})
	r, err := b.fetch(context.Background(), params)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.(protocol.FetchResponse).Status; got != http.StatusFound {
		t.Errorf("status %d", got)
	}
}

func TestConfiguredAddressManifestRules(t *testing.T) {
	for name, m := range map[string][2]string{
		"no such setting": {`"setting": "url"`, `"setting": "nope"`},
		"no reason":       {`"why": "your client"`, `"why": ""`},
		"chosen default":  {`"required": true`, `"required": true, "default": "http://127.0.0.1:8096"`},
		"optional":        {`"required": true`, `"required": false`},
		"secret":          {`"type": "text"`, `"type": "secret"`},
		"reserved key":    {`"required": true}]`, `"required": true}, {"key": "local_network", "label": "L", "type": "bool"}]`},
	} {
		text := strings.Replace(configuredManifest, m[0], m[1], 1)
		if _, err := ParseDefinition(strings.NewReader(text)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	d, err := ParseDefinition(strings.NewReader(configuredManifest))
	if err != nil {
		t.Fatal(err)
	}
	if man := d.Manifest("/data"); len(man.Network) != 1 || man.Network[0].Host != ConfiguredHost {
		t.Errorf("shown as %+v", man.Network)
	}
	// The server adds the administrator's word on the local network, off by default.
	man := d.Manifest("/data")
	last := man.Settings[len(man.Settings)-1]
	if last.Key != LocalNetworkKey || last.Default != false {
		t.Errorf("local network setting: %+v", last)
	}
}
