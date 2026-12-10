package ffmpeg

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"protoflix/server/internal/transcoding"
)

func TestParseProcStat(t *testing.T) {
	busy, total, ok := parseProcStat("cpu  100 5 50 800 20 3 2 0 7 0\ncpu0 1 2 3\n")
	if !ok || total != 980 || busy != 160 {
		t.Fatalf("busy %v total %v ok %v", busy, total, ok)
	}
	if _, _, ok := parseProcStat("intr 1 2 3\n"); ok {
		t.Fatal("read a line that is not the processors'")
	}
}

func TestCPUModelLinux(t *testing.T) {
	s := "processor\t: 0\nvendor_id\t: AuthenticAMD\nmodel name\t: AMD Ryzen 5   5600H with Radeon Graphics\n"
	if got := cpuModelLinux(s); got != "AMD Ryzen 5 5600H with Radeon Graphics" {
		t.Fatalf("model: %q", got)
	}
}

func writeSys(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

// RAPL's package counter gives watts between two reads, its wrap counted;
// an AMD card's hwmon gives them at once; a subzone is not the package.
func TestPowerMeters(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("RAPL's names hold a colon, which Windows refuses")
	}
	saved := sysPower
	sysPower = t.TempDir()
	t.Cleanup(func() { sysPower = saved })
	if raplPower() != nil {
		t.Fatal("a meter without RAPL")
	}
	writeSys(t, filepath.Join(sysPower, "powercap", "intel-rapl:0:0", "name"), "core\n")
	writeSys(t, filepath.Join(sysPower, "powercap", "intel-rapl:0:0", "energy_uj"), "5\n")
	writeSys(t, filepath.Join(sysPower, "powercap", "intel-rapl:0", "name"), "package-0\n")
	energy := filepath.Join(sysPower, "powercap", "intel-rapl:0", "energy_uj")
	writeSys(t, energy, "999000000\n")
	writeSys(t, filepath.Join(sysPower, "powercap", "intel-rapl:0", "max_energy_range_uj"), "1000000000\n")
	m := raplPower()
	if m == nil {
		t.Fatal("no RAPL meter")
	}
	ep := m.(*energyPower)
	if ep.path != energy {
		t.Fatalf("the subzone's: %s", ep.path)
	}
	if _, ok := m.Watts(); ok {
		t.Fatal("watts from a first read")
	}
	ep.lastAt = time.Now().Add(-2 * time.Second)
	writeSys(t, energy, "29000000\n") // wrapped: 30 J in 2 s
	if w, ok := m.Watts(); !ok || w < 14 || w > 15.1 {
		t.Fatalf("watts: %v %v", w, ok)
	}

	writeSys(t, filepath.Join(sysPower, "drm", "renderD128", "device", "hwmon", "hwmon3", "power1_average"), "23500000\n")
	a := amdPower("/dev/dri/renderD128")
	if a == nil {
		t.Fatal("no hwmon meter")
	}
	if w, ok := a.Watts(); !ok || w != 23.5 {
		t.Fatalf("hwmon: %v %v", w, ok)
	}
	if amdPower("/dev/dri/renderD129") != nil {
		t.Fatal("a meter for another card")
	}
}

// A card's encoder makes the samples first; the processor's last, x265 at
// half the frames.
func TestBenchEncoders(t *testing.T) {
	chains := []transcoding.Chain{
		{Hardware: transcoding.Hardware{Name: hardwareNVIDIA, EncodesHEVC: true}, Kind: hardwareNVIDIA},
		{Hardware: transcoding.Hardware{Name: vaapiName("/dev/dri/renderD129"), EncodesHEVC: true}, Kind: hardwareVAAPI},
		{Hardware: transcoding.Hardware{Name: "processor"}, Kind: transcoding.ChainProcessor},
	}
	got := benchEncoders(chains, transcoding.Bench4K)
	if len(got) != 3 || !slices.Contains(got[0].after, "hevc_nvenc") || !slices.Contains(got[1].after, "hevc_vaapi") ||
		!slices.Contains(got[2].after, "libx265") || !got[2].slow || got[0].slow {
		t.Fatalf("4K: %+v", got)
	}
	for _, a := range got[:2] {
		if !slices.Contains(a.after, "hevc_metadata=transfer_characteristics=16:colour_primaries=9:matrix_coefficients=9") {
			t.Fatalf("not tagged HDR10: %v", a.after)
		}
	}
	got = benchEncoders(chains[2:], transcoding.Bench1080)
	if len(got) != 1 || !slices.Contains(got[0].after, "libx264") || !slices.Contains(got[0].after, "20000000") {
		t.Fatalf("1080p: %+v", got)
	}
}
