package mcpserver

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ValidationError carries a crisp error message plus a targeted recovery hint
// so an agent can fix malformed IR in one turn without reading full docs.
type ValidationError struct {
	Field   string
	Message string
	Hint    string
}

func (e *ValidationError) Error() string {
	if e.Hint == "" {
		return fmt.Sprintf("%s: %s", e.Field, e.Message)
	}
	return fmt.Sprintf("%s: %s. Hint: %s", e.Field, e.Message, e.Hint)
}

const (
	rootHint           = `expected {"version": 1, "title": "...", "mode": "stack"|"tabs", "blocks": [...]}. Allowed block kinds: "trace_waterfall", "metric_chart", "overview_bubble", "service_map", "eval_pareto", "eval_run_tree", "eval_step_chart"`
	traceWaterfallHint = `trace_waterfall expects ref: {"traceId": "<32-hex>", "includeLogs": bool?} and optional overlay: {"focusSpanId": "<16-hex>", "highlightSpanIds": ["<16-hex>", ...], "fields": ["<field-or-attr-key>", ...]} (at most 6 fields)`
	metricChartHint    = `metric_chart expects ref: {"metricRef": "<uuid>", "startTime": "<unix-ns-or-rfc3339>"?, "endTime": "<unix-ns-or-rfc3339>"?, "seriesRefs": ["<uuid>", ...]?} (at most 10 seriesRefs) and optional overlay: {"view": "values"|"rate"|"heatmap"|"histogram"}`
	overviewBubbleHint = `overview_bubble expects ref: {"signal": "home"|"traces"|"logs"|"metrics", "serviceName": "..."?, "startTime": "<unix-ns-or-rfc3339>"?, "endTime": "<unix-ns-or-rfc3339>"?}`
	serviceMapHint     = `service_map expects ref: {"serviceName": "..."?, "startTime": "<unix-ns-or-rfc3339>"?, "endTime": "<unix-ns-or-rfc3339>"?, "maxNodes": 1..24?} and optional overlay: {"focusService": "..."?, "orientation": "lr"|"tb"?}`
	evalParetoHint     = `eval_pareto expects ref: {"datasets": ["<name>", ...]?, "startTime": "<unix-ns-or-rfc3339>"?, "endTime": "<unix-ns-or-rfc3339>"?, "runIds": ["<uuid>", ...]?, "limit": 1..200?} and optional overlay: {"yMetric": "passPowK"|"passAt1"|"passAtK", "xMetric": "cost"|"tokens"|"duration", "xScaleMode": "linear"|"log", "highlightRunIds": ["<uuid>", ...]?, "baseRunId": "<uuid>"?}`
	evalRunTreeHint    = `eval_run_tree expects ref: {"baseRunId": "<uuid>", "compareRunIds": ["<uuid>", ...]?} (at most 21 compareRunIds) and optional overlay: {"failedOnly": bool?, "outcomes": ["regressed"|"improved"|"all_failed"|"all_passed", ...]?, "focusCaseId": "<case-id>"?}`
	evalStepChartHint  = `eval_step_chart expects ref: {"runIds": ["<uuid>", ...], "caseId": "<case-id>"} (1 to 22 runIds, caseId up to 256 chars) and optional overlay: {"metric": "tokens"|"cost", "activeStepIndex": 0..N?}`
	evalRunIDHint      = `call discover_telemetry (or query eval_experiments with query_telemetry) to find valid eval run UUIDs`
)

// DecodeAndValidateSpec strictly decodes raw JSON into an IllustrationSpec,
// rejecting unknown keys, nesting, raw styling props, and invalid IDs.
func DecodeAndValidateSpec(raw json.RawMessage) (*IllustrationSpec, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, &ValidationError{
			Field:   "spec",
			Message: "empty input",
			Hint:    rootHint,
		}
	}
	var spec IllustrationSpec
	if err := decodeStrictJSON(raw, &spec); err != nil {
		return nil, &ValidationError{
			Field:   "spec",
			Message: err.Error(),
			Hint:    rootHint,
		}
	}
	if err := validateSpec(&spec); err != nil {
		return nil, err
	}
	return &spec, nil
}

func decodeStrictJSON(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("unexpected trailing JSON value")
		}
		return err
	}
	return nil
}

