package ffmpeg

import (
	"context"

	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/transcoding"
)

// The quick bench's side of the engine (transcoding.Bencher, ADR 0062 § 4):
// its two samples, made by this machine as the chains' probe makes its own,
// the watts where the machine says them, and what the fingerprint holds.

var _ transcoding.Bencher = Engine{}

// benchClip: the frames encoded; the sample is that clip again and again,
// copied, BenchSeconds long. A card's encoder makes it in a moment; x265 on
// the processor, where no card can, makes half as many.
const benchClip = 48

// BenchSamples writes each source in dir: the test pattern at the source's
// bitrate (our FFmpeg has no noise filter to add grain). A pattern is easier
// than a film; what that changes is measured against long benches on films
// (engine/ffmpeg/README.md, « Le banc rapide des modes d'énergie »).
func (e Engine) BenchSamples(ctx context.Context, dir string, chains []transcoding.Chain, sources []transcoding.BenchSource) (map[string]string, error) {
	if e.Path == "" {
		return nil, transcoding.ErrStart
	}
	out := map[string]string{}
	for _, src := range sources {
		name := src.Name + ".mkv"
		var err error
		for _, args := range benchEncoders(chains, src) {
			if err = e.benchSample(ctx, dir, src, args, name); err == nil {
				break
			}
		}
		if err != nil {
			return out, fmt.Errorf("%s: %w", src.Name, err)
		}
		out[src.Name] = name
	}
	return out, nil
}

// benchSample encodes the clip with args (input options, then output ones)
// and copies it into name, BenchSeconds long.
func (e Engine) benchSample(ctx context.Context, dir string, src transcoding.BenchSource, args benchArgs, name string) error {
	frames := benchClip
	if args.slow {
		frames /= 2
	}
	pattern := fmt.Sprintf("testsrc2=size=%dx%d:rate=%g", src.Width, src.Height, src.FPS)
	in := append(append([]string{}, args.before...), "-f", "lavfi", "-i", pattern, "-frames:v", strconv.Itoa(frames))
	clip := "clip-" + name
	if err := e.selfTestIn(ctx, dir, append(in, args.after...), "-y", clip); err != nil {
		return err
	}
	defer os.Remove(filepath.Join(dir, clip))
	loops := int(transcoding.BenchSeconds*src.FPS)/frames + 1
	return e.selfTestIn(ctx, dir, []string{"-stream_loop", strconv.Itoa(loops), "-i", clip, "-c", "copy",
		"-t", strconv.Itoa(transcoding.BenchSeconds)}, "-y", name)
}

type benchArgs struct {
	before, after []string
	slow          bool // on the processor
}

// benchEncoders: the ways to make src, a card's first.
func benchEncoders(chains []transcoding.Chain, src transcoding.BenchSource) []benchArgs {
	rate := strconv.FormatInt(src.BitRate, 10)
	hdr := "transfer_characteristics=16:colour_primaries=9:matrix_coefficients=9"
	var out []benchArgs
	for _, c := range chains {
		hw := c.Hardware
		h264Name, hevcName := nvencNames(hw.NVENC11)
		switch {
		case c.Kind == transcoding.ChainProcessor:
		case hw.Name == hardwareNVIDIA && src.Codec == "hevc" && hw.EncodesHEVC:
			a := benchArgs{after: []string{"-vf", "format=p010le", "-c:v", hevcName, "-profile:v", "main10", "-rc", "cbr", "-b:v", rate}}
			if src.HDR10 {
				a.after = append(a.after, "-bsf:v", "hevc_metadata="+hdr)
			}
			out = append(out, a)
		case hw.Name == hardwareNVIDIA && src.Codec == "h264":
			out = append(out, benchArgs{after: []string{"-vf", "format=nv12", "-c:v", h264Name, "-profile:v", "high", "-rc", "cbr", "-b:v", rate}})
		default:
			dev, ok := vaapiDevice(hw.Name)
			if !ok {
				continue
			}
			if src.Codec == "hevc" && hw.EncodesHEVC {
				a := benchArgs{before: vaapiDeviceArgs(dev), after: []string{"-vf", "format=p010,hwupload", "-c:v", "hevc_vaapi", "-profile:v", "main10", "-b:v", rate}}
				if src.HDR10 {
					a.after = append(a.after, "-bsf:v", "hevc_metadata="+hdr)
				}
				out = append(out, a)
			} else if src.Codec == "h264" {
				out = append(out, benchArgs{before: vaapiDeviceArgs(dev), after: []string{"-vf", "format=nv12,hwupload", "-c:v", encoderVAAPI, "-profile:v", "high", "-b:v", rate}})
			}
		}
	}
	switch src.Codec {
	case "hevc":
		params := "log-level=error"
		if src.HDR10 {
			params += ":colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc:" +
				"master-display=G(13250,34500)B(7500,3000)R(34000,16000)WP(15635,16450)L(10000000,1):max-cll=1000,400"
		}
		pix := "yuv420p"
		if src.BitDepth > 8 {
			pix = "yuv420p10le"
		}
		out = append(out, benchArgs{slow: true, after: []string{"-vf", "format=" + pix, "-c:v", "libx265", "-preset", "ultrafast", "-b:v", rate, "-x265-params", params}})
	case "h264":
		out = append(out, benchArgs{after: []string{"-c:v", "libx264", "-preset", "veryfast", "-profile:v", "high", "-b:v", rate, "-maxrate", rate, "-bufsize", rate}})
	}
	return out
}

