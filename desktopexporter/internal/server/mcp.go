package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/rpc"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/mcpserver"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/exp/jsonrpc2"
)

type serverDataSource struct {
	handler *rpc.Handler
}

func (d *serverDataSource) ReadArrow(ctx context.Context, method string, params any) ([]byte, int64, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, 0, err
	}
	data, rows, err := d.handler.ReadArrowBytes(ctx, method, raw)
	if err != nil {
		if isRPCNotFound(err) {
			return nil, 0, mcpserver.ErrNotFound
		}
		return nil, 0, err
	}
	return data, rows, nil
}

func (d *serverDataSource) CallRPC(ctx context.Context, method string, params any) (json.RawMessage, error) {
	rawParams, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	req := &jsonrpc2.Request{
		ID:     jsonrpc2.Int64ID(1),
		Method: method,
		Params: rawParams,
	}
	result, err := d.handler.Handle(ctx, req)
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
		errors.Is(err, rpc.ErrEvalStepNotFound)
}

func (s *Server) mcpHandler() http.Handler {
	ds := &serverDataSource{handler: s.jsonrpcHandler}
	srv := mcpserver.NewServer(ds, mcpserver.WithLocalTimezone())
	return mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return srv
	}, &mcp.StreamableHTTPOptions{
		SessionTimeout: 30 * time.Minute,
	})
}
