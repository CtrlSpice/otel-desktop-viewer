package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/CtrlSpice/otel-desktop-viewer/skills"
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
	require.Len(t, spec.Blocks, 7)
	assert.Equal(t, KindTraceWaterfall, spec.Blocks[0].Kind)
	assert.Equal(t, KindTraceWaterfall, spec.Blocks[1].Kind)
	assert.Equal(t, "0000000000000001", spec.Blocks[1].TraceOverlay.FocusSpanID)
	assert.Equal(t, []string{"0000000000000002"}, spec.Blocks[1].TraceOverlay.HighlightSpanIDs)
	assert.Equal(t, []string{"error.type", "server.address"}, spec.Blocks[1].TraceOverlay.Fields)
	assert.Equal(t, KindMetricChart, spec.Blocks[2].Kind)
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", spec.Blocks[2].MetricRef.MetricRef)
	assert.Equal(t, MetricViewHeatmap, spec.Blocks[2].MetricOverlay.View)
	assert.Equal(t, KindEvalPareto, spec.Blocks[4].Kind)
	assert.Equal(t, []string{"orca-bench"}, spec.Blocks[4].EvalParetoRef.Datasets)
	require.NotNil(t, spec.Blocks[4].EvalParetoRef.Limit)
	assert.Equal(t, 50, *spec.Blocks[4].EvalParetoRef.Limit)
	assert.Equal(t, EvalParetoYPassPowK, spec.Blocks[4].EvalParetoOverlay.YMetric)
	assert.Equal(t, EvalParetoXCost, spec.Blocks[4].EvalParetoOverlay.XMetric)
	assert.Equal(t, KindEvalRunTree, spec.Blocks[5].Kind)
	assert.Equal(t, "33333333-3333-3333-3333-333333333331", spec.Blocks[5].EvalRunTreeRef.BaseRunID)
	assert.Equal(t, []string{"33333333-3333-3333-3333-333333333332"}, spec.Blocks[5].EvalRunTreeRef.CompareRunIDs)
	assert.Equal(t, []EvalRunOutcomeFilter{EvalOutcomeRegressed}, spec.Blocks[5].EvalRunTreeOverlay.Outcomes)
	assert.Equal(t, KindEvalStepChart, spec.Blocks[6].Kind)
	assert.Equal(t, "case-shared", spec.Blocks[6].EvalStepChartRef.CaseID)
	assert.Equal(t, EvalStepMetricTokens, spec.Blocks[6].EvalStepChartOverlay.Metric)
	require.NotNil(t, spec.Blocks[6].EvalStepChartOverlay.ActiveStepIndex)
	assert.Equal(t, 0, *spec.Blocks[6].EvalStepChartOverlay.ActiveStepIndex)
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
			wantHint: `discover_telemetry`,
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
		{
			name:     "eval_pareto empty dataset name",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_pareto","ref":{"datasets":["orca-bench","  "]}}]}`,
			wantHint: `eval_pareto expects ref:`,
		},
		{
			name:     "eval_pareto too many datasets",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_pareto","ref":{"datasets":["d1","d2","d3","d4","d5","d6","d7","d8","d9","d10","d11","d12","d13","d14","d15","d16","d17"]}}]}`,
			wantHint: `eval_pareto expects ref:`,
		},
		{
			name:     "eval_pareto inverted time bounds",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_pareto","ref":{"startTime":"2026-10-02T09:00:00Z","endTime":"2026-10-02T08:00:00Z"}}]}`,
			wantHint: `eval_pareto expects ref:`,
		},
		{
			name:     "eval_pareto limit zero",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_pareto","ref":{"limit":0}}]}`,
			wantHint: `eval_pareto expects ref:`,
		},
		{
			name:     "eval_pareto limit above max",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_pareto","ref":{"limit":201}}]}`,
			wantHint: `eval_pareto expects ref:`,
		},
		{
			name:     "eval_pareto invalid runId",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_pareto","ref":{"runIds":["bad-uuid"]}}]}`,
			wantHint: `discover_telemetry`,
		},
		{
			name:     "eval_pareto invalid yMetric",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_pareto","ref":{},"overlay":{"yMetric":"f1"}}]}`,
			wantHint: `allowed yMetric values:`,
		},
		{
			name:     "eval_pareto invalid xMetric",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_pareto","ref":{},"overlay":{"xMetric":"latency"}}]}`,
			wantHint: `allowed xMetric values:`,
		},
		{
			name:     "eval_pareto invalid xScaleMode",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_pareto","ref":{},"overlay":{"xScaleMode":"symlog"}}]}`,
			wantHint: `allowed xScaleMode values:`,
		},
		{
			name:     "eval_pareto invalid highlightRunIds",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_pareto","ref":{},"overlay":{"highlightRunIds":["nope"]}}]}`,
			wantHint: `discover_telemetry`,
		},
		{
			name:     "eval_pareto invalid baseRunId",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_pareto","ref":{},"overlay":{"baseRunId":"nope"}}]}`,
			wantHint: `discover_telemetry`,
		},
		{
			name:     "eval_run_tree invalid baseRunId",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_run_tree","ref":{"baseRunId":"nope"}}]}`,
			wantHint: `discover_telemetry`,
		},
		{
			name:     "eval_run_tree invalid compareRunId",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_run_tree","ref":{"baseRunId":"33333333-3333-3333-3333-333333333331","compareRunIds":["nope"]}}]}`,
			wantHint: `discover_telemetry`,
		},
		{
			name:     "eval_run_tree invalid outcome",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_run_tree","ref":{"baseRunId":"33333333-3333-3333-3333-333333333331"},"overlay":{"outcomes":["unknown"]}}]}`,
			wantHint: `allowed outcomes:`,
		},
		{
			name:     "eval_step_chart empty runIds",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_step_chart","ref":{"runIds":[],"caseId":"case-1"}}]}`,
			wantHint: `discover_telemetry`,
		},
		{
			name:     "eval_step_chart empty caseId",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_step_chart","ref":{"runIds":["33333333-3333-3333-3333-333333333331"],"caseId":"   "}}]}`,
			wantHint: `eval_step_chart expects ref:`,
		},
		{
			name:     "eval_step_chart invalid metric",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_step_chart","ref":{"runIds":["33333333-3333-3333-3333-333333333331"],"caseId":"case-1"},"overlay":{"metric":"duration"}}]}`,
			wantHint: `allowed metrics: "tokens", "cost"`,
		},
		{
			name:     "eval_step_chart negative activeStepIndex",
			input:    `{"version":1,"title":"Test","blocks":[{"kind":"eval_step_chart","ref":{"runIds":["33333333-3333-3333-3333-333333333331"],"caseId":"case-1"},"overlay":{"activeStepIndex":-1}}]}`,
			wantHint: `eval_step_chart expects ref:`,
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
	evalRun1 := "33333333-3333-3333-3333-333333333331"
	evalRun2 := "33333333-3333-3333-3333-333333333332"
	ds := &stubDataSource{
		arrow: map[string][]byte{
			stubKey("getTraceView", []any{trace1}):                                                   []byte("fake-arrow-trace-1"),
			stubKey("getTraceView", []any{trace2}):                                                   []byte("fake-arrow-trace-2"),
			stubKey("getTraceLogSummaries", []any{trace2}):                                           []byte("fake-arrow-logs-2"),
			stubKey("searchEvalRunSummaries", []any{nil, nil, nil, []string{"orca-bench"}, 50, nil}): []byte("fake-arrow-eval-pareto"),
			stubKey("getEvalRunView", []any{evalRun1, nil}):                                          []byte("fake-arrow-eval-run-1"),
			stubKey("getEvalRunView", []any{evalRun2, nil}):                                          []byte("fake-arrow-eval-run-2"),
			stubKey("getEvalCase", []any{[]string{evalRun1, evalRun2}, "case-shared"}):               []byte("fake-arrow-eval-case"),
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
	require.Len(t, resolved.Blocks, 7)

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

	// Block 5: eval_pareto
	b5 := resolved.Blocks[4]
	assert.Equal(t, StatusOK, b5.Status)
	require.NotNil(t, b5.EvalPareto)
	assert.Equal(t, EncodingArrowBase64, b5.EvalPareto.Encoding)
	assert.Equal(t, int64(1), b5.EvalPareto.RunCount)
	assert.Equal(t, []string{"orca-bench"}, b5.EvalPareto.Datasets)
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("fake-arrow-eval-pareto")), b5.EvalPareto.RunsFrame)

	// Block 6: eval_run_tree with comparison run ordered base first
	b6 := resolved.Blocks[5]
	assert.Equal(t, StatusOK, b6.Status)
	require.NotNil(t, b6.EvalRunTree)
	assert.Equal(t, EncodingArrowBase64, b6.EvalRunTree.Encoding)
	assert.Equal(t, evalRun1, b6.EvalRunTree.BaseRunID)
	assert.Equal(t, []string{evalRun2}, b6.EvalRunTree.CompareRunIDs)
	require.Len(t, b6.EvalRunTree.RunFrames, 2)
	assert.Equal(t, evalRun1, b6.EvalRunTree.RunFrames[0].RunID)
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("fake-arrow-eval-run-1")), b6.EvalRunTree.RunFrames[0].Frame)
	assert.Equal(t, evalRun2, b6.EvalRunTree.RunFrames[1].RunID)
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("fake-arrow-eval-run-2")), b6.EvalRunTree.RunFrames[1].Frame)

	// Block 7: eval_step_chart
	b7 := resolved.Blocks[6]
	assert.Equal(t, StatusOK, b7.Status)
	require.NotNil(t, b7.EvalStepChart)
	assert.Equal(t, EncodingArrowBase64, b7.EvalStepChart.Encoding)
	assert.Equal(t, "case-shared", b7.EvalStepChart.CaseID)
	assert.Equal(t, []string{evalRun1, evalRun2}, b7.EvalStepChart.RunIDs)
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("fake-arrow-eval-case")), b7.EvalStepChart.CaseFrame)

	fallback := FormatFallbackText(resolved)
	assert.Contains(t, fallback, "Checkout latency regression (tabs, 7 blocks)")
	assert.Contains(t, fallback, "3 spans, 200 ms")
	assert.Contains(t, fallback, "5 spans, 800 ms, 2 logs, 1 highlighted")
	assert.Contains(t, fallback, "http.server.request.duration (Histogram, Delta, ms), checkout, 1 series, 42 datapoints, view: heatmap")
	assert.Contains(t, fallback, "empty:")
	assert.Contains(t, fallback, "Eval pareto: 1 run, datasets: orca-bench, passPowK vs cost")
	assert.Contains(t, fallback, "Eval run 33333333, compared with 1 run, outcomes: regressed, focus: case-shared")
	assert.Contains(t, fallback, "Eval case case-shared, 2 runs, metric: tokens, step 0")
}

