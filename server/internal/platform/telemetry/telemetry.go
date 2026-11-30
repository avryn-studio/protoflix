// Package telemetry sets up OpenTelemetry metrics and traces (ADR 0012).
//
//   - Metrics are always collected and exposed in Prometheus format by
//     MetricsHandler, which the process serves only on the admin listener.
//   - Traces are exported over OTLP/HTTP only when an endpoint is
//     configured. Nothing leaves the machine by default: no external
//     telemetry without the administrator's consent (docs/security).
//
// Instrumented packages use the global providers set here (otel.Meter,
// otel.Tracer); before Setup they are no-ops, so tests and tools that never
// call Setup pay nothing.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

// ServiceName identifies the process in metrics and traces.
const ServiceName = "protoflix"

// Options configures Setup.
type Options struct {
	Version string
	// Roles are recorded as a resource attribute (bounded: api, worker, scanner).
	Roles []string
	// OTLPEndpoint, when set, enables trace export to this OTLP/HTTP base
	// URL (e.g. http://collector:4318). Empty: traces are not exported.
	OTLPEndpoint string
}

// Telemetry owns the providers; call Shutdown before exit.
type Telemetry struct {
	meterProvider  *sdkmetric.MeterProvider
	tracerProvider *sdktrace.TracerProvider // nil when traces are not exported
	registry       *prometheus.Registry
}

// Setup creates the providers, installs them globally and returns the
// handle used to serve /metrics and to shut down.
func Setup(ctx context.Context, o Options, log *slog.Logger) (*Telemetry, error) {
	res := resource.NewSchemaless(
		attribute.String("service.name", ServiceName),
		attribute.String("service.version", o.Version),
		attribute.StringSlice("protoflix.roles", o.Roles),
	)

	reg := prometheus.NewRegistry()
	if err := errors.Join(
		reg.Register(collectors.NewGoCollector()),
		reg.Register(collectors.NewProcessCollector(collectors.ProcessCollectorOpts{})),
	); err != nil {
		return nil, fmt.Errorf("telemetry: %w", err)
	}
	exporter, err := otelprom.New(otelprom.WithRegisterer(reg), otelprom.WithoutScopeInfo())
	if err != nil {
		return nil, fmt.Errorf("telemetry: prometheus exporter: %w", err)
	}
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(exporter), sdkmetric.WithResource(res))
	otel.SetMeterProvider(mp)
	otel.SetTextMapPropagator(propagation.TraceContext{})

	t := &Telemetry{meterProvider: mp, registry: reg}

	if err := registerBuildInfo(mp.Meter("protoflix/build"), o.Version); err != nil {
		return nil, err
	}

	// Without an endpoint, tracing is a no-op: spans are not even recorded.
	// Incoming traceparent headers are still propagated in contexts.
	otel.SetTracerProvider(tracenoop.NewTracerProvider())
	if o.OTLPEndpoint != "" {
		endpoint, err := TracesURL(o.OTLPEndpoint)
		if err != nil {
			return nil, err
		}
		exp, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(endpoint), otlptracehttp.WithTimeout(10*time.Second))
		if err != nil {
			return nil, fmt.Errorf("telemetry: otlp exporter: %w", err)
		}
		t.tracerProvider = sdktrace.NewTracerProvider(
			sdktrace.WithBatcher(exp),
			sdktrace.WithResource(res),
			sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.AlwaysSample())),
		)
		otel.SetTracerProvider(t.tracerProvider)
		log.InfoContext(ctx, "trace export enabled", slog.String("endpoint", endpoint))
	}
	return t, nil
}

// TracesURL turns an OTLP/HTTP base URL into the traces endpoint. A URL
// that already has a path is used as is.
func TracesURL(base string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("telemetry: OTLP endpoint %q: expected http(s)://host:port", base)
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/v1/traces"
	}
	return u.String(), nil
}

func registerBuildInfo(m metric.Meter, version string) error {
	_, err := m.Int64ObservableGauge("protoflix.build.info",
		metric.WithDescription("Always 1; the version label identifies the running build."),
		metric.WithInt64Callback(func(_ context.Context, o metric.Int64Observer) error {
			o.Observe(1, metric.WithAttributes(attribute.String("version", version)))
			return nil
		}))
	return err
}

// MetricsHandler serves every metric in Prometheus text format.
func (t *Telemetry) MetricsHandler() http.Handler {
	return promhttp.HandlerFor(t.registry, promhttp.HandlerOpts{EnableOpenMetrics: false})
}

// Shutdown flushes pending spans and stops the providers. The global
// providers are left in place (they become no-ops after shutdown).
func (t *Telemetry) Shutdown(ctx context.Context) error {
	var errs []error
	if t.tracerProvider != nil {
		errs = append(errs, t.tracerProvider.Shutdown(ctx))
	}
	errs = append(errs, t.meterProvider.Shutdown(ctx))
	return errors.Join(errs...)
}
