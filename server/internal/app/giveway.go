package app

import (
	"context"
	"encoding/json"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/yield"
)

// givingWay makes heavy tasks wait while what is watched needs the machine (ADR
// 0068). The time they wait does not count as theirs.
func givingWay(pace *yield.Controller, specs []jobs.HandlerSpec) []jobs.HandlerSpec {
	gate := pace.Heavy()
	for i := range specs {
		run := specs[i].Handler
		specs[i].Held = func() bool { return !gate.Open() }
		specs[i].Handler = func(ctx context.Context, l jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
			return run(yield.WithGate(ctx, gate), l, p)
		}
	}
	return specs
}
