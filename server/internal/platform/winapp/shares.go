package winapp

import (
	"errors"
	"path/filepath"
	"strings"
)

// Share is a network share the service opens itself: it sees neither the drives
// a person connected nor their passwords.
type Share struct {
	Path string `json:"path"` // \\nas\films
	User string `json:"user"`
	// Sealed is the password, sealed by Windows for this machine (DPAPI).
	Sealed []byte `json:"sealed"`
}

// SharesFile holds them, in the administrators' folder: the server reads it.
func (l Layout) SharesFile() string { return filepath.Join(l.Data, "shares.json") }

// ShareRoot is the share that holds path: \\nas\films for \\nas\films\new.
func ShareRoot(path string) (string, error) {
	p := strings.ReplaceAll(strings.TrimSpace(path), "/", `\`)
	if len(p) >= 2 && p[1] == ':' {
		return "", errors.New(`a drive letter exists only in your session: give the address of the share, such as \\nas\films ("net use" shows it)`)
	}
	parts := strings.Split(strings.TrimPrefix(p, `\\`), `\`)
	if !strings.HasPrefix(p, `\\`) || len(parts) < 2 || parts[0] == "" || parts[1] == "" || parts[0] == "." || parts[0] == "?" ||
		strings.ContainsAny(parts[0]+parts[1], `:*?"<>|`) {
		return "", errors.New(`give the address of the share, such as \\nas\films`)
	}
	return `\\` + parts[0] + `\` + parts[1], nil
}
