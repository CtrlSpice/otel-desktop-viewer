package server

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/storetest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestNoRawJSONUnmarshalInServer(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if filepath.ToSlash(filepath.Clean(path)) == "rpc/wire.go" {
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
				t.Errorf("forbidden encoding/json.%s in %s (use rpc/wire.go helpers)", sel.Sel.Name, path)
			}
			return true
		})
		return nil
	})
	require.NoError(t, err)
}

func TestNoInitFunctionsInServer(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || filepath.Ext(path) != ".go" {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Name.Name != "init" {
				continue
			}
			t.Errorf("forbidden init() function in %s", path)
		}
		return nil
	})
	require.NoError(t, err)
}

func TestAllMutatingRoutesEnforceOrigin(t *testing.T) {
	str, _ := storetest.New(t)
	s, err := NewServer("127.0.0.1:0", 0, str, zap.NewNop(), nil)
	require.NoError(t, err)

	routes := []string{
		"/rpc",
		"/mcp",
		"/api/data/getTraceView",
		"/api/databases",
		"/api/databases/active",
		"/api/settings",
		"/api/evals/import",
		"/api/import-target/traces",
	}
	methods := []string{http.MethodPost, http.MethodPut, http.MethodDelete}
	guardCases := []struct {
		name    string
		headers map[string]string
	}{
		{name: "evil-origin", headers: map[string]string{"Origin": "https://evil.example"}},
		{name: "cross-site", headers: map[string]string{"Sec-Fetch-Site": "cross-site"}},
	}

	for _, route := range routes {
		for _, method := range methods {
			for _, tc := range guardCases {
				t.Run(method+"_"+route+"_"+tc.name, func(t *testing.T) {
					req := httptest.NewRequest(method, "http://127.0.0.1:8000"+route, strings.NewReader(`{}`))
					req.Host = "127.0.0.1:8000"
					req.Header.Set("Content-Type", "application/json")
					for k, v := range tc.headers {
						req.Header.Set(k, v)
					}
					w := httptest.NewRecorder()
					s.server.Handler.ServeHTTP(w, req)
					assert.Equal(t, http.StatusForbidden, w.Code)
					assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
				})
			}
		}
	}

	t.Run("evals import 403 returns JSON body", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8000/api/evals/import", strings.NewReader(`{}`))
		req.Host = "127.0.0.1:8000"
		req.Header.Set("Origin", "https://evil.example")
		w := httptest.NewRecorder()
		s.server.Handler.ServeHTTP(w, req)
		require.Equal(t, http.StatusForbidden, w.Code)
		assert.Contains(t, w.Header().Get("Content-Type"), "application/json")
		var body map[string]string
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		assert.Equal(t, "Cross-origin request blocked", body["message"])
	})

	for _, route := range []string{"/rpc", "/api/import-target/traces"} {
		t.Run(route+" 403 returns text/plain", func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8000"+route, strings.NewReader(`{}`))
			req.Host = "127.0.0.1:8000"
			req.Header.Set("Origin", "https://evil.example")
			w := httptest.NewRecorder()
			s.server.Handler.ServeHTTP(w, req)
			require.Equal(t, http.StatusForbidden, w.Code)
			assert.Contains(t, w.Header().Get("Content-Type"), "text/plain")
		})
	}

	t.Run("mcp checks Host before Origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "http://evil.example:8000/mcp", strings.NewReader(`{}`))
		req.Host = "evil.example:8000"
		req.Header.Set("Origin", "https://evil.example")
		w := httptest.NewRecorder()
		s.server.Handler.ServeHTTP(w, req)
		require.Equal(t, http.StatusForbidden, w.Code)
		assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		assert.Contains(t, w.Body.String(), "disallowed Host header for MCP request")
	})

	t.Run("evals SPA routes fall back to index and api routes 404", func(t *testing.T) {
		for _, path := range []string{"/evals", "/evals/runs/abc"} {
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8000"+path, nil)
			req.Host = "127.0.0.1:8000"
			w := httptest.NewRecorder()
			s.server.Handler.ServeHTTP(w, req)
			assert.Equal(t, http.StatusOK, w.Code, path)
			assert.Contains(t, w.Header().Get("Content-Type"), "text/html", path)
			assert.Contains(t, strings.ToLower(w.Body.String()), "<!doctype html", path)
		}

		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8000/api/evals/runs", nil)
		req.Host = "127.0.0.1:8000"
		w := httptest.NewRecorder()
		s.server.Handler.ServeHTTP(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})
}
