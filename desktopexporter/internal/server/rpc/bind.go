package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
	"golang.org/x/exp/jsonrpc2"
)

// TraceIDWire decodes a trace ID from JSON using EntityID normalization and
// returns ErrInvalidTraceID on invalid input.
type TraceIDWire EntityID

func (id *TraceIDWire) UnmarshalJSON(data []byte) error {
	var e EntityID
	if err := e.UnmarshalJSON(data); err != nil {
		return ErrInvalidTraceID
	}
	*id = TraceIDWire(e)
	return nil
}

func (id TraceIDWire) String() string { return string(id) }

// LogRefWire decodes a log reference from JSON using EntityID normalization and
// returns ErrInvalidLogRef on invalid input.
type LogRefWire EntityID

func (id *LogRefWire) UnmarshalJSON(data []byte) error {
	var e EntityID
	if err := e.UnmarshalJSON(data); err != nil {
		return ErrInvalidLogRef
	}
	*id = LogRefWire(e)
	return nil
}

func (id LogRefWire) String() string { return string(id) }

// MetricRefWire decodes a metric reference from JSON using EntityID
// normalization and returns ErrInvalidMetricRef on invalid input.
type MetricRefWire EntityID

func (id *MetricRefWire) UnmarshalJSON(data []byte) error {
	var e EntityID
	if err := e.UnmarshalJSON(data); err != nil {
		return ErrInvalidMetricRef
	}
	*id = MetricRefWire(e)
	return nil
}

func (id MetricRefWire) String() string { return string(id) }

// EvalRunIDWire decodes an evaluation run ID from JSON using EntityID
// normalization and returns ErrInvalidEvalRunID on invalid input.
type EvalRunIDWire EntityID

func (id *EvalRunIDWire) UnmarshalJSON(data []byte) error {
	var e EntityID
	if err := e.UnmarshalJSON(data); err != nil {
		return ErrInvalidEvalRunID
	}
	*id = EvalRunIDWire(e)
	return nil
}

func (id EvalRunIDWire) String() string { return string(id) }

// ServiceRefWire decodes a service identity reference from JSON using
// discovery.NormalizeServiceRef and returns jsonrpc2.ErrInvalidParams on
// invalid input.
type ServiceRefWire string

func (id *ServiceRefWire) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return jsonrpc2.ErrInvalidParams
	}
	var raw string
	if err := DecodeWire(trimmed, &raw); err != nil {
		return jsonrpc2.ErrInvalidParams
	}
	normalized, err := discovery.NormalizeServiceRef(raw)
	if err != nil {
		return jsonrpc2.ErrInvalidParams
	}
	*id = ServiceRefWire(normalized)
	return nil
}

func (id ServiceRefWire) String() string { return string(id) }

type bindSlotMeta struct {
	name        string
	encodedKey  []byte
	rejectsNull bool
}

var unmarshalerInterface = reflect.TypeFor[json.Unmarshaler]()

func fieldRejectsNull(ft reflect.Type) bool {
	if ft.Kind() == reflect.Pointer {
		return false
	}
	if reflect.PointerTo(ft).Implements(unmarshalerInterface) || ft.Implements(unmarshalerInterface) {
		return false
	}
	switch ft.Kind() {
	case reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64,
		reflect.String:
		return true
	default:
		return false
	}
}

