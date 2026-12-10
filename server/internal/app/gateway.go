package app

import (
	"log/slog"
	"net/netip"

	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/gateway"
)

// containerGateways: inside a container, the default gateways count as remote, unless the
// administrator set PROTOFLIX_LOCAL_NETWORKS (audit V1, 10.3). Docker over IPv6 without its
// firewall, rootless Docker or Podman and userland proxies make every visitor arrive from
// there: counted as home, the Internet would get the rights of the home network.
func containerGateways(cfg config.Config, log *slog.Logger) []netip.Addr {
	if cfg.LocalNetworksSet || !gateway.InContainer() {
		return nil
	}
	gws := gateway.Defaults()
	for _, g := range gws {
		log.Info("in a container: clients arriving from the gateway count as remote; set PROTOFLIX_LOCAL_NETWORKS to decide otherwise",
			slog.String("gateway", g.String()))
	}
	return gws
}
