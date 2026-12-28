package app

import (
	"context"
	"errors"
	"slices"
	"testing"

	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/config"
)

func TestClosedToModules(t *testing.T) {
	cfg := config.Config{DataDir: "data", CacheDir: "cache", TranscodeDir: "transcode", PrivateDir: "private"}
	got, err := closedToModules(context.Background(), cfg, func(context.Context) ([]library.Source, error) {
		return []library.Source{{Root: "films"}, {Root: `\\nas\films`}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"films", `\\nas\films`, "cache", "transcode", "private", cfg.BackupDir()} {
		if !slices.Contains(got, want) {
			t.Errorf("%s is missing: %v", want, got)
		}
	}
	if slices.Contains(got, "") {
		t.Errorf("an empty folder: %q", got)
	}
	locked := errors.New("locked")
	if got, err := closedToModules(context.Background(), cfg, func(context.Context) ([]library.Source, error) { return nil, locked }); !errors.Is(err, locked) || got != nil {
		t.Errorf("a list not known: %v %v", got, err)
	}
}