// StartDecode decodes spec's video as Start would, with the same decoder and
// its options, and throws the pictures away: what the decoder alone costs
// (transcoding.Bencher). Its progress is read as a conversion's.
func (e Engine) StartDecode(ctx context.Context, spec transcoding.Spec, dir string) (transcoding.Run, error) {
	if spec.Encode == nil || spec.VideoIndex < 0 {
		return nil, transcoding.ErrStart
	}
	return e.start(ctx, spec, dir, decodeOnlyArgs(spec))
}

func decodeOnlyArgs(spec transcoding.Spec) []string {
	return []string{"-map", "0:" + strconv.Itoa(spec.VideoIndex), "-an", "-sn", "-dn", "-f", "null", "-"}
}

// PowerMeter: nvidia-smi for a Nvidia card; the kernel's hwmon for an AMD
// card (its whole chip for an iGPU); RAPL's package for the processor and
// an Intel iGPU, which share it. Nil where none is readable.
func (e Engine) PowerMeter(c transcoding.Chain) transcoding.PowerMeter {
	switch {
	case c.Kind == hardwareNVIDIA:
		m := smiPower{}
		if _, ok := m.Watts(); ok {
			return m
		}
	case c.Kind == hardwareVAAPI && c.Driver == "amdgpu":
		if dev, ok := vaapiDevice(c.Hardware.Name); ok {
			if m := amdPower(dev); m != nil {
				return m
			}
		}
	}
	if c.Kind == transcoding.ChainProcessor || (c.Kind == hardwareVAAPI && (c.Driver == "i915" || c.Driver == "xe")) {
		if m := raplPower(); m != nil {
			return m
		}
	}
	return nil
}

// smiPower reads the first card's power.draw.
type smiPower struct{}

func (smiPower) Watts() (float64, bool) {
	smi, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return 0, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, smi, "--query-gpu=power.draw", "--format=csv,noheader,nounits", "-i", "0").Output()
	if err != nil {
		return 0, false
	}
	w, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	return w, err == nil && w >= 0
}

// sysPower: the files the kernel says power in (sysfs; tests).
var sysPower = "/sys/class"

// hwmonPower reads a power1_average or power1_input, in microwatts.
type hwmonPower struct{ path string }

func (h hwmonPower) Watts() (float64, bool) {
	b, err := os.ReadFile(h.path)
	if err != nil {
		return 0, false
	}
	uw, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	return uw / 1e6, err == nil && uw >= 0
}

func amdPower(dev string) transcoding.PowerMeter {
	mons, _ := filepath.Glob(filepath.Join(sysPower, "drm", filepath.Base(dev), "device", "hwmon", "hwmon*"))
	for _, mon := range mons {
		for _, f := range []string{"power1_average", "power1_input"} {
			h := hwmonPower{filepath.Join(mon, f)}
			if _, ok := h.Watts(); ok {
				return h
			}
		}
	}
	return nil
}

