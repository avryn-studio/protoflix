package workerapi

import (
	"bufio"
	"bytes"
	"math"
	"strconv"
	"strings"
	"time"
)

// legList is what one leg of a remote conversion has listed: its header, then
// its body as lines (init segments, tags, segment names), cut after the last
// segment the coordinator holds (ADR 0020, step 3d).
type legList struct {
	header []string
	body   []string
	segs   []legSeg
	target int  // its target duration, in seconds
	ended  bool // its playlist is over, and every segment is here
}

type legSeg struct {
	name string
	n    int // its number (seg42.m4s: 42)
	dur  time.Duration
}

// segNumber: seg00042.m4s → 42; -1 for another name.
func segNumber(name string) int {
	d, ok := strings.CutPrefix(name, "seg")
	if !ok {
		return -1
	}
	d, ok = strings.CutSuffix(d, ".m4s")
	if !ok || d == "" {
		return -1
	}
	n, err := strconv.Atoi(d)
	if err != nil || n < 0 {
		return -1
	}
	return n
}

// mapURI: the init segment an #EXT-X-MAP line names, "" when none.
func mapURI(line string) string {
	_, uri, ok := strings.Cut(line, `URI="`)
	if !ok {
		return ""
	}
	uri, _, _ = strings.Cut(uri, `"`)
	return uri
}

// parseLeg reads a leg's playlist as its worker sent it. rename gives the
// coordinator's name of each init segment; have says whether a file is here.
// The body stops before the first segment, or init segment, not here: a
// player is never told of a file it cannot have.
func parseLeg(b []byte, rename func(string) string, have func(string) bool) legList {
	var l legList
	var pending []string
	var dur time.Duration
	inBody, complete := false, true
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "":
		case line == "#EXT-X-ENDLIST":
			l.ended = complete
		case strings.HasPrefix(line, "#EXT-X-TARGETDURATION:"):
			if n, err := strconv.Atoi(strings.TrimPrefix(line, "#EXT-X-TARGETDURATION:")); err == nil {
				l.target = max(l.target, n)
			}
			if !inBody {
				l.header = append(l.header, line)
			}
		case strings.HasPrefix(line, "#EXT-X-MAP:"):
			inBody = true
			uri := mapURI(line)
			name := rename(uri)
			if name == "" || !have(name) {
				return l.stop()
			}
			pending = append(pending, strings.Replace(line, `URI="`+uri+`"`, `URI="`+name+`"`, 1))
		case strings.HasPrefix(line, "#EXTINF:"):
			inBody = true
			v, _, _ := strings.Cut(strings.TrimPrefix(line, "#EXTINF:"), ",")
			if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 && !math.IsInf(f, 0) {
				dur = time.Duration(math.Round(f*1e6)) * time.Microsecond
			}
			pending = append(pending, line)
		case strings.HasPrefix(line, "#"):
			if !inBody {
				l.header = append(l.header, line)
				continue
			}
			pending = append(pending, line)
		default:
			n := segNumber(line)
			if n < 0 || !have(line) {
				complete = false
				return l.stop()
			}
			l.body = append(l.body, pending...)
			l.body = append(l.body, line)
			l.segs = append(l.segs, legSeg{name: line, n: n, dur: dur})
			pending, dur = nil, 0
		}
	}
	return l
}

// stop: the leg as it stands, not over.
func (l legList) stop() legList {
	l.ended = false
	return l
}

func (l legList) duration() time.Duration {
	var d time.Duration
	for _, s := range l.segs {
		d += s.dur
	}
	return d
}

// joinLegs makes the playlist the player reads: the first leg's header, the
// largest target duration of all, then each leg's body, a discontinuity
// before each leg after the first, as the "never pause" parts are joined
// (transcoding/keepup.go). Over when the last leg is.
func joinLegs(legs []legList) []byte {
	if len(legs) == 0 {
		return nil
	}
	target := 0
	for _, l := range legs {
		target = max(target, l.target)
		for _, s := range l.segs {
			target = max(target, int(math.Ceil(s.dur.Seconds()-0.0005)))
		}
	}
	var b bytes.Buffer
	for _, h := range legs[0].header {
		if strings.HasPrefix(h, "#EXT-X-TARGETDURATION:") {
			h = "#EXT-X-TARGETDURATION:" + strconv.Itoa(target)
		}
		b.WriteString(h + "\n")
	}
	wrote := false
	for i, l := range legs {
		if len(l.segs) == 0 {
			continue // nothing of it: a leg that failed at once, or not begun
		}
		if i > 0 && b.Len() > 0 && wrote {
			b.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		for _, line := range l.body {
			b.WriteString(line + "\n")
		}
		wrote = true
	}
	if last := legs[len(legs)-1]; last.ended && len(last.segs) > 0 {
		b.WriteString("#EXT-X-ENDLIST\n")
	}
	return b.Bytes()
}
