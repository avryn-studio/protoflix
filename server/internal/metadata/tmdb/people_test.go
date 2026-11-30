package tmdb

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"protoflix/server/internal/metadata"
)

// A person's page: the biography in English when French has none, dates as
// they are, a null date left empty.
func TestPersonTakesTheEnglishBiography(t *testing.T) {
	var langs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/3/person/34" {
			http.NotFound(w, r)
			return
		}
		lang := r.URL.Query().Get("language")
		langs = append(langs, lang)
		if lang == "fr-FR" {
			_, _ = w.Write([]byte(`{"biography":"","birthday":"1973-04-01","deathday":null,"place_of_birth":"Santa Cruz, Californie"}`))
			return
		}
		_, _ = w.Write([]byte(`{"biography":"An actor.","birthday":"1973-04-01","deathday":null}`))
	}))
	defer srv.Close()
	p, err := clientOf(t, srv).Person(context.Background(), "34")
	if err != nil {
		t.Fatal(err)
	}
	want := metadata.PersonDetails{Biography: "An actor.", Birthday: "1973-04-01", Birthplace: "Santa Cruz, Californie"}
	if p != want || !slices.Equal(langs, []string{"fr-FR", "en-US"}) {
		t.Fatalf("person: %+v, asked %v", p, langs)
	}
	if _, err := clientOf(t, srv).Person(context.Background(), "../x"); err != metadata.ErrNotFound {
		t.Fatalf("bad id: %v", err)
	}
}

// A saga's films by release date, the one not out yet last.
func TestSagaInReleaseOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":726871,"parts":[
			{"id":3,"title":"Dune : Troisième partie","release_date":"","poster_path":null},
			{"id":2,"title":"Dune : Deuxième partie","release_date":"2024-02-27","poster_path":"/d2.jpg"},
			{"id":1,"title":"Dune","release_date":"2021-09-15","poster_path":"/d1.jpg"},
			{"id":4,"title":"  ","release_date":"2030-01-01"}]}`))
	}))
	defer srv.Close()
	parts, err := clientOf(t, srv).Saga(context.Background(), "726871")
	if err != nil {
		t.Fatal(err)
	}
	want := []metadata.SagaPart{{ID: "1", Title: "Dune", Year: 2021, PosterPath: "/d1.jpg"},
		{ID: "2", Title: "Dune : Deuxième partie", Year: 2024, PosterPath: "/d2.jpg"}, {ID: "3", Title: "Dune : Troisième partie"}}
	if !slices.Equal(parts, want) {
		t.Fatalf("parts: %+v", parts)
	}
}
