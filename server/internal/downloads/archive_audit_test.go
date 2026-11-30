package downloads

import (
	"context"
	"math"
	"net/url"
	"testing"
)

// Audit V1, 3.4: sizes an archive declares never wrap around to pass the ratio or the size limit.
func TestDeclaredSizesDoNotWrap(t *testing.T) {
	huge := uint64(1) << 63
	if got := addSizes(addSizes(10, huge), huge); got != math.MaxUint64 {
		t.Fatalf("wrapped to %d", got)
	}
	b := earlyBounds{total: 1 << 20, limit: 1 << 40}
	if err := b.keep(1 << 20); err != nil {
		t.Fatal(err)
	}
	if err := b.keep(huge); err == nil {
		t.Fatal("a huge entry passed")
	}
	if err := b.keep(huge); err == nil {
		t.Fatal("two huge entries passed by wrapping")
	}
}

// Audit V1, 4.4: a magnet keeps its hash, its name and its public trackers; web seeds, exact sources,
// peers and trackers of the home network go before the link reaches a daemon.
func TestMagnetsAreCleanedBeforeTheDaemon(t *testing.T) {
	raw := "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Film&tr=udp://203.0.114.7:1337" +
		"&tr=http://192.168.1.1/announce&tr=http://[::]:8096/x&tr=http://localhost:8080/&tr=ftp://203.0.114.8/" +
		"&ws=http://192.168.1.10/f.mkv&xs=http://10.0.0.2/t.torrent&as=http://10.0.0.3/&x.pe=192.168.1.5:6881"
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := cleanMagnet(context.Background(), u)
	if err != nil {
		t.Fatal(err)
	}
	want := "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Film&tr=udp%3A%2F%2F203.0.114.7%3A1337"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
