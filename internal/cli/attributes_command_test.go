package cli

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/duckdb/duckdb-go/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

// Execute the CLI's actual SQL with the pinned DuckDB engine. The HTTP fixture
// supplies the existing query response envelope and its one-row look-ahead.
func attributeTestViewer(t *testing.T) (*sql.DB, *httptest.Server) {
	t.Helper()
	db, err := sql.Open("duckdb", "")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	_, err = db.Exec(`create table spans (trace_id uuid, span_id ubigint, start_time ubigint,
    service_name varchar, attributes variant, resource struct(attributes variant), primary key (trace_id, span_id));
-- This CLI-only fixture embeds tagged values; production integration tests
-- exercise the native-value encoder registered by the store.
create macro otel_value_json(v) as case when variant_exists(v, 'kind') then v::json else
    json_object('kind', 'map', 'value', coalesce((select list(json_object('key', key, 'value', value) order by key)
        from json_each(v::json)), []::json[])) end;
create macro otel_value_kind(v) as case when variant_typeof(v) = 'VARCHAR' then 'string' else v.kind::varchar end;
create macro otel_value_text(v) as v::varchar;
-- Mirror the native field accessor's contract for this tagged-value fixture.
create macro attribute_native_field(parts, key_) as json_extract(
    variant_bytes_to_variant(parts.metadata || parts.value)::json,
    '/' || replace(replace(key_, '~', '~0'), '/', '~1'))::variant`)
	require.NoError(t, err)
	viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var envelope struct {
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&envelope); err != nil {
			t.Error(err)
			http.Error(w, "bad request", 400)
			return
		}
		if envelope.Method != "query" {
			http.Error(w, "method not found", http.StatusNotFound)
			return
		}
		var params struct {
			SQL   string `json:"sql"`
			Limit int    `json:"limit"`
		}
		if err := json.Unmarshal(envelope.Params, &params); err != nil {
			t.Error(err)
			http.Error(w, "bad request", 400)
			return
		}
		rows, err := db.QueryContext(r.Context(), "select entry::varchar from ("+params.SQL+fmt.Sprintf(") limit %d", params.Limit+1))
		if err != nil {
			t.Error(err)
			http.Error(w, err.Error(), 500)
			return
		}
		defer rows.Close()
		entries := make([][]json.RawMessage, 0)
		for rows.Next() {
			var entry string
			if err := rows.Scan(&entry); err != nil {
				t.Error(err)
				return
			}
			entries = append(entries, []json.RawMessage{json.RawMessage(entry)})
		}
		require.NoError(t, rows.Err())
		truncated := len(entries) > params.Limit
		if truncated {
			entries = entries[:params.Limit]
		}
		err = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0", "id": 1,
			"result": map[string]any{
				"columns": []queryColumn{{Name: "entry", Type: "JSON"}},
				"rows":    entries, "truncated": truncated,
			},
		})
		assert.NoError(t, err)
	}))
	t.Cleanup(viewer.Close)
	return db, viewer
}

func runAttributesCLI(t *testing.T, endpoint string, args ...string) string {
	t.Helper()
	return mustRunCLIAt(t, defaultTestClock, append(append([]string{"attributes"}, args...), "--endpoint", endpoint)...)
}

