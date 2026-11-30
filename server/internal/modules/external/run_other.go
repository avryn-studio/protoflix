//go:build !(linux && (amd64 || arm64))

package external

import "context"

func unsupported() string { return "Les modules externes demandent Linux sur amd64 ou arm64." }

func (m *Module) run(context.Context) string { return unsupported() }
