//go:build !linux

package app

import (
	"context"
	"errors"
	"log/slog"

	modstore "protoflix/server/internal/modules/store"
)

func serveModuleUpdates(context.Context, string, *slog.Logger, func(context.Context, []string) ([]modstore.LocalUpdate, error)) {
}

// AskModuleUpdate only works on Linux, where the kernel says who asks.
func AskModuleUpdate(context.Context, string, []string) ([]modstore.LocalUpdate, error) {
	return nil, errors.New("only on Linux: use the administration")
}
