package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
				"quantiles":            viewerquery.DefaultMetricQuantiles,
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
				"quantiles":          viewerquery.DefaultMetricQuantiles,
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
				"quantiles":     viewerquery.DefaultMetricQuantiles,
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
				"quantiles":          viewerquery.DefaultMetricQuantiles,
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
					"quantiles":            viewerquery.DefaultMetricQuantiles,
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
				"quantiles":          viewerquery.DefaultMetricQuantiles,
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
				"quantiles":     viewerquery.DefaultMetricQuantiles,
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
