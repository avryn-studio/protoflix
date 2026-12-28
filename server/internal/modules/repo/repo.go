// Package repo is the format of a module repository (ADR 0024): static files
// that say which modules exist and prove who published them. It holds no
// network and no installation: what it answers is whether bytes can be trusted.
//
// The protections are those of TUF, in a short format:
//
//   - the root key stays offline and names the keys of the two other roles;
//   - a release key, on the publisher's own machine, signs each version of a module;
//   - an index key, the only one on the repository's server, signs the list of
//     latest versions, for a short time.
//
// So a stolen server can hold updates back, for as long as it can sign indexes,
// and cannot make any server run anything. Version numbers refuse a return to
// older files.
//
// What is signed is the exact bytes of a document, never a value that is encoded
// again: there is nothing to canonicalize, and so nothing to get wrong.
package repo

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

// Files of a repository.
const (
	RootFile  = "root.json"
	IndexFile = "index.json"
)

// Largest documents read, before any signature is checked.
const (
	MaxRoot    = 64 << 10
	MaxRelease = 512 << 10
	MaxIndex   = 16 << 20
)

// MaxIndexLife bounds how long an index can claim to stay valid: a stolen index
// key, or the machine that holds it, must not be able to keep servers on an old
// index for long (a freeze). The official one lives 7 days and is signed again
// each day (audit V1, 5.4).
const MaxIndexLife = 14 * 24 * time.Hour

// Roles, each with its own signed prefix: a signature made for one role means
// nothing for another, even with the same key.
const (
	roleRoot    = "root"
	roleRelease = "release"
	roleIndex   = "index"
)

const signedPrefix = "protoflix-module-repo-1\n"

const keyPrefix = "ed25519:"

// Errors a caller can tell apart.
var (
	ErrSignature = errors.New("repo: bad signature or unknown key")
	ErrRollback  = errors.New("repo: older than what this server has already seen")
	ErrExpired   = errors.New("repo: the index has expired")
	ErrRevoked   = errors.New("repo: signed with a revoked key")
)

// ParseKey reads a public key written as FormatKey writes it.
func ParseKey(s string) (ed25519.PublicKey, error) {
	raw, ok := strings.CutPrefix(strings.TrimSpace(s), keyPrefix)
	if !ok {
		return nil, fmt.Errorf("repo: a key starts with %q", keyPrefix)
	}
	b, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("repo: not an ed25519 public key")
	}
	return ed25519.PublicKey(b), nil
}

// FormatKey writes a public key.
func FormatKey(k ed25519.PublicKey) string {
	return keyPrefix + base64.StdEncoding.EncodeToString(k)
}

// KeyID names a key: it says which key to try, and proves nothing.
func KeyID(k ed25519.PublicKey) string {
	sum := sha256.Sum256(k)
	return hex.EncodeToString(sum[:8])
}

// Envelope is a signed document.
type Envelope struct {
	Payload   string `json:"payload"` // base64 of the document's bytes
	KeyID     string `json:"key_id"`
	Signature string `json:"signature"`
}

func signedBytes(role string, payload []byte) []byte {
	return slices.Concat([]byte(signedPrefix), []byte(role), []byte("\n"), payload)
}

// Sign wraps a document. Only the publishing tool and tests call it: a server
// has no private key.
func sign(role string, payload []byte, key ed25519.PrivateKey) ([]byte, error) {
	pub, ok := key.Public().(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("repo: not an ed25519 key")
	}
	return json.Marshal(Envelope{
		Payload:   base64.StdEncoding.EncodeToString(payload),
		KeyID:     KeyID(pub),
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(key, signedBytes(role, payload))),
	})
}

// open checks an envelope against the keys of a role and returns the document.
func open(role string, data []byte, keys []ed25519.PublicKey) ([]byte, ed25519.PublicKey, error) {
	var e Envelope
	if err := strict(data, &e); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrSignature, err)
	}
	payload, err := base64.StdEncoding.DecodeString(e.Payload)
	if err != nil {
		return nil, nil, ErrSignature
	}
	sig, err := base64.StdEncoding.DecodeString(e.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return nil, nil, ErrSignature
	}
	for _, k := range keys {
		if KeyID(k) == e.KeyID && ed25519.Verify(k, signedBytes(role, payload), sig) {
			return payload, k, nil
		}
	}
	return nil, nil, ErrSignature
}

