package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

func TestQueryCommandPrintsColumnsAndSendsSQL(t *testing.T) {
	var request queryRPCRequest
	viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/rpc", r.URL.Path)
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		w.Header().Set("Content-Type", "application/json")
		_, err := w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"columns":[{"name":"service","type":"VARCHAR"},{"name":"count","type":"BIGINT"}],"rows":[["checkout",9007199254740993],[null,0]],"truncated":true}}`))
		require.NoError(t, err)
	}))
	defer viewer.Close()

	out, errOut, err := execCLI(t, cliOptions{client: viewer.Client()},
		"query", "select service_name, count(*) from spans group by service_name", "--endpoint", viewer.URL, "--limit", "2")
	require.NoError(t, err)
	assert.Equal(t, "service   count           \n--------  ----------------\ncheckout  9007199254740993\nNULL      0               \n[2 rows shown; more rows available; use --limit to return more]\n", out)
	assert.Equal(t, "Note: truncated at --limit 2. Narrow with filters or raise --limit to see more.\n", errOut)
	assert.Equal(t, "query", request.Method)
	assert.Equal(t, "select service_name, count(*) from spans group by service_name", request.Params["sql"])
	assert.Equal(t, float64(2), request.Params["limit"])
}

func TestQueryCommandJSONPreservesIntegerTokensNullAndEmptyText(t *testing.T) {
	const result = `{"columns":[{"name":"n","type":"BIGINT"},{"name":"text","type":"VARCHAR"}],"rows":[[9007199254740993,""],[0,null]],"truncated":false}`
	viewer := staticRPCServer(t, `{"jsonrpc":"2.0","id":1,"result":`+result+`}`)

	out, errOut, err := execCLI(t, cliOptions{client: viewer.Client()},
		"query", "select n, text from values", "--endpoint", viewer.URL, "--json")
	require.NoError(t, err)
	assert.Equal(t, result+"\n", out)
	assert.Empty(t, errOut)

	const truncatedResult = `{"columns":[{"name":"n","type":"BIGINT"}],"rows":[[1]],"truncated":true}`
	truncatedViewer := staticRPCServer(t, `{"jsonrpc":"2.0","id":1,"result":`+truncatedResult+`}`)
	out, errOut, err = execCLI(t, cliOptions{client: truncatedViewer.Client()},
		"query", "select n from values", "--endpoint", truncatedViewer.URL, "--limit", "1", "--json")
	require.NoError(t, err)
	assert.Equal(t, truncatedResult+"\n", out)
	assert.Equal(t, "Note: truncated at --limit 1. Narrow with filters or raise --limit to see more.\n", errOut)
}

func TestQueryCommandDefaultLimitAndOfflineHelp(t *testing.T) {
	requestReceived := make(chan queryRPCRequest, 1)
	viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request queryRPCRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		requestReceived <- request
		_, err := w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"columns":[],"rows":[],"truncated":false}}`))
		require.NoError(t, err)
	}))
	defer viewer.Close()

	_, _, err := execCLI(t, cliOptions{client: viewer.Client()}, "query", "select 1", "--endpoint", viewer.URL)
	require.NoError(t, err)
	request := <-requestReceived
	assert.Equal(t, float64(queryDefaultLimit), request.Params["limit"])

	out, _, err := execCLI(t, cliOptions{client: offlineHTTPClient(t), mergeErr: true},
		"query", "--help", "--endpoint", "http://127.0.0.1:1")
	require.NoError(t, err)
	assertGolden(t, "help_query", out)

	out, _, err = execCLI(t, cliOptions{client: offlineHTTPClient(t), mergeErr: true}, "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "query       🦆 Run SQL against a running viewer")
}

