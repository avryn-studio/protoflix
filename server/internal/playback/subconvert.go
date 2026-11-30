package playback

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// Subtitle files beside a film become WebVTT here, in plain Go: no process
// runs on a file anyone may have dropped in a folder, the result takes a few
// milliseconds, and it works on a server without FFmpeg. Text goes out with
// only the markup WebVTT and SRT share.

// convertSubtitle turns a subtitle file into WebVTT. codec is that of
// catalog.Sidecar. A file with nothing readable gives an empty, valid file.
func convertSubtitle(codec string, b []byte) []byte {
	text := decodeSubtitle(b)
	switch codec {
	case "webvtt":
		if strings.HasPrefix(text, "WEBVTT") {
			return []byte(strings.TrimRight(text, "\n") + "\n\n")
		}
		return []byte(writeCues(parseSRT(text)))
	case "ass", "ssa":
		return []byte(writeCues(parseASS(text)))
	}
	return []byte(writeCues(parseSRT(text)))
}

// decodeSubtitle gives UTF-8 with \n line ends. Files without a mark are
// UTF-8 or, for old French ones, Windows-1252: it is the common case, and
// anything else stays legible enough to notice.
func decodeSubtitle(b []byte) string {
	var s string
	switch {
	case len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF:
		s = strings.ToValidUTF8(string(b[3:]), "�")
	case len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE:
		s = decodeUTF16(b[2:], true)
	case len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF:
		s = decodeUTF16(b[2:], false)
	case utf8.Valid(b):
		s = string(b)
	default:
		s = decodeWindows1252(b)
	}
	s = strings.ReplaceAll(s, "\x00", "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func decodeUTF16(b []byte, little bool) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		if little {
			u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
		} else {
			u = append(u, uint16(b[i+1])|uint16(b[i])<<8)
		}
	}
	return string(utf16.Decode(u))
}

// windows1252 is the range where it differs from Latin-1.
var windows1252 = [32]rune{'€', '�', '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', '�', 'Ž', '�',
	'�', '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', '�', 'ž', 'Ÿ'}

func decodeWindows1252(b []byte) string {
	var out strings.Builder
	out.Grow(len(b) + len(b)/8)
	for _, c := range b {
		if c >= 0x80 && c < 0xA0 {
			out.WriteRune(windows1252[c-0x80])
		} else {
			out.WriteRune(rune(c))
		}
	}
	return out.String()
}

type subtitleCue struct {
	start, end time.Duration
	text       string
}

var (
	srtTiming = regexp.MustCompile(`^\s*(\d{1,4}):(\d{1,2}):(\d{1,2})[,.](\d{1,3})\s*-->\s*(\d{1,4}):(\d{1,2}):(\d{1,2})[,.](\d{1,3})`)
	onlyDigit = regexp.MustCompile(`^\s*\d+\s*$`)
)

// parseSRT is lenient: a missing number or blank line does not lose the
// cues around it. Lines outside a cue are ignored.
func parseSRT(text string) []subtitleCue {
	lines := strings.Split(text, "\n")
	var cues []subtitleCue
	for i := 0; i < len(lines); i++ {
		m := srtTiming.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		var body []string
		j := i + 1
		for ; j < len(lines); j++ {
			l := lines[j]
			if strings.TrimSpace(l) == "" || srtTiming.MatchString(l) {
				break
			}
			if onlyDigit.MatchString(l) && j+1 < len(lines) && srtTiming.MatchString(lines[j+1]) {
				break
			}
			body = append(body, l)
		}
		i = j - 1
		cues = append(cues, subtitleCue{srtTime(m[1:5]), srtTime(m[5:9]), strings.Join(body, "\n")})
	}
	return cues
}

func srtTime(p []string) time.Duration {
	h, _ := strconv.Atoi(p[0])
	m, _ := strconv.Atoi(p[1])
	s, _ := strconv.Atoi(p[2])
	ms, _ := strconv.Atoi((p[3] + "00")[:3]) // ",5" is half a second
	return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(s)*time.Second + time.Duration(ms)*time.Millisecond
}

