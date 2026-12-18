package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/mcpserver"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMCPCommandHelp(t *testing.T) {
	cmd := newMCPCommand(http.DefaultClient, "0.10.0")
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--help"})
	require.NoError(t, cmd.Execute())
	assert.Contains(t, out.String(), "--endpoint")
	assert.Contains(t, out.String(), "stdio")
}

func TestRunMCPStdioViaHTTPProxy(t *testing.T) {
	traceID := "00000000000000000000000000000002"
	viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/data/getTraceView":
			w.Header().Set("Content-Type", "application/vnd.apache.arrow.stream")
			w.Header().Set("X-Arrow-Rows", "1")
			_, _ = w.Write([]byte("proxied-arrow-bytes"))
		case "/rpc":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"trace":{"traceId":"` + traceID + `","spanCount":2,"logCount":0,"durationNs":"150000000"},"spans":[]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer viewer.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	errCh := make(chan error, 1)
	go func() {
		errCh <- runMCPStdio(ctx, viewer.Client(), viewer.URL, "0.10.0", serverTransport)
	}()

	client := mcp.NewClient(&mcp.Implementation{Name: "cli-test", Version: "0.0.1"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)

	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: mcpserver.ToolIllustrate,
		Arguments: map[string]any{
			"version": 1,
			"title":   "Docker proxy test",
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
	var resolved mcpserver.ResolvedIllustration
	require.NoError(t, json.Unmarshal(rawSC, &resolved))
	require.Len(t, resolved.Blocks, 1)
	assert.Equal(t, mcpserver.StatusOK, resolved.Blocks[0].Status)
	assert.Equal(t, int64(2), resolved.Blocks[0].TraceWaterfall.SpanCount)

	require.NoError(t, session.Close())
	cancel()
	<-errCh
}
