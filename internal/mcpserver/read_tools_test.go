package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiscoverTelemetryAllSectionsAndFilters(t *testing.T) {
	statsJSON := json.RawMessage(`{
		"storage": {"sizeBytes": 4096, "maxSizeBytes": 0},
		"traces": {"traceCount": 2, "spanCount": 5, "serviceCount": 2, "errorCount": 1, "lastReceived": "1700000000000000000"},
		"logs": {"logCount": 10, "errorCount": 2, "lastReceived": "1700000001000000000"},
		"metrics": {"metricCount": 2, "dataPointCount": 18, "lastReceived": "1700000002000000000"},
		"evals": {"runCount": 1, "caseCount": 20, "resultCount": 20, "errorCount": 1, "lastReceived": "1700000003000000000"},
		"rejections": [{"signal": "traces", "kind": "invalid_span", "occurrences": 3}]
	}`)
	tracesJSON := json.RawMessage(`[
		{"traceId": "00000000000000000000000000000001", "hasRootSpan": true, "rootSpan": {"serviceName": "checkout", "name": "POST /checkout"}, "startTime": "1700000000000000000", "durationNs": "250000000", "spanCount": 3, "errorCount": 1},
		{"traceId": "00000000000000000000000000000002", "hasRootSpan": true, "rootSpan": {"serviceName": "billing", "name": "POST /charge"}, "startTime": "1700000000000000000", "durationNs": "45000000", "spanCount": 1, "errorCount": 0}
	]`)
	metricsJSON := json.RawMessage(`[
		{"metricRef": "11111111-2222-3333-4444-555555555555", "name": "http.server.requests", "unit": "{request}", "metricType": "Sum", "aggregationTemporality": "Cumulative", "serviceName": "checkout", "seriesCount": 2, "dataPointCount": 12},
		{"metricRef": "66666666-7777-8888-9999-000000000000", "name": "billing.charges", "unit": "{charge}", "metricType": "Sum", "aggregationTemporality": "Delta", "serviceName": "billing", "seriesCount": 1, "dataPointCount": 6}
	]`)
	evalsJSON := json.RawMessage(`[
		{"id": "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", "evaluation": "orca-bench", "name": "baseline", "model": "claude-sonnet", "caseCount": 20, "passRate": 0.85}
	]`)

	ds := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("getStats", []any{}): statsJSON,
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10}):                                                                                         tracesJSON,
			stubKey("searchMetricSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10}):                                                                                        metricsJSON,
			stubKey("searchEvalRunSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10}):                                                                                       evalsJSON,
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": minServiceFetchLimit, "query": buildServiceCondition("searchTraceSummaries", "CHECKOUT")}):   tracesJSON,
			stubKey("searchMetricSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": minServiceFetchLimit, "query": buildServiceCondition("searchMetricSummaries", "CHECKOUT")}): metricsJSON,
			stubKey("searchEvalRunSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 5}):                                                                                        evalsJSON,
			stubKey("searchTraceSummaries", map[string]any{"startTime": "1700000000000000000", "endTime": "1700000600000000000", "limit": 10}):                                                     tracesJSON,
			stubKey("searchMetricSummaries", map[string]any{"startTime": "1700000000000000000", "endTime": "1700000600000000000", "limit": 10}):                                                    metricsJSON,
			stubKey("searchEvalRunSummaries", map[string]any{"startTime": "1700000000000000000", "endTime": "1700000600000000000", "limit": 10}):                                                   evalsJSON,
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 50}):                                                                                         tracesJSON,
			stubKey("searchMetricSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 50}):                                                                                        metricsJSON,
			stubKey("searchEvalRunSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 50}):                                                                                       evalsJSON,
		},
	}

	ctx := context.Background()
	srv := NewServer(ds)
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, uiClientOptions())
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer clientSession.Close()

	// Default empty arguments return all sections.
	res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolDiscover,
		Arguments: map[string]any{},
	})
	require.NoError(t, err)
	assert.False(t, res.IsError)
	text := textFromCallResult(t, res)
	assert.Contains(t, text, "2 traces, 5 spans, 1 errors (2 services)")
	assert.Contains(t, text, "10 logs, 2 errors")
	assert.Contains(t, text, "2 metrics, 18 datapoints")
	assert.Contains(t, text, "1 runs, 20 cases, 1 errors")
	assert.Contains(t, text, "traces/invalid_span (3)")
	assert.Contains(t, text, "00000000000000000000000000000001 | checkout | POST /checkout | 250 ms, 3 spans, 1 error")
	assert.Contains(t, text, "00000000000000000000000000000002 | billing | POST /charge | 45.0 ms, 1 span, 0 errors")
	assert.Contains(t, text, "11111111-2222-3333-4444-555555555555 | http.server.requests (Sum, Cumulative, {request}) | checkout | 2 series, 12 datapoints")
	assert.Contains(t, text, "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee | orca-bench | baseline (claude-sonnet) | 20 cases, 85.0% pass")
	assert.Contains(t, text, discoverNextLine)

	// Case-insensitive serviceName filtering keeps only matching traces and metrics.
	filteredRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      ToolDiscover,
		Arguments: map[string]any{"serviceName": "CHECKOUT", "limit": 5},
	})
	require.NoError(t, err)
	assert.False(t, filteredRes.IsError)
	filteredText := textFromCallResult(t, filteredRes)
	assert.Contains(t, filteredText, "Recent traces (service: CHECKOUT):")
	assert.Contains(t, filteredText, "00000000000000000000000000000001")
	assert.NotContains(t, filteredText, "00000000000000000000000000000002")
	assert.Contains(t, filteredText, "Metrics (service: CHECKOUT):")
	assert.Contains(t, filteredText, "http.server.requests")
	assert.NotContains(t, filteredText, "billing.charges")

	// Valid nanosecond bounds forward normalized strings.
	windowRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: ToolDiscover,
		Arguments: map[string]any{
			"startTime": "2023-11-14T22:13:20Z",
			"endTime":   "2023-11-14T22:23:20Z",
		},
	})
	require.NoError(t, err)
	assert.False(t, windowRes.IsError)
	assert.Contains(t, textFromCallResult(t, windowRes), "POST /checkout")

	// Invalid startTime, endTime, and inverted bounds return crisp errors.
	badCases := []struct {
		name string
		args map[string]any
		want string
	}{
		{name: "bad startTime", args: map[string]any{"startTime": "not-a-time"}, want: "startTime:"},
		{name: "bad endTime", args: map[string]any{"endTime": "yesterday"}, want: "endTime:"},
		{name: "start after end", args: map[string]any{"startTime": "2026-10-02T09:00:00Z", "endTime": "2026-10-02T08:00:00Z"}, want: "endTime must be greater than or equal to startTime"},
		{name: "limit too low", args: map[string]any{"limit": 0}, want: "limit must be between 1 and 200"},
		{name: "limit too high", args: map[string]any{"limit": 201}, want: "limit must be between 1 and 200"},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			res := handleDiscoverTelemetry(ctx, ds, mustJSON(t, tc.args), true)
			assert.True(t, res.IsError)
			assert.Contains(t, textFromCallResult(t, res), tc.want)
		})
	}

	// Overview clamps high limit (e.g. 120) sub-section queries to 50 so overview stays compact.
	clampedOverview := handleDiscoverTelemetry(ctx, ds, mustJSON(t, map[string]any{"limit": 120}), true)
	assert.False(t, clampedOverview.IsError)
	assert.Contains(t, textFromCallResult(t, clampedOverview), "POST /checkout")
}

