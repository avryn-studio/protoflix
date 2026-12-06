package ffmpeg

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNvidiaSMIIsRead(t *testing.T) {
	name, total, used, ok := parseSMI("NVIDIA GeForce RTX 3050 Laptop GPU, 4096, 5\n")
	if !ok || name != "NVIDIA GeForce RTX 3050 Laptop GPU" || total != 4096<<20 || used != 5<<20 {
		t.Fatalf("%q %d %d %v", name, total, used, ok)
	}
	// 4 GiB, 5 MiB taken: 400 MiB kept for the driver.
	if b := cardBudget(total, used) >> 20; b != 3691 {
		t.Fatalf("budget %d MiB", b)
	}
	for _, bad := range []string{"", "No devices were found", "RTX, x, 5"} {
		if _, _, _, ok := parseSMI(bad); ok {
			t.Fatalf("read %q", bad)
		}
	}
}

// An AMD card with memory of its own is counted like the Nvidia one; an iGPU
// takes the system's.
func TestAnIGPUIsToldFromACard(t *testing.T) {
	saved := sysDRM
	t.Cleanup(func() { sysDRM = saved })
	sysDRM = t.TempDir()
	put := func(node string, total, used string) {
		dir := filepath.Join(sysDRM, node, "device")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(dir, "mem_info_vram_total"), []byte(total+"\n"), 0o600)
		_ = os.WriteFile(filepath.Join(dir, "mem_info_vram_used"), []byte(used+"\n"), 0o600)
	}
	put("renderD129", "536870912", "100000000") // a Ryzen 5 5600H's carve-out
	put("renderD130", "8589934592", "300000000")
	if _, _, own := vramOf("/dev/dri/renderD129"); own {
		t.Fatal("the iGPU has memory of its own")
	}
	if total, used, own := vramOf("/dev/dri/renderD130"); !own || total != 8<<30 || used != 300000000 {
		t.Fatalf("card: %d %d %v", total, used, own)
	}
	if _, _, own := vramOf("/dev/dri/renderD131"); own {
		t.Fatal("unknown as a card")
	}
	if l := vaapiLabel("amdgpu", "/dev/dri/renderD129"); l != "AMD · renderD129" {
		t.Fatal(l)
	}
}
