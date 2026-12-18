package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type errStubDataSource struct {
	stubDataSource
	rpcErr map[string]error
}

func (e *errStubDataSource) CallRPC(ctx context.Context, method string, params any) (json.RawMessage, error) {
	key := stubKey(method, params)
	if err, ok := e.rpcErr[key]; ok {
		return nil, err
	}
	return e.stubDataSource.CallRPC(ctx, method, params)
}

func textFromCallResult(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	require.NotEmpty(t, res.Content)
	tc, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok, "expected TextContent, got %T", res.Content[0])
	return tc.Text
}

type stubDataSource struct {
	arrow map[string][]byte
	rpc   map[string]json.RawMessage
}

func (s *stubDataSource) ReadArrow(_ context.Context, method string, params any) ([]byte, int64, error) {
	key := stubKey(method, params)
	data, ok := s.arrow[key]
	if !ok {
		return nil, 0, ErrNotFound
	}
	return data, 1, nil
}

func (s *stubDataSource) CallRPC(_ context.Context, method string, params any) (json.RawMessage, error) {
	key := stubKey(method, params)
	raw, ok := s.rpc[key]
	if !ok {
		return nil, ErrNotFound
	}
	return raw, nil
}

func stubKey(method string, params any) string {
	raw, _ := json.Marshal(params)
	return method + ":" + string(raw)
}

func TestDecodeAndValidateSpecKitchenSink(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "kitchen_sink_spec.json"))
	require.NoError(t, err)

	spec, err := DecodeAndValidateSpec(raw)
	require.NoError(t, err)
	assert.Equal(t, 1, spec.Version)
	assert.Equal(t, ModeTabs, spec.Mode)
	require.Len(t, spec.Blocks, 4)
	assert.Equal(t, KindTraceWaterfall, spec.Blocks[0].Kind)
	assert.Equal(t, KindTraceWaterfall, spec.Blocks[1].Kind)
	assert.Equal(t, "0000000000000001", spec.Blocks[1].TraceOverlay.FocusSpanID)
	assert.Equal(t, []string{"0000000000000002"}, spec.Blocks[1].TraceOverlay.HighlightSpanIDs)
	assert.Equal(t, []string{"error.type", "server.address"}, spec.Blocks[1].TraceOverlay.Fields)
	assert.Equal(t, KindMetricChart, spec.Blocks[2].Kind)
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", spec.Blocks[2].MetricRef.MetricRef)
	assert.Equal(t, MetricViewHeatmap, spec.Blocks[2].MetricOverlay.View)
}

