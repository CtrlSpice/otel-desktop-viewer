package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
)

const (
	metricBucketTarget       int64 = 500
	heatmapBucketTarget      int64 = 100
	scalarViewBuckets        int64 = 120
	defaultVisibleTimeseries       = 10
	maxServiceMapConcurrency       = 6
)

var defaultHistogramQuantiles = []float64{0.5, 0.95, 0.99}

type traceOverviewPayload struct {
	Trace struct {
		TraceID    string `json:"traceId"`
		SpanCount  int64  `json:"spanCount"`
		LogCount   int    `json:"logCount"`
		StartTime  string `json:"startTime"`
		DurationNs string `json:"durationNs"`
	} `json:"trace"`
}

type metricMetaPayload struct {
	MetricRef                  string `json:"metricRef"`
	Name                       string `json:"name"`
	Description                string `json:"description"`
	Unit                       string `json:"unit"`
	MetricType                 string `json:"metricType"`
	AggregationTemporalityCode int    `json:"aggregationTemporalityCode"`
	IsMonotonic                *bool  `json:"isMonotonic"`
	Resource                   struct {
		Attributes json.RawMessage `json:"attributes"`
	} `json:"resource"`
	Series []struct {
		SeriesRef      string      `json:"seriesRef"`
		DatapointCount json.Number `json:"datapointCount"`
	} `json:"series"`
}

// Resolver hydrates Authoring IR into Resolved IR using a DataSource.
type Resolver struct {
	ds             DataSource
	cache          *arrowCache
	maxInlineBytes int
	tzMu           sync.RWMutex
	tzName         string
	tzOffsetNs     int64
	useLocalTZ     bool
	now            func() time.Time
}

func (r *Resolver) SetTimezone(tzName string, tzOffsetNs int64) {
	r.tzMu.Lock()
	defer r.tzMu.Unlock()
	r.useLocalTZ = false
	r.tzName = strings.TrimSpace(tzName)
	r.tzOffsetNs = tzOffsetNs
}

func (r *Resolver) SetLocalTimezone(enabled bool) {
	r.tzMu.Lock()
	defer r.tzMu.Unlock()
	r.useLocalTZ = enabled
}

