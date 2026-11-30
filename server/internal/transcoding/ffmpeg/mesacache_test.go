package ffmpeg

import (
	"os"
	"path/filepath"
	"testing"
)

// The shaders detection compiled are kept, and each run through Vulkan gets its
// own copy of them in its folder; nothing when detection left none.
func TestEachVulkanRunGetsItsOwnShaderCache(t *testing.T) {
	defer mesaCache.Store(mesaCache.Load())
	mesaCache.Store(nil)
	run := t.TempDir()
	keepMesaCache(t.TempDir()) // unconfined detection: no cache in its folder
	seedMesaCache(run)
	if _, err := os.Stat(filepath.Join(run, ".cache")); !os.IsNotExist(err) {
		t.Fatalf("no cache kept, yet the run got one: %v", err)
	}

	detection := t.TempDir()
	src := filepath.Join(detection, mesaCacheDir)
	if err := os.MkdirAll(filepath.Join(src, "a1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a1", "shader"), []byte("spirv"), 0o600); err != nil {
		t.Fatal(err)
	}
	keepMesaCache(detection)
	t.Cleanup(func() {
		if p := mesaCache.Load(); p != nil {
			_ = os.RemoveAll(*p)
		}
	})
	if err := os.RemoveAll(detection); err != nil { // detection's folder goes, the cache stays
		t.Fatal(err)
	}
	seedMesaCache(run)
	dst := filepath.Join(run, mesaCacheDir)
	if b, err := os.ReadFile(filepath.Join(dst, "a1", "shader")); err != nil || string(b) != "spirv" {
		t.Fatalf("copy: %q %v", b, err)
	}
	// The run's copy is its own.
	if err := os.WriteFile(filepath.Join(dst, "a1", "shader"), []byte("hostile"), 0o666); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(*mesaCache.Load(), "a1", "shader")); string(b) != "spirv" {
		t.Fatalf("kept cache changed: %q", b)
	}
}
