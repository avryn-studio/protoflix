package translate

import (
	"context"
	"time"

	"protoflix/server/internal/llm"
)

// Use replaces the model, and the waits between two tries.
func (s *Service) Use(c llm.Config, m llm.Model) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.on, s.model = true, func() (llm.Config, llm.Model) { return c, m }
	s.pause = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
}
