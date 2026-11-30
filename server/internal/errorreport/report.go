// Package errorreport builds the error reports a server may hand to the
// ProtoFlix project (ADR 0053), and remembers what the admin chose.
//
// A report is built field by field from an allowlist, never by cleaning a
// log line: a field that is not listed here never leaves, even if the logs
// gain it later. Free error text, paths, titles, e-mails, IPs, host names,
// exact times and every id (correlation, account, session, job, route) stay
// out. What is kept is shown to the admin before anything is done with it.
//
// Lot 0: the admin copies the report and pastes it where they like. Nothing
// is sent by the server.
package errorreport

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"protoflix/server/internal/platform/logging"
)

// Schema is the report format's version; it changes with the field list.
const Schema = 1

// Env describes the server: software and media engine, nothing of its owner.
type Env struct {
	Version  string
	Commit   string
	OS       string
	Arch     string
	Engine   string // "ffmpeg"
	EngineV  string // its version line
	Hardware string // the encoder of the hardware chain, if any
}

// Report is everything that would leave the server.
type Report struct {
	Schema      int       `json:"schema"`
	Fingerprint string    `json:"fingerprint"`
	Software    Software  `json:"software"`
	Engine      *Engine   `json:"engine,omitempty"`
	Level       string    `json:"level"`
	Component   string    `json:"component,omitempty"`
	Message     string    `json:"message"`
	Source      string    `json:"source,omitempty"`
	ErrorTypes  string    `json:"error_types,omitempty"`
	ErrorClass  string    `json:"error_class,omitempty"`
	FFmpeg      *FFmpegIn `json:"ffmpeg,omitempty"`
	Count       int       `json:"count"`
	FirstDay    string    `json:"first_day"`
	LastDay     string    `json:"last_day"`
}