func uiClientOptions() *mcp.ClientOptions {
	return &mcp.ClientOptions{
		Capabilities: &mcp.ClientCapabilities{
			Extensions: map[string]any{
				"io.modelcontextprotocol/ui": map[string]any{
					"mimeTypes": []string{"text/html;profile=mcp-app"},
				},
			},
		},
	}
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

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, uiClientOptions())
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer clientSession.Close()

	res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: ToolDraw,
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

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, uiClientOptions())
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer clientSession.Close()

	initResult := clientSession.InitializeResult()
	require.NotNil(t, initResult)
	assert.Equal(t, skills.MCPInstructions(), initResult.Instructions)
	assert.Less(t, len(initResult.Instructions), 900, "MCP initialize instructions must stay compact")

	toolsRes, err := clientSession.ListTools(ctx, nil)
	require.NoError(t, err)
	var modelVisible []string
	var visibleTools []*mcp.Tool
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
		visibleTools = append(visibleTools, tool)
	}
	assert.ElementsMatch(t, []string{ToolDiscover, ToolSearchTraces, ToolGetTrace, ToolSearchLogs, ToolGetLog, ToolSearchMetrics, ToolGetMetric, ToolSearchEvals, ToolGetEval, ToolQuery, ToolDraw}, modelVisible)

	visibleToolsJSON, err := json.Marshal(visibleTools)
	require.NoError(t, err)
	t.Logf("MCP startup footprint: instructions=%d bytes, visibleTools=%d bytes, total=%d bytes (~%d tokens)",
		len(initResult.Instructions), len(visibleToolsJSON),
		len(initResult.Instructions)+len(visibleToolsJSON),
		(len(initResult.Instructions)+len(visibleToolsJSON))/4)
	assert.Less(t, len(visibleToolsJSON), 10000, "model-visible MCP tools must stay compact")

	require.NotNil(t, byName[ToolDiscover])
	assert.Nil(t, byName[ToolDiscover].Meta["ui"])
	discoverSchemaRaw, err := json.Marshal(byName[ToolDiscover].InputSchema)
	require.NoError(t, err)
	assert.Contains(t, string(discoverSchemaRaw), `"errorsOnly"`)

	require.NotNil(t, byName[ToolQuery])
	assert.Nil(t, byName[ToolQuery].Meta["ui"])
	assert.Contains(t, byName[ToolQuery].Description, "trace_id_wire(trace_id)")
	assert.Contains(t, byName[ToolQuery].Description, "span_id_wire(span_id)")
	assert.Contains(t, byName[ToolQuery].Description, "otel_value_text(attributes['key'])")
	assert.Contains(t, byName[ToolQuery].Description, "otel_value_text(body)")
	assert.Contains(t, byName[ToolQuery].Description, "metric_series(id, metric_id, attributes")
	assert.Contains(t, byName[ToolQuery].Description, "lag()")

	require.NotNil(t, byName[ToolDraw])
	assert.NotNil(t, byName[ToolDraw].Meta["ui"])
	assert.Nil(t, byName[ToolDraw].OutputSchema)
	illustrateSchemaRaw, err := json.Marshal(byName[ToolDraw].InputSchema)
	require.NoError(t, err)
	assert.Contains(t, string(illustrateSchemaRaw), "focusSpanId")
	assert.Contains(t, string(illustrateSchemaRaw), "crops the waterfall")
	assert.Contains(t, string(illustrateSchemaRaw), "highlightSpanIds")
	var drawSchema map[string]any
	require.NoError(t, json.Unmarshal(illustrateSchemaRaw, &drawSchema))
	overlaySchema := drawSchema["properties"].(map[string]any)["blocks"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)["overlay"].(map[string]any)
	assert.NotContains(t, overlaySchema, "properties", "overlay should use description guidance rather than a one-off focusSpanId property")

	for _, uri := range []string{GuideResourceURI, IRGuideResourceURI} {
		res, err := clientSession.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
		require.NoError(t, err)
		require.Len(t, res.Contents, 1)
		text := res.Contents[0].Text
		assert.NotContains(t, text, "otel-desktop-viewer ", "%s must not contain shell CLI invocations", uri)
		assert.NotContains(t, text, "ODV", "%s must use full product name", uri)
		assert.NotContains(t, text, "\u2014", "%s must not contain em dashes", uri)
		assert.NotContains(t, text, ";", "%s must not contain semicolons", uri)
		if uri == GuideResourceURI {
			assert.Contains(t, text, "lag()")
			assert.Contains(t, text, "metric_datapoints")
		}
	}

	require.NotNil(t, byName[ToolInspectEvalCase])
	inspectEvalUI, ok := byName[ToolInspectEvalCase].Meta["ui"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, []any{"app"}, inspectEvalUI["visibility"])

	require.NotNil(t, byName[ToolInspectEvalStep])
	inspectEvalStepUI, ok := byName[ToolInspectEvalStep].Meta["ui"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, []any{"app"}, inspectEvalStepUI["visibility"])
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
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10}):                                                                                         tracesJSON,
			stubKey("searchMetricSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10}):                                                                                        metricsJSON,
			stubKey("searchEvalRunSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10}):                                                                                       evalsJSON,
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": minServiceFetchLimit, "query": buildServiceCondition("searchTraceSummaries", "CHECKOUT")}):   tracesJSON,
			stubKey("searchMetricSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": minServiceFetchLimit, "query": buildServiceCondition("searchMetricSummaries", "CHECKOUT")}): metricsJSON,
			stubKey("searchEvalRunSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 5}):                                                                                        evalsJSON,
			stubKey("searchTraceSummaries", map[string]any{"startTime": "1700000000000000000", "endTime": "1700000600000000000", "limit": 10}):                                                     tracesJSON,
			stubKey("searchMetricSummaries", map[string]any{"startTime": "1700000000000000000", "endTime": "1700000600000000000", "limit": 10}):                                                    metricsJSON,
			stubKey("searchEvalRunSummaries", map[string]any{"startTime": "1700000000000000000", "endTime": "1700000600000000000", "limit": 10}):                                                   evalsJSON,
		},
	}

	ctx := context.Background()
	srv := NewServer(ds)
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, uiClientOptions())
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
			res := handleDiscoverTelemetry(ctx, ds, mustJSON(t, tc.args), true)
			assert.True(t, res.IsError)
			assert.Contains(t, textFromCallResult(t, res), tc.want)
		})
	}
}

func TestDiscoverTelemetryErrorTraces(t *testing.T) {
	ctx := context.Background()
	statsWithErrors := json.RawMessage(`{
		"traces": {"traceCount": 8, "spanCount": 20, "serviceCount": 2, "errorCount": 6, "lastReceived": "1700000000000000000"},
		"logs": {"logCount": 0, "errorCount": 0},
		"metrics": {"metricCount": 0, "dataPointCount": 0}
	}`)
	recentOKTraces := json.RawMessage(`[
		{"traceId": "00000000000000000000000000000010", "hasRootSpan": true, "rootSpan": {"serviceName": "billing", "name": "GET /health"}, "startTime": "1700000000000000000", "durationNs": "5000000", "spanCount": 1, "errorCount": 0}
	]`)
	errorTraces := json.RawMessage(`[
		{"traceId": "000000000000000000000000000000e1", "hasRootSpan": true, "rootSpan": {"serviceName": "checkout", "name": "POST /pay"}, "startTime": "1699999900000000000", "durationNs": "120000000", "spanCount": 3, "errorCount": 1},
		{"traceId": "000000000000000000000000000000e2", "hasRootSpan": true, "rootSpan": {"serviceName": "billing", "name": "POST /charge"}, "startTime": "1699999800000000000", "durationNs": "80000000", "spanCount": 2, "errorCount": 1},
		{"traceId": "000000000000000000000000000000e3", "hasRootSpan": true, "rootSpan": {"serviceName": "checkout", "name": "POST /pay"}, "startTime": "1699999700000000000", "durationNs": "90000000", "spanCount": 2, "errorCount": 1},
		{"traceId": "000000000000000000000000000000e4", "hasRootSpan": true, "rootSpan": {"serviceName": "checkout", "name": "POST /pay"}, "startTime": "1699999600000000000", "durationNs": "95000000", "spanCount": 2, "errorCount": 1},
		{"traceId": "000000000000000000000000000000e5", "hasRootSpan": true, "rootSpan": {"serviceName": "checkout", "name": "POST /pay"}, "startTime": "1699999500000000000", "durationNs": "99000000", "spanCount": 2, "errorCount": 1},
		{"traceId": "000000000000000000000000000000e6", "hasRootSpan": true, "rootSpan": {"serviceName": "checkout", "name": "POST /pay"}, "startTime": "1699999400000000000", "durationNs": "100000000", "spanCount": 2, "errorCount": 1}
	]`)
	emptyJSON := json.RawMessage(`[]`)

	ds := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("getStats", []any{}): statsWithErrors,
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10}):                                                                                                                             recentOKTraces,
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 5, "query": errorSpansQuery()}):                                                                                                  errorTraces,
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10, "query": errorSpansQuery()}):                                                                                                 errorTraces,
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": minServiceFetchLimit, "query": buildServiceCondition("searchTraceSummaries", "CHECKOUT")}):                                       recentOKTraces,
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": minServiceFetchLimit, "query": combineConditions(buildServiceCondition("searchTraceSummaries", "CHECKOUT"), errorSpansQuery())}): errorTraces,
			stubKey("searchMetricSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10}):                                                                                                                            emptyJSON,
			stubKey("searchMetricSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": minServiceFetchLimit, "query": buildServiceCondition("searchMetricSummaries", "CHECKOUT")}):                                     emptyJSON,
			stubKey("searchEvalRunSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10}):                                                                                                                           emptyJSON,
		},
	}

	// Auto-surfaces up to 5 failing traces when recent traces are all OK.
	res := handleDiscoverTelemetry(ctx, ds, mustJSON(t, map[string]any{}), true)
	assert.False(t, res.IsError)
	text := textFromCallResult(t, res)
	assert.Contains(t, text, "Recent traces:\n- 00000000000000000000000000000010 | billing | GET /health")
	assert.Contains(t, text, "Recent error traces:\n")
	assert.Contains(t, text, "000000000000000000000000000000e1 | checkout | POST /pay | 120 ms, 3 spans, 1 error")
	assert.Contains(t, text, "000000000000000000000000000000e5")
	assert.NotContains(t, text, "000000000000000000000000000000e6")

	// Auto-surfaced error traces respect serviceName filter.
	svcRes := handleDiscoverTelemetry(ctx, ds, mustJSON(t, map[string]any{"serviceName": "CHECKOUT"}), true)
	assert.False(t, svcRes.IsError)
	svcText := textFromCallResult(t, svcRes)
	assert.Contains(t, svcText, "Recent traces (service: CHECKOUT):\n- (none)\n")
	assert.Contains(t, svcText, "Recent error traces (service: CHECKOUT):\n")
	assert.Contains(t, svcText, "000000000000000000000000000000e1")
	assert.NotContains(t, svcText, "000000000000000000000000000000e2")
	assert.Contains(t, svcText, "000000000000000000000000000000e6")

	// errorsOnly: true queries error spans directly as the main trace section.
	errOnlyRes := handleDiscoverTelemetry(ctx, ds, mustJSON(t, map[string]any{"errorsOnly": true}), true)
	assert.False(t, errOnlyRes.IsError)
	errOnlyText := textFromCallResult(t, errOnlyRes)
	assert.NotContains(t, errOnlyText, "Recent traces:")
	assert.Contains(t, errOnlyText, "Recent error traces:\n")
	assert.Contains(t, errOnlyText, "000000000000000000000000000000e1")
	assert.Contains(t, errOnlyText, "000000000000000000000000000000e6")
	assert.NotContains(t, errOnlyText, "00000000000000000000000000000010")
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
			stubKey("query", map[string]any{"sql": "select map_keys(attributes) from spans", "limit": uint64(25)}):                         errors.New("Binder Error: No function matches the given name and argument types 'map_keys(VARIANT)'"),
			stubKey("query", map[string]any{"sql": "select * from spans where start_time >= '2026-10-02T08:00:00Z'", "limit": uint64(25)}): errors.New("Conversion Error: Could not convert string '2026-10-02T08:00:00Z' to UINT64"),
			stubKey("query", map[string]any{"sql": "select 1; select 2", "limit": uint64(25)}):                                             errors.New("Parser Error: Cannot execute multiple statements"),
			stubKey("query", map[string]any{"sql": "select * from nope", "limit": uint64(25)}):                                             errors.New("Catalog Error: Table with name nope does not exist!"),
			stubKey("query", map[string]any{"sql": "select * from spans where span_id = '0123456789abcdef'", "limit": uint64(25)}):         errors.New("Conversion Error: Could not convert string '0123456789abcdef' to UINT64"),
		},
	}

	// Aligned columns, control-character escaping, and truncation notice.
	res := handleQueryTelemetry(ctx, ds, mustJSON(t, map[string]any{
		"sql": "select service_name, count(*) as n from spans group by 1",
	}), defaultQueryTimeout, defaultMaxQueryBytes)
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
	}), defaultQueryTimeout, defaultMaxQueryBytes)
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
			badRes := handleQueryTelemetry(ctx, ds, mustJSON(t, tc.args), defaultQueryTimeout, defaultMaxQueryBytes)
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
			want: []string{"otel_value_text(attributes['key'])", "json_keys(attributes::json)", "otel://guide"},
		},
		{
			name: "map_keys VARIANT hint",
			sql:  "select map_keys(attributes) from spans",
			want: []string{"otel_value_text(attributes['key'])", "json_keys(attributes::json)", "otel://guide"},
		},
		{
			name: "timestamp mismatch hint",
			sql:  "select * from spans where start_time >= '2026-10-02T08:00:00Z'",
			want: []string{"epoch_ns(timestamptz", "otel://guide"},
		},
		{
			name: "multiple statements hint",
			sql:  "select 1; select 2",
			want: []string{"one SELECT, SHOW, or DESCRIBE"},
		},
		{
			name: "missing table hint lists core and eval tables",
			sql:  "select * from nope",
			want: []string{"spans, logs, metrics", "eval_experiments, eval_cases, eval_results, eval_grades, eval_steps", "otel://guide"},
		},
		{
			name: "span_id hex conversion hint",
			sql:  "select * from spans where span_id = '0123456789abcdef'",
			want: []string{"span_id_wire(span_id)", "otel://guide"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errRes := handleQueryTelemetry(ctx, ds, mustJSON(t, map[string]any{"sql": tc.sql}), defaultQueryTimeout, defaultMaxQueryBytes)
			assert.True(t, errRes.IsError)
			errText := textFromCallResult(t, errRes)
			for _, sub := range tc.want {
				assert.Contains(t, errText, sub)
			}
		})
	}
}

