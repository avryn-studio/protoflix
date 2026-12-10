package updates

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The fixtures are signed by apksigner (build-tools 37) with throwaway keys: a and b RSA 2048,
// ec P-256; app-a-v2.apk carries v2 only, the others v2 and v3. Their certificates, as
// `apksigner verify --print-certs` prints them:
const (
	certA  = "3b89a5eefedd5c95a0828c878ca377df78ba3da39cf64d2e4699bb9b19a73c5f"
	certB  = "ecb9eb005ad10cd01027519f3bca84b51ab3e115c331d7a1cbb5d762f98fb107"
	certEC = "4e57eed9b1af21d90f498e8bcb9787a014e2ab05b46a2a53a2cd8dd25c0c6f0d"
)

func TestAPKSigners(t *testing.T) {
	for file, want := range map[string]string{"app-a.apk": certA, "app-a-v2.apk": certA, "app-b.apk": certB, "app-ec.apk": certEC} {
		got, err := APKSigners(filepath.Join("testdata", file))
		if err != nil || !slices.Equal(got, []string{want}) {
			t.Errorf("%s: %v %v", file, got, err)
		}
	}
}

func TestAPKSignersRefuses(t *testing.T) {
	if _, err := APKSigners(filepath.Join("testdata", "app-unsigned.apk")); !errors.Is(err, ErrAPKSignature) {
		t.Errorf("unsigned: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join("testdata", "app-a.apk"))
	if err != nil {
		t.Fatal(err)
	}
	// One byte changed in the first entry, then in the central directory.
	for _, at := range []int{40, len(raw) - 60} {
		b := slices.Clone(raw)
		b[at] ^= 0x01
		p := filepath.Join(t.TempDir(), "x.apk")
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := APKSigners(p); !errors.Is(err, ErrAPKSignature) {
			t.Errorf("byte %d changed: %v %v", at, got, err)
		}
	}
	p := filepath.Join(t.TempDir(), "x.apk")
	if err := os.WriteFile(p, []byte("not a zip at all, not even close to one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := APKSigners(p); !errors.Is(err, ErrAPKSignature) {
		t.Errorf("not a zip: %v", err)
	}
}
