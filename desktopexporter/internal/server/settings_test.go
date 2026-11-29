package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/rpc"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestSettingsEndpoints(t *testing.T) {
	settingsPath := settings.FilePath(t.TempDir())
	running := settings.Defaults()
	mgr := settings.NewManager(settingsPath, running, settings.DefaultSources(), settings.FileValues{})

	s, err := NewServer("127.0.0.1:0", 0, nil, zap.NewNop(), nil, WithSettingsManager(mgr))
	require.NoError(t, err)

	doReq := func(method, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/settings", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.server.Handler.ServeHTTP(w, req)
		return w
	}

	w := doReq(http.MethodGet, "")
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))

	var obj map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &obj))
	assert.NotContains(t, obj, "path")
	assert.NotContains(t, obj, "filePath")
	assert.Equal(t, false, obj["restartRequired"])

	// Update settings, verify persisted state and restartRequired fields.
	w = doReq(http.MethodPut, `{"host":"127.0.0.1","browserPort":8090,"openBrowser":false,"dbMaxSize":"512MB"}`)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))

	var snap settings.Snapshot
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &snap))
	assert.Equal(t, running, snap.Effective)
	assert.True(t, snap.RestartRequired)
	assert.Equal(t, []string{"host", "browserPort", "openBrowser", "dbMaxSize"}, snap.RestartRequiredFields)

	// Re-reading via GET reflects saved settings on disk.
	w = doReq(http.MethodGet, "")
	require.Equal(t, http.StatusOK, w.Code)
	var getSnap settings.Snapshot
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &getSnap))
	assert.Equal(t, snap, getSnap)

	// Passing null or omitting fields resets them back to defaults and clears restartRequired.
	w = doReq(http.MethodPut, `{"host":null}`)
	require.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &snap))
	assert.False(t, snap.RestartRequired)
	assert.Empty(t, snap.RestartRequiredFields)
}

func TestSettingsEndpointErrors(t *testing.T) {
	// Without a settings manager, both GET and PUT return 503.
	unconfigured, err := NewServer("127.0.0.1:0", 0, nil, zap.NewNop(), nil)
	require.NoError(t, err)

	for _, method := range []string{http.MethodGet, http.MethodPut} {
		req := httptest.NewRequest(method, "/api/settings", strings.NewReader(`{}`))
		w := httptest.NewRecorder()
		unconfigured.server.Handler.ServeHTTP(w, req)
		require.Equal(t, http.StatusServiceUnavailable, w.Code, method)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	}

	settingsPath := settings.FilePath(t.TempDir())
	mgr := settings.NewManager(settingsPath, settings.Defaults(), settings.DefaultSources(), settings.FileValues{})
	srv, err := NewServer("127.0.0.1:0", 0, nil, zap.NewNop(), nil, WithSettingsManager(mgr))
	require.NoError(t, err)

	doPut := func(body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, "/api/settings", bytes.NewReader(body))
		w := httptest.NewRecorder()
		srv.server.Handler.ServeHTTP(w, req)
		return w
	}

	for _, bad := range []string{
		`null`,
		`[]`,
		`{`,
		`{} 1`,
		`{"unknown":true}`,
		`{"httpPort":0}`,
		`{"httpPort":4317}`,
		`{"dbMaxSize":"lots"}`,
		`{"host":"bad host"}`,
	} {
		assert.Equal(t, http.StatusBadRequest, doPut([]byte(bad)).Code, bad)
	}

	assert.Equal(t, http.StatusBadRequest, doPut([]byte{0xff, 0xfe}).Code)

	oversized := append([]byte(`{"host":"`), bytes.Repeat([]byte("a"), rpc.MaxRequestBodyBytes+16)...)
	oversized = append(oversized, []byte(`"}`)...)
	assert.Equal(t, http.StatusRequestEntityTooLarge, doPut(oversized).Code)

	// Cancelled requests return 408.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/api/settings", nil).WithContext(canceledCtx)
	w := httptest.NewRecorder()
	srv.server.Handler.ServeHTTP(w, req)
	assert.Equal(t, http.StatusRequestTimeout, w.Code)
}
