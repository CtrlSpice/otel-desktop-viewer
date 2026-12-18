package server

import (
	"context"
	"database/sql/driver"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/mcpserver"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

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
	require.NoError(t, str.WithConn(func(conn driver.Conn) error {
		return spans.Ingest(context.Background(), conn, data)
	}))

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-http-client", Version: "0.0.1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: testServer.URL + "/mcp",
	}, nil)
	require.NoError(t, err)
	defer session.Close()

	// Verify tools and metadata.
	toolsRes, err := session.ListTools(ctx, nil)
	require.NoError(t, err)
	byName := make(map[string]*mcp.Tool, len(toolsRes.Tools))
	for _, tool := range toolsRes.Tools {
		byName[tool.Name] = tool
	}
	illustrate := byName[mcpserver.ToolIllustrate]
	require.NotNil(t, illustrate)
	assert.NotNil(t, illustrate.OutputSchema)
	uiMeta, ok := illustrate.Meta["ui"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, mcpserver.AppResourceURI, uiMeta["resourceUri"])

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
	assert.Contains(t, guideRes.Contents[0].Text, "otel-desktop-viewer")

	irGuideRes, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: mcpserver.IRGuideResourceURI})
	require.NoError(t, err)
	require.Len(t, irGuideRes.Contents, 1)
	assert.Contains(t, irGuideRes.Contents[0].Text, "trace_waterfall")

	// Call illustrate_telemetry with real DuckDB traces.
	t1Hex := "00000000000000000000000000000001"
	t2Hex := "00000000000000000000000000000002"
	callRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: mcpserver.ToolIllustrate,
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
