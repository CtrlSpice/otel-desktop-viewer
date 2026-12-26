package rpc

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/stats"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"go.uber.org/zap"
	"golang.org/x/exp/jsonrpc2"
)

// MaxRequestBodyBytes caps /rpc and /api/data request bodies at 1 MiB.
const MaxRequestBodyBytes = 1 << 20

const ArrowStreamContentType = "application/vnd.apache.arrow.stream"

type Handler struct {
	store      *store.Store
	discover   func() map[string]any
	redactor   func() *redaction.Redactor
	logger     *zap.Logger
	homeValues homeValueReferences
}

func NewHandler(store *store.Store, logger *zap.Logger) *Handler {
	return &Handler{store: store, logger: logger}
}

func (h *Handler) SetDiscoverDocument(fn func() map[string]any) {
	h.discover = fn
}

func (h *Handler) SetRedactorProvider(fn func() *redaction.Redactor) {
	h.redactor = fn
}

func (h *Handler) activeRedactor() (*redaction.Redactor, error) {
	if h.redactor != nil {
		if r := h.redactor(); r != nil {
			return r, nil
		}
	}
	return redaction.Default()
}

// handleStoreError maps store errors to JSON-RPC codes and logs only unexpected
// failures (those that become -32603). Expected outcomes like not-found,
// invalid query, or a caller that went away are returned without logging.
func (h *Handler) handleStoreError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	mapped := mapStoreError(ingest.InterruptedContextError(ctx, err))
	if mapped == jsonrpc2.ErrInternal {
		h.logger.Error("store error", zap.Error(err))
	}
	return mapped
}

// storeRead runs a query that returns a value under the store's read lock.
// The lock excludes pool mutation and close; ingest may run concurrently.
func storeRead[T any](s *store.Store, fn func(db *sql.DB) (T, error)) (T, error) {
	var out T
	err := s.WithDBRead(func(db *sql.DB) error {
		var err error
		out, err = fn(db)
		return err
	})
	return out, err
}

func storeSnapshotRead[T any](ctx context.Context, s *store.Store, fn func(tx *sql.Tx) (T, error)) (T, error) {
	return storeRead(s, func(db *sql.DB) (T, error) {
		var zero T
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return zero, err
		}
		defer tx.Rollback()
		result, err := fn(tx)
		if err != nil {
			return zero, err
		}
		if err := tx.Commit(); err != nil {
			return zero, err
		}
		return result, nil
	})
}

func handlerRead[T any](ctx context.Context, h *Handler, fn func(db *sql.DB) (T, error)) (any, error) {
	result, err := storeRead(h.store, fn)
	if err != nil {
		return nil, h.handleStoreError(ctx, err)
	}
	return result, nil
}

func handlerSnapshotRead[T any](ctx context.Context, h *Handler, fn func(tx *sql.Tx) (T, error)) (any, error) {
	result, err := storeSnapshotRead(ctx, h.store, fn)
	if err != nil {
		return nil, h.handleStoreError(ctx, err)
	}
	return result, nil
}

type rpcMethodHandler func(*Handler, context.Context, json.RawMessage) (any, error)

