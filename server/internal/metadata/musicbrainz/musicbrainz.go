// Package musicbrainz completes albums from MusicBrainz and their pictures from
// the Cover Art Archive: both free, neither needing a key (ADR 0025).
package musicbrainz

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/outbound"
)

// Hosts.
const (
	APIHost   = "musicbrainz.org"
	CoverHost = "coverartarchive.org"
	maxCover  = 16 << 20
)

// Options of a client.
type Options struct {
	// Agent identifies the server, as MusicBrainz asks of its clients.
	Agent string
	// APIBase and CoverBase change where it asks: tests only.
	APIBase, CoverBase string
	HTTP, Files        *outbound.Client
}

// Client asks MusicBrainz.
type Client struct{ o Options }

var _ metadata.MusicSource = (*Client)(nil)

// New returns a client. MusicBrainz allows one request a second, per address.
func New(o Options) *Client {
	if o.APIBase == "" {
		o.APIBase = "https://" + APIHost + "/ws/2"
	}
	if o.CoverBase == "" {
		o.CoverBase = "https://" + CoverHost
	}
	if o.HTTP == nil {
		o.HTTP = outbound.New(outbound.Options{Hosts: []string{APIHost}, MinInterval: 1100 * time.Millisecond, UserAgent: o.Agent, Timeout: 30 * time.Second})
	}
	if o.Files == nil {
		// The archive answers by a redirect to whichever of its hosts holds the
		// file. What comes back is only ever kept as a picture.
		o.Files = outbound.New(outbound.Options{AnyHost: true, MaxBody: maxCover, UserAgent: o.Agent, Timeout: 60 * time.Second})
	}
	return &Client{o: o}
}

// Name of the provider.
func (*Client) Name() string { return "musicbrainz" }

var special = regexp.MustCompile(`[+\-&|!(){}\[\]^"~*?:\\/]`)

func phrase(s string) string { return `"` + special.ReplaceAllString(s, `\$0`) + `"` }

// Search looks for the releases of an album.
func (c *Client) Search(ctx context.Context, album, artist string) ([]metadata.MusicRelease, error) {
	query := "release:" + phrase(album)
	if strings.TrimSpace(artist) != "" { // no artist: every album of that name
		query += " AND artist:" + phrase(artist)
	}
	q := url.Values{"fmt": {"json"}, "limit": {"25"}, "query": {query}}
	r, err := c.o.HTTP.Get(ctx, c.o.APIBase+"/release/?"+q.Encode(), http.Header{"Accept": {"application/json"}})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", metadata.ErrUnavailable, err)
	}
	switch {
	case r.Status == http.StatusOK:
	case r.Status == http.StatusServiceUnavailable || r.Status == http.StatusTooManyRequests || r.Status >= 500:
		return nil, fmt.Errorf("%w: HTTP %d", metadata.ErrUnavailable, r.Status)
	default:
		return nil, fmt.Errorf("musicbrainz: HTTP %d", r.Status)
	}
	var body struct {
		Releases []struct {
			ID           string `json:"id"`
			Score        int    `json:"score"`
			Title        string `json:"title"`
			Date         string `json:"date"`
			Tracks       int    `json:"track-count"`
			ArtistCredit []struct {
				Name string `json:"name"`
			} `json:"artist-credit"`
			Group struct {
				ID string `json:"id"`
			} `json:"release-group"`
		} `json:"releases"`
	}
	if err := json.Unmarshal(r.Body, &body); err != nil {
		return nil, fmt.Errorf("musicbrainz: %w", err)
	}
	out := make([]metadata.MusicRelease, 0, len(body.Releases))
	for _, x := range body.Releases {
		names := make([]string, len(x.ArtistCredit))
		for i, a := range x.ArtistCredit {
			names[i] = a.Name
		}
		out = append(out, metadata.MusicRelease{ID: x.ID, GroupID: x.Group.ID, Title: x.Title, Artist: strings.Join(names, " "),
			Date: x.Date, Score: x.Score, Tracks: x.Tracks})
	}
	return out, nil
}

var mbid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Cover fetches the front picture of a release or a release group, ErrNotFound
// when there is none. kind: "release" or "release-group".
func (c *Client) Cover(ctx context.Context, kind, id string) ([]byte, error) {
	if !mbid.MatchString(id) || (kind != "release" && kind != "release-group") {
		return nil, metadata.ErrNotFound
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.o.CoverBase+"/"+kind+"/"+id+"/front-500", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.o.Files.Do(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", metadata.ErrUnavailable, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest:
		return nil, metadata.ErrNotFound
	default:
		return nil, fmt.Errorf("%w: cover: HTTP %d", metadata.ErrUnavailable, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxCover+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", metadata.ErrUnavailable, err)
	}
	if len(b) > maxCover {
		return nil, metadata.ErrNotFound
	}
	return b, nil
}
