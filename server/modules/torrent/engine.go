package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	g "github.com/anacrolix/generics"
	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/iplist"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	"golang.org/x/time/rate"

	"protoflix/server/internal/downloads/torrentwire"
	"protoflix/server/internal/platform/dns"
)

// mediaExt: what is fetched. The rest of a torrent stays at the other end:
// executables, archives and adverts have no business here. The server checks
// again what arrives, by reading it.
var mediaExt = map[string]bool{".mkv": true, ".mp4": true, ".m4v": true, ".avi": true, ".mov": true, ".webm": true, ".wmv": true,
	".ts": true, ".m2ts": true, ".mpg": true, ".mpeg": true, ".flv": true, ".ogv": true,
	".mp3": true, ".flac": true, ".ogg": true, ".opus": true, ".m4a": true, ".aac": true, ".wav": true, ".wma": true, ".alac": true}

// subtitleExt: the subtitle files fetched with them (V2, 2026-12-10), the
// formats the server's catalog reads beside a film, and no bigger than it
// takes (catalog.SidecarMaxBytes). The server puts each beside its video.
var subtitleExt = map[string]bool{".srt": true, ".ass": true, ".ssa": true, ".vtt": true}

const maxSubtitle = 16 << 20

// wanted says whether a file of a torrent is fetched.
func wanted(name string, size int64) bool {
	ext := strings.ToLower(path.Ext(name))
	return mediaExt[ext] || (subtitleExt[ext] && size <= maxSubtitle)
}

var errBadMagnet = errors.New("bad magnet")

// settings of the module, safe by default.
type settings struct {
	maxMbps                    int
	upload, incoming, allowLAN bool
}

// engine holds the BitTorrent client.
type engine struct {
	dir string

	mu     sync.Mutex
	set    settings
	client *torrent.Client
	last   map[string]sample
	pace   torrentwire.PaceRequest
	// Always the client's limiters, so that the pace changes while it runs.
	down, up *rate.Limiter
}

type sample struct {
	bytes int64
	sent  int64
	at    time.Time
}

func newEngine(dataDir string) *engine {
	return &engine{dir: filepath.Join(dataDir, torrentwire.Folder), last: map[string]sample{}}
}

// private are the addresses a torrent must not be able to make this machine
// reach, unless the administrator opened them: the ranges the server's own
// outbound client refuses (platform/outbound), which this module cannot import.
// "::" and the IPv4-compatible block reach loopback on Linux; NAT64 and 6to4
// carry an IPv4 address of any kind, so they go whole (audit V1, 4.4).
var private = func() []*net.IPNet {
	var out []*net.IPNet
	for _, c := range []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "168.63.129.16/32", "169.254.0.0/16", "172.16.0.0/12",
		"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24",
		"224.0.0.0/4", "240.0.0.0/4",
		"::/96", "::1/128", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/32", "2001:db8::/32", "2002::/16",
		"fc00::/7", "fe80::/10", "fec0::/10", "ff00::/8"} {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			panic(err)
		}
		out = append(out, n)
	}
	return out
}()

