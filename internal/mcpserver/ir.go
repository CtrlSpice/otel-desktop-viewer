package mcpserver

import "encoding/json"

const (
	IRVersion           = 1
	MaxBlocks           = 8
	MaxTitleLength      = 160
	MaxNoteLength       = 240
	MaxHighlightSpans   = 32
	MaxOverlayFields    = 6
	MaxFieldNameLength  = 128
	MaxMetricSeriesRefs = 10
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
	TraceRef      *TraceWaterfallRef     `json:"-"`
	TraceOverlay  *TraceWaterfallOverlay `json:"-"`
	MetricRef     *MetricChartRef        `json:"-"`
	MetricOverlay *MetricChartOverlay    `json:"-"`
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
          "kind": { "type": "string", "enum": ["trace_waterfall", "metric_chart"] },
          "title": { "type": "string", "maxLength": 160 },
          "note": { "type": "string", "maxLength": 240 },
          "tone": { "type": "string", "enum": ["neutral", "positive", "warning", "danger", "accent"] },
          "ref": { "type": "object" },
          "overlay": { "type": "object" }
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
          "kind": { "type": "string", "enum": ["trace_waterfall", "metric_chart"] },
          "title": { "type": "string" },
          "note": { "type": "string" },
          "tone": { "type": "string" },
          "status": { "type": "string", "enum": ["ok", "empty", "truncated", "error"] },
          "notice": { "type": "string" },
          "summary": { "type": "string" },
          "overlay": { "type": "object" },
          "traceWaterfall": { "type": "object" },
          "metricChart": { "type": "object" }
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
    "startTime": { "type": "string" },
    "endTime": { "type": "string" },
    "limit": { "type": "integer", "minimum": 1, "maximum": 50 }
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
