package rpc

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	pv "github.com/apache/arrow-go/v18/parquet/variant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.uber.org/zap"
	"golang.org/x/exp/jsonrpc2"
)

func TestSearchTraceSummaries(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		handler := setupHandler(t)

		req := createRequest("searchTraceSummaries", []string{"0", strconv.FormatInt(1<<63-1, 10)})
		result, err := handler.Handle(context.Background(), req)

		assert.NoError(t, err)
		raw, ok := result.(json.RawMessage)
		assert.True(t, ok, "Expected json.RawMessage, got %T", result)
		var summaries []map[string]any
		assert.NoError(t, json.Unmarshal(raw, &summaries))
		assert.Len(t, summaries, 0)
	})

	t.Run("With Data", func(t *testing.T) {
		handler := setupHandlerWithData(t)

		req := createRequest("searchTraceSummaries", []string{"0", strconv.FormatInt(1<<63-1, 10)})
		result, err := handler.Handle(context.Background(), req)

		assert.NoError(t, err)
		raw, ok := result.(json.RawMessage)
		assert.True(t, ok, "Expected json.RawMessage, got %T", result)
		var summaries []map[string]any
		assert.NoError(t, json.Unmarshal(raw, &summaries))
		require.Len(t, summaries, 1, "searchTraceSummaries should return the ingested trace")
		assert.Equal(t, testTraceIDHex, summaries[0]["traceId"])
	})

	t.Run("Garbage traceId in query tree", func(t *testing.T) {
		handler := setupHandlerWithData(t)

		query := map[string]any{
			"id":   "q-garbage",
			"type": "condition",
			"query": map[string]any{
				"field":         map[string]any{"name": "traceId", "searchScope": "field"},
				"fieldOperator": "=",
				"value":         "not-a-trace",
			},
		}
		req := createRequest("searchTraceSummaries", []any{"0", strconv.FormatInt(1<<63-1, 10), query})
		result, err := handler.Handle(context.Background(), req)

		assert.NoError(t, err, "garbage trace ID in search must not surface -32603")
		raw, ok := result.(json.RawMessage)
		require.True(t, ok)
		var summaries []map[string]any
		assert.NoError(t, json.Unmarshal(raw, &summaries))
		assert.Empty(t, summaries)
	})

	t.Run("Limit", func(t *testing.T) {
		handler := setupHandlerWithData(t)

		maxTime := strconv.FormatInt(1<<63-1, 10)
		result, err := handler.Handle(context.Background(), createRequest("searchTraceSummaries", []any{"0", maxTime, nil, 1}))
		require.NoError(t, err)
		raw, ok := result.(json.RawMessage)
		require.True(t, ok)
		var summaries []map[string]any
		require.NoError(t, json.Unmarshal(raw, &summaries))
		require.Len(t, summaries, 1)

		result, err = handler.Handle(context.Background(), createRequest("searchTraceSummaries", []any{"0", maxTime, nil, 0}))
		assert.Nil(t, result)
		assert.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)
	})
}

func TestGetTraceView(t *testing.T) {
	handler := setupHandlerWithData(t)
	t.Run("Selected spans", func(t *testing.T) {
		result, err := handler.Handle(context.Background(), createRequest("getTraceView", map[string]any{
			"traceId": testTraceIDHex, "spanIds": []string{"ffffffffffffffff"},
		}))
		require.NoError(t, err)
		var trace map[string]any
		require.NoError(t, json.Unmarshal(result.(json.RawMessage), &trace))
		require.Empty(t, trace["spans"])
	})
	t.Run("Reject invalid selections", func(t *testing.T) {
		for _, ids := range []any{[]string{}, []string{"bad"}, "0000000000000001", make([]string, 257)} {
			_, err := handler.Handle(context.Background(), createRequest("getTraceView", map[string]any{"traceId": testTraceIDHex, "spanIds": ids}))
			require.Error(t, err)
		}
	})

	t.Run("Found", func(t *testing.T) {
		req := createRequest("getTraceView", []string{testTraceIDHex})
		result, err := handler.Handle(context.Background(), req)

		assert.NoError(t, err)
		raw, ok := result.(json.RawMessage)
		assert.True(t, ok, "Expected json.RawMessage, got %T", result)
		var trace map[string]any
		assert.NoError(t, json.Unmarshal(raw, &trace))
		assert.Equal(t, testTraceIDHex, trace["traceId"])
		spans, _ := trace["spans"].([]any)
		assert.Len(t, spans, 1)
	})

	t.Run("Not Found", func(t *testing.T) {
		req := createRequest("getTraceView", []string{"00000000-0000-0000-0000-000000000099"})
		result, err := handler.Handle(context.Background(), req)

		assert.Error(t, err)
		assert.Nil(t, result)
		assert.Equal(t, ErrTraceNotFound, err)
	})
}