func TestEvalBlocksEmptySpillAndCompareDedupe(t *testing.T) {
	run1 := "44444444-4444-4444-4444-444444444441"
	run2 := "44444444-4444-4444-4444-444444444442"
	runMissing := "44444444-4444-4444-4444-444444444499"
	paretoPayload := []byte("eval-pareto-payload-exceeding-inline")
	run1Payload := []byte("run-one-arrow")
	run2Payload := []byte("run-two-arrow")
	casePayload := []byte("case-payload-exceeding-inline")

	ds := &stubDataSource{
		arrow: map[string][]byte{
			stubKey("searchEvalRunSummaries", []any{nil, nil, nil, nil, 100, nil}): paretoPayload,
			stubKey("getEvalRunView", []any{run1, nil}):                            run1Payload,
			stubKey("getEvalRunView", []any{run2, nil}):                            run2Payload,
			stubKey("getEvalCase", []any{[]string{run1, run2}, "case-1"}):          casePayload,
		},
	}

	// Dedupe excludes baseRunId from compareRunIds and normalizes UUID format.
	rawSpec := json.RawMessage(`{
		"version": 1,
		"title": "Eval spill and edge cases",
		"blocks": [
			{
				"kind": "eval_pareto",
				"ref": {}
			},
			{
				"kind": "eval_run_tree",
				"ref": {
					"baseRunId": "44444444444444444444444444444441",
					"compareRunIds": ["` + run1 + `", "` + run2 + `", "` + run2 + `", "` + runMissing + `"]
				}
			},
			{
				"kind": "eval_step_chart",
				"ref": {
					"runIds": ["44444444444444444444444444444441", "` + run2 + `"],
					"caseId": " case-1 "
				}
			},
			{
				"kind": "eval_run_tree",
				"ref": {"baseRunId": "` + runMissing + `"}
			},
			{
				"kind": "eval_step_chart",
				"ref": {"runIds": ["` + run1 + `"], "caseId": "missing-case"}
			}
		]
	}`)
	spec, err := DecodeAndValidateSpec(rawSpec)
	require.NoError(t, err)
	assert.Equal(t, []string{run2, runMissing}, spec.Blocks[1].EvalRunTreeRef.CompareRunIDs)
	assert.Equal(t, "case-1", spec.Blocks[2].EvalStepChartRef.CaseID)

	cache := newArrowCache(defaultMaxCacheItems, defaultMaxCacheBytes)
	// Budget allows neither full frame set nor large pareto/case frames to inline.
	resolved := NewResolver(ds, cache, 24).Resolve(context.Background(), spec)
	require.Len(t, resolved.Blocks, 5)

	// Pareto spills cleanly.
	bPareto := resolved.Blocks[0]
	assert.Equal(t, StatusOK, bPareto.Status)
	require.NotNil(t, bPareto.EvalPareto)
	assert.Equal(t, EncodingArrowHandle, bPareto.EvalPareto.Encoding)
	gotPareto, ok := cache.Get(bPareto.EvalPareto.RunsHandleID)
	require.True(t, ok)
	assert.Equal(t, paretoPayload, gotPareto)

	// Run tree spills all frames together when combined base64 exceeds budget, and notes missing compare run.
	bTree := resolved.Blocks[1]
	assert.Equal(t, StatusOK, bTree.Status)
	assert.Contains(t, bTree.Notice, "44444444")
	require.NotNil(t, bTree.EvalRunTree)
	assert.Equal(t, EncodingArrowHandle, bTree.EvalRunTree.Encoding)
	assert.Equal(t, []string{run2}, bTree.EvalRunTree.CompareRunIDs)
	require.Len(t, bTree.EvalRunTree.RunFrames, 2)
	assert.Empty(t, bTree.EvalRunTree.RunFrames[0].Frame)
	assert.Empty(t, bTree.EvalRunTree.RunFrames[1].Frame)
	gotRun1, ok := cache.Get(bTree.EvalRunTree.RunFrames[0].HandleID)
	require.True(t, ok)
	assert.Equal(t, run1Payload, gotRun1)
	gotRun2, ok := cache.Get(bTree.EvalRunTree.RunFrames[1].HandleID)
	require.True(t, ok)
	assert.Equal(t, run2Payload, gotRun2)

	// Step chart spills cleanly.
	bCase := resolved.Blocks[2]
	assert.Equal(t, StatusOK, bCase.Status)
	require.NotNil(t, bCase.EvalStepChart)
	assert.Equal(t, EncodingArrowHandle, bCase.EvalStepChart.Encoding)
	gotCase, ok := cache.Get(bCase.EvalStepChart.CaseHandleID)
	require.True(t, ok)
	assert.Equal(t, casePayload, gotCase)

	// Missing base run and missing case degrade cleanly to StatusEmpty.
	assert.Equal(t, StatusEmpty, resolved.Blocks[3].Status)
	assert.Equal(t, StatusEmpty, resolved.Blocks[4].Status)

	// Zero-row Arrow frames for pareto and step chart also return StatusEmpty.
	emptyDS := &zeroRowStubDataSource{
		arrow: map[string][]byte{
			stubKey("searchEvalRunSummaries", []any{nil, nil, nil, nil, 100, nil}): []byte("empty-schema"),
			stubKey("getEvalCase", []any{[]string{run1}, "case-empty"}):            []byte("empty-schema"),
		},
	}
	emptySpec, err := DecodeAndValidateSpec(json.RawMessage(`{
		"version": 1,
		"title": "Empty evals",
		"blocks": [
			{"kind": "eval_pareto", "ref": {}},
			{"kind": "eval_step_chart", "ref": {"runIds": ["` + run1 + `"], "caseId": "case-empty"}}
		]
	}`))
	require.NoError(t, err)
	emptyResolved := NewResolver(emptyDS, nil, defaultMaxInlineBytes).Resolve(context.Background(), emptySpec)
	assert.Equal(t, StatusEmpty, emptyResolved.Blocks[0].Status)
	assert.Equal(t, StatusEmpty, emptyResolved.Blocks[1].Status)
}

type zeroRowStubDataSource struct {
	arrow map[string][]byte
}

func (z *zeroRowStubDataSource) ReadArrow(_ context.Context, method string, params any) ([]byte, int64, error) {
	data, ok := z.arrow[stubKey(method, params)]
	if !ok {
		return nil, 0, ErrNotFound
	}
	return data, 0, nil
}

func (z *zeroRowStubDataSource) CallRPC(_ context.Context, _ string, _ any) (json.RawMessage, error) {
	return nil, ErrNotFound
}