func TestQueryCommandReturnsRPCFailureWithoutUsage(t *testing.T) {
	viewer := staticRPCServer(t, `{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"query rejected: write statement"}}`)
	out, _, err := execCLI(t, cliOptions{client: viewer.Client(), mergeErr: true},
		"query", "delete from spans", "--endpoint", viewer.URL)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "viewer query error -32602: query rejected: write statement")
	assert.NotContains(t, out, "Usage:")
}

func TestRequestQueryValidatesResultStructure(t *testing.T) {
	tests := []struct {
		name    string
		result  string
		wantErr string
	}{
		{name: "null result", result: `null`, wantErr: "result must be an object"},
		{name: "missing columns", result: `{"rows":[],"truncated":false}`, wantErr: "missing columns"},
		{name: "missing rows", result: `{"columns":[],"truncated":false}`, wantErr: "missing rows"},
		{name: "missing truncated", result: `{"columns":[],"rows":[]}`, wantErr: "missing truncated"},
		{name: "columns are not an array", result: `{"columns":{},"rows":[],"truncated":false}`, wantErr: "decode columns"},
		{name: "column is not an object", result: `{"columns":[null],"rows":[],"truncated":false}`, wantErr: "columns[0]: must be an object"},
		{name: "column is missing type", result: `{"columns":[{"name":"n"}],"rows":[],"truncated":false}`, wantErr: "missing name or type"},
		{name: "rows are not an array", result: `{"columns":[],"rows":{},"truncated":false}`, wantErr: "decode rows"},
		{name: "row is not an array", result: `{"columns":[],"rows":[null],"truncated":false}`, wantErr: "rows[0]: must be an array"},
		{name: "row width does not match columns", result: `{"columns":[],"rows":[[1]],"truncated":false}`, wantErr: "got 1 values for 0 columns"},
		{name: "truncated is not a boolean", result: `{"columns":[],"rows":[],"truncated":"false"}`, wantErr: "decode truncated"},
		{name: "valid empty result with extra field", result: `{"columns":[],"rows":[],"truncated":false,"future":"accepted"}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			viewer := staticRPCServer(t, `{"jsonrpc":"2.0","id":1,"result":`+tc.result+`}`)
			raw, result, err := requestQuery(context.Background(), viewer.Client(), viewer.URL, "select 1", queryDefaultLimit)
			if tc.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.result, string(raw))
			assert.Empty(t, result.Columns)
			assert.Empty(t, result.Rows)
			assert.False(t, result.Truncated)
		})
	}
}

func TestFormatQueryColumnsDistinguishesNullEmptyAndEscapesControls(t *testing.T) {
	result := queryResult{
		Columns: []queryColumn{{Name: "value"}, {Name: "payload"}},
		Rows: [][]any{
			{"", nil},
			{"e\u0301", map[string]any{"line": "one\ntwo"}},
		},
	}

	output := formatQueryColumns(result)
	assert.Equal(t, "value  payload            \n-----  -------------------\n       NULL               \né      {\"line\":\"one\\ntwo\"}\n", output)
	assert.False(t, strings.ContainsRune(output, '\x1b'))
}

func TestQueryDisplayWidthUsesTerminalCellWidths(t *testing.T) {
	tests := []struct {
		name  string
		value string
		width int
	}{
		{name: "wide CJK cat", value: "猫", width: 2},
		{name: "wide CJK boundary", value: "界", width: 2},
		{name: "combining text", value: "e\u0301", width: 1},
		{name: "family emoji sequence", value: "👨‍👩‍👧‍👦", width: 2},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.width, queryDisplayWidth(tc.value))
		})
	}
}

func TestFormatQueryColumnsAlignsUnicodeTerminalCellsGolden(t *testing.T) {
	result := queryResult{
		Columns: []queryColumn{{Name: "text"}, {Name: "x"}},
		Rows: [][]any{
			{"猫", "x"},
			{"界界", "x"},
			{"e\u0301", "x"},
			{"👨‍👩‍👧‍👦", "x"},
		},
	}

	assertGolden(t, "query_table_unicode", formatQueryColumns(result))
}

func TestQueryErrorHintPriority(t *testing.T) {
	const (
		hintMulti     = "Hint: query runs one SELECT, SHOW, or DESCRIBE per call. Run each statement separately."
		hintCatalog   = "Hint: tables are spans, logs, metrics, metric_series, metric_datapoints, exemplars, events, links, eval_experiments, eval_cases, eval_results, eval_grades, eval_steps, eval_tags, eval_notes."
		hintVariant   = "Hint: read VARIANT attributes or log bodies with otel_value_text(attributes['key']) or otel_value_text(body) before casting or comparing."
		hintVarJSON   = "Hint: attributes and logs.body are DuckDB VARIANT values, not JSON or MAP. Use otel_value_text(col['key']) or 'otel-desktop-viewer attributes keys'."
		hintTimestamp = "Hint: timestamps are ubigint nanoseconds. Use epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint."
		hintTryCast   = "Hint: use try_cast(otel_value_text(col) as double) or bigint so empty or non-numeric values return null instead of failing."
		hintBinder    = `Hint: run 'otel-desktop-viewer query "describe <table>"' for exact columns (spans use end_time - start_time).`
	)

	assert.Equal(t, "", queryErrorHint("select 1", nil))
	assert.Equal(t, "", queryErrorHint("delete from spans", assert.AnError))

	errMsg := func(msg string) error { return &testStringError{msg: msg} }

	for _, tc := range []struct {
		name      string
		statement string
		msg       string
		want      string
	}{
		{
			name:      "multi-statement before binder",
			statement: "select 1; select 2",
			msg:       "Parser Error: Expected a single SELECT statement (Binder Error: ignored)",
			want:      hintMulti,
		},
		{
			name:      "multiple statements phrasing without semicolon check",
			statement: "select 1",
			msg:       "Cannot execute multiple statements in one call",
			want:      hintMulti,
		},
		{
			name:      "single non-select without second statement does not claim multi-statement",
			statement: "delete from spans where name = ';'",
			msg:       "Parser Error: Expected a single SELECT statement",
			want:      "",
		},
		{
			name:      "catalog table error",
			statement: "select * from missing_tbl",
			msg:       "Catalog Error: Table with name missing_tbl does not exist!",
			want:      hintCatalog,
		},
		{
			name:      "catalog scalar function error does not suggest tables",
			statement: "select bad_fn(1)",
			msg:       "Catalog Error: Scalar Function with name bad_fn does not exist!",
			want:      "",
		},
		{
			name:      "catalog scalar function parent_span_id_wire",
			statement: "select parent_span_id_wire(parent_span_id) from spans",
			msg:       "Catalog Error: Scalar Function with name parent_span_id_wire does not exist!",
			want:      "Hint: use span_id_wire(parent_span_id) for 16-hex span IDs.",
		},
		{
			name:      "catalog scalar function date_bin",
			statement: "select date_bin(interval '5m', now(), now())",
			msg:       "Catalog Error: Scalar Function with name date_bin does not exist!",
			want:      "Hint: DuckDB uses time_bucket(interval '5 minutes', ts) instead of date_bin.",
		},
		{
			name:      "catalog scalar function otel_value_int",
			statement: "select otel_value_int(attributes['status']) from spans",
			msg:       "Catalog Error: Scalar Function with name otel_value_int does not exist!",
			want:      "Hint: use try_cast(otel_value_text(col) as bigint) instead of otel_value_int.",
		},
		{
			name:      "VARIANT malformed JSON from json_keys/json_extract",
			statement: "select json_keys(attributes) from spans",
			msg:       "Invalid Input Error: Malformed JSON at byte 1 of input",
			want:      hintVarJSON,
		},
		{
			name:      "VARIANT map_keys template binder error",
			statement: "select map_keys(attributes) from spans",
			msg:       "Binder Error: Function 'map_keys' has a template parameter type 'K' that could not be resolved to a concrete type",
			want:      hintVarJSON,
		},
		{
			name:      "VARIANT unnest binder error",
			statement: "select unnest(attributes) from spans",
			msg:       "Binder Error: UNNEST() can only be applied to lists, structs and NULL, not VARIANT",
			want:      hintVarJSON,
		},
		{
			name:      "VARIANT binder error beats generic binder error",
			statement: "select body + 1 from logs",
			msg:       "Binder Error: Cannot mix values of type VARIANT and INTEGER",
			want:      hintVariant,
		},
		{
			name:      "VARIANT conversion error",
			statement: "select attributes['http.method']::int from spans",
			msg:       "Conversion Error: Can't convert VARIANT(VARCHAR) value 'GET' to 'INTEGER'",
			want:      hintVariant,
		},
		{
			name:      "timestamp binder error beats generic binder error",
			statement: "select * from spans where start_time >= timestamp '2026-10-02T08:00:00Z'",
			msg:       "Binder Error: Cannot compare values of type UBIGINT and type TIMESTAMP - an explicit cast is required",
			want:      hintTimestamp,
		},
		{
			name:      "timestamp conversion error on UINT64",
			statement: "select * from spans where start_time >= '2026-10-02T08:00:00Z'",
			msg:       "Conversion Error: Could not convert string '2026-10-02T08:00:00Z' to UINT64",
			want:      hintTimestamp,
		},
		{
			name:      "non-timestamp UINT64 conversion error does not emit timestamp hint",
			statement: "select * from spans where span_id = 'not-a-number'",
			msg:       "Conversion Error: Could not convert string 'not-a-number' to UINT64",
			want:      "",
		},
		{
			name:      "string conversion error to DOUBLE suggests try_cast",
			statement: "select otel_value_text(attributes['latency'])::double from spans",
			msg:       "Conversion Error: Could not convert string '' to DOUBLE",
			want:      hintTryCast,
		},
		{
			name:      "string conversion error to INT64 suggests try_cast",
			statement: "select otel_value_text(attributes['code'])::bigint from spans",
			msg:       "Conversion Error: Could not convert string 'ok' to INT64",
			want:      hintTryCast,
		},
		{
			name:      "GROUP BY binder error does not misdirect to describe",
			statement: "select service_name, name, count(*) from spans group by service_name",
			msg:       `Binder Error: column "name" must appear in the GROUP BY clause or must be part of an aggregate function.`,
			want:      "",
		},
		{
			name:      "window function binder error does not misdirect to describe",
			statement: "select name from spans where row_number() over () = 1",
			msg:       "Binder Error: WHERE clause cannot contain window functions!",
			want:      "",
		},
		{
			name:      "echoed SQL literal VARIANT after LINE 1 does not hijack missing column binder error",
			statement: "select duration from spans where service_name = 'VARIANT'",
			msg:       "Binder Error: Referenced column \"duration\" not found in FROM clause!\n\nLINE 1: select column_name, column_type from (describe select * from query('select duration from spans where service_name = ''VARIANT'''))",
			want:      hintBinder,
		},
		{
			name:      "generic binder error",
			statement: "select duration from spans",
			msg:       `Binder Error: Referenced column "duration" not found in FROM clause!`,
			want:      hintBinder,
		},
		{
			name:      "WITHIN GROUP syntax error suggests quantile_cont",
			statement: "select quantile_cont(0.95) within group (order by dur) from logs",
			msg:       `Parser Error: syntax error at or near "within"`,
			want:      "Hint: DuckDB uses quantile_cont(expr, 0.95) instead of WITHIN GROUP (do not use approx_quantile for exact quantiles).",
		},
		{
			name:      "metric_series service_name binder error suggests metrics join",
			statement: "select * from metric_series where service_name = 'api'",
			msg:       `Binder Error: Referenced column "service_name" not found in FROM clause!`,
			want:      "Hint: metric_series has no service_name column. Join metrics m on m.id = metric_series.metric_id.",
		},
		{
			name:      "epoch_ns overload error emits timestamp hint",
			statement: "select epoch_ns('2026-10-19T18:00:00Z')",
			msg:       `Binder Error: Could not choose a best candidate function for the function call "epoch_ns(STRING_LITERAL)".`,
			want:      hintTimestamp,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, queryErrorHint(tc.statement, errMsg(tc.msg)))
		})
	}

	assert.True(t, hasMultipleSQLStatements("select 1; select 2"))
	assert.True(t, hasMultipleSQLStatements("select 1 /* ; */ ; select 2"))
	assert.False(t, hasMultipleSQLStatements("select 1;"))
	assert.False(t, hasMultipleSQLStatements("select 1; -- trailing comment"))
	assert.False(t, hasMultipleSQLStatements("select ';'"))
}

type testStringError struct{ msg string }

func (e *testStringError) Error() string { return e.msg }

func TestQueryErrorHintsAndTruncationThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, te, le, _ := startAttributeIntegration(t)
	ctx := context.Background()

	traces := ptrace.NewTraces()
	rs := traces.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "checkout")
	for i := range 2 {
		sp := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
		sp.SetTraceID(pcommon.TraceID{15: byte(i + 1)})
		sp.SetSpanID(pcommon.SpanID{7: byte(i + 1)})
		sp.SetName("op")
		sp.SetStartTimestamp(1_700_000_000_000_000_000)
		sp.SetEndTimestamp(1_700_000_000_100_000_000)
		sp.Attributes().PutStr("http.method", "GET")
	}
	require.NoError(t, te.ConsumeTraces(ctx, traces))

	logs := plog.NewLogs()
	rl := logs.ResourceLogs().AppendEmpty()
	rl.Resource().Attributes().PutStr("service.name", "checkout")
	lr := rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
	lr.SetTimestamp(1_700_000_000_000_000_000)
	lr.Body().SetEmptyMap().PutStr("msg", "hello")
	require.NoError(t, le.ConsumeLogs(ctx, logs))

	for _, tc := range []struct {
		name     string
		sql      string
		wantHint string
	}{
		{
			name:     "multi-statement SQL",
			sql:      "select 1; select 2",
			wantHint: "Hint: query runs one SELECT, SHOW, or DESCRIBE per call. Run each statement separately.",
		},
		{
			name:     "unknown table",
			sql:      "select * from no_such_table",
			wantHint: "Hint: tables are spans, logs, metrics, metric_series, metric_datapoints, exemplars, events, links, eval_experiments, eval_cases, eval_results, eval_grades, eval_steps, eval_tags, eval_notes.",
		},
		{
			name:     "VARIANT cast error",
			sql:      "select attributes['http.method']::int from spans",
			wantHint: "Hint: read VARIANT attributes or log bodies with otel_value_text(attributes['key']) or otel_value_text(body) before casting or comparing.",
		},
		{
			name:     "VARIANT math error",
			sql:      "select body + 1 from logs",
			wantHint: "Hint: read VARIANT attributes or log bodies with otel_value_text(attributes['key']) or otel_value_text(body) before casting or comparing.",
		},
		{
			name:     "timestamp string conversion mismatch",
			sql:      "select * from spans where start_time >= '2026-10-02T08:00:00Z'",
			wantHint: "Hint: timestamps are ubigint nanoseconds. Use epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint.",
		},
		{
			name:     "timestamp binder mismatch",
			sql:      "select * from spans where start_time >= timestamp '2026-10-02T08:00:00Z'",
			wantHint: "Hint: timestamps are ubigint nanoseconds. Use epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint.",
		},
		{
			name:     "timestamp now() binder mismatch",
			sql:      "select * from spans where end_time >= now()",
			wantHint: "Hint: timestamps are ubigint nanoseconds. Use epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint.",
		},
		{
			name:     "missing column binder error",
			sql:      "select duration from spans",
			wantHint: `Hint: run 'otel-desktop-viewer query "describe <table>"' for exact columns (spans use end_time - start_time).`,
		},
		{
			name:     "conversion error empty string to double",
			sql:      "select ''::double",
			wantHint: "Hint: use try_cast(otel_value_text(col) as double) or bigint so empty or non-numeric values return null instead of failing.",
		},
		{
			name:     "json_keys on VARIANT attributes",
			sql:      "select json_keys(attributes) from spans",
			wantHint: "Hint: attributes and logs.body are DuckDB VARIANT values, not JSON or MAP. Use otel_value_text(col['key']) or 'otel-desktop-viewer attributes keys'.",
		},
		{
			name:     "map_keys on VARIANT attributes",
			sql:      "select map_keys(attributes) from spans",
			wantHint: "Hint: attributes and logs.body are DuckDB VARIANT values, not JSON or MAP. Use otel_value_text(col['key']) or 'otel-desktop-viewer attributes keys'.",
		},
		{
			name:     "unnest on VARIANT attributes",
			sql:      "select unnest(attributes) from spans",
			wantHint: "Hint: attributes and logs.body are DuckDB VARIANT values, not JSON or MAP. Use otel_value_text(col['key']) or 'otel-desktop-viewer attributes keys'.",
		},
		{
			name:     "parent_span_id_wire scalar function",
			sql:      "select parent_span_id_wire(parent_span_id) from spans",
			wantHint: "Hint: use span_id_wire(parent_span_id) for 16-hex span IDs.",
		},
		{
			name:     "date_bin scalar function",
			sql:      "select date_bin(interval '5 minutes', now(), now())",
			wantHint: "Hint: DuckDB uses time_bucket(interval '5 minutes', ts) instead of date_bin.",
		},
		{
			name:     "otel_value_int scalar function",
			sql:      "select otel_value_int(attributes['http.method']) from spans",
			wantHint: "Hint: use try_cast(otel_value_text(col) as bigint) instead of otel_value_int.",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, errOut, err := execCLI(t, cliOptions{}, "query", tc.sql, "--endpoint", endpoint)
			require.Error(t, err)
			assert.Empty(t, out)
			assert.Empty(t, errOut)
			assert.Contains(t, err.Error(), tc.wantHint)
			assert.NotContains(t, err.Error(), "Usage:")
		})
	}

	for _, tc := range []struct {
		name string
		sql  string
	}{
		{name: "GROUP BY binder error", sql: "select service_name, name, count(*) from spans group by service_name"},
		{name: "window function binder error", sql: "select name from spans where row_number() over () = 1"},
	} {
		t.Run(tc.name+" omits describe hint", func(t *testing.T) {
			_, _, err := execCLI(t, cliOptions{}, "query", tc.sql, "--endpoint", endpoint)
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "describe <table>")
		})
	}

	// Verify truncation note on stderr for both table and --json while keeping --json stdout strictly valid JSON.
	out, errOut, err := execCLI(t, cliOptions{}, "query", "select name from spans", "--endpoint", endpoint, "--limit", "1", "--json")
	require.NoError(t, err)
	assert.Equal(t, "Note: truncated at --limit 1. Narrow with filters or raise --limit to see more.\n", errOut)
	var decoded queryResult
	require.NoError(t, json.Unmarshal([]byte(out), &decoded))
	assert.True(t, decoded.Truncated)
	assert.Len(t, decoded.Rows, 1)

	tableOut, tableErrOut, err := execCLI(t, cliOptions{}, "query", "select name from spans", "--endpoint", endpoint, "--limit", "1")
	require.NoError(t, err)
	assert.Contains(t, tableOut, "[1 rows shown; more rows available; use --limit to return more]")
	assert.Equal(t, "Note: truncated at --limit 1. Narrow with filters or raise --limit to see more.\n", tableErrOut)
}
