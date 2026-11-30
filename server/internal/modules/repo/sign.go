package repo

import (
	"crypto/ed25519"
	"encoding/json"
)

// SignRoot, SignRelease and SignIndex are for the publishing tool and for tests:
// a server only verifies, and holds no private key.

// SignRoot signs a root with the root key.
func SignRoot(r Root, key ed25519.PrivateKey) ([]byte, error) { return signValue(roleRoot, r, key) }

// SignRelease signs a release with a release key.
func SignRelease(r Release, key ed25519.PrivateKey) ([]byte, error) {
	return signValue(roleRelease, r, key)
}

// SignIndex signs an index with an index key.
func SignIndex(ix Index, key ed25519.PrivateKey) ([]byte, error) {
	return signValue(roleIndex, ix, key)
}

func signValue(role string, v any, key ed25519.PrivateKey) ([]byte, error) {
	payload, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return sign(role, payload, key)
}

// SignServerKeys signs, with the root key, the keys that sign server releases.
func SignServerKeys(k ServerKeys, key ed25519.PrivateKey) ([]byte, error) {
	return signValue(roleServerKeys, k, key)
}