func TestAttributeCommandsCountOwnersAndPreserveKinds(t *testing.T) {
	db, viewer := attributeTestViewer(t)
	_, err := db.Exec(`insert into spans (trace_id, span_id, start_time, service_name, attributes) values
 ('00000000-0000-0000-0000-000000000001', 1, 6400000000000, 'checkout', '{"method":{"kind":"string","value":"GET"}}'::json::variant),
 ('00000000-0000-0000-0000-000000000002', 1, 10000000000000, 'checkout', '{"method":{"kind":"string","value":"GET"}}'::json::variant),
 ('00000000-0000-0000-0000-000000000002', 2, 7000000000000, 'checkout', '{"method":{"kind":"int64","value":"9007199254740993"}}'::json::variant),
 ('00000000-0000-0000-0000-000000000002', 3, 7000000000000, 'checkout', '{}'::json::variant),
 ('00000000-0000-0000-0000-000000000002', 4, 6399999999999, 'checkout', '{"method":{"kind":"string","value":"POST"}}'::json::variant),
 ('00000000-0000-0000-0000-000000000002', 5, 10000000000001, 'checkout', '{"method":{"kind":"string","value":"POST"}}'::json::variant),
 ('00000000-0000-0000-0000-000000000002', 6, 7000000000000, 'other', '{"method":{"kind":"string","value":"POST"}}'::json::variant),
 ('00000000-0000-0000-0000-000000000002', 7, 7000000000000, 'checkout', '{"method":{"kind":"string","value":"POST"}}'::json::variant),
 ('00000000-0000-0000-0000-000000000002', 8, 7000000000000, 'checkout', '{"method":{"kind":"string","value":"9007199254740993"}}'::json::variant)`)
	require.NoError(t, err)
	var keys attributeKeysResult
	require.NoError(t, json.Unmarshal([]byte(runAttributesCLI(t, viewer.URL, "keys", "--owner-type", "span", "--json", "--service", "checkout")), &keys))
	assert.Equal(t, []attributeKey{
		{Key: "method", Kind: "int64", FoundOn: []attributeLocation{{Signal: "traces", OwnerType: "span"}}},
		{Key: "method", Kind: "string", FoundOn: []attributeLocation{{Signal: "traces", OwnerType: "span"}}},
	}, keys.Keys)
	assert.False(t, keys.Truncated)

	var values attributeValuesResult
	require.NoError(t, json.Unmarshal([]byte(runAttributesCLI(t, viewer.URL, "values", "method", "--owner-type", "span", "--service", "checkout", "--json")), &values))
	require.Len(t, values.Values, 4)
	assert.False(t, values.Truncated)
	assert.JSONEq(t, `{"kind":"string","value":"GET"}`, string(values.Values[0].Value))
	assert.Equal(t, uint64(2), values.Values[0].Count, "same span ID in different traces counts twice")
	assert.Equal(t, 2.0/5.0, values.Values[0].RelativeFrequency)
	for _, value := range values.Values {
		assert.Equal(t, uint64(5), value.Denominator, "exclude spans without the key and apply the same service and time scope")
		assert.Equal(t, []attributeLocation{{Signal: "traces", OwnerType: "span"}}, value.FoundOn)
	}
	assert.JSONEq(t, `{"kind":"int64","value":"9007199254740993"}`, string(values.Values[1].Value))
	assert.JSONEq(t, `{"kind":"string","value":"9007199254740993"}`, string(values.Values[2].Value))

	for _, test := range []struct {
		limit     string
		count     int
		truncated bool
	}{{"1", 1, true}, {"4", 4, false}, {"5", 4, false}} {
		var limited attributeValuesResult
		require.NoError(t, json.Unmarshal([]byte(runAttributesCLI(t, viewer.URL, "values", "method", "--owner-type", "span", "--service", "checkout", "--json", "--limit", test.limit)), &limited))
		require.Len(t, limited.Values, test.count)
		assert.Equal(t, test.truncated, limited.Truncated)
		assert.Equal(t, uint64(5), limited.Values[0].Denominator, "limit must not change the denominator")
	}
	output := runAttributesCLI(t, viewer.URL, "values", "method", "--owner-type", "span", "--service", "checkout", "--limit", "1")
	for _, text := range []string{"value", "kind", "count", "percentage", `"GET"`, "40.00%", "more rows available"} {
		assert.Contains(t, output, text)
	}
	assert.NotContains(t, output, "█")
	assert.NotContains(t, output, "▇")
	assert.NotContains(t, output, "POST")
	assert.JSONEq(t, `{"key":"missing","values":[],"truncated":false}`, runAttributesCLI(t, viewer.URL, "values", "missing", "--owner-type", "span", "--json"))
}

