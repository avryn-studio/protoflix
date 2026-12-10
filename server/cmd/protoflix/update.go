package main

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"protoflix/server/internal/modules/store"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/updates"
)

// updateApply installs the update the server asked for, if there is one.
// recover only finishes one cut short (protoflix-update-recover.service, at boot).
func updateApply(stderr io.Writer, recover bool) int {
	name := "update-apply"
	if recover {
		name = "update-recover"
	}
	if os.Geteuid() != 0 {
		fmt.Fprintln(stderr, name+": root only, through protoflix-update.service")
		return exitUsage
	}
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		fmt.Fprintf(stderr, "invalid configuration:\n%v\n", err)
		return exitUsage
	}
	keys, err := updates.ParseKeys(buildinfo.UpdateKeys)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	a := updates.NewApplier(cfg.DataDir, buildinfo.Version, keys, exe, cfg.HTTPAddr)
	a.Root = releaseRoot()
	if recover {
		did, err := a.Recover(ctx)
		if err != nil {
			fmt.Fprintln(stderr, name+":", err)
			return 1
		}
		if did {
			fmt.Fprintln(stderr, name+": an interrupted update was finished; see the result in the administration")
		}
		return exitOK
	}
	if err := a.Main(ctx); err != nil {
		fmt.Fprintln(stderr, name+":", err)
		return 1
	}
	return exitOK
}

// launch runs the server in its container: the newest of the image's release
// and the app volume's, stopped while the updater holds it.
func launch(args []string, stderr io.Writer) int {
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		fmt.Fprintf(stderr, "invalid configuration:\n%v\n", err)
		return exitUsage
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if len(args) == 0 {
		args = []string{"serve"}
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	l := log.New(stderr, "", log.LstdFlags)
	return updates.Launcher{App: updates.AppDir, DataDir: cfg.DataDir, Image: exe, ImageVersion: buildinfo.Version,
		Args: args, Logf: l.Printf}.Run(ctx)
}

// updateAgent is the updater container: it installs what the server asks for
// into the app volume, as update-apply does on a machine with systemd.
func updateAgent(stderr io.Writer) int {
	if os.Geteuid() != 0 {
		fmt.Fprintln(stderr, "update-agent: root only, in the updater container")
		return exitUsage
	}
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		fmt.Fprintf(stderr, "invalid configuration:\n%v\n", err)
		return exitUsage
	}
	keys, err := updates.ParseKeys(buildinfo.UpdateKeys)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	health := os.Getenv("PROTOFLIX_UPDATE_HEALTH_URL")
	if health == "" {
		health = "http://server:8097/api/v1/server/info"
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	l := log.New(stderr, "", log.LstdFlags)
	a := updates.NewContainerApplier(cfg.DataDir, buildinfo.Version, keys, health)
	a.Root = releaseRoot()
	// Given the Docker socket, it replaces the image itself (ADR 0027).
	if st, err := os.Stat(updates.DockerSocket); err == nil && st.Mode()&os.ModeSocket != 0 {
		if self, err := os.Hostname(); err == nil {
			a.UseDocker(updates.DockerSocket, self)
		}
	}
	l.Printf("update-agent: version %s, waiting for requests", a.Version)
	if err := a.Agent(ctx, l.Printf); err != nil {
		fmt.Fprintln(stderr, "update-agent:", err)
		return 1
	}
	return exitOK
}

// releaseRoot is the root key that names the release keys, as the server has it.
func releaseRoot() ed25519.PublicKey {
	_, k := store.Official()
	return k
}
