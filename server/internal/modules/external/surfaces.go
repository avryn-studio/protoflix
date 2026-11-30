package external

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/surfaces"
)

// The places of a module in the clients (ADR 0030). The manifest declares them;
// the program fills them on demand; the core checks and filters what it gives.

// SurfaceDef is one surface in a manifest.
type SurfaceDef struct {
	Name      string            `json:"name"`
	Placement string            `json:"placement"`
	Clients   map[string]bool   `json:"clients"` // shown by default on this client
	Audience  string            `json:"audience"`
	RefreshS  int               `json:"refresh_s"`
	Label     map[string]string `json:"label"` // "fr" and "en"
	Icon      string            `json:"icon"`
	// CustomIcon names one of the module's icons (ADR 0058), drawn by the
	// clients that can; the others show Icon.
	CustomIcon string `json:"custom_icon,omitempty"`
	Essential  bool   `json:"essential"`
	Since      int    `json:"since"`
}

// Limits of what a module gives (api/surfaces/schema.json, x-limits).
const (
	maxSurfaces     = 16
	maxSurfaceBytes = 256 << 10
	maxActionBytes  = 64 << 10
	maxAssetBytes   = 512 << 10
	// surfaceTimeout: a slow module must not hold a page.
	surfaceTimeout = 2 * time.Second
	// assetsFolder holds a module's images, beside bin/: signed with the rest.
	assetsFolder = "assets"
)