// strict decodes one JSON value, and refuses unknown fields and anything after it.
func strict(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("something follows the value")
	}
	return nil
}

// Root names the keys of a repository. It is signed by the root key. There is no
// date: a server with no access to the repository must keep working.
type Root struct {
	Version     uint64   `json:"version"`
	ReleaseKeys []string `json:"release_keys"`
	IndexKeys   []string `json:"index_keys"`
	// RevokedKeys were stolen: what they signed is refused, even if installed.
	// A key that is merely replaced leaves ReleaseKeys and is not listed here.
	RevokedKeys []string `json:"revoked_keys,omitempty"`

	release, index []ed25519.PublicKey
	revoked        []string // key ids
}

func parseKeys(in []string) ([]ed25519.PublicKey, error) {
	out := make([]ed25519.PublicKey, 0, len(in))
	for _, s := range in {
		k, err := ParseKey(s)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, nil
}

func (r *Root) prepare() error {
	var err error
	if r.Version == 0 {
		return errors.New("repo: a root has a version from 1")
	}
	if r.release, err = parseKeys(r.ReleaseKeys); err != nil {
		return err
	}
	if r.index, err = parseKeys(r.IndexKeys); err != nil {
		return err
	}
	revoked, err := parseKeys(r.RevokedKeys)
	if err != nil {
		return err
	}
	r.revoked = make([]string, len(revoked))
	for i, k := range revoked {
		r.revoked[i] = KeyID(k)
	}
	// A revoked key is out of both roles, whatever the lists say.
	keep := func(k ed25519.PublicKey) bool { return slices.Contains(r.revoked, KeyID(k)) }
	r.release = slices.DeleteFunc(r.release, keep)
	r.index = slices.DeleteFunc(r.index, keep)
	return nil
}

// OpenRoot checks a root against the key trusted for this repository. A root
// older than minVersion is refused, the same one is accepted.
func OpenRoot(data []byte, trusted ed25519.PublicKey, minVersion uint64) (*Root, error) {
	payload, _, err := open(roleRoot, data, []ed25519.PublicKey{trusted})
	if err != nil {
		return nil, err
	}
	var r Root
	if err := strict(payload, &r); err != nil {
		return nil, fmt.Errorf("repo: root: %w", err)
	}
	if err := r.prepare(); err != nil {
		return nil, err
	}
	if r.Version < minVersion {
		return nil, fmt.Errorf("%w: root %d, seen %d", ErrRollback, r.Version, minVersion)
	}
	return &r, nil
}

// Artifact is a module's archive for one platform.
type Artifact struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"` // of the archive
	// Tree is the digest of the unpacked files (TreeDigest): the signature keeps
	// covering what is on disk, and it is checked again before each start.
	Tree string `json:"tree"`
}

// Release is one version of a module, signed by a release key.
type Release struct {
	ID string `json:"id"`
	// Sequence only grows, for each module: it decides what is newer.
	Sequence uint64 `json:"sequence"`
	// Version is for reading.
	Version string `json:"version"`
	// Definition is the module's manifest, to show before anything is downloaded.
	// The archive holds the same one.
	Definition json.RawMessage `json:"definition"`
	// Platforms are named like "linux/amd64".
	Platforms map[string]Artifact `json:"platforms"`
}

// OpenRelease checks a release against this root. A key that was revoked is told
// apart, as an installed module signed with it must stop.
func (r *Root) OpenRelease(data []byte) (*Release, error) {
	payload, _, err := open(roleRelease, data, r.release)
	if err != nil {
		var e Envelope
		if strict(data, &e) == nil && slices.Contains(r.revoked, e.KeyID) {
			return nil, ErrRevoked
		}
		return nil, err
	}
	return parseRelease(payload)
}

