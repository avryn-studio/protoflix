package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A warning or an error written where a request's or a job's context is at
// hand must carry it (WarnContext, ErrorContext): the line then has the
// correlation_id the user was shown, the account and the job (ADR 0053,
// docs/operations/observability.md). This test finds the ones that do not.
func TestLogLinesKeepTheirContext(t *testing.T) {
	var bad []string
	for _, root := range []string{"..", filepath.Join("..", "..", "cmd")} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == "testdata" || d.Name() == "dbgen") {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			bad = append(bad, contextlessLogs(t, p)...)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, b := range bad {
		t.Errorf("%s: use WarnContext/ErrorContext with the context at hand", b)
	}
}

func contextlessLogs(t *testing.T, path string) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	var out []string
	var stack []bool // whether each enclosing function has a context at hand
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			stack = append(stack, hasContext(x.Type))
			if x.Body != nil {
				ast.Inspect(x.Body, visit)
			}
			stack = stack[:len(stack)-1]
			return false
		case *ast.FuncLit:
			stack = append(stack, hasContext(x.Type) || len(stack) > 0 && stack[len(stack)-1])
			ast.Inspect(x.Body, visit)
			stack = stack[:len(stack)-1]
			return false
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Warn" && sel.Sel.Name != "Error") || len(x.Args) == 0 || !isLogger(sel.X) {
				return true
			}
			if lit, ok := x.Args[0].(*ast.BasicLit); !ok || lit.Kind != token.STRING {
				return true
			}
			if len(stack) > 0 && stack[len(stack)-1] {
				out = append(out, fset.Position(sel.Sel.Pos()).String())
			}
		}
		return true
	}
	for _, d := range f.Decls {
		ast.Inspect(d, visit)
	}
	return out
}

// hasContext: a parameter of type context.Context, or an *http.Request.
func hasContext(ft *ast.FuncType) bool {
	if ft == nil || ft.Params == nil {
		return false
	}
	for _, f := range ft.Params.List {
		if len(f.Names) == 0 || f.Names[0].Name == "_" {
			continue
		}
		switch typeName(f.Type) {
		case "context.Context", "*http.Request":
			return true
		}
	}
	return false
}

func typeName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.SelectorExpr:
		if id, ok := x.X.(*ast.Ident); ok {
			return id.Name + "." + x.Sel.Name
		}
	case *ast.StarExpr:
		return "*" + typeName(x.X)
	}
	return ""
}

// isLogger: the receiver is named like a logger (log, logger, o.Logger, s.log).
func isLogger(e ast.Expr) bool {
	var name string
	switch x := e.(type) {
	case *ast.Ident:
		name = x.Name
	case *ast.SelectorExpr:
		name = x.Sel.Name
	default:
		return false
	}
	n := strings.ToLower(name)
	return n == "log" || n == "logger" || strings.HasSuffix(n, "log") || strings.HasSuffix(n, "logger")
}

// The check itself: it finds a contextless warning where a context is at
// hand, and leaves alone what has none or already passes it.
func TestContextlessLogsAreFound(t *testing.T) {
	src := `package x
import ("context"; "net/http"; "log/slog")
func a(ctx context.Context, log *slog.Logger) { log.Warn("bad") }
func b(ctx context.Context, log *slog.Logger) { log.WarnContext(ctx, "good") }
func c(log *slog.Logger) { log.Error("no context at hand") }
func d(w http.ResponseWriter, r *http.Request, s struct{ log *slog.Logger }) { go func() { s.log.Error("bad in a closure") }() }
`
	p := filepath.Join(t.TempDir(), "x.go")
	if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	got := contextlessLogs(t, p)
	if len(got) != 2 || !strings.Contains(got[0], ":3:") || !strings.Contains(got[1], ":6:") {
		t.Fatalf("found %v", got)
	}
}
