package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/logging"
)

// RequestIDHeader carries the correlation ID in requests and responses.
const RequestIDHeader = "X-Request-ID"

// CorrelationID returns the correlation ID attached to ctx, or "". It is
// carried by the logging context, so every line logged with the request's
// context holds it, whatever package logs it.
func CorrelationID(ctx context.Context) string { return logging.CorrelationID(ctx) }

// validRequestID accepts 8–64 characters from [A-Za-z0-9._-]. Anything
// else (too long, spaces, control characters) is replaced so a client
// cannot inject content into logs.
func validRequestID(s string) bool {
	if len(s) < 8 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}

func newRequestID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never returns an error
	return hex.EncodeToString(b[:])
}

// withCorrelationID reuses a valid incoming X-Request-ID or generates one,
// stores it in the context and echoes it in the response.
func withCorrelationID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(RequestIDHeader)
		if !validRequestID(id) {
			id = newRequestID()
		}
		w.Header().Set(RequestIDHeader, id)
		next.ServeHTTP(w, r.WithContext(logging.WithCorrelationID(r.Context(), id)))
	})
}

// statusRecorder captures the status code and size for access logs.
type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += int64(n)
	return n, err
}

// Unwrap lets http.ResponseController reach the underlying writer
// (flush, deadlines), which media streaming will need.
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// withRecover turns a panic into a structured 500. The panic value and
// stack go to the server log only, never to the client.
func withRecover(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			log.ErrorContext(r.Context(), "handler panic",
				slog.String("method", r.Method),
				slog.String("route", routeOf(r.Pattern)),
				slog.Any("panic", v),
				slog.String("stack", string(debug.Stack())))
			apierror.Write(w, CorrelationID(r.Context()),
				apierror.New(http.StatusInternalServerError, apierror.CodeInternal, "Internal server error"))
		}()
		next.ServeHTTP(w, r)
	})
}

// withObservability opens the server span, records the request metrics and
// writes the access log line.
//
// Everything is keyed by the route pattern chosen by the ServeMux (e.g.
// "/api/v1/items/{itemId}"), never by the raw path: the pattern set is
// finite (bounded metric labels) and raw paths may carry playback tokens
// (/api/v1/media/s/{token}/…). The raw path is only logged, truncated, for
// requests that matched no route. The query string is never logged.
func withObservability(log *slog.Logger, obs *httpObs, proxies []netip.Prefix, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ctx := r.Context()
		// An incoming traceparent is honoured only from a trusted proxy:
		// otherwise any client could choose trace IDs and pollute traces.
		if peerTrusted(r, proxies) {
			ctx = otel.GetTextMapPropagator().Extract(ctx, propagation.HeaderCarrier(r.Header))
		}
		method := normalizeMethod(r.Method)
		traced := !isHealthPath(r.URL.Path)
		var span trace.Span
		if traced {
			ctx, span = obs.tracer.Start(ctx, method,
				trace.WithSpanKind(trace.SpanKindServer),
				trace.WithAttributes(attribute.String("http.request.method", method)))
		}
		obs.active.Add(ctx, 1)

		inner := r.WithContext(ctx)
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, inner)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		elapsed := time.Since(start)
		// The mux records the matched pattern on the request it received.
		route := routeOf(inner.Pattern)

		attrs := []attribute.KeyValue{
			attribute.String("http.request.method", method),
			attribute.String("http.route", route),
			attribute.Int("http.response.status_code", rec.status),
		}
		obs.active.Add(ctx, -1)
		obs.duration.Record(ctx, elapsed.Seconds(), metric.WithAttributes(attrs...))
		if traced {
			span.SetName(method + " " + route)
			span.SetAttributes(attrs...)
			if rec.status >= 500 {
				span.SetStatus(codes.Error, http.StatusText(rec.status))
			}
			span.End()
		}

		logAttrs := []slog.Attr{
			slog.String("correlation_id", CorrelationID(r.Context())),
			slog.String("method", method),
			slog.String("route", route),
			slog.Int("status", rec.status),
			slog.Int64("bytes", rec.bytes),
			slog.Float64("duration_ms", float64(elapsed.Microseconds())/1000),
			slog.String("client_ip", clientIP(r, proxies)),
		}
		if route == unmatchedRoute && strings.HasPrefix(r.URL.Path, "/api/") {
			// Only API paths: a page address may hold an invitation code.
			logAttrs = append(logAttrs, slog.String("path", truncate(r.URL.Path, 200)))
		}
		// A failed answer on the server's side is a warning: it reaches the admin's recent errors.
		level := slog.LevelInfo
		if rec.status >= 500 {
			level = slog.LevelWarn
		}
		log.LogAttrs(ctx, level, "http request", logAttrs...)
	})
}

// unmatchedRoute labels requests no route matched (404/405).
const unmatchedRoute = "unmatched"

// routeOf strips the method from a ServeMux pattern ("GET /livez" → "/livez").
func routeOf(pattern string) string {
	if pattern == "" {
		return unmatchedRoute
	}
	if _, path, ok := strings.Cut(pattern, " "); ok {
		return path
	}
	return pattern
}

// normalizeMethod keeps the label set bounded: unknown methods become _OTHER.
func normalizeMethod(m string) string {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions:
		return m
	}
	return "_OTHER"
}

func isHealthPath(p string) bool { return p == "/livez" || p == "/readyz" }

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// httpObs holds the HTTP instruments.
type httpObs struct {
	tracer   trace.Tracer
	duration metric.Float64Histogram
	active   metric.Int64UpDownCounter
}

func newHTTPObs(tp trace.TracerProvider, mp metric.MeterProvider) (*httpObs, error) {
	m := mp.Meter("protoflix/http")
	duration, err := m.Float64Histogram("http.server.request.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Duration of HTTP server requests, by method, route pattern and status."),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 2.5, 5, 7.5, 10))
	if err != nil {
		return nil, err
	}
	active, err := m.Int64UpDownCounter("http.server.active_requests",
		metric.WithDescription("HTTP requests in flight."))
	if err != nil {
		return nil, err
	}
	return &httpObs{tracer: tp.Tracer("protoflix/http"), duration: duration, active: active}, nil
}

// clientIP returns the peer address, or the right-most untrusted address of
// X-Forwarded-For when the peer is a trusted proxy. Without trusted proxies
// the header is ignored entirely.
func clientIP(r *http.Request, proxies []netip.Prefix) string {
	addr, _ := resolveClient(r, proxies)
	return addr
}

// resolveClient is clientIP, and whether the address is really the client's.
// A trusted proxy that names no usable client leaves only its own address.
// All the header lines count: some proxies append theirs on a line of its own,
// after those the client sent.
func resolveClient(r *http.Request, proxies []netip.Prefix) (string, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil || !trusted(peer, proxies) {
		return host, true
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	last := ""
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		if !trusted(a, proxies) {
			return a.String(), true
		}
		last = a.String() // a client on the same network as the proxy
	}
	if last != "" {
		return last, true
	}
	return host, false
}

// peerTrusted reports whether the direct peer is a configured trusted proxy.
func peerTrusted(r *http.Request, proxies []netip.Prefix) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	return err == nil && trusted(peer, proxies)
}

func trusted(a netip.Addr, proxies []netip.Prefix) bool {
	a = a.Unmap()
	for _, p := range proxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