func (r *Resolver) currentTimezone() (string, int64) {
	r.tzMu.RLock()
	useLocal := r.useLocalTZ
	tzName := r.tzName
	tzOffsetNs := r.tzOffsetNs
	nowFn := r.now
	r.tzMu.RUnlock()
	if !useLocal {
		return tzName, tzOffsetNs
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return localTimezone(nowFn())
}

func localTimezone(now time.Time) (string, int64) {
	_, offsetSec := now.Zone()
	tzName := ""
	if loc := now.Location(); loc != nil {
		tzName = loc.String()
		if tzName == "Local" || tzName == "UTC" {
			tzName = ""
		}
	}
	return tzName, int64(offsetSec) * 1_000_000_000
}

func appendNotice(existing, addition string) string {
	addition = strings.TrimSpace(addition)
	if addition == "" {
		return existing
	}
	existing = strings.TrimSpace(existing)
	if existing == "" {
		return addition
	}
	return existing + " " + addition
}

func optionalOverlay[T any](overlay *T) any {
	if overlay == nil {
		return nil
	}
	return overlay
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
		case KindMetricChart:
			out.Blocks[i] = r.resolveMetricChart(ctx, blockID, &spec.Blocks[i], &remainingInline)
		case KindOverviewBubble:
			out.Blocks[i] = r.resolveOverviewBubble(ctx, blockID, &spec.Blocks[i])
		case KindServiceMap:
			out.Blocks[i] = r.resolveServiceMap(ctx, blockID, &spec.Blocks[i])
		case KindEvalPareto:
			out.Blocks[i] = r.resolveEvalPareto(ctx, blockID, &spec.Blocks[i], &remainingInline)
		case KindEvalRunTree:
			out.Blocks[i] = r.resolveEvalRunTree(ctx, blockID, &spec.Blocks[i], &remainingInline)
		case KindEvalStepChart:
			out.Blocks[i] = r.resolveEvalStepChart(ctx, blockID, &spec.Blocks[i], &remainingInline)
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
		Overlay: optionalOverlay(spec.TraceOverlay),
	}

	traceBytes, _, err := r.ds.ReadArrow(ctx, "getTraceView", []any{ref.TraceID})
	if err != nil {
		if isNotFoundError(err) {
			block.Status = StatusEmpty
			block.Notice = fmt.Sprintf("Trace %s was not found in the active session. Call discover_telemetry or query_telemetry on spans to find valid 32-hex trace IDs.", shortID(ref.TraceID))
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
	} else if !isNotFoundError(overviewErr) {
		block.Notice = appendNotice(block.Notice, fmt.Sprintf("Trace overview metadata unavailable: %v.", overviewErr))
	}

	var logsBytes []byte
	if ref.IncludeLogs {
		if lb, lr, lerr := r.ds.ReadArrow(ctx, "getTraceLogSummaries", []any{ref.TraceID}); lerr == nil {
			logsBytes = lb
			if logCount == 0 {
				logCount = lr
			}
		} else if !isNotFoundError(lerr) {
			block.Notice = appendNotice(block.Notice, fmt.Sprintf("Trace logs unavailable: %v.", lerr))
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
		traceHandleID, err := r.cache.Put(traceBytes)
		if err != nil {
			block.Status = StatusError
			block.Notice = err.Error()
			block.Summary = fmt.Sprintf("Trace %s: error (%s)", shortID(ref.TraceID), err.Error())
			return block
		}
		data.TraceHandleID = traceHandleID
		if len(logsBytes) > 0 {
			logsHandleID, err := r.cache.Put(logsBytes)
			if err != nil {
				block.Status = StatusError
				block.Notice = err.Error()
				block.Summary = fmt.Sprintf("Trace %s: error (%s)", shortID(ref.TraceID), err.Error())
				return block
			}
			data.LogsHandleID = logsHandleID
		}
	}

	block.Status = StatusOK
	block.TraceWaterfall = data
	block.Summary = formatTraceSummary(ref.TraceID, spanCount, logCount, durationNs, spec.TraceOverlay)
	return block
}

func (r *Resolver) resolveMetricChart(
	ctx context.Context,
	blockID string,
	spec *BlockSpec,
	remainingInline *int,
) ResolvedBlock {
	ref := spec.MetricRef
	block := ResolvedBlock{
		ID:      blockID,
		Kind:    KindMetricChart,
		Title:   spec.Title,
		Note:    spec.Note,
		Tone:    spec.Tone,
		Overlay: optionalOverlay(spec.MetricOverlay),
	}

	metaRaw, err := r.ds.CallRPC(ctx, "getMetric", []any{ref.MetricRef})
	if err != nil {
		if isNotFoundError(err) {
			block.Status = StatusEmpty
			block.Notice = fmt.Sprintf("Metric %s was not found in the active session. Call discover_telemetry to list current metricRef IDs.", shortID(ref.MetricRef))
			block.Summary = fmt.Sprintf("Metric %s: not found", shortID(ref.MetricRef))
			return block
		}
		block.Status = StatusError
		block.Notice = err.Error()
		block.Summary = fmt.Sprintf("Metric %s: error (%s)", shortID(ref.MetricRef), err.Error())
		return block
	}

	var meta metricMetaPayload
	if err := json.Unmarshal(metaRaw, &meta); err != nil {
		block.Status = StatusError
		block.Notice = fmt.Sprintf("failed to decode metric metadata: %v", err)
		block.Summary = fmt.Sprintf("Metric %s: error (%v)", shortID(ref.MetricRef), err)
		return block
	}

	isHistogram := meta.MetricType == "Histogram" || meta.MetricType == "ExponentialHistogram"
	seriesDatapoints := make(map[string]int64, len(meta.Series))
	allSeriesRefs := make([]string, 0, len(meta.Series))
	var totalDatapoints int64
	for _, s := range meta.Series {
		count, _ := s.DatapointCount.Int64()
		seriesDatapoints[s.SeriesRef] = count
		allSeriesRefs = append(allSeriesRefs, s.SeriesRef)
		totalDatapoints += count
	}

	var visibleSeriesRefs []string
	var scopedSeriesRefs []string
	if len(ref.SeriesRefs) > 0 {
		totalDatapoints = 0
		for _, id := range ref.SeriesRefs {
			if count, exists := seriesDatapoints[id]; exists {
				visibleSeriesRefs = append(visibleSeriesRefs, id)
				totalDatapoints += count
			}
		}
		if len(visibleSeriesRefs) == 0 {
			block.Status = StatusEmpty
			block.Notice = fmt.Sprintf("None of the requested seriesRefs were found on metric %s. Omit seriesRefs or inspect metric_series via query_telemetry.", meta.Name)
			block.Summary = fmt.Sprintf("%s: requested series not found", meta.Name)
			return block
		}
		scopedSeriesRefs = visibleSeriesRefs
	} else if isHistogram {
		visibleSeriesRefs = allSeriesRefs
	} else {
		limit := min(len(allSeriesRefs), defaultVisibleTimeseries)
		visibleSeriesRefs = allSeriesRefs[:limit]
		if len(allSeriesRefs) > len(visibleSeriesRefs) {
			scopedSeriesRefs = visibleSeriesRefs
		}
	}

	var startParam, endParam any
	if ref.StartTime != "" {
		startParam = ref.StartTime
	}
	if ref.EndTime != "" {
		endParam = ref.EndTime
	}

	tzName, tzOffsetNs := r.currentTimezone()

	viewParams := map[string]any{
		"metricRef":            ref.MetricRef,
		"startTime":            startParam,
		"endTime":              endParam,
		"targetBuckets":        metricBucketTarget,
		"tzOffsetNs":           tzOffsetNs,
		"viewBuckets":          scalarViewBuckets,
		"sparklineBuckets":     int64(0),
		"datapointSeriesRefs":  visibleSeriesRefs,
		"datapointSeriesLimit": int64(len(visibleSeriesRefs)),
	}
	if tzName != "" {
		viewParams["tzName"] = tzName
	}
	if isHistogram {
		viewParams["targetBuckets"] = heatmapBucketTarget
		viewParams["quantiles"] = defaultHistogramQuantiles
	}
	if len(scopedSeriesRefs) > 0 {
		viewParams["seriesRefs"] = scopedSeriesRefs
	}

	metricBytes, _, err := r.ds.ReadArrow(ctx, "getMetricView", viewParams)
	if err != nil {
		if isNotFoundError(err) {
			block.Status = StatusEmpty
			block.Notice = fmt.Sprintf("Metric %s has no datapoints in the requested window.", meta.Name)
			block.Summary = fmt.Sprintf("%s: no datapoints", meta.Name)
			return block
		}
		block.Status = StatusError
		block.Notice = err.Error()
		block.Summary = fmt.Sprintf("%s: error (%s)", meta.Name, err.Error())
		return block
	}

	var aggregateBytes []byte
	var aggregateSummaryBytes []byte
	if isHistogram && len(visibleSeriesRefs) > 0 {
		aggParams := map[string]any{
			"metricRef":          ref.MetricRef,
			"startTime":          startParam,
			"endTime":            endParam,
			"targetBuckets":      heatmapBucketTarget,
			"seriesRefs":         visibleSeriesRefs,
			"quantiles":          defaultHistogramQuantiles,
			"tzOffsetNs":         tzOffsetNs,
			"viewBuckets":        scalarViewBuckets,
			"selectedSeriesRefs": []string{},
		}
		if tzName != "" {
			aggParams["tzName"] = tzName
		}
		if ab, _, aerr := r.ds.ReadArrow(ctx, "getMetricAggregateView", aggParams); aerr == nil {
			aggregateBytes = ab
		} else if !isNotFoundError(aerr) {
			block.Notice = appendNotice(block.Notice, fmt.Sprintf("Metric aggregate view unavailable: %v.", aerr))
		}
		summaryParams := map[string]any{
			"metricRef":     ref.MetricRef,
			"startTime":     startParam,
			"endTime":       endParam,
			"targetBuckets": int64(1),
			"seriesRefs":    visibleSeriesRefs,
			"quantiles":     defaultHistogramQuantiles,
			"tzOffsetNs":    tzOffsetNs,
			"viewBuckets":   int64(0),
		}
		if tzName != "" {
			summaryParams["tzName"] = tzName
		}
		if sb, _, serr := r.ds.ReadArrow(ctx, "getMetricAggregateView", summaryParams); serr == nil {
			aggregateSummaryBytes = sb
		} else if !isNotFoundError(serr) {
			block.Notice = appendNotice(block.Notice, fmt.Sprintf("Metric aggregate summary unavailable: %v.", serr))
		}
	} else if !isHistogram && len(visibleSeriesRefs) >= 2 {
		aggParams := map[string]any{
			"metricRef":          ref.MetricRef,
			"startTime":          startParam,
			"endTime":            endParam,
			"targetBuckets":      heatmapBucketTarget,
			"seriesRefs":         visibleSeriesRefs,
			"quantiles":          defaultHistogramQuantiles,
			"tzOffsetNs":         tzOffsetNs,
			"viewBuckets":        scalarViewBuckets,
			"selectedSeriesRefs": []string{},
		}
		if tzName != "" {
			aggParams["tzName"] = tzName
		}
		if ab, _, aerr := r.ds.ReadArrow(ctx, "getMetricAggregateView", aggParams); aerr == nil {
			aggregateBytes = ab
		} else if !isNotFoundError(aerr) {
			block.Notice = appendNotice(block.Notice, fmt.Sprintf("Metric aggregate view unavailable: %v.", aerr))
		}
	}

	totalEncoded := base64.StdEncoding.EncodedLen(len(metricBytes)) +
		base64.StdEncoding.EncodedLen(len(aggregateBytes)) +
		base64.StdEncoding.EncodedLen(len(aggregateSummaryBytes))

	temporality := temporalityLabel(meta.MetricType, meta.AggregationTemporalityCode)
	serviceName := extractServiceName(meta.Resource.Attributes)
	data := &MetricChartBlockData{
		MetricRef:              ref.MetricRef,
		Name:                   meta.Name,
		Description:            meta.Description,
		Unit:                   meta.Unit,
		MetricType:             meta.MetricType,
		AggregationTemporality: temporality,
		IsMonotonic:            meta.IsMonotonic,
		ServiceName:            serviceName,
		SeriesCount:            len(meta.Series),
		VisibleSeriesCount:     len(visibleSeriesRefs),
		DatapointCount:         totalDatapoints,
	}

	if totalEncoded <= *remainingInline {
		data.Encoding = EncodingArrowBase64
		data.MetricFrame = base64.StdEncoding.EncodeToString(metricBytes)
		if len(aggregateBytes) > 0 {
			data.AggregateFrame = base64.StdEncoding.EncodeToString(aggregateBytes)
		}
		if len(aggregateSummaryBytes) > 0 {
			data.AggregateSummaryFrame = base64.StdEncoding.EncodeToString(aggregateSummaryBytes)
		}
		*remainingInline -= totalEncoded
	} else {
		data.Encoding = EncodingArrowHandle
		metricHandleID, err := r.cache.Put(metricBytes)
		if err != nil {
			block.Status = StatusError
			block.Notice = err.Error()
			block.Summary = fmt.Sprintf("%s: error (%s)", meta.Name, err.Error())
			return block
		}
		data.MetricHandleID = metricHandleID
		if len(aggregateBytes) > 0 {
			aggHandleID, err := r.cache.Put(aggregateBytes)
			if err != nil {
				block.Status = StatusError
				block.Notice = err.Error()
				block.Summary = fmt.Sprintf("%s: error (%s)", meta.Name, err.Error())
				return block
			}
			data.AggregateHandleID = aggHandleID
		}
		if len(aggregateSummaryBytes) > 0 {
			summaryHandleID, err := r.cache.Put(aggregateSummaryBytes)
			if err != nil {
				block.Status = StatusError
				block.Notice = err.Error()
				block.Summary = fmt.Sprintf("%s: error (%s)", meta.Name, err.Error())
				return block
			}
			data.AggregateSummaryHandleID = summaryHandleID
		}
	}

	block.Status = StatusOK
	block.MetricChart = data
	block.Summary = formatMetricSummary(data, spec.MetricOverlay)
	return block
}

func (r *Resolver) resolveEvalPareto(
	ctx context.Context,
	blockID string,
	spec *BlockSpec,
	remainingInline *int,
) ResolvedBlock {
	ref := spec.EvalParetoRef
	block := ResolvedBlock{
		ID:      blockID,
		Kind:    KindEvalPareto,
		Title:   spec.Title,
		Note:    spec.Note,
		Tone:    spec.Tone,
		Overlay: optionalOverlay(spec.EvalParetoOverlay),
	}

	var startParam, endParam, datasetsParam any
	if ref.StartTime != "" {
		startParam = ref.StartTime
	}
	if ref.EndTime != "" {
		endParam = ref.EndTime
	}
	if len(ref.Datasets) > 0 {
		datasetsParam = ref.Datasets
	}
	limitParam := int64(DefaultEvalParetoLimit)
	if ref.Limit != nil {
		limitParam = int64(*ref.Limit)
	}

	runsBytes, numRows, err := r.ds.ReadArrow(ctx, "searchEvalRunSummaries", []any{
		startParam,
		endParam,
		nil,
		datasetsParam,
		limitParam,
		nil,
	})
	if err != nil {
		if isNotFoundError(err) {
			block.Status = StatusEmpty
			block.Notice = "No evaluation runs matched the requested filters."
			block.Summary = "Eval pareto: no runs found"
			return block
		}
		block.Status = StatusError
		block.Notice = err.Error()
		block.Summary = fmt.Sprintf("Eval pareto: error (%s)", err.Error())
		return block
	}
	if numRows == 0 {
		block.Status = StatusEmpty
		block.Notice = "No evaluation runs matched the requested filters."
		block.Summary = "Eval pareto: no runs found"
		return block
	}

	data := &EvalParetoBlockData{
		RunCount: numRows,
		Datasets: ref.Datasets,
		RunIDs:   ref.RunIDs,
	}
	encodedLen := base64.StdEncoding.EncodedLen(len(runsBytes))
	if encodedLen <= *remainingInline {
		data.Encoding = EncodingArrowBase64
		data.RunsFrame = base64.StdEncoding.EncodeToString(runsBytes)
		*remainingInline -= encodedLen
	} else {
		data.Encoding = EncodingArrowHandle
		runsHandleID, err := r.cache.Put(runsBytes)
		if err != nil {
			block.Status = StatusError
			block.Notice = err.Error()
			block.Summary = fmt.Sprintf("Eval pareto: error (%s)", err.Error())
			return block
		}
		data.RunsHandleID = runsHandleID
	}

	block.Status = StatusOK
	block.EvalPareto = data
	block.Summary = formatEvalParetoSummary(data, spec.EvalParetoOverlay)
	return block
}

func (r *Resolver) resolveEvalRunTree(
	ctx context.Context,
	blockID string,
	spec *BlockSpec,
	remainingInline *int,
) ResolvedBlock {
	ref := spec.EvalRunTreeRef
	block := ResolvedBlock{
		ID:      blockID,
		Kind:    KindEvalRunTree,
		Title:   spec.Title,
		Note:    spec.Note,
		Tone:    spec.Tone,
		Overlay: optionalOverlay(spec.EvalRunTreeOverlay),
	}

	baseBytes, baseRows, err := r.ds.ReadArrow(ctx, "getEvalRunView", []any{ref.BaseRunID, nil})
	if err != nil {
		if isNotFoundError(err) {
			block.Status = StatusEmpty
			block.Notice = fmt.Sprintf("Evaluation run %s was not found in the active session. Call discover_telemetry to list valid evaluation run IDs.", shortID(ref.BaseRunID))
			block.Summary = fmt.Sprintf("Eval run %s: not found", shortID(ref.BaseRunID))
			return block
		}
		block.Status = StatusError
		block.Notice = err.Error()
		block.Summary = fmt.Sprintf("Eval run %s: error (%s)", shortID(ref.BaseRunID), err.Error())
		return block
	}
	if baseRows == 0 {
		block.Status = StatusEmpty
		block.Notice = fmt.Sprintf("Evaluation run %s has no rows in the active session.", shortID(ref.BaseRunID))
		block.Summary = fmt.Sprintf("Eval run %s: not found", shortID(ref.BaseRunID))
		return block
	}

	type loadedRunFrame struct {
		runID string
		bytes []byte
	}
	loaded := make([]loadedRunFrame, 0, 1+len(ref.CompareRunIDs))
	loaded = append(loaded, loadedRunFrame{runID: ref.BaseRunID, bytes: baseBytes})
	totalEncoded := base64.StdEncoding.EncodedLen(len(baseBytes))
	resolvedCompareIDs := make([]string, 0, len(ref.CompareRunIDs))
	missingCompareIDs := make([]string, 0)

	for _, compareID := range ref.CompareRunIDs {
		cmpBytes, cmpRows, cmpErr := r.ds.ReadArrow(ctx, "getEvalRunView", []any{compareID, nil})
		if cmpErr != nil {
			if isNotFoundError(cmpErr) {
				missingCompareIDs = append(missingCompareIDs, shortID(compareID))
				continue
			}
			block.Status = StatusError
			block.Notice = cmpErr.Error()
			block.Summary = fmt.Sprintf("Eval run %s: error (%s)", shortID(ref.BaseRunID), cmpErr.Error())
			return block
		}
		if cmpRows == 0 {
			missingCompareIDs = append(missingCompareIDs, shortID(compareID))
			continue
		}
		loaded = append(loaded, loadedRunFrame{runID: compareID, bytes: cmpBytes})
		resolvedCompareIDs = append(resolvedCompareIDs, compareID)
		totalEncoded += base64.StdEncoding.EncodedLen(len(cmpBytes))
	}

	frames := make([]EvalRunFrame, len(loaded))
	encoding := EncodingArrowHandle
	if totalEncoded <= *remainingInline {
		encoding = EncodingArrowBase64
		for i, entry := range loaded {
			frames[i] = EvalRunFrame{
				RunID: entry.runID,
				Frame: base64.StdEncoding.EncodeToString(entry.bytes),
			}
		}
		*remainingInline -= totalEncoded
	} else {
		for i, entry := range loaded {
			handleID, err := r.cache.Put(entry.bytes)
			if err != nil {
				block.Status = StatusError
				block.Notice = err.Error()
				block.Summary = fmt.Sprintf("Eval run %s: error (%s)", shortID(ref.BaseRunID), err.Error())
				return block
			}
			frames[i] = EvalRunFrame{
				RunID:    entry.runID,
				HandleID: handleID,
			}
		}
	}

	data := &EvalRunTreeBlockData{
		BaseRunID: ref.BaseRunID,
		Encoding:  encoding,
		RunFrames: frames,
	}
	if len(resolvedCompareIDs) > 0 {
		data.CompareRunIDs = resolvedCompareIDs
	}

	block.Status = StatusOK
	if len(missingCompareIDs) > 0 {
		block.Notice = fmt.Sprintf("Comparison runs not found: %s.", strings.Join(missingCompareIDs, ", "))
	}
	block.EvalRunTree = data
	block.Summary = formatEvalRunTreeSummary(data, spec.EvalRunTreeOverlay)
	return block
}

func (r *Resolver) resolveEvalStepChart(
	ctx context.Context,
	blockID string,
	spec *BlockSpec,
	remainingInline *int,
) ResolvedBlock {
	ref := spec.EvalStepChartRef
	block := ResolvedBlock{
		ID:      blockID,
		Kind:    KindEvalStepChart,
		Title:   spec.Title,
		Note:    spec.Note,
		Tone:    spec.Tone,
		Overlay: optionalOverlay(spec.EvalStepChartOverlay),
	}

	caseBytes, numRows, err := r.ds.ReadArrow(ctx, "getEvalCase", []any{ref.RunIDs, ref.CaseID})
	if err != nil {
		if isNotFoundError(err) {
			block.Status = StatusEmpty
			block.Notice = fmt.Sprintf("Evaluation case %s was not found across the requested runs. Inspect eval_cases via query_telemetry for valid case IDs.", ref.CaseID)
			block.Summary = fmt.Sprintf("Eval case %s: not found", ref.CaseID)
			return block
		}
		block.Status = StatusError
		block.Notice = err.Error()
		block.Summary = fmt.Sprintf("Eval case %s: error (%s)", ref.CaseID, err.Error())
		return block
	}
	if numRows == 0 {
		block.Status = StatusEmpty
		block.Notice = fmt.Sprintf("Evaluation case %s has no rows across the requested runs.", ref.CaseID)
		block.Summary = fmt.Sprintf("Eval case %s: not found", ref.CaseID)
		return block
	}

	data := &EvalStepChartBlockData{
		RunIDs: ref.RunIDs,
		CaseID: ref.CaseID,
	}
	encodedLen := base64.StdEncoding.EncodedLen(len(caseBytes))
	if encodedLen <= *remainingInline {
		data.Encoding = EncodingArrowBase64
		data.CaseFrame = base64.StdEncoding.EncodeToString(caseBytes)
		*remainingInline -= encodedLen
	} else {
		data.Encoding = EncodingArrowHandle
		caseHandleID, err := r.cache.Put(caseBytes)
		if err != nil {
			block.Status = StatusError
			block.Notice = err.Error()
			block.Summary = fmt.Sprintf("Eval case %s: error (%s)", ref.CaseID, err.Error())
			return block
		}
		data.CaseHandleID = caseHandleID
	}

	block.Status = StatusOK
	block.EvalStepChart = data
	block.Summary = formatEvalStepChartSummary(data, spec.EvalStepChartOverlay)
	return block
}

func temporalityLabel(metricType string, code int) string {
	if metricType == "Gauge" || code == 0 {
		return ""
	}
	switch code {
	case 1:
		return "Delta"
	case 2:
		return "Cumulative"
	default:
		return "Unspecified"
	}
}

func extractServiceName(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	if strings.HasPrefix(trimmed, "[") {
		var entries []struct {
			Key   string `json:"key"`
			Value any    `json:"value"`
		}
		if json.Unmarshal(raw, &entries) == nil {
			for _, entry := range entries {
				if entry.Key == "service.name" {
					return attributeStringValue(entry.Value)
				}
			}
		}
		return ""
	}
	var attrs map[string]any
	if json.Unmarshal(raw, &attrs) == nil {
		if val, ok := attrs["service.name"]; ok {
			return attributeStringValue(val)
		}
	}
	return ""
}

func attributeStringValue(raw any) string {
	if raw == nil {
		return ""
	}
	if s, ok := raw.(string); ok {
		return strings.TrimSpace(s)
	}
	if obj, ok := raw.(map[string]any); ok {
		for _, k := range []string{"value", "stringValue"} {
			if s, ok := obj[k].(string); ok {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func formatMetricSummary(data *MetricChartBlockData, overlay *MetricChartOverlay) string {
	qualifiers := []string{data.MetricType}
	if data.AggregationTemporality != "" {
		qualifiers = append(qualifiers, data.AggregationTemporality)
	}
	if data.Unit != "" {
		qualifiers = append(qualifiers, data.Unit)
	}
	parts := []string{fmt.Sprintf("%s (%s)", data.Name, strings.Join(qualifiers, ", "))}
	if data.ServiceName != "" {
		parts = append(parts, data.ServiceName)
	}
	if data.SeriesCount > 0 {
		parts = append(parts, fmt.Sprintf("%d series", data.SeriesCount))
	}
	if data.DatapointCount > 0 {
		parts = append(parts, fmt.Sprintf("%d datapoints", data.DatapointCount))
	}
	if overlay != nil && overlay.View != "" {
		parts = append(parts, fmt.Sprintf("view: %s", overlay.View))
	}
	return strings.Join(parts, ", ")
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

func formatEvalParetoSummary(data *EvalParetoBlockData, overlay *EvalParetoOverlay) string {
	runWord := "runs"
	if data.RunCount == 1 {
		runWord = "run"
	}
	parts := []string{fmt.Sprintf("Eval pareto: %d %s", data.RunCount, runWord)}
	if len(data.Datasets) > 0 {
		parts = append(parts, fmt.Sprintf("datasets: %s", strings.Join(data.Datasets, ", ")))
	}
	if len(data.RunIDs) > 0 {
		parts = append(parts, fmt.Sprintf("%d filtered", len(data.RunIDs)))
	}
	if overlay != nil {
		if overlay.YMetric != "" || overlay.XMetric != "" {
			yLabel := string(overlay.YMetric)
			if yLabel == "" {
				yLabel = "passPowK"
			}
			xLabel := string(overlay.XMetric)
			if xLabel == "" {
				xLabel = "cost"
			}
			parts = append(parts, fmt.Sprintf("%s vs %s", yLabel, xLabel))
		}
		if overlay.XScaleMode != "" {
			parts = append(parts, fmt.Sprintf("xScale: %s", overlay.XScaleMode))
		}
		if len(overlay.HighlightRunIDs) > 0 {
			parts = append(parts, fmt.Sprintf("%d highlighted", len(overlay.HighlightRunIDs)))
		}
		if overlay.BaseRunID != "" {
			parts = append(parts, fmt.Sprintf("base: %s", shortID(overlay.BaseRunID)))
		}
	}
	return strings.Join(parts, ", ")
}

func formatEvalRunTreeSummary(data *EvalRunTreeBlockData, overlay *EvalRunTreeOverlay) string {
	parts := []string{fmt.Sprintf("Eval run %s", shortID(data.BaseRunID))}
	if len(data.CompareRunIDs) > 0 {
		word := "runs"
		if len(data.CompareRunIDs) == 1 {
			word = "run"
		}
		parts = append(parts, fmt.Sprintf("compared with %d %s", len(data.CompareRunIDs), word))
	}
	if overlay != nil {
		if overlay.FailedOnly {
			parts = append(parts, "failed only")
		}
		if len(overlay.Outcomes) > 0 {
			labels := make([]string, len(overlay.Outcomes))
			for i, outcome := range overlay.Outcomes {
				labels[i] = string(outcome)
			}
			parts = append(parts, fmt.Sprintf("outcomes: %s", strings.Join(labels, ", ")))
		}
		if overlay.FocusCaseID != "" {
			parts = append(parts, fmt.Sprintf("focus: %s", overlay.FocusCaseID))
		}
	}
	return strings.Join(parts, ", ")
}

func formatEvalStepChartSummary(data *EvalStepChartBlockData, overlay *EvalStepChartOverlay) string {
	runWord := "runs"
	if len(data.RunIDs) == 1 {
		runWord = "run"
	}
	parts := []string{fmt.Sprintf("Eval case %s", data.CaseID), fmt.Sprintf("%d %s", len(data.RunIDs), runWord)}
	if overlay != nil {
		if overlay.Metric != "" {
			parts = append(parts, fmt.Sprintf("metric: %s", overlay.Metric))
		}
		if overlay.ActiveStepIndex != nil {
			parts = append(parts, fmt.Sprintf("step %d", *overlay.ActiveStepIndex))
		}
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
	return errors.Is(err, ErrNotFound)
}

func (r *Resolver) defaultOverviewWindowNs(ctx context.Context, signal OverviewBubbleSignal) (string, string) {
	raw, err := r.ds.CallRPC(ctx, "getStats", []any{})
	if err != nil {
		return "", ""
	}
	var stats discoverStatsPayload
	if json.Unmarshal(raw, &stats) != nil {
		return "", ""
	}
	parsePtr := func(p *string) uint64 {
		if p == nil {
			return 0
		}
		ns, err := strconv.ParseUint(strings.TrimSpace(*p), 10, 64)
		if err != nil {
			return 0
		}
		return ns
	}
	var latest uint64
	switch signal {
	case OverviewSignalTraces:
		if stats.Traces != nil {
			latest = parsePtr(stats.Traces.LastReceived)
		}
	case OverviewSignalLogs:
		if stats.Logs != nil {
			latest = parsePtr(stats.Logs.LastReceived)
		}
	case OverviewSignalMetrics:
		if stats.Metrics != nil {
			latest = parsePtr(stats.Metrics.LastReceived)
		}
	default:
		if stats.Traces != nil {
			latest = max(latest, parsePtr(stats.Traces.LastReceived))
		}
		if stats.Logs != nil {
			latest = max(latest, parsePtr(stats.Logs.LastReceived))
		}
		if stats.Metrics != nil {
			latest = max(latest, parsePtr(stats.Metrics.LastReceived))
		}
	}
	if latest == 0 {
		return "", ""
	}
	return strconv.FormatUint(saturatingSubNs(latest, uint64(time.Hour)), 10), strconv.FormatUint(latest, 10)
}

func serviceFieldQueryNode(fieldName, serviceName string) map[string]any {
	return map[string]any{
		"id":   "mcp-service",
		"type": "condition",
		"query": map[string]any{
			"field": map[string]any{
				"name":        fieldName,
				"searchScope": "field",
				"type":        "string",
			},
			"fieldOperator": "=",
			"value":         serviceName,
		},
	}
}

func metricServiceAttrQueryNode(serviceName string) map[string]any {
	return map[string]any{
		"id":   "mcp-service",
		"type": "condition",
		"query": map[string]any{
			"field": map[string]any{
				"name":           "service.name",
				"searchScope":    "attribute",
				"attributeScope": "resource",
				"type":           "string",
			},
			"fieldOperator": "=",
			"value":         serviceName,
		},
	}
}

func (r *Resolver) resolveOverviewBubble(
	ctx context.Context,
	blockID string,
	spec *BlockSpec,
) ResolvedBlock {
	ref := spec.OverviewBubbleRef
	block := ResolvedBlock{
		ID:     blockID,
		Kind:   KindOverviewBubble,
		Title:  spec.Title,
		Note:   spec.Note,
		Tone:   spec.Tone,
		Status: StatusOK,
	}

	startStr, endStr := ref.StartTime, ref.EndTime
	if startStr == "" && endStr == "" {
		startStr, endStr = r.defaultOverviewWindowNs(ctx, ref.Signal)
	}
	opts := map[string]any{}
	if startStr != "" {
		opts["startTime"] = startStr
	}
	if endStr != "" {
		opts["endTime"] = endStr
	}

	var method string
	switch ref.Signal {
	case OverviewSignalHome:
		method = "getHomeOverview"
		if ref.ServiceName != "" {
			opts["serviceName"] = ref.ServiceName
		}
	case OverviewSignalTraces:
		method = "getTracesOverview"
		if ref.ServiceName != "" {
			opts["query"] = serviceFieldQueryNode("serviceName", ref.ServiceName)
		}
	case OverviewSignalLogs:
		method = "getLogsOverview"
		if ref.ServiceName != "" {
			opts["query"] = serviceFieldQueryNode("serviceName", ref.ServiceName)
		}
	case OverviewSignalMetrics:
		method = "getMetricsOverview"
		if ref.ServiceName != "" {
			opts["query"] = metricServiceAttrQueryNode(ref.ServiceName)
		}
	}

	raw, err := r.ds.CallRPC(ctx, method, []any{opts})
	if err != nil {
		block.Status = StatusError
		block.Notice = err.Error()
		block.Summary = fmt.Sprintf("%s overview: error (%s)", ref.Signal, err.Error())
		return block
	}

	var envelope struct {
		Buckets []json.RawMessage `json:"buckets"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		block.Status = StatusError
		block.Notice = fmt.Sprintf("failed to decode %s overview: %v", ref.Signal, err)
		block.Summary = fmt.Sprintf("%s overview: decode error", ref.Signal)
		return block
	}
	bucketCount := len(envelope.Buckets)
	if bucketCount == 0 {
		block.Status = StatusEmpty
		block.Notice = fmt.Sprintf("No %s telemetry found in the requested time range. Call discover_telemetry to inspect stored time bounds.", ref.Signal)
		block.Summary = fmt.Sprintf("%s overview: no buckets", ref.Signal)
		return block
	}

	block.OverviewBubble = &OverviewBubbleBlockData{
		Signal:      ref.Signal,
		ServiceName: ref.ServiceName,
		BucketCount: bucketCount,
		Overview:    raw,
	}
	label := strings.ToUpper(string(ref.Signal[:1])) + string(ref.Signal[1:])
	if ref.ServiceName != "" {
		block.Summary = fmt.Sprintf("%s overview (%s): %d buckets", label, ref.ServiceName, bucketCount)
	} else {
		block.Summary = fmt.Sprintf("%s overview: %d buckets", label, bucketCount)
	}
	return block
}

func (r *Resolver) resolveServiceMap(
	ctx context.Context,
	blockID string,
	spec *BlockSpec,
) ResolvedBlock {
	ref := spec.ServiceMapRef
	block := ResolvedBlock{
		ID:      blockID,
		Kind:    KindServiceMap,
		Title:   spec.Title,
		Note:    spec.Note,
		Tone:    spec.Tone,
		Overlay: optionalOverlay(spec.ServiceMapOverlay),
		Status:  StatusOK,
	}

	maxNodes := DefaultServiceMapNodes
	if ref.MaxNodes != nil && *ref.MaxNodes > 0 {
		maxNodes = *ref.MaxNodes
	}
	startStr, endStr := ref.StartTime, ref.EndTime
	if startStr == "" && endStr == "" {
		startStr, endStr = r.defaultOverviewWindowNs(ctx, OverviewSignalHome)
	}

	var q discovery.Query
	if startStr != "" {
		q.StartTime = &startStr
	}
	if endStr != "" {
		q.EndTime = &endStr
	}
	var builder discovery.Builder
	sqlText := builder.Inline(builder.Services(q))
	raw, err := r.ds.CallRPC(ctx, "query", map[string]any{
		"sql":   sqlText,
		"limit": uint64(200),
	})
	if err != nil {
		block.Status = StatusError
		block.Notice = err.Error()
		block.Summary = fmt.Sprintf("Service map: error (%s)", err.Error())
		return block
	}
	res, err := decodeQueryResult(raw)
	if err != nil {
		block.Status = StatusError
		block.Notice = fmt.Sprintf("failed to decode service list: %v", err)
		block.Summary = "Service map: decode error"
		return block
	}

	allNodes := make([]ServiceMapNode, 0, len(res.Rows))
	nodeByID := make(map[string]ServiceMapNode, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) != 1 || row[0] == nil {
			continue
		}
		entryRaw, merr := json.Marshal(row[0])
		if merr != nil {
			continue
		}
		var node ServiceMapNode
		if json.Unmarshal(entryRaw, &node) != nil || node.ServiceIdentity == "" {
			continue
		}
		allNodes = append(allNodes, node)
		nodeByID[node.ServiceIdentity] = node
	}
	if len(allNodes) == 0 {
		block.Status = StatusEmpty
		block.Notice = "No services found in the requested time range. Call discover_telemetry to inspect stored time bounds."
		block.Summary = "Service map: no services"
		return block
	}

	sortNodes := func(nodes []ServiceMapNode) {
		sort.Slice(nodes, func(i, j int) bool {
			errI := nodes[i].ErrorSpanCount + nodes[i].ErrorLogCount
			errJ := nodes[j].ErrorSpanCount + nodes[j].ErrorLogCount
			if errI != errJ {
				return errI > errJ
			}
			totI := nodes[i].SpanCount + nodes[i].LogCount + nodes[i].DataPointCount
			totJ := nodes[j].SpanCount + nodes[j].LogCount + nodes[j].DataPointCount
			if totI != totJ {
				return totI > totJ
			}
			return nodes[i].ServiceName < nodes[j].ServiceName
		})
	}

	fetchConnections := func(serviceID string) []ServiceMapEdge {
		opts := map[string]any{
			"kind":            "connections",
			"serviceIdentity": serviceID,
			"limit":           200,
		}
		if startStr != "" {
			opts["startTime"] = startStr
		}
		if endStr != "" {
			opts["endTime"] = endStr
		}
		connRaw, connErr := r.ds.CallRPC(ctx, "discoverTelemetry", map[string]any{"options": opts})
		if connErr != nil {
			return nil
		}
		var page struct {
			Rows [][]json.RawMessage `json:"rows"`
		}
		if json.Unmarshal(connRaw, &page) != nil {
			return nil
		}
		edges := make([]ServiceMapEdge, 0, len(page.Rows))
		for _, row := range page.Rows {
			if len(row) != 1 {
				continue
			}
			var rawEdge struct {
				Source struct {
					ServiceIdentity  string `json:"serviceIdentity"`
					ServiceNamespace string `json:"serviceNamespace"`
					ServiceName      string `json:"serviceName"`
				} `json:"source"`
				Target struct {
					ServiceIdentity  string `json:"serviceIdentity"`
					ServiceNamespace string `json:"serviceNamespace"`
					ServiceName      string `json:"serviceName"`
				} `json:"target"`
				SpanCount      uint64 `json:"spanCount"`
				TraceCount     uint64 `json:"traceCount"`
				ErrorSpanCount uint64 `json:"errorSpanCount"`
			}
			if json.Unmarshal(row[0], &rawEdge) != nil || rawEdge.Source.ServiceIdentity == "" || rawEdge.Target.ServiceIdentity == "" {
				continue
			}
			srcNode, ok := nodeByID[rawEdge.Source.ServiceIdentity]
			if !ok {
				srcNode = ServiceMapNode{
					ServiceIdentity:  rawEdge.Source.ServiceIdentity,
					ServiceNamespace: rawEdge.Source.ServiceNamespace,
					ServiceName:      rawEdge.Source.ServiceName,
				}
			}
			dstNode, ok := nodeByID[rawEdge.Target.ServiceIdentity]
			if !ok {
				dstNode = ServiceMapNode{
					ServiceIdentity:  rawEdge.Target.ServiceIdentity,
					ServiceNamespace: rawEdge.Target.ServiceNamespace,
					ServiceName:      rawEdge.Target.ServiceName,
				}
			}
			edges = append(edges, ServiceMapEdge{
				Source:         srcNode,
				Target:         dstNode,
				SpanCount:      rawEdge.SpanCount,
				TraceCount:     rawEdge.TraceCount,
				ErrorSpanCount: rawEdge.ErrorSpanCount,
			})
		}
		return edges
	}

	selectedSet := make(map[string]bool, maxNodes)
	selected := make([]ServiceMapNode, 0, min(len(allNodes), maxNodes))
	edgeMap := make(map[string]ServiceMapEdge)

	addNode := func(n ServiceMapNode) bool {
		if selectedSet[n.ServiceIdentity] {
			return true
		}
		if len(selected) >= maxNodes {
			return false
		}
		selectedSet[n.ServiceIdentity] = true
		selected = append(selected, n)
		return true
	}

	fetchAllConnections := func(serviceIDs []string) [][]ServiceMapEdge {
		results := make([][]ServiceMapEdge, len(serviceIDs))
		if len(serviceIDs) == 0 {
			return results
		}
		workers := min(len(serviceIDs), maxServiceMapConcurrency)
		jobs := make(chan int, len(serviceIDs))
		for i := range serviceIDs {
			jobs <- i
		}
		close(jobs)
		var wg sync.WaitGroup
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				for idx := range jobs {
					results[idx] = fetchConnections(serviceIDs[idx])
				}
			}()
		}
		wg.Wait()
		return results
	}

	if ref.ServiceName != "" {
		var matches []ServiceMapNode
		for _, n := range allNodes {
			if strings.EqualFold(n.ServiceName, ref.ServiceName) || n.ServiceIdentity == ref.ServiceName {
				matches = append(matches, n)
			}
		}
		if len(matches) == 0 {
			block.Status = StatusEmpty
			block.Notice = fmt.Sprintf("Service %q was not found in the requested time range. Call discover_telemetry to list available services.", ref.ServiceName)
			block.Summary = fmt.Sprintf("Service map (%s): not found", ref.ServiceName)
			return block
		}
		for _, m := range matches {
			addNode(m)
		}
		matchIDs := make([]string, 0, len(matches))
		for _, m := range matches {
			if selectedSet[m.ServiceIdentity] {
				matchIDs = append(matchIDs, m.ServiceIdentity)
			}
		}
		for _, connList := range fetchAllConnections(matchIDs) {
			for _, edge := range connList {
				if !selectedSet[edge.Source.ServiceIdentity] && !selectedSet[edge.Target.ServiceIdentity] {
					continue
				}
				srcAdded := selectedSet[edge.Source.ServiceIdentity]
				dstAdded := selectedSet[edge.Target.ServiceIdentity]
				if !srcAdded && !dstAdded {
					continue
				}
				needed := 0
				if !srcAdded {
					needed++
				}
				if !dstAdded {
					needed++
				}
				if len(selected)+needed > maxNodes {
					continue
				}
				addNode(edge.Source)
				addNode(edge.Target)
				key := edge.Source.ServiceIdentity + "\x00" + edge.Target.ServiceIdentity
				edgeMap[key] = edge
			}
		}
	} else {
		sortNodes(allNodes)
		for _, n := range allNodes {
			if !addNode(n) {
				break
			}
		}
		selectedIDs := make([]string, len(selected))
		for i, n := range selected {
			selectedIDs[i] = n.ServiceIdentity
		}
		for _, connList := range fetchAllConnections(selectedIDs) {
			for _, edge := range connList {
				if selectedSet[edge.Source.ServiceIdentity] && selectedSet[edge.Target.ServiceIdentity] {
					key := edge.Source.ServiceIdentity + "\x00" + edge.Target.ServiceIdentity
					edgeMap[key] = edge
				}
			}
		}
	}

	edges := make([]ServiceMapEdge, 0, len(edgeMap))
	for _, e := range edgeMap {
		edges = append(edges, e)
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].ErrorSpanCount != edges[j].ErrorSpanCount {
			return edges[i].ErrorSpanCount > edges[j].ErrorSpanCount
		}
		if edges[i].SpanCount != edges[j].SpanCount {
			return edges[i].SpanCount > edges[j].SpanCount
		}
		if edges[i].Source.ServiceName != edges[j].Source.ServiceName {
			return edges[i].Source.ServiceName < edges[j].Source.ServiceName
		}
		if edges[i].Source.ServiceIdentity != edges[j].Source.ServiceIdentity {
			return edges[i].Source.ServiceIdentity < edges[j].Source.ServiceIdentity
		}
		if edges[i].Target.ServiceName != edges[j].Target.ServiceName {
			return edges[i].Target.ServiceName < edges[j].Target.ServiceName
		}
		return edges[i].Target.ServiceIdentity < edges[j].Target.ServiceIdentity
	})

	truncated := len(allNodes) > len(selected)
	block.ServiceMap = &ServiceMapBlockData{
		Services:      selected,
		Connections:   edges,
		TotalServices: len(allNodes),
		Truncated:     truncated,
		ScopedService: ref.ServiceName,
	}
	if truncated {
		block.Summary = fmt.Sprintf("Service map: showing %d of %d observed services, %d dependencies", len(selected), len(allNodes), len(edges))
	} else {
		block.Summary = fmt.Sprintf("Service map: %d observed services, %d dependencies", len(selected), len(edges))
	}
	return block
}
