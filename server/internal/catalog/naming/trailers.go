package naming

import (
	"path"
	"strings"
)

var trailerFolders = map[string]bool{"trailers": true, "bandes-annonces": true, "bande-annonce": true}

// TrailerKind says whether an extra presents a work: "trailer", "teaser" or "".
func TrailerKind(rel string) string {
	dir, file := path.Split(rel)
	base := strings.ToLower(strings.TrimSuffix(file, path.Ext(file)))
	switch {
	case strings.HasSuffix(base, "-teaser"):
		return "teaser"
	case strings.HasSuffix(base, "-trailer"), base == "trailer":
		return "trailer"
	}
	for _, seg := range strings.Split(strings.Trim(dir, "/"), "/") {
		if trailerFolders[strings.ToLower(seg)] {
			return "trailer"
		}
	}
	return ""
}

// TrailerStem is the name of the file a trailer goes with: "Dune" for
// "Dune-trailer.mp4", "" when its name does not say.
func TrailerStem(rel string) string {
	file := path.Base(rel)
	base := strings.TrimSuffix(file, path.Ext(file))
	low := strings.ToLower(base)
	for _, s := range []string{"-trailer", "-teaser"} {
		if strings.HasSuffix(low, s) {
			return base[:len(base)-len(s)]
		}
	}
	return ""
}

// TrailerFolder is the folder a trailer belongs to, without its "trailers"
// folder; "" at the top of the source.
func TrailerFolder(rel string) string {
	dir := path.Dir(rel)
	if dir != "." && trailerFolders[strings.ToLower(path.Base(dir))] {
		dir = path.Dir(dir)
	}
	if dir == "." {
		return ""
	}
	return dir
}

// TrailerName is what to call a trailer: the file's own name, unless it only
// repeats the work's, where the type says it all.
func TrailerName(rel string) string {
	file := path.Base(rel)
	base := strings.TrimSuffix(file, path.Ext(file))
	if TrailerStem(rel) != "" || strings.EqualFold(base, "trailer") {
		if TrailerKind(rel) == "teaser" {
			return "Teaser"
		}
		return "Bande-annonce"
	}
	return base
}
