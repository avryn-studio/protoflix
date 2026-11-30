package sqlitedb

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestWriteTransactionMetrics(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "m.db"), Options{
		MeterProvider: sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ok := func(tx *sql.Tx) error {
		_, err := tx.Exec("CREATE TABLE IF NOT EXISTS t (a INTEGER) STRICT")
		return err
	}
	for range 3 {
		if err := db.WithTx(ctx, ok); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.WithTx(ctx, func(*sql.Tx) error { return errors.New("no") })

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &rm); err != nil {
		t.Fatal(err)
	}
	outcomes := map[string]int64{}
	var waitCount, holdCount uint64
	var sawPools bool
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			switch m.Name {
			case "protoflix.db.write.transactions":
				for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
					v, _ := dp.Attributes.Value("outcome")
					outcomes[v.AsString()] = dp.Value
				}
			case "protoflix.db.write.wait":
				for _, dp := range m.Data.(metricdata.Histogram[float64]).DataPoints {
					waitCount += dp.Count
				}
			case "protoflix.db.write.duration":
				for _, dp := range m.Data.(metricdata.Histogram[float64]).DataPoints {
					holdCount += dp.Count
				}
			case "protoflix.db.connections.in_use":
				sawPools = len(m.Data.(metricdata.Gauge[int64]).DataPoints) == 2
			}
		}
	}
	if outcomes["committed"] != 3 || outcomes["rolled_back"] != 1 {
		t.Errorf("outcomes = %v", outcomes)
	}
	if waitCount != 4 || holdCount != 4 {
		t.Errorf("wait/hold samples = %d/%d, want 4/4", waitCount, holdCount)
	}
	if !sawPools {
		t.Error("connection gauges missing for writer and reader pools")
	}
}
