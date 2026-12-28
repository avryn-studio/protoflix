package catalog

import (
	"context"
	"errors"
	"os"
	"testing"

	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

type shelf struct {
	metadata.Provider
	asked []string
	fail  map[string]error
}

func (p *shelf) Image(_ context.Context, path, size string) ([]byte, string, error) {
	p.asked = append(p.asked, path+" "+size)
	return []byte("image " + path), "image/jpeg", p.fail[path]
}

// The images of a linked server are brought here while it answers, once each: a
// server that is off when someone looks no longer leaves a hole.
func TestImagesKeptAhead(t *testing.T) {
	away := errors.New("away")
	src := &shelf{fail: map[string]error{"/gone": metadata.ErrNotFound, "/3": away}}
	cache := &ArtworkCache{Dir: t.TempDir(), Provider: func(string) metadata.Provider { return src }}
	art := func(path, kind string) ArtworkRef {
		return ArtworkRef{ID: id.New(), Path: path, Kind: kind, Source: "federation", Analyzed: true}
	}
	arts := []ArtworkRef{art("/1", "poster"), art("/gone", "poster"), art("/2", "backdrop"), art("/3", "logo"), art("/4", "logo")}
	s := &Service{}

	n, err := s.KeepAhead(t.Context(), cache, arts)
	if n != 2 || !errors.Is(err, away) {
		t.Fatalf("%d images, %v", n, err)
	}
	if len(src.asked) != 4 || src.asked[0] != "/1 w780" || src.asked[2] != "/2 w1280" {
		t.Fatalf("asked %v: the usual sizes, and nothing after the server went silent", src.asked)
	}

	src.asked, src.fail["/3"] = nil, nil
	if n, err := s.KeepAhead(t.Context(), cache, arts); n != 2 || err != nil {
		t.Fatalf("second pass: %d images, %v", n, err)
	}
	if len(src.asked) != 2 || src.asked[0] != "/3 w500" || src.asked[1] != "/4 w500" {
		t.Fatalf("second pass asked %v: only what was missing", src.asked)
	}

	// Whatever size it was kept at, it is found.
	if img, ok := cache.anySize(arts[0].ID); !ok || img.ContentType != "image/jpeg" {
		t.Fatal("an image kept ahead is not found")
	}
	only := id.New()
	base, _ := cache.anySize(arts[0].ID)
	data, _ := os.ReadFile(base.Path)
	if _, err := cache.put(data, "image/jpeg", cache.Dir+"/"+only.String()+"-w500"); err != nil {
		t.Fatal(err)
	}

	// Half the cache at most.
	cache.MaxBytes = 10
	src.asked = nil
	if n, _ := s.KeepAhead(t.Context(), cache, []ArtworkRef{art("/5", "poster")}); n != 0 || len(src.asked) != 0 {
		t.Fatal("images kept ahead past half the cache")
	}
}