func validateSpec(spec *IllustrationSpec) error {
	if spec.Version != IRVersion {
		return &ValidationError{
			Field:   "version",
			Message: fmt.Sprintf("unsupported version %d", spec.Version),
			Hint:    `set "version": 1`,
		}
	}
	spec.Title = strings.TrimSpace(spec.Title)
	if spec.Title == "" || len(spec.Title) > MaxTitleLength {
		return &ValidationError{
			Field:   "title",
			Message: fmt.Sprintf("must be 1 to %d characters", MaxTitleLength),
			Hint:    `provide a concise figure title`,
		}
	}
	switch spec.Mode {
	case "":
		spec.Mode = ModeStack
	case ModeStack, ModeTabs:
	default:
		return &ValidationError{
			Field:   "mode",
			Message: fmt.Sprintf("unsupported mode %q", spec.Mode),
			Hint:    `use "stack" or "tabs"`,
		}
	}
	if len(spec.Blocks) == 0 || len(spec.Blocks) > MaxBlocks {
		return &ValidationError{
			Field:   "blocks",
			Message: fmt.Sprintf("must contain 1 to %d blocks (got %d)", MaxBlocks, len(spec.Blocks)),
			Hint:    rootHint,
		}
	}
	for i := range spec.Blocks {
		if err := validateBlock(i, &spec.Blocks[i]); err != nil {
			return err
		}
	}
	return nil
}

