package downloads

import (
	"context"

	"protoflix/server/internal/debrid/remote"
	"protoflix/server/internal/modules"
)

// Module IDs (ADR 0022).
const (
	ModuleID       = "downloads"
	DebridModuleID = "debrid.megadebrid"
)

func intp(n int) *int { return &n }

// Module is the downloads module.
type Module struct{ S *Service }

// Manifest declares the module.
func (m *Module) Manifest() modules.Manifest {
	return modules.Manifest{
		ID:   ModuleID,
		Name: "Téléchargements",
		Description: "Ajoutez un lien et ProtoFlix récupère le fichier, puis le range dans la bibliothèque choisie. " +
			"Liens HTTP directs ; torrents et hébergeurs via le module de débridage. Reprise après coupure, aucun fichier n’est jamais exécuté.",
		Category: "acquisition",
		Support:  "experimental",
		Network:  []modules.Use{{Host: "tout hôte public", Why: "les liens que vous ajoutez (adresses privées et locales refusées)"}},
		Storage:  []string{"DATA_DIR/downloads (fichiers en cours)", "les bibliothèques de destination (fichiers terminés)"},
		Settings: []modules.Setting{
			{Key: "max_active", Label: "Téléchargements simultanés", Help: "Pris en compte au prochain démarrage du serveur.",
				Type: modules.Int, Default: 3, Min: intp(1), Max: intp(10)},
			{Key: "rate_limit_mbps", Label: "Débit maximal (Mbit/s)", Help: "0 : illimité. Partagé entre tous les téléchargements.",
				Type: modules.Int, Default: 0, Min: intp(0), Max: intp(10000)},
			{Key: "max_file_gib", Label: "Taille maximale d’un fichier (Gio)", Help: "Au-delà, le téléchargement est refusé et le fichier partiel supprimé.",
				Type: modules.Int, Default: 200, Min: intp(1), Max: intp(100000)},
			{Key: "min_free_gib", Label: "Espace à garder libre (Gio)", Help: "Sur le disque des données du serveur, qui porte aussi sa base : les téléchargements s’arrêtent avant.",
				Type: modules.Int, Default: 10, Min: intp(1), Max: intp(100000)},
		},
	}
}

// Configure applies the settings; no network.
func (m *Module) Configure(_ context.Context, enabled bool, settings map[string]any) {
	m.S.setEnabled(enabled, int64(intSetting(settings, "rate_limit_mbps", 0))*1_000_000/8)
	m.S.setLimits(int64(intSetting(settings, "max_file_gib", defaultMaxFile>>30))<<30, int64(intSetting(settings, "min_free_gib", defaultMinFree>>30))<<30)
	m.S.mu.Lock()
	m.S.maxActive = MaxActive(settings)
	m.S.mu.Unlock()
}

// Check verifies the incoming folder.
func (m *Module) Check(ctx context.Context) error { return m.S.Check(ctx) }

// Unavailable has no prerequisite.
func (m *Module) Unavailable() string { return "" }

// Purge erases the list of downloads and the partial files. Finished files are
// in the libraries, and stay there.
func (m *Module) Purge(ctx context.Context) error { return m.S.purgeDownloads(ctx) }

// MaxActive reads the concurrency setting (for the worker at startup).
func MaxActive(settings map[string]any) int { return intSetting(settings, "max_active", 3) }

func intSetting(settings map[string]any, key string, fallback int) int {
	switch v := settings[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return fallback
}

// DebridProgram is the Mega-Debrid program, installed from the repository (ADR 0024).
type DebridProgram interface {
	modules.Module
	modules.Purger
	Close()
	Call(ctx context.Context, method string, params, result any) error
}

// DebridModule sits around that program in the catalogue: the account, its token
// and the state that follows them stay with the server. The program only talks to
// the service.
type DebridModule struct {
	DebridProgram
	S *Service
}

// Notices of the program, when it has some.
func (m *DebridModule) Notices() []modules.Notice {
	if n, ok := m.DebridProgram.(modules.Noticer); ok {
		return n.Notices()
	}
	return nil
}

// Configure starts or stops the program, and routes downloads to it; no network.
func (m *DebridModule) Configure(ctx context.Context, enabled bool, settings map[string]any) {
	m.DebridProgram.Configure(ctx, enabled, settings)
	m.S.attachDebrid(m, remote.Provider{Call: m.DebridProgram.Call}, enabled)
}

// Close ends the program: nothing may be routed to it any more. An update's next
// version takes over when it is configured.
func (m *DebridModule) Close() {
	m.DebridProgram.Close()
	m.S.detachDebrid(m)
}

// Check reports the linked account (stored state only: the API has no
// call that verifies a token without debriding a link).
func (m *DebridModule) Check(ctx context.Context) error {
	if err := m.DebridProgram.Check(ctx); err != nil {
		return err
	}
	a, err := m.S.account(ctx)
	if err != nil {
		return err
	}
	// The account's state, not the program's: an expired session is no reason to go
	// back on an update.
	if a.ErrMsg != "" && a.Token == "" {
		return modules.SetupNeeded(a.ErrMsg)
	}
	if a.Token == "" {
		return modules.SetupNeeded("Aucun compte Mega-Debrid relié")
	}
	return nil
}

// Purge removes the program's data. The account goes when the module has gone,
// however it ended: see ForgetDebrid.
func (m *DebridModule) Purge(ctx context.Context) error {
	if err := m.DebridProgram.Purge(ctx); err != nil {
		return err
	}
	m.S.detachDebrid(m)
	return nil
}

// ForgetDebrid erases the account and its token, when the module is removed.
func (s *Service) ForgetDebrid(ctx context.Context) error {
	return s.o.Store.DeleteAccount(ctx, "megadebrid")
}
