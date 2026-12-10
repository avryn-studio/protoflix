package httpapi

import (
	"strings"
	"testing"
)

// The web page loads no image from any https host, only from the server and YouTube Music's
// image hosts (audit V1, 8.5).
func TestImagesComeFromKnownHosts(t *testing.T) {
	for _, d := range strings.Split(webCSP, ";") {
		f := strings.Fields(d)
		if len(f) == 0 || f[0] != "img-src" {
			continue
		}
		for _, src := range f[1:] {
			if src == "https:" || src == "http:" || src == "*" {
				t.Fatalf("img-src allows %q", src)
			}
		}
		return
	}
	t.Fatal("no img-src")
}
