package catalog

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/metadata"
)

type imageSource struct {
	metadata.Provider
	asks chan struct{}
	mu   sync.Mutex // a renewal asks in the background
	data []byte
	err  error
}

// answers sets what the next request gets.
func (p *imageSource) answers(data string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.data, p.err = []byte(data), err
}

func (p *imageSource) Image(context.Context, string, string) ([]byte, string, error) {
	p.asks <- struct{}{}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data, "image/jpeg", p.err
}

func aged(t *testing.T, path string, age time.Duration) {
	t.Helper()
	at := time.Now().Add(-age)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// TMDB's terms: nothing is kept for more than six months. The page never waits
// for the renewal, and an image is not lost because the provider is away.
func TestAnOldImageIsAskedAgain(t *testing.T) {
	src := &imageSource{data: []byte("first"), asks: make(chan struct{}, 9)}
	cache := &ArtworkCache{Dir: t.TempDir(), Provider: func(string) metadata.Provider { return src }}
	get := func() string {
		t.Helper()
		img, err := cache.remote(t.Context(), "provider:tmdb", "/a.jpg", "poster", 0)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(img.Path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if get() != "first" || len(src.asks) != 1 {
		t.Fatal("not fetched once")
	}
	<-src.asks
	files, _ := filepath.Glob(filepath.Join(cache.Dir, "remote-*"))
	src.answers("second", nil)

	aged(t, files[0], RefreshAfter-time.Hour)
	if get() != "first" || len(src.asks) != 0 {
		t.Fatal("a recent image was asked again")
	}

	aged(t, files[0], RefreshAfter+time.Hour)
	src.answers("second", metadata.ErrUnavailable)
	if get() != "first" {
		t.Fatal("the old image is served meanwhile")
	}
	<-src.asks
	for len(cache.turn) > 0 {
		time.Sleep(time.Millisecond)
	}
	if get() != "first" || len(src.asks) != 0 {
		t.Fatal("a provider that is away was asked again at once")
	}

	src.answers("second", nil)
	cache.renewing.Clear()
	get()
	<-src.asks
	for end := time.Now().Add(5 * time.Second); get() != "second"; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never renewed")
		}
	}

	aged(t, files[0], KeptAtMost+time.Hour)
	cache.reached.Store(0)
	if cache.ForgetOld() != 0 {
		t.Fatal("images removed while the provider is out of reach")
	}
	cache.reached.Store(time.Now().UnixMilli())
	if cache.ForgetOld() != 1 {
		t.Fatal("an image kept for six months stays")
	}
}
