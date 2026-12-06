package ffmpeg

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"protoflix/server/internal/transcoding"
)

const (
	// toneTableFile lies in the folder of the run, its working directory.
	toneTableFile = "tone.cube"
	// 33 points leave skin tones 5 levels off the chain, 65 add 230 ms to the start
	// of a run and of each jump; this one 80 ms.
	toneTableSize = 49
	// The table is worked out for a film's peak. Beyond, a film says nonsense.
	toneTableMinPeak = 100.0
	toneTableMaxPeak = 10000.0
)

// toneTableFilter does what toneMapChain does, read from a table: about twice the
// speed, as zscale is what limits that chain. Measured on three clips of real
// films against the chain: 49 to 52 dB, nothing visible (docs/testing/benchmarks).
// HDR10 only: the table is made for PQ, and for one peak.
//
// What it leaves differs from the chain above the film's stated peak, which the
// chain lets run past white and the table holds at white.
//
// In floats: FFmpeg's lut3d is optimised for them only, about 15 % faster
// than in 10 bits for the whole conversion (measured, FFmpeg 5.1). zscale
// converts to and from RGB: the table is only there when it is.
const toneTableFilter = "zscale=m=gbr:min=2020_ncl:r=full:rin=limited,format=gbrpf32le," +
	"lut3d=file=" + toneTableFile + ":interp=tetrahedral," +
	"zscale=m=709:min=gbr:r=limited:rin=full," +
	"setparams=range=tv:color_primaries=bt709:color_trc=bt709:colorspace=bt709"

// usesToneTable: this conversion reads its tones from a table.
func usesToneTable(e transcoding.VideoEncode) bool {
	return e.SoftToneMap && e.TonePeakNits > 0 && !e.ToneFilter
}

// toneFilter is ProtoFlix's FFmpeg's HDR10 tone mapping, in one pass from the
// scaled 10-bit picture: the table's curve, about 2.5 times faster
// (engine/ffmpeg/README.md). No peak: the frame's own, else 1000 nits.
func toneFilter(e transcoding.VideoEncode) string {
	if e.ToneHLG {
		// Said, not left to the frames: a build without HLG refuses the
		// option, where it would take the picture for PQ.
		return "tonemap_protoflix=trc=hlg"
	}
	if e.ToneDoVi {
		// Its peak is the RPU's: none given.
		if e.ToneDynamic {
			return "tonemap_protoflix=trc=dovi:dynamic=1"
		}
		return "tonemap_protoflix=trc=dovi"
	}
	f := "tonemap_protoflix"
	if e.TonePeakNits > 0 {
		f += "=peak=" + strconv.FormatFloat(e.TonePeakNits, 'f', 0, 64)
	}
	if e.ToneDynamic {
		// The white at each scene's peak, the film's as its ceiling: closest
		// to libplacebo's picture (engine/ffmpeg/README.md, step F).
		if e.TonePeakNits > 0 {
			return f + ":dynamic=1"
		}
		return f + "=dynamic=1"
	}
	return f
}

// toneTable is the same curve as toneMapChain for one peak, per pixel of PQ-coded
// BT.2020: to linear light, to BT.709 primaries, Hable with the colour ratios kept
// on the strongest channel, to the inverse BT.1886 zscale writes.
func toneTable(peakNits float64) []byte {
	peak := min(max(peakNits, toneTableMinPeak), toneTableMaxPeak) / 100
	white := hable(peak)
	linear := make([]float64, toneTableSize)
	for i := range linear {
		linear[i] = pqToLinear(float64(i) / (toneTableSize - 1))
	}
	var b bytes.Buffer
	b.Grow(toneTableSize * toneTableSize * toneTableSize * 24)
	b.WriteString("LUT_3D_SIZE " + strconv.Itoa(toneTableSize) + "\nDOMAIN_MIN 0 0 0\nDOMAIN_MAX 1 1 1\n")
	out := func(v float64, end byte) {
		b.WriteString(strconv.FormatFloat(math.Pow(min(max(v, 0), 1), 1/2.4), 'f', 6, 64))
		b.WriteByte(end)
	}
	for _, bl := range linear {
		for _, g := range linear {
			for _, r := range linear {
				R := 1.660491*r - 0.587641*g - 0.072850*bl
				G := -0.124550*r + 1.132900*g - 0.008349*bl
				B := -0.018151*r - 0.100579*g + 1.118730*bl
				sig := max(R, G, B, 1e-6)
				k := hable(sig) / white / sig
				out(R*k, ' ')
				out(G*k, ' ')
				out(B*k, '\n')
			}
		}
	}
	return b.Bytes()
}

// pqToLinear: 1.0 is 100 nits, as zscale's npl=100.
func pqToLinear(v float64) float64 {
	const m1, m2, c1, c2, c3 = 2610.0 / 16384, 2523.0 / 4096 * 128, 3424.0 / 4096, 2413.0 / 4096 * 32, 2392.0 / 4096 * 32
	p := math.Pow(v, 1/m2)
	return 100 * math.Pow(max(p-c1, 0)/(c2-c3*p), 1/m1)
}

func hable(x float64) float64 {
	const a, b, c, d, e, f = 0.15, 0.5, 0.1, 0.2, 0.02, 0.3
	return (x*(a*x+c*b)+d*e)/(x*(a*x+b)+d*f) - e/f
}

// toneTableWorks tries the filters used for playback.
func (e Engine) toneTableWorks(ctx context.Context) bool {
	dir, err := os.MkdirTemp("", "protoflix-tone")
	if err != nil {
		return false
	}
	defer os.RemoveAll(dir)
	if writeToneTable(dir, 1000) != nil {
		return false
	}
	// A path of the folder: the self-test has no working directory of its own.
	filter := strings.Replace(toneTableFilter, "file="+toneTableFile, "file="+escapeFilterPath(filepath.Join(dir, toneTableFile)), 1)
	return e.selfTestRun(ctx, []string{"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24", "-frames:v", "3",
		"-vf", "format=yuv420p10le,setparams=color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc," + filter}, "-f", "null", "-") == nil
}

// escapeFilterPath: a path as an option's value inside -vf, escaped twice:
// for the option (\ : ') and then, quoted, for the graph, which would
// otherwise take one level of backslashes away. Escaped once, a Windows path
// (C:\…) lost its colon's backslash in the graph and was cut at "C"; FFmpeg
// 9.0.2 (gyan.dev), 2026-12-05.
func escapeFilterPath(p string) string {
	opt := strings.NewReplacer(`\`, `\\`, `:`, `\:`, `'`, `\'`).Replace(p)
	return "'" + strings.ReplaceAll(opt, "'", `'\''`) + "'"
}

// writeToneTable puts the table where the filter reads it.
//
// A jump starts a new run in the same folder, for the same film: already there.
func writeToneTable(dir string, peakNits float64) error {
	path := filepath.Join(dir, toneTableFile)
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	tmp := path + ".tmp"
	// Read by the engine, which may run under the media service's account.
	if err := os.WriteFile(tmp, toneTable(peakNits), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
