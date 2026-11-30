package livetv

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/modules"
)

// Module IDs (ADR 0022).
const (
	FreeboxModuleID = "livetv.freebox"
	IPTVModuleID    = "livetv.iptv"
)

// hubGroupFreebox is the stream group of the box; a playlist's start with
// hubGroupPlaylist, then its source id.
const (
	hubGroupFreebox  = "freebox"
	hubGroupPlaylist = "src:"
)

func tvProcesses() []string { return []string{"ffmpeg"} }

func tvStorage() []string {
	return []string{"DATA_DIR/live (segments temporaires)", "le cache du serveur (images des programmes)"}
}

// ---------- the two sources, as modules ----------

// FreeboxModule is the Freebox source of live TV.
type FreeboxModule struct{ S *Service }

// Manifest declares the module.
func (m *FreeboxModule) Manifest() modules.Manifest {
	return modules.Manifest{
		ID:   FreeboxModuleID,
		Name: "TV Freebox",
		Description: "Les chaînes de la Freebox en multiposte et leur guide, sur tous les appareils. " +
			"Le serveur doit être sur le réseau de la box, et la première association se valide sur l’écran de la Freebox.",
		Category:  "live_tv",
		Support:   "experimental",
		Network:   []modules.Use{{Host: "mafreebox.freebox.fr", Why: "association, chaînes, enregistrements et flux de la box"}, {Host: "xmltvfr.fr, ou le guide que vous choisissez", Why: "guide des programmes"}},
		Processes: tvProcesses(),
		Storage:   append(tvStorage(), "le jeton d’accès à la box, chiffré"),
	}
}

// Configure switches the source; no network from here on when off.
func (m *FreeboxModule) Configure(_ context.Context, enabled bool, _ map[string]any) {
	m.S.setFreebox(enabled)
}

// Check says whether a box is paired. It stays on stored state: a box that is
// momentarily off must not hide the TV from everyone.
func (m *FreeboxModule) Check(ctx context.Context) error {
	src, ok, err := m.S.cfg.Store.Freebox(ctx)
	if err != nil {
		return err
	}
	if !ok || src.State != StateLinked {
		return modules.SetupNeeded("Aucune Freebox associée")
	}
	return nil
}

// Unavailable has no prerequisite: without FFmpeg, channels and the guide
// still work, and watching says why it cannot.
func (m *FreeboxModule) Unavailable() string { return "" }

// Purge forgets the box, its channels and guide.
func (m *FreeboxModule) Purge(ctx context.Context) error { return m.S.purge(ctx, KindFreebox) }

// IPTVModule is the playlists source of live TV.
type IPTVModule struct{ S *Service }

// Manifest declares the module.
func (m *IPTVModule) Manifest() modules.Manifest {
	return modules.Manifest{
		ID:          IPTVModuleID,
		Name:        "Listes IPTV",
		Description: "Ajoutez des listes M3U et leurs guides XMLTV. Leurs chaînes arrivent dans la TV en direct. Le réseau local reste fermé, sauf si vous l’ouvrez pour une liste.",
		Category:    "live_tv",
		Support:     "experimental",
		Network:     []modules.Use{{Host: "les adresses de vos listes", Why: "listes, guides, logos et flux"}},
		Processes:   tvProcesses(),
		Storage:     tvStorage(),
	}
}

// Configure switches the source.
func (m *IPTVModule) Configure(_ context.Context, enabled bool, _ map[string]any) {
	m.S.setIPTV(enabled)
}

// Check says whether a playlist exists.
func (m *IPTVModule) Check(ctx context.Context) error {
	all, err := m.S.cfg.Store.Sources(ctx)
	if err != nil {
		return err
	}
	for _, src := range all {
		if src.Kind == KindM3U {
			return nil
		}
	}
	return modules.SetupNeeded("Aucune liste ajoutée")
}

