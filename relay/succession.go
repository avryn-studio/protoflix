package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"strings"
)

// An installation that changed its key sends the acts of succession of the
// key (ADR 0066 of the server) in X-Protoflix-Succession: each act is signed
// by the key it leaves. A handle bound to an older key passes to the new one
// when the acts lead there. Same format as the server's installkey package.

const successionDomain = "protoflix-key-succession-v1\n"

type act struct {
	From, To ed25519.PublicKey
	At       int64
	Sig      []byte
}

func (a act) valid() bool {
	if len(a.From) != ed25519.PublicKeySize || len(a.To) != ed25519.PublicKeySize || len(a.Sig) != ed25519.SignatureSize {
		return false
	}
	var at [8]byte
	binary.BigEndian.PutUint64(at[:], uint64(a.At))
	m := append(append(append([]byte(successionDomain), a.From...), a.To...), at[:]...)
	return ed25519.Verify(a.From, m, a.Sig)
}

func successionKey(s string) ed25519.PublicKey {
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, "ed25519:"))
	if err != nil || !strings.HasPrefix(s, "ed25519:") || len(b) != ed25519.PublicKeySize {
		return nil
	}
	return b
}

// parseSuccession reads the header: base64url of a JSON list, 8 acts at most.
func parseSuccession(v string) []act {
	if v == "" || len(v) > 4096 {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(v)
	if err != nil {
		return nil
	}
	var in []struct {
		From string `json:"from"`
		To   string `json:"to"`
		At   int64  `json:"at"`
		Sig  string `json:"sig"`
	}
	if json.Unmarshal(raw, &in) != nil || len(in) > 8 {
		return nil
	}
	out := make([]act, 0, len(in))
	for _, j := range in {
		sig, _ := base64.StdEncoding.DecodeString(j.Sig)
		out = append(out, act{From: successionKey(j.From), To: successionKey(j.To), At: j.At, Sig: sig})
	}
	return out
}

// follows: the acts lead from bound to install, in order.
func follows(bound, install ed25519.PublicKey, acts []act) bool {
	cur := bound
	for _, a := range acts {
		if bytes.Equal(a.From, cur) && a.valid() {
			cur = a.To
		}
	}
	return len(acts) > 0 && bytes.Equal(cur, install)
}
