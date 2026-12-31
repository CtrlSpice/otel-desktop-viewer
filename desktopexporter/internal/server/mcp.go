package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/rpc"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/mcpserver"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type serverDataSource struct {
	handler *rpc.Handler
}

func (d *serverDataSource) ReadArrow(ctx context.Context, method string, params any) ([]byte, int64, error) {
	data, rows, err := d.handler.ReadArrowDirect(ctx, method, params)
	if err != nil {
		if isRPCNotFound(err) {
			return nil, 0, mcpserver.ErrNotFound
		}
		return nil, 0, err
	}
	return data, rows, nil
}

func (d *serverDataSource) CallRPC(ctx context.Context, method string, params any) (json.RawMessage, error) {
	result, err := d.handler.CallDirect(ctx, method, params)
	if err != nil {
		if isRPCNotFound(err) {
			return nil, mcpserver.ErrNotFound
		}
		return nil, err
	}
	if raw, ok := result.(json.RawMessage); ok {
		return raw, nil
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

func isRPCNotFound(err error) bool {
	return errors.Is(err, rpc.ErrTraceNotFound) ||
		errors.Is(err, rpc.ErrLogsNotFound) ||
		errors.Is(err, rpc.ErrMetricNotFound) ||
		errors.Is(err, rpc.ErrEvalRunNotFound) ||
		errors.Is(err, rpc.ErrEvalCaseNotFound) ||
		errors.Is(err, rpc.ErrEvalStepNotFound) ||
		errors.Is(err, rpc.ErrEvalAnnotationTargetNotFound)
}

func newMCPHandler(rpcHandler *rpc.Handler, version string) http.Handler {
	ds := &serverDataSource{handler: rpcHandler}
	srv := mcpserver.NewServer(ds, mcpserver.WithVersion(strings.TrimSpace(version)), mcpserver.WithLocalTimezone())
	return mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return srv
	}, &mcp.StreamableHTTPOptions{
		SessionTimeout: 30 * time.Minute,
	})
}

func (s *HTTPServer) serveMCP(w http.ResponseWriter, r *http.Request) {
	s.mcpHandler.ServeHTTP(w, r)
}