// Unavailable has no prerequisite (see FreeboxModule).
func (m *IPTVModule) Unavailable() string { return "" }

// Purge forgets the playlists, their channels and guides.
func (m *IPTVModule) Purge(ctx context.Context) error { return m.S.purge(ctx, KindM3U) }

// ---------- state ----------

// SetSourcesChanged names what to call when a source appears or goes, so the
// catalogue's state follows (needs_setup or enabled).
func (s *Service) SetSourcesChanged(f func(context.Context)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sourcesChanged = f
}

func (s *Service) notifySources(ctx context.Context) {
	s.mu.Lock()
	f := s.sourcesChanged
	s.mu.Unlock()
	if f != nil {
		f(ctx)
	}
}

func (s *Service) kindOn(kind string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if kind == KindM3U {
		return s.iptvOn
	}
	return s.freeboxOn
}

// The module's state is checked after the rights, never in their place: a
// refused account hears it is refused, whatever the catalogue says.

func (s *Service) adminFreebox(p identity.Principal) error {
	if err := requireAdmin(p); err != nil {
		return err
	}
	if !s.kindOn(KindFreebox) {
		return ErrModuleDisabled
	}
	return nil
}

func (s *Service) adminIPTV(p identity.Principal) error {
	if err := requireAdmin(p); err != nil {
		return err
	}
	if !s.kindOn(KindM3U) {
		return ErrModuleDisabled
	}
	return nil
}

func (s *Service) viewerOn(p identity.Principal) error {
	if err := requireViewer(p); err != nil {
		return err
	}
	if !s.kindOn(KindFreebox) && !s.kindOn(KindM3U) && !s.anyModule() {
		return ErrModuleDisabled
	}
	return nil
}

// setFreebox switches the box. Off, it is left alone: streams end, a pairing
// in progress stops, and nothing asks it anything. Its data stay.
func (s *Service) setFreebox(on bool) {
	s.mu.Lock()
	was, started, pr := s.freeboxOn, s.started, s.pairing
	s.freeboxOn = on
	if !on {
		s.client, s.outcome = nil, ""
	}
	s.mu.Unlock()
	switch {
	case on && !was && started:
		go s.loadLogged(context.Background())
	case !on && was:
		if pr != nil && pr.cancel != nil {
			pr.cancel()
		}
		s.stopStreams(func(group string) bool { return group == hubGroupFreebox })
	}
}

// setIPTV switches the playlists. Off, their streams end; their data stay.
func (s *Service) setIPTV(on bool) {
	s.mu.Lock()
	was := s.iptvOn
	s.iptvOn = on
	s.mu.Unlock()
	if !on && was {
		s.stopStreams(func(group string) bool { return strings.HasPrefix(group, hubGroupPlaylist) })
	}
}

func (s *Service) stopStreams(match func(group string) bool) {
	if s.cfg.Hub != nil {
		s.cfg.Hub.StopWhere(match)
	}
}

// purge erases what the source left: its rows, with the channels and guides
// they carry, and the caches. Nothing here reaches a media library.
func (s *Service) purge(ctx context.Context, kind string) error {
	all, err := s.cfg.Store.Sources(ctx)
	if err != nil {
		return err
	}
	for _, src := range all {
		if src.Kind == kind {
			if err := s.cfg.Store.DeleteSource(ctx, src.ID); err != nil {
				return err
			}
		}
	}
	s.mu.Lock()
	s.logos, s.remoteLogos, s.logoBytes, s.imageMisses = nil, nil, 0, nil
	if kind == KindFreebox {
		s.notMultiposte, s.outcome, s.probe = nil, "", probeResult{}
	}
	s.mu.Unlock()
	return s.clearProgrammeImages()
}

// clearProgrammeImages empties the cache of programme images (fetched again
// when needed), whichever source they came from.
func (s *Service) clearProgrammeImages() error {
	dir := s.cfg.ProgrammeImageDir
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
