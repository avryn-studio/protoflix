package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
)

type detailedErr struct{ msg string }

func (e detailedErr) Error() string { return e.msg }
func (e detailedErr) LogDetail() []slog.Attr {
	return []slog.Attr{slog.String("command", "ffmpeg -i <input>"), slog.String("stderr", "line 1\nline 2")}
}

func decode(t *testing.T, b *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(b.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("not JSON: %q", l)
		}
		out = append(out, m)
	}
	return out
}

func TestContextAttributesReachEveryLine(t *testing.T) {
	var b bytes.Buffer
	log := New(&b, slog.LevelInfo)
	ctx := WithCorrelationID(context.Background(), "req-12345678")
	ctx = With(ctx, slog.String(KeyAccountID, "acc_1"))
	ctx = WithCorrelationID(ctx, "other-1234") // the first one stays
	log.InfoContext(ctx, "hello")
	// An explicit key on the line is not repeated.
	log.InfoContext(ctx, "again", slog.String(KeyCorrelationID, "req-12345678"))
	lines := decode(t, &b)
	if lines[0][KeyCorrelationID] != "req-12345678" || lines[0][KeyAccountID] != "acc_1" {
		t.Fatalf("context attributes missing: %v", lines[0])
	}
	if strings.Count(strings.SplitN(b.String(), "\n", 3)[1], KeyCorrelationID) != 1 {
		t.Fatalf("key repeated: %s", b.String())
	}
	if CorrelationID(ctx) != "req-12345678" {
		t.Fatalf("CorrelationID = %q", CorrelationID(ctx))
	}
}

func TestWarnLinesCarrySourceAndErrorDetail(t *testing.T) {
	var b bytes.Buffer
	log := New(&b, slog.LevelInfo)
	err := fmt.Errorf("conversion: %w", detailedErr{"ffmpeg failed"})
	log.Info("info has no source", slog.Any("error", err))
	log.Warn("conversion failed", slog.Any("error", err))
	lines := decode(t, &b)
	if _, ok := lines[0][KeySource]; ok {
		t.Fatalf("info line got a source: %v", lines[0])
	}
	src, ok := lines[1][KeySource].(map[string]any)
	if !ok || !strings.Contains(src["file"].(string), "logging_test.go") || !strings.Contains(src["function"].(string), "TestWarnLines") {
		t.Fatalf("source = %v", lines[1][KeySource])
	}
	d, ok := lines[1][KeyErrorDetail].(map[string]any)
	if !ok || d["command"] != "ffmpeg -i <input>" {
		t.Fatalf("error_detail = %v", lines[1][KeyErrorDetail])
	}
	if lines[1][KeyError] != "conversion: ffmpeg failed" {
		t.Fatalf("error = %v", lines[1][KeyError])
	}
}

func TestRecentGroupsAndMasks(t *testing.T) {
	var b bytes.Buffer
	rec := NewRecent(2, 2)
	log := New(&b, slog.LevelInfo, rec).With(slog.String(KeyComponent, "playback"))
	ctx := WithCorrelationID(context.Background(), "req-abcdefgh")
	log.InfoContext(ctx, "not kept")
	for i := 0; i < 3; i++ {
		log.WarnContext(ctx, "conversion failed", slog.Any("error", errors.New("boom")), slog.Int("n", i), slog.String("setup_code", "123456"))
	}
	s := rec.Snapshot(slog.LevelWarn)
	if len(s.Groups) != 1 {
		t.Fatalf("groups = %+v", s.Groups)
	}
	g := s.Groups[0]
	if g.Count != 3 || len(g.Samples) != 2 || g.Component != "playback" || g.Message != "conversion failed" {
		t.Fatalf("group = %+v", g)
	}
	if !strings.Contains(g.Source, "TestRecentGroupsAndMasks") {
		t.Fatalf("source = %q", g.Source)
	}
	sm := g.Samples[0]
	if sm.Attrs["n"] != "2" || sm.CorrelationID != "req-abcdefgh" || sm.Error != "boom" {
		t.Fatalf("latest sample = %+v", sm)
	}
	if sm.Attrs["setup_code"] != "[masked]" {
		t.Fatalf("secret kept: %+v", sm.Attrs)
	}

	// Two more kinds: the oldest is pushed out.
	log.Error("a")
	log.Error("b")
	s = rec.Snapshot(slog.LevelWarn)
	if len(s.Groups) != 2 || s.Dropped != 1 || s.Groups[0].Message != "b" {
		t.Fatalf("after eviction: %+v", s)
	}
	if got := rec.Snapshot(slog.LevelError + 1); len(got.Groups) != 0 {
		t.Fatalf("level filter: %+v", got.Groups)
	}
	rec.Clear()
	if len(rec.Snapshot(slog.LevelWarn).Groups) != 0 {
		t.Fatal("not cleared")
	}
}

func TestOnNewWaitsForACountedLine(t *testing.T) {
	rec := NewRecent(0, 0)
	var told []Group
	rec.OnNew(func(g Group) { told = append(told, g) })
	l := New(&bytes.Buffer{}, slog.LevelInfo, rec)
	fail := func(err error) { l.Error("request failed", slog.Any("error", err)) } // one call site: one group

	fail(context.Canceled)
	fail(fmt.Errorf("read state: %w", context.Canceled))
	if len(told) != 0 {
		t.Fatalf("told of requests given up: %+v", told)
	}
	fail(errors.New("boom"))
	if len(told) != 1 || told[0].Count != 3 || told[0].Counted != 1 || told[0].Samples[0].Error != "boom" {
		t.Fatalf("first real error: %+v", told)
	}
	fail(context.Canceled)
	fail(errors.New("boom"))
	if len(told) != 1 {
		t.Fatalf("told %d times of one group", len(told))
	}
}

func TestCutKeepsTheUsefulEnd(t *testing.T) {
	long := strings.Repeat("a", maxValue) + "END"
	if got := cut("error_detail.stderr", long); !strings.HasSuffix(got, "END") {
		t.Fatal("stderr lost its end")
	}
	if got := cut("stack", "START"+long); !strings.HasPrefix(got, "START") {
		t.Fatal("stack lost its start")
	}
}

func TestLevelChangesForAWhileAndRecentKeepsWarnings(t *testing.T) {
	var b bytes.Buffer
	rec := NewRecent(0, 0)
	lv := NewLevel(slog.LevelError)
	log := NewWith(&b, Options{Format: "text", Level: lv, Recent: rec})
	log.Warn("disk slow")
	if b.Len() != 0 {
		t.Fatalf("a warning reached the journal at level error: %s", b.String())
	}
	if len(rec.Snapshot(slog.LevelWarn).Groups) != 1 {
		t.Fatal("the admin lost a warning to the journal's level")
	}
	until := lv.Set(slog.LevelDebug, 30*time.Millisecond)
	if until.IsZero() {
		t.Fatal("a temporary level has no end")
	}
	log.Debug("details")
	if !strings.Contains(b.String(), "msg=details") {
		t.Fatalf("text format or debug level: %q", b.String())
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if l, _ := lv.Get(); l == slog.LevelError {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the level did not come back by itself")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if LevelOf(log) != lv {
		t.Fatal("LevelOf")
	}
}