var (
	assTime    = regexp.MustCompile(`^\s*(\d{1,4}):(\d{1,2}):(\d{1,2})\.(\d{1,3})\s*$`)
	assDrawing = regexp.MustCompile(`\\p[1-9]`)
)

// parseASS keeps the words and the timing; positions, fonts and effects are
// lost (subtitle_style_lost). Drawings are not text.
func parseASS(text string) []subtitleCue {
	var cues []subtitleCue
	inEvents := false
	start, end, body, fields := -1, -1, -1, 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			inEvents = strings.EqualFold(line, "[Events]")
			continue
		}
		if !inEvents {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "Format:"); ok {
			names := strings.Split(rest, ",")
			fields = len(names)
			for i, n := range names {
				switch strings.ToLower(strings.TrimSpace(n)) {
				case "start":
					start = i
				case "end":
					end = i
				case "text":
					body = i
				}
			}
			continue
		}
		rest, ok := strings.CutPrefix(line, "Dialogue:")
		if !ok || start < 0 || end < 0 || body != fields-1 {
			continue
		}
		parts := strings.SplitN(rest, ",", fields)
		if len(parts) != fields {
			continue
		}
		s, e := assTime.FindStringSubmatch(parts[start]), assTime.FindStringSubmatch(parts[end])
		if s == nil || e == nil || assDrawing.MatchString(parts[body]) {
			continue
		}
		cue := strings.NewReplacer(`\N`, "\n", `\n`, "\n", `\h`, " ").Replace(strings.TrimSpace(parts[body]))
		cues = append(cues, subtitleCue{srtTime(s[1:5]), srtTime(e[1:5]), cue})
	}
	// Styled files often list their lines by layer, not by time.
	slices.SortStableFunc(cues, func(a, b subtitleCue) int { return int((a.start - b.start) / time.Millisecond) })
	return cues
}

var (
	cueOverride = regexp.MustCompile(`\{[^}]*\}`)
	cueTag      = regexp.MustCompile(`</?[a-zA-Z][^<>]*>`) // "a < b > c" is text
	cueEntity   = regexp.MustCompile(`&(amp|lt|gt|nbsp|lrm|rlm);`)
	cueKeptTag  = map[string]string{"<b>": "<b>", "</b>": "</b>", "<i>": "<i>", "</i>": "</i>", "<u>": "<u>", "</u>": "</u>"}
)

// cleanCueText removes override codes and every tag but bold, italic and
// underline, and escapes the rest: the text of a file is never markup.
func cleanCueText(s string) string {
	s = cueOverride.ReplaceAllString(s, "")
	var out strings.Builder
	last := 0
	for _, loc := range cueTag.FindAllStringIndex(s, -1) {
		out.WriteString(escapeCue(s[last:loc[0]]))
		out.WriteString(cueKeptTag[strings.ToLower(strings.ReplaceAll(s[loc[0]:loc[1]], " ", ""))])
		last = loc[1]
	}
	out.WriteString(escapeCue(s[last:]))
	var lines []string
	for _, l := range strings.Split(out.String(), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

func escapeCue(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			if m := cueEntity.FindString(s[i:min(i+6, len(s))]); m != "" && strings.HasPrefix(s[i:], m) {
				out.WriteByte('&')
			} else {
				out.WriteString("&amp;")
			}
		case '<':
			out.WriteString("&lt;")
		case '>':
			out.WriteString("&gt;")
		default:
			out.WriteByte(s[i])
		}
	}
	return out.String()
}

func writeCues(cues []subtitleCue) string {
	var out strings.Builder
	out.WriteString("WEBVTT\n\n")
	for _, c := range cues {
		text := cleanCueText(c.text)
		if text == "" || c.end <= c.start {
			continue
		}
		out.WriteString(formatCueTime(c.start))
		out.WriteString(" --> ")
		out.WriteString(formatCueTime(c.end))
		out.WriteByte('\n')
		out.WriteString(text)
		out.WriteString("\n\n")
	}
	return out.String()
}