func TestClearTraces(t *testing.T) {
	handler := setupHandlerWithData(t)

	req := createRequest("clearTraces", nil)
	result, err := handler.Handle(context.Background(), req)

	assert.NoError(t, err)
	assert.Equal(t, "Traces cleared successfully", result)

	searchReq := createRequest("searchTraceSummaries", []string{"0", strconv.FormatInt(1<<63-1, 10)})
	searchResult, searchErr := handler.Handle(context.Background(), searchReq)
	assert.NoError(t, searchErr)
	raw, ok := searchResult.(json.RawMessage)
	assert.True(t, ok)
	var summaries []map[string]any
	assert.NoError(t, json.Unmarshal(raw, &summaries))
	assert.Len(t, summaries, 0)
}

func TestGetTraceReturnsOnlyCompactOverviewFields(t *testing.T) {
	handler := setupHandlerWithData(t)
	result, err := handler.Handle(context.Background(), createRequest("getTraceOverview", map[string]any{"traceId": testTraceIDHex}))
	require.NoError(t, err)
	overview, ok := result.(compactTraceResult)
	require.True(t, ok, "expected compactTraceResult, got %T", result)
	require.Equal(t, testTraceIDHex, overview.Trace.TraceID)
	require.EqualValues(t, len(overview.Spans), overview.Trace.SpanCount)
	require.Equal(t, len(overview.Logs), overview.Trace.LogCount)
	require.NotEmpty(t, overview.Trace.StartTime)
	require.NotEmpty(t, overview.Trace.DurationNs)
	require.NotEmpty(t, overview.Spans)
	require.Equal(t, "pumpkin.pie", overview.Spans[0].Service)
	require.Len(t, overview.Logs, 1)
	require.Equal(t, "INFO", overview.Logs[0].Severity)
	require.Equal(t, "test log message", overview.Logs[0].Body)

	encoded, err := json.Marshal(overview)
	require.NoError(t, err)
	var shape map[string]any
	require.NoError(t, json.Unmarshal(encoded, &shape))
	require.ElementsMatch(t, []string{"trace", "spans", "logs"}, serverMapKeys(shape))
	require.ElementsMatch(t, []string{"traceId", "spanCount", "logCount", "startTime", "durationNs"}, serverMapKeys(shape["trace"].(map[string]any)))
	require.ElementsMatch(t, []string{"spanId", "parentSpanId", "service", "name", "statusCode", "startOffsetNs", "durationNs", "selfDurationNs"}, serverMapKeys(shape["spans"].([]any)[0].(map[string]any)))
	require.ElementsMatch(t, []string{"timestamp", "spanId", "severity", "service", "eventName", "body"}, serverMapKeys(shape["logs"].([]any)[0].(map[string]any)))
	require.NotContains(t, string(encoded), "attributes")
	require.NotContains(t, string(encoded), "severityNumber")
	require.NotContains(t, string(encoded), "schemaUrl")
}

func TestGetTraceComputesExactUnsignedTimingAndStableOrder(t *testing.T) {
	s, err := store.NewStore(context.Background(), "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	traces := ptrace.NewTraces()
	rs := traces.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "exact")
	ss := rs.ScopeSpans().AppendEmpty()
	traceID := pcommon.TraceID{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 3}
	maximum := ^uint64(0)
	later := ss.Spans().AppendEmpty()
	later.SetTraceID(traceID)
	later.SetSpanID(pcommon.SpanID{0, 0, 0, 0, 0, 0, 0, 2})
	later.SetName("later")
	later.SetStartTimestamp(pcommon.Timestamp(maximum - 500))
	later.SetEndTimestamp(pcommon.Timestamp(maximum - 505))
	earlier := ss.Spans().AppendEmpty()
	earlier.SetTraceID(traceID)
	earlier.SetSpanID(pcommon.SpanID{0, 0, 0, 0, 0, 0, 0, 1})
	earlier.SetName("earlier")
	earlier.SetStartTimestamp(pcommon.Timestamp(maximum - 1000))
	earlier.SetEndTimestamp(pcommon.Timestamp(maximum - 900))
	sealedTraces := redactiontest.SealTraces(t, traces)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(context.Background(), conn, sealedTraces)
		return err
	}))

	result, err := NewHandler(s, zap.NewNop()).Handle(context.Background(), createRequest("getTraceOverview", []string{"00000000000000000000000000000003"}))
	require.NoError(t, err)
	overview := result.(compactTraceResult)
	require.Equal(t, "18446744073709550615", overview.Trace.StartTime)
	require.Equal(t, "495", overview.Trace.DurationNs)
	require.Len(t, overview.Spans, 2)
	require.Equal(t, "0000000000000001", overview.Spans[0].SpanID)
	require.Equal(t, "0", overview.Spans[0].StartOffsetNs)
	require.Equal(t, "100", overview.Spans[0].DurationNs)
	require.Equal(t, "0000000000000002", overview.Spans[1].SpanID)
	require.Equal(t, "500", overview.Spans[1].StartOffsetNs)
	require.Equal(t, "-5", overview.Spans[1].DurationNs)
}

