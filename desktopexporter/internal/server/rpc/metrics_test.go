package rpc

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"golang.org/x/exp/jsonrpc2"
)

// TestSearchMetricSummariesInvalidParams ensures searchMetricSummaries with wrong param count returns ErrInvalidParams.
func TestSearchMetricSummariesInvalidParams(t *testing.T) {
	handler := setupHandler(t)

	req := createRequest("searchMetricSummaries", []string{"0"}) // only one param
	result, err := handler.Handle(context.Background(), req)
	assert.Error(t, err)
	assert.Nil(t, result)
	assert.Equal(t, jsonrpc2.ErrInvalidParams, err)
}

func TestClearMetrics(t *testing.T) {
	handler := setupHandlerWithMetrics(t)
	ctx := context.Background()

	result, err := handler.Handle(ctx, createRequest("clearMetrics", nil))
	assert.NoError(t, err)
	assert.Equal(t, "Metrics cleared successfully", result)

	searchResult, err := handler.Handle(ctx, createRequest("searchMetricSummaries", []string{"0", strconv.FormatInt(1<<63-1, 10)}))
	assert.NoError(t, err)
	raw, ok := searchResult.(json.RawMessage)
	require.True(t, ok)
	var summaries []map[string]any
	assert.NoError(t, json.Unmarshal(raw, &summaries))
	assert.Len(t, summaries, 0)
}

func TestDeleteMetric(t *testing.T) {
	handler := setupHandlerWithMetrics(t)
	ctx := context.Background()

	maxNano := strconv.FormatInt(1<<63-1, 10)
	searchResult, err := handler.Handle(ctx, createRequest("searchMetricSummaries", []string{"0", maxNano}))
	require.NoError(t, err)
	raw, ok := searchResult.(json.RawMessage)
	require.True(t, ok)
	var summaries []map[string]any
	require.NoError(t, json.Unmarshal(raw, &summaries))
	require.NotEmpty(t, summaries, "fixture must provide at least one Metric")
	metricRef, ok := summaries[0]["metricRef"].(string)
	require.True(t, ok)
	before := len(summaries)

	result, err := handler.Handle(ctx, createRequest("deleteMetric", []string{metricRef}))
	assert.NoError(t, err)
	assert.Equal(t, "Metric deleted successfully", result)

	// Only the deleted Metric disappears from search.
	searchResult, err = handler.Handle(ctx, createRequest("searchMetricSummaries", []string{"0", maxNano}))
	require.NoError(t, err)
	raw, ok = searchResult.(json.RawMessage)
	require.True(t, ok)
	require.NoError(t, json.Unmarshal(raw, &summaries))
	assert.Len(t, summaries, before-1, "exactly one Metric should be gone")
	for _, s := range summaries {
		assert.NotEqual(t, metricRef, s["metricRef"], "deleted Metric must not reappear")
	}
}

// TestDeleteMetricNotFound covers deleting a Metric that does not exist.
// The cascade is a series of unconditional DELETEs, so this is a no-op rather
// than an error -- the UI relies on that when a poll races a delete.
func TestDeleteMetricNotFound(t *testing.T) {
	handler := setupHandlerWithMetrics(t)

	result, err := handler.Handle(context.Background(),
		createRequest("deleteMetric", []string{"00000000-0000-0000-0000-0000000000ff"}))
	assert.NoError(t, err)
	assert.Equal(t, "Metric deleted successfully", result)
}

func TestGetMetricAttributeDefinitions(t *testing.T) {
	t.Run("With Data", func(t *testing.T) {
		handler := setupHandlerWithMetrics(t)

		result, err := handler.Handle(context.Background(), createRequest("getMetricAttributeDefinitions", []any{}))
		assert.NoError(t, err)
		assertAttributeDiscovery(t, result)
	})

	t.Run("Invalid Parameters", func(t *testing.T) {
		handler := setupHandler(t)

		result, err := handler.Handle(context.Background(), createRequest("getMetricAttributeDefinitions", []string{"123"}))
		assert.Nil(t, result)
		assert.Equal(t, jsonrpc2.ErrInvalidParams, err)
	})
}

