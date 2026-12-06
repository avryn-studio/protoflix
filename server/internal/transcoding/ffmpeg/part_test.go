package ffmpeg

import (
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/transcoding"
)

// A part that continues a playlist ("never pause") writes its own init
// segment and playlist, numbers its segments on, and keeps its times after
// those of the parts before it; a run of its own is as before.
func TestArgsOfAPart(t *testing.T) {
	enc := transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 4e6}
	s := strings.Join(Args(transcoding.Spec{VideoIndex: 0, AudioIndex: 1, Encode: &enc,
		Part: &transcoding.Part{N: 2, FirstSegment: 42, TimeOffset: 84084 * time.Millisecond}}), " ")
	for _, want := range []string{"-output_ts_offset 84.084000 -start_number 42", "-hls_fmp4_init_filename init2.mp4",
		"-hls_segment_options use_editlist=0:movflags=+frag_discont+negative_cts_offsets", "-hls_segment_filename seg%05d.m4s"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %s", want, s)
		}
	}
	if !strings.HasSuffix(s, " part2.m3u8") {
		t.Errorf("playlist: %s", s)
	}
	s = strings.Join(Args(transcoding.Spec{VideoIndex: 0, AudioIndex: 1, Encode: &enc}), " ")
	if strings.Contains(s, "-start_number") || strings.Contains(s, "-output_ts_offset") ||
		!strings.Contains(s, "-hls_fmp4_init_filename init.mp4") || !strings.HasSuffix(s, " index.m3u8") {
		t.Errorf("a run of its own: %s", s)
	}
}

// A converted picture's first part starts at zero, written as the parts after
// it, its sound at zero too, priming first (startsAtZero). Copied sound, or a
// copied picture, keeps the times as before.
func TestFirstPartStartsAtZero(t *testing.T) {
	enc := transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 4e6, Hardware: hardwareNVIDIA}
	s := strings.Join(Args(transcoding.Spec{VideoIndex: 0, AudioIndex: 1, Encode: &enc}), " ")
	for _, want := range []string{"-af " + zeroAudio + " -c:a aac", "-avoid_negative_ts disabled",
		"-hls_segment_options use_editlist=0:movflags=+frag_discont+negative_cts_offsets"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %s", want, s)
		}
	}
	// A downmix goes first in the sound's one chain.
	s = strings.Join(Args(transcoding.Spec{VideoIndex: 0, AudioIndex: 1, Encode: &enc, AudioChannels: 2, AudioDownmix: true}), " ")
	if strings.Count(s, "-af ") != 1 || !strings.Contains(s, ",alimiter=limit=0.891:level=false:latency=true,"+zeroAudio+" ") {
		t.Errorf("downmix: %s", s)
	}
	// No sound: the picture alone.
	if s = strings.Join(Args(transcoding.Spec{VideoIndex: 0, AudioIndex: -1, Encode: &enc}), " "); !strings.Contains(s, "-avoid_negative_ts disabled") || strings.Contains(s, "-af") {
		t.Errorf("no sound: %s", s)
	}
	// Copied sound: the picture at zero all the same, the sound from zero, as
	// it is (the TV moved its sound at the first join otherwise, 2026-12-06).
	s = strings.Join(Args(transcoding.Spec{VideoIndex: 0, AudioIndex: 1, AudioCopy: true, Encode: &enc}), " ")
	for _, want := range []string{"-c:a copy -copypriorss:a 0 ", "-avoid_negative_ts disabled",
		"-hls_segment_options use_editlist=0:movflags=+frag_discont+negative_cts_offsets"} {
		if !strings.Contains(s, want) || strings.Contains(s, "first_pts") {
			t.Errorf("sound copied: missing %q in %s", want, s)
		}
	}
	for name, spec := range map[string]transcoding.Spec{
		"picture copied": {VideoIndex: 0, AudioIndex: 1},
		"a later part":   {VideoIndex: 0, AudioIndex: 1, Encode: &enc, Part: &transcoding.Part{N: 1, FirstSegment: 7, TimeOffset: 14 * time.Second}},
	} {
		if s := strings.Join(Args(spec), " "); strings.Contains(s, "avoid_negative_ts") || strings.Contains(s, "first_pts") {
			t.Errorf("%s: %s", name, s)
		}
	}
}

