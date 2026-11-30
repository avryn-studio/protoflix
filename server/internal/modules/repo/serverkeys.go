package repo

import (
	"crypto/ed25519"
	"fmt"
	"slices"
)

// roleServerKeys: the list of the keys that sign releases of the server
// itself (ADR 0027), signed by the same root key as the modules. One root to
// keep offline, and a release key that can be replaced without a new build.
const roleServerKeys = "server-keys"

// ServerKeysFile is its name, beside the release manifest.
const ServerKeysFile = "keys.json"

// ServerKeys names the keys of server releases. Like a root it has no date: a
// server that cannot reach the source keeps what it has.
type ServerKeys struct {
	Version uint64   `json:"version"`
	Keys    []string `json:"keys"`
	// Revoked were stolen: refused even when a build carries them.
	Revoked []string `json:"revoked,omitempty"`
}

// OpenServerKeys checks the list against the root key and returns the keys it
// names, and the ids of those it revokes. A list older than minVersion is refused.
func OpenServerKeys(data []byte, root ed25519.PublicKey, minVersion uint64) (*ServerKeys, []ed25519.PublicKey, []string, error) {
	if len(data) > MaxRoot {
		return nil, nil, nil, fmt.Errorf("%w: server keys too large", ErrSignature)
	}
	payload, _, err := open(roleServerKeys, data, []ed25519.PublicKey{root})
	if err != nil {
		return nil, nil, nil, err
	}
	var k ServerKeys
	if err := strict(payload, &k); err != nil {
		return nil, nil, nil, fmt.Errorf("repo: server keys: %w", err)
	}
	if k.Version == 0 {
		return nil, nil, nil, fmt.Errorf("repo: server keys have a version from 1")
	}
	if k.Version < minVersion {
		return nil, nil, nil, fmt.Errorf("%w: server keys %d, seen %d", ErrRollback, k.Version, minVersion)
	}
	keys, err := parseKeys(k.Keys)
	if err != nil {
		return nil, nil, nil, err
	}
	revokedKeys, err := parseKeys(k.Revoked)
	if err != nil {
		return nil, nil, nil, err
	}
	revoked := make([]string, len(revokedKeys))
	for i, r := range revokedKeys {
		revoked[i] = KeyID(r)
	}
	keys = slices.DeleteFunc(keys, func(p ed25519.PublicKey) bool { return slices.Contains(revoked, KeyID(p)) })
	return &k, keys, revoked, nil
}
