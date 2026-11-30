package httpapi

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// The contract (api/openapi.yaml) is the source of truth (ADR 0007). This
// test fails when a route is served without being documented with the same
// method and path, so the code cannot drift from the contract silently.
// (The other direction is not checked: the contract also lists planned
// routes, marked as such.)

var routeRe = regexp.MustCompile(`HandleFunc\("([A-Z]+) (/[^"]*)"`)

// servedRoutes extracts "METHOD /path" from the route registrations of this
// package's source files.
func servedRoutes(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range routeRe.FindAllStringSubmatch(string(b), -1) {
			out[m[1]+" "+m[2]] = f
		}
	}
	if len(out) < 20 {
		t.Fatalf("only %d routes found: the extraction regexp is stale", len(out))
	}
	return out
}

var (
	specPathRe   = regexp.MustCompile(`^  (/\S*):\s*$`)
	specMethodRe = regexp.MustCompile(`^    (get|put|post|patch|delete|head|options):`)
)

// documentedRoutes reads method and path keys from the OpenAPI YAML. It is a
// line scanner, not a YAML parser: it relies on the file's two-space layout,
// which openapi-spec-validator keeps us honest about.
func documentedRoutes(t *testing.T) map[string]bool {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "..", "..", "..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := map[string]bool{}
	current := ""
	inPaths := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "paths:":
			inPaths = true
		case inPaths && len(line) > 0 && line[0] != ' ' && line[0] != '#':
			inPaths = false
		case inPaths:
			if m := specPathRe.FindStringSubmatch(line); m != nil {
				current = m[1]
			} else if m := specMethodRe.FindStringSubmatch(line); m != nil && current != "" {
				out[strings.ToUpper(m[1])+" "+current] = true
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEveryServedRouteIsInTheContract(t *testing.T) {
	documented := documentedRoutes(t)
	var missing []string
	for route, file := range servedRoutes(t) {
		if !documented[route] {
			missing = append(missing, route+"  ("+file+")")
		}
	}
	sort.Strings(missing)
	for _, m := range missing {
		t.Errorf("served but not in api/openapi.yaml: %s", m)
	}
}
