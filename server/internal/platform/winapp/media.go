package winapp

import "path/filepath"

// MediaFolder is a folder of this PC that the administrator opened to the server,
// from the setup program's window. The server offers it when a library is made.
type MediaFolder struct {
	Path  string `json:"path"`
	Write bool   `json:"write"`
}

// MediaFile is written by the administrators and read by the service.
func (l Layout) MediaFile() string { return filepath.Join(l.Data, "folders.json") }

// under says whether path is dir or in it.
func under(path, dir string) bool {
	for p := filepath.Clean(path); ; {
		if samePath(p, dir) {
			return true
		}
		up := filepath.Dir(p)
		if up == p {
			return false
		}
		p = up
	}
}
