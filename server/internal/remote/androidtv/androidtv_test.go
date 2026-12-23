package androidtv

import (
	"bufio"
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net"
	"reflect"
	"sync"
	"testing"
	"time"
)

// fakeTV answers as the remote service of a TV does, on the side of a test.
func fakeTV(t *testing.T, cred Credential, serve func(*tls.Conn, *bufio.Reader)) net.Listener {
	t.Helper()
	key, err := x509.ParsePKCS1PrivateKey(cred.Key)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{MinVersion: tls.VersionTLS12, ClientAuth: tls.RequireAnyClientCert,
		Certificates: []tls.Certificate{{Certificate: [][]byte{cred.Cert}, PrivateKey: key}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				tc := c.(*tls.Conn)
				defer tc.Close()
				if tc.Handshake() == nil {
					serve(tc, bufio.NewReader(tc))
				}
			}()
		}
	}()
	return ln
}

func credential(t *testing.T) (Credential, *x509.Certificate) {
	t.Helper()
	c, err := newCredential()
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(c.Cert)
	if err != nil {
		t.Fatal(err)
	}
	return c, cert
}

func TestPairingProof(t *testing.T) {
	_, a := credential(t)
	_, b := credential(t)
	ka, kb := a.PublicKey.(*rsa.PublicKey), b.PublicKey.(*rsa.PublicKey)
	h := sha256.New()
	h.Write(ka.N.Bytes())
	h.Write([]byte{1, 0, 1})
	h.Write(kb.N.Bytes())
	h.Write([]byte{1, 0, 1})
	h.Write([]byte{0xAB, 0xCD})
	want := h.Sum(nil)
	got, err := secret(ka, kb, []byte{want[0], 0xAB, 0xCD})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%x, %v", got, err)
	}
	if _, err := secret(ka, kb, []byte{want[0] ^ 1, 0xAB, 0xCD}); !errors.Is(err, ErrCode) {
		t.Fatalf("wrong code: %v", err)
	}
}