func TestGetTraceValidatesIDAndContext(t *testing.T) {
	handler := setupHandler(t)
	result, err := handler.Handle(context.Background(), createRequest("getTraceOverview", []string{"not-a-trace-id"}))
	require.Nil(t, result)
	require.Equal(t, ErrInvalidTraceID, err)

	result, err = handler.Handle(context.Background(), createRequest("getTraceOverview", []string{"00000000000000000000000000000002"}))
	require.Nil(t, result)
	require.ErrorIs(t, err, ErrTraceNotFound)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err = setupHandlerWithData(t).Handle(ctx, createRequest("getTraceOverview", []string{testTraceIDHex}))
	require.Nil(t, result)
	require.ErrorIs(t, err, ErrRequestCanceled)
}

func TestCompactTraceLogsPreservesNullAndDanglingSpanIDs(t *testing.T) {
	logs, err := compactTraceLogs(json.RawMessage(`[
		{"timestamp":"18446744073709551615","spanId":null,"severityText":"","severityNumber":9,"serviceName":"api","eventName":"","bodyPreview":"preview"},
		{"timestamp":"18446744073709551614","spanId":"ffffffffffffffff","severityText":"CUSTOM","severityNumber":0,"serviceName":"worker","eventName":"retry","bodyPreview":"dangling"}
	]`))
	require.NoError(t, err)
	require.Len(t, logs, 2)
	require.Nil(t, logs[0].SpanID)
	require.Equal(t, "INFO", logs[0].Severity)
	require.Equal(t, "preview", logs[0].Body)
	require.NotNil(t, logs[1].SpanID)
	require.Equal(t, "ffffffffffffffff", *logs[1].SpanID)
	require.Equal(t, "CUSTOM", logs[1].Severity)
}

func TestLogSeverityLabelUsesReceivedTextOrExactNumberBand(t *testing.T) {
	for _, tc := range []struct {
		text, number, want string
	}{
		{"CUSTOM", "not-a-number", "CUSTOM"},
		{"", "0", "UNSPECIFIED"},
		{"", "1", "TRACE"},
		{"", "4", "TRACE"},
		{"", "5", "DEBUG"},
		{"", "24", "FATAL"},
		{"", "25", "Unknown (25)"},
		{"", "-1", "Unknown (-1)"},
	} {
		got, err := logSeverityLabel(tc.text, json.Number(tc.number))
		require.NoError(t, err)
		require.Equal(t, tc.want, got)
	}
	_, err := logSeverityLabel("", json.Number("not-a-number"))
	require.ErrorContains(t, err, "decode log severity number")
}

func TestGetSpanResolutionNeverGuesses(t *testing.T) {
	handler := setupHandler(t)
	spanID := pcommon.SpanID{7: 42}
	data := ptrace.NewTraces()
	for _, last := range []byte{4, 2, 3, 1} {
		rs := data.ResourceSpans().AppendEmpty()
		ss := rs.ScopeSpans().AppendEmpty()
		span := ss.Spans().AppendEmpty()
		span.SetTraceID(pcommon.TraceID{15: last})
		span.SetSpanID(spanID)
		span.SetName(fmt.Sprintf("trace-%d", last))
		span.SetStartTimestamp(1)
		span.SetEndTimestamp(2)
	}
	sealedData := redactiontest.SealTraces(t, data)
	require.NoError(t, handler.store.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(context.Background(), conn, sealedData)
		return err
	}))

	result, err := handler.Handle(context.Background(), createRequest("getSpan", map[string]any{"spanId": "000000000000002A"}))
	require.NoError(t, err)
	ambiguous := result.(spanAmbiguousResult)
	require.EqualValues(t, 4, ambiguous.MatchCount)
	var summaries []struct {
		TraceID string `json:"traceId"`
		SpanID  string `json:"spanId"`
		Name    string `json:"name"`
	}
	require.NoError(t, json.Unmarshal(ambiguous.Summaries, &summaries))
	require.Equal(t, []string{
		"00000000000000000000000000000001",
		"00000000000000000000000000000002",
		"00000000000000000000000000000003",
		"00000000000000000000000000000004",
	}, []string{summaries[0].TraceID, summaries[1].TraceID, summaries[2].TraceID, summaries[3].TraceID})
	require.Equal(t, "000000000000002a", summaries[0].SpanID)
	require.Equal(t, "trace-1", summaries[0].Name)
	require.False(t, ambiguous.Truncated)
	require.Equal(t, "000000000000002a", ambiguous.SpanID)

	result, err = handler.Handle(context.Background(), createRequest("getSpan", []any{"000000000000002a", "00000000000000000000000000000003"}))
	require.NoError(t, err)
	found := result.(spanFoundResult)
	require.Equal(t, "00000000000000000000000000000003", found.TraceID)
	require.Contains(t, string(found.Span), `"name":"trace-3"`)

	require.NoError(t, handler.store.WithDBWrite(func(db *sql.DB) error {
		_, err := db.Exec(`delete from spans where trace_id in (?::uuid, ?::uuid)`,
			"00000000000000000000000000000003", "00000000000000000000000000000004")
		return err
	}))
	result, err = handler.Handle(context.Background(), createRequest("getSpan", []any{"000000000000002a"}))
	require.NoError(t, err)
	require.EqualValues(t, 2, result.(spanAmbiguousResult).MatchCount)

	require.NoError(t, handler.store.WithDBWrite(func(db *sql.DB) error {
		_, err := db.Exec(`delete from spans where trace_id = ?::uuid`, "00000000000000000000000000000002")
		return err
	}))
	result, err = handler.Handle(context.Background(), createRequest("getSpan", []any{"000000000000002a"}))
	require.NoError(t, err)
	require.Equal(t, "00000000000000000000000000000001", result.(spanFoundResult).TraceID)

	result, err = handler.Handle(context.Background(), createRequest("getSpan", []any{"000000000000002a", "00000000000000000000000000000009"}))
	require.NoError(t, err)
	missing := result.(spanNotFoundResult)
	require.Equal(t, "notFound", missing.Status)
	require.NotNil(t, missing.TraceID)
	require.Equal(t, "00000000000000000000000000000009", *missing.TraceID)
}

