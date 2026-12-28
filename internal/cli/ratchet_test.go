package cli

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNoRawJSONUnmarshalInCLI(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		jsonAliases := make(map[string]bool)
		for _, imp := range file.Imports {
			importPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil || importPath != "encoding/json" {
				continue
			}
			if imp.Name == nil {
				jsonAliases["json"] = true
				continue
			}
			switch imp.Name.Name {
			case ".":
				t.Errorf("forbidden dot-import of encoding/json in %s", path)
			case "_":
			default:
				jsonAliases[imp.Name.Name] = true
			}
		}
		if len(jsonAliases) == 0 {
			return nil
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if !ok || !jsonAliases[ident.Name] {
				return true
			}
			if sel.Sel.Name == "Unmarshal" || sel.Sel.Name == "NewDecoder" {
				t.Errorf("forbidden encoding/json.%s in %s (use viewerquery exact JSON helpers)", sel.Sel.Name, path)
			}
			return true
		})
		return nil
	})
	require.NoError(t, err)
}

func TestCLIExactJSONPreserves64BitIntegers(t *testing.T) {
	const exactInt = int64(9_007_199_254_740_993)

	t.Run("decodeExactJSON preserves precision above 2^53", func(t *testing.T) {
		var payload map[string]any
		require.NoError(t, decodeExactJSON(json.RawMessage(`{"count":9007199254740993}`), &payload))
		number, ok := payload["count"].(json.Number)
		require.True(t, ok, "expected json.Number, got %T", payload["count"])
		assert.Equal(t, json.Number("9007199254740993"), number)
		parsed, err := number.Int64()
		require.NoError(t, err)
		assert.Equal(t, exactInt, parsed)
	})

	t.Run("DecodeExactJSONReader preserves precision and rejects trailing tokens", func(t *testing.T) {
		var payload map[string]any
		require.NoError(t, viewerquery.DecodeExactJSONReader(strings.NewReader(`{"count":9007199254740993}`), &payload))
		assert.Equal(t, json.Number("9007199254740993"), payload["count"])

		var extra map[string]any
		err := viewerquery.DecodeExactJSONReader(strings.NewReader(`{"count":9007199254740993} {}`), &extra)
		require.ErrorContains(t, err, "additional JSON value")
	})

	t.Run("decodeTelemetryRows preserves precision above 2^53", func(t *testing.T) {
		rows, err := decodeTelemetryRows(
			[]json.RawMessage{json.RawMessage(`{"count":9007199254740993}`)},
			[]string{"count"},
		)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		assert.Equal(t, json.Number("9007199254740993"), rows[0][0])
	})

	t.Run("importResponseIssue validates rejected counts without float64 rounding", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			body    string
			want    string
			wantErr bool
		}{
			{
				name: "max safe integer unquoted",
				body: `{"partialSuccess":{"rejectedSpans":9007199254740991}}`,
				want: "The receiver rejected 9007199254740991 records",
			},
			{
				name: "exact 64-bit integer quoted",
				body: `{"partialSuccess":{"rejectedSpans":"9007199254740993"}}`,
				want: "The receiver rejected 9007199254740993 records",
			},
			{
				name:    "above max safe integer unquoted rejected",
				body:    `{"partialSuccess":{"rejectedSpans":9007199254740993}}`,
				wantErr: true,
			},
			{
				name:    "fractional near max safe integer rejected without float64 rounding",
				body:    `{"partialSuccess":{"rejectedSpans":9007199254740991.4}}`,
				wantErr: true,
			},
			{
				name:    "trailing JSON value rejected",
				body:    `{} {}`,
				wantErr: true,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				resp := &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(tc.body)),
				}
				issue, err := importResponseIssue(resp)
				if tc.wantErr {
					require.Error(t, err)
					return
				}
				require.NoError(t, err)
				assert.Equal(t, tc.want, issue)
			})
		}
	})

	t.Run("fetchImportHTTPPort rejects trailing JSON", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"otlpHttpPort":4318} {}`)
		}))
		defer server.Close()

		_, err := fetchImportHTTPPort(context.Background(), server.Client(), server.URL)
		require.ErrorContains(t, err, "invalid OTLP HTTP port")
	})
}
