package mcpserver

import "encoding/json"

const (
	IRVersion              = 1
	MaxBlocks              = 8
	MaxTitleLength         = 160
	MaxNoteLength          = 240
	MaxHighlightSpans      = 32
	MaxOverlayFields       = 6
	MaxFieldNameLength     = 128
	MaxMetricSeriesRefs    = 10
	MaxEvalParetoDatasets  = 16
	MaxEvalParetoRunIDs    = 64
	DefaultEvalParetoLimit = 100
	MaxEvalParetoLimit     = 200
	MaxEvalCompareRunIDs   = 21
	MaxEvalStepChartRunIDs = 22
	MaxEvalCaseIDLength    = 256
)

type PresentationMode string

const (
	ModeStack PresentationMode = "stack"
	ModeTabs  PresentationMode = "tabs"
)

type Tone string

const (
	ToneNeutral  Tone = "neutral"
	TonePositive Tone = "positive"
	ToneWarning  Tone = "warning"
	ToneDanger   Tone = "danger"
	ToneAccent   Tone = "accent"
)

type BlockKind string

const (
	KindTraceWaterfall BlockKind = "trace_waterfall"
	KindMetricChart    BlockKind = "metric_chart"
	KindEvalPareto     BlockKind = "eval_pareto"
	KindEvalRunTree    BlockKind = "eval_run_tree"
	KindEvalStepChart  BlockKind = "eval_step_chart"
)

type EvalParetoYMetric string

const (
	EvalParetoYPassPowK EvalParetoYMetric = "passPowK"
	EvalParetoYPassAt1  EvalParetoYMetric = "passAt1"
	EvalParetoYPassAtK  EvalParetoYMetric = "passAtK"
)

type EvalParetoXMetric string

const (
	EvalParetoXCost     EvalParetoXMetric = "cost"
	EvalParetoXTokens   EvalParetoXMetric = "tokens"
	EvalParetoXDuration EvalParetoXMetric = "duration"
)

type EvalParetoXScaleMode string

const (
	EvalParetoXScaleLinear EvalParetoXScaleMode = "linear"
	EvalParetoXScaleLog    EvalParetoXScaleMode = "log"
)

type EvalRunOutcomeFilter string

const (
	EvalOutcomeRegressed EvalRunOutcomeFilter = "regressed"
	EvalOutcomeImproved  EvalRunOutcomeFilter = "improved"
	EvalOutcomeAllFailed EvalRunOutcomeFilter = "all_failed"
	EvalOutcomeAllPassed EvalRunOutcomeFilter = "all_passed"
)

type EvalStepChartMetric string

const (
	EvalStepMetricTokens EvalStepChartMetric = "tokens"
	EvalStepMetricCost   EvalStepChartMetric = "cost"
)

type MetricChartViewMode string

const (
	MetricViewValues    MetricChartViewMode = "values"
	MetricViewRate      MetricChartViewMode = "rate"
	MetricViewHeatmap   MetricChartViewMode = "heatmap"
	MetricViewHistogram MetricChartViewMode = "histogram"
)

type BlockStatus string

const (
	StatusOK        BlockStatus = "ok"
	StatusEmpty     BlockStatus = "empty"
	StatusTruncated BlockStatus = "truncated"
	StatusError     BlockStatus = "error"
)

type FrameEncoding string

const (
	EncodingArrowBase64 FrameEncoding = "arrow-ipc-base64"
	EncodingArrowHandle FrameEncoding = "arrow-handle"
)

// Authoring IR (received from the agent).

type IllustrationSpec struct {
	Version int              `json:"version"`
	Title   string           `json:"title"`
	Mode    PresentationMode `json:"mode,omitempty"`
	Blocks  []BlockSpec      `json:"blocks"`
}

