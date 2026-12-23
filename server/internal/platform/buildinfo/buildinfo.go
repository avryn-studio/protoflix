// Package buildinfo exposes the version of the running binary.
//
// Version, Commit and Date are set at link time:
//
//	go build -ldflags "-X protoflix/server/internal/platform/buildinfo.Version=0.1.0 ..."
//
// When they are not set, values recorded by the Go toolchain
// (VCS revision and time) are used as a fallback.
package buildinfo

import (
	"runtime"
	"runtime/debug"
)

// Set with -ldflags -X.
var (
	Version = "dev"
	Commit  = ""
	Date    = ""
	// UpdateKeys are the public keys releases must be signed with (base64,
	// comma-separated), UpdateURL where this build looks for them (ADR 0027).
	UpdateKeys = ""
	UpdateURL  = ""
	// UpdateAllowLocal ("1") lets a source be on the local network, over plain
	// HTTP: for trying the whole chain, never in a published build.
	UpdateAllowLocal = ""
	// TMDBKey is the project's key for the films' and series' records (ADR
	// 0074). Never in the sources: given when a release is built, empty in any
	// other build. Whoever has the binary can read it, as in Jellyfin's.
	TMDBKey = ""
)

// Info describes the build.
type Info struct {
	Version   string `json:"version"`
	Commit    string `json:"commit,omitempty"`
	Date      string `json:"date,omitempty"`
	GoVersion string `json:"go_version"`
	Modified  bool   `json:"modified,omitempty"`
}

// Get returns the build information.
func Get() Info {
	info := Info{Version: Version, Commit: Commit, Date: Date, GoVersion: runtime.Version()}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				if info.Commit == "" {
					info.Commit = s.Value
				}
			case "vcs.time":
				if info.Date == "" {
					info.Date = s.Value
				}
			case "vcs.modified":
				info.Modified = s.Value == "true"
			}
		}
	}
	return info
}