func validateBlock(index int, block *BlockSpec) error {
	prefix := fmt.Sprintf("blocks[%d]", index)
	block.Title = strings.TrimSpace(block.Title)
	if len(block.Title) > MaxTitleLength {
		return &ValidationError{
			Field:   prefix + ".title",
			Message: fmt.Sprintf("exceeds %d characters", MaxTitleLength),
		}
	}
	block.Note = strings.TrimSpace(block.Note)
	if len(block.Note) > MaxNoteLength {
		return &ValidationError{
			Field:   prefix + ".note",
			Message: fmt.Sprintf("exceeds %d characters", MaxNoteLength),
		}
	}
	if !isValidTone(block.Tone) {
		return &ValidationError{
			Field:   prefix + ".tone",
			Message: fmt.Sprintf("unsupported tone %q", block.Tone),
			Hint:    `allowed tones: "neutral", "positive", "warning", "danger", "accent"`,
		}
	}
	if len(bytes.TrimSpace(block.Ref)) == 0 || string(bytes.TrimSpace(block.Ref)) == "null" {
		return &ValidationError{
			Field:   prefix + ".ref",
			Message: "missing ref object",
			Hint:    hintForKind(block.Kind),
		}
	}

	switch block.Kind {
	case KindTraceWaterfall:
		var ref TraceWaterfallRef
		if err := decodeStrictJSON(block.Ref, &ref); err != nil {
			return &ValidationError{
				Field:   prefix + ".ref",
				Message: err.Error(),
				Hint:    traceWaterfallHint,
			}
		}
		traceID, err := normalizeHexID(ref.TraceID, 32)
		if err != nil {
			return &ValidationError{
				Field:   prefix + ".ref.traceId",
				Message: err.Error(),
				Hint:    traceWaterfallHint,
			}
		}
		ref.TraceID = traceID
		block.TraceRef = &ref

		if len(bytes.TrimSpace(block.Overlay)) > 0 && string(bytes.TrimSpace(block.Overlay)) != "null" {
			var overlay TraceWaterfallOverlay
			if err := decodeStrictJSON(block.Overlay, &overlay); err != nil {
				return &ValidationError{
					Field:   prefix + ".overlay",
					Message: err.Error(),
					Hint:    traceWaterfallHint,
				}
			}
			if strings.TrimSpace(overlay.FocusSpanID) != "" {
				focusID, err := normalizeHexID(overlay.FocusSpanID, 16)
				if err != nil {
					return &ValidationError{
						Field:   prefix + ".overlay.focusSpanId",
						Message: err.Error(),
						Hint:    traceWaterfallHint,
					}
				}
				overlay.FocusSpanID = focusID
			}
			if len(overlay.HighlightSpanIDs) > MaxHighlightSpans {
				return &ValidationError{
					Field:   prefix + ".overlay.highlightSpanIds",
					Message: fmt.Sprintf("at most %d highlightSpanIds allowed", MaxHighlightSpans),
					Hint:    traceWaterfallHint,
				}
			}
			seen := make(map[string]struct{}, len(overlay.HighlightSpanIDs))
			cleaned := make([]string, 0, len(overlay.HighlightSpanIDs))
			for j, rawID := range overlay.HighlightSpanIDs {
				id, err := normalizeHexID(rawID, 16)
				if err != nil {
					return &ValidationError{
						Field:   fmt.Sprintf("%s.overlay.highlightSpanIds[%d]", prefix, j),
						Message: err.Error(),
						Hint:    traceWaterfallHint,
					}
				}
				if _, dup := seen[id]; !dup {
					seen[id] = struct{}{}
					cleaned = append(cleaned, id)
				}
			}
			overlay.HighlightSpanIDs = cleaned
			if len(overlay.Fields) > MaxOverlayFields {
				return &ValidationError{
					Field:   prefix + ".overlay.fields",
					Message: fmt.Sprintf("at most %d fields allowed (got %d)", MaxOverlayFields, len(overlay.Fields)),
					Hint:    `pick at most 6 span or attribute keys that directly support your explanation`,
				}
			}
			seenFields := make(map[string]struct{}, len(overlay.Fields))
			cleanedFields := make([]string, 0, len(overlay.Fields))
			for j, rawField := range overlay.Fields {
				key := strings.TrimSpace(rawField)
				if key == "" || len(key) > MaxFieldNameLength {
					return &ValidationError{
						Field:   fmt.Sprintf("%s.overlay.fields[%d]", prefix, j),
						Message: fmt.Sprintf("must be a non-empty attribute or field key up to %d characters", MaxFieldNameLength),
						Hint:    traceWaterfallHint,
					}
				}
				if _, dup := seenFields[key]; !dup {
					seenFields[key] = struct{}{}
					cleanedFields = append(cleanedFields, key)
				}
			}
			overlay.Fields = cleanedFields
			block.TraceOverlay = &overlay
		}
		return nil

	case KindMetricChart:
		var ref MetricChartRef
		if err := decodeStrictJSON(block.Ref, &ref); err != nil {
			return &ValidationError{
				Field:   prefix + ".ref",
				Message: err.Error(),
				Hint:    metricChartHint,
			}
		}
		metricRef, err := normalizeUUIDID(ref.MetricRef)
		if err != nil {
			return &ValidationError{
				Field:   prefix + ".ref.metricRef",
				Message: err.Error(),
				Hint:    `call discover_telemetry (or query metrics with query_telemetry) to find a valid metricRef UUID`,
			}
		}
		ref.MetricRef = metricRef

		startStr, startNs, err := normalizeTimestampBound(ref.StartTime)
		if err != nil {
			return &ValidationError{
				Field:   prefix + ".ref.startTime",
				Message: err.Error(),
				Hint:    metricChartHint,
			}
		}
		ref.StartTime = startStr

		endStr, endNs, err := normalizeTimestampBound(ref.EndTime)
		if err != nil {
			return &ValidationError{
				Field:   prefix + ".ref.endTime",
				Message: err.Error(),
				Hint:    metricChartHint,
			}
		}
		ref.EndTime = endStr
		if ref.StartTime != "" && ref.EndTime != "" && startNs > endNs {
			return &ValidationError{
				Field:   prefix + ".ref.endTime",
				Message: "endTime must be greater than or equal to startTime",
				Hint:    metricChartHint,
			}
		}

		if len(ref.SeriesRefs) > MaxMetricSeriesRefs {
			return &ValidationError{
				Field:   prefix + ".ref.seriesRefs",
				Message: fmt.Sprintf("at most %d seriesRefs allowed (got %d)", MaxMetricSeriesRefs, len(ref.SeriesRefs)),
				Hint:    metricChartHint,
			}
		}
		if len(ref.SeriesRefs) > 0 {
			seenSeries := make(map[string]struct{}, len(ref.SeriesRefs))
			cleanedSeries := make([]string, 0, len(ref.SeriesRefs))
			for j, rawSeries := range ref.SeriesRefs {
				seriesID, err := normalizeUUIDID(rawSeries)
				if err != nil {
					return &ValidationError{
						Field:   fmt.Sprintf("%s.ref.seriesRefs[%d]", prefix, j),
						Message: err.Error(),
						Hint:    metricChartHint,
					}
				}
				if _, dup := seenSeries[seriesID]; !dup {
					seenSeries[seriesID] = struct{}{}
					cleanedSeries = append(cleanedSeries, seriesID)
				}
			}
			ref.SeriesRefs = cleanedSeries
		}
		block.MetricRef = &ref

		if len(bytes.TrimSpace(block.Overlay)) > 0 && string(bytes.TrimSpace(block.Overlay)) != "null" {
			var overlay MetricChartOverlay
			if err := decodeStrictJSON(block.Overlay, &overlay); err != nil {
				return &ValidationError{
					Field:   prefix + ".overlay",
					Message: err.Error(),
					Hint:    metricChartHint,
				}
			}
			if !isValidMetricView(overlay.View) {
				return &ValidationError{
					Field:   prefix + ".overlay.view",
					Message: fmt.Sprintf("unsupported view %q", overlay.View),
					Hint:    `allowed views: "values", "rate", "heatmap", "histogram"`,
				}
			}
			block.MetricOverlay = &overlay
		}
		return nil

	case KindOverviewBubble:
		return validateOverviewBubbleBlock(prefix, block)

	case KindServiceMap:
		return validateServiceMapBlock(prefix, block)

	case KindEvalPareto:
		return validateEvalParetoBlock(prefix, block)

	case KindEvalRunTree:
		return validateEvalRunTreeBlock(prefix, block)

	case KindEvalStepChart:
		return validateEvalStepChartBlock(prefix, block)

	default:
		return &ValidationError{
			Field:   prefix + ".kind",
			Message: fmt.Sprintf("unsupported block kind %q", block.Kind),
			Hint:    `allowed kinds: "trace_waterfall", "metric_chart", "overview_bubble", "service_map", "eval_pareto", "eval_run_tree", "eval_step_chart". Read resource otel://ir-guide for examples`,
		}
	}
}

