package ffmpeg

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// notFilters: names of filters that the server's code uses for something
// else, by the string they appear in.
var notFilters = map[string]string{
	"noise=drop=lt(pts*tb\\,": "the bitstream filter noise, not the video one",
	"identity":                "an HTTP encoding",
}

// graphName is what a piece of a filter graph starts with: "[a][b]name=…".
var graphName = regexp.MustCompile(`^(?:\[[^\]]*\])*(?:%s)?([a-z][a-z0-9_]*)(?:[=\[@]|$)`)

// filtersIn lists the known filters a string of the code names.
func filtersIn(s string, known map[string]bool) []string {
	var out []string
	for _, piece := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' }) {
		if m := graphName.FindStringSubmatch(piece); m != nil && known[m[1]] {
			out = append(out, m[1])
		}
	}
	return out
}

// TestEngineFilters: every filter the server asks for is in our FFmpeg
// (FF_FILTERS of engine/ffmpeg/components.sh). ebur128 was not, up to 1.4.2,
// and no test could tell: they run on a complete FFmpeg. The packages and the
// image run this test before building (deploy/package/build.sh, Dockerfile).
//
// testdata/filters-9.1.txt holds the names of FFmpeg 9.1's filters
// (libavfilter/allfilters.c) and of ours; add there one that a newer FFmpeg
// brings.
func TestEngineFilters(t *testing.T) {
	names, err := os.ReadFile("testdata/filters-9.1.txt")
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, n := range strings.Fields(string(names)) {
		known[n] = true
	}
	script, err := os.ReadFile("../../../../engine/ffmpeg/components.sh")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)\nFF_FILTERS="([^"]*)"`).FindSubmatch(script)
	if m == nil {
		t.Fatal("no FF_FILTERS in components.sh")
	}
	built := map[string]bool{}
	for _, n := range strings.Fields(strings.ReplaceAll(string(m[1]), "\\", " ")) {
		built[n] = true
		if !known[n] {
			t.Errorf("components.sh: %s is not a filter of testdata/filters-9.1.txt", n)
		}
	}
	asked := map[string]bool{}
	for _, dir := range []string{".", "../../livetv"} { // the packages that write filter graphs
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %v", dir, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			fset := token.NewFileSet()
			tree, err := parser.ParseFile(fset, file, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(tree, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				s, err := strconv.Unquote(lit.Value)
				if err != nil || notFilters[s] != "" {
					return true
				}
				for _, f := range filtersIn(s, known) {
					asked[f] = true
					if !built[f] {
						t.Errorf("%s: the filter %s is not in our FFmpeg: add it to FF_FILTERS (engine/ffmpeg/components.sh)", fset.Position(lit.Pos()), f)
					}
				}
				return true
			})
		}
	}
	// The scan sees each way the code writes a graph.
	for _, f := range []string{"ebur128", "scale_g2d", "aresample", "overlay_cuda", "split", "setpts", "hwdownload", "tonemap_protoflix_vulkan"} {
		if !asked[f] {
			t.Errorf("%s is asked for by the server, and the scan does not see it", f)
		}
	}
	var list []string
	for f := range asked {
		list = append(list, f)
	}
	slices.Sort(list)
	t.Logf("%d filters asked for: %s", len(list), strings.Join(list, " "))
}
