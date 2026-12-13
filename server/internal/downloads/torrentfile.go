package downloads

import (
	"bytes"
	"crypto/sha1" //nolint:gosec // the identifier BitTorrent defines
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"protoflix/server/internal/indexsearch"
	"protoflix/server/internal/platform/outbound"
)

// A .torrent file, given by a person or by an indexer. It is kept sealed with the
// download, like a link: on a private tracker it carries the account's passkey.

// KindTorrentFile is the source kind of a .torrent file; Source is the file in base64.
const KindTorrentFile = "torrent_file"

// MaxTorrentFile bounds the file: it must fit, encoded, in one call of a module.
const MaxTorrentFile = 700_000

var errTorrentFile = &Error{"torrent_file_unreadable", 400, "this is not a readable .torrent file"}

// isTorrent: a magnet or a .torrent file.
func isTorrent(kind string) bool { return kind == "magnet" || kind == KindTorrentFile }

type torrentFile struct {
	name     string
	hash     string // hex
	private  bool   // only its own tracker may know of it
	info     []byte // as it was: the hash is over these bytes
	trackers []string
}

// readTorrent reads what the server needs of a .torrent file.
func readTorrent(b []byte) (torrentFile, error) {
	var t torrentFile
	if len(b) == 0 || len(b) > MaxTorrentFile {
		return t, errTorrentFile
	}
	r := &bencode{b: b}
	seen := map[string]bool{}
	add := func(raw string) {
		if len(t.trackers) < maxMagnetTrackers && !seen[raw] && namesPublicTracker(raw) {
			seen[raw] = true
			t.trackers = append(t.trackers, raw)
		}
	}
	var single string
	err := r.dict(func(key string) error {
		switch key {
		case "announce":
			s, err := r.str()
			single = string(s)
			return err
		case "announce-list":
			return r.list(func() error {
				return r.list(func() error {
					s, err := r.str()
					add(string(s))
					return err
				})
			})
		case "info":
			from := r.at
			if err := r.skip(); err != nil {
				return err
			}
			t.info = b[from:r.at]
			return nil
		}
		return r.skip()
	})
	if err != nil || r.at != len(b) || t.info == nil {
		return torrentFile{}, errTorrentFile
	}
	add(single)
	pieces := false
	in := &bencode{b: t.info}
	err = in.dict(func(key string) error {
		switch key {
		case "name":
			s, err := in.str()
			t.name = strings.ToValidUTF8(string(s), "")
			return err
		case "private":
			n, err := in.num()
			t.private = n == 1
			return err
		case "pieces":
			pieces = true
		}
		return in.skip()
	})
	if err != nil || !pieces {
		return torrentFile{}, errTorrentFile
	}
	sum := sha1.Sum(t.info) //nolint:gosec // as above
	t.hash = hex.EncodeToString(sum[:])
	return t, nil
}

// addBackups adds the administrator's backup trackers that are of the same site as
// one of the file's: another's would learn of this torrent, with its key.
func (t *torrentFile) addBackups(backups []string) {
	sites := map[string]bool{}
	for _, raw := range t.trackers {
		if u, err := url.Parse(raw); err == nil {
			sites[indexsearch.Site(u.Hostname())] = true
		}
	}
	for _, raw := range backups {
		u, err := url.Parse(raw)
		if err != nil || !namesPublicTracker(raw) || slices.Contains(t.trackers, raw) || len(t.trackers) >= maxMagnetTrackers {
			continue
		}
		if site := indexsearch.Site(u.Hostname()); site != "" && sites[site] {
			t.trackers = append(t.trackers, raw)
		}
	}
}

