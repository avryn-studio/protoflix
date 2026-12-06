package httpapi

import (
	"io"
	"net"
	"net/netip"
	"sync"
)

// Connection caps (audit V1, 2.9). The server has no global write deadline, since media
// responses last as long as a film. Without a cap, a single address could hold every file
// descriptor of a small home server with idle or slow connections.
const (
	// MaxConns bounds the open connections of the whole server.
	MaxConns = 4096
	// MaxConnsPerAddr bounds those of one address (an IPv6 /64). It does not apply to
	// a trusted proxy, through which everyone arrives.
	MaxConnsPerAddr = 256
)

// LimitListener turns away, at once, connections past max in all or past perAddr from one
// address. A refused connection is closed without a word: blocking in Accept instead
// would let the flood hold the queue and starve everyone else.
func LimitListener(l net.Listener, max, perAddr int, exempt []netip.Prefix) net.Listener {
	return &limitListener{Listener: l, max: max, perAddr: perAddr, exempt: exempt, by: map[netip.Addr]int{}}
}

type limitListener struct {
	net.Listener
	max, perAddr int
	exempt       []netip.Prefix

	mu    sync.Mutex
	total int
	by    map[netip.Addr]int
}

func (l *limitListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		key, counted := l.key(c.RemoteAddr())
		if !l.take(key, counted) {
			c.Close()
			continue
		}
		return &limitConn{Conn: c, l: l, key: key, counted: counted}, nil
	}
}

// key is the address a connection counts against: the address itself, an IPv6 /64, or
// nothing for a trusted proxy.
func (l *limitListener) key(a net.Addr) (netip.Addr, bool) {
	ap, err := netip.ParseAddrPort(a.String())
	if err != nil {
		return netip.Addr{}, false
	}
	ip := ap.Addr().Unmap()
	for _, p := range l.exempt {
		if p.Contains(ip) {
			return netip.Addr{}, false
		}
	}
	if ip.Is6() {
		p, _ := ip.Prefix(64)
		ip = p.Addr()
	}
	return ip, true
}

func (l *limitListener) take(key netip.Addr, counted bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.total >= l.max || (counted && l.by[key] >= l.perAddr) {
		return false
	}
	l.total++
	if counted {
		l.by[key]++
	}
	return true
}

func (l *limitListener) give(key netip.Addr, counted bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.total--
	if counted {
		if l.by[key]--; l.by[key] <= 0 {
			delete(l.by, key)
		}
	}
}

type limitConn struct {
	net.Conn
	l       *limitListener
	key     netip.Addr
	counted bool
	once    sync.Once
}

func (c *limitConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() { c.l.give(c.key, c.counted) })
	return err
}

// ReadFrom keeps the kernel's sendfile for file responses: net/http uses it only when the
// connection itself is an io.ReaderFrom, as a *net.TCPConn is.
func (c *limitConn) ReadFrom(r io.Reader) (int64, error) {
	if rf, ok := c.Conn.(io.ReaderFrom); ok {
		return rf.ReadFrom(r)
	}
	return io.Copy(struct{ io.Writer }{c.Conn}, r)
}
