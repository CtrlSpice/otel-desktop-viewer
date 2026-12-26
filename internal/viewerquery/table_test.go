package viewerquery

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeQueryResultAndExactJSON(t *testing.T) {
	raw := json.RawMessage(`{"columns":[{"name":"id","type":"UBIGINT"}],"rows":[[1790935200000000000]],"truncated":false}`)
	res, err := DecodeQueryResult(raw)
	require.NoError(t, err)
	require.Len(t, res.Columns, 1)
	assert.Equal(t, json.Number("1790935200000000000"), res.Rows[0][0])
	assert.False(t, res.Truncated)

	var num map[string]any
	require.NoError(t, DecodeExactJSON(json.RawMessage(`{"n":1790935200000000000}`), &num))
	assert.Equal(t, json.Number("1790935200000000000"), num["n"])

	var streamed map[string]any
	require.NoError(t, DecodeExactJSONReader(strings.NewReader("{\"n\":9007199254740993} \n\t\r"), &streamed))
	assert.Equal(t, json.Number("9007199254740993"), streamed["n"])

	for _, tc := range []struct {
		name    string
		input   string
		wantErr string
	}{
		{name: "empty", input: "", wantErr: io.EOF.Error()},
		{name: "second object", input: `{"n":1} {"n":2}`, wantErr: "additional JSON value"},
		{name: "second primitive", input: `{"n":1} 2`, wantErr: "additional JSON value"},
		{name: "trailing null", input: `{"n":1} null`, wantErr: "additional JSON value"},
		{name: "malformed trailing word", input: `{"n":1} trailing`, wantErr: "trailing data"},
		{name: "trailing comma", input: `{"n":1},`, wantErr: "trailing data"},
		{name: "trailing bracket", input: `{"n":1}]`, wantErr: "trailing data"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out any
			err := DecodeExactJSONReader(strings.NewReader(tc.input), &out)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)

			var outBytes any
			err = DecodeExactJSON(json.RawMessage(tc.input), &outBytes)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestFormatTableAndTruncate(t *testing.T) {
	assert.Equal(t, "éa...[truncated]", TruncateUTF8Bytes("éabc", 3))
	assert.Equal(t, "...[truncated]", TruncateUTF8Bytes("éabc", 1))
	assert.Equal(t, `a\nb\tc\u001b`, EscapeQueryDisplay("a\nb\tc\x1b"))

	empty := FormatTable(QueryResult{}, TableOptions{EmptyColumnsText: "(0 rows)"})
	assert.Equal(t, "(0 rows)", empty)

	res := QueryResult{
		Columns:   []QueryColumn{{Name: "k"}, {Name: "v"}},
		Rows:      [][]any{{"a", json.Number("42")}, {"b", nil}},
		Truncated: true,
	}
	out := FormatTable(res, TableOptions{
		TruncatedFooter:     func(shown int) string { return "more\n" },
		TrimTrailingNewline: true,
	})
	assert.Contains(t, out, "42")
	assert.Contains(t, out, "NULL")
	assert.True(t, len(out) > 0 && out[len(out)-1] != '\n')
}

func TestSQLHintClassifiers(t *testing.T) {
	assert.Equal(t, "Binder Error: bad", DuckDBDiagnosticHeader("Binder Error: bad\nLINE 1: select 1"))
	assert.True(t, IsVariantJSONOrMapError("Invalid Input Error: Malformed JSON at byte 1"))
	assert.True(t, HasMultipleSQLStatements("select 1; select 2"))
	assert.False(t, HasMultipleSQLStatements("select 'a;b'"))
	assert.True(t, IsTimestampMismatchError("select * from spans where start_time > '2026-10-01'", "Conversion Error: Could not convert string '2026-10-01' to UINT64"))
	assert.True(t, MentionsTimestampColumn("SELECT observed_timestamp FROM logs"))
	assert.True(t, ContainsTimestampLiteral("Could not convert string '2026-10-02T08:00:00Z' to UINT64"))
}
