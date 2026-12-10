// Package installkey is the succession of the installation key (ADR 0066).
//
// The installation key (DATA_DIR/push-install.key, an Ed25519 seed) is the
// server's identity: links between servers, the TV and the phone pin it, the
// push relay ties phones to it. A rotation does not cut them: the key that
// leaves signs the one that comes (an act of succession), and whoever pinned
// an old key follows the chain to the key it is shown.
package installkey

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// File holds the seed of the installation key; HistoryFile the acts of
// succession, public, oldest first.
const (
	File        = "push-install.key"
	HistoryFile = "key-history.json"
	pendingFile = File + ".new"
	domain      = "protoflix-key-succession-v1\n"
	// MaxServed: acts given in /server/info; MaxHeader: in a request's header.
	MaxServed = 8
	MaxHeader = 4
)

// ErrPending: a rotation stopped before the new key took its name.
var ErrPending = errors.New("a rotation of the installation key is not finished")

// Act says that From gave its place to To, at At: signed by From.
type Act struct {
	From ed25519.PublicKey
	To   ed25519.PublicKey
	At   int64
	Sig  []byte
}

func (a Act) message() []byte {
	var at [8]byte
	binary.BigEndian.PutUint64(at[:], uint64(a.At))
	m := make([]byte, 0, len(domain)+2*ed25519.PublicKeySize+8)
	m = append(m, domain...)
	m = append(m, a.From...)
	m = append(m, a.To...)
	return append(m, at[:]...)
}

// NewAct is old's act giving its place to to.
func NewAct(old ed25519.PrivateKey, to ed25519.PublicKey, at time.Time) Act {
	a := Act{From: old.Public().(ed25519.PublicKey), To: to, At: at.Unix()}
	a.Sig = ed25519.Sign(old, a.message())
	return a
}

// Valid: well formed, and signed by From.
func (a Act) Valid() bool {
	return len(a.From) == ed25519.PublicKeySize && len(a.To) == ed25519.PublicKeySize &&
		len(a.Sig) == ed25519.SignatureSize && ed25519.Verify(a.From, a.message(), a.Sig)
}

// Follow: the acts lead from pinned to served. Each act, in order, moves the
// current key on when it starts from it and is signed by it; any other is
// passed over. The clock plays no part.
func Follow(pinned, served ed25519.PublicKey, acts []Act) bool {
	if len(pinned) != ed25519.PublicKeySize || len(served) != ed25519.PublicKeySize {
		return false
	}
	cur := pinned
	for _, a := range acts {
		if bytes.Equal(a.From, cur) && a.Valid() {
			cur = a.To
		}
	}
	return bytes.Equal(cur, served)
}

type actJSON struct {
	From string `json:"from"`
	To   string `json:"to"`
	At   int64  `json:"at"`
	Sig  string `json:"sig"`
}

// KeyString is how a key is written: "ed25519:" and its base64 (as /server/info).
func KeyString(k ed25519.PublicKey) string { return "ed25519:" + base64.StdEncoding.EncodeToString(k) }

func parseKey(s string) ed25519.PublicKey {
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, "ed25519:"))
	if err != nil || !strings.HasPrefix(s, "ed25519:") || len(b) != ed25519.PublicKeySize {
		return nil
	}
	return b
}

// MarshalJSON writes the act as ADR 0066 says.
func (a Act) MarshalJSON() ([]byte, error) {
	return json.Marshal(actJSON{From: KeyString(a.From), To: KeyString(a.To), At: a.At, Sig: base64.StdEncoding.EncodeToString(a.Sig)})
}

// UnmarshalJSON reads one; a malformed key or signature gives an act that is
// not Valid, which Follow passes over.
func (a *Act) UnmarshalJSON(b []byte) error {
	var j actJSON
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	sig, _ := base64.StdEncoding.DecodeString(j.Sig)
	*a = Act{From: parseKey(j.From), To: parseKey(j.To), At: j.At, Sig: sig}
	return nil
}

// Last: the n most recent acts.
func Last(acts []Act, n int) []Act {
	if len(acts) > n {
		return acts[len(acts)-n:]
	}
	return acts
}

