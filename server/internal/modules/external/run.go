//go:build (linux && (amd64 || arm64)) || (windows && amd64)

package external

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"

	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/modules/sandbox"
)

func unsupported() string { return "" }

// What a program with direct network access needs to read to use it, on Linux.
var networkFiles = []string{"/etc/resolv.conf", "/etc/hosts", "/etc/nsswitch.conf", "/etc/ssl/certs"}

// run supervises the program until ctx ends or it is given up on, and says why
// in the second case.
func (m *Module) run(ctx context.Context) string {
	if err := os.MkdirAll(m.dataDir, 0o700); err != nil {
		return fmt.Sprintf("dossier de données : %v", err)
	}
	execDir, program, before, err := m.program()
	if err != nil {
		return err.Error()
	}
	// A module writes at most 1 GiB; the engine of described modules, 512 MiB
	// (its graphs are budgeted far below; this is the floor if one is not).
	p := sandbox.Policy{ExecDir: execDir, DataDir: m.dataDir, MemoryMiB: 1024, FileMiB: m.fileLimitMiB(), CPUs: 1}
	if m.def.IsDescribed() {
		p.MemoryMiB = 512
	}
	if m.def.Capabilities.NetworkRaw != nil {
		p.Network = true
		for _, path := range networkFiles {
			if _, err := os.Stat(path); err == nil {
				p.ReadOnly = append(p.ReadOnly, path)
			}
		}
	}
	// Its own cgroup where the service has some to give: one processor at most,
	// a fifth of the server's share, its memory with the page cache of its
	// files, 512 tasks (audit V1, 5.2).
	group, err := sandbox.ModuleCgroup(m.def.ID, sandbox.CgroupLimits{CPUs: 1, Weight: 20, MemoryMiB: p.MemoryMiB + 512, Tasks: 512})
	if err != nil {
		m.log.WarnContext(ctx, "module cgroup", slog.Any("error", err)) // the launcher's limits still hold
		group = ""
	}
	s := &sandbox.Supervisor{
		Launcher: m.o.Launcher, Prefix: m.o.LauncherArgs, Program: program, Cgroup: group, ServerDir: m.o.DataDir,
		Policy: p, MinBackoff: m.o.MinBackoff, MaxBackoff: m.o.MaxBackoff, BeforeStart: before,
		OnStart: func(c net.Conn) { m.attach(ctx, c) },
	}
	s.Run(ctx)
	state, reason, _ := s.Status()
	reason = protocol.Text(reason) // part of it comes from what the program wrote
	switch state {
	case sandbox.StateStopped:
		return ""
	case sandbox.StateUnavailable:
		return "le module ne peut pas démarrer : " + reason
	default:
		return "le module s'arrête sans cesse : " + reason
	}
}

// fileLimitMiB bounds one file the module writes (audit V1, 5.2): 1 GiB, or for
// a module that brings in files (a film by torrent), nine tenths of the space
// free when it starts, as for the media engines. Windows has no such limit: the
// disk guard alone watches there.
func (m *Module) fileLimitMiB() uint64 {
	const plain, least = 1024, 256
	if !m.def.bringsFiles() {
		return plain
	}
	free, _, err := diskFree(m.dataDir)
	if err != nil {
		return plain
	}
	return max(free>>20/10*9, least)
}
