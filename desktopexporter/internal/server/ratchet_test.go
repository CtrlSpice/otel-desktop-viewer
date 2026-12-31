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

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/apidoc"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/rpc"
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
					assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
				})
			}
		}
	}

	t.Run("evals import 403 returns JSON body", func(t *testing.T) {
		for _, target := range []string{"/api/evals/import", "//api//evals//import"} {
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8000"+target, strings.NewReader(`{}`))
			req.Host = "127.0.0.1:8000"
			req.Header.Set("Origin", "https://evil.example")
			w := httptest.NewRecorder()
			s.server.Handler.ServeHTTP(w, req)
			require.Equal(t, http.StatusForbidden, w.Code, target)
			assert.Equal(t, "no-store", w.Header().Get("Cache-Control"), target)
			assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"), target)
			assert.Contains(t, w.Header().Get("Content-Type"), "application/json", target)
			var body map[string]string
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body), target)
			assert.Equal(t, "Cross-origin request blocked", body["message"], target)
		}
	})

	for _, route := range []string{"/rpc", "/api/import-target/traces"} {
		t.Run(route+" 403 returns text/plain", func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8000"+route, strings.NewReader(`{}`))
			req.Host = "127.0.0.1:8000"
			req.Header.Set("Origin", "https://evil.example")
			w := httptest.NewRecorder()
			s.server.Handler.ServeHTTP(w, req)
			require.Equal(t, http.StatusForbidden, w.Code)
			assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
			assert.Contains(t, w.Header().Get("Content-Type"), "text/plain")
		})
	}

	t.Run("all routes check Host before CORS and Origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "http://evil.example:8000/mcp", strings.NewReader(`{}`))
		req.Host = "evil.example:8000"
		req.Header.Set("Origin", "https://evil.example")
		w := httptest.NewRecorder()
		s.server.Handler.ServeHTTP(w, req)
		require.Equal(t, http.StatusForbidden, w.Code)
		assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
		assert.Contains(t, w.Body.String(), "disallowed Host header")
		assert.Contains(t, w.Body.String(), "--allowed-host")

		for _, target := range []string{"/api/evals/import", "//api//evals//import"} {
			evalReq := httptest.NewRequest(http.MethodPost, "http://evil.example:8000"+target, strings.NewReader(`{}`))
			evalReq.Host = "evil.example:8000"
			evalReq.Header.Set("Origin", "http://evil.example:8000")
			evalW := httptest.NewRecorder()
			s.server.Handler.ServeHTTP(evalW, evalReq)
			require.Equal(t, http.StatusForbidden, evalW.Code, target)
			assert.Equal(t, "no-store", evalW.Header().Get("Cache-Control"), target)
			assert.Equal(t, "nosniff", evalW.Header().Get("X-Content-Type-Options"), target)
			assert.Contains(t, evalW.Header().Get("Content-Type"), "application/json", target)
			var evalBody map[string]string
			require.NoError(t, json.Unmarshal(evalW.Body.Bytes(), &evalBody), target)
			assert.Equal(t, "Disallowed Host header", evalBody["message"], target)
		}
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

func TestRegistryDrivesOpenRPCAndArrow(t *testing.T) {
	reg := rpc.DefaultRegistry()
	ops := reg.Operations()
	rpcOps := reg.RPCOperations()

	// 1. Validate registry operation invariants and uniqueness.
	seen := make(map[string]bool, len(ops))
	var expectedArrow []string
	var expectedRPCNames []string
	for _, op := range ops {
		require.NotEmpty(t, op.Name)
		assert.False(t, seen[op.Name], "duplicate operation %q", op.Name)
		seen[op.Name] = true
		assert.True(t, op.HasRPC() || op.HasArrow(), "operation %q has neither RPC nor Arrow handler", op.Name)
		assert.True(t, op.ParamStructure == rpc.ParamStructureEither || op.ParamStructure == rpc.ParamStructureByPosition, "invalid ParamStructure for %q", op.Name)
		assert.GreaterOrEqual(t, op.RequiredParams, 0, op.Name)
		assert.LessOrEqual(t, op.RequiredParams, len(op.Params), op.Name)
		if op.ParamStructure == rpc.ParamStructureByPosition {
			assert.False(t, op.SupportsNamedParams(), "%q must not support named params", op.Name)
			_, ok := reg.NamedParamNames(op.Name)
			assert.False(t, ok, "%q must not return named params", op.Name)
		}
		if op.HasArrow() {
			expectedArrow = append(expectedArrow, op.Name)
		}
		if op.HasRPC() {
			expectedRPCNames = append(expectedRPCNames, op.Name)
		}
	}

	// 2. 1:1 bijective ordered match between RPCOperations and OpenRPCDocument methods.
	openRPC := apidoc.OpenRPCDocument()
	docMethods, ok := openRPC["methods"].([]apidoc.RPCMethodDescription)
	require.True(t, ok)
	require.Len(t, docMethods, len(rpcOps))
	for i, op := range rpcOps {
		method := docMethods[i]
		assert.Equal(t, op.Name, method.Name)
		assert.Equal(t, op.Summary, method.Summary, op.Name)
		assert.Equal(t, op.Description, method.Description, op.Name)
		assert.Equal(t, string(op.ParamStructure), method.ParamStructure, op.Name)
		var paramNames []string
		reqCount := 0
		for _, p := range method.Params {
			paramNames = append(paramNames, p.Name)
			if p.Required {
				reqCount++
			}
		}
		assert.Equal(t, op.Params, paramNames, op.Name)
		assert.Equal(t, op.RequiredParams, reqCount, op.Name)
	}

	// 3. rpc.Methods() matches RPCOperations() and excludes Arrow-only operations.
	methods := rpc.Methods()
	assert.Equal(t, expectedRPCNames, methods)
	assert.NotContains(t, methods, "getTraceColumnPreviews")
	assert.NotContains(t, methods, "getSpanLogs")

	// 4. ArrowMethods() matches reg.ArrowMethods(), OpenAPI enum, and all HasArrow() ops.
	regArrow := reg.ArrowMethods()
	pkgArrow := rpc.ArrowMethods()
	assert.Equal(t, regArrow, pkgArrow)
	assert.ElementsMatch(t, expectedArrow, regArrow)
	assert.Contains(t, regArrow, "getTraceColumnPreviews")
	assert.Contains(t, regArrow, "getSpanLogs")

	openAPI := apidoc.OpenAPIDocument()
	arrowPath := openAPI["paths"].(map[string]any)["/api/data/{method}"].(map[string]any)["post"].(map[string]any)
	enumValues := arrowPath["parameters"].([]any)[0].(map[string]any)["schema"].(map[string]any)["enum"].([]string)
	assert.Equal(t, regArrow, enumValues)

	// 5. Defensive immutability of returned slices.
	if len(methods) > 0 {
		orig := methods[0]
		methods[0] = "MUTATED"
		assert.Equal(t, orig, rpc.Methods()[0])
	}
	if len(pkgArrow) > 0 {
		orig := pkgArrow[0]
		pkgArrow[0] = "MUTATED"
		assert.Equal(t, orig, rpc.ArrowMethods()[0])
	}
	if op, ok := reg.Lookup("getMetricView"); ok && len(op.Params) > 0 {
		orig := op.Params[0]
		op.Params[0] = "MUTATED"
		opAgain, ok := reg.Lookup("getMetricView")
		require.True(t, ok)
		assert.Equal(t, orig, opAgain.Params[0])
	}
	if named, ok := reg.NamedParamNames("getMetricView"); ok && len(named) > 0 {
		orig := named[0]
		named[0] = "MUTATED"
		namedAgain, ok := reg.NamedParamNames("getMetricView")
		require.True(t, ok)
		assert.Equal(t, orig, namedAgain[0])
	}
}
