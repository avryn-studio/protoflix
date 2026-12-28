//go:build !windows

package storage

import "path/filepath"

// RealPath is where a path leads once its links are followed.
func RealPath(path string) (string, error) { return filepath.EvalSymlinks(path) }