func TestDiscoverTelemetryErrorTraces(t *testing.T) {
	ctx := context.Background()
	statsWithErrors := json.RawMessage(`{
		"traces": {"traceCount": 8, "spanCount": 20, "serviceCount": 2, "errorCount": 6, "lastReceived": "1700000000000000000"},
		"logs": {"logCount": 0, "errorCount": 0},
		"metrics": {"metricCount": 0, "dataPointCount": 0}
	}`)
	recentOKTraces := json.RawMessage(`[
		{"traceId": "00000000000000000000000000000010", "hasRootSpan": true, "rootSpan": {"serviceName": "billing", "name": "GET /health"}, "startTime": "1700000000000000000", "durationNs": "5000000", "spanCount": 1, "errorCount": 0}
	]`)
	errorTraces := json.RawMessage(`[
		{"traceId": "000000000000000000000000000000e1", "hasRootSpan": true, "rootSpan": {"serviceName": "checkout", "name": "POST /pay"}, "startTime": "1699999900000000000", "durationNs": "120000000", "spanCount": 3, "errorCount": 1},
		{"traceId": "000000000000000000000000000000e2", "hasRootSpan": true, "rootSpan": {"serviceName": "billing", "name": "POST /charge"}, "startTime": "1699999800000000000", "durationNs": "80000000", "spanCount": 2, "errorCount": 1},
		{"traceId": "000000000000000000000000000000e3", "hasRootSpan": true, "rootSpan": {"serviceName": "checkout", "name": "POST /pay"}, "startTime": "1699999700000000000", "durationNs": "90000000", "spanCount": 2, "errorCount": 1},
		{"traceId": "000000000000000000000000000000e4", "hasRootSpan": true, "rootSpan": {"serviceName": "checkout", "name": "POST /pay"}, "startTime": "1699999600000000000", "durationNs": "95000000", "spanCount": 2, "errorCount": 1},
		{"traceId": "000000000000000000000000000000e5", "hasRootSpan": true, "rootSpan": {"serviceName": "checkout", "name": "POST /pay"}, "startTime": "1699999500000000000", "durationNs": "99000000", "spanCount": 2, "errorCount": 1},
		{"traceId": "000000000000000000000000000000e6", "hasRootSpan": true, "rootSpan": {"serviceName": "checkout", "name": "POST /pay"}, "startTime": "1699999400000000000", "durationNs": "100000000", "spanCount": 2, "errorCount": 1}
	]`)
	emptyJSON := json.RawMessage(`[]`)

	ds := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("getStats", []any{}): statsWithErrors,
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10}):                                                                                                                             recentOKTraces,
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 5, "query": errorSpansQuery()}):                                                                                                  errorTraces,
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10, "query": errorSpansQuery()}):                                                                                                 errorTraces,
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": minServiceFetchLimit, "query": buildServiceCondition("searchTraceSummaries", "CHECKOUT")}):                                       recentOKTraces,
			stubKey("searchTraceSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": minServiceFetchLimit, "query": combineConditions(buildServiceCondition("searchTraceSummaries", "CHECKOUT"), errorSpansQuery())}): errorTraces,
			stubKey("searchMetricSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10}):                                                                                                                            emptyJSON,
			stubKey("searchMetricSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": minServiceFetchLimit, "query": buildServiceCondition("searchMetricSummaries", "CHECKOUT")}):                                     emptyJSON,
			stubKey("searchEvalRunSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": 10}):                                                                                                                           emptyJSON,
		},
	}

	// Auto-surfaces up to 5 failing traces when recent traces are all OK.
	res := handleDiscoverTelemetry(ctx, ds, mustJSON(t, map[string]any{}), true)
	assert.False(t, res.IsError)
	text := textFromCallResult(t, res)
	assert.Contains(t, text, "Recent traces:\n- 00000000000000000000000000000010 | billing | GET /health")
	assert.Contains(t, text, "Recent error traces:\n")
	assert.Contains(t, text, "000000000000000000000000000000e1 | checkout | POST /pay | 120 ms, 3 spans, 1 error")
	assert.Contains(t, text, "000000000000000000000000000000e5")
	assert.NotContains(t, text, "000000000000000000000000000000e6")

	// Auto-surfaced error traces respect serviceName filter.
	svcRes := handleDiscoverTelemetry(ctx, ds, mustJSON(t, map[string]any{"serviceName": "CHECKOUT"}), true)
	assert.False(t, svcRes.IsError)
	svcText := textFromCallResult(t, svcRes)
	assert.Contains(t, svcText, "Recent traces (service: CHECKOUT):\n- (none)\n")
	assert.Contains(t, svcText, "Recent error traces (service: CHECKOUT):\n")
	assert.Contains(t, svcText, "000000000000000000000000000000e1")
	assert.NotContains(t, svcText, "000000000000000000000000000000e2")
	assert.Contains(t, svcText, "000000000000000000000000000000e6")

	// errorsOnly: true queries error spans directly as the main trace section.
	errOnlyRes := handleDiscoverTelemetry(ctx, ds, mustJSON(t, map[string]any{"errorsOnly": true}), true)
	assert.False(t, errOnlyRes.IsError)
	errOnlyText := textFromCallResult(t, errOnlyRes)
	assert.NotContains(t, errOnlyText, "Recent traces:")
	assert.Contains(t, errOnlyText, "Recent error traces:\n")
	assert.Contains(t, errOnlyText, "000000000000000000000000000000e1")
	assert.Contains(t, errOnlyText, "000000000000000000000000000000e6")
	assert.NotContains(t, errOnlyText, "00000000000000000000000000000010")
}

