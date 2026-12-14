package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

func servicesRunAt(t *testing.T, endpoint string, at time.Time, args ...string) (string, error) {
	t.Helper()
	out, _, err := execCLI(t, cliOptions{now: fixedClock(at)},
		append([]string{"services", "--endpoint", endpoint}, args...)...)
	return out, err
}

func servicesResultAt(t *testing.T, endpoint string, at time.Time, args ...string) servicesResult {
	t.Helper()
	output, err := servicesRunAt(t, endpoint, at, append(args, "--json")...)
	require.NoError(t, err)
	var result servicesResult
	require.NoError(t, json.Unmarshal([]byte(output), &result))
	return result
}

func TestServicesThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, te, le, me := startAttributeIntegration(t)
	ctx := context.Background()

	// Each subtest occupies its own disjoint 1-hour window so read-only queries
	// share one Collector + DuckDB instance without cross-test interference.
	t.Run("counts across signals and namespaces", func(t *testing.T) {
		at := time.Unix(10000, 0)
		traces, logs, metrics := ptrace.NewTraces(), plog.NewLogs(), pmetric.NewMetrics()
		for group, namespace := range []string{"shop", "shop", "internal"} {
			rs, rl, rm := traces.ResourceSpans().AppendEmpty(), logs.ResourceLogs().AppendEmpty(), metrics.ResourceMetrics().AppendEmpty()
			for _, resource := range []pcommon.Resource{rs.Resource(), rl.Resource(), rm.Resource()} {
				resource.Attributes().PutStr("service.name", "payments")
				resource.Attributes().PutStr("service.namespace", namespace)
				resource.Attributes().PutStr("service.instance.id", fmt.Sprintf("instance-%d", group))
				resource.Attributes().PutStr("service.version", fmt.Sprintf("v%d", group))
			}
			ss := rs.ScopeSpans().AppendEmpty()
			for i, code := range []ptrace.StatusCode{ptrace.StatusCodeError, ptrace.StatusCodeUnset} {
				span := ss.Spans().AppendEmpty()
				span.SetTraceID(pcommon.TraceID{15: byte(i + 1)})  // A trace can cross resources and namespaces.
				span.SetSpanID(pcommon.SpanID{7: byte(group + 1)}) // Same span ID in different traces counts separately.
				span.SetStartTimestamp(8000000000000)
				span.SetEndTimestamp(8000000000001)
				span.Status().SetCode(code)
				span.Attributes().PutStr("service.namespace", "not-the-resource")
			}
			sl := rl.ScopeLogs().AppendEmpty()
			for _, severity := range []plog.SeverityNumber{plog.SeverityNumberError, plog.SeverityNumberFatal4, plog.SeverityNumberWarn} {
				log := sl.LogRecords().AppendEmpty()
				log.SetTimestamp(8500000000000)
				log.SetSeverityNumber(severity)
				// No correlation IDs: service discovery must still count these logs.
			}
			for scopeIndex := range 2 {
				sm := rm.ScopeMetrics().AppendEmpty()
				sm.Scope().SetName(fmt.Sprintf("scope-%d", scopeIndex))
				metric := sm.Metrics().AppendEmpty()
				metric.SetName("work") // Same name, distinct Metric identities by Scope.
				gauge := metric.SetEmptyGauge()
				for i := range 2 {
					dp := gauge.DataPoints().AppendEmpty()
					dp.SetTimestamp(9000000000000 + pcommon.Timestamp(i))
					dp.SetIntValue(int64(i))
					dp.Attributes().PutStr("route", fmt.Sprintf("/%d", i))
					if i == 0 {
						for j := range 2 {
							exemplar := dp.Exemplars().AppendEmpty()
							exemplar.SetTimestamp(pcommon.Timestamp(j + 1)) // Count exemplars of selected datapoints, not a separate time window.
							exemplar.SetIntValue(int64(j))
						}
					}
				}
			}
			histMetric := rm.ScopeMetrics().At(0).Metrics().AppendEmpty()
			histMetric.SetName("duration")
			hist := histMetric.SetEmptyHistogram()
			hist.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
			dp := hist.DataPoints().AppendEmpty()
			dp.SetTimestamp(9000000000002)
			dp.SetCount(1000)
			dp.BucketCounts().FromRaw([]uint64{1000})
		}
		logOnly := logs.ResourceLogs().AppendEmpty()
		logOnly.Resource().Attributes().PutStr("service.name", "logs-only")
		logOnly.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().SetObservedTimestamp(8500000000001)
		metricOnly := metrics.ResourceMetrics().AppendEmpty()
		metricOnly.Resource().Attributes().PutStr("service.name", "metrics-only")
		metric := metricOnly.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
		metric.SetName("usage")
		dp := metric.SetEmptyGauge().DataPoints().AppendEmpty()
		dp.SetTimestamp(8500000000002)
		dp.SetDoubleValue(1)
		stale := logs.ResourceLogs().AppendEmpty()
		stale.Resource().Attributes().PutStr("service.name", "outside-window")
		stale.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().SetTimestamp(10000000000001)
		empty := metrics.ResourceMetrics().AppendEmpty()
		empty.Resource().Attributes().PutStr("service.name", "no-datapoints")
		emptyMetric := empty.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
		emptyMetric.SetName("empty")
		emptyMetric.SetEmptyGauge()
		require.NoError(t, te.ConsumeTraces(ctx, traces))
		require.NoError(t, le.ConsumeLogs(ctx, logs))
		require.NoError(t, me.ConsumeMetrics(ctx, metrics))

		result := servicesResultAt(t, endpoint, at)
		require.NotNil(t, result.StartTime)
		require.NotNil(t, result.EndTime)
		assert.Equal(t, "6400000000000", *result.StartTime)
		assert.Equal(t, "10000000000000", *result.EndTime)
		assert.False(t, result.Truncated)
		assertServiceSummaries(t, stringServiceSummaries([]serviceSummary{
			{ServiceName: "logs-only", LogCount: 1, LogSeverityCounts: logSeverityCounts{Other: 1}, LastSeen: "8500000000001"},
			{ServiceName: "metrics-only", MetricCount: 1, DataPointCount: 1, LastSeen: "8500000000002"},
			{ServiceNamespace: "internal", ServiceName: "payments", TraceCount: 2, SpanCount: 2, ErrorSpanCount: 1, LogCount: 3, ErrorLogCount: 2, LogSeverityCounts: logSeverityCounts{Warn: 1, Error: 1, Fatal: 1}, MetricCount: 3, DataPointCount: 5, ExemplarCount: 4, LastSeen: "9000000000002"},
			{ServiceNamespace: "shop", ServiceName: "payments", TraceCount: 2, SpanCount: 4, ErrorSpanCount: 2, LogCount: 6, ErrorLogCount: 4, LogSeverityCounts: logSeverityCounts{Warn: 2, Error: 2, Fatal: 2}, MetricCount: 6, DataPointCount: 10, ExemplarCount: 8, LastSeen: "9000000000002"},
		}), result.Services)
		filtered := servicesResultAt(t, endpoint, at, "--service", "payments")
		assert.Equal(t, result.Services[2:], filtered.Services, "name-only filtering must retain separate namespaces")
		assert.Empty(t, servicesResultAt(t, endpoint, at, "--service", "pay").Services, "the existing service filter is exact, not substring matching")
		limited := servicesResultAt(t, endpoint, at, "--limit", "3")
		assert.True(t, limited.Truncated)
		assert.Equal(t, result.Services[:3], limited.Services)
		assert.False(t, servicesResultAt(t, endpoint, at, "--limit", "4").Truncated)
		output, err := servicesRunAt(t, endpoint, at, "--limit", "3")
		require.NoError(t, err)
		for _, field := range []string{"serviceNamespace", "serviceName", "spanCount", "errorSpanCount", "logCount", "errorLogCount", "metricCount", "dataPointCount", "lastSeen", "more rows available"} {
			assert.Contains(t, output, field)
		}
	})

	t.Run("namespace presence and quoted names", func(t *testing.T) {
		at := time.Unix(20000, 0)
		const base = uint64(18000_000_000_000)
		logs := plog.NewLogs()
		name := "quote' OR true --\n\x1b[31m"
		for i, namespace := range []string{"", "", "shop", "internal"} {
			rl := logs.ResourceLogs().AppendEmpty()
			rl.Resource().Attributes().PutStr("service.name", name)
			if i != 0 {
				rl.Resource().Attributes().PutStr("service.namespace", namespace)
			}
			log := rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
			log.SetTimestamp(pcommon.Timestamp(base + uint64(i)))
		}
		unnamed := logs.ResourceLogs().AppendEmpty()
		unnamed.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().SetTimestamp(pcommon.Timestamp(base + 4))
		require.NoError(t, le.ConsumeLogs(ctx, logs))

		result := servicesResultAt(t, endpoint, at, "--service", name)
		assertServiceSummaries(t, stringServiceSummaries([]serviceSummary{
			{ServiceName: name, LogCount: 2, LogSeverityCounts: logSeverityCounts{Other: 2}, LastSeen: fmt.Sprint(base + 1)},
			{ServiceNamespace: "internal", ServiceName: name, LogCount: 1, LogSeverityCounts: logSeverityCounts{Other: 1}, LastSeen: fmt.Sprint(base + 3)},
			{ServiceNamespace: "shop", ServiceName: name, LogCount: 1, LogSeverityCounts: logSeverityCounts{Other: 1}, LastSeen: fmt.Sprint(base + 2)},
		}), result.Services)
		all := servicesResultAt(t, endpoint, at)
		require.Len(t, all.Services, 4)
		assertServiceSummaries(t, []serviceSummary{{ServiceNameKind: "missing", ServiceNamespaceKind: "string", LogCount: 1, LogSeverityCounts: logSeverityCounts{Other: 1}, LastSeen: fmt.Sprint(base + 4)}}, all.Services[:1])
		output, err := servicesRunAt(t, endpoint, at, "--service", name)
		require.NoError(t, err)
		assert.NotContains(t, output, "\x1b")
		assert.Contains(t, output, `\n\u001b[31m`)

		// Summary grouping must not erase namespace presence in the received Resource.
		values := mustRunCLIAt(t, at, "attributes", "values", "service.namespace", "--signal", "logs", "--owner-type", "resource", "--json", "--endpoint", endpoint)
		var attributes attributeValuesResult
		require.NoError(t, json.Unmarshal([]byte(values), &attributes))
		require.Len(t, attributes.Values, 3)
		for _, value := range attributes.Values {
			assert.Equal(t, uint64(1), value.Count)
			assert.Equal(t, uint64(3), value.Denominator)
		}
	})

	t.Run("time bounds severity and exact timestamps", func(t *testing.T) {
		at := time.Unix(30000, 0)
		const start = uint64(26400_000_000_000)
		const mid = uint64(28000_000_000_000)
		const end = uint64(30000_000_000_000)
		logs := plog.NewLogs()
		rl := logs.ResourceLogs().AppendEmpty()
		rl.Resource().Attributes().PutStr("service.name", "time-test")
		sl := rl.ScopeLogs().AppendEmpty()
		for _, record := range []struct {
			timestamp, observed uint64
			severity            plog.SeverityNumber
		}{
			{start, 0, 17}, {end, 0, 24}, {0, mid, 16},
			{mid + 1, end + 1, 0}, {mid + 2, 0, 25}, {mid + 3, 0, -1},
			{start - 1, mid, 17}, {end + 1, mid, 17},
			{0, 0, 0}, {math.MaxUint64, 0, 17},
		} {
			log := sl.LogRecords().AppendEmpty()
			log.SetTimestamp(pcommon.Timestamp(record.timestamp))
			log.SetObservedTimestamp(pcommon.Timestamp(record.observed))
			log.SetSeverityNumber(record.severity)
			log.SetSeverityText("ERROR") // Text must not override received numeric severity.
		}
		traces := ptrace.NewTraces()
		rs := traces.ResourceSpans().AppendEmpty()
		rs.Resource().Attributes().PutStr("service.name", "time-test")
		ss := rs.ScopeSpans().AppendEmpty()
		for i, timestamp := range []uint64{start, end, start - 1, end + 1} {
			span := ss.Spans().AppendEmpty()
			span.SetTraceID(pcommon.TraceID{14: 3, 15: byte(i + 1)})
			span.SetSpanID(pcommon.SpanID{7: 1})
			span.SetStartTimestamp(pcommon.Timestamp(timestamp))
			span.SetEndTimestamp(pcommon.Timestamp(timestamp + 5000000000000))
			span.Status().SetCode(ptrace.StatusCode(i + 1)) // Only received code 2 counts as Error.
		}
		metrics := pmetric.NewMetrics()
		rm := metrics.ResourceMetrics().AppendEmpty()
		rm.Resource().Attributes().PutStr("service.name", "time-test")
		metric := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
		metric.SetName("measurement")
		gauge := metric.SetEmptyGauge()
		for _, timestamp := range []uint64{start, end, start - 1, end + 1} {
			dp := gauge.DataPoints().AppendEmpty()
			dp.SetTimestamp(pcommon.Timestamp(timestamp))
			dp.SetIntValue(1)
			dp.Exemplars().AppendEmpty().SetIntValue(1)
		}
		require.NoError(t, te.ConsumeTraces(ctx, traces))
		require.NoError(t, le.ConsumeLogs(ctx, logs))
		require.NoError(t, me.ConsumeMetrics(ctx, metrics))

		assertServiceSummaries(t, stringServiceSummaries([]serviceSummary{{ServiceName: "time-test", TraceCount: 2, SpanCount: 2, ErrorSpanCount: 1, LogCount: 6, ErrorLogCount: 2, LogSeverityCounts: logSeverityCounts{Warn: 1, Error: 1, Fatal: 1, Other: 3}, MetricCount: 1, DataPointCount: 2, ExemplarCount: 2, LastSeen: fmt.Sprint(end)}}), servicesResultAt(t, endpoint, at).Services)
		maxTime := "2554-07-21T23:34:33.709551615Z"
		assertServiceSummaries(t, stringServiceSummaries([]serviceSummary{{ServiceName: "time-test", LogCount: 1, ErrorLogCount: 1, LogSeverityCounts: logSeverityCounts{Error: 1}, LastSeen: "18446744073709551615"}}), servicesResultAt(t, endpoint, at, "--start", maxTime, "--end", maxTime).Services)
		openEnd := servicesResultAt(t, endpoint, at, "--start", maxTime)
		assert.Nil(t, openEnd.EndTime)
		assert.Equal(t, "18446744073709551615", openEnd.Services[0].LastSeen)
		zero := servicesResultAt(t, endpoint, at, "--end", "1970-01-01T00:00:00Z")
		assert.Nil(t, zero.StartTime)
		assertServiceSummaries(t, stringServiceSummaries([]serviceSummary{{ServiceName: "time-test", LogCount: 1, LogSeverityCounts: logSeverityCounts{Other: 1}, LastSeen: "0"}}), zero.Services)
	})

	t.Run("same-kind display collision identities", func(t *testing.T) {
		at := time.Unix(40000, 0)
		data := plog.NewLogs()
		for _, number := range []any{int64(1), float64(1)} {
			resource := data.ResourceLogs().AppendEmpty()
			require.NoError(t, resource.Resource().Attributes().PutEmpty("service.name").FromRaw([]any{number}))
			resource.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().SetTimestamp(38000_000_000_000)
		}
		require.NoError(t, le.ConsumeLogs(ctx, data))
		result := servicesResultAt(t, endpoint, at)
		require.Len(t, result.Services, 2)
		left, right := result.Services[0], result.Services[1]
		require.Equal(t, left.ServiceName, right.ServiceName)
		require.Equal(t, "array", left.ServiceNameKind)
		require.Equal(t, left.ServiceNameKind, right.ServiceNameKind)
		require.NotEmpty(t, left.ServiceIdentity)
		require.NotEqual(t, left.ServiceIdentity, right.ServiceIdentity)
		require.Regexp(t, `^[0-9a-f]{64}$`, left.ServiceIdentity)
		require.Regexp(t, `^[0-9a-f]{64}$`, right.ServiceIdentity)
		require.Equal(t, result.Services, servicesResultAt(t, endpoint, at).Services)
	})

	for idx, key := range []string{"service.name", "service.namespace"} {
		t.Run("separate received identity types/"+key, func(t *testing.T) {
			at := time.Unix(int64(50000+idx*10000), 0)
			base := uint64(48000+idx*10000) * 1_000_000_000
			traces, logs, metrics := ptrace.NewTraces(), plog.NewLogs(), pmetric.NewMetrics()
			for i := range 3 {
				rs, rl, rm := traces.ResourceSpans().AppendEmpty(), logs.ResourceLogs().AppendEmpty(), metrics.ResourceMetrics().AppendEmpty()
				for _, resource := range []pcommon.Resource{rs.Resource(), rl.Resource(), rm.Resource()} {
					resource.Attributes().PutStr("service.name", "42")
					resource.Attributes().PutStr("service.namespace", "42")
					switch i {
					case 1:
						resource.Attributes().PutInt(key, 42)
					case 2:
						resource.Attributes().PutStr("service.name", "healthy")
						resource.Attributes().PutStr("service.namespace", "shop")
					}
				}
				timestamp := pcommon.Timestamp(base + uint64(i))
				span := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
				span.SetTraceID(pcommon.TraceID{14: byte(5 + idx), 15: byte(i + 1)})
				span.SetSpanID(pcommon.SpanID{7: 1})
				span.SetStartTimestamp(timestamp)
				span.SetEndTimestamp(timestamp + 1)
				rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().SetTimestamp(timestamp)
				metric := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
				metric.SetName("usage")
				dp := metric.SetEmptyGauge().DataPoints().AppendEmpty()
				dp.SetTimestamp(timestamp)
				dp.SetIntValue(1)
			}
			require.NoError(t, te.ConsumeTraces(ctx, traces))
			require.NoError(t, le.ConsumeLogs(ctx, logs))
			require.NoError(t, me.ConsumeMetrics(ctx, metrics))

			result := servicesResultAt(t, endpoint, at)
			expected := stringServiceSummaries([]serviceSummary{
				{ServiceName: "42", ServiceNamespace: "42", TraceCount: 1, SpanCount: 1, LogCount: 1, LogSeverityCounts: logSeverityCounts{Other: 1}, MetricCount: 1, DataPointCount: 1, LastSeen: fmt.Sprint(base + 1)},
				{ServiceName: "42", ServiceNamespace: "42", TraceCount: 1, SpanCount: 1, LogCount: 1, LogSeverityCounts: logSeverityCounts{Other: 1}, MetricCount: 1, DataPointCount: 1, LastSeen: fmt.Sprint(base)},
				{ServiceName: "healthy", ServiceNamespace: "shop", TraceCount: 1, SpanCount: 1, LogCount: 1, LogSeverityCounts: logSeverityCounts{Other: 1}, MetricCount: 1, DataPointCount: 1, LastSeen: fmt.Sprint(base + 2)},
			})
			if key == "service.name" {
				expected[0].ServiceNameKind = "int64"
			} else {
				expected[0].ServiceNamespaceKind = "int64"
			}
			assertServiceSummaries(t, expected, result.Services)
			filtered := servicesResultAt(t, endpoint, at, "--service", "42")
			assert.Equal(t, result.Services[:2], filtered.Services)
			limited := servicesResultAt(t, endpoint, at, "--limit", "1")
			assert.Equal(t, result.Services[:1], limited.Services, "limit applies after grouping typed identities")
			assert.True(t, limited.Truncated)
			for _, signal := range []string{"traces", "logs", "metrics"} {
				var attributes attributeValuesResult
				output := mustRunCLIAt(t, at, "attributes", "values", key, "--signal", signal, "--owner-type", "resource", "--service", "42", "--json", "--endpoint", endpoint)
				require.NoError(t, json.Unmarshal([]byte(output), &attributes))
				require.Len(t, attributes.Values, 2)
				assert.JSONEq(t, `{"kind":"int64","value":"42"}`, string(attributes.Values[0].Value))
				assert.JSONEq(t, `{"kind":"string","value":"42"}`, string(attributes.Values[1].Value))
				for _, value := range attributes.Values {
					assert.Equal(t, uint64(1), value.Count, signal)
				}
			}
		})
	}

	t.Run("table identity finds service map connections", func(t *testing.T) {
		at := time.Unix(70000, 0)
		traces := ptrace.NewTraces()
		for i, name := range []string{"checkout", "payments", "shipping"} {
			rs := traces.ResourceSpans().AppendEmpty()
			rs.Resource().Attributes().PutStr("service.name", name)
			span := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
			span.SetTraceID(pcommon.TraceID{14: 7, 15: 1})
			span.SetSpanID(pcommon.SpanID{7: byte(i + 1)})
			span.SetStartTimestamp(68000_000_000_000)
			span.SetEndTimestamp(68000_000_000_001)
			if i > 0 {
				span.SetParentSpanID(pcommon.SpanID{7: 1})
				span.Status().SetCode(ptrace.StatusCodeError)
			}
		}
		require.NoError(t, te.ConsumeTraces(t.Context(), traces))

		services := servicesResultAt(t, endpoint, at)
		require.Len(t, services.Services, 3)
		source, target := services.Services[0], services.Services[1]
		require.Equal(t, "checkout", source.ServiceName)
		catalogue, err := servicesRunAt(t, endpoint, at)
		require.NoError(t, err)
		require.Contains(t, catalogue, source.ServiceIdentity)

		for _, ref := range []string{source.ServiceIdentity, target.ServiceIdentity} {
			output, err := servicesRunAt(t, endpoint, at, "connections", ref, "--json", "--limit", "1")
			require.NoError(t, err)
			var result struct {
				Connections []struct {
					Source, Target                        serviceSummary
					SpanCount, TraceCount, ErrorSpanCount uint64
				}
				Truncated bool
			}
			require.NoError(t, json.Unmarshal([]byte(output), &result))
			require.Len(t, result.Connections, 1)
			edge := result.Connections[0]
			require.Equal(t, source.ServiceIdentity, edge.Source.ServiceIdentity)
			if ref == target.ServiceIdentity {
				require.Equal(t, target.ServiceIdentity, edge.Target.ServiceIdentity)
			}
			require.Equal(t, [3]uint64{1, 1, 1}, [3]uint64{edge.SpanCount, edge.TraceCount, edge.ErrorSpanCount})
			require.Equal(t, ref == source.ServiceIdentity, result.Truncated)
		}

		table, err := servicesRunAt(t, endpoint, at, "connections", source.ServiceIdentity, "--limit", "1")
		require.NoError(t, err)
		require.Contains(t, table, "checkout")
		_, hint, ok := strings.Cut(table, "[next page: use ")
		require.True(t, ok)
		flags, _, ok := strings.Cut(hint, " instead of relative time]")
		require.True(t, ok)
		require.Equal(t, "--offset 1 --start 1970-01-01T18:26:40Z --end 1970-01-01T19:26:40Z", flags)
		require.Contains(t, table, "errorSpanCount")

		next, err := servicesRunAt(t, endpoint, time.Unix(80000, 0), append([]string{"connections", source.ServiceIdentity, "--limit", "1"}, strings.Fields(flags)...)...)
		require.NoError(t, err)
		require.NotContains(t, next, "next page")
		for _, name := range []string{"payments", "shipping"} {
			require.NotEqual(t, strings.Contains(table, name), strings.Contains(next, name))
		}
	})
}

