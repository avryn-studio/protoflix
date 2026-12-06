//go:build !windows

package sharedfile

import "os"

// Open opens a file for reading.
func Open(path string) (*os.File, error) { return os.Open(path) }

// ReadFile reads a whole file.
func ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

// Stat describes a file.
func Stat(path string) (os.FileInfo, error) { return os.Stat(path) }

// Rename moves src over dst, replacing it.
func Rename(src, dst string) error { return os.Rename(src, dst) }
