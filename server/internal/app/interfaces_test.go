package app

import "protoflix/server/internal/federation"

// Two servers of a test are on this machine, reached by its loopback address.
// An invitation leaves that one out as soon as it has a real one: on a machine
// with a public IPv6 address, the code led elsewhere (2026-12-17).
func init() { machineInterfaces = func() []federation.Interface { return nil } }