var (
	surfaceName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	actionName  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	assetName   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}\.(png|jpg|jpeg|webp)$`)
	placements  = []string{"nav", "home", "title", "title.action", "player", "settings"}
	audiences   = []string{"everyone", "admins", "downloads_allowed", "live_tv_allowed"}
	// icons: the list published with the blocks (x-icons in the schema).
	icons = []string{"alert-triangle", "bell", "book-open", "calendar", "check", "clock", "download", "film", "folder", "heart",
		"history", "image", "info", "list", "music", "pause", "play", "plus", "radio", "refresh-cw", "search", "settings",
		"sparkles", "star", "subtitles", "trash-2", "tv", "upload", "user", "users", "x", "zap"}
)

func (d *Definition) cleanSurfaces() {
	for i := range d.Surfaces {
		for lang, l := range d.Surfaces[i].Label {
			d.Surfaces[i].Label[lang] = protocol.Text(l)
		}
	}
}

func (d Definition) validateSurfaces() error {
	if len(d.Surfaces) > maxSurfaces {
		return fmt.Errorf("manifest: %d surfaces at most", maxSurfaces)
	}
	seen := map[string]bool{}
	for _, s := range d.Surfaces {
		switch {
		case !surfaceName.MatchString(s.Name) || seen[s.Name]:
			return fmt.Errorf("manifest: bad surface name %q", s.Name)
		case !slices.Contains(placements, s.Placement):
			return fmt.Errorf("manifest: surface %s: unknown placement %q", s.Name, s.Placement)
		case !slices.Contains(audiences, s.Audience):
			return fmt.Errorf("manifest: surface %s: unknown audience %q", s.Name, s.Audience)
		case s.RefreshS < 0 || s.RefreshS > 86400 || (s.RefreshS > 0 && s.RefreshS < 5):
			return fmt.Errorf("manifest: surface %s: refresh_s is 0, or 5 to 86400", s.Name)
		case !slices.Contains(icons, s.Icon):
			return fmt.Errorf("manifest: surface %s: unknown icon %q", s.Name, s.Icon)
		case s.Since < 0 || s.Since > 100:
			return fmt.Errorf("manifest: surface %s: bad since", s.Name)
		case len(s.Clients) == 0:
			return fmt.Errorf("manifest: surface %s: say on which clients it shows by default", s.Name)
		}
		seen[s.Name] = true
		for c := range s.Clients {
			if !surfaces.IsClient(c) {
				return fmt.Errorf("manifest: surface %s: unknown client %q", s.Name, c)
			}
		}
		// Both languages of the clients: nothing falls back on an id.
		for _, lang := range []string{"fr", "en"} {
			if l := s.Label[lang]; l == "" || len([]rune(l)) > 60 {
				return fmt.Errorf("manifest: surface %s: a %s label of at most 60 characters is required", s.Name, lang)
			}
		}
		if len(s.Label) != 2 {
			return fmt.Errorf("manifest: surface %s: labels are fr and en", s.Name)
		}
	}
	return nil
}

// Surfaces implements surfaces.Provider.
func (m *Module) Surfaces() []surfaces.Decl {
	out := make([]surfaces.Decl, 0, len(m.def.Surfaces))
	for _, s := range m.def.Surfaces {
		since := max(s.Since, 1)
		out = append(out, surfaces.Decl{Module: m.def.ID, Name: s.Name, Placement: s.Placement, Clients: maps(s.Clients),
			Audience: s.Audience, RefreshS: s.RefreshS, Label: maps(s.Label), Icon: s.Icon, IconPaths: m.def.iconPaths(s), Essential: s.Essential, Since: since})
	}
	return out
}

func maps[V any](in map[string]V) map[string]V {
	out := make(map[string]V, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (m *Module) declares(name string) bool {
	return slices.ContainsFunc(m.def.Surfaces, func(s SurfaceDef) bool { return s.Name == name })
}

// surfaceCall is what the program receives: never the account, only its pseudonym.
func (m *Module) surfaceCall(r surfaces.Request) (protocol.SurfaceRequest, error) {
	// An account gone since: the program is asked to drop its data, beside this call.
	m.forgetIfNew()
	if !m.declares(r.Surface) {
		return protocol.SurfaceRequest{}, fmt.Errorf("external: %s has no surface %q", m.def.ID, r.Surface)
	}
	// The registry gives the pseudonym (internal/modules/subject): without one, the
	// module could not keep anyone's data apart.
	subject := r.Subject
	if subject == "" {
		return protocol.SurfaceRequest{}, fmt.Errorf("external: no subject for %s", m.def.ID)
	}
	return protocol.SurfaceRequest{Surface: r.Surface, Params: r.Params, Context: protocol.SurfaceContext{ItemID: r.Context.ItemID,
		PositionMS: r.Context.PositionMS}, Locale: r.Locale, Audience: r.Audience, Subject: subject}, nil
}

// Render implements surfaces.Provider. What comes back is checked by the core
// against the schema; here only its size and that it is JSON.
func (m *Module) Render(ctx context.Context, r surfaces.Request) (json.RawMessage, error) {
	req, err := m.surfaceCall(r)
	if err != nil {
		return nil, err
	}
	return m.callRaw(ctx, protocol.MethodSurfaceRender, req, maxSurfaceBytes)
}

// Action implements surfaces.Provider.
func (m *Module) Action(ctx context.Context, r surfaces.Request, action string, values map[string]any) (json.RawMessage, error) {
	if !actionName.MatchString(action) {
		return nil, fmt.Errorf("external: bad action %q", action)
	}
	req, err := m.surfaceCall(r)
	if err != nil {
		return nil, err
	}
	return m.callRaw(ctx, protocol.MethodSurfaceAction, protocol.SurfaceActionRequest{SurfaceRequest: req, Action: action, Values: values},
		maxActionBytes)
}

func (m *Module) callRaw(ctx context.Context, method string, params any, limit int) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, surfaceTimeout)
	defer cancel()
	var out json.RawMessage
	if err := m.Call(ctx, method, params, &out); err != nil {
		return nil, err
	}
	if len(out) > limit {
		return nil, fmt.Errorf("external: %s answered %s with %d bytes, %d at most", m.def.ID, method, len(out), limit)
	}
	if !json.Valid(out) || len(bytes.TrimSpace(out)) == 0 || bytes.TrimSpace(out)[0] != '{' {
		return nil, fmt.Errorf("external: %s answered %s with something else than an object", m.def.ID, method)
	}
	return out, nil
}

// Asset implements surfaces.Provider: a file of the module's assets folder, read
// without asking the program, which may be stopped. Only images whose bytes say so.
func (m *Module) Asset(_ context.Context, name string) ([]byte, string, error) {
	if !assetName.MatchString(name) {
		return nil, "", surfaces.ErrNoAsset
	}
	root, err := os.OpenRoot(filepath.Join(m.dir, assetsFolder))
	if err != nil {
		return nil, "", surfaces.ErrNoAsset
	}
	defer root.Close()
	f, err := root.Open(name)
	if err != nil {
		return nil, "", surfaces.ErrNoAsset
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, "", surfaces.ErrNoAsset
	}
	body, err := io.ReadAll(io.LimitReader(f, maxAssetBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(body) > maxAssetBytes {
		return nil, "", fmt.Errorf("external: asset %s of %s is over %d bytes", name, m.def.ID, maxAssetBytes)
	}
	kind := http.DetectContentType(body)
	if !slices.Contains([]string{"image/png", "image/jpeg", "image/webp"}, kind) {
		return nil, "", errors.New("external: asset " + name + " is not a PNG, JPEG or WebP image")
	}
	return body, kind, nil
}
