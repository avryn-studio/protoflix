package protocol

import (
	"context"
	"encoding/json"
	"testing"
)

// Audit V1, 5.1: a handler that panics on what a module sent fails that call only.
func TestAPanickingHandlerFailsOneCall(t *testing.T) {
	p := &Peer{handler: func(context.Context, string, json.RawMessage) (any, error) { panic("boom") }}
	if _, err := p.call(context.Background(), message{ID: 1, Method: "x"}); err == nil {
		t.Fatal("no error")
	}
}
