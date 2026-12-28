package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSearchAndGetMetricsTools(t *testing.T) {
	ctx := context.Background()
	const (
		metricRef = "11111111-2222-3333-4444-555555555555"
		seriesRef = "22222222-2222-2222-2222-222222222222"
	)
	ds := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     26,
				"query":     buildFieldCondition("mcp-metric-name", "name", "=", "http_request_duration_seconds"),
			}): json.RawMessage(`[
				{"metricRef": "` + metricRef + `", "name": "http_request_duration_seconds", "unit": "s", "metricType": "Histogram", "aggregationTemporality": "Cumulative", "isMonotonic": null, "serviceName": "user-service", "seriesCount": 1, "dataPointCount": 10, "lastValue": 10, "lastSeen": "1790935200000000000"}
			]`),
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     26,
				"query":     buildFieldCondition("mcp-metric-name", "name", "=", "http_request_duration_seconds"),
			}): json.RawMessage(`[
				{"metricRef": "` + metricRef + `", "name": "http_request_duration_seconds", "unit": "s", "metricType": "Histogram", "serviceName": "user-service"}
			]`),
			stubKey("getMetricView", map[string]any{
				"metricRef":        metricRef,
				"startTime":        nil,
				"endTime":          nil,
				"targetBuckets":    "1",
				"viewBuckets":      "1",
				"sparklineBuckets": "0",
				"tzOffsetNs":       "0",
				"quantiles":        defaultMCPQuantiles,
			}): json.RawMessage(`{
				"metric": {"name": "http_request_duration_seconds", "unit": "s", "metricType": "Histogram", "aggregationTemporality": "Cumulative"},
				"aggregate": [{"timestamp": "1790935200000000000", "count": 42, "sum": 120.5, "min": 0.1, "max": 10, "quantiles": {"0.5": 1.2, "0.95": 10, "0.99": 10}}],
				"scalarAggregate": {"selected": [], "all": []},
				"timeseries": []
			}`),
			stubKey("getMetric", map[string]any{"metricRef": metricRef}): json.RawMessage(`{
				"metricRef": "` + metricRef + `",
				"name": "http_request_duration_seconds",
				"metricType": "Histogram",
				"unit": "s",
				"resource": {"attributes": [{"key": "service.name", "value": {"kind": "string", "value": "user-service"}}]},
				"scope": {"attributes": []},
				"series": [{"seriesRef": "` + seriesRef + `", "attributes": [{"key": "route", "value": {"kind": "string", "value": "/users"}}], "datapointCount": 10, "firstDatapointTimestamp": "1790931600000000000", "lastDatapointTimestamp": "1790935200000000000"}]
			}`),
			stubKey("getMetricSeries", map[string]any{
				"metricRef": metricRef,
				"seriesRef": seriesRef,
				"startTime": nil,
				"endTime":   nil,
			}): json.RawMessage(`{
				"metric": {"name": "http_request_duration_seconds", "metricType": "Histogram", "unit": "s"},
				"datapoints": [{"timestamp": "1790935200000000000", "count": 42, "sum": 120.5, "min": 0.1, "max": 10}]
			}`),
			stubKey("query", map[string]any{
				"sql":   "select distinct metric_id::varchar from metric_series where id = '" + seriesRef + "'::uuid order by metric_id asc",
				"limit": uint64(2),
			}): json.RawMessage(`{
				"columns": [{"name": "metric_id", "type": "VARCHAR"}],
				"rows": [["` + metricRef + `"]],
				"truncated": false
			}`),
		},
	}

	sRes := handleSearchMetrics(ctx, ds, mustJSON(t, map[string]any{"name": "http_request_duration_seconds", "allTime": true}), defaultMaxQueryBytes)
	require.False(t, sRes.IsError)
	assert.Contains(t, textFromCallResult(t, sRes), metricRef)

	gRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"name": "http_request_duration_seconds"}), defaultMaxQueryBytes)
	require.False(t, gRes.IsError)
	gText := textFromCallResult(t, gRes)
	assert.Contains(t, gText, "HISTOGRAM AGGREGATE")
	assert.Contains(t, gText, "q0.95")
	assert.Contains(t, gText, "10")

	catRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"metricRef": metricRef, "mode": "metadata"}), defaultMaxQueryBytes)
	require.False(t, catRes.IsError)
	catText := textFromCallResult(t, catRes)
	assert.Contains(t, catText, "METRIC http_request_duration_seconds (Histogram, s) | ref "+metricRef)
	assert.NotContains(t, catText, "METRIC "+metricRef+" | METRIC ")
	assert.Contains(t, catText, seriesRef)

	catAllRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"metricRef": metricRef, "mode": "metadata", "allTime": true}), defaultMaxQueryBytes)
	require.False(t, catAllRes.IsError)
	assert.NotContains(t, textFromCallResult(t, catAllRes), "series metadata spans all stored time")

	catWinRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"metricRef": metricRef, "mode": "metadata", "startTime": "2026-10-02T09:00:00Z"}), defaultMaxQueryBytes)
	require.False(t, catWinRes.IsError)
	assert.Contains(t, textFromCallResult(t, catWinRes), "series metadata spans all stored time")

	dpRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"metricRef": metricRef, "seriesRef": seriesRef}), defaultMaxQueryBytes)
	require.False(t, dpRes.IsError)
	assert.Contains(t, textFromCallResult(t, dpRes), "DATAPOINTS")

	badWhere := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"metricRef": metricRef, "where": []string{"route=/missing"}}), defaultMaxQueryBytes)
	assert.True(t, badWhere.IsError)
	assert.Contains(t, textFromCallResult(t, badWhere), "Available keys: route")
}

