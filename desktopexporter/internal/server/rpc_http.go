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

func (s *Server) rpcHandler(writer http.ResponseWriter, request *http.Request) {
	if !isAllowedRPCOrigin(request) {
		http.Error(writer, "Forbidden: cross-origin RPC request", http.StatusForbidden)
		return
	}
	requestCtx := (propagation.TraceContext{}).Extract(request.Context(), propagation.HeaderCarrier(request.Header))
	ctx, endRPC := s.tel.RPCRequest(requestCtx)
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
		responseBytes = s.sendJSONRPCResponse(ctx, writer, nil, nil, rpcError)
		return
	}

	// DuckDB builds response JSON inside the query; EncodeMessage is the only
	// separately measured encoding step.
	method = rpcRequest.Method

	result, err := s.jsonrpcHandler.Handle(ctx, rpcRequest)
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
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if trimmed[0] != '{' {
		var value any
		if err := dec.Decode(&value); err != nil {
			return nil, nil, jsonrpc2.ErrParse
		}
		var trailing any
		if err := dec.Decode(&trailing); err != io.EOF {
			return nil, nil, jsonrpc2.ErrParse
		}
		return nil, nil, jsonrpc2.ErrInvalidRequest
	}
	var env struct {
		JSONRPC any             `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  any             `json:"method"`
		Params  json.RawMessage `json:"params"`
	}
	if err := dec.Decode(&env); err != nil {
		return nil, nil, jsonrpc2.ErrParse
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, nil, jsonrpc2.ErrParse
	}
	if version, ok := env.JSONRPC.(string); !ok || version != "2.0" {
		return nil, nil, jsonrpc2.ErrInvalidRequest
	}
	method, ok := env.Method.(string)
	if !ok || method == "" {
		return nil, nil, jsonrpc2.ErrInvalidRequest
	}
	idTrimmed := bytes.TrimSpace(env.ID)
	if len(idTrimmed) == 0 || bytes.Equal(idTrimmed, []byte("null")) {
		return nil, nil, jsonrpc2.ErrInvalidRequest
	}
	var reqID jsonrpc2.ID
	switch {
	case idTrimmed[0] == '"':
		var strID string
		if err := json.Unmarshal(idTrimmed, &strID); err != nil {
			return nil, nil, jsonrpc2.ErrInvalidRequest
		}
		reqID = jsonrpc2.StringID(strID)
	case isJSONIntegerID(idTrimmed):
		if parsed, err := strconv.ParseInt(string(idTrimmed), 10, 64); err == nil {
			reqID = jsonrpc2.Int64ID(parsed)
		} else {
			reqID = jsonrpc2.StringID(string(idTrimmed))
		}
	default:
		return nil, nil, jsonrpc2.ErrInvalidRequest
	}
	rawID := json.RawMessage(append([]byte(nil), idTrimmed...))
	return &jsonrpc2.Request{
		ID:     reqID,
		Method: method,
		Params: env.Params,
	}, rawID, nil
}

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
	if err := json.Unmarshal(encoded, &envelope); err != nil {
		return nil, err
	}
	envelope["id"] = rawID
	return json.Marshal(envelope)
}

// sendJSONRPCResponse writes the response and returns its encoded size in
// bytes, which the caller records on the RPC span. Returns 0 when the response
// could not be produced. ctx carries the RPC span, so the encode child span
// hangs off the call it belongs to.
func (s *Server) sendJSONRPCResponse(ctx context.Context, writer http.ResponseWriter, rawID json.RawMessage, result any, rpcError error) int {
	response, err := jsonrpc2.NewResponse(jsonrpc2.ID{}, result, rpcError)
	if err != nil {
		s.logger.Error("creating JSON-RPC response", zap.Error(err))
		http.Error(writer, "Internal server error", http.StatusInternalServerError)
		return 0
	}

	// DuckDB query time includes JSON construction, so only EncodeMessage is
	// measured separately.
	endEncode := s.tel.RPCEncode(ctx)
	bytes, err := jsonrpc2.EncodeMessage(response)
	if err == nil && len(rawID) > 0 {
		bytes, err = attachResponseID(bytes, rawID)
	}
	endEncode(err)
	if err != nil {
		s.logger.Error("encoding JSON-RPC response", zap.Error(err))
		http.Error(writer, "Internal server error", http.StatusInternalServerError)
		return 0
	}

	writer.Header().Set("Content-Type", "application/json")
	writer.Write(bytes)
	return len(bytes)
}
