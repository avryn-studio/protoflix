package tmdb

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"protoflix/server/internal/metadata"
)

func TestVideos(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+"?"+r.URL.Query().Get("language"))
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("language") == "fr-FR" {
			w.Write([]byte(`{"results":[
				{"iso_639_1":"fr","name":"Teaser officiel","key":"frTeaser01","site":"YouTube","type":"Teaser","official":true},
				{"iso_639_1":"fr","name":"Par un fan","key":"frFan00001","site":"YouTube","type":"Trailer","official":false},
				{"iso_639_1":"fr","name":"BA officielle","key":"frTrailer1","site":"YouTube","type":"Trailer","official":true},
				{"iso_639_1":"fr","name":"Ailleurs","key":"vimeo12345","site":"Vimeo","type":"Trailer","official":true},
				{"iso_639_1":"fr","name":"Coulisses","key":"frBehind01","site":"YouTube","type":"Behind the Scenes","official":true}]}`))
			return
		}
		w.Write([]byte(`{"results":[{"iso_639_1":"en","name":"Official trailer","key":"enTrailer1","site":"YouTube","type":"Trailer","official":true}]}`))
	}))
	defer srv.Close()
	got, err := clientOf(t, srv).Videos(context.Background(), metadata.Series, "42")
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, v := range got {
		keys = append(keys, v.Key)
	}
	want := []string{"frTrailer1", "frTeaser01", "frFan00001", "enTrailer1"}
	if len(keys) != len(want) {
		t.Fatalf("%v", keys)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("%v", keys)
		}
	}
	if got[1].Kind != "teaser" || got[3].Language != "en" || !got[0].Official || got[2].Official {
		t.Errorf("%+v", got)
	}
	if len(asked) != 2 || asked[0] != "/3/tv/42/videos?fr-FR" || asked[1] != "/3/tv/42/videos?en-US" {
		t.Errorf("asked %v", asked)
	}
}

func TestVideosPassOnFailures(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }))
	defer srv.Close()
	if _, err := clientOf(t, srv).Videos(context.Background(), metadata.Movie, "42"); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("%v", err)
	}
}
