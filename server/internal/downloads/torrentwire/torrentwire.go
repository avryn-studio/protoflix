// Package torrentwire holds the words the server and the BitTorrent module
// exchange (ADR 0017). Both sides import it: it must stay light, the module's
// engine and its dependencies stay on the module's side.
package torrentwire

// ModuleID of the BitTorrent module.
const ModuleID = "downloads.bittorrent"

// The calls the module answers.
const (
	MethodAdd    = "torrent.add"
	MethodStatus = "torrent.status"
	MethodStop   = "torrent.stop"
	// MethodPace bounds the whole module, from version 1.1.0.
	MethodPace = "torrent.pace"
)

// Refusals, as protocol error codes.
const (
	CodeBadMagnet = "torrent_bad_magnet"
	CodeUnknown   = "torrent_unknown"
)

// Folder is where the module keeps torrents, inside its data folder.
const Folder = "torrents"

// AddRequest starts a torrent, or finds it if it is already there. What was
// downloaded before a restart is verified and kept.
type AddRequest struct {
	Magnet string `json:"magnet"`
	// File is the .torrent file, from version 1.2.0; Magnet is then the same
	// torrent for an older module, empty when it is private.
	File []byte `json:"file,omitempty"`
	// DNS: the servers to ask for the trackers' names, the machine's when empty.
	DNS []string `json:"dns,omitempty"`
}

// RefRequest names a torrent. Delete also erases its files.
type RefRequest struct {
	Ref    string `json:"ref"`
	Delete bool   `json:"delete,omitempty"`
}

// PaceRequest is what the module may take, in bytes a second; 0: what its own
// settings allow. It never allows more than them.
type PaceRequest struct {
	Down int64 `json:"down"`
	Up   int64 `json:"up"`
}

// File is a file the module is fetching: Path is relative to Folder.
type File struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// Status of a torrent. Size and Files are empty until the peers have given its
// description (HasInfo). Size counts the wanted files only, audio and video.
type Status struct {
	Ref     string `json:"ref"`
	Name    string `json:"name,omitempty"`
	HasInfo bool   `json:"has_info"`
	Size    int64  `json:"size"`
	Done    int64  `json:"done"`
	Rate    int64  `json:"rate"`
	// Up is sent to the others, in bytes a second.
	Up       int64  `json:"up,omitempty"`
	Peers    int    `json:"peers"`
	Complete bool   `json:"complete"`
	Files    []File `json:"files,omitempty"`
}
