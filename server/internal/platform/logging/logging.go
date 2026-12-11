// Package logging builds the structured logger shared by the process.
//
// Logs are JSON on the given writer (stderr in production, so systemd's
// journal or the container runtime collects them). Callers must not log
// secrets, tokens or raw media paths outside admin-scoped events.
//
// The handler adds, to every record logged with a context (InfoContext,
// ErrorContext…):
//   - the attributes the context carries (With): the request's
//     correlation_id, the account_id and session_id of its caller, a job's
//     job_id…, so one error line can be traced back to its request;
//   - trace_id and span_id when the context holds a valid span.
//
// From Warn up it also adds the call site (source) and, for an error that
// carries details (Detailed: an FFmpeg failure with its command and the end
// of its stderr), those details as error_detail. Records from Warn up are
// also kept in the Recent store, which the admin reads without journalctl.
package logging

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"runtime"
	"strings"

	"go.opentelemetry.io/otel/trace"
)

// Attribute keys shared by the whole server: an error line always uses the
// same names, so a search in the journal finds every one.
const (
	KeyCorrelationID = "correlation_id"
	KeyAccountID     = "account_id"
	KeySessionID     = "session_id"
	KeyComponent     = "component"
	KeyError         = "error"
	KeyErrorDetail   = "error_detail"
	KeySource        = "source"
	// KeyErrorTypes: the Go types along the error chain (ErrorTypes).
	KeyErrorTypes = "error_types"
	// KeyErrorClass: the kind of failure from a closed list (ErrorClass).
	KeyErrorClass = "error_class"
)

// Detailed is implemented by errors that have more to say in a log than in
// their message (the FFmpeg command and the end of its stderr). The details
// go to the log line only, never to an API answer.
type Detailed interface {
	error
	LogDetail() []slog.Attr
}

// New returns a JSON logger at the given level. recent, when not nil, keeps
// the records from Warn up for the admin.
func New(w io.Writer, level slog.Level, recent ...*Recent) *slog.Logger {
	var r *Recent
	if len(recent) > 0 {
		r = recent[0]
	}
	return NewWith(w, Options{Level: NewLevel(level), Recent: r})
}

// Options configure NewWith.
type Options struct {
	// Format: "json" (default, for the journal) or "text" (development).
	Format string
	// Level of the lines written; the admin may change it while running.
	// Nil: info.
	Level *Level
	// Recent keeps the warnings and errors for the admin, whatever the level.
	Recent *Recent
	// Files, when set, gets the same lines in JSON, whatever Format says
	// (ADR 0053): what the diagnostic bundle reads.
	Files io.Writer
}

// NewWith returns the process's logger.
func NewWith(w io.Writer, o Options) *slog.Logger {
	if o.Level == nil {
		o.Level = NewLevel(slog.LevelInfo)
	}
	ho := &slog.HandlerOptions{Level: o.Level.v}
	var inner slog.Handler
	if o.Format == "text" {
		inner = slog.NewTextHandler(w, ho)
	} else {
		inner = slog.NewJSONHandler(w, ho)
	}
	if o.Files != nil {
		inner = tee{inner, slog.NewJSONHandler(o.Files, ho)}
	}
	h := &handler{next: inner, recent: o.Recent, level: o.Level}
	h.files, _ = o.Files.(*Files)
	return slog.New(h)
}

// WithTraceIDs wraps h so records carry trace_id and span_id when the
// logging context holds a valid span, and the context's attributes.
func WithTraceIDs(h slog.Handler) slog.Handler { return Wrap(h, nil) }

// Wrap adds the enrichment described in the package comment to h, and the
// copy of Warn records into recent when it is not nil.
func Wrap(h slog.Handler, recent *Recent) slog.Handler {
	return &handler{next: h, recent: recent}
}

type handler struct {
	next   slog.Handler
	recent *Recent
	level  *Level
	files  *Files
	// attrs set with WithAttrs, flattened (group.key), for Recent and to
	// avoid repeating a key the context also carries.
	attrs  []slog.Attr
	prefix string
}

