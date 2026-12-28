package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
)

func queryAllRows(t *testing.T, endpoint, sql string) [][]any {
	t.Helper()
	_, result, err := requestQuery(context.Background(), http.DefaultClient, endpoint, sql, 100)
	require.NoError(t, err)
	return result.Rows
}

func rowIDSet(rows [][]any, col int) map[string]bool {
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		seen[row[col].(string)] = true
	}
	return seen
}

func filterNewRows(rows [][]any, col int, seen map[string]bool) [][]any {
	var fresh [][]any
	for _, row := range rows {
		if !seen[row[col].(string)] {
			fresh = append(fresh, row)
		}
	}
	return fresh
}

func TestDetailThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, _, logsExporter, metricsExporter := startAttributeIntegration(t)
	ctx := context.Background()

	t.Run("missing references", func(t *testing.T) {
		const ref = "018f0000-0000-7000-8000-000000000001"
		for _, args := range [][]string{{"log", ref}, {"metric", ref}, {"metric", ref, "--series", ref}} {
			for _, jsonOutput := range []bool{false, true} {
				flags := append(append([]string{}, args...), "--endpoint", endpoint)
				if jsonOutput {
					flags = append(flags, "--json")
				}
				out, err := runCLI(t, flags...)
				require.ErrorContains(t, err, "not found")
				assert.Empty(t, out)
			}
		}
	})

	t.Run("log detail", func(t *testing.T) {
		seenLogs := rowIDSet(queryAllRows(t, endpoint, "select id::varchar from logs"), 0)
		data := plog.NewLogs()
		r := data.ResourceLogs().AppendEmpty()
		r.SetSchemaUrl("resource-schema")
		r.Resource().Attributes().PutStr("service.name", "logs-service")
		r.Resource().SetDroppedAttributesCount(3)
		s := r.ScopeLogs().AppendEmpty()
		s.SetSchemaUrl("scope-schema")
		s.Scope().SetName("logger")
		s.Scope().SetVersion("v1")
		s.Scope().Attributes().PutBool("enabled", false)
		s.Scope().SetDroppedAttributesCount(4)
		for i := 0; i < 2; i++ {
			l := s.LogRecords().AppendEmpty()
			l.SetTimestamp(0)
			l.SetObservedTimestamp(pcommon.Timestamp(math.MaxUint64))
			l.SetSeverityNumber(plog.SeverityNumberError)
			l.SetSeverityText("ERROR\x1b[31m")
			l.SetEventName("complete-body")
			l.SetFlags(255)
			l.SetDroppedAttributesCount(5)
			l.Attributes().PutInt("exact", math.MaxInt64)
			body := l.Body().SetEmptyMap()
			body.PutInt("large", math.MinInt64)
			body.PutDouble("zero", math.Copysign(0, -1))
			body.PutStr("long", strings.Repeat("body", 200))
			if i == 0 {
				l.SetTraceID(pcommon.TraceID{15: 42})
				l.SetSpanID(pcommon.SpanID{7: 43})
			}
		}
		require.NoError(t, logsExporter.ConsumeLogs(ctx, data))
		refs := filterNewRows(queryAllRows(t, endpoint, "select id::varchar from logs order by id"), 0, seenLogs)
		require.Len(t, refs, 2)

		var sawCorrelated, sawUncorrelated bool
		for _, row := range refs {
			ref := row[0].(string)
			want, err := requestViewerRPC(ctx, http.DefaultClient, endpoint, "getLog", map[string]any{"logRef": ref})
			require.NoError(t, err)
			out, err := runCLI(t, "log", strings.ReplaceAll(strings.ToUpper(ref), "-", ""), "--endpoint", endpoint, "--json")
			require.NoError(t, err)
			assert.Equal(t, string(want)+"\n", out)
			var result map[string]any
			require.NoError(t, json.Unmarshal([]byte(out), &result))
			if result["traceId"] == nil {
				sawUncorrelated = true
				assert.Nil(t, result["spanId"])
			} else {
				sawCorrelated = true
				assert.Equal(t, "0000000000000000000000000000002a", result["traceId"])
				assert.Equal(t, "000000000000002b", result["spanId"])
			}
			out, err = runCLI(t, "log", ref, "--endpoint", endpoint)
			require.NoError(t, err)
			for _, text := range []string{"LOG\n", "BODY\n", "LOG ATTRIBUTES", "RESOURCE ATTRIBUTES", "SCOPE ATTRIBUTES", "traceId", "spanId", "schemaUrl", "resource-schema", "scope-schema", "logger", "v1", "18446744073709551615", "9223372036854775807", "-9223372036854775808", "8000000000000000", strings.Repeat("body", 200)} {
				assert.Contains(t, out, text)
			}
			assert.NotContains(t, out, "\x1b")
		}
		assert.True(t, sawCorrelated)
		assert.True(t, sawUncorrelated)
	})

	t.Run("metric detail", func(t *testing.T) {
		seenMetrics := rowIDSet(queryAllRows(t, endpoint, "select id::varchar from metrics"), 0)
		data := pmetric.NewMetrics()
		r := data.ResourceMetrics().AppendEmpty()
		r.SetSchemaUrl("metric-resource-schema")
		r.Resource().Attributes().PutStr("service.name", "metric-service")
		r.Resource().SetDroppedAttributesCount(2)
		s := r.ScopeMetrics().AppendEmpty()
		s.SetSchemaUrl("metric-scope-schema")
		s.Scope().SetName("meter")
		s.Scope().SetVersion("v2")
		s.Scope().Attributes().PutInt("exact", math.MaxInt64)
		s.Scope().SetDroppedAttributesCount(3)
		for _, kind := range []string{"Gauge", "Sum", "Histogram", "ExponentialHistogram"} {
			m := s.Metrics().AppendEmpty()
			m.SetName(kind)
			m.SetDescription("received description")
			m.SetUnit("s")
			m.Metadata().PutStr("hint", "value")
			switch kind {
			case "Gauge", "Sum":
				var points pmetric.NumberDataPointSlice
				if kind == "Gauge" {
					points = m.SetEmptyGauge().DataPoints()
				} else {
					sum := m.SetEmptySum()
					sum.SetIsMonotonic(false)
					sum.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
					points = sum.DataPoints()
				}
				for i := 0; i < 30; i++ {
					dp := points.AppendEmpty()
					dp.SetTimestamp(pcommon.Timestamp(i + 1))
					dp.SetStartTimestamp(0)
					dp.Attributes().PutStr("route", "/checkout")
					switch i % 3 {
					case 0:
						dp.SetIntValue(math.MaxInt64)
					case 1:
						dp.SetDoubleValue(math.Copysign(0, -1))
					}
				}
				dp := points.AppendEmpty()
				dp.SetTimestamp(pcommon.Timestamp(math.MaxUint64))
				dp.SetIntValue(math.MinInt64)
				dp.Attributes().PutStr("route", "/other")
			case "Histogram":
				h := m.SetEmptyHistogram()
				h.SetAggregationTemporality(pmetric.AggregationTemporalityDelta)
				dp := h.DataPoints().AppendEmpty()
				dp.SetTimestamp(5)
				dp.SetCount(math.MaxUint64)
				dp.BucketCounts().FromRaw([]uint64{math.MaxUint64})
				dp.SetMax(math.Copysign(0, -1))
				e := dp.Exemplars().AppendEmpty()
				e.SetTimestamp(5)
				e.SetIntValue(math.MaxInt64)
				e.SetTraceID(pcommon.TraceID{15: 10})
				e.SetSpanID(pcommon.SpanID{7: 11})
				e.FilteredAttributes().PutStr("sample", "yes")
			case "ExponentialHistogram":
				h := m.SetEmptyExponentialHistogram()
				h.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
				dp := h.DataPoints().AppendEmpty()
				dp.SetTimestamp(5)
				dp.SetCount(math.MaxUint64)
				dp.SetZeroCount(math.MaxUint64)
				dp.SetZeroThreshold(math.Copysign(0, -1))
				dp.SetScale(-2)
				dp.SetSum(0)
			}
		}
		require.NoError(t, metricsExporter.ConsumeMetrics(ctx, data))
		refs := filterNewRows(queryAllRows(t, endpoint, "select id::varchar, name from metrics order by name"), 0, seenMetrics)
		require.Len(t, refs, 4)

		for _, row := range refs {
			t.Run(row[1].(string), func(t *testing.T) {
				ref := row[0].(string)
				out, err := runCLI(t, "metric", ref, "--metadata", "--endpoint", endpoint, "--json")
				require.NoError(t, err)
				want, err := requestViewerRPC(ctx, http.DefaultClient, endpoint, "getMetric", map[string]any{"metricRef": ref})
				require.NoError(t, err)
				assert.Equal(t, string(want)+"\n", out)
				var catalogue struct {
					Series []struct {
						SeriesRef              string
						DatapointCount         string
						LastDatapointTimestamp string
					}
				}
				require.NoError(t, json.Unmarshal([]byte(out), &catalogue))
				require.NotEmpty(t, catalogue.Series)
				table, err := runCLI(t, "metric", ref, "--metadata", "--endpoint", endpoint)
				require.NoError(t, err)
				for _, text := range []string{"METRIC\n", "METADATA\n", "schemaUrl", "metric-resource-schema", "metric-scope-schema", "SCOPE ATTRIBUTES", "9223372036854775807", "SERIES (", "seriesRef", "computed"} {
					assert.Contains(t, table, text)
				}
				for _, series := range catalogue.Series {
					out, err := runCLI(t, "metric", ref, "--series", series.SeriesRef, "--endpoint", endpoint, "--json")
					require.NoError(t, err)
					want, err := requestViewerRPC(ctx, http.DefaultClient, endpoint, "getMetricSeries", map[string]any{"metricRef": ref, "seriesRef": series.SeriesRef, "startTime": nil, "endTime": nil})
					require.NoError(t, err)
					assert.Equal(t, string(want)+"\n", out)
					var selected struct{ Datapoints []map[string]json.RawMessage }
					require.NoError(t, json.Unmarshal([]byte(out), &selected))
					require.NotEmpty(t, selected.Datapoints)
					for _, point := range selected.Datapoints {
						assert.Contains(t, point, "datapointRef")
						assert.NotContains(t, point, "datapointID")
					}
					table, err := runCLI(t, "metric", ref, "--series", series.SeriesRef, "--endpoint", endpoint)
					require.NoError(t, err)
					assert.Contains(t, table, "datapointRef")
					assert.Contains(t, table, "DATAPOINTS (")
					if series.DatapointCount == "30" {
						assert.Len(t, selected.Datapoints, 30, "no summary limit or implicit last-hour filter")
						assert.Contains(t, table, "0x8000000000000000")
						out, err = runCLI(t, "metric", ref, "--series", series.SeriesRef, "--start", "1970-01-01T00:00:00.000000002Z", "--end", "1970-01-01T00:00:00.000000003Z", "--endpoint", endpoint, "--json")
						require.NoError(t, err)
						require.NoError(t, json.Unmarshal([]byte(out), &selected))
						require.Len(t, selected.Datapoints, 2)
						assert.Equal(t, `"2"`, string(selected.Datapoints[0]["timestamp"]))
						assert.Equal(t, `"3"`, string(selected.Datapoints[1]["timestamp"]))
					}
					if series.LastDatapointTimestamp == "18446744073709551615" {
						out, err = runCLI(t, "metric", ref, "--series", series.SeriesRef, "--start", "2554-07-21T23:34:33.709551615Z", "--endpoint", endpoint, "--json")
						require.NoError(t, err)
						assert.Contains(t, out, `"intValue":"-9223372036854775808"`)
					}
					if row[1] == "Histogram" {
						assert.Contains(t, table, "18446744073709551615")
						assert.Contains(t, table, "(absent)")
						assert.Contains(t, table, "0x8000000000000000")
						assert.Contains(t, table, "0000000000000000000000000000000a")
					}
					out, err = runCLI(t, "metric", ref, "--series", series.SeriesRef, "--start", "1970-01-01T00:00:00.000000050Z", "--end", "1970-01-01T00:00:00.000000050Z", "--endpoint", endpoint)
					require.NoError(t, err)
					assert.Contains(t, out, "DATAPOINTS (0;")
				}
			})
		}
		metricA, metricB := refs[0][0].(string), refs[1][0].(string)
		seriesRows := queryAllRows(t, endpoint, fmt.Sprintf("select id::varchar from metric_series where metric_id='%s'::uuid", metricA))
		require.NotEmpty(t, seriesRows)
		out, err := runCLI(t, "metric", metricB, "--series", seriesRows[0][0].(string), "--endpoint", endpoint, "--json")
		require.ErrorContains(t, err, "Metric not found")
		assert.Empty(t, out, "series belonging to another Metric must not be returned")
	})

	t.Run("sections ignore noncanonical fields", func(t *testing.T) {
		type fieldAlias struct {
			path  []string
			key   string
			value any
		}
		seenLogs := rowIDSet(queryAllRows(t, endpoint, "select id::varchar from logs"), 0)
		seenSeries := rowIDSet(queryAllRows(t, endpoint, "select id::varchar from metric_series"), 0)

		logs := plog.NewLogs()
		resource := logs.ResourceLogs().AppendEmpty()
		resource.Resource().Attributes().PutStr("resource", "resource-original")
		scope := resource.ScopeLogs().AppendEmpty()
		scope.Scope().Attributes().PutStr("scope", "scope-original")
		log := scope.LogRecords().AppendEmpty()
		log.Attributes().PutStr("key", "lowercase-attribute")
		log.Attributes().PutStr("KEY", "uppercase-attribute")
		body := log.Body().SetEmptyMap()
		body.PutStr("key", "lowercase-map")
		body.PutStr("KEY", "uppercase-map")
		body.PutEmptySlice("values").AppendEmpty().SetStr("nested-original")
		require.NoError(t, logsExporter.ConsumeLogs(ctx, logs))

		metrics := pmetric.NewMetrics()
		metricResource := metrics.ResourceMetrics().AppendEmpty()
		metricResource.Resource().Attributes().PutStr("resource", "resource-original")
		metricScope := metricResource.ScopeMetrics().AppendEmpty()
		metricScope.Scope().Attributes().PutStr("scope", "scope-original")
		m := metricScope.Metrics().AppendEmpty()
		m.SetName("probe")
		m.Metadata().PutStr("metadata", "metadata-original")
		dp := m.SetEmptyGauge().DataPoints().AppendEmpty()
		dp.Attributes().PutStr("key", "lowercase-attribute")
		dp.Attributes().PutStr("KEY", "uppercase-attribute")
		dp.SetIntValue(42)
		exemplar := dp.Exemplars().AppendEmpty()
		exemplar.SetIntValue(42)
		exemplar.FilteredAttributes().PutStr("filtered", "filtered-original")
		require.NoError(t, metricsExporter.ConsumeMetrics(ctx, metrics))

		logRows := filterNewRows(queryAllRows(t, endpoint, "select id::varchar from logs"), 0, seenLogs)
		require.Len(t, logRows, 1)
		seriesRows := filterNewRows(queryAllRows(t, endpoint, "select id::varchar, metric_id::varchar from metric_series"), 0, seenSeries)
		require.Len(t, seriesRows, 1)
		logRef := logRows[0][0].(string)
		seriesRef, metricRef := seriesRows[0][0].(string), seriesRows[0][1].(string)

		for _, tc := range []struct {
			name    string
			args    []string
			method  string
			params  map[string]any
			aliases []fieldAlias
		}{
			{"log", []string{"log", logRef}, "getLog", map[string]any{"logRef": logRef}, []fieldAlias{
				{nil, "TIMESTAMP", "not-a-timestamp"},
				{nil, "BODY", nil},
				{nil, "RESOURCE", nil},
				{nil, "SCOPE", nil},
				{nil, "ATTRIBUTES", nil},
				{[]string{"resource"}, "ATTRIBUTES", nil},
				{[]string{"resource"}, "DROPPEDATTRIBUTESCOUNT", -1},
				{[]string{"scope"}, "NAME", "alias-name"},
				{[]string{"scope"}, "VERSION", "alias-version"},
				{[]string{"scope"}, "ATTRIBUTES", nil},
				{[]string{"attributes", "0"}, "KEY", "alias-key"},
				{[]string{"attributes", "0"}, "VALUE", nil},
				{[]string{"attributes", "0", "value"}, "KIND", "alias-kind"},
				{[]string{"attributes", "0", "value"}, "VALUE", "alias-value"},
				{[]string{"body"}, "KIND", "alias-kind"},
				{[]string{"body"}, "VALUE", nil},
				{[]string{"body", "value", "0"}, "KEY", "alias-key"},
				{[]string{"body", "value", "0", "value"}, "VALUE", "alias-value"},
				{[]string{"body", "value", "2", "value", "value", "0"}, "VALUE", "alias-value"},
			}},
			{"metric", []string{"metric", metricRef, "--metadata"}, "getMetric", map[string]any{"metricRef": metricRef}, []fieldAlias{
				{nil, "METRICTYPE", "Sum"},
				{nil, "SERIES", nil},
				{nil, "METADATA", nil},
				{nil, "RESOURCE", nil},
				{nil, "SCOPE", nil},
				{[]string{"resource"}, "SCHEMAURL", "alias-url"},
				{[]string{"scope"}, "NAME", "alias-name"},
				{[]string{"metadata", "0"}, "KEY", "alias-key"},
				{[]string{"metadata", "0", "value"}, "VALUE", "alias-value"},
				{[]string{"series", "0"}, "DATAPOINTCOUNT", "wrong"},
				{[]string{"series", "0", "attributes", "0"}, "KEY", "alias-key"},
				{[]string{"series", "0", "attributes", "0", "value"}, "VALUE", "alias-value"},
			}},
			{"series", []string{"metric", metricRef, "--series", seriesRef}, "getMetricSeries", map[string]any{"metricRef": metricRef, "seriesRef": seriesRef, "startTime": nil, "endTime": nil}, []fieldAlias{
				{nil, "SERIESREF", "alias-ref"},
				{nil, "DATAPOINTS", nil},
				{nil, "ATTRIBUTES", nil},
				{[]string{"attributes", "0", "value"}, "VALUE", "alias-value"},
				{[]string{"datapoints", "0"}, "TIMESTAMP", "wrong"},
				{[]string{"datapoints", "0", "exemplars", "0"}, "TIMESTAMP", "wrong"},
				{[]string{"datapoints", "0", "exemplars", "0", "filteredAttributes", "0"}, "KEY", "alias-key"},
				{[]string{"datapoints", "0", "exemplars", "0", "filteredAttributes", "0", "value"}, "VALUE", "alias-value"},
			}},
		} {
			raw, err := requestViewerRPC(ctx, http.DefaultClient, endpoint, tc.method, tc.params)
			require.NoError(t, err)
			want, err := runCLI(t, append(tc.args, "--endpoint", endpoint)...)
			require.NoError(t, err)
			assert.Contains(t, want, "lowercase-attribute")
			assert.Contains(t, want, "uppercase-attribute")
			if tc.name == "log" {
				assert.Contains(t, want, "lowercase-map")
				assert.Contains(t, want, "uppercase-map")
			}
			for _, alias := range tc.aliases {
				for _, first := range []bool{true, false} {
					t.Run(fmt.Sprintf("%s/%s/%s/first=%t", tc.name, strings.Join(alias.path, "/"), alias.key, first), func(t *testing.T) {
						changed := addDetailAlias(t, raw, alias.path, alias.key, alias.value, first)
						client := staticRPCClient(changed)
						args := append(append([]string{}, tc.args...), "--endpoint", "http://viewer.test")
						out, _, err := execCLI(t, cliOptions{client: client}, args...)
						require.NoError(t, err)
						assert.Equal(t, want, out, "noncanonical fields must not change readable output")
						out, _, err = execCLI(t, cliOptions{client: client}, append(args, "--json")...)
						require.NoError(t, err)
						assert.Equal(t, string(changed)+"\n", out)
					})
				}
			}
		}
	})

	t.Run("metric sections only render applicable descriptors", func(t *testing.T) {
		seenSeries := rowIDSet(queryAllRows(t, endpoint, "select id::varchar from metric_series"), 0)
		data := pmetric.NewMetrics()
		metrics := data.ResourceMetrics().AppendEmpty().ScopeMetrics().AppendEmpty().Metrics()
		for _, kind := range []string{"Gauge", "Sum", "Histogram", "ExponentialHistogram"} {
			metric := metrics.AppendEmpty()
			metric.SetName(kind)
			switch kind {
			case "Gauge":
				metric.SetEmptyGauge().DataPoints().AppendEmpty().SetIntValue(42)
			case "Sum":
				sum := metric.SetEmptySum()
				sum.SetAggregationTemporality(pmetric.AggregationTemporalityDelta)
				sum.SetIsMonotonic(true)
				sum.DataPoints().AppendEmpty().SetIntValue(42)
			case "Histogram":
				histogram := metric.SetEmptyHistogram()
				histogram.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
				histogram.DataPoints().AppendEmpty().SetCount(0)
			case "ExponentialHistogram":
				histogram := metric.SetEmptyExponentialHistogram()
				histogram.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
				histogram.DataPoints().AppendEmpty().SetCount(0)
			}
		}
		require.NoError(t, metricsExporter.ConsumeMetrics(ctx, data))
		refs := filterNewRows(queryAllRows(t, endpoint, "select s.id::varchar, m.metric_type, m.id::varchar from metrics m join metric_series s on s.metric_id = m.id"), 0, seenSeries)
		require.Len(t, refs, 4)

		for _, row := range refs {
			seriesRef, kind, ref := row[0].(string), row[1].(string), row[2].(string)
			for _, selected := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/selected=%t", kind, selected), func(t *testing.T) {
					method := "getMetric"
					params := map[string]any{"metricRef": ref}
					args := []string{"metric", ref}
					if selected {
						method = "getMetricSeries"
						params["seriesRef"], params["startTime"], params["endTime"] = seriesRef, nil, nil
						args = append(args, "--series", seriesRef)
					} else {
						args = append(args, "--metadata")
					}
					raw, err := requestViewerRPC(ctx, http.DefaultClient, endpoint, method, params)
					require.NoError(t, err)
					want, err := runCLI(t, append(args, "--endpoint", endpoint)...)
					require.NoError(t, err)
					assert.Equal(t, kind != "Gauge", strings.Contains(want, "aggregationTemporalityCode"))
					assert.Equal(t, kind == "Sum", strings.Contains(want, "isMonotonic"))

					var ignored []string
					if kind == "Gauge" {
						ignored = append(ignored, "aggregationTemporalityCode")
					}
					if kind != "Sum" {
						ignored = append(ignored, "isMonotonic")
					}
					for _, field := range ignored {
						for _, unexpected := range []any{"1.5", json.Number("2147483648"), true, map[string]any{"unexpected": true}, nil} {
							var document map[string]any
							require.NoError(t, decodeExactJSON(raw, &document))
							document[field] = unexpected
							changed, err := json.Marshal(document)
							require.NoError(t, err)
							out, _, err := execCLI(t, cliOptions{client: staticRPCClient(changed)}, append(args, "--endpoint", "http://viewer.test")...)
							require.NoError(t, err, "irrelevant descriptor %s must be ignored", field)
							assert.Equal(t, want, out)
						}
					}

					var required []string
					if kind != "Gauge" {
						required = append(required, "aggregationTemporalityCode")
					}
					if kind == "Sum" {
						required = append(required, "isMonotonic")
					}
					for _, field := range required {
						for _, invalid := range []any{json.Number("1.5"), json.Number("2147483648"), "1.5", nil} {
							var document map[string]any
							require.NoError(t, decodeExactJSON(raw, &document))
							document[field] = invalid
							changed, err := json.Marshal(document)
							require.NoError(t, err)
							out, _, err := execCLI(t, cliOptions{client: staticRPCClient(changed)}, append(args, "--endpoint", "http://viewer.test")...)
							require.Error(t, err, "invalid applicable descriptor %s must fail", field)
							assert.Empty(t, out)
						}
					}
				})
			}
		}
	})

	t.Run("sections reject malformed store responses", func(t *testing.T) {
		seenLogs := rowIDSet(queryAllRows(t, endpoint, "select id::varchar from logs"), 0)
		seenSeries := rowIDSet(queryAllRows(t, endpoint, "select id::varchar from metric_series"), 0)

		logs := plog.NewLogs()
		log := logs.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
		log.Body().SetEmptyMap().PutEmptySlice("values").AppendEmpty().SetInt(math.MaxInt64)
		log.Attributes().PutStr("a", "v")
		require.NoError(t, logsExporter.ConsumeLogs(ctx, logs))

		metrics := pmetric.NewMetrics()
		m := metrics.ResourceMetrics().AppendEmpty().ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
		m.SetName("probe")
		dp := m.SetEmptyGauge().DataPoints().AppendEmpty()
		dp.SetIntValue(math.MaxInt64)
		dp.Exemplars().AppendEmpty().SetDoubleValue(math.Copysign(0, -1))
		require.NoError(t, metricsExporter.ConsumeMetrics(ctx, metrics))

		logRows := filterNewRows(queryAllRows(t, endpoint, "select id::varchar from logs"), 0, seenLogs)
		require.Len(t, logRows, 1)
		seriesRows := filterNewRows(queryAllRows(t, endpoint, "select id::varchar, metric_id::varchar from metric_series"), 0, seenSeries)
		require.Len(t, seriesRows, 1)
		logRef := logRows[0][0].(string)
		seriesRef, metricRef := seriesRows[0][0].(string), seriesRows[0][1].(string)

		for _, tc := range []struct {
			name      string
			args      []string
			method    string
			params    map[string]any
			mutations map[string]func(map[string]any)
		}{
			{"log", []string{"log", logRef}, "getLog", map[string]any{"logRef": logRef}, map[string]func(map[string]any){
				"missing timestamp": func(d map[string]any) { delete(d, "timestamp") },
				"uppercase-only timestamp": func(d map[string]any) {
					d["TIMESTAMP"] = d["timestamp"]
					delete(d, "timestamp")
				},
				"uppercase-only body value": func(d map[string]any) {
					body := d["body"].(map[string]any)
					body["VALUE"] = body["value"]
					delete(body, "value")
				},
				"missing traceId": func(d map[string]any) { delete(d, "traceId") },
				"legacy traceID":  func(d map[string]any) { d["traceID"] = d["traceId"]; delete(d, "traceId") },
				"legacy resourceSchemaURL": func(d map[string]any) {
					d["resourceSchemaURL"] = d["resourceSchemaUrl"]
					delete(d, "resourceSchemaUrl")
				},
				"null body":                 func(d map[string]any) { d["body"] = nil },
				"empty body object":         func(d map[string]any) { d["body"] = map[string]any{} },
				"wrong nested typed value":  func(d map[string]any) { d["body"] = map[string]any{"kind": "array", "value": []any{nil}} },
				"null timestamp":            func(d map[string]any) { d["timestamp"] = nil },
				"wrong timestamp type":      func(d map[string]any) { d["timestamp"] = map[string]any{"unexpected": true} },
				"signed timestamp":          func(d map[string]any) { d["timestamp"] = "-1" },
				"overflow timestamp":        func(d map[string]any) { d["timestamp"] = "18446744073709551616" },
				"missing resource":          func(d map[string]any) { delete(d, "resource") },
				"missing nested attributes": func(d map[string]any) { delete(d["resource"].(map[string]any), "attributes") },
				"null scope":                func(d map[string]any) { d["scope"] = nil },
				"null severity":             func(d map[string]any) { d["severityNumber"] = nil },
				"quoted severity":           func(d map[string]any) { d["severityNumber"] = "17" },
				"missing attribute key":     func(d map[string]any) { delete(d["attributes"].([]any)[0].(map[string]any), "key") },
			}},
			{"metric", []string{"metric", metricRef, "--metadata"}, "getMetric", map[string]any{"metricRef": metricRef}, map[string]func(map[string]any){
				"uppercase-only series": func(d map[string]any) {
					d["SERIES"] = d["series"]
					delete(d, "series")
				},
				"missing resource":              func(d map[string]any) { delete(d, "resource") },
				"missing scope":                 func(d map[string]any) { delete(d, "scope") },
				"missing unit":                  func(d map[string]any) { delete(d, "unit") },
				"null metadata":                 func(d map[string]any) { d["metadata"] = nil },
				"wrong series count":            func(d map[string]any) { d["series"].([]any)[0].(map[string]any)["datapointCount"] = "wrong" },
				"missing nullable summary time": func(d map[string]any) { delete(d["series"].([]any)[0].(map[string]any), "firstDatapointTimestamp") },
				"null series entry":             func(d map[string]any) { d["series"] = []any{nil} },
			}},
			{"series", []string{"metric", metricRef, "--series", seriesRef}, "getMetricSeries", map[string]any{"metricRef": metricRef, "seriesRef": seriesRef, "startTime": nil, "endTime": nil}, map[string]func(map[string]any){
				"null reference": func(d map[string]any) { d["datapoints"].([]any)[0].(map[string]any)["datapointRef"] = nil },
				"object timestamp": func(d map[string]any) {
					d["datapoints"].([]any)[0].(map[string]any)["timestamp"] = map[string]any{"unexpected": true}
				},
				"missing inactive arm": func(d map[string]any) { delete(d["datapoints"].([]any)[0].(map[string]any), "doubleValue") },
				"null active arm":      func(d map[string]any) { d["datapoints"].([]any)[0].(map[string]any)["intValue"] = nil },
				"overflow integer": func(d map[string]any) {
					d["datapoints"].([]any)[0].(map[string]any)["intValue"] = "9223372036854775808"
				},
				"wrong value kind": func(d map[string]any) { d["datapoints"].([]any)[0].(map[string]any)["valueType"] = "Bogus" },
				"null exemplars":   func(d map[string]any) { d["datapoints"].([]any)[0].(map[string]any)["exemplars"] = nil },
				"bad exemplar": func(d map[string]any) {
					d["datapoints"].([]any)[0].(map[string]any)["exemplars"] = []any{map[string]any{"timestamp": "0"}}
				},
			}},
		} {
			raw, err := requestViewerRPC(ctx, http.DefaultClient, endpoint, tc.method, tc.params)
			require.NoError(t, err)
			for name, mutate := range tc.mutations {
				t.Run(tc.name+"/"+name, func(t *testing.T) {
					var document map[string]any
					require.NoError(t, decodeExactJSON(raw, &document))
					mutate(document)
					changed, err := json.Marshal(document)
					require.NoError(t, err)
					client := staticRPCClient(changed)
					args := append(append([]string{}, tc.args...), "--endpoint", "http://viewer.test")
					out, _, err := execCLI(t, cliOptions{client: client}, args...)
					require.Error(t, err)
					assert.Empty(t, out, "validation must precede section output")
					out, _, err = execCLI(t, cliOptions{client: client}, append(args, "--json")...)
					require.NoError(t, err)
					assert.Equal(t, string(changed)+"\n", out, "raw JSON passthrough remains available")
				})
			}
		}
	})

	t.Run("validation preserves legitimate empty and special values", func(t *testing.T) {
		seenLogs := rowIDSet(queryAllRows(t, endpoint, "select id::varchar from logs"), 0)
		seenSeries := rowIDSet(queryAllRows(t, endpoint, "select id::varchar from metric_series"), 0)

		logs := plog.NewLogs()
		log := logs.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
		// An empty received body is a tagged empty value, not a null body object.
		log.Attributes().PutEmpty("empty")
		log.Attributes().PutEmptyBytes("bytes")
		log.Attributes().PutEmptyMap("map")
		log.Attributes().PutEmptySlice("array")
		log.Attributes().PutDouble("nan", math.Float64frombits(0x7ff8000000000001))
		log.Attributes().PutDouble("infinity", math.Inf(1))
		log.Attributes().PutDouble("finite", 1.5)
		log.SetSeverityNumber(-1)
		require.NoError(t, logsExporter.ConsumeLogs(ctx, logs))

		logRows := filterNewRows(queryAllRows(t, endpoint, "select id::varchar from logs"), 0, seenLogs)
		require.Len(t, logRows, 1)
		out, err := runCLI(t, "log", logRows[0][0].(string), "--endpoint", endpoint)
		require.NoError(t, err)
		assert.Contains(t, out, "empty")
		assert.Contains(t, out, "0x7ff8000000000000")
		assert.Contains(t, out, "0x7ff0000000000000")

		data := pmetric.NewMetrics()
		m := data.ResourceMetrics().AppendEmpty().ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
		m.SetName("specials")
		points := m.SetEmptyGauge().DataPoints()
		for _, value := range []float64{math.Inf(1), math.Float64frombits(0x7ff8000000000001), 1.5} {
			dp := points.AppendEmpty()
			dp.SetDoubleValue(value)
		}
		require.NoError(t, metricsExporter.ConsumeMetrics(ctx, data))

		seriesRows := filterNewRows(queryAllRows(t, endpoint, "select id::varchar, metric_id::varchar from metric_series"), 0, seenSeries)
		require.Len(t, seriesRows, 1)
		seriesRef, metricRef := seriesRows[0][0].(string), seriesRows[0][1].(string)
		out, err = runCLI(t, "metric", metricRef, "--series", seriesRef, "--endpoint", endpoint)
		require.NoError(t, err)
		assert.Contains(t, out, "0x7ff8000000000001")
		assert.Contains(t, out, "0x7ff0000000000000")
		assert.Contains(t, out, "1.5")

		// An empty catalogue entry retains explicit null computed bounds.
		raw, err := requestViewerRPC(ctx, http.DefaultClient, endpoint, "getMetric", map[string]any{"metricRef": metricRef})
		require.NoError(t, err)
		var document map[string]any
		require.NoError(t, decodeExactJSON(raw, &document))
		series := document["series"].([]any)[0].(map[string]any)
		series["datapointCount"] = "0"
		series["firstDatapointTimestamp"], series["lastDatapointTimestamp"] = nil, nil
		raw, err = json.Marshal(document)
		require.NoError(t, err)
		_, err = formatMetricDetail(raw, false)
		require.NoError(t, err)
	})
}

