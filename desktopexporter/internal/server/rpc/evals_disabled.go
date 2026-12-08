//go:build !evals

package rpc

import (
	"context"
	"encoding/json"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowread"
	"golang.org/x/exp/jsonrpc2"
)

func (h *Handler) handleEvals(_ context.Context, _ *jsonrpc2.Request) (any, bool, error) {
	return nil, false, nil
}

func (h *Handler) readArrowEvals(_ context.Context, _ string, _ json.RawMessage) (*arrowread.Result, bool, error) {
	return nil, false, nil
}

func mapEvalStoreError(_ error) error {
	return nil
}

func appendEvalArrowErrors(badRequest, notFound []error) ([]error, []error) {
	return badRequest, notFound
}