func TestQueryTelemetryFormattingBoundsAndHints(t *testing.T) {
	ctx := context.Background()
	ds := &errStubDataSource{
		stubDataSource: stubDataSource{
			rpc: map[string]json.RawMessage{
				stubKey("query", map[string]any{"sql": "select service_name, count(*) as n from spans group by 1", "limit": uint64(25)}): json.RawMessage(`{
					"columns": [{"name": "service_name", "type": "VARCHAR"}, {"name": "n", "type": "BIGINT"}],
					"rows": [["checkout\nweb", 12], ["api", 3]],
					"truncated": true
				}`),
				stubKey("query", map[string]any{"sql": "select trace_id from spans where 1 = 0", "limit": uint64(10)}): json.RawMessage(`{
					"columns": [{"name": "trace_id", "type": "VARCHAR"}],
					"rows": [],
					"truncated": false
				}`),
			},
		},
		rpcErr: map[string]error{
			stubKey("query", map[string]any{"sql": "select attributes->>'http.method' from spans", "limit": uint64(25)}):                   errors.New("Binder Error: Cannot cast VARIANT to VARCHAR"),
			stubKey("query", map[string]any{"sql": "select map_keys(attributes) from spans", "limit": uint64(25)}):                         errors.New("Binder Error: No function matches the given name and argument types 'map_keys(VARIANT)'"),
			stubKey("query", map[string]any{"sql": "select * from spans where start_time >= '2026-10-02T08:00:00Z'", "limit": uint64(25)}): errors.New("Conversion Error: Could not convert string '2026-10-02T08:00:00Z' to UINT64"),
			stubKey("query", map[string]any{"sql": "select 1; select 2", "limit": uint64(25)}):                                             errors.New("Parser Error: Cannot execute multiple statements"),
			stubKey("query", map[string]any{"sql": "select * from nope", "limit": uint64(25)}):                                             errors.New("Catalog Error: Table with name nope does not exist!"),
			stubKey("query", map[string]any{"sql": "select * from spans where span_id = '0123456789abcdef'", "limit": uint64(25)}):         errors.New("Conversion Error: Could not convert string '0123456789abcdef' to UINT64"),
		},
	}

	// Aligned columns, control-character escaping, and truncation notice.
	res := handleQueryTelemetry(ctx, ds, mustJSON(t, map[string]any{
		"sql": "select service_name, count(*) as n from spans group by 1",
	}), defaultQueryTimeout, defaultMaxQueryBytes)
	assert.False(t, res.IsError)
	text := textFromCallResult(t, res)
	assert.Contains(t, text, "service_name   n ")
	assert.Contains(t, text, "checkout\\nweb  12")
	assert.Contains(t, text, "api            3 ")
	assert.Contains(t, text, "[2 rows shown. Pass a higher limit (up to 500) or narrow with WHERE to see more.]")

	// Zero rows render headers plus (0 rows).
	emptyRes := handleQueryTelemetry(ctx, ds, mustJSON(t, map[string]any{
		"sql":   "select trace_id from spans where 1 = 0",
		"limit": 10,
	}), defaultQueryTimeout, defaultMaxQueryBytes)
	assert.False(t, emptyRes.IsError)
	emptyText := textFromCallResult(t, emptyRes)
	assert.Contains(t, emptyText, "trace_id")
	assert.Contains(t, emptyText, "--------")
	assert.Contains(t, emptyText, "(0 rows)")

	// Validation bounds on sql and limit.
	for _, tc := range []struct {
		name string
		args map[string]any
		want string
	}{
		{name: "blank sql", args: map[string]any{"sql": "   "}, want: "sql must be a non-empty string"},
		{name: "limit zero", args: map[string]any{"sql": "select 1", "limit": 0}, want: "limit must be between 1 and 500"},
		{name: "limit too high", args: map[string]any{"sql": "select 1", "limit": 501}, want: "limit must be between 1 and 500"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			badRes := handleQueryTelemetry(ctx, ds, mustJSON(t, tc.args), defaultQueryTimeout, defaultMaxQueryBytes)
			assert.True(t, badRes.IsError)
			assert.Contains(t, textFromCallResult(t, badRes), tc.want)
		})
	}

	// Targeted DuckDB recovery hints.
	for _, tc := range []struct {
		name string
		sql  string
		want []string
	}{
		{
			name: "VARIANT hint",
			sql:  "select attributes->>'http.method' from spans",
			want: []string{"otel_value_text(attributes['key'])", "json_keys(attributes::json)", "otel://guide"},
		},
		{
			name: "map_keys VARIANT hint",
			sql:  "select map_keys(attributes) from spans",
			want: []string{"otel_value_text(attributes['key'])", "json_keys(attributes::json)", "otel://guide"},
		},
		{
			name: "timestamp mismatch hint",
			sql:  "select * from spans where start_time >= '2026-10-02T08:00:00Z'",
			want: []string{"epoch_ns(timestamptz", "otel://guide"},
		},
		{
			name: "multiple statements hint",
			sql:  "select 1; select 2",
			want: []string{"one SELECT, SHOW, or DESCRIBE"},
		},
		{
			name: "missing table hint lists core and eval tables",
			sql:  "select * from nope",
			want: []string{"spans, logs, metrics", "eval_experiments, eval_cases, eval_results, eval_grades, eval_steps", "otel://guide"},
		},
		{
			name: "span_id hex conversion hint",
			sql:  "select * from spans where span_id = '0123456789abcdef'",
			want: []string{"span_id_wire(span_id)", "otel://guide"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errRes := handleQueryTelemetry(ctx, ds, mustJSON(t, map[string]any{"sql": tc.sql}), defaultQueryTimeout, defaultMaxQueryBytes)
			assert.True(t, errRes.IsError)
			errText := textFromCallResult(t, errRes)
			for _, sub := range tc.want {
				assert.Contains(t, errText, sub)
			}
		})
	}
}

