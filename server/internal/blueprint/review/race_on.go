//go:build race

package review

// raceMiB is added to the cap of a trial's child under the race detector, which
// keeps some 340 MiB for itself (460 MiB used in all, 120 without it). The 50 left
// held six more threads of 8 MiB: past them the child died, "pthread_create failed"
// (public CI, 2026-12-12). A program as shipped has no race detector: race_off.go.
const raceMiB = 512
