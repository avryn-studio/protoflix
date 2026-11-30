//go:build linux

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"protoflix/server/internal/platform/mediaexec"
)

// mediaService runs the media service (ADR 0028): under its own account, it
// starts the engines the server asks for.
func mediaService(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("media-service", flag.ContinueOnError)
	fs.SetOutput(stderr)
	socket := fs.String("socket", "", "path of the socket")
	ffmpeg := fs.String("ffmpeg", "", "the ffmpeg to start")
	ffprobe := fs.String("ffprobe", "", "the ffprobe to start")
	group := fs.String("group", "", "group, by name or number, that alone may reach the socket (the service's account must be in it); empty: any local account")
	allow := fs.String("allow", "", "accounts that may ask, comma-separated; empty: any")
	if err := fs.Parse(args); err != nil || *socket == "" || (*ffmpeg == "" && *ffprobe == "") {
		fmt.Fprintln(stderr, "usage: protoflix media-service -socket PATH -ffmpeg PATH -ffprobe PATH")
		return exitUsage
	}
	log := slog.New(slog.NewJSONHandler(stderr, nil))
	// Not dumpable: another process of this account (an engine) can neither trace it nor read its
	// memory or descriptors through /proc (audit V1, 5.2, 6 and 12). Its engines no longer enter
	// their folder through /proc/<service>/fd, which made it fail ("fork/exec: permission denied",
	// Pixel 6, 2026-11-30): the launcher gets the folder as a descriptor.
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		fmt.Fprintln(stderr, "media service: not dumpable:", err)
		return 1
	}
	gid := -1
	if *group != "" {
		g, err := mediaexec.GroupOf(*group)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		gid = g
	}
	programs := map[string]string{}
	for _, p := range []string{*ffmpeg, *ffprobe} {
		if p == "" {
			continue
		}
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		programs[filepath.Base(real)] = real
		programs[filepath.Base(p)] = real
	}
	var names []string
	if *allow != "" {
		names = strings.Split(*allow, ",")
	}
	uids, err := mediaexec.UIDsOf(names)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	syscall.Umask(0o022) // what the engines write, the server reads
	self, err := os.Executable()
	if err == nil {
		err = mediaexec.Configure(self)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	l, err := mediaexec.Listen(*socket, gid)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	log.Info("media service ready", slog.String("socket", *socket), slog.Int("uid", os.Getuid()))
	err = mediaexec.Serve(ctx, l, mediaexec.ServiceOptions{Programs: programs, AllowUIDs: uids, Log: log,
		// The engines are confined here too: no network, and Landlock where the
		// kernel has it.
		Confine: true})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return exitOK
}

// mediaRun is what the server starts in place of an engine: it has the media
// service run it, and stands for it.
func mediaRun(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("media-run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	socket := fs.String("socket", "", "path of the media service's socket")
	program := fs.String("program", "", "ffmpeg or ffprobe")
	if err := fs.Parse(args); err != nil || *socket == "" || *program == "" {
		return exitUsage
	}
	return mediaexec.RunVia(*socket, *program, fs.Args())
}

// mediaServiceUp says whether the service answers, before the server relies on it.
func mediaServiceUp(socket string) error {
	c, err := net.DialTimeout("unix", socket, 3*time.Second)
	if err != nil {
		return err
	}
	return c.Close()
}
