package musicbrainz

import (
	"context"
	"sync"

	"protoflix/server/internal/metadata"
	"protoflix/server/internal/modules"
)

// ModuleID of the module.
const ModuleID = "metadata.musicbrainz"

// Module makes asking MusicBrainz a choice of the administrator (ADR 0022).
type Module struct {
	// Version goes into the name the server gives itself.
	Version string
	// OnConfigured runs after each configuration, outside the lock.
	OnConfigured func(enabled bool)

	mu     sync.RWMutex
	client *Client
}

var _ modules.Module = (*Module)(nil)

// Manifest declares the module.
func (m *Module) Manifest() modules.Manifest {
	return modules.Manifest{
		ID:   ModuleID,
		Name: "MusicBrainz (musique)",
		Description: "Retrouve les albums dont les fichiers ne disent pas tout : une pochette quand le dossier et les fichiers " +
			"n'en ont pas, une année quand les étiquettes n'en donnent pas. Gratuit, sans clé. Ce que disent vos fichiers reste " +
			"prioritaire, et la musique de « Ma bibliothèque » n'est jamais envoyée.",
		Category: "music",
		Core:     true,
		Support:  "experimental",
		Network: []modules.Use{
			{Host: APIHost, Why: "Le titre de l'album et le nom de son artiste, un album par seconde au plus"},
			{Host: CoverHost, Why: "Les pochettes, et archive.org où elles sont rangées"},
		},
		Storage: []string{"CACHE_DIR/covers (pochettes, régénérables)"},
		Settings: []modules.Setting{
			{Key: "contact", Label: "Contact (facultatif)", Type: modules.Text,
				Help: "MusicBrainz demande à ses clients comment les joindre en cas de problème. Une adresse ou un site, transmis à chaque demande."},
		},
	}
}

// Configure rebuilds the client from the settings; no network.
func (m *Module) Configure(_ context.Context, enabled bool, settings map[string]any) {
	var c *Client
	if enabled {
		agent := "ProtoFlix/" + m.Version
		if contact, _ := settings["contact"].(string); contact != "" {
			agent += " ( " + contact + " )"
		}
		c = New(Options{Agent: agent})
	}
	m.mu.Lock()
	m.client = c
	m.mu.Unlock()
	if m.OnConfigured != nil {
		m.OnConfigured(c != nil)
	}
}

// Check has nothing to verify: no key, and a busy service is not a broken one.
func (m *Module) Check(context.Context) error { return nil }

// Unavailable has no prerequisite.
func (m *Module) Unavailable() string { return "" }

// Source returns the client, nil while the module is off.
func (m *Module) Source() metadata.MusicSource {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.client == nil {
		return nil
	}
	return m.client
}
