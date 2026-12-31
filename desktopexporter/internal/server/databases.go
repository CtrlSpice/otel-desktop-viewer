package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"go.uber.org/zap"
)

// ErrInvalidDatabaseName indicates a caller supplied an invalid session name.
var ErrInvalidDatabaseName = errors.New("invalid database name")

// DatabaseEntry describes one managed capture file in the viewer's app-data directory.
type DatabaseEntry struct {
	Name       string `json:"name"`
	SizeBytes  int64  `json:"sizeBytes"`
	ModifiedAt string `json:"modifiedAt"`
	Active     bool   `json:"active"`
}

// DatabaseList describes the viewer's storage mode and available managed sessions.
type DatabaseList struct {
	Managed   bool            `json:"managed"`
	Active    string          `json:"active"`
	StorageID string          `json:"storageId,omitempty"`
	Databases []DatabaseEntry `json:"databases"`
}

// DatabaseManager lists and switches managed databases for the running viewer.
type DatabaseManager interface {
	ListDatabases(ctx context.Context) (DatabaseList, error)
	OpenDatabase(ctx context.Context, name string) (DatabaseList, error)
	NewDatabase(ctx context.Context, name string) (DatabaseList, error)
}

func (s *HTTPServer) serveListDatabases(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := r.Context().Err(); err != nil {
		writeDatabaseError(r.Context(), w, s.host.logger, err)
		return
	}
	if s.host.databases == nil {
		active := ""
		if s.host.store != nil {
			if p := s.host.store.DBPath(); p != "" {
				active = filepath.Base(p)
			}
		}
		writeJSON(w, http.StatusOK, DatabaseList{
			Managed:   false,
			Active:    active,
			StorageID: s.host.storageID,
			Databases: []DatabaseEntry{},
		})
		return
	}
	list, err := s.host.databases.ListDatabases(r.Context())
	if err != nil {
		writeDatabaseError(r.Context(), w, s.host.logger, err)
		return
	}
	if list.StorageID == "" && s.host.storageID != "" {
		list.StorageID = s.host.storageID
	}
	if list.Databases == nil {
		list.Databases = []DatabaseEntry{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *HTTPServer) serveOpenDatabase(w http.ResponseWriter, r *http.Request) {
	if s.host.databases == nil {
		s.handleDatabaseAction(w, r, http.StatusOK, func(context.Context, string) (DatabaseList, error) {
			return DatabaseList{}, store.ErrDatabaseSwitchUnsupported
		})
		return
	}
	s.handleDatabaseAction(w, r, http.StatusOK, s.host.databases.OpenDatabase)
}

func (s *HTTPServer) serveNewDatabase(w http.ResponseWriter, r *http.Request) {
	if s.host.databases == nil {
		s.handleDatabaseAction(w, r, http.StatusCreated, func(context.Context, string) (DatabaseList, error) {
			return DatabaseList{}, store.ErrDatabaseSwitchUnsupported
		})
		return
	}
	s.handleDatabaseAction(w, r, http.StatusCreated, s.host.databases.NewDatabase)
}

func (s *HTTPServer) handleDatabaseAction(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	action func(context.Context, string) (DatabaseList, error),
) {
	w.Header().Set("Cache-Control", "no-store")
	name, ok := decodeDatabaseNameBody(w, r)
	if !ok {
		return
	}
	list, err := action(r.Context(), name)
	if err != nil {
		writeDatabaseError(r.Context(), w, s.host.logger, err)
		return
	}
	if list.StorageID == "" && s.host.storageID != "" {
		list.StorageID = s.host.storageID
	}
	if list.Databases == nil {
		list.Databases = []DatabaseEntry{}
	}
	writeJSON(w, status, list)
}

func decodeDatabaseNameBody(w http.ResponseWriter, r *http.Request) (string, bool) {
	var payload struct {
		Name string `json:"name"`
	}
	if !decodeStrictJSONObject(w, r, &payload) {
		return "", false
	}
	if strings.TrimSpace(payload.Name) == "" {
		http.Error(w, "name must be a non-empty string", http.StatusBadRequest)
		return "", false
	}
	return payload.Name, true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeDatabaseError(ctx context.Context, w http.ResponseWriter, logger *zap.Logger, err error) {
	err = ingest.InterruptedContextError(ctx, err)
	switch {
	// Checked first: cancellation can fail anywhere and arrive wrapped in another sentinel.
	case ctx.Err() != nil, errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		http.Error(w, "Request canceled", http.StatusRequestTimeout)
	case errors.Is(err, ErrInvalidDatabaseName):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, store.ErrDatabaseNotFound):
		http.Error(w, "Database not found", http.StatusNotFound)
	case errors.Is(err, store.ErrDatabaseAlreadyExists):
		http.Error(w, "Database already exists", http.StatusConflict)
	case errors.Is(err, store.ErrDatabaseSwitchUnsupported):
		http.Error(w, "Database switching is only available in managed session mode", http.StatusConflict)
	case errors.Is(err, store.ErrSchemaIncompatible):
		http.Error(w, "Database schema is incompatible with this viewer", http.StatusUnprocessableEntity)
	default:
		if logger != nil {
			logger.Error("database request failed", zap.Error(err))
		}
		http.Error(w, "Internal server error", http.StatusInternalServerError)
	}
}
