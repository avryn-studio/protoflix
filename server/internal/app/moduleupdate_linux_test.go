package app

import (
	"context"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	modstore "protoflix/server/internal/modules/store"
)

func TestModuleUpdateAnswersOnlyItsCaller(t *testing.T) {
	me := uint32(os.Getuid())
	for _, c := range []struct {
		name    string
		uid     uint32
		allowed bool
	}{{"the one allowed", me, true}, {"another account", me + 1, false}} {
		t.Run(c.name, func(t *testing.T) {
			dir, err := os.MkdirTemp("", "pf") // a socket path is short
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var asked []string
			go serveModuleUpdatesFor(ctx, dir, c.uid, slog.New(slog.DiscardHandler), func(_ context.Context, only []string) ([]modstore.LocalUpdate, error) {
				asked = only
				return []modstore.LocalUpdate{{ID: "a.b", Outcome: modstore.LocalUpdated}}, nil
			})
			for i := 0; i < 100; i++ {
				if _, err = os.Stat(dir + "/" + moduleSocket); err == nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			got, err := AskModuleUpdate(ctx, dir, []string{"a.b"})
			if !c.allowed {
				if err == nil || asked != nil {
					t.Fatalf("answered another account: %v", got)
				}
				return
			}
			if err != nil || len(got) != 1 || got[0].ID != "a.b" || !slices.Equal(asked, []string{"a.b"}) {
				t.Fatalf("got %v %v, asked %v", got, err, asked)
			}
		})
	}
}
