package rpc

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/stats"
	"golang.org/x/exp/jsonrpc2"
)

func (h *Handler) searchTraceSummaries(ctx context.Context, rawParams json.RawMessage) (any, error) {
	params, err := parseSearchParams(rawParams)
	if err != nil {
		return nil, err
	}
	return handlerRead(ctx, h, func(db *sql.DB) (json.RawMessage, error) {
		return spans.SearchTraceSummariesWithOptions(ctx, db, params.timeRange, params.query, params.options)
	})
}

func (h *Handler) getTraceView(ctx context.Context, rawParams json.RawMessage) (any, error) {
	params, err := parseTraceViewParams(rawParams)
	if err != nil {
		return nil, err
	}
	return handlerRead(ctx, h, func(db *sql.DB) (json.RawMessage, error) {
		return spans.GetTraceView(ctx, db, params.traceID, params.query, params.spanIDs...)
	})
}

type traceViewParams struct {
	traceID string
	query   any
	spanIDs []uint64
	columns []spans.WaterfallColumn
}

func parseTraceViewParams(raw json.RawMessage) (*traceViewParams, error) {
	params, err := decodePositionalParams(raw, 1, 4)
	if err != nil {
		return nil, err
	}
	traceID, err := parseIDParam(params[0], ErrInvalidTraceID, normalizeUUID)
	if err != nil {
		return nil, err
	}

	var query any
	if len(params) >= 2 {
		query = params[1]
	}
	var spanIDs []uint64
	if len(params) >= 3 && params[2] != nil {
		values, ok := params[2].([]any)
		if !ok || len(values) == 0 || len(values) > 256 {
			return nil, fmt.Errorf("spanIds requires 1 to 256 span IDs: %w", jsonrpc2.ErrInvalidParams)
		}
		for _, value := range values {
			_, id, err := parseSpanIDParam(value)
			if err != nil {
				return nil, err
			}
			spanIDs = append(spanIDs, id)
		}
	}

	var columns []spans.WaterfallColumn
	if len(params) >= 4 && params[3] != nil {
		encoded, err := json.Marshal(params[3])
		if err != nil {
			return nil, jsonrpc2.ErrInvalidParams
		}
		if err := json.Unmarshal(encoded, &columns); err != nil {
			return nil, jsonrpc2.ErrInvalidParams
		}
		if len(columns) > maxRequestColumns {
			return nil, fmt.Errorf("columns supports at most %d entries: %w", maxRequestColumns, jsonrpc2.ErrInvalidParams)
		}
		if err := spans.ValidateWaterfallColumns(columns); err != nil {
			return nil, jsonrpc2.ErrInvalidParams
		}
	}
	return &traceViewParams{traceID: traceID, query: query, spanIDs: spanIDs, columns: columns}, nil
}

type compactTraceResult struct {
	Trace compactTraceSummary `json:"trace"`
	Spans []compactTraceSpan  `json:"spans"`
	Logs  []compactTraceLog   `json:"logs"`
}

type compactTraceSummary struct {
	TraceID    string `json:"traceId"`
	SpanCount  int64  `json:"spanCount"`
	LogCount   int    `json:"logCount"`
	StartTime  string `json:"startTime"`
	DurationNs string `json:"durationNs"`
}

type compactTraceSpan struct {
	SpanID         string  `json:"spanId"`
	ParentSpanID   *string `json:"parentSpanId"`
	Service        string  `json:"service"`
	Name           string  `json:"name"`
	StatusCode     string  `json:"statusCode"`
	StartOffsetNs  string  `json:"startOffsetNs"`
	DurationNs     string  `json:"durationNs"`
	SelfDurationNs *string `json:"selfDurationNs"`
}

type traceLogSummary struct {
	Timestamp      string      `json:"timestamp"`
	SpanID         *string     `json:"spanId"`
	SeverityText   string      `json:"severityText"`
	SeverityNumber json.Number `json:"severityNumber"`
	ServiceName    string      `json:"serviceName"`
	EventName      string      `json:"eventName"`
	BodyPreview    string      `json:"bodyPreview"`
}

