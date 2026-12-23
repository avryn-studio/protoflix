package httpapi

import (
	"net/http"
	"testing"

	"protoflix/server/internal/books/booktest"
)

// Switched off, nothing is prepared and nothing leaves; the routes say why.
func TestBookTranslationsOff(t *testing.T) {
	e := newBookEnv(t, map[string][]byte{"sea.epub": booktest.EPUB{Title: "The Sea"}.Build()})
	b := e.books()["The Sea"]
	var v struct {
		Setup struct{ Ready bool }
		Items []any
	}
	e.get("/books/"+b.ID+"/translations", &v)
	if v.Setup.Ready || v.Items == nil || len(v.Items) != 0 {
		t.Fatalf("%+v", v)
	}
	for body, want := range map[string]int{
		`{"file_id":"` + b.Files[0].ID + `","language":"fre"}`: http.StatusConflict,
		`{"file_id":"` + b.Files[0].ID + `","language":"xx"}`:  http.StatusUnprocessableEntity,
		`{"file_id":"nothing","language":"fre"}`:               http.StatusBadRequest,
	} {
		if w := e.do("POST", "/books/"+b.ID+"/translations", body, nil); w.Code != want {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	for _, c := range [][2]string{{"POST", "/start"}, {"POST", "/stop"}, {"DELETE", ""}} {
		if w := e.do(c[0], "/books/"+b.ID+"/translations/"+b.Files[0].ID+c[1], `{"destination":"x"}`, nil); w.Code != http.StatusNotFound {
			t.Errorf("%v: %d %s", c, w.Code, w.Body)
		}
	}
	e.auth = ""
	if w := e.do("GET", "/books/"+b.ID+"/translations", "", nil); w.Code != http.StatusUnauthorized {
		t.Error(w.Code)
	}
}
