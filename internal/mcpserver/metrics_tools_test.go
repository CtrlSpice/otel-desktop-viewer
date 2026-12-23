package mcpserver

import (
	"context"
	"encoding/json"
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
					{"values": {"service": "api"}, "seriesCount": 2, "scalarBuckets": [{"bucketStart": "1790935200000000000", "sampleCount": 10, "sum": 100, "avg": 10, "increase": 50, "rate": 0.5, "hasReset": false}]},
					{"values": {"service": "orders"}, "seriesCount": 1, "scalarBuckets": [{"bucketStart": "1790935200000000000", "sampleCount": 5, "sum": 40, "avg": 8, "increase": 20, "rate": 0.2, "hasReset": false}]}
				],
				"totals": [{"bucketStart": "1790935200000000000", "sum": 140, "increase": 70, "rate": 0.7}],
				"peaks": {"maxRate": 0.7},
				"truncated": false
			}`),
		},
	}

	res := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"name": "http_requests_total"}), defaultMaxQueryBytes)
	require.False(t, res.IsError)
	text := textFromCallResult(t, res)
	assert.Contains(t, text, "FLEET TOTAL")
	assert.Contains(t, text, "0.7")
	assert.Contains(t, text, "PEAKS:")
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
			name:    "missing name and metricRef redirects to search_metrics",
			args:    map[string]any{"allTime": true},
			wantErr: `provide name or metricRef (use search_metrics to list available metrics)`,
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
			name:    "metricRef rejects serviceName",
			args:    map[string]any{"metricRef": metricRef, "serviceName": "orders"},
			wantErr: `metricRef already identifies one service descriptor`,
		},
		{
			name:    "metricRef rejects name",
			args:    map[string]any{"metricRef": metricRef, "name": "http_requests_total"},
			wantErr: `metricRef already identifies one service descriptor`,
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
			name:    "datapoints requires seriesRef",
			args:    map[string]any{"metricRef": metricRef, "mode": "datapoints"},
			wantErr: `seriesRef is required when mode is datapoints`,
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
