package server

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/rpc"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/storetest"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/mcpserver"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/CtrlSpice/otel-desktop-viewer/skills"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.uber.org/zap"
	"golang.org/x/exp/jsonrpc2"
)

func httpUIClientOptions() *mcp.ClientOptions {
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

func TestMCPStreamableHTTPEndToEnd(t *testing.T) {
	testServer, str, teardown := setupServerWithStore(t)
	defer teardown()

	trace1 := [16]byte{15: 1}
	trace2 := [16]byte{15: 2}
	data := ptrace.NewTraces()
	addSpan := func(tid [16]byte, service, name string, sid, pid byte, start, end uint64, status ptrace.StatusCode) {
		rs := data.ResourceSpans().AppendEmpty()
		rs.Resource().Attributes().PutStr("service.name", service)
		span := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
		span.SetTraceID(tid)
		span.SetSpanID([8]byte{7: sid})
		if pid != 0 {
			span.SetParentSpanID([8]byte{7: pid})
		}
		span.SetName(name)
		span.SetStartTimestamp(pcommon.Timestamp(start))
		span.SetEndTimestamp(pcommon.Timestamp(end))
		span.Status().SetCode(status)
		span.Attributes().PutStr("http.route", "/checkout")
	}
	addSpan(trace1, "checkout", "POST /checkout", 1, 0, 1_000_000_000, 1_200_000_000, ptrace.StatusCodeOk)
	addSpan(trace2, "checkout", "POST /checkout", 1, 0, 2_000_000_000, 2_800_000_000, ptrace.StatusCodeError)
	addSpan(trace2, "db", "db.query", 2, 1, 2_100_000_000, 2_600_000_000, ptrace.StatusCodeError)
	sealed := redactiontest.SealTraces(t, data)
	require.NoError(t, str.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(context.Background(), conn, sealed)
		return err
	}))

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-http-client", Version: "0.0.1"}, httpUIClientOptions())
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: testServer.URL + "/mcp",
	}, nil)
	require.NoError(t, err)
	defer session.Close()

	// Verify startup instructions, tools, and metadata.
	assert.NotEmpty(t, session.InitializeResult().Instructions)
	toolsRes, err := session.ListTools(ctx, nil)
	require.NoError(t, err)
	byName := make(map[string]*mcp.Tool, len(toolsRes.Tools))
	for _, tool := range toolsRes.Tools {
		byName[tool.Name] = tool
	}
	illustrate := byName[mcpserver.ToolDraw]
	require.NotNil(t, illustrate)
	assert.Nil(t, illustrate.OutputSchema)
	uiMeta, ok := illustrate.Meta["ui"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, mcpserver.AppResourceURI, uiMeta["resourceUri"])

	discover := byName[mcpserver.ToolDiscover]
	require.NotNil(t, discover)
	assert.Nil(t, discover.Meta["ui"])

	queryTool := byName[mcpserver.ToolQuery]
	require.NotNil(t, queryTool)
	assert.Nil(t, queryTool.Meta["ui"])

	inspectTool := byName[mcpserver.ToolInspectSpan]
	require.NotNil(t, inspectTool)
	inspectUI, ok := inspectTool.Meta["ui"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, []any{"app"}, inspectUI["visibility"])

	// Verify progressive-disclosure resources and MCP App HTML resource.
	appRes, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: mcpserver.AppResourceURI})
	require.NoError(t, err)
	require.Len(t, appRes.Contents, 1)
	assert.Equal(t, "text/html;profile=mcp-app", appRes.Contents[0].MIMEType)
	assert.Contains(t, appRes.Contents[0].Text, "<html")

	guideRes, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: mcpserver.GuideResourceURI})
	require.NoError(t, err)
	require.Len(t, guideRes.Contents, 1)
	assert.Contains(t, guideRes.Contents[0].Text, "query_telemetry")
	assert.NotContains(t, guideRes.Contents[0].Text, "otel-desktop-viewer ")

	irGuideRes, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: mcpserver.IRGuideResourceURI})
	require.NoError(t, err)
	require.Len(t, irGuideRes.Contents, 1)
	assert.Contains(t, irGuideRes.Contents[0].Text, "trace_waterfall")

	// Call draw_telemetry with real DuckDB traces.
	t1Hex := "00000000000000000000000000000001"
	t2Hex := "00000000000000000000000000000002"
	callRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: mcpserver.ToolDraw,
		Arguments: map[string]any{
			"version": 1,
			"title":   "Checkout slowdown",
			"mode":    "stack",
			"blocks": []any{
				map[string]any{
					"kind":  "trace_waterfall",
					"title": "Healthy trace",
					"ref":   map[string]any{"traceId": t1Hex},
				},
				map[string]any{
					"kind":  "trace_waterfall",
					"title": "Slow trace",
					"ref":   map[string]any{"traceId": t2Hex},
					"overlay": map[string]any{
						"highlightSpanIds": []any{"0000000000000002"},
					},
				},
			},
		},
	})
	require.NoError(t, err)
	assert.False(t, callRes.IsError)
	require.NotEmpty(t, callRes.Content)

	rawSC, err := json.Marshal(callRes.StructuredContent)
	require.NoError(t, err)
	var resolved mcpserver.ResolvedIllustration
	require.NoError(t, json.Unmarshal(rawSC, &resolved))
	require.Len(t, resolved.Blocks, 2)
	assert.Equal(t, mcpserver.StatusOK, resolved.Blocks[0].Status)
	assert.Equal(t, mcpserver.StatusOK, resolved.Blocks[1].Status)
	require.NotNil(t, resolved.Blocks[1].TraceWaterfall)
	decodedArrow, err := base64.StdEncoding.DecodeString(resolved.Blocks[1].TraceWaterfall.TraceFrame)
	require.NoError(t, err)
	assert.NotEmpty(t, decodedArrow)

	// Call app-only inspect_span tool.
	spanRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: mcpserver.ToolInspectSpan,
		Arguments: map[string]any{
			"traceId": t2Hex,
			"spanId":  "0000000000000002",
		},
	})
	require.NoError(t, err)
	assert.False(t, spanRes.IsError)
	spanMap, ok := spanRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(mcpserver.EncodingArrowBase64), spanMap["encoding"])
	spanFrame, ok := spanMap["spanFrame"].(string)
	require.True(t, ok)
	decodedSpanArrow, err := base64.StdEncoding.DecodeString(spanFrame)
	require.NoError(t, err)
	assert.NotEmpty(t, decodedSpanArrow)
}

