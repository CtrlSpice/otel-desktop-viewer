package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultHTTPTimeout    = 30 * time.Second
	maxArrowResponseBytes = 64 << 20 // 64 MiB
	maxRPCResponseBytes   = 16 << 20 // 16 MiB

	// JSON-RPC error codes returned by desktopexporter/internal/server/rpc
	// for missing records. Duplicated here because Go internal package rules
	// prevent importing desktopexporter/internal/server/rpc.
	rpcCodeTraceNotFound                = -32001
	rpcCodeLogNotFound                  = -32002
	rpcCodeMetricNotFound               = -32003
	rpcCodeEvalRunNotFound              = -32012
	rpcCodeEvalCaseNotFound             = -32014
	rpcCodeEvalStepNotFound             = -32017
	rpcCodeEvalAnnotationTargetNotFound = -32023
)

func isRecordNotFoundRPCCode(code int) bool {
	switch code {
	case rpcCodeTraceNotFound,
		rpcCodeLogNotFound,
		rpcCodeMetricNotFound,
		rpcCodeEvalRunNotFound,
		rpcCodeEvalCaseNotFound,
		rpcCodeEvalStepNotFound,
		rpcCodeEvalAnnotationTargetNotFound:
		return true
	default:
		return false
	}
}

// DataSource supplies Arrow IPC frames and JSON-RPC results to the MCP server.
// Implementations exist for both in-process server calls and HTTP proxy calls
// (for `otel-desktop-viewer mcp` over stdio against a local or Docker viewer).
type DataSource interface {
	ReadArrow(ctx context.Context, method string, params any) ([]byte, int64, error)
	CallRPC(ctx context.Context, method string, params any) (json.RawMessage, error)
}

// ErrNotFound signals that a requested trace or record does not exist in the store.
var ErrNotFound = errors.New("record not found")

// HTTPDataSource proxies Arrow and JSON-RPC reads to a running viewer over HTTP.
type HTTPDataSource struct {
	endpoint string
	client   *http.Client
}

// NewHTTPDataSource creates a DataSource backed by a running viewer's HTTP API.
func NewHTTPDataSource(endpoint string, client *http.Client) *HTTPDataSource {
	if client == nil || client == http.DefaultClient {
		client = &http.Client{
			Timeout: defaultHTTPTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	return &HTTPDataSource{
		endpoint: strings.TrimRight(strings.TrimSpace(endpoint), "/"),
		client:   client,
	}
}

func (d *HTTPDataSource) ReadArrow(ctx context.Context, method string, params any) ([]byte, int64, error) {
	base, err := url.Parse(d.endpoint)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, 0, fmt.Errorf("invalid viewer endpoint %q", d.endpoint)
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/api/data/" + url.PathEscape(method)

	body, err := json.Marshal(params)
	if err != nil {
		return nil, 0, fmt.Errorf("encode %s arrow params: %w", method, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base.String(), bytes.NewReader(body))
	if err != nil {
		return nil, 0, fmt.Errorf("create %s arrow request: %w", method, err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := d.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("contact viewer at %s: %w", base.String(), err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, 0, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, 0, fmt.Errorf("viewer %s returned HTTP %s: %s", method, resp.Status, strings.TrimSpace(string(msg)))
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxArrowResponseBytes+1))
	if err != nil {
		return nil, 0, fmt.Errorf("read %s arrow response: %w", method, err)
	}
	if int64(len(payload)) > maxArrowResponseBytes {
		return nil, 0, fmt.Errorf("viewer %s arrow response exceeds %d bytes", method, maxArrowResponseBytes)
	}
	rows, _ := strconv.ParseInt(resp.Header.Get("X-Arrow-Rows"), 10, 64)
	return payload, rows, nil
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

func (d *HTTPDataSource) CallRPC(ctx context.Context, method string, params any) (json.RawMessage, error) {
	base, err := url.Parse(d.endpoint)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, fmt.Errorf("invalid viewer endpoint %q", d.endpoint)
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/rpc"

	body, err := json.Marshal(rpcRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return nil, fmt.Errorf("encode %s rpc request: %w", method, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base.String(), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create %s rpc request: %w", method, err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := d.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("contact viewer at %s: %w", base.String(), err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("viewer %s returned HTTP %s", method, resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxRPCResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s rpc response: %w", method, err)
	}
	if int64(len(raw)) > maxRPCResponseBytes {
		return nil, fmt.Errorf("viewer %s rpc response exceeds %d bytes", method, maxRPCResponseBytes)
	}
	var env rpcResponse
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("decode %s rpc response: %w", method, err)
	}
	if env.Error != nil {
		if isRecordNotFoundRPCCode(env.Error.Code) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, env.Error.Message)
		}
		return nil, fmt.Errorf("viewer %s error %d: %s", method, env.Error.Code, env.Error.Message)
	}
	if len(env.Result) == 0 {
		return nil, fmt.Errorf("viewer %s returned empty result", method)
	}
	return env.Result, nil
}
