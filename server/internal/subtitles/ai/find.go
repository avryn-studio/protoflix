package ai

import (
	"bytes"
	"context"
	"errors"
	"image"
	"os"
	"regexp"
	"strings"
	"time"

	"protoflix/server/internal/subtitles/burned"
)

const (
	// maxLines is more than any film says; a crafted one is cut there.
	maxLines = 6000
	// A track's pictures are read at this size, the shape of nearly every canvas.
	canvasWide = 1280
	canvasHigh = 720
	inkFrom    = 60 // a point this bright is written on
	inkMargin  = 12
)

// find looks for the lines, on this server alone.
func (s *Service) find(ctx context.Context, st *state, progress func(float64)) error {
	if s.o.Engine == nil {
		return Failed("ai_no_engine")
	}
	st.Entries, st.Lines = nil, 0
	length := time.Duration(st.DurationMs) * time.Millisecond
	var err error
	switch st.Source {
	case SourceBurned:
		err = s.findBurned(ctx, st, length, progress)
	case SourcePicture:
		err = s.findPictures(ctx, st, length)
	default:
		err = s.findText(ctx, st, length)
	}
	if err != nil {
		return err
	}
	if st.Lines = len(st.Entries); st.Lines == 0 {
		return Failed("ai_no_lines")
	}
	st.Estimate = estimate(st.Entries)
	st.Status, st.Code = statusReady, ""
	return s.keep(st)
}

func (s *Service) findBurned(ctx context.Context, st *state, length time.Duration, progress func(float64)) error {
	f := burned.Finder{Wide: st.Wide, High: st.High}
	n, whole := 0, length.Seconds()*burned.PerSecond
	err := s.o.Engine.BottomPictures(ctx, st.Root, st.RelPath, st.Stream, burned.Width*burned.Detail, burned.Height*burned.Detail,
		burned.PerSecond, burned.Share, length, func(frame []byte) {
			f.Add(frame)
			if n++; whole > 0 && n%(burned.PerSecond*30) == 0 {
				progress(min(float64(n)/whole, 1))
			}
		})
	if err != nil {
		return err
	}
	row := func(r int) float64 { return 100 * (1 - burned.Share + burned.Share*float64(r)/burned.Height) }
	for _, p := range f.Found() {
		at := &place{Top: row(p.Top), Bottom: row(p.Bottom), Left: 100 * float64(p.Left) / burned.Width, Right: 100 * float64(p.Right) / burned.Width}
		if err := s.add(st, entry{StartMs: p.StartMs, EndMs: p.EndMs, Place: at}, p.Picture); err != nil {
			return err
		}
	}
	return nil
}

// add numbers a line and keeps it with its picture.
func (s *Service) add(st *state, e entry, jpeg []byte) error {
	if len(st.Entries) == maxLines {
		return nil
	}
	if e.Wide, e.High = sizeOf(jpeg); e.Wide == 0 {
		return errors.New("ai: a picture could not be made")
	}
	e.N = len(st.Entries) + 1
	if err := os.WriteFile(s.picture(st, e.N), jpeg, 0o600); err != nil {
		if os.IsNotExist(err) {
			return errForgotten // its folder went
		}
		return err
	}
	st.Entries = append(st.Entries, e)
	return nil
}

func (s *Service) findPictures(ctx context.Context, st *state, length time.Duration) error {
	pictures := map[int][]byte{} // by frame, the empty ones left out
	shown, err := s.o.Engine.SubtitlePictures(ctx, st.Root, st.RelPath, st.Stream, canvasWide, canvasHigh, length, func(n int, frame []byte) {
		if len(pictures) < 2*maxLines { // each comes twice: before and after what changes
			if j := ink(frame); j != nil {
				pictures[n] = j
			}
		}
	})
	if err != nil {
		return err
	}
	var last []byte
	for n, c := range shown {
		j := pictures[n]
		if j == nil || c.EndMs <= c.StartMs {
			continue
		}
		if k := len(st.Entries); k > 0 && bytes.Equal(j, last) && c.StartMs <= st.Entries[k-1].EndMs {
			st.Entries[k-1].EndMs = c.EndMs // the same picture sent again goes on
			continue
		}
		if err := s.add(st, entry{StartMs: c.StartMs, EndMs: c.EndMs}, j); err != nil {
			return err
		}
		last = j
	}
	return nil
}

// ink cuts a subtitle's picture to what is written on it; nil when nothing is.
func ink(frame []byte) []byte {
	left, top, right, bottom := canvasWide, canvasHigh, -1, -1
	for y := range canvasHigh {
		for x, v := range frame[y*canvasWide : (y+1)*canvasWide] {
			if v >= inkFrom {
				left, right, top, bottom = min(left, x), max(right, x), min(top, y), max(bottom, y)
			}
		}
	}
	if right < 0 {
		return nil
	}
	canvas := &image.Gray{Pix: frame, Stride: canvasWide, Rect: image.Rect(0, 0, canvasWide, canvasHigh)}
	cut := image.Rect(left-inkMargin, top-inkMargin, right+1+inkMargin, bottom+1+inkMargin)
	return burned.JPEG(canvas.SubImage(cut.Intersect(canvas.Rect)))
}

// markup is what SubRip and SSA put around words.
var markup = regexp.MustCompile(`</?[a-zA-Z][^>]*>|\{\\[^}]*\}`)

func (s *Service) findText(ctx context.Context, st *state, length time.Duration) error {
	cues, err := s.o.Engine.SubtitleCues(ctx, st.Root, st.RelPath, st.Stream, length+10*time.Minute)
	if err != nil {
		return err
	}
	for _, c := range cues {
		text := strings.TrimSpace(markup.ReplaceAllString(c.Text, ""))
		if text == "" || c.EndMs <= c.StartMs || len(text) > 2000 {
			continue
		}
		if len(st.Entries) == maxLines {
			break
		}
		st.Entries = append(st.Entries, entry{N: len(st.Entries) + 1, StartMs: c.StartMs, EndMs: c.EndMs, Text: text})
	}
	return nil
}