func TestServicesDefaultLimitAndEmptyStore(t *testing.T) {
	t.Parallel()
	endpoint, _, le, _ := startAttributeIntegration(t)
	output, err := servicesRunAt(t, endpoint, defaultTestClock, "--json")
	require.NoError(t, err)
	assert.JSONEq(t, `{"startTime":"6400000000000","endTime":"10000000000000","services":[],"truncated":false}`, output)

	logs := plog.NewLogs()
	for i := range 26 {
		rl := logs.ResourceLogs().AppendEmpty()
		rl.Resource().Attributes().PutStr("service.name", fmt.Sprintf("service-%02d", i))
		rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().SetTimestamp(8000000000000)
	}
	require.NoError(t, le.ConsumeLogs(context.Background(), logs))

	result := servicesResultAt(t, endpoint, defaultTestClock)
	require.Len(t, result.Services, 25)
	assert.True(t, result.Truncated)
	assert.Equal(t, "service-00", result.Services[0].ServiceName)
	assert.Equal(t, "service-24", result.Services[24].ServiceName)
	full := servicesResultAt(t, endpoint, defaultTestClock, "--limit", "26")
	require.Len(t, full.Services, 26)
	assert.False(t, full.Truncated)
}

func stringServiceSummaries(services []serviceSummary) []serviceSummary {
	for i := range services {
		services[i].ServiceNameKind = "string"
		services[i].ServiceNamespaceKind = "string"
	}
	return services
}