func TestGetSpanAmbiguityUsesLookaheadAndExactCount(t *testing.T) {
	handler := setupHandler(t)
	data := ptrace.NewTraces()
	for i := byte(1); i <= 30; i++ {
		rs := data.ResourceSpans().AppendEmpty()
		rs.Resource().Attributes().PutStr("service.name", "api")
		span := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
		span.SetTraceID(pcommon.TraceID{15: i})
		span.SetSpanID(pcommon.SpanID{7: 42})
		span.SetName(fmt.Sprintf("span-%02d", i))
		span.SetStartTimestamp(pcommon.Timestamp(i))
		span.SetEndTimestamp(pcommon.Timestamp(i + 1))
	}
	sealedData := redactiontest.SealTraces(t, data)
	require.NoError(t, handler.store.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(context.Background(), conn, sealedData)
		return err
	}))

	result, err := handler.Handle(context.Background(), createRequest("getSpan", map[string]any{
		"spanId": "000000000000002a", "limit": 29,
	}))
	require.NoError(t, err)
	ambiguous := result.(spanAmbiguousResult)
	require.EqualValues(t, 30, ambiguous.MatchCount)
	require.True(t, ambiguous.Truncated)
	var summaries []map[string]any
	require.NoError(t, json.Unmarshal(ambiguous.Summaries, &summaries))
	require.Len(t, summaries, 29)
	require.Equal(t, "0000000000000000000000000000001e", summaries[0]["traceId"])
	require.Equal(t, "00000000000000000000000000000002", summaries[28]["traceId"])
}