type compactTraceLog struct {
	Timestamp string  `json:"timestamp"`
	SpanID    *string `json:"spanId"`
	Severity  string  `json:"severity"`
	Service   string  `json:"service"`
	EventName string  `json:"eventName"`
	Body      string  `json:"body"`
}

func (h *Handler) getTraceOverview(ctx context.Context, rawParams json.RawMessage) (any, error) {
	traceID, err := parseSingleIDParam(rawParams, ErrInvalidTraceID, normalizeUUID)
	if err != nil {
		return nil, err
	}
	return handlerSnapshotRead(ctx, h, func(db *sql.Tx) (compactTraceResult, error) {
		traceRaw, err := spans.GetTraceOverview(ctx, db, traceID)
		if err != nil {
			return compactTraceResult{}, err
		}
		var result compactTraceResult
		if err := json.Unmarshal(traceRaw, &result); err != nil {
			return compactTraceResult{}, err
		}
		computeSpanSelfDurations(result.Spans)
		logsRaw, err := logs.GetTraceLogSummaries(ctx, db, traceID)
		if err != nil {
			return compactTraceResult{}, err
		}
		result.Logs, err = compactTraceLogs(logsRaw)
		if err != nil {
			return compactTraceResult{}, err
		}
		result.Trace.LogCount = len(result.Logs)
		return result, nil
	})
}

func compactTraceLogs(raw json.RawMessage) ([]compactTraceLog, error) {
	var summaries []traceLogSummary
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&summaries); err != nil {
		return nil, err
	}
	result := make([]compactTraceLog, len(summaries))
	for i, summary := range summaries {
		severity, err := logSeverityLabel(summary.SeverityText, summary.SeverityNumber)
		if err != nil {
			return nil, err
		}
		result[i] = compactTraceLog{
			Timestamp: summary.Timestamp, SpanID: summary.SpanID,
			Severity: severity,
			Service:  summary.ServiceName, EventName: summary.EventName, Body: summary.BodyPreview,
		}
	}
	return result, nil
}

type nsInterval struct {
	start int64
	end   int64
}

// computeSpanSelfDurations fills SelfDurationNs for each span as its duration
// minus the union of overlapping direct-child intervals clamped to the span.
func computeSpanSelfDurations(spans []compactTraceSpan) {
	parsed := make([]nsInterval, len(spans))
	valid := make([]bool, len(spans))
	childrenByParent := make(map[string][]nsInterval, len(spans))

	for i, span := range spans {
		start, errStart := strconv.ParseInt(span.StartOffsetNs, 10, 64)
		dur, errDur := strconv.ParseInt(span.DurationNs, 10, 64)
		if errStart != nil || errDur != nil || dur < 0 || start > math.MaxInt64-dur {
			spans[i].SelfDurationNs = nil
			continue
		}
		iv := nsInterval{start: start, end: start + dur}
		parsed[i] = iv
		valid[i] = true
		if span.ParentSpanID != nil && *span.ParentSpanID != "" && *span.ParentSpanID != span.SpanID && dur > 0 {
			childrenByParent[*span.ParentSpanID] = append(childrenByParent[*span.ParentSpanID], iv)
		}
	}

	for i, span := range spans {
		if !valid[i] {
			continue
		}
		parent := parsed[i]
		dur := parent.end - parent.start
		children := childrenByParent[span.SpanID]
		if len(children) == 0 || dur == 0 {
			text := strconv.FormatInt(dur, 10)
			spans[i].SelfDurationNs = &text
			continue
		}
		clamped := make([]nsInterval, 0, len(children))
		for _, child := range children {
			lo := max(child.start, parent.start)
			hi := min(child.end, parent.end)
			if lo < hi {
				clamped = append(clamped, nsInterval{start: lo, end: hi})
			}
		}
		if len(clamped) == 0 {
			text := strconv.FormatInt(dur, 10)
			spans[i].SelfDurationNs = &text
			continue
		}
		slices.SortFunc(clamped, func(a, b nsInterval) int {
			if a.start != b.start {
				if a.start < b.start {
					return -1
				}
				return 1
			}
			if a.end < b.end {
				return -1
			}
			if a.end > b.end {
				return 1
			}
			return 0
		})
		var covered int64
		curStart, curEnd := clamped[0].start, clamped[0].end
		for _, iv := range clamped[1:] {
			if iv.start <= curEnd {
				if iv.end > curEnd {
					curEnd = iv.end
				}
			} else {
				covered += curEnd - curStart
				curStart, curEnd = iv.start, iv.end
			}
		}
		covered += curEnd - curStart
		text := strconv.FormatInt(dur-covered, 10)
		spans[i].SelfDurationNs = &text
	}
}

