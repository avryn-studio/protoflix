package diagnostic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/errorreport"
	"protoflix/server/internal/platform/logging"
)

// The bundle holds what describes the server, and none of what describes
// its household: every trap set in the sources stays out.
func TestTheBundleSaysNothingOfTheHousehold(t *testing.T) {
	files, err := logging.OpenFiles(logging.FileOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	recent := logging.NewRecent(0, 0)
	var journal bytes.Buffer
	log := logging.NewWith(&journal, logging.Options{Recent: recent, Files: files})
	ctx := logging.WithCorrelationID(context.Background(), "01a2651a-0317-7af2")
	log.InfoContext(ctx, "scan done", slog.String("library", "Films d’Alex"), slog.Int("files", 6502))
	log.ErrorContext(ctx, "conversion failed", slog.String("component", "playback"), slog.String("item", "Interstellar"),
		slog.String("path", `C:\Users\alex\Films\Interstellar.mkv`), slog.String("client_ip", "192.168.1.77"),
		slog.String("token", "pfw1_secret"), slog.Any("error", errors.New(`open "/srv/films/Interstellar.mkv": permission denied`)))

	sv := New(Options{
		Build: func() Build { return Build{Version: "1.2.0", Commit: "cb0d6c9d", GoVersion: "go1.27"} },
		Engine: func(context.Context) Engine {
			return Engine{State: "ok", Version: "ffmpeg version 9.1-protoflix Copyright (c) the FFmpeg developers", Software: "available", Hardware: "h264_nvenc", Database: "ok"}
		},
		Storage: func(context.Context) []Storage { return []Storage{{ID: "cache", UsedBytes: 10}} },
		Chains: func(context.Context) []Chain {
			return []Chain{{Name: "vaapi:/dev/dri/renderD128", Label: "Intel · renderD128", Kind: "vaapi", Abilities: []string{"decode_h264", "a b"}},
				{Name: "worker:01a26516-a516", Label: "salon-de-alex · RTX 3050", Kind: "nvidia"},
				{Name: "vaapi:/home/alex/odd", Label: "x"}}
		},
		Modules: func(context.Context) []Module {
			return []Module{{ID: "youtube-music", State: "enabled", Version: "1.0.1"}}
		},
		Disks: func(context.Context) []Disk {
			return []Disk{{Kind: "hdd", State: "present", Model: "WDC WD40EFRX-68N32N0", Rotational: true}}
		},
		Recent: recent,
		Report: func(_ context.Context, g logging.Group) errorreport.Report {
			return errorreport.Build(g, errorreport.Env{Version: "1.2.0"})
		},
		Files: files,
	})
	b := sv.Bundle(context.Background(), 0)
	out, _ := json.Marshal(b)
	got := string(out)
	for _, leak := range []string{"Films d’Alex", "Interstellar", "alex", "192.168", "pfw1", "secret", "01a2651a", "01a26516", "/srv", "/home"} {
		if strings.Contains(got, leak) {
			t.Errorf("%q in the bundle: %s", leak, got)
		}
	}
	if len(b.Log) != 2 || !strings.Contains(b.Log[0], `"files":6502`) || !strings.Contains(b.Log[1], `"error":"open <quoted>: permission denied"`) {
		t.Errorf("log: %v", b.Log)
	}
	if len(b.Errors) != 1 || b.Errors[0].Message != "conversion failed" {
		t.Errorf("errors: %+v", b.Errors)
	}
	if b.Chains[0].Name != "vaapi:/dev/dri/renderD128" || b.Chains[1].Name != "worker" || b.Chains[1].Label != "" || b.Chains[2].Name != "vaapi" {
		t.Errorf("chains: %+v", b.Chains)
	}
	if len(b.Chains[0].Abilities) != 1 || b.Engine.Hardware != "h264_nvenc" || b.Software.Version != "1.2.0" || b.Modules[0].Version != "1.0.1" {
		t.Errorf("bundle: %s", got)
	}
	if b.LogNote != "" || b.Machine.OS == "" {
		t.Errorf("note %q, machine %+v", b.LogNote, b.Machine)
	}

	// Without files the log part says so.
	if b := New(Options{Now: func() time.Time { return time.Unix(0, 0) }}).Bundle(context.Background(), 10); b.LogNote != "no_files" || b.Log == nil {
		t.Errorf("without files: %+v", b)
	}
}
