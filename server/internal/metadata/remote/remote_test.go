package remote

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"protoflix/server/internal/metadata"
	"protoflix/server/internal/modules/protocol"
)

// What a module answers is checked before the catalogue reads it: paths that
// name a file, known kinds and roles, ages the catalogue knows, real images.
func TestWhatAModuleGivesIsChecked(t *testing.T) {
	answer := func(v any, err error) Provider {
		return Provider{Call: func(_ context.Context, _ string, _, result any) error {
			if err != nil {
				return err
			}
			b, _ := json.Marshal(v)
			return json.Unmarshal(b, result)
		}}
	}
	ctx := context.Background()
	d, err := answer(map[string]any{"id": "1", "title": "A", "age_min": 13, "ids": map[string]string{"imdb": "tt1", "other": "x", "tvdb": "../1"},
		"images":     []map[string]any{{"kind": "poster", "path": "/ok.jpg"}, {"kind": "poster", "path": "/../etc/passwd"}, {"kind": "banner", "path": "/b.jpg"}},
		"credits":    []map[string]any{{"id": "2", "name": "N", "role": "actor"}, {"id": "x", "name": "N", "role": "actor"}, {"id": "3", "name": "N", "role": "boss"}},
		"collection": map[string]any{"id": "", "name": "none"}}, nil).Details(ctx, metadata.Movie, "1")
	if err != nil {
		t.Fatal(err)
	}
	if d.AgeMin != nil || len(d.IDs) != 1 || len(d.Images) != 1 || len(d.Credits) != 1 || d.Collection != nil {
		t.Errorf("%+v", d)
	}
	if _, err := answer(nil, nil).Details(ctx, metadata.Movie, "1/../2"); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("an id that is not one: %v", err)
	}
	if _, _, err := answer(map[string]any{"data": []byte("<html>not an image</html>")}, nil).Image(ctx, "/a.jpg", "w500"); !errors.Is(err, metadata.ErrUnavailable) {
		t.Errorf("a page taken for an image: %v", err)
	}
	if _, _, err := answer(nil, nil).Image(ctx, "/../a.jpg", "w500"); !errors.Is(err, metadata.ErrNotFound) {
		t.Errorf("a path out of the cache: %v", err)
	}
	if _, err := answer(nil, &protocol.Error{Code: CodeUnauthorized}).Search(ctx, metadata.Movie, "A", 0); !errors.Is(err, metadata.ErrUnauthorized) {
		t.Errorf("a refused key: %v", err)
	}
	if _, err := answer(nil, &protocol.Error{Code: "anything"}).Search(ctx, metadata.Movie, "A", 0); !errors.Is(err, metadata.ErrUnavailable) {
		t.Errorf("another failure: %v", err)
	}
}
