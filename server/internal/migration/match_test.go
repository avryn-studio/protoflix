package migration

import (
	"testing"

	"protoflix/server/internal/platform/id"
)

func TestApplyMapLongestPrefixAndSlashes(t *testing.T) {
	m := []PathMap{{From: "/media", To: "/srv/all"}, {From: "/media/films/", To: `D:\Films`}}
	for in, want := range map[string]string{
		"/media/films/Alien/Alien.mkv": "D:/Films/Alien/Alien.mkv",
		"/media/series/Dark/e1.mkv":    "/srv/all/series/Dark/e1.mkv",
		"/media/filmsX/a.mkv":          "/srv/all/filmsX/a.mkv", // a prefix is a whole folder
		`C:\Jellyfin\Films\a.mkv`:      "C:/Jellyfin/Films/a.mkv",
		"/elsewhere/a.mkv":             "/elsewhere/a.mkv",
	} {
		if got := applyMap(m, in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestRootOfPicksTheDeepestFolder(t *testing.T) {
	a, b := id.New(), id.New()
	roots := []Root{{SourceID: a, Path: "/srv"}, {SourceID: b, Path: `/srv/films`}}
	r, rel, ok := rootOf(roots, "/srv/films/Alien/Alien.mkv")
	if !ok || r.SourceID != b || rel != "Alien/Alien.mkv" {
		t.Fatalf("%v %q %v", r, rel, ok)
	}
	if _, _, ok := rootOf(roots, "/srvx/a.mkv"); ok {
		t.Fatal("a sibling folder matched")
	}
	if !hasRootUnder(roots, "/") || hasRootUnder(roots, "/srv/films") {
		t.Fatal("hasRootUnder")
	}
}

func TestNoProposalWhenTwoFoldersHaveTheName(t *testing.T) {
	roots := []Root{{SourceID: id.New(), Path: "/a/films"}, {SourceID: id.New(), Path: "/b/films"}}
	got := effectiveMap(nil, []Library{{Paths: []string{"/media/films"}}}, roots)
	if len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}