var rpcDispatch = map[string]rpcMethodHandler{
	"getServiceCount":                       (*Handler).getServiceCount,
	"getServiceLabels":                      (*Handler).getServiceLabels,
	"rpc.discover":                          (*Handler).rpcDiscover,
	"searchTraceSummaries":                  (*Handler).searchTraceSummaries,
	"getTraceView":                          (*Handler).getTraceView,
	"getTraceOverview":                      (*Handler).getTraceOverview,
	"getSpan":                               (*Handler).getSpan,
	"searchLogSummaries":                    (*Handler).searchLogSummaries,
	"searchLogPage":                         (*Handler).searchLogPage,
	"aggregateLogs":                         (*Handler).aggregateLogs,
	"getLogErrorNavigation":                 (*Handler).getLogErrorNavigation,
	"getTraceLogSummaries":                  (*Handler).getTraceLogSummaries,
	"getLog":                                (*Handler).getLog,
	"searchMetricSummaries":                 (*Handler).searchMetricSummaries,
	"getMetric":                             (*Handler).getMetric,
	"getMetricSeries":                       (*Handler).getMetricSeries,
	"getMetricSeriesOrder":                  (*Handler).getMetricSeriesOrder,
	"getMetricView":                         (*Handler).getMetricView,
	"getMetricAggregateView":                (*Handler).getMetricAggregateView,
	"getCrossServiceMetricAggregate":        (*Handler).getCrossServiceMetricAggregate,
	"clearTraces":                           (*Handler).clearTraces,
	"clearLogs":                             (*Handler).clearLogs,
	"clearMetrics":                          (*Handler).clearMetrics,
	"deleteMetric":                          (*Handler).deleteMetric,
	"deleteSpansByTraceID":                  (*Handler).deleteSpansByTraceID,
	"deleteLogsByRefs":                      (*Handler).deleteLogsByRefs,
	"getTraceAttributeDefinitions":          (*Handler).getTraceAttributeDefinitions,
	"getLogAttributeDefinitions":            (*Handler).getLogAttributeDefinitions,
	"getMetricAttributeDefinitions":         (*Handler).getMetricAttributeDefinitions,
	"getFieldValueCompletions":              (*Handler).getFieldValueCompletions,
	"searchAttributeMatches":                (*Handler).searchAttributeMatches,
	"getTraceAttributeDefinitionsByTraceID": (*Handler).getTraceAttributeDefinitionsByTraceID,
	"getStats":                              (*Handler).getStats,
	"discoverTelemetry":                     (*Handler).discoverTelemetry,
	"getHomeOverview":                       (*Handler).getHomeOverview,
	"getTracesOverview":                     (*Handler).getTracesOverview,
	"getLogsOverview":                       (*Handler).getLogsOverview,
	"getMetricsOverview":                    (*Handler).getMetricsOverview,
	"getTraceSpanCount":                     (*Handler).getTraceSpanCount,
	"query":                                 (*Handler).query,
	"getEvalAttributeDefinitions":           (*Handler).getEvalAttributeDefinitions,
	"searchEvalRunSummaries":                (*Handler).searchEvalRunSummaries,
	"getEvalRunView":                        (*Handler).getEvalRunView,
	"getEvalCase":                           (*Handler).getEvalCase,
	"getEvalStep":                           (*Handler).getEvalStep,
	"getEvalDatasetOverview":                (*Handler).getEvalDatasetOverview,
	"getEvalDatasetCaseOutcomes":            (*Handler).getEvalDatasetCaseOutcomes,
	"getEvalStepErrorFacets":                (*Handler).getEvalStepErrorFacets,
	"addEvalTag":                            (*Handler).addEvalTag,
	"removeEvalTag":                         (*Handler).removeEvalTag,
	"setEvalNote":                           (*Handler).setEvalNote,
	"listEvalTags":                          (*Handler).listEvalTags,
	"deleteEvalRun":                         (*Handler).deleteEvalRun,
	"clearEvals":                            (*Handler).clearEvals,
}

// RPCMethods returns the registered JSON-RPC method names.
func RPCMethods() []string {
	methods := make([]string, 0, len(rpcDispatch))
	for method := range rpcDispatch {
		methods = append(methods, method)
	}
	return methods
}

func (h *Handler) Handle(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	dispatch, ok := rpcDispatch[req.Method]
	if !ok {
		return nil, jsonrpc2.ErrMethodNotFound
	}
	// Object params are rewritten into the positional array every handler
	// below already reads, so named and positional calls share one code path
	// and cannot drift apart. Array params pass through untouched.
	normalized, err := normalizeParams(req.Method, req.Params)
	if err != nil {
		return nil, err
	}
	return dispatch(h, ctx, normalized)
}

// CallDirect invokes a registered JSON-RPC method in-process without constructing
// a jsonrpc2.Request envelope.
func (h *Handler) CallDirect(ctx context.Context, method string, params any) (any, error) {
	dispatch, ok := rpcDispatch[method]
	if !ok {
		return nil, jsonrpc2.ErrMethodNotFound
	}
	normalized, err := normalizeDirectParams(method, params)
	if err != nil {
		return nil, err
	}
	return dispatch(h, ctx, normalized)
}

func (h *Handler) rpcDiscover(_ context.Context, rawParams json.RawMessage) (any, error) {
	if err := validateNoParams(rawParams); err != nil {
		return nil, err
	}
	if h.discover == nil {
		return nil, jsonrpc2.ErrMethodNotFound
	}
	return h.discover(), nil
}

func (h *Handler) clearSignal(
	ctx context.Context,
	rawParams json.RawMessage,
	clear func(context.Context, *sql.DB) error,
	successMessage string,
) (any, error) {
	if err := validateNoParams(rawParams); err != nil {
		return nil, err
	}
	// Clear removes owning rows and their search catalogue atomically.
	err := h.store.WithDBWrite(func(db *sql.DB) error {
		return clear(ctx, db)
	})
	if err != nil {
		return nil, h.handleStoreError(ctx, err)
	}
	return successMessage, nil
}

func (h *Handler) getStats(ctx context.Context, rawParams json.RawMessage) (any, error) {
	if err := validateNoParams(rawParams); err != nil {
		return nil, err
	}
	retentionCap := h.store.RetentionCap()

	return handlerRead(ctx, h, func(db *sql.DB) (json.RawMessage, error) {
		// SizeBytesWithDB, not SizeBytes: we already hold the read lock.
		sizeBytes, err := h.store.SizeBytesWithDB(ctx, db)
		if err != nil {
			return nil, err
		}
		return stats.GetStats(ctx, db, sizeBytes, retentionCap)
	})
}
