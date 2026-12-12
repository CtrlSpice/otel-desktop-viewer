package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/rpc"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"
	"go.uber.org/zap"
)

// SettingsManager reads and persists viewer startup settings.
type SettingsManager interface {
	Get(ctx context.Context) (settings.Snapshot, error)
	Update(ctx context.Context, next settings.FileValues) (settings.Snapshot, error)
}

func (s *Server) getSettingsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.settings == nil {
		http.Error(w, "Settings management is not available", http.StatusServiceUnavailable)
		return
	}
	snapshot, err := s.settings.Get(r.Context())
	if err != nil {
		writeSettingsReadError(r.Context(), w, s.logger, err)
		return
	}
	if snapshot.RestartRequiredFields == nil {
		snapshot.RestartRequiredFields = []string{}
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (s *Server) putSettingsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !isAllowedRPCOrigin(r) {
		http.Error(w, "Forbidden: cross-origin request", http.StatusForbidden)
		return
	}
	if s.settings == nil {
		http.Error(w, "Settings management is not available", http.StatusServiceUnavailable)
		return
	}
	var payload settings.FileValues
	if !decodeStrictJSONObject(w, r, &payload) {
		return
	}
	snapshot, err := s.settings.Update(r.Context(), payload)
	if err != nil {
		writeSettingsWriteError(r.Context(), w, s.logger, err)
		return
	}
	if snapshot.RestartRequiredFields == nil {
		snapshot.RestartRequiredFields = []string{}
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func decodeStrictJSONObject(w http.ResponseWriter, r *http.Request, target any) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, int64(rpc.MaxRequestBodyBytes)))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "Request body exceeds 1 MiB", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "Could not read request body", http.StatusBadRequest)
		}
		return false
	}
	if !utf8.Valid(body) {
		http.Error(w, "Request body must be valid UTF-8", http.StatusBadRequest)
		return false
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		http.Error(w, "Request body must be a JSON object", http.StatusBadRequest)
		return false
	}
	// encoding/json matches struct fields case-insensitively and overwrites
	// duplicate keys. Scan top-level tokens first to reject both.
	rawFields, duplicates, scanErr := scanJSONObject(trimmed)
	if scanErr != nil {
		if errors.Is(scanErr, errJSONTrailing) {
			http.Error(w, "Unexpected trailing JSON value", http.StatusBadRequest)
		} else {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		}
		return false
	}
	if len(duplicates) > 0 || !hasExactStructJSONKeys(rawFields, target) {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return false
	}
	return true
}

func hasExactStructJSONKeys(rawFields map[string]json.RawMessage, target any) bool {
	val := reflect.ValueOf(target)
	if val.Kind() != reflect.Pointer || val.IsNil() {
		return false
	}
	elem := val.Elem()
	if elem.Kind() != reflect.Struct {
		return false
	}
	typ := elem.Type()
	allowed := make(map[string]struct{}, typ.NumField())
	for i := range typ.NumField() {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if name == "" {
			name = field.Name
		}
		allowed[name] = struct{}{}
	}
	for key := range rawFields {
		if _, ok := allowed[key]; !ok {
			return false
		}
	}
	return true
}

func writeSettingsReadError(ctx context.Context, w http.ResponseWriter, logger *zap.Logger, err error) {
	err = ingest.InterruptedContextError(ctx, err)
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		http.Error(w, "Request canceled", http.StatusRequestTimeout)
		return
	}
	if logger != nil {
		logger.Error("settings read failed", zap.Error(err))
	}
	http.Error(w, "Internal server error", http.StatusInternalServerError)
}

func writeSettingsWriteError(ctx context.Context, w http.ResponseWriter, logger *zap.Logger, err error) {
	err = ingest.InterruptedContextError(ctx, err)
	switch {
	case ctx.Err() != nil, errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		http.Error(w, "Request canceled", http.StatusRequestTimeout)
	case errors.Is(err, settings.ErrInvalidSettings):
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		if logger != nil {
			logger.Error("settings update failed", zap.Error(err))
		}
		http.Error(w, "Internal server error", http.StatusInternalServerError)
	}
}