func validateOverviewBubbleBlock(prefix string, block *BlockSpec) error {
	var ref OverviewBubbleRef
	if err := decodeStrictJSON(block.Ref, &ref); err != nil {
		return &ValidationError{Field: prefix + ".ref", Message: err.Error(), Hint: overviewBubbleHint}
	}
	switch ref.Signal {
	case OverviewSignalHome, OverviewSignalTraces, OverviewSignalLogs, OverviewSignalMetrics:
	default:
		return &ValidationError{
			Field:   prefix + ".ref.signal",
			Message: fmt.Sprintf("unsupported signal %q", ref.Signal),
			Hint:    overviewBubbleHint,
		}
	}
	ref.ServiceName = strings.TrimSpace(ref.ServiceName)
	startStr, startNs, err := normalizeTimestampBound(ref.StartTime)
	if err != nil {
		return &ValidationError{Field: prefix + ".ref.startTime", Message: err.Error(), Hint: overviewBubbleHint}
	}
	endStr, endNs, err := normalizeTimestampBound(ref.EndTime)
	if err != nil {
		return &ValidationError{Field: prefix + ".ref.endTime", Message: err.Error(), Hint: overviewBubbleHint}
	}
	if startStr != "" && endStr != "" && startNs > endNs {
		return &ValidationError{Field: prefix + ".ref.endTime", Message: "endTime must be greater than or equal to startTime", Hint: overviewBubbleHint}
	}
	ref.StartTime = startStr
	ref.EndTime = endStr
	if len(bytes.TrimSpace(block.Overlay)) > 0 && string(bytes.TrimSpace(block.Overlay)) != "null" {
		var overlay struct{}
		if err := decodeStrictJSON(block.Overlay, &overlay); err != nil {
			return &ValidationError{Field: prefix + ".overlay", Message: err.Error(), Hint: overviewBubbleHint}
		}
	}
	block.OverviewBubbleRef = &ref
	return nil
}

