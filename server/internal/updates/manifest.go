// Package updates keeps the server and its web client up to date (ADR 0027).
//
// The server, which runs unprivileged and faces the network, only finds and
// downloads a release. A small root service installs it, having checked the
// signature itself with the keys of the installed binary: a compromised server
// can ask for nothing but a newer release signed by the project.
package updates

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Artifact is a file of a release.
type Artifact struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Manifest describes the latest release of a channel. Artifacts go by
// "<kind>-<arch>": deb-amd64, tar-arm64, win-amd64.
type Manifest struct {
	Version    string              `json:"version"`
	ReleasedAt time.Time           `json:"released_at"`
	Notes      string              `json:"notes,omitempty"`
	Artifacts  map[string]Artifact `json:"artifacts"`
	// Images are the container images, by architecture ("amd64"), for an
	// updater given the Docker socket (image.go).
	Images map[string]Image `json:"images,omitempty"`
	// Expires is when this signed manifest stops being believed (audit V1, 8.1): the
	// publisher signs it again before then, new version or not (protoflix-release renew).
	// Without it, whoever holds the update site could keep serving an old manifest, hiding
	// a security fix, or an older release that is still newer than an installed one.
	Expires time.Time `json:"expires,omitempty"`
}

// ManifestLife is how long a manifest is signed for. The release key stays on the
// publisher's own computer: it is renewed by hand, at least once in this time.
const ManifestLife = 30 * 24 * time.Hour

// ErrStale is a manifest past its date, or one carrying none.
var ErrStale = errors.New("updates: the update manifest is out of date")

// Fresh says whether a manifest is still to be believed at now. Only a manifest that offers
// a newer version is held to it: those published before this check carry no date, and only
// name versions older than any server that checks.
func (m Manifest) Fresh(now time.Time) error {
	if m.Expires.IsZero() {
		return fmt.Errorf("%w: it carries no expiry date", ErrStale)
	}
	if !now.Before(m.Expires) {
		return fmt.Errorf("%w: it expired on %s, and the publisher has not signed it again", ErrStale, m.Expires.UTC().Format(time.DateOnly))
	}
	return nil
}

// signedPrefix keeps a signature from meaning anything anywhere else.
const signedPrefix = "protoflix-update-v1\n"

// maxArtifact bounds what is downloaded, whatever a manifest says.
const maxArtifact = 2 << 30

// Errors of a manifest.
var (
	ErrBadSignature = errors.New("updates: the signature does not match")
	ErrBadManifest  = errors.New("updates: unusable manifest")
)

// Sign signs a manifest's bytes.
func Sign(raw []byte, key ed25519.PrivateKey) []byte {
	return ed25519.Sign(key, append([]byte(signedPrefix), raw...))
}

// Verify checks a manifest's signature, then reads it: nothing unsigned is
// ever parsed.
func Verify(raw, sig []byte, keys []ed25519.PublicKey) (Manifest, error) {
	msg := append([]byte(signedPrefix), raw...)
	ok := false
	for _, k := range keys {
		if len(k) == ed25519.PublicKeySize && ed25519.Verify(k, msg, sig) {
			ok = true
			break
		}
	}
	if !ok {
		return Manifest{}, ErrBadSignature
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return Manifest{}, fmt.Errorf("%w: %v", ErrBadManifest, err)
	}
	if _, err := parseVersion(m.Version); err != nil {
		return Manifest{}, fmt.Errorf("%w: %v", ErrBadManifest, err)
	}
	for name, a := range m.Artifacts {
		if len(a.SHA256) != 64 || a.Size <= 0 || a.Size > maxArtifact || !strings.HasPrefix(a.URL, "http") {
			return Manifest{}, fmt.Errorf("%w: artifact %s", ErrBadManifest, name)
		}
	}
	for arch, im := range m.Images {
		if !im.valid() {
			return Manifest{}, fmt.Errorf("%w: image %s", ErrBadManifest, arch)
		}
	}
	return m, nil
}

// ParseKeys reads a comma-separated list of base64 public keys. Two at a time
// is how a key is replaced.
func ParseKeys(s string) ([]ed25519.PublicKey, error) {
	var out []ed25519.PublicKey
	for p := range strings.SplitSeq(s, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		b, err := base64.StdEncoding.DecodeString(p)
		if err != nil || len(b) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("updates: bad public key %q", p)
		}
		out = append(out, ed25519.PublicKey(b))
	}
	return out, nil
}

type version struct {
	core [3]int
	pre  string
}

func parseVersion(s string) (version, error) {
	var v version
	core, pre, hasPre := strings.Cut(strings.TrimPrefix(s, "v"), "-")
	if hasPre && pre == "" {
		return v, fmt.Errorf("version %q", s)
	}
	v.pre = pre
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return v, fmt.Errorf("version %q", s)
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, fmt.Errorf("version %q", s)
		}
		v.core[i] = n
	}
	return v, nil
}

// Newer reports whether a is a later version than b. A version that cannot be
// read, such as a development build, is never later and never earlier.
func Newer(a, b string) bool {
	va, err := parseVersion(a)
	if err != nil {
		return false
	}
	vb, err := parseVersion(b)
	if err != nil {
		return false
	}
	for i := range va.core {
		if va.core[i] != vb.core[i] {
			return va.core[i] > vb.core[i]
		}
	}
	switch {
	case va.pre == vb.pre:
		return false
	case va.pre == "":
		return true
	case vb.pre == "":
		return false
	}
	return comparePre(va.pre, vb.pre) > 0
}

// comparePre follows SemVer: dot-separated, numbers by value and below words.
func comparePre(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		na, ea := strconv.Atoi(as[i])
		nb, eb := strconv.Atoi(bs[i])
		switch {
		case ea == nil && eb == nil:
			if na != nb {
				return na - nb
			}
		case ea == nil:
			return -1
		case eb == nil:
			return 1
		default:
			if c := strings.Compare(as[i], bs[i]); c != 0 {
				// "rc10" after "rc9": the letters, then the number.
				if d, ok := compareTagged(as[i], bs[i]); ok {
					return d
				}
				return c
			}
		}
	}
	return len(as) - len(bs)
}

func compareTagged(a, b string) (int, bool) {
	split := func(s string) (string, int, bool) {
		i := len(s)
		for i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
			i--
		}
		n, err := strconv.Atoi(s[i:])
		return s[:i], n, err == nil
	}
	ta, na, oka := split(a)
	tb, nb, okb := split(b)
	if !oka || !okb || ta != tb {
		return 0, false
	}
	return na - nb, true
}

func sameMajor(a, b string) bool {
	va, err := parseVersion(a)
	if err != nil {
		return false
	}
	vb, err := parseVersion(b)
	return err == nil && va.core[0] == vb.core[0]
}