type BlockSpec struct {
	Kind    BlockKind       `json:"kind"`
	Title   string          `json:"title,omitempty"`
	Note    string          `json:"note,omitempty"`
	Tone    Tone            `json:"tone,omitempty"`
	Ref     json.RawMessage `json:"ref"`
	Overlay json.RawMessage `json:"overlay,omitempty"`

	// Parsed and validated references (populated by DecodeAndValidateSpec).
	TraceRef             *TraceWaterfallRef     `json:"-"`
	TraceOverlay         *TraceWaterfallOverlay `json:"-"`
	MetricRef            *MetricChartRef        `json:"-"`
	MetricOverlay        *MetricChartOverlay    `json:"-"`
	EvalParetoRef        *EvalParetoRef         `json:"-"`
	EvalParetoOverlay    *EvalParetoOverlay     `json:"-"`
	EvalRunTreeRef       *EvalRunTreeRef        `json:"-"`
	EvalRunTreeOverlay   *EvalRunTreeOverlay    `json:"-"`
	EvalStepChartRef     *EvalStepChartRef      `json:"-"`
	EvalStepChartOverlay *EvalStepChartOverlay  `json:"-"`
}

type TraceWaterfallRef struct {
	TraceID     string `json:"traceId"`
	IncludeLogs bool   `json:"includeLogs,omitempty"`
}

type TraceWaterfallOverlay struct {
	FocusSpanID      string   `json:"focusSpanId,omitempty"`
	HighlightSpanIDs []string `json:"highlightSpanIds,omitempty"`
	Fields           []string `json:"fields,omitempty"`
}

type MetricChartRef struct {
	MetricRef  string   `json:"metricRef"`
	StartTime  string   `json:"startTime,omitempty"`
	EndTime    string   `json:"endTime,omitempty"`
	SeriesRefs []string `json:"seriesRefs,omitempty"`
}

type MetricChartOverlay struct {
	View MetricChartViewMode `json:"view,omitempty"`
}

type EvalParetoRef struct {
	Datasets  []string `json:"datasets,omitempty"`
	StartTime string   `json:"startTime,omitempty"`
	EndTime   string   `json:"endTime,omitempty"`
	RunIDs    []string `json:"runIds,omitempty"`
	Limit     *int     `json:"limit,omitempty"`
}

type EvalParetoOverlay struct {
	YMetric         EvalParetoYMetric    `json:"yMetric,omitempty"`
	XMetric         EvalParetoXMetric    `json:"xMetric,omitempty"`
	XScaleMode      EvalParetoXScaleMode `json:"xScaleMode,omitempty"`
	HighlightRunIDs []string             `json:"highlightRunIds,omitempty"`
	BaseRunID       string               `json:"baseRunId,omitempty"`
}

type EvalRunTreeRef struct {
	BaseRunID     string   `json:"baseRunId"`
	CompareRunIDs []string `json:"compareRunIds,omitempty"`
}

type EvalRunTreeOverlay struct {
	FailedOnly  bool                   `json:"failedOnly,omitempty"`
	Outcomes    []EvalRunOutcomeFilter `json:"outcomes,omitempty"`
	FocusCaseID string                 `json:"focusCaseId,omitempty"`
}

type EvalStepChartRef struct {
	RunIDs []string `json:"runIds"`
	CaseID string   `json:"caseId"`
}

type EvalStepChartOverlay struct {
	Metric          EvalStepChartMetric `json:"metric,omitempty"`
	ActiveStepIndex *int                `json:"activeStepIndex,omitempty"`
}

// Resolved IR (computed by Go from DuckDB, displayed by Svelte and FallbackText).

type ResolvedIllustration struct {
	Version int              `json:"version"`
	Title   string           `json:"title"`
	Mode    PresentationMode `json:"mode"`
	Blocks  []ResolvedBlock  `json:"blocks"`
}

