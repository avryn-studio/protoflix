package library

import (
	"time"

	"protoflix/server/internal/platform/id"
)

// SourceView is the admin JSON form of a source (api/openapi.yaml).
type SourceView struct {
	ID          string    `json:"id"`
	Path        string    `json:"path"`
	State       string    `json:"state"`
	StateSince  time.Time `json:"state_since"`
	StateDetail string    `json:"state_detail,omitempty"`
	Filesystem  string    `json:"filesystem"`
	// Disk: "ssd", "hdd", "usb", "network" or "unknown"; the last three
	// gain from reading ahead (ADR 0029).
	Disk             string     `json:"disk"`
	LastSeenOnlineAt *time.Time `json:"last_seen_online_at"`
	LastFullScanAt   *time.Time `json:"last_full_scan_at"`
}

// AdminPart is present for administrators only.
type AdminPart struct {
	FileCount      int   `json:"file_count"`
	SizeBytes      int64 `json:"size_bytes"`
	PendingMatches int   `json:"pending_matches"`
	// PreviewsEnabled: seek bar images are made for its files.
	PreviewsEnabled bool         `json:"previews_enabled"`
	LastScanAt      *time.Time   `json:"last_scan_at"`
	Sources         []SourceView `json:"sources"`
}

// View is the JSON form of a library.
type View struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      Kind   `json:"kind"`
	ItemCount int    `json:"item_count"`
	// AcceptsDownloads: a destination for accounts allowed to download.
	AcceptsDownloads bool       `json:"accepts_downloads"`
	Admin            *AdminPart `json:"admin,omitempty"`
}

// PublicView hides sources and paths.
func PublicView(l Library, c Counts) View {
	return View{ID: id.Encode(id.Library, l.ID), Name: l.Name, Kind: l.Kind, ItemCount: c.Items, AcceptsDownloads: l.AcceptsDownloads}
}

// AdminView includes sources with their paths and states, and file stats.
func AdminView(l Library, st Stats, c Counts) View {
	v := PublicView(l, c)
	a := &AdminPart{Sources: make([]SourceView, len(l.Sources)), FileCount: st.Files, SizeBytes: st.Bytes, PendingMatches: c.PendingMatches, PreviewsEnabled: l.PreviewsEnabled, LastScanAt: st.LastScan}
	for i, s := range l.Sources {
		a.Sources[i] = SourceView{ID: id.Encode(id.Source, s.ID), Path: s.Root, State: string(s.State), StateSince: s.StateSince,
			StateDetail: s.StateDetail, Filesystem: s.Filesystem, Disk: DiskOf(s.Filesystem), LastSeenOnlineAt: s.LastSeenOnline, LastFullScanAt: s.LastFullScan}
		if s.LastFullScan != nil && (a.LastScanAt == nil || s.LastFullScan.After(*a.LastScanAt)) {
			a.LastScanAt = s.LastFullScan
		}
	}
	v.Admin = a
	return v
}
