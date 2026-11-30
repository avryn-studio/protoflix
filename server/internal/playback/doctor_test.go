package playback

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

var t0 = time.Date(2026, 11, 9, 20, 0, 0, 0, time.UTC)

func timeline(kinds ...string) []SessionEvent {
	out := make([]SessionEvent, len(kinds))
	for i, k := range kinds {
		out[i] = SessionEvent{At: t0.Add(time.Duration(i) * 10 * time.Second), Kind: k}
	}
	return out
}

func findingCodes(d Diagnosis) []string {
	var out []string
	for _, f := range d.Findings {
		out = append(out, f.Code)
	}
	return out
}

func has(d Diagnosis, code string) bool {
	for _, f := range d.Findings {
		if f.Code == code {
			return true
		}
	}
	return false
}

func TestStallsLeaveOutStartAndSeeks(t *testing.T) {
	evs := timeline(EventStarted, EventBuffer, EventPlaying, EventSeek, EventBuffer, EventPlaying, EventBuffer, EventPlaying, EventEnded)
	n, ms := stallCount(evs, t0, false)
	if n != 1 || ms != 10_000 {
		t.Fatalf("stalls = %d, %d ms; want 1, 10000", n, ms)
	}
}

func TestSlowNetworkIsBlamed(t *testing.T) {
	h := &Health{Samples: 10, TpN: 10, TpMin: 2_000_000, TpSum: 30_000_000, TpLow: 8, NeededBps: 8_000_000, BufferMin: 0}
	d := Diagnose(DiagInput{Plan: Plan{Mode: DirectPlay}, Network: "remote", Health: h,
		Events: timeline(EventStarted, EventPlaying, EventBuffer, EventPlaying)})
	if d.Verdict != VerdictStalled || !has(d, "network_too_slow") || has(d, "server_too_slow") {
		t.Fatalf("got %s %v", d.Verdict, findingCodes(d))
	}
	if d.Findings[0].Fix != "lower_quality_remote" {
		t.Fatalf("fix = %s", d.Findings[0].Fix)
	}
	if *d.Measures.ThroughputAvgBps != 3_000_000 {
		t.Fatalf("avg = %d", *d.Measures.ThroughputAvgBps)
	}
}

func TestServerBehindIsBlamed(t *testing.T) {
	h := &Health{Samples: 10, TpN: 10, TpMin: 50_000_000, TpSum: 500_000_000, NeededBps: 8_000_000, Waits: 3, WaitsBehind: 3}
	plan := Plan{Mode: Transcode, Reasons: []Reason{{Code: "video_codec_unsupported", Track: "video"}, {Code: "subtitle_burn_in_required", Track: "subtitle"}}}
	d := Diagnose(DiagInput{Plan: plan, Network: "local", Health: h, Events: timeline(EventStarted, EventPlaying, EventBuffer, EventPlaying)})
	if !has(d, "server_too_slow") || has(d, "network_too_slow") || !has(d, "plan.video_codec_unsupported") {
		t.Fatalf("got %v", findingCodes(d))
	}
	for _, f := range d.Findings {
		if f.Code == "plan.subtitle_burn_in_required" && f.Severity != "warning" {
			t.Fatalf("burned subtitles on a slow server: %s", f.Severity)
		}
	}
}

func TestNoCauseFoundBlamesTheDevice(t *testing.T) {
	h := &Health{Samples: 10, TpN: 10, TpMin: 50_000_000, TpSum: 500_000_000, NeededBps: 8_000_000}
	d := Diagnose(DiagInput{Plan: Plan{Mode: DirectPlay}, Health: h, Events: timeline(EventStarted, EventPlaying, EventBuffer, EventPlaying)})
	if len(d.Findings) != 1 || d.Findings[0].Code != "device_struggles" {
		t.Fatalf("got %v", findingCodes(d))
	}
}