func TestQueryTelemetryLimitsAndEmptyRecoveryHints(t *testing.T) {
	t.Run("timeout returns actionable hint", func(t *testing.T) {
		ds := &slowQueryDataSource{delay: 150 * time.Millisecond}
		res := handleQueryTelemetry(context.Background(), ds, json.RawMessage(`{"sql":"select * from spans"}`), 25*time.Millisecond, defaultMaxQueryBytes)
		assert.True(t, res.IsError)
		text := textFromCallResult(t, res)
		assert.Contains(t, text, "timed out after 25ms")
		assert.Contains(t, text, "Hint: narrow the time range")
		assert.NotContains(t, text, ";")
		assert.NotContains(t, text, "\u2014")
	})

	t.Run("cell truncation preserves valid UTF-8 and response cap stops rows cleanly", func(t *testing.T) {
		longCell := strings.Repeat("é", 1500) // 3000 bytes, multi-byte UTF-8
		truncated := truncateUTF8Bytes(longCell, maxQueryCellBytes)
		assert.True(t, utf8.ValidString(truncated))
		assert.True(t, strings.HasSuffix(truncated, "...[truncated]"))

		rows := make([][]any, 0, 20)
		for i := range 20 {
			rows = append(rows, []any{strings.Repeat("x", 40) + string(rune('a'+(i%26)))})
		}
		table := formatQueryTableWithLimit(queryResult{
			Columns: []queryColumn{{Name: "body", Type: "VARCHAR"}},
			Rows:    rows,
		}, 300)
		assert.Contains(t, table, "response cap")
		assert.Contains(t, table, "of 20 rows shown")
		assert.NotContains(t, table, ";")
		assert.NotContains(t, table, "\u2014")
	})

	t.Run("0-row recovery hint distinguishes empty store from populated store", func(t *testing.T) {
		emptyDS := &stubDataSource{
			rpc: map[string]json.RawMessage{
				stubKey("query", map[string]any{"sql": "select * from logs where otel_value_text(attributes['app']) = 'x'", "limit": uint64(25)}): mustJSON(t, map[string]any{
					"columns":   []queryColumn{{Name: "id", Type: "VARCHAR"}},
					"rows":      [][]any{},
					"truncated": false,
				}),
				stubKey("getStats", []any{}): mustJSON(t, map[string]any{
					"traces":  map[string]any{"spanCount": 0, "lastReceived": nil},
					"logs":    map[string]any{"logCount": 0, "lastReceived": nil},
					"metrics": map[string]any{"metricCount": 0, "lastReceived": nil},
					"evals":   map[string]any{"runCount": 0, "lastReceived": nil},
				}),
			},
		}
		emptyRes := handleQueryTelemetry(context.Background(), emptyDS, json.RawMessage(`{"sql":"select * from logs where otel_value_text(attributes['app']) = 'x'"}`), time.Second, defaultMaxQueryBytes)
		assert.False(t, emptyRes.IsError)
		emptyText := textFromCallResult(t, emptyRes)
		assert.Contains(t, emptyText, "(0 rows)")
		assert.Contains(t, emptyText, "no telemetry is stored")

		populatedDS := &stubDataSource{
			rpc: map[string]json.RawMessage{
				stubKey("query", map[string]any{"sql": "select * from logs where otel_value_text(attributes['app']) = 'x'", "limit": uint64(25)}): mustJSON(t, map[string]any{
					"columns":   []queryColumn{{Name: "id", Type: "VARCHAR"}},
					"rows":      [][]any{},
					"truncated": false,
				}),
				stubKey("getStats", []any{}): mustJSON(t, map[string]any{
					"traces":  map[string]any{"spanCount": 12, "lastReceived": "1760000000000000000"},
					"logs":    map[string]any{"logCount": 4, "lastReceived": "1760000000000000000"},
					"metrics": map[string]any{"metricCount": 3, "lastReceived": nil},
					"evals":   map[string]any{"runCount": 0, "lastReceived": nil},
				}),
			},
		}
		popRes := handleQueryTelemetry(context.Background(), populatedDS, json.RawMessage(`{"sql":"select * from logs where otel_value_text(attributes['app']) = 'x'"}`), time.Second, defaultMaxQueryBytes)
		assert.False(t, popRes.IsError)
		popText := textFromCallResult(t, popRes)
		assert.Contains(t, popText, "12 spans")
		assert.Contains(t, popText, "4 logs")
		assert.Contains(t, popText, "3 metrics")
		assert.Contains(t, popText, "json_keys(attributes::json)")
		assert.NotContains(t, popText, ";")
		assert.NotContains(t, popText, "\u2014")
	})
}

