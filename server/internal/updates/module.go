package updates

import (
	"context"
	"net/url"

	"protoflix/server/internal/modules"
)

// ModuleID of the updates module.
const ModuleID = "system.updates"

// Module is looking for updates (ADR 0022, 0024): on by default since the
// owner's decision of 2026-12-10, so every server learns of a new version of
// itself, its modules and its apps; only the current version is sent. Installing
// on its own stays off by default (policy notify): the administrator turns it on.
type Module struct {
	S *Service
	// DefaultURL is where this build looks by default, "" when nowhere.
	DefaultURL string
	// ModulesURL is the official module repository, "" when this build has none.
	ModulesURL string
}

var _ modules.Module = (*Module)(nil)

func intp(n int) *int { return &n }

// Manifest declares the module.
func (m *Module) Manifest() modules.Manifest {
	host := "la source réglée ci-dessous"
	if u, err := url.Parse(m.DefaultURL); err == nil && u.Host != "" {
		host = u.Host
	}
	network := []modules.Use{{Host: host, Why: "Liste des versions et téléchargement des fichiers signés. Seule la version actuelle est transmise."}}
	if u, err := url.Parse(m.ModulesURL); err == nil && u.Host != "" {
		network = append(network, modules.Use{Host: u.Host, Why: "Dépôt officiel des modules : liste et fichiers signés. Aucun identifiant n'est transmis."})
	}
	return modules.Manifest{
		ID:   ModuleID,
		Name: "Mises à jour",
		Description: "Cherche chaque jour une nouvelle version du serveur et de son interface web, de ses modules et de ses applications, " +
			"et vérifie sa signature. Allumée d'origine ; l'installation, elle, attend votre clic, sauf si vous la passez en automatique. " +
			"Une mise à jour attend qu'aucune lecture ne tourne, et revient à la version précédente, base comprise, si la nouvelle ne démarre pas. " +
			"En automatique, les modules du dépôt officiel qui ne demandent aucun nouveau droit s'installent aux mêmes heures, les autres attendent votre accord.",
		Category: "system",
		Core:     true,
		On:       true,
		Support:  "experimental",
		Network:  network,
		Storage:  []string{"DATA_DIR/updates (la dernière version téléchargée, effacée une fois installée)"},
		Settings: []modules.Setting{
			{Key: "policy", Label: "Installation", Type: modules.Choice, Default: PolicyNotify,
				Help: "Automatique : la nuit, jamais pour un changement de version majeure ni après un échec.",
				Choices: []modules.ChoiceOption{{Value: PolicyNotify, Label: "Me prévenir, j'installe en un clic"},
					{Value: PolicyAuto, Label: "Automatique"}}},
			{Key: "window_start", Label: "Début des heures d'installation", Type: modules.Int, Default: 3, Min: intp(0), Max: intp(23),
				Help: "Heure locale, pour l'installation automatique."},
			{Key: "window_end", Label: "Fin des heures d'installation", Type: modules.Int, Default: 6, Min: intp(0), Max: intp(23)},
			{Key: "url", Label: "Source", Type: modules.Text, Default: m.DefaultURL,
				Help: "Adresse du manifeste. Une source qui n'a pas la clé du projet ne peut rien faire installer."},
		},
	}
}

// Configure applies the settings.
func (m *Module) Configure(_ context.Context, enabled bool, settings map[string]any) {
	c := Settings{Enabled: enabled, Policy: PolicyNotify, WindowStart: 3, WindowEnd: 6, URL: m.DefaultURL}
	if v, ok := settings["policy"].(string); ok && v != "" {
		c.Policy = v
	}
	if v, ok := settings["url"].(string); ok && v != "" {
		c.URL = v
	}
	if v, ok := asInt(settings["window_start"]); ok {
		c.WindowStart = v
	}
	if v, ok := asInt(settings["window_end"]); ok {
		c.WindowEnd = v
	}
	m.S.Configure(c)
}

func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	}
	return 0, false
}

// Check asks the source: a wrong address or a bad signature shows at once.
func (m *Module) Check(ctx context.Context) error {
	_, err := m.S.Check(ctx)
	return err
}

// Unavailable explains why this installation cannot update itself.
func (m *Module) Unavailable() string { return m.S.Unavailable() }
