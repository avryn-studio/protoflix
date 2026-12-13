package downloads

import (
	"archive/zip"
	"bytes"
	"net/http"
	"slices"
	"testing"

	"protoflix/server/internal/library"
)

func TestFolderOfAFilmInASet(t *testing.T) {
	const c = "Transformers.COLLECTION.(2007-2017).MULTI.VFF.2160p.BluRay.4KLight.DV.AC3.5.1.x265-QTZ/"
	for rel, want := range map[string]string{
		c + "Transformers.2007.MULTI.VFF.2160p.mkv":                                         "Transformers (2007)",
		c + "Transformers.COLLECTION.(2007-2017)/Transformers.2.La.Revanche.2009.MULTI.mkv": "Transformers 2 La Revanche (2009)",
		c + "Transformers 3 (2011)/T3.mkv":                                                  "Transformers 3 (2011)",
		c + "01 - Transformers.mkv":                                                         "Transformers",
		c + "02 - Transformers 2 La Revanche.mkv":                                           "Transformers 2 La Revanche",
		"Harry.Potter.Integrale.2001-2011/Harry Potter et la Chambre des secrets.mkv":       "Harry Potter et la Chambre des secrets",
		"Retour vers le futur - Trilogie (1985-1990)/1985 - Retour vers le futur.mkv":       "Retour vers le futur (1985)",
		"Trilogie Retour vers le futur (1985)/Retour vers le futur II.mkv":                  "Retour vers le futur II",
		"Saga Ocean/[02] Ocean's Twelve 2004.mkv":                                           "Ocean's Twelve (2004)",
		"Saga Soderbergh/12 Monkeys 1995.mkv":                                               "12 Monkeys (1995)",
		"Kubrick Collection/2001 - L'Odyssée de l'espace (1968).mkv":                        "L'Odyssée de l'espace (1968)",
		"12 - Un film (2014)/12 - Un film.mkv":                                              "12 Un film (2014)",
	} {
		if got := folderFor(t.TempDir(), library.Movies, rel); got != want {
			t.Errorf("%s\n  got %q, want %q", rel, got, want)
		}
	}
}

// A whole collection in one archive: each film in its folder, without a question, the
// bonuses left out.
func TestCollectionArchive(t *testing.T) {
	e, _ := autoEnv(t, true)
	(&ArchivesModule{S: e.s}).Configure(e.ctx, true, nil)
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, n := range []string{"Saga/Alien.1979.mkv", "Saga/02 - Aliens.mkv", "Saga/Bonus/Making of.mkv", "Saga/lisez-moi.txt"} {
		w, err := z.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("movie " + n))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	base := serve(t, func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "application/zip")
		_, _ = rw.Write(buf.Bytes())
	})
	d := e.addAuto(base + "/Alien.Collection.1979-1986.1080p.zip")
	if d.State != Completed {
		t.Fatalf("%+v", d)
	}
	if got := e.library(); !slices.Equal(got, []string{"Alien (1979)/Alien.1979.mkv", "Aliens/02 - Aliens.mkv"}) {
		t.Fatalf("%v", got)
	}
}

func TestBonuses(t *testing.T) {
	b := bonuses([]string{"X/Film.mkv", "X/Bonus/Making of.mkv"})
	if !b("X/Bonus/Making of.mkv") || b("X/Film.mkv") || b("X/Bonus/01.flac") {
		t.Error("bonus beside a film")
	}
	if bonuses([]string{"Film-trailer.mkv"})("Film-trailer.mkv") {
		t.Error("alone, it is what was asked for")
	}
}
