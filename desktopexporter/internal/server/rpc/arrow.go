package rpc

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowread"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"go.uber.org/zap"
	"golang.org/x/exp/jsonrpc2"
)

const maxRequestColumns = 64

// ServeArrow handles POST /api/data/{method}. Dataset requests contain only
// parameters; the existing typed parameter parsers and store search compiler
// are shared with RPC, and no submitted SQL is executed by this endpoint.
func (h *Handler) ServeArrow(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	params, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxRequestBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		writeArrowError(w, jsonrpc2.ErrParse)
		return
	}
	if !json.Valid(params) {
		writeArrowError(w, jsonrpc2.ErrParse)
		return
	}
	result, err := h.readArrow(r.Context(), r.PathValue("method"), params)
	if err != nil {
		writeArrowError(w, err)
		return
	}
	defer result.Close()
	w.Header().Set("Content-Type", ArrowStreamContentType)
	w.Header().Set("X-Arrow-Rows", strconv.FormatInt(result.NumRows(), 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if err := result.Write(r.Context(), w); err != nil {
		if r.Context().Err() == nil {
			h.logger.Error("writing Arrow response", zap.Error(err))
		}
		// net/http aborts the response stream. Sending a normal EOF after a
		// failed write could make a partial dataset appear to have succeeded.
		panic(http.ErrAbortHandler)
	}
}

func writeArrowError(w http.ResponseWriter, err error) {
	mapped, status := jsonrpc2.ErrInternal, http.StatusInternalServerError
	badRequest := []error{
		jsonrpc2.ErrParse, jsonrpc2.ErrInvalidParams,
		ErrInvalidTraceID, ErrInvalidLogRef, ErrInvalidMetricRef, ErrInvalidQuery, ErrRequestCanceled,
	}
	notFound := []error{
		jsonrpc2.ErrMethodNotFound, ErrTraceNotFound, ErrLogsNotFound, ErrMetricNotFound, ErrHomeValueUnavailable,
	}
	badRequest, notFound = appendEvalArrowErrors(badRequest, notFound)
	for _, candidate := range badRequest {
		if errors.Is(err, candidate) {
			mapped, status = candidate, http.StatusBadRequest
			break
		}
	}
	for _, candidate := range notFound {
		if errors.Is(err, candidate) {
			mapped, status = candidate, http.StatusNotFound
			break
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(mapped)
}

type arrowMethodHandler func(*Handler, context.Context, json.RawMessage) (*arrowread.Result, error)

var arrowDispatch = map[string]arrowMethodHandler{
	"searchAttributeMatches":                (*Handler).arrowSearchAttributeMatches,
	"getTraceAttributeDefinitions":          arrowAttributeDefinitions("span"),
	"getLogAttributeDefinitions":            arrowAttributeDefinitions("log"),
	"getMetricAttributeDefinitions":         arrowAttributeDefinitions("metric"),
	"getTraceAttributeDefinitionsByTraceID": (*Handler).arrowTraceAttributeDefinitionsByID,
	"getFieldValueCompletions":              (*Handler).arrowFieldValueCompletions,
	"discoverTelemetry":                     (*Handler).arrowDiscoverTelemetry,
	"getMetricView":                         arrowMetricView(false),
	"getMetricAggregateView":                arrowMetricView(true),
	"getMetric":                             arrowBySingleID(ErrInvalidMetricRef, metrics.GetArrow),
	"getMetricSeriesOrder":                  (*Handler).arrowMetricSeriesOrder,
	"getMetricSeries":                       (*Handler).arrowMetricSeries,
	"getTraceView":                          (*Handler).arrowTraceView,
	"getSpan":                               arrowSpanLookup(spans.GetArrow),
	"getTraceColumnPreviews":                (*Handler).arrowTraceColumnPreviews,
	"searchLogPage":                         (*Handler).arrowSearchLogPage,
	"getLog":                                arrowBySingleID(ErrInvalidLogRef, logs.GetArrow),
	"getTraceLogSummaries":                  arrowBySingleID(ErrInvalidTraceID, logs.TraceSummariesArrow),
	"getSpanLogs":                           arrowSpanLookup(logs.SpanLogsArrow),
	"searchTraceSummaries":                  arrowSearchSummaries(spans.SearchArrow),
	"searchMetricSummaries":                 arrowSearchSummaries(metrics.SearchArrow),
	"searchLogSummaries":                    arrowSearchSummaries(logs.SearchArrow),
	"getEvalAttributeDefinitions":           (*Handler).arrowEvalAttributeDefinitions,
	"searchEvalRunSummaries":                (*Handler).arrowSearchEvalRunSummaries,
	"getEvalRunView":                        (*Handler).arrowEvalRunView,
	"getEvalCase":                           (*Handler).arrowEvalCase,
	"getEvalStep":                           (*Handler).arrowEvalStep,
	"getEvalDatasetOverview":                (*Handler).arrowEvalDatasetOverview,
	"getEvalDatasetCaseOutcomes":            (*Handler).arrowEvalDatasetCaseOutcomes,
	"getEvalStepErrorFacets":                (*Handler).arrowEvalStepErrorFacets,
}

// ArrowMethods returns the registered /api/data/{method} method names in sorted order.
func ArrowMethods() []string {
	return slices.Sorted(maps.Keys(arrowDispatch))
}

// ReadArrowBytes runs an Arrow dataset method and buffers the Arrow IPC stream
// in memory for in-process callers such as the MCP server.
func (h *Handler) ReadArrowBytes(ctx context.Context, method string, raw json.RawMessage) ([]byte, int64, error) {
	result, err := h.readArrow(ctx, method, raw)
	if err != nil {
		return nil, 0, err
	}
	return bufferArrowResult(ctx, result)
}

// ReadArrowDirect runs an Arrow dataset method in-process and buffers the Arrow
// IPC stream without requiring callers to pre-encode params to JSON.
func (h *Handler) ReadArrowDirect(ctx context.Context, method string, params any) ([]byte, int64, error) {
	dispatch, ok := arrowDispatch[method]
	if !ok {
		return nil, 0, jsonrpc2.ErrMethodNotFound
	}
	paramMethod := method
	if method == "getSpanLogs" {
		paramMethod = "getSpan"
	}
	normalized, err := normalizeDirectParams(paramMethod, params)
	if err != nil {
		return nil, 0, err
	}
	result, err := dispatch(h, ctx, normalized)
	if err != nil {
		return nil, 0, err
	}
	return bufferArrowResult(ctx, result)
}

func bufferArrowResult(ctx context.Context, result *arrowread.Result) ([]byte, int64, error) {
	defer result.Close()
	var buf bytes.Buffer
	if err := result.Write(ctx, &buf); err != nil {
		return nil, 0, err
	}
	return buf.Bytes(), result.NumRows(), nil
}

func (h *Handler) readArrow(ctx context.Context, method string, raw json.RawMessage) (*arrowread.Result, error) {
	dispatch, ok := arrowDispatch[method]
	if !ok {
		return nil, jsonrpc2.ErrMethodNotFound
	}
	paramMethod := method
	if method == "getSpanLogs" {
		paramMethod = "getSpan"
	}
	params, err := normalizeParams(paramMethod, raw)
	if err != nil {
		return nil, err
	}
	return dispatch(h, ctx, params)
}

func (h *Handler) arrowSearchAttributeMatches(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	options, err := parseAttributeMatchParams(params)
	if err != nil {
		return nil, err
	}
	query, args, err := searchindex.DiscoverArrowSQL(*options)
	if err != nil {
		return nil, err
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		return arrowread.Read(ctx, db, query, args...)
	})
}

func arrowAttributeDefinitions(signal string) arrowMethodHandler {
	return func(h *Handler, ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
		if err := validateNoParams(params); err != nil {
			return nil, err
		}
		query, args, err := searchindex.DefinitionsArrowSQL(signal, "")
		if err != nil {
			return nil, err
		}
		return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
			return arrowread.Read(ctx, db, query, args...)
		})
	}
}

