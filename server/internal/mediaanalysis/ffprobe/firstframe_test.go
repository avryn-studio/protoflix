package ffprobe

import (
	"testing"

	ma "protoflix/server/internal/mediaanalysis"
)

func TestFirstFrameCompletesColours(t *testing.T) {
	pq := `{"frames":[{"color_primaries":"bt2020","color_transfer":"smpte2084","color_space":"bt2020nc"}]}`
	hlg := `{"frames":[{"color_primaries":"bt2020","color_transfer":"arib-std-b67"}]}`
	for _, c := range []struct {
		name string
		in   ma.Stream
		raw  string
		want ma.HDR
	}{
		{"stream silent, HDR10 frame", ma.Stream{Kind: ma.Video, HDR: ma.SDR, BitDepth: 10}, pq, ma.HDR10},
		{"stream silent, HLG frame", ma.Stream{Kind: ma.Video, HDR: ma.SDR, BitDepth: 10}, hlg, ma.HLG},
		{"frame silent too", ma.Stream{Kind: ma.Video, HDR: ma.SDR, BitDepth: 10}, `{"frames":[{"color_transfer":"unknown"}]}`, ma.SDR},
		{"no frame", ma.Stream{Kind: ma.Video, HDR: ma.SDR, BitDepth: 10}, `{"frames":[]}`, ma.SDR},
		{"rubbish", ma.Stream{Kind: ma.Video, HDR: ma.SDR, BitDepth: 10}, `not json`, ma.SDR},
		{"Dolby Vision stays", ma.Stream{Kind: ma.Video, HDR: ma.DolbyVision, BitDepth: 10}, pq, ma.DolbyVision},
	} {
		st := c.in
		applyFirstFrame(&st, []byte(c.raw))
		if st.HDR != c.want {
			t.Errorf("%s: %s", c.name, st.HDR)
		}
	}
	st := ma.Stream{Kind: ma.Video, BitDepth: 10}
	applyFirstFrame(&st, []byte(pq))
	if st.ColorTransfer != "smpte2084" || st.ColorPrimaries != "bt2020" || st.ColorSpace != "bt2020nc" {
		t.Errorf("colours: %+v", st)
	}
}

func TestOnlyDeepPicturesWithoutColoursAreRead(t *testing.T) {
	for _, c := range []struct {
		st   ma.Stream
		want bool
	}{
		{ma.Stream{Kind: ma.Video, BitDepth: 10}, true},
		{ma.Stream{Kind: ma.Video, BitDepth: 8}, false},                             // no cost for the common case
		{ma.Stream{Kind: ma.Video, BitDepth: 10, ColorTransfer: "smpte2084"}, true}, // for its peak
		{ma.Stream{Kind: ma.Video, BitDepth: 10, ColorTransfer: "bt709"}, false},
		{ma.Stream{Kind: ma.Audio, BitDepth: 24}, false},
	} {
		if got := needsFirstFrame(c.st); got != c.want {
			t.Errorf("%+v: %v", c.st, got)
		}
	}
}

func TestPeakOfTheFirstFrame(t *testing.T) {
	frame := func(side string) []byte {
		return []byte(`{"frames":[{"color_transfer":"smpte2084","side_data_list":[` + side + `]}]}`)
	}
	for _, c := range []struct {
		side string
		want float64
	}{
		{`{"side_data_type":"Mastering display metadata","max_luminance":"10000000/10000"},{"side_data_type":"Content light level metadata","max_content":705,"max_average":400}`, 705},
		{`{"side_data_type":"Content light level metadata","max_content":0},{"side_data_type":"Mastering display metadata","max_luminance":"4000/1"}`, 4000},
		{`{"side_data_type":"Mastering display metadata","max_luminance":"0/1"}`, 0},
		{`{"side_data_type":"H.26[45] User Data Unregistered SEI message"}`, 0},
		{``, 0},
	} {
		st := ma.Stream{Kind: ma.Video, BitDepth: 10, ColorTransfer: "smpte2084", HDR: ma.DolbyVision}
		applyFirstFrame(&st, frame(c.side))
		if st.HDRPeakNits != c.want || st.HDR != ma.DolbyVision || st.ColorTransfer != "smpte2084" {
			t.Errorf("%s: %+v", c.side, st)
		}
	}
}