func TestGetSpanNotFoundValidationAndCancellation(t *testing.T) {
	handler := setupHandler(t)
	result, err := handler.Handle(context.Background(), createRequest("getSpan", map[string]any{"spanId": "0000000000000000"}))
	require.NoError(t, err)
	missing := result.(spanNotFoundResult)
	require.Nil(t, missing.TraceID)
	require.Equal(t, "0000000000000000", missing.SpanID)

	for _, params := range []any{
		[]any{}, []any{"0"}, []any{"000000000000000g"}, []any{42}, []any{"0000000000000001", "bad-trace"},
		[]any{"0000000000000001", nil, 0}, []any{"0000000000000001", nil, math.MaxInt64},
		map[string]any{"spanId": "0000000000000001", "unknown": "x"},
	} {
		result, err = handler.Handle(context.Background(), createRequest("getSpan", params))
		require.Nil(t, result)
		require.Error(t, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err = handler.Handle(ctx, createRequest("getSpan", []any{"0000000000000001"}))
	require.Nil(t, result)
	require.ErrorIs(t, err, ErrRequestCanceled)
}

func TestGetSpanReturnsFullExactDetailAndOnlyCompositeLogs(t *testing.T) {
	handler := setupHandler(t)
	traceID := pcommon.TraceID{15: 7}
	otherTraceID := pcommon.TraceID{15: 8}
	spanID := pcommon.SpanID{7: 9}
	data := ptrace.NewTraces()
	for _, id := range []pcommon.TraceID{traceID, otherTraceID} {
		rs := data.ResourceSpans().AppendEmpty()
		rs.SetSchemaUrl("resource-schema")
		rs.Resource().SetDroppedAttributesCount(10)
		rs.Resource().Attributes().PutStr("service.name", "exact")
		ss := rs.ScopeSpans().AppendEmpty()
		ss.SetSchemaUrl("scope-schema")
		ss.Scope().SetName("scope")
		ss.Scope().SetVersion("1")
		ss.Scope().SetDroppedAttributesCount(11)
		span := ss.Spans().AppendEmpty()
		span.SetTraceID(id)
		span.SetSpanID(spanID)
		span.SetFlags(0xffffffff)
		span.SetName("exact span")
		span.SetKind(ptrace.SpanKindServer)
		span.SetStartTimestamp(pcommon.Timestamp(^uint64(0) - 10))
		span.SetEndTimestamp(pcommon.Timestamp(^uint64(0)))
		span.SetDroppedAttributesCount(12)
		span.SetDroppedEventsCount(13)
		span.SetDroppedLinksCount(14)
		span.Status().SetCode(ptrace.StatusCodeError)
		span.Attributes().PutInt("max", math.MaxInt64)
		span.Attributes().PutDouble("negative-zero", math.Copysign(0, -1))
		span.Attributes().PutDouble("infinity", math.Inf(1))
		event := span.Events().AppendEmpty()
		event.SetName("event")
		event.SetTimestamp(pcommon.Timestamp(^uint64(0) - 1))
		event.SetDroppedAttributesCount(15)
		link := span.Links().AppendEmpty()
		link.SetFlags(16)
		link.SetDroppedAttributesCount(17)
	}
	sealedData := redactiontest.SealTraces(t, data)
	require.NoError(t, handler.store.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(context.Background(), conn, sealedData)
		return err
	}))

	logData := plog.NewLogs()
	for i, id := range []pcommon.TraceID{traceID, otherTraceID} {
		rl := logData.ResourceLogs().AppendEmpty()
		rl.SetSchemaUrl("log-resource-schema")
		rl.Resource().SetDroppedAttributesCount(20)
		sl := rl.ScopeLogs().AppendEmpty()
		sl.SetSchemaUrl("log-scope-schema")
		sl.Scope().SetName("log-scope")
		record := sl.LogRecords().AppendEmpty()
		record.SetTraceID(id)
		record.SetSpanID(spanID)
		record.SetTimestamp(pcommon.Timestamp(^uint64(0) - uint64(i)))
		record.SetObservedTimestamp(pcommon.Timestamp(^uint64(0)))
		record.SetFlags(21)
		record.SetDroppedAttributesCount(22)
		record.Body().SetStr(fmt.Sprintf("trace-%d", id[15]))
	}
	sealedLogs := redactiontest.SealLogs(t, logData)
	require.NoError(t, handler.store.WithConn(func(conn driver.Conn) error {
		_, err := logs.IngestReport(context.Background(), conn, sealedLogs)
		return err
	}))

	result, err := handler.Handle(context.Background(), createRequest("getSpan", map[string]any{
		"spanId": "0000000000000009", "traceId": "00000000000000000000000000000007",
	}))
	require.NoError(t, err)
	found := result.(spanFoundResult)
	encoded, err := json.Marshal(found)
	require.NoError(t, err)
	text := string(encoded)
	for _, want := range []string{
		`"startTime":"18446744073709551605"`, `"endTime":"18446744073709551615"`,
		`"value":"9223372036854775807"`, `"value":"0x8000000000000000"`, `"value":"0x7ff0000000000000"`,
		`"traceId":null`, `"spanId":null`, `"flags":4294967295`, `"kindCode":2`, `"statusCodeValue":2`,
		`"droppedAttributesCount":12`, `"droppedEventsCount":13`, `"droppedLinksCount":14`,
		`"resourceSchemaUrl":"resource-schema"`, `"scopeSchemaUrl":"scope-schema"`,
		`"resourceSchemaUrl":"log-resource-schema"`, `"scopeSchemaUrl":"log-scope-schema"`, `"trace-7"`,
	} {
		require.Contains(t, text, want)
	}
	require.NotContains(t, text, "trace-8")
}

