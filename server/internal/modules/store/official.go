package store

import (
	"crypto/ed25519"

	"protoflix/server/internal/modules/repo"
)

// The official repository, built into the binary. The key is the public half of
// the root key, which never leaves the publisher.
const (
	officialURL = "https://modules.protoflix.club"
	officialKey = "ed25519:wvyTmItUhuDYmnCLJfFGQMQZdJUuKgyRJN9AG/KDjRk="
)

// Official returns the official repository, if this build has one.
func Official() (string, ed25519.PublicKey) {
	k, err := repo.ParseKey(officialKey)
	if err != nil {
		return "", nil
	}
	return officialURL, k
}
