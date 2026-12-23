// Package androidtv drives a whole Android TV or Google TV, every app included, through the remote service these TVs
// carry (the one of the Google TV app on phones). It is paired once, with a code the TV shows; the key made then is
// what the TV knows this server by (ADR 0044, amendment of 2026-12-13).
package androidtv

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	remotePort  = "6466"
	pairingPort = "6467"
	dialWait    = 5 * time.Second
	stepWait    = 10 * time.Second
	// silence: the TV asks "still there?" every 5 s.
	silence = 20 * time.Second
	// lag: how late a TV's word of its field may come after what was typed.
	lag = time.Second
	// wakeWait: a TV just turned on ignores what comes at once.
	wakeWait = 2 * time.Second
)

var (
	// ErrCode: the code typed is not the one on the TV.
	ErrCode = errors.New("androidtv: wrong code")
	// ErrUnpaired: the TV no longer knows this server.
	ErrUnpaired = errors.New("androidtv: not paired")
	// ErrNoField: nothing on the TV takes a text now.
	ErrNoField = errors.New("androidtv: no text field open")
	errClosed  = errors.New("androidtv: connection closed")
	errOtherTV = errors.New("androidtv: another device answers at this address")
)

// Credential is what a pairing leaves: this server's key for one TV, and the TV's certificate. Secret.
type Credential struct {
	Cert []byte `json:"cert"`
	Key  []byte `json:"key"`
	TV   []byte `json:"tv"` // SHA-256 of the TV's certificate
}

func newCredential() (Credential, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return Credential{}, err
	}
	serial, err := rand.Int(rand.Reader, big.NewInt(1<<62))
	if err != nil {
		return Credential{}, err
	}
	t := x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "ProtoFlix"},
		NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(30, 0, 0)}
	cert, err := x509.CreateCertificate(rand.Reader, &t, &t, &key.PublicKey, key)
	if err != nil {
		return Credential{}, err
	}
	return Credential{Cert: cert, Key: x509.MarshalPKCS1PrivateKey(key)}, nil
}

// Encode gives what is to be sealed and kept.
func (c Credential) Encode() ([]byte, error) { return json.Marshal(c) }

// DecodeCredential reads what Encode gave.
func DecodeCredential(b []byte) (c Credential, err error) { return c, json.Unmarshal(b, &c) }

func dial(ctx context.Context, host, port string, c Credential) (*tls.Conn, error) {
	key, err := x509.ParsePKCS1PrivateKey(c.Key)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, dialWait)
	defer cancel()
	d := tls.Dialer{Config: &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{{Certificate: [][]byte{c.Cert}, PrivateKey: key}},
		// The TV signs its own certificate: the code on its screen proves it at the pairing, and that very certificate
		// is asked for ever after.
		InsecureSkipVerify: true, //nolint:gosec // see VerifyConnection
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 0 {
				return errOtherTV
			}
			sum := sha256.Sum256(s.PeerCertificates[0].Raw)
			if len(c.TV) > 0 && subtle.ConstantTimeCompare(sum[:], c.TV) != 1 {
				return errOtherTV
			}
			return nil
		},
	}}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return nil, refused(err)
	}
	return conn.(*tls.Conn), nil
}

// refused tells a TV that rejects this server's certificate from one that does not answer.
func refused(err error) error {
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "remote error" {
		return ErrUnpaired
	}
	return err
}

// Pairing is a pairing under way: the TV shows a code.
type Pairing struct {
	conn *tls.Conn
	r    *bufio.Reader
	cred Credential
}

// outer is the envelope of the pairing messages: version 2, status OK.
func outer(field int, m msg) msg { return msg(nil).num(1, 2).num(2, 200).bytes(field, m) }

// ask sends a step and waits for its answer, the message of field want.
func (p *Pairing) ask(m msg, want int) error {
	_ = p.conn.SetDeadline(time.Now().Add(stepWait))
	if err := writeMsg(p.conn, m); err != nil {
		return err
	}
	f, err := readMsg(p.r)
	if err != nil {
		return err
	}
	if f.nums[2] == 402 {
		return ErrCode
	}
	if f.nums[2] != 200 || !f.has(want) {
		return errWire
	}
	return nil
}