// energyPower: watts from an energy counter in microjoules (RAPL), between
// two calls; the first says nothing.
type energyPower struct {
	path   string
	maxUJ  float64
	mu     sync.Mutex
	lastUJ float64
	lastAt time.Time
}

func (p *energyPower) read() (float64, bool) {
	b, err := os.ReadFile(p.path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	return v, err == nil
}

func (p *energyPower) Watts() (float64, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	uj, ok := p.read()
	if !ok {
		return 0, false
	}
	now := time.Now()
	last, at := p.lastUJ, p.lastAt
	p.lastUJ, p.lastAt = uj, now
	if at.IsZero() || !now.After(at) {
		return 0, false
	}
	d := uj - last
	if d < 0 && p.maxUJ > 0 {
		d += p.maxUJ // the counter wrapped
	}
	if d < 0 {
		return 0, false
	}
	return d / 1e6 / now.Sub(at).Seconds(), true
}

// raplPower: the first package's counter, readable by the server (the
// kernel keeps it to root on many systems since 2020).
func raplPower() transcoding.PowerMeter {
	zones, _ := filepath.Glob(filepath.Join(sysPower, "powercap", "intel-rapl:*"))
	for _, z := range zones {
		if strings.Count(filepath.Base(z), ":") != 1 {
			continue // a subzone (core, uncore, dram)
		}
		name, _ := os.ReadFile(filepath.Join(z, "name"))
		if !strings.HasPrefix(strings.TrimSpace(string(name)), "package") {
			continue
		}
		p := &energyPower{path: filepath.Join(z, "energy_uj")}
		if mx, err := os.ReadFile(filepath.Join(z, "max_energy_range_uj")); err == nil {
			p.maxUJ, _ = strconv.ParseFloat(strings.TrimSpace(string(mx)), 64)
		}
		if _, ok := p.read(); ok {
			return p
		}
	}
	return nil
}

// CPUTimes: the processors' busy and total time (cpuTimes, by system).
func (Engine) CPUTimes() (busy, total float64, ok bool) { return cpuTimes() }

// parseProcStat reads the first line of /proc/stat: busy is all but idle
// and iowait.
func parseProcStat(s string) (busy, total float64, ok bool) {
	line, _, _ := strings.Cut(s, "\n")
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, false
	}
	for i, v := range f[1:] {
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return 0, 0, false
		}
		if i >= 8 {
			break // guest times are counted in user's already
		}
		total += n
		if i != 3 && i != 4 {
			busy += n
		}
	}
	return busy, total, total > 0
}

// BenchInfo: our FFmpeg's version, each card's driver, the processor's model.
func (e Engine) BenchInfo(ctx context.Context, chains []transcoding.Chain) transcoding.BenchInfo {
	info := transcoding.BenchInfo{Drivers: map[string]string{}, CPU: cpuModel()}
	info.FFmpeg, _ = e.Version(ctx)
	for _, c := range chains {
		switch {
		case c.Kind == hardwareNVIDIA:
			if v := smiDriver(ctx); v != "" {
				info.Drivers[c.Hardware.Name] = "driver " + v
			}
		case c.Kind == hardwareVAAPI || c.Kind == hardwareGS101:
			d := c.Driver
			if k := kernelRelease(); k != "" {
				d += " kernel " + k
			}
			if c.Hardware.VADrivers != "" {
				d += " va " + c.Hardware.VADrivers
			}
			info.Drivers[c.Hardware.Name] = strings.TrimSpace(d)
		}
	}
	return info
}

func smiDriver(ctx context.Context) string {
	smi, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return ""
	}
	out, err := exec.CommandContext(ctx, smi, "--query-gpu=driver_version", "--format=csv,noheader", "-i", "0").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func kernelRelease() string {
	b, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// cpuModelLinux reads the first "model name" (or "Hardware", on ARM) of
// /proc/cpuinfo.
func cpuModelLinux(s string) string {
	for _, line := range strings.Split(s, "\n") {
		k, v, ok := strings.Cut(line, ":")
		k = strings.TrimSpace(k)
		if ok && (k == "model name" || k == "Hardware") {
			return strings.Join(strings.Fields(v), " ")
		}
	}
	return ""
}