// clean is the file with nothing an account could aim elsewhere (like
// cleanMagnet): its trackers and its content, without web seeds or peers.
func (t torrentFile) clean() []byte {
	var o bytes.Buffer
	str := func(s string) { o.WriteString(strconv.Itoa(len(s)) + ":" + s) }
	o.WriteByte('d')
	if len(t.trackers) > 0 {
		str("announce")
		str(t.trackers[0])
		str("announce-list")
		o.WriteByte('l')
		for _, tr := range t.trackers {
			o.WriteByte('l')
			str(tr)
			o.WriteByte('e')
		}
		o.WriteByte('e')
	}
	str("info")
	o.Write(t.info)
	o.WriteByte('e')
	return o.Bytes()
}

// magnet is the same torrent as a link, for what only takes links. Empty for a
// private one: a link says nothing of that, and it would be announced to everyone.
func (t torrentFile) magnet() string {
	if t.private {
		return ""
	}
	s := "magnet:?xt=urn:btih:" + t.hash
	q := url.Values{"dn": {t.name}, "tr": t.trackers}
	return s + "&" + q.Encode()
}

// torrentOf opens the file kept with a download.
func torrentOf(d *Download) (torrentFile, []byte, error) {
	b, err := base64.StdEncoding.DecodeString(d.Source)
	if err != nil {
		return torrentFile{}, nil, errTorrentFile
	}
	t, err := readTorrent(b)
	return t, b, err
}

// namesPublicTracker is publicTracker without asking the DNS: what contacts the
// tracker checks the address itself.
func namesPublicTracker(raw string) bool {
	t, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || t.User != nil || t.Hostname() == "" {
		return false
	}
	switch t.Scheme {
	case "http", "https", "udp":
	default:
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(t.Hostname()), ".")
	if a, err := netip.ParseAddr(host); err == nil {
		return !outbound.RefusedAddress(a)
	}
	return host != "localhost" && !strings.HasSuffix(host, ".localhost") && strings.Contains(host, ".")
}

// bencode walks the encoding of .torrent files, without building anything.
type bencode struct {
	b     []byte
	at    int
	depth int
}

var errBencode = errors.New("bencode")

func (r *bencode) peek() byte {
	if r.at >= len(r.b) {
		return 0
	}
	return r.b[r.at]
}

func (r *bencode) str() ([]byte, error) {
	i := bytes.IndexByte(r.b[r.at:], ':')
	if i < 1 || i > 9 {
		return nil, errBencode
	}
	n, err := strconv.ParseUint(string(r.b[r.at:r.at+i]), 10, 32)
	from := r.at + i + 1
	if err != nil || uint64(len(r.b)-from) < n {
		return nil, errBencode
	}
	r.at = from + int(n)
	return r.b[from:r.at], nil
}

func (r *bencode) num() (int64, error) {
	if r.peek() != 'i' {
		return 0, errBencode
	}
	i := bytes.IndexByte(r.b[r.at:], 'e')
	if i < 2 || i > 22 {
		return 0, errBencode
	}
	n, err := strconv.ParseInt(string(r.b[r.at+1:r.at+i]), 10, 64)
	r.at += i + 1
	return n, err
}

// inside runs each item until the end mark.
func (r *bencode) inside(open byte, item func() error) error {
	if r.peek() != open || r.depth > 32 {
		return errBencode
	}
	r.at++
	r.depth++
	defer func() { r.depth-- }()
	for r.peek() != 'e' {
		if err := item(); err != nil {
			return err
		}
	}
	r.at++
	return nil
}

func (r *bencode) list(item func() error) error { return r.inside('l', item) }

func (r *bencode) dict(value func(key string) error) error {
	seen := map[string]bool{}
	return r.inside('d', func() error {
		k, err := r.str()
		if err != nil {
			return err
		}
		if seen[string(k)] { // two readers could choose differently
			return errBencode
		}
		seen[string(k)] = true
		return value(string(k))
	})
}

func (r *bencode) skip() error {
	switch r.peek() {
	case 'i':
		_, err := r.num()
		return err
	case 'l':
		return r.list(r.skip)
	case 'd':
		return r.dict(func(string) error { return r.skip() })
	}
	_, err := r.str()
	return err
}
