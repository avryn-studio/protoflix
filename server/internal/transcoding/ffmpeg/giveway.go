package ffmpeg

import (
	"context"
	"os/exec"

	"protoflix/server/internal/platform/yield"
)

// giveWay holds a background engine while its context's gate is closed: someone
// is watching and needs the machine (ADR 0068). It keeps its memory and its
// place, as a conversion ahead of its player does. stop ends the watch.
func giveWay(ctx context.Context, cmd *exec.Cmd) (stop func()) {
	gate := yield.GateOf(ctx)
	if gate == nil {
		return func() {}
	}
	leave := gate.Enter()
	over, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		held := false
		for {
			open, changed := gate.State()
			if held == open {
				if held = !open; held {
					holdProcess(cmd)
				} else {
					releaseProcess(cmd)
				}
			}
			select {
			case <-changed:
			case <-ctx.Done():
				releaseProcess(cmd) // a stopped process would not hear the signal to end
				return
			case <-over:
				return
			}
		}
	}()
	return func() {
		close(over)
		<-ended
		leave()
	}
}