func assertServiceSummaries(t *testing.T, expected, actual []serviceSummary) {
	t.Helper()
	values := append([]serviceSummary(nil), actual...)
	seen := map[string]bool{}
	for i, service := range values {
		require.Regexp(t, `^[0-9a-f]{64}$`, service.ServiceIdentity)
		require.False(t, seen[service.ServiceIdentity], "distinct groups need distinct references")
		seen[service.ServiceIdentity] = true
		values[i].ServiceIdentity = ""
	}
	assert.Equal(t, expected, values)
}

func TestServicesOfflineHelpAndInvalidArguments(t *testing.T) {
	client := offlineHTTPClient(t)
	help, _, err := execCLI(t, cliOptions{client: client, mergeErr: true}, "services", "--help")
	require.NoError(t, err)
	assertGolden(t, "help_services", help)

	for _, args := range [][]string{
		{"unexpected"}, {"--limit", "0"}, {"--limit", "-1"}, {"--limit", "9223372036854775807"},
		{"--since", "0s"}, {"--since", "1h", "--start", "2026-10-02T00:00:00Z", "--end", "2026-10-02T01:00:00Z"},
		{"--start", "bad"}, {"--start", "2026-10-03T00:00:00Z", "--end", "2026-10-02T00:00:00Z"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			_, _, err := execCLI(t, cliOptions{client: client}, append([]string{"services"}, args...)...)
			require.Error(t, err)
		})
	}
}

