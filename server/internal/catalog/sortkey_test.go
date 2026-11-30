package catalog

import "testing"

func TestSortKey(t *testing.T) {
	for in, want := range map[string]string{
		"The Matrix": "matrix", "Alien": "alien", "Les Misérables": "miserables", "L'Été meurtrier": "ete meurtrier",
		"Amélie": "amelie", "A Bout de souffle": "bout de souffle", "Annie Hall": "annie hall", "The": "the",
	} {
		if got := SortKey(in); got != want {
			t.Errorf("SortKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSimilarityIgnoresSpacesFromApostrophes(t *testing.T) {
	if s := similarity("Le Fabuleux Destin d Amelie Poulain", "Le Fabuleux Destin d'Amélie Poulain"); s != 1 {
		t.Errorf("similarity = %v", s)
	}
	if s := similarity("Dune", "Dune: Part Two"); s >= 1 {
		t.Errorf("different titles equal: %v", s)
	}
}
