package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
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
	streamable := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return srv
	}, &mcp.StreamableHTTPOptions{
		SessionTimeout: 30 * time.Minute,
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isAllowedMCPHost(r.Host, s.server.Addr) {
			http.Error(w, "Forbidden: disallowed Host header for MCP request", http.StatusForbidden)
			return
		}
		if !isAllowedRPCOrigin(r) {
			http.Error(w, "Forbidden: cross-origin MCP request", http.StatusForbidden)
			return
		}
		streamable.ServeHTTP(w, r)
	})
}

// isAllowedMCPHost allows loopback Host headers and the explicit bind host
// (excluding wildcard/unspecified addresses such as 0.0.0.0 or ::) to prevent
// DNS-rebinding attacks against /mcp.
func isAllowedMCPHost(rawHost, bindAddr string) bool {
	host, ok := parseHostHeader(rawHost)
	if !ok {
		return false
	}
	switch host {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	if bindAddr == "" {
		return false
	}
	bindHost, _, err := net.SplitHostPort(bindAddr)
	if err != nil {
		return false
	}
	bindHost = strings.ToLower(strings.TrimSpace(bindHost))
	if bindHost == "" {
		return false
	}
	if ip := net.ParseIP(bindHost); ip != nil && ip.IsUnspecified() {
		return false
	}
	return host == bindHost
}

func parseHostHeader(rawHost string) (string, bool) {
	if rawHost == "" || strings.ContainsAny(rawHost, "/\\@? #") {
		return "", false
	}
	if strings.HasPrefix(rawHost, "[") {
		if strings.HasSuffix(rawHost, "]") {
			host := strings.ToLower(rawHost[1 : len(rawHost)-1])
			return host, host != ""
		}
		host, port, err := net.SplitHostPort(rawHost)
		if err != nil || host == "" || !isValidPort(port) {
			return "", false
		}
		return strings.ToLower(host), true
	}
	if strings.Contains(rawHost, ":") {
		host, port, err := net.SplitHostPort(rawHost)
		if err != nil || host == "" || !isValidPort(port) {
			return "", false
		}
		return strings.ToLower(host), true
	}
	return strings.ToLower(rawHost), true
}

func isValidPort(port string) bool {
	if port == "" {
		return false
	}
	p, err := strconv.Atoi(port)
	return err == nil && p >= 1 && p <= 65535
}
