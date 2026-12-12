//go:build !evals

package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/apidoc"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type unreadEvalBody struct{ t *testing.T }

func (b unreadEvalBody) Read([]byte) (int, error) {
	b.t.Error("public build read an Evals request body")
	return 0, io.EOF
}

func TestPublicBuildHasNoEvalsRoutes(t *testing.T) {
	s, err := NewServer("localhost:0", 0, nil, zap.NewNop(), nil)
	require.NoError(t, err)
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete, http.MethodHead} {
		for _, path := range []string{
			"/evals", "/evals/example",
			"/api/evals", "/api/evals/import", "/api/evals/ingest",
			"/api/evals/runs", "/api/evals/runs/example",
			"/api/evals/experiments", "/api/evals/experiments/example/rows",
		} {
			response := httptest.NewRecorder()
			s.server.Handler.ServeHTTP(response, httptest.NewRequest(method, path, unreadEvalBody{t}))
			require.Equal(t, http.StatusNotFound, response.Code, "%s %s", method, path)
		}
	}
	response := httptest.NewRecorder()
	s.server.Handler.ServeHTTP(response, httptest.NewRequest("GET", "/api/features", nil))
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"evals":{"enabled":false,"label":"Experimental and unsupported"}}`, response.Body.String())

	// Overview RPC & Arrow endpoints must be absent and disabled in EVALS=0 builds.
	openAPI := apidoc.OpenAPIDocument()
	dataMethodParam := openAPI["paths"].(map[string]any)["/api/data/{method}"].(map[string]any)["post"].(map[string]any)["parameters"].([]any)[0].(map[string]any)
	enumMethods := dataMethodParam["schema"].(map[string]any)["enum"].([]string)
	for _, method := range []string{
		"getEvalDatasetOverview",
		"getEvalDatasetCaseOutcomes",
		"getEvalStepErrorFacets",
		"addEvalTag",
		"removeEvalTag",
		"setEvalNote",
		"listEvalTags",
	} {
		require.NotContains(t, enumMethods, method)
		arrowResp := httptest.NewRecorder()
		s.server.Handler.ServeHTTP(arrowResp, httptest.NewRequest(http.MethodPost, "/api/data/"+method, bytes.NewBufferString(`{}`)))
		require.Equal(t, http.StatusNotFound, arrowResp.Code, method)

		rpcResp := httptest.NewRecorder()
		s.server.Handler.ServeHTTP(rpcResp, httptest.NewRequest(http.MethodPost, "/rpc", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":{}}`)))
		require.Equal(t, http.StatusOK, rpcResp.Code, method)
		var env struct {
			Error *struct {
				Code int64 `json:"code"`
			} `json:"error"`
		}
		require.NoError(t, json.Unmarshal(rpcResp.Body.Bytes(), &env))
		require.NotNil(t, env.Error)
		require.Equal(t, int64(-32601), env.Error.Code)
	}
}
