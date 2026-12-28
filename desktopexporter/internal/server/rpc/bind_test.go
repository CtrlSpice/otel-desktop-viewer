package rpc

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/exp/jsonrpc2"
)

func TestBindOperationPositionalAndNamedAndTypes(t *testing.T) {
	type sampleReq struct {
		TraceID TraceIDWire `json:"traceId"`
		Label   string      `json:"label"`
		Note    *string     `json:"note"`
		Limit   Int64Wire   `json:"limit"`
	}

	var got sampleReq
	handler := BindOperation(
		[]string{"traceId", "label", "note", "limit"},
		4,
		func(_ *Handler, _ context.Context, req sampleReq) (sampleReq, error) {
			got = req
			return req, nil
		},
	)

	t.Run("exact int64 JSON number and canonicalized TraceIDWire", func(t *testing.T) {
		raw := json.RawMessage(`["00000000000000000000000000000001","ok",null,9007199254740993]`)
		resp, err := handler(nil, context.Background(), raw)
		require.NoError(t, err)
		assert.Equal(t, TraceIDWire("00000000-0000-0000-0000-000000000001"), got.TraceID)
		assert.Equal(t, "ok", got.Label)
		assert.Nil(t, got.Note)
		assert.Equal(t, int64(9_007_199_254_740_993), got.Limit.Int64())
		assert.Equal(t, got, resp)
	})

	t.Run("exact int64 decimal string and non-null optional pointer string", func(t *testing.T) {
		raw := json.RawMessage(`["00000000000000000000000000000001","ok","hello","9007199254740993"]`)
		_, err := handler(nil, context.Background(), raw)
		require.NoError(t, err)
		require.NotNil(t, got.Note)
		assert.Equal(t, "hello", *got.Note)
		assert.Equal(t, int64(9_007_199_254_740_993), got.Limit.Int64())
	})

	t.Run("rejects null on non-pointer string", func(t *testing.T) {
		raw := json.RawMessage(`["00000000000000000000000000000001",null,null,1]`)
		_, err := handler(nil, context.Background(), raw)
		assert.Equal(t, jsonrpc2.ErrInvalidParams, err)
	})

	t.Run("rejects null on Int64Wire", func(t *testing.T) {
		raw := json.RawMessage(`["00000000000000000000000000000001","ok",null,null]`)
		_, err := handler(nil, context.Background(), raw)
		assert.Equal(t, jsonrpc2.ErrInvalidParams, err)
	})

	t.Run("preserves ErrInvalidTraceID on invalid, null, and non-string", func(t *testing.T) {
		for _, raw := range []string{
			`["not-a-trace-id","ok",null,1]`,
			`[null,"ok",null,1]`,
			`[123,"ok",null,1]`,
		} {
			_, err := handler(nil, context.Background(), json.RawMessage(raw))
			assert.Equal(t, ErrInvalidTraceID, err, "input: %s", raw)
		}
	})

	t.Run("rejects missing and extra positional slots", func(t *testing.T) {
		_, err := handler(nil, context.Background(), json.RawMessage(`["00000000000000000000000000000001","ok",null]`))
		assert.Equal(t, jsonrpc2.ErrInvalidParams, err)

		_, err = handler(nil, context.Background(), json.RawMessage(`["00000000000000000000000000000001","ok",null,1,"extra"]`))
		assert.Equal(t, jsonrpc2.ErrInvalidParams, err)
	})

	t.Run("returns untyped nil on handler error", func(t *testing.T) {
		failing := BindOperation(
			[]string{"label"},
			1,
			func(_ *Handler, _ context.Context, _ struct {
				Label string `json:"label"`
			}) (sampleReq, error) {
				return sampleReq{}, ErrTraceNotFound
			},
		)
		resp, err := failing(nil, context.Background(), json.RawMessage(`["x"]`))
		assert.Equal(t, ErrTraceNotFound, err)
		assert.Nil(t, resp)

		zeroFailing := BindOperation(
			nil,
			0,
			func(_ *Handler, _ context.Context, _ struct{}) (sampleReq, error) {
				return sampleReq{}, ErrTraceNotFound
			},
		)
		resp, err = zeroFailing(nil, context.Background(), nil)
		assert.Equal(t, ErrTraceNotFound, err)
		assert.Nil(t, resp)
	})
}

