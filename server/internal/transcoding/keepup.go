package transcoding

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/platform/sharedfile"
)

// "Never pause" (Spec.KeepUp, an administrator's setting, off by default).
// A conversion measured slower than real time makes the player wait every
// few seconds. The Manager then lowers the picture's size for the rest of the
// session: it stops the run after its last whole segment and starts another
// there at the lower size, which writes its own init segment and continues
// the segment numbers. The playlist it serves joins both parts with a
// discontinuity: the player goes on without a new session, a seek or a word
// from the client. Only down, at most once per rung, never back up: a
// session that fell behind once would fall behind again.
//
// With ProtoFlix's FFmpeg (patches 0090 and 0091, Hardware.ResizeInRun), a
// run on the processor is not stopped: the Manager asks the run itself for
// the lower size from its next segment boundary (Resizer), and FFmpeg's own
// playlist marks the discontinuity and names the new init segment. Nothing is
// decoded again: 4.65-4.71 s from the decision until 6 s more of film were
// ready, against 8.43-8.58 s with the restart (Forrest 4K HDR10 on an old i5,
// engine/ffmpeg/README.md, P-2). Cards, HDR mapped to SDR (inRun), and
// FFmpegs without the patches keep the restart.

// Variables, so that tests can shrink the times.
var (
	// keepUpWindow: the speed is the media made over the wall time of the
	// last this much, without pauses.
	keepUpWindow = 20 * time.Second
	// A clear deficit is decided after keepUpQuick of measure, a small one
	// after keepUpSure. Under keepUpBelow, the player would wait sooner or
	// later; above, the measure's own noise.
	keepUpQuick   = 10 * time.Second
	keepUpSure    = 20 * time.Second
	keepUpClearly = 0.8
	keepUpBelow   = 0.97
	// keepUpTarget: the size chosen is forecast at least this fast, so that
	// the step is not taken twice for a forecast a little optimistic.
	keepUpTarget = 1.15
	// keepUpWorth: a step is taken when it is forecast to keep up, or at
	// least to halve the time the player waits (keepUpHalf). Otherwise the
	// wall is what does not shrink with the picture (decoding a 4K HEVC
	// source on a small old processor): the size is kept, as lowering it
	// would cost the picture and still leave the player waiting about as
	// much. On Zetta, Interstellar 4K HDR10 at 720p ran at 0.85×, forecast
	// 0.97× at 540p, measured 0.95 to 1.03× there: 8.1 s of waits in two
	// minutes instead of 19.3 s (engine/ffmpeg/README.md, « Jamais de pause »).
	keepUpWorth = 1.0
	keepUpHalf  = 0.5
	// keepUpFixed: without a forecast, the share of the work that does not
	// shrink with the picture (decoding the source, reading it).
	keepUpFixed = 0.35
	// keepUpSettle: after a new part's first segment, its first seconds
	// (decoding from the keyframe before the cut) are not measured.
	keepUpSettle = 4 * time.Second
)

type speedSample struct {
	at  time.Time
	pos time.Duration
}

// speedMeter measures a run's production speed over a sliding window of
// wall time. FFmpeg's own speed is an average since the start, its pauses
// included: no use to decide.
type speedMeter struct {
	samples []speedSample
}

func (m *speedMeter) reset() { m.samples = m.samples[:0] }

// add records where the output stood at a moment.
func (m *speedMeter) add(at time.Time, pos time.Duration) {
	if n := len(m.samples); n > 0 && (!at.After(m.samples[n-1].at) || pos < m.samples[n-1].pos) {
		m.reset() // a clock or a run that went back: start again
	}
	m.samples = append(m.samples, speedSample{at, pos})
	// Keep one sample at or before the window's start, so the span reaches it.
	cut := 0
	for i := range m.samples {
		if at.Sub(m.samples[i].at) >= keepUpWindow {
			cut = i
		}
	}
	m.samples = m.samples[cut:]
}

