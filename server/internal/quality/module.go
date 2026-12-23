package quality

import (
	"context"
	"log/slog"

	"protoflix/server/internal/modules"
)

// Module is quality control in the catalogue (ADR 0022).
type Module struct{ S *Service }

var _ modules.Purger = (*Module)(nil)

// Manifest declares the module.
func (m *Module) Manifest() modules.Manifest {
	return modules.Manifest{
		ID:   ModuleID,
		Name: "Contrôle qualité",
		Description: "Examine la bibliothèque et signale les fichiers qui ne sont pas ce qu’ils annoncent ou qui se liront mal : fichiers coupés ou abîmés, " +
			"pistes mal étiquetées ou décalées, 4K sans détail de 4K, doublons. Il lit seulement : aucun fichier n’est modifié, déplacé ni supprimé.",
		Category:  "system",
		Support:   "experimental",
		Processes: []string{"ffmpeg"},
		Storage:   []string{"la base : ce qui a été contrôlé et les constats"},
		Text: map[string]modules.ManifestText{"en": {
			Name: "Quality control",
			Description: "Examines the library and reports files that are not what they claim, or that will play badly: cut or damaged files, " +
				"mislabelled or shifted tracks, 4K without 4K detail, duplicates. It only reads: no file is changed, moved or deleted.",
			Storage: []string{"the database: what was checked, and the findings"},
		}},
	}
}

// Configure switches the module. Switched on, it starts looking.
func (m *Module) Configure(ctx context.Context, enabled bool, _ map[string]any) {
	if was := m.S.on.Swap(enabled); enabled && !was && m.S.o.Start != nil {
		if _, err := m.S.o.Start(context.WithoutCancel(ctx)); err != nil {
			m.S.o.Logger.WarnContext(ctx, "quality: first pass", slog.Any("error", err))
		}
	}
}

// Check has nothing to verify.
func (m *Module) Check(context.Context) error { return nil }

// Unavailable has no prerequisite: without FFmpeg, what the analysis knows is
// still checked.
func (m *Module) Unavailable() string { return "" }

// Purge forgets what was checked and found.
func (m *Module) Purge(ctx context.Context) error { return m.S.o.Store.Purge(ctx) }