func TestServerInspectEvalCaseInlineAndSpill(t *testing.T) {
	run1 := "55555555-5555-5555-5555-555555555551"
	run2 := "55555555-5555-5555-5555-555555555552"
	smallCase := []byte("small-case")         // len 10, base64 len 16
	boundaryCase := []byte("012345678901234") // len 15, base64 len 20 (> maxInlineBytes 16)
	ds := &stubDataSource{
		arrow: map[string][]byte{
			stubKey("getEvalCase", []any{[]string{run1}, "case-small"}):          smallCase,
			stubKey("getEvalCase", []any{[]string{run1, run2}, "case-boundary"}): boundaryCase,
		},
	}

	ctx := context.Background()
	srv := NewServer(ds, WithMaxInlineBytes(16))
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, uiClientOptions())
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer clientSession.Close()

	inlineRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalCase,
		Arguments: map[string]any{"runIds": []any{"55555555555555555555555555555551"}, "caseId": "case-small"},
	})
	require.NoError(t, err)
	assert.False(t, inlineRes.IsError)
	inlineMap, ok := inlineRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(EncodingArrowBase64), inlineMap["encoding"])
	assert.Equal(t, []any{run1}, inlineMap["runIds"])
	assert.Equal(t, "case-small", inlineMap["caseId"])
	assert.Equal(t, base64.StdEncoding.EncodeToString(smallCase), inlineMap["caseFrame"])

	spilledRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalCase,
		Arguments: map[string]any{"runIds": []any{run1, run2}, "caseId": "case-boundary"},
	})
	require.NoError(t, err)
	assert.False(t, spilledRes.IsError)
	spilledMap, ok := spilledRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(EncodingArrowHandle), spilledMap["encoding"])
	handleID, ok := spilledMap["caseHandleId"].(string)
	require.True(t, ok)
	require.NotEmpty(t, handleID)

	fetchRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolFetchArrowFrame,
		Arguments: map[string]any{"handleId": handleID},
	})
	require.NoError(t, err)
	assert.False(t, fetchRes.IsError)
	fetchMap, ok := fetchRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, base64.StdEncoding.EncodeToString(boundaryCase), fetchMap["frame"])

	missingRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalCase,
		Arguments: map[string]any{"runIds": []any{run1}, "caseId": "missing"},
	})
	require.NoError(t, err)
	assert.True(t, missingRes.IsError)
}

func TestServerInspectEvalStepInlineSpillAndValidation(t *testing.T) {
	run1 := "66666666-6666-6666-6666-666666666661"
	smallStep := []byte("small-step")         // len 10, base64 len 16
	boundaryStep := []byte("012345678901234") // len 15, base64 len 20 (> maxInlineBytes 16)
	ds := &stubDataSource{
		arrow: map[string][]byte{
			stubKey("getEvalStep", []any{"step-small", run1}):   smallStep,
			stubKey("getEvalStep", []any{"step-norun", nil}):    smallStep,
			stubKey("getEvalStep", []any{"step-big", run1}):     boundaryStep,
			stubKey("getEvalStep", []any{"step-missing", run1}): {},
		},
	}
	delete(ds.arrow, stubKey("getEvalStep", []any{"step-missing", run1}))

	ctx := context.Background()
	srv := NewServer(ds, WithMaxInlineBytes(16))
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, uiClientOptions())
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer clientSession.Close()

	inlineRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalStep,
		Arguments: map[string]any{"runId": "66666666666666666666666666666661", "stepId": " step-small "},
	})
	require.NoError(t, err)
	assert.False(t, inlineRes.IsError)
	inlineMap, ok := inlineRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(EncodingArrowBase64), inlineMap["encoding"])
	assert.Equal(t, run1, inlineMap["runId"])
	assert.Equal(t, "step-small", inlineMap["stepId"])
	assert.Equal(t, base64.StdEncoding.EncodeToString(smallStep), inlineMap["stepFrame"])

	noRunRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalStep,
		Arguments: map[string]any{"stepId": "step-norun"},
	})
	require.NoError(t, err)
	assert.False(t, noRunRes.IsError)
	noRunMap, ok := noRunRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(EncodingArrowBase64), noRunMap["encoding"])
	_, hasRunID := noRunMap["runId"]
	assert.False(t, hasRunID)
	assert.Equal(t, "step-norun", noRunMap["stepId"])
	assert.Equal(t, base64.StdEncoding.EncodeToString(smallStep), noRunMap["stepFrame"])

	spilledRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalStep,
		Arguments: map[string]any{"runId": run1, "stepId": "step-big"},
	})
	require.NoError(t, err)
	assert.False(t, spilledRes.IsError)
	spilledMap, ok := spilledRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(EncodingArrowHandle), spilledMap["encoding"])
	handleID, ok := spilledMap["stepHandleId"].(string)
	require.True(t, ok)
	require.NotEmpty(t, handleID)

	fetchRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolFetchArrowFrame,
		Arguments: map[string]any{"handleId": handleID},
	})
	require.NoError(t, err)
	assert.False(t, fetchRes.IsError)
	fetchMap, ok := fetchRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, base64.StdEncoding.EncodeToString(boundaryStep), fetchMap["frame"])

	for _, badArgs := range []map[string]any{
		{},
		{"stepId": "   "},
		{"stepId": "step-small", "runId": "not-a-uuid"},
		{"stepId": "step-small", "extra": true},
	} {
		badRes, badErr := clientSession.CallTool(ctx, &mcp.CallToolParams{
			Name:      ToolInspectEvalStep,
			Arguments: badArgs,
		})
		require.NoError(t, badErr)
		assert.True(t, badRes.IsError, "expected error for args %v", badArgs)
	}

	missingRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalStep,
		Arguments: map[string]any{"runId": run1, "stepId": "step-missing"},
	})
	require.NoError(t, err)
	assert.True(t, missingRes.IsError)
}

func TestQueryTelemetryLimitsAndEmptyRecoveryHints(t *testing.T) {
	t.Run("timeout returns actionable hint", func(t *testing.T) {
		ds := &slowQueryDataSource{delay: 150 * time.Millisecond}
		res := handleQueryTelemetry(context.Background(), ds, json.RawMessage(`{"sql":"select * from spans"}`), 25*time.Millisecond, defaultMaxQueryBytes)
		assert.True(t, res.IsError)
		text := textFromCallResult(t, res)
		assert.Contains(t, text, "timed out after 25ms")
		assert.Contains(t, text, "Hint: narrow the time range")
		assert.NotContains(t, text, ";")
		assert.NotContains(t, text, "\u2014")
	})

	t.Run("cell truncation preserves valid UTF-8 and response cap stops rows cleanly", func(t *testing.T) {
		longCell := strings.Repeat("é", 1500) // 3000 bytes, multi-byte UTF-8
		truncated := truncateUTF8Bytes(longCell, maxQueryCellBytes)
		assert.True(t, utf8.ValidString(truncated))
		assert.True(t, strings.HasSuffix(truncated, "...[truncated]"))

		rows := make([][]any, 0, 20)
		for i := range 20 {
			rows = append(rows, []any{strings.Repeat("x", 40) + string(rune('a'+(i%26)))})
		}
		table := formatQueryTableWithLimit(queryResult{
			Columns: []queryColumn{{Name: "body", Type: "VARCHAR"}},
			Rows:    rows,
		}, 300)
		assert.Contains(t, table, "response cap")
		assert.Contains(t, table, "of 20 rows shown")
		assert.NotContains(t, table, ";")
		assert.NotContains(t, table, "\u2014")
	})

	t.Run("0-row recovery hint distinguishes empty store from populated store", func(t *testing.T) {
		emptyDS := &stubDataSource{
			rpc: map[string]json.RawMessage{
				stubKey("query", map[string]any{"sql": "select * from logs where otel_value_text(attributes['app']) = 'x'", "limit": uint64(25)}): mustJSON(t, map[string]any{
					"columns":   []queryColumn{{Name: "id", Type: "VARCHAR"}},
					"rows":      [][]any{},
					"truncated": false,
				}),
				stubKey("getStats", []any{}): mustJSON(t, map[string]any{
					"traces":  map[string]any{"spanCount": 0, "lastReceived": nil},
					"logs":    map[string]any{"logCount": 0, "lastReceived": nil},
					"metrics": map[string]any{"metricCount": 0, "lastReceived": nil},
					"evals":   map[string]any{"runCount": 0, "lastReceived": nil},
				}),
			},
		}
		emptyRes := handleQueryTelemetry(context.Background(), emptyDS, json.RawMessage(`{"sql":"select * from logs where otel_value_text(attributes['app']) = 'x'"}`), time.Second, defaultMaxQueryBytes)
		assert.False(t, emptyRes.IsError)
		emptyText := textFromCallResult(t, emptyRes)
		assert.Contains(t, emptyText, "(0 rows)")
		assert.Contains(t, emptyText, "no telemetry is stored")

		populatedDS := &stubDataSource{
			rpc: map[string]json.RawMessage{
				stubKey("query", map[string]any{"sql": "select * from logs where otel_value_text(attributes['app']) = 'x'", "limit": uint64(25)}): mustJSON(t, map[string]any{
					"columns":   []queryColumn{{Name: "id", Type: "VARCHAR"}},
					"rows":      [][]any{},
					"truncated": false,
				}),
				stubKey("getStats", []any{}): mustJSON(t, map[string]any{
					"traces":  map[string]any{"spanCount": 12, "lastReceived": "1760000000000000000"},
					"logs":    map[string]any{"logCount": 4, "lastReceived": "1760000000000000000"},
					"metrics": map[string]any{"metricCount": 3, "lastReceived": nil},
					"evals":   map[string]any{"runCount": 0, "lastReceived": nil},
				}),
			},
		}
		popRes := handleQueryTelemetry(context.Background(), populatedDS, json.RawMessage(`{"sql":"select * from logs where otel_value_text(attributes['app']) = 'x'"}`), time.Second, defaultMaxQueryBytes)
		assert.False(t, popRes.IsError)
		popText := textFromCallResult(t, popRes)
		assert.Contains(t, popText, "12 spans")
		assert.Contains(t, popText, "4 logs")
		assert.Contains(t, popText, "3 metrics")
		assert.Contains(t, popText, "json_keys(attributes::json)")
		assert.NotContains(t, popText, ";")
		assert.NotContains(t, popText, "\u2014")
	})
}

type slowQueryDataSource struct {
	delay time.Duration
}

