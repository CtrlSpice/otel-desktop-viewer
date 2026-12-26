package metrics

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.uber.org/zap"
)

type hillClimbFixture struct {
	st        *store.Store
	metricIDs map[string]string
	seriesIDs map[string][]string
	contribID map[string]string
	baseNS    int64
	endNS     int64
}

type hillClimbCase struct {
	name                 string
	metricName           string
	timeRange            timerange.TimeRange
	targetBuckets        int64
	seriesIDs            []string
	quantiles            []float64
	tzOffsetNs           int64
	viewBuckets          int64
	sparklineBuckets     int64
	selectedSeriesIDs    []string
	tzName               string
	datapointSeriesIDs   []string
	datapointSeriesLimit int64
	aggregateOnly        bool
	contributionID       string
	isPrimaryShape       bool
}

func buildHillClimbFixture(tb testing.TB) hillClimbFixture {
	tb.Helper()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(tb, err)
	tb.Cleanup(func() { _ = st.Close() })

	base := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	baseNS := base.UnixNano()
	const seriesCount = 60
	const pointsPerSeries = 84
	endNS := base.Add(time.Duration(pointsPerSeries+20) * time.Minute).UnixNano()

	regions := []string{"us-east", "us-west", "eu-central"}
	zones := []string{"a", "b", "c", "d"}
	envs := []string{"prod", "staging"}
	tiers := []string{"frontend", "api", "worker"}

	putSeriesAttrs := func(attrs pcommon.Map, s int) {
		attrs.PutStr("cluster", "prod-main")
		attrs.PutStr("region", regions[s%len(regions)])
		attrs.PutStr("zone", zones[s%len(zones)])
		attrs.PutStr("env", envs[s%len(envs)])
		attrs.PutStr("tier", tiers[s%len(tiers)])
		attrs.PutStr("instance", fmt.Sprintf("pod-%02d", s))
		if s%5 == 0 {
			attrs.PutBool("canary", s%10 == 0)
		}
		if s%7 == 0 {
			attrs.PutInt("slot", int64(s%3))
		} else if s%7 == 1 {
			attrs.PutStr("slot", fmt.Sprintf("%d", s%3))
		}
	}

	addRichExemplars := func(exs pmetric.ExemplarSlice, ts pcommon.Timestamp, s, i int, hotspot bool) {
		addEx := func(k int, intVal *int64, dblVal *float64) {
			ex := exs.AppendEmpty()
			ex.SetTimestamp(ts + pcommon.Timestamp(k*1000))
			if intVal != nil {
				ex.SetIntValue(*intVal)
			} else if dblVal != nil {
				ex.SetDoubleValue(*dblVal)
			}
			var tid [16]byte
			tid[0] = byte(s + 1)
			tid[1] = byte(i + 1)
			tid[15] = byte(k + 1)
			ex.SetTraceID(tid)
			var sid [8]byte
			sid[0] = byte(s + 1)
			sid[7] = byte(k + 1)
			ex.SetSpanID(sid)
			ex.FilteredAttributes().PutStr("route", fmt.Sprintf("/v1/item/%d", (s+k)%5))
		}

		if hotspot {
			// 10 exemplars on one datapoint to exercise dual-extreme ranking (>5 cap),
			// value ties, adjacent large int64s beyond float64 precision, -0.0, NaN, Inf, and empty.
			v1 := int64(9007199254740992)
			v2 := int64(9007199254740993)
			vTie := int64(42)
			dNegZero := math.Copysign(0, -1)
			dMid := 42.0
			dLow := -100.5
			dHigh := 1e18
			dNaN := math.NaN()
			dInf := math.Inf(1)
			addEx(0, &v1, nil)
			addEx(1, &v2, nil)
			addEx(2, &vTie, nil)
			addEx(3, nil, &dMid)
			addEx(4, nil, &dNegZero)
			addEx(5, nil, &dLow)
			addEx(6, nil, &dHigh)
			addEx(7, nil, &dNaN)
			addEx(8, nil, &dInf)
			addEx(9, nil, nil)
			return
		}
		if (s+i)%17 == 0 {
			for k := range 2 {
				val := float64((s*7+i*3+k*11)%200) - 50.0
				addEx(k, nil, &val)
			}
		}
	}

	md := pmetric.NewMetrics()
	rm := md.ResourceMetrics().AppendEmpty()
	rm.Resource().Attributes().PutStr("service.name", "hill-climb-bench")
	sm := rm.ScopeMetrics().AppendEmpty()
	sm.Scope().SetName("bench.scope")
	sm.Scope().SetVersion("1.0.0")

	// 1. Gauge (60 series x 84 pts = 5,040 pts, ~360 exemplars, interior gaps, -0.0, NaN, Inf).
	{
		m := sm.Metrics().AppendEmpty()
		m.SetName("hc.gauge")
		m.SetUnit("1")
		dps := m.SetEmptyGauge().DataPoints()
		for s := range seriesCount {
			for i := range pointsPerSeries {
				minute := i
				if s%2 == 0 && i >= 35 {
					minute += 15 // Interior 15-minute gap for gauge_gaps & sparkline breaks.
				}
				ts := pcommon.Timestamp(base.Add(time.Duration(minute) * time.Minute).UnixNano())
				dp := dps.AppendEmpty()
				dp.SetTimestamp(ts)
				putSeriesAttrs(dp.Attributes(), s)
				switch {
				case s == 0 && i == 10:
					dp.SetDoubleValue(math.Copysign(0, -1))
				case s == 0 && i == 11:
					dp.SetDoubleValue(math.NaN())
				case s == 0 && i == 12:
					dp.SetDoubleValue(math.Inf(1))
				case s == 0 && i == 13:
					dp.SetDoubleValue(math.Inf(-1))
				case s%3 == 0:
					dp.SetIntValue(int64((s*13 + i*7) % 1000))
				default:
					dp.SetDoubleValue(float64((s*17+i*5)%500)/4.0 - 25.0)
				}
				addRichExemplars(dp.Exemplars(), ts, s, i, i == 20 && s < 10)
			}
		}
	}

	// 2. Delta Monotonic Sum (60 series x 84 pts = 5,040 pts).
	{
		m := sm.Metrics().AppendEmpty()
		m.SetName("hc.delta_sum")
		m.SetUnit("req")
		sum := m.SetEmptySum()
		sum.SetAggregationTemporality(pmetric.AggregationTemporalityDelta)
		sum.SetIsMonotonic(true)
		dps := sum.DataPoints()
		for s := range seriesCount {
			for i := range pointsPerSeries {
				ts := pcommon.Timestamp(base.Add(time.Duration(i) * time.Minute).UnixNano())
				dp := dps.AppendEmpty()
				dp.SetStartTimestamp(ts - pcommon.Timestamp(time.Minute))
				dp.SetTimestamp(ts)
				putSeriesAttrs(dp.Attributes(), s)
				if s == 1 && i == 5 {
					dp.SetDoubleValue(math.Copysign(0, -1))
				} else if s%2 == 0 {
					dp.SetIntValue(int64(10 + (s+i*3)%40))
				} else {
					dp.SetDoubleValue(float64(5+(s*2+i)%30) * 0.5)
				}
				addRichExemplars(dp.Exemplars(), ts, s, i, i == 25 && s < 10)
			}
		}
	}

	// 3. Cumulative Monotonic Sum (60 series x 84 pts = 5,040 pts, resets, dup timestamps, large int64).
	{
		m := sm.Metrics().AppendEmpty()
		m.SetName("hc.cum_mono_sum")
		m.SetUnit("bytes")
		sum := m.SetEmptySum()
		sum.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
		sum.SetIsMonotonic(true)
		dps := sum.DataPoints()
		for s := range seriesCount {
			var acc int64 = 100
			if s%10 == 0 {
				acc = 9007199254740990 // Exercises exact HUGEINT subtraction beyond double precision.
			}
			for i := range pointsPerSeries {
				minute := i
				if s < 5 && i == 40 {
					minute = 39 // Duplicate timestamp on same series.
				}
				ts := pcommon.Timestamp(base.Add(time.Duration(minute) * time.Minute).UnixNano())
				dp := dps.AppendEmpty()
				dp.SetStartTimestamp(pcommon.Timestamp(baseNS))
				dp.SetTimestamp(ts)
				putSeriesAttrs(dp.Attributes(), s)
				if i > 0 && i%28 == 0 {
					acc = int64(5 + s%7) // Counter reset.
				} else {
					acc += int64(3 + (s+i)%11)
				}
				if s%3 == 1 {
					dp.SetDoubleValue(float64(acc) + 0.25)
				} else {
					dp.SetIntValue(acc)
				}
				addRichExemplars(dp.Exemplars(), ts, s, i, i == 30 && s < 10)
			}
		}
	}

	// 4. Cumulative Non-Monotonic Sum (60 series x 84 pts = 5,040 pts).
	{
		m := sm.Metrics().AppendEmpty()
		m.SetName("hc.cum_nonmono_sum")
		m.SetUnit("items")
		sum := m.SetEmptySum()
		sum.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
		sum.SetIsMonotonic(false)
		dps := sum.DataPoints()
		for s := range seriesCount {
			val := 50.0
			for i := range pointsPerSeries {
				ts := pcommon.Timestamp(base.Add(time.Duration(i) * time.Minute).UnixNano())
				dp := dps.AppendEmpty()
				dp.SetStartTimestamp(pcommon.Timestamp(baseNS))
				dp.SetTimestamp(ts)
				putSeriesAttrs(dp.Attributes(), s)
				delta := float64(((s+i*5)%21)-10) * 1.5
				val += delta
				if s == 2 && i == 15 {
					dp.SetDoubleValue(math.Copysign(0, -1))
				} else if s%2 == 0 {
					dp.SetIntValue(int64(val))
				} else {
					dp.SetDoubleValue(val)
				}
				addRichExemplars(dp.Exemplars(), ts, s, i, i == 35 && s < 10)
			}
		}
	}

	// 5. Delta Explicit-Bucket Histogram (60 series x 84 pts = 5,040 pts, optional NULL sum/min/max).
	{
		m := sm.Metrics().AppendEmpty()
		m.SetName("hc.delta_explicit_hist")
		m.SetUnit("ms")
		hist := m.SetEmptyHistogram()
		hist.SetAggregationTemporality(pmetric.AggregationTemporalityDelta)
		dps := hist.DataPoints()
		bounds := []float64{5, 10, 25, 50, 100, 250, 500, 1000}
		for s := range seriesCount {
			for i := range pointsPerSeries {
				ts := pcommon.Timestamp(base.Add(time.Duration(i) * time.Minute).UnixNano())
				dp := dps.AppendEmpty()
				dp.SetStartTimestamp(ts - pcommon.Timestamp(time.Minute))
				dp.SetTimestamp(ts)
				putSeriesAttrs(dp.Attributes(), s)
				dp.ExplicitBounds().FromRaw(bounds)
				counts := make([]uint64, len(bounds)+1)
				var total uint64
				for b := range counts {
					c := uint64((s + i + b*3) % 7)
					counts[b] = c
					total += c
				}
				if total == 0 {
					counts[1] = 1
					total = 1
				}
				dp.BucketCounts().FromRaw(counts)
				dp.SetCount(total)
				if s%7 != 0 {
					if s == 3 && i == 12 {
						dp.SetSum(math.Copysign(0, -1))
					} else {
						dp.SetSum(float64(total) * 32.5)
					}
					dp.SetMin(2.5)
					dp.SetMax(640.0)
				}
				addRichExemplars(dp.Exemplars(), ts, s, i, i == 40 && s < 10)
			}
		}
	}

	// 6. Cumulative Exponential Histogram (60 series x 84 pts = 5,040 pts, varying scales, zero thresholds, resets, neg buckets).
	{
		m := sm.Metrics().AppendEmpty()
		m.SetName("hc.cum_exp_hist")
		m.SetUnit("ms")
		eh := m.SetEmptyExponentialHistogram()
		eh.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
		dps := eh.DataPoints()
		thresholds := []float64{0, 0.001, 0.05}
		for s := range seriesCount {
			var pos [6]uint64
			var neg [3]uint64
			var zeroCnt uint64
			var sumVal float64
			for i := range pointsPerSeries {
				ts := pcommon.Timestamp(base.Add(time.Duration(i) * time.Minute).UnixNano())
				dp := dps.AppendEmpty()
				dp.SetStartTimestamp(pcommon.Timestamp(baseNS))
				dp.SetTimestamp(ts)
				putSeriesAttrs(dp.Attributes(), s)
				scale := int32((s + i/28) % 3)
				if i > 0 && i%28 == 0 {
					// Reset counter and possibly switch scale.
					pos = [6]uint64{}
					neg = [3]uint64{}
					zeroCnt = 0
					sumVal = 0
				}
				dp.SetScale(scale)
				dp.SetZeroThreshold(thresholds[(s+i/28)%len(thresholds)])
				zeroCnt += uint64(1 + (s+i)%3)
				var total = zeroCnt
				for b := range pos {
					pos[b] += uint64(1 + (s+i+b)%4)
					total += pos[b]
				}
				for b := range neg {
					neg[b] += uint64((s + i + b) % 2)
					total += neg[b]
				}
				dp.SetZeroCount(zeroCnt)
				dp.Positive().SetOffset(int32(s % 3))
				dp.Positive().BucketCounts().FromRaw(pos[:])
				if s%3 == 0 {
					dp.Negative().SetOffset(int32(s % 2))
					dp.Negative().BucketCounts().FromRaw(neg[:])
				} else {
					total -= neg[0] + neg[1] + neg[2]
				}
				dp.SetCount(total)
				sumVal += float64(total) * 0.25
				if s%8 != 0 {
					dp.SetSum(sumVal)
					dp.SetMin(-2.0)
					dp.SetMax(128.0)
				}
				addRichExemplars(dp.Exemplars(), ts, s, i, i == 45 && s < 10)
			}
		}
	}

	// Edge-case 7: Delta Exponential Histogram (varying scales & zero thresholds, empty & non-empty negative buckets).
	{
		m := sm.Metrics().AppendEmpty()
		m.SetName("hc.delta_exp_hist")
		m.SetUnit("s")
		eh := m.SetEmptyExponentialHistogram()
		eh.SetAggregationTemporality(pmetric.AggregationTemporalityDelta)
		dps := eh.DataPoints()
		for s := range 12 {
			for i := range 30 {
				ts := pcommon.Timestamp(base.Add(time.Duration(i) * time.Minute).UnixNano())
				dp := dps.AppendEmpty()
				dp.SetStartTimestamp(ts - pcommon.Timestamp(time.Minute))
				dp.SetTimestamp(ts)
				putSeriesAttrs(dp.Attributes(), s)
				dp.SetScale(int32((s + i) % 3))
				dp.SetZeroThreshold(float64(i%3) * 0.5)
				z := uint64(1 + i%3)
				pCounts := []uint64{uint64(2 + s%4), uint64(1 + i%5), uint64(3)}
				nCounts := []uint64{uint64(i % 2), uint64(1)}
				dp.SetZeroCount(z)
				dp.Positive().SetOffset(int32((s + i) % 4))
				dp.Positive().BucketCounts().FromRaw(pCounts)
				total := z + pCounts[0] + pCounts[1] + pCounts[2]
				if i%2 == 0 {
					dp.Negative().SetOffset(int32(s % 2))
					dp.Negative().BucketCounts().FromRaw(nCounts)
					total += nCounts[0] + nCounts[1]
				}
				dp.SetCount(total)
				if i%5 != 0 {
					dp.SetSum(float64(total) * 1.5)
					dp.SetMin(-1.0)
					dp.SetMax(32.0)
				}
				addRichExemplars(dp.Exemplars(), ts, s, i, i == 5 && s < 2)
			}
		}
	}

	// Edge-case 8: Cumulative Explicit Histogram with bounds mismatch + resets.
	{
		m := sm.Metrics().AppendEmpty()
		m.SetName("hc.cum_explicit_hist")
		m.SetUnit("ms")
		hist := m.SetEmptyHistogram()
		hist.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
		dps := hist.DataPoints()
		for s := range 8 {
			var acc uint64
			for i := range 24 {
				ts := pcommon.Timestamp(base.Add(time.Duration(i) * time.Minute).UnixNano())
				dp := dps.AppendEmpty()
				dp.SetStartTimestamp(pcommon.Timestamp(baseNS))
				dp.SetTimestamp(ts)
				putSeriesAttrs(dp.Attributes(), s)
				if i == 12 {
					acc = 1
				} else {
					acc += uint64(2 + s)
				}
				if s == 7 && i >= 12 {
					dp.ExplicitBounds().FromRaw([]float64{5, 50, 500})
					dp.BucketCounts().FromRaw([]uint64{acc, 0, 0, 0})
				} else {
					dp.ExplicitBounds().FromRaw([]float64{10, 20, 30})
					dp.BucketCounts().FromRaw([]uint64{acc, 0, 0, 0})
				}
				dp.SetCount(acc)
				dp.SetSum(float64(acc) * 4.0)
			}
		}
	}

	// Edge-case 9: DST transitions (America/New_York spring-forward 2026-03-08 & fall-back 2026-11-01).
	{
		m := sm.Metrics().AppendEmpty()
		m.SetName("hc.dst_gauge")
		dps := m.SetEmptyGauge().DataPoints()
		spring := time.Date(2026, 3, 8, 5, 0, 0, 0, time.UTC)
		fall := time.Date(2026, 11, 1, 4, 0, 0, 0, time.UTC)
		for s := range 4 {
			for i := range 24 {
				if s == 1 && i >= 10 && i < 14 {
					continue
				}
				ts := pcommon.Timestamp(spring.Add(time.Duration(i*15) * time.Minute).UnixNano())
				dp := dps.AppendEmpty()
				dp.SetTimestamp(ts)
				dp.Attributes().PutStr("phase", "spring")
				dp.Attributes().PutInt("idx", int64(s))
				dp.SetDoubleValue(float64(i*2 + s))
			}
			for i := range 24 {
				if s == 2 && i >= 8 && i < 12 {
					continue
				}
				ts := pcommon.Timestamp(fall.Add(time.Duration(i*15) * time.Minute).UnixNano())
				dp := dps.AppendEmpty()
				dp.SetTimestamp(ts)
				dp.Attributes().PutStr("phase", "fall")
				dp.Attributes().PutInt("idx", int64(s))
				if s == 0 && i == 0 {
					dp.SetDoubleValue(math.Copysign(0, -1))
				} else {
					dp.SetDoubleValue(float64(i*3 - s))
				}
			}
		}
	}

	// Edge-case 10: Series label collisions (same display preview across types, absent vs empty, constant key).
	{
		m := sm.Metrics().AppendEmpty()
		m.SetName("hc.label_collisions")
		dps := m.SetEmptyGauge().DataPoints()
		ts := pcommon.Timestamp(baseNS)
		addPt := func(fn func(pcommon.Map), val float64) {
			dp := dps.AppendEmpty()
			dp.SetTimestamp(ts)
			dp.SetDoubleValue(val)
			dp.Attributes().PutStr("const_key", "same")
			fn(dp.Attributes())
		}
		addPt(func(a pcommon.Map) { a.PutStr("k", "1"); a.PutStr("b", "true") }, 1)
		addPt(func(a pcommon.Map) { a.PutInt("k", 1); a.PutBool("b", true) }, 2)
		addPt(func(a pcommon.Map) { a.PutDouble("k", 1.0); a.PutBool("b", true) }, 3)
		addPt(func(a pcommon.Map) { a.PutDouble("k", math.Copysign(0, -1)); a.PutStr("b", "") }, 4)
		addPt(func(a pcommon.Map) { a.PutDouble("k", 0.0); a.PutEmpty("b") }, 5)
		addPt(func(a pcommon.Map) { a.PutStr("k", "0") }, 6) // b is absent
		addPt(func(a pcommon.Map) { a.PutStr("k", "[absent]") }, 7)
		addPt(func(a pcommon.Map) { a.PutStr("extra", "only") }, 8) // k and b absent
	}

	require.NoError(tb, st.WithConn(func(conn driver.Conn) error {
		_, err := IngestReport(ctx, conn, redactiontest.SealMetrics(tb, md))
		return err
	}))

	// Normalize random datapoint & exemplar UUIDs to deterministic hashes of
	// (metric_id, series_id, point_ordinal) so repeated runs across processes
	// produce 100% byte-identical Arrow IPC and JSON outputs.
	require.NoError(tb, st.WithDBWrite(func(db *sql.DB) error {
		stmts := []string{
			`create temp table hill_dp_map as
			 select id as old_id,
			        md5(metric_id::varchar || ':' || series_id::varchar || ':' || point_ordinal::varchar)::uuid as new_id
			 from metric_points`,
			`update exemplars
			 set metric_datapoint_id = m.new_id,
			     id = md5(m.new_id::varchar || ':ex:' || exemplars.exemplar_ordinal::varchar)::uuid
			 from hill_dp_map m
			 where exemplars.metric_datapoint_id = m.old_id`,
			`update metric_points
			 set id = m.new_id
			 from hill_dp_map m
			 where metric_points.id = m.old_id`,
			`drop table hill_dp_map`,
		}
		for _, q := range stmts {
			if _, err := db.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("normalizing fixture UUIDs: %w", err)
			}
		}
		return nil
	}))

	metricIDs := map[string]string{}
	seriesIDs := map[string][]string{}
	contribID := map[string]string{}
	require.NoError(tb, st.WithDBRead(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `select name, id::varchar from metrics order by name`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name, id string
			if err := rows.Scan(&name, &id); err != nil {
				return err
			}
			metricIDs[name] = id
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for name, mid := range metricIDs {
			srows, err := db.QueryContext(ctx,
				`select distinct series_id::varchar from metric_points where metric_id = ?::uuid order by 1`, mid)
			if err != nil {
				return err
			}
			for srows.Next() {
				var sid string
				if err := srows.Scan(&sid); err != nil {
					srows.Close()
					return err
				}
				seriesIDs[name] = append(seriesIDs[name], sid)
			}
			srows.Close()
			if err := srows.Err(); err != nil {
				return err
			}
			var cid string
			err = db.QueryRowContext(ctx,
				`select id::varchar from metric_points where metric_id = ?::uuid order by timestamp desc, id asc limit 1`, mid).Scan(&cid)
			if err != nil {
				return err
			}
			contribID[name] = cid
		}
		return nil
	}))

	return hillClimbFixture{
		st:        st,
		metricIDs: metricIDs,
		seriesIDs: seriesIDs,
		contribID: contribID,
		baseNS:    baseNS,
		endNS:     endNS,
	}
}

