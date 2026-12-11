package ffmpeg

import (
	"testing"

	"protoflix/server/internal/transcoding"
)

// The three films measured on the N100, as the server describes them: 4K
// HEVC to 1080p, H.264 by QSV, HDR10 tones on the card through Vulkan.
func n100Film(w, h, depth int, hdr bool) transcoding.Spec {
	e := transcoding.VideoEncode{Width: 1920, Height: h / 2, SourceWidth: w, SourceHeight: h, SourceFrameRate: 24000.0 / 1001,
		SourceBitDepth: depth, Hardware: vaapiName("/dev/dri/renderD128"), HWDecode: true, QSV: true, LowPower: true}
	if hdr {
		e.ToneMap, e.SoftToneMap, e.ToneFilter, e.ToneDynamic, e.CardTones, e.CardTonesVAAPI = true, true, true, true, true, true
	}
	return transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", Encode: &e}
}

var (
	forrest      = n100Film(3840, 1604, 10, true)
	interstellar = n100Film(3840, 2160, 10, true)
	heart        = n100Film(3840, 1600, 8, false)
)

// fits: how many of one conversion the shares let start, MaxEncodes aside.
func fits(s transcoding.Spec) int {
	n, sum := 0, 0.0
	for sum+n100Cost(s) <= 1+1e-9 {
		sum += n100Cost(s)
		n++
	}
	return n
}

// Seven Forrest, five Interstellar, eight Heart: what the N100 held in real
// time (README, 2026-11-30), and never one more.
func TestN100ViewersFollowTheFilm(t *testing.T) {
	for name, c := range map[string]struct {
		s    transcoding.Spec
		want int
	}{"Forrest": {forrest, 7}, "Interstellar": {interstellar, 5}, "Heart": {heart, 8}} {
		if got := min(fits(c.s), n100MaxEncodes); got != c.want {
			t.Errorf("%s: %d, want %d (share %.4f)", name, got, c.want, n100Cost(c.s))
		}
	}
	// Mixed: the shares add up.
	if sum := 4*n100Cost(forrest) + n100Cost(interstellar) + 2*n100Cost(heart); sum > 1 {
		t.Errorf("4 Forrest, 1 Interstellar, 2 Heart: %.3f", sum)
	}
	if sum := 4*n100Cost(interstellar) + 3*n100Cost(forrest); sum <= 1 {
		t.Errorf("4 Interstellar and 3 Forrest fit: %.3f", sum)
	}
}

// HDR10 to SDR in HEVC Main 10 (tones in 10 bits): six Forrest held, a
// seventh fell behind (2026-12-11); never more than H.264's.
func TestN100HEVC10Viewers(t *testing.T) {
	for name, c := range map[string]struct {
		s    transcoding.Spec
		want int
	}{"Forrest": {forrest, 6}, "Interstellar": {interstellar, 4}} {
		e := *c.s.Encode
		e.HEVC, e.SDR10, e.CardTonesP010, e.QSV, e.LowPowerHEVC = true, true, true, false, true
		s := c.s
		s.Encode = &e
		if got := min(fits(s), n100MaxEncodes); got != c.want || got > fits(c.s) {
			t.Errorf("%s: %d, want %d (H.264 %d)", name, got, c.want, fits(c.s))
		}
	}
}

// A smaller picture out is not counted lighter than the 1080p measured; a
// larger one, or more pictures a second, heavier.
func TestN100ShareNeverUnderTheMeasured(t *testing.T) {
	small := n100Film(3840, 2160, 10, true)
	small.Encode.Width, small.Encode.Height = 1280, 720
	if fits(small) != fits(interstellar) {
		t.Errorf("720p out: %d fit, 1080p %d", fits(small), fits(interstellar))
	}
	fast := n100Film(3840, 2160, 10, true)
	fast.Encode.SourceFrameRate = 60
	if n := fits(fast); n > 2 {
		t.Errorf("4K at 60: %d fit", n)
	}
	// VAAPI's encoder, slower than QSV's: no more than with QSV.
	vaapi := n100Film(3840, 1600, 8, false)
	vaapi.Encode.QSV = false
	if fits(vaapi) > fits(heart) {
		t.Errorf("VAAPI: %d, QSV %d", fits(vaapi), fits(heart))
	}
}

