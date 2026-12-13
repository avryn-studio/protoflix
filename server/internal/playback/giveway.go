package playback

import (
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/yield"
)

// What the background is told of the playbacks, so that it gives way to them
// (ADR 0068, platform/yield).

// paceBegin: a playback starts. linked: its film comes from a linked server.
func (s *Service) paceBegin(r Record, m catalog.Playable, linked bool) {
	w := yield.Watch{ID: r.ID, Remote: linked || r.Network == string(identity.NetworkRemote), Converts: r.Mode == Transcode, Light: onlySound(r.Plan)}
	if r.Mode != Transcode {
		w.NeedBps = m.BitRate
	}
	if m.Arrival != nil {
		w.Arriving = m.Arrival.DownloadID
	}
	s.pace.Begin(w)
}

// paceBeat passes on what a player says of itself.
func (s *Service) paceBeat(r Record, positionMs int64, ev ProgressEvent) {
	b := yield.Beat{ID: r.ID, Remote: r.Network == string(identity.NetworkRemote), Light: onlySound(r.Plan), State: ev.State, BufferMs: -1,
		Position: time.Duration(positionMs) * time.Millisecond, Duration: time.Duration(r.DurationMs) * time.Millisecond,
		ThroughputBps: ev.ThroughputBps, NeedBps: currentRate(r.Plan)}
	if ev.BufferMs != nil {
		b.BufferMs = *ev.BufferMs
	}
	s.pace.Beat(b)
}

// onlySound: music, as its plan has no picture.
func onlySound(p Plan) bool {
	for _, t := range p.Tracks {
		if t.Kind == "video" {
			return false
		}
	}
	return len(p.Tracks) > 0
}

// paceConversion says where a session's conversion is.
func (s *Service) paceConversion(session id.ID) (yield.Conversion, bool) {
	if s.runner == nil {
		return yield.Conversion{}, false
	}
	in, ok := s.runner.Info(session)
	return yield.Conversion{Produced: in.Produced, Speed: in.Speed, Ended: in.Ended || in.Capped}, ok
}