func TestServicesTransportPreservesLargeCounts(t *testing.T) {
	viewer := staticRPCServer(t, `{"jsonrpc":"2.0","id":1,"result":{"columns":[{"name":"entry","type":"JSON"}],"rows":[[{"serviceNamespace":"shop","serviceName":"api","spanCount":9007199254740993,"errorSpanCount":0,"logCount":0,"errorLogCount":0,"metricCount":0,"dataPointCount":18446744073709551615,"lastSeen":"18446744073709551615"}]],"truncated":false}}`)
	result := servicesResultAt(t, viewer.URL, defaultTestClock)
	require.Len(t, result.Services, 1)
	assert.Equal(t, uint64(9007199254740993), result.Services[0].SpanCount)
	assert.Equal(t, uint64(math.MaxUint64), result.Services[0].DataPointCount)

	output, err := servicesRunAt(t, viewer.URL, defaultTestClock)
	require.NoError(t, err)
	assert.Contains(t, output, "9007199254740993")
	assert.Contains(t, output, "18446744073709551615")
}

func TestDecodeConnectionPage(t *testing.T) {
	endpoint := `{"serviceIdentity":"id","serviceNamespace":"","serviceName":""}`
	edge := `{"source":` + endpoint + `,"target":` + endpoint + `,"spanCount":1,"traceCount":1,"errorSpanCount":0}`
	page := func(edge string) string { return `{"rows":[[` + edge + `]],"truncated":false}` }
	for _, invalid := range []string{"null", "{}", `{"rows":[]}`, `{"rows":null,"truncated":false}`,
		page(`1`), page(`{}`), page(strings.Replace(edge, `"source":`, `"ignored":`, 1)),
		page(strings.Replace(edge, `"serviceIdentity":"id"`, `"serviceIdentity":null`, 1)),
		page(strings.Replace(edge, `"errorSpanCount":0`, `"errorSpanCount":null`, 1))} {
		_, _, _, err := decodeConnectionPage(json.RawMessage(invalid))
		require.Error(t, err, invalid)
	}
	entries, _, truncated, err := decodeConnectionPage(json.RawMessage(`{"rows":[],"truncated":false}`))
	require.NoError(t, err)
	require.Equal(t, []json.RawMessage{}, entries)
	require.False(t, truncated)
}

