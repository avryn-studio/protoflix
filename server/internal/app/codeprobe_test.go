package app

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"protoflix/server/internal/federation"
)

// A pasted code does not tell whether something answers at an address of the
// home network (audit V1, 6.1): an address where any server answers, not the
// inviter, gives the same error as one where nothing listens.
func TestCodeDoesNotProbeAddresses(t *testing.T) {
	if testing.Short() {
		t.Skip("two whole servers")
	}
	a, b := startLinkedServer(t, "alice"), startLinkedServer(t, "bruno")
	var inv struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(a.do("POST", "/api/v1/federation/invites", map[string]any{"label": "Bruno"}, 201), &inv)
	c, err := federation.ParseCode(inv.Code)
	if err != nil {
		t.Fatal(err)
	}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer other.Close()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "http://" + l.Addr().String()
	l.Close()

	answer := func(addr string) string {
		c.Addresses = []string{addr}
		var pb struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(b.do("POST", "/api/v1/federation/links", map[string]any{"code": c.Encode()}, 0), &pb)
		return pb.Code
	}
	someone, nobody := answer(other.URL), answer(closed)
	if someone == "" || someone != nobody {
		t.Fatalf("an address that answers: %q, one that does not: %q", someone, nobody)
	}
}
