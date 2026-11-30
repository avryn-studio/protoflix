package logging

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
)

// maxCrash bounds what is read back of a crash: the start of the stack says
// where it happened, the rest is the other goroutines.
const maxCrash = 64 << 10

// WatchCrashes makes a crash of the process, in any goroutine, leave its
// stack in path (debug.SetCrashOutput), and logs the one the previous run
// left, if any: an error line grouped by where the code crashed, which the
// admin then sees in the recent errors (and may report, ADR 0053). A panic
// recovered by the HTTP layer or the jobs never reaches this file.
func WatchCrashes(path string, log *slog.Logger) (io.Closer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if b, err := readCrash(path); err == nil && len(strings.TrimSpace(string(b))) > 0 {
		logCrash(log, string(b))
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	// The runtime keeps its own copy of the file; the file itself can go.
	err = debug.SetCrashOutput(f, debug.CrashOptions{})
	f.Close()
	if err != nil {
		return nil, err
	}
	return crashOutput{}, nil
}

// crashOutput's Close stops writing crashes to the file.
type crashOutput struct{}

func (crashOutput) Close() error { return debug.SetCrashOutput(nil, debug.CrashOptions{}) }

func readCrash(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxCrash))
}

// logCrash writes the line: the reason ("panic: …", "fatal error: …"), the
// place in the code as the line's source, and the stack.
func logCrash(log *slog.Logger, text string) {
	reason, site := parseCrash(text)
	attrs := []slog.Attr{
		slog.String("reason", reason),
		slog.String("stack", text),
	}
	if site.function != "" {
		attrs = append(attrs, slog.Group(KeySource,
			slog.String("function", site.function), slog.String("file", site.file), slog.Int("line", site.line)))
	}
	log.LogAttrs(context.Background(), slog.LevelError, "server crashed (previous run)", attrs...)
}

type crashSite struct {
	function string
	file     string
	line     int
}

// parseCrash reads Go's crash output: its first line is the reason, and the
// crashing goroutine's first frame outside the runtime is where it happened.
func parseCrash(text string) (string, crashSite) {
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 64<<10), maxCrash)
	reason, inGoroutine := "", false
	var site crashSite
	for sc.Scan() {
		l := sc.Text()
		switch {
		case reason == "" && strings.TrimSpace(l) != "":
			reason = strings.TrimSpace(l)
			if len(reason) > 300 {
				reason = reason[:300]
			}
		case strings.HasPrefix(l, "goroutine ") && strings.Contains(l, "[running]"):
			inGoroutine = true
		case inGoroutine && site.function == "" && l != "" && !strings.HasPrefix(l, "\t"):
			fn := l
			if i := strings.LastIndexByte(fn, '('); i > 0 {
				fn = fn[:i]
			}
			if strings.HasPrefix(fn, "runtime.") || strings.HasPrefix(fn, "panic") || strings.HasPrefix(fn, "runtime/debug.") {
				continue
			}
			if !sc.Scan() {
				break
			}
			file, line := parseFrameFile(sc.Text())
			if i := strings.LastIndexByte(fn, '/'); i >= 0 {
				fn = fn[i+1:]
			}
			site = crashSite{function: fn, file: file, line: line}
		case inGoroutine && l == "":
			inGoroutine = false // the next goroutines are not the one that crashed
		}
	}
	return reason, site
}

// parseFrameFile reads "\t/path/to/pkg/file.go:12 +0x1f" into "pkg/file.go", 12.
func parseFrameFile(l string) (string, int) {
	l = strings.TrimSpace(l)
	if i := strings.IndexByte(l, ' '); i > 0 {
		l = l[:i]
	}
	i := strings.LastIndexByte(l, ':')
	if i < 0 {
		return "", 0
	}
	n, _ := strconv.Atoi(l[i+1:])
	file := filepath.ToSlash(l[:i])
	if j := strings.LastIndexByte(file, '/'); j >= 0 {
		if k := strings.LastIndexByte(file[:j], '/'); k >= 0 {
			file = file[k+1:]
		}
	}
	return file, n
}
