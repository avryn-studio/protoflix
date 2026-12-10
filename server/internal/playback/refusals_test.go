package playback

import (
	"testing"

	ma "protoflix/server/internal/mediaanalysis"
)

// The reference TV never shows the AMD card's HEVC (2026-12-10): told so, the
// AMD card makes it H.264 and the RTX, keeping HDR in HEVC, comes first.
func TestARefusedChainCodecGoesToAnotherCard(t *testing.T) {
	pol := hybridPlacement(true)
	pol.AllCards = true
	in := hdrTV(forrest) // 40 Mb/s over the TV's 20: converted
	vegaPlan := func(cands []candidate) *Track {
		for _, c := range cands {
			if c.plan.Placement.Chain == "vaapi:/dev/dri/renderD129" {
				return videoTranscode(c.plan)
			}
		}
		return nil
	}
	if v := vegaPlan(place(in, laptopChains(), pol)); v == nil || v.OutCodec != "hevc" || !v.KeepHDR {
		t.Fatalf("without refusal, the AMD card keeps HDR in HEVC: %+v", v)
	}
	in.Refused = []Refusal{{Chain: "vaapi:/dev/dri/renderD129", Codec: "hevc", BitDepth: 10, HDR: "hdr10"}}
	after := place(in, laptopChains(), pol)
	if got := on(after); len(got) == 0 || got[0] != "nvidia" {
		t.Fatalf("refused on the AMD card: %v", got)
	}
	if v := videoTranscode(after[0].plan); v.OutCodec != "hevc" || !v.KeepHDR {
		t.Fatalf("the RTX keeps HDR in HEVC: %+v", v)
	}
	if v := vegaPlan(after); v == nil || v.OutCodec != "h264" {
		t.Fatalf("the AMD card no longer makes HEVC for it: %+v", v)
	}
}

// A file whose picture the device took and never showed is converted.
func TestARefusedFileIsConverted(t *testing.T) {
	v := forrest
	v.BitRate = 15e6 // under the TV's 20 Mb/s: played as it is
	in := hdrTV(v)
	in.Hardware = laptopChains()[0].Hardware
	in.Chain = "nvidia"
	if p := Decide(in); p.Mode != DirectPlay {
		t.Fatalf("without refusal: %s %+v", p.Mode, p.Reasons)
	}
	in.Refused = []Refusal{{Codec: "hevc", BitDepth: 10, HDR: "hdr10"}}
	p := Decide(in)
	if p.Mode != Transcode || !hasReason(p, "video_refused_by_device") {
		t.Fatalf("refused file: %s %+v", p.Mode, p.Reasons)
	}
	if t2 := videoTranscode(p); t2 == nil || t2.OutCodec != "hevc" {
		t.Fatalf("the card's own HEVC is still sent: %+v", t2)
	}
	// Another depth, or SDR, is another picture: it still plays as it is.
	in.Refused = []Refusal{{Codec: "hevc", BitDepth: 8}}
	if p := Decide(in); p.Mode != DirectPlay {
		t.Fatalf("an 8-bit refusal: %s %+v", p.Mode, p.Reasons)
	}
}

// H.264 is what everything falls back to: a refusal of it changes nothing.
func TestAnH264RefusalIsNotActedOn(t *testing.T) {
	rs := []Refusal{{Chain: "nvidia", Codec: "h264", BitDepth: 8}}
	if got := refusedOutputs(rs, "nvidia"); got != nil {
		t.Fatalf("refused outputs: %v", got)
	}
	if refusesFile([]Refusal{{Chain: "nvidia", Codec: "hevc"}}, &ma.Stream{Codec: "hevc"}) {
		t.Fatal("a chain's refusal is not the file's")
	}
}

func hasReason(p Plan, code string) bool {
	for _, r := range p.Reasons {
		if r.Code == code {
			return true
		}
	}
	return false
}