func validateServiceMapBlock(prefix string, block *BlockSpec) error {
	var ref ServiceMapRef
	if err := decodeStrictJSON(block.Ref, &ref); err != nil {
		return &ValidationError{Field: prefix + ".ref", Message: err.Error(), Hint: serviceMapHint}
	}
	ref.ServiceName = strings.TrimSpace(ref.ServiceName)
	startStr, startNs, err := normalizeTimestampBound(ref.StartTime)
	if err != nil {
		return &ValidationError{Field: prefix + ".ref.startTime", Message: err.Error(), Hint: serviceMapHint}
	}
	endStr, endNs, err := normalizeTimestampBound(ref.EndTime)
	if err != nil {
		return &ValidationError{Field: prefix + ".ref.endTime", Message: err.Error(), Hint: serviceMapHint}
	}
	if startStr != "" && endStr != "" && startNs > endNs {
		return &ValidationError{Field: prefix + ".ref.endTime", Message: "endTime must be greater than or equal to startTime", Hint: serviceMapHint}
	}
	ref.StartTime = startStr
	ref.EndTime = endStr
	if ref.MaxNodes != nil && (*ref.MaxNodes < 1 || *ref.MaxNodes > MaxServiceMapNodes) {
		return &ValidationError{
			Field:   prefix + ".ref.maxNodes",
			Message: fmt.Sprintf("must be between 1 and %d (got %d)", MaxServiceMapNodes, *ref.MaxNodes),
			Hint:    serviceMapHint,
		}
	}
	block.ServiceMapRef = &ref
	if len(bytes.TrimSpace(block.Overlay)) > 0 && string(bytes.TrimSpace(block.Overlay)) != "null" {
		var overlay ServiceMapOverlay
		if err := decodeStrictJSON(block.Overlay, &overlay); err != nil {
			return &ValidationError{Field: prefix + ".overlay", Message: err.Error(), Hint: serviceMapHint}
		}
		overlay.FocusService = strings.TrimSpace(overlay.FocusService)
		switch overlay.Orientation {
		case "", ServiceMapLR, ServiceMapTB:
		default:
			return &ValidationError{
				Field:   prefix + ".overlay.orientation",
				Message: fmt.Sprintf("unsupported orientation %q", overlay.Orientation),
				Hint:    serviceMapHint,
			}
		}
		block.ServiceMapOverlay = &overlay
	}
	return nil
}

func validateEvalParetoBlock(prefix string, block *BlockSpec) error {
	var ref EvalParetoRef
	if err := decodeStrictJSON(block.Ref, &ref); err != nil {
		return &ValidationError{
			Field:   prefix + ".ref",
			Message: err.Error(),
			Hint:    evalParetoHint,
		}
	}
	if len(ref.Datasets) > MaxEvalParetoDatasets {
		return &ValidationError{
			Field:   prefix + ".ref.datasets",
			Message: fmt.Sprintf("at most %d datasets allowed (got %d)", MaxEvalParetoDatasets, len(ref.Datasets)),
			Hint:    evalParetoHint,
		}
	}
	if len(ref.Datasets) > 0 {
		seen := make(map[string]struct{}, len(ref.Datasets))
		cleaned := make([]string, 0, len(ref.Datasets))
		for j, raw := range ref.Datasets {
			name := strings.TrimSpace(raw)
			if name == "" {
				return &ValidationError{
					Field:   fmt.Sprintf("%s.ref.datasets[%d]", prefix, j),
					Message: "dataset name must be non-empty",
					Hint:    evalParetoHint,
				}
			}
			if _, dup := seen[name]; !dup {
				seen[name] = struct{}{}
				cleaned = append(cleaned, name)
			}
		}
		ref.Datasets = cleaned
	}

	startStr, startNs, err := normalizeTimestampBound(ref.StartTime)
	if err != nil {
		return &ValidationError{
			Field:   prefix + ".ref.startTime",
			Message: err.Error(),
			Hint:    evalParetoHint,
		}
	}
	ref.StartTime = startStr

	endStr, endNs, err := normalizeTimestampBound(ref.EndTime)
	if err != nil {
		return &ValidationError{
			Field:   prefix + ".ref.endTime",
			Message: err.Error(),
			Hint:    evalParetoHint,
		}
	}
	ref.EndTime = endStr
	if ref.StartTime != "" && ref.EndTime != "" && startNs > endNs {
		return &ValidationError{
			Field:   prefix + ".ref.endTime",
			Message: "endTime must be greater than or equal to startTime",
			Hint:    evalParetoHint,
		}
	}

	if len(ref.RunIDs) > 0 {
		cleaned, err := normalizeUUIDList(ref.RunIDs, prefix+".ref.runIds", MaxEvalParetoRunIDs, evalRunIDHint)
		if err != nil {
			return err
		}
		ref.RunIDs = cleaned
	}

	if ref.Limit == nil {
		limit := DefaultEvalParetoLimit
		ref.Limit = &limit
	} else if *ref.Limit < 1 || *ref.Limit > MaxEvalParetoLimit {
		return &ValidationError{
			Field:   prefix + ".ref.limit",
			Message: fmt.Sprintf("must be between 1 and %d (got %d)", MaxEvalParetoLimit, *ref.Limit),
			Hint:    evalParetoHint,
		}
	}
	block.EvalParetoRef = &ref

	if len(bytes.TrimSpace(block.Overlay)) > 0 && string(bytes.TrimSpace(block.Overlay)) != "null" {
		var overlay EvalParetoOverlay
		if err := decodeStrictJSON(block.Overlay, &overlay); err != nil {
			return &ValidationError{
				Field:   prefix + ".overlay",
				Message: err.Error(),
				Hint:    evalParetoHint,
			}
		}
		if !isValidEvalParetoYMetric(overlay.YMetric) {
			return &ValidationError{
				Field:   prefix + ".overlay.yMetric",
				Message: fmt.Sprintf("unsupported yMetric %q", overlay.YMetric),
				Hint:    `allowed yMetric values: "passPowK", "passAt1", "passAtK"`,
			}
		}
		if !isValidEvalParetoXMetric(overlay.XMetric) {
			return &ValidationError{
				Field:   prefix + ".overlay.xMetric",
				Message: fmt.Sprintf("unsupported xMetric %q", overlay.XMetric),
				Hint:    `allowed xMetric values: "cost", "tokens", "duration"`,
			}
		}
		if !isValidEvalParetoXScaleMode(overlay.XScaleMode) {
			return &ValidationError{
				Field:   prefix + ".overlay.xScaleMode",
				Message: fmt.Sprintf("unsupported xScaleMode %q", overlay.XScaleMode),
				Hint:    `allowed xScaleMode values: "linear", "log"`,
			}
		}
		if len(overlay.HighlightRunIDs) > 0 {
			cleaned, err := normalizeUUIDList(overlay.HighlightRunIDs, prefix+".overlay.highlightRunIds", MaxEvalParetoRunIDs, evalRunIDHint)
			if err != nil {
				return err
			}
			overlay.HighlightRunIDs = cleaned
		}
		if strings.TrimSpace(overlay.BaseRunID) != "" {
			baseID, err := normalizeUUIDID(overlay.BaseRunID)
			if err != nil {
				return &ValidationError{
					Field:   prefix + ".overlay.baseRunId",
					Message: err.Error(),
					Hint:    evalRunIDHint,
				}
			}
			overlay.BaseRunID = baseID
		} else {
			overlay.BaseRunID = ""
		}
		block.EvalParetoOverlay = &overlay
	}
	return nil
}

