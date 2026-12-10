package transcoding

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Styled subtitles (V2, 2026-12-10): an ASS/SSA track drawn into the picture
// by libass, with its positions, styles and effects, in the file's own fonts.
// The script and the fonts are taken out of the file once, in one read of it,
// and kept beside the WebVTT tracks: a jump or a second viewing starts at once.

// StyledSubtitle is a track ready for libass: its script, and the fonts
// attached to its file. Paths in the cache: the engine copies them into the
// folder of its run before it starts.
type StyledSubtitle struct {
	Script string
	Fonts  []string
}

// StyledExtractor writes the track's script as dir/StyledScript and each
// attachment of fonts as dir/StyledFont(n), n its stream number.
type StyledExtractor interface {
	ExtractStyled(ctx context.Context, src SubtitleSource, fonts []int, dir string) error
}

const (
	// StyledScript is the script's name, in the cache and in a run's folder.
	StyledScript = "styled.ass"
	// StyledFonts is the folder of the fonts in a run's folder.
	StyledFonts  = "fonts"
	styledSuffix = ".styled"
	// maxFonts bounds the attachments taken: typeset releases carry ten to
	// forty; a crafted file must not write thousands of files.
	maxFonts = 200
)

// StyledFont names the file of the attachment of stream n. The name inside
// the file is not used: it comes from whoever made the file (paths, "..").
func StyledFont(n int) string { return fmt.Sprintf("font-%d.ttf", n) }

// Styled returns a track's script and fonts, taking them out of the file
// first if needed. Unlike Read, it waits for the end: libass needs the whole
// script. fonts are the file's font attachments (stream numbers).
func (c *SubtitleCache) Styled(ctx context.Context, src SubtitleSource, fonts []int) (StyledSubtitle, error) {
	ex, ok := c.extractor.(StyledExtractor)
	if !ok {
		return StyledSubtitle{}, ErrFailed
	}
	if len(fonts) > maxFonts {
		fonts = fonts[:maxFonts]
	}
	src.Others = nil
	key := subtitleKey(src) + styledSuffix
	final := filepath.Join(c.o.Dir, key)
	if st, ok := readStyled(final); ok {
		return st, nil
	}
	c.mu.Lock()
	job := c.jobs[key]
	if job == nil {
		if st, ok := readStyled(final); ok {
			c.mu.Unlock()
			return st, nil
		}
		if f, ok := c.failed[key]; ok {
			if time.Since(f.at) < c.o.RetryAfter {
				c.mu.Unlock()
				return StyledSubtitle{}, f.err
			}
			delete(c.failed, key)
		}
		if c.ctx.Err() != nil {
			c.mu.Unlock()
			return StyledSubtitle{}, c.ctx.Err()
		}
		job = &subtitleJob{done: make(chan struct{})}
		c.jobs[key] = job
		c.wg.Add(1)
		go c.extractStyled(ex, src, fonts, key, job)
	}
	c.mu.Unlock()
	select {
	case <-job.done:
	case <-ctx.Done():
		return StyledSubtitle{}, ctx.Err()
	}
	if job.err != nil {
		return StyledSubtitle{}, job.err
	}
	if st, ok := readStyled(final); ok {
		return st, nil
	}
	return StyledSubtitle{}, ErrFailed
}

func (c *SubtitleCache) extractStyled(ex StyledExtractor, src SubtitleSource, fonts []int, key string, job *subtitleJob) {
	defer c.wg.Done()
	err := c.runStyled(ex, src, fonts, key)
	c.mu.Lock()
	delete(c.jobs, key)
	if err != nil && c.ctx.Err() == nil {
		if len(c.failed) >= maxFailedKept {
			clear(c.failed)
		}
		c.failed[key] = subtitleFailure{at: time.Now(), err: err}
	}
	c.mu.Unlock()
	job.err = err
	close(job.done)
	if err == nil {
		c.evict()
	}
}

func (c *SubtitleCache) runStyled(ex StyledExtractor, src SubtitleSource, fonts []int, key string) error {
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-c.ctx.Done():
		return c.ctx.Err()
	}
	ctx, cancel := context.WithTimeout(c.ctx, c.o.Timeout)
	defer cancel()
	job := filepath.Join(c.o.Dir, key+jobSuffix)
	_ = os.RemoveAll(job)
	if err := os.Mkdir(job, 0o700); err != nil {
		return fmt.Errorf("%w: %v", ErrFailed, err)
	}
	defer os.RemoveAll(job)
	if err := ex.ExtractStyled(ctx, src, fonts, job); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%w: %v", ErrFailed, err)
	}
	if st, err := os.Stat(filepath.Join(job, StyledScript)); err != nil || st.Size() == 0 {
		return fmt.Errorf("%w: no script", ErrFailed)
	}
	// Only what was asked for goes into the cache.
	entries, err := os.ReadDir(job)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrFailed, err)
	}
	keep := []string{StyledScript}
	for _, n := range fonts {
		keep = append(keep, StyledFont(n))
	}
	for _, d := range entries {
		if !slices.Contains(keep, d.Name()) || !d.Type().IsRegular() {
			_ = os.RemoveAll(filepath.Join(job, d.Name()))
		}
	}
	if err := os.Rename(job, filepath.Join(c.o.Dir, key)); err != nil {
		return fmt.Errorf("%w: %v", ErrFailed, err)
	}
	return nil
}

// readStyled lists a finished track and marks its use, for eviction.
func readStyled(dir string) (StyledSubtitle, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return StyledSubtitle{}, false
	}
	st := StyledSubtitle{}
	for _, d := range entries {
		switch name := d.Name(); {
		case name == StyledScript:
			st.Script = filepath.Join(dir, name)
		case strings.HasPrefix(name, "font-"):
			st.Fonts = append(st.Fonts, filepath.Join(dir, name))
		}
	}
	if st.Script == "" {
		return StyledSubtitle{}, false
	}
	if info, err := os.Stat(dir); err == nil && time.Since(info.ModTime()) > touchEvery {
		now := time.Now()
		_ = os.Chtimes(dir, now, now)
	}
	return st, true
}