type ResolvedBlock struct {
	ID             string                   `json:"id"`
	Kind           BlockKind                `json:"kind"`
	Title          string                   `json:"title,omitempty"`
	Note           string                   `json:"note,omitempty"`
	Tone           Tone                     `json:"tone,omitempty"`
	Status         BlockStatus              `json:"status"`
	Notice         string                   `json:"notice,omitempty"`
	Summary        string                   `json:"summary"`
	Overlay        any                      `json:"overlay,omitempty"`
	TraceWaterfall *TraceWaterfallBlockData `json:"traceWaterfall,omitempty"`
	MetricChart    *MetricChartBlockData    `json:"metricChart,omitempty"`
	EvalPareto     *EvalParetoBlockData     `json:"evalPareto,omitempty"`
	EvalRunTree    *EvalRunTreeBlockData    `json:"evalRunTree,omitempty"`
	EvalStepChart  *EvalStepChartBlockData  `json:"evalStepChart,omitempty"`
}

type TraceWaterfallBlockData struct {
	TraceID       string        `json:"traceId"`
	SpanCount     int64         `json:"spanCount"`
	LogCount      int64         `json:"logCount"`
	DurationNs    string        `json:"durationNs,omitempty"`
	Encoding      FrameEncoding `json:"encoding"`
	TraceFrame    string        `json:"traceFrame,omitempty"`
	LogsFrame     string        `json:"logsFrame,omitempty"`
	TraceHandleID string        `json:"traceHandleId,omitempty"`
	LogsHandleID  string        `json:"logsHandleId,omitempty"`
}

type MetricChartBlockData struct {
	MetricRef                string        `json:"metricRef"`
	Name                     string        `json:"name"`
	Description              string        `json:"description,omitempty"`
	Unit                     string        `json:"unit,omitempty"`
	MetricType               string        `json:"metricType"`
	AggregationTemporality   string        `json:"aggregationTemporality,omitempty"`
	IsMonotonic              *bool         `json:"isMonotonic,omitempty"`
	ServiceName              string        `json:"serviceName,omitempty"`
	SeriesCount              int           `json:"seriesCount"`
	VisibleSeriesCount       int           `json:"visibleSeriesCount"`
	DatapointCount           int64         `json:"datapointCount"`
	Encoding                 FrameEncoding `json:"encoding"`
	MetricFrame              string        `json:"metricFrame,omitempty"`
	AggregateFrame           string        `json:"aggregateFrame,omitempty"`
	AggregateSummaryFrame    string        `json:"aggregateSummaryFrame,omitempty"`
	MetricHandleID           string        `json:"metricHandleId,omitempty"`
	AggregateHandleID        string        `json:"aggregateHandleId,omitempty"`
	AggregateSummaryHandleID string        `json:"aggregateSummaryHandleId,omitempty"`
}

type EvalParetoBlockData struct {
	RunCount     int64         `json:"runCount"`
	Datasets     []string      `json:"datasets,omitempty"`
	RunIDs       []string      `json:"runIds,omitempty"`
	Encoding     FrameEncoding `json:"encoding"`
	RunsFrame    string        `json:"runsFrame,omitempty"`
	RunsHandleID string        `json:"runsHandleId,omitempty"`
}

type EvalRunFrame struct {
	RunID    string `json:"runId"`
	Frame    string `json:"frame,omitempty"`
	HandleID string `json:"handleId,omitempty"`
}

type EvalRunTreeBlockData struct {
	BaseRunID     string         `json:"baseRunId"`
	CompareRunIDs []string       `json:"compareRunIds,omitempty"`
	Encoding      FrameEncoding  `json:"encoding"`
	RunFrames     []EvalRunFrame `json:"runFrames"`
}

type EvalStepChartBlockData struct {
	RunIDs       []string      `json:"runIds"`
	CaseID       string        `json:"caseId"`
	Encoding     FrameEncoding `json:"encoding"`
	CaseFrame    string        `json:"caseFrame,omitempty"`
	CaseHandleID string        `json:"caseHandleId,omitempty"`
}

