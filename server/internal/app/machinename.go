package app

import (
	"context"
	"os"
	"strings"

	"protoflix/server/internal/identity/sqlstore"
)

// machineName is the name people know this machine by, for the names this
// server gives itself (discovery, links between servers, live TV): the host
// name, without its domain. "" when there is none worth showing: in a
// container, Docker names the host after the container's id (8d553ef5db71),
// which says nothing to the people of another server (seen on 2026-11-28, ADR
// 0050). A "hostname:" set in compose is kept.
func machineName() string {
	h, err := os.Hostname()
	if err != nil {
		return ""
	}
	h, _, _ = strings.Cut(strings.TrimSpace(h), ".")
	if containerID(h) {
		return ""
	}
	return h
}

// containerID: twelve or sixty-four hexadecimal digits, the shapes of a
// container's id that Docker and Podman give as its host name.
func containerID(h string) bool {
	if len(h) != 12 && len(h) != 64 {
		return false
	}
	for _, c := range h {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// serverName is the name the administrator gave the server (V1 review,
// 1.11), else the one it gives itself from its machine.
func serverName(ctx context.Context, cdb *coordinatorDB) string {
	if cdb != nil {
		if n, err := sqlstore.New(cdb.db).GetServerName(ctx); err == nil && n != "" {
			return n
		}
	}
	return machineServerName()
}

// machineServerName is "ProtoFlix (name)", or "ProtoFlix" alone.
func machineServerName() string {
	if n := machineName(); n != "" {
		return "ProtoFlix (" + n + ")"
	}
	return "ProtoFlix"
}
