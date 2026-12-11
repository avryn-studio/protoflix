package app

import (
	"context"
	"strings"
	"sync"

	"protoflix/server/internal/federation"
	"protoflix/server/internal/modules"
)

// meetModuleID is the meeting point of linked servers (ADR 0052).
const meetModuleID = "system.meet"

// meetSwitch holds the meeting point's setting until the links service
// exists (modules are configured before it), then passes it on.
type meetSwitch struct {
	mu   sync.Mutex
	on   bool
	addr string
	fed  *federation.Service
}

func (m *meetSwitch) attach(fed *federation.Service) {
	m.mu.Lock()
	m.fed = fed
	on, addr := m.on, m.addr
	m.mu.Unlock()
	fed.ConfigureMeet(on, addr)
}

// meetModule makes the meeting point a choice of the administrator, off by
// default like any call the server would make on its own (ADR 0022).
type meetModule struct{ sw *meetSwitch }

var _ modules.Module = (*meetModule)(nil)

func (m *meetModule) Manifest() modules.Manifest {
	return modules.Manifest{
		ID:   meetModuleID,
		Name: "Rendez-vous protoflix.club",
		Description: "Relie ce serveur à un serveur lié quand aucun des deux n'est joignable (pas de port ouvert sur les box, " +
			"ou sous Docker). Les deux serveurs annoncent à protoflix.club des jetons de rendez-vous, qui ne disent ni qui ils sont ni " +
			"quels serveurs ils relient, apprennent l'adresse l'un de l'autre, puis se connectent directement à travers leurs box. " +
			"Les films ne passent jamais par protoflix.club. Les deux serveurs doivent l'activer. Échoue quand les deux box changent " +
			"de port pour chaque destination (certains opérateurs mobiles) : un VPN commun reste alors la solution. " +
			"Sert aussi à la TV et aux téléphones hors de la maison : ils joignent ce serveur sans port ouvert sur la box, " +
			"à travers un chemin chiffré vers sa clé (ADR 0067).",
		Category: "system",
		Core:     true,
		Support:  "experimental",
		Network: []modules.Use{{Host: hostOnly(federation.DefaultMeet), Port: "7845/udp",
			Why: "Toutes les 25 s, les jetons de rendez-vous des liens et des appareils des applis (16 octets chacun, sans nom ni clé, changés chaque heure). En retour : l'adresse d'un serveur lié, ou d'une appli hors de la maison, qui attend sur le même jeton."}},
		Settings: []modules.Setting{
			{Key: "address", Label: "Point de rendez-vous", Type: modules.Text, Default: federation.DefaultMeet,
				Help: "hôte:port en UDP. Le service est libre (cmd/pfmeet) : on peut héberger le sien, les deux serveurs doivent alors le régler."},
		},
	}
}

func hostOnly(hp string) string {
	if i := strings.LastIndexByte(hp, ':'); i > 0 {
		return hp[:i]
	}
	return hp
}

func (m *meetModule) Configure(_ context.Context, enabled bool, settings map[string]any) {
	addr, _ := settings["address"].(string)
	addr = strings.TrimSpace(addr)
	m.sw.mu.Lock()
	m.sw.on, m.sw.addr = enabled, addr
	fed := m.sw.fed
	m.sw.mu.Unlock()
	if fed != nil {
		fed.ConfigureMeet(enabled, addr)
	}
}

func (m *meetModule) Check(context.Context) error { return nil }

func (m *meetModule) Unavailable() string { return "" }
