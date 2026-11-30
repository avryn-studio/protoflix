package ffmpeg

import (
	"errors"
	"log/slog"
	"os/exec"
	"strings"

	"protoflix/server/internal/transcoding"
)

// Failure is an FFmpeg run that ended in error. Its message is the one the
// server always gave (the kind, then the first line FFmpeg wrote); the log
// line also gets, through LogDetail, the command (the input's path masked)
// and the end of stderr, which is where FFmpeg says what really went wrong.
// None of it reaches an API answer: playback maps the kind to a code.
type Failure struct {
	kind     error // transcoding.ErrFailed or transcoding.ErrUnreadable
	cause    error // the exec error: exit status, signal…
	first    string
	args     []string
	exitCode int
	stderr   string
}

func (f *Failure) Error() string {
	if f.first == "" {
		return f.kind.Error() + ": " + f.cause.Error()
	}
	return f.kind.Error() + ": " + f.first
}

func (f *Failure) Unwrap() []error { return []error{f.kind, f.cause} }

// LogDetail implements logging.Detailed.
func (f *Failure) LogDetail() []slog.Attr {
	as := []slog.Attr{slog.String("engine", "ffmpeg"), slog.String("command", strings.Join(f.args, " "))}
	if f.exitCode != 0 {
		as = append(as, slog.Int("exit_code", f.exitCode))
	} else if f.cause != nil {
		as = append(as, slog.String("exit", f.cause.Error()))
	}
	if f.stderr != "" {
		as = append(as, slog.String("stderr", f.stderr))
	}
	return as
}

// failure builds the error of a run of cmd that ended with err. A file
// FFmpeg cannot parse is ErrUnreadable; unreadable forces that kind (a
// cover or a thumbnail: the file is the problem whatever FFmpeg says).
func failure(err error, cmd *exec.Cmd, stderr *tail, unreadable bool) error {
	first, last := stderr.first(), stderr.last()
	f := &Failure{kind: transcoding.ErrFailed, cause: err, first: first}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		f.exitCode = exit.ExitCode()
		if unreadable || strings.Contains(last, "Invalid data") || strings.Contains(last, "moov atom not found") {
			f.kind = transcoding.ErrUnreadable
		}
	} else {
		f.first = "" // not FFmpeg's word: the process did not run to its end
	}
	if cmd != nil {
		f.args, f.stderr = maskInput(cmd.Args, last)
		if len(f.args) > 0 {
			f.args[0] = "ffmpeg" // the binary's path says nothing useful
		}
	}
	return f
}

// maskInput hides the input's path: on Windows FFmpeg reads "file:C:\…"
// (on Linux a descriptor, fd: or /dev/fd/3, which says nothing). The same
// path is masked in stderr, where FFmpeg quotes its input.
func maskInput(args []string, stderr string) ([]string, string) {
	out := append([]string(nil), args...)
	for i, a := range out {
		if i == 0 || !strings.HasPrefix(a, "file:") || strings.HasPrefix(a, "file:/dev/fd/") {
			continue
		}
		if p := strings.TrimPrefix(a, "file:"); p != "" {
			stderr = strings.ReplaceAll(stderr, p, "<input>")
		}
		out[i] = "file:<input>"
	}
	return out, stderr
}