// Software is the server's build.
type Software struct {
	Version string `json:"version"`
	Commit  string `json:"commit,omitempty"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
}

// Engine is the media engine.
type Engine struct {
	Name     string `json:"name"`
	Version  string `json:"version,omitempty"`
	Hardware string `json:"hardware,omitempty"`
}

// FFmpegIn is what an FFmpeg failure says, reduced.
type FFmpegIn struct {
	Command  string   `json:"command,omitempty"`
	ExitCode int      `json:"exit_code,omitempty"`
	Stderr   []string `json:"stderr,omitempty"`
}

// Build makes the report of one group of recent errors.
func Build(g logging.Group, env Env) Report {
	r := Report{
		Schema:      Schema,
		Fingerprint: g.ID,
		Software:    Software{Version: word(env.Version), Commit: word(env.Commit), OS: word(env.OS), Arch: word(env.Arch)},
		Level:       g.Level,
		Component:   word(g.Component),
		Message:     reduceLine(g.Message),
		Source:      codeSite(g.Source),
		Count:       g.Count,
		FirstDay:    g.FirstSeen.UTC().Format("2006-01-02"),
		LastDay:     g.LastSeen.UTC().Format("2006-01-02"),
	}
	if env.Engine != "" {
		r.Engine = &Engine{Name: word(env.Engine), Version: reduceLine(env.EngineV), Hardware: word(env.Hardware)}
	}
	if len(g.Samples) == 0 {
		return r
	}
	a := g.Samples[0].Attrs // the latest line
	r.ErrorTypes = typeList(a[logging.KeyErrorTypes])
	r.ErrorClass = word(a[logging.KeyErrorClass])
	if a[logging.KeyErrorDetail+".engine"] == "ffmpeg" {
		f := &FFmpegIn{Command: reduceCommand(a[logging.KeyErrorDetail+".command"]), Stderr: reduceStderr(a[logging.KeyErrorDetail+".stderr"])}
		if n, err := strconv.Atoi(a[logging.KeyErrorDetail+".exit_code"]); err == nil {
			f.ExitCode = n
		}
		r.FFmpeg = f
	}
	return r
}

var (
	wordRe = regexp.MustCompile(`^[A-Za-z0-9._+\-]{1,64}$`)
	siteRe = regexp.MustCompile(`^[A-Za-z0-9_.*()\[\]]{1,160} \([a-z0-9_]{1,40}/[A-Za-z0-9_]{1,60}\.go:[0-9]{1,6}\)$`)
	// appSiteRe: where an app failed (ADR 0053 § 5): its screen as a pattern
	// (/titre/{x}) or a Kotlin method, then its own code's file and line.
	// The screen: route words in lower case or {x} (what the web sends, never
	// an address's values), or an Android Class.method.
	appSiteRe  = regexp.MustCompile(`^((/([a-z][a-z-]{0,23}|\{x\})){1,8}|/|app|[A-Za-z_$][A-Za-z0-9_$]{0,60}\.[A-Za-z_$][A-Za-z0-9_$]{0,60}) \((assets/[A-Za-z0-9._-]{1,100}\.js:[0-9]{1,7}:[0-9]{1,7}|[A-Za-z0-9_$]{1,80}\.(kt|java):[0-9]{1,7}|app/(web|tv|mobile):0)\)$`)
	typeRe     = regexp.MustCompile(`^\*?\[?\]?[A-Za-z0-9_]{1,40}\.[A-Za-z0-9_]{1,60}$`)
	quotedRe   = regexp.MustCompile(`'[^']*'|"[^"]*"|‘[^’]*’|“[^”]*”`)
	ptrRe      = regexp.MustCompile(`0x[0-9a-fA-F]+`)
	emailRe    = regexp.MustCompile(`[^\s@]+@[^\s@]+\.[^\s@]+`)
	urlRe      = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.\-]*://\S+`)
	ipv4Re     = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}\b`)
	ipv6Re     = regexp.MustCompile(`(?i)\b[0-9a-f]{0,4}(:[0-9a-f]{0,4}){3,}\b`)
	longNumRe  = regexp.MustCompile(`\d{5,}`)
	filterPath = regexp.MustCompile(`(?i)\b(subtitles|fontsdir|filename|file|ass|movie|amovie|lut3d|haldclut)=[^:,;\[\] ]*`)
)

// word keeps a value made of one plain word, or nothing.
func word(s string) string {
	if wordRe.MatchString(s) {
		return s
	}
	return ""
}

// codeSite keeps "function (package/file.go:line)", the shape logging gives,
// or an app's place: its screen and the file and line of its own code.
func codeSite(s string) string {
	if siteRe.MatchString(s) || appSiteRe.MatchString(s) {
		return s
	}
	return ""
}

// typeList keeps "*pkg.Type > *pkg.Other", type names only.
func typeList(s string) string {
	var out []string
	for _, t := range strings.Split(s, " > ") {
		if typeRe.MatchString(strings.TrimSpace(t)) {
			out = append(out, strings.TrimSpace(t))
		}
	}
	return strings.Join(out, " > ")
}

// reduceLine takes out of a line of text what could describe its owner:
// quoted parts, URLs, e-mails, IPs, memory addresses and long numbers. A
// line that still holds a path separator is dropped whole ("").
func reduceLine(s string) string {
	s = strings.ToValidUTF8(strings.TrimSpace(s), "")
	s = urlRe.ReplaceAllString(s, "<url>")
	s = emailRe.ReplaceAllString(s, "<email>")
	s = quotedRe.ReplaceAllString(s, "<quoted>")
	s = ipv4Re.ReplaceAllString(s, "<ip>")
	s = ipv6Re.ReplaceAllString(s, "<ip>")
	s = ptrRe.ReplaceAllString(s, "<ptr>")
	s = longNumRe.ReplaceAllString(s, "<n>")
	if strings.ContainsAny(s, `/\`) {
		return ""
	}
	if len(s) > 200 {
		s = s[:200]
		s = strings.ToValidUTF8(s, "")
	}
	return s
}

// reduceStderr keeps FFmpeg's last lines, each reduced; dropped lines say so.
func reduceStderr(s string) []string {
	var out []string
	dropped := 0
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if r := reduceLine(l); r != "" {
			out = append(out, r)
		} else {
			dropped++
		}
	}
	if dropped > 0 {
		out = append(out, "<"+strconv.Itoa(dropped)+" line(s) left out: they named a path>")
	}
	if len(out) > 21 {
		out = out[len(out)-21:]
	}
	return out
}

// safeInputs are the inputs and outputs that name no file of the owner.
var safeInputs = map[string]bool{"fd:": true, "file:/dev/fd/3": true, "file:<input>": true, "pipe:0": true, "pipe:1": true, "pipe:3": true, "-": true}

// reduceCommand keeps FFmpeg's options: the input and outputs become
// <input> and <output>, filter values that could name a file are taken
// out, and any other word with a path separator or a strange character
// becomes <value>.
func reduceCommand(s string) string {
	toks := strings.Fields(s)
	if len(toks) == 0 {
		return ""
	}
	out := make([]string, 0, len(toks))
	for i, t := range toks {
		switch {
		case i == 0:
			out = append(out, "ffmpeg")
		case i > 0 && freeText(toks[i-1]):
			out = append(out, "<value>")
		case i > 0 && toks[i-1] == "-i":
			if safeInputs[t] || strings.HasPrefix(t, "testsrc") || strings.HasPrefix(t, "color=") {
				out = append(out, t)
			} else {
				out = append(out, "<input>")
			}
		case i == len(toks)-1 && !strings.HasPrefix(t, "-") && !safeInputs[t]:
			out = append(out, "<output>")
		default:
			t = filterPath.ReplaceAllString(t, "$1=<path>")
			graph := i > 0 && filterOpts[toks[i-1]]
			if !graph {
				t = quotedRe.ReplaceAllString(t, "<quoted>")
			}
			if !commandTok.MatchString(t) || strings.ContainsAny(t, `\@`) || strings.Contains(t, "/") && (!graph || pathLike.MatchString(t)) {
				t = "<value>"
			}
			out = append(out, t)
		}
	}
	return strings.Join(out, " ")
}

// freeText: the options whose value is free text or a file, never kept.
func freeText(opt string) bool {
	for _, p := range []string{"-metadata", "-attach", "-dump_attachment", "-hls_segment_filename", "-hls_base_url", "-master_pl_name",
		"-var_stream_map", "-progress", "-passlogfile", "-vstats_file", "-filter_script", "-filter_complex_script", "-headers", "-user_agent", "-referer"} {
		if opt == p || strings.HasPrefix(opt, p+":") {
			return opt != "-progress" // pipe:1, said below
		}
	}
	return false
}

var (
	commandTok = regexp.MustCompile(`^[A-Za-z0-9_:=.,%+\-<>\[\];'()*/]{1,600}$`)
	// In a filter graph a slash is a division (iw/ih, 24000/1001); one that
	// starts a value or comes twice in a word is a path.
	pathLike   = regexp.MustCompile(`(^|[=:,;'\[])/|//|/[A-Za-z0-9_.\-]*/`)
	filterOpts = map[string]bool{"-vf": true, "-af": true, "-filter_complex": true, "-filter:v": true, "-filter:a": true, "-lavfi": true}
)