func TestSearchMetricSummaries(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		handler := setupHandler(t)

		req := createRequest("searchMetricSummaries", []string{"0", strconv.FormatInt(1<<63-1, 10)})
		result, err := handler.Handle(context.Background(), req)

		assert.NoError(t, err)
		raw, ok := result.(json.RawMessage)
		assert.True(t, ok, "Expected json.RawMessage, got %T", result)
		var summaries []map[string]any
		assert.NoError(t, json.Unmarshal(raw, &summaries))
		assert.Len(t, summaries, 0)
	})

	t.Run("With Data", func(t *testing.T) {
		handler := setupHandlerWithMetrics(t)

		req := createRequest("searchMetricSummaries", []string{"0", strconv.FormatInt(1<<63-1, 10)})
		result, err := handler.Handle(context.Background(), req)

		assert.NoError(t, err)
		raw, ok := result.(json.RawMessage)
		assert.True(t, ok, "Expected json.RawMessage, got %T", result)
		var summaries []map[string]any
		require.NoError(t, json.Unmarshal(raw, &summaries))
		require.Len(t, summaries, 1, "should return one metric summary")
		assert.Equal(t, "test.gauge", summaries[0]["name"])
		assert.NotContains(t, summaries[0], "description")
		assert.Equal(t, "test-svc", summaries[0]["serviceName"])
		assert.Equal(t, "Gauge", summaries[0]["metricType"])
		assert.Equal(t, "bytes", summaries[0]["unit"])
		assert.NotEmpty(t, summaries[0]["metricRef"])
		assert.NotNil(t, summaries[0]["seriesCount"])
		assert.NotNil(t, summaries[0]["lastValue"])
	})

	t.Run("With Query", func(t *testing.T) {
		handler := setupHandlerWithMetrics(t)

		query := map[string]any{
			"id":   "q1",
			"type": "condition",
			"query": map[string]any{
				"field":         map[string]any{"name": "name", "searchScope": "field"},
				"fieldOperator": "=",
				"value":         "test.gauge",
			},
		}
		req := createRequest("searchMetricSummaries", []any{
			"0", strconv.FormatInt(1<<63-1, 10), query,
		})
		result, err := handler.Handle(context.Background(), req)

		assert.NoError(t, err)
		raw, ok := result.(json.RawMessage)
		assert.True(t, ok, "Expected json.RawMessage, got %T", result)
		var summaries []map[string]any
		require.NoError(t, json.Unmarshal(raw, &summaries))
		require.Len(t, summaries, 1)
		assert.Equal(t, "test.gauge", summaries[0]["name"])
	})

	t.Run("Limit", func(t *testing.T) {
		handler := setupHandlerWithMetrics(t)
		maxTime := strconv.FormatInt(1<<63-1, 10)

		result, err := handler.Handle(context.Background(), createRequest("searchMetricSummaries", []any{"0", maxTime, nil, 1}))
		require.NoError(t, err)
		raw, ok := result.(json.RawMessage)
		require.True(t, ok)
		var summaries []map[string]any
		require.NoError(t, json.Unmarshal(raw, &summaries))
		require.Len(t, summaries, 1)

		result, err = handler.Handle(context.Background(), createRequest("searchMetricSummaries", []any{"0", maxTime, nil, 0}))
		assert.Nil(t, result)
		assert.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)
	})
}

func TestGetMetricView(t *testing.T) {
	t.Run("Found", func(t *testing.T) {
		handler := setupHandlerWithMetrics(t)

		summaryReq := createRequest("searchMetricSummaries", []string{
			"0", strconv.FormatInt(1<<63-1, 10),
		})
		summaryResult, err := handler.Handle(context.Background(), summaryReq)
		require.NoError(t, err)
		summaryRaw, ok := summaryResult.(json.RawMessage)
		require.True(t, ok)
		var summaries []map[string]any
		require.NoError(t, json.Unmarshal(summaryRaw, &summaries))
		require.Len(t, summaries, 1)
		metricRef, ok := summaries[0]["metricRef"].(string)
		require.True(t, ok)
		require.NotEmpty(t, metricRef)

		req := createRequest("getMetricView", []any{
			metricRef, "0", strconv.FormatInt(1<<63-1, 10),
		})
		result, err := handler.Handle(context.Background(), req)

		assert.NoError(t, err)
		raw, ok := result.(json.RawMessage)
		assert.True(t, ok, "Expected json.RawMessage, got %T", result)
		var metric map[string]any
		require.NoError(t, json.Unmarshal(raw, &metric))
		assert.Equal(t, "test.gauge", metric["name"])
		assert.Equal(t, "bytes", metric["unit"])
		// MetricViewData is grouped by timeseries (per attribute set)
		// rather than a flat datapoint list. Each timeseries owns the
		// attributes for its group plus the pure-OTLP datapoints.
		timeseries, _ := metric["timeseries"].([]any)
		require.Len(t, timeseries, 1, "should have one timeseries")
		ts, _ := timeseries[0].(map[string]any)
		require.NotNil(t, ts, "timeseries must be a JSON object")
		assert.Contains(t, ts, "seriesRef", "timeseries should expose its grouping key")
		assert.Contains(t, ts, "attributes", "timeseries should own its attribute set")
		dps, _ := ts["datapoints"].([]any)
		assert.Len(t, dps, 1, "should have one datapoint inside the timeseries")
	})

	t.Run("Not Found", func(t *testing.T) {
		handler := setupHandlerWithMetrics(t)

		req := createRequest("getMetricView", []any{
			"00000000-0000-0000-0000-000000000000",
			"0", strconv.FormatInt(1<<63-1, 10),
		})
		result, err := handler.Handle(context.Background(), req)

		assert.Error(t, err)
		assert.Nil(t, result)
		assert.Equal(t, ErrMetricNotFound, err,
			"not-found must use the shared error convention, not a null result")
	})

	// A known Metric queried over a window with no datapoints is NOT a
	// not-found: it returns valid MetricViewData with an empty timeseries list.
	// Only an unknown Metric reference gets ErrMetricNotFound.
	t.Run("Known Metric, Empty Window", func(t *testing.T) {
		handler := setupHandlerWithMetrics(t)

		summaryReq := createRequest("searchMetricSummaries", []string{
			"0", strconv.FormatInt(1<<63-1, 10),
		})
		summaryResult, err := handler.Handle(context.Background(), summaryReq)
		require.NoError(t, err)
		summaryRaw, ok := summaryResult.(json.RawMessage)
		require.True(t, ok)
		var summaries []map[string]any
		require.NoError(t, json.Unmarshal(summaryRaw, &summaries))
		require.Len(t, summaries, 1)
		metricRef, ok := summaries[0]["metricRef"].(string)
		require.True(t, ok)

		// Test data is timestamped time.Now(); the window [0, 1] ns is
		// guaranteed to miss it.
		req := createRequest("getMetricView", []any{metricRef, "0", "1"})
		result, err := handler.Handle(context.Background(), req)

		require.NoError(t, err,
			"an empty window on a known Metric must not be treated as not-found")
		raw, ok := result.(json.RawMessage)
		require.True(t, ok, "Expected json.RawMessage, got %T", result)
		var metric map[string]any
		require.NoError(t, json.Unmarshal(raw, &metric))
		assert.Equal(t, "test.gauge", metric["name"])
		assert.Equal(t, "bytes", metric["unit"])
		timeseries, ok := metric["timeseries"].([]any)
		require.True(t, ok, "timeseries must be a JSON array, got %T", metric["timeseries"])
		assert.Empty(t, timeseries)
	})
}

