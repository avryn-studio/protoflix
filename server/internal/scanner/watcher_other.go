//go:build !windows

package scanner

import "context"

func (w *Watcher) runRoots(ctx context.Context) error {
	w.log.InfoContext(ctx, "file watching is for Linux and Windows: new files appear at the daily scan or a manual one")
	<-ctx.Done()
	return nil
}
