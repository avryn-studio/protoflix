//go:build race

package jobs

// The race detector slows the pure-Go SQLite driver by an order of
// magnitude: stress tests scale down under -race.
const raceEnabled = true
