package httpapi

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The inventory of the server's routes and who may call them (audit V1, 1.16 and 2.9).
// A new route, or a route whose access changes, fails this test until
// testdata/routes.txt is regenerated (PROTOFLIX_ROUTES_UPDATE=1) and the diff reviewed:
//
//	public   no session asked (sign-in, setup, links, health…: each one is checked by hand)
//	account  a signed-in account; the handler checks what it may see
//	lent     as account; a TV may also call it as the person who sent it a title, for that title only (lent, ADR 0044)
//	limited  a signed-in account, and a right checked before the handler (a.allowed…)
//	admin    an administrator only
//	peer     a linked server, each request signed (federation)
func TestRouteInventory(t *testing.T) {
	got := routeInventory(t)
	path := filepath.Join("testdata", "routes.txt")
	if os.Getenv("PROTOFLIX_ROUTES_UPDATE") == "1" {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (PROTOFLIX_ROUTES_UPDATE=1 writes it)", err)
	}
	if string(want) == got {
		return
	}
	wl, gl := lines(string(want)), lines(got)
	for l := range gl {
		if !wl[l] {
			t.Errorf("new or changed: %s", l)
		}
	}
	for l := range wl {
		if !gl[l] {
			t.Errorf("gone or changed: %s", l)
		}
	}
	t.Log("review the access of each line, then PROTOFLIX_ROUTES_UPDATE=1 go test -run TestRouteInventory")
}

func lines(s string) map[string]bool {
	m := map[string]bool{}
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		m[l] = true
	}
	return m
}

var adminRe = regexp.MustCompile(`(?i)\badmin\w*\(|\.admin\w*\(|adminOnly`)

func routeInventory(t *testing.T) string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var out []string
	seen := map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "HandleFunc" && sel.Sel.Name != "Handle") {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "mux" {
				return true
			}
			var pattern string
			if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				pattern, _ = strconv.Unquote(lit.Value)
			} else { // a constant: listed by its name
				var b bytes.Buffer
				_ = printer.Fprint(&b, fset, call.Args[0])
				pattern = b.String()
			}
			var b bytes.Buffer
			_ = printer.Fprint(&b, fset, call.Args[1])
			src := b.String()
			level := "public"
			switch {
			case strings.Contains(src, "PeerHandler()"):
				level = "peer" // linked servers, each request signed by its key
			case adminRe.MatchString(src):
				level = "admin"
			case strings.Contains(src, "a.lent("):
				level = "lent"
			case strings.Contains(src, "authed("):
				level = "account"
				if strings.Contains(src, ".allowed(") {
					level = "limited"
				}
			}
			if prev, dup := seen[pattern]; dup {
				t.Errorf("%s registered twice (%s)", pattern, prev)
			}
			seen[pattern] = f
			out = append(out, level+"\t"+pattern)
			return true
		})
	}
	sort.Slice(out, func(i, j int) bool {
		pi, pj := strings.SplitN(out[i], "\t", 2)[1], strings.SplitN(out[j], "\t", 2)[1]
		return pi < pj
	})
	return strings.Join(out, "\n") + "\n"
}
