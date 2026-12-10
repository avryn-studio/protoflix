package m3u

import (
	"strings"
	"testing"
)

// FuzzParse: a playlist comes from any address an administrator, or a module
// made without code, gives. Whatever it holds, Parse returns without
// panicking, and every channel it keeps has a name, an http(s) stream and the
// bounds the stores rely on.
func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"\ufeff#EXTM3U url-tvg=\"https://example.org/guide.xml.gz,https://other.example/g.xml\"\n" +
			"#EXTINF:-1 tvg-id=\"France24.fr\" tvg-logo=\"https://example.org/f24.png\" group-title=\"Info, monde\",France 24\n" +
			"https://stream.example.org/france24/master.m3u8\n" +
			"#EXTINF:-1 tvg-chno=\"7\" tvg-name=\"Arte\",\n#EXTGRP:Culture\nhttp://stream.example.org/arte.m3u8\n" +
			"#EXTINF:-1,Fichier local\nfile:///etc/passwd\n" +
			"#EXTINF:-1 tvg-logo=\"javascript:alert(1)\",UDP\nudp://239.0.0.1:1234\n",
		"#EXTM3U x-tvg-url=\"ftp://x\"\n#EXTINF:-1 channel-number=\"-3\" group-title=\"a\"b\",\"Nom, \"cité\"\nhttps://user:pw@h/s\n",
		"#EXTINF:-1 tvg-chno=\"99999999999999999999\",Énorme\nHTTPS://Exemple.org/%zz\nhttps://seule.example/sans-extinf\n",
		"#EXTINF:\n\n\r\n#EXTINF:-1,\"\nhttp://h/\x00\n",
		"",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		pl, _ := Parse(strings.NewReader(string(data)))
		if pl.GuideURL != "" && !HTTPURL(pl.GuideURL) {
			t.Fatalf("guide %q", pl.GuideURL)
		}
		if len(pl.Entries) > MaxEntries {
			t.Fatalf("%d entries", len(pl.Entries))
		}
		for _, e := range pl.Entries {
			switch {
			case e.Name == "" || len(e.Name) > 128:
				t.Fatalf("name %q", e.Name)
			case len(e.URL) > 2000 || !strings.HasPrefix(strings.ToLower(e.URL), "http"):
				t.Fatalf("stream %.60q", e.URL)
			case e.Logo != "" && !HTTPURL(e.Logo), len(e.Logo) > 1000:
				t.Fatalf("logo %.60q", e.Logo)
			case len(e.Group) > 64, len(e.GuideID) > 128:
				t.Fatalf("group %q, guide id %q", e.Group, e.GuideID)
			case e.Number < 0 || e.Number >= 100000:
				t.Fatalf("number %d", e.Number)
			}
		}
	})
}