type slowQueryDataSource struct {
	delay time.Duration
}

func (s *slowQueryDataSource) CallRPC(ctx context.Context, _ string, _ any) (json.RawMessage, error) {
	select {
	case <-time.After(s.delay):
		return json.RawMessage(`{"columns":[],"rows":[],"truncated":false}`), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *slowQueryDataSource) ReadArrow(_ context.Context, _ string, _ any) ([]byte, int64, error) {
	return nil, 0, errors.New("unused")
}

type dynamicQueryDataSource struct {
	stubDataSource
	onQuery func(sql string, limit uint64) (json.RawMessage, error)
}

func (d *dynamicQueryDataSource) CallRPC(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if method == "query" {
		if m, ok := params.(map[string]any); ok {
			sqlText, _ := m["sql"].(string)
			var limit uint64
			switch v := m["limit"].(type) {
			case uint64:
				limit = v
			case int:
				limit = uint64(v)
			}
			return d.onQuery(sqlText, limit)
		}
	}
	return d.stubDataSource.CallRPC(ctx, method, params)
}

func TestDiscoverTelemetryEnrichedAnchoredWindow(t *testing.T) {
	ctx := context.Background()
	// Spans latest: 2026-10-02T10:00:00Z (1790935200s)
	// Anchored 1h window: 2026-10-02T09:00:00Z .. 2026-10-02T10:00:00Z
	// Logs end at 2026-10-02T07:00:00Z (outside window -> uncovered signal warning)
	const (
		spansMin = "1790931600000000000" // 09:00Z
		spansMax = "1790935200000000000" // 10:00Z
		logsMin  = "1790920800000000000" // 06:00Z
		logsMax  = "1790924400000000000" // 07:00Z
	)
	ds := &dynamicQueryDataSource{
		stubDataSource: stubDataSource{
			rpc: map[string]json.RawMessage{
				stubKey("getStats", []any{}): json.RawMessage(`{
					"traces": {"traceCount": 12, "spanCount": 40, "serviceCount": 3, "errorCount": 2, "lastReceived": "` + spansMax + `"},
					"logs": {"logCount": 8, "errorCount": 1, "lastReceived": "` + logsMax + `"},
					"metrics": {"metricCount": 2, "dataPointCount": 10, "lastReceived": "` + spansMax + `"}
				}`),
				stubKey("searchTraceSummaries", map[string]any{"startTime": spansMin, "endTime": spansMax, "limit": compactDiscoverLimit}): json.RawMessage(`[
					{"traceId": "000000000000000000000000000000a1", "hasRootSpan": true, "rootSpan": {"serviceName": "checkout", "name": "POST /pay"}, "startTime": "` + spansMax + `", "durationNs": "250000000", "spanCount": 4, "errorCount": 1}
				]`),
				stubKey("searchMetricSummaries", map[string]any{"startTime": spansMin, "endTime": spansMax, "limit": compactDiscoverLimit}): json.RawMessage(`[
					{"metricRef": "11111111-2222-3333-4444-555555555555", "name": "http.server.requests", "unit": "{request}", "metricType": "Sum", "aggregationTemporality": "Cumulative", "serviceName": "checkout", "seriesCount": 2, "dataPointCount": 10}
				]`),
				stubKey("searchEvalRunSummaries", map[string]any{"startTime": nil, "endTime": nil, "limit": compactDiscoverEvalRuns}): json.RawMessage(`[]`),
			},
		},
		onQuery: func(sql string, _ uint64) (json.RawMessage, error) {
			switch {
			case strings.Contains(sql, "spans_min"):
				return mustJSON(t, map[string]any{
					"columns": []queryColumn{
						{Name: "spans_min", Type: "VARCHAR"}, {Name: "spans_max", Type: "VARCHAR"},
						{Name: "logs_min", Type: "VARCHAR"}, {Name: "logs_max", Type: "VARCHAR"},
						{Name: "metrics_min", Type: "VARCHAR"}, {Name: "metrics_max", Type: "VARCHAR"},
					},
					"rows":      [][]any{{spansMin, spansMax, logsMin, logsMax, spansMin, spansMax}},
					"truncated": false,
				}), nil
			case strings.Contains(sql, "from logs where"):
				return mustJSON(t, map[string]any{
					"columns": []queryColumn{
						{Name: "id", Type: "VARCHAR"}, {Name: "service_name", Type: "VARCHAR"},
						{Name: "severity_text", Type: "VARCHAR"}, {Name: "body", Type: "VARCHAR"},
						{Name: "trace_id", Type: "VARCHAR"},
					},
					"rows": [][]any{
						{"log-99", "checkout", "ERROR", "connection reset by peer", "000000000000000000000000000000a1"},
					},
					"truncated": false,
				}), nil
			default:
				return mustJSON(t, map[string]any{
					"columns": []queryColumn{{Name: "entry", Type: "JSON"}},
					"rows": [][]any{
						{map[string]any{"serviceName": "billing", "serviceNamespace": "", "spanCount": 10, "errorSpanCount": 0, "logCount": 0, "errorLogCount": 0, "metricCount": 1, "dataPointCount": 5}},
						{map[string]any{"serviceName": "checkout", "serviceNamespace": "prod", "spanCount": 30, "errorSpanCount": 2, "logCount": 8, "errorLogCount": 1, "metricCount": 1, "dataPointCount": 5}},
					},
					"truncated": false,
				}), nil
			}
		},
	}

	res := handleDiscoverTelemetry(ctx, ds, json.RawMessage(`{}`), true)
	assert.False(t, res.IsError)
	text := textFromCallResult(t, res)
	assert.Contains(t, text, "earliest 2026-10-02T09:00:00Z to latest 2026-10-02T10:00:00Z")
	assert.Contains(t, text, "Window: 2026-10-02T09:00:00Z..2026-10-02T10:00:00Z (1h at latest, stored from 2026-10-02T06:00:00Z, pass allTime: true for all)")
	assert.Contains(t, text, "Uncovered signals: logs ends at 2026-10-02T07:00:00Z")
	assert.Contains(t, text, "Services:\n- prod/checkout | 30 spans (2 errors), 8 logs (1 errors), 1 metrics\n- billing |")
	assert.Contains(t, text, "Recent error logs:\n- log-99 | checkout | ERROR | connection reset by peer | traceId=000000000000000000000000000000a1")
	assert.LessOrEqual(t, len(text), 2400)
	assert.NotContains(t, text, ";")
	assert.NotContains(t, text, "\u2014")

	// signals filter restricts output sections cleanly.
	logsOnly := handleDiscoverTelemetry(ctx, ds, json.RawMessage(`{"signals":["logs"]}`), true)
	assert.False(t, logsOnly.IsError)
	logsText := textFromCallResult(t, logsOnly)
	assert.Contains(t, logsText, "Recent error logs:")
	assert.NotContains(t, logsText, "Recent traces:")
	assert.NotContains(t, logsText, "Metrics:")

	// Conflicting service and serviceName returns a crisp error.
	conflict := handleDiscoverTelemetry(ctx, ds, json.RawMessage(`{"service":"checkout","serviceName":"billing"}`), true)
	assert.True(t, conflict.IsError)
	assert.Contains(t, textFromCallResult(t, conflict), "conflict")

	// Invalid signal entry returns a crisp error.
	badSignal := handleDiscoverTelemetry(ctx, ds, json.RawMessage(`{"signals":["spans"]}`), true)
	assert.True(t, badSignal.IsError)
	assert.Contains(t, textFromCallResult(t, badSignal), "invalid signals entry")
}

func TestQueryToolErrorHint(t *testing.T) {
	for _, tc := range []struct {
		name      string
		statement string
		msg       string
		want      string
	}{
		{
			name:      "WITHIN GROUP syntax error suggests quantile_cont",
			statement: "select quantile_cont(0.95) within group (order by dur) from logs",
			msg:       `Parser Error: syntax error at or near "within"`,
			want:      "Hint: DuckDB uses quantile_cont(expr, 0.95) instead of WITHIN GROUP (do not use approx_quantile for exact quantiles). " + querySchemaGuideSuffix,
		},
		{
			name:      "metric_series service_name binder error suggests metrics join",
			statement: "select * from metric_series where service_name = 'api'",
			msg:       `Binder Error: Referenced column "service_name" not found in FROM clause!`,
			want:      "Hint: metric_series has no service_name column. Join metrics m on m.id = metric_series.metric_id. " + querySchemaGuideSuffix,
		},
		{
			name:      "epoch_ns overload error emits timestamp hint",
			statement: "select epoch_ns('2026-10-19T18:00:00Z')",
			msg:       `Binder Error: Could not choose a best candidate function for the function call "epoch_ns(STRING_LITERAL)".`,
			want:      "Hint: timestamps are ubigint nanoseconds. Use epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint. " + querySchemaGuideSuffix,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, queryToolErrorHint(tc.statement, errString(tc.msg)))
		})
	}
}

