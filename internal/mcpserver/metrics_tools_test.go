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
				"limit":     25,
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

	catRes := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"metricRef": metricRef, "mode": "series"}), defaultMaxQueryBytes)
	require.False(t, catRes.IsError)
	assert.Contains(t, textFromCallResult(t, catRes), seriesRef)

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
				"limit":     25,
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
				"limit":     25,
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

	res := handleGetMetric(ctx, ds, mustJSON(t, map[string]any{"name": "http_requests_total", "mode": "series"}), defaultMaxQueryBytes)
	require.False(t, res.IsError)
	text := textFromCallResult(t, res)
	assert.Contains(t, text, "METRIC http_requests_total (2 descriptors, 2 series)")
	assert.Contains(t, text, seriesA)
	assert.Contains(t, text, seriesB)
	assert.Contains(t, text, "status=200")
	assert.Contains(t, text, "status=500")
	assert.Contains(t, text, `groupBy (e.g. ["service.name", "status"])`)
}