func TestDetailCommandRequestsValidationAndMissingRecords(t *testing.T) {
	const ref = "018f0000-0000-7000-8000-000000000001"
	for _, command := range []string{"log", "metric"} {
		t.Run(command, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				var req queryRPCRequest
				require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
				assert.Equal(t, "get"+strings.ToUpper(command[:1])+command[1:], req.Method)
				assert.Equal(t, map[string]any{command + "Ref": ref}, req.Params)
				fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"error":{"code":-32003,"message":"Record not found"}}`)
			}))
			defer server.Close()
			invalidArgs := [][]string{{}, {ref, "extra"}, {ref, "--limit", "1"}}
			if command == "log" {
				invalidArgs = append(invalidArgs, []string{"bad"})
			}
			for _, args := range invalidArgs {
				_, err := runCLI(t, append([]string{command, "--endpoint", server.URL}, args...)...)
				require.Error(t, err)
			}
			_, err := runCLI(t, command, "--help", "--endpoint", server.URL)
			require.NoError(t, err)
			assert.Zero(t, requests)
			callArgs := []string{command, ref, "--endpoint", server.URL}
			if command == "metric" {
				callArgs = append(callArgs, "--metadata")
			}
			out, err := runCLI(t, callArgs...)
			require.ErrorContains(t, err, "Record not found")
			assert.Empty(t, out)
			out, err = runCLI(t, append(callArgs, "--json")...)
			require.ErrorContains(t, err, "Record not found")
			assert.Empty(t, out)
		})
	}
	client := offlineHTTPClient(t)
	for _, args := range [][]string{
		{"  "},
		{ref, "--service", ""},
		{ref, "--all-time", "--start", "2026-10-07T08:00:00Z"},
		{ref, "--all-time", "--end", "2026-10-07T09:00:00Z"},
		{ref, "--end", ""},
		{ref, "--series", ""},
		{ref, "--series", "bad"},
		{ref, "--series", ref, "--start", "bad"},
		{ref, "--series", ref, "--start", ""},
		{ref, "--series", ref, "--start", "1969-12-31T23:59:59Z"},
		{ref, "--series", ref, "--end", "2554-07-21T23:34:33.709551616Z"},
		{ref, "--series", ref, "--start", "2026-10-07T09:00:00Z", "--end", "2026-10-07T08:00:00Z"},
		{ref, "--view", "--buckets", "-1"},
		{ref, "--view", "--quantiles", "1.5"},
		{ref, "--view", "--quantiles", "nan"},
		{ref, "--view", "--quantiles", "0.5,"},
		{ref, "--where", "noequals"},
		{ref, "--where", "=value"},
		{ref, "--where", "   =value"},
		{ref, "--by", ""},
		{ref, "--by", "a,,b"},
		{ref, "--by", " , "},
		{ref, "--where", "route=/orders", "--series", ref},
		{ref, "--by", "route", "--series", ref},
	} {
		_, _, err := execCLI(t, cliOptions{client: client}, append([]string{"metric"}, args...)...)
		require.Error(t, err, "%v", args)
	}

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{ref, "--service", ""}, "Try:"},
		{[]string{ref, "--all-time", "--start", "2026-10-07T08:00:00Z"}, "Try:"},
		{[]string{ref, "--series", ""}, "Try:"},
		{[]string{ref, "--series", ref, "--start", "2026-10-07T09:00:00Z", "--end", "2026-10-07T08:00:00Z"}, "Try:"},
		{[]string{ref, "--view", "--buckets", "-1"}, "Try:"},
		{[]string{ref, "--view", "--quantiles", "1.5"}, "Try:"},
		{[]string{ref, "--by", "a,,b"}, "Try:"},
		{[]string{ref, "--where", "route=/orders", "--series", ref}, "Try:"},
		{[]string{ref, "--by", "route", "--series", ref}, "Try:"},
	} {
		_, _, err := execCLI(t, cliOptions{client: client}, append([]string{"metric"}, tc.args...)...)
		require.ErrorContains(t, err, tc.want, "%v", tc.args)
		assert.NotContains(t, err.Error(), "\u2014", "%v", tc.args)
		assert.NotContains(t, err.Error(), ";", "%v", tc.args)
	}

	// Auto-view flags (--start, --all-time, --quantiles, --buckets) route to getMetricView, and combined --view --aggregate routes to getMetricAggregateView.
	var seenMethods []string
	var seenStartNull []bool
	viewServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		seenMethods = append(seenMethods, req.Method)
		_, hasStart := req.Params["startTime"]
		seenStartNull = append(seenStartNull, hasStart && req.Params["startTime"] == nil)
		if req.Method == "getMetricAggregateView" {
			_, _ = fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"aggregate":null,"scalarAggregate":{"all":[{"bucketStart":"100","sampleCount":1,"sum":50,"avg":25,"increase":50,"rate":5,"slope":5,"hasReset":false}],"selected":[{"bucketStart":"100","sampleCount":1,"sum":50,"avg":25,"increase":50,"rate":5,"slope":5,"hasReset":false}]}}}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"metricRef":"`+ref+`","name":"req","unit":"1","metricType":"Sum","datapointCount":"1","lastSeenNs":"1","timeseries":[]}}`)
	}))
	defer viewServer.Close()

	for _, args := range [][]string{
		{ref, "--start", "2026-10-07T08:00:00Z"},
		{ref, "--all-time"},
		{ref, "--quantiles", "0.5"},
		{ref, "--buckets", "5"},
		{ref, "--view", "--aggregate"},
	} {
		_, err := runCLI(t, append([]string{"metric", "--endpoint", viewServer.URL, "--json"}, args...)...)
		require.NoError(t, err, "%v", args)
	}
	assert.Equal(t, []string{"getMetricView", "getMetricView", "getMetricView", "getMetricView", "getMetricAggregateView"}, seenMethods)
	assert.Equal(t, []bool{false, true, true, true, true}, seenStartNull)

	aggTableOut, err := runCLI(t, "metric", ref, "--view", "--aggregate", "--endpoint", viewServer.URL)
	require.NoError(t, err)
	assert.Contains(t, aggTableOut, "SCALAR AGGREGATE")
	assert.NotContains(t, aggTableOut, "SERIES (")
}

