package playback

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

// The quick bench as a job of the queue (ADR 0062 § 4): queued after startup
// when the machine is not the one last measured, or from the administration;
// its result is kept in the settings and the power mode takes it.

var errNoBenchQueue = &Error{"unavailable", 503, "the quick bench needs the job queue"}

// overMeasured refuses a custom mode giving chains more places than the
// bench measured them holding.
func overMeasured(chains []string) error {
	return &Error{"validation_failed", 422, fmt.Sprintf("max_encodes: beyond what the bench measured for %s", strings.Join(chains, ", "))}
}

// withinBench refuses places beyond what the bench measured a chain holding
// (ADR 0062): the custom mode stays within this machine's hardware.
func (s *Service) withinBench(ctx context.Context, pl transcoding.Placement) error {
	bench, err := s.store.TranscodeBench(ctx)
	if err != nil {
		return err
	}
	if _, over := transcoding.Bound(transcoding.Policy{Placement: pl}, bench); len(over) > 0 {
		return overMeasured(over)
	}
	return nil
}

// benchDue: no bench kept, or one made on another machine state.
func benchDue(b *transcoding.Bench, fingerprint string) bool {
	return b == nil || b.Fingerprint != fingerprint
}

// BenchDue says whether this machine needs a bench: none kept, or one of
// other chains, drivers, FFmpeg or processor. It waits for the detection.
func (s *Service) BenchDue(ctx context.Context) (bool, error) {
	if s.policy == nil {
		return false, nil
	}
	b, err := s.store.TranscodeBench(ctx)
	if err != nil {
		return false, err
	}
	return benchDue(b, s.policy.Fingerprint()), nil
}

// RunBench is the job's work: it measures this machine, waiting while
// someone watches, keeps the result and gives it to the conversions; a
// named mode takes its new values, a custom one is held within them.
func (s *Service) RunBench(ctx context.Context) error {
	if s.policy == nil {
		return nil
	}
	b, err := s.policy.RunBench(ctx)
	if errors.Is(err, transcoding.ErrBenchRunning) {
		return nil // another one is measuring
	}
	if err != nil {
		return err
	}
	if err := s.store.SetTranscodeBench(ctx, *b, id.ID{}, s.now().UTC()); err != nil {
		return err
	}
	s.policy.SetBench(b)
	saved, err := s.store.TranscodePolicy(ctx)
	if err != nil {
		return err
	}
	if saved != nil {
		s.policyGen.Add(1) // a resolution still waiting for the detection gives way
		s.policy.SetPolicy(resolvePolicy(*saved, s.policy.Chains(), b))
	}
	s.log.InfoContext(ctx, "transcoding: quick bench kept", slog.Int("chains", len(b.Chains)), slog.String("fingerprint", b.Fingerprint))
	return nil
}

// StartBench queues the bench again (admin, "Remesurer") and returns the
// job's id; one already queued or under way is returned instead.
func (s *Service) StartBench(ctx context.Context, p identity.Principal) (string, error) {
	if !p.IsAdmin() {
		return "", ErrForbidden
	}
	if s.policy == nil {
		return "", errNoRunners
	}
	if s.enqueueBench == nil {
		return "", errNoBenchQueue
	}
	return s.enqueueBench(ctx)
}