func (h *Handler) arrowTraceAttributeDefinitionsByID(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	traceID, err := parseSingleIDParam(params, ErrInvalidTraceID, normalizeUUID)
	if err != nil {
		return nil, err
	}
	query, args, err := searchindex.DefinitionsArrowSQL("span", traceID)
	if err != nil {
		return nil, err
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		return arrowread.Read(ctx, db, query, args...)
	})
}

func (h *Handler) arrowFieldValueCompletions(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	p, err := parseFieldValuesParams(params)
	if err != nil {
		return nil, err
	}
	query, args, err := searchindex.FieldValuesSQL(p.signal, p.field, p.term, p.limit)
	if err != nil {
		return nil, jsonrpc2.ErrInvalidParams
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		return arrowread.Read(ctx, db, query, args...)
	})
}

func (h *Handler) arrowDiscoverTelemetry(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	options, err := decodeDiscoveryOptions(params)
	if err != nil {
		return nil, err
	}
	if isHomeDiscoveryKind(options.Kind) {
		return h.homeValueArrow(ctx, options)
	}
	plan, err := discoveryPlanFor(options, true)
	if err != nil {
		return nil, err
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		return arrowread.Read(ctx, db, plan.statement, plan.args...)
	})
}

func arrowMetricView(aggregateOnly bool) arrowMethodHandler {
	return func(h *Handler, ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
		args, err := parseGetMetricViewParams(params, aggregateOnly)
		if err != nil {
			return nil, err
		}
		if aggregateOnly {
			args.datapointSeriesRefs = []string{}
			args.datapointSeriesLimit = 0
			args.sparklineBuckets = 0
		}
		return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
			return metrics.ViewArrow(ctx, db, args.metricRef, args.timeRange, args.targetBuckets, args.seriesRefs, args.quantiles,
				args.tzOffsetNs, args.viewBuckets, args.sparklineBuckets, args.selectedSeriesRefs, args.tzName,
				args.datapointSeriesRefs, args.datapointSeriesLimit, aggregateOnly, args.datapointRef)
		})
	}
}

