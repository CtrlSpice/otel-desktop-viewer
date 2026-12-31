package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/apidoc"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/rpc"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/storetest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestOpenAPIDiscoveryAndAgentWorkflow(t *testing.T) {
	str, _ := storetest.New(t)
	s, err := NewServer("localhost:0", 0, str, zap.NewNop(), nil)
	require.NoError(t, err)
	request := func(method, path string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://localhost:8000"+path, bytes.NewReader(body))
		for key, value := range headers {
			r.Header.Set(key, value)
		}
		w := httptest.NewRecorder()
		s.server.Handler.ServeHTTP(w, r)
		return w
	}
	w := request("GET", "/openapi.json", nil, nil)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "application/json", w.Header().Get("Content-Type"))
	require.Empty(t, w.Header().Get("Location"))
	etag := w.Header().Get("ETag")
	require.NotEmpty(t, etag)
	var doc struct {
		OpenAPI string `json:"openapi"`
		Paths   map[string]struct {
			Post struct {
				Tags        []string `json:"tags"`
				RequestBody struct {
					Content map[string]struct{ Example json.RawMessage }
				} `json:"requestBody"`
				Responses map[string]struct{ Content map[string]json.RawMessage } `json:"responses"`
			} `json:"post"`
		} `json:"paths"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &doc))
	require.Equal(t, "3.1.0", doc.OpenAPI)
	for _, path := range []string{
		"/openapi.json", "/openrpc.json", "/openrpc/index.json", "/llms.txt", "/rpc", "/mcp",
		"/api/import-config", "/api/databases", "/api/databases/active", "/api/settings", "/api/data/{method}", "/export/{signal}/{id}",
	} {
		require.Contains(t, doc.Paths, path)
	}
	require.NotContains(t, doc.Paths, "/api/features")
	require.Contains(t, doc.Paths, "/api/evals/import")
	require.NotContains(t, doc.Paths, "/api/evals/runs")
	require.NotContains(t, doc.Paths, "/api/evals/runs/{id}")
	for _, path := range []string{"/api/evals/runs", "/api/evals/runs/example"} {
		missing := request("GET", path, nil, nil)
		require.Equal(t, http.StatusNotFound, missing.Code, path)
	}
	var rawDoc map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &rawDoc))
	dbGetResponses := rawDoc["paths"].(map[string]any)["/api/databases"].(map[string]any)["get"].(map[string]any)["responses"].(map[string]any)
	require.Contains(t, dbGetResponses, "408")
	dbPostResponses := rawDoc["paths"].(map[string]any)["/api/databases"].(map[string]any)["post"].(map[string]any)["responses"].(map[string]any)
	require.Contains(t, dbPostResponses, "408")
	dbPutResponses := rawDoc["paths"].(map[string]any)["/api/databases/active"].(map[string]any)["put"].(map[string]any)["responses"].(map[string]any)
	require.Contains(t, dbPutResponses, "408")
	dbGetSchema := dbGetResponses["200"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	require.NotContains(t, dbGetSchema["properties"], "directory", "DatabaseList schema must not expose local filesystem paths")
	settingsGetSchema := rawDoc["paths"].(map[string]any)["/api/settings"].(map[string]any)["get"].(map[string]any)["responses"].(map[string]any)["200"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	require.NotContains(t, settingsGetSchema["properties"], "path", "Settings snapshot schema must not expose local filesystem paths")
	require.NotContains(t, settingsGetSchema["properties"], "filePath", "Settings snapshot schema must not expose local filesystem paths")
	effectiveProps := settingsGetSchema["properties"].(map[string]any)["effective"].(map[string]any)["properties"].(map[string]any)
	require.Contains(t, effectiveProps, "dbMaxMemory")
	savedProps := settingsGetSchema["properties"].(map[string]any)["saved"].(map[string]any)["properties"].(map[string]any)
	require.Contains(t, savedProps, "dbMaxMemory")
	sourcesProps := settingsGetSchema["properties"].(map[string]any)["sources"].(map[string]any)["properties"].(map[string]any)
	require.Contains(t, sourcesProps, "dbMaxMemory")
	require.Contains(t, doc.Paths["/api/data/{method}"].Post.Responses["200"].Content, rpc.ArrowStreamContentType)
	require.Equal(t, []string{"Viewer UI"}, doc.Paths["/api/data/{method}"].Post.Tags)
	require.Equal(t, []string{"JSON-RPC"}, doc.Paths["/rpc"].Post.Tags)
	for _, path := range []string{"/openapi.json", "/openrpc.json"} {
		head := request("HEAD", path, nil, nil)
		require.Equal(t, http.StatusOK, head.Code)
		require.Empty(t, head.Body.Bytes())
	}
	conditional := request("GET", "/openapi.json", nil, map[string]string{"If-None-Match": etag})
	require.Equal(t, http.StatusNotModified, conditional.Code)
	require.Empty(t, conditional.Body.Bytes())
	index := request("GET", "/", nil, nil)
	for _, path := range []string{"/openapi.json", "/openrpc.json", "/llms.txt"} {
		require.Contains(t, index.Header().Get("Link"), path)
		require.Contains(t, index.Body.String(), `href="`+path+`"`)
	}
	// Execute the documented agent entry point, not an Arrow/browser request.
	example := doc.Paths["/rpc"].Post.RequestBody.Content["application/json"].Example
	require.NotEmpty(t, example)
	reply := request("POST", "/rpc", example, map[string]string{"Content-Type": "application/json"})
	require.Equal(t, http.StatusOK, reply.Code)
	require.Equal(t, "application/json", reply.Header().Get("Content-Type"))
	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	require.NoError(t, json.Unmarshal(reply.Body.Bytes(), &envelope))
	require.Empty(t, envelope.Error)
	require.JSONEq(t, `[]`, string(envelope.Result))
}

func TestOpenAPIBundleAndIndividualOperations(t *testing.T) {
	mux := http.NewServeMux()
	require.NoError(t, apidoc.RegisterOpenAPI(mux))
	read := func(path string) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 200, w.Code, path)
		var doc map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &doc))
		return doc
	}
	bundle := read("/openapi.json")
	// A saved spec must describe the HTTP contract without fetching other documents.
	wire, err := json.Marshal(bundle)
	require.NoError(t, err)
	require.NotContains(t, string(wire), `"$ref":"/openapi/`)
	for path, value := range bundle["paths"].(map[string]any) {
		item := value.(map[string]any)
		for verb, entry := range item {
			if verb == "parameters" {
				continue
			}
			op := entry.(map[string]any)
			id := op["operationId"].(string)
			t.Run(id, func(t *testing.T) {
				require.NotEmpty(t, op["responses"], "%s %s", verb, path)
				require.Contains(t, op["responses"], "403", "%s %s must document 403 Host guard response", verb, path)
				want := map[string]any{verb: op}
				if shared, ok := item["parameters"]; ok {
					want["parameters"] = shared
				}
				single := read("/openapi/" + id + ".json")
				for _, key := range []string{"openapi", "info", "servers"} {
					require.Equal(t, bundle[key], single[key])
				}
				require.Equal(t, map[string]any{path: want}, single["paths"])
			})
		}
	}

	rpcResponses := bundle["paths"].(map[string]any)["/rpc"].(map[string]any)["post"].(map[string]any)["responses"].(map[string]any)
	require.Contains(t, rpcResponses, "403")
	assert.Contains(t, rpcResponses["403"].(map[string]any)["content"], "text/plain")

	dataParam := bundle["paths"].(map[string]any)["/api/data/{method}"].(map[string]any)["post"].(map[string]any)["parameters"].([]any)[0].(map[string]any)
	rawEnum := dataParam["schema"].(map[string]any)["enum"].([]any)
	gotMethods := make([]string, len(rawEnum))
	for i, v := range rawEnum {
		gotMethods[i] = v.(string)
	}
	require.Equal(t, rpc.ArrowMethods(), gotMethods)
	require.NotContains(t, gotMethods, "getCrossServiceMetricAggregate")
	require.NotContains(t, gotMethods, "aggregateLogs")

	mcpItem := bundle["paths"].(map[string]any)["/mcp"].(map[string]any)
	hasHeaderParam := func(op map[string]any, name string) bool {
		params, _ := op["parameters"].([]any)
		for _, p := range params {
			pm, _ := p.(map[string]any)
			if pm["in"] == "header" && pm["name"] == name {
				return true
			}
		}
		return false
	}
	mcpPost := mcpItem["post"].(map[string]any)
	mcpPostResp := mcpPost["responses"].(map[string]any)
	for _, code := range []string{"200", "202", "400", "403", "404", "405", "413", "415"} {
		require.Contains(t, mcpPostResp, code, "POST /mcp missing status %s", code)
	}
	assert.Contains(t, mcpPostResp["200"].(map[string]any)["headers"].(map[string]any), "Mcp-Session-Id")
	assert.True(t, hasHeaderParam(mcpPost, "Mcp-Session-Id"))
	assert.True(t, hasHeaderParam(mcpPost, "MCP-Protocol-Version"))

	mcpGet := mcpItem["get"].(map[string]any)
	mcpGetResp := mcpGet["responses"].(map[string]any)
	for _, code := range []string{"200", "400", "403", "404", "405"} {
		require.Contains(t, mcpGetResp, code, "GET /mcp missing status %s", code)
	}
	assert.True(t, hasHeaderParam(mcpGet, "Mcp-Session-Id"))
	assert.True(t, hasHeaderParam(mcpGet, "MCP-Protocol-Version"))

	mcpDelete := mcpItem["delete"].(map[string]any)
	mcpDeleteResp := mcpDelete["responses"].(map[string]any)
	for _, code := range []string{"204", "400", "403", "404", "405"} {
		require.Contains(t, mcpDeleteResp, code, "DELETE /mcp missing status %s", code)
	}
	assert.True(t, hasHeaderParam(mcpDelete, "Mcp-Session-Id"))
	assert.True(t, hasHeaderParam(mcpDelete, "MCP-Protocol-Version"))

	openRPC := apidoc.OpenRPCDocument()
	var whereDesc string
	for _, m := range openRPC["methods"].([]apidoc.RPCMethodDescription) {
		if m.Name != "getCrossServiceMetricAggregate" {
			continue
		}
		for _, p := range m.Params {
			if p.Name == "where" {
				whereDesc = p.Description
			}
		}
	}
	assert.Contains(t, whereDesc, "datapoint.")
	assert.Contains(t, whereDesc, "resource.")
	assert.Contains(t, whereDesc, "scope.")
}