func TestGetMetricCrossServiceAndGroupBy(t *testing.T) {
	ctx := context.Background()
	const (
		refA = "11111111-1111-1111-1111-111111111111"
		refB = "22222222-2222-2222-2222-222222222222"
	)
	ds := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     26,
				"query":     buildFieldCondition("mcp-metric-name", "name", "=", "http_requests_total"),
			}): json.RawMessage(`[
				{"metricRef": "` + refA + `", "name": "http_requests_total", "metricType": "Sum", "serviceName": "api"},
				{"metricRef": "` + refB + `", "name": "http_requests_total", "metricType": "Sum", "serviceName": "orders"}
			]`),
			stubKey("getCrossServiceMetricAggregate", map[string]any{
				"name":          "http_requests_total",
				"startTime":     nil,
				"endTime":       nil,
				"where":         map[string]string{},
				"groupBy":       []string{"service"},
				"targetBuckets": "1",
				"quantiles":     defaultMCPQuantiles,
				"tzOffsetNs":    "0",
			}): json.RawMessage(`{
				"name": "http_requests_total",
				"unit": "1",
				"metricType": "Sum",
				"services": ["api", "orders"],
				"groupBy": ["service"],
				"groups": [
					{"values": {"service": "api"}, "seriesCount": 2, "scalarBuckets": [{"bucketStart": "1790935200000000000", "sampleCount": 10, "sum": 100, "avg": 10, "increase": 50, "rate": 0.5}]},
					{"values": {"service": "orders"}, "seriesCount": 1, "scalarBuckets": [{"bucketStart": "1790935200000000000", "sampleCount": 5, "sum": 40, "avg": 8, "increase": 20, "rate": 0.2}]}
				],
				"totals": [{"bucketStart": "1790935200000000000", "groupCount": 2, "sampleCount": 15, "sum": 140, "increase": 70, "rate": 0.7}],
				"peaks": {"maxRate": {"bucketStart": "1790935200000000000", "value": 0.7}},
				"truncated": false
			}`),
			stubKey("getCrossServiceMetricAggregate", map[string]any{
				"name":          "http_requests_total",
				"startTime":     nil,
				"endTime":       nil,
				"where":         map[string]string{},
				"groupBy":       []string{"service"},
				"targetBuckets": "2",
				"quantiles":     defaultMCPQuantiles,
				"tzOffsetNs":    "0",
			}): json.RawMessage(`{
				"name": "http_requests_total",
				"unit": "1",
				"metricType": "Sum",
				"services": ["api", "orders"],
				"groupBy": ["service"],
				"groups": [
					{"values": {"service": "api"}, "seriesCount": 2, "scalarBuckets": [{"bucketStart": "1790935200000000000", "sampleCount": 10, "sum": 100, "avg": 10, "increase": 50, "rate": 0.5, "hasReset": false}]},
					{"values": {"service": "orders"}, "seriesCount": 1, "scalarBuckets": [{"bucketStart": "1790935260000000000", "sampleCount": 5, "sum": 40, "avg": 8, "increase": 20, "rate": 0.2, "hasReset": false}]}
				],
				"totals": [
					{"bucketStart": "1790935200000000000", "groupCount": 1, "sampleCount": 10, "sum": 100, "increase": 50, "rate": 0.5, "hasReset": false},
					{"bucketStart": "1790935260000000000", "groupCount": 1, "sampleCount": 5, "sum": 40, "increase": 20, "rate": 0.2, "hasReset": false}
				],
				"peaks": {"maxRate": {"bucketStart": "1790935200000000000", "value": 0.5}},
				"truncated": false
			}`),
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     26,
				"query":     buildFieldCondition("mcp-metric-name", "name", "=", "process_resident_memory_bytes"),
			}): json.RawMessage(`[
				{"metricRef": "` + refA + `", "name": "process_resident_memory_bytes", "metricType": "Gauge", "serviceName": "api"},
				{"metricRef": "` + refB + `", "name": "process_resident_memory_bytes", "metricType": "Gauge", "serviceName": "orders"}
			]`),
			stubKey("getCrossServiceMetricAggregate", map[string]any{
				"name":          "process_resident_memory_bytes",
				"startTime":     nil,
				"endTime":       nil,
				"where":         map[string]string{},
				"groupBy":       []string{"service"},
				"targetBuckets": "1",
				"quantiles":     defaultMCPQuantiles,
				"tzOffsetNs":    "0",
			}): json.RawMessage(`{
				"name": "process_resident_memory_bytes",
				"unit": "By",
				"metricType": "Gauge",
				"services": ["api", "orders"],
				"groupBy": ["service"],
				"groups": [
					{"values": {"service": "api"}, "seriesCount": 1, "scalarBuckets": [{"bucketStart": "1790935200000000000", "sampleCount": 4, "avg": 200.5, "min": 190, "max": 210}]},
					{"values": {"service": "orders"}, "seriesCount": 1, "scalarBuckets": [{"bucketStart": "1790935200000000000", "sampleCount": 4, "avg": 100.5, "min": 95, "max": 105}]}
				],
				"totals": [{"bucketStart": "1790935200000000000", "groupCount": 2, "sampleCount": 8, "sumOfAvgs": 301.0, "avgOfAvgs": 150.5, "min": 95, "max": 210}],
				"peaks": {
					"maxSumOfAvgs": {"bucketStart": "1790935200000000000", "value": 301.0},
					"maxAvg": {"bucketStart": "1790935200000000000", "value": 150.5}
				},
				"truncated": false
			}`),
			stubKey("getCrossServiceMetricAggregate", map[string]any{
				"name":          "process_resident_memory_bytes",
				"startTime":     nil,
				"endTime":       nil,
				"where":         map[string]string{},
				"groupBy":       []string{"service"},
				"targetBuckets": "2",
				"quantiles":     defaultMCPQuantiles,
				"tzOffsetNs":    "0",
			}): json.RawMessage(`{
				"name": "process_resident_memory_bytes",
				"unit": "By",
				"metricType": "Gauge",
				"services": ["api", "orders"],
				"groupBy": ["service"],
				"groups": [
					{"values": {"service": "api"}, "seriesCount": 1, "scalarBuckets": [{"bucketStart": "1790935200000000000", "sampleCount": 4, "avg": 200.5, "min": 190, "max": 210}]},
					{"values": {"service": "orders"}, "seriesCount": 1, "scalarBuckets": [{"bucketStart": "1790935260000000000", "sampleCount": 4, "avg": 100.5, "min": 95, "max": 105}]}
				],
				"totals": [
					{"bucketStart": "1790935200000000000", "groupCount": 2, "sampleCount": 8, "sumOfAvgs": 301.0, "avgOfAvgs": 150.5, "min": 95, "max": 210},
					{"bucketStart": "1790935260000000000", "groupCount": 2, "sampleCount": 8, "sumOfAvgs": 320.0, "avgOfAvgs": 160.0, "min": 100, "max": 220}
				],
				"peaks": {
					"maxSumOfAvgs": {"bucketStart": "1790935260000000000", "value": 320.0},
					"minSumOfAvgs": {"bucketStart": "1790935200000000000", "value": 301.0},
					"maxAvg": {"bucketStart": "1790935260000000000", "value": 160.0},
					"minAvg": {"bucketStart": "1790935200000000000", "value": 150.5}
				},
				"truncated": false
			}`),
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     26,
				"query":     buildFieldCondition("mcp-metric-name", "name", "=", "http_request_duration_seconds"),
			}): json.RawMessage(`[
				{"metricRef": "` + refA + `", "name": "http_request_duration_seconds", "metricType": "Histogram", "serviceName": "api"},
				{"metricRef": "` + refB + `", "name": "http_request_duration_seconds", "metricType": "Histogram", "serviceName": "orders"}
			]`),
			stubKey("getCrossServiceMetricAggregate", map[string]any{
				"name":          "http_request_duration_seconds",
				"startTime":     nil,
				"endTime":       nil,
				"where":         map[string]string{},
				"groupBy":       []string{"service"},
				"targetBuckets": "1",
				"quantiles":     defaultMCPQuantiles,
				"tzOffsetNs":    "0",
			}): json.RawMessage(`{
				"name": "http_request_duration_seconds",
				"unit": "s",
				"metricType": "Histogram",
				"services": ["api", "orders"],
				"groupBy": ["service"],
				"groups": [
					{"values": {"service": "api"}, "seriesCount": 1, "histogramBuckets": [{"bucketStart": "1790935200000000000", "count": 20, "sum": 12.5, "min": 0.1, "max": 2.4, "quantiles": {"0.5": 0.4, "0.95": 1.8, "0.99": 2.3}}]},
					{"values": {"service": "orders"}, "seriesCount": 1, "histogramBuckets": [{"bucketStart": "1790935200000000000", "count": 10, "sum": 5.5, "min": 0.2, "max": 1.2, "quantiles": {"0.5": 0.5, "0.95": 1.1, "0.99": 1.2}}]}
				],
				"totals": [{"bucketStart": "1790935200000000000", "groupCount": 2, "count": 30, "sum": 18.0, "min": 0.1, "max": 2.4}],
				"peaks": {"maxCount": {"bucketStart": "1790935200000000000", "value": 30}},
				"truncated": false
			}`),
			stubKey("getCrossServiceMetricAggregate", map[string]any{
				"name":          "http_request_duration_seconds",
				"startTime":     nil,
				"endTime":       nil,
				"where":         map[string]string{},
				"groupBy":       []string{"service"},
				"targetBuckets": "2",
				"quantiles":     defaultMCPQuantiles,
				"tzOffsetNs":    "0",
			}): json.RawMessage(`{
				"name": "http_request_duration_seconds",
				"unit": "s",
				"metricType": "Histogram",
				"services": ["api", "orders"],
				"groupBy": ["service"],
				"groups": [
					{"values": {"service": "api"}, "seriesCount": 1, "histogramBuckets": [{"bucketStart": "1790935200000000000", "count": 20, "sum": 12.5, "min": 0.1, "max": 2.4, "quantiles": {"0.5": 0.4, "0.95": 1.8, "0.99": 2.3}}]},
					{"values": {"service": "orders"}, "seriesCount": 1, "histogramBuckets": [{"bucketStart": "1790935260000000000", "count": 10, "sum": 5.5, "min": 0.2, "max": 1.2, "quantiles": {"0.5": 0.5, "0.95": 2.1, "0.99": 2.4}}]}
				],
				"totals": [
					{"bucketStart": "1790935200000000000", "groupCount": 1, "count": 20, "sum": 12.5, "min": 0.1, "max": 2.4},
					{"bucketStart": "1790935260000000000", "groupCount": 1, "count": 10, "sum": 5.5, "min": 0.2, "max": 1.2}
				],
				"peaks": {
					"maxCount": {"bucketStart": "1790935200000000000", "value": 20},
					"maxQuantiles": {
						"0.95": {"bucketStart": "1790935260000000000", "value": 2.1}
					}
				},
				"truncated": false
			}`),
		},
	}

	fleetSection := func(t *testing.T, out string) string {
		t.Helper()
		_, after, ok := strings.Cut(out, "\n\nFLEET TOTAL\n")
		require.True(t, ok, "missing FLEET TOTAL section in:\n%s", out)
		return after
	}

	// Counter (Sum) single-bucket FLEET TOTAL uses Sum columns and omits 1-bucket PEAKS.
	res := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"name": "http_requests_total"}), defaultMaxQueryBytes)
	require.False(t, res.IsError)
	text := textFromCallResult(t, res)
	sumFleet := fleetSection(t, text)
	sumHeader := strings.SplitN(sumFleet, "\n", 2)[0]
	assert.Contains(t, sumHeader, "bucketStart")
	assert.Contains(t, sumHeader, "groupCount")
	assert.Contains(t, sumHeader, "sampleCount")
	assert.Contains(t, sumHeader, "sum")
	assert.Contains(t, sumHeader, "increase")
	assert.Contains(t, sumHeader, "rate")
	assert.Contains(t, sumHeader, "hasReset")
	assert.NotContains(t, sumHeader, "avgOfAvgs")
	assert.NotContains(t, sumHeader, "sumOfAvgs")
	assert.NotContains(t, sumHeader, "fleetTotal")
	assert.NotContains(t, sumHeader, "perServiceAvg")
	assert.NotContains(t, strings.Fields(sumHeader), "count")
	assert.Contains(t, sumFleet, "0.7")
	assert.Contains(t, sumFleet, "false")
	assert.NotContains(t, text, "NULL")
	assert.NotContains(t, text, "PEAKS:")

	// Counter (Sum) multi-bucket includes PEAKS.
	sumMultiRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"name": "http_requests_total", "buckets": 2}), defaultMaxQueryBytes)
	require.False(t, sumMultiRes.IsError)
	sumMultiText := textFromCallResult(t, sumMultiRes)
	assert.Contains(t, sumMultiText, "PEAKS:")
	assert.Contains(t, sumMultiText, `"maxRate"`)

	// Gauge single-bucket GROUPS and FLEET TOTAL omit dead counter columns and 1-bucket PEAKS.
	gaugeRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"name": "process_resident_memory_bytes"}), defaultMaxQueryBytes)
	require.False(t, gaugeRes.IsError)
	gaugeText := textFromCallResult(t, gaugeRes)
	beforeFleet, gaugeFleet, hasFleet := strings.Cut(gaugeText, "\n\nFLEET TOTAL\n")
	require.True(t, hasFleet)
	_, groupsPart, hasGroups := strings.Cut(beforeFleet, "\n\nGROUPS\n")
	require.True(t, hasGroups)
	gaugeGroupsHeader := strings.SplitN(groupsPart, "\n", 2)[0]
	for _, wantCol := range []string{"service", "series", "sampleCount", "avg", "min", "max"} {
		assert.Contains(t, gaugeGroupsHeader, wantCol)
	}
	for _, deadCol := range []string{"sum", "increase", "rate", "hasReset"} {
		assert.NotContains(t, gaugeGroupsHeader, deadCol)
	}
	assert.NotContains(t, gaugeText, "NULL")
	gaugeHeader := strings.SplitN(gaugeFleet, "\n", 2)[0]
	for _, wantCol := range []string{"bucketStart", "groupCount", "sampleCount", "fleetTotal", "perServiceAvg", "min", "max"} {
		assert.Contains(t, gaugeHeader, wantCol)
	}
	assert.Less(t, strings.Index(gaugeHeader, "fleetTotal"), strings.Index(gaugeHeader, "perServiceAvg"))
	assert.NotContains(t, gaugeHeader, "increase")
	assert.NotContains(t, gaugeHeader, "rate")
	assert.NotContains(t, strings.Fields(gaugeHeader), "count")
	assert.NotContains(t, gaugeHeader, "sumOfAvgs")
	assert.NotContains(t, gaugeHeader, "avgOfAvgs")
	assert.Contains(t, gaugeFleet, "301")
	assert.Contains(t, gaugeFleet, "150.5")
	assert.NotContains(t, gaugeText, "PEAKS:")
	assert.NotContains(t, gaugeText, "maxAvg")
	assert.NotContains(t, gaugeText, "maxSumOfAvgs")

	// Gauge multi-bucket PEAKS aligns display keys with fleetTotal and perServiceAvg.
	gaugeMultiRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"name": "process_resident_memory_bytes", "buckets": 2}), defaultMaxQueryBytes)
	require.False(t, gaugeMultiRes.IsError)
	gaugeMultiText := textFromCallResult(t, gaugeMultiRes)
	assert.Contains(t, gaugeMultiText, "PEAKS:")
	assert.Contains(t, gaugeMultiText, `"maxFleetTotal"`)
	assert.Contains(t, gaugeMultiText, `"maxPerServiceAvg"`)
	assert.NotContains(t, gaugeMultiText, `"maxAvg"`)
	assert.NotContains(t, gaugeMultiText, `"maxSumOfAvgs"`)

	// Histogram FLEET TOTAL renders bucketStart, groupCount, count, sum, min, max.
	histRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"name": "http_request_duration_seconds"}), defaultMaxQueryBytes)
	require.False(t, histRes.IsError)
	histText := textFromCallResult(t, histRes)
	histFleet := fleetSection(t, histText)
	histHeader := strings.SplitN(histFleet, "\n", 2)[0]
	for _, wantCol := range []string{"bucketStart", "groupCount", "count", "sum", "min", "max"} {
		assert.Contains(t, histHeader, wantCol)
	}
	assert.NotContains(t, histHeader, "sampleCount")
	assert.NotContains(t, histHeader, "increase")
	assert.NotContains(t, histHeader, "rate")
	assert.NotContains(t, histHeader, "fleetTotal")
	assert.Contains(t, histFleet, "30")
	assert.Contains(t, histFleet, "18")
	assert.NotContains(t, histText, "NULL")
	assert.NotContains(t, histText, "PEAKS:")

	// Histogram multi-bucket PEAKS formats nested maxQuantiles bucketStart as RFC3339.
	histMultiRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"name": "http_request_duration_seconds", "buckets": 2}), defaultMaxQueryBytes)
	require.False(t, histMultiRes.IsError)
	histMultiText := textFromCallResult(t, histMultiRes)
	assert.Contains(t, histMultiText, "PEAKS:")
	assert.Contains(t, histMultiText, `"maxQuantiles":{"0.95":{"bucketStart":"2026-10-02T10:01:00Z","value":2.1}}`)
	assert.NotContains(t, histMultiText, "1790935260000000000")
}