func TestDecodeAndValidateSpecRecoveryHints(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantHint string
	}{
		{
			name:     "unknown top-level key rejected",
			input:    `{"version":1,"title":"Test","padding":"12px","blocks":[]}`,
			wantHint: `Allowed block kinds: "trace_waterfall"`,
		},
		{
			name:     "unsupported version",
			input:    `{"version":2,"title":"Test","blocks":[]}`,
			wantHint: `set "version": 1`,
		},
		{
			name:     "invalid mode",
			input:    `{"version":1,"title":"Test","mode":"grid","blocks":[]}`,
			wantHint: `use "stack" or "tabs"`,
		},
		{
			name:     "unsupported block kind",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"pie_chart","ref":{}}]}`,
			wantHint: `allowed kinds: "trace_waterfall"`,
		},
		{
			name:     "unknown ref key on trace_waterfall",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"trace_waterfall","ref":{"traceId":"00000000000000000000000000000001","color":"#ff0"}}]}`,
			wantHint: `trace_waterfall expects ref:`,
		},
		{
			name:     "invalid traceId length",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"trace_waterfall","ref":{"traceId":"abc"}}]}`,
			wantHint: `trace_waterfall expects ref:`,
		},
		{
			name:     "invalid spanId in overlay",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"trace_waterfall","ref":{"traceId":"00000000000000000000000000000001"},"overlay":{"highlightSpanIds":["bad"]}}]}`,
			wantHint: `trace_waterfall expects ref:`,
		},
		{
			name:     "invalid tone",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"trace_waterfall","tone":"hotpink","ref":{"traceId":"00000000000000000000000000000001"}}]}`,
			wantHint: `allowed tones:`,
		},
		{
			name:     "too many overlay fields",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"trace_waterfall","ref":{"traceId":"00000000000000000000000000000001"},"overlay":{"fields":["a","b","c","d","e","f","g"]}}]}`,
			wantHint: `at most 6 span or attribute keys`,
		},
		{
			name:     "empty overlay field",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"trace_waterfall","ref":{"traceId":"00000000000000000000000000000001"},"overlay":{"fields":["error.type","  "]}}]}`,
			wantHint: `trace_waterfall expects ref:`,
		},
		{
			name:     "invalid metricRef UUID",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"metric_chart","ref":{"metricRef":"not-a-uuid"}}]}`,
			wantHint: `otel-desktop-viewer metrics --all-time`,
		},
		{
			name:     "metric endTime before startTime",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"metric_chart","ref":{"metricRef":"11111111-2222-3333-4444-555555555555","startTime":"2026-10-02T09:00:00Z","endTime":"2026-10-02T08:00:00Z"}}]}`,
			wantHint: `metric_chart expects ref:`,
		},
		{
			name:     "too many metric seriesRefs",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"metric_chart","ref":{"metricRef":"11111111-2222-3333-4444-555555555555","seriesRefs":["00000000-0000-0000-0000-000000000001","00000000-0000-0000-0000-000000000002","00000000-0000-0000-0000-000000000003","00000000-0000-0000-0000-000000000004","00000000-0000-0000-0000-000000000005","00000000-0000-0000-0000-000000000006","00000000-0000-0000-0000-000000000007","00000000-0000-0000-0000-000000000008","00000000-0000-0000-0000-000000000009","00000000-0000-0000-0000-000000000010","00000000-0000-0000-0000-000000000011"]}}]}`,
			wantHint: `metric_chart expects ref:`,
		},
		{
			name:     "invalid metric overlay view",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"metric_chart","ref":{"metricRef":"11111111-2222-3333-4444-555555555555"},"overlay":{"view":"pie"}}]}`,
			wantHint: `allowed views: "values", "rate", "heatmap", "histogram"`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := DecodeAndValidateSpec(json.RawMessage(tc.input))
			require.Error(t, err)
			var verr *ValidationError
			require.True(t, errors.As(err, &verr))
			assert.Contains(t, verr.Error(), tc.wantHint)
		})
	}
}

func TestResolveKitchenSinkAndFallbackText(t *testing.T) {
	trace1 := "00000000000000000000000000000001"
	trace2 := "00000000000000000000000000000002"
	metricRef := "11111111-2222-3333-4444-555555555555"
	series1 := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeee1"
	ds := &stubDataSource{
		arrow: map[string][]byte{
			stubKey("getTraceView", []any{trace1}):         []byte("fake-arrow-trace-1"),
			stubKey("getTraceView", []any{trace2}):         []byte("fake-arrow-trace-2"),
			stubKey("getTraceLogSummaries", []any{trace2}): []byte("fake-arrow-logs-2"),
			stubKey("getMetricView", map[string]any{
				"metricRef":            metricRef,
				"startTime":            nil,
				"endTime":              nil,
				"targetBuckets":        heatmapBucketTarget,
				"quantiles":            defaultHistogramQuantiles,
				"tzOffsetNs":           int64(0),
				"viewBuckets":          scalarViewBuckets,
				"sparklineBuckets":     int64(0),
				"datapointSeriesRefs":  []string{series1},
				"datapointSeriesLimit": int64(1),
			}): []byte("fake-arrow-metric-view"),
			stubKey("getMetricAggregateView", map[string]any{
				"metricRef":          metricRef,
				"startTime":          nil,
				"endTime":            nil,
				"targetBuckets":      heatmapBucketTarget,
				"seriesRefs":         []string{series1},
				"quantiles":          defaultHistogramQuantiles,
				"tzOffsetNs":         int64(0),
				"viewBuckets":        scalarViewBuckets,
				"selectedSeriesRefs": []string{},
			}): []byte("fake-arrow-metric-agg"),
			stubKey("getMetricAggregateView", map[string]any{
				"metricRef":     metricRef,
				"startTime":     nil,
				"endTime":       nil,
				"targetBuckets": int64(1),
				"seriesRefs":    []string{series1},
				"quantiles":     defaultHistogramQuantiles,
				"tzOffsetNs":    int64(0),
				"viewBuckets":   int64(0),
			}): []byte("fake-arrow-metric-summary"),
		},
		rpc: map[string]json.RawMessage{
			stubKey("getTraceOverview", []any{trace1}): json.RawMessage(`{
				"trace": {"traceId":"` + trace1 + `","spanCount":3,"logCount":0,"startTime":"1000","durationNs":"200000000"}
			}`),
			stubKey("getTraceOverview", []any{trace2}): json.RawMessage(`{
				"trace": {"traceId":"` + trace2 + `","spanCount":5,"logCount":2,"startTime":"2000","durationNs":"800000000"}
			}`),
			stubKey("getMetric", []any{metricRef}): json.RawMessage(`{
				"metricRef":"` + metricRef + `",
				"name":"http.server.request.duration",
				"unit":"ms",
				"metricType":"Histogram",
				"aggregationTemporalityCode":1,
				"resource":{"attributes":{"service.name":"checkout"}},
				"series":[{"seriesRef":"` + series1 + `","datapointCount":42}]
			}`),
		},
	}

	raw, err := os.ReadFile(filepath.Join("testdata", "kitchen_sink_spec.json"))
	require.NoError(t, err)
	spec, err := DecodeAndValidateSpec(raw)
	require.NoError(t, err)

	resolved := NewResolver(ds, nil, defaultMaxInlineBytes).Resolve(context.Background(), spec)
	require.Len(t, resolved.Blocks, 4)

	// Block 1: baseline trace_waterfall
	b1 := resolved.Blocks[0]
	assert.Equal(t, StatusOK, b1.Status)
	require.NotNil(t, b1.TraceWaterfall)
	assert.Equal(t, EncodingArrowBase64, b1.TraceWaterfall.Encoding)
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("fake-arrow-trace-1")), b1.TraceWaterfall.TraceFrame)

	// Block 2: slow trace_waterfall with logs and highlights
	b2 := resolved.Blocks[1]
	assert.Equal(t, StatusOK, b2.Status)
	require.NotNil(t, b2.TraceWaterfall)
	assert.Equal(t, EncodingArrowBase64, b2.TraceWaterfall.Encoding)
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("fake-arrow-trace-2")), b2.TraceWaterfall.TraceFrame)
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("fake-arrow-logs-2")), b2.TraceWaterfall.LogsFrame)

	// Block 3: histogram metric_chart with bucketed and whole-window aggregates
	b3 := resolved.Blocks[2]
	assert.Equal(t, StatusOK, b3.Status)
	require.NotNil(t, b3.MetricChart)
	assert.Equal(t, EncodingArrowBase64, b3.MetricChart.Encoding)
	assert.Equal(t, "http.server.request.duration", b3.MetricChart.Name)
	assert.Equal(t, "checkout", b3.MetricChart.ServiceName)
	assert.Equal(t, "Delta", b3.MetricChart.AggregationTemporality)
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("fake-arrow-metric-view")), b3.MetricChart.MetricFrame)
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("fake-arrow-metric-agg")), b3.MetricChart.AggregateFrame)
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("fake-arrow-metric-summary")), b3.MetricChart.AggregateSummaryFrame)

	// Block 4: missing trace degrades cleanly to empty
	b4 := resolved.Blocks[3]
	assert.Equal(t, StatusEmpty, b4.Status)
	assert.Contains(t, b4.Notice, "not found")

	fallback := FormatFallbackText(resolved)
	assert.Contains(t, fallback, "Checkout latency regression (tabs, 4 blocks)")
	assert.Contains(t, fallback, "3 spans, 200 ms")
	assert.Contains(t, fallback, "5 spans, 800 ms, 2 logs, 1 highlighted")
	assert.Contains(t, fallback, "http.server.request.duration (Histogram, Delta, ms), checkout, 1 series, 42 datapoints, view: heatmap")
	assert.Contains(t, fallback, "empty:")
}

func TestServerSpillCacheAndFetchArrowFrame(t *testing.T) {
	traceID := "00000000000000000000000000000002"
	payload := []byte("0123456789abcdefghijklmnopqrstuvwxyz-arrow-payload")
	smallSpan := []byte("small-span")
	ds := &stubDataSource{
		arrow: map[string][]byte{
			stubKey("getTraceView", []any{traceID}):                                              payload,
			stubKey("getSpan", map[string]any{"traceId": traceID, "spanId": "0000000000000001"}): smallSpan,
			stubKey("getSpan", map[string]any{"traceId": traceID, "spanId": "0000000000000002"}): payload,
		},
		rpc: map[string]json.RawMessage{
			stubKey("getTraceOverview", []any{traceID}): json.RawMessage(`{"trace":{"traceId":"` + traceID + `","spanCount":1,"logCount":0,"durationNs":"1000000"}}`),
		},
	}

	ctx := context.Background()
	srv := NewServer(ds, WithMaxInlineBytes(16))
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer clientSession.Close()

	res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: ToolIllustrate,
		Arguments: map[string]any{
			"version": 1,
			"title":   "Spill test",
			"blocks": []any{
				map[string]any{
					"kind": "trace_waterfall",
					"ref":  map[string]any{"traceId": traceID},
				},
			},
		},
	})
	require.NoError(t, err)
	assert.False(t, res.IsError)

	rawSC, err := json.Marshal(res.StructuredContent)
	require.NoError(t, err)
	var resolved ResolvedIllustration
	require.NoError(t, json.Unmarshal(rawSC, &resolved))
	require.Len(t, resolved.Blocks, 1)
	require.NotNil(t, resolved.Blocks[0].TraceWaterfall)
	assert.Equal(t, EncodingArrowHandle, resolved.Blocks[0].TraceWaterfall.Encoding)
	handleID := resolved.Blocks[0].TraceWaterfall.TraceHandleID
	require.NotEmpty(t, handleID)

	fetchRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolFetchArrowFrame,
		Arguments: map[string]any{"handleId": handleID},
	})
	require.NoError(t, err)
	assert.False(t, fetchRes.IsError)
	fetchMap, ok := fetchRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, base64.StdEncoding.EncodeToString(payload), fetchMap["frame"])

	inspectRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectSpan,
		Arguments: map[string]any{"traceId": traceID, "spanId": "0000000000000001"},
	})
	require.NoError(t, err)
	assert.False(t, inspectRes.IsError)
	inspectMap, ok := inspectRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(EncodingArrowBase64), inspectMap["encoding"])
	assert.Equal(t, base64.StdEncoding.EncodeToString(smallSpan), inspectMap["spanFrame"])

	spilledInspectRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectSpan,
		Arguments: map[string]any{"traceId": traceID, "spanId": "0000000000000002"},
	})
	require.NoError(t, err)
	assert.False(t, spilledInspectRes.IsError)
	spilledMap, ok := spilledInspectRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(EncodingArrowHandle), spilledMap["encoding"])
	spanHandleID, ok := spilledMap["spanHandleId"].(string)
	require.True(t, ok)
	require.NotEmpty(t, spanHandleID)

	fetchSpanRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolFetchArrowFrame,
		Arguments: map[string]any{"handleId": spanHandleID},
	})
	require.NoError(t, err)
	assert.False(t, fetchSpanRes.IsError)
	fetchSpanMap, ok := fetchSpanRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, base64.StdEncoding.EncodeToString(payload), fetchSpanMap["frame"])
}

func TestResolveScalarMetricChartWithSpillAndBounds(t *testing.T) {
	metricRef := "22222222-3333-4444-5555-666666666666"
	series1 := "bbbbbbbb-0000-0000-0000-000000000001"
	series2 := "bbbbbbbb-0000-0000-0000-000000000002"
	metricPayload := []byte("scalar-metric-arrow-bytes-exceeding-inline-budget")
	aggPayload := []byte("scalar-aggregate-arrow-bytes")

	ds := &stubDataSource{
		arrow: map[string][]byte{
			stubKey("getMetricView", map[string]any{
				"metricRef":            metricRef,
				"startTime":            "1700000000000000000",
				"endTime":              "1700000600000000000",
				"targetBuckets":        metricBucketTarget,
				"tzOffsetNs":           int64(0),
				"viewBuckets":          scalarViewBuckets,
				"sparklineBuckets":     int64(0),
				"datapointSeriesRefs":  []string{series1, series2},
				"datapointSeriesLimit": int64(2),
			}): metricPayload,
			stubKey("getMetricAggregateView", map[string]any{
				"metricRef":          metricRef,
				"startTime":          "1700000000000000000",
				"endTime":            "1700000600000000000",
				"targetBuckets":      heatmapBucketTarget,
				"seriesRefs":         []string{series1, series2},
				"quantiles":          defaultHistogramQuantiles,
				"tzOffsetNs":         int64(0),
				"viewBuckets":        scalarViewBuckets,
				"selectedSeriesRefs": []string{},
			}): aggPayload,
		},
		rpc: map[string]json.RawMessage{
			stubKey("getMetric", []any{metricRef}): json.RawMessage(`{
				"metricRef":"` + metricRef + `",
				"name":"http.server.requests",
				"unit":"{request}",
				"metricType":"Sum",
				"aggregationTemporalityCode":2,
				"isMonotonic":true,
				"resource":{"attributes":{"service.name":"api-gateway"}},
				"series":[
					{"seriesRef":"` + series1 + `","datapointCount":10},
					{"seriesRef":"` + series2 + `","datapointCount":15}
				]
			}`),
		},
	}

	rawSpec := json.RawMessage(`{
		"version": 1,
		"title": "Request rate",
		"blocks": [{
			"kind": "metric_chart",
			"ref": {
				"metricRef": "22222222333344445555666666666666",
				"startTime": "1700000000000000000",
				"endTime": "1700000600000000000"
			},
			"overlay": {"view": "rate"}
		}]
	}`)
	spec, err := DecodeAndValidateSpec(rawSpec)
	require.NoError(t, err)
	assert.Equal(t, metricRef, spec.Blocks[0].MetricRef.MetricRef)

	cache := newArrowCache(defaultMaxCacheItems, defaultMaxCacheBytes)
	resolved := NewResolver(ds, cache, 16).Resolve(context.Background(), spec)
	require.Len(t, resolved.Blocks, 1)
	b := resolved.Blocks[0]
	assert.Equal(t, StatusOK, b.Status)
	require.NotNil(t, b.MetricChart)
	assert.Equal(t, EncodingArrowHandle, b.MetricChart.Encoding)
	assert.NotEmpty(t, b.MetricChart.MetricHandleID)
	assert.NotEmpty(t, b.MetricChart.AggregateHandleID)
	assert.Empty(t, b.MetricChart.AggregateSummaryHandleID)

	gotMetric, ok := cache.Get(b.MetricChart.MetricHandleID)
	require.True(t, ok)
	assert.Equal(t, metricPayload, gotMetric)
	gotAgg, ok := cache.Get(b.MetricChart.AggregateHandleID)
	require.True(t, ok)
	assert.Equal(t, aggPayload, gotAgg)
}

func TestListToolsVisibilityAndMetadata(t *testing.T) {
	ctx := context.Background()
	srv := NewServer(&stubDataSource{})
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer clientSession.Close()

	toolsRes, err := clientSession.ListTools(ctx, nil)
	require.NoError(t, err)
	var modelVisible []string
	byName := make(map[string]*mcp.Tool, len(toolsRes.Tools))
	for _, tool := range toolsRes.Tools {
		byName[tool.Name] = tool
		uiMeta, hasUI := tool.Meta["ui"].(map[string]any)
		if hasUI {
			if vis, ok := uiMeta["visibility"].([]any); ok && len(vis) == 1 && vis[0] == "app" {
				continue
			}
		}
		modelVisible = append(modelVisible, tool.Name)
	}
	assert.ElementsMatch(t, []string{ToolDiscover, ToolQuery, ToolIllustrate}, modelVisible)

	require.NotNil(t, byName[ToolDiscover])
	assert.Nil(t, byName[ToolDiscover].Meta["ui"])
	require.NotNil(t, byName[ToolQuery])
	assert.Nil(t, byName[ToolQuery].Meta["ui"])
	require.NotNil(t, byName[ToolIllustrate])
	assert.NotNil(t, byName[ToolIllustrate].Meta["ui"])
}

func TestDiscoverTelemetryAllSectionsAndFilters(t *testing.T) {
	statsJSON := json.RawMessage(`{
		"storage": {"sizeBytes": 4096, "maxSizeBytes": 0},
		"traces": {"traceCount": 2, "spanCount": 5, "serviceCount": 2, "errorCount": 1, "lastReceived": "1700000000000000000"},
		"logs": {"logCount": 10, "errorCount": 2, "lastReceived": "1700000001000000000"},
		"metrics": {"metricCount": 2, "dataPointCount": 18, "lastReceived": "1700000002000000000"},
		"evals": {"runCount": 1, "caseCount": 20, "resultCount": 20, "errorCount": 1, "lastReceived": "1700000003000000000"},
		"rejections": [{"signal": "traces", "kind": "invalid_span", "occurrences": 3}]
	}`)
	tracesJSON := json.RawMessage(`[
		{"traceId": "00000000000000000000000000000001", "hasRootSpan": true, "rootSpan": {"serviceName": "checkout", "name": "POST /checkout"}, "startTime": "1700000000000000000", "durationNs": "250000000", "spanCount": 3, "errorCount": 1},
		{"traceId": "00000000000000000000000000000002", "hasRootSpan": true, "rootSpan": {"serviceName": "billing", "name": "POST /charge"}, "startTime": "1700000000000000000", "durationNs": "45000000", "spanCount": 1, "errorCount": 0}
	]`)
	metricsJSON := json.RawMessage(`[
		{"metricRef": "11111111-2222-3333-4444-555555555555", "name": "http.server.requests", "unit": "{request}", "metricType": "Sum", "aggregationTemporality": "Cumulative", "serviceName": "checkout", "seriesCount": 2, "dataPointCount": 12},
		{"metricRef": "66666666-7777-8888-9999-000000000000", "name": "billing.charges", "unit": "{charge}", "metricType": "Sum", "aggregationTemporality": "Delta", "serviceName": "billing", "seriesCount": 1, "dataPointCount": 6}
	]`)
	evalsJSON := json.RawMessage(`[
		{"id": "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", "evaluation": "orca-bench", "name": "baseline", "model": "claude-sonnet", "caseCount": 20, "passRate": 0.85}
	]`)

	ds := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("getStats", []any{}): statsJSON,
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10}):                                       tracesJSON,
			stubKey("searchMetricSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10}):                                      metricsJSON,
			stubKey("searchEvalRunSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10}):                                     evalsJSON,
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": minServiceFetchLimit}):                     tracesJSON,
			stubKey("searchMetricSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": minServiceFetchLimit}):                    metricsJSON,
			stubKey("searchEvalRunSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 5}):                                      evalsJSON,
			stubKey("searchTraceSummaries", map[string]any{"startTime": "1700000000000000000", "endTime": "1700000600000000000", "limit": 10}):   tracesJSON,
			stubKey("searchMetricSummaries", map[string]any{"startTime": "1700000000000000000", "endTime": "1700000600000000000", "limit": 10}):  metricsJSON,
			stubKey("searchEvalRunSummaries", map[string]any{"startTime": "1700000000000000000", "endTime": "1700000600000000000", "limit": 10}): evalsJSON,
		},
	}

	ctx := context.Background()
	srv := NewServer(ds)
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer clientSession.Close()

	// Default empty arguments return all sections.
	res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolDiscover,
		Arguments: map[string]any{},
	})
	require.NoError(t, err)
	assert.False(t, res.IsError)
	text := textFromCallResult(t, res)
	assert.Contains(t, text, "2 traces, 5 spans, 1 errors (2 services)")
	assert.Contains(t, text, "10 logs, 2 errors")
	assert.Contains(t, text, "2 metrics, 18 datapoints")
	assert.Contains(t, text, "1 runs, 20 cases, 1 errors")
	assert.Contains(t, text, "traces/invalid_span (3)")
	assert.Contains(t, text, "00000000000000000000000000000001 | checkout | POST /checkout | 250 ms, 3 spans, 1 error")
	assert.Contains(t, text, "00000000000000000000000000000002 | billing | POST /charge | 45.0 ms, 1 span, 0 errors")
	assert.Contains(t, text, "11111111-2222-3333-4444-555555555555 | http.server.requests (Sum, Cumulative, {request}) | checkout | 2 series, 12 datapoints")
	assert.Contains(t, text, "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee | orca-bench | baseline (claude-sonnet) | 20 cases, 85.0% pass")
	assert.Contains(t, text, discoverNextLine)

	// Case-insensitive serviceName filtering keeps only matching traces and metrics.
	filteredRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolDiscover,
		Arguments: map[string]any{"serviceName": "CHECKOUT", "limit": 5},
	})
	require.NoError(t, err)
	assert.False(t, filteredRes.IsError)
	filteredText := textFromCallResult(t, filteredRes)
	assert.Contains(t, filteredText, "Recent traces (service: CHECKOUT):")
	assert.Contains(t, filteredText, "00000000000000000000000000000001")
	assert.NotContains(t, filteredText, "00000000000000000000000000000002")
	assert.Contains(t, filteredText, "Metrics (service: CHECKOUT):")
	assert.Contains(t, filteredText, "http.server.requests")
	assert.NotContains(t, filteredText, "billing.charges")

	// Valid nanosecond bounds forward normalized strings.
	windowRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: ToolDiscover,
		Arguments: map[string]any{
			"startTime": "2023-11-14T22:13:20Z",
			"endTime":   "2023-11-14T22:23:20Z",
		},
	})
	require.NoError(t, err)
	assert.False(t, windowRes.IsError)
	assert.Contains(t, textFromCallResult(t, windowRes), "POST /checkout")

	// Invalid startTime, endTime, and inverted bounds return crisp errors.
	badCases := []struct {
		name string
		args map[string]any
		want string
	}{
		{name: "bad startTime", args: map[string]any{"startTime": "not-a-time"}, want: "startTime:"},
		{name: "bad endTime", args: map[string]any{"endTime": "yesterday"}, want: "endTime:"},
		{name: "start after end", args: map[string]any{"startTime": "2026-10-02T09:00:00Z", "endTime": "2026-10-02T08:00:00Z"}, want: "endTime must be greater than or equal to startTime"},
		{name: "limit too low", args: map[string]any{"limit": 0}, want: "limit must be between 1 and 50"},
		{name: "limit too high", args: map[string]any{"limit": 51}, want: "limit must be between 1 and 50"},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			res := handleDiscoverTelemetry(ctx, ds, mustJSON(t, tc.args))
			assert.True(t, res.IsError)
			assert.Contains(t, textFromCallResult(t, res), tc.want)
		})
	}
}

func TestQueryTelemetryFormattingBoundsAndHints(t *testing.T) {
	ctx := context.Background()
	ds := &errStubDataSource{
		stubDataSource: stubDataSource{
			rpc: map[string]json.RawMessage{
				stubKey("query", map[string]any{"sql": "select service_name, count(*) as n from spans group by 1", "limit": uint64(25)}): json.RawMessage(`{
					"columns": [{"name": "service_name", "type": "VARCHAR"}, {"name": "n", "type": "BIGINT"}],
					"rows": [["checkout\nweb", 12], ["api", 3]],
					"truncated": true
				}`),
				stubKey("query", map[string]any{"sql": "select trace_id from spans where 1 = 0", "limit": uint64(10)}): json.RawMessage(`{
					"columns": [{"name": "trace_id", "type": "VARCHAR"}],
					"rows": [],
					"truncated": false
				}`),
			},
		},
		rpcErr: map[string]error{
			stubKey("query", map[string]any{"sql": "select attributes->>'http.method' from spans", "limit": uint64(25)}):                   errors.New("Binder Error: Cannot cast VARIANT to VARCHAR"),
			stubKey("query", map[string]any{"sql": "select * from spans where start_time >= '2026-10-02T08:00:00Z'", "limit": uint64(25)}): errors.New("Conversion Error: Could not convert string '2026-10-02T08:00:00Z' to UINT64"),
			stubKey("query", map[string]any{"sql": "select 1; select 2", "limit": uint64(25)}):                                             errors.New("Parser Error: Cannot execute multiple statements"),
			stubKey("query", map[string]any{"sql": "select * from nope", "limit": uint64(25)}):                                             errors.New("Catalog Error: Table with name nope does not exist!"),
		},
	}

	// Aligned columns, control-character escaping, and truncation notice.
	res := handleQueryTelemetry(ctx, ds, mustJSON(t, map[string]any{
		"sql": "select service_name, count(*) as n from spans group by 1",
	}))
	assert.False(t, res.IsError)
	text := textFromCallResult(t, res)
	assert.Contains(t, text, "service_name   n ")
	assert.Contains(t, text, "checkout\\nweb  12")
	assert.Contains(t, text, "api            3 ")
	assert.Contains(t, text, "[2 rows shown. Pass a higher limit (up to 500) or narrow with WHERE to see more.]")

	// Zero rows render headers plus (0 rows).
	emptyRes := handleQueryTelemetry(ctx, ds, mustJSON(t, map[string]any{
		"sql":   "select trace_id from spans where 1 = 0",
		"limit": 10,
	}))
	assert.False(t, emptyRes.IsError)
	emptyText := textFromCallResult(t, emptyRes)
	assert.Contains(t, emptyText, "trace_id")
	assert.Contains(t, emptyText, "--------")
	assert.Contains(t, emptyText, "(0 rows)")

	// Validation bounds on sql and limit.
	for _, tc := range []struct {
		name string
		args map[string]any
		want string
	}{
		{name: "blank sql", args: map[string]any{"sql": "   "}, want: "sql must be a non-empty string"},
		{name: "limit zero", args: map[string]any{"sql": "select 1", "limit": 0}, want: "limit must be between 1 and 500"},
		{name: "limit too high", args: map[string]any{"sql": "select 1", "limit": 501}, want: "limit must be between 1 and 500"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			badRes := handleQueryTelemetry(ctx, ds, mustJSON(t, tc.args))
			assert.True(t, badRes.IsError)
			assert.Contains(t, textFromCallResult(t, badRes), tc.want)
		})
	}

	// Targeted DuckDB recovery hints.
	for _, tc := range []struct {
		name string
		sql  string
		want []string
	}{
		{
			name: "VARIANT hint",
			sql:  "select attributes->>'http.method' from spans",
			want: []string{"otel_value_text(attributes['key'])", "otel://guide"},
		},
		{
			name: "timestamp mismatch hint",
			sql:  "select * from spans where start_time >= '2026-10-02T08:00:00Z'",
			want: []string{"epoch_ns(timestamptz", "otel://guide"},
		},
		{
			name: "multiple statements hint",
			sql:  "select 1; select 2",
			want: []string{"one SELECT, SHOW, or DESCRIBE", "otel://guide"},
		},
		{
			name: "missing table hint lists core and eval tables",
			sql:  "select * from nope",
			want: []string{"spans, logs, metrics", "eval_experiments, eval_cases, eval_results, eval_grades, eval_steps", "otel://guide"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errRes := handleQueryTelemetry(ctx, ds, mustJSON(t, map[string]any{"sql": tc.sql}))
			assert.True(t, errRes.IsError)
			errText := textFromCallResult(t, errRes)
			for _, sub := range tc.want {
				assert.Contains(t, errText, sub)
			}
		})
	}
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}