func TestBindOperationDomainIDWrappers(t *testing.T) {
	t.Run("LogRefWire", func(t *testing.T) {
		var id LogRefWire
		assert.Equal(t, ErrInvalidLogRef, id.UnmarshalJSON([]byte(`"bad"`)))
		assert.Equal(t, ErrInvalidLogRef, id.UnmarshalJSON([]byte(`null`)))
		require.NoError(t, id.UnmarshalJSON([]byte(`"00000000000000000000000000000002"`)))
		assert.Equal(t, "00000000-0000-0000-0000-000000000002", id.String())
	})
	t.Run("MetricRefWire", func(t *testing.T) {
		var id MetricRefWire
		assert.Equal(t, ErrInvalidMetricRef, id.UnmarshalJSON([]byte(`"bad"`)))
		assert.Equal(t, ErrInvalidMetricRef, id.UnmarshalJSON([]byte(`null`)))
		require.NoError(t, id.UnmarshalJSON([]byte(`"00000000000000000000000000000003"`)))
		assert.Equal(t, "00000000-0000-0000-0000-000000000003", id.String())
	})
	t.Run("EvalRunIDWire", func(t *testing.T) {
		var id EvalRunIDWire
		assert.Equal(t, ErrInvalidEvalRunID, id.UnmarshalJSON([]byte(`"bad"`)))
		assert.Equal(t, ErrInvalidEvalRunID, id.UnmarshalJSON([]byte(`null`)))
		require.NoError(t, id.UnmarshalJSON([]byte(`"00000000000000000000000000000004"`)))
		assert.Equal(t, "00000000-0000-0000-0000-000000000004", id.String())
	})
}