func TestAttributeCommandsPreserveNestedAndSpecialValuesAndQuoteFilters(t *testing.T) {
	db, viewer := attributeTestViewer(t)
	key := "quote'\\; --\nkey $1::VARCHAR $10::VARCHAR"
	service := "checkout' OR true -- $2::VARCHAR"
	values := []string{
		`{"kind":"empty","value":null}`,
		`{"kind":"int64","value":"9223372036854775807"}`,
		`{"kind":"double","value":"0x8000000000000000"}`,
		`{"kind":"double","value":"0x7ff8000000000001"}`,
		`{"kind":"bytes","value":"AAEC"}`,
		`{"kind":"map","value":[{"key":"dup","value":{"kind":"string","value":"a"}},{"key":"dup","value":{"kind":"int64","value":"9007199254740993"}}]}`,
		`{"kind":"array","value":[{"kind":"bool","value":true},{"kind":"string","value":"\\u001b"}]}`,
	}
	for i, value := range values {
		id := fmt.Sprintf("00000000-0000-0000-0000-%012d", i+1)
		_, err := db.Exec("insert into spans (trace_id, span_id, start_time, service_name, attributes) values (?::uuid, ?, 8000000000000, ?, json_object(?, ?::json)::variant)", id, i+1, service, key, value)
		require.NoError(t, err)
	}
	var result attributeValuesResult
	require.NoError(t, json.Unmarshal([]byte(runAttributesCLI(t, viewer.URL, "values", key, "--owner-type", "span", "--service", service, "--json")), &result))
	require.Len(t, result.Values, len(values))
	actual := make([]any, 0, len(result.Values))
	for _, value := range result.Values {
		var decoded any
		require.NoError(t, json.Unmarshal(value.Value, &decoded))
		actual = append(actual, decoded)
		assert.Equal(t, uint64(len(values)), value.Denominator)
	}
	expected := make([]any, 0, len(values))
	for _, value := range values {
		var decoded any
		require.NoError(t, json.Unmarshal([]byte(value), &decoded))
		expected = append(expected, decoded)
	}
	assert.ElementsMatch(t, expected, actual)
	assert.JSONEq(t, `{"keys":[],"truncated":false}`, runAttributesCLI(t, viewer.URL, "keys", "--owner-type", "span", "--service", "absent", "--json"))
}

func TestAttributesOfflineHelpAndValidation(t *testing.T) {
	for _, tc := range []struct {
		args   []string
		golden string
	}{
		{[]string{"attributes"}, "help_attributes"},
		{[]string{"attributes", "--help"}, "help_attributes"},
		{[]string{"attributes", "keys", "--help"}, "help_attributes_keys"},
		{[]string{"attributes", "values", "--help"}, "help_attributes_values"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			out, _, err := execCLI(t, cliOptions{client: offlineHTTPClient(t), mergeErr: true}, tc.args...)
			require.NoError(t, err)
			assertGolden(t, tc.golden, out)
		})
	}
	for _, args := range [][]string{
		{"values"}, {"keys", "extra"}, {"keys", "--signal", ""}, {"values", "key", "--owner-type", ""},
		{"keys", "--signal", "logs", "--owner-type", "span"}, {"values", "key", "--owner-type", "unknown"},
		{"keys", "--signal", "unknown"}, {"keys", "--limit", "0"},
		{"keys", "--since", "1h", "--start", "2026-10-02T00:00:00Z", "--end", "2026-10-02T01:00:00Z"},
	} {
		_, _, err := execCLI(t, cliOptions{client: offlineHTTPClient(t)}, append([]string{"attributes"}, args...)...)
		require.Error(t, err)
	}
}