func (s *slowQueryDataSource) CallRPC(ctx context.Context, _ string, _ any) (json.RawMessage, error) {
	select {
	case <-time.After(s.delay):
		return json.RawMessage(`{"columns":[],"rows":[],"truncated":false}`), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *slowQueryDataSource) ReadArrow(_ context.Context, _ string, _ any) ([]byte, int64, error) {
	return nil, 0, errors.New("unused")
}

type dynamicQueryDataSource struct {
	stubDataSource
	onQuery func(sql string, limit uint64) (json.RawMessage, error)
}

func (d *dynamicQueryDataSource) CallRPC(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if method == "query" {
		if m, ok := params.(map[string]any); ok {
			sqlText, _ := m["sql"].(string)
			var limit uint64
			switch v := m["limit"].(type) {
			case uint64:
				limit = v
			case int:
				limit = uint64(v)
			}
			return d.onQuery(sqlText, limit)
		}
	}
	return d.stubDataSource.CallRPC(ctx, method, params)
}

func TestDiscoverTelemetryEnrichedAnchoredWindow(t *testing.T) {
	ctx := context.Background()
	// Spans latest: 2026-10-02T10:00:00Z (1790935200s)
	// Anchored 1h window: 2026-10-02T09:00:00Z .. 2026-10-02T10:00:00Z
	// Logs end at 2026-10-02T07:00:00Z (outside window -> uncovered signal warning)
	const (
		spansMin = "1790931600000000000" // 09:00Z
		spansMax = "1790935200000000000" // 10:00Z
		logsMin  = "1790920800000000000" // 06:00Z
		logsMax  = "1790924400000000000" // 07:00Z
	)
	ds := &dynamicQueryDataSource{
		stubDataSource: stubDataSource{
			rpc: map[string]json.RawMessage{
				stubKey("getStats", []any{}): json.RawMessage(`{
					"traces": {"traceCount": 12, "spanCount": 40, "serviceCount": 3, "errorCount": 2, "lastReceived": "` + spansMax + `"},
					"logs": {"logCount": 8, "errorCount": 1, "lastReceived": "` + logsMax + `"},
					"metrics": {"metricCount": 2, "dataPointCount": 10, "lastReceived": "` + spansMax + `"}
				}`),
				stubKey("searchTraceSummaries", map[string]any{"startTime": spansMin, "endTime": spansMax, "limit": compactDiscoverLimit}): json.RawMessage(`[
					{"traceId": "000000000000000000000000000000a1", "hasRootSpan": true, "rootSpan": {"serviceName": "checkout", "name": "POST /pay"}, "startTime": "` + spansMax + `", "durationNs": "250000000", "spanCount": 4, "errorCount": 1}
				]`),
				stubKey("searchMetricSummaries", map[string]any{"startTime": spansMin, "endTime": spansMax, "limit": compactDiscoverLimit}): json.RawMessage(`[
					{"metricRef": "11111111-2222-3333-4444-555555555555", "name": "http.server.requests", "unit": "{request}", "metricType": "Sum", "aggregationTemporality": "Cumulative", "serviceName": "checkout", "seriesCount": 2, "dataPointCount": 10}
				]`),
				stubKey("searchEvalRunSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": compactDiscoverEvalRuns}): json.RawMessage(`[]`),
			},
		},
		onQuery: func(sql string, _ uint64) (json.RawMessage, error) {
			switch {
			case strings.Contains(sql, "spans_min"):
				return mustJSON(t, map[string]any{
					"columns": []queryColumn{
						{Name: "spans_min", Type: "VARCHAR"}, {Name: "spans_max", Type: "VARCHAR"},
						{Name: "logs_min", Type: "VARCHAR"}, {Name: "logs_max", Type: "VARCHAR"},
						{Name: "metrics_min", Type: "VARCHAR"}, {Name: "metrics_max", Type: "VARCHAR"},
					},
					"rows":      [][]any{{spansMin, spansMax, logsMin, logsMax, spansMin, spansMax}},
					"truncated": false,
				}), nil
			case strings.Contains(sql, "from logs where"):
				return mustJSON(t, map[string]any{
					"columns": []queryColumn{
						{Name: "id", Type: "VARCHAR"}, {Name: "service_name", Type: "VARCHAR"},
						{Name: "severity_text", Type: "VARCHAR"}, {Name: "body", Type: "VARCHAR"},
						{Name: "trace_id", Type: "VARCHAR"},
					},
					"rows": [][]any{
						{"log-99", "checkout", "ERROR", "connection reset by peer", "000000000000000000000000000000a1"},
					},
					"truncated": false,
				}), nil
			default:
				return mustJSON(t, map[string]any{
					"columns": []queryColumn{{Name: "entry", Type: "JSON"}},
					"rows": [][]any{
						{map[string]any{"serviceName": "billing", "serviceNamespace": "", "spanCount": 10, "errorSpanCount": 0, "logCount": 0, "errorLogCount": 0, "metricCount": 1, "dataPointCount": 5}},
						{map[string]any{"serviceName": "checkout", "serviceNamespace": "prod", "spanCount": 30, "errorSpanCount": 2, "logCount": 8, "errorLogCount": 1, "metricCount": 1, "dataPointCount": 5}},
					},
					"truncated": false,
				}), nil
			}
		},
	}

	res := handleDiscoverTelemetry(ctx, ds, json.RawMessage(`{}`), true)
	assert.False(t, res.IsError)
	text := textFromCallResult(t, res)
	assert.Contains(t, text, "earliest 2026-10-02T09:00:00Z to latest 2026-10-02T10:00:00Z")
	assert.Contains(t, text, "Window: 2026-10-02T09:00:00Z..2026-10-02T10:00:00Z (1h at latest, stored from 2026-10-02T06:00:00Z, pass allTime: true for all)")
	assert.Contains(t, text, "Uncovered signals: logs ends at 2026-10-02T07:00:00Z")
	assert.Contains(t, text, "Services:\n- prod/checkout | 30 spans (2 errors), 8 logs (1 errors), 1 metrics\n- billing |")
	assert.Contains(t, text, "Recent error logs:\n- log-99 | checkout | ERROR | connection reset by peer | traceId=000000000000000000000000000000a1")
	assert.LessOrEqual(t, len(text), 2400)
	assert.NotContains(t, text, ";")
	assert.NotContains(t, text, "\u2014")

	// signals filter restricts output sections cleanly.
	logsOnly := handleDiscoverTelemetry(ctx, ds, json.RawMessage(`{"signals":["logs"]}`), true)
	assert.False(t, logsOnly.IsError)
	logsText := textFromCallResult(t, logsOnly)
	assert.Contains(t, logsText, "Recent error logs:")
	assert.NotContains(t, logsText, "Recent traces:")
	assert.NotContains(t, logsText, "Metrics:")

	// Conflicting service and serviceName returns a crisp error.
	conflict := handleDiscoverTelemetry(ctx, ds, json.RawMessage(`{"service":"checkout","serviceName":"billing"}`), true)
	assert.True(t, conflict.IsError)
	assert.Contains(t, textFromCallResult(t, conflict), "conflict")

	// Invalid signal entry returns a crisp error.
	badSignal := handleDiscoverTelemetry(ctx, ds, json.RawMessage(`{"signals":["spans"]}`), true)
	assert.True(t, badSignal.IsError)
	assert.Contains(t, textFromCallResult(t, badSignal), "invalid signals entry")
}

func TestOverviewBubbleAndServiceMapBlocks(t *testing.T) {
	const (
		startNs = "1790931600000000000"
		endNs   = "1790935200000000000"
	)

	t.Run("validation rejects bad signal and out-of-range maxNodes", func(t *testing.T) {
		_, err := DecodeAndValidateSpec(json.RawMessage(`{
			"version": 1,
			"title": "Bad overview",
			"blocks": [{"kind": "overview_bubble", "ref": {"signal": "evals"}}]
		}`))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unsupported signal")

		_, err = DecodeAndValidateSpec(json.RawMessage(`{
			"version": 1,
			"title": "Bad service map",
			"blocks": [{"kind": "service_map", "ref": {"maxNodes": 99}}]
		}`))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "must be between 1 and 24")

		_, err = DecodeAndValidateSpec(json.RawMessage(`{
			"version": 1,
			"title": "Bad orientation",
			"blocks": [{"kind": "service_map", "ref": {}, "overlay": {"orientation": "diag"}}]
		}`))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unsupported orientation")
	})

	t.Run("overview_bubble resolves all 4 signals and empty state", func(t *testing.T) {
		bucketsJSON := `{"startTime":"` + startNs + `","endTime":"` + endNs + `","buckets":[{"bucketStart":"` + startNs + `","serviceIdentity":"id-1","serviceName":"checkout","serviceNamespace":""}]}`
		ds := &stubDataSource{
			rpc: map[string]json.RawMessage{
				stubKey("getStats", []any{}): json.RawMessage(`{
					"traces":{"lastReceived":"` + endNs + `"},
					"logs":{"lastReceived":"` + endNs + `"},
					"metrics":{"lastReceived":"` + endNs + `"}
				}`),
				stubKey("getHomeOverview", []any{map[string]any{"startTime": startNs, "endTime": endNs}}):    json.RawMessage(bucketsJSON),
				stubKey("getTracesOverview", []any{map[string]any{"startTime": startNs, "endTime": endNs}}):  json.RawMessage(bucketsJSON),
				stubKey("getLogsOverview", []any{map[string]any{"startTime": startNs, "endTime": endNs}}):    json.RawMessage(bucketsJSON),
				stubKey("getMetricsOverview", []any{map[string]any{"startTime": startNs, "endTime": endNs}}): json.RawMessage(`{"buckets":[]}`),
			},
		}
		spec, err := DecodeAndValidateSpec(json.RawMessage(`{
			"version": 1,
			"title": "Signal overviews",
			"blocks": [
				{"kind": "overview_bubble", "ref": {"signal": "home"}},
				{"kind": "overview_bubble", "ref": {"signal": "traces"}},
				{"kind": "overview_bubble", "ref": {"signal": "logs"}},
				{"kind": "overview_bubble", "ref": {"signal": "metrics"}}
			]
		}`))
		require.NoError(t, err)
		resolved := NewResolver(ds, nil, 0).Resolve(context.Background(), spec)
		require.Len(t, resolved.Blocks, 4)
		for i := range 3 {
			assert.Equal(t, StatusOK, resolved.Blocks[i].Status)
			require.NotNil(t, resolved.Blocks[i].OverviewBubble)
			assert.Equal(t, 1, resolved.Blocks[i].OverviewBubble.BucketCount)
		}
		assert.Equal(t, StatusEmpty, resolved.Blocks[3].Status)
		assert.Contains(t, resolved.Blocks[3].Notice, "discover_telemetry")
	})

	t.Run("service_map caps nodes, sets Truncated with StatusOK, and deduplicates edges", func(t *testing.T) {
		ds := &dynamicQueryDataSource{
			stubDataSource: stubDataSource{
				rpc: map[string]json.RawMessage{
					stubKey("getStats", []any{}): json.RawMessage(`{"traces":{"lastReceived":"` + endNs + `"}}`),
					stubKey("discoverTelemetry", map[string]any{"options": map[string]any{"kind": "connections", "serviceIdentity": "id-api", "startTime": startNs, "endTime": endNs, "limit": 200}}): json.RawMessage(`{
						"rows": [[{
							"source": {"serviceIdentity": "id-api", "serviceNamespace": "", "serviceName": "api"},
							"target": {"serviceIdentity": "id-db", "serviceNamespace": "", "serviceName": "db"},
							"spanCount": 14, "traceCount": 7, "errorSpanCount": 2
						}]]
					}`),
					stubKey("discoverTelemetry", map[string]any{"options": map[string]any{"kind": "connections", "serviceIdentity": "id-db", "startTime": startNs, "endTime": endNs, "limit": 200}}): json.RawMessage(`{
						"rows": [[{
							"source": {"serviceIdentity": "id-api", "serviceNamespace": "", "serviceName": "api"},
							"target": {"serviceIdentity": "id-db", "serviceNamespace": "", "serviceName": "db"},
							"spanCount": 14, "traceCount": 7, "errorSpanCount": 2
						}]]
					}`),
				},
			},
			onQuery: func(_ string, _ uint64) (json.RawMessage, error) {
				return mustJSON(t, map[string]any{
					"columns": []queryColumn{{Name: "entry", Type: "JSON"}},
					"rows": [][]any{
						{map[string]any{"serviceIdentity": "id-api", "serviceNamespace": "", "serviceName": "api", "traceCount": 7, "spanCount": 20, "errorSpanCount": 2, "logCount": 0, "errorLogCount": 0, "metricCount": 0, "dataPointCount": 0}},
						{map[string]any{"serviceIdentity": "id-db", "serviceNamespace": "", "serviceName": "db", "traceCount": 7, "spanCount": 14, "errorSpanCount": 2, "logCount": 0, "errorLogCount": 0, "metricCount": 0, "dataPointCount": 0}},
						{map[string]any{"serviceIdentity": "id-idle", "serviceNamespace": "", "serviceName": "idle", "traceCount": 1, "spanCount": 1, "errorSpanCount": 0, "logCount": 0, "errorLogCount": 0, "metricCount": 0, "dataPointCount": 0}},
					},
					"truncated": false,
				}), nil
			},
		}
		spec, err := DecodeAndValidateSpec(json.RawMessage(`{
			"version": 1,
			"title": "Service dependencies",
			"blocks": [{"kind": "service_map", "ref": {"maxNodes": 2}, "overlay": {"focusService": "api", "orientation": "tb"}}]
		}`))
		require.NoError(t, err)
		resolved := NewResolver(ds, nil, 0).Resolve(context.Background(), spec)
		require.Len(t, resolved.Blocks, 1)
		b := resolved.Blocks[0]
		assert.Equal(t, StatusOK, b.Status)
		require.NotNil(t, b.ServiceMap)
		assert.True(t, b.ServiceMap.Truncated)
		assert.Equal(t, 3, b.ServiceMap.TotalServices)
		assert.Len(t, b.ServiceMap.Services, 2)
		assert.Len(t, b.ServiceMap.Connections, 1)
		assert.Equal(t, uint64(2), b.ServiceMap.Connections[0].ErrorSpanCount)
		assert.Contains(t, b.Summary, "showing 2 of 3 observed services")
	})
}