func TestGetMetricAndSeries(t *testing.T) {
	handler := setupHandlerWithMetrics(t)
	summaryResult, err := handler.Handle(context.Background(), createRequest(
		"searchMetricSummaries", []any{nil, nil}))
	require.NoError(t, err)
	var summaries []map[string]any
	require.NoError(t, json.Unmarshal(summaryResult.(json.RawMessage), &summaries))
	require.Len(t, summaries, 1)
	metricRef := summaries[0]["metricRef"].(string)

	discoveryResult, err := handler.Handle(context.Background(), createRequest(
		"getMetric", map[string]any{"metricRef": metricRef}))
	require.NoError(t, err)
	var discovery map[string]any
	require.NoError(t, json.Unmarshal(discoveryResult.(json.RawMessage), &discovery))
	require.Equal(t, metricRef, discovery["metricRef"])
	require.Equal(t, "test.gauge", discovery["name"])
	require.Equal(t, "Gauge", discovery["metricType"])
	require.Equal(t, "A test gauge", discovery["description"])
	require.NotContains(t, discovery, "datapoints")
	series := discovery["series"].([]any)
	require.Len(t, series, 1)
	seriesSummary := series[0].(map[string]any)
	require.Equal(t, "1", seriesSummary["datapointCount"])
	require.NotNil(t, seriesSummary["firstDatapointTimestamp"])
	require.Equal(t, seriesSummary["firstDatapointTimestamp"], seriesSummary["lastDatapointTimestamp"])

	seriesResult, err := handler.Handle(context.Background(), createRequest(
		"getMetricSeries", map[string]any{
			"metricRef": metricRef, "seriesRef": seriesSummary["seriesRef"],
			"startTime": nil, "endTime": nil,
		}))
	require.NoError(t, err)
	var selected map[string]any
	require.NoError(t, json.Unmarshal(seriesResult.(json.RawMessage), &selected))
	require.Equal(t, metricRef, selected["metricRef"])
	require.Equal(t, seriesSummary["seriesRef"], selected["seriesRef"])
	require.Len(t, selected["datapoints"].([]any), 1)

	emptyResult, err := handler.Handle(context.Background(), createRequest(
		"getMetricSeries", []any{metricRef, seriesSummary["seriesRef"], "0", "1"}))
	require.NoError(t, err)
	var empty map[string]any
	require.NoError(t, json.Unmarshal(emptyResult.(json.RawMessage), &empty))
	require.Empty(t, empty["datapoints"])

	missingResult, err := handler.Handle(context.Background(), createRequest(
		"getMetric", []any{"00000000-0000-0000-0000-000000000000"}))
	require.Nil(t, missingResult)
	require.Equal(t, ErrMetricNotFound, err)
	missingSeriesResult, err := handler.Handle(context.Background(), createRequest(
		"getMetricSeries", []any{metricRef, "00000000-0000-0000-0000-000000000000", nil, nil}))
	require.Nil(t, missingSeriesResult)
	require.Equal(t, ErrMetricNotFound, err)
}

