package errorreport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/platform/logging"
)

// Traps: everything a report must never carry, put in every field the logs
// may hold.
var traps = []string{
	"Le Secret de Famille", "/srv/media/Films", `C:\Films`, "jean.dupont@example.fr", "192.168.1.20",
	"2a01:e0a:1f2:3c40::1", "acc_0123456789", "req-abcdef12", "pf.example.home", "https://pf.example.home/x",
}

type ffErr struct{}

func (ffErr) Error() string { return "ffmpeg failed: Le Secret de Famille" }
func (ffErr) LogDetail() []slog.Attr {
	return []slog.Attr{
		slog.String("engine", "ffmpeg"),
		slog.String("command", `ffmpeg -nostdin -i file:<input> -map 0:0 -vf scale=w=1280:h='if(lt(iw/ih,1.6),720,1280*ih/iw)',subtitles=filename=/srv/media/Films/x.srt,fps=24000/1001 -c:v h264_vaapi -metadata title=Le_Secret_de_Famille -hls_segment_filename /srv/cache/seg_%05d.ts /srv/cache/index.m3u8`),
		slog.Int("exit_code", 187),
		slog.String("stderr", strings.Join([]string{
			"[h264_vaapi @ 0x55d0c0ffee00] No usable encoding entrypoint found for profile VAProfileH264High (7).",
			"Error opening output '/srv/media/Films/Le Secret de Famille.mkv': Permission denied",
			"[tls @ 0x1234] connection to 192.168.1.20 failed, mail jean.dupont@example.fr",
			`file:C:\Films\x.mkv: Invalid data found`,
			"Conversion failed!",
		}, "\n")),
	}
}

func groupFrom(t *testing.T, log func(*slog.Logger, context.Context)) logging.Group {
	t.Helper()
	rec := logging.NewRecent(0, 0)
	l := logging.New(&bytes.Buffer{}, slog.LevelInfo, rec).With(slog.String("component", "playback"))
	ctx := logging.With(logging.WithCorrelationID(context.Background(), "req-abcdef12"),
		slog.String(logging.KeyAccountID, "acc_0123456789"))
	log(l, ctx)
	s := rec.Snapshot(slog.LevelWarn)
	if len(s.Groups) != 1 {
		t.Fatalf("groups: %+v", s.Groups)
	}
	return s.Groups[0]
}

func TestReportKeepsNothingPersonal(t *testing.T) {
	g := groupFrom(t, func(l *slog.Logger, ctx context.Context) {
		l.ErrorContext(ctx, "conversion failed", slog.Any("error", fmt.Errorf("open /srv/media/Films/Le Secret de Famille.mkv: %w", ffErr{})),
			slog.String("host", "pf.example.home"), slog.String("client_ip", "192.168.1.20"), slog.String("email", "jean.dupont@example.fr"),
			slog.String("title", "Le Secret de Famille"), slog.String("route.itemId", "itm_42"))
	})
	r := Build(g, Env{Version: "0.9.3", Commit: "edd1b928", OS: "linux", Arch: "arm64", Engine: "ffmpeg", EngineV: "7.1-protoflix", Hardware: "h264_vaapi"})
	b, _ := json.MarshalIndent(r, "", "  ")
	out := string(b)
	for _, trap := range traps {
		if strings.Contains(out, trap) {
			t.Errorf("the report holds %q:\n%s", trap, out)
		}
	}
	for _, leak := range []string{"Secret", "Famille", "itm_42", "srv", "example"} {
		if strings.Contains(out, leak) {
			t.Errorf("the report holds %q:\n%s", leak, out)
		}
	}
	// What it is for: enough to find the bug.
	if r.Message != "conversion failed" || r.Component != "playback" || r.Level != "ERROR" || r.Count != 1 {
		t.Errorf("summary: %+v", r)
	}
	if !strings.Contains(r.Source, "TestReportKeepsNothingPersonal") || !strings.Contains(r.Source, "report_test.go:") {
		t.Errorf("source = %q", r.Source)
	}
	if !strings.Contains(r.ErrorTypes, "errorreport.ffErr") {
		t.Errorf("error_types = %q", r.ErrorTypes)
	}
	if r.FFmpeg == nil || r.FFmpeg.ExitCode != 187 {
		t.Fatalf("ffmpeg: %+v", r.FFmpeg)
	}
	for _, want := range []string{"-c:v h264_vaapi", "iw/ih", "fps=24000/1001", "subtitles=<path>", "-i file:<input>", "<output>"} {
		if !strings.Contains(r.FFmpeg.Command, want) {
			t.Errorf("command lacks %q: %s", want, r.FFmpeg.Command)
		}
	}
	if r.FFmpeg.Stderr[0] != "[h264_vaapi @ <ptr>] No usable encoding entrypoint found for profile VAProfileH264High (7)." {
		t.Errorf("stderr[0] = %q", r.FFmpeg.Stderr[0])
	}
	if !strings.Contains(strings.Join(r.FFmpeg.Stderr, "\n"), "Conversion failed!") {
		t.Errorf("stderr: %q", r.FFmpeg.Stderr)
	}
	if r.Engine == nil || r.Engine.Hardware != "h264_vaapi" || r.Software.Version != "0.9.3" {
		t.Errorf("env: %+v %+v", r.Engine, r.Software)
	}
	if r.FirstDay != g.FirstSeen.UTC().Format("2006-01-02") {
		t.Errorf("day = %q", r.FirstDay)
	}
}