func TestAllBlockKindsDocumentedInGuides(t *testing.T) {
	irGuide := IRGuide()
	mcpSkillBytes, err := os.ReadFile(filepath.Join("..", "..", "plugins", "otel-desktop-viewer", "skills", "otel", "SKILL.md"))
	require.NoError(t, err)
	mcpSkill := string(mcpSkillBytes)

	kinds := []BlockKind{
		KindTraceWaterfall,
		KindMetricChart,
		KindOverviewBubble,
		KindServiceMap,
		KindEvalPareto,
		KindEvalRunTree,
		KindEvalStepChart,
	}
	for _, kind := range kinds {
		assert.Contains(t, irGuide, string(kind), "ir_guide.md must document %s", kind)
		assert.Contains(t, mcpSkill, string(kind), "plugins/otel-desktop-viewer/skills/otel/SKILL.md must document %s", kind)
	}
	assert.NotContains(t, irGuide, "\u2014")
	assert.NotContains(t, mcpSkill, "\u2014")
}

func TestClientSupportsMCPApps(t *testing.T) {
	tests := []struct {
		name   string
		params *mcp.InitializeParams
		want   bool
	}{
		{name: "nil params", params: nil, want: false},
		{name: "nil capabilities", params: &mcp.InitializeParams{}, want: false},
		{name: "empty capabilities", params: &mcp.InitializeParams{Capabilities: &mcp.ClientCapabilities{}}, want: false},
		{
			name: "extensions matching []string",
			params: &mcp.InitializeParams{Capabilities: &mcp.ClientCapabilities{
				Extensions: map[string]any{
					"io.modelcontextprotocol/ui": map[string]any{
						"mimeTypes": []string{"text/html;profile=mcp-app"},
					},
				},
			}},
			want: true,
		},
		{
			name: "extensions matching []any",
			params: &mcp.InitializeParams{Capabilities: &mcp.ClientCapabilities{
				Extensions: map[string]any{
					"io.modelcontextprotocol/ui": map[string]any{
						"mimeTypes": []any{"text/plain", "text/html;profile=mcp-app"},
					},
				},
			}},
			want: true,
		},
		{
			name: "experimental fallback",
			params: &mcp.InitializeParams{Capabilities: &mcp.ClientCapabilities{
				Experimental: map[string]any{
					"io.modelcontextprotocol/ui": map[string]any{
						"mimeTypes": []any{"text/html;profile=mcp-app"},
					},
				},
			}},
			want: true,
		},
		{
			name: "extensions empty map omits mimeTypes",
			params: &mcp.InitializeParams{Capabilities: &mcp.ClientCapabilities{
				Extensions: map[string]any{
					"io.modelcontextprotocol/ui": map[string]any{},
				},
			}},
			want: true,
		},
		{
			name: "nil entry returns false",
			params: &mcp.InitializeParams{Capabilities: &mcp.ClientCapabilities{
				Extensions: map[string]any{
					"io.modelcontextprotocol/ui": nil,
				},
			}},
			want: false,
		},
		{
			name: "non-map entry returns false",
			params: &mcp.InitializeParams{Capabilities: &mcp.ClientCapabilities{
				Extensions: map[string]any{
					"io.modelcontextprotocol/ui": true,
				},
			}},
			want: false,
		},
		{
			name: "explicit empty mimeTypes slice returns false",
			params: &mcp.InitializeParams{Capabilities: &mcp.ClientCapabilities{
				Extensions: map[string]any{
					"io.modelcontextprotocol/ui": map[string]any{
						"mimeTypes": []any{},
					},
				},
			}},
			want: false,
		},
		{
			name: "mismatched mimeTypes returns false",
			params: &mcp.InitializeParams{Capabilities: &mcp.ClientCapabilities{
				Extensions: map[string]any{
					"io.modelcontextprotocol/ui": map[string]any{
						"mimeTypes": []string{"application/json"},
					},
				},
			}},
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, clientSupportsMCPApps(tc.params))
		})
	}
}

func TestHeadlessClientHidesUIToolsAndResources(t *testing.T) {
	ds := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("getStats", map[string]any{}): json.RawMessage(`{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":0,"spanCount":0,"serviceCount":0,"errorCount":0},"logs":{"logCount":0,"errorCount":0},"metrics":{"metricCount":0,"dataPointCount":0},"evals":{"runCount":0,"caseCount":0,"resultCount":0,"errorCount":0},"rejections":[]}`),
		},
	}
	ctx := context.Background()
	srv := NewServer(ds)
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "headless-client", Version: "0.0.1"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer clientSession.Close()

	initResult := clientSession.InitializeResult()
	require.NotNil(t, initResult)
	assert.Equal(t, skills.MCPInstructionsNoUI(), initResult.Instructions)

	toolsRes, err := clientSession.ListTools(ctx, nil)
	require.NoError(t, err)
	names := make([]string, 0, len(toolsRes.Tools))
	for _, tool := range toolsRes.Tools {
		names = append(names, tool.Name)
	}
	assert.ElementsMatch(t, []string{ToolDiscover, ToolSearchTraces, ToolGetTrace, ToolSearchLogs, ToolGetLog, ToolSearchMetrics, ToolGetMetric, ToolSearchEvals, ToolGetEval, ToolQuery}, names)

	visibleToolsJSON, err := json.Marshal(toolsRes.Tools)
	require.NoError(t, err)
	t.Logf("MCP headless footprint: instructions=%d bytes, visibleTools=%d bytes, total=%d bytes (~%d tokens)",
		len(initResult.Instructions), len(visibleToolsJSON),
		len(initResult.Instructions)+len(visibleToolsJSON),
		(len(initResult.Instructions)+len(visibleToolsJSON))/4)
	assert.Less(t, len(visibleToolsJSON), 8500, "headless visible MCP tools must stay compact")

	for _, tool := range toolsRes.Tools {
		assert.NotContains(t, strings.ToLower(tool.Name), "view", "headless tool name must not use UI-only term view")
		assert.NotContains(t, tool.Description, "\u2014", "tool %s description must not contain em dashes", tool.Name)
		assert.NotContains(t, tool.Description, ";", "tool %s description must not contain semicolons", tool.Name)
		schemaRaw, mErr := json.Marshal(tool.InputSchema)
		require.NoError(t, mErr)
		var schemaMap map[string]any
		require.NoError(t, json.Unmarshal(schemaRaw, &schemaMap))
		if props, ok := schemaMap["properties"].(map[string]any); ok {
			for key := range props {
				assert.NotContains(t, strings.ToLower(key), "view", "tool %s param %s must not use UI-only term view", tool.Name, key)
			}
		}
	}

	resourcesRes, err := clientSession.ListResources(ctx, nil)
	require.NoError(t, err)
	uris := make([]string, 0, len(resourcesRes.Resources))
	for _, resource := range resourcesRes.Resources {
		uris = append(uris, resource.URI)
	}
	assert.Equal(t, []string{GuideResourceURI}, uris)

	discRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolDiscover,
		Arguments: map[string]any{},
	})
	require.NoError(t, err)
	assert.False(t, discRes.IsError)
	require.Len(t, discRes.Content, 1)
	discText, ok := discRes.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	assert.Contains(t, discText.Text, discoverNextLineNoUI)
	assert.NotContains(t, discText.Text, "draw_telemetry")

	for _, hiddenTool := range []string{ToolDraw, ToolInspectSpan, ToolInspectEvalCase, ToolInspectEvalStep, ToolFetchArrowFrame} {
		callRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
			Name:      hiddenTool,
			Arguments: map[string]any{},
		})
		require.NoError(t, err)
		assert.True(t, callRes.IsError, "headless client must not invoke %s", hiddenTool)
	}

	for _, hiddenURI := range []string{AppResourceURI, IRGuideResourceURI} {
		_, err := clientSession.ReadResource(ctx, &mcp.ReadResourceParams{URI: hiddenURI})
		require.Error(t, err, "headless client must not read %s", hiddenURI)
		assert.Contains(t, err.Error(), mcpAppsExtensionKey)
	}
	guideRes, err := clientSession.ReadResource(ctx, &mcp.ReadResourceParams{URI: GuideResourceURI})
	require.NoError(t, err)
	require.Len(t, guideRes.Contents, 1)
}