func validateEvalRunTreeBlock(prefix string, block *BlockSpec) error {
	var ref EvalRunTreeRef
	if err := decodeStrictJSON(block.Ref, &ref); err != nil {
		return &ValidationError{
			Field:   prefix + ".ref",
			Message: err.Error(),
			Hint:    evalRunTreeHint,
		}
	}
	baseRunID, err := normalizeUUIDID(ref.BaseRunID)
	if err != nil {
		return &ValidationError{
			Field:   prefix + ".ref.baseRunId",
			Message: err.Error(),
			Hint:    evalRunIDHint,
		}
	}
	ref.BaseRunID = baseRunID

	if len(ref.CompareRunIDs) > 0 {
		seen := map[string]struct{}{baseRunID: {}}
		cleaned := make([]string, 0, len(ref.CompareRunIDs))
		for j, rawID := range ref.CompareRunIDs {
			id, err := normalizeUUIDID(rawID)
			if err != nil {
				return &ValidationError{
					Field:   fmt.Sprintf("%s.ref.compareRunIds[%d]", prefix, j),
					Message: err.Error(),
					Hint:    evalRunIDHint,
				}
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			cleaned = append(cleaned, id)
		}
		if len(cleaned) > MaxEvalCompareRunIDs {
			return &ValidationError{
				Field:   prefix + ".ref.compareRunIds",
				Message: fmt.Sprintf("at most %d compareRunIds allowed (got %d)", MaxEvalCompareRunIDs, len(cleaned)),
				Hint:    evalRunTreeHint,
			}
		}
		ref.CompareRunIDs = cleaned
	}
	block.EvalRunTreeRef = &ref

	if len(bytes.TrimSpace(block.Overlay)) > 0 && string(bytes.TrimSpace(block.Overlay)) != "null" {
		var overlay EvalRunTreeOverlay
		if err := decodeStrictJSON(block.Overlay, &overlay); err != nil {
			return &ValidationError{
				Field:   prefix + ".overlay",
				Message: err.Error(),
				Hint:    evalRunTreeHint,
			}
		}
		if len(overlay.Outcomes) > 0 {
			seen := make(map[EvalRunOutcomeFilter]struct{}, len(overlay.Outcomes))
			cleaned := make([]EvalRunOutcomeFilter, 0, len(overlay.Outcomes))
			for j, raw := range overlay.Outcomes {
				if !isValidEvalRunOutcome(raw) {
					return &ValidationError{
						Field:   fmt.Sprintf("%s.overlay.outcomes[%d]", prefix, j),
						Message: fmt.Sprintf("unsupported outcome %q", raw),
						Hint:    `allowed outcomes: "regressed", "improved", "all_failed", "all_passed"`,
					}
				}
				if _, dup := seen[raw]; !dup {
					seen[raw] = struct{}{}
					cleaned = append(cleaned, raw)
				}
			}
			overlay.Outcomes = cleaned
		}
		overlay.FocusCaseID = strings.TrimSpace(overlay.FocusCaseID)
		if len(overlay.FocusCaseID) > MaxEvalCaseIDLength {
			return &ValidationError{
				Field:   prefix + ".overlay.focusCaseId",
				Message: fmt.Sprintf("exceeds %d characters", MaxEvalCaseIDLength),
				Hint:    evalRunTreeHint,
			}
		}
		block.EvalRunTreeOverlay = &overlay
	}
	return nil
}

func validateEvalStepChartBlock(prefix string, block *BlockSpec) error {
	var ref EvalStepChartRef
	if err := decodeStrictJSON(block.Ref, &ref); err != nil {
		return &ValidationError{
			Field:   prefix + ".ref",
			Message: err.Error(),
			Hint:    evalStepChartHint,
		}
	}
	if len(ref.RunIDs) == 0 {
		return &ValidationError{
			Field:   prefix + ".ref.runIds",
			Message: "at least 1 runId is required",
			Hint:    evalRunIDHint,
		}
	}
	cleanedRunIDs, err := normalizeUUIDList(ref.RunIDs, prefix+".ref.runIds", MaxEvalStepChartRunIDs, evalRunIDHint)
	if err != nil {
		return err
	}
	ref.RunIDs = cleanedRunIDs

	ref.CaseID = strings.TrimSpace(ref.CaseID)
	if ref.CaseID == "" || len(ref.CaseID) > MaxEvalCaseIDLength {
		return &ValidationError{
			Field:   prefix + ".ref.caseId",
			Message: fmt.Sprintf("must be 1 to %d characters", MaxEvalCaseIDLength),
			Hint:    evalStepChartHint,
		}
	}
	block.EvalStepChartRef = &ref

	if len(bytes.TrimSpace(block.Overlay)) > 0 && string(bytes.TrimSpace(block.Overlay)) != "null" {
		var overlay EvalStepChartOverlay
		if err := decodeStrictJSON(block.Overlay, &overlay); err != nil {
			return &ValidationError{
				Field:   prefix + ".overlay",
				Message: err.Error(),
				Hint:    evalStepChartHint,
			}
		}
		if !isValidEvalStepChartMetric(overlay.Metric) {
			return &ValidationError{
				Field:   prefix + ".overlay.metric",
				Message: fmt.Sprintf("unsupported metric %q", overlay.Metric),
				Hint:    `allowed metrics: "tokens", "cost"`,
			}
		}
		if overlay.ActiveStepIndex != nil && *overlay.ActiveStepIndex < 0 {
			return &ValidationError{
				Field:   prefix + ".overlay.activeStepIndex",
				Message: "must be greater than or equal to 0",
				Hint:    evalStepChartHint,
			}
		}
		block.EvalStepChartOverlay = &overlay
	}
	return nil
}

func normalizeUUIDList(raw []string, field string, maxLen int, hint string) ([]string, error) {
	if len(raw) > maxLen {
		return nil, &ValidationError{
			Field:   field,
			Message: fmt.Sprintf("at most %d UUIDs allowed (got %d)", maxLen, len(raw)),
			Hint:    hint,
		}
	}
	seen := make(map[string]struct{}, len(raw))
	cleaned := make([]string, 0, len(raw))
	for i, entry := range raw {
		id, err := normalizeUUIDID(entry)
		if err != nil {
			return nil, &ValidationError{
				Field:   fmt.Sprintf("%s[%d]", field, i),
				Message: err.Error(),
				Hint:    hint,
			}
		}
		if _, dup := seen[id]; !dup {
			seen[id] = struct{}{}
			cleaned = append(cleaned, id)
		}
	}
	return cleaned, nil
}

func hintForKind(kind BlockKind) string {
	switch kind {
	case KindTraceWaterfall:
		return traceWaterfallHint
	case KindMetricChart:
		return metricChartHint
	case KindOverviewBubble:
		return overviewBubbleHint
	case KindServiceMap:
		return serviceMapHint
	case KindEvalPareto:
		return evalParetoHint
	case KindEvalRunTree:
		return evalRunTreeHint
	case KindEvalStepChart:
		return evalStepChartHint
	default:
		return rootHint
	}
}

func isValidEvalParetoYMetric(v EvalParetoYMetric) bool {
	switch v {
	case "", EvalParetoYPassPowK, EvalParetoYPassAt1, EvalParetoYPassAtK:
		return true
	default:
		return false
	}
}

func isValidEvalParetoXMetric(v EvalParetoXMetric) bool {
	switch v {
	case "", EvalParetoXCost, EvalParetoXTokens, EvalParetoXDuration:
		return true
	default:
		return false
	}
}

func isValidEvalParetoXScaleMode(v EvalParetoXScaleMode) bool {
	switch v {
	case "", EvalParetoXScaleLinear, EvalParetoXScaleLog:
		return true
	default:
		return false
	}
}

func isValidEvalRunOutcome(v EvalRunOutcomeFilter) bool {
	switch v {
	case EvalOutcomeRegressed, EvalOutcomeImproved, EvalOutcomeAllFailed, EvalOutcomeAllPassed:
		return true
	default:
		return false
	}
}

func isValidEvalStepChartMetric(v EvalStepChartMetric) bool {
	switch v {
	case "", EvalStepMetricTokens, EvalStepMetricCost:
		return true
	default:
		return false
	}
}

func isValidMetricView(v MetricChartViewMode) bool {
	switch v {
	case "", MetricViewValues, MetricViewRate, MetricViewHeatmap, MetricViewHistogram:
		return true
	default:
		return false
	}
}

func normalizeUUIDID(raw string) (string, error) {
	cleaned := strings.TrimSpace(raw)
	if len(cleaned) != 32 && len(cleaned) != 36 {
		return "", fmt.Errorf("expected 32-char hex or dashed UUID, got %d chars", len(cleaned))
	}
	id, err := uuid.Parse(cleaned)
	if err != nil {
		return "", fmt.Errorf("must be a valid UUID: %w", err)
	}
	return id.String(), nil
}

func normalizeTimestampBound(raw string) (string, uint64, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return "", 0, nil
	}
	isDigits := true
	for i := 0; i < len(cleaned); i++ {
		if cleaned[i] < '0' || cleaned[i] > '9' {
			isDigits = false
			break
		}
	}
	if isDigits {
		parsed, err := strconv.ParseUint(cleaned, 10, 64)
		if err != nil {
			return "", 0, fmt.Errorf("invalid nanosecond timestamp %q: %w", cleaned, err)
		}
		return strconv.FormatUint(parsed, 10), parsed, nil
	}
	t, err := time.Parse(time.RFC3339Nano, cleaned)
	if err != nil {
		return "", 0, fmt.Errorf("must be unsigned Unix nanoseconds or RFC3339 timestamp: %w", err)
	}
	if t.Year() < 1678 || t.Year() > 2261 {
		return "", 0, errors.New("timestamp must be between years 1678 and 2261")
	}
	ns := t.UnixNano()
	if ns < 0 {
		return "", 0, errors.New("timestamp must not be before Unix epoch")
	}
	u := uint64(ns)
	return strconv.FormatUint(u, 10), u, nil
}

func isValidTone(t Tone) bool {
	switch t {
	case "", ToneNeutral, TonePositive, ToneWarning, ToneDanger, ToneAccent:
		return true
	default:
		return false
	}
}

func normalizeHexID(raw string, hexLen int) (string, error) {
	cleaned := strings.ToLower(strings.TrimSpace(raw))
	if hexLen == 32 && len(cleaned) == 36 {
		if cleaned[8] != '-' || cleaned[13] != '-' || cleaned[18] != '-' || cleaned[23] != '-' {
			return "", errors.New("dashed 32-hex ID must use canonical 8-4-4-4-12 UUID format")
		}
		cleaned = cleaned[:8] + cleaned[9:13] + cleaned[14:18] + cleaned[19:23] + cleaned[24:]
		if strings.ContainsRune(cleaned, '-') {
			return "", errors.New("dashed 32-hex ID must use canonical 8-4-4-4-12 UUID format")
		}
	}
	if len(cleaned) != hexLen {
		return "", fmt.Errorf("expected %d hex characters, got %d", hexLen, len(cleaned))
	}
	if _, err := hex.DecodeString(cleaned); err != nil {
		return "", fmt.Errorf("must be valid hex: %w", err)
	}
	return cleaned, nil
}
