package playback

import (
	"context"
	"log/slog"
	"strconv"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

// "Never pause": when a conversion is measured slower than real time, the
// server lowers the picture's size for the rest of the session rather than
// let the player wait every few seconds (transcoding/keepup.go measures and
// switches). An administrator's choice, off by default: no quality is given
// up unless asked.

// Settings of the server's playback when a conversion cannot keep up.
const (
	// WhenSlowBestQuality: the planned size, whatever the wait (the default).
	WhenSlowBestQuality = "best_quality"
	// WhenSlowNeverPause: a lower size, when the speed measured says so.
	WhenSlowNeverPause = "never_pause"
)

var errBadWhenSlow = &Error{"validation_failed", 422, "when_too_slow must be best_quality or never_pause"}

func cmpOr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// keepUpHeights: the sizes stepped down to, as a 16:9 picture's height. Each
// is about half the pixels of the one before, and x264's work goes with them.
var keepUpHeights = []int{720, 540}

// keepUpRungs lists the sizes a video encode may step down to, the planned
// one first; nil when there is none smaller. Their cost comes from the
// forecast when the processor does it all and was timed (forecast.go).
func keepUpRungs(in Input, v ma.Stream, t Track, maxW, maxH int) []transcoding.Rung {
	w, h := t.OutWidth, t.OutHeight
	if w <= 0 || h <= 0 || v.Width <= 0 || v.Height <= 0 {
		return nil
	}
	soft := in.Hardware.Name == "" && !t.HWDecode
	cost := func(w, h int) float64 {
		if !soft {
			return 0
		}
		if s := softwareSpeed(in.Hardware, v, w, h, t.ToneFilter, t.FasterEncode); s > 0 {
			return 1 / s
		}
		return 0
	}
	rungs := []transcoding.Rung{{Width: w, Height: h, Bitrate: t.OutBitrate, Cost: cost(w, h)}}
	eff := max(h, w*9/16)
	for _, target := range keepUpHeights {
		if target*10 > eff*9 {
			continue // not clearly smaller than the planned size
		}
		rw, rh := fit(v.Width, v.Height, maxW, maxH, target)
		if r := in.Hardware.MaxReduction; r > 0 && v.Width > rw*r {
			break // the hardware cannot bring it so low
		}
		last := rungs[len(rungs)-1]
		if rw*rh >= last.Width*last.Height {
			continue
		}
		rate := bitrateFor(max(rh, rw*9/16))
		if in.Hardware.Name != "" {
			rate = rate * 3 / 2 // as in Decide
		}
		rungs = append(rungs, transcoding.Rung{Width: rw, Height: rh, Bitrate: min(rate, last.Bitrate), Cost: cost(rw, rh)})
	}
	if len(rungs) < 2 {
		return nil
	}
	for _, r := range rungs {
		if r.Cost <= 0 { // all forecast, or none
			for i := range rungs {
				rungs[i].Cost = 0
			}
			break
		}
	}
	return rungs
}

// keepUp is what the engine is given for a plan: its rungs when the setting
// is on, nil otherwise.
func (s *Service) keepUp(ctx context.Context, p Plan) *transcoding.KeepUp {
	for _, t := range p.Tracks {
		if t.Kind != "video" || t.Action != "transcode" || len(t.KeepUp) < 2 {
			continue
		}
		v, err := s.store.WhenTooSlow(ctx)
		if err != nil {
			s.log.WarnContext(ctx, "playback: conversion setting unread, best quality kept", slog.Any("error", err))
			return nil
		}
		if v != WhenSlowNeverPause {
			return nil
		}
		return &transcoding.KeepUp{Rungs: t.KeepUp}
	}
	return nil
}

// Lowered is the picture's size since "never pause" lowered it.
type Lowered struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// loweredOf reads it from a run's state; nil when the size is the planned one.
func loweredOf(in transcoding.Info) *Lowered {
	if in.LoweredHeight <= 0 {
		return nil
	}
	return &Lowered{Width: in.LoweredWidth, Height: in.LoweredHeight}
}

// noteLowered records in the session's timeline each size it was lowered to, once.
func (s *Service) noteLowered(ctx context.Context, sessionID id.ID, positionMs int64, l *Lowered) {
	if l == nil {
		return
	}
	if prev, ok := s.lowered.Load(sessionID); ok && prev.(int) == l.Height {
		return
	}
	s.lowered.Store(sessionID, l.Height)
	s.note(ctx, sessionID, EventLowered, positionMs, strconv.Itoa(l.Width)+"x"+strconv.Itoa(l.Height))
	s.log.InfoContext(ctx, "playback: never pause lowered the size", slog.String("session", sessionID.String()),
		slog.Int("width", l.Width), slog.Int("height", l.Height), slog.Int64("position_ms", positionMs))
}