func TestDetailCommandJSONPreservesWireTokensAndErrors(t *testing.T) {
	const ref = "018f0000-0000-7000-8000-000000000001"
	const raw = `{"exact":9223372036854775807,"negativeZero":-0.0,"value":1.2500,"timestamp":"18446744073709551615","nested":{"kind":"int64","value":"-9223372036854775808"}}`
	for _, command := range []string{"log", "metric"} {
		t.Run(command, func(t *testing.T) {
			server := staticRPCServer(t, `{"jsonrpc":"2.0","id":1,"result":`+raw+`}`)
			out, err := runCLI(t, command, ref, "--endpoint", server.URL, "--json")
			require.NoError(t, err)
			assert.Equal(t, raw+"\n", out)
			out, err = runCLI(t, command, ref, "--endpoint", server.URL)
			require.Error(t, err, "table output must reject an incomplete detail object")
			assert.Empty(t, out)
		})
	}
	for _, command := range []string{"log", "metric"} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, _, err := execCLI(t, cliOptions{client: canceledHTTPClient(), ctx: ctx}, command, ref)
		require.ErrorIs(t, err, context.Canceled)
	}
}

func addDetailAlias(t *testing.T, raw json.RawMessage, path []string, key string, value any, first bool) json.RawMessage {
	t.Helper()
	if len(path) == 0 {
		name, err := json.Marshal(key)
		require.NoError(t, err)
		payload, err := json.Marshal(value)
		require.NoError(t, err)
		member := string(name) + ":" + string(payload)
		object := strings.TrimSpace(string(raw))
		require.True(t, strings.HasPrefix(object, "{") && strings.HasSuffix(object, "}"))
		if first {
			return json.RawMessage("{" + member + "," + object[1:])
		}
		return json.RawMessage(object[:len(object)-1] + "," + member + "}")
	}
	if strings.HasPrefix(strings.TrimSpace(string(raw)), "[") {
		var items []json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &items))
		index, err := strconv.Atoi(path[0])
		require.NoError(t, err)
		require.Less(t, index, len(items))
		items[index] = addDetailAlias(t, items[index], path[1:], key, value, first)
		encoded, err := json.Marshal(items)
		require.NoError(t, err)
		return encoded
	}
	var object map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &object))
	require.Contains(t, object, path[0])
	object[path[0]] = addDetailAlias(t, object[path[0]], path[1:], key, value, first)
	encoded, err := json.Marshal(object)
	require.NoError(t, err)
	return encoded
}

func TestMetricViewFlagsThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, _, _, metricsExporter := startAttributeIntegration(t)
	ctx := context.Background()

	seenMetrics := rowIDSet(queryAllRows(t, endpoint, "select id::varchar from metrics"), 0)
	data := pmetric.NewMetrics()
	rm := data.ResourceMetrics().AppendEmpty()
	rm.Resource().Attributes().PutStr("service.name", "cli-view-svc")
	sm := rm.ScopeMetrics().AppendEmpty()

	// Cumulative counter over two 10s intervals (10 -> 30 -> 60).
	sumMetric := sm.Metrics().AppendEmpty()
	sumMetric.SetName("cli.requests.total")
	sumMetric.SetUnit("1")
	sum := sumMetric.SetEmptySum()
	sum.SetIsMonotonic(true)
	sum.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
	const baseNs = uint64(1790000000_000000000)
	for i, val := range []int64{10, 30, 60} {
		dp := sum.DataPoints().AppendEmpty()
		dp.SetStartTimestamp(pcommon.Timestamp(baseNs))
		dp.SetTimestamp(pcommon.Timestamp(baseNs + uint64(i)*10_000_000_000))
		dp.SetIntValue(val)
		dp.Attributes().PutStr("route", "/orders")
	}

	// Delta explicit histogram across [0.1, 0.5, 1.0].
	histMetric := sm.Metrics().AppendEmpty()
	histMetric.SetName("cli.request.duration")
	histMetric.SetUnit("s")
	hist := histMetric.SetEmptyHistogram()
	hist.SetAggregationTemporality(pmetric.AggregationTemporalityDelta)
	dp := hist.DataPoints().AppendEmpty()
	dp.SetStartTimestamp(pcommon.Timestamp(baseNs))
	dp.SetTimestamp(pcommon.Timestamp(baseNs + 10_000_000_000))
	dp.SetCount(10)
	dp.SetSum(3.5)
	dp.SetMin(0.05)
	dp.SetMax(0.95)
	dp.ExplicitBounds().FromRaw([]float64{0.1, 0.5, 1.0})
	dp.BucketCounts().FromRaw([]uint64{2, 6, 2, 0})

	require.NoError(t, metricsExporter.ConsumeMetrics(ctx, data))
	refs := filterNewRows(queryAllRows(t, endpoint, "select id::varchar, name from metrics order by name"), 0, seenMetrics)
	require.Len(t, refs, 2)
	refByName := map[string]string{
		refs[0][1].(string): refs[0][0].(string),
		refs[1][1].(string): refs[1][0].(string),
	}

	sumRef := refByName["cli.requests.total"]
	histRef := refByName["cli.request.duration"]

	// --view on scalar counter returns stats, rateStats, views, and scalarAggregate.
	viewJSON, err := runCLI(t, "metric", sumRef, "--view", "--buckets", "2", "--start", "2026-09-21T14:13:20Z", "--end", "2026-09-21T14:13:45Z", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	var sumView map[string]any
	require.NoError(t, json.Unmarshal([]byte(viewJSON), &sumView))
	assert.Equal(t, "cli.requests.total", sumView["name"])
	tsList := sumView["timeseries"].([]any)
	require.Len(t, tsList, 1)
	seriesObj := tsList[0].(map[string]any)
	assert.NotNil(t, seriesObj["stats"])
	assert.NotNil(t, seriesObj["rateStats"])

	viewTable, err := runCLI(t, "metric", sumRef, "--view", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Contains(t, viewTable, "SERIES (1)")
	assert.Contains(t, viewTable, "rateAvg")
	assert.Contains(t, viewTable, "SCALAR AGGREGATE")
	assert.Contains(t, viewTable, "increase")
	assert.Contains(t, viewTable, "50")
	aggIdx := strings.Index(viewTable, "SCALAR AGGREGATE")
	seriesIdx := strings.Index(viewTable, "SERIES (1)")
	seriesViewsIdx := strings.Index(viewTable, "SERIES VIEWS")
	require.NotEqual(t, -1, aggIdx)
	require.NotEqual(t, -1, seriesIdx)
	require.NotEqual(t, -1, seriesViewsIdx)
	assert.Less(t, aggIdx, seriesIdx, "SCALAR AGGREGATE must appear before SERIES")
	assert.Less(t, aggIdx, seriesViewsIdx, "SCALAR AGGREGATE must appear before SERIES VIEWS")

	sumAggJSON, err := runCLI(t, "metric", sumRef, "--aggregate", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	var sumAggDoc map[string]any
	require.NoError(t, json.Unmarshal([]byte(sumAggJSON), &sumAggDoc))
	sumAggBuckets := sumAggDoc["scalarAggregate"].(map[string]any)["all"].([]any)
	require.Len(t, sumAggBuckets, 1)
	assert.InDelta(t, 50.0, sumAggBuckets[0].(map[string]any)["increase"].(float64), 1e-9)

	sumAggTable, err := runCLI(t, "metric", sumRef, "--aggregate", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Contains(t, sumAggTable, "SCALAR AGGREGATE")
	assert.Contains(t, sumAggTable, "increase")
	assert.Contains(t, sumAggTable, "50")

	bothAggTable, err := runCLI(t, "metric", sumRef, "--view", "--aggregate", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Contains(t, bothAggTable, "SCALAR AGGREGATE")
	assert.NotContains(t, bothAggTable, "SERIES (")

	// --aggregate --quantiles on histogram computes interpolated quantiles without raw series metadata.
	aggJSON, err := runCLI(t, "metric", histRef, "--aggregate", "--quantiles", "0.5,0.9", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	var aggDoc map[string]any
	require.NoError(t, json.Unmarshal([]byte(aggJSON), &aggDoc))
	assert.NotContains(t, aggDoc, "timeseries")
	aggBuckets := aggDoc["aggregate"].([]any)
	require.Len(t, aggBuckets, 1)
	quantiles := aggBuckets[0].(map[string]any)["quantiles"].(map[string]any)
	assert.Len(t, quantiles, 2)
	assert.InDelta(t, 0.3, quantiles["0.5"].(float64), 0.05)
	assert.InDelta(t, 0.75, quantiles["0.9"].(float64), 0.05)
	assert.NotContains(t, quantiles, "0.95")
	assert.NotContains(t, quantiles, "0.99")

	// --aggregate and --view without --quantiles default to 0.5, 0.95, and 0.99.
	defaultAggJSON, err := runCLI(t, "metric", histRef, "--aggregate", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	var defaultAggDoc map[string]any
	require.NoError(t, json.Unmarshal([]byte(defaultAggJSON), &defaultAggDoc))
	defaultAggBuckets := defaultAggDoc["aggregate"].([]any)
	require.Len(t, defaultAggBuckets, 1)
	defaultAggQuantiles := defaultAggBuckets[0].(map[string]any)["quantiles"].(map[string]any)
	assert.Len(t, defaultAggQuantiles, 3)
	for _, q := range []string{"0.5", "0.95", "0.99"} {
		assert.Contains(t, defaultAggQuantiles, q)
	}

	defaultViewJSON, err := runCLI(t, "metric", histRef, "--view", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	var defaultViewDoc map[string]any
	require.NoError(t, json.Unmarshal([]byte(defaultViewJSON), &defaultViewDoc))
	viewAggBuckets := defaultViewDoc["aggregate"].([]any)
	require.Len(t, viewAggBuckets, 1)
	viewAggQuantiles := viewAggBuckets[0].(map[string]any)["quantiles"].(map[string]any)
	assert.Len(t, viewAggQuantiles, 3)
	viewSeries := defaultViewDoc["timeseries"].([]any)
	require.Len(t, viewSeries, 1)
	viewDPs := viewSeries[0].(map[string]any)["datapoints"].([]any)
	require.Len(t, viewDPs, 1)
	viewDPQuantiles := viewDPs[0].(map[string]any)["quantiles"].(map[string]any)
	assert.Len(t, viewDPQuantiles, 3)
	for _, q := range []string{"0.5", "0.95", "0.99"} {
		assert.Contains(t, viewAggQuantiles, q)
		assert.Contains(t, viewDPQuantiles, q)
	}

	aggTable, err := runCLI(t, "metric", histRef, "--aggregate", "--quantiles", "0.5,0.9", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Contains(t, aggTable, "HISTOGRAM AGGREGATE")
	assert.Contains(t, aggTable, "0.5")
	assert.Contains(t, aggTable, "0.9")

	viewHistTable, err := runCLI(t, "metric", histRef, "--view", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Contains(t, viewHistTable, "SERIES BUCKETS")
	assert.Contains(t, viewHistTable, "HISTOGRAM AGGREGATE")
	assert.Contains(t, viewHistTable, "0.5")
	assert.Contains(t, viewHistTable, "0.95")
	assert.Contains(t, viewHistTable, "0.99")

	// Metric name resolution works with --all-time and --quantiles without copying UUIDs.
	byNameOut, err := runCLI(t, "metric", "cli.requests.total", "--all-time", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Contains(t, byNameOut, "cli.requests.total")
	assert.Contains(t, byNameOut, "SCALAR AGGREGATE")

	_, err = runCLI(t, "metric", "no.such.metric", "--endpoint", endpoint)
	require.ErrorContains(t, err, `metric "no.such.metric" not found`)

	// Ambiguous metric names across multiple services require --service or metricRef.
	dupData := pmetric.NewMetrics()
	dupRM := dupData.ResourceMetrics().AppendEmpty()
	dupRM.Resource().Attributes().PutStr("service.name", "cli-view-other")
	dupM := dupRM.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
	dupM.SetName("cli.requests.total")
	dupDP := dupM.SetEmptyGauge().DataPoints().AppendEmpty()
	dupDP.SetTimestamp(pcommon.Timestamp(baseNs))
	dupDP.SetIntValue(1)
	require.NoError(t, metricsExporter.ConsumeMetrics(ctx, dupData))

	_, err = runCLI(t, "metric", "cli.requests.total", "--metadata", "--endpoint", endpoint)
	require.ErrorContains(t, err, "matches multiple metrics")
	require.ErrorContains(t, err, "--view")
	require.ErrorContains(t, err, "cli-view-svc")
	require.ErrorContains(t, err, "cli-view-other")

	disambigOut, err := runCLI(t, "metric", "cli.requests.total", "--service", "cli-view-other", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Contains(t, disambigOut, "cli.requests.total")

	// Same-service descriptor collisions (for example differing unit) also report multiple metrics without falsely suggesting --view.
	sameSvcData := pmetric.NewMetrics()
	sameSvcRM := sameSvcData.ResourceMetrics().AppendEmpty()
	sameSvcRM.Resource().Attributes().PutStr("service.name", "cli-view-other")
	sameSvcM := sameSvcRM.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
	sameSvcM.SetName("cli.requests.total")
	sameSvcM.SetUnit("ms")
	sameSvcDP := sameSvcM.SetEmptyGauge().DataPoints().AppendEmpty()
	sameSvcDP.SetTimestamp(pcommon.Timestamp(baseNs))
	sameSvcDP.SetIntValue(2)
	require.NoError(t, metricsExporter.ConsumeMetrics(ctx, sameSvcData))

	_, err = runCLI(t, "metric", "cli.requests.total", "--service", "cli-view-other", "--endpoint", endpoint)
	require.ErrorContains(t, err, "matches multiple metrics")
	assert.NotContains(t, err.Error(), "--view")
}

func TestMetricWhereAndByThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, _, _, metricsExporter := startAttributeIntegration(t)
	ctx := context.Background()

	seenMetrics := rowIDSet(queryAllRows(t, endpoint, "select id::varchar from metrics"), 0)
	data := pmetric.NewMetrics()
	rm := data.ResourceMetrics().AppendEmpty()
	rm.Resource().Attributes().PutStr("service.name", "cli-where-by-svc")
	sm := rm.ScopeMetrics().AppendEmpty()

	const baseNs = uint64(1790001000_000000000)

	// Multi-series cumulative counter exercising string, int64, double, bool, and absent keys.
	sumMetric := sm.Metrics().AppendEmpty()
	sumMetric.SetName("cli.multi.requests.total")
	sumMetric.SetUnit("1")
	sum := sumMetric.SetEmptySum()
	sum.SetIsMonotonic(true)
	sum.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
	addCounter := func(values []int64, route string, hasRoute bool, method string, status int64, retry bool, weight float64) {
		for i, val := range values {
			dp := sum.DataPoints().AppendEmpty()
			dp.SetStartTimestamp(pcommon.Timestamp(baseNs))
			dp.SetTimestamp(pcommon.Timestamp(baseNs + uint64(i)*10_000_000_000))
			dp.SetIntValue(val)
			if hasRoute {
				dp.Attributes().PutStr("route", route)
			}
			dp.Attributes().PutStr("method", method)
			dp.Attributes().PutInt("status", status)
			dp.Attributes().PutBool("retry", retry)
			dp.Attributes().PutDouble("weight", weight)
		}
	}
	addCounter([]int64{10, 30, 60}, "/orders", true, "POST", 200, false, 1.5)
	addCounter([]int64{5, 15}, "/orders", true, "GET", 200, false, 1.5)
	addCounter([]int64{1, 21}, "/cart", true, "GET", 500, true, 2.5)
	addCounter([]int64{2, 6}, "", false, "HEAD", 204, false, 0.5)

	// Multi-series delta explicit histogram across [0.1, 0.5, 1.0].
	histMetric := sm.Metrics().AppendEmpty()
	histMetric.SetName("cli.multi.duration")
	histMetric.SetUnit("s")
	hist := histMetric.SetEmptyHistogram()
	hist.SetAggregationTemporality(pmetric.AggregationTemporalityDelta)
	addHist := func(offsetSec uint64, route string, count uint64, sumVal float64, counts []uint64) {
		dp := hist.DataPoints().AppendEmpty()
		dp.SetStartTimestamp(pcommon.Timestamp(baseNs))
		dp.SetTimestamp(pcommon.Timestamp(baseNs + offsetSec*10_000_000_000))
		dp.SetCount(count)
		dp.SetSum(sumVal)
		dp.SetMin(0.05)
		dp.SetMax(0.95)
		dp.ExplicitBounds().FromRaw([]float64{0.1, 0.5, 1.0})
		dp.BucketCounts().FromRaw(counts)
		dp.Attributes().PutStr("route", route)
	}
	addHist(1, "/orders", 10, 3.5, []uint64{2, 6, 2, 0})
	addHist(2, "/orders", 10, 4.0, []uint64{2, 6, 2, 0})
	addHist(1, "/cart", 4, 2.5, []uint64{0, 1, 3, 0})

	require.NoError(t, metricsExporter.ConsumeMetrics(ctx, data))
	refs := filterNewRows(queryAllRows(t, endpoint, "select id::varchar, name from metrics order by name"), 0, seenMetrics)
	require.Len(t, refs, 2)
	refByName := map[string]string{
		refs[0][1].(string): refs[0][0].(string),
		refs[1][1].(string): refs[1][0].(string),
	}
	sumRef := refByName["cli.multi.requests.total"]
	histRef := refByName["cli.multi.duration"]

	// --where filters series cleanly and uses selectedOnly for SCALAR AGGREGATE.
	whereViewTable, err := runCLI(t, "metric", sumRef, "--where", "route=/orders", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Contains(t, whereViewTable, "SERIES (2)")
	assert.Contains(t, whereViewTable, "SCALAR AGGREGATE")
	assert.Contains(t, whereViewTable, "60")
	assert.Less(t, strings.Index(whereViewTable, "SCALAR AGGREGATE"), strings.Index(whereViewTable, "SERIES (2)"))

	// Repeatable --where and scalar int64/bool/double extraction.
	whereFilteredAggJSON, err := runCLI(t, "metric", sumRef, "--where", "status=500", "--where", "retry=true", "--where", "weight=2.5", "--aggregate", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	var filteredAggDoc map[string]any
	require.NoError(t, json.Unmarshal([]byte(whereFilteredAggJSON), &filteredAggDoc))
	selectedBuckets := filteredAggDoc["scalarAggregate"].(map[string]any)["selected"].([]any)
	require.Len(t, selectedBuckets, 1)
	assert.InDelta(t, 20.0, selectedBuckets[0].(map[string]any)["increase"].(float64), 1e-9)

	// Unmatched --where returns semantic error listing available attribute keys and matching key values.
	_, err = runCLI(t, "metric", sumRef, "--where", "route=/missing", "--endpoint", endpoint)
	require.ErrorContains(t, err, `no series match route=/missing on metric "cli.multi.requests.total"`)
	require.ErrorContains(t, err, "Available series attribute keys:")
	require.ErrorContains(t, err, "Available values for route: /cart, /orders")
	for _, key := range []string{"method", "retry", "route", "status", "weight"} {
		require.ErrorContains(t, err, key)
	}

	// --by on scalar counters renders grouped table and JSON with increase and rate.
	byScalarTable, err := runCLI(t, "metric", sumRef, "--by", "route", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Contains(t, byScalarTable, "GROUPED AGGREGATE (by route)")
	for _, col := range []string{"group", "series", "sampleCount", "sum", "avg", "increase", "rate", "hasReset"} {
		assert.Contains(t, byScalarTable, col)
	}
	absentPos := strings.Index(byScalarTable, "route=(absent)")
	cartPos := strings.Index(byScalarTable, "route=/cart")
	ordersPos := strings.Index(byScalarTable, "route=/orders")
	require.NotEqual(t, -1, absentPos)
	require.NotEqual(t, -1, cartPos)
	require.NotEqual(t, -1, ordersPos)
	assert.Less(t, absentPos, cartPos, "groups must be sorted deterministically")
	assert.Less(t, cartPos, ordersPos, "groups must be sorted deterministically")

	// Multi-bucket --by includes bucketStart column.
	byMultiBucketTable, err := runCLI(t, "metric", sumRef, "--by", "route", "--buckets", "2", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Contains(t, byMultiBucketTable, "GROUPED AGGREGATE (by route)")
	assert.Contains(t, byMultiBucketTable, "bucketStart")

	// --where + --by combined with multiple keys and --json.
	byScalarJSON, err := runCLI(t, "metric", sumRef, "--where", "route=/orders", "--by", "route, method, route", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	var groupedScalar struct {
		MetricRef string   `json:"metricRef"`
		GroupBy   []string `json:"groupBy"`
		Groups    []struct {
			Group           string `json:"group"`
			SeriesCount     int    `json:"seriesCount"`
			Aggregate       any    `json:"aggregate"`
			ScalarAggregate struct {
				Selected []struct {
					Increase float64 `json:"increase"`
					Rate     float64 `json:"rate"`
				} `json:"selected"`
			} `json:"scalarAggregate"`
		} `json:"groups"`
	}
	require.NoError(t, json.Unmarshal([]byte(byScalarJSON), &groupedScalar))
	assert.Equal(t, sumRef, groupedScalar.MetricRef)
	assert.Equal(t, []string{"route", "method"}, groupedScalar.GroupBy)
	require.Len(t, groupedScalar.Groups, 2)
	assert.Equal(t, "route=/orders, method=GET", groupedScalar.Groups[0].Group)
	assert.Equal(t, 1, groupedScalar.Groups[0].SeriesCount)
	require.Len(t, groupedScalar.Groups[0].ScalarAggregate.Selected, 1)
	assert.InDelta(t, 10.0, groupedScalar.Groups[0].ScalarAggregate.Selected[0].Increase, 1e-9)
	assert.Positive(t, groupedScalar.Groups[0].ScalarAggregate.Selected[0].Rate)
	assert.Equal(t, "route=/orders, method=POST", groupedScalar.Groups[1].Group)
	assert.Equal(t, 1, groupedScalar.Groups[1].SeriesCount)
	require.Len(t, groupedScalar.Groups[1].ScalarAggregate.Selected, 1)
	assert.InDelta(t, 50.0, groupedScalar.Groups[1].ScalarAggregate.Selected[0].Increase, 1e-9)
	assert.Positive(t, groupedScalar.Groups[1].ScalarAggregate.Selected[0].Rate)

	// --by on histogram with --quantiles renders table and JSON per group.
	byHistTable, err := runCLI(t, "metric", histRef, "--by", "route", "--quantiles", "0.5,0.9", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Contains(t, byHistTable, "GROUPED AGGREGATE (by route)")
	for _, col := range []string{"group", "series", "count", "sum", "min", "max", "q0.5", "q0.9"} {
		assert.Contains(t, byHistTable, col)
	}
	assert.Contains(t, byHistTable, "route=/cart")
	assert.Contains(t, byHistTable, "route=/orders")

	byHistJSON, err := runCLI(t, "metric", histRef, "--by", "route", "--quantiles", "0.5,0.9", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	var groupedHist struct {
		MetricRef string   `json:"metricRef"`
		GroupBy   []string `json:"groupBy"`
		Groups    []struct {
			Group       string `json:"group"`
			SeriesCount int    `json:"seriesCount"`
			Aggregate   []struct {
				Count     int64              `json:"count"`
				Sum       float64            `json:"sum"`
				Quantiles map[string]float64 `json:"quantiles"`
			} `json:"aggregate"`
		} `json:"groups"`
	}
	require.NoError(t, json.Unmarshal([]byte(byHistJSON), &groupedHist))
	assert.Equal(t, histRef, groupedHist.MetricRef)
	assert.Equal(t, []string{"route"}, groupedHist.GroupBy)
	require.Len(t, groupedHist.Groups, 2)
	assert.Equal(t, "route=/cart", groupedHist.Groups[0].Group)
	require.Len(t, groupedHist.Groups[0].Aggregate, 1)
	assert.Equal(t, int64(4), groupedHist.Groups[0].Aggregate[0].Count)
	assert.InDelta(t, 2.5, groupedHist.Groups[0].Aggregate[0].Sum, 1e-9)
	assert.Len(t, groupedHist.Groups[0].Aggregate[0].Quantiles, 2)
	assert.InDelta(t, 0.633, groupedHist.Groups[0].Aggregate[0].Quantiles["0.5"], 0.05)
	assert.InDelta(t, 0.933, groupedHist.Groups[0].Aggregate[0].Quantiles["0.9"], 0.05)
	assert.NotContains(t, groupedHist.Groups[0].Aggregate[0].Quantiles, "0.95")
	assert.NotContains(t, groupedHist.Groups[0].Aggregate[0].Quantiles, "0.99")
	assert.Equal(t, "route=/orders", groupedHist.Groups[1].Group)
	require.Len(t, groupedHist.Groups[1].Aggregate, 1)
	assert.Equal(t, int64(20), groupedHist.Groups[1].Aggregate[0].Count)
	assert.InDelta(t, 7.5, groupedHist.Groups[1].Aggregate[0].Sum, 1e-9)
	assert.Len(t, groupedHist.Groups[1].Aggregate[0].Quantiles, 2)
	assert.InDelta(t, 0.3, groupedHist.Groups[1].Aggregate[0].Quantiles["0.5"], 0.05)
	assert.InDelta(t, 0.75, groupedHist.Groups[1].Aggregate[0].Quantiles["0.9"], 0.05)
	assert.NotContains(t, groupedHist.Groups[1].Aggregate[0].Quantiles, "0.95")
	assert.NotContains(t, groupedHist.Groups[1].Aggregate[0].Quantiles, "0.99")

	// --by on histogram without --quantiles defaults to 0.5, 0.95, and 0.99.
	byHistDefaultTable, err := runCLI(t, "metric", histRef, "--by", "route", "--endpoint", endpoint)
	require.NoError(t, err)
	for _, col := range []string{"q0.5", "q0.95", "q0.99"} {
		assert.Contains(t, byHistDefaultTable, col)
	}
	byHistDefaultJSON, err := runCLI(t, "metric", histRef, "--by", "route", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	var groupedHistDefault struct {
		Groups []struct {
			Group     string `json:"group"`
			Aggregate []struct {
				Quantiles map[string]float64 `json:"quantiles"`
			} `json:"aggregate"`
		} `json:"groups"`
	}
	require.NoError(t, json.Unmarshal([]byte(byHistDefaultJSON), &groupedHistDefault))
	require.Len(t, groupedHistDefault.Groups, 2)
	for _, g := range groupedHistDefault.Groups {
		require.Len(t, g.Aggregate, 1)
		assert.Len(t, g.Aggregate[0].Quantiles, 3)
		for _, q := range []string{"0.5", "0.95", "0.99"} {
			assert.Contains(t, g.Aggregate[0].Quantiles, q)
		}
	}
}

func TestMetricIncreaseTemporalityThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, _, _, metricsExporter := startAttributeIntegration(t)
	ctx := context.Background()

	seenMetrics := rowIDSet(queryAllRows(t, endpoint, "select id::varchar from metrics"), 0)
	data := pmetric.NewMetrics()
	rm := data.ResourceMetrics().AppendEmpty()
	rm.Resource().Attributes().PutStr("service.name", "cli-temporality-svc")
	sm := rm.ScopeMetrics().AppendEmpty()

	const baseNs = uint64(1790002000_000000000)

	deltaMetric := sm.Metrics().AppendEmpty()
	deltaMetric.SetName("cli.delta.requests")
	deltaMetric.SetUnit("1")
	deltaSum := deltaMetric.SetEmptySum()
	deltaSum.SetIsMonotonic(true)
	deltaSum.SetAggregationTemporality(pmetric.AggregationTemporalityDelta)
	for i, val := range []int64{10, 25, 15} {
		dp := deltaSum.DataPoints().AppendEmpty()
		dp.SetStartTimestamp(pcommon.Timestamp(baseNs + uint64(i)*10_000_000_000))
		dp.SetTimestamp(pcommon.Timestamp(baseNs + uint64(i+1)*10_000_000_000))
		dp.SetIntValue(val)
	}

	gaugeMetric := sm.Metrics().AppendEmpty()
	gaugeMetric.SetName("cli.gauge.active")
	gaugeMetric.SetUnit("1")
	gauge := gaugeMetric.SetEmptyGauge()
	for i, val := range []int64{10, 30} {
		dp := gauge.DataPoints().AppendEmpty()
		dp.SetTimestamp(pcommon.Timestamp(baseNs + uint64(i)*10_000_000_000))
		dp.SetIntValue(val)
	}

	require.NoError(t, metricsExporter.ConsumeMetrics(ctx, data))
	refs := filterNewRows(queryAllRows(t, endpoint, "select id::varchar, name from metrics order by name"), 0, seenMetrics)
	require.Len(t, refs, 2)
	refByName := map[string]string{
		refs[0][1].(string): refs[0][0].(string),
		refs[1][1].(string): refs[1][0].(string),
	}

	deltaAggRaw, err := runCLI(t, "metric", refByName["cli.delta.requests"], "--aggregate", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	var deltaAggDoc map[string]any
	require.NoError(t, json.Unmarshal([]byte(deltaAggRaw), &deltaAggDoc))
	deltaBuckets := deltaAggDoc["scalarAggregate"].(map[string]any)["all"].([]any)
	require.Len(t, deltaBuckets, 1)
	assert.InDelta(t, 50.0, deltaBuckets[0].(map[string]any)["increase"].(float64), 1e-9)

	deltaViewRaw, err := runCLI(t, "metric", refByName["cli.delta.requests"], "--view", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	var deltaViewDoc map[string]any
	require.NoError(t, json.Unmarshal([]byte(deltaViewRaw), &deltaViewDoc))
	deltaSeries := deltaViewDoc["timeseries"].([]any)
	require.Len(t, deltaSeries, 1)
	deltaSeriesViews := deltaSeries[0].(map[string]any)["views"].([]any)
	require.Len(t, deltaSeriesViews, 1)
	assert.InDelta(t, 50.0, deltaSeriesViews[0].(map[string]any)["increase"].(float64), 1e-9)

	gaugeAggRaw, err := runCLI(t, "metric", refByName["cli.gauge.active"], "--aggregate", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	var gaugeAggDoc map[string]any
	require.NoError(t, json.Unmarshal([]byte(gaugeAggRaw), &gaugeAggDoc))
	gaugeBuckets := gaugeAggDoc["scalarAggregate"].(map[string]any)["all"].([]any)
	require.Len(t, gaugeBuckets, 1)
	gaugeAggBucket := gaugeBuckets[0].(map[string]any)
	aggIncrease, hasAggIncrease := gaugeAggBucket["increase"]
	assert.True(t, hasAggIncrease)
	assert.Nil(t, aggIncrease)

	gaugeViewRaw, err := runCLI(t, "metric", refByName["cli.gauge.active"], "--view", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	var gaugeViewDoc map[string]any
	require.NoError(t, json.Unmarshal([]byte(gaugeViewRaw), &gaugeViewDoc))
	gaugeSeries := gaugeViewDoc["timeseries"].([]any)
	require.Len(t, gaugeSeries, 1)
	gaugeSeriesViews := gaugeSeries[0].(map[string]any)["views"].([]any)
	require.Len(t, gaugeSeriesViews, 1)
	gaugeViewBucket := gaugeSeriesViews[0].(map[string]any)
	viewIncrease, hasViewIncrease := gaugeViewBucket["increase"]
	assert.True(t, hasViewIncrease)
	assert.Nil(t, viewIncrease)
}

func TestMetricGroupByCapAndFallbackExtraction(t *testing.T) {
	const metricRef = "018f0000-0000-7000-8000-000000000001"
	series := make([]any, 0, 51)
	for i := 0; i < 51; i++ {
		series = append(series, map[string]any{
			"seriesRef": fmt.Sprintf("018f0000-0000-7000-8000-%012x", i+1),
			"attributes": []any{
				map[string]any{"key": "tenant", "value": map[string]any{"kind": "string", "value": fmt.Sprintf("t-%02d", i)}},
				map[string]any{"key": "meta", "value": map[string]any{"kind": "array", "value": []any{map[string]any{"kind": "int64", "value": "1"}}}},
			},
			"datapointCount":          "1",
			"firstDatapointTimestamp": "100",
			"lastDatapointTimestamp":  "100",
		})
	}
	getMetricBody, err := json.Marshal(map[string]any{
		"metricRef":  metricRef,
		"name":       "many.series",
		"metricType": "Sum",
		"series":     series,
	})
	require.NoError(t, err)

	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var req queryRPCRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		var result any
		switch req.Method {
		case "getMetric":
			result = json.RawMessage(getMetricBody)
		case "getMetricAggregateView":
			result = map[string]any{
				"aggregate": nil,
				"scalarAggregate": map[string]any{
					"selected": []any{map[string]any{
						"bucketStart": "100", "sampleCount": 1, "sum": 1, "avg": 1, "increase": 1, "rate": 1, "slope": nil, "hasReset": false,
					}},
					"all": []any{},
				},
			}
		default:
			t.Fatalf("unexpected RPC method %s", req.Method)
		}
		payload, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "result": result})
		require.NoError(t, err)
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(string(payload))),
		}, nil
	})}

	_, _, err = execCLI(t, cliOptions{client: client}, "metric", metricRef, "--by", "tenant", "--endpoint", "http://viewer.test")
	require.ErrorContains(t, err, "matched 51 groups (max 50)")
	require.ErrorContains(t, err, "--where")
	require.ErrorContains(t, err, "query")

	out, _, err := execCLI(t, cliOptions{client: client}, "metric", metricRef, "--where", "tenant=t-00", "--by", "tenant,meta", "--endpoint", "http://viewer.test")
	require.NoError(t, err)
	assert.Contains(t, out, "GROUPED AGGREGATE (by tenant, meta)")
	assert.Contains(t, out, `tenant=t-00, meta={"kind":"array","value":[{"kind":"int64","value":"1"}]}`)
}

func TestFormatMetricViewResultCapsPerSeriesBucketTables(t *testing.T) {
	const metricRef = "018f0000-0000-7000-8000-000000000001"
	buildViewPayload := func(metricType string, count int) json.RawMessage {
		timeseries := make([]any, 0, count)
		for i := 0; i < count; i++ {
			ref := fmt.Sprintf("018f0000-0000-7000-8000-%012x", i+1)
			entry := map[string]any{
				"seriesRef":      ref,
				"datapointCount": 1,
				"stats":          map[string]any{"count": 1, "min": 1, "avg": 1, "max": 1, "sum": 1},
				"rateStats":      map[string]any{"min": 0, "avg": 0, "max": 0},
				"labelPreviews":  []any{},
			}
			if metricType == "Histogram" {
				entry["datapoints"] = []any{map[string]any{
					"timestamp": "100", "count": 1, "sum": 1, "min": 1, "max": 1, "quantiles": map[string]any{},
				}}
			} else {
				entry["views"] = []any{map[string]any{
					"bucketStart": "100", "sampleCount": 1, "sum": 1, "avg": 1, "increase": 1, "rate": 0, "slope": nil, "hasReset": false,
				}}
			}
			timeseries = append(timeseries, entry)
		}
		raw, err := json.Marshal(map[string]any{
			"metricRef":      metricRef,
			"name":           "req.count",
			"unit":           "1",
			"metricType":     metricType,
			"datapointCount": strconv.Itoa(count),
			"lastSeenNs":     "100",
			"timeseries":     timeseries,
		})
		require.NoError(t, err)
		return raw
	}

	out10, err := formatMetricViewResult(buildViewPayload("Sum", 10), false)
	require.NoError(t, err)
	assert.Contains(t, out10, "SERIES (10)")
	assert.Equal(t, 10, strings.Count(out10, "SERIES VIEWS ("))
	assert.NotContains(t, out10, "omitted")

	out12, err := formatMetricViewResult(buildViewPayload("Sum", 12), false)
	require.NoError(t, err)
	assert.Contains(t, out12, "SERIES (12)")
	assert.Contains(t, out12, "018f0000-0000-7000-8000-00000000000c")
	assert.Equal(t, 10, strings.Count(out12, "SERIES VIEWS ("))
	assert.Contains(t, out12, "SERIES VIEWS (018f0000-0000-7000-8000-00000000000a)")
	assert.NotContains(t, out12, "SERIES VIEWS (018f0000-0000-7000-8000-00000000000b)")
	assert.Contains(t, out12, "\n[2 more per-series bucket tables omitted. Filter with --where, group with --by, or pass --series <ref>]\n")

	hist11, err := formatMetricViewResult(buildViewPayload("Histogram", 11), false)
	require.NoError(t, err)
	assert.Contains(t, hist11, "SERIES (11)")
	assert.Equal(t, 10, strings.Count(hist11, "SERIES BUCKETS ("))
	assert.Contains(t, hist11, "\n[1 more per-series bucket tables omitted. Filter with --where, group with --by, or pass --series <ref>]\n")
}

func TestNoMatchingSeriesErrorAvailableValues(t *testing.T) {
	catalog := metricCatalog{
		Name:          "http.server.duration",
		AvailableKeys: []string{"method", "route"},
		Series: []metricSeriesEntry{
			{SeriesRef: "s1", Attrs: map[string]string{"method": "GET", "route": "/z"}},
			{SeriesRef: "s2", Attrs: map[string]string{"method": "POST", "route": "/a"}},
			{SeriesRef: "s3", Attrs: map[string]string{"method": "GET", "route": ""}},
			{SeriesRef: "s4", Attrs: map[string]string{"method": "GET"}},
		},
	}

	err := noMatchingSeriesError([]metricWhereCondition{{Key: "unknown", Value: "1"}, {Key: "route", Value: "/missing"}}, catalog, "http.server.duration")
	require.ErrorContains(t, err, "Available values for route: /a, /z.")

	errMatchedFirst := noMatchingSeriesError([]metricWhereCondition{{Key: "method", Value: "GET"}, {Key: "route", Value: "/missing"}}, catalog, "http.server.duration")
	require.ErrorContains(t, errMatchedFirst, "Available values for route: /a, /z.")

	errUnknownOnly := noMatchingSeriesError([]metricWhereCondition{{Key: "unknown", Value: "1"}}, catalog, "http.server.duration")
	assert.NotContains(t, errUnknownOnly.Error(), "Available values for")

	manySeries := make([]metricSeriesEntry, 0, 10)
	for i := 10; i >= 1; i-- {
		manySeries = append(manySeries, metricSeriesEntry{
			SeriesRef: fmt.Sprintf("s%02d", i),
			Attrs:     map[string]string{"tenant": fmt.Sprintf("t-%02d", i)},
		})
	}
	manyCatalog := metricCatalog{
		Name:          "tenant.requests",
		AvailableKeys: []string{"tenant"},
		Series:        manySeries,
	}
	errCapped := noMatchingSeriesError([]metricWhereCondition{{Key: "tenant", Value: "missing"}}, manyCatalog, "tenant.requests")
	require.ErrorContains(t, errCapped, "Available values for tenant: t-01, t-02, t-03, t-04, t-05, t-06, t-07, t-08, ...")
	assert.NotContains(t, errCapped.Error(), "t-09")
}

func TestMetricCrossServiceAnchorStepAndPeaks(t *testing.T) {
	t.Run("FlagValidationOffline", func(t *testing.T) {
		_, _, err := execCLI(t, cliOptions{}, "metric", "cpu", "--all-time", "--since", "10m")
		require.ErrorContains(t, err, "--all-time cannot be combined")

		_, _, err = execCLI(t, cliOptions{}, "metric", "cpu", "--since", "10m", "--start", "2026-01-01T00:00:00Z", "--end", "2026-01-01T01:00:00Z")
		require.ErrorContains(t, err, "--since cannot be combined with both")

		_, _, err = execCLI(t, cliOptions{}, "metric", "cpu", "--anchor", "latest", "--start", "2026-01-01T00:00:00Z")
		require.ErrorContains(t, err, "--anchor cannot be combined with --start or --end")

		_, _, err = execCLI(t, cliOptions{}, "metric", "cpu", "--anchor", "bogus")
		require.ErrorContains(t, err, "use now, latest, now-<duration>, or latest-<duration>")

		_, _, err = execCLI(t, cliOptions{}, "metric", "cpu", "--step", "1m", "--buckets", "5", "--since", "10m")
		require.ErrorContains(t, err, "--step cannot be combined with --buckets")

		_, _, err = execCLI(t, cliOptions{}, "metric", "cpu", "--step", "1m", "--all-time")
		require.ErrorContains(t, err, "--step requires a bounded window")
	})

	t.Run("CrossServiceWithAnchorSinceStepThroughProductionServer", func(t *testing.T) {
		endpoint, _, _, metricsExporter := startAttributeIntegration(t)
		ctx := context.Background()

		md := pmetric.NewMetrics()
		const t1 = pcommon.Timestamp(1_700_000_000_000_000_000)
		const t2 = pcommon.Timestamp(1_700_000_300_000_000_000)
		addGauge := func(svc string, ts pcommon.Timestamp, val float64) {
			rm := md.ResourceMetrics().AppendEmpty()
			rm.Resource().Attributes().PutStr("service.name", svc)
			m := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
			m.SetName("cli.cross.mem")
			m.SetUnit("By")
			dp := m.SetEmptyGauge().DataPoints().AppendEmpty()
			dp.SetTimestamp(ts)
			dp.SetDoubleValue(val)
		}
		addGauge("svc-alpha", t1, 100)
		addGauge("svc-alpha", t2, 200)
		addGauge("svc-beta", t1, 300)
		addGauge("svc-beta", t2, 500)
		require.NoError(t, metricsExporter.ConsumeMetrics(ctx, md))

		out, err := runCLI(t, "metric", "cli.cross.mem", "--endpoint", endpoint, "--anchor", "latest", "--since", "10m", "--step", "5m")
		require.NoError(t, err)
		assert.Contains(t, out, "METRIC")
		assert.Contains(t, out, "svc-alpha")
		assert.Contains(t, out, "svc-beta")
		assert.Contains(t, out, "GROUPS")
		assert.Contains(t, out, "FLEET TOTAL")
		assert.Contains(t, out, "PEAKS")
		assert.Contains(t, out, "maxSumOfAvgs")

		jsonOut, err := runCLI(t, "metric", "cli.cross.mem", "--endpoint", endpoint, "--anchor", "latest", "--since", "10m", "--step", "5m", "--json")
		require.NoError(t, err)
		assert.True(t, json.Valid([]byte(jsonOut)))
		assert.Contains(t, jsonOut, `"totals"`)
	})
}

func TestMetricHistogramPeakQuantilesAndCrossServiceQuantiles(t *testing.T) {
	t.Run("SingleServiceHistogramBucketPeaksUnit", func(t *testing.T) {
		buckets := []any{
			map[string]any{
				"timestamp": "1000",
				"count":     json.Number("20"),
				"quantiles": map[string]any{"0.5": 10.0, "0.95": 40.0, "0.99": 80.0},
			},
			map[string]any{
				"timestamp": "2000",
				"count":     json.Number("5"),
				"quantiles": map[string]any{"0.5": 30.0, "0.95": 120.0, "0.99": 250.0},
			},
			map[string]any{
				"timestamp": "3000",
				"count":     json.Number("0"),
				"quantiles": map[string]any{"0.5": nil, "0.95": nil, "0.99": nil},
			},
		}
		peaks := formatHistogramBucketPeaks(buckets)
		assert.Contains(t, peaks, "PEAKS\n")
		assert.Contains(t, peaks, "maxCount")
		assert.Contains(t, peaks, "maxQ0.5")
		assert.Contains(t, peaks, "maxQ0.95")
		assert.Contains(t, peaks, "maxQ0.99")
		assert.Contains(t, peaks, "1000")
		assert.Contains(t, peaks, "2000")
		assert.Contains(t, peaks, "250")
		assert.Less(t, strings.Index(peaks, "maxCount"), strings.Index(peaks, "maxQ0.5"))
		assert.Less(t, strings.Index(peaks, "maxQ0.5"), strings.Index(peaks, "maxQ0.95"))
		assert.Less(t, strings.Index(peaks, "maxQ0.95"), strings.Index(peaks, "maxQ0.99"))

		// Without quantiles, only maxCount is shown.
		noQPeaks := formatHistogramBucketPeaks([]any{
			map[string]any{"timestamp": "1000", "count": "15", "quantiles": map[string]any{}},
			map[string]any{"timestamp": "2000", "count": "8"},
		})
		assert.Contains(t, noQPeaks, "maxCount")
		assert.NotContains(t, noQPeaks, "maxQ")
	})

	t.Run("CrossServiceHistogramGroupsAndPeaksUnit", func(t *testing.T) {
		payload := json.RawMessage(`{
			"name":"http.server.duration",
			"unit":"ms",
			"metricType":"Histogram",
			"services":["api","web"],
			"groupBy":["service"],
			"groups":[
				{"values":{"service":"api"},"seriesCount":1,"histogramBuckets":[
					{"bucketStart":"1000","count":10,"sum":100,"min":2,"max":40,"quantiles":{"0.5":8.5,"0.95":35.0,"0.99":39.0}},
					{"bucketStart":"2000","count":5,"sum":200,"min":10,"max":90,"quantiles":{"0.5":30.0,"0.95":85.0,"0.99":89.0}}
				]},
				{"values":{"service":"web"},"seriesCount":1,"histogramBuckets":[
					{"bucketStart":"1000","count":20,"sum":200,"min":1,"max":50,"quantiles":{"0.5":9.0,"0.95":42.0,"0.99":48.0}}
				]}
			],
			"totals":[
				{"bucketStart":"1000","groupCount":2,"count":30,"sum":300,"min":1,"max":50},
				{"bucketStart":"2000","groupCount":1,"count":5,"sum":200,"min":10,"max":90}
			],
			"peaks":{
				"maxCount":{"bucketStart":"1000","value":30},
				"maxQuantiles":{
					"0.5":{"bucketStart":"2000","value":30.0},
					"0.95":{"bucketStart":"2000","value":85.0},
					"0.99":{"bucketStart":"2000","value":89.0}
				}
			},
			"truncated":false
		}`)
		formatted, err := formatCrossServiceMetricAggregate(payload)
		require.NoError(t, err)
		assert.Contains(t, formatted, "GROUPS\n")
		assert.Contains(t, formatted, "quantiles")
		assert.Contains(t, formatted, `"0.95":35`)
		assert.Contains(t, formatted, "PEAKS\n")
		assert.Contains(t, formatted, "maxCount")
		assert.Contains(t, formatted, "maxQ0.5")
		assert.Contains(t, formatted, "maxQ0.95")
		assert.Contains(t, formatted, "maxQ0.99")
		assert.Contains(t, formatted, "85")
		assert.Contains(t, formatted, "89")
		assert.Less(t, strings.Index(formatted, "maxCount"), strings.Index(formatted, "maxQ0.5"))
		assert.Less(t, strings.Index(formatted, "maxQ0.5"), strings.Index(formatted, "maxQ0.95"))
		assert.Less(t, strings.Index(formatted, "maxQ0.95"), strings.Index(formatted, "maxQ0.99"))
	})

	t.Run("SingleAndCrossServiceHistogramStepPeaksThroughProductionServer", func(t *testing.T) {
		t.Parallel()
		endpoint, _, _, metricsExporter := startAttributeIntegration(t)
		ctx := context.Background()

		md := pmetric.NewMetrics()
		const t1 = pcommon.Timestamp(1_700_000_000_000_000_000)
		const t2 = pcommon.Timestamp(1_700_000_300_000_000_000)
		addHist := func(svc, metricName string, ts pcommon.Timestamp, count uint64, sum float64, counts []uint64) {
			rm := md.ResourceMetrics().AppendEmpty()
			rm.Resource().Attributes().PutStr("service.name", svc)
			m := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
			m.SetName(metricName)
			m.SetUnit("ms")
			h := m.SetEmptyHistogram()
			h.SetAggregationTemporality(pmetric.AggregationTemporalityDelta)
			dp := h.DataPoints().AppendEmpty()
			dp.SetStartTimestamp(ts)
			dp.SetTimestamp(ts + pcommon.Timestamp(10*1e9))
			dp.SetCount(count)
			dp.SetSum(sum)
			dp.ExplicitBounds().FromRaw([]float64{10, 50, 100})
			dp.BucketCounts().FromRaw(counts)
		}
		// Single-service stepped histogram.
		addHist("solo-svc", "solo.hist", t1, 10, 80, []uint64{8, 2, 0, 0})
		addHist("solo-svc", "solo.hist", t2, 10, 600, []uint64{1, 1, 8, 0})
		// Cross-service stepped histogram.
		addHist("svc-a", "cross.hist", t1, 10, 80, []uint64{8, 2, 0, 0})
		addHist("svc-a", "cross.hist", t2, 10, 600, []uint64{1, 1, 8, 0})
		addHist("svc-b", "cross.hist", t1, 20, 400, []uint64{10, 10, 0, 0})
		addHist("svc-b", "cross.hist", t2, 10, 350, []uint64{2, 6, 2, 0})
		require.NoError(t, metricsExporter.ConsumeMetrics(ctx, md))

		soloOut, err := runCLI(t, "metric", "solo.hist", "--endpoint", endpoint, "--anchor", "latest", "--since", "10m", "--step", "5m")
		require.NoError(t, err)
		assert.Contains(t, soloOut, "HISTOGRAM AGGREGATE")
		assert.Contains(t, soloOut, "PEAKS")
		assert.Contains(t, soloOut, "maxCount")
		assert.Contains(t, soloOut, "maxQ0.5")
		assert.Contains(t, soloOut, "maxQ0.95")
		assert.Contains(t, soloOut, "maxQ0.99")

		crossOut, err := runCLI(t, "metric", "cross.hist", "--endpoint", endpoint, "--anchor", "latest", "--since", "10m", "--step", "5m")
		require.NoError(t, err)
		assert.Contains(t, crossOut, "GROUPS")
		assert.Contains(t, crossOut, "quantiles")
		assert.Contains(t, crossOut, "FLEET TOTAL")
		assert.Contains(t, crossOut, "PEAKS")
		assert.Contains(t, crossOut, "maxCount")
		assert.Contains(t, crossOut, "maxQ0.5")
		assert.Contains(t, crossOut, "maxQ0.95")
		assert.Contains(t, crossOut, "maxQ0.99")
	})
}

func TestMetricEmptyWindowHintThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, _, _, metricsExporter := startAttributeIntegration(t)
	ctx := context.Background()

	const histTS = pcommon.Timestamp(1_577_836_800_000_000_000) // 2020-01-01T00:00:00Z
	md := pmetric.NewMetrics()
	for _, svc := range []string{"svc-one", "svc-two"} {
		rm := md.ResourceMetrics().AppendEmpty()
		rm.Resource().Attributes().PutStr("service.name", svc)
		sm := rm.ScopeMetrics().AppendEmpty()

		mSolo := sm.Metrics().AppendEmpty()
		if svc == "svc-one" {
			mSolo.SetName("solo.counter")
			sum := mSolo.SetEmptySum()
			sum.SetIsMonotonic(true)
			sum.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
			dp := sum.DataPoints().AppendEmpty()
			dp.SetTimestamp(histTS)
			dp.SetIntValue(5)
			dp.Attributes().PutStr("route", "/orders")
		}

		mShared := sm.Metrics().AppendEmpty()
		mShared.SetName("shared.gauge")
		dp := mShared.SetEmptyGauge().DataPoints().AppendEmpty()
		dp.SetTimestamp(histTS)
		dp.SetDoubleValue(1.5)
	}
	require.NoError(t, metricsExporter.ConsumeMetrics(ctx, md))

	laterNow := fixedClock(time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC))

	// Single-service --view --since (now-anchored) writes empty-window hint to stderr while keeping --json valid.
	out, errOut, err := execCLI(t, cliOptions{now: laterNow}, "metric", "solo.counter", "--view", "--since", "30m", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	assert.True(t, json.Valid([]byte(out)))
	assert.Contains(t, errOut, "Note: no records in the last 30m0s from now. Latest stored metric telemetry is 2020-01-01T00:00:00Z. Try --anchor latest or --all-time.")

	// Single-service --start/--end outside stored bounds prints stored range hint.
	_, errOut, err = execCLI(t, cliOptions{now: laterNow}, "metric", "solo.counter", "--view", "--start", "2026-01-01T00:00:00Z", "--end", "2026-01-01T01:00:00Z", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Contains(t, errOut, "Hint: no matching records in requested window. Stored metric telemetry spans 2020-01-01T00:00:00Z to 2020-01-01T00:00:00Z. Try --all-time or adjust --start or --end.")

	// Cross-service --view --since prints empty-window hint.
	_, errOut, err = execCLI(t, cliOptions{now: laterNow}, "metric", "shared.gauge", "--view", "--since", "15m", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Contains(t, errOut, "Note: no records in the last 15m0s from now. Latest stored metric telemetry is 2020-01-01T00:00:00Z. Try --anchor latest or --all-time.")

	// Grouped --by --start/--end outside stored bounds prints stored range hint.
	_, errOut, err = execCLI(t, cliOptions{now: laterNow}, "metric", "solo.counter", "--by", "route", "--start", "2026-01-01T00:00:00Z", "--end", "2026-01-01T01:00:00Z", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Contains(t, errOut, "Hint: no matching records in requested window. Stored metric telemetry spans 2020-01-01T00:00:00Z to 2020-01-01T00:00:00Z.")

	// --all-time returns datapoints with no empty-window hint.
	_, errOut, err = execCLI(t, cliOptions{now: laterNow}, "metric", "solo.counter", "--all-time", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Empty(t, errOut)

	// Bare --anchor now (without --since) defaults --since to 1h and uses 1h0m0s in empty-window hint.
	_, errOut, err = execCLI(t, cliOptions{now: laterNow}, "metric", "solo.counter", "--anchor", "now", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Contains(t, errOut, "Note: no records in the last 1h0m0s from now.")
}

func TestMetricUnifiedAnchorsAndSinceCombinationsThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, _, _, metricsExporter := startAttributeIntegration(t)
	ctx := context.Background()

	// Datapoints at 08:00, 09:00, and 10:00 UTC on 2026-10-02 across two services.
	const d0 = pcommon.Timestamp(1790928000_000000000) // 2026-10-02T08:00:00Z
	const d1 = pcommon.Timestamp(1790931600_000000000) // 2026-10-02T09:00:00Z
	const d2 = pcommon.Timestamp(1790935200_000000000) // 2026-10-02T10:00:00Z

	md := pmetric.NewMetrics()
	for _, svc := range []string{"svc-a", "svc-b"} {
		rm := md.ResourceMetrics().AppendEmpty()
		rm.Resource().Attributes().PutStr("service.name", svc)
		m := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
		m.SetName("cli.unified.gauge")
		m.SetUnit("1")
		g := m.SetEmptyGauge()
		for i, ts := range []pcommon.Timestamp{d0, d1, d2} {
			dp := g.DataPoints().AppendEmpty()
			dp.SetTimestamp(ts)
			dp.SetDoubleValue(float64((i + 1) * 10))
		}
	}
	require.NoError(t, metricsExporter.ConsumeMetrics(ctx, md))

	// Bare --anchor latest (no --since) defaults --since to 1h (captures d1..d2, excludes d0).
	out, _, err := execCLI(t, cliOptions{}, "metric", "cli.unified.gauge", "--endpoint", endpoint, "--anchor", "latest", "--json")
	require.NoError(t, err)
	var doc struct {
		Totals []struct {
			SampleCount int64   `json:"sampleCount"`
			AvgOfAvgs   float64 `json:"avgOfAvgs"`
		} `json:"totals"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &doc))
	require.Len(t, doc.Totals, 1)
	assert.Equal(t, int64(4), doc.Totals[0].SampleCount)
	assert.InDelta(t, 25.0, doc.Totals[0].AvgOfAvgs, 1e-6)

	// --anchor latest-1h --since 5m isolates d1 (val=20).
	out, _, err = execCLI(t, cliOptions{}, "metric", "cli.unified.gauge", "--endpoint", endpoint, "--anchor", "latest-1h", "--since", "5m", "--json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(out), &doc))
	require.Len(t, doc.Totals, 1)
	assert.Equal(t, int64(2), doc.Totals[0].SampleCount)
	assert.InDelta(t, 20.0, doc.Totals[0].AvgOfAvgs, 1e-6)

	// --end 2026-10-02T09:01:00Z --since 5m isolates d1 (val=20).
	out, _, err = execCLI(t, cliOptions{}, "metric", "cli.unified.gauge", "--endpoint", endpoint, "--end", "2026-10-02T09:01:00Z", "--since", "5m", "--json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(out), &doc))
	require.Len(t, doc.Totals, 1)
	assert.InDelta(t, 20.0, doc.Totals[0].AvgOfAvgs, 1e-6)

	// --start 2026-10-02T08:59:00Z --since 5m isolates d1 (val=20).
	out, _, err = execCLI(t, cliOptions{}, "metric", "cli.unified.gauge", "--endpoint", endpoint, "--start", "2026-10-02T08:59:00Z", "--since", "5m", "--json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(out), &doc))
	require.Len(t, doc.Totals, 1)
	assert.InDelta(t, 20.0, doc.Totals[0].AvgOfAvgs, 1e-6)
}
