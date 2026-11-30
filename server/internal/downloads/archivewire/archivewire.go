// Package archivewire holds the words the server and the archives module
// exchange (ADR 0035, §6). Both sides import it: it stays light, the decoder
// and its dependencies stay on the module's side.
//
// The module writes nothing. It reads the archive through the server
// (MethodSource) and hands back the bytes of one file at a time (MethodRead);
// the server writes them itself, under the bounds it applies to a ZIP.
package archivewire

// ModuleID of the archives module.
const ModuleID = "downloads.archives.more"

// Calls of the server to the module.
const (
	// MethodList lists an archive's entries, a page at a time.
	MethodList = "archive.list"
	// MethodRead gives the next bytes of one entry.
	MethodRead = "archive.read"
	// MethodClose says the server is done with an archive.
	MethodClose = "archive.close"
)

// MethodSource is the module's one call to the server: bytes of the archive it
// was given, by reference. It reads nothing else.
const MethodSource = "archive.source"

// Sizes, within what each side reads of a frame (protocol.MaxServerFrame for
// the server: 2 MiB of JSON, so 1 MiB once in base64).
const (
	MaxChunk       = 1 << 20 // bytes of an entry in one answer
	MaxSourceChunk = 4 << 20 // bytes of the archive in one answer
	PageSize       = 500     // entries in one answer
	MaxEntries     = 10_000  // in an archive; more, it is refused (ADR 0035, §2)
	MaxName        = 1024    // bytes of an entry's name; longer, the archive is refused
)

// Refusals, as protocol error codes. They name the archive, never the module.
const (
	CodeCorrupt     = "archive_corrupt"
	CodeEncrypted   = "archive_encrypted"
	CodeUnsupported = "archive_unsupported"
	CodeVolumes     = "archive_volumes" // continues in another file
	CodeTooMany     = "archive_too_many"
	CodeUnknown     = "archive_unknown_ref"
	CodeOverread    = "archive_overread" // the module read the archive too many times
)

// Archive names the archive the server opened for the module, and its size.
type Archive struct {
	Ref  string `json:"ref"`
	Size int64  `json:"size"`
}

// ListRequest asks for the entries from From on, Max of them at most (PageSize
// when 0). The module reads no further than they need: an archive still
// arriving answers as soon as their headers are there.
type ListRequest struct {
	Archive
	From int `json:"from"`
	Max  int `json:"max,omitempty"`
}

// Entry is one entry of an archive, in the archive's order. Only a Regular
// one has bytes to give; the server decides what it keeps.
type Entry struct {
	Index       int    `json:"index"`
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	Regular     bool   `json:"regular"`
	Encrypted   bool   `json:"encrypted,omitempty"`
	UnknownSize bool   `json:"unknown_size,omitempty"`
}

// ListResult is one page. More: there may be entries after these (false only
// once the archive's end was read).
type ListResult struct {
	Entries []Entry `json:"entries"`
	More    bool    `json:"more"`
}

// ReadRequest asks for at most Max bytes of entry Index, from Offset on.
type ReadRequest struct {
	Archive
	Index  int   `json:"index"`
	Offset int64 `json:"offset"`
	Max    int   `json:"max"`
}

// ReadResult holds the bytes. EOF: the entry ends with them, its checksum
// verified. The bytes travel raw beside the JSON when both sides can.
type ReadResult struct {
	Data []byte `json:"data,omitempty"`
	EOF  bool   `json:"eof"`
}

// Detach gives the bytes apart (protocol.Attached).
func (r ReadResult) Detach() (any, []byte) { return ReadResult{EOF: r.EOF}, r.Data }

// Attach takes them back (protocol.Attaching).
func (r *ReadResult) Attach(b []byte) { r.Data = b }

// SourceRequest asks the server for bytes of an archive.
type SourceRequest struct {
	Ref    string `json:"ref"`
	Offset int64  `json:"offset"`
	Length int    `json:"length"`
}

// SourceResult holds them; fewer than asked only at the end of the archive.
type SourceResult struct {
	Data []byte `json:"data,omitempty"`
}

// Detach gives the bytes apart (protocol.Attached).
func (r SourceResult) Detach() (any, []byte) { return SourceResult{}, r.Data }

// Attach takes them back (protocol.Attaching).
func (r *SourceResult) Attach(b []byte) { r.Data = b }
