package transcoding

import "math"

// What a conversion costs a chain, measured by the quick bench on this
// machine (ADR 0062 § 4), film by film: the decoder's time grows with the
// source's size and bitrate, the encoder's with the picture made. The bench
// times, on each card chain, its decoding alone and the whole conversion,
// at two bitrates of each reference source, every time with as many at once
// as saturate the chain: the chain's whole time is then shared between
// them, and each one's cost is that time over the source time they made.
//
// The cost of a film is the decoding's at its bits per pixel, between the
// two measured ones (never below the lighter one, beyond the heavier one
// further on the same line), plus the encoding's: the whole conversion's
// cost less the decoding's, at whichever bitrate leaves more. That sum is
// what a chain whose decoder and encoder share one engine spends (an Intel
// or AMD iGPU); where they are two (NVDEC and NVENC), it is more than the
// slower one, which is what such a chain spends: never less than measured.
//
// Admission (Manager.measuredRoom) sums the cost of the conversions under
// way: a chain takes one more while the sum, each kept at keepFor times
// real time, stays within its time. Never fewer than the detection's own
// rule takes: the model only adds what the bench shows the chain holds.

// CostModel is one chain's.
type CostModel struct {
	// Decode: by codec, as the chain decodes it.
	Decode []DecodeCost `json:"decode"`
	// Encode, EncodeTone: the chain's milliseconds per million pixels made,
	// beside the decoding (the larger of the picture and a quarter of the
	// source's: shrinking a picture costs too); EncodeTone with HDR10's
	// tones made SDR on the way, ToneSoft by the processor (SoftToneMap).
	Encode     float64 `json:"encode_ms_mpx"`
	EncodeTone float64 `json:"encode_tone_ms_mpx,omitempty"`
	ToneSoft   bool    `json:"tone_soft,omitempty"`
}

// DecodeCost is a codec's decoding on a chain: milliseconds per million
// pixels decoded, Lo at LoBits bits per pixel and Hi at HiBits.
type DecodeCost struct {
	Codec string `json:"codec"`
	// HW: decoded by the card; false, by the processor before the card.
	HW     bool    `json:"hw"`
	LoBits float64 `json:"lo_bits"`
	Lo     float64 `json:"lo_ms_mpx"`
	HiBits float64 `json:"hi_bits"`
	Hi     float64 `json:"hi_ms_mpx"`
}

// at: the cost at bits per pixel; bits unknown (0), the heavier one's.
func (d DecodeCost) at(bits float64) float64 {
	heavier := max(d.Lo, d.Hi)
	if bits <= 0 || d.HiBits <= d.LoBits {
		return heavier
	}
	if bits <= d.LoBits {
		return d.Lo
	}
	return max(d.Lo+(d.Hi-d.Lo)*(bits-d.LoBits)/(d.HiBits-d.LoBits), d.Lo)
}

// unknownFPS: a source whose pictures a second are unknown is counted at 30.
const unknownFPS = 30

// Share: what spec takes of the chain's time, per second of film, at real
// time; false for a conversion the bench did not measure the like of (a
// codec it did not decode, decoded elsewhere than it was, subtitles drawn,
// interlacing removed, HEVC made, Dolby Vision's tones). Hybrid ones, decoded
// on the processor, cost the encoding only.
func (cm *CostModel) Share(spec Spec) (float64, bool) {
	e := spec.Encode
	if cm == nil || e == nil || e.Hardware == "" {
		return 0, false
	}
	if e.BurnSubtitle != nil || e.Deinterlace || e.HEVC || e.KeepHDR || e.ToneDoVi {
		return 0, false
	}
	w, h := e.SourceWidth, e.SourceHeight
	if w <= 0 || h <= 0 {
		return 0, false
	}
	fps := e.SourceFrameRate
	if fps <= 0 {
		fps = unknownFPS
	}
	src := float64(w*h) / 1e6
	ow, oh := e.Width, e.Height
	if ow <= 0 || oh <= 0 {
		ow, oh = w, h
	}
	out := float64(ow*oh) / 1e6
	enc := cm.Encode
	if e.ToneMap {
		if e.SoftToneMap != cm.ToneSoft {
			return 0, false
		}
		enc = cm.EncodeTone
	}
	if enc <= 0 {
		return 0, false
	}
	dec := 0.0
	if !e.Hybrid && !spec.Hybrid {
		d, ok := cm.decode(spec.VideoCodec, e.HWDecode)
		if !ok {
			return 0, false
		}
		bits := 0.0
		if e.SourceBitrate > 0 {
			bits = float64(e.SourceBitrate) / (fps * src * 1e6)
		}
		dec = d.at(bits)
	}
	return fps * (dec*src + enc*max(out, src/4)) / 1000, true
}

// spec: the bench's conversion of src at rate, as the chain decoded it: to
// 1080p, HDR10's tones made SDR, as a browser's playback.
func (cm *CostModel) spec(src BenchSource, rate int64) Spec {
	hw := true
	if cm != nil {
		for _, d := range cm.Decode {
			if d.Codec == src.Codec {
				hw = d.HW
				break
			}
		}
	}
	e := &VideoEncode{Width: 1920, Height: 1080, SourceWidth: src.Width, SourceHeight: src.Height, SourceFrameRate: src.FPS,
		SourceBitDepth: src.BitDepth, SourceBitrate: rate, HWDecode: hw, Hardware: "bench", ToneMap: src.HDR10}
	if cm != nil && src.HDR10 {
		e.SoftToneMap = cm.ToneSoft
	}
	return Spec{VideoCodec: src.Codec, Encode: e}
}

