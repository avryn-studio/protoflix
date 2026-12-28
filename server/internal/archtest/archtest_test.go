// Package archtest checks the dependency rules of docs/architecture/domains.md
// on the real import graph (go list). A rule broken here is a design
// change: update the document and this test together, deliberately.
package archtest

import (
	"bytes"
	"encoding/json"
	"io"
	"os/exec"
	"path"
	"strings"
	"testing"
)

const module = "protoflix/server/"

type pkg struct {
	ImportPath string
	Imports    []string // non-test imports only
}

func loadPackages(t *testing.T) []pkg {
	t.Helper()
	out, err := exec.Command("go", "list", "-json", module+"...").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	var pkgs []pkg
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p pkg
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		pkgs = append(pkgs, p)
	}
	if len(pkgs) < 10 {
		t.Fatalf("only %d packages listed", len(pkgs))
	}
	return pkgs
}

func rel(p string) string { return strings.TrimPrefix(p, module) }

func under(p, prefix string) bool { return p == prefix || strings.HasPrefix(p, prefix+"/") }

// allowedExec lists the packages allowed to import os/exec. Running
// processes is reserved to the media engines (docs/security/transcoder-hardening.md).
var allowedExec = map[string]string{
	"internal/livetv":                "FFmpeg HLS hub for live TV (ADR 0021)",
	"internal/blueprint/review":      "a review's trials in a child of the same program, its memory and time capped (ADR 0038)",
	"internal/platform/mediaexec":    "rewrites the engines' commands to go through the confined launcher (ADR 0028)",
	"internal/updates":               "the root installer of signed releases: systemctl, apt-get, install.sh (ADR 0027)",
	"internal/platform/config":       "exec.LookPath only, to locate ffmpeg; never runs it",
	"internal/mediaanalysis/ffprobe": "ffprobe, input passed as a descriptor (transcoder-hardening.md)",
	"internal/modules/sandbox":       "the confined launcher of external modules (ADR 0024)",
	"cmd/protoflix-setup":            "the Windows setup program: asks PowerShell about the network, has the desktop open the page (ADR 0075)",
	"internal/platform/winapp":       "netsh, by its full path: the firewall rules of the Windows installation (ADR 0075)",
	"internal/transcoding/ffmpeg":    "ffmpeg for library files, typed spec, input passed as a descriptor (transcoder-hardening.md)",
}

// persistence lists the packages allowed to import the database layer. The
// site's service (pfclub: club and submissions, ADR 0045) is a program apart from
// the media server, with its own small database: it is not split into adapters.
func persistence(p string) bool {
	return p == "internal/app" || p == "cmd/protoflix" || p == "internal/jobs" ||
		under(p, "internal/sqlitedb") || path.Base(p) == "sqlstore" ||
		p == "internal/club" || p == "internal/submissions"
}

func TestDependencyRules(t *testing.T) {
	for _, p := range loadPackages(t) {
		me := rel(p.ImportPath)
		if under(me, "internal/archtest") {
			continue
		}
		base := path.Base(me)
		if base == "util" || base == "utils" || base == "common" || base == "helpers" {
			t.Errorf("%s: catch-all package names are forbidden (domains.md)", me)
		}
		for _, imp := range p.Imports {
			dep := rel(imp)
			switch {
			case under(dep, "internal/transport") && !under(me, "internal/transport") && me != "internal/app":
				t.Errorf("%s imports %s: only the composition root may depend on the transport", me, dep)
			case under(dep, "internal/sqlitedb") && !persistence(me):
				t.Errorf("%s imports %s: domains reach the database through their Store adapter (*/sqlstore)", me, dep)
			case imp == "database/sql" && !persistence(me):
				t.Errorf("%s imports database/sql: persistence belongs to adapters", me)
			case imp == "os/exec" && allowedExec[me] == "":
				t.Errorf("%s imports os/exec: only the media engines may start processes", me)
			case under(me, "internal/platform") && strings.HasPrefix(dep, "internal/") && !under(dep, "internal/platform"):
				t.Errorf("%s imports %s: platform packages depend on nothing above them", me, dep)
			case (under(me, "internal/identity") && !strings.HasSuffix(me, "/sqlstore") || me == "internal/events" || me == "internal/jobs") &&
				(imp == "net/http" || strings.HasPrefix(imp, "net/http/")):
				t.Errorf("%s imports %s: domain and queue logic stay transport-free", me, imp)
			}
		}
	}
}

// TestRulesAreEffective guards against a rule silently matching nothing
// (e.g. after a rename): each allowed exception must still exist.
func TestRulesAreEffective(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range loadPackages(t) {
		seen[rel(p.ImportPath)] = true
	}
	for p, why := range allowedExec {
		if !seen[p] {
			t.Errorf("os/exec exception for %s (%s) names a package that no longer exists", p, why)
		}
	}
	for _, must := range []string{"internal/identity", "internal/jobs", "internal/sqlitedb", "internal/transport/httpapi"} {
		if !seen[must] {
			t.Errorf("expected package %s not found: update the rules", must)
		}
	}
}
