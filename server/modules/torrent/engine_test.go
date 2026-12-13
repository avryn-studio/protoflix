package main

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"

	"protoflix/server/internal/downloads/torrentwire"
)

// seeder shares a folder on the loopback, and gives the magnet that finds it.
func seeder(t *testing.T, files map[string][]byte) string {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "Album")
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	info := metainfo.Info{PieceLength: 16 << 10}
	if err := info.BuildFromFilePath(dir); err != nil {
		t.Fatal(err)
	}
	var mi metainfo.MetaInfo
	var err error
	if mi.InfoBytes, err = bencode.Marshal(info); err != nil {
		t.Fatal(err)
	}
	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = base
	cfg.DefaultStorage = storage.NewFile(base)
	cfg.Seed = true
	cfg.ListenHost = func(string) string { return "127.0.0.1" }
	cfg.ListenPort = 0
	cfg.NoDHT = true
	cfg.DisableIPv6 = true
	cfg.DisableUTP = true
	cfg.NoDefaultPortForwarding = true
	cfg.Slogger = slog.New(slog.NewTextHandler(io.Discard, nil))
	c, err := torrent.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	tt, err := c.AddTorrent(&mi)
	if err != nil {
		t.Fatal(err)
	}
	if err := tt.VerifyDataContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	magnet := mi.Magnet(nil, &info).String()
	return fmt.Sprintf("%s&x.pe=127.0.0.1:%d", magnet, c.LocalPort())
}

func waitComplete(t *testing.T, e *engine, ref string, d time.Duration) (torrentwire.Status, bool) {
	t.Helper()
	end := time.Now().Add(d)
	var st torrentwire.Status
	for time.Now().Before(end) {
		var err error
		if st, err = e.status(ref); err != nil {
			t.Fatal(err)
		}
		if st.Complete {
			return st, true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return st, false
}

func body(n int, seed byte) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i%251) ^ seed
	}
	return b
}