// speed is the media made per second of wall time over the window, and the
// wall time it covers.
func (m *speedMeter) speed() (float64, time.Duration) {
	if len(m.samples) < 2 {
		return 0, 0
	}
	first, last := m.samples[0], m.samples[len(m.samples)-1]
	span := last.at.Sub(first.at)
	if span <= 0 {
		return 0, 0
	}
	return float64(last.pos-first.pos) / float64(span), span
}

// behind: a speed measured over span says the conversion cannot keep up.
func behind(speed float64, span time.Duration) bool {
	switch {
	case span >= keepUpSure:
		return speed < keepUpBelow
	case span >= keepUpQuick:
		return speed < keepUpClearly
	}
	return false
}

// rungCost is a rung's cost, the planned size's being 1 when no forecast
// says: a fixed share, and the rest by the pixel.
func rungCost(rungs []Rung, i int) float64 {
	if rungs[i].Cost > 0 && rungs[0].Cost > 0 {
		return rungs[i].Cost / rungs[0].Cost
	}
	px0 := float64(rungs[0].Width * rungs[0].Height)
	if px0 <= 0 {
		return 1
	}
	return keepUpFixed + (1-keepUpFixed)*float64(rungs[i].Width*rungs[i].Height)/px0
}

// pickRung is the rung to step down to from current, at the speed measured
// there: the largest forecast to keep up, else the smallest. -1: none lower.
func pickRung(rungs []Rung, current int, measured float64) int {
	if current+1 >= len(rungs) {
		return -1
	}
	here := rungCost(rungs, current)
	for i := current + 1; i < len(rungs); i++ {
		if c := rungCost(rungs, i); c > 0 && measured*here/c >= keepUpTarget {
			return i
		}
	}
	return len(rungs) - 1
}

// worthIt: a step from speed to the forecast f keeps up, or at least halves
// the share of the time the player waits (1/speed - 1).
func worthIt(speed, f float64) bool {
	if f >= keepUpWorth {
		return true
	}
	if f <= 0 || speed <= 0 {
		return false
	}
	return 1/f-1 <= keepUpHalf*(1/speed-1)
}

// forecast is the speed expected at rung to, from that measured at current.
func forecast(rungs []Rung, current, to int, measured float64) float64 {
	c := rungCost(rungs, to)
	if c <= 0 {
		return 0
	}
	return measured * rungCost(rungs, current) / c
}

// playlistPart is what a part's playlist holds: its header up to the init
// segment, the init segment's tag, and its segments (each one's tags, then
// its URI).
type playlistPart struct {
	header  []string
	mapLine string
	segs    []playlistSeg
	ended   bool
}

type playlistSeg struct {
	tags []string
	uri  string
	dur  time.Duration
}

// parsePlaylist reads a playlist FFmpeg wrote.
func parsePlaylist(b []byte) playlistPart {
	var p playlistPart
	var tags []string
	var dur time.Duration
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "":
		case line == "#EXT-X-ENDLIST":
			p.ended = true
		case strings.HasPrefix(line, "#EXT-X-MAP:"):
			p.mapLine = line
		case strings.HasPrefix(line, "#EXTINF:"):
			v, _, _ := strings.Cut(strings.TrimPrefix(line, "#EXTINF:"), ",")
			if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 && !math.IsInf(f, 0) {
				dur = time.Duration(math.Round(f*1e6)) * time.Microsecond
			}
			tags = append(tags, line)
		case strings.HasPrefix(line, "#"):
			if p.mapLine == "" && len(p.segs) == 0 && len(tags) == 0 {
				p.header = append(p.header, line)
			} else {
				tags = append(tags, line)
			}
		default:
			p.segs = append(p.segs, playlistSeg{tags: tags, uri: line, dur: dur})
			tags, dur = nil, 0
		}
	}
	return p
}

// duration is the media time its segments hold.
func (p playlistPart) duration() time.Duration {
	var d time.Duration
	for _, s := range p.segs {
		d += s.dur
	}
	return d
}

// lastNumber is the number of its last segment (seg00042.m4s: 42), -1 when unknown.
func (p playlistPart) lastNumber() int {
	if len(p.segs) == 0 {
		return -1
	}
	u := p.segs[len(p.segs)-1].uri
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(u, "seg"), ".m4s"))
	if err != nil {
		return -1
	}
	return n
}