func TestMCPStreamableHTTPMetricChartEndToEnd(t *testing.T) {
	testServer, str, teardown := setupServerWithStore(t)
	defer teardown()

	md := pmetric.NewMetrics()
	rm := md.ResourceMetrics().AppendEmpty()
	rm.Resource().Attributes().PutStr("service.name", "checkout")
	sm := rm.ScopeMetrics().AppendEmpty()

	// Scalar Sum with two series.
	sumMetric := sm.Metrics().AppendEmpty()
	sumMetric.SetName("http.server.requests")
	sumMetric.SetUnit("{request}")
	sum := sumMetric.SetEmptySum()
	sum.SetIsMonotonic(true)
	sum.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
	for i := range 3 {
		for _, route := range []string{"/checkout", "/cart"} {
			dp := sum.DataPoints().AppendEmpty()
			dp.SetStartTimestamp(pcommon.Timestamp(1_700_000_000_000_000_000))
			dp.SetTimestamp(pcommon.Timestamp(1_700_000_000_000_000_000 + uint64(i+1)*60_000_000_000))
			dp.SetIntValue(int64((i + 1) * 20))
			dp.Attributes().PutStr("http.route", route)
		}
	}

	// Histogram with explicit buckets.
	histMetric := sm.Metrics().AppendEmpty()
	histMetric.SetName("http.server.request.duration")
	histMetric.SetUnit("ms")
	hist := histMetric.SetEmptyHistogram()
	hist.SetAggregationTemporality(pmetric.AggregationTemporalityDelta)
	for i := range 3 {
		dp := hist.DataPoints().AppendEmpty()
		dp.SetStartTimestamp(pcommon.Timestamp(1_700_000_000_000_000_000 + uint64(i)*60_000_000_000))
		dp.SetTimestamp(pcommon.Timestamp(1_700_000_000_000_000_000 + uint64(i+1)*60_000_000_000))
		dp.ExplicitBounds().FromRaw([]float64{50, 100, 250})
		dp.BucketCounts().FromRaw([]uint64{4, 8, 3, 1})
		dp.SetCount(16)
		dp.SetSum(1620)
		dp.SetMin(12)
		dp.SetMax(310)
		dp.Attributes().PutStr("http.route", "/checkout")
	}

	sealed := redactiontest.SealMetrics(t, md)
	require.NoError(t, str.WithConn(func(conn driver.Conn) error {
		_, err := metrics.IngestReport(context.Background(), conn, sealed)
		return err
	}))

	// Look up minted metricRefs from the store via SQL in test.
	var sumRef, histRef string
	require.NoError(t, str.WithDBRead(func(db *sql.DB) error {
		if err := db.QueryRow(`select id::varchar from metrics where name = 'http.server.requests'`).Scan(&sumRef); err != nil {
			return err
		}
		return db.QueryRow(`select id::varchar from metrics where name = 'http.server.request.duration'`).Scan(&histRef)
	}))

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-http-client", Version: "0.0.1"}, httpUIClientOptions())
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: testServer.URL + "/mcp",
	}, nil)
	require.NoError(t, err)
	defer session.Close()

	callRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: mcpserver.ToolDraw,
		Arguments: map[string]any{
			"version": 1,
			"title":   "Checkout traffic and latency",
			"mode":    "tabs",
			"blocks": []any{
				map[string]any{
					"kind":    "metric_chart",
					"title":   "Request rate",
					"ref":     map[string]any{"metricRef": sumRef},
					"overlay": map[string]any{"view": "rate"},
				},
				map[string]any{
					"kind":    "metric_chart",
					"title":   "Latency heatmap",
					"ref":     map[string]any{"metricRef": histRef},
					"overlay": map[string]any{"view": "heatmap"},
				},
			},
		},
	})
	require.NoError(t, err)
	assert.False(t, callRes.IsError)

	rawSC, err := json.Marshal(callRes.StructuredContent)
	require.NoError(t, err)
	var resolved mcpserver.ResolvedIllustration
	require.NoError(t, json.Unmarshal(rawSC, &resolved))
	require.Len(t, resolved.Blocks, 2)

	// Block 1: scalar Sum with 2 series has both metricFrame and aggregateFrame.
	bSum := resolved.Blocks[0]
	require.Equal(t, mcpserver.StatusOK, bSum.Status, "sum notice: %s", bSum.Notice)
	require.NotNil(t, bSum.MetricChart)
	assert.Equal(t, "http.server.requests", bSum.MetricChart.Name)
	assert.Equal(t, "Sum", bSum.MetricChart.MetricType)
	assert.Equal(t, "Cumulative", bSum.MetricChart.AggregationTemporality)
	assert.Equal(t, "checkout", bSum.MetricChart.ServiceName)
	assert.Equal(t, 2, bSum.MetricChart.SeriesCount)
	decodedSum, err := base64.StdEncoding.DecodeString(bSum.MetricChart.MetricFrame)
	require.NoError(t, err)
	assert.NotEmpty(t, decodedSum)
	decodedSumAgg, err := base64.StdEncoding.DecodeString(bSum.MetricChart.AggregateFrame)
	require.NoError(t, err)
	assert.NotEmpty(t, decodedSumAgg)

	// Block 2: Histogram has metricFrame, bucketed aggregateFrame, and whole-window aggregateSummaryFrame.
	bHist := resolved.Blocks[1]
	assert.Equal(t, mcpserver.StatusOK, bHist.Status)
	require.NotNil(t, bHist.MetricChart)
	assert.Equal(t, "http.server.request.duration", bHist.MetricChart.Name)
	assert.Equal(t, "Histogram", bHist.MetricChart.MetricType)
	assert.Equal(t, "Delta", bHist.MetricChart.AggregationTemporality)
	decodedHist, err := base64.StdEncoding.DecodeString(bHist.MetricChart.MetricFrame)
	require.NoError(t, err)
	assert.NotEmpty(t, decodedHist)
	decodedHistAgg, err := base64.StdEncoding.DecodeString(bHist.MetricChart.AggregateFrame)
	require.NoError(t, err)
	assert.NotEmpty(t, decodedHistAgg)
	decodedHistSummary, err := base64.StdEncoding.DecodeString(bHist.MetricChart.AggregateSummaryFrame)
	require.NoError(t, err)
	assert.NotEmpty(t, decodedHistSummary)
}