func buildBindSlots(reqType reflect.Type, paramNames []string, minParams int) []bindSlotMeta {
	if reqType.Kind() != reflect.Struct {
		panic(fmt.Sprintf("BindOperation: Req must be a struct, got %s", reqType))
	}
	if minParams < 0 || minParams > len(paramNames) {
		panic(fmt.Sprintf("BindOperation: invalid minParams %d for %d params", minParams, len(paramNames)))
	}
	if len(paramNames) == 0 {
		return nil
	}

	byJSONName := make(map[string]reflect.Type, reqType.NumField())
	for field := range reqType.Fields() {
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("json")
		if tag == "" || tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if name == "" {
			continue
		}
		byJSONName[name] = field.Type
	}

	meta := make([]bindSlotMeta, len(paramNames))
	seen := make(map[string]bool, len(paramNames))
	for i, name := range paramNames {
		if seen[name] {
			panic(fmt.Sprintf("BindOperation: duplicate param name %q for struct %s", name, reqType))
		}
		seen[name] = true
		ft, ok := byJSONName[name]
		if !ok {
			panic(fmt.Sprintf("BindOperation: struct %s has no exported field with json tag %q", reqType, name))
		}
		encodedKey, err := json.Marshal(name)
		if err != nil {
			panic(fmt.Sprintf("BindOperation: encoding param name %q: %v", name, err))
		}
		meta[i] = bindSlotMeta{
			name:        name,
			encodedKey:  encodedKey,
			rejectsNull: fieldRejectsNull(ft),
		}
	}
	return meta
}

// BindOperation wraps a typed RPC handler function into a methodHandler backed
// by DecodeWire / DecodeWireStrict. Positional parameter slots are validated
// against minParams and len(paramNames), null values are rejected for plain
// non-pointer non-Unmarshaler primitive fields, and sentinel JSON-RPC error
// values returned by custom wire unmarshalers are preserved verbatim.
func BindOperation[Req any, Resp any](
	paramNames []string,
	minParams int,
	fn func(*Handler, context.Context, Req) (Resp, error),
) methodHandler {
	namesCopy := make([]string, len(paramNames))
	copy(namesCopy, paramNames)
	meta := buildBindSlots(reflect.TypeFor[Req](), namesCopy, minParams)

	if len(namesCopy) == 0 {
		return func(h *Handler, ctx context.Context, rawParams json.RawMessage) (any, error) {
			if err := validateNoParams(rawParams); err != nil {
				return nil, err
			}
			var zero Req
			resp, err := fn(h, ctx, zero)
			if err != nil {
				return nil, err
			}
			return resp, nil
		}
	}

	return func(h *Handler, ctx context.Context, rawParams json.RawMessage) (any, error) {
		var slots []json.RawMessage
		if err := DecodeWire(rawParams, &slots); err != nil {
			return nil, jsonrpc2.ErrInvalidParams
		}
		if len(slots) < minParams || len(slots) > len(namesCopy) {
			return nil, jsonrpc2.ErrInvalidParams
		}

		var buf bytes.Buffer
		buf.WriteByte('{')
		for i, slot := range slots {
			trimmed := bytes.TrimSpace(slot)
			if meta[i].rejectsNull && bytes.Equal(trimmed, []byte("null")) {
				return nil, jsonrpc2.ErrInvalidParams
			}
			if i > 0 {
				buf.WriteByte(',')
			}
			buf.Write(meta[i].encodedKey)
			buf.WriteByte(':')
			buf.Write(trimmed)
		}
		buf.WriteByte('}')

		var req Req
		if err := DecodeWireStrict(buf.Bytes(), &req); err != nil {
			for _, sentinel := range wireErrorSentinels {
				if errors.Is(err, sentinel) {
					return nil, err
				}
			}
			return nil, jsonrpc2.ErrInvalidParams
		}
		resp, err := fn(h, ctx, req)
		if err != nil {
			return nil, err
		}
		return resp, nil
	}
}

var wireErrorSentinels = []error{
	jsonrpc2.ErrInvalidParams,
	ErrInvalidTraceID,
	ErrInvalidLogRef,
	ErrInvalidMetricRef,
	ErrInvalidQuery,
	ErrInvalidEvalRunID,
	ErrInvalidEvalCaseID,
	ErrInvalidEvalStepID,
	ErrInvalidEvalAnnotationScope,
	ErrInvalidEvalTag,
	ErrEvalNoteTooLong,
}

func bindOp[Req any, Resp any](op Operation, fn func(*Handler, context.Context, Req) (Resp, error)) Operation {
	op.call = BindOperation(op.Params, op.RequiredParams, fn)
	return op
}
