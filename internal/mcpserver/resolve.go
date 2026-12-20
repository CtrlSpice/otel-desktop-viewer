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

const (
	metricBucketTarget       int64 = 500
	heatmapBucketTarget      int64 = 100
	scalarViewBuckets        int64 = 120
	defaultVisibleTimeseries       = 10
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
	tzName         string
	tzOffsetNs     int64
}

func (r *Resolver) SetTimezone(tzName string, tzOffsetNs int64) {
	r.tzName = strings.TrimSpace(tzName)
	r.tzOffsetNs = tzOffsetNs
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
		Overlay: spec.TraceOverlay,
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
		Overlay: spec.MetricOverlay,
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

	viewParams := map[string]any{
		"metricRef":            ref.MetricRef,
		"startTime":            startParam,
		"endTime":              endParam,
		"targetBuckets":        metricBucketTarget,
		"tzOffsetNs":           r.tzOffsetNs,
		"viewBuckets":          scalarViewBuckets,
		"sparklineBuckets":     int64(0),
		"datapointSeriesRefs":  visibleSeriesRefs,
		"datapointSeriesLimit": int64(len(visibleSeriesRefs)),
	}
	if r.tzName != "" {
		viewParams["tzName"] = r.tzName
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
			"tzOffsetNs":         r.tzOffsetNs,
			"viewBuckets":        scalarViewBuckets,
			"selectedSeriesRefs": []string{},
		}
		if r.tzName != "" {
			aggParams["tzName"] = r.tzName
		}
		if ab, _, aerr := r.ds.ReadArrow(ctx, "getMetricAggregateView", aggParams); aerr == nil {
			aggregateBytes = ab
		}
		summaryParams := map[string]any{
			"metricRef":     ref.MetricRef,
			"startTime":     startParam,
			"endTime":       endParam,
			"targetBuckets": int64(1),
			"seriesRefs":    visibleSeriesRefs,
			"quantiles":     defaultHistogramQuantiles,
			"tzOffsetNs":    r.tzOffsetNs,
			"viewBuckets":   int64(0),
		}
		if r.tzName != "" {
			summaryParams["tzName"] = r.tzName
		}
		if sb, _, serr := r.ds.ReadArrow(ctx, "getMetricAggregateView", summaryParams); serr == nil {
			aggregateSummaryBytes = sb
		}
	} else if !isHistogram && len(visibleSeriesRefs) >= 2 {
		aggParams := map[string]any{
			"metricRef":          ref.MetricRef,
			"startTime":          startParam,
			"endTime":            endParam,
			"targetBuckets":      heatmapBucketTarget,
			"seriesRefs":         visibleSeriesRefs,
			"quantiles":          defaultHistogramQuantiles,
			"tzOffsetNs":         r.tzOffsetNs,
			"viewBuckets":        scalarViewBuckets,
			"selectedSeriesRefs": []string{},
		}
		if r.tzName != "" {
			aggParams["tzName"] = r.tzName
		}
		if ab, _, aerr := r.ds.ReadArrow(ctx, "getMetricAggregateView", aggParams); aerr == nil {
			aggregateBytes = ab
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
		data.MetricHandleID = r.cache.Put(metricBytes)
		if len(aggregateBytes) > 0 {
			data.AggregateHandleID = r.cache.Put(aggregateBytes)
		}
		if len(aggregateSummaryBytes) > 0 {
			data.AggregateSummaryHandleID = r.cache.Put(aggregateSummaryBytes)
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
		Overlay: spec.EvalParetoOverlay,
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
		data.RunsHandleID = r.cache.Put(runsBytes)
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
		Overlay: spec.EvalRunTreeOverlay,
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
			frames[i] = EvalRunFrame{
				RunID:    entry.runID,
				HandleID: r.cache.Put(entry.bytes),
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
		Overlay: spec.EvalStepChartOverlay,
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
		data.CaseHandleID = r.cache.Put(caseBytes)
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
	if errors.Is(err, ErrNotFound) {
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "not found") || strings.Contains(lower, "does not exist")
}