func TestBindOperationViaHandleAndCallDirect(t *testing.T) {
	h := setupHandler(t)
	ctx := context.Background()

	t.Run("getTraceSpanCount named and positional and invalid", func(t *testing.T) {
		posResp, err := h.Handle(ctx, createRequest("getTraceSpanCount", []any{"00000000000000000000000000000001"}))
		require.NoError(t, err)
		assert.Equal(t, int64(0), posResp)

		namedResp, err := h.Handle(ctx, createRequest("getTraceSpanCount", map[string]any{"traceId": "00000000000000000000000000000001"}))
		require.NoError(t, err)
		assert.Equal(t, int64(0), namedResp)

		directResp, err := h.CallDirect(ctx, "getTraceSpanCount", map[string]any{"traceId": "00000000000000000000000000000001"})
		require.NoError(t, err)
		assert.Equal(t, int64(0), directResp)

		_, err = h.Handle(ctx, createRequest("getTraceSpanCount", []any{"not-a-trace-id"}))
		assert.Equal(t, ErrInvalidTraceID, err)

		_, err = h.CallDirect(ctx, "getTraceSpanCount", map[string]any{"traceId": nil})
		assert.Equal(t, ErrInvalidTraceID, err)
	})

	t.Run("getFieldValueCompletions Int64Wire via named Handle and CallDirect", func(t *testing.T) {
		resp, err := h.Handle(ctx, createRequest("getFieldValueCompletions", map[string]any{
			"signal": "traces",
			"field":  "name",
			"term":   "",
			"limit":  json.Number("9007199254740993"),
		}))
		require.NoError(t, err)
		assert.NotNil(t, resp)

		_, err = h.CallDirect(ctx, "getFieldValueCompletions", map[string]any{
			"signal": "traces",
			"field":  "name",
			"term":   "",
			"limit":  nil,
		})
		assert.Equal(t, jsonrpc2.ErrInvalidParams, err)
	})

	t.Run("listEvalTags optional nullable evaluation", func(t *testing.T) {
		for _, params := range []any{
			[]any{},
			[]any{nil},
			[]any{"my-eval"},
			map[string]any{},
			map[string]any{"evaluation": nil},
			map[string]any{"evaluation": "my-eval"},
		} {
			_, err := h.CallDirect(ctx, "listEvalTags", params)
			require.NoError(t, err, "params: %#v", params)
		}
		_, err := h.CallDirect(ctx, "listEvalTags", []any{123})
		assert.Equal(t, jsonrpc2.ErrInvalidParams, err)
	})

	t.Run("deleteEvalRun preserves ErrInvalidEvalRunID", func(t *testing.T) {
		_, err := h.Handle(ctx, createRequest("deleteEvalRun", []any{"bad-run-id"}))
		assert.Equal(t, ErrInvalidEvalRunID, err)
	})

	t.Run("getStats zero-param accepts empty array and empty object", func(t *testing.T) {
		_, err := h.Handle(ctx, createRequest("getStats", map[string]any{}))
		require.NoError(t, err)
		_, err = h.CallDirect(ctx, "getStats", nil)
		require.NoError(t, err)
		_, err = h.Handle(ctx, createRequest("getStats", []any{"unexpected"}))
		assert.Equal(t, jsonrpc2.ErrInvalidParams, err)
	})

	t.Run("getSpanLogs Arrow accepts named spanId and traceId directly", func(t *testing.T) {
		_, _, err := h.ReadArrowDirect(ctx, "getSpanLogs", map[string]any{
			"spanId":  "0000000000000001",
			"traceId": "00000000000000000000000000000001",
		})
		require.NoError(t, err)
	})

	t.Run("handlerRead and handlerSnapshotRead return untyped nil on error", func(t *testing.T) {
		res, err := h.CallDirect(ctx, "getTraceView", []any{"00000000000000000000000000000001"})
		assert.Equal(t, ErrTraceNotFound, err)
		assert.True(t, res == nil, "handlerRead error must return untyped nil, got %T", res)

		snapRawRes, snapRawErr := handlerSnapshotRead(ctx, h, func(*sql.Tx) (json.RawMessage, error) {
			return nil, context.Canceled
		})
		assert.Equal(t, ErrRequestCanceled, snapRawErr)
		assert.True(t, snapRawRes == nil, "handlerSnapshotRead[json.RawMessage] error must return untyped nil, got %T", snapRawRes)

		type sampleStruct struct{ Count int }
		snapStructRes, snapStructErr := handlerSnapshotRead(ctx, h, func(*sql.Tx) (sampleStruct, error) {
			return sampleStruct{}, context.DeadlineExceeded
		})
		assert.Equal(t, ErrRequestCanceled, snapStructErr)
		assert.True(t, snapStructRes == nil, "handlerSnapshotRead[sampleStruct] error must return untyped nil, got %T", snapStructRes)
	})
}

func TestRegistryImmutability(t *testing.T) {
	reg := DefaultRegistry()

	op, ok := reg.Lookup("getMetricSeries")
	require.True(t, ok)
	origFirst := op.Params[0]
	op.Params[0] = "MUTATED"

	opAgain, ok := reg.Lookup("getMetricSeries")
	require.True(t, ok)
	assert.Equal(t, origFirst, opAgain.Params[0])

	named, ok := reg.NamedParamNames("getMetricSeries")
	require.True(t, ok)
	named[0] = "MUTATED"
	namedAgain, ok := reg.NamedParamNames("getMetricSeries")
	require.True(t, ok)
	assert.Equal(t, origFirst, namedAgain[0])

	methods := reg.Methods()
	origMethod := methods[0]
	methods[0] = "MUTATED"
	assert.Equal(t, origMethod, reg.Methods()[0])

	arrowMethods := reg.ArrowMethods()
	origArrow := arrowMethods[0]
	arrowMethods[0] = "MUTATED"
	assert.Equal(t, origArrow, reg.ArrowMethods()[0])
}