func buildHillClimbCases(fix hillClimbFixture) []hillClimbCase {
	fullWindow := timerange.Bounded(fix.baseNS, fix.endNS)
	emptyWindow := timerange.Bounded(fix.endNS+int64(time.Hour), fix.endNS+int64(2*time.Hour))
	qList := []float64{0.5, 0.9, 0.99}

	pick := func(name string, n int) []string {
		all := fix.seriesIDs[name]
		if len(all) < n {
			return append([]string(nil), all...)
		}
		return append([]string(nil), all[:n]...)
	}

	springStart := time.Date(2026, 3, 8, 4, 0, 0, 0, time.UTC).UnixNano()
	springEnd := time.Date(2026, 3, 8, 12, 0, 0, 0, time.UTC).UnixNano()
	fallStart := time.Date(2026, 11, 1, 3, 0, 0, 0, time.UTC).UnixNano()
	fallEnd := time.Date(2026, 11, 1, 11, 0, 0, 0, time.UTC).UnixNano()

	return []hillClimbCase{
		// 6 Primary Benchmark Shapes (contribute to fitness f_k)
		{
			name:              "01_gauge",
			metricName:        "hc.gauge",
			timeRange:         fullWindow,
			targetBuckets:     128,
			viewBuckets:       120,
			sparklineBuckets:  64,
			selectedSeriesIDs: pick("hc.gauge", 5),
			tzName:            "America/New_York",
			isPrimaryShape:    true,
		},
		{
			name:              "02_delta_sum",
			metricName:        "hc.delta_sum",
			timeRange:         fullWindow,
			targetBuckets:     128,
			viewBuckets:       120,
			sparklineBuckets:  64,
			selectedSeriesIDs: pick("hc.delta_sum", 5),
			tzOffsetNs:        -7 * int64(time.Hour),
			isPrimaryShape:    true,
		},
		{
			name:              "03_cum_mono_sum",
			metricName:        "hc.cum_mono_sum",
			timeRange:         fullWindow,
			targetBuckets:     128,
			viewBuckets:       120,
			sparklineBuckets:  64,
			selectedSeriesIDs: pick("hc.cum_mono_sum", 5),
			tzName:            "America/New_York",
			isPrimaryShape:    true,
		},
		{
			name:              "04_cum_nonmono_sum",
			metricName:        "hc.cum_nonmono_sum",
			timeRange:         fullWindow,
			targetBuckets:     128,
			viewBuckets:       120,
			sparklineBuckets:  64,
			selectedSeriesIDs: pick("hc.cum_nonmono_sum", 5),
			tzOffsetNs:        3600 * int64(time.Second),
			isPrimaryShape:    true,
		},
		{
			name:             "05_delta_explicit_hist",
			metricName:       "hc.delta_explicit_hist",
			timeRange:        fullWindow,
			targetBuckets:    64,
			quantiles:        qList,
			viewBuckets:      0,
			sparklineBuckets: 0,
			tzName:           "America/New_York",
			isPrimaryShape:   true,
		},
		{
			name:             "06_cum_exp_hist",
			metricName:       "hc.cum_exp_hist",
			timeRange:        fullWindow,
			targetBuckets:    64,
			quantiles:        qList,
			viewBuckets:      0,
			sparklineBuckets: 0,
			tzOffsetNs:       -5 * int64(time.Hour),
			isPrimaryShape:   true,
		},

		// Oracle Edge Cases (verified byte-exact on every step)
		{
			name:             "edge_gauge_unreduced",
			metricName:       "hc.gauge",
			timeRange:        fullWindow,
			targetBuckets:    0,
			viewBuckets:      60,
			sparklineBuckets: 32,
		},
		{
			name:              "edge_gauge_one_bucket",
			metricName:        "hc.gauge",
			timeRange:         fullWindow,
			targetBuckets:     1,
			viewBuckets:       1,
			sparklineBuckets:  16,
			selectedSeriesIDs: pick("hc.gauge", 3),
		},
		{
			name:                 "edge_gauge_dp_limit_5",
			metricName:           "hc.gauge",
			timeRange:            fullWindow,
			targetBuckets:        64,
			viewBuckets:          60,
			sparklineBuckets:     32,
			datapointSeriesLimit: 5,
		},
		{
			name:               "edge_gauge_dp_series_refs",
			metricName:         "hc.gauge",
			timeRange:          fullWindow,
			targetBuckets:      64,
			viewBuckets:        60,
			sparklineBuckets:   32,
			datapointSeriesIDs: pick("hc.gauge", 3),
		},
		{
			name:               "edge_gauge_dp_series_empty",
			metricName:         "hc.gauge",
			timeRange:          fullWindow,
			targetBuckets:      64,
			viewBuckets:        60,
			sparklineBuckets:   32,
			datapointSeriesIDs: []string{},
		},
		{
			name:             "edge_gauge_series_filter_subset",
			metricName:       "hc.gauge",
			timeRange:        fullWindow,
			targetBuckets:    64,
			seriesIDs:        pick("hc.gauge", 4),
			viewBuckets:      60,
			sparklineBuckets: 32,
		},
		{
			name:             "edge_gauge_series_filter_empty",
			metricName:       "hc.gauge",
			timeRange:        fullWindow,
			targetBuckets:    64,
			seriesIDs:        []string{},
			viewBuckets:      60,
			sparklineBuckets: 32,
		},
		{
			name:             "edge_gauge_empty_window",
			metricName:       "hc.gauge",
			timeRange:        emptyWindow,
			targetBuckets:    64,
			viewBuckets:      60,
			sparklineBuckets: 32,
		},
		{
			name:              "edge_cum_mono_sum_agg_only",
			metricName:        "hc.cum_mono_sum",
			timeRange:         fullWindow,
			targetBuckets:     64,
			viewBuckets:       60,
			selectedSeriesIDs: pick("hc.cum_mono_sum", 4),
			aggregateOnly:     true,
		},
		{
			name:          "edge_delta_exp_hist_detail",
			metricName:    "hc.delta_exp_hist",
			timeRange:     fullWindow,
			targetBuckets: 16,
			quantiles:     qList,
			tzName:        "America/New_York",
		},
		{
			name:           "edge_delta_exp_hist_agg_contrib",
			metricName:     "hc.delta_exp_hist",
			timeRange:      fullWindow,
			targetBuckets:  16,
			quantiles:      qList,
			aggregateOnly:  true,
			contributionID: fix.contribID["hc.delta_exp_hist"],
		},
		{
			name:          "edge_cum_exp_hist_unreduced",
			metricName:    "hc.cum_exp_hist",
			timeRange:     fullWindow,
			targetBuckets: 0,
			quantiles:     qList,
		},
		{
			name:          "edge_cum_exp_hist_one_bucket",
			metricName:    "hc.cum_exp_hist",
			timeRange:     fullWindow,
			targetBuckets: 1,
			quantiles:     qList,
		},
		{
			name:           "edge_cum_exp_hist_agg_contrib",
			metricName:     "hc.cum_exp_hist",
			timeRange:      fullWindow,
			targetBuckets:  32,
			quantiles:      qList,
			aggregateOnly:  true,
			contributionID: fix.contribID["hc.cum_exp_hist"],
		},
		{
			name:          "edge_cum_exp_hist_empty_window",
			metricName:    "hc.cum_exp_hist",
			timeRange:     emptyWindow,
			targetBuckets: 32,
			quantiles:     qList,
		},
		{
			name:          "edge_cum_explicit_hist_mismatch",
			metricName:    "hc.cum_explicit_hist",
			timeRange:     fullWindow,
			targetBuckets: 4,
			quantiles:     qList,
		},
		{
			name:          "edge_cum_explicit_hist_agg_only",
			metricName:    "hc.cum_explicit_hist",
			timeRange:     fullWindow,
			targetBuckets: 4,
			quantiles:     qList,
			aggregateOnly: true,
		},
		{
			name:             "edge_dst_spring_forward",
			metricName:       "hc.dst_gauge",
			timeRange:        timerange.Bounded(springStart, springEnd),
			targetBuckets:    16,
			viewBuckets:      16,
			sparklineBuckets: 16,
			tzName:           "America/New_York",
		},
		{
			name:             "edge_dst_fall_back",
			metricName:       "hc.dst_gauge",
			timeRange:        timerange.Bounded(fallStart, fallEnd),
			targetBuckets:    16,
			viewBuckets:      16,
			sparklineBuckets: 16,
			tzName:           "America/New_York",
		},
		{
			name:             "edge_label_collisions",
			metricName:       "hc.label_collisions",
			timeRange:        timerange.TimeRange{},
			targetBuckets:    0,
			viewBuckets:      0,
			sparklineBuckets: 0,
		},
	}
}