// Enabled: what the level lets through, and every warning and error when
// Recent keeps them (the admin's page shows them even at level "error").
func (h *handler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.next.Enabled(ctx, l) || h.recent != nil && l >= slog.LevelWarn
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	var extra []slog.Attr
	// have: the key is already on the line (the logger's attributes, the
	// record's, or one just added), so the JSON never holds it twice. Under
	// a group (WithGroup, unused today) added keys land in it: no clash.
	have := func(key string) bool {
		if h.prefix != "" {
			return false
		}
		for _, a := range h.attrs {
			if a.Key == key {
				return true
			}
		}
		for _, a := range extra {
			if a.Key == key {
				return true
			}
		}
		found := false
		r.Attrs(func(a slog.Attr) bool {
			found = a.Key == key
			return !found
		})
		return found
	}
	if ctx != nil {
		for _, a := range Attrs(ctx) {
			if !have(a.Key) {
				extra = append(extra, a)
			}
		}
		if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
			extra = append(extra,
				slog.String("trace_id", sc.TraceID().String()),
				slog.String("span_id", sc.SpanID().String()))
		}
	}
	if r.Level >= slog.LevelWarn {
		if r.PC != 0 && !have(KeySource) {
			extra = append(extra, source(r.PC))
		}
		if d := detailOf(r); d != nil && !have(KeyErrorDetail) {
			extra = append(extra, slog.Attr{Key: KeyErrorDetail, Value: slog.GroupValue(d.LogDetail()...)})
		}
		if err := firstError(r); err != nil {
			if t := ErrorTypes(err); t != "" && !have(KeyErrorTypes) {
				extra = append(extra, slog.String(KeyErrorTypes, t))
			}
			if c := ErrorClass(err); c != "" && !have(KeyErrorClass) {
				extra = append(extra, slog.String(KeyErrorClass, c))
			}
		}
	}
	if len(extra) > 0 {
		r = r.Clone()
		r.AddAttrs(extra...)
	}
	if h.recent != nil && r.Level >= slog.LevelWarn {
		h.recent.add(r, h.attrs, h.prefix, clientGone(ctx, r))
	}
	if !h.next.Enabled(ctx, r.Level) {
		return nil // kept for the admin only, below the journal's level
	}
	return h.next.Handle(ctx, r)
}

func (h *handler) WithAttrs(as []slog.Attr) slog.Handler {
	if len(as) == 0 {
		return h
	}
	n := *h
	n.next = h.next.WithAttrs(as)
	n.attrs = append(append([]slog.Attr(nil), h.attrs...), prefixed(h.prefix, as)...)
	return &n
}

func (h *handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	n := *h
	n.next = h.next.WithGroup(name)
	n.prefix = h.prefix + name + "."
	return &n
}

func prefixed(prefix string, as []slog.Attr) []slog.Attr {
	if prefix == "" {
		return as
	}
	out := make([]slog.Attr, len(as))
	for i, a := range as {
		out[i] = slog.Attr{Key: prefix + a.Key, Value: a.Value}
	}
	return out
}

// detailOf returns the first error attribute of r that has details.
func detailOf(r slog.Record) Detailed {
	var d Detailed
	r.Attrs(func(a slog.Attr) bool {
		if a.Value.Kind() != slog.KindAny {
			return true
		}
		if err, ok := a.Value.Any().(error); ok && errors.As(err, &d) {
			return false
		}
		d = nil
		return true
	})
	return d
}

// firstError returns the first error attribute of r.
func firstError(r slog.Record) error {
	var out error
	r.Attrs(func(a slog.Attr) bool {
		if a.Value.Kind() == slog.KindAny {
			if err, ok := a.Value.Any().(error); ok {
				out = err
				return false
			}
		}
		return true
	})
	return out
}