func TestSmoothAndUnknown(t *testing.T) {
	if d := Diagnose(DiagInput{Plan: Plan{Mode: DirectPlay}, Events: timeline(EventStarted, EventPlaying)}); d.Verdict != VerdictUnknown {
		t.Fatalf("no measures: %s", d.Verdict)
	}
	d := Diagnose(DiagInput{Plan: Plan{Mode: DirectPlay}, Health: &Health{Samples: 5}, Events: timeline(EventStarted, EventPlaying, EventFallback)})
	if d.Verdict != VerdictSmooth || !has(d, "hardware_gave_way") {
		t.Fatalf("got %s %v", d.Verdict, findingCodes(d))
	}
}

type memHealth struct {
	saved map[id.ID]Health
	n     int
}

func (m *memHealth) SaveHealth(_ context.Context, sid id.ID, h Health) error {
	m.saved[sid] = h
	m.n++
	return nil
}
func (m *memHealth) Health(_ context.Context, sid id.ID) (Health, bool, error) {
	h, ok := m.saved[sid]
	return h, ok, nil
}
func (m *memHealth) PurgeHealth(context.Context) error { clear(m.saved); return nil }

func TestDoctorMeasuresOnlyWhenOn(t *testing.T) {
	st := &memHealth{saved: map[id.ID]Health{}}
	d := NewDoctor(st)
	r := Record{ID: id.New(), Plan: Plan{Mode: Transcode, Tracks: []Track{{Kind: "video", Action: "transcode", OutBitrate: 4_000_000}}}}
	log := slog.New(slog.DiscardHandler)
	ctx := context.Background()
	d.observe(ctx, log, r, ProgressEvent{State: "playing", ThroughputBps: 1_000_000}, nil, t0)
	if st.n != 0 {
		t.Fatal("measured while off")
	}
	d.Module().Configure(ctx, true, nil)
	buf := int64(800)
	d.observe(ctx, log, r, ProgressEvent{State: "playing", ThroughputBps: 3_000_000, BufferMs: &buf}, &convState{speed: 1.5, produced: time.Minute}, t0)
	d.observe(ctx, log, r, ProgressEvent{State: "buffering", PositionMs: 70_000, ThroughputBps: 3_500_000}, &convState{speed: 0.9, produced: time.Minute}, t0.Add(10*time.Second))
	d.observe(ctx, log, r, ProgressEvent{State: "playing", ThroughputBps: 9_000_000}, &convState{speed: 1.2, produced: 2 * time.Minute}, t0.Add(20*time.Second))
	if st.n != 2 { // the first, then the wait; the third waits for its minute
		t.Fatalf("writes = %d", st.n)
	}
	d.flush(ctx, log, r.ID)
	h := st.saved[r.ID]
	if h.Samples != 3 || h.TpN != 3 || h.TpMin != 3_000_000 || h.TpLow != 2 || h.NeededBps != 4_000_000 || h.BufferMin != 800 ||
		h.Waits != 1 || h.WaitsBehind != 1 || h.SpeedN != 2 {
		t.Fatalf("health = %+v", h)
	}
	if err := d.Module().Purge(ctx); err != nil || len(st.saved) != 0 {
		t.Fatal("purge kept measures")
	}
}

// What the player said failed is a problem of the device, each once, with its
// own words.
func TestDiagnosisTellsWhatThePlayerSaid(t *testing.T) {
	evs := timeline(EventStarted, EventPlaying, EventClientError, EventClientError, EventClientError)
	evs[2].Detail = "decoder_failed: hevc Main 10 3840x2160: 4003"
	evs[3].Detail = evs[2].Detail
	evs[4].Detail = "no_picture"
	d := Diagnose(DiagInput{Plan: Plan{Mode: DirectPlay}, Events: evs})
	var got []Finding
	for _, f := range d.Findings {
		if f.Code == "client_error" {
			got = append(got, f)
		}
	}
	if len(got) != 2 || got[0].Cause != "client" || got[0].Severity != "problem" ||
		got[0].Params["error"] != "decoder_failed" || got[0].Params["detail"] != "hevc Main 10 3840x2160: 4003" ||
		got[1].Params["error"] != "no_picture" || got[1].Params["detail"] != "" {
		t.Fatalf("got %+v", got)
	}
}
