package freebox

import (
	"context"
	"strings"
	"testing"
)

const samplePlaylist = "\ufeff#EXTM3U\n" +
	"#EXTINF:0,2 - France 2 (HD)\n" +
	"rtsp://mafreebox.freebox.fr/fbxtv_pub/stream?namespace=1&service=201&flavour=hd\n" +
	"#EXTINF:0,2 - France 2 (SD)\n" +
	"rtsp://mafreebox.freebox.fr/fbxtv_pub/stream?namespace=1&service=201&flavour=sd\n" +
	"#EXTINF:0,2 - France 2 (bas débit)\n" +
	"rtsp://mafreebox.freebox.fr/fbxtv_pub/stream?namespace=1&service=201&flavour=ld\n" +
	"#EXTINF:0,1 - TF1 (HD)\n" +
	"#EXTVLCOPT:network-caching=1000\n" +
	"rtsp://mafreebox.freebox.fr/fbxtv_pub/stream?namespace=1&service=612&flavour=hd\n" +
	"#EXTINF:0,99 - Ailleurs\n" +
	"rtsp://evil.example.com/stream?service=1\n" +
	"#EXTINF:0,98 - Pas RTSP\n" +
	"http://mafreebox.freebox.fr/x\n" +
	"#EXTINF:0,Sans numéro\n" +
	"rtsp://mafreebox.freebox.fr/fbxtv_pub/stream?service=3\n"

func TestParsePlaylist(t *testing.T) {
	chs, err := ParsePlaylist(strings.NewReader(samplePlaylist), "192.168.1.254")
	if err != nil {
		t.Fatal(err)
	}
	if len(chs) != 2 {
		t.Fatalf("channels = %+v", chs)
	}
	tf1, f2 := chs[0], chs[1]
	if tf1.Number != 1 || tf1.Name != "TF1" || tf1.Service != "612" {
		t.Fatalf("tf1 = %+v", tf1)
	}
	if f2.Number != 2 || f2.Name != "France 2" || len(f2.Variants) != 3 {
		t.Fatalf("france 2 = %+v", f2)
	}
	if f2.Variants[0].Quality != "hd" || f2.Variants[2].Quality != "ld" {
		t.Fatalf("variant order = %+v", f2.Variants)
	}
}

func TestPlaylistOverHTTP(t *testing.T) {
	box := newFakeBox(t)
	host := strings.TrimPrefix(box.srv.URL, "http://")
	box.playlist = "#EXTM3U\n#EXTINF:0,5 - France 5\nrtsp://" + host + "/fbxtv_pub/stream?service=5&flavour=sd\n"
	chs, err := box.client(t).Playlist(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// The fake box listens on 127.0.0.1 with a port: the stream host is the
	// box's own address, so it is accepted.
	if len(chs) != 1 || chs[0].Variants[0].Quality != "sd" {
		t.Fatalf("channels = %+v", chs)
	}
}