func TestReportDropsOddFields(t *testing.T) {
	g := logging.Group{ID: "x", Level: "ERROR", Component: "Le Secret de Famille", Message: "open /srv/a: denied",
		Source: "not a site", FirstSeen: time.Now(), LastSeen: time.Now()}
	r := Build(g, Env{Version: "0.9.3 (host pf.example.home)"})
	if r.Component != "" || r.Message != "" || r.Source != "" || r.Software.Version != "" {
		t.Fatalf("%+v", r)
	}
}

func TestServiceAsksOncePerErrorAndRemembers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "error-reports.json")
	rec := logging.NewRecent(0, 0)
	var published atomic.Int32
	now := time.Now()
	s := New(Options{Recent: rec, StatePath: path, Version: "1", Every: time.Hour, Now: func() time.Time { return now },
		Publish: func() { published.Add(1) }})
	log := logging.New(&bytes.Buffer{}, slog.LevelInfo, rec)

	log.Warn("slow disk") // not important
	for i := 0; i < 2; i++ {
		log.Error("boom") // the same group twice: one notice
	}
	log.Error("other")
	waitFor(t, func() bool { return published.Load() == 1 }) // the second is held by Every
	p := s.Pending()
	if len(p) != 2 || p[0].Message != "other" {
		t.Fatalf("pending: %+v", p)
	}
	if err := s.Answer([]string{p[0].ID}, Declined); err != nil {
		t.Fatal(err)
	}
	if err := s.Answer([]string{p[1].ID}, "maybe"); err != ErrUnknown {
		t.Fatalf("bad decision: %v", err)
	}
	if got := s.Pending(); len(got) != 1 || got[0].Message != "boom" {
		t.Fatalf("after answer: %+v", got)
	}
	if err := s.SetMode(ModeAuto); err != ErrUnavailable {
		t.Fatalf("auto: %v", err)
	}
	if err := s.SetMode(ModeNever); err != nil || len(s.Pending()) != 0 {
		t.Fatalf("never: %v %d", err, len(s.Pending()))
	}

	// A restart keeps the choice and the answers; a new version forgets the answers.
	again := New(Options{Recent: rec, StatePath: path, Version: "1"})
	if again.Mode() != ModeNever {
		t.Fatalf("mode after restart: %s", again.Mode())
	}
	_ = again.SetMode(ModeAsk)
	if got := again.Pending(); len(got) != 1 {
		t.Fatalf("answers after restart: %+v", got)
	}
	newer := New(Options{Recent: rec, StatePath: path, Version: "2"})
	if got := newer.Pending(); len(got) != 2 {
		t.Fatalf("answers after an update: %+v", got)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "boom") {
		t.Fatalf("the state file holds a message: %s", b)
	}
}