// joinPlaylist makes one playlist of the parts, in order: the first's header
// (its target duration the largest of all), then each part's init segment
// and segments, a discontinuity before each part after the first. Ended when
// the last part is.
func joinPlaylist(parts []playlistPart) []byte {
	if len(parts) == 0 {
		return nil
	}
	target := 0
	for _, p := range parts {
		for _, h := range p.header {
			if v, ok := strings.CutPrefix(h, "#EXT-X-TARGETDURATION:"); ok {
				if n, err := strconv.Atoi(v); err == nil {
					target = max(target, n)
				}
			}
		}
		for _, s := range p.segs {
			target = max(target, int(math.Ceil(s.dur.Seconds()-0.0005)))
		}
	}
	var b bytes.Buffer
	for _, h := range parts[0].header {
		if strings.HasPrefix(h, "#EXT-X-TARGETDURATION:") {
			h = "#EXT-X-TARGETDURATION:" + strconv.Itoa(target)
		}
		b.WriteString(h + "\n")
	}
	for i, p := range parts {
		if i > 0 {
			if len(p.segs) == 0 {
				break // its tags only with its first segment
			}
			b.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		if p.mapLine != "" {
			b.WriteString(p.mapLine + "\n")
		}
		for _, s := range p.segs {
			for _, t := range s.tags {
				b.WriteString(t + "\n")
			}
			b.WriteString(s.uri + "\n")
		}
	}
	if last := parts[len(parts)-1]; last.ended {
		b.WriteString("#EXT-X-ENDLIST\n")
	}
	return b.Bytes()
}

// keptSoundEnd: where the sound of the parts kept ends, read in the last
// segment of the last one (Part.SoundEnd).
func keptSoundEnd(dir string, kept []playlistPart) (time.Duration, bool) {
	if len(kept) == 0 {
		return 0, false
	}
	last := kept[len(kept)-1]
	_, uri, ok := strings.Cut(last.mapLine, `URI="`)
	uri, _, _ = strings.Cut(uri, `"`)
	if !ok || uri == "" || len(last.segs) == 0 {
		return 0, false
	}
	seg := last.segs[len(last.segs)-1].uri
	if filepath.Base(uri) != uri || filepath.Base(seg) != seg {
		return 0, false
	}
	at, err := soundEnd(filepath.Join(dir, uri), filepath.Join(dir, seg))
	return at, err == nil && at > 0
}

// writeFileAtomic replaces a file in one step, as a player may read it at any time.
func writeFileAtomic(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return sharedfile.Rename(tmp, path)
}

// keepUpCheck measures a run of a "never pause" session, and steps it down
// when it falls behind. true: the run was replaced, its watch ends.
func (m *Manager) keepUpCheck(e *entry, run Run, now time.Time, paused bool) bool {
	m.mu.Lock()
	spec, rung, settled := e.spec, e.rung, e.settled
	m.mu.Unlock()
	ku := spec.KeepUp
	if ku == nil || len(ku.Rungs) < 2 || spec.Follow != nil || spec.Encode == nil {
		return false
	}
	pos := run.Position()
	m.mu.Lock()
	if e.resizeStuck {
		m.mu.Unlock()
		return false
	}
	if e.resizeAt > 0 {
		// The run's own change is not made yet: what it writes until then is
		// still at the size before. Once there, its first seconds settle.
		if run.Offset()+pos >= e.resizeAt {
			e.resizeAt = 0
			e.settled = now.Add(keepUpSettle)
		}
		e.meter.reset()
		m.mu.Unlock()
		return false
	}
	m.mu.Unlock()
	if paused || pos <= 0 || now.Before(settled) {
		e.meter.reset()
		return false
	}
	e.meter.add(now, run.Offset()+pos)
	speed, span := e.meter.speed()
	if !behind(speed, span) {
		return false
	}
	to := pickRung(ku.Rungs, rung, speed)
	if to < 0 {
		return false // already the smallest: nothing more to give
	}
	if f := forecast(ku.Rungs, rung, to, speed); !worthIt(speed, f) {
		m.mu.Lock()
		said := e.noGain
		e.noGain = true
		m.mu.Unlock()
		if !said {
			m.o.Logger.Info("transcoding: never pause: behind, but no smaller size would keep up: the size is kept",
				slog.Float64("speed", math.Round(speed*100)/100), slog.Float64("forecast", math.Round(f*100)/100),
				slog.String("smallest", fmt.Sprintf("%dx%d", ku.Rungs[to].Width, ku.Rungs[to].Height)))
		}
		return false
	}
	if m.resizeInRun(e, run, to, speed) {
		return false // the same run goes on, smaller
	}
	return m.stepDown(e, run, to, speed)
}

// inRun marks a "never pause" spec whose size the engine can lower without
// stopping the run (Hardware.ResizeInRun): an encode on the processor, not a
// part continuing another. Burnt subtitles keep the restart: not tried.
//
// HDR mapped to SDR keeps it too unless FFmpeg takes the whole filter chain
// with the change (Hardware.ResizeGraph, patch 0103). Otherwise it only
// scales the output of our filters: zscale and the tones stay at the planned
// size, and the tones cost by the pixel. On the laptop (2 threads shared with another
// conversion), Forrest 4K HDR10 went on at 0.81-1.00× after the change
// within the run, against 1.01-1.32× after a restart, and its player waited
// twice as long (12 s against 4-6 s in 2 min); the change itself came no
// sooner there (7.0-7.4 s against 6.3-7.4 s). Without tones, both went on
// at the same speed (engine/ffmpeg/README.md, « Jamais de pause » dans la
// conversion).
func (m *Manager) inRun(spec Spec) Spec {
	if spec.KeepUp == nil {
		return spec
	}
	e := spec.Encode
	in := m.hardware.ResizeInRun && spec.Part == nil && spec.Follow == nil && !spec.Hybrid &&
		e != nil && e.Hardware == "" && !e.Hybrid && !e.HWDecode && e.BurnSubtitle == nil &&
		(m.hardware.ResizeGraph || !e.ToneMap && !e.SoftToneMap)
	graph := in && m.hardware.ResizeGraph
	if spec.KeepUp.InRun == in && spec.KeepUp.Graph == graph {
		return spec
	}
	ku := *spec.KeepUp // shared with the plan and the parts: a copy
	ku.InRun, ku.Graph = in, graph
	spec.KeepUp = &ku
	return spec
}

// resizeInRun asks the run itself for rung to's size, from its next segment
// boundary (engine/ffmpeg patches 0090 and 0091): nothing stops, nothing is
// decoded again, and its own playlist joins the sizes. false: not such a run,
// or the change could not be asked; the run is then replaced (stepDown).
func (m *Manager) resizeInRun(e *entry, run Run, to int, speed float64) bool {
	m.mu.Lock()
	spec, from := e.spec, e.rung
	m.mu.Unlock()
	rz, ok := run.(Resizer)
	if !ok || spec.KeepUp == nil || !spec.KeepUp.InRun {
		return false
	}
	rungs := spec.KeepUp.Rungs
	next := withRung(spec, to)
	at, err := rz.Resize(next.Encode.Width, next.Encode.Height, next.Encode.Bitrate)
	if err != nil {
		m.mu.Lock()
		changed := e.resizedInRun
		e.resizeStuck = changed
		m.mu.Unlock()
		if changed {
			// Its playlist already holds init1.mp4, which a part would
			// write again: the size is kept rather than the stream broken.
			m.o.Logger.Warn("transcoding: never pause: the size could not be lowered again in the run, kept", slog.Any("error", err))
			return true
		}
		m.o.Logger.Warn("transcoding: never pause: the size could not be lowered in the run, restarting it", slog.Any("error", err))
		return false
	}
	m.o.Logger.Info("transcoding: never pause: the conversion does not keep up, lower size in the run",
		slog.Float64("speed", math.Round(speed*100)/100),
		slog.String("from", fmt.Sprintf("%dx%d", rungs[from].Width, rungs[from].Height)),
		slog.String("to", fmt.Sprintf("%dx%d", rungs[to].Width, rungs[to].Height)),
		slog.Float64("forecast", math.Round(forecast(rungs, from, to, speed)*100)/100),
		slog.Duration("at", at))
	m.mu.Lock()
	e.spec, e.rung, e.resizeAt, e.resizedInRun = next, to, max(at, time.Nanosecond), true
	e.meter.reset()
	m.mu.Unlock()
	return true
}

// stepDown ends the run after its last whole segment and continues the
// playlist from there at rung to.
func (m *Manager) stepDown(e *entry, run Run, to int, speed float64) bool {
	m.mu.Lock()
	spec, part, from, kept, base := e.spec, e.part, e.rung, e.kept, e.base
	m.mu.Unlock()
	name := PlaylistPart(part)
	if b, err := sharedfile.ReadFile(filepath.Join(e.dir, name)); err != nil || len(parsePlaylist(b).segs) == 0 {
		return false // nothing whole yet: later
	}
	// Meanwhile the session is not over, and its playlist is the parts kept.
	m.mu.Lock()
	e.switching = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		e.switching = false
		m.mu.Unlock()
	}()
	// Stopped first, then read: what it lists then is final, and every
	// segment there is whole (temp_file). A player has seen no more.
	if a, ok := run.(Abandoner); ok {
		a.Abandon()
	} else {
		run.Stop()
	}
	<-run.Done()
	b, err := sharedfile.ReadFile(filepath.Join(e.dir, name))
	cur := parsePlaylist(b)
	last := cur.lastNumber()
	if err != nil || len(cur.segs) == 0 || last < 0 {
		m.o.Logger.Warn("transcoding: never pause: the playlist could not be read, the run is not continued", slog.Any("error", err))
		m.mu.Lock()
		e.failed = true
		m.mu.Unlock()
		return true
	}
	cur.ended = false
	kept = append(append([]playlistPart(nil), kept...), cur)
	cut := run.Offset() + cur.duration()
	rungs := spec.KeepUp.Rungs
	m.o.Logger.Info("transcoding: never pause: the conversion does not keep up, lower size",
		slog.Float64("speed", math.Round(speed*100)/100),
		slog.String("from", fmt.Sprintf("%dx%d", rungs[from].Width, rungs[from].Height)),
		slog.String("to", fmt.Sprintf("%dx%d", rungs[to].Width, rungs[to].Height)),
		slog.Float64("forecast", math.Round(forecast(rungs, from, to, speed)*100)/100),
		slog.Duration("at", cut))

	next := withRung(spec, to)
	next.Seek = cut
	next.Part = &Part{N: part + 1, FirstSegment: last + 1, TimeOffset: cut - base}
	m.mu.Lock()
	if e.closed {
		m.mu.Unlock()
		return true
	}
	e.kept = kept
	e.plSize = -1
	m.mu.Unlock()
	// Until the new part has a segment, the playlist is the parts kept: the
	// player plays them to their end and waits there.
	m.plMu.Lock()
	_ = writeFileAtomic(filepath.Join(e.dir, PlaylistName), joinPlaylist(kept))
	m.plMu.Unlock()

	nr, err := m.launchPart(e, next)
	if err != nil {
		// The same size again, rather than no picture at all.
		m.o.Logger.Warn("transcoding: never pause: the lower size did not start, same size again", slog.Any("error", err))
		next = withRung(spec, from)
		next.Seek, next.Part = cut, &Part{N: part + 1, FirstSegment: last + 1, TimeOffset: cut - base}
		to = from
		if nr, err = m.launchPart(e, next); err != nil {
			m.o.Logger.Warn("transcoding: never pause: the run could not be continued", slog.Any("error", err))
			m.mu.Lock()
			e.failed = true
			m.mu.Unlock()
			return true
		}
	}
	m.mu.Lock()
	if e.closed {
		m.mu.Unlock()
		nr.Stop()
		<-nr.Done()
		return true
	}
	e.run, e.spec, e.part, e.rung, e.runAt = nr, next, part+1, to, time.Now()
	e.settled = time.Now().Add(keepUpSettle)
	e.meter.reset()
	m.mu.Unlock()
	m.wg.Add(1)
	go m.watch(e, nr)
	return true
}