// Copied sound after a seek starts where the converted picture does, not at
// the keyframe before it; a copied picture keeps its keyframe.
func TestCopiedSoundStartsAtTheSeek(t *testing.T) {
	enc := transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 4e6}
	part := &transcoding.Part{N: 1, FirstSegment: 73, TimeOffset: 144 * time.Second}
	s := strings.Join(Args(transcoding.Spec{VideoIndex: 0, AudioIndex: 1, AudioCopy: true, Encode: &enc, Seek: 144 * time.Second, Part: part}), " ")
	if !strings.Contains(s, "-c:a copy -copypriorss:a 0") {
		t.Errorf("a part: %s", s)
	}
	for name, spec := range map[string]transcoding.Spec{
		"picture copied":  {VideoIndex: 0, AudioIndex: 1, AudioCopy: true, Seek: 144 * time.Second},
		"sound converted": {VideoIndex: 0, AudioIndex: 1, Encode: &enc, Seek: 144 * time.Second, Part: part},
	} {
		if s := strings.Join(Args(spec), " "); strings.Contains(s, "copypriorss") {
			t.Errorf("%s: %s", name, s)
		}
	}
}

// A part's sound starts where the previous part's ends (Part.SoundEnd), up
// to a second from its picture: copied, the packets before it dropped;
// converted, silence up to the picture, priming first. Unknown or farther:
// at the picture, as before.
func TestSoundFollowsThePreviousPart(t *testing.T) {
	enc := transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 4e6, Hardware: hardwareNVIDIA}
	at := 270019750 * time.Microsecond
	part := &transcoding.Part{N: 2, FirstSegment: 137, TimeOffset: at, SoundEnd: at - 128083*time.Microsecond}
	s := strings.Join(Args(transcoding.Spec{VideoIndex: 0, AudioIndex: 1, AudioCopy: true, Encode: &enc, Seek: at, Part: part}), " ")
	if !strings.Contains(s, `-c:a copy -copypriorss:a 1 -bsf:a noise=drop=lt(pts*tb\,-0.129083) `) {
		t.Errorf("copied: %s", s)
	}
	s = strings.Join(Args(transcoding.Spec{VideoIndex: 0, AudioIndex: 1, Encode: &enc, Seek: at, Part: part}), " ")
	// 1024 - 0.128083 s at 48 kHz (6148 samples).
	if !strings.Contains(s, "-af aresample=48000,aresample=async=1:min_hard_comp=0.001:first_pts=-5124 -c:a aac") {
		t.Errorf("converted: %s", s)
	}
	over := &transcoding.Part{N: 2, FirstSegment: 137, TimeOffset: at, SoundEnd: at + 18*time.Millisecond}
	if s = strings.Join(Args(transcoding.Spec{VideoIndex: 0, AudioIndex: 1, AudioCopy: true, Encode: &enc, Seek: at, Part: over}), " "); !strings.Contains(s, `noise=drop=lt(pts*tb\,0.017000)`) {
		t.Errorf("past the picture: %s", s)
	}
	for name, p := range map[string]*transcoding.Part{
		"unknown": {N: 2, FirstSegment: 137, TimeOffset: at},
		"too far": {N: 2, FirstSegment: 137, TimeOffset: at, SoundEnd: at - 2*time.Second},
	} {
		s := strings.Join(Args(transcoding.Spec{VideoIndex: 0, AudioIndex: 1, AudioCopy: true, Encode: &enc, Seek: at, Part: p}), " ")
		if !strings.Contains(s, "-c:a copy -copypriorss:a 0 ") || strings.Contains(s, "noise") {
			t.Errorf("%s, copied: %s", name, s)
		}
		if s := strings.Join(Args(transcoding.Spec{VideoIndex: 0, AudioIndex: 1, Encode: &enc, Seek: at, Part: p}), " "); strings.Contains(s, "first_pts") {
			t.Errorf("%s, converted: %s", name, s)
		}
	}
}
