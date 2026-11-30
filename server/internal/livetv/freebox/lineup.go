package freebox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// The TV endpoints below are not in the Freebox OS documentation, but the
// box serves them on its LAN without authentication and Free's own players
// rely on them. They are preferred because they say which channels the
// subscription includes and carry logos; the multiposte playlist stays the
// fallback when they fail.

// BouquetEntry is one line of the "Freebox TV" bouquet.
type BouquetEntry struct {
	Number     int    `json:"number"`
	SubNumber  int    `json:"sub_number"`
	UUID       string `json:"uuid"`
	PubService bool   `json:"pub_service"` // carried in multiposte (other devices of the home)
	Available  bool   `json:"available"`   // included in the subscription
	Streams    []struct {
		RTSP    string `json:"rtsp"`
		Quality string `json:"quality"`
	} `json:"streams"`
}

// TVChannel describes a channel (name, logo).
type TVChannel struct {
	UUID      string `json:"uuid"`
	Name      string `json:"name"`
	ShortName string `json:"short_name"`
	LogoURL   string `json:"logo_url"`
	Available bool   `json:"available"`
}

// Bouquet lists the "Freebox TV" bouquet.
func (c *Client) Bouquet(ctx context.Context) ([]BouquetEntry, error) {
	var out []BouquetEntry
	if err := c.call(ctx, http.MethodGet, "tv/bouquets/freeboxtv/channels/", nil, &out, false); err != nil {
		return nil, err
	}
	return out, nil
}

// TVChannels returns every channel the box knows, by uuid.
func (c *Client) TVChannels(ctx context.Context) (map[string]TVChannel, error) {
	var out map[string]TVChannel
	if err := c.call(ctx, http.MethodGet, "tv/channels/", nil, &out, false); err != nil {
		return nil, err
	}
	return out, nil
}

// Lineup is what the subscriber can watch on other devices: channels of the
// subscription that are carried in multiposte, one per number. Channels of
// the subscription that are not in multiposte (some broadcasters refuse it)
// are returned apart, by name, so the interface can say why they are absent.
func Lineup(bouquet []BouquetEntry, names map[string]TVChannel, boxHost string) (chs []Channel, notMultiposte []string) {
	byNumber := map[int]*Channel{}
	subs := map[int]int{}
	missing := map[int]string{}
	for _, e := range bouquet {
		if !e.Available || e.Number <= 0 {
			continue
		}
		name := strings.TrimSpace(names[e.UUID].Name)
		if name == "" {
			continue
		}
		if !e.PubService || len(e.Streams) == 0 {
			if _, ok := missing[e.Number]; !ok {
				missing[e.Number] = name
			}
			continue
		}
		if prev, ok := byNumber[e.Number]; ok && subs[e.Number] <= e.SubNumber && len(prev.Variants) > 0 {
			continue // the main channel of a number wins over regional variants
		}
		ch := &Channel{Number: e.Number, Name: name}
		for _, s := range e.Streams {
			u, ok := boxStream(s.RTSP, boxHost)
			if !ok {
				continue
			}
			if ch.Service == "" {
				ch.Service = u.Query().Get("service")
			}
			q := strings.ToLower(s.Quality)
			if q == "" {
				q = "auto"
			}
			ch.Variants = append(ch.Variants, Variant{Quality: q, URL: u.String()})
		}
		if len(ch.Variants) == 0 {
			continue
		}
		sort.SliceStable(ch.Variants, func(i, j int) bool { return rank(ch.Variants[i].Quality) < rank(ch.Variants[j].Quality) })
		byNumber[e.Number] = ch
		subs[e.Number] = e.SubNumber
	}
	for _, ch := range byNumber {
		chs = append(chs, *ch)
		delete(missing, ch.Number)
	}
	sort.Slice(chs, func(i, j int) bool { return chs[i].Number < chs[j].Number })
	nums := make([]int, 0, len(missing))
	for n := range missing {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	seen := map[string]bool{}
	for _, n := range nums {
		if name := missing[n]; !seen[name] {
			seen[name] = true
			notMultiposte = append(notMultiposte, name)
		}
	}
	return chs, notMultiposte
}

var logoID = regexp.MustCompile(`^uuid-webtv-\d{1,8}$`)

// LogoUUID is the box's channel uuid for a multiposte service id.
func LogoUUID(service string) string { return "uuid-webtv-" + service }

// ErrNoLogo means the box has no logo for that channel.
var ErrNoLogo = errors.New("freebox: no logo")

// Logo fetches a channel logo (PNG, 68×60, white on transparent).
func (c *Client) Logo(ctx context.Context, uuid string) ([]byte, error) {
	if !logoID.MatchString(uuid) {
		return nil, ErrNoLogo
	}
	resp, err := c.send(ctx, http.MethodGet, "/api/latest/tv/img/channels/logos68x60/"+url.PathEscape(uuid)+".png", nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/png") {
		return nil, ErrNoLogo
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return nil, fmt.Errorf("freebox: logo: %w", err)
	}
	if len(b) < 8 || string(b[1:4]) != "PNG" {
		return nil, ErrNoLogo
	}
	return b, nil
}