func TestMCPStreamableHTTPDiscoverAndQuery(t *testing.T) {
	testServer, str, teardown := setupServerWithStore(t)
	defer teardown()

	trace1 := [16]byte{15: 1}
	spanData := ptrace.NewTraces()
	rs := spanData.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "checkout")
	sp := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp.SetTraceID(trace1)
	sp.SetSpanID([8]byte{7: 1})
	sp.SetName("POST /checkout")
	sp.SetStartTimestamp(pcommon.Timestamp(1_700_000_000_000_000_000))
	sp.SetEndTimestamp(pcommon.Timestamp(1_700_000_000_250_000_000))
	sp.Status().SetCode(ptrace.StatusCodeError)
	sp.Attributes().PutStr("http.route", "/checkout")
	sealedSpans := redactiontest.SealTraces(t, spanData)
	require.NoError(t, str.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(context.Background(), conn, sealedSpans)
		return err
	}))

	md := pmetric.NewMetrics()
	rm := md.ResourceMetrics().AppendEmpty()
	rm.Resource().Attributes().PutStr("service.name", "checkout")
	sm := rm.ScopeMetrics().AppendEmpty()
	sumMetric := sm.Metrics().AppendEmpty()
	sumMetric.SetName("http.server.requests")
	sumMetric.SetUnit("{request}")
	sum := sumMetric.SetEmptySum()
	sum.SetIsMonotonic(true)
	sum.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
	dp := sum.DataPoints().AppendEmpty()
	dp.SetStartTimestamp(pcommon.Timestamp(1_700_000_000_000_000_000))
	dp.SetTimestamp(pcommon.Timestamp(1_700_000_060_000_000_000))
	dp.SetIntValue(42)
	sealedMetrics := redactiontest.SealMetrics(t, md)
	require.NoError(t, str.WithConn(func(conn driver.Conn) error {
		_, err := metrics.IngestReport(context.Background(), conn, sealedMetrics)
		return err
	}))

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-http-client", Version: "0.0.1"}, httpUIClientOptions())
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: testServer.URL + "/mcp",
	}, nil)
	require.NoError(t, err)
	defer session.Close()

	// Exercise discover_telemetry against real DuckDB spans and metrics.
	discRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      mcpserver.ToolDiscover,
		Arguments: map[string]any{"serviceName": "checkout"},
	})
	require.NoError(t, err)
	assert.False(t, discRes.IsError)
	require.NotEmpty(t, discRes.Content)
	discText, ok := discRes.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	assert.Contains(t, discText.Text, "1 traces, 1 spans, 1 errors (1 services)")
	assert.Contains(t, discText.Text, "1 metrics, 1 datapoints")
	assert.Contains(t, discText.Text, "00000000000000000000000000000001")
	assert.Contains(t, discText.Text, "POST /checkout")
	assert.Contains(t, discText.Text, "http.server.requests")
	assert.Contains(t, discText.Text, "draw_telemetry")

	// Exercise query_telemetry read-only SELECT against real DuckDB data.
	queryRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: mcpserver.ToolQuery,
		Arguments: map[string]any{
			"sql": "select service_name, name, otel_value_text(attributes['http.route']) as route from spans",
		},
	})
	require.NoError(t, err)
	assert.False(t, queryRes.IsError)
	require.NotEmpty(t, queryRes.Content)
	queryText, ok := queryRes.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	assert.Contains(t, queryText.Text, "service_name")
	assert.Contains(t, queryText.Text, "checkout")
	assert.Contains(t, queryText.Text, "POST /checkout")
	assert.Contains(t, queryText.Text, "/checkout")

	// Confirm mutating SQL is rejected in read-only mode.
	for _, stmt := range []string{
		"DROP TABLE spans",
		"INSERT INTO spans (name) VALUES ('bad')",
	} {
		mutRes, mutErr := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      mcpserver.ToolQuery,
			Arguments: map[string]any{"sql": stmt},
		})
		require.NoError(t, mutErr)
		assert.True(t, mutRes.IsError, "expected read-only rejection for %s", stmt)
		require.NotEmpty(t, mutRes.Content)
		mutText, ok := mutRes.Content[0].(*mcp.TextContent)
		require.True(t, ok)
		assert.Contains(t, mutText.Text, "one read-only SELECT, SHOW, or DESCRIBE statement")
	}
}