func TestArrowCacheRejectsOversizedFrameWithoutEvicting(t *testing.T) {
	cache := newArrowCache(4, 10)
	liveID, err := cache.Put([]byte("12345"))
	require.NoError(t, err)

	oversizedID, err := cache.Put([]byte("01234567890"))
	require.Error(t, err)
	assert.Empty(t, oversizedID)

	got, ok := cache.Get(liveID)
	require.True(t, ok, "live entry must survive rejected oversized Put")
	assert.Equal(t, []byte("12345"), got)

	traceID := "00000000000000000000000000000099"
	ds := &stubDataSource{
		arrow: map[string][]byte{
			stubKey("getTraceView", []any{traceID}): []byte("01234567890"),
		},
	}
	spec, err := DecodeAndValidateSpec(json.RawMessage(`{
		"version": 1,
		"title": "Oversized spill",
		"blocks": [{"kind": "trace_waterfall", "ref": {"traceId": "` + traceID + `"}}]
	}`))
	require.NoError(t, err)

	resolved := NewResolver(ds, cache, 4).Resolve(context.Background(), spec)
	require.Len(t, resolved.Blocks, 1)
	assert.Equal(t, StatusError, resolved.Blocks[0].Status)
	assert.Contains(t, resolved.Blocks[0].Notice, "exceeds cache limit")

	got, ok = cache.Get(liveID)
	require.True(t, ok, "live entry must survive resolver oversized spill")
	assert.Equal(t, []byte("12345"), got)
}

func TestInspectSpanChecksBase64EncodedLength(t *testing.T) {
	traceID := "00000000000000000000000000000002"
	spanID := "0000000000000003"
	boundarySpan := []byte("012345678901234") // raw len 15 <= 16, base64 len 20 > 16
	ds := &stubDataSource{
		arrow: map[string][]byte{
			stubKey("getSpan", map[string]any{"traceId": traceID, "spanId": spanID}): boundarySpan,
		},
	}

	ctx := context.Background()
	srv := NewServer(ds, WithMaxInlineBytes(16))
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, uiClientOptions())
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer clientSession.Close()

	res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectSpan,
		Arguments: map[string]any{"traceId": traceID, "spanId": spanID},
	})
	require.NoError(t, err)
	assert.False(t, res.IsError)
	sc, ok := res.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(EncodingArrowHandle), sc["encoding"])
	handleID, ok := sc["spanHandleId"].(string)
	require.True(t, ok)
	require.NotEmpty(t, handleID)

	fetchRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolFetchArrowFrame,
		Arguments: map[string]any{"handleId": handleID},
	})
	require.NoError(t, err)
	assert.False(t, fetchRes.IsError)
	fetchMap, ok := fetchRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, base64.StdEncoding.EncodeToString(boundarySpan), fetchMap["frame"])
}

func TestSharedServerDoesNotMutateListResultsAcrossClients(t *testing.T) {
	ctx := context.Background()
	srv := NewServer(&stubDataSource{})

	headlessClientCT, headlessClientST := mcp.NewInMemoryTransports()
	headlessSS, err := srv.Connect(ctx, headlessClientST, nil)
	require.NoError(t, err)
	defer headlessSS.Close()
	headlessClient := mcp.NewClient(&mcp.Implementation{Name: "headless", Version: "0.0.1"}, nil)
	headlessCS, err := headlessClient.Connect(ctx, headlessClientCT, nil)
	require.NoError(t, err)
	defer headlessCS.Close()

	uiClientCT, uiClientST := mcp.NewInMemoryTransports()
	uiSS, err := srv.Connect(ctx, uiClientST, nil)
	require.NoError(t, err)
	defer uiSS.Close()
	uiClient := mcp.NewClient(&mcp.Implementation{Name: "ui", Version: "0.0.1"}, uiClientOptions())
	uiCS, err := uiClient.Connect(ctx, uiClientCT, nil)
	require.NoError(t, err)
	defer uiCS.Close()

	headlessTools, err := headlessCS.ListTools(ctx, nil)
	require.NoError(t, err)
	assert.Len(t, headlessTools.Tools, 10)

	uiTools, err := uiCS.ListTools(ctx, nil)
	require.NoError(t, err)
	assert.Len(t, uiTools.Tools, 15)

	headlessResources, err := headlessCS.ListResources(ctx, nil)
	require.NoError(t, err)
	assert.Len(t, headlessResources.Resources, 1)

	uiResources, err := uiCS.ListResources(ctx, nil)
	require.NoError(t, err)
	assert.Len(t, uiResources.Resources, 3)

	assert.False(t, sessionSupportsUI(&mcp.CallToolRequest{}))
}

func TestInspectEvalIDLengthValidation(t *testing.T) {
	ctx := context.Background()
	srv := NewServer(&stubDataSource{})
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, uiClientOptions())
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer clientSession.Close()

	tooLong := strings.Repeat("x", MaxEvalCaseIDLength+1)
	caseRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalCase,
		Arguments: map[string]any{"runIds": []any{"55555555-5555-5555-5555-555555555551"}, "caseId": tooLong},
	})
	require.NoError(t, err)
	assert.True(t, caseRes.IsError)
	assert.Contains(t, textFromCallResult(t, caseRes), "caseId:")

	stepRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolInspectEvalStep,
		Arguments: map[string]any{"stepId": tooLong},
	})
	require.NoError(t, err)
	assert.True(t, stepRes.IsError)
	assert.Contains(t, textFromCallResult(t, stepRes), "stepId:")
}

type arrowErrStubDataSource struct {
	stubDataSource
	arrowErr map[string]error
}

func (a *arrowErrStubDataSource) ReadArrow(ctx context.Context, method string, params any) ([]byte, int64, error) {
	if err, ok := a.arrowErr[stubKey(method, params)]; ok {
		return nil, 0, err
	}
	return a.stubDataSource.ReadArrow(ctx, method, params)
}

func TestIsNotFoundErrorOnlyMatchesSentinel(t *testing.T) {
	assert.True(t, isNotFoundError(ErrNotFound))
	assert.True(t, isNotFoundError(errors.Join(errors.New("context"), ErrNotFound)))
	assert.False(t, isNotFoundError(errors.New("Binder Error: column not found")))
	assert.False(t, isNotFoundError(errors.New("Catalog Error: table foo does not exist")))
	assert.False(t, isNotFoundError(nil))

	traceID := "00000000000000000000000000000077"
	ds := &arrowErrStubDataSource{
		arrowErr: map[string]error{
			stubKey("getTraceView", []any{traceID}): errors.New("Binder Error: column not found"),
		},
	}
	spec, err := DecodeAndValidateSpec(json.RawMessage(`{
		"version": 1,
		"title": "SQL error not masked",
		"blocks": [{"kind": "trace_waterfall", "ref": {"traceId": "` + traceID + `"}}]
	}`))
	require.NoError(t, err)

	resolved := NewResolver(ds, nil, defaultMaxInlineBytes).Resolve(context.Background(), spec)
	require.Len(t, resolved.Blocks, 1)
	assert.Equal(t, StatusError, resolved.Blocks[0].Status)
	assert.Contains(t, resolved.Blocks[0].Notice, "column not found")
}

func TestNormalizeHexIDCanonicalUUIDDashes(t *testing.T) {
	got, err := normalizeHexID("11111111-2222-3333-4444-555555555555", 32)
	require.NoError(t, err)
	assert.Equal(t, "11111111222233334444555555555555", got)

	gotBare, err := normalizeHexID("11111111222233334444555555555555", 32)
	require.NoError(t, err)
	assert.Equal(t, "11111111222233334444555555555555", gotBare)

	for _, bad := range []string{
		"1111111-12222-3333-4444-555555555555",
		"11111111-22223333-4444-555555555555",
		"1111111122223333444455555555555-5",
		"11111111--2222-3333-4444-55555555555",
		"1111-1111-2222-3333-4444-5555-555555",
	} {
		_, err := normalizeHexID(bad, 32)
		assert.Error(t, err, "expected %q to be rejected", bad)
	}
}

type tzCaptureDataSource struct {
	mu      sync.Mutex
	offsets []int64
}

func (d *tzCaptureDataSource) CallRPC(_ context.Context, method string, params any) (json.RawMessage, error) {
	if method == "getMetric" {
		return json.RawMessage(`{
			"metricRef":"11111111-2222-3333-4444-555555555555",
			"name":"req.count",
			"unit":"{req}",
			"metricType":"Sum",
			"aggregationTemporalityCode":1,
			"resource":{"attributes":{"service.name":"svc"}},
			"series":[{"seriesRef":"aaaaaaaa-0000-0000-0000-000000000001","datapointCount":5}]
		}`), nil
	}
	return nil, ErrNotFound
}

func (d *tzCaptureDataSource) ReadArrow(_ context.Context, method string, params any) ([]byte, int64, error) {
	if method == "getMetricView" {
		m := params.(map[string]any)
		d.mu.Lock()
		d.offsets = append(d.offsets, m["tzOffsetNs"].(int64))
		d.mu.Unlock()
		return []byte("metric-frame"), 1, nil
	}
	return nil, 0, ErrNotFound
}

func TestResolverLocalTimezoneDynamicAndRaceFree(t *testing.T) {
	winter := time.Date(2026, time.January, 15, 12, 0, 0, 0, time.Local)
	summer := time.Date(2026, time.July, 15, 12, 0, 0, 0, time.Local)
	_, winterOffset := winter.Zone()
	_, summerOffset := summer.Zone()

	var current atomic.Int64
	current.Store(winter.UnixNano())
	ds := &tzCaptureDataSource{}
	resolver := NewResolver(ds, nil, defaultMaxInlineBytes)
	resolver.SetLocalTimezone(true)
	resolver.now = func() time.Time { return time.Unix(0, current.Load()).In(time.Local) }

	spec, err := DecodeAndValidateSpec(json.RawMessage(`{
		"version": 1,
		"title": "TZ test",
		"blocks": [{"kind": "metric_chart", "ref": {"metricRef": "11111111-2222-3333-4444-555555555555"}}]
	}`))
	require.NoError(t, err)

	_ = resolver.Resolve(context.Background(), spec)
	current.Store(summer.UnixNano())
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = resolver.Resolve(context.Background(), spec)
		}()
	}
	wg.Wait()

	ds.mu.Lock()
	defer ds.mu.Unlock()
	require.Len(t, ds.offsets, 5)
	assert.Contains(t, ds.offsets, int64(winterOffset)*1_000_000_000)
	assert.Contains(t, ds.offsets, int64(summerOffset)*1_000_000_000)
}

