package errorreport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
)

// What Build makes passes; anything a modified client could add does not.
func TestValidateAcceptsBuiltReportsOnly(t *testing.T) {
	g := groupFrom(t, func(l *slog.Logger, ctx context.Context) {
		l.ErrorContext(ctx, "conversion failed", slog.Any("error", fmt.Errorf("open /srv/media/x.mkv: %w", ffErr{})))
	})
	good := Build(g, Env{Version: "0.9.3", Commit: "edd1b928", OS: "linux", Arch: "arm64", Engine: "ffmpeg", EngineV: "7.1-protoflix", Hardware: "h264_vaapi"})
	if err := Validate(good); err != nil {
		t.Fatalf("a built report refused: %v\n%+v", err, good)
	}

	for name, spoil := range map[string]func(*Report){
		"schema":      func(r *Report) { r.Schema = 2 },
		"fingerprint": func(r *Report) { r.Fingerprint = "jean.dupont" },
		"message":     func(r *Report) { r.Message = "open /srv/media/Le Secret.mkv" },
		"email":       func(r *Report) { r.Message = "mail jean.dupont@example.fr" },
		"component":   func(r *Report) { r.Component = "Le Secret de Famille" },
		"source":      func(r *Report) { r.Source = "anything at all" },
		"types":       func(r *Report) { r.ErrorTypes = "open /srv" },
		"class":       func(r *Report) { r.ErrorClass = "a b" },
		"command":     func(r *Report) { r.FFmpeg.Command = "ffmpeg -i /srv/media/x.mkv out.mp4" },
		"stderr":      func(r *Report) { r.FFmpeg.Stderr = []string{"Error opening '/srv/x'"} },
		"ip":          func(r *Report) { r.FFmpeg.Stderr = []string{"connection to 192.168.1.20 failed"} },
		// Not the marker of lines left out: free text behind a "<" (audit V1, 7.4).
		"marker":  func(r *Report) { r.FFmpeg.Stderr = []string{"<Alice alice@example.fr /home/alice/Le Secret.mkv"} },
		"days":    func(r *Report) { r.FirstDay = "yesterday" },
		"count":   func(r *Report) { r.Count = 0 },
		"version": func(r *Report) { r.Software.Version = "" },
		"engine":  func(r *Report) { r.Engine.Version = "7.1 built by jean.dupont@example.fr" },
	} {
		r := good
		ff := *good.FFmpeg
		r.FFmpeg = &ff
		e := *good.Engine
		r.Engine = &e
		spoil(&r)
		if err := Validate(r); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: accepted (%v)", name, err)
		}
	}
}

// An app's place in the report: its screen as a pattern and its own code's
// file and line; never an address's values.
func TestAppSitesInTheReport(t *testing.T) {
	for _, ok := range []string{
		"/titre/{x} (assets/index-Bx9_k.js:1:23456)",
		"/admin/serveur/erreurs (app/web:0)",
		"PlayerScreen.play (PlayerScreen.kt:812)",
		"ActivityThread.throwRemoteServiceException (ActivityThread.java:2090)",
	} {
		if codeSite(ok) != ok {
			t.Errorf("refused: %q", ok)
		}
	}
	for _, bad := range []string{
		"/titre/Le-Secret-de-Famille (assets/index.js:1:2)",
		"/titre/{x} (https://pf.example.home/assets/index.js:1:2)",
		"/titre/{x} (/srv/web/assets/index.js:1:2)",
		"jean.dupont@example.fr (app/web:0)",
	} {
		if codeSite(bad) != "" {
			t.Errorf("accepted: %q", bad)
		}
	}
}
