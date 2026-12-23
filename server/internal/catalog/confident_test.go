package catalog

import (
	"testing"

	"protoflix/server/internal/metadata"
)

func TestWhenOneCandidateNeedsNoOneToChooseIt(t *testing.T) {
	for name, c := range map[string]struct {
		title string
		year  int
		cands []metadata.Candidate
		want  string // "": an administrator chooses
	}{
		"alone": {"Dune", 2021, []metadata.Candidate{{ID: "1", Title: "Dune", Year: 2021}}, "1"},
		"homonym by far the best known": {"Dark", 0, []metadata.Candidate{
			{ID: "new", Title: "The Dark", Year: 2026, Popularity: 2}, {ID: "known", Title: "Dark", Year: 2017, Popularity: 90}}, "known"},
		"homonyms just as known": {"Les Revenants", 0, []metadata.Candidate{
			{ID: "a", Title: "Les Revenants", Year: 2012, Popularity: 30}, {ID: "b", Title: "Les Revenants", Year: 2015, Popularity: 25}}, ""},
		"the year settles": {"Dune", 1984, []metadata.Candidate{
			{ID: "new", Title: "Dune", Year: 2021, Popularity: 200}, {ID: "old", Title: "Dune", Year: 1984, Popularity: 20}}, "old"},
		"exact against partial": {"Marvels Agents of S.H.I.E.L.D", 0, []metadata.Candidate{
			{ID: "show", Title: "Marvel : Les Agents du S.H.I.E.L.D.", OriginalTitle: "Marvel's Agents of S.H.I.E.L.D.", Year: 2013},
			{ID: "web", Title: "Marvel's Agents of S.H.I.E.L.D.: Vendetta", Year: 2016}}, "show"},
		"a suffix of country": {"The Office (US)", 0, []metadata.Candidate{
			{ID: "us", Title: "The Office", Year: 2005, Popularity: 300}, {ID: "uk", Title: "The Office", Year: 2001, Popularity: 40}}, "us"},
		"a sign in the name": {"Alien 3", 1992, []metadata.Candidate{{ID: "3", Title: "Alien³", Year: 1992}}, "3"},
		"nothing close":      {"Solaris", 0, []metadata.Candidate{{ID: "1", Title: "Solar Opposites", Year: 2020, Popularity: 99}}, ""},
		// What TMDB answers for "Surveillant" (series), its punctuation and all.
		"a sign after the name": {"Surveillant", 0, []metadata.Candidate{
			{ID: "299255", Title: "Surveillant !", Year: 2026, Popularity: 3},
			{ID: "65824", Title: "Meurtres sous surveillance", OriginalTitle: "See No Evil", Year: 2015, Popularity: 20},
			{ID: "x", Title: "Surveillance Oz", Year: 2012, Popularity: 2}}, "299255"},
	} {
		cands, scores := Rank(c.title, c.year, c.cands)
		got := ""
		if confident(c.title, cands, scores) {
			got = cands[0].ID
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q (%v)", name, got, c.want, scores)
		}
	}
}

// "La Quatrieme Dimension (1983)" is "La Quatrième Dimension, le film" at the
// provider; a work of exactly the file's name keeps the first place.
func TestLeFilmAsideIsTheSameName(t *testing.T) {
	film := metadata.Candidate{ID: "15301", Title: "La Quatrième Dimension, le film", OriginalTitle: "Twilight Zone: The Movie", Year: 1983}
	for _, name := range []string{"La Quatrieme Dimension", "Twilight Zone"} {
		if c, ok := Best(name, 1983, []metadata.Candidate{{ID: "1", Title: "La Quatrième Porte", Year: 1983}, film}); !ok || c.ID != film.ID {
			t.Errorf("%s: %+v, %v", name, c, ok)
		}
	}
	exact := metadata.Candidate{ID: "2", Title: "La Quatrième Dimension", Year: 1983}
	if c, ok := Best("La Quatrieme Dimension", 1983, []metadata.Candidate{film, exact}); !ok || c.ID != exact.ID {
		t.Errorf("the exact name: %+v, %v", c, ok)
	}
	if similarity("Le Film", "The Movie") == filmAside {
		t.Error("a title that is only « le film » was emptied")
	}
}
