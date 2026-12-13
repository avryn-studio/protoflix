package naming

import "testing"

func TestParseMovie(t *testing.T) {
	for _, c := range []struct {
		rel  string
		want Movie
	}{
		{"Dune (2021)/Dune (2021) - 2160p.mkv", Movie{Title: "Dune", Year: 2021}},
		{"Dune.Part.Two.2024.MULTi.2160p.WEB-DL.x265-GRP.mkv", Movie{Title: "Dune Part Two", Year: 2024}},
		{"1917 (2019).mkv", Movie{Title: "1917", Year: 2019}},
		{"2001.A.Space.Odyssey.1968.1080p.BluRay.mkv", Movie{Title: "2001 A Space Odyssey", Year: 1968}},
		{"Blade Runner (1982) {edition-Final Cut}.mkv", Movie{Title: "Blade Runner", Year: 1982, Edition: "Final Cut"}},
		{"Aliens.1986.Directors.Cut.1080p.mkv", Movie{Title: "Aliens", Year: 1986, Edition: "Director's Cut"}},
		{"Le Seigneur des anneaux (2001)/lotr.version.longue.mkv", Movie{Title: "Le Seigneur des anneaux", Year: 2001, Edition: "Extended"}},
		{"Amélie (2001)/movie.mkv", Movie{Title: "Amélie", Year: 2001}},
		{"Mr. Nobody (2009).mkv", Movie{Title: "Mr. Nobody", Year: 2009}},
		{"Inception.mkv", Movie{Title: "Inception"}},
		{"Collection/The Matrix 1999 [1080p].mkv", Movie{Title: "The Matrix", Year: 1999}},
		{"Films 4K/Tenet.2020.2160p.mkv", Movie{Title: "Tenet", Year: 2020}},
		// Dashes alone separate words.
		{"interstellar-4k-hdr10.mkv", Movie{Title: "interstellar"}},
		{"the-matrix-1999-1080p.mkv", Movie{Title: "the matrix", Year: 1999}},
		{"Spider-Man.2002.mkv", Movie{Title: "Spider-Man", Year: 2002}},
		{"Spider-Man (2002).mkv", Movie{Title: "Spider-Man", Year: 2002}},
	} {
		if got := ParseMovie(c.rel); got != c.want {
			t.Errorf("ParseMovie(%q) = %+v, want %+v", c.rel, got, c.want)
		}
	}
}

func TestParseEpisode(t *testing.T) {
	for _, c := range []struct {
		rel  string
		want Episode
		ok   bool
	}{
		{"The Expanse (2015)/Season 02/The Expanse - S02E03 - Static.mkv",
			Episode{Series: "The Expanse", SeriesYear: 2015, Season: 2, Episode: 3, Title: "Static", SeriesDir: "The Expanse (2015)"}, true},
		{"Kaamelott/Livre 1/Kaamelott.1x03.mkv", Episode{Series: "Kaamelott", Season: 1, Episode: 3, SeriesDir: "Kaamelott"}, true},
		{"Breaking.Bad.S05E14.Ozymandias.1080p.BluRay.x264-GRP.mkv",
			Episode{Series: "Breaking Bad", Season: 5, Episode: 14, Title: "Ozymandias"}, true},
		{"Severance/Saison 1/Severance.S01E01-1080p.mkv", Episode{Series: "Severance", Season: 1, Episode: 1, SeriesDir: "Severance"}, true},
		{"Friends/S01/Friends.S01E01E02.mkv", Episode{Series: "Friends", Season: 1, Episode: 1, EpisodeEnd: 2, SeriesDir: "Friends"}, true},
		{"Severance/Saison 1/Severance S01E01.mkv", Episode{Series: "Severance", Season: 1, Episode: 1, SeriesDir: "Severance"}, true},
		{"Doctor Who (2005)/Specials/Doctor.Who.S00E01.mkv", Episode{Series: "Doctor Who", SeriesYear: 2005, Season: 0, Episode: 1, SeriesDir: "Doctor Who (2005)"}, true},
		{"Séries/random video.mkv", Episode{}, false},
		{"Season 1/Show.Name.S01E02.mkv", Episode{Series: "Show Name", Season: 1, Episode: 2}, true},
		{"Séries/Lupin/Partie 1/Lupin.S01E01.mkv", Episode{Series: "Lupin", Season: 1, Episode: 1, SeriesDir: "Séries/Lupin"}, true},
		{"Séries/Lupin/S01E05.mkv", Episode{Series: "Lupin", Season: 1, Episode: 5, SeriesDir: "Séries/Lupin"}, true},
	} {
		got, ok := ParseEpisode(c.rel)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("ParseEpisode(%q) = %+v, %v; want %+v, %v", c.rel, got, ok, c.want, c.ok)
		}
	}
}

func TestIsExtra(t *testing.T) {
	for rel, want := range map[string]bool{
		"Dune (2021)/Dune-trailer.mkv":         true,
		"Dune (2021)/Trailers/teaser 1.mkv":    true,
		"Dune (2021)/Extras/making of.mkv":     true,
		"Dune (2021)/sample.mkv":               true,
		"Movie.2020.1080p-sample.mkv":          true,
		"Dune (2021)/Dune (2021).mkv":          false,
		"Other People (2016)/Other People.mkv": false,
	} {
		if got := IsExtra(rel); got != want {
			t.Errorf("IsExtra(%q) = %v", rel, got)
		}
	}
}

func TestKey(t *testing.T) {
	for _, pair := range [][2]string{
		{"Amélie", "amelie"}, {"Mr. Robot", "mr robot"}, {"Director's Cut", "directors cut"}, {"  Dune:  Part Two ", "dune part two"},
	} {
		if got := Key(pair[0]); got != pair[1] {
			t.Errorf("Key(%q) = %q, want %q", pair[0], got, pair[1])
		}
	}
}

func TestParsePersonal(t *testing.T) {
	if got := ParsePersonal("2024/Vacances_Bretagne_juillet.mp4"); got.Title != "Vacances Bretagne juillet" {
		t.Errorf("%+v", got)
	}
}

func TestShown(t *testing.T) {
	for in, want := range map[string]string{"interstellar": "Interstellar", "le grand bleu": "Le grand bleu",
		"iPhone stories": "iPhone stories", "The Matrix": "The Matrix", "été 85": "Été 85", "": ""} {
		if got := Shown(in); got != want {
			t.Errorf("Shown(%q) = %q, want %q", in, got, want)
		}
	}
}
