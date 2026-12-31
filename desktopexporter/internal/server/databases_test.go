package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/storetest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type stubDatabaseManager struct {
	list    DatabaseList
	openErr error
	newErr  error
}

func (m *stubDatabaseManager) ListDatabases(context.Context) (DatabaseList, error) {
	return m.list, nil
}

func (m *stubDatabaseManager) OpenDatabase(_ context.Context, name string) (DatabaseList, error) {
	if m.openErr != nil {
		return DatabaseList{}, m.openErr
	}
	m.list.Active = name
	for i := range m.list.Databases {
		m.list.Databases[i].Active = m.list.Databases[i].Name == name
	}
	return m.list, nil
}

func (m *stubDatabaseManager) NewDatabase(_ context.Context, name string) (DatabaseList, error) {
	if m.newErr != nil {
		return DatabaseList{}, m.newErr
	}
	m.list.Active = name
	m.list.Databases = append(m.list.Databases, DatabaseEntry{
		Name:       name,
		SizeBytes:  4096,
		ModifiedAt: "2026-11-26T18:00:00Z",
		Active:     true,
	})
	return m.list, nil
}

func TestDatabaseEndpoints(t *testing.T) {
	mgr := &stubDatabaseManager{
		list: DatabaseList{
			Managed: true,
			Active:  "current.duckdb",
			Databases: []DatabaseEntry{
				{Name: "current.duckdb", SizeBytes: 12288, ModifiedAt: "2026-11-26T17:00:00Z", Active: true},
				{Name: "checkout.duckdb", SizeBytes: 24576, ModifiedAt: "2026-11-26T16:00:00Z", Active: false},
			},
		},
	}
	s, err := NewServer("127.0.0.1:0", 0, nil, zap.NewNop(), nil, WithDatabaseManager(mgr), WithStorageID("abc123def456"))
	require.NoError(t, err)

	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   string
		status int
		active string
	}{
		{"list", http.MethodGet, "/api/databases", "", http.StatusOK, "current.duckdb"},
		{"open", http.MethodPut, "/api/databases/active", `{"name":"checkout.duckdb"}`, http.StatusOK, "checkout.duckdb"},
		{"create", http.MethodPost, "/api/databases", `{"name":"incident.duckdb"}`, http.StatusCreated, "incident.duckdb"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "http://127.0.0.1:8000"+tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			s.server.Handler.ServeHTTP(w, req)

			require.Equal(t, tc.status, w.Code)
			require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
			var obj map[string]any
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &obj))
			assert.Equal(t, tc.active, obj["active"])
			assert.Equal(t, "abc123def456", obj["storageId"])
			assert.NotContains(t, obj, "directory", "databases payload must omit local directory path")
		})
	}
}

func TestDatabaseEndpointErrors(t *testing.T) {
	str, _ := storetest.New(t)
	s, err := NewServer("127.0.0.1:0", 0, str, zap.NewNop(), nil)
	require.NoError(t, err)

	doReq := func(srv *Server, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://127.0.0.1:8000"+path, bytes.NewBufferString(body))
		w := httptest.NewRecorder()
		srv.server.Handler.ServeHTTP(w, req)
		return w
	}

	// Without a manager, GET succeeds with managed=false, while POST and PUT fail with 409.
	w := doReq(s, http.MethodGet, "/api/databases", "")
	require.Equal(t, http.StatusOK, w.Code)
	var list DatabaseList
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	assert.False(t, list.Managed)
	assert.Empty(t, list.Databases)

	for _, tc := range []struct{ method, path string }{
		{http.MethodPut, "/api/databases/active"},
		{http.MethodPost, "/api/databases"},
	} {
		w := doReq(s, tc.method, tc.path, `{"name":"a.duckdb"}`)
		require.Equal(t, http.StatusConflict, w.Code)

		for _, badBody := range []string{`{"name":"   "}`, `{"name":"a.duckdb","extra":true}`, `{`, `{"name":"a"} 1`} {
			bad := doReq(s, tc.method, tc.path, badBody)
			require.Equal(t, http.StatusBadRequest, bad.Code, badBody)
		}
	}

	// Store errors map to appropriate HTTP statuses.
	mgr := &stubDatabaseManager{
		openErr: store.ErrDatabaseNotFound,
		newErr:  store.ErrDatabaseAlreadyExists,
	}
	managedSrv, err := NewServer("127.0.0.1:0", 0, str, zap.NewNop(), nil, WithDatabaseManager(mgr))
	require.NoError(t, err)

	require.Equal(t, http.StatusNotFound, doReq(managedSrv, http.MethodPut, "/api/databases/active", `{"name":"missing.duckdb"}`).Code)
	require.Equal(t, http.StatusConflict, doReq(managedSrv, http.MethodPost, "/api/databases", `{"name":"dup.duckdb"}`).Code)

	mgr.openErr = fmt.Errorf("%w: bad name", ErrInvalidDatabaseName)
	require.Equal(t, http.StatusBadRequest, doReq(managedSrv, http.MethodPut, "/api/databases/active", `{"name":"../bad"}`).Code)

	mgr.openErr = store.ErrSchemaIncompatible
	require.Equal(t, http.StatusUnprocessableEntity, doReq(managedSrv, http.MethodPut, "/api/databases/active", `{"name":"old.duckdb"}`).Code)

	// Cancelled open, create, and list must map to 408 even when wrapped in store.ErrSchemaIncompatible by schema probing.
	for _, cancelErr := range []error{context.Canceled, context.DeadlineExceeded} {
		mgr.openErr = fmt.Errorf("%w: probe failed: %w", store.ErrSchemaIncompatible, cancelErr)
		w := doReq(managedSrv, http.MethodPut, "/api/databases/active", `{"name":"other.duckdb"}`)
		require.Equal(t, http.StatusRequestTimeout, w.Code)

		mgr.newErr = cancelErr
		w = doReq(managedSrv, http.MethodPost, "/api/databases", `{"name":"other.duckdb"}`)
		require.Equal(t, http.StatusRequestTimeout, w.Code)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	canceledGet := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8000/api/databases", nil).WithContext(canceledCtx)
	w = httptest.NewRecorder()
	s.server.Handler.ServeHTTP(w, canceledGet)
	require.Equal(t, http.StatusRequestTimeout, w.Code)

	// Case-folded keys must be rejected with 400 Bad Request on both POST and PUT.
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodPost, "/api/databases", `{"NAME":"alias.duckdb"}`},
		{http.MethodPost, "/api/databases", `{"name":"a.duckdb","NAME":"b.duckdb"}`},
		{http.MethodPost, "/api/databases", `{"name":"a.duckdb","name":"b.duckdb"}`},
		{http.MethodPut, "/api/databases/active", `{"Name":"alias.duckdb"}`},
		{http.MethodPut, "/api/databases/active", `{"name":"a.duckdb","name":"b.duckdb"}`},
	} {
		resp := doReq(managedSrv, tc.method, tc.path, tc.body)
		require.Equal(t, http.StatusBadRequest, resp.Code, "%s %s %s", tc.method, tc.path, tc.body)
	}
}