// source names the call site: function, file (package folder and name) and
// line, as slog's own AddSource does, with a shorter file.
func source(pc uintptr) slog.Attr {
	f, _ := runtime.CallersFrames([]uintptr{pc}).Next()
	fn := f.Function
	if i := strings.LastIndexByte(fn, '/'); i >= 0 {
		fn = fn[i+1:]
	}
	file := filepath.ToSlash(f.File)
	if i := strings.LastIndexByte(file, '/'); i >= 0 {
		if j := strings.LastIndexByte(file[:i], '/'); j >= 0 {
			file = file[j+1:]
		}
	}
	return slog.Group(KeySource, slog.String("function", fn), slog.String("file", file), slog.Int("line", f.Line))
}

// ---------- context ----------

type ctxKey struct{}

// With returns a context whose log records carry attrs. A key already set
// keeps its first value: an inner call cannot rename the request.
func With(ctx context.Context, attrs ...slog.Attr) context.Context {
	old := Attrs(ctx)
	out := append([]slog.Attr(nil), old...)
next:
	for _, a := range attrs {
		for _, o := range old {
			if o.Key == a.Key {
				continue next
			}
		}
		out = append(out, a)
	}
	return context.WithValue(ctx, ctxKey{}, out)
}

// Attrs returns the attributes ctx carries for the logs.
func Attrs(ctx context.Context) []slog.Attr {
	as, _ := ctx.Value(ctxKey{}).([]slog.Attr)
	return as
}

// WithCorrelationID marks ctx with the request's correlation ID.
func WithCorrelationID(ctx context.Context, id string) context.Context {
	return With(ctx, slog.String(KeyCorrelationID, id))
}

// CorrelationID returns the correlation ID ctx carries, or "".
func CorrelationID(ctx context.Context) string {
	for _, a := range Attrs(ctx) {
		if a.Key == KeyCorrelationID {
			return a.Value.String()
		}
	}
	return ""
}

// RecentOf returns the Recent store log copies its warnings into, or nil.
// LevelOf returns the level log writes at, which the admin may change, or nil.
func LevelOf(log *slog.Logger) *Level {
	if log == nil {
		return nil
	}
	if h, ok := log.Handler().(*handler); ok {
		return h.level
	}
	return nil
}

// FilesOf returns the log files log writes to, or nil.
func FilesOf(log *slog.Logger) *Files {
	if log == nil {
		return nil
	}
	if h, ok := log.Handler().(*handler); ok {
		return h.files
	}
	return nil
}

func RecentOf(log *slog.Logger) *Recent {
	if log == nil {
		return nil
	}
	if h, ok := log.Handler().(*handler); ok {
		return h.recent
	}
	return nil
}

// tee writes each record to the journal and to the files. A file that
// cannot be written never stops the journal: its error is dropped.
type tee struct{ journal, files slog.Handler }

func (t tee) Enabled(ctx context.Context, l slog.Level) bool { return t.journal.Enabled(ctx, l) }

func (t tee) Handle(ctx context.Context, r slog.Record) error {
	err := t.journal.Handle(ctx, r)
	_ = t.files.Handle(ctx, r)
	return err
}

func (t tee) WithAttrs(as []slog.Attr) slog.Handler {
	return tee{t.journal.WithAttrs(as), t.files.WithAttrs(as)}
}

func (t tee) WithGroup(name string) slog.Handler {
	return tee{t.journal.WithGroup(name), t.files.WithGroup(name)}
}

// clientGone: the line tells of a request its client gave up, not of a
// fault of the server. Its context is canceled (the client left), or its
// error says so: canceled, or the connection closed under a request.
func clientGone(ctx context.Context, r slog.Record) bool {
	if ctx != nil && errors.Is(ctx.Err(), context.Canceled) {
		return true
	}
	err := firstError(r)
	if err == nil {
		return false
	}
	switch ErrorClass(err) {
	case "canceled":
		return true
	case "EPIPE", "ECONNRESET":
		return ctx != nil && CorrelationID(ctx) != ""
	}
	return false
}