// Pair asks the TV at host to show a code; name is what it says is asking.
func Pair(ctx context.Context, host, name string) (*Pairing, error) {
	cred, err := newCredential()
	if err != nil {
		return nil, err
	}
	conn, err := dial(ctx, host, pairingPort, cred)
	if err != nil {
		return nil, err
	}
	p := &Pairing{conn: conn, r: bufio.NewReader(conn), cred: cred}
	if err := p.begin(name); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

func (p *Pairing) begin(name string) error {
	code := msg(nil).num(1, 3).num(2, 6) // six hexadecimal digits
	for _, step := range []struct {
		m    msg
		want int
	}{
		{outer(10, msg(nil).str(1, "atvremote").str(2, name)), 11},
		{outer(20, msg(nil).bytes(1, code).num(3, 1)), 20},
		{outer(30, msg(nil).bytes(1, code).num(2, 1)), 31},
	} {
		if err := p.ask(step.m, step.want); err != nil {
			return err
		}
	}
	return nil
}

// secret is the proof both sides make from their certificates and the code; its first byte is the code's.
func secret(client, server *rsa.PublicKey, code []byte) ([]byte, error) {
	h := sha256.New()
	for _, k := range []*rsa.PublicKey{client, server} {
		h.Write(k.N.Bytes())
		h.Write(big.NewInt(int64(k.E)).Bytes())
	}
	h.Write(code[1:])
	sum := h.Sum(nil)
	if sum[0] != code[0] {
		return nil, ErrCode
	}
	return sum, nil
}

// Finish gives the code read on the TV.
func (p *Pairing) Finish(code string) (Credential, error) {
	digits, err := hex.DecodeString(strings.TrimSpace(code))
	if err != nil || len(digits) != 3 {
		return Credential{}, ErrCode
	}
	peer := p.conn.ConnectionState().PeerCertificates[0]
	server, ok := peer.PublicKey.(*rsa.PublicKey)
	if !ok {
		return Credential{}, errWire
	}
	own, err := x509.ParseCertificate(p.cred.Cert)
	if err != nil {
		return Credential{}, err
	}
	proof, err := secret(own.PublicKey.(*rsa.PublicKey), server, digits)
	if err != nil {
		return Credential{}, err
	}
	if err := p.ask(outer(40, msg(nil).bytes(1, proof)), 41); err != nil {
		return Credential{}, err
	}
	p.Close()
	sum := sha256.Sum256(peer.Raw)
	p.cred.TV = sum[:]
	return p.cred, nil
}

// Close ends the pairing; the TV stops showing its code.
func (p *Pairing) Close() { _ = p.conn.Close() }

// Keys of a remote, by the name the API gives them, as Android key codes.
var Keys = map[string]int{
	"up": 19, "down": 20, "left": 21, "right": 22, "ok": 23, "back": 4, "home": 3, "menu": 82,
	"power": 26, "play_pause": 85, "enter": 66,
	"volume_up": 24, "volume_down": 25, "mute": 164,
}

const keyDelete = 67

// searches: apps that draw their own keyboard, so have no field to type in, but open a search given as a link. The
// service takes no letter keys (tried on a Google TV, 2026-12-13): digits and Delete pass, letters and Space do not.
var searches = map[string]struct{ name, link string }{
	"com.google.android.youtube.tv": {"YouTube", "https://www.youtube.com/results?search_query="},
}

// Field is where text may go now: a field that waits for it, or the search of an app, by its name.
type Field struct {
	Open   bool
	Search string
}

// features asked of the TV: ping, keys, text, power, volume, links.
const features = 1 | 1<<1 | 1<<2 | 1<<5 | 1<<6 | 1<<9

// Conn is an open link to a paired TV.
type Conn struct {
	conn   *tls.Conn
	ready  chan struct{}
	done   chan struct{}
	onType func(Field)

	mu         sync.Mutex
	started    bool
	on         bool // the TV itself is on
	err        error
	ime, field uint64 // the counters text is sent with
	app        string // the package in front
	typing     bool
	typed      []rune // what this link typed in the field in front
	typedAt    time.Time
}

// Open links to the TV at host. onTyping hears, from another goroutine, where text may go there; what
// the field holds is not kept.
func Open(ctx context.Context, host string, cred Credential, onTyping func(Field)) (*Conn, error) {
	conn, err := dial(ctx, host, remotePort, cred)
	if err != nil {
		return nil, err
	}
	c := start(conn, onTyping)
	if err := c.wait(ctx); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func start(conn *tls.Conn, onTyping func(Field)) *Conn {
	c := &Conn{conn: conn, ready: make(chan struct{}), done: make(chan struct{}), onType: onTyping}
	go c.read()
	return c
}

// wait: the TV says it is ready to take commands.
func (c *Conn) wait(ctx context.Context) error {
	t := time.NewTimer(dialWait)
	defer t.Stop()
	select {
	case <-c.ready:
		return nil
	case <-c.done:
		return c.err
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return errClosed
	}
}

// Done is closed when the link is over.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Close ends the link.
func (c *Conn) Close() { _ = c.conn.Close() }

func (c *Conn) read() {
	r := bufio.NewReader(c.conn)
	var err error
	for err == nil {
		_ = c.conn.SetReadDeadline(time.Now().Add(silence))
		var f fields
		if f, err = readMsg(r); err == nil {
			err = c.heard(f)
		}
	}
	c.err = refused(err)
	_ = c.conn.Close()
	close(c.done)
}

func (c *Conn) heard(f fields) error {
	c.mu.Lock()
	was := c.fieldNowLocked()
	var answer msg
	switch {
	case f.has(1): // remote_configure
		info := msg(nil).num(3, 1).str(4, "1").str(5, "protoflix").str(6, "1.0.0")
		answer = msg(nil).bytes(1, msg(nil).num(1, features&f.sub(1).nums[1]).bytes(2, info))
	case f.has(2): // remote_set_active
		answer = msg(nil).bytes(2, msg(nil).num(1, features))
	case f.has(8): // remote_ping_request
		answer = msg(nil).bytes(9, msg(nil).num(1, f.sub(8).nums[1]))
	case f.has(20): // remote_ime_key_inject: another app came in front, or its field changed
		m := f.sub(20)
		c.app, c.ime = string(m.sub(1).subs[12]), m.sub(1).nums[1]
		c.fieldLocked(m.sub(2))
		c.typing = m.has(2)
	case f.has(22): // remote_ime_show_request: a field waits for text
		c.fieldLocked(f.sub(22).sub(2))
		c.typing = true
	case f.has(40): // remote_start
		c.on = f.sub(40).nums[1] == 1
		if !c.started {
			c.started = true
			close(c.ready)
		}
	}
	is := c.fieldNowLocked()
	if is.Open != was.Open {
		c.typed = nil
	}
	var err error
	if answer != nil {
		err = c.sendLocked(answer)
	}
	c.mu.Unlock()
	if is != was && c.onType != nil {
		c.onType(is)
	}
	return err
}

// fieldLocked takes the status of a field. Its number changes with each edit: it does not tell another field. An empty
// one does: what was typed is no longer there, unless this status was sent before the last letters. Of its text, only
// that is looked at.
func (c *Conn) fieldLocked(f fields) {
	c.field = f.nums[1]
	if len(f.subs[2]) == 0 && time.Since(c.typedAt) > lag {
		c.typed = nil
	}
}

func (c *Conn) sendLocked(m msg) error {
	_ = c.conn.SetWriteDeadline(time.Now().Add(dialWait))
	return writeMsg(c.conn, m)
}

func (c *Conn) keyLocked(code int) error {
	return c.sendLocked(msg(nil).bytes(10, msg(nil).num(1, uint64(code)).num(2, 3))) //nolint:gosec // a constant of Keys
}

// Key presses a key of Keys.
func (c *Conn) Key(name string) error {
	code, ok := Keys[name]
	if !ok {
		return errWire
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.typed = nil // the caret, or the page, may have moved
	return c.keyLocked(code)
}

func (c *Conn) fieldNowLocked() Field {
	if c.typing {
		return Field{Open: true}
	}
	return Field{Search: searches[c.app].name}
}

// OpenApp opens the app that answers to link, turning the TV on first when it says it is off.
func (c *Conn) OpenApp(link string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.typed = nil
	if !c.on {
		if err := c.keyLocked(Keys["power"]); err != nil {
			return err
		}
		time.Sleep(wakeWait)
	}
	return c.sendLocked(msg(nil).bytes(90, msg(nil).str(1, link)))
}

// Type makes what this link typed in the field text: it erases what differs at the end, then adds the rest. What the
// field held before is left alone. submit presses Enter. Without a field, submit searches in an app of searches.
func (c *Conn) Type(text string, submit bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.typing {
		app, ok := searches[c.app]
		if !ok {
			return ErrNoField
		}
		if !submit || strings.TrimSpace(text) == "" {
			return nil // nothing to show before Enter
		}
		return c.sendLocked(msg(nil).bytes(90, msg(nil).str(1, app.link+strings.ReplaceAll(url.QueryEscape(strings.TrimSpace(text)), "+", "%20"))))
	}
	now := []rune(text)
	same := 0
	for same < len(now) && same < len(c.typed) && now[same] == c.typed[same] {
		same++
	}
	for range len(c.typed) - same {
		if err := c.keyLocked(keyDelete); err != nil {
			return err
		}
	}
	if add := string(now[same:]); add != "" {
		n := uint64(len(now) - same) //nolint:gosec // positive
		object := msg(nil).num(1, n).num(2, n).str(3, add)
		edit := msg(nil).num(1, 1).bytes(2, object)
		if err := c.sendLocked(msg(nil).bytes(21, msg(nil).num(1, c.ime).num(2, c.field).bytes(3, edit))); err != nil {
			return err
		}
	}
	c.typed, c.typedAt = now, time.Now()
	if submit {
		c.typed = nil
		return c.keyLocked(Keys["enter"])
	}
	return nil
}