// launchPart starts a part and waits for its first segment.
func (m *Manager) launchPart(e *entry, spec Spec) (Run, error) {
	spec = m.inRun(spec) // a part is never resized in its run
	if spec.Part != nil && spec.Part.N > 0 && spec.Part.SoundEnd == 0 && spec.AudioIndex >= 0 {
		m.mu.Lock()
		kept := e.kept
		m.mu.Unlock()
		if at, ok := keptSoundEnd(e.dir, kept); ok {
			p := *spec.Part
			p.SoundEnd = at
			spec.Part = &p
		}
	}
	nr, err := m.engine.Start(m.ctx, spec, e.dir)
	if err != nil {
		return nil, err
	}
	wait := m.o.FirstOutput * 3
	ctx, cancel := context.WithTimeout(m.ctx, wait)
	defer cancel()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	name := filepath.Join(e.dir, PlaylistPart(spec.Part.N))
	for {
		if b, err := sharedfile.ReadFile(name); err == nil && len(parsePlaylist(b).segs) > 0 {
			return nr, nil
		}
		m.mu.Lock()
		closed := e.closed
		m.mu.Unlock()
		if closed {
			nr.Stop()
			<-nr.Done()
			return nil, ErrStart
		}
		select {
		case <-nr.Done():
			if b, err := sharedfile.ReadFile(name); err == nil && len(parsePlaylist(b).segs) > 0 {
				return nr, nil // a short end, already whole
			}
			if err := nr.Err(); err != nil {
				return nil, err
			}
			return nil, ErrStart
		case <-ctx.Done():
			nr.Stop()
			<-nr.Done()
			return nil, ErrStart
		case <-tick.C:
		}
	}
}

