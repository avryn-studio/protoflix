package livetv

import (
	"bufio"
	"context"
	"net/netip"
	"strings"
	"testing"
)

func TestLocalBoxInput(t *testing.T) {
	box := func(context.Context) (netip.Addr, bool) { return netip.MustParseAddr("192.168.1.254"), true }
	none := func(context.Context) (netip.Addr, bool) { return netip.Addr{}, false }
	const stream = "rtsp://mafreebox.freebox.fr/fbxtv_pub/stream?namespace=1&service=201&flavour=hd"

	if got, want := localBoxInput(context.Background(), stream, box), "rtsp://192.168.1.254/fbxtv_pub/stream?namespace=1&service=201&flavour=hd"; got != want {
		t.Fatalf("box's name: got %s, want %s", got, want)
	}
	if got := localBoxInput(context.Background(), stream, none); got != stream {
		t.Fatalf("unknown gateway must leave the URL alone: %s", got)
	}
	for _, other := range []string{"rtsp://192.168.1.10/x", "http://mafreebox.freebox.fr/x", "https://example.com/live.m3u8", "rtsp://mafreebox.freebox.fr:8554/x"} {
		if got := localBoxInput(context.Background(), other, box); got != other {
			t.Fatalf("%s was rewritten to %s", other, got)
		}
	}
}

func TestGatewayIn(t *testing.T) {
	// The Pixel's own table, plus a default route of a higher metric and one with no gateway.
	const table = `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
rmnet0	00000000	0100000A	0003	0	0	2048	00000000	0	0	0
wlan0	00000000	FE01A8C0	0003	0	0	1024	00000000	0	0	0
tun0	00000000	00000000	0001	0	0	1	00000000	0	0	0
usb0	002A10AC	00000000	0001	0	0	0	00FFFFFF	0	0	0
`
	got, ok := gatewayIn(bufio.NewScanner(strings.NewReader(table)))
	if !ok || got != netip.MustParseAddr("192.168.1.254") {
		t.Fatalf("got %v, %v", got, ok)
	}
	if _, ok := gatewayIn(bufio.NewScanner(strings.NewReader("Iface\tDestination\n"))); ok {
		t.Fatalf("a table with no default route gave a gateway")
	}
}
