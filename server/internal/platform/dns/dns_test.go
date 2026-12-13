package dns

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	got, err := Parse("1.1.1.1, 8.8.8.8 [2606:4700:4700::1111]:53,9.9.9.9:5353")
	if err != nil || len(got) != 4 || got[0].String() != "1.1.1.1:53" || got[3].Port() != 5353 {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := Parse("dns.example.org"); err == nil {
		t.Fatal("a name was taken")
	}
	if got, err := Parse(" "); err != nil || got != nil {
		t.Fatalf("empty: %v %v", got, err)
	}
}

// answering starts a DNS server that gives one IPv4 address to every name.
func answering(t *testing.T, ip [4]byte) netip.AddrPort {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			q := buf[:n]
			end := 12
			for q[end] != 0 {
				end += int(q[end]) + 1
			}
			end += 5
			a := append([]byte{}, q[:end]...)
			a[2], a[3] = 0x81, 0x80
			a[6], a[7], a[8], a[9], a[10], a[11] = 0, 0, 0, 0, 0, 0
			if q[end-4] == 0 && q[end-3] == 1 { // A
				a[7] = 1
				a = append(a, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, ip[0], ip[1], ip[2], ip[3])
			}
			_, _ = pc.WriteTo(a, from)
		}
	}()
	return netip.MustParseAddrPort(pc.LocalAddr().String())
}

func TestTheChosenServersAreAsked(t *testing.T) {
	before := net.DefaultResolver
	defer func() { net.DefaultResolver = before }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	Use([]netip.AddrPort{answering(t, [4]byte{127, 0, 0, 1})})
	if !LoopsBack(ctx, "blocked.example.org") {
		t.Error("a diverted name is not seen")
	}
	if LoopsBack(ctx, "127.0.0.1") || LoopsBack(ctx, "nas") {
		t.Error("what is meant to be local is taken for diverted")
	}
	Use([]netip.AddrPort{answering(t, [4]byte{93, 184, 216, 34})})
	got, err := net.DefaultResolver.LookupHost(ctx, "site.example.org")
	if err != nil || len(got) != 1 || got[0] != "93.184.216.34" {
		t.Fatalf("%v %v", got, err)
	}
	if LoopsBack(ctx, "site.example.org") {
		t.Error("a right answer is taken for diverted")
	}
}
