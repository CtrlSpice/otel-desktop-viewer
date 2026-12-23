package mcpserver

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSearchAndGetTracesTools(t *testing.T) {
	ctx := context.Background()
	const (
		traceID = "000000000000000000000000000000a1"
		spanID  = "00000000000000b1"
	)
	expectedQuery := combineConditions(
		buildServiceCondition("searchTraceSummaries", "checkout"),
		buildFieldCondition("mcp-status-code", "statusCode", "=", "Error"),
		buildFieldCondition("mcp-min-duration", "duration", ">=", "500000000"),
		buildWhereConditions("span", []whereSpec{{Key: "http.route", Value: "/api/orders"}})[0],
	)
	ds := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("searchTraceSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     26,
				"query":     expectedQuery,
			}): json.RawMessage(`[
				{"traceId": "` + traceID + `", "rootSpan": {"serviceName": "checkout", "name": "POST /api/orders"}, "startTime": "1790935200000000000", "durationNs": "750000000", "spanCount": 4, "errorCount": 1, "matchedSpans": 2}
			]`),
			stubKey("query", map[string]any{
				"sql":   "select trace_id_wire(trace_id) as trace_id, string_agg(distinct coalesce(nullif(service_name, ''), '(unknown)'), ', ' order by coalesce(nullif(service_name, ''), '(unknown)')) as error_services from spans where status_code = 2 and trace_id in ('" + traceID + "'::uuid) group by trace_id",
				"limit": 1,
			}): json.RawMessage(`{
				"columns": [{"name": "trace_id", "type": "VARCHAR"}, {"name": "error_services", "type": "VARCHAR"}],
				"rows": [["` + traceID + `", "payment-service"]],
				"truncated": false
			}`),
			stubKey("getTraceOverview", map[string]any{"traceId": traceID}): json.RawMessage(`{
				"trace": {"traceId": "` + traceID + `", "spanCount": 1, "logCount": 1, "startTime": "1790935200000000000", "durationNs": "750000000"},
				"spans": [{"spanId": "` + spanID + `", "parentSpanId": null, "service": "checkout", "name": "POST /api/orders", "statusCode": "Error", "startOffsetNs": "0", "durationNs": "750000000", "selfDurationNs": "250000000"}],
				"logs": [{"timestamp": "1790935200000000000", "spanId": "` + spanID + `", "severity": "ERROR", "service": "checkout", "eventName": "fail", "body": "timeout"}]
			}`),
			stubKey("getSpan", map[string]any{"spanId": spanID, "traceId": traceID}): json.RawMessage(`{
				"status": "found",
				"spanId": "` + spanID + `",
				"traceId": "` + traceID + `",
				"span": {"traceId": "` + traceID + `", "spanId": "` + spanID + `", "name": "POST /api/orders", "kind": "SERVER", "startTime": "1790935200000000000", "endTime": "1790935200750000000", "statusCode": "Error", "statusMessage": "boom", "attributes": [{"key": "http.route", "value": "/api/orders"}]},
				"logs": [{"logRef": "11111111-1111-1111-1111-111111111111", "timestamp": "1790935200000000000", "severityText": "ERROR", "body": "timeout"}]
			}`),
			stubKey("getSpan", map[string]any{"spanId": "00000000000000c2", "limit": 25}): json.RawMessage(`{
				"status": "ambiguous",
				"spanId": "00000000000000c2",
				"matchCount": 2,
				"truncated": false,
				"summaries": [
					{"traceId": "` + traceID + `", "spanId": "00000000000000c2", "parentSpanId": null, "service": "api", "name": "op", "startTime": "1", "durationNs": "2"},
					{"traceId": "000000000000000000000000000000a2", "spanId": "00000000000000c2", "parentSpanId": null, "service": "api", "name": "op", "startTime": "3", "durationNs": "4"}
				]
			}`),
			stubKey("getSpan", map[string]any{"spanId": "00000000000000ff", "limit": 25}): json.RawMessage(`{
				"status": "notFound",
				"spanId": "00000000000000ff"
			}`),
		},
	}

	searchRes := handleSearchTraces(ctx, ds, mustJSON(t, map[string]any{
		"serviceName": "checkout",
		"status":      "Error",
		"minDuration": "500ms",
		"where":       []string{"http.route=/api/orders"},
		"allTime":     true,
	}), defaultMaxQueryBytes)
	assert.False(t, searchRes.IsError)
	searchText := textFromCallResult(t, searchRes)
	assert.Contains(t, searchText, "Window: all stored")
	assert.Contains(t, searchText, "rootService")
	assert.NotContains(t, searchText, "serviceName")
	assert.Contains(t, searchText, "errorServices")
	assert.Contains(t, searchText, "payment-service")
	assert.Contains(t, searchText, traceID)
	assert.Contains(t, searchText, "750 ms")
	assert.Contains(t, searchText, "matchedSpans")

	// Graceful fallback when query RPC is unavailable on stub.
	dsNoQuery := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("searchTraceSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     26,
				"query":     expectedQuery,
			}): json.RawMessage(`[
				{"traceId": "` + traceID + `", "rootSpan": {"serviceName": "checkout", "name": "POST /api/orders"}, "startTime": "1790935200000000000", "durationNs": "750000000", "spanCount": 4, "errorCount": 1, "matchedSpans": 2}
			]`),
		},
	}
	fallbackRes := handleSearchTraces(ctx, dsNoQuery, mustJSON(t, map[string]any{
		"serviceName": "checkout",
		"status":      "Error",
		"minDuration": "500ms",
		"where":       []string{"http.route=/api/orders"},
		"allTime":     true,
	}), defaultMaxQueryBytes)
	assert.False(t, fallbackRes.IsError)
	fallbackText := textFromCallResult(t, fallbackRes)
	assert.Contains(t, fallbackText, "rootService")
	assert.NotContains(t, fallbackText, "errorServices")

	// Hyphenated traceId matches normalized errorServices, and nil cells are skipped.
	dsHyphen := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("searchTraceSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     26,
				"query":     expectedQuery,
			}): json.RawMessage(`[
				{"traceId": "00000000-0000-0000-0000-0000000000a1", "rootSpan": {"serviceName": "checkout", "name": "POST /api/orders"}, "startTime": "1790935200000000000", "durationNs": "750000000", "spanCount": 4, "errorCount": 1, "matchedSpans": 2}
			]`),
			stubKey("query", map[string]any{
				"sql":   "select trace_id_wire(trace_id) as trace_id, string_agg(distinct coalesce(nullif(service_name, ''), '(unknown)'), ', ' order by coalesce(nullif(service_name, ''), '(unknown)')) as error_services from spans where status_code = 2 and trace_id in ('" + traceID + "'::uuid) group by trace_id",
				"limit": 1,
			}): json.RawMessage(`{
				"columns": [{"name": "trace_id", "type": "VARCHAR"}, {"name": "error_services", "type": "VARCHAR"}],
				"rows": [["` + traceID + `", "billing"], ["` + traceID + `", null]],
				"truncated": false
			}`),
		},
	}
	hyphenRes := handleSearchTraces(ctx, dsHyphen, mustJSON(t, map[string]any{
		"serviceName": "checkout",
		"status":      "Error",
		"minDuration": "500ms",
		"where":       []string{"http.route=/api/orders"},
		"allTime":     true,
	}), defaultMaxQueryBytes)
	assert.False(t, hyphenRes.IsError)
	hyphenText := textFromCallResult(t, hyphenRes)
	assert.Contains(t, hyphenText, "billing")
	assert.NotContains(t, hyphenText, "null")

	ovRes := handleGetTrace(ctx, ds, mustJSON(t, map[string]any{"traceId": traceID}), defaultMaxQueryBytes)
	assert.False(t, ovRes.IsError)
	ovText := textFromCallResult(t, ovRes)
	assert.Contains(t, ovText, "statusCode")
	assert.Contains(t, ovText, "Error")
	assert.Contains(t, ovText, "250 ms")
	assert.Contains(t, ovText, "TRACE LOGS")

	spRes := handleGetTrace(ctx, ds, mustJSON(t, map[string]any{"traceId": traceID, "spanId": spanID}), defaultMaxQueryBytes)
	assert.False(t, spRes.IsError)
	spText := textFromCallResult(t, spRes)
	assert.Contains(t, spText, "SPAN "+spanID)
	assert.Contains(t, spText, "http.route = \"/api/orders\"")
	assert.Contains(t, spText, "CORRELATED LOGS")

	ambRes := handleGetTrace(ctx, ds, mustJSON(t, map[string]any{"spanId": "00000000000000c2"}), defaultMaxQueryBytes)
	assert.False(t, ambRes.IsError)
	assert.Contains(t, textFromCallResult(t, ambRes), "matched 2 spans")

	nfRes := handleGetTrace(ctx, ds, mustJSON(t, map[string]any{"spanId": "00000000000000ff"}), defaultMaxQueryBytes)
	assert.True(t, nfRes.IsError)
	assert.Contains(t, textFromCallResult(t, nfRes), "was not found")
}

