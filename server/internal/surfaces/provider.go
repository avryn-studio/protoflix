// Package surfaces gives modules places in the clients (ADR 0030): a page, a row of
// the home screen, a section of a title… filled with blocks every client draws in
// its own way (api/surfaces/schema.json). A module declares data, never code.
package surfaces

import (
	"context"
	"encoding/json"
	"errors"
)

// Decl is one surface a module offers.
type Decl struct {
	Module, Name, Placement string
	Clients                 map[string]bool   // default per client, "tv" and "web"
	Audience                string            // everyone | admins | downloads_allowed | live_tv_allowed
	RefreshS                int               // 0: never read again; 5 at least otherwise
	Label                   map[string]string // "fr", "en"
	Icon                    string            // from the schema's x-icons
	IconPaths               []string          // the module's own drawing (ADR 0058), nil: none
	Essential               bool
	Since                   int // version of the blocks it needs, 1 by default
}

// Context is what the placement gives: the work on screen, the position played.
type Context struct {
	ItemID     string `json:"item_id,omitempty"`
	PositionMS int64  `json:"position_ms,omitempty"` // already rounded to 10 s
}

// Request asks a surface for one account.
type Request struct {
	Surface  string
	Params   map[string]string
	Context  Context
	Locale   string
	Audience string // "admin" | "member"
	// Subject stands for the account to the module: a pseudonym of its own,
	// stable, from which nobody can go back. The registry makes it
	// (internal/modules/subject).
	Subject string
}

// Provider is a module that shows itself in the clients.
type Provider interface {
	Surfaces() []Decl
	// Render gives a page: {"title"?, "blocks": [...]}, as the module wrote it;
	// the registry validates it against the schema.
	Render(ctx context.Context, r Request) (json.RawMessage, error)
	// Action runs one of the module's actions, with the values of a form, and
	// gives an ActionResult.
	Action(ctx context.Context, r Request, action string, values map[string]any) (json.RawMessage, error)
	// Asset gives one of the module's images.
	Asset(ctx context.Context, name string) (body []byte, contentType string, err error)
}

// ErrNoAsset: the module has no image by that name.
var ErrNoAsset = errors.New("surfaces: no such asset")