type secondaryErrDataSource struct {
	stubDataSource
	rpcErr   map[string]error
	arrowErr map[string]error
}

func (s *secondaryErrDataSource) CallRPC(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if err, ok := s.rpcErr[stubKey(method, params)]; ok {
		return nil, err
	}
	return s.stubDataSource.CallRPC(ctx, method, params)
}

func (s *secondaryErrDataSource) ReadArrow(ctx context.Context, method string, params any) ([]byte, int64, error) {
	if err, ok := s.arrowErr[stubKey(method, params)]; ok {
		return nil, 0, err
	}
	return s.stubDataSource.ReadArrow(ctx, method, params)
}

func TestResolveSurfacesSecondaryFetchErrorsAsNotice(t *testing.T) {
	traceID := "00000000000000000000000000000088"
	metricRef := "11111111-2222-3333-4444-555555555588"
	series1 := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeee88"

	ds := &secondaryErrDataSource{
		stubDataSource: stubDataSource{
			arrow: map[string][]byte{
				stubKey("getTraceView", []any{traceID}): []byte("trace-frame"),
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
				}): []byte("metric-frame"),
			},
			rpc: map[string]json.RawMessage{
				stubKey("getMetric", []any{metricRef}): json.RawMessage(`{
					"metricRef":"` + metricRef + `",
					"name":"latency",
					"unit":"ms",
					"metricType":"Histogram",
					"aggregationTemporalityCode":1,
					"resource":{"attributes":{"service.name":"api"}},
					"series":[{"seriesRef":"` + series1 + `","datapointCount":10}]
				}`),
			},
		},
		rpcErr: map[string]error{
			stubKey("getTraceOverview", []any{traceID}): errors.New("overview rpc boom"),
		},
		arrowErr: map[string]error{
			stubKey("getTraceLogSummaries", []any{traceID}): errors.New("logs arrow boom"),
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
			}): errors.New("agg boom"),
			stubKey("getMetricAggregateView", map[string]any{
				"metricRef":     metricRef,
				"startTime":     nil,
				"endTime":       nil,
				"targetBuckets": int64(1),
				"seriesRefs":    []string{series1},
				"quantiles":     defaultHistogramQuantiles,
				"tzOffsetNs":    int64(0),
				"viewBuckets":   int64(0),
			}): errors.New("summary boom"),
		},
	}

	spec, err := DecodeAndValidateSpec(json.RawMessage(`{
		"version": 1,
		"title": "Secondary errors",
		"blocks": [
			{"kind": "trace_waterfall", "ref": {"traceId": "` + traceID + `", "includeLogs": true}},
			{"kind": "metric_chart", "ref": {"metricRef": "` + metricRef + `"}}
		]
	}`))
	require.NoError(t, err)

	resolved := NewResolver(ds, nil, defaultMaxInlineBytes).Resolve(context.Background(), spec)
	require.Len(t, resolved.Blocks, 2)
	assert.Equal(t, StatusOK, resolved.Blocks[0].Status)
	assert.Contains(t, resolved.Blocks[0].Notice, "overview rpc boom")
	assert.Contains(t, resolved.Blocks[0].Notice, "logs arrow boom")
	assert.Equal(t, StatusOK, resolved.Blocks[1].Status)
	assert.Contains(t, resolved.Blocks[1].Notice, "agg boom")
	assert.Contains(t, resolved.Blocks[1].Notice, "summary boom")
}

type parallelConnDataSource struct {
	stubDataSource
	nodes       []map[string]any
	inFlight    atomic.Int32
	maxInFlight atomic.Int32
}

func (p *parallelConnDataSource) CallRPC(_ context.Context, method string, params any) (json.RawMessage, error) {
	if method == "getStats" {
		return json.RawMessage(`{"traces":{"lastReceived":"1790935200000000000"}}`), nil
	}
	if method == "query" {
		rows := make([][]any, len(p.nodes))
		for i, n := range p.nodes {
			rows[i] = []any{n}
		}
		return json.Marshal(map[string]any{
			"columns":   []queryColumn{{Name: "entry", Type: "JSON"}},
			"rows":      rows,
			"truncated": false,
		})
	}
	if method == "discoverTelemetry" {
		cur := p.inFlight.Add(1)
		for {
			prev := p.maxInFlight.Load()
			if cur <= prev || p.maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		p.inFlight.Add(-1)

		opts := params.(map[string]any)["options"].(map[string]any)
		svcID := opts["serviceIdentity"].(string)
		if svcID == "id-0" {
			return json.RawMessage(`{"rows":[[{"source":{"serviceIdentity":"id-0","serviceName":"svc-0"},"target":{"serviceIdentity":"id-1","serviceName":"svc-1"},"spanCount":5,"traceCount":2,"errorSpanCount":0}]]}`), nil
		}
		return json.RawMessage(`{"rows":[]}`), nil
	}
	return nil, ErrNotFound
}

func TestResolveServiceMapBoundedConcurrency(t *testing.T) {
	nodes := make([]map[string]any, 10)
	for i := range nodes {
		nodes[i] = map[string]any{
			"serviceIdentity": fmt.Sprintf("id-%d", i),
			"serviceName":     fmt.Sprintf("svc-%d", i),
			"spanCount":       10 - i,
		}
	}
	ds := &parallelConnDataSource{nodes: nodes}
	spec, err := DecodeAndValidateSpec(json.RawMessage(`{
		"version": 1,
		"title": "Bounded service map",
		"blocks": [{"kind": "service_map", "ref": {"maxNodes": 10}}]
	}`))
	require.NoError(t, err)

	resolved := NewResolver(ds, nil, 0).Resolve(context.Background(), spec)
	require.Len(t, resolved.Blocks, 1)
	b := resolved.Blocks[0]
	assert.Equal(t, StatusOK, b.Status)
	require.NotNil(t, b.ServiceMap)
	assert.Len(t, b.ServiceMap.Services, 10)
	assert.Len(t, b.ServiceMap.Connections, 1)
	peak := ds.maxInFlight.Load()
	assert.GreaterOrEqual(t, peak, int32(2), "expected parallel connection discovery")
	assert.LessOrEqual(t, peak, int32(maxServiceMapConcurrency), "must bound connection discovery concurrency")
}

func TestResolvedBlocksOmitNilOverlay(t *testing.T) {
	var (
		traceOverlay     *TraceWaterfallOverlay
		metricOverlay    *MetricChartOverlay
		serviceOverlay   *ServiceMapOverlay
		paretoOverlay    *EvalParetoOverlay
		runTreeOverlay   *EvalRunTreeOverlay
		stepChartOverlay *EvalStepChartOverlay
	)
	cases := []struct {
		kind    BlockKind
		overlay any
	}{
		{KindTraceWaterfall, optionalOverlay(traceOverlay)},
		{KindMetricChart, optionalOverlay(metricOverlay)},
		{KindServiceMap, optionalOverlay(serviceOverlay)},
		{KindEvalPareto, optionalOverlay(paretoOverlay)},
		{KindEvalRunTree, optionalOverlay(runTreeOverlay)},
		{KindEvalStepChart, optionalOverlay(stepChartOverlay)},
	}
	for _, tc := range cases {
		t.Run(string(tc.kind), func(t *testing.T) {
			raw := mustJSON(t, ResolvedBlock{
				ID:      "b1",
				Kind:    tc.kind,
				Status:  StatusEmpty,
				Summary: "Empty",
				Overlay: tc.overlay,
			})
			assert.NotContains(t, string(raw), `"overlay"`)
		})
	}

	spec, err := DecodeAndValidateSpec(json.RawMessage(`{
		"version": 1,
		"title": "Pareto without overlay",
		"blocks": [{"kind": "eval_pareto", "ref": {}}]
	}`))
	require.NoError(t, err)
	resolved := NewResolver(&stubDataSource{}, nil, 0).Resolve(context.Background(), spec)
	raw := mustJSON(t, resolved)
	assert.NotContains(t, string(raw), `"overlay"`)
}

func TestAllToolsDeclareReadOnlyAnnotations(t *testing.T) {
	ctx := context.Background()
	srv := NewServer(&stubDataSource{})
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "ui-client", Version: "0.0.1"}, uiClientOptions())
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer clientSession.Close()

	toolsRes, err := clientSession.ListTools(ctx, nil)
	require.NoError(t, err)
	require.Len(t, toolsRes.Tools, 15)
	for _, tool := range toolsRes.Tools {
		require.NotNil(t, tool.Annotations, "tool %s missing annotations", tool.Name)
		assert.True(t, tool.Annotations.ReadOnlyHint, "tool %s must be read-only", tool.Name)
		assert.True(t, tool.Annotations.IdempotentHint, "tool %s must be idempotent", tool.Name)
		require.NotNil(t, tool.Annotations.DestructiveHint, "tool %s missing destructiveHint", tool.Name)
		assert.False(t, *tool.Annotations.DestructiveHint, "tool %s must not be destructive", tool.Name)
		require.NotNil(t, tool.Annotations.OpenWorldHint, "tool %s missing openWorldHint", tool.Name)
		assert.False(t, *tool.Annotations.OpenWorldHint, "tool %s must be closed-world", tool.Name)
	}
}

func TestQueryToolErrorHint(t *testing.T) {
	for _, tc := range []struct {
		name      string
		statement string
		msg       string
		want      string
	}{
		{
			name:      "WITHIN GROUP syntax error suggests quantile_cont",
			statement: "select quantile_cont(0.95) within group (order by dur) from logs",
			msg:       `Parser Error: syntax error at or near "within"`,
			want:      "Hint: DuckDB uses quantile_cont(expr, 0.95) instead of WITHIN GROUP (do not use approx_quantile for exact quantiles). " + querySchemaGuideSuffix,
		},
		{
			name:      "metric_series service_name binder error suggests metrics join",
			statement: "select * from metric_series where service_name = 'api'",
			msg:       `Binder Error: Referenced column "service_name" not found in FROM clause!`,
			want:      "Hint: metric_series has no service_name column. Join metrics m on m.id = metric_series.metric_id. " + querySchemaGuideSuffix,
		},
		{
			name:      "epoch_ns overload error emits timestamp hint",
			statement: "select epoch_ns('2026-10-19T18:00:00Z')",
			msg:       `Binder Error: Could not choose a best candidate function for the function call "epoch_ns(STRING_LITERAL)".`,
			want:      "Hint: timestamps are ubigint nanoseconds. Use epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint. " + querySchemaGuideSuffix,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, queryToolErrorHint(tc.statement, errString(tc.msg)))
		})
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}