func TestEmptyQueryRecoveryHintEpochNs(t *testing.T) {
	ctx := context.Background()
	ds := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("getStats", []any{}): json.RawMessage(`{
				"traces": {"spanCount": 5, "lastReceived": "1792400000000000000"},
				"logs": {"logCount": 12, "lastReceived": "1792454386000000000"}
			}`),
		},
	}
	hintRaw := emptyQueryRecoveryHint(ctx, ds, "select count(*) from logs where timestamp >= 1760875200000000000")
	assert.Contains(t, hintRaw, "epoch_ns('2026-10-19T23:59:46Z')")
	assert.Contains(t, hintRaw, "hand-computed Unix nanoseconds")

	hintSpans := emptyQueryRecoveryHint(ctx, ds, "select count(*) from spans where start_time >= 1760875200000000000")
	assert.Contains(t, hintSpans, "epoch_ns('2026-10-19T08:53:20Z')")

	hintEpoch := emptyQueryRecoveryHint(ctx, ds, "select count(*) from logs where timestamp >= epoch_ns ('2026-10-19T18:00:00Z')")
	assert.NotContains(t, hintEpoch, "hand-computed Unix nanoseconds")

	hintProjOnly := emptyQueryRecoveryHint(ctx, ds, "select timestamp from logs where service_name = 'missing'")
	assert.NotContains(t, hintProjOnly, "hand-computed Unix nanoseconds")

	evalOnlyDS := &stubDataSource{
		rpc: map[string]json.RawMessage{
			stubKey("getStats", []any{}): json.RawMessage(`{"evals": {"runCount": 2}}`),
		},
	}
	hintEvalOnly := emptyQueryRecoveryHint(ctx, evalOnlyDS, "select * from logs where timestamp >= 123")
	assert.NotContains(t, hintEvalOnly, "epoch_ns(")
}