func TestARequestGivenUpAsksNothing(t *testing.T) {
	rec := logging.NewRecent(0, 0)
	published := make(chan struct{}, 10)
	s := New(Options{Recent: rec, Version: "1", Every: time.Nanosecond, Publish: func() { published <- struct{}{} }})
	log := logging.New(&bytes.Buffer{}, slog.LevelInfo, rec)
	fail := func(err error) { log.Error("request failed", slog.Any("error", err)) } // one call site: one group

	fail(context.Canceled)
	select {
	case <-published:
		t.Fatal("a notice for a request given up")
	case <-time.After(50 * time.Millisecond):
	}
	if p := s.Pending(); len(p) != 0 {
		t.Fatalf("pending: %+v", p)
	}

	fail(ffErr{})
	select {
	case <-published:
	case <-time.After(time.Second):
		t.Fatal("no notice for a real error after a request given up")
	}
	if p := s.Pending(); len(p) != 1 || p[0].Count != 2 {
		t.Fatalf("pending: %+v", p)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 200 && !ok(); i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if !ok() {
		t.Fatal("condition not met")
	}
}

func TestSendingNowAndAutomatically(t *testing.T) {
	rec := logging.NewRecent(0, 0)
	var got atomic.Int32
	s := New(Options{Recent: rec, Version: "1", AutoEvery: time.Millisecond,
		Send: func(_ context.Context, r Report) error {
			if err := Validate(r); err != nil {
				return err
			}
			got.Add(1)
			return nil
		}})
	// Off until the admin switches it on: copy only, nothing leaves.
	if s.Sending() != "copy" || s.SetMode(ModeAuto) != ErrSendingOff {
		t.Fatalf("sending before the switch: %s", s.Sending())
	}
	if _, err := s.SendGroups(context.Background(), []string{"x"}); err != ErrSendingOff {
		t.Fatalf("sent before the switch: %v", err)
	}
	if err := s.SetSending(true); err != nil || s.Sending() != "send" {
		t.Fatalf("switch on: %v %s", err, s.Sending())
	}
	log := logging.New(&bytes.Buffer{}, slog.LevelInfo, rec)
	log.Error("boom")
	p := s.Pending()
	if n, err := s.SendGroups(context.Background(), []string{p[0].ID, "gone"}); n != 1 || err != nil {
		t.Fatalf("sent %d: %v", n, err)
	}
	if len(s.Pending()) != 0 {
		t.Fatal("a sent report is asked again")
	}

	// Automatic: new important errors leave without a window.
	if err := s.SetMode(ModeAuto); err != nil {
		t.Fatal(err)
	}
	log.Error("other")
	waitFor(t, func() bool { return got.Load() == 2 })
	if len(s.Pending()) != 0 {
		t.Fatal("a window in automatic mode")
	}

	// Switched off: back to asking, nothing leaves.
	if err := s.SetSending(false); err != nil || s.Mode() != ModeAsk || s.Sending() != "copy" {
		t.Fatalf("switch off: %v mode %s sending %s", err, s.Mode(), s.Sending())
	}

	// Without anywhere to send (PROTOFLIX_ERROR_REPORTS_URL=off): no switch at all.
	none := New(Options{Recent: logging.NewRecent(0, 0)})
	if none.Sending() != "copy" || none.SetSending(true) != ErrUnavailable || none.SetMode(ModeAuto) != ErrUnavailable {
		t.Fatal("sending without a reception")
	}
	if host, _ := none.Reception(); host != "" {
		t.Fatalf("reception = %q", host)
	}
}

func TestTheSwitchIsKeptAcrossRestarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "error-reports.json")
	send := func(context.Context, Report) error { return nil }
	s := New(Options{StatePath: path, Version: "1", Send: send, Reception: "protoflix.club"})
	if host, on := s.Reception(); host != "protoflix.club" || on {
		t.Fatalf("default: %q %v", host, on)
	}
	if err := s.SetSending(true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMode(ModeAuto); err != nil {
		t.Fatal(err)
	}
	again := New(Options{StatePath: path, Version: "1", Send: send, Reception: "protoflix.club"})
	if _, on := again.Reception(); !on || again.Mode() != ModeAuto {
		t.Fatalf("after restart: on=%v mode=%s", on, again.Mode())
	}
	// A server set to send nowhere forgets the switch.
	off := New(Options{StatePath: path, Version: "1"})
	if off.Sending() != "copy" || off.Mode() == ModeAuto {
		t.Fatalf("without a reception: %s %s", off.Sending(), off.Mode())
	}
}