func TestGetTraceAttributeDefinitions(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		handler := setupHandler(t)

		req := createRequest("getTraceAttributeDefinitions", []any{})
		result, err := handler.Handle(context.Background(), req)

		assert.NoError(t, err)
		raw, ok := result.(json.RawMessage)
		assert.True(t, ok, "Expected json.RawMessage, got %T", result)
		assert.Equal(t, []byte("[]"), []byte(raw), "empty range should return []")
	})

	t.Run("With Data", func(t *testing.T) {
		handler := setupHandlerWithData(t)

		req := createRequest("getTraceAttributeDefinitions", []any{})
		result, err := handler.Handle(context.Background(), req)

		assert.NoError(t, err)
		raw, ok := result.(json.RawMessage)
		assert.True(t, ok, "Expected json.RawMessage, got %T", result)
		assert.NotEmpty(t, raw, "Should have discovered attributes")

		var attrs []struct {
			Name           string `json:"name"`
			AttributeScope string `json:"attributeScope"`
			Type           string `json:"type"`
		}
		assert.NoError(t, json.Unmarshal(raw, &attrs))
		found := false
		for _, a := range attrs {
			if a.Name == "service.name" && a.AttributeScope == "resource" {
				found = true
				assert.Equal(t, "string", a.Type)
				break
			}
		}
		assert.True(t, found, "Should have found service.name resource attribute")
	})

	t.Run("Invalid Parameters", func(t *testing.T) {
		handler := setupHandler(t)

		req := createRequest("getTraceAttributeDefinitions", []string{"123"})
		result, err := handler.Handle(context.Background(), req)

		assert.Error(t, err)
		assert.Nil(t, result)
		assert.Equal(t, jsonrpc2.ErrInvalidParams, err)
	})

	t.Run("Invalid Parameter Types", func(t *testing.T) {
		handler := setupHandler(t)

		req := createRequest("getTraceAttributeDefinitions", []string{"pumpkin", "pie"})
		result, err := handler.Handle(context.Background(), req)

		assert.Error(t, err)
		assert.Nil(t, result)
		assert.Equal(t, jsonrpc2.ErrInvalidParams, err)
	})
}

func TestDeleteSpansByTraceID(t *testing.T) {
	handler := setupHandlerWithData(t)
	ctx := context.Background()

	result, err := handler.Handle(ctx, createRequest("deleteSpansByTraceID", []string{testTraceIDHex}))
	assert.NoError(t, err)
	response, ok := result.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, 1, response["count"])

	searchResult, err := handler.Handle(ctx, createRequest("searchTraceSummaries", []string{"0", strconv.FormatInt(1<<63-1, 10)}))
	assert.NoError(t, err)
	raw, ok := searchResult.(json.RawMessage)
	require.True(t, ok)
	var summaries []map[string]any
	assert.NoError(t, json.Unmarshal(raw, &summaries))
	assert.Len(t, summaries, 0, "trace should be gone after delete")
}

func TestGetTraceAttributeDefinitionsByTraceID(t *testing.T) {
	t.Run("With Data", func(t *testing.T) {
		handler := setupHandlerWithData(t)

		result, err := handler.Handle(context.Background(), createRequest("getTraceAttributeDefinitionsByTraceID", []string{testTraceIDHex}))
		assert.NoError(t, err)
		assertAttributeDiscovery(t, result)
	})

	t.Run("Invalid Parameters", func(t *testing.T) {
		handler := setupHandler(t)

		result, err := handler.Handle(context.Background(), createRequest("getTraceAttributeDefinitionsByTraceID", []any{42}))
		assert.Nil(t, result)
		assert.Equal(t, ErrInvalidTraceID, err)
	})
}

func TestGetTraceSpanCount(t *testing.T) {
	handler := setupHandlerWithData(t)
	ctx := context.Background()

	t.Run("With Data", func(t *testing.T) {
		result, err := handler.Handle(ctx, createRequest("getTraceSpanCount", []string{testTraceIDHex}))
		assert.NoError(t, err)
		assert.Equal(t, int64(1), result)
	})

	t.Run("Unknown Trace", func(t *testing.T) {
		result, err := handler.Handle(ctx, createRequest("getTraceSpanCount", []string{"00000000-0000-0000-0000-0000000000aa"}))
		assert.NoError(t, err)
		assert.Equal(t, int64(0), result)
	})
}

func traceStructField(t *testing.T, value *array.Struct, name string) arrow.Array {
	t.Helper()
	index, ok := value.DataType().(*arrow.StructType).FieldIdx(name)
	require.True(t, ok, name)
	return value.Field(index)
}

func traceRows(t *testing.T, record arrow.RecordBatch) *array.Struct {
	t.Helper()
	return record.Column(record.Schema().FieldIndices("spans")[0]).(*array.List).ListValues().(*array.Struct)
}