func TestAttributeSkillRecordLookup(t *testing.T) {
	db, _ := attributeTestViewer(t)
	for _, name := range []string{"trace_id_wire", "span_id_wire"} {
		macro, err := os.ReadFile("../../desktopexporter/internal/store/queries/ddl/macros/" + name + ".sql")
		require.NoError(t, err)
		_, err = db.Exec(string(macro))
		require.NoError(t, err)
	}
	_, err := db.Exec(`alter table spans add column name varchar default 'request';
insert into spans (trace_id, span_id, start_time, service_name, attributes) values
 ('00000000-0000-0000-0000-000000000001', 42, 1790928000000000000, 'checkout', {'http.request.method':'POST'}::variant),
 ('00000000-0000-0000-0000-000000000002', 42, 1790931600000000000, 'checkout', {'http.request.method':'POST'}::variant),
 ('00000000-0000-0000-0000-000000000003', 42, 1790931600000000000, 'checkout', {'http.request.method':'GET'}::variant),
 ('00000000-0000-0000-0000-000000000004', 42, 1790931600000000001, 'checkout', {'http.request.method':'POST'}::variant),
 ('00000000-0000-0000-0000-000000000005', 42, 1790931600000000000, 'other', {'http.request.method':'POST'}::variant),
 ('00000000-0000-0000-0000-000000000006', 42, 1790931600000000000, 'checkout', {'other.key':'POST'}::variant)`)
	require.NoError(t, err)
	guide, err := os.ReadFile("../../skills/otel-desktop-viewer/SKILL.md")
	require.NoError(t, err)
	_, section, ok := strings.Cut(strings.ReplaceAll(string(guide), "\r\n", "\n"), "### Record lookup by attribute value")
	require.True(t, ok)
	_, statement, ok := strings.Cut(section, "otel-desktop-viewer query \"\n")
	require.True(t, ok)
	statement, _, ok = strings.Cut(statement, "\"\n```")
	require.True(t, ok)
	rows, err := db.Query(statement)
	require.NoError(t, err)
	defer rows.Close()
	var traces []string
	for rows.Next() {
		var traceID, spanID, service, name string
		require.NoError(t, rows.Scan(&traceID, &spanID, &service, &name))
		assert.Equal(t, "000000000000002a", spanID)
		assert.Equal(t, "checkout", service)
		traces = append(traces, traceID)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"00000000000000000000000000000002", "00000000000000000000000000000001"}, traces)
}