// ErrInvalid: a report that is not what Build makes.
var ErrInvalid = errors.New("errorreport: not a report this server would build")

var (
	fingerprintRe = regexp.MustCompile(`^[0-9a-f]{16}$`)
	dayRe         = regexp.MustCompile(`^20[0-9]{2}-[01][0-9]-[0-3][0-9]$`)
)

// leftOut is the marker reduce leaves for stderr lines that named a path.
var leftOut = regexp.MustCompile(`^<[0-9]{1,6} line\(s\) left out: they named a path>$`)

// Validate checks a report received from elsewhere: every field must be one
// Build could have made, already reduced (its reducers leave it unchanged).
// The receiving side refuses anything else, so a modified client cannot
// make it store free text (ADR 0053 § 4).
func Validate(r Report) error {
	bad := func(field string) error { return fmt.Errorf("%w: %s", ErrInvalid, field) }
	switch {
	case r.Schema != Schema:
		return bad("schema")
	case !fingerprintRe.MatchString(r.Fingerprint):
		return bad("fingerprint")
	case word(r.Software.Version) != r.Software.Version || r.Software.Version == "",
		word(r.Software.Commit) != r.Software.Commit, word(r.Software.OS) != r.Software.OS, word(r.Software.Arch) != r.Software.Arch:
		return bad("software")
	case r.Level != "ERROR" && r.Level != "WARN":
		return bad("level")
	case word(r.Component) != r.Component:
		return bad("component")
	case r.Message == "" || reduceLine(r.Message) != r.Message:
		return bad("message")
	case r.Source != "" && codeSite(r.Source) != r.Source:
		return bad("source")
	case typeList(r.ErrorTypes) != r.ErrorTypes:
		return bad("error_types")
	case word(r.ErrorClass) != r.ErrorClass:
		return bad("error_class")
	case r.Count < 1 || r.Count > 1_000_000_000:
		return bad("count")
	case !dayRe.MatchString(r.FirstDay) || !dayRe.MatchString(r.LastDay) || r.LastDay < r.FirstDay:
		return bad("days")
	}
	if e := r.Engine; e != nil {
		if e.Name == "" || word(e.Name) != e.Name || reduceLine(e.Version) != e.Version || word(e.Hardware) != e.Hardware {
			return bad("engine")
		}
	}
	if f := r.FFmpeg; f != nil {
		if reduceCommand(f.Command) != f.Command || f.ExitCode < -1 || f.ExitCode > 255 || len(f.Stderr) > 21 {
			return bad("ffmpeg")
		}
		for _, l := range f.Stderr {
			// Only what reduceLine keeps, or the exact marker of lines left out: anything else would let a
			// forged report store free text (audit V1, 7.4).
			if l == "" || reduceLine(l) != l && !leftOut.MatchString(l) {
				return bad("ffmpeg.stderr")
			}
		}
	}
	return nil
}
