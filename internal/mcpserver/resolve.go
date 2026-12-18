package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type traceOverviewPayload struct {
	Trace struct {
		TraceID    string `json:"traceId"`
		SpanCount  int64  `json:"spanCount"`
		LogCount   int    `json:"logCount"`
		StartTime  string `json:"startTime"`
		DurationNs string `json:"durationNs"`
	} `json:"trace"`
}

// Resolver hydrates Authoring IR into Resolved IR using a DataSource.
type Resolver struct {
	ds             DataSource
	cache          *arrowCache
	maxInlineBytes int
}

func NewResolver(ds DataSource, cache *arrowCache, maxInlineBytes int) *Resolver {
	if cache == nil {
		cache = newArrowCache(defaultMaxCacheItems, defaultMaxCacheBytes)
	}
	if maxInlineBytes <= 0 {
		maxInlineBytes = defaultMaxInlineBytes
	}
	return &Resolver{
		ds:             ds,
		cache:          cache,
		maxInlineBytes: maxInlineBytes,
	}
}

func (r *Resolver) Resolve(ctx context.Context, spec *IllustrationSpec) *ResolvedIllustration {
	out := &ResolvedIllustration{
		Version: spec.Version,
		Title:   spec.Title,
		Mode:    spec.Mode,
		Blocks:  make([]ResolvedBlock, len(spec.Blocks)),
	}
	remainingInline := r.maxInlineBytes
	for i := range spec.Blocks {
		blockID := fmt.Sprintf("b%d", i+1)
		switch spec.Blocks[i].Kind {
		case KindTraceWaterfall:
			out.Blocks[i] = r.resolveTraceWaterfall(ctx, blockID, &spec.Blocks[i], &remainingInline)
		default:
			out.Blocks[i] = ResolvedBlock{
				ID:      blockID,
				Kind:    spec.Blocks[i].Kind,
				Title:   spec.Blocks[i].Title,
				Note:    spec.Blocks[i].Note,
				Tone:    spec.Blocks[i].Tone,
				Status:  StatusError,
				Notice:  fmt.Sprintf("unsupported block kind %q", spec.Blocks[i].Kind),
				Summary: fmt.Sprintf("Error: unsupported block kind %q", spec.Blocks[i].Kind),
			}
		}
	}
	return out
}

func (r *Resolver) resolveTraceWaterfall(
	ctx context.Context,
	blockID string,
	spec *BlockSpec,
	remainingInline *int,
) ResolvedBlock {
	ref := spec.TraceRef
	block := ResolvedBlock{
		ID:      blockID,
		Kind:    KindTraceWaterfall,
		Title:   spec.Title,
		Note:    spec.Note,
		Tone:    spec.Tone,
		Overlay: spec.TraceOverlay,
	}

	traceBytes, _, err := r.ds.ReadArrow(ctx, "getTraceView", []any{ref.TraceID})
	if err != nil {
		if isNotFoundError(err) {
			block.Status = StatusEmpty
			block.Notice = fmt.Sprintf("Trace %s was not found in the active session.", shortID(ref.TraceID))
			block.Summary = fmt.Sprintf("Trace %s: not found", shortID(ref.TraceID))
			return block
		}
		block.Status = StatusError
		block.Notice = err.Error()
		block.Summary = fmt.Sprintf("Trace %s: error (%s)", shortID(ref.TraceID), err.Error())
		return block
	}

	var spanCount int64
	var logCount int64
	var durationNs string
	if overviewRaw, overviewErr := r.ds.CallRPC(ctx, "getTraceOverview", []any{ref.TraceID}); overviewErr == nil {
		var ov traceOverviewPayload
		if json.Unmarshal(overviewRaw, &ov) == nil {
			spanCount = ov.Trace.SpanCount
			logCount = int64(ov.Trace.LogCount)
			durationNs = ov.Trace.DurationNs
		}
	}

	var logsBytes []byte
	if ref.IncludeLogs {
		if lb, lr, lerr := r.ds.ReadArrow(ctx, "getTraceLogSummaries", []any{ref.TraceID}); lerr == nil {
			logsBytes = lb
			if logCount == 0 {
				logCount = lr
			}
		}
	}

	encodedTraceLen := base64.StdEncoding.EncodedLen(len(traceBytes))
	encodedLogsLen := base64.StdEncoding.EncodedLen(len(logsBytes))
	totalEncoded := encodedTraceLen + encodedLogsLen

	data := &TraceWaterfallBlockData{
		TraceID:    ref.TraceID,
		SpanCount:  spanCount,
		LogCount:   logCount,
		DurationNs: durationNs,
	}
	if totalEncoded <= *remainingInline {
		data.Encoding = EncodingArrowBase64
		data.TraceFrame = base64.StdEncoding.EncodeToString(traceBytes)
		if len(logsBytes) > 0 {
			data.LogsFrame = base64.StdEncoding.EncodeToString(logsBytes)
		}
		*remainingInline -= totalEncoded
	} else {
		data.Encoding = EncodingArrowHandle
		data.TraceHandleID = r.cache.Put(traceBytes)
		if len(logsBytes) > 0 {
			data.LogsHandleID = r.cache.Put(logsBytes)
		}
	}

	block.Status = StatusOK
	block.TraceWaterfall = data
	block.Summary = formatTraceSummary(ref.TraceID, spanCount, logCount, durationNs, spec.TraceOverlay)
	return block
}

func formatTraceSummary(traceID string, spanCount, logCount int64, durationNs string, overlay *TraceWaterfallOverlay) string {
	parts := []string{fmt.Sprintf("Trace %s", shortID(traceID))}
	if spanCount > 0 {
		parts = append(parts, fmt.Sprintf("%d spans", spanCount))
	}
	if dur, err := strconv.ParseInt(durationNs, 10, 64); err == nil && dur > 0 {
		parts = append(parts, formatDurationNs(dur))
	}
	if logCount > 0 {
		parts = append(parts, fmt.Sprintf("%d logs", logCount))
	}
	if overlay != nil && len(overlay.HighlightSpanIDs) > 0 {
		parts = append(parts, fmt.Sprintf("%d highlighted", len(overlay.HighlightSpanIDs)))
	}
	return strings.Join(parts, ", ")
}

func formatDurationNs(ns int64) string {
	if ns < 0 {
		ns = 0
	}
	switch {
	case ns < 1_000:
		return fmt.Sprintf("%d ns", ns)
	case ns < 1_000_000:
		return fmt.Sprintf("%.1f us", float64(ns)/1_000.0)
	case ns < 1_000_000_000:
		ms := float64(ns) / 1_000_000.0
		if ms >= 100 {
			return fmt.Sprintf("%.0f ms", ms)
		}
		return fmt.Sprintf("%.1f ms", ms)
	default:
		return fmt.Sprintf("%.2f s", float64(ns)/1_000_000_000.0)
	}
}

func shortID(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8]
}

func isNotFoundError(err error) bool {
	if errors.Is(err, ErrNotFound) {
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "not found") || strings.Contains(lower, "does not exist")
}