func TestMetricHandlersAcceptNullableBoundsPositionallyAndByName(t *testing.T) {
	handler := setupHandlerWithMetrics(t)

	summaryResult, err := handler.Handle(context.Background(), createRequest(
		"searchMetricSummaries", []any{nil, nil}))
	require.NoError(t, err)
	var summaries []map[string]any
	require.NoError(t, json.Unmarshal(summaryResult.(json.RawMessage), &summaries))
	require.Len(t, summaries, 1)
	metricRef := summaries[0]["metricRef"].(string)

	for _, tc := range rpcNullableRangeCases() {
		t.Run("getMetric/"+tc.name, func(t *testing.T) {
			result, err := handler.Handle(context.Background(), createRequest(
				"getMetricView", metricRangeParams(metricRef, tc)))
			require.NoError(t, err)
			var got map[string]any
			require.NoError(t, json.Unmarshal(result.(json.RawMessage), &got))
			require.Equal(t, "test.gauge", got["name"])
			require.Equal(t, float64(1), got["datapointCount"])

			lastSeen := got["lastSeenNs"].(string)
			window := got["window"].(map[string]any)
			requested := window["requested"].(map[string]any)
			effective := window["effective"].(map[string]any)
			require.Equal(t, map[string]any{"startNs": tc.start, "endNs": tc.end}, requested)
			wantEffectiveStart := tc.start
			if wantEffectiveStart == nil {
				wantEffectiveStart = lastSeen
			}
			wantEffectiveEnd := tc.end
			if wantEffectiveEnd == nil {
				wantEffectiveEnd = lastSeen
			}
			require.Equal(t, map[string]any{
				"startNs": wantEffectiveStart, "endNs": wantEffectiveEnd,
			}, effective)
		})

		t.Run("getMetricAggregateView/"+tc.name, func(t *testing.T) {
			result, err := handler.Handle(context.Background(), createRequest(
				"getMetricAggregateView", metricRangeParams(metricRef, tc)))
			require.NoError(t, err)
			require.JSONEq(t,
				`{"aggregate":null,"scalarAggregate":{"selected":[],"all":[]}}`,
				string(result.(json.RawMessage)))
		})
	}
}

// TestMetricHandlersAcceptEveryParameter pins both contiguous positional
// contracts and their distinct final arities.
func TestMetricHandlersAcceptEveryParameter(t *testing.T) {
	handler := setupHandlerWithMetrics(t)

	summaryResult, err := handler.Handle(context.Background(), createRequest(
		"searchMetricSummaries", []string{"0", strconv.FormatInt(1<<63-1, 10)}))
	require.NoError(t, err)
	var summaries []map[string]any
	require.NoError(t, json.Unmarshal(summaryResult.(json.RawMessage), &summaries))
	require.NotEmpty(t, summaries)
	metricRef := summaries[0]["metricRef"].(string)
	maxTime := strconv.FormatInt(1<<63-1, 10)

	detail := []any{
		metricRef,        // 1 Metric
		"0",              // 2 start
		maxTime,          // 3 end
		"100",            // 4 targetBuckets
		[]any{},          // 5 seriesRefs
		[]any{0.5, 0.95}, // 6 quantiles
		"0",              // 7 tzOffsetNs
		"120",            // 8 viewBuckets
		"64",             // 9 sparklineBuckets
		[]any{},          // 10 selectedSeriesRefs
		"Europe/London",  // 11 tzName
		[]any{},          // 12 datapointSeriesRefs
		"10",             // 13 datapointSeriesLimit
	}
	aggregate := []any{
		metricRef,        // 1 Metric
		"0",              // 2 start
		maxTime,          // 3 end
		"100",            // 4 targetBuckets
		[]any{},          // 5 seriesRefs
		[]any{0.5, 0.95}, // 6 quantiles
		"0",              // 7 tzOffsetNs
		"120",            // 8 viewBuckets
		[]any{},          // 9 selectedSeriesRefs
		"Europe/London",  // 10 tzName
	}

	for method, full := range map[string][]any{
		"getMetricView": detail, "getMetricAggregateView": aggregate,
	} {
		t.Run(method, func(t *testing.T) {
			for n := 3; n <= len(full); n++ {
				t.Run(fmt.Sprintf("%d params", n), func(t *testing.T) {
					result, err := handler.Handle(context.Background(),
						createRequest(method, full[:n]))
					require.NoErrorf(t, err, "%s with %d parameters", method, n)
					require.NotNil(t, result)
				})
			}

			_, err := handler.Handle(context.Background(),
				createRequest(method, append(append([]any{}, full...), "extra")))
			assert.Error(t, err, "a parameter beyond the known list must be refused")
		})
	}
}

func TestMetricNamedParamContracts(t *testing.T) {
	reg := DefaultRegistry()
	getParams := func(method string) []string {
		params, ok := reg.NamedParamNames(method)
		require.True(t, ok, "method %q should support named params", method)
		return params
	}
	require.Equal(t, []string{"metricRef"}, getParams("getMetric"))
	require.Equal(t, []string{"metricRef", "seriesRef", "startTime", "endTime", "includeDatapoints"}, getParams("getMetricSeries"))
	require.Equal(t, []string{
		"metricRef", "startTime", "endTime", "targetBuckets", "seriesRefs",
		"quantiles", "tzOffsetNs", "viewBuckets", "sparklineBuckets",
		"selectedSeriesRefs", "tzName", "datapointSeriesRefs", "datapointSeriesLimit",
	}, getParams("getMetricView"))
	require.Equal(t, []string{
		"metricRef", "startTime", "endTime", "targetBuckets", "seriesRefs",
		"quantiles", "tzOffsetNs", "viewBuckets", "selectedSeriesRefs", "tzName", "datapointRef",
	}, getParams("getMetricAggregateView"))
}

