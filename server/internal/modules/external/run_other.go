//go:build !(linux && (amd64 || arm64)) && !(windows && amd64)

package external

import (
	"context"
	"errors"
)

func unsupported() string {
	return "Les modules externes demandent Linux sur amd64 ou arm64, ou Windows sur amd64."
}

func (m *Module) run(context.Context) string { return unsupported() }

func diskFree(string) (uint64, uint64, error) { return 0, 0, errors.New("not measured here") }
