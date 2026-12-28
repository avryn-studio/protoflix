//go:build !windows

package updates

import "os"

func installedVersion(string) string { return "" }

// Asker gives what starts the updater of a layout: nothing here, systemd or the
// updater container watch for the request.
func Asker(string) func() error { return nil }

func notALink(string, *os.Root) error { return nil }