func arrowBySingleID(invalidErr error, readFn func(context.Context, *sql.DB, string) (*arrowread.Result, error)) arrowMethodHandler {
	return func(h *Handler, ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
		id, err := parseSingleIDParam(params, invalidErr, normalizeUUID)
		if err != nil {
			return nil, err
		}
		return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
			return readFn(ctx, db, id)
		})
	}
}

func (h *Handler) arrowMetricSeriesOrder(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	args, err := parseMetricSeriesOrderParams(params)
	if err != nil {
		return nil, err
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		return metrics.SeriesOrderArrow(ctx, db, args.metricRef, args.timeRange, args.seriesRefs, args.key, args.descending)
	})
}

func (h *Handler) arrowMetricSeries(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	args, err := parseGetMetricSeriesParams(params)
	if err != nil {
		return nil, err
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		return metrics.SeriesArrow(ctx, db, args.metricRef, args.seriesRef, args.timeRange, args.includeDatapoints)
	})
}

func (h *Handler) arrowTraceView(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	parsed, err := parseTraceViewParams(params)
	if err != nil {
		return nil, err
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		// Explicit bounded selections supply Evals' received evidence, not a
		// waterfall. Ordinary trace views never include complete payloads.
		if len(parsed.spanIDs) > 0 {
			return spans.ViewArrow(ctx, db, parsed.traceID, parsed.query, parsed.spanIDs...)
		}
		return spans.WaterfallColumnsArrow(ctx, db, parsed.traceID, parsed.query, parsed.columns)
	})
}

func arrowSpanLookup(readFn func(context.Context, *sql.DB, string, uint64) (*arrowread.Result, error)) arrowMethodHandler {
	return func(h *Handler, ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
		values, err := decodePositionalParams(params, 2, 2)
		if err != nil {
			return nil, err
		}
		_, spanID, err := parseSpanIDParam(values[0])
		if err != nil {
			return nil, err
		}
		traceID, err := parseIDParam(values[1], ErrInvalidTraceID, normalizeUUID)
		if err != nil {
			return nil, err
		}
		return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
			return readFn(ctx, db, traceID, spanID)
		})
	}
}

func (h *Handler) arrowTraceColumnPreviews(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	values, err := decodePositionalParams(params, 2, 2)
	if err != nil {
		return nil, err
	}
	traceID, err := parseIDParam(values[0], ErrInvalidTraceID, normalizeUUID)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(values[1])
	if err != nil {
		return nil, jsonrpc2.ErrInvalidParams
	}
	var columns []spans.WaterfallColumn
	if err := json.Unmarshal(encoded, &columns); err != nil {
		return nil, jsonrpc2.ErrInvalidParams
	}
	if len(columns) > maxRequestColumns {
		return nil, jsonrpc2.ErrInvalidParams
	}
	if err := spans.ValidateWaterfallColumns(columns); err != nil {
		return nil, jsonrpc2.ErrInvalidParams
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		return spans.ColumnPreviewsArrow(ctx, db, traceID, columns)
	})
}

func (h *Handler) arrowSearchLogPage(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	parsed, err := parseLogPageParams(params)
	if err != nil {
		return nil, err
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		return logs.PageArrow(ctx, db, parsed.timeRange, parsed.query, parsed.options, parsed.page)
	})
}

func arrowSearchSummaries(readFn func(context.Context, *sql.DB, store.TimeRange, any, search.ResultOptions) (*arrowread.Result, error)) arrowMethodHandler {
	return func(h *Handler, ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
		parsed, err := parseSearchParams(params)
		if err != nil {
			return nil, err
		}
		return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
			return readFn(ctx, db, parsed.timeRange, parsed.query, parsed.options)
		})
	}
}

func (h *Handler) arrowRead(ctx context.Context, read func(*sql.DB) (*arrowread.Result, error)) (*arrowread.Result, error) {
	result, err := storeRead(h.store, read)
	return result, h.handleStoreError(ctx, err)
}