func TestMCPStreamableHTTPEvalsEndToEnd(t *testing.T) {
	testServer, str, teardown := setupServerWithStore(t)
	defer teardown()

	redactor, err := redaction.Default()
	require.NoError(t, err)

	sharedCaseID := "case-shared"
	ingestRun := func(evalID, name, model string, score float64, passed bool, cost float64, tokens uint64) string {
		status := "failed"
		if passed {
			status = "passed"
		}
		batch := evals.ExperimentBatch{
			Evaluation:        "orca-bench",
			Name:              name,
			Source:            "harbor",
			SourceEvalID:      strPtrEval(evalID),
			Model:             strPtrEval(model),
			ObservedTimestamp: 1700000000000000000,
			StartTime:         u64PtrEval(1700000000000000000),
			EndTime:           u64PtrEval(1700000005000000000),
			Duration:          u64PtrEval(5000000000),
			CostCurrency:      strPtrEval("USD"),
			Results: []evals.ResultInput{
				{
					Case: evals.CaseInput{
						SourceCaseID: &sharedCaseID,
						Ordinal:      u64PtrEval(1),
						Name:         strPtrEval("Shared Case"),
						Input:        evals.MapValue(map[string]evals.Value{"prompt": evals.StringValue("Investigate error")}),
						Target:       evals.MapValue(map[string]evals.Value{"answer": evals.StringValue("oom")}),
					},
					SourceResultID:    strPtrEval("res-1"),
					RepeatIndex:       u64PtrEval(0),
					Ordinal:           u64PtrEval(1),
					Status:            strPtrEval(status),
					ObservedTimestamp: u64PtrEval(1700000000000000000),
					StartTime:         u64PtrEval(1700000001000000000),
					EndTime:           u64PtrEval(1700000004000000000),
					Duration:          u64PtrEval(3000000000),
					InputTokens:       u64PtrEval(tokens),
					OutputTokens:      u64PtrEval(40),
					TotalTokens:       u64PtrEval(tokens + 40),
					Cost:              f64PtrEval(cost),
					CostCurrency:      strPtrEval("USD"),
					Output:            evals.StringValue("done"),
					Grades: []evals.GradeInput{
						{
							Name:   strPtrEval("accuracy"),
							Grader: strPtrEval("judge"),
							Passed: boolPtrEval(passed),
							Score:  f64PtrEval(score),
						},
					},
					Steps: []evals.StepInput{
						{
							SourceStepID:      strPtrEval("step-1"),
							Ordinal:           u64PtrEval(1),
							Kind:              strPtrEval("tool"),
							Name:              strPtrEval("grep_logs"),
							Status:            strPtrEval("ok"),
							Input:             evals.MapValue(map[string]evals.Value{"pattern": evals.StringValue("OOMKilled")}),
							Output:            evals.MapValue(map[string]evals.Value{"matches": evals.Int64Value(2)}),
							Extras:            evals.MapValue(map[string]evals.Value{"tool_version": evals.StringValue("1.2")}),
							ObservedTimestamp: u64PtrEval(1700000002000000000),
							StartTime:         u64PtrEval(1700000002000000000),
							EndTime:           u64PtrEval(1700000002500000000),
							Duration:          u64PtrEval(500000000),
							InputTokens:       u64PtrEval(20),
							OutputTokens:      u64PtrEval(10),
							TotalTokens:       u64PtrEval(30),
							Cost:              f64PtrEval(0.002),
							CostCurrency:      strPtrEval("USD"),
						},
					},
				},
			},
		}
		out, inErr := evals.IngestExperiment(t.Context(), str, batch, redactor)
		require.NoError(t, inErr)
		return ingest.FormatUUID(out.ExperimentID)
	}

	run1 := ingestRun("eval-mcp-1", "Baseline", "claude-sonnet", 0.0, false, 0.01, 100)
	run2 := ingestRun("eval-mcp-2", "Candidate", "claude-opus", 1.0, true, 0.05, 250)

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-http-client", Version: "0.0.1"}, httpUIClientOptions())
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: testServer.URL + "/mcp",
	}, nil)
	require.NoError(t, err)
	defer session.Close()

	// Confirm inspect_eval_case and inspect_eval_step are registered as app-only.
	toolsRes, err := session.ListTools(ctx, nil)
	require.NoError(t, err)
	var inspectEvalTool *mcp.Tool
	var inspectStepTool *mcp.Tool
	for _, tool := range toolsRes.Tools {
		switch tool.Name {
		case mcpserver.ToolInspectEvalCase:
			inspectEvalTool = tool
		case mcpserver.ToolInspectEvalStep:
			inspectStepTool = tool
		}
	}
	require.NotNil(t, inspectEvalTool)
	uiMeta, ok := inspectEvalTool.Meta["ui"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, []any{"app"}, uiMeta["visibility"])
	require.NotNil(t, inspectStepTool)
	stepUIMeta, ok := inspectStepTool.Meta["ui"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, []any{"app"}, stepUIMeta["visibility"])

	// Call draw_telemetry for pareto, single run tree, compare run tree, step chart, and missing targets.
	callRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: mcpserver.ToolDraw,
		Arguments: map[string]any{
			"version": 1,
			"title":   "Eval comparison",
			"mode":    "tabs",
			"blocks": []any{
				map[string]any{
					"kind":    "eval_pareto",
					"title":   "Cost vs pass",
					"ref":     map[string]any{"datasets": []any{"orca-bench"}, "limit": 50},
					"overlay": map[string]any{"yMetric": "passPowK", "xMetric": "cost"},
				},
				map[string]any{
					"kind":  "eval_run_tree",
					"title": "Single run",
					"ref":   map[string]any{"baseRunId": run1},
				},
				map[string]any{
					"kind":  "eval_run_tree",
					"title": "Compare runs",
					"ref":   map[string]any{"baseRunId": run1, "compareRunIds": []any{run2}},
				},
				map[string]any{
					"kind":    "eval_step_chart",
					"title":   "Step tokens",
					"ref":     map[string]any{"runIds": []any{run1, run2}, "caseId": sharedCaseID},
					"overlay": map[string]any{"metric": "tokens", "activeStepIndex": 0},
				},
				map[string]any{
					"kind":  "eval_run_tree",
					"title": "Missing run",
					"ref":   map[string]any{"baseRunId": "99999999-9999-9999-9999-999999999999"},
				},
				map[string]any{
					"kind":  "eval_step_chart",
					"title": "Missing case",
					"ref":   map[string]any{"runIds": []any{run1}, "caseId": "does-not-exist"},
				},
			},
		},
	})
	require.NoError(t, err)
	assert.False(t, callRes.IsError)

	rawSC, err := json.Marshal(callRes.StructuredContent)
	require.NoError(t, err)
	var resolved mcpserver.ResolvedIllustration
	require.NoError(t, json.Unmarshal(rawSC, &resolved))
	require.Len(t, resolved.Blocks, 6)

	// Block 1: eval_pareto
	bPareto := resolved.Blocks[0]
	require.Equal(t, mcpserver.StatusOK, bPareto.Status, "pareto notice: %s", bPareto.Notice)
	require.NotNil(t, bPareto.EvalPareto)
	assert.Equal(t, int64(2), bPareto.EvalPareto.RunCount)
	assert.Equal(t, mcpserver.EncodingArrowBase64, bPareto.EvalPareto.Encoding)
	paretoBytes, err := base64.StdEncoding.DecodeString(bPareto.EvalPareto.RunsFrame)
	require.NoError(t, err)
	assert.NotEmpty(t, paretoBytes)

	// Block 2: single eval_run_tree
	bSingle := resolved.Blocks[1]
	require.Equal(t, mcpserver.StatusOK, bSingle.Status, "single tree notice: %s", bSingle.Notice)
	require.NotNil(t, bSingle.EvalRunTree)
	assert.Equal(t, run1, bSingle.EvalRunTree.BaseRunID)
	assert.Empty(t, bSingle.EvalRunTree.CompareRunIDs)
	require.Len(t, bSingle.EvalRunTree.RunFrames, 1)
	assert.Equal(t, run1, bSingle.EvalRunTree.RunFrames[0].RunID)
	singleBytes, err := base64.StdEncoding.DecodeString(bSingle.EvalRunTree.RunFrames[0].Frame)
	require.NoError(t, err)
	assert.NotEmpty(t, singleBytes)

	// Block 3: compare eval_run_tree
	bCompare := resolved.Blocks[2]
	require.Equal(t, mcpserver.StatusOK, bCompare.Status, "compare tree notice: %s", bCompare.Notice)
	require.NotNil(t, bCompare.EvalRunTree)
	assert.Equal(t, run1, bCompare.EvalRunTree.BaseRunID)
	assert.Equal(t, []string{run2}, bCompare.EvalRunTree.CompareRunIDs)
	require.Len(t, bCompare.EvalRunTree.RunFrames, 2)
	assert.Equal(t, run1, bCompare.EvalRunTree.RunFrames[0].RunID)
	assert.Equal(t, run2, bCompare.EvalRunTree.RunFrames[1].RunID)
	for _, rf := range bCompare.EvalRunTree.RunFrames {
		frameBytes, decErr := base64.StdEncoding.DecodeString(rf.Frame)
		require.NoError(t, decErr)
		assert.NotEmpty(t, frameBytes)
	}

	// Block 4: eval_step_chart
	bStep := resolved.Blocks[3]
	require.Equal(t, mcpserver.StatusOK, bStep.Status, "step chart notice: %s", bStep.Notice)
	require.NotNil(t, bStep.EvalStepChart)
	assert.Equal(t, sharedCaseID, bStep.EvalStepChart.CaseID)
	assert.Equal(t, []string{run1, run2}, bStep.EvalStepChart.RunIDs)
	stepBytes, err := base64.StdEncoding.DecodeString(bStep.EvalStepChart.CaseFrame)
	require.NoError(t, err)
	assert.NotEmpty(t, stepBytes)

	// Blocks 5 and 6: missing run and missing case map via isRPCNotFound to StatusEmpty.
	assert.Equal(t, mcpserver.StatusEmpty, resolved.Blocks[4].Status)
	assert.Equal(t, mcpserver.StatusEmpty, resolved.Blocks[5].Status)

	// Call app-only inspect_eval_case tool against real DuckDB rows.
	caseRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: mcpserver.ToolInspectEvalCase,
		Arguments: map[string]any{
			"runIds": []any{run1, run2},
			"caseId": sharedCaseID,
		},
	})
	require.NoError(t, err)
	assert.False(t, caseRes.IsError)
	caseMap, ok := caseRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(mcpserver.EncodingArrowBase64), caseMap["encoding"])
	assert.Equal(t, sharedCaseID, caseMap["caseId"])
	assert.Equal(t, []any{run1, run2}, caseMap["runIds"])
	caseFrame, ok := caseMap["caseFrame"].(string)
	require.True(t, ok)
	caseBytes, err := base64.StdEncoding.DecodeString(caseFrame)
	require.NoError(t, err)
	assert.NotEmpty(t, caseBytes)

	// Call app-only inspect_eval_step tool against real DuckDB rows (with and without runId).
	var stepUUID string
	require.NoError(t, str.WithDBRead(func(db *sql.DB) error {
		return db.QueryRow(`select id::varchar from eval_steps where experiment_id = ?::uuid`, run1).Scan(&stepUUID)
	}))
	stepRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: mcpserver.ToolInspectEvalStep,
		Arguments: map[string]any{
			"runId":  run1,
			"stepId": stepUUID,
		},
	})
	require.NoError(t, err)
	assert.False(t, stepRes.IsError)
	stepMap, ok := stepRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(mcpserver.EncodingArrowBase64), stepMap["encoding"])
	assert.Equal(t, run1, stepMap["runId"])
	assert.Equal(t, stepUUID, stepMap["stepId"])
	stepFrame, ok := stepMap["stepFrame"].(string)
	require.True(t, ok)
	stepDetailBytes, err := base64.StdEncoding.DecodeString(stepFrame)
	require.NoError(t, err)
	assert.NotEmpty(t, stepDetailBytes)

	stepNoRunRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: mcpserver.ToolInspectEvalStep,
		Arguments: map[string]any{
			"stepId": stepUUID,
		},
	})
	require.NoError(t, err)
	assert.False(t, stepNoRunRes.IsError)
	stepNoRunMap, ok := stepNoRunRes.StructuredContent.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(mcpserver.EncodingArrowBase64), stepNoRunMap["encoding"])
	_, hasRunID := stepNoRunMap["runId"]
	assert.False(t, hasRunID)
	assert.Equal(t, stepUUID, stepNoRunMap["stepId"])
}