func TestServicesAndConnectionsAllTimeAnchorLatestAndEmptyHint(t *testing.T) {
	t.Parallel()
	endpoint, te, _, _ := startAttributeIntegration(t)
	ctx := context.Background()

	const histNs = uint64(1_577_836_800_000_000_000) // 2020-01-01T00:00:00Z
	traces := ptrace.NewTraces()
	for i, name := range []string{"checkout", "payments", "shipping"} {
		rs := traces.ResourceSpans().AppendEmpty()
		rs.Resource().Attributes().PutStr("service.name", name)
		span := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
		span.SetTraceID(pcommon.TraceID{14: 9, 15: 1})
		span.SetSpanID(pcommon.SpanID{7: byte(i + 1)})
		span.SetStartTimestamp(pcommon.Timestamp(histNs))
		span.SetEndTimestamp(pcommon.Timestamp(histNs + 1000))
		if i > 0 {
			span.SetParentSpanID(pcommon.SpanID{7: 1})
		}
	}
	require.NoError(t, te.ConsumeTraces(ctx, traces))

	laterNow := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)

	// 1. Default now-anchored services returns 0 rows and emits stderr hint, keeping --json stdout pure.
	out, errOut, err := execCLI(t, cliOptions{now: fixedClock(laterNow)}, "services", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	var emptySvc servicesResult
	require.NoError(t, json.Unmarshal([]byte(out), &emptySvc))
	assert.Empty(t, emptySvc.Services)
	assert.Equal(t, "Note: no records in the last 1h0m0s from now. Latest stored telemetry is 2020-01-01T00:00:00Z. Try --anchor latest or --all-time.\n", errOut)

	// Filter-aware wording when --service is passed.
	_, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, "services", "--service", "missing", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	assert.Equal(t, "Note: no matching records in the last 1h0m0s from now. Latest stored telemetry is 2020-01-01T00:00:00Z. Try --anchor latest or --all-time.\n", errOut)

	// 2. services --all-time --limit 2 enforces limit, sets null bounds, and writes truncation note to stderr.
	out, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, "services", "--endpoint", endpoint, "--all-time", "--limit", "2", "--json")
	require.NoError(t, err)
	assert.Equal(t, "Note: truncated at --limit 2. Narrow with filters or raise --limit to see more.\n", errOut)
	var allTimeSvc servicesResult
	require.NoError(t, json.Unmarshal([]byte(out), &allTimeSvc))
	assert.Nil(t, allTimeSvc.StartTime)
	assert.Nil(t, allTimeSvc.EndTime)
	assert.True(t, allTimeSvc.Truncated)
	require.Len(t, allTimeSvc.Services, 2)

	// 2b. services missing --service and out-of-range --start/--end hints write to stderr without modifying --json.
	out, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, "services", "--endpoint", endpoint, "--all-time", "--service", "missing", "--json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(out), &emptySvc))
	assert.Empty(t, emptySvc.Services)
	assert.Equal(t, "Hint: service \"missing\" not found. Available services: checkout, payments, shipping.\n", errOut)

	out, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, "services", "--endpoint", endpoint, "--start", "2026-01-01T00:00:00Z", "--end", "2026-01-01T01:00:00Z", "--json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(out), &emptySvc))
	assert.Empty(t, emptySvc.Services)
	assert.Equal(t, "Hint: no matching records in requested window. Stored telemetry spans 2020-01-01T00:00:00Z to 2020-01-01T00:00:00.000001Z. Try --all-time or adjust --start or --end.\n", errOut)

	// 3. services --anchor latest finds all 3 historical services.
	out, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, "services", "--endpoint", endpoint, "--anchor", "latest", "--json")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	var latestSvc servicesResult
	require.NoError(t, json.Unmarshal([]byte(out), &latestSvc))
	require.Len(t, latestSvc.Services, 3)
	checkoutIdentity := latestSvc.Services[0].ServiceIdentity

	// 4. Default now-anchored connections emits filter-aware trace hint on stderr, keeping --json stdout pure.
	out, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, "services", "connections", checkoutIdentity, "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	assert.Contains(t, out, `"connections":[]`)
	assert.Equal(t, "Note: no matching records in the last 1h0m0s from now. Latest stored trace telemetry is 2020-01-01T00:00:00Z. Try --anchor latest or --all-time.\n", errOut)

	// 5. connections --all-time --limit 1 emits --offset 1 --all-time (not fabricated start/end) and stderr truncation note.
	page1, errOut, err := execCLI(t, cliOptions{now: fixedClock(laterNow)}, "services", "connections", checkoutIdentity, "--endpoint", endpoint, "--all-time", "--limit", "1")
	require.NoError(t, err)
	assert.Equal(t, "Note: truncated at --limit 1. Narrow with filters or raise --limit to see more.\n", errOut)
	assert.Contains(t, page1, "[next page: use --offset 1 --all-time]")
	assert.NotContains(t, page1, "--start")

	page2, errOut, err := execCLI(t, cliOptions{now: fixedClock(laterNow)}, "services", "connections", checkoutIdentity, "--endpoint", endpoint, "--offset", "1", "--all-time", "--limit", "1")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.NotContains(t, page2, "next page")
	for _, targetName := range []string{"payments", "shipping"} {
		assert.NotEqual(t, strings.Contains(page1, targetName), strings.Contains(page2, targetName))
	}

	// 6. connections --anchor latest --since 30m --limit 1 pins page 2 to resolved UTC start/end bounds.
	latestPage1, errOut, err := execCLI(t, cliOptions{now: fixedClock(laterNow)}, "services", "connections", checkoutIdentity, "--endpoint", endpoint, "--anchor", "latest", "--since", "30m", "--limit", "1")
	require.NoError(t, err)
	assert.Equal(t, "Note: truncated at --limit 1. Narrow with filters or raise --limit to see more.\n", errOut)
	assert.Contains(t, latestPage1, "[next page: use --offset 1 --start 2019-12-31T23:30:00Z --end 2020-01-01T00:00:00Z instead of relative time]")

	// 7. Offline validation errors for services and services connections.
	client := offlineHTTPClient(t)
	for _, args := range [][]string{
		{"services", "--anchor", "other"},
		{"services", "--all-time", "--since", "1h"},
		{"services", "--all-time", "--anchor", "latest"},
		{"services", "--anchor", "latest", "--start", "2026-10-02T08:00:00Z"},
		{"services", "connections", checkoutIdentity, "--anchor", "other"},
		{"services", "connections", checkoutIdentity, "--all-time", "--anchor", "now"},
		{"services", "connections", checkoutIdentity, "--anchor", "latest", "--limit", "501"},
	} {
		_, _, err := execCLI(t, cliOptions{client: client}, args...)
		require.Error(t, err, "%v", args)
	}

	// 8. Empty-store fallback on --anchor latest when getStats returns null lastReceived, plus trace-only scoping on connections.
	var seenMethod string
	var seenParams map[string]any
	var mockStats string
	mockViewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req rpcRequestEnvelope
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		if req.Method == "getStats" {
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + mockStats + `}`))
			return
		}
		seenMethod = req.Method
		if m, ok := req.Params.(map[string]any); ok {
			seenParams = m
		}
		if req.Method == "discoverTelemetry" {
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"rows":[],"truncated":false}}`))
			return
		}
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"columns":[{"name":"entry","type":"JSON"}],"rows":[],"truncated":false}}`))
	}))
	defer mockViewer.Close()
	mockStats = `{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":0,"spanCount":0,"serviceCount":0,"errorCount":0,"lastReceived":null},"logs":{"logCount":0,"errorCount":0,"lastReceived":null},"metrics":{"metricCount":0,"dataPointCount":0,"lastReceived":null},"rejections":[]}`
	_, errOut, err = execCLI(t, cliOptions{client: mockViewer.Client(), now: fixedClock(laterNow)}, "services", "--endpoint", mockViewer.URL, "--anchor", "latest", "--json")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Equal(t, "query", seenMethod)

	// connections --anchor latest must anchor on traces.lastReceived only, ignoring newer logs/metrics.
	mockStats = `{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":1,"spanCount":1,"serviceCount":1,"errorCount":0,"lastReceived":"1577836800000000000"},"logs":{"logCount":1,"errorCount":0,"lastReceived":"1700000000000000000"},"metrics":{"metricCount":1,"dataPointCount":1,"lastReceived":"1700000000000000000"},"rejections":[]}`
	_, errOut, err = execCLI(t, cliOptions{client: mockViewer.Client(), now: fixedClock(laterNow)}, "services", "connections", checkoutIdentity, "--endpoint", mockViewer.URL, "--anchor", "latest", "--since", "30m", "--json")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Equal(t, "discoverTelemetry", seenMethod)
	opts := seenParams["options"].(map[string]any)
	assert.Equal(t, "1577836800000000000", opts["endTime"])
}
