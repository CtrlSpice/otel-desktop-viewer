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
	require.Len(t, spec.Blocks, 3)
	assert.Equal(t, KindTraceWaterfall, spec.Blocks[0].Kind)
	assert.Equal(t, KindTraceWaterfall, spec.Blocks[1].Kind)
	assert.Equal(t, "0000000000000001", spec.Blocks[1].TraceOverlay.FocusSpanID)
	assert.Equal(t, []string{"0000000000000002"}, spec.Blocks[1].TraceOverlay.HighlightSpanIDs)
	assert.Equal(t, []string{"error.type", "server.address"}, spec.Blocks[1].TraceOverlay.Fields)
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
	ds := &stubDataSource{
		arrow: map[string][]byte{
			stubKey("getTraceView", []any{trace1}):         []byte("fake-arrow-trace-1"),
			stubKey("getTraceView", []any{trace2}):         []byte("fake-arrow-trace-2"),
			stubKey("getTraceLogSummaries", []any{trace2}): []byte("fake-arrow-logs-2"),
		},
		rpc: map[string]json.RawMessage{
			stubKey("getTraceOverview", []any{trace1}): json.RawMessage(`{
				"trace": {"traceId":"` + trace1 + `","spanCount":3,"logCount":0,"startTime":"1000","durationNs":"200000000"}
			}`),
			stubKey("getTraceOverview", []any{trace2}): json.RawMessage(`{
				"trace": {"traceId":"` + trace2 + `","spanCount":5,"logCount":2,"startTime":"2000","durationNs":"800000000"}
			}`),
		},
	}

	raw, err := os.ReadFile(filepath.Join("testdata", "kitchen_sink_spec.json"))
	require.NoError(t, err)
	spec, err := DecodeAndValidateSpec(raw)
	require.NoError(t, err)

	resolved := NewResolver(ds, nil, defaultMaxInlineBytes).Resolve(context.Background(), spec)
	require.Len(t, resolved.Blocks, 3)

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

	// Block 3: missing trace degrades cleanly to empty
	b3 := resolved.Blocks[2]
	assert.Equal(t, StatusEmpty, b3.Status)
	assert.Contains(t, b3.Notice, "not found")

	fallback := FormatFallbackText(resolved)
	assert.Contains(t, fallback, "Checkout latency regression (tabs, 3 blocks)")
	assert.Contains(t, fallback, "3 spans, 200 ms")
	assert.Contains(t, fallback, "5 spans, 800 ms, 2 logs, 1 highlighted")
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
