package mcpserver

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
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

type errString string

func (e errString) Error() string { return string(e) }

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}
