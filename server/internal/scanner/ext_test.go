package scanner

import "testing"

// The formats our FFmpeg reads since 2026-11-30 are indexed; what it cannot read is not.
func TestIndexableFormats(t *testing.T) {
	for name, want := range map[string]bool{
		"Le Film (1999).rmvb":   true,
		"VIDEO_TS/VTS_01_1.VOB": true,
		"Enregistrement TV.wtv": true,
		"Cinématique.bik":       true,
		"Concert/d1t01.shn":     true,
		"Album/03.tak":          true,
		"MiniDisc/piste.aea":    true,
		"Bande originale.dts":   true,
		"Module.xm":             false,
		"Livre audio.aax":       false,
		"Album/01.flac.part":    false,
		"._Le Film (1999).rmvb": false,
	} {
		if got := Indexable(name); got != want {
			t.Errorf("%q: %v, want %v", name, got, want)
		}
	}
}
