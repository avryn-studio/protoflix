//go:build !linux && !windows

package mounts

func list() []Mount { return nil }

func space(string) (total, free int64, ok bool) { return 0, 0, false }