func TestSearchAndGetLogsTools(t *testing.T) {
	ctx := context.Background()
	const (
		traceID = "000000000000000000000000000000a1"
		logRef  = "11111111-1111-1111-1111-111111111111"
	)
	ds := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("searchLogSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     3,
				"query":     buildFieldCondition("mcp-trace-id", "traceId", "=", traceID),
			}): json.RawMessage(`[
				{"logRef": "` + logRef + `", "timestamp": "1790935200000000000", "severityText": "ERROR", "severityNumber": 17, "serviceName": "checkout", "bodyPreview": "boom"},
				{"logRef": "22222222-2222-2222-2222-222222222222", "timestamp": "1790935201000000000", "severityText": "INFO", "severityNumber": 9, "serviceName": "checkout", "bodyPreview": "later"}
			]`),
			stubKey("searchLogSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     2,
				"query":     buildFieldCondition("mcp-trace-id", "traceId", "=", traceID),
			}): json.RawMessage(`[
				{"logRef": "` + logRef + `", "timestamp": "1790935200000000000", "severityText": "ERROR", "severityNumber": 17, "serviceName": "checkout", "bodyPreview": "boom"},
				{"logRef": "22222222-2222-2222-2222-222222222222", "timestamp": "1790935201000000000", "severityText": "INFO", "severityNumber": 9, "serviceName": "checkout", "bodyPreview": "later"}
			]`),
			stubKey("searchLogSummaries", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     26,
				"query":     buildFieldCondition("mcp-trace-id", "traceId", "=", traceID),
			}): json.RawMessage(`[
				{"logRef": "` + logRef + `", "timestamp": "1790935200000000000", "severityText": "ERROR", "severityNumber": 17, "serviceName": "checkout", "bodyPreview": "boom"}
			]`),
			stubKey("aggregateLogs", map[string]any{
				"startTime": nil,
				"endTime":   nil,
				"limit":     25,
				"query":     buildFieldCondition("mcp-severity", "severityText", "=", "ERROR"),
				"groupBy":   []string{"service"},
				"stepNs":    "300000000000",
			}): json.RawMessage(`{
				"total": 5,
				"groupBy": ["service"],
				"stepNs": "300000000000",
				"truncated": false,
				"groups": [{"bucketStart": "1790935200000000000", "values": {"service": "checkout"}, "count": 5}]
			}`),
			stubKey("getLog", map[string]any{"logRef": logRef}): json.RawMessage(`{
				"logRef": "` + logRef + `",
				"timestamp": "1790935200000000000",
				"observedTimestamp": "1790935200000000000",
				"traceId": "` + traceID + `",
				"spanId": "00000000000000b1",
				"severityText": "ERROR",
				"severityNumber": 17,
				"body": "full error message",
				"resource": {"attributes": [{"key": "service.name", "value": "checkout"}]},
				"scope": {"name": "app", "version": "1.0", "attributes": []},
				"attributes": [{"key": "http.route", "value": "/api/orders"}]
			}`),
		},
	}

	// traceId defaults to unbounded.
	res := handleSearchLogs(ctx, ds, mustJSON(t, map[string]any{"traceId": traceID}), defaultMaxQueryBytes)
	require.False(t, res.IsError)
	assert.Contains(t, textFromCallResult(t, res), "Window: all stored")
	assert.Contains(t, textFromCallResult(t, res), "boom")
	assert.Contains(t, textFromCallResult(t, res), "Matched: 1 log")

	truncRes := handleSearchLogs(ctx, ds, mustJSON(t, map[string]any{"traceId": traceID, "limit": 1}), defaultMaxQueryBytes)
	require.False(t, truncRes.IsError)
	truncText := textFromCallResult(t, truncRes)
	assert.Contains(t, truncText, `countOnly: true or groupBy: ["<attr>"]`)
	assert.Contains(t, truncText, "up to 200")
	assert.NotContains(t, truncText, "WHERE")
	assert.NotContains(t, truncText, "Matched:")

	byteCapRes := handleSearchLogs(ctx, ds, mustJSON(t, map[string]any{"traceId": traceID, "limit": 2}), 250)
	require.False(t, byteCapRes.IsError)
	byteCapText := textFromCallResult(t, byteCapRes)
	assert.Contains(t, byteCapText, "byte response cap")
	assert.Contains(t, byteCapText, `countOnly: true or groupBy: ["<attr>"]`)
	assert.Contains(t, byteCapText, "Matched: 2 logs")

	aggRes := handleSearchLogs(ctx, ds, mustJSON(t, map[string]any{
		"severity": "error",
		"groupBy":  []string{"service"},
		"step":     "5m",
		"allTime":  true,
	}), defaultMaxQueryBytes)
	require.False(t, aggRes.IsError)
	assert.Contains(t, textFromCallResult(t, aggRes), "checkout")
	assert.Contains(t, textFromCallResult(t, aggRes), "Total: 5")

	logRes := handleGetLog(ctx, ds, mustJSON(t, map[string]any{"logRef": logRef}))
	require.False(t, logRes.IsError)
	logText := textFromCallResult(t, logRes)
	assert.Contains(t, logText, `"full error message"`)
	assert.Contains(t, logText, `http.route = "/api/orders"`)

	badRes := handleGetLog(ctx, ds, mustJSON(t, map[string]any{"logRef": "not-a-uuid"}))
	assert.True(t, badRes.IsError)
}