func isPrivate(ip net.IP) bool {
	for _, n := range private {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// privateList refuses those addresses as peers, DHT nodes included.
func privateList() iplist.Ranger {
	var ranges []iplist.Range
	for _, n := range private {
		first := n.IP.To16()
		last := make(net.IP, 16)
		mask := n.Mask
		if len(mask) == 4 { // in the last four bytes of the 16
			mask = append(net.CIDRMask(96, 128)[:12:12], mask...)
		}
		for i := range last {
			last[i] = first[i] | ^mask[i]
		}
		ranges = append(ranges, iplist.Range{First: first, Last: last, Description: "adresse privée"})
	}
	// The list searches by halves: it must be in order.
	slices.SortFunc(ranges, func(a, b iplist.Range) int { return bytes.Compare(a.First, b.First) })
	return iplist.New(ranges)
}

func (e *engine) start(set settings) (*torrent.Client, error) {
	if err := os.MkdirAll(e.dir, 0o700); err != nil {
		return nil, err
	}
	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = e.dir
	// Files under their final names: the server takes them as soon as they are whole.
	cfg.DefaultStorage = storage.NewFileOpts(storage.NewFileClientOpts{ClientBaseDir: e.dir, UsePartFiles: g.Some(false),
		TorrentDirMaker: func(base string, _ *metainfo.Info, h metainfo.Hash) string { return filepath.Join(base, h.HexString()) }})
	cfg.Seed = false
	cfg.NoUpload = !set.upload
	cfg.AcceptPeerConnections = set.incoming
	cfg.NoDefaultPortForwarding = true
	cfg.ListenPort = 0
	cfg.DisableWebtorrent = true
	cfg.DisableWebseeds = true
	cfg.Logger.SetHandlers()
	cfg.Slogger = slog.New(slog.NewTextHandler(io.Discard, nil))
	e.down = rate.NewLimiter(rate.Inf, 256<<10)
	e.up = rate.NewLimiter(rate.Inf, 0) // its burst is chosen by the client, which needs it large enough
	e.limit(set)
	cfg.DownloadRateLimiter, cfg.UploadRateLimiter = e.down, e.up
	if !set.allowLAN {
		cfg.IPBlocklist = privateList()
		cfg.LookupTrackerIp = func(u *url.URL) ([]net.IP, error) {
			found, err := net.DefaultResolver.LookupIP(context.Background(), "ip", u.Hostname())
			if err != nil {
				return nil, err
			}
			out := found[:0]
			for _, ip := range found {
				if !isPrivate(ip) {
					out = append(out, ip)
				}
			}
			if len(out) == 0 {
				return nil, errors.New("tracker on a private address")
			}
			return out, nil
		}
		d := &net.Dialer{Timeout: 20 * time.Second, Control: refusePrivate}
		cfg.TrackerDialContext = d.DialContext
		cfg.HTTPDialContext = d.DialContext
	}
	return torrent.NewClient(cfg)
}

// limit gives the limiters the tighter of the administrator's cap and the
// server's pace.
func (e *engine) limit(set settings) {
	down := e.pace.Down
	if most := int64(set.maxMbps) * 1_000_000 / 8; most > 0 && (down == 0 || most < down) {
		down = most
	}
	apply := func(l *rate.Limiter, perSecond int64) {
		if perSecond <= 0 {
			l.SetLimit(rate.Inf)
			return
		}
		l.SetLimit(rate.Limit(perSecond))
	}
	apply(e.down, down)
	apply(e.up, e.pace.Up)
}

// setPace is what the server lets the torrents take while someone watches
// (ADR 0068), at once and for what runs. Nothing is cut: they only go slower.
func (e *engine) setPace(p torrentwire.PaceRequest) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.pace = p
	if e.down != nil {
		e.limit(e.set)
	}
}

// refusePrivate stops a dial once the name is resolved: a tracker's name may
// point at the local network, and redirects may lead there.
func refusePrivate(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); ip == nil || isPrivate(ip) {
		return fmt.Errorf("address %s refused", host)
	}
	return nil
}

// configure applies settings. What was running comes back when the server next
// asks: the data stays.
func (e *engine) configure(set settings) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.client != nil && set == e.set {
		return
	}
	if e.client != nil {
		e.client.Close()
		e.client = nil
	}
	e.set = set
}

func (e *engine) ensure() (*torrent.Client, error) {
	if e.client != nil {
		return e.client, nil
	}
	c, err := e.start(e.set)
	if err != nil {
		return nil, err
	}
	e.client = c
	return c, nil
}

func (e *engine) close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.client != nil {
		e.client.Close()
		e.client = nil
	}
}

// useDNS makes this program ask the servers the administrator chose, before
// anything is started.
func (e *engine) useDNS(servers []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.client != nil {
		return
	}
	if list, err := dns.Parse(strings.Join(servers, " ")); err == nil {
		dns.Use(list)
	}
}