func (cm *CostModel) decode(codec string, hw bool) (DecodeCost, bool) {
	for _, d := range cm.Decode {
		if d.Codec == codec && d.HW == hw {
			return d, true
		}
	}
	return DecodeCost{}, false
}

// keepNoRelease: the speed each conversion keeps on a chain whose places are
// not given back ahead (Manager.releases): ahead of its player from the
// start, it only has to stay so. Where places are given back, benchKeep:
// each must run far enough ahead to be stopped.
const keepNoRelease = 1.1

// keepFor: the speed a chain's conversions keep together.
func (m *Manager) keepFor(chain string) float64 {
	if m.releases(chain) {
		return benchKeep
	}
	return keepNoRelease
}

// measuredShare says, under mu, what spec takes of its chain by the bench's
// cost model, kept at keepFor; false where there is none or it does not know
// such a conversion.
func (m *Manager) measuredShare(spec Spec) (float64, bool) {
	cm := m.costModel(spec.Chain)
	if cm == nil {
		return 0, false
	}
	s, ok := cm.Share(spec)
	if !ok {
		return 0, false
	}
	return s * m.keepFor(spec.Chain), true
}

// costModel, under mu: the bench's for a chain ("": the only card).
func (m *Manager) costModel(chain string) *CostModel {
	if chain == ChainProcessor {
		return nil
	}
	if chain == "" {
		chain = m.hardware.Name
	}
	cb, ok := benchOf(m.bench, chain)
	if !ok {
		return nil
	}
	return cb.Cost
}

// entryShare, under mu: what a new entry holds of its chain by the model; 0
// for one not on a card, +Inf for one the model does not know (the chain
// then takes no more by the model while it runs).
func (m *Manager) entryShare(spec Spec) float64 {
	if spec.Encode == nil || spec.Encode.Hardware == "" || spec.Chain == ChainProcessor {
		return 0
	}
	if s, ok := m.measuredShare(spec); ok {
		return s
	}
	return math.Inf(1)
}

// measuredRoom says, under mu, whether spec fits its chain by the bench's
// cost model, beside the conversions under way there (self left out), the
// chain holding runs of them now; a consumer Nvidia card never beyond its
// sessions.
func (m *Manager) measuredRoom(spec Spec, self *entry, runs int, nvidia bool) bool {
	if nvidia && runs >= nvidiaSessions {
		return false
	}
	s, ok := m.measuredShare(spec)
	if !ok {
		return false
	}
	sum := s
	for _, e := range m.sessions {
		if e == self || !e.encode || e.released || e.ended() || e.chain != spec.Chain {
			continue
		}
		sum += e.mshare
	}
	return sum <= m.share()+costSlack
}

// share: the mode's budget of each chain (Policy.Budget), 1 for all.
func (m *Manager) share() float64 { return budgetShare(int(m.budget.Load())) }

// benchHybrid, under mu: the hybrid ones the bench measured a chain holding
// beside its own; false where it did not measure them.
func (m *Manager) benchHybrid(chain string) (int, bool) {
	cb, ok := benchOf(m.bench, chain)
	if !ok || !cb.HybridMeasured {
		return 0, false
	}
	return cb.Hybrid4K, true
}

// hybridOn, under mu: the hybrid conversions running on a chain, self left out.
func (m *Manager) hybridOn(chain string, self *entry) int {
	n := 0
	for _, e := range m.sessions {
		if e != self && e.encode && e.hybrid && !e.cpu && !e.released && !e.ended() && e.chain == chain {
			n++
		}
	}
	return n
}

// chainCost: a placed conversion's share of its chain where the card says
// what each costs (Hardware.EncodeCost); 0 elsewhere, and for a hybrid one
// (as roomFor, its decoder is not the card's).
func (m *Manager) chainCost(spec Spec) float64 {
	if spec.Chain == "" || spec.Chain == ChainProcessor || spec.Hybrid || spec.Encode == nil || spec.Encode.Hardware == "" {
		return 0
	}
	c := m.chainRunNamed(spec.Chain)
	if c == nil || c.Hardware.EncodeCost == nil {
		return 0
	}
	return c.Hardware.EncodeCost(spec)
}

// singleMost: with one card (Spec.Chain ""), the conversions it takes at most
// by the bench's model: twice its count, as a chain's (runsOf); its own count
// where it says what each costs (Hardware.EncodeCost: its count is measured
// too); a consumer Nvidia card's sessions at most.
func (m *Manager) singleMost() int {
	n := 2 * max(m.hardware.MaxEncodes, 1)
	if m.hardware.EncodeCost != nil {
		n = max(m.o.MaxEncodes, 1)
	}
	if m.hardware.Name == "nvidia" {
		n = min(n, nvidiaSessions)
	}
	return n
}
