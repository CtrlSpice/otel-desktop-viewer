package metrics_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/storetest"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.uber.org/zap"
)

// Compare the full Arrow chart query, including the simplified sparklines, with
// identical M4 settings for continuous series and series with an interruption.
func BenchmarkGaugeView(b *testing.B) {
	for _, interrupted := range []bool{false, true} {
		b.Run(strconv.FormatBool(interrupted), func(b *testing.B) {
			ctx := context.Background()
			s, err := store.NewStore(ctx, "", zap.NewNop())
			require.NoError(b, err)
			b.Cleanup(func() { s.Close() })
			data := pmetric.NewMetrics()
			m := data.ResourceMetrics().AppendEmpty().ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
			m.SetName("benchmark.gauge")
			points := m.SetEmptyGauge().DataPoints()
			base := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC).UnixNano()
			for series := range 10 {
				for second := range 5000 {
					if interrupted && second >= 2000 && second < 3000 {
						continue
					}
					p := points.AppendEmpty()
					p.SetTimestamp(pcommon.Timestamp(base + int64(second)*int64(time.Second)))
					p.SetIntValue(int64(second % 97))
					p.Attributes().PutInt("series", int64(series))
				}
			}
			sealed := redactiontest.SealMetrics(b, data)
			require.NoError(b, s.WithConn(func(conn driver.Conn) error {
				_, err := metrics.IngestReport(ctx, conn, sealed)
				return err
			}))
			id, err := storetest.Read(s, func(db *sql.DB) (string, error) {
				var id string
				err := db.QueryRowContext(ctx, "select id::varchar from metrics where name = 'benchmark.gauge'").Scan(&id)
				return id, err
			})
			require.NoError(b, err)
			query := func() {
				_, err := storetest.Read(s, func(db *sql.DB) (int, error) {
					result, err := metrics.ViewArrow(ctx, db, id, store.BoundedTimeRange(base, base+5000*int64(time.Second)-1),
						128, nil, nil, 0, 120, 64, nil, "", nil, 0, false, "")
					if err != nil {
						return 0, err
					}
					defer result.Close()
					return 0, result.Write(ctx, io.Discard)
				})
				require.NoError(b, err)
			}
			query()
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				query()
			}
		})
	}
}

func BenchmarkSearchMetricSummariesLimit(b *testing.B) {
	ctx := context.Background()
	s, err := store.NewStore(ctx, "", zap.NewNop())
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	sealed := redactiontest.SealMetrics(b, createTestMetricsPdataN(2_000))
	if err := s.WithConn(func(conn driver.Conn) error {
		_, err := metrics.IngestReport(ctx, conn, sealed)
		return err
	}); err != nil {
		b.Fatal(err)
	}

	limit := int64(100)
	for _, bc := range []struct {
		name string
		sort *search.Sort
	}{
		{name: "Default"},
		{name: "NameAsc", sort: &search.Sort{Field: "name", Direction: "asc"}},
		{name: "DataPointCountDesc", sort: &search.Sort{Field: "dataPointCount", Direction: "desc"}},
	} {
		b.Run(bc.name, func(b *testing.B) {
			b.ReportAllocs()
			var raw json.RawMessage
			for b.Loop() {
				if err := s.WithDBRead(func(db *sql.DB) error {
					var queryErr error
					raw, queryErr = metrics.SearchSummariesWithOptions(ctx, db, store.BoundedTimeRange(0, maxNano), nil, search.ResultOptions{Limit: &limit, Sort: bc.sort})
					return queryErr
				}); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(len(raw)), "result-B")
		})
	}
}