func executeCaseArrow(ctx context.Context, db *sql.DB, mid string, c hillClimbCase) ([]byte, error) {
	res, err := ViewArrow(ctx, db, mid, c.timeRange, c.targetBuckets, c.seriesIDs,
		c.quantiles, c.tzOffsetNs, c.viewBuckets, c.sparklineBuckets,
		c.selectedSeriesIDs, c.tzName, c.datapointSeriesIDs, c.datapointSeriesLimit,
		c.aggregateOnly, c.contributionID)
	if err != nil {
		return nil, err
	}
	defer res.Close()
	var buf bytes.Buffer
	if err := res.Write(ctx, &buf); err != nil {
		return nil, err
	}
	return canonicalizeArrowIPC(buf.Bytes())
}

// canonicalizeArrowIPC decodes an Arrow IPC stream into a deterministic,
// bit-exact textual canonical representation of the schema and every non-null
// value (preserving IEEE-754 float64 bits such as -0.0 and NaN, variant bytes,
// map entry order, and null positions while ignoring undefined null-slot buffer
// padding in raw Arrow IPC frames).
func canonicalizeArrowIPC(raw []byte) ([]byte, error) {
	reader, err := ipc.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer reader.Release()

	var out bytes.Buffer
	out.WriteString("SCHEMA:\n")
	out.WriteString(reader.Schema().String())
	out.WriteString("\nROWS:\n")

	rowIdx := 0
	for reader.Next() {
		rec := reader.RecordBatch()
		for r := range int(rec.NumRows()) {
			fmt.Fprintf(&out, "row[%d]:{", rowIdx)
			for c := range int(rec.NumCols()) {
				if c > 0 {
					out.WriteByte(',')
				}
				out.WriteString(rec.Schema().Field(c).Name)
				out.WriteByte('=')
				if err := writeArrowValue(&out, rec.Column(c), r); err != nil {
					return nil, err
				}
			}
			out.WriteString("}\n")
			rowIdx++
		}
	}
	if err := reader.Err(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func writeArrowValue(out *bytes.Buffer, col arrow.Array, idx int) error {
	if col.IsNull(idx) {
		out.WriteString("NULL")
		return nil
	}
	switch a := col.(type) {
	case *array.Null:
		out.WriteString("NULL")
	case *array.Boolean:
		if a.Value(idx) {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case *array.Int8:
		fmt.Fprintf(out, "%d", a.Value(idx))
	case *array.Int16:
		fmt.Fprintf(out, "%d", a.Value(idx))
	case *array.Int32:
		fmt.Fprintf(out, "%d", a.Value(idx))
	case *array.Int64:
		fmt.Fprintf(out, "%d", a.Value(idx))
	case *array.Uint8:
		fmt.Fprintf(out, "%d", a.Value(idx))
	case *array.Uint16:
		fmt.Fprintf(out, "%d", a.Value(idx))
	case *array.Uint32:
		fmt.Fprintf(out, "%d", a.Value(idx))
	case *array.Uint64:
		fmt.Fprintf(out, "%d", a.Value(idx))
	case *array.Float32:
		fmt.Fprintf(out, "f32:0x%08x", math.Float32bits(a.Value(idx)))
	case *array.Float64:
		v := a.Value(idx)
		if math.IsNaN(v) {
			out.WriteString("f64:NaN")
		} else {
			fmt.Fprintf(out, "f64:0x%016x", math.Float64bits(v))
		}
	case *array.Decimal128:
		fmt.Fprintf(out, "d128:%s", a.Value(idx).BigInt().String())
	case *array.String:
		fmt.Fprintf(out, "%q", a.Value(idx))
	case *array.LargeString:
		fmt.Fprintf(out, "%q", a.Value(idx))
	case *array.Binary:
		fmt.Fprintf(out, "bin:%x", a.Value(idx))
	case *array.LargeBinary:
		fmt.Fprintf(out, "lbin:%x", a.Value(idx))
	case *array.FixedSizeBinary:
		fmt.Fprintf(out, "fbin:%x", a.Value(idx))
	case *array.Struct:
		stType := a.DataType().(*arrow.StructType)
		out.WriteByte('{')
		for f := range a.NumField() {
			if f > 0 {
				out.WriteByte(',')
			}
			out.WriteString(stType.Field(f).Name)
			out.WriteByte(':')
			if err := writeArrowValue(out, a.Field(f), idx); err != nil {
				return err
			}
		}
		out.WriteByte('}')
	case *array.List:
		start, end := a.ValueOffsets(idx)
		vals := a.ListValues()
		out.WriteByte('[')
		for i := int(start); i < int(end); i++ {
			if i > int(start) {
				out.WriteByte(',')
			}
			if err := writeArrowValue(out, vals, i); err != nil {
				return err
			}
		}
		out.WriteByte(']')
	case *array.LargeList:
		start, end := a.ValueOffsets(idx)
		vals := a.ListValues()
		out.WriteByte('[')
		for i := int(start); i < int(end); i++ {
			if i > int(start) {
				out.WriteByte(',')
			}
			if err := writeArrowValue(out, vals, i); err != nil {
				return err
			}
		}
		out.WriteByte(']')
	case *array.Map:
		start, end := a.ValueOffsets(idx)
		keys := a.Keys()
		items := a.Items()
		out.WriteString("map{")
		for i := int(start); i < int(end); i++ {
			if i > int(start) {
				out.WriteByte(',')
			}
			if err := writeArrowValue(out, keys, i); err != nil {
				return err
			}
			out.WriteString("=>")
			if err := writeArrowValue(out, items, i); err != nil {
				return err
			}
		}
		out.WriteByte('}')
	default:
		if ext, ok := col.(array.ExtensionArray); ok {
			out.WriteString("ext(")
			out.WriteString(ext.ExtensionType().ExtensionName())
			out.WriteString("):")
			return writeArrowValue(out, ext.Storage(), idx)
		}
		return fmt.Errorf("unsupported arrow column type %T (%s)", col, col.DataType())
	}
	return nil
}

func executeCaseJSON(ctx context.Context, db *sql.DB, mid string, c hillClimbCase) ([]byte, error) {
	if c.aggregateOnly {
		if c.contributionID != "" {
			return GetMetricAggregateView(ctx, db, mid, c.timeRange, c.targetBuckets, c.seriesIDs,
				c.quantiles, c.tzOffsetNs, c.viewBuckets, c.selectedSeriesIDs, c.tzName, c.contributionID)
		}
		return GetMetricAggregateView(ctx, db, mid, c.timeRange, c.targetBuckets, c.seriesIDs,
			c.quantiles, c.tzOffsetNs, c.viewBuckets, c.selectedSeriesIDs, c.tzName)
	}
	return GetMetricView(ctx, db, mid, c.timeRange, c.targetBuckets, c.seriesIDs,
		c.quantiles, c.tzOffsetNs, c.viewBuckets, c.sparklineBuckets,
		c.selectedSeriesIDs, c.tzName, c.datapointSeriesIDs, c.datapointSeriesLimit)
}

func TestMetricViewHillClimbOracle(t *testing.T) {
	fix := buildHillClimbFixture(t)
	cases := buildHillClimbCases(fix)
	ctx := context.Background()

	goldenDir := os.Getenv("HILL_CLIMB_GOLDEN_DIR")
	mode := os.Getenv("HILL_CLIMB_MODE")

	if mode == "record" {
		require.NotEmpty(t, goldenDir)
		require.NoError(t, os.MkdirAll(goldenDir, 0o755))
	}

	require.NoError(t, fix.st.WithDBRead(func(db *sql.DB) error {
		for _, c := range cases {
			mid := fix.metricIDs[c.metricName]
			require.NotEmpty(t, mid, "missing metric %s", c.metricName)

			arrowBytes, err := executeCaseArrow(ctx, db, mid, c)
			require.NoError(t, err, "arrow case %s", c.name)
			require.NotEmpty(t, arrowBytes, "arrow empty for %s", c.name)

			jsonBytes, err := executeCaseJSON(ctx, db, mid, c)
			require.NoError(t, err, "json case %s", c.name)
			require.NotEmpty(t, jsonBytes, "json empty for %s", c.name)

			// Verify determinism on second execution when recording or running standalone.
			if mode == "record" || mode == "" {
				arrowBytes2, err := executeCaseArrow(ctx, db, mid, c)
				require.NoError(t, err)
				require.True(t, bytes.Equal(arrowBytes, arrowBytes2),
					"arrow non-deterministic for %s (len %d vs %d)", c.name, len(arrowBytes), len(arrowBytes2))

				jsonBytes2, err := executeCaseJSON(ctx, db, mid, c)
				require.NoError(t, err)
				require.True(t, bytes.Equal(jsonBytes, jsonBytes2),
					"json non-deterministic for %s", c.name)
			}

			if goldenDir != "" {
				arrowPath := filepath.Join(goldenDir, c.name+".arrow")
				jsonPath := filepath.Join(goldenDir, c.name+".json")
				switch mode {
				case "record":
					require.NoError(t, os.WriteFile(arrowPath, arrowBytes, 0o644))
					require.NoError(t, os.WriteFile(jsonPath, jsonBytes, 0o644))
				case "verify":
					wantJSON, err := os.ReadFile(jsonPath)
					require.NoError(t, err, "read golden json %s", c.name)
					if !bytes.Equal(wantJSON, jsonBytes) {
						t.Errorf("JSON GOLDEN MISMATCH for %s (want %d B, got %d B):\nfirst diff at byte %d",
							c.name, len(wantJSON), len(jsonBytes), firstDiffByte(wantJSON, jsonBytes))
					}
					wantArrow, err := os.ReadFile(arrowPath)
					require.NoError(t, err, "read golden arrow %s", c.name)
					if !bytes.Equal(wantArrow, arrowBytes) {
						t.Errorf("ARROW GOLDEN MISMATCH for %s (want %d B, got %d B):\nfirst diff at byte %d",
							c.name, len(wantArrow), len(arrowBytes), firstDiffByte(wantArrow, arrowBytes))
					}
				}
			}
		}
		return nil
	}))
}

func firstDiffByte(a, b []byte) int {
	n := min(len(a), len(b))
	for i := range n {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

type operatorHotspot struct {
	name string
	ms   float64
	rows int64
	info string
}

type planStats struct {
	operators int
	latencyMS float64
	cpuMS     float64
	scans     map[string]int
	hotspots  []operatorHotspot
}

func asFloat(v any) float64 {
	f, _ := v.(float64)
	return f
}

func asStr(v any) string {
	s, _ := v.(string)
	return s
}

func explainMetricViewJSON(tb testing.TB, ctx context.Context, db *sql.DB, mid string, c hillClimbCase) planStats {
	tb.Helper()
	shape := metricViewShapeFor(ctx, db, mid)
	shape.AggregateOnly = c.aggregateOnly
	shape.ContributionID = c.contributionID
	query, args, err := metricViewSQL(shape, mid, c.timeRange, c.targetBuckets, c.seriesIDs,
		c.quantiles, c.tzOffsetNs, c.viewBuckets, c.sparklineBuckets,
		c.selectedSeriesIDs, c.tzName, c.datapointSeriesIDs, c.datapointSeriesLimit, true)
	require.NoError(tb, err)

	var explainKey, explainVal string
	err = db.QueryRowContext(ctx, "explain (analyze, format json) "+query, args...).Scan(&explainKey, &explainVal)
	require.NoError(tb, err)

	if dir := os.Getenv("HILL_CLIMB_EXPLAIN_DIR"); dir != "" {
		require.NoError(tb, os.MkdirAll(dir, 0o755))
		require.NoError(tb, os.WriteFile(filepath.Join(dir, c.name+".explain.json"), []byte(explainVal), 0o644))
	}

	var parsed any
	require.NoError(tb, json.Unmarshal([]byte(explainVal), &parsed))

	st := planStats{scans: map[string]int{}}
	var opTimingSumMS float64

	var walk func(node any)
	walk = func(node any) {
		switch m := node.(type) {
		case []any:
			for _, item := range m {
				walk(item)
			}
		case map[string]any:
			if lat := asFloat(m["latency"]); lat > 0 && st.latencyMS == 0 {
				st.latencyMS = lat * 1000.0
			}
			if cpu := asFloat(m["cpu_time"]); cpu > 0 && st.cpuMS == 0 {
				st.cpuMS = cpu * 1000.0
			}
			opName := asStr(m["operator_name"])
			if opName == "" {
				opName = asStr(m["name"])
			}
			opType := asStr(m["operator_type"])
			if opName != "" || opType != "" {
				st.operators++
				timing := asFloat(m["operator_timing"])
				if timing == 0 {
					timing = asFloat(m["timing"])
				}
				opTimingSumMS += timing * 1000.0
				card := int64(asFloat(m["operator_cardinality"]))
				if card == 0 {
					card = int64(asFloat(m["intermediate_rows"]))
				}
				if card == 0 {
					card = int64(asFloat(m["cardinality"]))
				}
				infoBytes, _ := json.Marshal(m["extra_info"])
				infoStr := string(infoBytes)
				if strings.Contains(opType, "SCAN") || strings.Contains(opName, "SCAN") {
					for _, tbl := range []string{"metric_points", "exemplars", "metric_records"} {
						if strings.Contains(infoStr, tbl) {
							st.scans[tbl]++
						}
					}
				}
				if len(infoStr) > 140 {
					infoStr = infoStr[:140] + "..."
				}
				label := opName
				if opType != "" && opType != opName {
					label = opType
				}
				st.hotspots = append(st.hotspots, operatorHotspot{
					name: label,
					ms:   timing * 1000.0,
					rows: card,
					info: infoStr,
				})
			}
			if children, ok := m["operator"]; ok {
				walk(children)
			}
			if children, ok := m["children"]; ok {
				walk(children)
			}
		}
	}
	walk(parsed)
	if st.cpuMS == 0 {
		st.cpuMS = opTimingSumMS
	}
	sort.Slice(st.hotspots, func(i, j int) bool {
		return st.hotspots[i].ms > st.hotspots[j].ms
	})
	return st
}

func TestMetricViewHillClimbFitness(t *testing.T) {
	if os.Getenv("HILL_CLIMB_FITNESS") == "" {
		t.Skip("set HILL_CLIMB_FITNESS=1 to measure warmed fitness and EXPLAIN ANALYZE")
	}
	fix := buildHillClimbFixture(t)
	cases := buildHillClimbCases(fix)
	ctx := context.Background()

	const warmups = 3
	const runs = 9

	var totalMedianMS float64
	var totalJSONMedianMS float64

	require.NoError(t, fix.st.WithDBRead(func(db *sql.DB) error {
		// Global warmup across all 6 primary shapes before timing.
		for _, c := range cases {
			if !c.isPrimaryShape {
				continue
			}
			mid := fix.metricIDs[c.metricName]
			res, err := ViewArrow(ctx, db, mid, c.timeRange, c.targetBuckets, c.seriesIDs,
				c.quantiles, c.tzOffsetNs, c.viewBuckets, c.sparklineBuckets,
				c.selectedSeriesIDs, c.tzName, c.datapointSeriesIDs, c.datapointSeriesLimit,
				c.aggregateOnly, c.contributionID)
			require.NoError(t, err)
			require.NoError(t, res.Write(ctx, io.Discard))
			res.Close()
		}

		for _, c := range cases {
			if !c.isPrimaryShape {
				continue
			}
			mid := fix.metricIDs[c.metricName]
			require.NotEmpty(t, mid)

			for range warmups {
				res, err := ViewArrow(ctx, db, mid, c.timeRange, c.targetBuckets, c.seriesIDs,
					c.quantiles, c.tzOffsetNs, c.viewBuckets, c.sparklineBuckets,
					c.selectedSeriesIDs, c.tzName, c.datapointSeriesIDs, c.datapointSeriesLimit,
					c.aggregateOnly, c.contributionID)
				require.NoError(t, err)
				require.NoError(t, res.Write(ctx, io.Discard))
				res.Close()
			}

			samples := make([]float64, 0, runs)
			for range runs {
				start := time.Now()
				res, err := ViewArrow(ctx, db, mid, c.timeRange, c.targetBuckets, c.seriesIDs,
					c.quantiles, c.tzOffsetNs, c.viewBuckets, c.sparklineBuckets,
					c.selectedSeriesIDs, c.tzName, c.datapointSeriesIDs, c.datapointSeriesLimit,
					c.aggregateOnly, c.contributionID)
				require.NoError(t, err)
				require.NoError(t, res.Write(ctx, io.Discard))
				res.Close()
				samples = append(samples, float64(time.Since(start).Microseconds())/1000.0)
			}
			slices.Sort(samples)
			med := samples[len(samples)/2]
			totalMedianMS += med

			for range 1 {
				_, err := executeCaseJSON(ctx, db, mid, c)
				require.NoError(t, err)
			}
			jsonSamples := make([]float64, 0, 5)
			for range 5 {
				start := time.Now()
				_, err := executeCaseJSON(ctx, db, mid, c)
				require.NoError(t, err)
				jsonSamples = append(jsonSamples, float64(time.Since(start).Microseconds())/1000.0)
			}
			slices.Sort(jsonSamples)
			jMed := jsonSamples[len(jsonSamples)/2]
			totalJSONMedianMS += jMed

			ps := explainMetricViewJSON(t, ctx, db, mid, c)
			t.Logf("SHAPE %-22s | arrow_med=%6.2f ms (min=%5.2f max=%5.2f) | json_med=%6.2f ms | ops=%3d | duckdb_lat=%6.2f ms cpu=%6.2f ms | scans=%v",
				c.name, med, samples[0], samples[len(samples)-1], jMed, ps.operators, ps.latencyMS, ps.cpuMS, ps.scans)
			limit := min(8, len(ps.hotspots))
			for i := range limit {
				h := ps.hotspots[i]
				t.Logf("    top[%d] %-24s %6.2f ms rows=%-6d %s", i+1, h.name, h.ms, h.rows, h.info)
			}
		}
		return nil
	}))

	t.Logf("FITNESS_TOTAL_ARROW_MEDIAN_MS=%.2f | TOTAL_JSON_MEDIAN_MS=%.2f", totalMedianMS, totalJSONMedianMS)
}

func BenchmarkMetricViewShapes(b *testing.B) {
	fix := buildHillClimbFixture(b)
	cases := buildHillClimbCases(fix)
	ctx := context.Background()

	for _, c := range cases {
		if !c.isPrimaryShape {
			continue
		}
		mid := fix.metricIDs[c.metricName]
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			require.NoError(b, fix.st.WithDBRead(func(db *sql.DB) error {
				for range 2 {
					res, err := ViewArrow(ctx, db, mid, c.timeRange, c.targetBuckets, c.seriesIDs,
						c.quantiles, c.tzOffsetNs, c.viewBuckets, c.sparklineBuckets,
						c.selectedSeriesIDs, c.tzName, c.datapointSeriesIDs, c.datapointSeriesLimit,
						c.aggregateOnly, c.contributionID)
					if err != nil {
						return err
					}
					_ = res.Write(ctx, io.Discard)
					res.Close()
				}
				b.ResetTimer()
				for range b.N {
					res, err := ViewArrow(ctx, db, mid, c.timeRange, c.targetBuckets, c.seriesIDs,
						c.quantiles, c.tzOffsetNs, c.viewBuckets, c.sparklineBuckets,
						c.selectedSeriesIDs, c.tzName, c.datapointSeriesIDs, c.datapointSeriesLimit,
						c.aggregateOnly, c.contributionID)
					if err != nil {
						return err
					}
					if err := res.Write(ctx, io.Discard); err != nil {
						res.Close()
						return err
					}
					res.Close()
				}
				return nil
			}))
		})
	}
}
