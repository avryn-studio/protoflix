// Package winapp is ProtoFlix installed as a server on Windows (ADR 0075):
// where its files are, one folder for each version, its two services and their
// rights. The installer (cmd/protoflix-setup), the updater (internal/updates)
// and the server share it, so that a version is put in place in one way.
//
// This file and release.go build everywhere, so their tests run everywhere; the
// rest needs Windows.
package winapp

import (
	"bufio"
	"crypto/sha1"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

// Names Windows knows the installation by. Changing one orphans what is
// installed.
const (
	// Service is the server's, ServiceUpdate the one that installs versions.
	Service       = "ProtoFlix"
	ServiceUpdate = "ProtoFlixUpdate"
	// Account is the server's virtual account: Windows makes it with the service.
	Account = `NT SERVICE\` + Service

	Binary = "protoflix.exe"
	folder = "ProtoFlix"
	prefix = "app-"
)

// Uninstaller is the setup program without its archive, Icon the project's and
// Tray the icon beside the clock. A version holds them; those of the version in
// service are copied to Programs (CopyTools). Admin is Uninstaller again, under
// the name Windows shows when it asks for an administrator: to open a folder, one
// would not accept "uninstall.exe".
const (
	Uninstaller = "uninstall.exe"
	Admin       = "ProtoFlix-Admin.exe"
	Icon        = "protoflix.ico"
	Tray        = "protoflix-tray.exe"
)

// Layout says where an installation is.
type Layout struct {
	Programs string // %ProgramFiles%\ProtoFlix
	Data     string // %ProgramData%\ProtoFlix
}

// EnvFile holds the settings: the service reads it and cannot change it, as the
// updater, which is SYSTEM, reads it too.
func (l Layout) EnvFile() string { return filepath.Join(l.Data, "protoflix.env") }

// DataDir is the server's own (PROTOFLIX_DATA_DIR).
func (l Layout) DataDir() string { return filepath.Join(l.Data, "data") }

// UpdateDir is the updater's: closed to the server.
func (l Layout) UpdateDir() string { return filepath.Join(l.Data, "update") }

// App is the folder of a version.
func (l Layout) App(version string) string { return filepath.Join(l.Programs, prefix+version) }

// VersionOf is the version whose folder holds exe, "" when exe is not the
// server of this installation.
func (l Layout) VersionOf(exe string) string {
	dir := filepath.Dir(exe)
	name := filepath.Base(dir)
	if l.Programs == "" || !strings.EqualFold(filepath.Base(exe), Binary) || !samePath(filepath.Dir(dir), l.Programs) ||
		len(name) <= len(prefix) || !strings.EqualFold(name[:len(prefix)], prefix) {
		return ""
	}
	return name[len(prefix):]
}

// Windows' paths do not tell capitals apart.
func samePath(a, b string) bool { return strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) }

// ServiceSID is the identity Windows gives to a service: the SHA-1 of its name
// in capitals. Computed, so that rights can be set before the service exists.
func ServiceSID(name string) string {
	h := sha1.New()
	for _, u := range utf16.Encode([]rune(strings.ToUpper(name))) {
		_ = binary.Write(h, binary.LittleEndian, u)
	}
	sum := h.Sum(nil)
	sid := "S-1-5-80"
	for i := 0; i < len(sum); i += 4 {
		sid += fmt.Sprintf("-%d", binary.LittleEndian.Uint32(sum[i:]))
	}
	return sid
}

// Rights of the folders of Data, as Windows writes them (SDDL). P: nothing is
// inherited from %ProgramData%, which every account may read. SY and BA are
// SYSTEM and the administrators.
const (
	ownedByAdmins = "O:BAG:BA"
	adminsOnly    = "D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
	readExecute   = "0x1200a9"
	modify        = "0x1301bf" // all but changing rights and owner
)

// DataRights of the top folder: the server passes through and lists it.
func DataRights(sid string) string { return adminsOnly + "(A;;" + readExecute + ";;;" + sid + ")" }

// EnvRights of the settings: the server reads them.
func EnvRights(sid string) string {
	return "D:PAI(A;;FA;;;SY)(A;;FA;;;BA)(A;;FR;;;" + sid + ")"
}

// ServerRights of the server's own folder.
func ServerRights(sid string) string { return adminsOnly + "(A;OICI;" + modify + ";;;" + sid + ")" }

// UpdateRights of the updater's folder.
func UpdateRights() string { return adminsOnly }

// UpdaterServiceRights are Windows' usual rights on a service, and for the
// server's account the right to start this one (RP), its only one.
func UpdaterServiceRights(sid string) string {
	return "D:(A;;CCLCSWRPWPDTLOCRRC;;;SY)(A;;CCDCLCSWRPWPDTLOCRSDRCWDWO;;;BA)(A;;CCLCSWLOCRRC;;;IU)(A;;CCLCSWLOCRRC;;;SU)(A;;LCRPRC;;;" + sid + ")"
}

// ServerServiceRights are Windows' usual rights on a service, and for one person
// the right to start (RP) and stop (WP) the server without an administrator. Not
// to change it: its program would run under its account.
func ServerServiceRights(person string) string {
	return "D:(A;;CCLCSWRPWPDTLOCRRC;;;SY)(A;;CCDCLCSWRPWPDTLOCRSDRCWDWO;;;BA)(A;;CCLCSWLOCRRC;;;IU)(A;;CCLCSWLOCRRC;;;SU)(A;;LCRPWPRC;;;" + person + ")"
}

// DefaultEnv is the settings file of a new installation.
func DefaultEnv(l Layout) string {
	return strings.ReplaceAll(`# Settings of the ProtoFlix service. After a change, in an administrator's PowerShell:
#   Restart-Service ProtoFlix
# Every setting: docs/operations/deployment.md

# Where the server listens. All network interfaces by default, as a server at home
# is reached from other devices; the firewall opens it to private networks only.
# Another port needs its own firewall rule. Behind a reverse proxy: 127.0.0.1:8097.
PROTOFLIX_HTTP_ADDR=0.0.0.0:`+DefaultPort+`

# An update migrates the database at startup, after a verified backup.
PROTOFLIX_AUTO_MIGRATE=true

# Keep the database on a local disk, never on a network share. Another folder needs
# the rights of this one: only NT SERVICE\ProtoFlix and the administrators.
PROTOFLIX_DATA_DIR=`+l.DataDir()+`

# Temporary segments of conversions, emptied at each start. A fast disk with room:
#PROTOFLIX_TRANSCODE_DIR=D:\ProtoFlix\transcode

# Reverse proxy: its address.
#PROTOFLIX_TRUSTED_PROXIES=127.0.0.1/32
# From outside the home, a password is accepted over HTTPS only; true accepts plain HTTP too.
#PROTOFLIX_PLAIN_PASSWORD_FROM_OUTSIDE=false
#PROTOFLIX_PUBLIC_URL=https://films.example.org

# DNS servers asked by ProtoFlix instead of the machine's, when the router's do not answer rightly:
#PROTOFLIX_DNS=1.1.1.1,8.8.8.8
`, "\n", "\r\n")
}

// ReadEnv reads a settings file, KEY=VALUE lines. What was read before an error is
// given with it.
func ReadEnv(file string) (map[string]string, error) {
	vals := map[string]string{}
	f, err := os.Open(file)
	if err != nil {
		return vals, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		// Notepad may put a byte order mark at the start.
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			vals[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return vals, sc.Err()
}

// DefaultPort is the server's, as under Linux.
const DefaultPort = "8097"