func TestTraceWaterfallAndExactDetails(t *testing.T) {
	h := setupHandler(t)
	data := ptrace.NewTraces()
	for i := byte(1); i <= 2; i++ {
		r := data.ResourceSpans().AppendEmpty()
		r.SetSchemaUrl("resource-schema")
		r.Resource().Attributes().PutStr("service.name", "trace-test")
		r.Resource().Attributes().PutStr("unselected.resource", "resource")
		scope := r.ScopeSpans().AppendEmpty()
		scope.SetSchemaUrl("scope-schema")
		scope.Scope().Attributes().PutStr("unselected.scope", "scope")
		s := scope.Spans().AppendEmpty()
		s.SetTraceID(pcommon.TraceID{15: i})
		s.SetSpanID(pcommon.SpanID{7: 1})
		s.SetName(strings.Repeat(string('a'+i), 8))
		s.SetStartTimestamp(100)
		s.SetEndTimestamp(200)
		s.Attributes().PutStr("unselected.span", "span")
		s.Attributes().PutInt("exact.integer", 9007199254740993)
		items := s.Attributes().PutEmptySlice("deep")
		for j := 0; j < 256; j++ {
			items.AppendEmpty().SetStr(strings.Repeat("large", 500))
		}
		e := s.Events().AppendEmpty()
		e.SetName("tool.execution")
		e.SetTimestamp(123)
		e.Attributes().PutStr("gen_ai.tool.name", "shell")
		e.Attributes().PutBool("tool.is_error", true)
		e.Attributes().PutStr("opencode.event.timestamp.source", "received")
		e.Attributes().PutStr("unselected.event", strings.Repeat("event", 500))
		s.Links().AppendEmpty().Attributes().PutStr("link.detail", "complete")
	}
	sealedData := redactiontest.SealTraces(t, data)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(t.Context(), conn, sealedData)
		return err
	}))
	trace := readArrowDataset(t, h, "getTraceView", `{"traceId":"`+testTraceIDHex+`","columns":[{"source":"span","key":"deep"}]}`)
	rows := traceRows(t, trace)
	require.Equal(t, 1, rows.Len())
	span := traceStructField(t, rows, "spanData").(*array.Struct)
	spanType := span.DataType().(*arrow.StructType)
	_, hasAttributes := spanType.FieldIdx("attributes")
	_, hasLinks := spanType.FieldIdx("links")
	require.False(t, hasAttributes)
	require.False(t, hasLinks)
	columns := trace.Column(trace.Schema().FieldIndices("availableColumns")[0]).(*array.List).ListValues().(*array.Struct)
	keys := traceStructField(t, columns, "key").(*array.String)
	var available []string
	for i := 0; i < keys.Len(); i++ {
		available = append(available, keys.Value(i))
	}
	require.Subset(t, available, []string{"unselected.span", "unselected.resource", "unselected.scope", "deep"})
	events := traceStructField(t, span, "events").(*array.List).ListValues().(*array.Struct)
	require.Equal(t, int64(123), int64(traceStructField(t, events, "timestamp").(*array.Uint64).Value(0)))
	_, hasEventAttributes := events.DataType().(*arrow.StructType).FieldIdx("attributes")
	require.False(t, hasEventAttributes)
	summary := readArrowVariant(t, traceStructField(t, events, "summaryAttributes"), 0).Value().(pv.ObjectValue)
	for key, value := range map[string]any{"gen_ai.tool.name": "shell", "tool.is_error": true, "opencode.event.timestamp.source": "received"} {
		field, err := summary.ValueByKey(key)
		require.NoError(t, err)
		require.Equal(t, value, field.Value.Value())
	}
	previews := readArrowDataset(t, h, "getTraceColumnPreviews", `{"traceId":"`+testTraceIDHex+`","columns":[{"source":"span","key":"deep"},{"source":"span","key":"missing"}]}`)
	require.Equal(t, int64(2), previews.NumRows())
	values := previews.Column(previews.Schema().FieldIndices("values")[0]).(*array.List)
	texts := traceStructField(t, values.ListValues().(*array.Struct), "preview").(*array.String)
	require.Contains(t, texts.Value(0), "+253 items")
	require.Less(t, len(texts.Value(0)), 800)
	start, end := values.ValueOffsets(1)
	require.Equal(t, start, end, "missing is not received null")
	for _, id := range []string{testTraceIDHex, "00000000000000000000000000000002"} {
		params, err := json.Marshal(map[string]any{"traceId": id, "spanId": "0000000000000001"})
		require.NoError(t, err)
		detail := readArrowDataset(t, h, "getSpan", string(params))
		require.Equal(t, id, detail.Column(detail.Schema().FieldIndices("traceId")[0]).(*array.String).Value(0))
		full := traceStructField(t, traceRows(t, detail), "spanData").(*array.Struct)
		require.Equal(t, 1, traceStructField(t, full, "links").(*array.List).ListValues().Len())
		attrs := readArrowVariant(t, traceStructField(t, full, "attributes"), 0).Value().(pv.ObjectValue)
		require.GreaterOrEqual(t, attrs.NumElements(), uint32(2))
		fullEvents := traceStructField(t, full, "events").(*array.List).ListValues().(*array.Struct)
		_, complete := fullEvents.DataType().(*arrow.StructType).FieldIdx("attributes")
		require.True(t, complete)
	}
	var exported json.RawMessage
	require.NoError(t, h.store.WithDBRead(func(db *sql.DB) error {
		var err error
		exported, err = spans.GetTraceSelectionOTLP(t.Context(), db, testTraceIDHex, "1")
		return err
	}))
	require.Greater(t, len(exported), 500000)
	for _, exact := range []string{strings.Repeat("large", 500), "9007199254740993", "unselected.event", "link.detail", "resource-schema", "scope-schema"} {
		require.Contains(t, string(exported), exact)
	}
	require.NotContains(t, string(exported), "summaryAttributes")
	require.NotContains(t, string(exported), "… (+")
	added := ptrace.NewTraces()
	r := added.ResourceSpans().AppendEmpty()
	r.Resource().Attributes().PutStr("new.resource.key", "received later")
	scope := r.ScopeSpans().AppendEmpty()
	scope.Scope().Attributes().PutStr("new.scope.key", "received later")
	child := scope.Spans().AppendEmpty()
	child.SetTraceID(pcommon.TraceID{15: 1})
	child.SetSpanID(pcommon.SpanID{7: 2})
	child.SetParentSpanID(pcommon.SpanID{7: 1})
	child.SetStartTimestamp(150)
	child.SetEndTimestamp(175)
	child.Attributes().PutStr("new.span.key", "received later")
	sealedAdded := redactiontest.SealTraces(t, added)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(t.Context(), conn, sealedAdded)
		return err
	}))
	refreshed := readArrowDataset(t, h, "getTraceView", `{"traceId":"`+testTraceIDHex+`"}`)
	require.Equal(t, 2, traceRows(t, refreshed).Len())
	catalogue := refreshed.Column(refreshed.Schema().FieldIndices("availableColumns")[0]).(*array.List).ListValues().(*array.Struct)
	newKeys := traceStructField(t, catalogue, "key").(*array.String)
	var retained []string
	for i := 0; i < newKeys.Len(); i++ {
		retained = append(retained, newKeys.Value(i))
	}
	require.Subset(t, retained, []string{"deep", "unselected.resource", "new.resource.key", "new.scope.key", "new.span.key"})
	missing, err := h.readArrow(t.Context(), "getSpan", json.RawMessage(`{"traceId":"00000000000000000000000000000002","spanId":"0000000000000002"}`))
	require.NoError(t, err)
	defer missing.Close()
	require.Zero(t, missing.NumRows(), "a matching span ID in another trace is not this record")
}

