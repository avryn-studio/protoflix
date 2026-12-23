package requests

import (
	"context"

	"protoflix/server/internal/modules"
)

// ModuleID is « Demandes » in the module catalogue.
const ModuleID = "requests"

// Module is « Demandes » in the catalogue: built in, off until an administrator turns it on.
type Module struct{ S *Service }

// Manifest declares the module.
func (m *Module) Manifest() modules.Manifest {
	low, high := 1, 100
	return modules.Manifest{
		ID:   ModuleID,
		Name: "Demandes",
		Description: "Vos proches demandent un film ou une série que le serveur n’a pas. Vous acceptez ou refusez, avec un mot, " +
			"et ils sont prévenus de la réponse puis de l’arrivée du titre. Rien ne se télécharge tout seul.",
		Category: "acquisition",
		Support:  "experimental",
		Storage:  []string{"la base : les demandes, qui les fait et les mots échangés, 180 jours après leur fin"},
		Settings: []modules.Setting{
			{Key: "waiting_max", Label: "Demandes en attente par compte", Type: modules.Int, Default: WaitingDefault, Min: &low, Max: &high,
				Help: "Au-delà, il faut attendre une réponse ou retirer une demande. Les administrateurs n’ont pas de limite."},
		},
		Text: map[string]modules.ManifestText{"en": {
			Name: "Requests",
			Description: "Your friends and family ask for a film or a series the server does not have. You accept or refuse, with a word, " +
				"and they hear of the answer, then of the title’s arrival. Nothing downloads by itself.",
			Storage: []string{"the database: the requests, who makes them and the words exchanged, for 180 days after they end"},
			Settings: map[string]modules.SettingText{"waiting_max": {Label: "Requests waiting per account",
				Help: "Past that, one must wait for an answer or withdraw a request. Administrators have no limit."}},
		}},
	}
}

// Configure turns the requests on or off and takes the limit.
func (m *Module) Configure(_ context.Context, enabled bool, settings map[string]any) {
	n := WaitingDefault
	switch v := settings["waiting_max"].(type) {
	case float64:
		n = int(v)
	case int:
		n = v
	}
	m.S.waiting.Store(int64(min(max(n, 1), 100)))
	m.S.on.Store(enabled)
	if !enabled {
		m.S.titles.forget()
		return
	}
	m.S.look(m.S.opts()) // what arrived while it was off
}

// Check asks for a source of films and series.
func (m *Module) Check(context.Context) error {
	if _, err := m.S.source(m.S.opts()); err != nil {
		return modules.SetupNeeded("Il faut une source de films et de séries : réglez TMDB dans Gestion, Bibliothèques, Sources de métadonnées")
	}
	return nil
}

// Unavailable has no local prerequisite.
func (m *Module) Unavailable() string { return "" }

// Purge forgets every request.
func (m *Module) Purge(ctx context.Context) error {
	if st := m.S.opts().Store; st != nil {
		return st.Purge(ctx)
	}
	return nil
}
