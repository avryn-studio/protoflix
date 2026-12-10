package transcoding_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

// styledExtractor writes a script, the fonts asked for, and a stray file.
type styledExtractor struct {
	extractor
	styled  atomic.Int32
	release chan struct{}
}

func (e *styledExtractor) ExtractStyled(ctx context.Context, _ transcoding.SubtitleSource, fonts []int, dir string) error {
	e.styled.Add(1)
	if e.release != nil {
		<-e.release
	}
	if err := os.WriteFile(filepath.Join(dir, transcoding.StyledScript), []byte("[Script Info]\n"), 0o600); err != nil {
		return err
	}
	for _, n := range fonts {
		if err := os.WriteFile(filepath.Join(dir, transcoding.StyledFont(n)), []byte("font"), 0o600); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(dir, "stray.ttf"), []byte("x"), 0o600)
}

func TestStyledTakenOutOnceAndKept(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	ex := &styledExtractor{release: make(chan struct{})}
	c := cache(t, ex, transcoding.SubtitleOptions{Dir: dir})
	src := transcoding.SubtitleSource{FileID: id.New(), Size: 10, MTime: 20, Stream: 3, Others: []int{4}}
	var wg sync.WaitGroup
	got := make([]transcoding.StyledSubtitle, 3)
	for i := range got {
		wg.Go(func() {
			st, err := c.Styled(ctx, src, []int{5, 6})
			if err != nil {
				t.Error(err)
			}
			got[i] = st
		})
	}
	close(ex.release)
	wg.Wait()
	if ex.styled.Load() != 1 {
		t.Fatalf("%d runs for one track", ex.styled.Load())
	}
	st := got[0]
	if filepath.Base(st.Script) != transcoding.StyledScript || len(st.Fonts) != 2 {
		t.Fatalf("%+v", st)
	}
	entries, _ := os.ReadDir(filepath.Dir(st.Script))
	if len(entries) != 3 {
		t.Fatalf("only the script and the fonts asked are kept: %v", entries)
	}
	// After a restart: from the cache.
	c.Shutdown()
	ex2 := &styledExtractor{}
	c2 := cache(t, ex2, transcoding.SubtitleOptions{Dir: dir})
	if again, err := c2.Styled(ctx, src, []int{5, 6}); err != nil || again.Script != st.Script || ex2.styled.Load() != 0 {
		t.Fatalf("%+v %v, %d runs", again, err, ex2.styled.Load())
	}
	// An extractor without it: refused, nothing waits.
	if _, err := cache(t, &extractor{}, transcoding.SubtitleOptions{}).Styled(ctx, src, nil); err == nil {
		t.Fatal("styled without an extractor for it")
	}
}