// TestDeleteMetricTakesOneRef verifies that the method takes a bare reference,
// not a list.
func TestDeleteMetricTakesOneRef(t *testing.T) {
	got, err := normalizeParams("deleteMetric", json.RawMessage(`{"metricRef":"s1"}`))
	require.NoError(t, err)
	require.JSONEq(t, `["s1"]`, string(got))

	_, err = normalizeParams("deleteMetric", json.RawMessage(`{"metricRefs":["s1"]}`))
	require.Error(t, err, "the plural name must not silently work")
}

func TestParseGetMetricViewParamsLayouts(t *testing.T) {
	metricRef := "00000000-0000-0000-0000-000000000001"
	detailRaw := json.RawMessage(fmt.Sprintf(`[%q,null,20,4,[],[0.5],-3600,8,9,["selected"],"Europe/London",[],10]`, metricRef))
	detail, err := parseGetMetricViewParams(detailRaw, false)
	require.NoError(t, err)
	assert.Equal(t, metricRef, detail.metricRef)
	assert.NotNil(t, detail.seriesRefs)
	assert.Empty(t, detail.seriesRefs)
	assert.Equal(t, []float64{0.5}, detail.quantiles)
	assert.Equal(t, int64(-3600), detail.tzOffsetNs)
	assert.Equal(t, int64(9), detail.sparklineBuckets)
	assert.Equal(t, []string{"selected"}, detail.selectedSeriesRefs)
	assert.Equal(t, "Europe/London", detail.tzName)
	assert.NotNil(t, detail.datapointSeriesRefs)
	assert.Empty(t, detail.datapointSeriesRefs)
	assert.Equal(t, int64(10), detail.datapointSeriesLimit)

	aggregateRaw := json.RawMessage(fmt.Sprintf(`[%q,10,null,4,null,null,null,8,["selected"],"UTC"]`, metricRef))
	aggregate, err := parseGetMetricViewParams(aggregateRaw, true)
	require.NoError(t, err)
	assert.Equal(t, []string{"selected"}, aggregate.selectedSeriesRefs)
	assert.Equal(t, "UTC", aggregate.tzName)
	assert.Zero(t, aggregate.sparklineBuckets)
	assert.Nil(t, aggregate.datapointSeriesRefs)
}

func TestParseGetMetricSeriesParams(t *testing.T) {
	metricRef := "00000000-0000-0000-0000-000000000001"
	seriesRef := "00000000-0000-0000-0000-000000000002"
	got, err := parseGetMetricSeriesParams(json.RawMessage(fmt.Sprintf(`[%q,%q,null,"18446744073709551615"]`, metricRef, seriesRef)))
	require.NoError(t, err)
	assert.Equal(t, metricRef, got.metricRef)
	assert.Equal(t, seriesRef, got.seriesRef)
	assert.Nil(t, got.timeRange.Start)
	require.NotNil(t, got.timeRange.End)
	assert.Equal(t, uint64(math.MaxUint64), *got.timeRange.End)
}

func TestParseOptionalQuantilesPreservesValuesOrderAndPresence(t *testing.T) {
	absent, err := parseOptionalQuantiles([]any{}, 0)
	require.NoError(t, err)
	assert.Nil(t, absent)

	empty, err := parseOptionalQuantiles([]any{[]any{}}, 0)
	require.NoError(t, err)
	assert.Nil(t, empty)

	values, err := parseOptionalQuantiles([]any{[]any{
		json.Number("0.12345678901234566"),
		json.Number("0.9876543210987654"),
		float64(0.5),
	}}, 0)
	require.NoError(t, err)
	assert.Equal(t, []float64{0.12345678901234566, 0.9876543210987654, 0.5}, values)
	assert.Equal(t, []uint64{
		math.Float64bits(0.12345678901234566),
		math.Float64bits(0.9876543210987654),
		math.Float64bits(0.5),
	}, []uint64{
		math.Float64bits(values[0]),
		math.Float64bits(values[1]),
		math.Float64bits(values[2]),
	})

	for _, params := range [][]any{
		{[]any{json.Number("1e999")}},
		{[]any{json.Number("1.1")}},
		{[]any{"0.5"}},
	} {
		_, err := parseOptionalQuantiles(params, 0)
		assert.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)
	}
}

