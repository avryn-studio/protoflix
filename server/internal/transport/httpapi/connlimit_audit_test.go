package httpapi

import (
	"io"
	"net"
	"net/netip"
	"testing"
	"time"
)

// One address cannot hold more than its share of connections, nor all of them the whole
// server's; a trusted proxy is not counted as one address (audit V1, 2.9).
func TestConnectionsAreCapped(t *testing.T) {
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := LimitListener(inner, 3, 2, nil)
	defer l.Close()
	accepted := make(chan net.Conn, 10)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			accepted <- c
		}
	}()
	dial := func() net.Conn {
		c, err := net.Dial("tcp", inner.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	a, b, third := dial(), dial(), dial()
	defer a.Close()
	defer b.Close()
	first := <-accepted
	if _, ok := first.(io.ReaderFrom); !ok {
		t.Fatal("a capped connection lost ReadFrom, and with it sendfile")
	}
	<-accepted
	// The third from the same address is closed by the server.
	_ = third.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := third.Read(make([]byte, 1)); err == nil {
		t.Fatal("a third connection from one address was kept")
	}
	// Closing one frees its place.
	first.Close()
	d := dial()
	defer d.Close()
	select {
	case c := <-accepted:
		c.Close()
	case <-time.After(2 * time.Second):
		t.Fatal("a freed place was not given again")
	}
}

func TestProxyIsNotOneAddress(t *testing.T) {
	l := &limitListener{max: 10, perAddr: 1, exempt: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}, by: map[netip.Addr]int{}}
	k, counted := l.key(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1})
	for i := 0; i < 5; i++ {
		if !l.take(k, counted) {
			t.Fatal("connections through the proxy were capped per address")
		}
	}
	k6, _ := l.key(&net.TCPAddr{IP: net.ParseIP("2001:db8:1:2:3:4:5:6"), Port: 1})
	k6b, _ := l.key(&net.TCPAddr{IP: net.ParseIP("2001:db8:1:2:ffff::1"), Port: 1})
	if k6 != k6b {
		t.Fatal("two addresses of one /64 count apart")
	}
}