// Compact JSON schemas for the MCP tool definitions.

var illustrateInputSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["version", "title", "blocks"],
  "properties": {
    "version": { "type": "integer", "const": 1 },
    "title": { "type": "string", "minLength": 1, "maxLength": 160 },
    "mode": { "type": "string", "enum": ["stack", "tabs"] },
    "blocks": {
      "type": "array",
      "minItems": 1,
      "maxItems": 8,
      "items": {
        "type": "object",
        "required": ["kind", "ref"],
        "properties": {
          "kind": { "type": "string", "enum": ["trace_waterfall", "metric_chart", "eval_pareto", "eval_run_tree", "eval_step_chart"] },
          "title": { "type": "string", "maxLength": 160 },
          "note": { "type": "string", "maxLength": 240 },
          "tone": { "type": "string", "enum": ["neutral", "positive", "warning", "danger", "accent"] },
          "ref": { "type": "object" },
          "overlay": {
            "type": "object",
            "properties": {
              "focusSpanId": {
                "type": "string",
                "description": "trace_waterfall only: crops the waterfall to that span's subtree. Omit and use highlightSpanIds to show the full trace with spans spotlighted."
              }
            }
          }
        }
      }
    }
  }
}`)

var illustrateOutputSchema = json.RawMessage(`{
  "type": "object",
  "required": ["version", "title", "mode", "blocks"],
  "properties": {
    "version": { "type": "integer" },
    "title": { "type": "string" },
    "mode": { "type": "string", "enum": ["stack", "tabs"] },
    "blocks": {
      "type": "array",
      "items": {
        "type": "object",
        "required": ["id", "kind", "status", "summary"],
        "properties": {
          "id": { "type": "string" },
          "kind": { "type": "string", "enum": ["trace_waterfall", "metric_chart", "eval_pareto", "eval_run_tree", "eval_step_chart"] },
          "title": { "type": "string" },
          "note": { "type": "string" },
          "tone": { "type": "string" },
          "status": { "type": "string", "enum": ["ok", "empty", "truncated", "error"] },
          "notice": { "type": "string" },
          "summary": { "type": "string" },
          "overlay": { "type": "object" },
          "traceWaterfall": { "type": "object" },
          "metricChart": { "type": "object" },
          "evalPareto": { "type": "object" },
          "evalRunTree": { "type": "object" },
          "evalStepChart": { "type": "object" }
        }
      }
    }
  }
}`)

var inspectSpanInputSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["traceId", "spanId"],
  "properties": {
    "traceId": { "type": "string", "minLength": 1 },
    "spanId": { "type": "string", "minLength": 1 }
  }
}`)

var inspectEvalCaseInputSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["runIds", "caseId"],
  "properties": {
    "runIds": {
      "type": "array",
      "minItems": 1,
      "maxItems": 22,
      "items": { "type": "string", "minLength": 1 }
    },
    "caseId": { "type": "string", "minLength": 1 }
  }
}`)

var fetchArrowFrameInputSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["handleId"],
  "properties": {
    "handleId": { "type": "string", "minLength": 1 }
  }
}`)

var discoverTelemetryInputSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "serviceName": { "type": "string" },
    "service": { "type": "string", "description": "Alias for serviceName." },
    "signals": {
      "type": "array",
      "items": { "type": "string", "enum": ["traces", "logs", "metrics", "evals"] },
      "description": "Optional list of signal sections to include. Omit to include all."
    },
    "startTime": { "type": "string" },
    "endTime": { "type": "string" },
    "limit": { "type": "integer", "minimum": 1, "maximum": 50 },
    "errorsOnly": { "type": "boolean", "description": "When true, filter Recent traces to traces containing error spans." }
  }
}`)

var queryTelemetryInputSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["sql"],
  "properties": {
    "sql": { "type": "string", "minLength": 1 },
    "limit": { "type": "integer", "minimum": 1, "maximum": 500 }
  }
}`)