func TestPairing(t *testing.T) {
	tvCred, tvCert := credential(t)
	codes := make(chan string, 1)
	proofs := make(chan []byte, 1)
	ln := fakeTV(t, tvCred, func(c *tls.Conn, r *bufio.Reader) {
		for _, answer := range []msg{outer(11, nil), outer(20, nil), outer(31, nil)} {
			if _, err := readMsg(r); err != nil {
				return
			}
			_ = writeMsg(c, answer)
		}
		// The code: two bytes drawn, after the first byte of the proof they make.
		client := c.ConnectionState().PeerCertificates[0].PublicKey.(*rsa.PublicKey)
		for first := range 256 {
			if p, err := secret(client, tvCert.PublicKey.(*rsa.PublicKey), []byte{byte(first), 0x12, 0xEF}); err == nil {
				proofs <- p
				codes <- hex.EncodeToString([]byte{byte(first), 0x12, 0xEF})
			}
		}
		f, err := readMsg(r)
		if err != nil {
			return
		}
		if string(f.sub(40).subs[1]) == string(<-proofs) {
			_ = writeMsg(c, outer(41, nil))
		} else {
			_ = writeMsg(c, msg(nil).num(1, 2).num(2, 402))
		}
	})
	own, _ := credential(t)
	conn, err := dialAt(t, ln, own)
	if err != nil {
		t.Fatal(err)
	}
	p := &Pairing{conn: conn, r: bufio.NewReader(conn), cred: own}
	if err := p.begin("ProtoFlix"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Finish("zz"); !errors.Is(err, ErrCode) {
		t.Fatalf("unreadable code: %v", err)
	}
	cred, err := p.Finish(<-codes)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(tvCred.Cert)
	if string(cred.TV) != string(sum[:]) {
		t.Fatal("the TV's certificate is not kept")
	}
	// Another device at the TV's address is refused.
	other, _ := credential(t)
	ln2 := fakeTV(t, other, func(*tls.Conn, *bufio.Reader) {})
	if _, err := dialAt(t, ln2, cred); !errors.Is(err, errOtherTV) {
		t.Fatalf("another device: %v", err)
	}
}

func dialAt(t *testing.T, ln net.Listener, c Credential) (*tls.Conn, error) {
	t.Helper()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	return dial(context.Background(), host, port, c)
}

func TestKeysAndText(t *testing.T) {
	tvCred, _ := credential(t)
	type heard struct {
		key  uint64
		text string
		link string
		ime  [2]uint64
	}
	got := make(chan heard, 64)
	toApp := make(chan msg)
	number, numbered := uint64(3), make(chan struct{}, 8)
	ln := fakeTV(t, tvCred, func(c *tls.Conn, r *bufio.Reader) {
		_ = writeMsg(c, msg(nil).bytes(1, msg(nil).num(1, 0xfff)))
		_ = writeMsg(c, msg(nil).bytes(2, nil))
		_ = writeMsg(c, msg(nil).bytes(40, msg(nil).num(1, 1)))
		_ = writeMsg(c, msg(nil).bytes(20, msg(nil).bytes(1, msg(nil).num(1, 7)).bytes(2, msg(nil).num(1, 3))))
		go func() {
			for m := range toApp {
				_ = writeMsg(c, m)
			}
		}()
		for {
			f, err := readMsg(r)
			if err != nil {
				return
			}
			switch {
			case f.has(90):
				got <- heard{link: string(f.sub(90).subs[1])}
			case f.has(10):
				got <- heard{key: f.sub(10).nums[1]}
			case f.has(21):
				e := f.sub(21)
				got <- heard{text: string(e.sub(3).sub(2).subs[3]), ime: [2]uint64{e.nums[1], e.nums[2]}}
				// As a TV does: the field's number changes with each edit.
				number++
				status := msg(nil).num(1, number).str(2, "held")
				_ = writeMsg(c, msg(nil).bytes(22, msg(nil).bytes(2, status)))
				numbered <- struct{}{}
			}
		}
	})
	own, _ := credential(t)
	conn, err := dialAt(t, ln, own)
	if err != nil {
		t.Fatal(err)
	}
	typing := make(chan Field, 4)
	c := start(conn, func(f Field) { typing <- f })
	defer c.Close()
	if err := c.wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case on := <-typing:
		if !on.Open {
			t.Fatal("no field")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the field was not heard of")
	}
	for _, step := range []func() error{
		func() error { return c.Key("home") },
		func() error { return c.Type("été", false) },
		func() error { <-numbered; return until(func() bool { return c.field == 4 }, &c.mu) },
		func() error { return c.Type("étang", false) },
		func() error { return c.Type("ét", true) },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	at, then := [2]uint64{7, 3}, [2]uint64{7, 4}
	for i, want := range []heard{{key: 3}, {text: "été", ime: at}, {key: 67}, {text: "ang", ime: then}, {key: 67}, {key: 67}, {key: 67}, {key: 66}} {
		select {
		case h := <-got:
			if h != want {
				t.Fatalf("%d: %+v, want %+v", i, h, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%d: nothing", i)
		}
	}

	// An app with its own keyboard: no letter is sent, Enter opens its search; in any other, the caller is told.
	inFront := func(app string) msg { return msg(nil).bytes(20, msg(nil).bytes(1, msg(nil).str(12, app))) }
	toApp <- inFront("com.google.android.youtube.tv")
	if f := <-typing; f.Open || f.Search != "YouTube" {
		t.Fatalf("%+v", f)
	}
	if err := c.Type("chat", false); err != nil {
		t.Fatal(err)
	}
	if err := c.Type("chat & chien", true); err != nil {
		t.Fatal(err)
	}
	if h := <-got; h.link != "https://www.youtube.com/results?search_query=chat%20%26%20chien" {
		t.Fatalf("%+v", h)
	}
	toApp <- inFront("com.example")
	<-typing
	if err := c.Type("chat", true); !errors.Is(err, ErrNoField) {
		t.Fatalf("nowhere to type: %v", err)
	}
	close(toApp)
}

// until waits for ok, read under mu.
func until(ok func() bool, mu *sync.Mutex) error {
	for range 500 {
		mu.Lock()
		is := ok()
		mu.Unlock()
		if is {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return errors.New("never")
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(msg(nil).num(1, 2).str(3, "é").bytes(4, msg(nil).num(1, 1))))
	f.Fuzz(func(_ *testing.T, b []byte) {
		m, _ := parse(b)
		_ = m.sub(4).nums[1]
	})
}
