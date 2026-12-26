package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/rpc"
	"go.opentelemetry.io/otel/propagation"
	"go.uber.org/zap"
	"golang.org/x/exp/jsonrpc2"
)

func (s *HTTPServer) serveRPC(writer http.ResponseWriter, request *http.Request) {
	requestCtx := (propagation.TraceContext{}).Extract(request.Context(), propagation.HeaderCarrier(request.Header))
	ctx, endRPC := s.host.tel.RPCRequest(requestCtx)
	var method string
	var responseBytes int
	var rpcError error
	defer func() { endRPC(method, responseBytes, rpcError) }()

	bodyLimit := int64(rpc.MaxRequestBodyBytes)
	limited := http.MaxBytesReader(writer, request.Body, bodyLimit)
	body, err := io.ReadAll(limited)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			rpcError = fmt.Errorf("%w: request body too large", jsonrpc2.ErrInvalidRequest)
			responseBytes = s.sendJSONRPCResponse(ctx, writer, nil, nil, rpcError)
			return
		}
		rpcError = jsonrpc2.ErrInternal
		responseBytes = s.sendJSONRPCResponse(ctx, writer, nil, nil, rpcError)
		return
	}

	// encoding/json replaces invalid UTF-8 silently. Reject malformed requests
	// before decoding.
	if !utf8.Valid(body) {
		rpcError = jsonrpc2.ErrParse
		responseBytes = s.sendJSONRPCResponse(ctx, writer, nil, nil, rpcError)
		return
	}
	rpcRequest, rawID, decodeErr := decodeJSONRPCRequest(body)
	if decodeErr != nil {
		rpcError = decodeErr
		responseBytes = s.sendJSONRPCResponse(ctx, writer, rawID, nil, rpcError)
		return
	}

	// DuckDB builds response JSON inside the query; EncodeMessage is the only
	// separately measured encoding step.
	method = rpcRequest.Method

	result, err := s.host.rpcHandler.Handle(ctx, rpcRequest)
	if err != nil {
		rpcError = err
		responseBytes = s.sendJSONRPCResponse(ctx, writer, rawID, nil, err)
		return
	}

	responseBytes = s.sendJSONRPCResponse(ctx, writer, rawID, result, nil)
}

func decodeJSONRPCRequest(body []byte) (*jsonrpc2.Request, json.RawMessage, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, nil, jsonrpc2.ErrParse
	}
	if trimmed[0] != '{' {
		if err := rpc.ValidateWireSingleValue(trimmed); err != nil {
			return nil, nil, jsonrpc2.ErrParse
		}
		return nil, nil, jsonrpc2.ErrInvalidRequest
	}

	fields, duplicates, err := rpc.ScanJSONObject(trimmed)
	if err != nil {
		return nil, nil, jsonrpc2.ErrParse
	}

	// Validate "id" before other envelope checks so valid request IDs
	// (including integers above 2^53) echo back on -32600 error responses.
	if duplicates["id"] {
		return nil, nil, jsonrpc2.ErrInvalidRequest
	}
	rawIDField, hasID := fields["id"]
	if !hasID {
		return nil, nil, jsonrpc2.ErrInvalidRequest
	}
	reqID, rawID, ok := parseJSONRPCID(rawIDField)
	if !ok {
		return nil, nil, jsonrpc2.ErrInvalidRequest
	}

	if len(duplicates) > 0 {
		return nil, rawID, jsonrpc2.ErrInvalidRequest
	}
	for key := range fields {
		switch key {
		case "jsonrpc", "id", "method", "params":
		default:
			return nil, rawID, jsonrpc2.ErrInvalidRequest
		}
	}

	var version string
	if rawVersion, ok := fields["jsonrpc"]; !ok || rpc.DecodeWire(rawVersion, &version) != nil || version != "2.0" {
		return nil, rawID, jsonrpc2.ErrInvalidRequest
	}
	var method string
	if rawMethod, ok := fields["method"]; !ok || rpc.DecodeWire(rawMethod, &method) != nil || method == "" {
		return nil, rawID, jsonrpc2.ErrInvalidRequest
	}

	return &jsonrpc2.Request{
		ID:     reqID,
		Method: method,
		Params: fields["params"],
	}, rawID, nil
}