// withRung is the spec at a rung's size and bitrate.
func withRung(spec Spec, i int) Spec {
	if spec.Encode == nil || spec.KeepUp == nil || i < 0 || i >= len(spec.KeepUp.Rungs) {
		return spec
	}
	r := spec.KeepUp.Rungs[i]
	enc := *spec.Encode
	enc.Width, enc.Height, enc.Bitrate = r.Width, r.Height, r.Bitrate
	spec.Encode = &enc
	return spec
}

// joinedPlaylist writes the session's playlist from its parts, when the
// current part's has changed. Called with a session that has parts.
func (m *Manager) joinedPlaylist(e *entry) {
	m.mu.Lock()
	kept, part, dir, switching := e.kept, e.part, e.dir, e.switching || e.parked
	m.mu.Unlock()
	if switching {
		return // the playlist of the parts kept, written by stepDown or park
	}
	m.plMu.Lock()
	defer m.plMu.Unlock()
	info, err := sharedfile.Stat(filepath.Join(dir, PlaylistPart(part)))
	if err != nil {
		return
	}
	m.mu.Lock()
	same := e.plSize == info.Size() && e.plTime.Equal(info.ModTime()) && e.plPart == part
	m.mu.Unlock()
	if same {
		return
	}
	b, err := sharedfile.ReadFile(filepath.Join(dir, PlaylistPart(part)))
	if err != nil {
		return
	}
	if err := writeFileAtomic(filepath.Join(dir, PlaylistName), joinPlaylist(append(append([]playlistPart(nil), kept...), parsePlaylist(b)))); err != nil {
		m.o.Logger.Warn("transcoding: never pause: playlist not written", slog.Any("error", err))
		return
	}
	m.mu.Lock()
	e.plSize, e.plTime, e.plPart = info.Size(), info.ModTime(), part
	m.mu.Unlock()
}

// PlaylistSoundEnd: where the sound of a playlist's last segment ends, read
// in that segment and in the init segment of its last part, both in dir
// (Part.SoundEnd). A coordinator continuing a remote worker's playlist on
// another chain asks it (ADR 0020, step 3d).
func PlaylistSoundEnd(dir string, playlist []byte) (time.Duration, bool) {
	return keptSoundEnd(dir, []playlistPart{parsePlaylist(playlist)})
}
