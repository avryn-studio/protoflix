package nfo

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestMovieNFO(t *testing.T) {
	const src = "\xef\xbb\xbf" + `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<movie>
  <title>Le Fabuleux Destin d'Amélie Poulain</title>
  <originaltitle>Le Fabuleux Destin d'Amélie Poulain</originaltitle>
  <sorttitle>Fabuleux Destin</sorttitle>
  <year>2001</year>
  <plot>Amélie, une jeune serveuse…</plot>
  <mpaa>FR-Tous publics</mpaa>
  <genre>Comédie</genre>
  <genre>Romance / Comédie</genre>
  <uniqueid type="tmdb" default="true">194</uniqueid>
  <uniqueid type="imdb">tt0211915</uniqueid>
  <uniqueid type="unknown">x</uniqueid>
</movie>`
	in, err := Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	if in.Kind != Movie || in.Title != "Le Fabuleux Destin d'Amélie Poulain" || in.Year != 2001 || in.SortTitle != "Fabuleux Destin" ||
		in.Rating != "FR-Tous publics" || !slices.Equal(in.Genres, []string{"Comédie", "Romance"}) ||
		in.IDs["tmdb"] != "194" || in.IDs["imdb"] != "tt0211915" || len(in.IDs) != 2 {
		t.Fatalf("%+v", in)
	}
}

func TestEpisodeAndShowNFO(t *testing.T) {
	in, err := Parse(strings.NewReader(`<episodedetails><title>Static</title><season>2</season><episode>3</episode>
<aired>2017-02-15</aired><uniqueid type="tvdb">5870000</uniqueid></episodedetails>
<episodedetails><title>Second</title></episodedetails>`))
	if err != nil || in.Kind != Episode || in.Season != 2 || in.Episode != 3 || in.Year != 2017 || in.IDs["tvdb"] != "5870000" {
		t.Fatalf("%+v, %v", in, err)
	}
	in, err = Parse(strings.NewReader(`<tvshow><title>The Expanse</title><premiered>2015-12-14</premiered><tmdbid>63639</tmdbid></tvshow>`))
	if err != nil || in.Kind != TVShow || in.Year != 2015 || in.IDs["tmdb"] != "63639" {
		t.Fatalf("%+v, %v", in, err)
	}
}

func TestLinkOnlyNFO(t *testing.T) {
	in, err := Parse(strings.NewReader("https://www.imdb.com/title/tt0816692/\r\n"))
	if err != nil || in.Kind != Link || in.IDs["imdb"] != "tt0816692" {
		t.Fatalf("%+v, %v", in, err)
	}
	in, err = Parse(strings.NewReader("https://www.themoviedb.org/movie/157336-interstellar"))
	if err != nil || in.IDs["tmdb"] != "157336" {
		t.Fatalf("%+v, %v", in, err)
	}
}

func TestHostileNFO(t *testing.T) {
	if _, err := Parse(strings.NewReader("just some text")); !errors.Is(err, ErrNotNFO) {
		t.Fatalf("err = %v", err)
	}
	// External entities are not resolved; a billion-laughs style DTD is inert.
	in, err := Parse(strings.NewReader(`<!DOCTYPE movie [<!ENTITY x SYSTEM "file:///etc/passwd">]><movie><title>A&x;B</title></movie>`))
	if err == nil && strings.Contains(in.Title, "root") {
		t.Fatalf("entity expanded: %+v", in)
	}
	if _, err := Parse(strings.NewReader("<movie><title>" + strings.Repeat("a", MaxSize) + "</title></movie>")); err == nil {
		t.Fatal("oversized NFO accepted")
	}
	in, _ = Parse(strings.NewReader("<movie><title>" + strings.Repeat("é", 400) + "\x01</title><tmdbid>-3</tmdbid></movie>"))
	if len(in.Title) > 300 || strings.ContainsRune(in.Title, 1) || in.IDs["tmdb"] != "" {
		t.Fatalf("not cleaned: %d bytes, ids %v", len(in.Title), in.IDs)
	}
}