func TestGetMetricMultiServiceSeriesMode(t *testing.T) {
	ctx := context.Background()
	const (
		refA    = "11111111-1111-1111-1111-111111111111"
		refB    = "22222222-2222-2222-2222-222222222222"
		seriesA = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
		seriesB = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	)
	ds := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     26,
				"query":     buildFieldCondition("mcp-metric-name", "name", "=", "http_requests_total"),
			}): json.RawMessage(`[
				{"metricRef": "` + refA + `", "name": "http_requests_total", "metricType": "Sum", "serviceName": "api"},
				{"metricRef": "` + refB + `", "name": "http_requests_total", "metricType": "Sum", "serviceName": "orders"}
			]`),
			stubKey("getMetric", map[string]any{"metricRef": refA}): json.RawMessage(`{
				"metricRef": "` + refA + `",
				"series": [{"seriesRef": "` + seriesA + `", "attributes": [{"key": "status", "value": {"kind": "string", "value": "200"}}], "datapointCount": 10, "firstDatapointTimestamp": "1790931600000000000", "lastDatapointTimestamp": "1790935200000000000"}]
			}`),
			stubKey("getMetric", map[string]any{"metricRef": refB}): json.RawMessage(`{
				"metricRef": "` + refB + `",
				"series": [{"seriesRef": "` + seriesB + `", "attributes": [{"key": "status", "value": {"kind": "string", "value": "500"}}], "datapointCount": 5, "firstDatapointTimestamp": "1790931600000000000", "lastDatapointTimestamp": "1790935200000000000"}]
			}`),
		},
	}

	res := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"name": "http_requests_total", "mode": "metadata"}), defaultMaxQueryBytes)
	require.False(t, res.IsError)
	text := textFromCallResult(t, res)
	assert.Contains(t, text, "METRIC http_requests_total (2 descriptors, 2 series)")
	assert.Contains(t, text, seriesA)
	assert.Contains(t, text, seriesB)
	assert.Contains(t, text, "status=200")
	assert.Contains(t, text, "status=500")
	assert.Contains(t, text, `groupBy (e.g. ["service", "status"])`)
}

