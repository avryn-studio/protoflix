package updates

import (
	"crypto/ed25519"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"protoflix/server/internal/modules/repo"
)

// Trust is what a release must be signed by: the keys built into this binary,
// and those named by a list the root key signed (repo.ServerKeys), published
// beside the manifest. The root key stays offline; the release key can be
// replaced, or revoked, without a new build.
type Trust struct {
	Keys []ed25519.PublicKey
	// Root is the project's root key, nil for built-in keys only.
	Root ed25519.PublicKey
	// State keeps the highest list version seen, so that an older list,
	// one without a revocation, is refused. "" keeps nothing.
	State string
}

// Usable reports whether anything could ever be verified.
func (t Trust) Usable() bool {
	return len(t.Keys) > 0 || len(t.Root) == ed25519.PublicKeySize
}

// Resolve gives the keys a manifest may be signed with, given the list that
// came with it (nil when none did).
func (t Trust) Resolve(list []byte) ([]ed25519.PublicKey, error) {
	keys := slices.Clone(t.Keys)
	if len(t.Root) != ed25519.PublicKeySize {
		return keys, nil
	}
	seen := t.seen()
	if len(list) == 0 {
		// Once a list was seen, one is needed: leaving it out must not
		// bring back a key it revoked.
		if seen > 0 {
			return nil, errors.New("updates: the list of release keys is missing")
		}
		return keys, nil
	}
	k, named, revoked, err := repo.OpenServerKeys(list, t.Root, seen)
	if err != nil {
		return nil, err
	}
	keys = slices.DeleteFunc(keys, func(p ed25519.PublicKey) bool { return slices.Contains(revoked, repo.KeyID(p)) })
	for _, n := range named {
		if !slices.ContainsFunc(keys, func(p ed25519.PublicKey) bool { return p.Equal(n) }) {
			keys = append(keys, n)
		}
	}
	if k.Version > seen {
		t.remember(k.Version)
	}
	return keys, nil
}

func (t Trust) seen() uint64 {
	if t.State == "" {
		return 0
	}
	b, err := os.ReadFile(t.State)
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	return n
}

func (t Trust) remember(v uint64) {
	if t.State == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(t.State), 0o700); err != nil {
		return
	}
	tmp := t.State + ".tmp"
	if os.WriteFile(tmp, []byte(strconv.FormatUint(v, 10)+"\n"), 0o600) == nil {
		_ = os.Rename(tmp, t.State)
	}
}

// keysURL is where the list sits: beside the manifest.
func keysURL(manifest string) string {
	i := strings.LastIndexByte(manifest, '/')
	if i < 0 {
		return repo.ServerKeysFile
	}
	return manifest[:i+1] + path.Base(repo.ServerKeysFile)
}
