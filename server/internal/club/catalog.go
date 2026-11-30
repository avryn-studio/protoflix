package club

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"protoflix/server/internal/modules/repo"
)

// Catalog is the official module index as the site's catalogue shows it
// (/modules/catalogue/): read by Watch, every signature checked, and served
// as is on GET /api/modules/catalog. Only what a server shows before
// installing: what a module contacts, what it asks, where it runs.
type Catalog struct {
	Source  string          `json:"source"`
	Read    time.Time       `json:"read"`
	Index   uint64          `json:"index"`
	Expires time.Time       `json:"expires"`
	Modules []CatalogModule `json:"modules"`
}

// CatalogModule is one module of the catalogue. The site's snapshot
// (site/scripts/modules.mjs) writes the same fields.
type CatalogModule struct {
	ID          string           `json:"id"`
	Version     string           `json:"version"`
	Sequence    uint64           `json:"sequence"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Category    string           `json:"category"`
	Support     string           `json:"support"`
	Requires    []string         `json:"requires"`
	Hosts       []CatalogHost    `json:"hosts"`
	Configured  *CatalogWhy      `json:"configured"`
	Raw         bool             `json:"raw"`
	Settings    []CatalogSetting `json:"settings"`
	Platforms   map[string]int64 `json:"platforms"`
}

type CatalogHost struct {
	Host string `json:"host"`
	Why  string `json:"why"`
}

type CatalogWhy struct {
	Why string `json:"why"`
}

type CatalogSetting struct {
	Label    string `json:"label"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
}

// catalogOf builds the catalogue from a verified index; a release that does
// not verify is left out, as a server would refuse it.
func catalogOf(source string, root *repo.Root, ix *repo.Index, now time.Time) *Catalog {
	c := &Catalog{Source: source, Read: now.UTC(), Index: ix.Version, Expires: ix.Expires.UTC(), Modules: []CatalogModule{}}
	for _, raw := range ix.Releases {
		r, err := root.OpenRelease(raw)
		if err != nil {
			continue
		}
		var d struct {
			Name         string   `json:"name"`
			Description  string   `json:"description"`
			Category     string   `json:"category"`
			Support      string   `json:"support"`
			Requires     []string `json:"requires"`
			Capabilities struct {
				NetworkHosts      []CatalogHost   `json:"network_hosts"`
				NetworkConfigured *CatalogWhy     `json:"network_configured"`
				NetworkRaw        json.RawMessage `json:"network_raw"`
			} `json:"capabilities"`
			Settings []CatalogSetting `json:"settings"`
		}
		if json.Unmarshal(r.Definition, &d) != nil {
			continue
		}
		m := CatalogModule{
			ID: r.ID, Version: r.Version, Sequence: r.Sequence, Name: d.Name, Description: d.Description,
			Category: d.Category, Support: d.Support, Requires: d.Requires, Hosts: d.Capabilities.NetworkHosts,
			Raw:      len(d.Capabilities.NetworkRaw) > 0 && string(d.Capabilities.NetworkRaw) != "null" && string(d.Capabilities.NetworkRaw) != "false",
			Settings: d.Settings, Platforms: map[string]int64{},
		}
		if d.Capabilities.NetworkConfigured != nil {
			m.Configured = &CatalogWhy{Why: d.Capabilities.NetworkConfigured.Why}
		}
		if m.Name == "" {
			m.Name = r.ID
		}
		if m.Requires == nil {
			m.Requires = []string{}
		}
		if m.Hosts == nil {
			m.Hosts = []CatalogHost{}
		}
		if m.Settings == nil {
			m.Settings = []CatalogSetting{}
		}
		for p, a := range r.Platforms {
			m.Platforms[p] = a.Size
		}
		c.Modules = append(c.Modules, m)
	}
	sort.Slice(c.Modules, func(i, j int) bool { return strings.ToLower(c.Modules[i].Name) < strings.ToLower(c.Modules[j].Name) })
	return c
}

// Catalog returns the last catalogue Watch read, or nil before the first.
func (s *Service) Catalog() *Catalog { return s.catalog.Load() }