func TestParseMetricToolRequestMatrix(t *testing.T) {
	const (
		metricRef = "11111111-2222-3333-4444-555555555555"
		seriesRef = "22222222-2222-2222-2222-222222222222"
	)
	for _, tc := range []struct {
		name    string
		args    map[string]any
		wantErr string
		check   func(*testing.T, metricToolRequest)
	}{
		{
			name: "missing name, metricRef, and seriesRef without detail options falls back to search_metrics",
			args: map[string]any{"allTime": true},
			check: func(t *testing.T, req metricToolRequest) {
				f, ok := req.(metricSearchFallbackRequest)
				require.True(t, ok)
				assert.True(t, f.Window.AllTime)
			},
		},
		{
			name: "missing identifiers with metadata mode and serviceName falls back to search_metrics",
			args: map[string]any{"serviceName": "checkout", "mode": "metadata", "limit": 500},
			check: func(t *testing.T, req metricToolRequest) {
				f, ok := req.(metricSearchFallbackRequest)
				require.True(t, ok)
				assert.Equal(t, "checkout", f.ServiceName)
				require.NotNil(t, f.Limit)
				assert.Equal(t, 500, *f.Limit)
			},
		},
		{
			name:    "missing identifiers with datapoints mode still requires identifier",
			args:    map[string]any{"mode": "datapoints"},
			wantErr: `provide name, metricRef, or seriesRef (use search_metrics to list available metrics)`,
		},
		{
			name:    "missing identifiers with groupBy still requires identifier",
			args:    map[string]any{"groupBy": []string{"service"}},
			wantErr: `provide name, metricRef, or seriesRef (use search_metrics to list available metrics)`,
		},
		{
			name:    "missing identifiers with quantiles still requires identifier",
			args:    map[string]any{"quantiles": []float64{0.95}},
			wantErr: `provide name, metricRef, or seriesRef (use search_metrics to list available metrics)`,
		},
		{
			name:    "missing identifiers with step still requires identifier",
			args:    map[string]any{"step": "5m"},
			wantErr: `provide name, metricRef, or seriesRef (use search_metrics to list available metrics)`,
		},
		{
			name:    "missing identifiers with buckets still requires identifier",
			args:    map[string]any{"buckets": 10},
			wantErr: `provide name, metricRef, or seriesRef (use search_metrics to list available metrics)`,
		},
		{
			name:    "missing identifiers with where still requires identifier",
			args:    map[string]any{"where": []string{"status=500"}},
			wantErr: `provide name, metricRef, or seriesRef (use search_metrics to list available metrics)`,
		},
		{
			name:    "deprecated mode series errors with clear hint",
			args:    map[string]any{"name": "http_requests_total", "mode": "series"},
			wantErr: `use mode "metadata" to list series definitions, or mode "summary"`,
		},
		{
			name: "metadata allows time window fields",
			args: map[string]any{"name": "http_requests_total", "mode": "metadata", "startTime": "2026-10-19T12:00:00Z", "endTime": "2026-10-20T00:00:00Z"},
			check: func(t *testing.T, req metricToolRequest) {
				m, ok := req.(metricMetadataRequest)
				require.True(t, ok)
				assert.True(t, m.HasTimeFilter)
			},
		},
		{
			name: "metadata allTime does not mark narrowing time filter",
			args: map[string]any{"name": "http_requests_total", "mode": "metadata", "allTime": true},
			check: func(t *testing.T, req metricToolRequest) {
				m, ok := req.(metricMetadataRequest)
				require.True(t, ok)
				assert.False(t, m.HasTimeFilter)
			},
		},
		{
			name:    "metadata rejects step",
			args:    map[string]any{"name": "http_requests_total", "mode": "metadata", "step": "5m"},
			wantErr: `mode "metadata" does not accept step`,
		},
		{
			name:    "metadata rejects buckets",
			args:    map[string]any{"name": "http_requests_total", "mode": "metadata", "buckets": 10},
			wantErr: `mode "metadata" does not accept buckets`,
		},
		{
			name:    "metadata rejects quantiles",
			args:    map[string]any{"name": "http_requests_total", "mode": "metadata", "quantiles": []float64{0.95}},
			wantErr: `mode "metadata" does not accept quantiles`,
		},
		{
			name:    "metadata rejects groupBy",
			args:    map[string]any{"name": "http_requests_total", "mode": "metadata", "groupBy": []string{"status"}},
			wantErr: `mode "metadata" does not accept groupBy`,
		},
		{
			name:    "metadata rejects where",
			args:    map[string]any{"name": "http_requests_total", "mode": "metadata", "where": []string{"status=500"}},
			wantErr: `mode "metadata" does not accept where`,
		},
		{
			name:    "metadata rejects bogus startTime",
			args:    map[string]any{"name": "http_requests_total", "mode": "metadata", "startTime": "bogus"},
			wantErr: `startTime:`,
		},
		{
			name:    "metadata rejects seriesRef",
			args:    map[string]any{"metricRef": metricRef, "mode": "metadata", "seriesRef": seriesRef},
			wantErr: `mode "metadata" does not accept seriesRef`,
		},
		{
			name: "metricRef allows serviceName and name for descriptor check",
			args: map[string]any{"metricRef": metricRef, "name": "http_requests_total", "serviceName": "orders"},
			check: func(t *testing.T, req metricToolRequest) {
				s, ok := req.(metricSummaryRequest)
				require.True(t, ok)
				assert.Equal(t, metricRef, s.MetricRef)
				assert.Equal(t, "http_requests_total", s.Name)
				assert.Equal(t, "orders", s.ServiceName)
			},
		},
		{
			name: "standalone seriesRef defaults to datapoints",
			args: map[string]any{"seriesRef": seriesRef},
			check: func(t *testing.T, req metricToolRequest) {
				d, ok := req.(metricDatapointsRequest)
				require.True(t, ok)
				assert.Equal(t, seriesRef, d.SeriesRef)
				assert.Empty(t, d.MetricRef)
				assert.Empty(t, d.Name)
			},
		},
		{
			name:    "standalone invalid seriesRef fails at boundary",
			args:    map[string]any{"seriesRef": "not-a-uuid"},
			wantErr: `seriesRef:`,
		},
		{
			name:    "summary rejects seriesRef with where",
			args:    map[string]any{"metricRef": metricRef, "seriesRef": seriesRef, "where": []string{"status=500"}},
			wantErr: `seriesRef cannot be combined with where or groupBy`,
		},
		{
			name:    "summary rejects seriesRef with groupBy",
			args:    map[string]any{"metricRef": metricRef, "seriesRef": seriesRef, "groupBy": []string{"status"}},
			wantErr: `seriesRef cannot be combined with where or groupBy`,
		},
		{
			name: "datapoints allows omitted seriesRef for single-series auto-selection",
			args: map[string]any{"metricRef": metricRef, "mode": "datapoints"},
			check: func(t *testing.T, req metricToolRequest) {
				d, ok := req.(metricDatapointsRequest)
				require.True(t, ok)
				assert.Equal(t, metricRef, d.MetricRef)
				assert.Empty(t, d.SeriesRef)
			},
		},
		{
			name:    "datapoints rejects step",
			args:    map[string]any{"metricRef": metricRef, "seriesRef": seriesRef, "mode": "datapoints", "step": "5m"},
			wantErr: `mode "datapoints" does not accept step`,
		},
		{
			name:    "datapoints rejects buckets",
			args:    map[string]any{"metricRef": metricRef, "seriesRef": seriesRef, "mode": "datapoints", "buckets": 10},
			wantErr: `mode "datapoints" does not accept buckets`,
		},
		{
			name:    "datapoints rejects quantiles",
			args:    map[string]any{"metricRef": metricRef, "seriesRef": seriesRef, "mode": "datapoints", "quantiles": []float64{0.95}},
			wantErr: `mode "datapoints" does not accept quantiles`,
		},
		{
			name:    "datapoints rejects groupBy",
			args:    map[string]any{"metricRef": metricRef, "seriesRef": seriesRef, "mode": "datapoints", "groupBy": []string{"status"}},
			wantErr: `mode "datapoints" does not accept groupBy`,
		},
		{
			name:    "datapoints rejects where",
			args:    map[string]any{"metricRef": metricRef, "seriesRef": seriesRef, "mode": "datapoints", "where": []string{"status=500"}},
			wantErr: `mode "datapoints" does not accept where`,
		},
		{
			name: "summary normalizes service aliases in groupBy",
			args: map[string]any{"name": "http_requests_total", "groupBy": []string{"service_name", "serviceName", "resource.service.name", "resource.service_name", "status"}},
			check: func(t *testing.T, req metricToolRequest) {
				s, ok := req.(metricSummaryRequest)
				require.True(t, ok)
				assert.Equal(t, []string{"service", "status"}, s.GroupBy)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := parseMetricToolRequest(mustJSON(t, tc.args))
			if tc.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			if tc.check != nil {
				tc.check(t, req)
			}
		})
	}
}

func TestSearchMetricsMultiServiceTipAndSummaryHeaderAndAbsentHint(t *testing.T) {
	ctx := context.Background()
	const (
		refA = "11111111-1111-1111-1111-111111111111"
		refB = "22222222-2222-2222-2222-222222222222"
	)
	ds := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     26,
				"query":     buildFieldCondition("mcp-metric-name", "name", "=", "http_requests_total"),
			}): json.RawMessage(`[
				{"metricRef": "` + refA + `", "name": "http_requests_total", "unit": "1", "metricType": "Sum", "serviceName": "api"},
				{"metricRef": "` + refB + `", "name": "http_requests_total", "unit": "1", "metricType": "Sum", "serviceName": "orders"}
			]`),
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     26,
				"query":     buildFieldCondition("mcp-metric-name", "name", "=", "unique_metric"),
			}): json.RawMessage(`[
				{"metricRef": "` + refA + `", "name": "unique_metric", "unit": "1", "metricType": "Gauge", "serviceName": "api"}
			]`),
			stubKey("getMetricView", map[string]any{
				"metricRef":        refA,
				"startTime":        nil,
				"endTime":          nil,
				"targetBuckets":    "1",
				"viewBuckets":      "1",
				"sparklineBuckets": "0",
				"tzOffsetNs":       "0",
				"quantiles":        defaultMCPQuantiles,
			}): json.RawMessage(`{
				"name": "http_requests_total",
				"unit": "",
				"metricType": "Sum",
				"aggregationTemporality": "Cumulative",
				"aggregate": [],
				"scalarAggregate": {"selected": [], "all": [{"bucketStart": "1790935200000000000", "sampleCount": 10, "sum": 100, "avg": 10, "increase": 5, "rate": 0.1, "hasReset": false}]},
				"timeseries": []
			}`),
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     26,
				"query":     buildFieldCondition("mcp-metric-name", "name", "=", "http_requests_total"),
			}): json.RawMessage(`[
				{"metricRef": "` + refA + `", "name": "http_requests_total", "metricType": "Sum", "serviceName": "api"},
				{"metricRef": "` + refB + `", "name": "http_requests_total", "metricType": "Sum", "serviceName": "orders"}
			]`),
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     5,
				"query":     buildFieldCondition("mcp-metric-name", "name", "=", "http_requests_total"),
			}): json.RawMessage(`[
				{"metricRef": "` + refA + `", "name": "http_requests_total", "metricType": "Sum", "serviceName": "api"}
			]`),
			stubKey("getMetric", map[string]any{"metricRef": refA}): json.RawMessage(`{
				"metricRef": "` + refA + `",
				"series": [{"seriesRef": "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "attributes": [{"key": "status", "value": {"kind": "string", "value": "200"}}]}]
			}`),
			stubKey("getCrossServiceMetricAggregate", map[string]any{
				"name":          "http_requests_total",
				"startTime":     nil,
				"endTime":       nil,
				"where":         map[string]string{},
				"groupBy":       []string{"status_code"},
				"targetBuckets": "1",
				"quantiles":     defaultMCPQuantiles,
				"tzOffsetNs":    "0",
			}): json.RawMessage(`{
				"name": "http_requests_total",
				"unit": "",
				"metricType": "Sum",
				"aggregationTemporality": "Cumulative",
				"services": ["api", "orders"],
				"groupBy": ["status_code"],
				"groups": [
					{"values": {"status_code": "(absent)"}, "seriesCount": 2, "scalarBuckets": [{"bucketStart": "1790935200000000000", "sampleCount": 10, "sum": 100, "avg": 10, "increase": 50, "rate": 0.5, "hasReset": false}]}
				],
				"totals": [],
				"truncated": false
			}`),
			stubKey("getMetricAggregateView", map[string]any{
				"metricRef":          refA,
				"startTime":          nil,
				"endTime":            nil,
				"targetBuckets":      "1",
				"viewBuckets":        "1",
				"tzOffsetNs":         "0",
				"quantiles":          defaultMCPQuantiles,
				"seriesRefs":         []string{"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"},
				"selectedSeriesRefs": []string{"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"},
			}): json.RawMessage(`{
				"aggregate": [],
				"scalarAggregate": {"selected": [{"bucketStart": "1790935200000000000", "sampleCount": 10, "sum": 100, "avg": 10, "increase": 50, "rate": 0.5, "hasReset": false}]}
			}`),
		},
	}

	multiRes := handleSearchMetrics(ctx, ds, mustJSON(t, map[string]any{"name": "http_requests_total", "allTime": true}), defaultMaxQueryBytes)
	require.False(t, multiRes.IsError)
	assert.Contains(t, textFromCallResult(t, multiRes), "pass name (not metricRef) to get_metric")

	singleRes := handleSearchMetrics(ctx, ds, mustJSON(t, map[string]any{"name": "unique_metric", "allTime": true}), defaultMaxQueryBytes)
	require.False(t, singleRes.IsError)
	assert.NotContains(t, textFromCallResult(t, singleRes), "pass name (not metricRef) to get_metric")

	sumRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"metricRef": refA}), defaultMaxQueryBytes)
	require.False(t, sumRes.IsError)
	sumText := textFromCallResult(t, sumRes)
	assert.Contains(t, sumText, "METRIC http_requests_total (Sum, Cumulative)")
	assert.NotContains(t, sumText, "METRIC  (, , )")

	absentRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"name": "http_requests_total", "groupBy": []string{"status_code"}}), defaultMaxQueryBytes)
	require.False(t, absentRes.IsError)
	absentText := textFromCallResult(t, absentRes)
	assert.Contains(t, absentText, "METRIC http_requests_total (Sum, Cumulative) | services: api, orders")
	assert.NotContains(t, absentText, "(Sum, )")
	assert.Contains(t, absentText, "Tip: groupBy key status_code matched no attributes. Available keys: service, status.")

	singleAbsentRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"metricRef": refA, "groupBy": []string{"status_code"}}), defaultMaxQueryBytes)
	require.False(t, singleAbsentRes.IsError)
	assert.Contains(t, textFromCallResult(t, singleAbsentRes), "Tip: groupBy key status_code matched no attributes. Available keys: status.")
}

