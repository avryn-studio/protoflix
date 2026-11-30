//go:build linux && (amd64 || arm64)

package external

import (
	"context"
	"fmt"
	"net"
	"os"

	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/modules/sandbox"
)

func unsupported() string { return "" }

// What a program with direct network access needs to read to use it.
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
	p := sandbox.Policy{ExecDir: execDir, DataDir: m.dataDir, MemoryMiB: 1024}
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
	s := &sandbox.Supervisor{
		Launcher: m.o.Launcher, Prefix: m.o.LauncherArgs, Program: program,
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
