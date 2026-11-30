package tmdb

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/outbound"
)

func clientOf(t *testing.T, srv *httptest.Server) *Client {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	hc := outbound.New(outbound.Options{Hosts: []string{u.Host}, AllowHTTP: true, AllowPrivate: true})
	return New(Options{Key: key, APIBase: srv.URL + "/3", HTTP: hc, Language: "fr-FR"})
}

func TestDetailsKeepWhoAViewerLooksFor(t *testing.T) {
	var cast []string
	for i := range 25 {
		cast = append(cast, fmt.Sprintf(`{"id":%d,"name":"Acteur %d","character":"Rôle %d","profile_path":"/a%d.jpg"}`, 100+i, i, i, i))
	}
	body := `{"id":1,"title":"Film","belongs_to_collection":{"id":9,"name":"La saga","poster_path":"/p.jpg","backdrop_path":"../hors.jpg"},
		"credits":{"cast":[` + strings.Join(cast, ",") + `],
		"crew":[{"id":1,"name":"Réal","job":"Director","profile_path":"/r.jpg"},{"id":2,"name":"Scénar","job":"Screenplay","profile_path":null},
		        {"id":3,"name":"Monteur","job":"Editor"}]}}`
	var asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Query().Get("append_to_response")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(body))
	}))
	defer srv.Close()
	client := clientOf(t, srv)
	d, err := client.Details(context.Background(), metadata.Movie, "1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(asked, "credits") {
		t.Fatalf("credits not asked: %s", asked)
	}
	roles := map[string]int{}
	for _, x := range d.Credits {
		roles[x.Role]++
	}
	if roles[metadata.RoleDirector] != 1 || roles[metadata.RoleWriter] != 1 || roles[metadata.RoleActor] != maxActors || len(d.Credits) != maxActors+2 {
		t.Fatalf("credits: %v", roles)
	}
	if first := d.Credits[0]; first.Name != "Réal" || first.PhotoPath != "/r.jpg" || first.ID != "1" {
		t.Fatalf("first: %+v", first)
	}
	if a := d.Credits[2]; a.Name != "Acteur 0" || a.Character != "Rôle 0" || a.PhotoPath != "/a0.jpg" {
		t.Fatalf("actor: %+v", a)
	}
	// An image path of another shape never reaches the store.
	if s := d.Collection; s == nil || s.ID != "9" || s.Name != "La saga" || s.PosterPath != "/p.jpg" || s.BackdropPath != "" {
		t.Fatalf("saga: %+v", s)
	}
}

func TestSeriesGetTheirCreators(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":2,"name":"Série","created_by":[{"id":7,"name":"Créatrice","profile_path":"/c.jpg"}],"credits":{"cast":[],"crew":[]}}`))
	}))
	defer srv.Close()
	client := clientOf(t, srv)
	d, err := client.Details(context.Background(), metadata.Series, "2")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Credits) != 1 || d.Credits[0].Role != metadata.RoleCreator || d.Collection != nil {
		t.Fatalf("details: %+v", d)
	}
}

func TestSearchLooksInEnglishWhenTheNameIsNotFound(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lang := r.URL.Query().Get("language")
		asked = append(asked, lang)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Query().Get("query") == "Dune" && lang == "fr-FR":
			w.Write([]byte(`{"results":[{"id":1,"title":"Dune","original_title":"Dune","release_date":"2021-09-15","poster_path":"/a.jpg"}]}`))
		case lang == "fr-FR":
			w.Write([]byte(`{"results":[{"id":2,"title":"Autre chose","original_title":"Something","release_date":"2020-01-01","poster_path":"/b.jpg"},
				{"id":3,"title":"Fiche vide","original_title":"Fiche vide"},
				{"id":4,"title":"La Casa de Papel","original_title":"La casa de papel","release_date":"2017-05-02","poster_path":"/c.jpg"}]}`))
		default:
			w.Write([]byte(`{"results":[{"id":4,"title":"Money Heist","original_title":"La casa de papel","release_date":"2017-05-02"},
				{"id":5,"title":"Only In English","original_title":"Only In English","release_date":"2018-01-01"}]}`))
		}
	}))
	defer srv.Close()
	c := clientOf(t, srv)
	ctx := context.Background()

	// Found under its name: one question.
	got, err := c.Search(ctx, metadata.Series, "Dune", 0)
	if err != nil || len(got) != 1 || len(asked) != 1 {
		t.Fatalf("exact: %+v, %v, asked %v", got, err, asked)
	}
	asked = nil
	got, err = c.Search(ctx, metadata.Series, "Money Heist", 0)
	if err != nil || len(asked) != 2 {
		t.Fatalf("second question: %+v, %v, asked %v", got, err, asked)
	}
	byID := map[string]metadata.Candidate{}
	for _, x := range got {
		byID[x.ID] = x
	}
	if _, ok := byID["3"]; ok {
		t.Fatal("an empty entry was kept")
	}
	if x := byID["4"]; x.Title != "La Casa de Papel" || x.EnglishTitle != "Money Heist" {
		t.Fatalf("merged: %+v", x)
	}
	if x := byID["5"]; x.EnglishTitle != "Only In English" || x.Title == "" {
		t.Fatalf("english only: %+v", x)
	}
}

func TestGenresAndRolesInTheLanguageOfTheCatalogue(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":2,"name":"Série","genres":[{"name":"Action & Adventure"},{"name":"Drame"}],
			"credits":{"cast":[{"id":1,"name":"A","character":"Rocket (voice)"},{"id":2,"name":"B","character":"Lui-même (uncredited)"}],"crew":[]}}`))
	}))
	defer srv.Close()
	fr := clientOf(t, srv)
	d, err := fr.Details(context.Background(), metadata.Series, "2")
	if err != nil {
		t.Fatal(err)
	}
	if d.Genres[0] != "Action & Aventure" || d.Genres[1] != "Drame" || d.Credits[0].Character != "Rocket (voix)" || d.Credits[1].Character != "Lui-même (non crédité)" {
		t.Fatalf("fr: %+v, %+v", d.Genres, d.Credits)
	}
	en := New(Options{Key: key, APIBase: srv.URL + "/3", HTTP: fr.http, Language: "en-US"})
	if d, err = en.Details(context.Background(), metadata.Series, "2"); err != nil || d.Genres[0] != "Action & Adventure" || d.Credits[0].Character != "Rocket (voice)" {
		t.Fatalf("en: %+v, %v", d, err)
	}
}