func TestGetMetricIdentifiersAutoSelectAndDescriptorMatching(t *testing.T) {
	ctx := context.Background()
	const (
		refSingle  = "11111111-2222-3333-4444-555555555555"
		refMulti   = "22222222-3333-4444-5555-666666666666"
		refEmpty   = "33333333-4444-5555-6666-777777777777"
		refLegacy  = "44444444-5555-6666-7777-888888888888"
		series1    = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
		series2    = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
		seriesMiss = "cccccccc-cccc-cccc-cccc-cccccccccccc"
		seriesDup  = "dddddddd-dddd-dddd-dddd-dddddddddddd"
	)

	ds := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     50,
			}): json.RawMessage(`[
				{"name": "http_requests_total"},
				{"name": "http_requests_total"},
				{"name": "process_cpu_seconds"}
			]`),
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     26,
			}): json.RawMessage(`[
				{"metricRef": "` + refSingle + `", "name": "http_requests_total", "unit": "1", "metricType": "Sum", "serviceName": "user-service", "seriesCount": 1, "dataPointCount": 10, "lastValue": 42, "lastSeen": "1790935200000000000"},
				{"metricRef": "` + refMulti + `", "name": "process_cpu_seconds", "unit": "s", "metricType": "Sum", "serviceName": "order-service", "seriesCount": 2, "dataPointCount": 20, "lastValue": 99, "lastSeen": "1790935200000000000"}
			]`),
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     201,
			}): json.RawMessage(`[
				{"metricRef": "` + refSingle + `", "name": "http_requests_total", "unit": "1", "metricType": "Sum", "serviceName": "user-service", "seriesCount": 1, "dataPointCount": 10, "lastValue": 42, "lastSeen": "1790935200000000000"}
			]`),
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": "1792450800000000000",
				"endTime":   "1792454400000000000",
				"limit":     26,
			}): json.RawMessage(`[
				{"metricRef": "` + refSingle + `", "name": "http_requests_total", "unit": "1", "metricType": "Sum", "serviceName": "user-service", "seriesCount": 1, "dataPointCount": 10, "lastValue": 42, "lastSeen": "1792454400000000000"}
			]`),
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     26,
				"query":     buildServiceCondition("searchMetricSummaries", "user-service"),
			}): json.RawMessage(`[
				{"metricRef": "` + refSingle + `", "name": "http_requests_total", "unit": "1", "metricType": "Sum", "serviceName": "user-service", "seriesCount": 1, "dataPointCount": 10, "lastValue": 42, "lastSeen": "1790935200000000000"}
			]`),
			stubKey("query", map[string]any{
				"sql":   "select distinct metric_id::varchar from metric_series where id = '" + series1 + "'::uuid order by metric_id asc",
				"limit": uint64(2),
			}): json.RawMessage(`{
				"columns": [{"name": "metric_id", "type": "VARCHAR"}],
				"rows": [["` + refSingle + `"]],
				"truncated": false
			}`),
			stubKey("query", map[string]any{
				"sql":   "select distinct metric_id::varchar from metric_series where id = '" + series2 + "'::uuid order by metric_id asc",
				"limit": uint64(2),
			}): json.RawMessage(`{
				"columns": [{"name": "metric_id", "type": "VARCHAR"}],
				"rows": [["` + refMulti + `"]],
				"truncated": false
			}`),
			stubKey("query", map[string]any{
				"sql":   "select distinct metric_id::varchar from metric_series where id = '" + seriesMiss + "'::uuid order by metric_id asc",
				"limit": uint64(2),
			}): json.RawMessage(`{
				"columns": [{"name": "metric_id", "type": "VARCHAR"}],
				"rows": [],
				"truncated": false
			}`),
			stubKey("query", map[string]any{
				"sql":   "select distinct metric_id::varchar from metric_series where id = '" + seriesDup + "'::uuid order by metric_id asc",
				"limit": uint64(2),
			}): json.RawMessage(`{
				"columns": [{"name": "metric_id", "type": "VARCHAR"}],
				"rows": [["` + refSingle + `"], ["` + refMulti + `"]],
				"truncated": false
			}`),
			stubKey("getMetric", map[string]any{"metricRef": refSingle}): json.RawMessage(`{
				"metricRef": "` + refSingle + `",
				"name": "http_requests_total",
				"metricType": "Sum",
				"unit": "1",
				"resource": {"attributes": [{"key": "service.name", "value": {"kind": "string", "value": "user-service"}}]},
				"scope": {"attributes": []},
				"series": [{"seriesRef": "` + series1 + `", "attributes": [{"key": "route", "value": {"kind": "string", "value": "/users"}}]}]
			}`),
			stubKey("getMetric", map[string]any{"metricRef": refMulti}): json.RawMessage(`{
				"metricRef": "` + refMulti + `",
				"name": "http_requests_total",
				"metricType": "Sum",
				"unit": "1",
				"resource": {"attributes": [{"key": "service.name", "value": {"kind": "string", "value": "order-service"}}]},
				"scope": {"attributes": []},
				"series": [
					{"seriesRef": "` + series1 + `", "attributes": [{"key": "route", "value": {"kind": "string", "value": "/users"}}]},
					{"seriesRef": "` + series2 + `", "attributes": [{"key": "route", "value": {"kind": "string", "value": "/orders"}}]}
				]
			}`),
			stubKey("getMetric", map[string]any{"metricRef": refEmpty}): json.RawMessage(`{
				"metricRef": "` + refEmpty + `",
				"name": "empty_metric",
				"metricType": "Gauge",
				"unit": "1",
				"resource": {"attributes": [{"key": "service.name", "value": {"kind": "string", "value": "order-service"}}]},
				"scope": {"attributes": []},
				"series": []
			}`),
			stubKey("getMetric", map[string]any{"metricRef": refLegacy}): json.RawMessage(`{
				"name": "legacy_metric",
				"metricType": "Gauge",
				"unit": "1",
				"resource": {"attributes": [{"key": "service", "value": {"kind": "string", "value": "non-otel-service"}}]},
				"scope": {"attributes": []},
				"series": [{"seriesRef": "` + series1 + `", "attributes": []}]
			}`),
			stubKey("getMetricSeries", map[string]any{
				"metricRef": refSingle,
				"seriesRef": series1,
				"startTime": nil,
				"endTime":   nil,
			}): json.RawMessage(`{
				"metric": {"name": "http_requests_total", "metricType": "Sum", "unit": "1"},
				"datapoints": [{"timestamp": "1790935200000000000", "valueType": "Int", "intValue": 42, "doubleValue": null}]
			}`),
			stubKey("getMetricSeries", map[string]any{
				"metricRef": refMulti,
				"seriesRef": series2,
				"startTime": nil,
				"endTime":   nil,
			}): json.RawMessage(`{
				"metric": {"name": "http_requests_total", "metricType": "Sum", "unit": "1"},
				"datapoints": [{"timestamp": "1790935200000000000", "valueType": "Int", "intValue": 99, "doubleValue": null}]
			}`),
			stubKey("getMetricAggregateView", map[string]any{
				"metricRef":          refSingle,
				"startTime":          nil,
				"endTime":            nil,
				"targetBuckets":      "1",
				"viewBuckets":        "1",
				"tzOffsetNs":         "0",
				"quantiles":          defaultMCPQuantiles,
				"seriesRefs":         []string{series1},
				"selectedSeriesRefs": []string{series1},
			}): json.RawMessage(`{
				"name": "http_requests_total",
				"unit": "1",
				"metricType": "Sum",
				"aggregationTemporality": "Cumulative",
				"aggregate": [],
				"scalarAggregate": {"selected": [{"bucketStart": "1790935200000000000", "sampleCount": 1, "sum": 42, "avg": 42, "increase": 10, "rate": 0.2, "hasReset": false}]}
			}`),
			stubKey("getMetricView", map[string]any{
				"metricRef":        refSingle,
				"startTime":        nil,
				"endTime":          nil,
				"targetBuckets":    "1",
				"viewBuckets":      "1",
				"sparklineBuckets": "0",
				"tzOffsetNs":       "0",
				"quantiles":        defaultMCPQuantiles,
			}): json.RawMessage(`{
				"name": "http_requests_total",
				"unit": "1",
				"metricType": "Sum",
				"aggregationTemporality": "Cumulative",
				"aggregate": [],
				"scalarAggregate": {"selected": [], "all": [{"bucketStart": "1790935200000000000", "sampleCount": 1, "sum": 42, "avg": 42, "increase": 10, "rate": 0.2, "hasReset": false}]},
				"timeseries": []
			}`),
		},
	}

	// Bare get_metric calls without detail/aggregation options fall back to search_metrics with note.
	for _, bareRaw := range []json.RawMessage{
		nil,
		json.RawMessage(`   `),
		json.RawMessage(`null`),
		json.RawMessage(`{}`),
		mustJSON(t, map[string]any{"allTime": true}),
		mustJSON(t, map[string]any{"allTime": false}),
		mustJSON(t, map[string]any{"allTime": true, "limit": 500}),
		mustJSON(t, map[string]any{"endTime": "2026-10-20T00:00:00Z", "since": "1h"}),
		mustJSON(t, map[string]any{"serviceName": "user-service", "mode": "metadata"}),
	} {
		fallbackRes := handleGetMetric(ctx, ds, bareRaw, defaultMaxQueryBytes)
		require.False(t, fallbackRes.IsError, "expected fallback for %s: %s", string(bareRaw), textFromCallResult(t, fallbackRes))
		fallbackText := textFromCallResult(t, fallbackRes)
		assert.Contains(t, fallbackText, "Note: no metric name or metricRef was provided, listing matching metrics (pass name or metricRef to inspect one metric).")
		assert.Contains(t, fallbackText, "http_requests_total")
		assert.Contains(t, fallbackText, refSingle)
	}

	// Invalid syntax on bare calls still returns IsError: true instead of falling back.
	for _, badRaw := range []struct {
		args    map[string]any
		wantSub string
	}{
		{args: map[string]any{"limit": 501}, wantSub: "limit must be between 1 and 500"},
		{args: map[string]any{"limit": 0}, wantSub: "limit must be between 1 and 500"},
		{args: map[string]any{"mode": "bogus"}, wantSub: `invalid mode "bogus"`},
		{args: map[string]any{"mode": "series"}, wantSub: `invalid mode "series"`},
		{args: map[string]any{"startTime": "not-a-time"}, wantSub: "startTime:"},
		{args: map[string]any{"step": "not-a-duration"}, wantSub: "step:"},
		{args: map[string]any{"step": "0"}, wantSub: "step: duration must be positive"},
		{args: map[string]any{"step": "0s"}, wantSub: "step:"},
		{args: map[string]any{"name": "   "}, wantSub: "name cannot be whitespace-only"},
		{args: map[string]any{"metricRef": "   "}, wantSub: "metricRef:"},
		{args: map[string]any{"seriesRef": "   "}, wantSub: "seriesRef:"},
		{args: map[string]any{"buckets": 0}, wantSub: "buckets must be between 1 and 1000"},
		{args: map[string]any{"quantiles": []float64{1.5}}, wantSub: "invalid quantile"},
		{args: map[string]any{"where": []string{"missing-equals"}}, wantSub: "="},
		{args: map[string]any{"groupBy": []string{""}}, wantSub: "groupBy"},
	} {
		badRes := handleGetMetric(ctx, ds, mustJSON(t, badRaw.args), defaultMaxQueryBytes)
		assert.True(t, badRes.IsError, "expected syntax error for %v", badRaw.args)
		assert.Contains(t, textFromCallResult(t, badRes), badRaw.wantSub)
	}

	// Bare get_metric fallback respects 1h-at-latest default bounds vs allTime: true, and clamped limit: 500 uses max-200 footer.
	const (
		storedMinNs  = "1792425600000000000" // 2026-10-19T16:00:00Z
		storedMaxNs  = "1792454400000000000" // 2026-10-20T00:00:00Z
		latest1hFrom = "1792450800000000000" // 2026-10-19T23:00:00Z
	)
	manySummaries := make([]map[string]any, 201)
	for i := range manySummaries {
		manySummaries[i] = map[string]any{
			"metricRef":      refSingle,
			"name":           "http_requests_total",
			"unit":           "1",
			"metricType":     "Sum",
			"serviceName":    "user-service",
			"seriesCount":    1,
			"dataPointCount": 10,
		}
	}
	boundedDS := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("query", map[string]any{
				"sql":   discoverBoundsSQL,
				"limit": uint64(1),
			}): mustJSON(t, map[string]any{
				"columns": []queryColumn{
					{Name: "spans_min", Type: "VARCHAR"}, {Name: "spans_max", Type: "VARCHAR"},
					{Name: "logs_min", Type: "VARCHAR"}, {Name: "logs_max", Type: "VARCHAR"},
					{Name: "metrics_min", Type: "VARCHAR"}, {Name: "metrics_max", Type: "VARCHAR"},
				},
				"rows":      [][]any{{storedMinNs, storedMaxNs, storedMinNs, storedMaxNs, storedMinNs, storedMaxNs}},
				"truncated": false,
			}),
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": latest1hFrom,
				"endTime":   storedMaxNs,
				"limit":     26,
			}): json.RawMessage(`[
				{"metricRef": "` + refSingle + `", "name": "http_requests_total", "unit": "1", "metricType": "Sum", "serviceName": "user-service", "seriesCount": 1, "dataPointCount": 10}
			]`),
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     201,
			}): mustJSON(t, manySummaries),
		},
	}
	for _, raw1h := range []json.RawMessage{json.RawMessage(`{}`), mustJSON(t, map[string]any{"allTime": false})} {
		res1h := handleGetMetric(ctx, boundedDS, raw1h, defaultMaxQueryBytes)
		require.False(t, res1h.IsError, "expected 1h fallback for %s: %s", string(raw1h), textFromCallResult(t, res1h))
		text1h := textFromCallResult(t, res1h)
		assert.Contains(t, text1h, "Window: 2026-10-19T23:00:00Z..2026-10-20T00:00:00Z (1h at latest")
	}
	resClamped200 := handleGetMetric(ctx, boundedDS, mustJSON(t, map[string]any{"allTime": true, "limit": 500}), defaultMaxQueryBytes)
	require.False(t, resClamped200.IsError)
	textClamped200 := textFromCallResult(t, resClamped200)
	assert.Contains(t, textClamped200, "Window: 2026-10-19T16:00:00Z..2026-10-20T00:00:00Z (all stored)")
	assert.Contains(t, textClamped200, "[200 rows shown (max limit 200). Narrow filters to see specific matches.]")
	assert.NotContains(t, textClamped200, "Pass a higher limit")
	assert.NotContains(t, textClamped200, "WHERE")

	// Detail/aggregation-only options without an identifier still error and list available metric names.
	for _, aggArgs := range []map[string]any{
		{"groupBy": []string{"service"}},
		{"quantiles": []float64{0.95}},
		{"step": "5m"},
		{"buckets": 10},
		{"where": []string{"k=v"}},
		{"mode": "datapoints"},
	} {
		missingRes := handleGetMetric(ctx, ds, mustJSON(t, aggArgs), defaultMaxQueryBytes)
		assert.True(t, missingRes.IsError, "expected missing identifier error for %v", aggArgs)
		missingText := textFromCallResult(t, missingRes)
		assert.Contains(t, missingText, "provide name, metricRef, or seriesRef (available metrics: http_requests_total, process_cpu_seconds - use search_metrics to filter)")
	}

	// Missing identifier with aggregation option fails open cleanly when searchMetricSummaries is unavailable.
	missingEmptyDS := handleGetMetric(ctx, &stubDataSource{}, mustJSON(t, map[string]any{"mode": "datapoints"}), defaultMaxQueryBytes)
	assert.True(t, missingEmptyDS.IsError)
	assert.Contains(t, textFromCallResult(t, missingEmptyDS), "provide name, metricRef, or seriesRef (use search_metrics to list available metrics)")

	// Standalone seriesRef resolves metricRef and returns datapoints.
	standaloneRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"seriesRef": series1}), defaultMaxQueryBytes)
	require.False(t, standaloneRes.IsError)
	assert.Contains(t, textFromCallResult(t, standaloneRes), "DATAPOINTS")
	assert.Contains(t, textFromCallResult(t, standaloneRes), "42")

	// Standalone unknown seriesRef returns crisp not-found error.
	missingSeriesRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"seriesRef": seriesMiss}), defaultMaxQueryBytes)
	assert.True(t, missingSeriesRes.IsError)
	assert.Contains(t, textFromCallResult(t, missingSeriesRes), "not found")

	// Direct resolveMetricIDFromSeriesRef validates UUID and errors on ambiguous multiple metric rows.
	_, badUUIDErr := resolveMetricIDFromSeriesRef(ctx, &stubDataSource{}, "not-a-uuid")
	require.Error(t, badUUIDErr)
	assert.Contains(t, badUUIDErr.Error(), "seriesRef:")

	dupSeriesRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"seriesRef": seriesDup}), defaultMaxQueryBytes)
	assert.True(t, dupSeriesRes.IsError)
	assert.Contains(t, textFromCallResult(t, dupSeriesRes), "matched multiple metrics")

	// seriesRef combined with wrong metricRef returns ownership mismatch error.
	wrongRefRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{
		"metricRef": refMulti,
		"seriesRef": series1,
	}), defaultMaxQueryBytes)
	assert.True(t, wrongRefRes.IsError)
	assert.Contains(t, textFromCallResult(t, wrongRefRes), "seriesRef "+series1+" belongs to metricRef "+refSingle+", not "+refMulti+".")

	// seriesRef combined with matching multi-service metric name resolves directly via seriesRef without multi-service ambiguity error.
	nameAndSeriesRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{
		"name":      "http_requests_total",
		"seriesRef": series2,
		"mode":      "datapoints",
	}), defaultMaxQueryBytes)
	require.False(t, nameAndSeriesRes.IsError)
	assert.Contains(t, textFromCallResult(t, nameAndSeriesRes), "99")

	// seriesRef combined with wrong name or serviceName (without metricRef) uses seriesRef wording without telling caller to omit metricRef.
	wrongSeriesName := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{
		"name":      "other_metric",
		"seriesRef": series1,
	}), defaultMaxQueryBytes)
	assert.True(t, wrongSeriesName.IsError)
	wrongSeriesNameText := textFromCallResult(t, wrongSeriesName)
	assert.Contains(t, wrongSeriesNameText, "seriesRef "+series1+" (metricRef "+refSingle+`) belongs to metric "http_requests_total" on service "user-service"`)
	assert.NotContains(t, wrongSeriesNameText, "Omit metricRef")

	wrongSeriesSvc := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{
		"serviceName": "order-service",
		"seriesRef":   series1,
	}), defaultMaxQueryBytes)
	assert.True(t, wrongSeriesSvc.IsError)
	wrongSeriesSvcText := textFromCallResult(t, wrongSeriesSvc)
	assert.Contains(t, wrongSeriesSvcText, "seriesRef "+series1+" (metricRef "+refSingle+`) belongs to metric "http_requests_total" on service "user-service"`)
	assert.NotContains(t, wrongSeriesSvcText, "Omit metricRef")

	// Single-series datapoints mode auto-selects the sole seriesRef.
	autoDPRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"metricRef": refSingle, "mode": "datapoints"}), defaultMaxQueryBytes)
	require.False(t, autoDPRes.IsError)
	assert.Contains(t, textFromCallResult(t, autoDPRes), "series "+series1)
	assert.Contains(t, textFromCallResult(t, autoDPRes), "DATAPOINTS")

	// Multi-series datapoints mode without seriesRef lists candidate seriesRef + attributes.
	multiDPRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"metricRef": refMulti, "mode": "datapoints"}), defaultMaxQueryBytes)
	assert.True(t, multiDPRes.IsError)
	multiDPText := textFromCallResult(t, multiDPRes)
	assert.Contains(t, multiDPText, "has 2 series")
	assert.Contains(t, multiDPText, series1+" | route=/users")
	assert.Contains(t, multiDPText, series2+" | route=/orders")

	// Zero-series datapoints mode without seriesRef returns clean no-series error.
	emptyDPRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"metricRef": refEmpty, "mode": "datapoints"}), defaultMaxQueryBytes)
	assert.True(t, emptyDPRes.IsError)
	assert.Contains(t, textFromCallResult(t, emptyDPRes), "has no stored series")

	// Matching metricRef + name + exact serviceName proceeds normally.
	matchDescRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{
		"metricRef":   refSingle,
		"name":        "http_requests_total",
		"serviceName": "user-service",
	}), defaultMaxQueryBytes)
	require.False(t, matchDescRes.IsError)
	assert.Contains(t, textFromCallResult(t, matchDescRes), "SCALAR AGGREGATE")

	// Case-mismatched serviceName is rejected consistently with searchMetricSummaries exact matching.
	caseMismatchSvcRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{
		"metricRef":   refSingle,
		"name":        "http_requests_total",
		"serviceName": "USER-SERVICE",
	}), defaultMaxQueryBytes)
	assert.True(t, caseMismatchSvcRes.IsError)
	assert.Contains(t, textFromCallResult(t, caseMismatchSvcRes), `belongs to metric "http_requests_total" on service "user-service"`)

	// Non-OTel resource attribute "service" is not treated as OTel service.name.
	legacyCat, _, err := fetchMCPMetricCatalog(ctx, ds, refLegacy)
	require.NoError(t, err)
	assert.Equal(t, refLegacy, legacyCat.MetricRef)
	assert.Empty(t, legacyCat.ServiceName)

	// preloadedCatalog and preloadedRaw are reused without fetching getMetric twice.
	getMetricCalls := 0
	countingDS := &countingDataSource{
		DataSource: ds,
		onCall: func(method string) {
			if method == "getMetric" {
				getMetricCalls++
			}
		},
	}
	metaReuseRes := handleGetMetric(ctx, countingDS, mustJSON(t, map[string]any{
		"metricRef": refLegacy,
		"name":      "legacy_metric",
		"mode":      "metadata",
	}), defaultMaxQueryBytes)
	require.False(t, metaReuseRes.IsError)
	assert.Equal(t, 1, getMetricCalls)

	getMetricCalls = 0
	sumReuseRes := handleGetMetric(ctx, countingDS, mustJSON(t, map[string]any{
		"metricRef": refSingle,
		"name":      "http_requests_total",
		"where":     []string{"route=/users"},
		"groupBy":   []string{"route"},
	}), defaultMaxQueryBytes)
	require.False(t, sumReuseRes.IsError)
	assert.Equal(t, 1, getMetricCalls)

	// Mismatched serviceName with metricRef explains descriptor ownership and cross-service guidance.
	badSvcRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{
		"metricRef":   refSingle,
		"serviceName": "order-service",
	}), defaultMaxQueryBytes)
	assert.True(t, badSvcRes.IsError)
	badSvcText := textFromCallResult(t, badSvcRes)
	assert.Contains(t, badSvcText, `belongs to metric "http_requests_total" on service "user-service"`)
	assert.Contains(t, badSvcText, "Omit metricRef")

	// Mismatched name with metricRef explains descriptor ownership.
	badNameRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{
		"metricRef": refSingle,
		"name":      "other_metric",
	}), defaultMaxQueryBytes)
	assert.True(t, badNameRes.IsError)
	assert.Contains(t, textFromCallResult(t, badNameRes), `belongs to metric "http_requests_total" on service "user-service"`)
}

