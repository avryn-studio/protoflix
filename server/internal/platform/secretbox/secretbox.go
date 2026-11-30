// Package secretbox encrypts secrets stored in the database (Freebox app
// token, debrid tokens…) with AES-256-GCM.
//
// The key is 32 random bytes in DATA_DIR/protoflix.key (mode 0600), created
// atomically on first start. A sealed value is:
//
//	version (1 byte) | nonce (12 bytes) | ciphertext+tag
//
// The associated data binds a value to where it is stored
// ("table/column/row-id"), so a sealed value copied to another row or column
// does not open. Secrets never appear in logs, errors or traces: errors here
// say what failed, never with what.
//
// If the key file is lost or replaced, stored secrets become unreadable:
// Open returns ErrUnreadable and the feature that owns the secret must ask
// the admin to enter or pair it again.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// KeyFile is the name of the key file inside the data directory.
const KeyFile = "protoflix.key"

const (
	keySize        = 32
	formatVersion1 = byte(1)
)

// ErrUnreadable means a sealed value cannot be opened with the current key:
// the key changed or was lost, or the value was altered or moved. The secret
// must be provided again (re-pairing, re-entering the token).
var ErrUnreadable = errors.New("secretbox: secret unreadable with the current key; it must be provided again")

// Box seals and opens secrets with one key.
type Box struct {
	aead cipher.AEAD
}

// New returns a box for a 32-byte key.
func New(key []byte) (*Box, error) {
	if len(key) != keySize {
		return nil, fmt.Errorf("secretbox: key must be %d bytes, got %d", keySize, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("secretbox: cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secretbox: gcm: %w", err)
	}
	return &Box{aead: aead}, nil
}

// AD builds the associated data for a value stored in table.column of row.
func AD(table, column string, row []byte) []byte {
	ad := make([]byte, 0, len(table)+len(column)+2+len(row))
	ad = append(ad, table...)
	ad = append(ad, '/')
	ad = append(ad, column...)
	ad = append(ad, '/')
	return append(ad, row...)
}

// Seal encrypts plaintext bound to ad.
func (b *Box) Seal(plaintext, ad []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("secretbox: nonce: %w", err)
	}
	out := make([]byte, 0, 1+len(nonce)+len(plaintext)+b.aead.Overhead())
	out = append(out, formatVersion1)
	out = append(out, nonce...)
	return b.aead.Seal(out, nonce, plaintext, ad), nil
}

// Open decrypts a value sealed with the same key and ad. Any failure
// (other key, altered value, wrong ad, unknown version) is ErrUnreadable.
func (b *Box) Open(sealed, ad []byte) ([]byte, error) {
	ns := b.aead.NonceSize()
	if len(sealed) < 1+ns+b.aead.Overhead() || sealed[0] != formatVersion1 {
		return nil, ErrUnreadable
	}
	nonce := sealed[1 : 1+ns]
	plain, err := b.aead.Open(nil, nonce, sealed[1+ns:], ad)
	if err != nil {
		return nil, ErrUnreadable
	}
	return plain, nil
}

// ErrKeyExposed is returned as a warning (with a valid key) when the key
// file can be read by other users. The caller logs it and carries on.
var ErrKeyExposed = errors.New("secretbox: the key file is readable by other users; restrict it to the server's user (chmod 600)")

// LoadOrCreateKey returns the key in dataDir, creating it on first start.
//
// Creation is atomic: the key is written to a temporary file, synced, then
// linked to its final name, which fails if another process got there first
// (that key is then read). Where hard links are not supported (exFAT, some
// mounts), the final name is created with O_EXCL instead. The directory is
// synced afterwards so the key survives a power cut.
//
// A key file of the wrong size is an error, never silently replaced:
// replacing it would make every stored secret unreadable.
//
// With a usable key, err may be ErrKeyExposed: a warning, not a failure.
func LoadOrCreateKey(dataDir string) ([]byte, error) {
	return LoadOrCreateFile(dataDir, KeyFile, keySize)
}

// LoadOrCreateFile reads the key dataDir/name of size bytes, or makes one: written whole under another
// name, then put in place, so that a crash never leaves a short key; readable by the server only, or
// ErrKeyExposed. The installation key goes this way too (audit V1, 7.2).
func LoadOrCreateFile(dataDir, name string, size int) ([]byte, error) {
	path := filepath.Join(dataDir, name)
	if key, err := readKeyFile(path, name, size); err == nil || !errors.Is(err, fs.ErrNotExist) {
		return key, err
	}

	key := make([]byte, size)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("secretbox: generate key: %w", err)
	}
	tmp, err := os.CreateTemp(dataDir, "."+name+"-*")
	if err != nil {
		return nil, fmt.Errorf("secretbox: create key: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil && !isUnsupported(err) {
		tmp.Close()
		return nil, fmt.Errorf("secretbox: key permissions: %w", err)
	}
	if _, err := tmp.Write(key); err != nil {
		tmp.Close()
		return nil, fmt.Errorf("secretbox: write key: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return nil, fmt.Errorf("secretbox: sync key: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return nil, fmt.Errorf("secretbox: close key: %w", err)
	}
	if err := os.Link(tmpName, path); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return readKeyFile(path, name, size) // another process created it first
		}
		// No hard links here: create the final name exclusively instead.
		if err := writeExclusive(path, key); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return readKeyFile(path, name, size)
			}
			return nil, fmt.Errorf("secretbox: install key: %w", err)
		}
	}
	syncDir(dataDir)
	return key, nil
}

// writeExclusive creates path (failing if it exists) and writes key to it.
// A partial file left by a crash fails readKey's size check: loud, not silent.
func writeExclusive(path string, key []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(key); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}

// syncDir makes the new directory entry durable (Linux and other Unix).
// Windows cannot open a directory for syncing; NTFS journals the entry.
func syncDir(dir string) {
	if runtime.GOOS == "windows" {
		return
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
}

func readKeyFile(path, name string, size int) ([]byte, error) {
	key, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(key) != size {
		return nil, fmt.Errorf("secretbox: key file %s has %d bytes, expected %d; restore it from a backup", name, len(key), size)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0o077 != 0 {
			return key, ErrKeyExposed
		}
	}
	return key, nil
}

// isUnsupported reports a chmod that the platform doesn't implement (Windows
// ignores most mode bits; the file still inherits the directory's ACL).
func isUnsupported(err error) bool {
	return errors.Is(err, errors.ErrUnsupported)
}