func TestMCPStreamableHTTPHeadlessAndUISessions(t *testing.T) {
	testServer, _, teardown := setupServerWithStore(t)
	defer teardown()
	ctx := context.Background()

	uiClient := mcp.NewClient(&mcp.Implementation{Name: "ui-http-client", Version: "0.0.1"}, httpUIClientOptions())
	uiSession, err := uiClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: testServer.URL + "/mcp",
	}, nil)
	require.NoError(t, err)
	defer uiSession.Close()

	headlessClient := mcp.NewClient(&mcp.Implementation{Name: "headless-http-client", Version: "0.0.1"}, nil)
	headlessSession, err := headlessClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: testServer.URL + "/mcp",
	}, nil)
	require.NoError(t, err)
	defer headlessSession.Close()

	assert.Equal(t, skills.MCPInstructions(), uiSession.InitializeResult().Instructions)
	assert.Equal(t, skills.MCPInstructionsNoUI(), headlessSession.InitializeResult().Instructions)

	uiTools, err := uiSession.ListTools(ctx, nil)
	require.NoError(t, err)
	uiToolNames := make([]string, 0, len(uiTools.Tools))
	for _, tool := range uiTools.Tools {
		uiToolNames = append(uiToolNames, tool.Name)
	}
	assert.Contains(t, uiToolNames, mcpserver.ToolDraw)

	headlessTools, err := headlessSession.ListTools(ctx, nil)
	require.NoError(t, err)
	headlessToolNames := make([]string, 0, len(headlessTools.Tools))
	for _, tool := range headlessTools.Tools {
		headlessToolNames = append(headlessToolNames, tool.Name)
	}
	assert.ElementsMatch(t, []string{
		mcpserver.ToolDiscover,
		mcpserver.ToolSearchTraces,
		mcpserver.ToolGetTrace,
		mcpserver.ToolSearchLogs,
		mcpserver.ToolGetLog,
		mcpserver.ToolSearchMetrics,
		mcpserver.ToolGetMetric,
		mcpserver.ToolSearchEvals,
		mcpserver.ToolGetEval,
		mcpserver.ToolQuery,
	}, headlessToolNames)

	headlessResources, err := headlessSession.ListResources(ctx, nil)
	require.NoError(t, err)
	headlessURIs := make([]string, 0, len(headlessResources.Resources))
	for _, resource := range headlessResources.Resources {
		headlessURIs = append(headlessURIs, resource.URI)
	}
	assert.Equal(t, []string{mcpserver.GuideResourceURI}, headlessURIs)

	for _, hiddenTool := range []string{
		mcpserver.ToolDraw,
		mcpserver.ToolInspectSpan,
		mcpserver.ToolInspectEvalCase,
		mcpserver.ToolInspectEvalStep,
		mcpserver.ToolFetchArrowFrame,
	} {
		callRes, err := headlessSession.CallTool(ctx, &mcp.CallToolParams{
			Name:      hiddenTool,
			Arguments: map[string]any{},
		})
		require.NoError(t, err)
		assert.True(t, callRes.IsError, "headless HTTP client must not invoke %s", hiddenTool)
	}
}