func TestFetchesOnlyWhatIsMedia(t *testing.T) {
	film := body(300<<10, 1)
	song := body(100<<10, 2)
	srt := []byte("1\n00:00:01,000 --> 00:00:02,000\nBonjour\n")
	magnet := seeder(t, map[string][]byte{
		"film.mkv":      film,
		"film.fr.srt":   srt,
		"sub/piste.mp3": song,
		"virus.exe":     body(200<<10, 3),
		"lisez-moi.txt": []byte("publicité"),
		"huge.srt":      body(maxSubtitle+1, 4), // no subtitle is that big
	})
	dir := t.TempDir()
	e := newEngine(dir)
	t.Cleanup(e.close)
	e.configure(settings{allowLAN: true})
	st, err := e.add(magnet, nil)
	if err != nil {
		t.Fatal(err)
	}
	st, ok := waitComplete(t, e, st.Ref, 60*time.Second)
	if !ok {
		t.Fatalf("not complete: %+v", st)
	}
	if st.Name != "Album" || st.Size != int64(len(film)+len(song)+len(srt)) || st.Done != st.Size || len(st.Files) != 3 {
		t.Errorf("%+v", st)
	}
	for _, f := range st.Files {
		got, err := os.ReadFile(filepath.Join(dir, torrentwire.Folder, filepath.FromSlash(f.Path)))
		if err != nil {
			t.Fatal(err)
		}
		want := film
		switch filepath.Ext(f.Path) {
		case ".mp3":
			want = song
		case ".srt":
			want = srt
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs", f.Path)
		}
	}

	// Adding it again finds it: a restart of the job must not start over.
	again, err := e.add(magnet, nil)
	if err != nil || !again.Complete {
		t.Errorf("again: %+v %v", again, err)
	}
	if err := e.stop(st.Ref, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.status(st.Ref); err != errUnknown {
		t.Errorf("after stop: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, torrentwire.Folder, st.Ref)); !os.IsNotExist(err) {
		t.Errorf("files left: %v", err)
	}
}

func TestLocalNetworkIsClosedByDefault(t *testing.T) {
	magnet := seeder(t, map[string][]byte{"film.mkv": body(64<<10, 4)})
	e := newEngine(t.TempDir())
	t.Cleanup(e.close)
	e.configure(settings{})
	st, err := e.add(magnet, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st, ok := waitComplete(t, e, st.Ref, 3*time.Second); ok || st.HasInfo {
		t.Errorf("reached a peer on the loopback: %+v", st)
	}
}

func TestPrivateAddresses(t *testing.T) {
	list := privateList()
	for _, ip := range []string{"10.1.2.3", "192.168.1.134", "127.0.0.1", "172.16.0.1", "169.254.169.254", "100.64.0.1", "::1", "fd00::1", "fe80::1"} {
		if !isPrivate(net.ParseIP(ip)) {
			t.Errorf("%s not private", ip)
		}
		if _, blocked := list.Lookup(net.ParseIP(ip)); !blocked {
			t.Errorf("%s not in the block list", ip)
		}
	}
	for _, ip := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"} {
		if isPrivate(net.ParseIP(ip)) {
			t.Errorf("%s private", ip)
		}
		if _, blocked := list.Lookup(net.ParseIP(ip)); blocked {
			t.Errorf("%s blocked", ip)
		}
	}
}

func TestBadRefs(t *testing.T) {
	e := newEngine(t.TempDir())
	t.Cleanup(e.close)
	e.configure(settings{})
	for _, bad := range []string{"", "http://x", "magnet:?xt=urn:btih:court"} {
		if _, err := e.add(bad, nil); err != errBadMagnet {
			t.Errorf("%q: %v", bad, err)
		}
	}
	for _, bad := range []string{"", "../../etc", "zz"} {
		if err := e.stop(bad, true); err != errBadMagnet {
			t.Errorf("stop %q: %v", bad, err)
		}
	}
	if _, err := e.status("0123456789012345678901234567890123456789"); err != errUnknown {
		t.Errorf("%v", err)
	}
}

// Audit V1, 4.4: "::" reaches this machine on Linux; NAT64 and 6to4 may carry a private address; the
// documentation ranges are no one's. None may be dialed by a tracker, a web seed or a peer.
func TestTheUnspecifiedAndCarriedAddressesAreRefused(t *testing.T) {
	for _, a := range []string{"::", "::1", "::7f00:1", "64:ff9b::a00:1", "2002:c0a8:101::1", "2001:db8::1", "192.0.2.1", "203.0.113.9"} {
		if err := refusePrivate("tcp", net.JoinHostPort(a, "8096"), nil); err == nil {
			t.Errorf("%s dialed", a)
		}
	}
	if err := refusePrivate("tcp", "[2a00:1450:4007:80e::200e]:443", nil); err != nil {
		t.Errorf("a public address refused: %v", err)
	}
}

// ADR 0068: what the server gives while someone watches bounds a torrent that
// runs, never above the administrator's cap, and is given back.
func TestPaceBoundsWhatRuns(t *testing.T) {
	magnet := seeder(t, map[string][]byte{"film.mkv": body(24<<20, 5)})
	e := newEngine(t.TempDir())
	t.Cleanup(e.close)
	e.configure(settings{allowLAN: true})
	e.setPace(torrentwire.PaceRequest{Down: 512 << 10}) // before the client exists: kept for it
	st, err := e.add(magnet, nil)
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(30 * time.Second); st.Done == 0; st, err = e.status(st.Ref) {
		if err != nil || time.Now().After(end) {
			t.Fatalf("nothing arrives: %+v %v", st, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	from, at := st.Done, time.Now()
	time.Sleep(3 * time.Second)
	if st, err = e.status(st.Ref); err != nil {
		t.Fatal(err)
	}
	if got := float64(st.Done-from) / time.Since(at).Seconds(); got < 100<<10 || got > 900<<10 {
		t.Errorf("%.0f KiB/s under a pace of 512", got/1024)
	}
	e.setPace(torrentwire.PaceRequest{})
	if st, ok := waitComplete(t, e, st.Ref, 20*time.Second); !ok {
		t.Errorf("not given back: %+v", st)
	}
	e.mu.Lock()
	e.set.maxMbps, e.pace = 8, torrentwire.PaceRequest{Down: 50_000_000, Up: 300_000}
	e.limit(e.set)
	down, up := e.down.Limit(), e.up.Limit()
	e.mu.Unlock()
	if down != 1_000_000 || up != 300_000 {
		t.Errorf("down %v, up %v: the administrator's cap holds", down, up)
	}
}

// A .torrent file says everything before any peer answers.
func TestTorrentFile(t *testing.T) {
	private := true
	info := metainfo.Info{Name: "film.mkv", Length: 20 << 10, PieceLength: 16 << 10, Pieces: make([]byte, 40), Private: &private}
	var mi metainfo.MetaInfo
	var err error
	if mi.InfoBytes, err = bencode.Marshal(info); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := mi.Write(&b); err != nil {
		t.Fatal(err)
	}
	e := newEngine(t.TempDir())
	t.Cleanup(e.close)
	st, err := e.add("", b.Bytes())
	if err != nil || !st.HasInfo || st.Name != "film.mkv" || st.Size != 20<<10 || len(st.Files) != 1 {
		t.Fatalf("%+v %v", st, err)
	}
	if _, err := e.add("", []byte("not a torrent")); err == nil {
		t.Fatal("taken")
	}
}