// CheckInstalled checks a release signed when installRoot was current, against
// the keys known to be revoked today. A key merely replaced does not stop what it
// already signed.
func CheckInstalled(data []byte, installRoot *Root, revoked []string) (*Release, error) {
	payload, key, err := open(roleRelease, data, installRoot.release)
	if err != nil {
		return nil, err
	}
	if slices.Contains(revoked, KeyID(key)) {
		return nil, ErrRevoked
	}
	return parseRelease(payload)
}

// RevokedIDs names the keys this root revokes. A server keeps them for good: a
// later root that forgets one does not bring it back.
func (r *Root) RevokedIDs() []string { return slices.Clone(r.revoked) }

// SignsIndex says whether this root still lets a key sign the index.
func (r *Root) SignsIndex(keyID string) bool {
	return slices.ContainsFunc(r.index, func(k ed25519.PublicKey) bool { return KeyID(k) == keyID })
}

// SignerOf names the key an envelope claims. Only useful on a document already
// proved: it says which key the floors it set depend on.
func SignerOf(data []byte) string {
	var e Envelope
	if strict(data, &e) != nil {
		return ""
	}
	return e.KeyID
}

func parseRelease(payload []byte) (*Release, error) {
	var rel Release
	if err := strict(payload, &rel); err != nil {
		return nil, fmt.Errorf("repo: release: %w", err)
	}
	if rel.ID == "" || rel.Sequence == 0 || len(rel.Definition) == 0 {
		return nil, errors.New("repo: incomplete release")
	}
	for p, a := range rel.Platforms {
		if a.Size <= 0 || a.Size > MaxArchive || !isDigest(a.SHA256) || !isDigest(a.Tree) || !validPlatform(p) {
			return nil, fmt.Errorf("repo: release: bad artifact for %q", p)
		}
	}
	return &rel, nil
}

func isDigest(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == sha256.Size && s == strings.ToLower(s)
}

// validPlatform: servers up to 1.5.0 know the two Linux ones only, and refuse the
// whole release otherwise (ADR 0075, §7).
func validPlatform(p string) bool {
	return p == "linux/amd64" || p == "linux/arm64" || p == "windows/amd64"
}

// Index lists the latest releases, signed by an index key.
type Index struct {
	Version uint64    `json:"version"`
	Expires time.Time `json:"expires"`
	// Releases are complete signed documents: one file says everything, and a
	// stolen index key can only choose among what a release key signed.
	Releases []json.RawMessage `json:"releases"`
}

// OpenIndex checks an index: its signature, its age, and that it is not older
// than one already seen, which would hide a fix.
func (r *Root) OpenIndex(data []byte, minVersion uint64, now time.Time) (*Index, error) {
	payload, _, err := open(roleIndex, data, r.index)
	if err != nil {
		return nil, err
	}
	var ix Index
	if err := strict(payload, &ix); err != nil {
		return nil, fmt.Errorf("repo: index: %w", err)
	}
	if ix.Version == 0 {
		return nil, errors.New("repo: an index has a version from 1")
	}
	if ix.Version < minVersion {
		return nil, fmt.Errorf("%w: index %d, seen %d", ErrRollback, ix.Version, minVersion)
	}
	if !now.Before(ix.Expires) {
		return nil, fmt.Errorf("%w on %s", ErrExpired, ix.Expires.UTC().Format(time.RFC3339))
	}
	if ix.Expires.Sub(now) > MaxIndexLife {
		return nil, errors.New("repo: this index claims to stay valid for too long")
	}
	return &ix, nil
}

// ArchivePath is where a repository keeps an archive. It is worked out here and
// never read from a document, so no document can point anywhere else.
func ArchivePath(id string, sequence uint64, platform string) string {
	return fmt.Sprintf("archives/%s/%d-%s.tar.gz", id, sequence, strings.ReplaceAll(platform, "/", "-"))
}

// ReleasePath is where the publishing tool keeps a signed release.
func ReleasePath(id string, sequence uint64) string {
	return fmt.Sprintf("releases/%s/%d.json", id, sequence)
}
