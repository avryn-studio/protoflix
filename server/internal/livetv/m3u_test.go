package livetv

import (
	"net"
	"strings"
	"testing"
)

const sampleM3U = `#EXTM3U url-tvg="https://example.org/guide.xml.gz,https://other.example/g.xml"
#EXTINF:-1 tvg-id="France24.fr" tvg-logo="https://example.org/f24.png" group-title="Info, monde",France 24
https://stream.example.org/france24/master.m3u8
#EXTINF:-1 tvg-chno="7" tvg-name="Arte",
#EXTGRP:Culture
http://stream.example.org/arte.m3u8
#EXTINF:-1,Fichier local
file:///etc/passwd
#EXTINF:-1 tvg-logo="javascript:alert(1)",UDP
udp://239.0.0.1:1234
#EXTVLCOPT:http-user-agent=x
#EXTINF:-1,Sans URL
https://ok.example/c.m3u8
`

func TestParseM3U(t *testing.T) {
	pl, err := ParseM3U(strings.NewReader("\ufeff" + sampleM3U))
	if err != nil {
		t.Fatal(err)
	}
	if pl.GuideURL != "https://example.org/guide.xml.gz" {
		t.Fatalf("guide = %q", pl.GuideURL)
	}
	if len(pl.Entries) != 3 || pl.Skipped != 2 {
		t.Fatalf("entries = %+v, skipped %d", pl.Entries, pl.Skipped)
	}
	f24 := pl.Entries[0]
	if f24.Name != "France 24" || f24.GuideID != "France24.fr" || f24.Group != "Info, monde" || f24.Logo == "" {
		t.Fatalf("france 24 = %+v", f24)
	}
	arte := pl.Entries[1]
	if arte.Name != "Arte" || arte.Number != 7 || arte.Group != "Culture" {
		t.Fatalf("arte = %+v", arte)
	}
}

func TestPublicOnly(t *testing.T) {
	for addr, want := range map[string]bool{
		"8.8.8.8": true, "192.168.1.1": false, "10.0.0.1": false, "127.0.0.1": false,
		"169.254.1.1": false, "100.64.0.1": false, "::1": false, "fd00::1": false, "2606:4700::1": true,
	} {
		if got := publicOnly(net.ParseIP(addr)); got != want {
			t.Errorf("%s: %v, want %v", addr, got, want)
		}
	}
}
