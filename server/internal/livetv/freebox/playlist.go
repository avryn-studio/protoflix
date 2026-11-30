package freebox

import (
	"bufio"
	"io"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Channel is one multiposte channel with its stream variants.
type Channel struct {
	Number int
	Name   string
	// Service is the box's service id (stable across playlist refreshes).
	Service  string
	Variants []Variant // best quality first
}

// Variant is one stream of a channel.
type Variant struct {
	Quality string // "uhd", "hd", "sd", "ld" or "auto"
	URL     string // rtsp://… on the box
}

var qualityRank = map[string]int{"uhd": 0, "hd": 1, "sd": 2, "auto": 3, "ld": 4}

// ParsePlaylist reads the multiposte M3U. Entries look like:
//
//	#EXTINF:0,2 - France 2 (HD)
//	rtsp://mafreebox.freebox.fr/fbxtv_pub/stream?namespace=1&service=201&flavour=hd
//
// Streams are kept only when they point at the box itself (boxHost or
// mafreebox.freebox.fr) over RTSP: the playlist cannot redirect the server
// elsewhere. Variants of one channel are grouped by number.
func ParsePlaylist(r io.Reader, boxHost string) ([]Channel, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 64<<10)

	byNumber := map[int]*Channel{}
	var title string
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		switch {
		case line == "":
		case strings.HasPrefix(line, "#EXTINF:"):
			_, title, _ = strings.Cut(line, ",")
		case strings.HasPrefix(line, "#"):
		default:
			if title == "" {
				continue
			}
			number, name, quality := parseTitle(title)
			title = ""
			u, ok := boxStream(line, boxHost)
			if !ok || number <= 0 {
				continue
			}
			q := u.Query()
			if f := strings.ToLower(q.Get("flavour")); f != "" {
				quality = f
			}
			if quality == "" {
				quality = "auto"
			}
			ch := byNumber[number]
			if ch == nil {
				ch = &Channel{Number: number, Name: name, Service: q.Get("service")}
				byNumber[number] = ch
			}
			if ch.Service == "" {
				ch.Service = q.Get("service")
			}
			ch.Variants = append(ch.Variants, Variant{Quality: quality, URL: u.String()})
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	out := make([]Channel, 0, len(byNumber))
	for _, ch := range byNumber {
		sort.SliceStable(ch.Variants, func(i, j int) bool {
			return rank(ch.Variants[i].Quality) < rank(ch.Variants[j].Quality)
		})
		out = append(out, *ch)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

func rank(q string) int {
	if r, ok := qualityRank[q]; ok {
		return r
	}
	return 9
}

// parseTitle splits "2 - France 2 (HD)" into 2, "France 2", "hd".
func parseTitle(t string) (int, string, string) {
	t = strings.TrimSpace(t)
	numPart, name, ok := strings.Cut(t, " - ")
	if !ok {
		return 0, t, ""
	}
	n, err := strconv.Atoi(strings.TrimSpace(numPart))
	if err != nil {
		return 0, t, ""
	}
	name = strings.TrimSpace(name)
	quality := ""
	if i := strings.LastIndex(name, " ("); i > 0 && strings.HasSuffix(name, ")") {
		tag := strings.ToLower(name[i+2 : len(name)-1])
		switch tag {
		case "hd", "sd", "ld", "uhd", "4k", "auto", "bas débit":
			quality = map[string]string{"4k": "uhd", "bas débit": "ld"}[tag]
			if quality == "" {
				quality = tag
			}
			name = strings.TrimSpace(name[:i])
		}
	}
	return n, name, quality
}

// boxStream parses an RTSP URL and checks it points at the box.
func boxStream(raw, boxHost string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "rtsp" || u.User != nil {
		return nil, false
	}
	h := u.Hostname()
	if !strings.EqualFold(h, DefaultHost) && !strings.EqualFold(h, boxHost) {
		return nil, false
	}
	return u, true
}
