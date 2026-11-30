package tmdb

import (
	"context"
	"errors"
	"sync"

	"protoflix/server/internal/metadata"
	"protoflix/server/internal/modules"
)

// ModuleID of the TMDB module.
const ModuleID = "metadata.tmdb"

// Module makes TMDB an optional module (ADR 0022). It holds the client
// built from the current settings; nil while disabled or not set up.
type Module struct {
	// NewClient builds a client (tests inject a fake server).
	NewClient func(Options) *Client
	// OnConfigured runs after each configuration (startup and changes),
	// outside the lock; enabled means a usable client.
	OnConfigured func(enabled bool)

	mu     sync.RWMutex
	client *Client
	videos bool
}

var _ modules.Module = (*Module)(nil)

// Manifest declares the module.
func (m *Module) Manifest() modules.Manifest {
	return modules.Manifest{
		ID:   ModuleID,
		Name: "TMDB (films et séries)",
		Description: "Complète les films et séries identifiés localement : titres, résumés, genres, classifications, " +
			"affiches et images de fond. Nécessite votre propre clé API TMDB (gratuite) et l'acceptation de leurs " +
			"conditions. Les NFO restent prioritaires. " + Attribution,
		Category: "metadata",
		Core:     true,
		Support:  "experimental",
		Network: []modules.Use{
			{Host: APIHost, Why: "Recherche et fiches des films et séries"},
			{Host: ImageHost, Why: "Affiches et images, mises en cache par le serveur"},
		},
		Storage: []string{"CACHE_DIR/artwork (images en cache, régénérables)"},
		Settings: []modules.Setting{
			{Key: "api_key", Label: "Clé API TMDB", Type: modules.Secret, Required: true,
				Help: "Clé API (v3) ou jeton d'accès en lecture (v4), depuis les paramètres de votre compte TMDB."},
			{Key: "language", Label: "Langue des fiches", Type: modules.Choice, Default: "fr-FR",
				Help: "Titres, résumés et affiches dans cette langue quand TMDB les a.",
				Choices: []modules.ChoiceOption{{Value: "fr-FR", Label: "Français (France)"}, {Value: "fr-CA", Label: "Français (Canada)"},
					{Value: "en-US", Label: "English (US)"}, {Value: "en-GB", Label: "English (UK)"}, {Value: "de-DE", Label: "Deutsch"},
					{Value: "es-ES", Label: "Español"}, {Value: "it-IT", Label: "Italiano"}}},
			{Key: "external_videos", Label: "Bandes-annonces YouTube", Type: modules.Bool, Default: true,
				Help: "Propose les bandes-annonces connues de TMDB. Rien n'est chargé depuis YouTube tant qu'un spectateur ne l'a pas accepté."},
		},
	}
}

// Configure rebuilds the client from the settings.
func (m *Module) Configure(_ context.Context, enabled bool, settings map[string]any) {
	key, _ := settings["api_key"].(string)
	lang, _ := settings["language"].(string)
	videos, set := settings["external_videos"].(bool)
	var c *Client
	if enabled && key != "" {
		build := m.NewClient
		if build == nil {
			build = New
		}
		c = build(Options{Key: key, Language: lang})
	}
	m.mu.Lock()
	m.client = c
	m.videos = c != nil && (videos || !set)
	m.mu.Unlock()
	if m.OnConfigured != nil {
		m.OnConfigured(c != nil)
	}
}

// Check verifies the key against TMDB.
func (m *Module) Check(ctx context.Context) error {
	c := m.Provider()
	if c == nil {
		return nil
	}
	err := c.Check(ctx)
	switch {
	case errors.Is(err, metadata.ErrUnauthorized):
		return adminMessage("Clé API refusée par TMDB")
	case err != nil:
		return adminMessage("TMDB injoignable : " + err.Error())
	}
	return nil
}

// Unavailable: TMDB needs no local prerequisite.
func (m *Module) Unavailable() string { return "" }

// Provider returns the configured client, nil while the module is off.
func (m *Module) Provider() *Client {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.client
}

// VideosAllowed: the module works and the administrator allows its videos.
func (m *Module) VideosAllowed() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.videos
}

// adminMessage is a health message shown as is to administrators (French
// sentence, hence capitalised).
type adminMessage string

func (m adminMessage) Error() string { return string(m) }
