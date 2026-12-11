package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) Lookup {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func TestDefaults(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != DefaultHTTPAddr {
		t.Errorf("HTTPAddr = %q", cfg.HTTPAddr)
	}
	if !slices.Equal(cfg.Roles, AllRoles) {
		t.Errorf("Roles = %v", cfg.Roles)
	}
	if cfg.LogLevel != slog.LevelInfo || cfg.ShutdownTimeout != DefaultShutdownTimeout {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
	if cfg.AdminAddr != "" || cfg.OTLPEndpoint != "" {
		t.Errorf("admin listener and trace export must be off by default: %+v", cfg)
	}
	if len(cfg.TrustedProxies) != 0 || cfg.DatabasePath() != filepath.Join(DefaultDataDir, DatabaseFile) {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
}

func TestOverrides(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"PROTOFLIX_HTTP_ADDR":        "0.0.0.0:9000",
		"PROTOFLIX_DATA_DIR":         "/var/lib/protoflix",
		"PROTOFLIX_LOG_LEVEL":        "debug",
		"PROTOFLIX_ROLES":            "worker, API ,api",
		"PROTOFLIX_TRUSTED_PROXIES":  "10.0.0.0/8, 192.168.1.10",
		"PROTOFLIX_SHUTDOWN_TIMEOUT": "30s",
		"PROTOFLIX_AUTO_MIGRATE":     "true",
		"PROTOFLIX_ADMIN_ADDR":       "127.0.0.1:9090",
		"PROTOFLIX_OTLP_ENDPOINT":    "http://user:pw@collector:4318?token=abc",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Roles, []Role{RoleAPI, RoleWorker}) {
		t.Errorf("Roles = %v, want ordered and deduplicated", cfg.Roles)
	}
	if len(cfg.TrustedProxies) != 2 || cfg.TrustedProxies[1].Bits() != 32 {
		t.Errorf("TrustedProxies = %v", cfg.TrustedProxies)
	}
	if cfg.AdminAddr != "127.0.0.1:9090" || cfg.OTLPEndpoint == "" {
		t.Errorf("admin/otlp = %q, %q", cfg.AdminAddr, cfg.OTLPEndpoint)
	}
	if red := cfg.Redacted()["otlp_endpoint"]; strings.Contains(red, "pw") || strings.Contains(red, "abc") {
		t.Errorf("otlp endpoint not redacted: %s", red)
	}
	if cfg.DatabasePath() != filepath.Join("/var/lib/protoflix", DatabaseFile) {
		t.Errorf("DatabasePath = %q", cfg.DatabasePath())
	}
	if cfg.LogLevel != slog.LevelDebug || cfg.ShutdownTimeout != 30*time.Second || !cfg.AutoMigrate {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestInvalidValuesAreAllReported(t *testing.T) {
	_, err := Load(env(map[string]string{
		"PROTOFLIX_HTTP_ADDR":        "nope",
		"PROTOFLIX_LOG_LEVEL":        "loud",
		"PROTOFLIX_ROLES":            "api,transcoder",
		"PROTOFLIX_TRUSTED_PROXIES":  "not-an-ip",
		"PROTOFLIX_SHUTDOWN_TIMEOUT": "-1s",
		"PROTOFLIX_AUTO_MIGRATE":     "sometimes",
		"PROTOFLIX_ADMIN_ADDR":       "9090",
		"PROTOFLIX_OTLP_ENDPOINT":    "grpc://collector",
	}))
	if err == nil {
		t.Fatal("expected an error")
	}
	msg := err.Error()
	for _, want := range []string{"HTTP_ADDR", "LOG_LEVEL", "ROLES", "TRUSTED_PROXIES", "SHUTDOWN_TIMEOUT", "AUTO_MIGRATE", "ADMIN_ADDR", "OTLP_ENDPOINT"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error does not mention %s:\n%s", want, msg)
		}
	}
}

func TestEmptyRoles(t *testing.T) {
	if _, err := ParseRoles(" , "); err == nil {
		t.Fatal("expected an error for an empty role list")
	}
}

func TestRedactedShowsDatabasePath(t *testing.T) {
	cfg, err := Load(env(map[string]string{"PROTOFLIX_DATA_DIR": "/srv/pf"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Redacted()["database_path"]; got != filepath.Join("/srv/pf", DatabaseFile) {
		t.Errorf("database_path = %q", got)
	}
}

func TestTheConversionFolderCannotHoldTheData(t *testing.T) {
	for _, dir := range []string{"/data", "/", "/data/cache"} {
		_, err := Load(func(k string) (string, bool) {
			switch k {
			case Prefix + "DATA_DIR":
				return "/data", true
			case Prefix + "TRANSCODE_DIR":
				return dir, true
			}
			return "", false
		})
		if err == nil {
			t.Errorf("TRANSCODE_DIR=%s accepted", dir)
		}
	}
	_, err := Load(func(k string) (string, bool) {
		switch k {
		case Prefix + "DATA_DIR":
			return "/data", true
		case Prefix + "TRANSCODE_DIR":
			return "/data/cache/transcode", true
		}
		return "", false
	})
	if err != nil {
		t.Errorf("default-like folder refused: %v", err)
	}
}

func TestOwnFFmpegBesideTheServer(t *testing.T) {
	old := executable
	t.Cleanup(func() { executable = old })
	root := t.TempDir()
	place := func(rel string) string {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// The .deb and the archive: bin/protoflix, lib/protoflix/ffmpeg/bin/ffmpeg.
	exe := place("usr/bin/protoflix")
	executable = func() (string, error) { return exe, nil }
	want := place("usr/lib/protoflix/ffmpeg/bin/" + ffmpegName)
	if got := ownFFmpeg(); got != filepath.Clean(want) {
		t.Errorf("package: %q", got)
	}
	// A release in Docker's app volume: release/protoflix, release/ffmpeg/bin/ffmpeg.
	exe = place("app/release/protoflix")
	want = place("app/release/ffmpeg/bin/" + ffmpegName)
	if got := ownFFmpeg(); got != filepath.Clean(want) {
		t.Errorf("volume: %q", got)
	}
	exe = place("ailleurs/protoflix")
	if got := ownFFmpeg(); got != "" && got != ProtoFlixFFmpeg {
		t.Errorf("none: %q", got)
	}
}

// The jobs left to remote workers are only those they can take, and only
// with the internal API open (ADR 0020).
func TestRemoteJobs(t *testing.T) {
	cfg, err := Load(env(map[string]string{"PROTOFLIX_INTERNAL_ADDR": "0.0.0.0:7846", "PROTOFLIX_REMOTE_JOBS": " media.analyze,offline.convert,media.analyze,music.loudness "}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(cfg.RemoteJobs, ",") != "media.analyze,offline.convert,music.loudness" {
		t.Fatalf("remote jobs %v", cfg.RemoteJobs)
	}
	for _, bad := range []map[string]string{
		{"PROTOFLIX_INTERNAL_ADDR": "0.0.0.0:7846", "PROTOFLIX_REMOTE_JOBS": "library.scan"},
		{"PROTOFLIX_REMOTE_JOBS": "media.analyze"},
	} {
		if _, err := Load(env(bad)); err == nil || !strings.Contains(err.Error(), "REMOTE_JOBS") {
			t.Errorf("%v: %v", bad, err)
		}
	}
}

// Conversion where it is received (ADR 0050): offered by default, turned off
// by PROTOFLIX_FEDERATION_CONVERT_HERE=false.
func TestFederationConvertHere(t *testing.T) {
	for v, off := range map[string]bool{"": false, "true": false, "false": true, "0": true} {
		m := map[string]string{}
		if v != "" {
			m["PROTOFLIX_FEDERATION_CONVERT_HERE"] = v
		}
		cfg, err := Load(env(m))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.FederationNoConvertHere != off {
			t.Errorf("%q: off %v, want %v", v, cfg.FederationNoConvertHere, off)
		}
	}
	if _, err := Load(env(map[string]string{"PROTOFLIX_FEDERATION_CONVERT_HERE": "peut-être"})); err == nil || !strings.Contains(err.Error(), "CONVERT_HERE") {
		t.Errorf("a wrong value: %v", err)
	}
}