func TestGetCrossServiceMetricAggregate(t *testing.T) {
	ctx := context.Background()

	t.Run("Empty", func(t *testing.T) {
		handler := setupHandler(t)
		res, err := handler.Handle(ctx, createRequest("getCrossServiceMetricAggregate", map[string]any{
			"name":      "missing.metric",
			"startTime": nil,
			"endTime":   nil,
		}))
		require.NoError(t, err)
		var parsed crossServiceMetricAggregateResponse
		require.NoError(t, json.Unmarshal(res.(json.RawMessage), &parsed))
		assert.Equal(t, "missing.metric", parsed.Name)
		assert.Empty(t, parsed.Services)
		assert.Empty(t, parsed.Groups)
		assert.Empty(t, parsed.Totals)
		assert.Nil(t, parsed.Peaks)
	})

	t.Run("MultiServiceGaugeAndWhereFilter", func(t *testing.T) {
		handler := setupHandler(t)
		md := pmetric.NewMetrics()
		addGauge := func(svc, region string, ts pcommon.Timestamp, val float64) {
			rm := md.ResourceMetrics().AppendEmpty()
			rm.Resource().Attributes().PutStr("service.name", svc)
			m := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
			m.SetName("process.memory.usage")
			m.SetUnit("By")
			dp := m.SetEmptyGauge().DataPoints().AppendEmpty()
			dp.SetTimestamp(ts)
			dp.SetDoubleValue(val)
			dp.Attributes().PutStr("region", region)
		}
		const t1 = pcommon.Timestamp(1_000_000_000_000)
		const t2 = pcommon.Timestamp(1_060_000_000_000)
		addGauge("svc-a", "us", t1, 100)
		addGauge("svc-a", "us", t2, 200)
		addGauge("svc-b", "us", t1, 300)
		addGauge("svc-b", "eu", t2, 500)

		sealed := redactiontest.SealMetrics(t, md)
		require.NoError(t, handler.store.WithConn(func(conn driver.Conn) error {
			_, err := metrics.IngestReport(ctx, conn, sealed)
			return err
		}))

		res, err := handler.Handle(ctx, createRequest("getCrossServiceMetricAggregate", map[string]any{
			"name":          "process.memory.usage",
			"startTime":     "900000000000",
			"endTime":       "1200000000000",
			"where":         map[string]any{"region": "us"},
			"groupBy":       []string{"service"},
			"targetBuckets": 2,
		}))
		require.NoError(t, err)
		var parsed crossServiceMetricAggregateResponse
		require.NoError(t, json.Unmarshal(res.(json.RawMessage), &parsed))
		assert.Equal(t, "Gauge", parsed.MetricType)
		assert.Equal(t, []string{"svc-a", "svc-b"}, parsed.Services)
		require.Len(t, parsed.Groups, 2)
		require.NotEmpty(t, parsed.Totals)
		require.NotNil(t, parsed.Peaks)
		require.NotNil(t, parsed.Peaks.MaxSumOfAvgs)
		assert.InDelta(t, 450, parsed.Peaks.MaxSumOfAvgs.Value, 1e-6)
	})

	t.Run("MixedMetricTypeRejected", func(t *testing.T) {
		handler := setupHandler(t)
		md := pmetric.NewMetrics()
		rm1 := md.ResourceMetrics().AppendEmpty()
		rm1.Resource().Attributes().PutStr("service.name", "svc-a")
		m1 := rm1.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
		m1.SetName("mixed.metric")
		dp1 := m1.SetEmptyGauge().DataPoints().AppendEmpty()
		dp1.SetTimestamp(1_000_000_000_000)
		dp1.SetDoubleValue(1)

		rm2 := md.ResourceMetrics().AppendEmpty()
		rm2.Resource().Attributes().PutStr("service.name", "svc-b")
		m2 := rm2.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
		m2.SetName("mixed.metric")
		dp2 := m2.SetEmptySum().DataPoints().AppendEmpty()
		dp2.SetTimestamp(1_000_000_000_000)
		dp2.SetDoubleValue(2)

		sealed := redactiontest.SealMetrics(t, md)
		require.NoError(t, handler.store.WithConn(func(conn driver.Conn) error {
			_, err := metrics.IngestReport(ctx, conn, sealed)
			return err
		}))

		_, err := handler.Handle(ctx, createRequest("getCrossServiceMetricAggregate", []any{"mixed.metric", nil, nil}))
		require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)
	})

	t.Run("MultiBucketHistogramPreservesBucketStartAndQuantiles", func(t *testing.T) {
		handler := setupHandler(t)
		md := pmetric.NewMetrics()
		addHist := func(svc string, ts pcommon.Timestamp, counts []uint64, count uint64, sum float64) {
			rm := md.ResourceMetrics().AppendEmpty()
			rm.Resource().Attributes().PutStr("service.name", svc)
			m := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
			m.SetName("http.server.duration")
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
		const t1 = pcommon.Timestamp(1_700_000_000_000_000_000)
		const t2 = pcommon.Timestamp(1_700_000_300_000_000_000)
		addHist("svc-a", t1, []uint64{8, 2, 0, 0}, 10, 80)
		addHist("svc-a", t2, []uint64{1, 1, 8, 0}, 10, 600)
		addHist("svc-b", t1, []uint64{5, 5, 0, 0}, 10, 200)
		addHist("svc-b", t2, []uint64{2, 6, 2, 0}, 10, 350)

		sealed := redactiontest.SealMetrics(t, md)
		require.NoError(t, handler.store.WithConn(func(conn driver.Conn) error {
			_, err := metrics.IngestReport(ctx, conn, sealed)
			return err
		}))

		res, err := handler.Handle(ctx, createRequest("getCrossServiceMetricAggregate", map[string]any{
			"name":          "http.server.duration",
			"startTime":     "1699999900000000000",
			"endTime":       "1700000500000000000",
			"groupBy":       []string{"service"},
			"targetBuckets": 2,
			"quantiles":     []float64{0.5, 0.95, 0.99},
		}))
		require.NoError(t, err)
		var parsed crossServiceMetricAggregateResponse
		require.NoError(t, json.Unmarshal(res.(json.RawMessage), &parsed))
		assert.Equal(t, "Histogram", parsed.MetricType)
		require.Len(t, parsed.Groups, 2)
		for _, g := range parsed.Groups {
			require.Len(t, g.HistogramBuckets, 2)
			for _, b := range g.HistogramBuckets {
				assert.NotEmpty(t, b.BucketStart)
				assert.Contains(t, b.Quantiles, "0.5")
				assert.Contains(t, b.Quantiles, "0.95")
				assert.Contains(t, b.Quantiles, "0.99")
			}
		}
		require.Len(t, parsed.Totals, 2)
		assert.NotEqual(t, parsed.Totals[0].BucketStart, parsed.Totals[1].BucketStart)
		require.NotNil(t, parsed.Peaks)
		require.NotNil(t, parsed.Peaks.MaxCount)
		require.NotEmpty(t, parsed.Peaks.MaxQuantiles)
		assert.Contains(t, parsed.Peaks.MaxQuantiles, "0.5")
		assert.Contains(t, parsed.Peaks.MaxQuantiles, "0.95")
		assert.Contains(t, parsed.Peaks.MaxQuantiles, "0.99")
		assert.NotEmpty(t, parsed.Peaks.MaxQuantiles["0.95"].BucketStart)
	})

	t.Run("datapoint service.name takes precedence over descriptor service", func(t *testing.T) {
		handler := setupHandlerWithData(t)
		md := pmetric.NewMetrics()
		rm := md.ResourceMetrics().AppendEmpty()
		rm.Resource().Attributes().PutStr("service.name", "gateway")
		m := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
		m.SetName("upstream.calls")
		sum := m.SetEmptySum()
		sum.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
		sum.SetIsMonotonic(true)
		dp := sum.DataPoints().AppendEmpty()
		dp.SetTimestamp(pcommon.Timestamp(1_700_000_000_000_000_000))
		dp.SetIntValue(7)
		dp.Attributes().PutStr("service.name", "upstream")
		sealed := redactiontest.SealMetrics(t, md)
		require.NoError(t, handler.store.WithConn(func(conn driver.Conn) error {
			_, err := metrics.IngestReport(ctx, conn, sealed)
			return err
		}))

		res, err := handler.Handle(ctx, createRequest("getCrossServiceMetricAggregate", map[string]any{
			"name":          "upstream.calls",
			"groupBy":       []string{"service"},
			"targetBuckets": 1,
		}))
		require.NoError(t, err)
		var parsed crossServiceMetricAggregateResponse
		require.NoError(t, json.Unmarshal(res.(json.RawMessage), &parsed))
		require.Len(t, parsed.Groups, 1)
		assert.Equal(t, "upstream", parsed.Groups[0].Values["service"])
	})

	t.Run("DeltaCounterStaggeredServicesSingleSummaryBucket", func(t *testing.T) {
		handler := setupHandler(t)
		md := pmetric.NewMetrics()
		addDelta := func(svc, route string, ts pcommon.Timestamp, val float64) {
			rm := md.ResourceMetrics().AppendEmpty()
			rm.Resource().Attributes().PutStr("service.name", svc)
			m := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
			m.SetName("http.requests.delta")
			m.SetUnit("1")
			sum := m.SetEmptySum()
			sum.SetAggregationTemporality(pmetric.AggregationTemporalityDelta)
			sum.SetIsMonotonic(true)
			dp := sum.DataPoints().AppendEmpty()
			dp.SetTimestamp(ts)
			dp.SetDoubleValue(val)
			dp.Attributes().PutStr("route", route)
		}
		const (
			tA1 = pcommon.Timestamp(1_700_000_000_000_000_000)
			tA2 = pcommon.Timestamp(1_700_000_100_000_000_000 - 1)
			tB1 = pcommon.Timestamp(1_700_000_005_000_000_000)
			tB2 = pcommon.Timestamp(1_700_000_105_000_000_000 - 1)
			tC1 = pcommon.Timestamp(1_700_000_020_000_000_000)
		)
		// Decreasing interval counts (10 < 50, 20 < 30) on staggered service min_ts,
		// plus svc-c with a single Delta datapoint sharing the 105s fleet window [tA1, tB2].
		addDelta("svc-a", "/checkout", tA1, 50)
		addDelta("svc-a", "/checkout", tA2, 10)
		addDelta("svc-b", "/checkout", tB1, 30)
		addDelta("svc-b", "/checkout", tB2, 20)
		addDelta("svc-c", "/checkout", tC1, 47.5)

		sealed := redactiontest.SealMetrics(t, md)
		require.NoError(t, handler.store.WithConn(func(conn driver.Conn) error {
			_, err := metrics.IngestReport(ctx, conn, sealed)
			return err
		}))

		bySvcRes, err := handler.Handle(ctx, createRequest("getCrossServiceMetricAggregate", map[string]any{
			"name":          "http.requests.delta",
			"groupBy":       []string{"service"},
			"targetBuckets": 1,
		}))
		require.NoError(t, err)
		var bySvc crossServiceMetricAggregateResponse
		require.NoError(t, json.Unmarshal(bySvcRes.(json.RawMessage), &bySvc))
		require.Len(t, bySvc.Groups, 3)
		wantStart := strconv.FormatUint(uint64(tA1), 10)
		wantRatesBySvc := map[string]float64{
			"svc-a": 60.0 / 105.0,
			"svc-b": 50.0 / 105.0,
			"svc-c": 47.5 / 105.0,
		}
		for _, g := range bySvc.Groups {
			require.Len(t, g.ScalarBuckets, 1)
			assert.Equal(t, wantStart, g.ScalarBuckets[0].BucketStart)
			assert.False(t, g.ScalarBuckets[0].HasReset)
			require.NotNil(t, g.ScalarBuckets[0].Rate)
			assert.InDelta(t, wantRatesBySvc[g.Values["service"]], *g.ScalarBuckets[0].Rate, 1e-6)
		}
		require.Len(t, bySvc.Totals, 1, "staggered service min_ts must merge into a single 1-bucket fleet total")
		assert.Equal(t, wantStart, bySvc.Totals[0].BucketStart)
		assert.False(t, bySvc.Totals[0].HasReset)
		require.NotNil(t, bySvc.Totals[0].Increase)
		assert.InDelta(t, 157.5, *bySvc.Totals[0].Increase, 1e-9)
		require.NotNil(t, bySvc.Totals[0].Rate)
		assert.InDelta(t, 1.5, *bySvc.Totals[0].Rate, 1e-6)

		byRouteRes, err := handler.Handle(ctx, createRequest("getCrossServiceMetricAggregate", map[string]any{
			"name":          "http.requests.delta",
			"groupBy":       []string{"route"},
			"targetBuckets": 1,
		}))
		require.NoError(t, err)
		var byRoute crossServiceMetricAggregateResponse
		require.NoError(t, json.Unmarshal(byRouteRes.(json.RawMessage), &byRoute))
		require.Len(t, byRoute.Groups, 1)
		require.Len(t, byRoute.Groups[0].ScalarBuckets, 1, "cross-service group must merge staggered 1-bucket descriptors into 1 row")
		assert.Equal(t, wantStart, byRoute.Groups[0].ScalarBuckets[0].BucketStart)
		require.NotNil(t, byRoute.Groups[0].ScalarBuckets[0].Increase)
		assert.InDelta(t, 157.5, *byRoute.Groups[0].ScalarBuckets[0].Increase, 1e-9)
		require.NotNil(t, byRoute.Groups[0].ScalarBuckets[0].Rate)
		assert.InDelta(t, 1.5, *byRoute.Groups[0].ScalarBuckets[0].Rate, 1e-6)
	})

	t.Run("SinglePointFleetDeltaCounterEmitsNullRate", func(t *testing.T) {
		handler := setupHandler(t)
		md := pmetric.NewMetrics()
		const t1 = pcommon.Timestamp(1_700_000_000_000_000_000)
		for _, item := range []struct {
			svc string
			val float64
		}{
			{"svc-a", 10},
			{"svc-b", 25},
		} {
			rm := md.ResourceMetrics().AppendEmpty()
			rm.Resource().Attributes().PutStr("service.name", item.svc)
			m := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
			m.SetName("instant.delta.events")
			sum := m.SetEmptySum()
			sum.SetAggregationTemporality(pmetric.AggregationTemporalityDelta)
			sum.SetIsMonotonic(true)
			dp := sum.DataPoints().AppendEmpty()
			dp.SetTimestamp(t1)
			dp.SetDoubleValue(item.val)
		}
		sealed := redactiontest.SealMetrics(t, md)
		require.NoError(t, handler.store.WithConn(func(conn driver.Conn) error {
			_, err := metrics.IngestReport(ctx, conn, sealed)
			return err
		}))

		res, err := handler.Handle(ctx, createRequest("getCrossServiceMetricAggregate", map[string]any{
			"name":          "instant.delta.events",
			"groupBy":       []string{"service"},
			"targetBuckets": 1,
		}))
		require.NoError(t, err)
		var parsed crossServiceMetricAggregateResponse
		require.NoError(t, json.Unmarshal(res.(json.RawMessage), &parsed))
		require.Len(t, parsed.Totals, 1)
		require.NotNil(t, parsed.Totals[0].Increase)
		assert.InDelta(t, 35.0, *parsed.Totals[0].Increase, 1e-9)
		assert.Nil(t, parsed.Totals[0].Rate, "zero-span fleet of single-timestamp delta points must emit null rate")
	})
}

func TestMinBucketStartStringAndSortBucketKeys(t *testing.T) {
	assert.Equal(t, "-5000000000", minBucketStartString([]string{"1700000000000000000", "0", "-5000000000", "-1"}))
	assert.Equal(t, "0", minBucketStartString([]string{"100", "0", "50"}))
	assert.Equal(t, "10", minBucketStartString([]string{"", "  ", "10", "20"}))

	keys := []string{"18446744073709551615", "0", "-1", "100", "-5000000000"}
	sortBucketKeys(keys)
	assert.Equal(t, []string{"-5000000000", "-1", "0", "100", "18446744073709551615"}, keys)
}
