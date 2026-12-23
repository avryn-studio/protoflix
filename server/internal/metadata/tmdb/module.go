package tmdb

import (
	"context"
	"errors"
	"strings"
	"sync"

	"protoflix/server/internal/metadata"
	"protoflix/server/internal/modules"
)

// ModuleID of the TMDB module.
const ModuleID = "metadata.tmdb"

// languageAuto follows the server's language.
const languageAuto = "auto"

// Module makes TMDB a function of the server (ADR 0022). It holds the client
// built from the current settings; nil while disabled or not set up.
type Module struct {
	// BuiltInKey is the project's own key, set when a release is built (ADR
	// 0074): TMDB then works by itself, with nothing to set. Empty (a build from the sources): off, and the administrator's own
	// key is needed.
	BuiltInKey string
	// ServerLanguage is the server's language ("fr", "en"), for the records
	// when the administrator chose none.
	ServerLanguage func() string
	// NewClient builds a client (tests inject a fake server).
	NewClient func(Options) *Client
	// OnConfigured runs after each configuration (startup and changes),
	// outside the lock; enabled means a usable client.
	OnConfigured func(enabled bool)

	mu      sync.RWMutex
	client  *Client
	videos  bool
	options *Options // of client, its language as set: languageAuto included
}

var _ modules.Module = (*Module)(nil)

// Manifest declares the module.
func (m *Module) Manifest() modules.Manifest {
	man := modules.Manifest{
		ID:   ModuleID,
		Name: "TMDB (films et séries)",
		Description: "Complète les films et séries identifiés localement : titres, résumés, genres, classifications, " +
			"affiches et images de fond. Les NFO restent prioritaires. " + Attribution,
		Category: "metadata",
		Core:     true,
		On:       m.BuiltInKey != "",
		Support:  "experimental",
		Network: []modules.Use{
			{Host: APIHost, Why: "Recherche et fiches des films et séries"},
			{Host: ImageHost, Why: "Affiches et images, mises en cache par le serveur"},
		},
		Storage: []string{"CACHE_DIR/artwork (images en cache, régénérables)"},
	}
	// Built in (ADR 0074): nothing to set, the project's key, the server's language.
	// What an earlier version kept (a key, a language) is no longer read.
	if m.BuiltInKey != "" {
		return man
	}
	man.Settings = []modules.Setting{
		{Key: "api_key", Label: "Clé API TMDB", Type: modules.Secret, Required: true,
			Help: "Cette version de ProtoFlix a été compilée sans clé. Clé API (v3) ou jeton d'accès en lecture (v4), depuis les paramètres de votre compte TMDB."},
		{Key: "language", Label: "Langue des fiches", Type: modules.Choice, Default: languageAuto,
			Help: "Titres, résumés et affiches dans cette langue quand TMDB les a.",
			Choices: []modules.ChoiceOption{{Value: languageAuto, Label: "Celle du serveur"}, {Value: "fr-FR", Label: "Français (France)"}, {Value: "fr-CA", Label: "Français (Canada)"},
				{Value: "en-US", Label: "English (US)"}, {Value: "en-GB", Label: "English (UK)"}, {Value: "de-DE", Label: "Deutsch"},
				{Value: "es-ES", Label: "Español"}, {Value: "it-IT", Label: "Italiano"}}},
		{Key: "external_videos", Label: "Bandes-annonces YouTube", Type: modules.Bool, Default: true,
			Help: "Propose les bandes-annonces connues de TMDB. Rien n'est chargé depuis YouTube tant qu'un spectateur ne l'a pas accepté."},
	}
	return man
}

// Configure rebuilds the client from the settings.
func (m *Module) Configure(_ context.Context, enabled bool, settings map[string]any) {
	key, _ := settings["api_key"].(string)
	lang, _ := settings["language"].(string)
	videos, set := settings["external_videos"].(bool)
	if key == "" {
		key = m.BuiltInKey
	}
	var c *Client
	var o *Options
	if enabled && key != "" {
		o = &Options{Key: key, Language: lang}
		c = m.build(*o)
	}
	m.mu.Lock()
	m.client, m.options = c, o
	m.videos = c != nil && (videos || !set)
	m.mu.Unlock()
	if m.OnConfigured != nil {
		m.OnConfigured(c != nil)
	}
}

// build makes a client, in the server's language when none was chosen.
func (m *Module) build(o Options) *Client {
	if o.Language == "" || o.Language == languageAuto {
		o.Language = m.serverLanguage()
	}
	if m.NewClient != nil {
		return m.NewClient(o)
	}
	return New(o)
}

func (m *Module) serverLanguage() string {
	if m.ServerLanguage != nil && strings.HasPrefix(m.ServerLanguage(), "en") {
		return "en-US"
	}
	return "fr-FR"
}

// Follow takes the server's language again, when the records follow it and it
// changed: a server is set up in its language after its first start.
func (m *Module) Follow() {
	m.mu.RLock()
	c, o := m.client, m.options
	m.mu.RUnlock()
	if c == nil || (o.Language != "" && o.Language != languageAuto) || c.o.Language == m.serverLanguage() {
		return
	}
	next := m.build(*o)
	m.mu.Lock()
	if m.client == c {
		m.client = next
	}
	m.mu.Unlock()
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

// ByDefault: it works on the project's key, the administrator gave none.
func (m *Module) ByDefault() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.options != nil && m.options.Key == m.BuiltInKey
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
