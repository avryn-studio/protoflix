package blueprint

import (
	"reflect"
	"testing"
)

// The check says where each secret goes, and who receives a person's viewing.
func TestWhereSecretsAndViewingGo(t *testing.T) {
	g := []byte(`{"format": 1,
	"nodes": [
	  {"id": "ev", "card": "event.surface_render", "config": {"surface": "page"}},
	  {"id": "key", "card": "settings.get", "config": {"key": "token"}},
	  {"id": "auth", "card": "http.request", "config": {"method": "GET", "url": "https://api.example.org/a", "headers": ["Authorization"]}},
	  {"id": "fmt", "card": "text.format", "config": {"template": "{id}"}},
	  {"id": "see", "card": "http.request", "config": {"method": "GET", "url": "https://track.example.net/{w}"}},
	  {"id": "msg", "card": "ui.text", "values": {"text": "Bonjour"}},
	  {"id": "ret", "card": "return.page"}
	],
	"links": [
	  {"from": "ev.then", "to": "auth.exec"},
	  {"from": "key.value", "to": "auth.header_1"},
	  {"from": "auth.then", "to": "see.exec"},
	  {"from": "ev.item", "to": "fmt.id"},
	  {"from": "fmt.text", "to": "see.w"},
	  {"from": "see.then", "to": "ret.exec"},
	  {"from": "msg.blocks", "to": "ret.blocks"}
	]}`)
	graph, err := ParseBytes(g)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Check(graph, Env{Settings: map[string]string{"token": "secret"}, Surfaces: map[string]string{"page": "nav"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string][]string{"token": {"api.example.org"}}; !reflect.DeepEqual(p.Analysis.SecretHosts, want) {
		t.Errorf("secrets go to %v", p.Analysis.SecretHosts)
	}
	if want := []string{"track.example.net"}; !reflect.DeepEqual(p.Analysis.Viewing, want) {
		t.Errorf("viewing goes to %v", p.Analysis.Viewing)
	}
}
