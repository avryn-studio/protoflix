package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"protoflix/server/internal/metadata"
	"protoflix/server/internal/modules/protocol"
)

// The albums' source through a module (role "music"): the catalogue keeps
// MusicBrainz's ids, so a module in this role speaks them.

// The calls a music module answers.
const (
	MethodMusicSearch = "music.search"
	MethodMusicCover  = "music.cover"
)

const (
	maxReleases = 100
	maxCover    = 16 << 20
)

var mbid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type release struct {
	ID      string `json:"id"`
	GroupID string `json:"group_id,omitempty"`
	Title   string `json:"title"`
	Artist  string `json:"artist,omitempty"`
	Date    string `json:"date,omitempty"`
	Score   int    `json:"score,omitempty"`
	Tracks  int    `json:"tracks,omitempty"`
}

type (
	musicSearch struct {
		Album  string `json:"album"`
		Artist string `json:"artist"`
	}
	coverRequest struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	}
)

var datePattern = regexp.MustCompile(`^\d{4}(-\d{2}(-\d{2})?)?$`)

// MusicProvider is the server's side: a metadata.MusicSource reached through a module.
type MusicProvider struct {
	Call func(ctx context.Context, method string, params, result any) error
}

var _ metadata.MusicSource = MusicProvider{}

// Name is the catalogue's: a module in this role speaks MusicBrainz's ids.
func (MusicProvider) Name() string { return "musicbrainz" }

// Search implements metadata.MusicSource.
func (p MusicProvider) Search(ctx context.Context, album, artist string) ([]metadata.MusicRelease, error) {
	var a struct {
		Releases []release `json:"releases"`
	}
	if err := Provider(p).call(ctx, MethodMusicSearch, musicSearch{album, artist}, &a); err != nil {
		return nil, err
	}
	out := []metadata.MusicRelease{}
	for _, r := range a.Releases {
		if len(out) == maxReleases {
			break
		}
		if !mbid.MatchString(r.ID) || (r.GroupID != "" && !mbid.MatchString(r.GroupID)) {
			continue
		}
		date := r.Date
		if !datePattern.MatchString(date) {
			date = ""
		}
		out = append(out, metadata.MusicRelease{ID: r.ID, GroupID: r.GroupID, Title: text(r.Title), Artist: text(r.Artist), Date: date,
			Score: min(max(r.Score, 0), 100), Tracks: max(r.Tracks, 0)})
	}
	return out, nil
}

// Cover implements metadata.MusicSource: the bytes are checked to be an image.
func (p MusicProvider) Cover(ctx context.Context, kind, id string) ([]byte, error) {
	if !mbid.MatchString(id) || (kind != "release" && kind != "release-group") {
		return nil, metadata.ErrNotFound
	}
	var a picture
	if err := Provider(p).call(ctx, MethodMusicCover, coverRequest{kind, id}, &a); err != nil {
		return nil, err
	}
	if len(a.Data) == 0 || len(a.Data) > maxCover {
		return nil, metadata.ErrNotFound
	}
	if ct := http.DetectContentType(a.Data); ct != "image/jpeg" && ct != "image/png" && ct != "image/webp" {
		return nil, fmt.Errorf("%w: not an image (%s)", metadata.ErrUnavailable, ct)
	}
	return a.Data, nil
}

// HandleMusic answers the server's calls in a module, with the given source:
// the module in Go side, for the tests that compare a graph with it.
func HandleMusic(ctx context.Context, s metadata.MusicSource, method string, params json.RawMessage) (any, error) {
	fail := func(err error) error {
		switch {
		case errors.Is(err, metadata.ErrNotFound):
			return protocol.Errorf(CodeNotFound, "%s", err.Error())
		case errors.Is(err, metadata.ErrUnauthorized):
			return protocol.Errorf(CodeUnauthorized, "%s", err.Error())
		}
		return protocol.Errorf(protocol.CodeUnavailable, "%s", err.Error())
	}
	switch method {
	case MethodMusicSearch:
		var q musicSearch
		if err := json.Unmarshal(params, &q); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		list, err := s.Search(ctx, q.Album, q.Artist)
		if err != nil {
			return nil, fail(err)
		}
		out := []release{}
		for _, r := range list {
			out = append(out, release{r.ID, r.GroupID, r.Title, r.Artist, r.Date, r.Score, r.Tracks})
		}
		return map[string]any{"releases": out}, nil
	case MethodMusicCover:
		var q coverRequest
		if err := json.Unmarshal(params, &q); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		data, err := s.Cover(ctx, q.Kind, q.ID)
		if err != nil {
			return nil, fail(err)
		}
		return picture{Data: data}, nil
	}
	return nil, protocol.Errorf(protocol.CodeUnknown, "no method %s", method)
}
