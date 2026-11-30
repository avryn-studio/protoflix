//go:build linux

package main

import (
	"flag"
	"os"

	"protoflix/server/internal/platform/mediaexec"
)

// mediaRun is protoflix's "media-run": an engine started through the media service.
func mediaRun(args []string) int {
	fs := flag.NewFlagSet("media-run", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	socket := fs.String("socket", "", "path of the media service's socket")
	program := fs.String("program", "", "ffmpeg or ffprobe")
	if err := fs.Parse(args); err != nil || *socket == "" || *program == "" {
		return 2
	}
	return mediaexec.RunVia(*socket, *program, fs.Args())
}