func TestParseDiscoverToolRequestMatrix(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    map[string]any
		wantErr string
		check   func(*testing.T, discoverToolRequest)
	}{
		{
			name:    "attributeKey rejected outside attributeValues",
			args:    map[string]any{"kind": "overview", "attributeKey": "http.route"},
			wantErr: `attributeKey is only valid with kind "attributeValues"`,
		},
		{
			name:    "ownerType rejected outside attributeKeys or attributeValues",
			args:    map[string]any{"kind": "services", "ownerType": "span"},
			wantErr: `ownerType is only valid with kind "attributeKeys" or "attributeValues"`,
		},
		{
			name:    "errorsOnly rejected outside overview",
			args:    map[string]any{"kind": "connections", "errorsOnly": true},
			wantErr: `errorsOnly is only valid with kind "overview"`,
		},
		{
			name:    "connections rejects signals",
			args:    map[string]any{"kind": "connections", "signals": []string{"logs"}},
			wantErr: `connections are derived from trace spans only and do not accept signals`,
		},
		{
			name:    "services rejects evals signal",
			args:    map[string]any{"kind": "services", "signals": []string{"evals"}},
			wantErr: `services cover traces, logs, and metrics only`,
		},
		{
			name:    "attributeKeys rejects invalid signal at boundary",
			args:    map[string]any{"kind": "attributeKeys", "signals": []string{"evals"}},
			wantErr: `invalid attribute signal`,
		},
		{
			name: "signals allowed on services",
			args: map[string]any{"kind": "services", "signals": []string{"metrics"}},
			check: func(t *testing.T, req discoverToolRequest) {
				r, ok := req.(discoverServicesRequest)
				require.True(t, ok)
				assert.True(t, r.SignalsFiltered)
				assert.True(t, r.Signals["metrics"])
			},
		},
		{
			name: "attributeValues accepts attributeKey and ownerType",
			args: map[string]any{"kind": "attributeValues", "attributeKey": "http.route", "ownerType": "span"},
			check: func(t *testing.T, req discoverToolRequest) {
				r, ok := req.(discoverAttributeValuesRequest)
				require.True(t, ok)
				assert.Equal(t, "http.route", r.AttributeKey)
				assert.Equal(t, "span", r.OwnerType)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := parseDiscoverToolRequest(mustJSON(t, tc.args))
			if tc.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			if tc.check != nil {
				tc.check(t, req)
			}
		})
	}
}
