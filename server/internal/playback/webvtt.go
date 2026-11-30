package playback

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// shiftCues moves a WebVTT file back by offset, for a conversion that starts
// later in the film: the player's clock starts at 0 there. Cues already over
// are dropped; one under way starts at 0. The cue text is left as it is.
func shiftCues(b []byte, offset time.Duration) []byte {
	if offset <= 0 {
		return b
	}
	var out strings.Builder
	out.Grow(len(b))
	for _, block := range strings.Split(string(b), "\n\n") {
		if strings.TrimSpace(block) == "" {
			continue
		}
		lines := strings.Split(block, "\n")
		at := -1
		for i := 0; i < len(lines) && i < 2; i++ {
			if strings.Contains(lines[i], "-->") {
				at = i
				break
			}
		}
		if at >= 0 {
			line, keep := shiftTiming(lines[at], offset)
			if !keep {
				continue
			}
			lines[at] = line
		}
		out.WriteString(strings.Join(lines, "\n"))
		out.WriteString("\n\n")
	}
	return []byte(out.String())
}

// shiftTiming rewrites "start --> end settings"; false drops the cue.
func shiftTiming(line string, offset time.Duration) (string, bool) {
	left, right, ok := strings.Cut(line, "-->")
	if !ok {
		return "", false
	}
	right = strings.TrimLeft(right, " \t")
	endText, settings, _ := strings.Cut(right, " ")
	start, ok1 := parseCueTime(strings.TrimSpace(left))
	end, ok2 := parseCueTime(endText)
	if !ok1 || !ok2 || end <= offset {
		return "", false
	}
	out := formatCueTime(max(start-offset, 0)) + " --> " + formatCueTime(end-offset)
	if settings != "" {
		out += " " + settings
	}
	return out, true
}

// parseCueTime reads "MM:SS.mmm" or "HH:MM:SS.mmm".
func parseCueTime(s string) (time.Duration, bool) {
	clock, frac, ok := strings.Cut(s, ".")
	if !ok || len(frac) != 3 {
		return 0, false
	}
	ms, err := strconv.Atoi(frac)
	if err != nil || ms < 0 {
		return 0, false
	}
	parts := strings.Split(clock, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	total := 0
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 1_000_000 {
			return 0, false
		}
		total = total*60 + n
	}
	return time.Duration(total)*time.Second + time.Duration(ms)*time.Millisecond, true
}

func formatCueTime(d time.Duration) string {
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}