// parseJSONRPCID validates a non-null JSON-RPC request ID (string or integer)
// and returns the jsonrpc2.ID for dispatch alongside the exact raw JSON token.
// rawID bypasses jsonrpc2.ID on the response path because jsonrpc2.ID only
// supports int64 and string, which would turn uint64 IDs above MaxInt64 into strings.
func parseJSONRPCID(raw json.RawMessage) (jsonrpc2.ID, json.RawMessage, bool) {
	idTrimmed := bytes.TrimSpace(raw)
	if len(idTrimmed) == 0 || bytes.Equal(idTrimmed, []byte("null")) {
		return jsonrpc2.ID{}, nil, false
	}
	var reqID jsonrpc2.ID
	switch {
	case idTrimmed[0] == '"':
		var strID string
		if err := rpc.DecodeWire(idTrimmed, &strID); err != nil {
			return jsonrpc2.ID{}, nil, false
		}
		reqID = jsonrpc2.StringID(strID)
	case isJSONIntegerID(idTrimmed):
		if parsed, err := strconv.ParseInt(string(idTrimmed), 10, 64); err == nil {
			reqID = jsonrpc2.Int64ID(parsed)
		} else {
			reqID = jsonrpc2.StringID(string(idTrimmed))
		}
	default:
		return jsonrpc2.ID{}, nil, false
	}
	return reqID, json.RawMessage(append([]byte(nil), idTrimmed...)), true
}

// isJSONIntegerID caps token length at 256 bytes to reject oversized numeric
// IDs before allocation or string storage in jsonrpc2.ID.
func isJSONIntegerID(raw []byte) bool {
	if len(raw) == 0 || len(raw) > 256 {
		return false
	}
	i := 0
	if raw[0] == '-' {
		i++
		if i == len(raw) {
			return false
		}
	}
	if raw[i] == '0' {
		return i+1 == len(raw)
	}
	if raw[i] < '1' || raw[i] > '9' {
		return false
	}
	for i++; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return false
		}
	}
	return true
}

func attachResponseID(encoded []byte, rawID json.RawMessage) ([]byte, error) {
	var envelope map[string]json.RawMessage
	if err := rpc.DecodeWire(encoded, &envelope); err != nil {
		return nil, err
	}
	envelope["id"] = rawID
	return json.Marshal(envelope)
}

// sendJSONRPCResponse writes the response and returns its encoded size in
// bytes, which the caller records on the RPC span. Returns 0 when the response
// could not be produced. ctx carries the RPC span, so the encode child span
// hangs off the call it belongs to.
func (s *HTTPServer) sendJSONRPCResponse(ctx context.Context, writer http.ResponseWriter, rawID json.RawMessage, result any, rpcError error) int {
	response, err := jsonrpc2.NewResponse(jsonrpc2.ID{}, result, rpcError)
	if err != nil {
		s.host.logger.Error("creating JSON-RPC response", zap.Error(err))
		http.Error(writer, "Internal server error", http.StatusInternalServerError)
		return 0
	}

	// DuckDB query time includes JSON construction, so only EncodeMessage is
	// measured separately.
	endEncode := s.host.tel.RPCEncode(ctx)
	bytes, err := jsonrpc2.EncodeMessage(response)
	if err == nil {
		id := rawID
		if len(id) == 0 && rpcError != nil {
			id = json.RawMessage("null")
		}
		if len(id) > 0 {
			bytes, err = attachResponseID(bytes, id)
		}
	}
	endEncode(err)
	if err != nil {
		s.host.logger.Error("encoding JSON-RPC response", zap.Error(err))
		http.Error(writer, "Internal server error", http.StatusInternalServerError)
		return 0
	}

	writer.Header().Set("Content-Type", "application/json")
	writer.Write(bytes)
	return len(bytes)
}