func logSeverityLabel(text string, number json.Number) (string, error) {
	if text != "" {
		return text, nil
	}
	value, err := number.Int64()
	if err != nil {
		return "", fmt.Errorf("decode log severity number: %w", err)
	}
	switch {
	case value == 0:
		return "UNSPECIFIED", nil
	case value >= 1 && value <= 4:
		return "TRACE", nil
	case value >= 5 && value <= 8:
		return "DEBUG", nil
	case value >= 9 && value <= 12:
		return "INFO", nil
	case value >= 13 && value <= 16:
		return "WARN", nil
	case value >= 17 && value <= 20:
		return "ERROR", nil
	case value >= 21 && value <= 24:
		return "FATAL", nil
	}
	return fmt.Sprintf("Unknown (%d)", value), nil
}

type spanNotFoundResult struct {
	Status  string  `json:"status"`
	SpanID  string  `json:"spanId"`
	TraceID *string `json:"traceId"`
}

type spanAmbiguousResult struct {
	Status     string          `json:"status"`
	SpanID     string          `json:"spanId"`
	MatchCount int64           `json:"matchCount"`
	Summaries  json.RawMessage `json:"summaries"`
	Truncated  bool            `json:"truncated"`
}

type spanFoundResult struct {
	Status  string          `json:"status"`
	TraceID string          `json:"traceId"`
	Span    json.RawMessage `json:"span"`
	Logs    json.RawMessage `json:"logs"`
}

func (h *Handler) getSpan(ctx context.Context, rawParams json.RawMessage) (any, error) {
	params, err := decodePositionalParams(rawParams, 1, 3)
	if err != nil {
		return nil, err
	}
	spanID, spanValue, err := parseSpanIDParam(params[0])
	if err != nil {
		return nil, err
	}
	var requestedTraceID *string
	if len(params) >= 2 && params[1] != nil {
		traceID, err := parseIDParam(params[1], ErrInvalidTraceID, normalizeUUID)
		if err != nil {
			return nil, err
		}
		requestedTraceID = &traceID
	}
	limit := int64(25)
	if len(params) == 3 && params[2] != nil {
		parsed, err := parseTimestampParam(params[2], "limit")
		if err != nil || parsed < 1 || parsed == math.MaxInt64 {
			return nil, jsonrpc2.ErrInvalidParams
		}
		limit = parsed
	}

	return handlerSnapshotRead(ctx, h, func(db *sql.Tx) (any, error) {
		traceID := requestedTraceID
		if traceID == nil {
			summaries, matchCount, err := spans.GetSpanSummaries(ctx, db, spanValue, limit+1)
			if err != nil {
				return nil, err
			}
			var rows []json.RawMessage
			if err := json.Unmarshal(summaries, &rows); err != nil {
				return nil, err
			}
			switch matchCount {
			case 0:
				return spanNotFoundResult{Status: "notFound", SpanID: spanID}, nil
			case 1:
				var summary struct {
					TraceID string `json:"traceId"`
				}
				if len(rows) != 1 || json.Unmarshal(rows[0], &summary) != nil || summary.TraceID == "" {
					return nil, errors.New("invalid span summary result")
				}
				traceID = &summary.TraceID
			default:
				truncated := int64(len(rows)) > limit
				if truncated {
					rows = rows[:limit]
				}
				bounded, err := json.Marshal(rows)
				if err != nil {
					return nil, err
				}
				return spanAmbiguousResult{
					Status: "ambiguous", SpanID: spanID,
					MatchCount: matchCount, Summaries: bounded, Truncated: truncated,
				}, nil
			}
		}

		span, err := spans.GetSpan(ctx, db, *traceID, spanValue)
		if err != nil {
			return nil, err
		}
		if span == nil {
			resultTraceID := strings.ReplaceAll(*traceID, "-", "")
			return spanNotFoundResult{Status: "notFound", SpanID: spanID, TraceID: &resultTraceID}, nil
		}
		spanLogs, err := logs.GetSpanLogs(ctx, db, *traceID, spanValue)
		if err != nil {
			return nil, err
		}
		return spanFoundResult{
			Status: "found", TraceID: strings.ReplaceAll(*traceID, "-", ""),
			Span: span, Logs: spanLogs,
		}, nil
	})
}