func buildIngestBenchMetrics(pointCount int) pmetric.Metrics {
	const numResources = 12
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC).UnixNano()
	traceID := storetest.MustDecodeTraceID("00000000000000000000000000000099")
	spanID := storetest.MustDecodeSpanID("0000000000000001")

	md := pmetric.NewMetrics()
	type resourceHandle struct {
		gauge pmetric.Gauge
		sum   pmetric.Sum
		hist  pmetric.Histogram
	}
	resources := make([]resourceHandle, numResources)
	for i := range numResources {
		rm := md.ResourceMetrics().AppendEmpty()
		rm.Resource().Attributes().PutStr("service.name", fmt.Sprintf("svc-%02d", i))
		rm.Resource().Attributes().PutStr("deployment.environment", "bench")
		rm.Resource().Attributes().PutStr("host.name", fmt.Sprintf("host-%02d", i))
		sm := rm.ScopeMetrics().AppendEmpty()
		sm.Scope().SetName("bench.scope")
		sm.Scope().SetVersion("1.0.0")
		sm.Scope().Attributes().PutStr("telemetry.sdk.language", "go")

		mg := sm.Metrics().AppendEmpty()
		mg.SetName("process.memory.usage")
		mg.SetUnit("By")
		mg.Metadata().PutStr("owner", "platform")
		resources[i].gauge = mg.SetEmptyGauge()

		ms := sm.Metrics().AppendEmpty()
		ms.SetName("http.server.requests")
		ms.SetUnit("1")
		s := ms.SetEmptySum()
		s.SetIsMonotonic(true)
		s.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
		resources[i].sum = s

		mh := sm.Metrics().AppendEmpty()
		mh.SetName("http.server.duration")
		mh.SetUnit("ms")
		h := mh.SetEmptyHistogram()
		h.SetAggregationTemporality(pmetric.AggregationTemporalityDelta)
		resources[i].hist = h
	}

	bounds := []float64{5, 10, 25, 50, 100, 250, 500}
	buckets := []uint64{1, 3, 5, 4, 2, 1, 0, 1}
	for i := range pointCount {
		rh := resources[i%numResources]
		ts := pcommon.Timestamp(base + int64(i)*int64(time.Millisecond))
		route := fmt.Sprintf("/api/v1/item/%d", i%16)
		switch i % 3 {
		case 0:
			dp := rh.gauge.DataPoints().AppendEmpty()
			dp.SetTimestamp(ts)
			dp.SetDoubleValue(float64(i) * 1.5)
			dp.Attributes().PutStr("memory.type", "heap")
			dp.Attributes().PutStr("http.route", route)
			ex := dp.Exemplars().AppendEmpty()
			ex.SetTimestamp(ts)
			ex.SetDoubleValue(float64(i) * 1.5)
			ex.SetTraceID(traceID)
			ex.SetSpanID(spanID)
			ex.FilteredAttributes().PutStr("exemplar.kind", "gauge")
		case 1:
			dp := rh.sum.DataPoints().AppendEmpty()
			dp.SetTimestamp(ts)
			dp.SetIntValue(int64(i + 1))
			dp.Attributes().PutStr("http.method", "GET")
			dp.Attributes().PutStr("http.route", route)
			dp.Attributes().PutInt("http.status_code", 200)
			ex := dp.Exemplars().AppendEmpty()
			ex.SetTimestamp(ts)
			ex.SetIntValue(int64(i + 1))
			ex.SetTraceID(traceID)
			ex.SetSpanID(spanID)
			ex.FilteredAttributes().PutStr("exemplar.kind", "sum")
		case 2:
			dp := rh.hist.DataPoints().AppendEmpty()
			dp.SetTimestamp(ts)
			dp.SetCount(17)
			dp.SetSum(640.5)
			dp.SetMin(1.2)
			dp.SetMax(512.0)
			dp.BucketCounts().FromRaw(buckets)
			dp.ExplicitBounds().FromRaw(bounds)
			dp.Attributes().PutStr("http.method", "POST")
			dp.Attributes().PutStr("http.route", route)
			ex := dp.Exemplars().AppendEmpty()
			ex.SetTimestamp(ts)
			ex.SetDoubleValue(42.5)
			ex.SetTraceID(traceID)
			ex.SetSpanID(spanID)
			ex.FilteredAttributes().PutStr("exemplar.kind", "histogram")
		}
	}
	return md
}

func BenchmarkIngestBatch(b *testing.B) {
	for _, pointCount := range []int{100, 1_000, 8_192} {
		b.Run("points="+strconv.Itoa(pointCount), func(b *testing.B) {
			ctx := context.Background()
			s, err := store.NewStore(ctx, "", zap.NewNop())
			require.NoError(b, err)
			b.Cleanup(func() { s.Close() })
			sealed := redactiontest.SealMetrics(b, buildIngestBenchMetrics(pointCount))

			var totalDur, lockDur time.Duration
			var iters int
			b.ReportAllocs()
			for b.Loop() {
				start := time.Now()
				prepared, err := metrics.Prepare(ctx, sealed)
				if err != nil {
					b.Fatal(err)
				}
				lockStart := time.Now()
				if err := s.WithConn(func(conn driver.Conn) error {
					_, err := metrics.IngestPrepared(ctx, conn, prepared)
					return err
				}); err != nil {
					b.Fatal(err)
				}
				end := time.Now()
				totalDur += end.Sub(start)
				lockDur += end.Sub(lockStart)
				iters++
			}
			b.ReportMetric(totalDur.Seconds()*1000/float64(iters), "ms/batch")
			b.ReportMetric(lockDur.Seconds()*1000/float64(iters), "lock-ms/batch")
		})
	}
}
