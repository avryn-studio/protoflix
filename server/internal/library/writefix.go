package library

import (
	"errors"
	"os"
	"os/user"
	"strconv"
	"strings"
	"syscall"

	"protoflix/server/internal/platform/fsinfo"
	"protoflix/server/internal/platform/gateway"
	"protoflix/server/internal/storage"
)

// Why the server may not write in a folder it can read.
const (
	WriteReadOnly = "read_only" // mounted read-only for it
	WriteDenied   = "denied"    // belongs to others
)

// WriteCheck says whether downloads could be filed in a folder, and how to open
// it. A library that is only watched does not need it: it never refuses.
type WriteCheck struct {
	Problem string // "", WriteReadOnly or WriteDenied
	// Docker: the fix is on the host, whose path the container does not know.
	Docker  bool
	Account string // the account to give the right to: a name, or a number in a container
	Fix     string // one shell line for the administrator, "" when none can be given
}

func writeCheck(root string, fs fsinfo.Kind) WriteCheck {
	err := storage.Writable(root)
	if err == nil {
		return WriteCheck{}
	}
	w := WriteCheck{Problem: WriteDenied, Docker: gateway.InContainer(), Account: strconv.Itoa(os.Getuid())}
	if errors.Is(err, syscall.EROFS) {
		w.Problem = WriteReadOnly
	} else if !errors.Is(err, os.ErrPermission) {
		return WriteCheck{} // gone meanwhile, or an error the probe tells better
	}
	if w.Docker {
		return w
	}
	if u, err := user.Current(); err == nil && u.Username != "" {
		w.Account = u.Username
	}
	cgroup, _ := os.ReadFile("/proc/self/cgroup")
	w.Fix = writeFix(root, w.Problem, w.Account, serviceUnit(string(cgroup)), fs == fsinfo.Network)
	return w
}

// serviceUnit is unitOf, with what the packaged unit leaves to see: its
// ProtectControlGroups=private hides its name from /proc, but systemd still
// gives it the state folder it asked for.
func serviceUnit(cgroup string) string {
	if unit := unitOf(cgroup); unit != "" {
		return unit
	}
	if os.Getenv("STATE_DIRECTORY") == "" {
		return ""
	}
	const unit = "protoflix.service"
	for _, dir := range []string{"/etc/systemd/system/", "/usr/lib/systemd/system/", "/lib/systemd/system/"} {
		if _, err := os.Stat(dir + unit); err == nil {
			return unit
		}
	}
	return ""
}

// unitOf is the systemd service this process runs in, "" outside of one.
func unitOf(cgroup string) string {
	for _, line := range strings.Split(cgroup, "\n") {
		_, after, ok := strings.Cut(line, "/system.slice/")
		if !ok {
			continue
		}
		unit, _, _ := strings.Cut(after, "/")
		if strings.HasSuffix(unit, ".service") && !strings.ContainsAny(unit, " '\\") {
			return unit
		}
	}
	return ""
}

// writeFix is the line that opens a folder: the right of the account first (an
// ACL: owner and group stay as they are), then the unit, closed by
// ProtectSystem=strict. The system tells the first before the second, so a
// denied folder gets both. The rights of a network share are set on the NAS.
func writeFix(root, problem, account, unit string, network bool) string {
	var steps []string
	if problem == WriteDenied {
		if network {
			return ""
		}
		steps = append(steps, "sudo setfacl -R -m "+shellQuote("u:"+account+":rwX,d:u:"+account+":rwX")+" "+shellQuote(root))
	}
	if unit != "" {
		dir := "/etc/systemd/system/" + unit + ".d"
		value := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%").Replace("-" + root)
		steps = append(steps, "sudo mkdir -p "+dir,
			`printf '[Service]\nReadWritePaths="%s"\n' `+shellQuote(value)+" | sudo tee -a "+dir+"/bibliotheques.conf",
			"sudo systemctl daemon-reload", "sudo systemctl restart "+unit)
	}
	return strings.Join(steps, " && ")
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