func parseSpanIDParam(value any) (string, uint64, error) {
	text, ok := value.(string)
	if !ok || len(text) != 16 {
		return "", 0, jsonrpc2.ErrInvalidParams
	}
	parsed, err := strconv.ParseUint(text, 16, 64)
	if err != nil {
		return "", 0, jsonrpc2.ErrInvalidParams
	}
	return strings.ToLower(text), parsed, nil
}

func (h *Handler) clearTraces(ctx context.Context, rawParams json.RawMessage) (any, error) {
	return h.clearSignal(ctx, rawParams, spans.Clear, "Traces cleared successfully")
}

// deleteSpansByTraceID deletes all spans for one or more traces.
func (h *Handler) deleteSpansByTraceID(ctx context.Context, rawParams json.RawMessage) (any, error) {
	traceIDs, err := parseIDParams(rawParams, ErrInvalidTraceID, normalizeUUID)
	if err != nil {
		return nil, err
	}

	if err := h.store.WithDBWrite(func(db *sql.DB) error {
		return spans.DeleteSpansByTraceIDs(ctx, db, traceIDs)
	}); err != nil {
		return nil, h.handleStoreError(ctx, err)
	}

	return map[string]any{
		"message": "Spans deleted successfully",
		"count":   len(traceIDs),
	}, nil
}

func (h *Handler) getTraceAttributeDefinitions(ctx context.Context, rawParams json.RawMessage) (any, error) {
	if err := validateNoParams(rawParams); err != nil {
		return nil, jsonrpc2.ErrInvalidParams
	}

	return handlerRead(ctx, h, func(db *sql.DB) (json.RawMessage, error) {
		return spans.GetTraceAttributeDefinitions(ctx, db)
	})
}

func (h *Handler) getTraceAttributeDefinitionsByTraceID(ctx context.Context, rawParams json.RawMessage) (any, error) {
	traceID, err := parseSingleIDParam(rawParams, ErrInvalidTraceID, normalizeUUID)
	if err != nil {
		return nil, err
	}

	return handlerRead(ctx, h, func(db *sql.DB) (json.RawMessage, error) {
		return spans.GetTraceAttributeDefinitionsByTraceID(ctx, db, traceID)
	})
}

func (h *Handler) getTraceSpanCount(ctx context.Context, rawParams json.RawMessage) (any, error) {
	traceID, err := parseSingleIDParam(rawParams, ErrInvalidTraceID, normalizeUUID)
	if err != nil {
		return nil, err
	}
	return handlerRead(ctx, h, func(db *sql.DB) (int64, error) {
		return stats.GetTraceSpanCount(ctx, db, traceID)
	})
}
