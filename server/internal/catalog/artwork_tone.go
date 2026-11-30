package catalog

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg" // provider images
	_ "image/png"  // provider images
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"time"

	"protoflix/server/internal/platform/id"
)

const (
	// toneGrid is how many points of an image are read per side: the colour and
	// the framing do not need more.
	toneGrid = 64
	// toneMaxPixels refuses to decode more than a provider's original can be.
	toneMaxPixels = 40_000_000
	// Quiet images have nothing to frame on.
	toneMinContrast = 1e-4
)

// toneSlots bounds simultaneous decoding: a page asks for dozens of images at
// once, and what is skipped now is done the next time.
var toneSlots = make(chan struct{}, 2)

// ImageTone is what was worked out from an image.
type ImageTone struct {
	Color  string  // #rrggbb
	FocusX float64 // 0..1, where the contrasts gather; an estimate
}

// analyzeImage reads the tone of an image; false when it cannot be decoded (its
// format, as webp, or no opaque point).
func analyzeImage(data []byte) (ImageTone, bool) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > toneMaxPixels {
		return ImageTone{}, false
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return ImageTone{}, false
	}
	b := img.Bounds()
	w, h := min(toneGrid, b.Dx()), min(toneGrid, b.Dy())

	type bin struct {
		weight  float64
		r, g, b float64
		n       float64
	}
	var bins [4096]bin
	luma := make([]float64, w*h) // < 0: transparent
	opaque := false
	for y := range h {
		for x := range w {
			cr, cg, cb, ca := img.At(b.Min.X+(2*x+1)*b.Dx()/(2*w), b.Min.Y+(2*y+1)*b.Dy()/(2*h)).RGBA()
			if ca < 0x8000 {
				luma[y*w+x] = -1
				continue
			}
			opaque = true
			// RGBA is premultiplied, on 16 bits.
			r, g, bl := float64(cr)*255/float64(ca), float64(cg)*255/float64(ca), float64(cb)*255/float64(ca)
			l := 0.2126*r + 0.7152*g + 0.0722*bl
			luma[y*w+x] = l
			hi, lo := max(r, g, bl), min(r, g, bl)
			weight := 1.0
			if hi > 0 {
				weight += 2 * (hi - lo) / hi // a colour says more than a grey
			}
			if l < 24 || l > 235 {
				weight *= 0.25 // black bars and white margins are not the image
			}
			c := &bins[int(r)>>4<<8|int(g)>>4<<4|int(bl)>>4]
			c.weight += weight
			c.r, c.g, c.b, c.n = c.r+r, c.g+g, c.b+bl, c.n+1
		}
	}
	if !opaque {
		return ImageTone{}, false
	}
	best := 0
	for i := range bins {
		if bins[i].weight > bins[best].weight {
			best = i
		}
	}
	top := bins[best]
	tone := ImageTone{Color: fmt.Sprintf("#%02x%02x%02x", int(top.r/top.n+0.5), int(top.g/top.n+0.5), int(top.b/top.n+0.5)), FocusX: 0.5}

	// Squared, so a sharp subject outweighs a soft background spread wide.
	var sum, moment float64
	for y := range h - 1 {
		for x := range w - 1 {
			l, right, down := luma[y*w+x], luma[y*w+x+1], luma[(y+1)*w+x]
			if l < 0 || right < 0 || down < 0 {
				continue
			}
			e := (math.Abs(l-right) + math.Abs(l-down)) / 510
			e *= e
			sum += e
			moment += e * (float64(x) + 0.5) / float64(w-1)
		}
	}
	if sum/float64(w*h) > toneMinContrast {
		tone.FocusX = math.Round(max(0, min(1, moment/sum))*1000) / 1000
	}
	return tone, true
}

// noteTone works out the tone of an image once. Best effort: the image is served
// either way, and a client falls back on its own tint and a centred frame.
func (s *Service) noteTone(ctx context.Context, a ArtworkRef, path string) {
	if a.Analyzed {
		return
	}
	select {
	case toneSlots <- struct{}{}:
		defer func() { <-toneSlots }()
	default:
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	tone, _ := analyzeImage(data) // undecodable: noted too, not to try again
	if err := s.store.SetArtworkTone(context.WithoutCancel(ctx), a.ID, a.Path, tone, time.Now().UTC()); err != nil {
		slog.Default().Warn("artwork: tone not kept", slog.Any("error", err))
	}
}

// AnalyzeCachedArtwork goes once over images already in the cache: their clients
// keep them for good and will not ask again. Images never fetched wait for their
// first use.
func (s *Service) AnalyzeCachedArtwork(ctx context.Context, cache *ArtworkCache) (int, error) {
	if cache == nil {
		return 0, nil
	}
	done := 0
	var after id.ID
	for {
		page, err := s.store.ArtworkToAnalyze(ctx, after, 200)
		if err != nil || len(page) == 0 {
			return done, err
		}
		for _, a := range page {
			after = a.ID
			files, err := filepath.Glob(filepath.Join(cache.Dir, hex.EncodeToString(a.ID.Bytes())+"*"))
			if err != nil || len(files) == 0 {
				continue
			}
			s.noteTone(ctx, a, files[0])
			done++
			select {
			case <-ctx.Done():
				return done, ctx.Err()
			case <-time.After(50 * time.Millisecond): // beside a film being played
			}
		}
	}
}