func TestComputeSpanSelfDurations(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	spans := []compactTraceSpan{
		// Root [0, 1000]: overlapping children [100, 400] and [300, 600] merge to [100, 600] (500),
		// plus [700, 1200] clamped to [700, 1000] (300) gives covered 800 and self 200.
		{SpanID: "root", ParentSpanID: nil, StartOffsetNs: "0", DurationNs: "1000"},
		{SpanID: "c1", ParentSpanID: strPtr("root"), StartOffsetNs: "100", DurationNs: "300"},
		{SpanID: "c2", ParentSpanID: strPtr("root"), StartOffsetNs: "300", DurationNs: "300"},
		{SpanID: "c3", ParentSpanID: strPtr("root"), StartOffsetNs: "700", DurationNs: "500"},
		// Grandchild inside c1 [150, 250] gives c1 self 200 and leaf gc1 self 100.
		{SpanID: "gc1", ParentSpanID: strPtr("c1"), StartOffsetNs: "150", DurationNs: "100"},
		// Self-parent cycle must not subtract itself.
		{SpanID: "self", ParentSpanID: strPtr("self"), StartOffsetNs: "0", DurationNs: "50"},
		// Negative duration yields nil selfDurationNs.
		{SpanID: "neg", ParentSpanID: nil, StartOffsetNs: "10", DurationNs: "-5"},
	}

	computeSpanSelfDurations(spans)

	require.NotNil(t, spans[0].SelfDurationNs)
	require.Equal(t, "200", *spans[0].SelfDurationNs)
	require.NotNil(t, spans[1].SelfDurationNs)
	require.Equal(t, "200", *spans[1].SelfDurationNs)
	require.NotNil(t, spans[2].SelfDurationNs)
	require.Equal(t, "300", *spans[2].SelfDurationNs)
	require.NotNil(t, spans[3].SelfDurationNs)
	require.Equal(t, "500", *spans[3].SelfDurationNs)
	require.NotNil(t, spans[4].SelfDurationNs)
	require.Equal(t, "100", *spans[4].SelfDurationNs)
	require.NotNil(t, spans[5].SelfDurationNs)
	require.Equal(t, "50", *spans[5].SelfDurationNs)
	require.Nil(t, spans[6].SelfDurationNs)
}