// What was not measured counts as under the fixed count of five: never more.
func TestN100UnmeasuredAtMostFive(t *testing.T) {
	for name, change := range map[string]func(*transcoding.Spec){
		"source not described": func(s *transcoding.Spec) {
			s.Encode.SourceWidth, s.Encode.SourceHeight, s.Encode.SourceFrameRate = 0, 0, 0
		},
		"bit depth unknown": func(s *transcoding.Spec) { s.Encode.SourceBitDepth = 0 },
		"H.264 source":      func(s *transcoding.Spec) { s.VideoCodec = "h264" },
		"HDR10 kept":        func(s *transcoding.Spec) { s.Encode.HEVC, s.Encode.KeepHDR = true, true },
		"HEVC out":          func(s *transcoding.Spec) { s.Encode.HEVC = true },
		"interlaced":        func(s *transcoding.Spec) { s.Encode.Deinterlace = true },
		"subtitles drawn":   func(s *transcoding.Spec) { i := 2; s.Encode.BurnSubtitle = &i },
		"tones elsewhere":   func(s *transcoding.Spec) { s.Encode.CardTones = false },
		"hybrid":            func(s *transcoding.Spec) { s.Encode.HWDecode, s.Encode.Hybrid = false, true },
		"small source": func(s *transcoding.Spec) {
			s.VideoCodec = "mpeg2video"
			s.Encode.SourceWidth, s.Encode.SourceHeight = 720, 576
		},
	} {
		s := n100Film(3840, 1600, 8, false)
		if name == "tones elsewhere" {
			s = n100Film(3840, 1604, 10, true)
		}
		e := *s.Encode
		s.Encode = &e
		change(&s)
		if n := fits(s); n > vaapiMaxEncodesLowPower {
			t.Errorf("%s: %d fit", name, n)
		}
	}
}

// The model applies to Alder Lake-N only, found by its PCI device.
func TestAlderLakeN(t *testing.T) {
	vendor, device := drmVendor, drmDevice
	t.Cleanup(func() { drmVendor, drmDevice = vendor, device })
	for _, c := range []struct {
		vendor, device string
		want           bool
	}{{"0x8086", "0x46d1", true}, {"0x8086", "0x46d4", true}, {"0x8086", "0x4c8a", false}, {"0x1002", "0x46d1", false}, {"", "", false}} {
		drmVendor = func(string) string { return c.vendor }
		drmDevice = func(string) string { return c.device }
		if got := isAlderLakeN("/dev/dri/renderD128"); got != c.want {
			t.Errorf("%s %s: %v", c.vendor, c.device, got)
		}
	}
}

// Hybrid conversions beside a Nvidia card's own, by its memory: one on the
// 4 GB RTX 3050, where a second failed; and the free memory it reports.
func TestNvidiaHybridFor(t *testing.T) {
	for _, c := range []struct{ mem, want int }{{0, 1}, {4096, 1}, {3072, 1}, {2048, 1}, {6144, 6}, {8192, 12}} {
		if got := nvidiaHybridFor(c.mem, nvidiaEncodesFor(c.mem, false, false), false); got != c.want {
			t.Errorf("%d MiB: %d, want %d", c.mem, got, c.want)
		}
	}
	// Never more NVENC sessions than a GeForce opens: eight with the card's own.
	for _, c := range []struct{ mem, encodes, want int }{{8192, 6, 2}, {8192, 7, 1}, {8192, 8, 0}, {4096, 5, 3}, {4096, 8, 0}, {0, 4, 1}} {
		if got := nvidiaHybridMax(c.mem, c.encodes, true); got != c.want {
			t.Errorf("%d MiB, %d encodes: %d hybrid, want %d", c.mem, c.encodes, got, c.want)
		}
	}
	for free, want := range map[int]bool{0: true, 399: false, 400: true, 2000: true, 150: false} {
		if got := nvidiaHasRoom(free); got != want {
			t.Errorf("%d MiB free: %v", free, got)
		}
	}
}