func specOf(magnet string, file []byte) (*torrent.TorrentSpec, error) {
	if len(file) > 0 {
		mi, err := metainfo.Load(bytes.NewReader(file))
		if err != nil {
			return nil, err
		}
		return torrent.TorrentSpecFromMetaInfoErr(mi)
	}
	if !strings.HasPrefix(magnet, "magnet:") {
		return nil, errBadMagnet
	}
	return torrent.TorrentSpecFromMagnetUri(magnet)
}

// add starts a torrent, or finds it.
func (e *engine) add(magnet string, file []byte) (torrentwire.Status, error) {
	spec, err := specOf(magnet, file)
	if err != nil {
		return torrentwire.Status{}, errBadMagnet
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.ensure()
	if err != nil {
		return torrentwire.Status{}, err
	}
	t, _, err := c.AddTorrentSpec(spec)
	if err != nil {
		return torrentwire.Status{}, err
	}
	return e.statusOf(t), nil
}

func (e *engine) find(ref string) (*torrent.Torrent, error) {
	var h metainfo.Hash
	if err := h.FromHexString(ref); err != nil {
		return nil, errBadMagnet
	}
	if e.client == nil {
		return nil, errUnknown
	}
	t, ok := e.client.Torrent(h)
	if !ok {
		return nil, errUnknown
	}
	return t, nil
}

var errUnknown = errors.New("unknown torrent")

func (e *engine) status(ref string) (torrentwire.Status, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, err := e.find(ref)
	if err != nil {
		return torrentwire.Status{}, err
	}
	return e.statusOf(t), nil
}

// piecesChecked says every piece of f is written and matches its hash.
func piecesChecked(t *torrent.Torrent, f *torrent.File) bool {
	for i := f.BeginPieceIndex(); i < f.EndPieceIndex(); i++ {
		if !t.PieceState(i).Complete {
			return false
		}
	}
	return true
}

// statusOf reports a torrent, and chooses its files the first time they are known.
func (e *engine) statusOf(t *torrent.Torrent) torrentwire.Status {
	ref := t.InfoHash().HexString()
	st := torrentwire.Status{Ref: ref, Peers: t.Stats().ActivePeers}
	if t.Info() == nil {
		return st
	}
	st.HasInfo, st.Name = true, t.Name()
	complete := true
	for _, f := range t.Files() {
		if !wanted(f.Path(), f.Length()) {
			f.SetPriority(torrent.PiecePriorityNone)
			continue
		}
		f.SetPriority(torrent.PiecePriorityNormal)
		st.Size += f.Length()
		done := f.BytesCompleted()
		st.Done += done
		// BytesCompleted counts the chunks received of a piece not yet checked
		// (perhaps not yet written): a file is whole when its pieces are checked.
		if done < f.Length() || !piecesChecked(t, f) {
			complete = false
		}
		st.Files = append(st.Files, torrentwire.File{Path: ref + "/" + f.Path(), Size: f.Length()})
	}
	st.Complete = complete && len(st.Files) > 0
	now := time.Now()
	stats := t.Stats()
	sent := stats.BytesWritten.Int64()
	if s, ok := e.last[ref]; ok && now.After(s.at) && st.Done >= s.bytes {
		st.Rate = int64(float64(st.Done-s.bytes) / now.Sub(s.at).Seconds())
		st.Up = max(0, int64(float64(sent-s.sent)/now.Sub(s.at).Seconds()))
	}
	e.last[ref] = sample{bytes: st.Done, sent: sent, at: now}
	return st
}

// stop drops a torrent from the client, nothing more is exchanged. delete also
// erases its files.
func (e *engine) stop(ref string, erase bool) error {
	var h metainfo.Hash
	if err := h.FromHexString(ref); err != nil {
		return errBadMagnet
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if t, err := e.find(ref); err == nil {
		t.Drop()
		<-t.Closed()
	}
	delete(e.last, ref)
	if !erase {
		return nil
	}
	return os.RemoveAll(filepath.Join(e.dir, h.HexString()))
}