func TestAttributesAllTimeAnchorLatestAndEmptyHint(t *testing.T) {
	t.Parallel()
	endpoint, te, _, _ := startAttributeIntegration(t)

	const histNs = uint64(1_577_836_800_000_000_000) // 2020-01-01T00:00:00Z
	traces := ptrace.NewTraces()
	rs := traces.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "checkout")
	for i, method := range []string{"GET", "POST"} {
		sp := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
		sp.SetTraceID(pcommon.TraceID{15: byte(i + 1)})
		sp.SetSpanID(pcommon.SpanID{7: byte(i + 1)})
		sp.SetStartTimestamp(pcommon.Timestamp(histNs))
		sp.SetEndTimestamp(pcommon.Timestamp(histNs + 1000))
		sp.Attributes().PutStr("http.method", method)
		sp.Attributes().PutStr("extra.key", "val")
	}
	require.NoError(t, te.ConsumeTraces(context.Background(), traces))

	laterNow := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)

	// 1. Default now-anchored keys and values return empty and emit stderr hint without tainting --json stdout.
	out, errOut, err := execCLI(t, cliOptions{now: fixedClock(laterNow)}, "attributes", "keys", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	assert.JSONEq(t, `{"keys":[],"truncated":false}`, out)
	assert.Equal(t, "Note: no records in the last 1h0m0s from now. Latest stored telemetry is 2020-01-01T00:00:00Z. Try --anchor latest or --all-time.\n", errOut)

	_, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, "attributes", "keys", "--signal", "traces", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	assert.Equal(t, "Note: no matching records in the last 1h0m0s from now. Latest stored trace telemetry is 2020-01-01T00:00:00Z. Try --anchor latest or --all-time.\n", errOut)

	// When --signal logs is specified and logs is empty while traces has old data, no false trace hint is emitted.
	_, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, "attributes", "keys", "--signal", "logs", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	assert.Empty(t, errOut)

	out, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, "attributes", "values", "http.method", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	assert.JSONEq(t, `{"key":"http.method","values":[],"truncated":false}`, out)
	assert.Equal(t, "Note: no matching records in the last 1h0m0s from now. Latest stored telemetry is 2020-01-01T00:00:00Z. Try --anchor latest or --all-time.\n", errOut)

	_, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, "attributes", "values", "http.method", "--signal", "traces", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	assert.Equal(t, "Note: no matching records in the last 1h0m0s from now. Latest stored trace telemetry is 2020-01-01T00:00:00Z. Try --anchor latest or --all-time.\n", errOut)

	// 2. --anchor latest returns historical keys and values.
	out, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, "attributes", "keys", "--endpoint", endpoint, "--anchor", "latest", "--json")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	var keysRes attributeKeysResult
	require.NoError(t, json.Unmarshal([]byte(out), &keysRes))
	assert.GreaterOrEqual(t, len(keysRes.Keys), 2)

	out, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, "attributes", "values", "http.method", "--endpoint", endpoint, "--anchor", "latest", "--json")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	var valsRes attributeValuesResult
	require.NoError(t, json.Unmarshal([]byte(out), &valsRes))
	assert.Len(t, valsRes.Values, 2)

	// 3. --all-time enforces --limit and emits stderr truncation note.
	out, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, "attributes", "keys", "--endpoint", endpoint, "--all-time", "--limit", "1", "--json")
	require.NoError(t, err)
	assert.Equal(t, "Note: truncated at --limit 1. Narrow with filters or raise --limit to see more.\n", errOut)
	require.NoError(t, json.Unmarshal([]byte(out), &keysRes))
	assert.True(t, keysRes.Truncated)
	assert.Len(t, keysRes.Keys, 1)

	out, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, "attributes", "values", "http.method", "--endpoint", endpoint, "--all-time", "--limit", "1", "--json")
	require.NoError(t, err)
	assert.Equal(t, "Note: truncated at --limit 1. Narrow with filters or raise --limit to see more.\n", errOut)
	require.NoError(t, json.Unmarshal([]byte(out), &valsRes))
	assert.True(t, valsRes.Truncated)
	assert.Len(t, valsRes.Values, 1)

	// 3b. Missing --service and out-of-range --start/--end emit hints on stderr while keeping --json pure.
	out, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, "attributes", "keys", "--endpoint", endpoint, "--anchor", "latest", "--service", "missing", "--json")
	require.NoError(t, err)
	assert.JSONEq(t, `{"keys":[],"truncated":false}`, out)
	assert.Equal(t, "Hint: service \"missing\" not found. Available services: checkout.\n", errOut)

	out, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, "attributes", "keys", "--endpoint", endpoint, "--start", "2026-01-01T00:00:00Z", "--end", "2026-01-01T01:00:00Z", "--json")
	require.NoError(t, err)
	assert.JSONEq(t, `{"keys":[],"truncated":false}`, out)
	assert.Equal(t, "Hint: no matching records in requested window. Stored telemetry spans 2020-01-01T00:00:00Z to 2020-01-01T00:00:00.000001Z. Try --all-time or adjust --start or --end.\n", errOut)

	// 4. Singular --signal aliases behave identically to plural forms.
	for _, tc := range []struct{ singular, plural string }{
		{singular: "trace", plural: "traces"},
		{singular: "span", plural: "traces"},
		{singular: "log", plural: "logs"},
		{singular: "metric", plural: "metrics"},
	} {
		outSingular, _, err := execCLI(t, cliOptions{now: fixedClock(laterNow)}, "attributes", "keys", "--signal", tc.singular, "--anchor", "latest", "--endpoint", endpoint, "--json")
		require.NoError(t, err, tc.singular)
		outPlural, _, err := execCLI(t, cliOptions{now: fixedClock(laterNow)}, "attributes", "keys", "--signal", tc.plural, "--anchor", "latest", "--endpoint", endpoint, "--json")
		require.NoError(t, err, tc.plural)
		assert.JSONEq(t, outPlural, outSingular, tc.singular)
	}

	// 5. Offline validation catches bad flags and invalid signal/owner-type before contacting viewer.
	client := offlineHTTPClient(t)
	for _, args := range [][]string{
		{"attributes", "keys", "--anchor", "bad"},
		{"attributes", "keys", "--all-time", "--since", "1h"},
		{"attributes", "keys", "--all-time", "--anchor", "latest"},
		{"attributes", "keys", "--anchor", "latest", "--start", "2026-10-02T08:00:00Z"},
		{"attributes", "keys", "--signal", "", "--anchor", "latest"},
		{"attributes", "keys", "--signal", "bad", "--anchor", "latest"},
		{"attributes", "values", "http.method", "--owner-type", "bad", "--anchor", "latest"},
	} {
		_, _, err := execCLI(t, cliOptions{client: client}, args...)
		require.Error(t, err, "%v", args)
	}
}
