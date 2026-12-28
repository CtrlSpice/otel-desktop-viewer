package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/skills"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
	assert.Less(t, len(visibleToolsJSON), 11000, "model-visible MCP tools must stay compact")

	require.NotNil(t, byName[ToolGetMetric])
	assert.True(t, strings.HasPrefix(byName[ToolGetMetric].Description, "Requires name, metricRef, or seriesRef."))
	getMetricSchemaRaw, err := json.Marshal(byName[ToolGetMetric].InputSchema)
	require.NoError(t, err)
	var getMetricSchema map[string]any
	require.NoError(t, json.Unmarshal(getMetricSchemaRaw, &getMetricSchema))
	assert.NotContains(t, getMetricSchema, "anyOf")
	assert.NotContains(t, getMetricSchema, "oneOf")
	getMetricProps := getMetricSchema["properties"].(map[string]any)
	for _, key := range []string{"name", "metricRef", "seriesRef", "anchor", "allTime"} {
		assert.NotEmpty(t, getMetricProps[key].(map[string]any)["description"], "get_metric.%s should carry a concise description", key)
	}
	assert.Equal(t, float64(500), getMetricProps["limit"].(map[string]any)["maximum"])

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
	assert.Less(t, len(visibleToolsJSON), 9500, "headless visible MCP tools must stay compact")

	for _, tool := range toolsRes.Tools {
		assert.NotContains(t, strings.ToLower(tool.Name), "view", "headless tool name must not use UI-only term view")
		assert.NotContains(t, tool.Description, "\u2014", "tool %s description must not contain em dashes", tool.Name)
		assert.NotContains(t, tool.Description, ";", "tool %s description must not contain semicolons", tool.Name)
		schemaRaw, mErr := json.Marshal(tool.InputSchema)
		require.NoError(t, mErr)
		var schemaMap map[string]any
		require.NoError(t, json.Unmarshal(schemaRaw, &schemaMap))
		if props, ok := schemaMap["properties"].(map[string]any); ok {
			for key, propVal := range props {
				assert.NotContains(t, strings.ToLower(key), "view", "tool %s param %s must not use UI-only term view", tool.Name, key)
				if propMap, ok := propVal.(map[string]any); ok {
					if desc, ok := propMap["description"].(string); ok {
						assert.NotContains(t, desc, "\u2014", "tool %s param %s description must not contain em dashes", tool.Name, key)
						assert.NotContains(t, desc, ";", "tool %s param %s description must not contain semicolons", tool.Name, key)
					}
				}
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
