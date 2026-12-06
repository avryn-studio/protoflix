package ffmpeg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"protoflix/server/internal/transcoding"
)

// What each chain is, beside what it does (ADR 0061): a name for people,
// whether it shares the system's memory, and how much of its own it has.

// nvidiaChain: the Nvidia card's name and free memory, from nvidia-smi, which
// comes with the driver. Without it, the memory is not counted: the card
// holds its MaxEncodes, as before.
func (e Engine) nvidiaChain(ctx context.Context, hw transcoding.Hardware) transcoding.Chain {
	c := transcoding.Chain{Hardware: hw, Kind: hardwareNVIDIA, Driver: "nvidia", Label: "Nvidia"}
	smi, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return c
	}
	// The first card: CUDA's device 0, the one FFmpeg opens.
	out, err := exec.CommandContext(ctx, smi, "--query-gpu=name,memory.total,memory.used", "--format=csv,noheader,nounits", "-i", "0").Output()
	if err != nil {
		return c
	}
	name, total, used, ok := parseSMI(string(out))
	if !ok {
		return c
	}
	c.Label = name
	c.MemoryBudget = cardBudget(total, used)
	return c
}

// parseSMI reads "name, total, used" (MiB) from nvidia-smi's CSV.
func parseSMI(out string) (name string, total, used int64, ok bool) {
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	f := strings.Split(line, ",")
	if len(f) != 3 {
		return "", 0, 0, false
	}
	t, err1 := strconv.ParseInt(strings.TrimSpace(f[1]), 10, 64)
	u, err2 := strconv.ParseInt(strings.TrimSpace(f[2]), 10, 64)
	if err1 != nil || err2 != nil || t <= 0 {
		return "", 0, 0, false
	}
	return strings.TrimSpace(f[0]), t << 20, u << 20, true
}

// cardBudget: what conversions may take of a card, what others hold at
// startup set aside, and 400 MiB for the driver's own (nvidiaEncodesFor).
func cardBudget(total, used int64) int64 {
	return max(total-used-400<<20, 0)
}

// vaapiChains tries every render node in turn, but not the Nvidia card's,
// which is the Nvidia chain.
func (e Engine) vaapiChains(ctx context.Context) []transcoding.Chain {
	var out []transcoding.Chain
	for _, dev := range renderNodes() {
		driver := vaapiDriver(dev)
		if driver == "nvidia" {
			continue
		}
		hw := e.vaapiOn(ctx, dev)
		if hw.Name == "" {
			continue
		}
		c := transcoding.Chain{Hardware: hw, Kind: hardwareVAAPI, Driver: driver, Label: vaapiLabel(driver, dev)}
		total, used, own := vramOf(dev)
		c.Integrated = !own
		if c.Integrated && driver == "amdgpu" {
			c.Capacity = amdIGPUCapacity
		}
		if own {
			c.MemoryBudget = cardBudget(total, used)
		} else {
			c.SystemMemory = true
		}
		out = append(out, c)
	}
	return out
}

// amdIGPUCapacity: what an AMD iGPU holds, in loads, each conversion keeping
// about 1.2 times real time. The Vega of a Ryzen 5 5600H beside its busy RTX
// (2026-11-29): five 4K HDR10 films (3.96 loads) fell to 1.0 to 1.2 times;
// alone, four held 1.32 (engine/ffmpeg/README.md).
const amdIGPUCapacity = 3.5

// vaapiLabel names a VA-API card by its maker and node: "AMD · renderD129".
func vaapiLabel(driver, dev string) string {
	maker := driver
	switch driver {
	case "amdgpu", "radeon":
		maker = "AMD"
	case "i915", "xe":
		maker = "Intel"
	case "":
		maker = "VA-API"
	}
	return maker + " · " + filepath.Base(dev)
}

// discreteVRAM: an AMD card with this much memory of its own or more is a
// card, not an iGPU's carve-out (512 MB on a Ryzen 5 5600H).
const discreteVRAM = 2 << 30

// vramOf reads an AMD card's own memory from the kernel (amdgpu's
// mem_info_vram_total and _used); own is false for an iGPU, or when unknown
// (Intel's iGPUs say nothing).
func vramOf(dev string) (total, used int64, own bool) {
	base := filepath.Join(sysDRM, filepath.Base(dev), "device")
	read := func(name string) int64 {
		b, err := os.ReadFile(filepath.Join(base, name))
		if err != nil {
			return 0
		}
		n, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		return n
	}
	total, used = read("mem_info_vram_total"), read("mem_info_vram_used")
	return total, used, total >= discreteVRAM
}

// sysDRM: where the kernel lists the render nodes (tests).
var sysDRM = "/sys/class/drm"
