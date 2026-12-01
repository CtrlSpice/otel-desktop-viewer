package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.uber.org/zap"
)

func (s *Server) importTargetHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 20<<20))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "Import target exceeds 20 MiB", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "Could not read import target", http.StatusBadRequest)
		}
		return
	}
	redactor, err := redaction.Default()
	if err != nil {
		http.Error(w, "Could not initialize import lookup", http.StatusInternalServerError)
		return
	}
	target, err := s.store.FindImportTarget(
		r.Context(),
		r.PathValue("signal"),
		body,
		func(_ context.Context, ld plog.Logs) error {
			redactor.Logs(ld)
			return nil
		},
		func(_ context.Context, md pmetric.Metrics) error {
			redactor.Metrics(md)
			return nil
		},
	)
	if err != nil {
		if errors.Is(err, store.ErrInvalidImportTarget) {
			http.Error(w, err.Error(), http.StatusBadRequest)
		} else {
			s.logger.Error("finding import target", zap.Error(err))
			http.Error(w, "Could not find import target", http.StatusInternalServerError)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(target)
}
