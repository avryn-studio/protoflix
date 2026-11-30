package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/netip"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/logging"
)

func observedHandler(t *testing.T, proxies ...netip.Prefix) (*sdkmetric.ManualReader, *tracetest.SpanRecorder, *bytes.Buffer, func(method, path string, hdr map[string]string) int) {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	spans := tracetest.NewSpanRecorder()
	logs := &bytes.Buffer{}
	otel.SetTextMapPropagator(propagation.TraceContext{})
	h := NewHandler(Options{
		Logger:         slog.New(logging.WithTraceIDs(slog.NewJSONHandler(logs, nil))),
		Build:          buildinfo.Info{Version: "test"},
		MeterProvider:  sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)),
		TracerProvider: sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)),
		TrustedProxies: proxies,
	})
	return reader, spans, logs, func(method, path string, hdr map[string]string) int {
		return do(h, method, path, hdr).Code
	}
}

// routeLabels returns every http.route value recorded by the duration histogram.
func routeLabels(t *testing.T, reader *sdkmetric.ManualReader) map[string]bool {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	routes := map[string]bool{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "http.server.request.duration" {
				continue
			}
			for _, dp := range m.Data.(metricdata.Histogram[float64]).DataPoints {
				v, _ := dp.Attributes.Value("http.route")
				routes[v.AsString()] = true
			}
		}
	}
	return routes
}

func TestMetricLabelsAreRoutePatternsNotPaths(t *testing.T) {
	reader, _, _, do := observedHandler(t)
	do("GET", "/api/v1/server/info", nil)
	do("GET", "/livez", nil)
	// Arbitrary paths, as a scanner or an attacker would send: they must
	// all collapse into one label.
	for _, p := range []string{"/x", "/api/v1/media/s/SECRET-TOKEN/file", "/a/b/c/d", "/wp-login.php"} {
		do("GET", p, nil)
	}
	do("BREW", "/livez", nil) // unknown method

	got := routeLabels(t, reader)
	want := map[string]bool{"/api/v1/server/info": true, "/livez": true, "unmatched": true}
	if len(got) != len(want) {
		t.Fatalf("route labels = %v, want exactly %v", got, want)
	}
	for r := range got {
		if !want[r] {
			t.Errorf("unexpected route label %q", r)
		}
	}
}

func TestSpansNamedByRouteAndPropagated(t *testing.T) {
	// httptest requests come from 192.0.2.1, declared trusted here.
	_, spans, _, do := observedHandler(t, netip.MustParsePrefix("192.0.2.0/24"))
	const parent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	do("GET", "/api/v1/server/info", map[string]string{"traceparent": parent})
	do("GET", "/livez", nil)

	ended := spans.Ended()
	if len(ended) != 1 {
		t.Fatalf("got %d spans, want 1 (health probes are not traced)", len(ended))
	}
	s := ended[0]
	if s.Name() != "GET /api/v1/server/info" {
		t.Errorf("span name = %q", s.Name())
	}
	if s.SpanContext().TraceID().String() != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Errorf("incoming traceparent not continued: %s", s.SpanContext().TraceID())
	}
}

func TestTraceparentFromUntrustedPeerIsIgnored(t *testing.T) {
	_, spans, _, do := observedHandler(t)
	do("GET", "/api/v1/server/info", map[string]string{"traceparent": "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"})
	ended := spans.Ended()
	if len(ended) != 1 {
		t.Fatalf("got %d spans", len(ended))
	}
	if ended[0].SpanContext().TraceID().String() == "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Error("a client outside the trusted proxies chose the trace ID")
	}
}

func TestAccessLogHasRouteAndTraceButNoTokenPath(t *testing.T) {
	_, _, logs, do := observedHandler(t)
	do("GET", "/api/v1/server/info", nil)
	do("GET", "/api/v1/media/s/SECRET-TOKEN/file", nil)

	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d log lines:\n%s", len(lines), logs)
	}
	var matched map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &matched); err != nil {
		t.Fatal(err)
	}
	if matched["route"] != "/api/v1/server/info" || matched["path"] != nil {
		t.Errorf("matched request log: %v", matched)
	}
	if matched["trace_id"] == nil || matched["correlation_id"] == nil {
		t.Errorf("trace_id or correlation_id missing: %v", matched)
	}
	// Today no media route exists, so this path is unmatched and logged
	// (truncated). Once /api/v1/media/s/{token}/… is a route, its log line
	// will carry the pattern only: the guarantee is that matched routes
	// never log raw paths, checked above.
	var unmatched map[string]any
	_ = json.Unmarshal([]byte(lines[1]), &unmatched)
	if unmatched["route"] != "unmatched" {
		t.Errorf("unmatched request log: %v", unmatched)
	}
}
