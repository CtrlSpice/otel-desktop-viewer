package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
		req := httptest.NewRequest(method, "http://127.0.0.1:8000/api/settings", strings.NewReader(body))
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
	w = doReq(http.MethodPut, `{"host":"127.0.0.1","browserPort":8090,"openBrowser":false,"dbMaxSize":"512MB","dbMaxMemory":"1GB"}`)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))

	var snap settings.Snapshot
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &snap))
	assert.Equal(t, running, snap.Effective)
	assert.True(t, snap.RestartRequired)
	assert.Equal(t, []string{"host", "browserPort", "openBrowser", "dbMaxSize", "dbMaxMemory"}, snap.RestartRequiredFields)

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

	// With a live redaction applier, custom redaction updates apply immediately without restartRequired.
	liveMgr := settings.NewManager(
		settings.FilePath(t.TempDir()),
		settings.Defaults(),
		settings.DefaultSources(),
		settings.FileValues{},
		settings.WithRedactionApplier(func(_, _ []string) error { return nil }),
	)
	liveSrv, err := NewServer("127.0.0.1:0", 0, nil, zap.NewNop(), nil, WithSettingsManager(liveMgr))
	require.NoError(t, err)
	liveReq := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:8000/api/settings", strings.NewReader(`{"blockedKeyPatterns":["(?i)^customer_id$"],"blockedValues":["/Users/moya"]}`))
	liveReq.Header.Set("Content-Type", "application/json")
	liveW := httptest.NewRecorder()
	liveSrv.server.Handler.ServeHTTP(liveW, liveReq)
	require.Equal(t, http.StatusOK, liveW.Code)
	require.NoError(t, json.Unmarshal(liveW.Body.Bytes(), &snap))
	assert.False(t, snap.RestartRequired)
	assert.Empty(t, snap.RestartRequiredFields)
	assert.Equal(t, []string{"(?i)^customer_id$"}, snap.Effective.BlockedKeyPatterns)
	assert.Equal(t, []string{"/Users/moya"}, snap.Effective.BlockedValues)
}

func TestSettingsEndpointErrors(t *testing.T) {
	// Without a settings manager, both GET and PUT return 503.
	unconfigured, err := NewServer("127.0.0.1:0", 0, nil, zap.NewNop(), nil)
	require.NoError(t, err)

	for _, method := range []string{http.MethodGet, http.MethodPut} {
		req := httptest.NewRequest(method, "http://127.0.0.1:8000/api/settings", strings.NewReader(`{}`))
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
		req := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:8000/api/settings", bytes.NewReader(body))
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
		`{"DBMAXMEMORY":"512MB"}`,
		`{"dbmaxmemory":"512MB"}`,
		`{"BROWSERPORT":8081}`,
		`{"host":"localhost","host":"0.0.0.0"}`,
		`{"browserPort":8001,"browserPort":8002}`,
		`{"httpPort":0}`,
		`{"httpPort":4317}`,
		`{"dbMaxSize":"lots"}`,
		`{"dbMaxMemory":"lots"}`,
		`{"dbMaxMemory":"0"}`,
		`{"dbMaxMemory":"64MB"}`,
		`{"host":"bad host"}`,
		`{"blockedKeyPatterns":[""]}`,
		`{"blockedKeyPatterns":[".*"]}`,
		`{"blockedValues":["(unclosed"]}`,
	} {
		assert.Equal(t, http.StatusBadRequest, doPut([]byte(bad)).Code, bad)
	}

	assert.Equal(t, http.StatusBadRequest, doPut([]byte{0xff, 0xfe}).Code)

	oversized := append([]byte(`{"host":"`), bytes.Repeat([]byte("a"), rpc.MaxRequestBodyBytes+16)...)
	oversized = append(oversized, []byte(`"}`)...)
	assert.Equal(t, http.StatusRequestEntityTooLarge, doPut(oversized).Code)

	// Cancelled requests return 408 on both GET and PUT.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		req := httptest.NewRequest(method, "http://127.0.0.1:8000/api/settings", strings.NewReader(`{}`)).WithContext(canceledCtx)
		w := httptest.NewRecorder()
		srv.server.Handler.ServeHTTP(w, req)
		assert.Equal(t, http.StatusRequestTimeout, w.Code, method)
	}

	// Corrupt on-disk settings return 500 without leaking filesystem paths.
	corruptRoot := t.TempDir()
	corruptPath := settings.FilePath(corruptRoot)
	require.NoError(t, os.MkdirAll(filepath.Dir(corruptPath), 0o700))
	require.NoError(t, os.WriteFile(corruptPath, []byte(`{corrupt`), 0o600))
	corruptMgr := settings.NewManager(corruptPath, settings.Defaults(), settings.DefaultSources(), settings.FileValues{})
	corruptSrv, err := NewServer("127.0.0.1:0", 0, nil, zap.NewNop(), nil, WithSettingsManager(corruptMgr))
	require.NoError(t, err)

	w := httptest.NewRecorder()
	corruptSrv.server.Handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8000/api/settings", nil))
	require.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), corruptRoot)

	// Unwritable or non-private parent directories return 500 on PUT without leaking filesystem paths.
	fileAsParent := filepath.Join(t.TempDir(), "not-a-dir")
	require.NoError(t, os.WriteFile(fileAsParent, []byte("x"), 0o600))
	badDirPath := settings.FilePath(fileAsParent)
	badDirMgr := settings.NewManager(badDirPath, settings.Defaults(), settings.DefaultSources(), settings.FileValues{})
	badDirSrv, err := NewServer("127.0.0.1:0", 0, nil, zap.NewNop(), nil, WithSettingsManager(badDirMgr))
	require.NoError(t, err)

	w = httptest.NewRecorder()
	badDirSrv.server.Handler.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "http://127.0.0.1:8000/api/settings", strings.NewReader(`{"browserPort":8081}`)))
	require.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), fileAsParent)
}
