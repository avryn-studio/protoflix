package sqlitedb

import (
	"context"
	"database/sql"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// dbMetrics watches the single writer, the resource most likely to become
// a bottleneck (ADR 0019): how long callers wait for it, how long they hold
// it, and how transactions end. These are the signals behind the "return to
// a server database" criteria.
type dbMetrics struct {
	wait     metric.Float64Histogram
	hold     metric.Float64Histogram
	outcomes metric.Int64Counter
	reg      metric.Registration
}

var txBuckets = []float64{0.0005, 0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5}

func newDBMetrics(mp metric.MeterProvider, writer, reader *sql.DB) (*dbMetrics, error) {
	if mp == nil {
		mp = otel.GetMeterProvider()
	}
	m := mp.Meter("protoflix/sqlitedb")
	var dm dbMetrics
	var err error
	if dm.wait, err = m.Float64Histogram("protoflix.db.write.wait",
		metric.WithUnit("s"),
		metric.WithDescription("Time to obtain the single writer and its write lock (BEGIN IMMEDIATE)."),
		metric.WithExplicitBucketBoundaries(txBuckets...)); err != nil {
		return nil, err
	}
	if dm.hold, err = m.Float64Histogram("protoflix.db.write.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Time a write transaction holds the writer, from BEGIN to COMMIT or ROLLBACK."),
		metric.WithExplicitBucketBoundaries(txBuckets...)); err != nil {
		return nil, err
	}
	if dm.outcomes, err = m.Int64Counter("protoflix.db.write.transactions",
		metric.WithDescription("Write transactions by outcome: committed, rolled_back, begin_failed, commit_failed.")); err != nil {
		return nil, err
	}
	inUse, err := m.Int64ObservableGauge("protoflix.db.connections.in_use",
		metric.WithDescription("Connections in use, by pool (writer, reader)."))
	if err != nil {
		return nil, err
	}
	waits, err := m.Int64ObservableCounter("protoflix.db.connections.waits",
		metric.WithDescription("Times a caller waited for a free connection, by pool."))
	if err != nil {
		return nil, err
	}
	writerAttr := metric.WithAttributes(attribute.String("pool", "writer"))
	readerAttr := metric.WithAttributes(attribute.String("pool", "reader"))
	dm.reg, err = m.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		ws, rs := writer.Stats(), reader.Stats()
		o.ObserveInt64(inUse, int64(ws.InUse), writerAttr)
		o.ObserveInt64(inUse, int64(rs.InUse), readerAttr)
		o.ObserveInt64(waits, ws.WaitCount, writerAttr)
		o.ObserveInt64(waits, rs.WaitCount, readerAttr)
		return nil
	}, inUse, waits)
	if err != nil {
		return nil, err
	}
	return &dm, nil
}

func (m *dbMetrics) outcome(ctx context.Context, o string) {
	m.outcomes.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", o)))
}

func (m *dbMetrics) close() {
	if m != nil && m.reg != nil {
		_ = m.reg.Unregister()
	}
}
