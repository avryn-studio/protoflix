package ffmpeg

import (
	"slices"
	"testing"

	"protoflix/server/internal/transcoding"
)

func fakeFastCPUs(t *testing.T, cpus []int) {
	saved := fastCPUs
	t.Cleanup(func() { fastCPUs = saved })
	fastCPUs = func() []int { return cpus }
}

// sound: the picture copied, the sound converted.
var sound = transcoding.Spec{VideoIndex: 0, AudioIndex: 1}

func TestClaimCPUs(t *testing.T) {
	fakeFastCPUs(t, []int{4, 5, 6, 7})

	first, releaseFirst := claimCPUs(sound)
	if !slices.Equal(first, []int{4, 5, 6, 7}) {
		t.Fatalf("sound alone: %v, want the fast cores", first)
	}
	second, releaseSecond := claimCPUs(sound)
	if second != nil {
		t.Errorf("beside another: %v, want anywhere", second)
	}
	releaseFirst()
	releaseFirst() // a run is released once, by Stop and by its end
	if third, release := claimCPUs(sound); third != nil {
		t.Errorf("the second still runs: %v", third)
	} else {
		release()
	}
	releaseSecond()
	if running.Load() != 0 {
		t.Fatalf("%d still counted", running.Load())
	}

	sub := 2
	hw := func(change func(*transcoding.VideoEncode)) transcoding.Spec {
		e := transcoding.VideoEncode{Width: 1920, Height: 1080, Hardware: hardwareGS101, HWDecode: true, ToneMap: true}
		change(&e)
		return transcoding.Spec{VideoIndex: 0, AudioIndex: 1, Encode: &e}
	}
	for name, c := range map[string]struct {
		spec transcoding.Spec
		fast bool
	}{
		"picture on the hardware":  {hw(func(*transcoding.VideoEncode) {}), true},
		"all copied":               {transcoding.Spec{VideoIndex: 0, AudioIndex: 1, AudioCopy: true}, true},
		"picture by x264":          {transcoding.Spec{VideoIndex: 0, AudioIndex: 1, Encode: &transcoding.VideoEncode{Width: 1280, Height: 720}}, false},
		"decoded by the processor": {hw(func(e *transcoding.VideoEncode) { e.HWDecode = false }), false},
		"tones on the processor":   {hw(func(e *transcoding.VideoEncode) { e.SoftToneMap = true }), false},
		"deinterlaced":             {hw(func(e *transcoding.VideoEncode) { e.Deinterlace = true }), false},
		"subtitles drawn":          {hw(func(e *transcoding.VideoEncode) { e.BurnSubtitle = &sub }), false},
	} {
		cpus, release := claimCPUs(c.spec)
		if (cpus != nil) != c.fast {
			t.Errorf("%s: %v", name, cpus)
		}
		release()
	}
	if cpus, release := claimCPUs(transcoding.Spec{VideoIndex: -1, AudioIndex: 0}); cpus == nil {
		t.Error("music alone: anywhere")
	} else {
		release()
	}
	// A picture being converted counts: the sound then goes anywhere.
	_, releasePicture := claimCPUs(transcoding.Spec{VideoIndex: 0, AudioIndex: 1, Encode: &transcoding.VideoEncode{}})
	if cpus, release := claimCPUs(sound); cpus != nil {
		t.Errorf("beside a picture: %v", cpus)
	} else {
		release()
	}
	releasePicture()

	// A machine without slower cores: nothing changes.
	fakeFastCPUs(t, nil)
	if cpus, release := claimCPUs(sound); cpus != nil {
		t.Errorf("equal cores: %v", cpus)
	} else {
		release()
	}
	if running.Load() != 0 {
		t.Fatalf("%d still counted", running.Load())
	}
}

func TestStopReleasesCPUs(t *testing.T) {
	fakeFastCPUs(t, []int{4, 5, 6, 7})

	_, release := claimCPUs(sound)
	r := &run{cancel: func() {}, release: release}
	r.Abandon() // a seek: the run that replaces it starts alone
	if cpus, release := claimCPUs(sound); cpus == nil {
		t.Error("after a seek: anywhere")
	} else {
		release()
	}
	release() // its end, later: counted once
	if running.Load() != 0 {
		t.Fatalf("%d still counted", running.Load())
	}
}