// Header is the value of Protoflix-Succession (or X-Protoflix-Succession):
// the last acts, in JSON, base64url. Empty when there is none.
func Header(acts []Act) string {
	if len(acts) == 0 {
		return ""
	}
	b, _ := json.Marshal(Last(acts, MaxHeader))
	return base64.RawURLEncoding.EncodeToString(b)
}

// ParseHeader reads it back; nothing when it is not one.
func ParseHeader(v string) []Act {
	if v == "" || len(v) > 4096 {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(v)
	if err != nil {
		return nil
	}
	var acts []Act
	if json.Unmarshal(b, &acts) != nil || len(acts) > MaxServed {
		return nil
	}
	return acts
}

// LoadHistory reads dir/key-history.json; none when the key never changed.
func LoadHistory(dir string) ([]Act, error) {
	b, err := os.ReadFile(filepath.Join(dir, HistoryFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var acts []Act
	if err := json.Unmarshal(b, &acts); err != nil {
		return nil, fmt.Errorf("%s: %w", HistoryFile, err)
	}
	return acts, nil
}

// CheckPending refuses to start while push-install.key.new is there.
func CheckPending(dir string) error {
	if _, err := os.Stat(filepath.Join(dir, pendingFile)); err == nil {
		return fmt.Errorf("%w: %s is still there. Run \"protoflix key rotate\" again (server stopped) to finish it",
			ErrPending, filepath.Join(dir, pendingFile))
	}
	return nil
}

// writeFile writes whole then puts in place.
func writeFile(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// Report says what a rotation did.
type Report struct {
	Old, New ed25519.PublicKey
	Retired  string // where the old seed is kept, "" when not kept
	Finished bool   // an interrupted rotation was finished
}

// Rotate gives the installation key of dir a successor.
//
// Order, so that a crash never leaves a server without a key, nor a key
// without its act:
//  1. the new seed is written whole to push-install.key.new (kept if there);
//  2. the act, signed by the old key, is added to key-history.json;
//  3. the old seed is kept aside (push-install.key.retired-<time>), unless
//     asked not to, then the new one takes the name push-install.key.
//
// A crash leaves push-install.key.new: the server refuses to start, and
// running the rotation again finishes it with the same new key.
func Rotate(dir string, keepOld bool, now time.Time, newSeed func() ([]byte, error)) (Report, error) {
	var rep Report
	oldSeed, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		return rep, fmt.Errorf("the installation key: %w", err)
	}
	if len(oldSeed) != ed25519.SeedSize {
		return rep, fmt.Errorf("the installation key: %d bytes, %d expected", len(oldSeed), ed25519.SeedSize)
	}
	old := ed25519.NewKeyFromSeed(oldSeed)
	pendingPath := filepath.Join(dir, pendingFile)
	seed, err := os.ReadFile(pendingPath)
	switch {
	case err == nil && len(seed) == ed25519.SeedSize:
		rep.Finished = true
	case err == nil || errors.Is(err, os.ErrNotExist):
		if seed, err = newSeed(); err != nil {
			return rep, err
		}
		if len(seed) != ed25519.SeedSize {
			return rep, errors.New("the new seed is not 32 bytes")
		}
		if err := writeFile(pendingPath, seed, 0o600); err != nil {
			return rep, err
		}
	default:
		return rep, err
	}
	next := ed25519.NewKeyFromSeed(seed)
	rep.Old, rep.New = old.Public().(ed25519.PublicKey), next.Public().(ed25519.PublicKey)

	acts, err := LoadHistory(dir)
	if err != nil {
		return rep, err
	}
	if n := len(acts); n == 0 || !bytes.Equal(acts[n-1].To, rep.New) {
		acts = append(acts, NewAct(old, rep.New, now))
		b, _ := json.MarshalIndent(acts, "", "  ")
		if err := writeFile(filepath.Join(dir, HistoryFile), append(b, '\n'), 0o644); err != nil {
			return rep, err
		}
	}
	if keepOld {
		rep.Retired = filepath.Join(dir, File+".retired-"+now.UTC().Format("20060102T150405Z"))
		if err := writeFile(rep.Retired, oldSeed, 0o600); err != nil {
			return rep, err
		}
	}
	if err := os.Rename(pendingPath, filepath.Join(dir, File)); err != nil {
		return rep, err
	}
	return rep, nil
}
