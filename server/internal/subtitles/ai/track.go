package ai

import (
	"fmt"
	"math"
	"strings"
)

const (
	// joined: two passages of the same words this close, in ms, are one line, which
	// the film showed through a cut.
	joined = 800
	// The band reaches past the letters it hides by this much of the picture, in
	// hundredths: their outline, softened by old encodes, and what the search rounds.
	bandMarginX = 2.0
	bandMarginY = 2.0
	bandUnder   = 2.4 // the tail of a "y" has too few strokes to be found
)

var escapes = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// track writes the lines as WebVTT; nil when the model found none.
//
// Over a text burned into the picture, the cue says where the band goes that
// hides it: its settings give the bottom, the middle and the width, and a class
// its height in thousandths of the picture ("band082"), which WebVTT has no word
// for. ProtoFlix's players draw it; another one shows the line.
func track(lines []entry) []byte {
	var kept []entry
	for _, e := range lines {
		if !e.Done || e.Out == "" {
			continue
		}
		if n := len(kept); n > 0 && kept[n-1].Out == e.Out && e.StartMs-kept[n-1].EndMs <= joined {
			last := &kept[n-1]
			last.EndMs = max(last.EndMs, e.EndMs)
			if a, b := last.Place, e.Place; a != nil && b != nil {
				last.Place = &place{Top: min(a.Top, b.Top), Bottom: max(a.Bottom, b.Bottom), Left: min(a.Left, b.Left), Right: max(a.Right, b.Right)}
			}
			continue
		}
		kept = append(kept, e)
	}
	if len(kept) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, e := range kept {
		settings, text := "", escapes.Replace(e.Out)
		if p := e.Place; p != nil {
			bottom := min(p.Bottom+bandUnder, 100)
			high := bottom - max(p.Top-bandMarginY, 0)
			settings = fmt.Sprintf(" line:%.1f%%,end position:%.1f%%,center size:%.1f%% align:center",
				bottom, (p.Left+p.Right)/2, min(p.Right-p.Left+2*bandMarginX, 100))
			text = fmt.Sprintf("<c.bg_black.band%03d>%s</c>", int(math.Ceil(high*10-0.001)), text)
		}
		fmt.Fprintf(&b, "%s --> %s%s\n%s\n\n", clock(e.StartMs), clock(e.EndMs), settings, text)
	}
	return []byte(b.String())
}

func clock(ms int64) string {
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}
