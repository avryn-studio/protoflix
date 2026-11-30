package secretbox

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

func newBox(t *testing.T) *Box {
	t.Helper()
	b, err := New(bytes.Repeat([]byte{7}, keySize))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSealOpenRoundTrip(t *testing.T) {
	b := newBox(t)
	ad := AD("tv_sources", "secret", []byte{1, 2, 3})
	sealed, err := b.Seal([]byte("app-token"), ad)
	if err != nil {
		t.Fatal(err)
	}
	if sealed[0] != formatVersion1 {
		t.Fatalf("version byte = %d", sealed[0])
	}
	if bytes.Contains(sealed, []byte("app-token")) {
		t.Fatal("plaintext visible in sealed value")
	}
	got, err := b.Open(sealed, ad)
	if err != nil || string(got) != "app-token" {
		t.Fatalf("Open = %q, %v", got, err)
	}
}

func TestSealUsesFreshNonce(t *testing.T) {
	b := newBox(t)
	ad := AD("t", "c", nil)
	a, _ := b.Seal([]byte("x"), ad)
	c, _ := b.Seal([]byte("x"), ad)
	if bytes.Equal(a, c) {
		t.Fatal("two seals of the same value are identical")
	}
}

func TestOpenRejectsWrongContext(t *testing.T) {
	b := newBox(t)
	sealed, _ := b.Seal([]byte("secret"), AD("tv_sources", "secret", []byte{1}))
	cases := map[string]func() ([]byte, error){
		"other row":    func() ([]byte, error) { return b.Open(sealed, AD("tv_sources", "secret", []byte{2})) },
		"other column": func() ([]byte, error) { return b.Open(sealed, AD("tv_sources", "other", []byte{1})) },
		"altered": func() ([]byte, error) {
			bad := append([]byte(nil), sealed...)
			bad[len(bad)-1] ^= 1
			return b.Open(bad, AD("tv_sources", "secret", []byte{1}))
		},
		"truncated": func() ([]byte, error) { return b.Open(sealed[:5], AD("tv_sources", "secret", []byte{1})) },
		"unknown version": func() ([]byte, error) {
			bad := append([]byte{9}, sealed[1:]...)
			return b.Open(bad, AD("tv_sources", "secret", []byte{1}))
		},
	}
	for name, open := range cases {
		if _, err := open(); !errors.Is(err, ErrUnreadable) {
			t.Errorf("%s: err = %v, want ErrUnreadable", name, err)
		}
	}
}

func TestLostKeyMakesSecretsUnreadable(t *testing.T) {
	old := newBox(t)
	sealed, _ := old.Seal([]byte("secret"), AD("t", "c", nil))
	other, _ := New(bytes.Repeat([]byte{8}, keySize))
	if _, err := other.Open(sealed, AD("t", "c", nil)); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("err = %v, want ErrUnreadable", err)
	}
}

func TestNewRejectsBadKeySize(t *testing.T) {
	if _, err := New(make([]byte, 16)); err == nil {
		t.Fatal("16-byte key accepted")
	}
}

func TestLoadOrCreateKey(t *testing.T) {
	dir := t.TempDir()
	k1, err := LoadOrCreateKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(k1) != keySize {
		t.Fatalf("key size %d", len(k1))
	}
	k2, err := LoadOrCreateKey(dir)
	if err != nil || !bytes.Equal(k1, k2) {
		t.Fatalf("second load differs: %v", err)
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(filepath.Join(dir, KeyFile))
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %v, want 0600", info.Mode().Perm())
		}
	}
	// No temporary files left behind.
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("files in data dir: %d, want 1", len(entries))
	}
}

func TestLoadOrCreateKeyConcurrentStartsAgree(t *testing.T) {
	dir := t.TempDir()
	keys := make([][]byte, 8)
	var wg sync.WaitGroup
	for i := range keys {
		wg.Add(1)
		go func() {
			defer wg.Done()
			k, err := LoadOrCreateKey(dir)
			if err != nil {
				t.Error(err)
			}
			keys[i] = k
		}()
	}
	wg.Wait()
	for _, k := range keys[1:] {
		if !bytes.Equal(k, keys[0]) {
			t.Fatal("concurrent starts produced different keys")
		}
	}
}

func TestCorruptKeyFileIsAnErrorNotReplaced(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, KeyFile)
	if err := os.WriteFile(path, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateKey(dir); err == nil {
		t.Fatal("corrupt key accepted")
	}
	got, _ := os.ReadFile(path)
	if string(got) != "short" {
		t.Fatal("corrupt key file was replaced")
	}
}

func TestExposedKeyIsAWarning(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix permission bits on Windows")
	}
	dir := t.TempDir()
	k1, err := LoadOrCreateKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, KeyFile), 0o644); err != nil {
		t.Fatal(err)
	}
	k2, err := LoadOrCreateKey(dir)
	if !errors.Is(err, ErrKeyExposed) || !bytes.Equal(k1, k2) {
		t.Fatalf("exposed key: %v", err)
	}
}

func TestWriteExclusiveFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), KeyFile)
	key := bytes.Repeat([]byte{3}, keySize)
	if err := writeExclusive(path, key); err != nil {
		t.Fatal(err)
	}
	if err := writeExclusive(path, key); !errors.Is(err, os.ErrExist) {
		t.Fatalf("second create: %v", err)
	}
	got, err := readKeyFile(path, KeyFile, keySize)
	if err != nil || !bytes.Equal(got, key) {
		t.Fatalf("read back: %v", err)
	}
}