func TestMCPOriginAndHostGuard(t *testing.T) {
	str, _ := storetest.New(t)
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`

	send := func(s *Server, method, host string, headers map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		var body *strings.Reader
		if method == http.MethodPost {
			body = strings.NewReader(initBody)
		} else {
			body = strings.NewReader("")
		}
		req := httptest.NewRequest(method, "http://"+host+"/mcp", body)
		req.Host = host
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		s.server.Handler.ServeHTTP(w, req)
		return w
	}

	methods := []string{http.MethodGet, http.MethodPost, http.MethodDelete}

	t.Run("loopback bind rejects cross-origin and spoofed host", func(t *testing.T) {
		s, err := NewServer("127.0.0.1:0", 0, str, zap.NewNop(), nil)
		require.NoError(t, err)

		for _, method := range methods {
			for _, tc := range []struct {
				name    string
				host    string
				headers map[string]string
			}{
				{name: "denied origin", host: "127.0.0.1:8000", headers: map[string]string{"Origin": "https://evil.example"}},
				{name: "null origin", host: "localhost:8000", headers: map[string]string{"Origin": "null"}},
				{name: "cross-site fetch", host: "127.0.0.1:8000", headers: map[string]string{"Sec-Fetch-Site": "cross-site"}},
				{name: "spoofed host", host: "evil.example:8000"},
				{name: "spoofed localhost subdomain", host: "localhost.evil.example:8000"},
				{name: "empty port", host: "localhost:"},
				{name: "invalid port", host: "localhost:99999"},
			} {
				t.Run(method+"_"+tc.name, func(t *testing.T) {
					w := send(s, method, tc.host, tc.headers)
					assert.Equal(t, http.StatusForbidden, w.Code)
				})
			}
		}

		// Native origin-less MCP clients on loopback hosts are allowed.
		for _, host := range []string{"localhost:8000", "127.0.0.1:8000", "[::1]:8000"} {
			w := send(s, http.MethodPost, host, nil)
			assert.Equal(t, http.StatusOK, w.Code, "host=%s", host)
		}

		// Preflight CORS must not expose Mcp-Session-Id.
		preflight := httptest.NewRequest(http.MethodOptions, "http://127.0.0.1:8000/mcp", nil)
		preflight.Host = "127.0.0.1:8000"
		preflight.Header.Set("Origin", "http://localhost:5173")
		preflight.Header.Set("Access-Control-Request-Method", http.MethodPost)
		pw := httptest.NewRecorder()
		s.server.Handler.ServeHTTP(pw, preflight)
		assert.NotContains(t, pw.Header().Get("Access-Control-Expose-Headers"), "Mcp-Session-Id")
	})

	t.Run("wildcard bind still blocks dns rebinding", func(t *testing.T) {
		s, err := NewServer("0.0.0.0:0", 0, str, zap.NewNop(), nil)
		require.NoError(t, err)

		for _, method := range methods {
			assert.Equal(t, http.StatusForbidden, send(s, method, "evil.example:8000", nil).Code, method)
			assert.Equal(t, http.StatusForbidden, send(s, method, "0.0.0.0:8000", nil).Code, method)
			assert.Equal(t, http.StatusForbidden, send(s, method, "[::]:8000", nil).Code, method)
		}
		assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "127.0.0.1:8000", nil).Code)
		assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "localhost:8000", nil).Code)
		assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "otel.localhost:8000", nil).Code)
		assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "10.244.0.15:8000", nil).Code)
	})

	t.Run("explicit non-loopback bind allows configured host only", func(t *testing.T) {
		s, err := NewServer("192.168.1.50:0", 0, str, zap.NewNop(), nil)
		require.NoError(t, err)

		assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "192.168.1.50:8000", nil).Code)
		assert.Equal(t, http.StatusOK, send(s, http.MethodPost, "192.168.1.50:8000", map[string]string{"Origin": "http://192.168.1.50:8000"}).Code)
		for _, method := range methods {
			assert.Equal(t, http.StatusForbidden, send(s, method, "evil.example:8000", nil).Code, method)
			assert.Equal(t, http.StatusForbidden, send(s, method, "192.168.1.50:8000", map[string]string{"Origin": "http://evil.example"}).Code, method)
		}
	})
}

func TestMCPAllTenHeadlessToolsAgainstProductionRPC(t *testing.T) {
	testServer, str, teardown := setupServerWithStore(t)
	defer teardown()
	ctx := context.Background()

	// Ingest traces: root + child span with error and attributes.
	traceIDBytes := [16]byte{15: 9}
	traceIDHex := "00000000000000000000000000000009"
	spanRootHex := "0000000000000001"
	const baseNs = uint64(1790928000_000_000_000) // 2026-10-02T08:00:00Z
	trData := ptrace.NewTraces()
	rs := trData.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "api")
	spRoot := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	spRoot.SetTraceID(traceIDBytes)
	spRoot.SetSpanID([8]byte{7: 1})
	spRoot.SetName("POST /orders")
	spRoot.SetStartTimestamp(pcommon.Timestamp(baseNs))
	spRoot.SetEndTimestamp(pcommon.Timestamp(baseNs + 500_000_000))
	spRoot.Status().SetCode(ptrace.StatusCodeError)
	spRoot.Attributes().PutStr("http.route", "/orders")

	rs2 := trData.ResourceSpans().AppendEmpty()
	rs2.Resource().Attributes().PutStr("service.name", "payments")
	spChild := rs2.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	spChild.SetTraceID(traceIDBytes)
	spChild.SetSpanID([8]byte{7: 2})
	spChild.SetParentSpanID([8]byte{7: 1})
	spChild.SetName("charge")
	spChild.SetStartTimestamp(pcommon.Timestamp(baseNs + 50_000_000))
	spChild.SetEndTimestamp(pcommon.Timestamp(baseNs + 400_000_000))
	spChild.Status().SetCode(ptrace.StatusCodeError)
	sealedTraces := redactiontest.SealTraces(t, trData)
	require.NoError(t, str.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(ctx, conn, sealedTraces)
		return err
	}))

	// Ingest logs correlated to trace and span.
	lgData := plog.NewLogs()
	lrs := lgData.ResourceLogs().AppendEmpty()
	lrs.Resource().Attributes().PutStr("service.name", "api")
	lr := lrs.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
	lr.SetTimestamp(pcommon.Timestamp(baseNs + 100_000_000))
	lr.SetSeverityNumber(plog.SeverityNumberError)
	lr.SetSeverityText("ERROR")
	lr.SetTraceID(traceIDBytes)
	lr.SetSpanID([8]byte{7: 1})
	lr.Body().SetStr("payment timeout")
	lr.Attributes().PutStr("http.status", "500")
	sealedLogs := redactiontest.SealLogs(t, lgData)
	require.NoError(t, str.WithConn(func(conn driver.Conn) error {
		_, err := logs.IngestReport(ctx, conn, sealedLogs)
		return err
	}))

	// Ingest multi-service counter metric.
	mData := pmetric.NewMetrics()
	for _, entry := range []struct {
		svc    string
		status string
		val1   int64
		val2   int64
	}{
		{"api", "200", 10, 30},
		{"api", "500", 1, 3},
		{"payments", "200", 5, 15},
	} {
		rm := mData.ResourceMetrics().AppendEmpty()
		rm.Resource().Attributes().PutStr("service.name", entry.svc)
		m := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
		m.SetName("http_requests_total")
		s := m.SetEmptySum()
		s.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
		s.SetIsMonotonic(true)
		dp1 := s.DataPoints().AppendEmpty()
		dp1.SetTimestamp(pcommon.Timestamp(baseNs))
		dp1.SetIntValue(entry.val1)
		dp1.Attributes().PutStr("status", entry.status)
		dp2 := s.DataPoints().AppendEmpty()
		dp2.SetTimestamp(pcommon.Timestamp(baseNs + 60_000_000_000))
		dp2.SetIntValue(entry.val2)
		dp2.Attributes().PutStr("status", entry.status)
	}
	sealedMetrics := redactiontest.SealMetrics(t, mData)
	require.NoError(t, str.WithConn(func(conn driver.Conn) error {
		_, err := metrics.IngestReport(ctx, conn, sealedMetrics)
		return err
	}))

	// Ingest two eval runs with a shared case and step.
	strPtr := func(s string) *string { return &s }
	u64Ptr := func(v uint64) *uint64 { return &v }
	f64Ptr := func(v float64) *float64 { return &v }
	boolPtr := func(v bool) *bool { return &v }
	sharedCase := "case-shared"
	red := redactiontest.Default(t)
	var run1ID, run2ID string
	for i, spec := range []struct {
		name   string
		model  string
		status string
		passed bool
		score  float64
	}{
		{"r1", "deepseek", "passed", true, 1.0},
		{"r2", "qwen", "failed", false, 0.0},
	} {
		batch := evals.ExperimentBatch{
			Evaluation:        "orca-bench",
			Name:              spec.name,
			Source:            "harbor",
			Model:             strPtr(spec.model),
			ObservedTimestamp: baseNs,
			StartTime:         u64Ptr(baseNs),
			EndTime:           u64Ptr(baseNs + 5_000_000_000),
			Duration:          u64Ptr(5_000_000_000),
			CostCurrency:      strPtr("USD"),
			Results: []evals.ResultInput{
				{
					Case: evals.CaseInput{
						SourceCaseID: &sharedCase,
						Ordinal:      u64Ptr(1),
						Name:         strPtr("Shared Case"),
						Input:        evals.MapValue(map[string]evals.Value{"prompt": evals.StringValue("check")}),
					},
					SourceResultID:    strPtr("res-1"),
					RepeatIndex:       u64Ptr(0),
					Status:            strPtr(spec.status),
					ObservedTimestamp: u64Ptr(baseNs),
					Duration:          u64Ptr(3_000_000_000),
					Cost:              f64Ptr(0.01),
					Grades:            []evals.GradeInput{{Name: strPtr("ok"), Grader: strPtr("rule"), Passed: boolPtr(spec.passed), Score: f64Ptr(spec.score)}},
					Steps:             []evals.StepInput{{SourceStepID: strPtr("step-1"), Ordinal: u64Ptr(1), Kind: strPtr("tool"), Name: strPtr("search_traces"), Status: strPtr("ok")}},
				},
			},
		}
		out, inErr := evals.IngestExperiment(ctx, str, batch, red)
		require.NoError(t, inErr)
		id := ingest.FormatUUID(out.ExperimentID)
		if i == 0 {
			run1ID = id
		} else {
			run2ID = id
		}
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "headless-e2e", Version: "0.0.1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: testServer.URL + "/mcp"}, nil)
	require.NoError(t, err)
	defer session.Close()

	callOK := func(tool string, args map[string]any) string {
		t.Helper()
		res, callErr := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		require.NoError(t, callErr, "%s(%v) transport error", tool, args)
		require.NotEmpty(t, res.Content, "%s(%v) empty content", tool, args)
		tc, ok := res.Content[0].(*mcp.TextContent)
		require.True(t, ok, "%s(%v) expected TextContent", tool, args)
		assert.False(t, res.IsError, "%s(%v) returned error: %s", tool, args, tc.Text)
		return tc.Text
	}

	// 1. discover_telemetry
	callOK(mcpserver.ToolDiscover, map[string]any{"kind": "overview", "allTime": true})
	callOK(mcpserver.ToolDiscover, map[string]any{"kind": "services", "allTime": true})
	callOK(mcpserver.ToolDiscover, map[string]any{"kind": "connections", "allTime": true})
	callOK(mcpserver.ToolDiscover, map[string]any{"kind": "attributeKeys", "signals": []string{"traces"}, "allTime": true})
	callOK(mcpserver.ToolDiscover, map[string]any{"kind": "attributeValues", "signals": []string{"traces"}, "attributeKey": "http.route", "allTime": true})

	// 2. search_traces (unfiltered + filtered with real matchedSpans array)
	callOK(mcpserver.ToolSearchTraces, map[string]any{"allTime": true})
	trFiltered := callOK(mcpserver.ToolSearchTraces, map[string]any{"serviceName": "api", "name": "POST /orders", "status": "Error", "where": []string{"http.route=/orders"}, "allTime": true})
	assert.Contains(t, trFiltered, traceIDHex)
	assert.Contains(t, trFiltered, "rootService")
	assert.Contains(t, trFiltered, "errorServices")
	assert.Contains(t, trFiltered, "api, payments")
	assert.Contains(t, trFiltered, "matchedSpans")

	// 3. get_trace (traceId + spanId)
	traceText := callOK(mcpserver.ToolGetTrace, map[string]any{"traceId": traceIDHex})
	assert.Contains(t, traceText, "statusCode")
	assert.Contains(t, traceText, "Error")
	callOK(mcpserver.ToolGetTrace, map[string]any{"spanId": spanRootHex, "traceId": traceIDHex})
	callOK(mcpserver.ToolGetTrace, map[string]any{"spanId": spanRootHex})

	// 4. search_logs (summaries + aggregate modes)
	logsText := callOK(mcpserver.ToolSearchLogs, map[string]any{"allTime": true})
	assert.Contains(t, logsText, "payment timeout")
	assert.Contains(t, logsText, "Matched: 1 log")
	callOK(mcpserver.ToolSearchLogs, map[string]any{"countOnly": true, "allTime": true})
	callOK(mcpserver.ToolSearchLogs, map[string]any{"groupBy": []string{"severity"}, "allTime": true})
	callOK(mcpserver.ToolSearchLogs, map[string]any{"step": "1m", "allTime": true})
	callOK(mcpserver.ToolSearchLogs, map[string]any{"traceId": traceIDHex})

	// 5. get_log
	var logRef string
	require.NoError(t, str.WithDBRead(func(db *sql.DB) error {
		return db.QueryRowContext(ctx, "select id::varchar from logs limit 1").Scan(&logRef)
	}))
	assert.Contains(t, callOK(mcpserver.ToolGetLog, map[string]any{"logRef": logRef}), "payment timeout")

	// 6. search_metrics
	callOK(mcpserver.ToolSearchMetrics, map[string]any{"allTime": true})
	callOK(mcpserver.ToolSearchMetrics, map[string]any{"name": "http_requests_total", "allTime": true})

	// 7. get_metric (summary single & cross-service, metadata single & multi-service, datapoints, mode validation)
	crossSum := callOK(mcpserver.ToolGetMetric, map[string]any{"name": "http_requests_total", "groupBy": []string{"service_name", "status"}})
	assert.Contains(t, crossSum, "FLEET TOTAL")
	assert.Contains(t, crossSum, "groupCount")
	assert.NotContains(t, crossSum, "avgOfAvgs")
	assert.NotContains(t, crossSum, "NULL")
	assert.NotContains(t, crossSum, "PEAKS:")
	singleSummary := callOK(mcpserver.ToolGetMetric, map[string]any{"name": "http_requests_total", "serviceName": "api"})
	assert.Contains(t, singleSummary, "METRIC http_requests_total")
	assert.NotContains(t, singleSummary, "METRIC  (, , )")
	multiMeta := callOK(mcpserver.ToolGetMetric, map[string]any{"name": "http_requests_total", "mode": "metadata"})
	assert.Contains(t, multiMeta, "status=200")
	assert.Contains(t, multiMeta, "status=500")
	callOK(mcpserver.ToolGetMetric, map[string]any{"name": "http_requests_total", "serviceName": "api", "mode": "metadata"})
	deprecatedRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: mcpserver.ToolGetMetric, Arguments: map[string]any{"name": "http_requests_total", "mode": "series"}})
	require.NoError(t, err)
	assert.True(t, deprecatedRes.IsError)
	deprecatedText := deprecatedRes.Content[0].(*mcp.TextContent).Text
	assert.Contains(t, deprecatedText, "metadata")
	assert.Contains(t, deprecatedText, "summary")
	metaStepRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: mcpserver.ToolGetMetric, Arguments: map[string]any{"name": "http_requests_total", "mode": "metadata", "step": "5m"}})
	require.NoError(t, err)
	assert.True(t, metaStepRes.IsError)
	var apiRef, apiSeriesRef string
	require.NoError(t, str.WithDBRead(func(db *sql.DB) error {
		return db.QueryRowContext(ctx, "select m.id::varchar, ms.id::varchar from metrics m join metric_series ms on ms.metric_id = m.id where m.service_name = 'api' limit 1").Scan(&apiRef, &apiSeriesRef)
	}))
	callOK(mcpserver.ToolGetMetric, map[string]any{"metricRef": apiRef, "seriesRef": apiSeriesRef, "mode": "datapoints"})
	callOK(mcpserver.ToolGetMetric, map[string]any{"seriesRef": apiSeriesRef})
	callOK(mcpserver.ToolGetMetric, map[string]any{"metricRef": apiRef, "name": "http_requests_total", "serviceName": "api"})
	caseSvcRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: mcpserver.ToolGetMetric, Arguments: map[string]any{"metricRef": apiRef, "name": "http_requests_total", "serviceName": "API"}})
	require.NoError(t, err)
	assert.True(t, caseSvcRes.IsError)
	bareGetRes := callOK(mcpserver.ToolGetMetric, map[string]any{"allTime": true, "limit": 500})
	assert.Contains(t, bareGetRes, "Note: no metric name or metricRef was provided, listing matching metrics (pass name or metricRef to inspect one metric).")
	assert.Contains(t, bareGetRes, "http_requests_total")
	bareEmptyRes := callOK(mcpserver.ToolGetMetric, map[string]any{})
	assert.Contains(t, bareEmptyRes, "Note: no metric name or metricRef was provided, listing matching metrics (pass name or metricRef to inspect one metric).")
	assert.Contains(t, bareEmptyRes, "http_requests_total")
	missingAggIDRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: mcpserver.ToolGetMetric, Arguments: map[string]any{"groupBy": []string{"service"}}})
	require.NoError(t, err)
	assert.True(t, missingAggIDRes.IsError)
	assert.Contains(t, missingAggIDRes.Content[0].(*mcp.TextContent).Text, "available metrics: http_requests_total")

	// 8. search_evals
	callOK(mcpserver.ToolSearchEvals, map[string]any{"kind": "runs"})
	callOK(mcpserver.ToolSearchEvals, map[string]any{"kind": "overview", "datasets": []string{"orca-bench"}})
	callOK(mcpserver.ToolSearchEvals, map[string]any{"kind": "overview", "datasets": []string{"orca-bench"}, "caseKey": sharedCase})
	callOK(mcpserver.ToolSearchEvals, map[string]any{"kind": "errors", "datasets": []string{"orca-bench"}})
	callOK(mcpserver.ToolSearchEvals, map[string]any{"kind": "errors", "runIds": []string{run1ID}})
	callOK(mcpserver.ToolSearchEvals, map[string]any{"kind": "tags"})

	// 9. get_eval
	callOK(mcpserver.ToolGetEval, map[string]any{"runIds": []string{run1ID}})
	callOK(mcpserver.ToolGetEval, map[string]any{"runIds": []string{run1ID, run2ID}})
	callOK(mcpserver.ToolGetEval, map[string]any{"runIds": []string{run1ID, run2ID}, "caseId": sharedCase})
	var stepID string
	require.NoError(t, str.WithDBRead(func(db *sql.DB) error {
		return db.QueryRowContext(ctx, "select id::varchar from eval_steps limit 1").Scan(&stepID)
	}))
	callOK(mcpserver.ToolGetEval, map[string]any{"stepId": stepID, "runIds": []string{run1ID}})

	// 10. query_telemetry (with epoch_ns string overload and histogram_quantile macro)
	qText := callOK(mcpserver.ToolQuery, map[string]any{"sql": "select trace_id_wire(trace_id) as trace_id from spans where start_time >= epoch_ns('2026-10-02T08:00:00Z')::ubigint"})
	assert.Contains(t, qText, traceIDHex)
	hqText := callOK(mcpserver.ToolQuery, map[string]any{"sql": "select histogram_quantile(0.95, [1.0, 2.0, 5.0, 10.0], [0, 0, 0, 0, 5]) as p95"})
	assert.Contains(t, hqText, "10")
}

func TestIsRPCNotFoundAndServerDataSourceMapsEvalAnnotationTarget(t *testing.T) {
	str, _ := storetest.New(t)
	h := rpc.NewHandler(str, zap.NewNop())
	ds := &serverDataSource{handler: h}

	require.True(t, isRPCNotFound(rpc.ErrEvalAnnotationTargetNotFound))
	require.Equal(t, -32023, rpc.ErrCodeEvalAnnotationTargetNotFound)

	_, err := ds.CallRPC(context.Background(), "addEvalTag", map[string]any{
		"scopeKind":  "experiment",
		"evaluation": "missing-eval",
		"scopeKey":   "00000000-0000-0000-0000-000000000099",
		"tag":        "regression",
	})
	require.ErrorIs(t, err, mcpserver.ErrNotFound)
}

func TestRPCHandlerDirectDispatch(t *testing.T) {
	str, _ := storetest.New(t)
	h := rpc.NewHandler(str, zap.NewNop())
	ctx := context.Background()

	// CallDirect with nil params.
	res, err := h.CallDirect(ctx, "getStats", nil)
	require.NoError(t, err)
	require.NotNil(t, res)

	// CallDirect with []any params.
	res, err = h.CallDirect(ctx, "query", []any{"select 1 as n"})
	require.NoError(t, err)
	raw, ok := res.(json.RawMessage)
	require.True(t, ok)
	assert.Contains(t, string(raw), "1")

	// CallDirect with map[string]any params (including interior gap).
	res, err = h.CallDirect(ctx, "searchTraceSummaries", map[string]any{
		"endTime": "100",
		"limit":   5,
	})
	require.NoError(t, err)
	require.NotNil(t, res)

	// CallDirect with unknown named parameter.
	_, err = h.CallDirect(ctx, "searchTraceSummaries", map[string]any{
		"bogus": 1,
	})
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)
	assert.Contains(t, err.Error(), `"bogus"`)

	// CallDirect with unknown method.
	_, err = h.CallDirect(ctx, "noSuchMethod", nil)
	require.ErrorIs(t, err, jsonrpc2.ErrMethodNotFound)

	// ReadArrowDirect with map[string]any, []any, nil, unknown key, unknown method, and getSpanLogs param mapping.
	data, rows, err := h.ReadArrowDirect(ctx, "getTraceAttributeDefinitions", nil)
	require.NoError(t, err)
	assert.NotEmpty(t, data)
	assert.Equal(t, int64(0), rows)

	data, rows, err = h.ReadArrowDirect(ctx, "searchTraceSummaries", []any{nil, nil})
	require.NoError(t, err)
	assert.NotEmpty(t, data)
	assert.Equal(t, int64(0), rows)

	data, rows, err = h.ReadArrowDirect(ctx, "searchTraceSummaries", map[string]any{"limit": 10})
	require.NoError(t, err)
	assert.NotEmpty(t, data)
	assert.Equal(t, int64(0), rows)

	// getSpanLogs reuses getSpan's named parameter schema.
	data, rows, err = h.ReadArrowDirect(ctx, "getSpanLogs", map[string]any{
		"spanId":  "0000000000000001",
		"traceId": "00000000000000000000000000000001",
	})
	require.NoError(t, err)
	assert.NotEmpty(t, data)
	assert.Equal(t, int64(0), rows)

	_, _, err = h.ReadArrowDirect(ctx, "searchTraceSummaries", map[string]any{"bogus": 1})
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

	_, _, err = h.ReadArrowDirect(ctx, "noSuchArrowMethod", nil)
	require.ErrorIs(t, err, jsonrpc2.ErrMethodNotFound)
}

func TestMCPStreamableHTTPInitializeServerVersion(t *testing.T) {
	tests := []struct {
		name        string
		options     []Option
		wantVersion string
	}{
		{
			name:        "defaults to dev when unset",
			wantVersion: "dev",
		},
		{
			name:        "defaults to dev when blank",
			options:     []Option{WithVersion("   ")},
			wantVersion: "dev",
		},
		{
			name:        "reports configured build version",
			options:     []Option{WithVersion("0.11.0")},
			wantVersion: "0.11.0",
		},
		{
			name:        "trims surrounding whitespace on build version",
			options:     []Option{WithVersion(" 0.11.0 ")},
			wantVersion: "0.11.0",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			str, _ := storetest.New(t)
			s, err := NewServer("localhost:8000", 0, str, zap.NewNop(), nil, tc.options...)
			require.NoError(t, err)
			testServer := httptest.NewServer(s.server.Handler)
			t.Cleanup(func() {
				testServer.Close()
				_ = s.Shutdown(context.Background())
			})

			ctx := context.Background()
			client := mcp.NewClient(&mcp.Implementation{Name: "version-test-client", Version: "0.0.1"}, nil)
			session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
				Endpoint: testServer.URL + "/mcp",
			}, nil)
			require.NoError(t, err)
			defer session.Close()

			initRes := session.InitializeResult()
			require.NotNil(t, initRes)
			require.NotNil(t, initRes.ServerInfo)
			assert.Equal(t, "otel-desktop-viewer", initRes.ServerInfo.Name)
			assert.Equal(t, tc.wantVersion, initRes.ServerInfo.Version)
		})
	}
}