func TestGetMetricLimitAcrossModes(t *testing.T) {
	ctx := context.Background()
	const (
		refA    = "11111111-1111-1111-1111-111111111111"
		refB    = "22222222-2222-2222-2222-222222222222"
		series1 = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
		series2 = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	)

	var twelveSeries []map[string]any
	for i := range 12 {
		id := "00000000-0000-0000-0000-0000000000"
		if i < 10 {
			id += "0" + string(rune('0'+i))
		} else {
			id += "1" + string(rune('0'+(i-10)))
		}
		twelveSeries = append(twelveSeries, map[string]any{
			"seriesRef": id,
			"stats":     map[string]any{"min": 1, "avg": 2, "max": 3, "sum": 6},
			"rateStats": map[string]any{"max": 0.5},
		})
	}

	ds := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("searchMetricSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     26,
				"query":     buildFieldCondition("mcp-metric-name", "name", "=", "http_requests_total"),
			}): json.RawMessage(`[
				{"metricRef": "` + refA + `", "name": "http_requests_total", "metricType": "Sum", "serviceName": "api"},
				{"metricRef": "` + refB + `", "name": "http_requests_total", "metricType": "Sum", "serviceName": "orders"}
			]`),
			stubKey("getMetric", map[string]any{"metricRef": refA}): json.RawMessage(`{
				"metricRef": "` + refA + `",
				"name": "http_requests_total",
				"metricType": "Sum",
				"unit": "1",
				"series": [
					{"seriesRef": "` + series1 + `", "attributes": [{"key": "status", "value": {"kind": "string", "value": "200"}}], "datapointCount": 10},
					{"seriesRef": "` + series2 + `", "attributes": [{"key": "status", "value": {"kind": "string", "value": "500"}}], "datapointCount": 5}
				]
			}`),
			stubKey("getMetric", map[string]any{"metricRef": refB}): json.RawMessage(`{
				"metricRef": "` + refB + `",
				"name": "http_requests_total",
				"metricType": "Sum",
				"unit": "1",
				"series": [
					{"seriesRef": "` + series2 + `", "attributes": [{"key": "status", "value": {"kind": "string", "value": "500"}}], "datapointCount": 3}
				]
			}`),
			stubKey("getMetricSeries", map[string]any{
				"metricRef": refA,
				"seriesRef": series1,
				"startTime": nil,
				"endTime":   nil,
			}): json.RawMessage(`{
				"metric": {"name": "http_requests_total", "metricType": "Sum", "unit": "1"},
				"datapoints": [
					{"timestamp": "1790935200000000000", "valueType": "Int", "intValue": 10, "doubleValue": null},
					{"timestamp": "1790935260000000000", "valueType": "Int", "intValue": 20, "doubleValue": null}
				]
			}`),
			stubKey("query", map[string]any{
				"sql":   "select distinct metric_id::varchar from metric_series where id = '" + series1 + "'::uuid order by metric_id asc",
				"limit": uint64(2),
			}): json.RawMessage(`{
				"columns": [{"name": "metric_id", "type": "VARCHAR"}],
				"rows": [["` + refA + `"]],
				"truncated": false
			}`),
			stubKey("getMetricView", map[string]any{
				"metricRef":        refA,
				"startTime":        nil,
				"endTime":          nil,
				"targetBuckets":    "1",
				"viewBuckets":      "1",
				"sparklineBuckets": "0",
				"tzOffsetNs":       "0",
				"quantiles":        defaultMCPQuantiles,
			}): mustJSON(t, map[string]any{
				"name":                   "http_requests_total",
				"unit":                   "1",
				"metricType":             "Sum",
				"aggregationTemporality": "Cumulative",
				"scalarAggregate":        map[string]any{"selected": []any{}, "all": []any{map[string]any{"bucketStart": "1790935200000000000", "sampleCount": 12, "sum": 120, "avg": 10, "increase": 60, "rate": 1.0, "hasReset": false}}},
				"timeseries":             twelveSeries,
			}),
			stubKey("getCrossServiceMetricAggregate", map[string]any{
				"name":          "http_requests_total",
				"startTime":     nil,
				"endTime":       nil,
				"where":         map[string]string{},
				"groupBy":       []string{"service"},
				"targetBuckets": "1",
				"quantiles":     defaultMCPQuantiles,
				"tzOffsetNs":    "0",
			}): json.RawMessage(`{
				"name": "http_requests_total",
				"unit": "1",
				"metricType": "Sum",
				"services": ["api", "orders"],
				"groupBy": ["service"],
				"groups": [
					{"values": {"service": "api"}, "seriesCount": 2, "scalarBuckets": [{"bucketStart": "1790935200000000000", "sampleCount": 10, "sum": 100, "avg": 10, "increase": 50, "rate": 0.5, "hasReset": false}]},
					{"values": {"service": "orders"}, "seriesCount": 1, "scalarBuckets": [{"bucketStart": "1790935200000000000", "sampleCount": 5, "sum": 40, "avg": 8, "increase": 20, "rate": 0.2, "hasReset": false}]}
				],
				"totals": [{"bucketStart": "1790935200000000000", "sum": 140, "increase": 70, "rate": 0.7}],
				"truncated": false
			}`),
		},
	}

	// Bounds check on limit.
	for _, bad := range []int{0, 501} {
		res := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"metricRef": refA, "limit": bad}), defaultMaxQueryBytes)
		assert.True(t, res.IsError)
		assert.Contains(t, textFromCallResult(t, res), "limit must be between 1 and 500")
	}

	// datapoints mode caps rows and sets mode-accurate truncated footer without WHERE.
	dpRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"metricRef": refA, "seriesRef": series1, "limit": 1}), defaultMaxQueryBytes)
	require.False(t, dpRes.IsError)
	dpText := textFromCallResult(t, dpRes)
	assert.Contains(t, dpText, "[1 rows shown. Pass a higher limit (up to 500) or narrow the time window to see more.]")
	assert.NotContains(t, dpText, "WHERE")
	assert.NotContains(t, dpText, "where")

	// single-descriptor metadata mode caps series rows without WHERE.
	metaRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"metricRef": refA, "mode": "metadata", "limit": 1}), defaultMaxQueryBytes)
	require.False(t, metaRes.IsError)
	metaText := textFromCallResult(t, metaRes)
	assert.Contains(t, metaText, series1)
	assert.NotContains(t, metaText, series2)
	assert.Contains(t, metaText, "[1 rows shown. Pass a higher limit (up to 500) to see more.]")
	assert.NotContains(t, metaText, "WHERE")
	assert.NotContains(t, metaText, "where")

	// multi-descriptor metadata mode caps series rows without WHERE.
	multiMetaRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"name": "http_requests_total", "mode": "metadata", "limit": 2}), defaultMaxQueryBytes)
	require.False(t, multiMetaRes.IsError)
	multiMetaText := textFromCallResult(t, multiMetaRes)
	assert.Contains(t, multiMetaText, "2 of 3 series shown")
	assert.Contains(t, multiMetaText, "[2 rows shown. Pass a higher limit (up to 500) or filter by serviceName to see more.]")
	assert.NotContains(t, multiMetaText, "WHERE")
	assert.NotContains(t, multiMetaText, "where")

	// summary mode SERIES defaults to 10 when limit omitted, and expands to 12 when limit: 12.
	sumDefault := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"metricRef": refA}), defaultMaxQueryBytes)
	require.False(t, sumDefault.IsError)
	sumDefaultText := textFromCallResult(t, sumDefault)
	assert.Contains(t, sumDefaultText, "00000000-0000-0000-0000-000000000009")
	assert.NotContains(t, sumDefaultText, "00000000-0000-0000-0000-000000000011")
	assert.Contains(t, sumDefaultText, "[10 rows shown. Pass a higher limit (up to 500)")

	sumExpanded := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"metricRef": refA, "limit": 12}), defaultMaxQueryBytes)
	require.False(t, sumExpanded.IsError)
	sumExpandedText := textFromCallResult(t, sumExpanded)
	assert.Contains(t, sumExpandedText, "00000000-0000-0000-0000-000000000011")
	assert.NotContains(t, sumExpandedText, "rows shown. Pass a higher limit")

	// summary mode cross-service grouped caps rows when limit provided.
	crossCapped := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"name": "http_requests_total", "limit": 1}), defaultMaxQueryBytes)
	require.False(t, crossCapped.IsError)
	crossText := textFromCallResult(t, crossCapped)
	assert.Contains(t, crossText, "[1 rows shown. Pass a higher limit (up to 500)")

	// max limit (500) and cross-service 50-group RPC ceiling never suggest passing a higher limit.
	maxLim := 500
	dpAtMax := formatMetricDatapointsTable(queryResult{
		Columns:   []queryColumn{{Name: "timestamp"}, {Name: "value"}},
		Rows:      [][]any{{"2026-10-20T00:00:00Z", 1}},
		Truncated: true,
	}, &maxLim, defaultMaxQueryBytes)
	assert.Contains(t, dpAtMax, "(max limit 500)")
	assert.NotContains(t, dpAtMax, "Pass a higher limit")
	assert.NotContains(t, dpAtMax, "WHERE")

	metaAtMax := formatMetricMetadataTable(queryResult{
		Columns:   []queryColumn{{Name: "seriesRef"}},
		Rows:      [][]any{{series1}},
		Truncated: true,
	}, &maxLim, false, defaultMaxQueryBytes)
	assert.Contains(t, metaAtMax, "(max limit 500)")
	assert.NotContains(t, metaAtMax, "Pass a higher limit")
	assert.NotContains(t, metaAtMax, "WHERE")

	sumAtMax := formatMetricSummaryTable(queryResult{
		Columns:   []queryColumn{{Name: "seriesRef"}},
		Rows:      [][]any{{series1}},
		Truncated: true,
	}, &maxLim, defaultMaxQueryBytes)
	assert.Contains(t, sumAtMax, "(max limit 500)")
	assert.NotContains(t, sumAtMax, "Pass a higher limit")

	crossGroupCeiling := formatCrossServiceGroupsTable(queryResult{
		Columns:   []queryColumn{{Name: "service"}},
		Rows:      [][]any{{"api"}},
		Truncated: true,
	}, nil, true, false, defaultMaxQueryBytes)
	assert.Contains(t, crossGroupCeiling, "(capped at 50 groups)")
	assert.NotContains(t, crossGroupCeiling, "Pass a higher limit")
}

type countingDataSource struct {
	DataSource
	onCall func(method string)
}

func (c *countingDataSource) CallRPC(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if c.onCall != nil {
		c.onCall(method)
	}
	return c.DataSource.CallRPC(ctx, method, params)
}
