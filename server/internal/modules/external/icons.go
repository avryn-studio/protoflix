package external

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
)

// A module's own icons (ADR 0058): the outline of a 24×24 drawing, as SVG path
// data only. No file, no SVG document (one can carry a script): commands and
// numbers, which every client draws itself in its own colour, stroked as the
// built-in icons are. A surface keeps a built-in icon beside its own, for the
// clients that do not draw these yet.

const (
	maxIcons         = 8
	maxIconPaths     = 8
	maxIconPathBytes = 1024
	maxIconBytes     = 4096
)

var (
	iconName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	// iconPath is SVG path data: a move first, then commands and numbers.
	iconPath = regexp.MustCompile(`^[Mm][MmLlHhVvCcSsQqTtAaZz0-9eE.,+\-\s]*$`)
	// iconNumber is one number of path data.
	iconNumber = regexp.MustCompile(`[+-]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][+-]?[0-9]+)?`)
)

// In a box of 24 × 24, no drawing needs more: a number of 1e39 becomes infinity, and thousands of
// them cost every client that draws (audit V1, 5.6).
const (
	maxIconCoordinate = 1000
	maxIconNumbers    = 512
)

func iconNumbersFit(p string) bool {
	nums := iconNumber.FindAllString(p, -1)
	if len(nums) > maxIconNumbers {
		return false
	}
	for _, n := range nums {
		v, err := strconv.ParseFloat(n, 64)
		if err != nil || math.IsInf(v, 0) || math.IsNaN(v) || math.Abs(v) > maxIconCoordinate {
			return false
		}
	}
	return true
}

func (d Definition) validateIcons() error {
	if len(d.Icons) > maxIcons {
		return fmt.Errorf("manifest: %d icons at most", maxIcons)
	}
	for name, paths := range d.Icons {
		if !iconName.MatchString(name) {
			return fmt.Errorf("manifest: bad icon name %q", name)
		}
		if len(paths) == 0 || len(paths) > maxIconPaths {
			return fmt.Errorf("manifest: icon %s: 1 to %d paths", name, maxIconPaths)
		}
		size := 0
		for _, p := range paths {
			if len(p) > maxIconPathBytes || !iconPath.MatchString(p) || !iconNumbersFit(p) {
				return fmt.Errorf("manifest: icon %s: a path is SVG path data, %d bytes at most", name, maxIconPathBytes)
			}
			size += len(p)
		}
		if size > maxIconBytes {
			return fmt.Errorf("manifest: icon %s: %d bytes at most", name, maxIconBytes)
		}
	}
	for _, s := range d.Surfaces {
		if s.CustomIcon != "" && d.Icons[s.CustomIcon] == nil {
			return fmt.Errorf("manifest: surface %s: no icon %q in icons", s.Name, s.CustomIcon)
		}
	}
	return nil
}

// iconPaths is a surface's own drawing, nil when it has none.
func (d Definition) iconPaths(s SurfaceDef) []string {
	if s.CustomIcon == "" {
		return nil
	}
	return append([]string(nil), d.Icons[s.CustomIcon]...)
}
