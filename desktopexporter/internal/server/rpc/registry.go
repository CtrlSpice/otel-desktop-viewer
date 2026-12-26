package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
)

type methodHandler func(*Handler, context.Context, json.RawMessage) (any, error)

// ParamStructure matches OpenRPC paramStructure values.
type ParamStructure string

const (
	ParamStructureEither     ParamStructure = "either"
	ParamStructureByPosition ParamStructure = "by-position"
)

// Operation declares a single RPC and/or Arrow dataset operation, unifying
// dispatch, parameter naming, and OpenRPC/OpenAPI metadata in one record.
type Operation struct {
	Name           string
	ResultSchema   string
	Summary        string
	Description    string
	Params         []string
	RequiredParams int
	ParamStructure ParamStructure

	call  methodHandler
	arrow arrowMethodHandler
}

// HasRPC reports whether the operation is served over JSON-RPC.
func (op Operation) HasRPC() bool { return op.call != nil }

// HasArrow reports whether the operation is served over /api/data/{method}.
func (op Operation) HasArrow() bool { return op.arrow != nil }

// SupportsNamedParams reports whether object-form named parameters are accepted.
func (op Operation) SupportsNamedParams() bool {
	return op.ParamStructure != ParamStructureByPosition && len(op.Params) > 0
}

func cloneOperation(op Operation) Operation {
	op.Params = slices.Clone(op.Params)
	return op
}

// Registry is an immutable catalogue of RPC and Arrow operations.
type Registry struct {
	ops    []Operation
	byName map[string]int
}

func newRegistry(ops []Operation) *Registry {
	cloned := make([]Operation, len(ops))
	byName := make(map[string]int, len(ops))
	for i, op := range ops {
		if op.Name == "" {
			panic(fmt.Sprintf("rpc registry: operation at index %d has empty Name", i))
		}
		if _, exists := byName[op.Name]; exists {
			panic(fmt.Sprintf("rpc registry: duplicate operation %q", op.Name))
		}
		if !op.HasRPC() && !op.HasArrow() {
			panic(fmt.Sprintf("rpc registry: operation %q has neither RPC nor Arrow handler", op.Name))
		}
		if op.RequiredParams < 0 || op.RequiredParams > len(op.Params) {
			panic(fmt.Sprintf("rpc registry: operation %q has invalid RequiredParams %d for %d params", op.Name, op.RequiredParams, len(op.Params)))
		}
		if op.ParamStructure == "" {
			op.ParamStructure = ParamStructureEither
		} else if op.ParamStructure != ParamStructureEither && op.ParamStructure != ParamStructureByPosition {
			panic(fmt.Sprintf("rpc registry: operation %q has invalid ParamStructure %q", op.Name, op.ParamStructure))
		}
		op.Params = slices.Clone(op.Params)
		cloned[i] = op
		byName[op.Name] = i
	}
	return &Registry{
		ops:    cloned,
		byName: byName,
	}
}

var defaultRegistry = newRegistry(defaultOperations())

// DefaultRegistry returns the immutable default operation registry.
func DefaultRegistry() *Registry {
	return defaultRegistry
}

// Methods returns the registered JSON-RPC method names in canonical declaration order.
func Methods() []string {
	return defaultRegistry.Methods()
}

// ArrowMethods returns the registered /api/data/{method} method names in sorted order.
func ArrowMethods() []string {
	return defaultRegistry.ArrowMethods()
}

// Lookup returns a defensive copy of the operation with the given name.
func (r *Registry) Lookup(name string) (Operation, bool) {
	idx, ok := r.byName[name]
	if !ok {
		return Operation{}, false
	}
	return cloneOperation(r.ops[idx]), true
}

// Operations returns defensive copies of all registered operations in canonical order.
func (r *Registry) Operations() []Operation {
	out := make([]Operation, len(r.ops))
	for i, op := range r.ops {
		out[i] = cloneOperation(op)
	}
	return out
}

// RPCOperations returns defensive copies of all RPC-enabled operations in canonical order.
func (r *Registry) RPCOperations() []Operation {
	out := make([]Operation, 0, len(r.ops))
	for _, op := range r.ops {
		if op.HasRPC() {
			out = append(out, cloneOperation(op))
		}
	}
	return out
}

// Methods returns the names of all RPC-enabled operations in canonical order.
func (r *Registry) Methods() []string {
	methods := make([]string, 0, len(r.ops))
	for _, op := range r.ops {
		if op.HasRPC() {
			methods = append(methods, op.Name)
		}
	}
	return methods
}

// ArrowMethods returns the names of all Arrow-enabled operations in sorted order.
func (r *Registry) ArrowMethods() []string {
	methods := make([]string, 0, len(r.ops))
	for _, op := range r.ops {
		if op.HasArrow() {
			methods = append(methods, op.Name)
		}
	}
	slices.Sort(methods)
	return methods
}

// NamedParamNames returns a cloned slice of parameter names if the operation
// accepts object-form named parameters, or (nil, false) otherwise.
func (r *Registry) NamedParamNames(method string) ([]string, bool) {
	idx, ok := r.byName[method]
	if !ok {
		return nil, false
	}
	op := r.ops[idx]
	if !op.SupportsNamedParams() {
		return nil, false
	}
	return slices.Clone(op.Params), true
}

func defaultOperations() []Operation {
	return []Operation{
		{
			Name:        "rpc.discover",
			Summary:     "Retrieve the full OpenRPC document over JSON-RPC.",
			Description: "Equivalent to GET /openrpc.json. Does not require database access.",
			call:        (*Handler).rpcDiscover,
		},
		{
			Name:           "query",
			ResultSchema:   "QueryResult",
			Summary:        "Run read-only DuckDB SQL against stored telemetry.",
			Description:    "Each row follows column order. SQL null becomes JSON null. truncated is true if another row exists. For exact integers, decimals and numbers inside JSON columns, use a parser that preserves precision or cast to varchar in SQL. Top-level float and double values use JSON numbers when finite and OTLP strings otherwise.",
			Params:         []string{"sql", "limit"},
			RequiredParams: 1,
			call:           (*Handler).query,
		},
		{
			Name:           "discoverTelemetry",
			ResultSchema:   "DiscoveryResult",
			Summary:        "Find services, connections, spans and attribute values.",
			Description:    "services → connections: reuse serviceIdentity. connections → connection-spans: pass source.serviceIdentity and target.serviceIdentity.",
			Params:         []string{"options"},
			RequiredParams: 1,
			call:           (*Handler).discoverTelemetry,
			arrow:          (*Handler).arrowDiscoverTelemetry,
		},
		{
			Name:         "getHomeOverview",
			ResultSchema: "HomeOverview",
			Summary:      "Bucket retained traces, metric datapoints, and logs by time and service identity.",
			Description:  "Uses DuckDB time-bucketing macros and exact decimal nanosecond strings. Empty or inverted windows return null bounds and buckets: [].",
			Params:       []string{"options"},
			call:         (*Handler).getHomeOverview,
		},
		{
			Name:         "getTracesOverview",
			ResultSchema: "TracesOverview",
			Summary:      "Bucket retained traces by start time and service identity with duration summaries.",
			Description:  "Uses DuckDB time-bucketing macros and exact decimal nanosecond strings. Empty or inverted windows return null bounds and buckets: [].",
			Params:       []string{"options"},
			call:         (*Handler).getTracesOverview,
		},
		{
			Name:         "getLogsOverview",
			ResultSchema: "LogsOverview",
			Summary:      "Bucket retained logs by time, service identity, and severity category.",
			Description:  "Uses DuckDB time-bucketing macros and exact decimal nanosecond strings. Empty or inverted windows return null bounds and buckets: [].",
			Params:       []string{"options"},
			call:         (*Handler).getLogsOverview,
		},
		{
			Name:         "getMetricsOverview",
			ResultSchema: "MetricsOverview",
			Summary:      "Bucket retained metric datapoints and distinct metrics by time and service identity.",
			Description:  "Uses DuckDB time-bucketing macros and exact decimal nanosecond strings. Empty or inverted windows return null bounds and buckets: [].",
			Params:       []string{"options"},
			call:         (*Handler).getMetricsOverview,
		},
		{
			Name:           "searchTraceSummaries",
			ResultSchema:   "TraceSummaries",
			Summary:        "Find matching traces and their IDs.",
			Description:    "Time and query filters select spans. matchedSpans identifies the matches. Counts and time bounds cover the whole retained trace. durationNs is the latest end minus the earliest start, in exact decimal nanoseconds. There is no truncation flag. Request one extra row to detect more matches.",
			Params:         []string{"startTime", "endTime", "query", "limit", "sort"},
			RequiredParams: 2,
			call:           (*Handler).searchTraceSummaries,
			arrow:          arrowSearchSummaries(spans.SearchArrow),
		},
		{
			Name:           "getTraceView",
			ResultSchema:   "TraceView",
			Summary:        "UI view: Read the waterfall hierarchy and search highlights.",
			Description:    "Use spanData.r and spanData.s as keys into resources and scopes. traceStart is the earliest span start. spanData.start is relative to traceStart. dur is end minus start. Both use exact decimal nanoseconds. Replace the whole response when refreshing: offsets share one baseline.\n\nThe viewer computes depth, matched and the kind and status labels. kindCode and statusCodeValue preserve the received signed codes. query highlights matches.",
			Params:         []string{"traceId", "query", "spanIds", "columns"},
			RequiredParams: 1,
			call:           (*Handler).getTraceView,
			arrow:          (*Handler).arrowTraceView,
		},
		bindOp(Operation{
			Name:           "getTraceOverview",
			ResultSchema:   "TraceOverview",
			Summary:        "List a trace’s spans and log previews.",
			Description:    "trace.startTime is the earliest span start. Trace durationNs is the latest end minus that start. Each span includes statusCode (Unset, Ok, Error, or Unknown (<code>)). Each span’s startOffsetNs is relative to trace.startTime. Its durationNs is end minus start, and selfDurationNs is own time excluding overlapping direct children (or null when durationNs is negative). All times use exact decimal nanoseconds. Counts cover retained records.\n\nlogs.body is a preview. Severity uses received text or a label derived from the severity number. Use getSpan or getLog for the full record.",
			Params:         []string{"traceId"},
			RequiredParams: 1,
		}, (*Handler).getTraceOverview),
		{
			Name:           "getSpan",
			ResultSchema:   "SpanResult",
			Summary:        "Read a span, its events, links, and matching logs by trace ID and span ID.",
			Description:    "Supply traceId when known. A spanId alone can match more than one trace. Check status:\n\n- found: traceId, span and logs. Span times are exact decimal Unix nanoseconds. Logs include typed bodies.\n- notFound: spanId and nullable traceId.\n- ambiguous: spanId, matchCount, summaries and truncated.",
			Params:         []string{"spanId", "traceId", "limit"},
			RequiredParams: 1,
			call:           (*Handler).getSpan,
			arrow:          arrowSpanLookup(spans.GetArrow),
		},
		{
			Name:           "searchLogSummaries",
			ResultSchema:   "LogSummaries",
			Summary:        "Find matching logs and their logRef values.",
			Description:    "There is no truncation flag. Use getLog for the full typed body.",
			Params:         []string{"startTime", "endTime", "query", "limit", "sort"},
			RequiredParams: 2,
			call:           (*Handler).searchLogSummaries,
			arrow:          arrowSearchSummaries(logs.SearchArrow),
		},
		{
			Name:           "searchLogPage",
			ResultSchema:   "LogPage",
			Summary:        "Read a page of matching logs and the total match count.",
			Description:    "The page and total come from the same read. Later requests can see newly received or deleted logs.",
			Params:         []string{"startTime", "endTime", "query", "limit", "sort", "pageSize", "offset", "columns"},
			RequiredParams: 2,
			call:           (*Handler).searchLogPage,
			arrow:          (*Handler).arrowSearchLogPage,
		},
		{
			Name:           "aggregateLogs",
			ResultSchema:   "LogAggregate",
			Summary:        "Count matching logs grouped by fields or attributes, optionally bucketed over time.",
			Description:    "groupBy accepts up to 5 keys (service, severity, event, or any log/resource attribute key). stepNs buckets counts by fixed nanosecond width. total covers all matching logs even when groups is truncated by limit.",
			Params:         []string{"startTime", "endTime", "query", "groupBy", "stepNs", "limit"},
			RequiredParams: 2,
			call:           (*Handler).aggregateLogs,
		},
		{
			Name:           "getLogErrorNavigation",
			ResultSchema:   "LogErrorNavigation",
			Summary:        "Find the previous or next error in a log search.",
			Description:    "Filters, sort and limit apply before navigation. Errors have severityNumber >= 17. Targets use zero-based result offsets. index is the selected error’s one-based position, or null for a missing or non-error selection. Navigation does not wrap. For a missing selection, previous is null and next points to the first error, if any. Counts and targets come from the same read.",
			Params:         []string{"startTime", "endTime", "query", "limit", "sort", "selectedLogRef"},
			RequiredParams: 2,
			call:           (*Handler).getLogErrorNavigation,
		},
		bindOp(Operation{
			Name:           "getTraceLogSummaries",
			ResultSchema:   "LogSummaries",
			Summary:        "Find logs carrying a given trace ID.",
			Description:    "Includes logs with no spanId.",
			Params:         []string{"traceId"},
			RequiredParams: 1,
			arrow:          arrowBySingleID(ErrInvalidTraceID, logs.TraceSummariesArrow),
		}, (*Handler).getTraceLogSummaries),
		bindOp(Operation{
			Name:           "getLog",
			ResultSchema:   "Log",
			Summary:        "Read the full typed body and context for one logRef.",
			Description:    "timestamp and observedTimestamp are separate received times in unsigned decimal Unix nanoseconds. Missing trace and span IDs are null. The log includes its resource, scope, schema URLs, typed body and typed attributes.",
			Params:         []string{"logRef"},
			RequiredParams: 1,
			arrow:          arrowBySingleID(ErrInvalidLogRef, logs.GetArrow),
		}, (*Handler).getLog),
		{
			Name:           "searchMetricSummaries",
			ResultSchema:   "MetricSummaries",
			Summary:        "Find matching Metrics and their metricRef values.",
			Description:    "Counts: seriesCount and dataPointCount cover the search window. seriesCardinality covers all retained datapoints. There is no truncation flag.\n\nValues: lastSeen is the latest datapoint timestamp in the window, in decimal Unix nanoseconds. lastValue is the latest scalar for display and can round int64 to double. aggregationTemporalityCode is received. Its label is computed.\n\nUse getMetric for metadata and series references. Use getMetricSeries for exact datapoints.",
			Params:         []string{"startTime", "endTime", "query", "limit", "sort"},
			RequiredParams: 2,
			call:           (*Handler).searchMetricSummaries,
			arrow:          arrowSearchSummaries(metrics.SearchArrow),
		},
		bindOp(Operation{
			Name:           "getMetric",
			ResultSchema:   "Metric",
			Summary:        "Read a Metric descriptor and find its series references.",
			Description:    "The catalogue uses database-local series references. Metadata and attributes retain their types. datapointCount is an exact decimal string. firstDatapointTimestamp and lastDatapointTimestamp are the earliest and latest received timestamps, or null for an empty series.\n\nTemporality and isMonotonic appear only for applicable Metric kinds. Unknown signed temporality codes retain their received values.",
			Params:         []string{"metricRef"},
			RequiredParams: 1,
			arrow:          arrowBySingleID(ErrInvalidMetricRef, metrics.GetArrow),
		}, (*Handler).getMetric),
		{
			Name:           "getMetricSeries",
			ResultSchema:   "MetricSeries",
			Summary:        "Read exact datapoints and exemplars for one Metric series.",
			Description:    "Each datapoint includes its own exemplars and typed attributes. An empty window returns datapoints: [].\n\n- Decimal strings: timestamps, startTime, signed intValue and unsigned count, bucketCounts and zeroCount.\n- Doubles: JSON numbers except for negative zero and non-finite values, which use IEEE-754 bit strings.\n- Missing values: the inactive intValue or doubleValue is null. Absent histogram sum, min and max are omitted.",
			Params:         []string{"metricRef", "seriesRef", "startTime", "endTime", "includeDatapoints"},
			RequiredParams: 4,
			call:           (*Handler).getMetricSeries,
			arrow:          (*Handler).arrowMetricSeries,
		},
		{
			Name:         "getMetricView",
			ResultSchema: "MetricView",
			Summary:      "UI view: Read Metric charts, statistics, and sparklines.",
			Description:  "Chart calculations can use floating point. Received numeric fields keep their exact encoding. See docs/metric-charts.md for bucket and aggregation formulas, units and precision.\n\nSeries have empty attributes and attributesComplete=false. labelPreviews contains short display labels. Use getMetricSeriesOrder to sort series by attribute. Use getMetricSeries for full attributes and exact datapoints.",
			Params: []string{
				"metricRef", "startTime", "endTime", "targetBuckets", "seriesRefs",
				"quantiles", "tzOffsetNs", "viewBuckets",
				"sparklineBuckets", "selectedSeriesRefs", "tzName",
				"datapointSeriesRefs", "datapointSeriesLimit",
			},
			RequiredParams: 3,
			call:           (*Handler).getMetricView,
			arrow:          arrowMetricView(false),
		},
		{
			Name:         "getMetricAggregateView",
			ResultSchema: "MetricAggregateView",
			Summary:      "UI view: Read the combined chart across Metric series.",
			Description:  "Returns only the computed aggregate chart. Use getMetricView for per-series data. See docs/metric-charts.md for formulas, units and precision.",
			Params: []string{
				"metricRef", "startTime", "endTime", "targetBuckets", "seriesRefs",
				"quantiles", "tzOffsetNs", "viewBuckets",
				"selectedSeriesRefs", "tzName", "datapointRef",
			},
			RequiredParams: 3,
			call:           (*Handler).getMetricAggregateView,
			arrow:          arrowMetricView(true),
		},
		{
			Name:         "getCrossServiceMetricAggregate",
			ResultSchema: "CrossServiceMetricAggregate",
			Summary:      "Aggregate a named Metric across services with optional attribute filters, grouping, fleet totals, and peaks.",
			Description:  "Resolves all stored Metrics matching name (and optional service), filters series by where, groups by groupBy (default [\"service\"], up to 50 groups), computes per-group bucketed aggregates, fleet totals, and peaks.",
			Params: []string{
				"name", "startTime", "endTime", "service", "where",
				"groupBy", "targetBuckets", "quantiles", "tzOffsetNs", "tzName",
			},
			RequiredParams: 3,
			call:           (*Handler).getCrossServiceMetricAggregate,
		},
		{
			Name:           "getMetricSeriesOrder",
			ResultSchema:   "StringList",
			Summary:        "Get series references sorted by an attribute.",
			Description:    "Returns each requested series once if it belongs to the Metric and has datapoints in the window. Treat an incomplete list as stale.\n\nSort order:\n- Numbers precede other values in both directions. Integer and double comparisons are exact. In ascending order, NaN follows +Infinity.\n- Other values use English natural text order and typed signatures. A missing attribute differs from an empty value.\n- Ties use ascending series ID in both directions.",
			Params:         []string{"metricRef", "startTime", "endTime", "seriesRefs", "key", "direction"},
			RequiredParams: 6,
			call:           (*Handler).getMetricSeriesOrder,
			arrow:          (*Handler).arrowMetricSeriesOrder,
		},
		bindOp(Operation{
			Name:         "clearTraces",
			ResultSchema: "String",
			Summary:      "Delete all retained traces and their spans.",
			Description:  "Also removes unused shared dictionary entries.",
		}, (*Handler).clearTraces),
		bindOp(Operation{
			Name:         "clearLogs",
			ResultSchema: "String",
			Summary:      "Delete all retained logs.",
			Description:  "Also removes unused shared dictionary entries.",
		}, (*Handler).clearLogs),
		bindOp(Operation{
			Name:         "clearMetrics",
			ResultSchema: "String",
			Summary:      "Delete all retained Metrics.",
			Description:  "Also removes unused shared dictionary entries.",
		}, (*Handler).clearMetrics),
		bindOp(Operation{
			Name:           "deleteMetric",
			ResultSchema:   "String",
			Summary:        "Delete one Metric and its dependent records.",
			Description:    "On success, returns the text 'Metric deleted successfully'.",
			Params:         []string{"metricRef"},
			RequiredParams: 1,
		}, (*Handler).deleteMetric),
		{
			Name:           "deleteSpansByTraceID",
			ResultSchema:   "DeleteResult",
			Summary:        "Delete all spans in the specified traces.",
			Description:    "Variadic positional parameters: pass one trace ID per position, as [id1, id2]. Named parameters and nested arrays are invalid. count measures supplied IDs, not deleted spans.",
			Params:         []string{"traceId"},
			RequiredParams: 1,
			ParamStructure: ParamStructureByPosition,
			call:           (*Handler).deleteSpansByTraceID,
		},
		{
			Name:           "deleteLogsByRefs",
			ResultSchema:   "DeleteResult",
			Summary:        "Delete the logs identified by the supplied logRef values.",
			Description:    "Variadic positional parameters: pass one log reference per position, as [ref1, ref2]. Named parameters and nested arrays are invalid. count measures supplied references, not deleted logs.",
			Params:         []string{"logRef"},
			RequiredParams: 1,
			ParamStructure: ParamStructureByPosition,
			call:           (*Handler).deleteLogsByRefs,
		},
		bindOp(Operation{
			Name:         "getTraceAttributeDefinitions",
			ResultSchema: "AttributeDefinitions",
			Summary:      "List attribute keys, types, and scopes available to trace filters.",
			Description:  "Includes all retained times.",
			arrow:        arrowAttributeDefinitions("span"),
		}, (*Handler).getTraceAttributeDefinitions),
		bindOp(Operation{
			Name:         "getLogAttributeDefinitions",
			ResultSchema: "AttributeDefinitions",
			Summary:      "List attribute keys, types, and scopes available to log filters.",
			Description:  "Includes all retained times.",
			arrow:        arrowAttributeDefinitions("log"),
		}, (*Handler).getLogAttributeDefinitions),
		bindOp(Operation{
			Name:         "getMetricAttributeDefinitions",
			ResultSchema: "AttributeDefinitions",
			Summary:      "List attribute keys, types, and scopes available to Metric filters.",
			Description:  "Includes all retained times.",
			arrow:        arrowAttributeDefinitions("metric"),
		}, (*Handler).getMetricAttributeDefinitions),
		bindOp(Operation{
			Name:           "getTraceAttributeDefinitionsByTraceID",
			ResultSchema:   "AttributeDefinitions",
			Summary:        "List filter attributes for one trace.",
			Description:    "Use getTraceAttributeDefinitions for attributes across all retained traces.",
			Params:         []string{"traceId"},
			RequiredParams: 1,
			arrow:          (*Handler).arrowTraceAttributeDefinitionsByID,
		}, (*Handler).getTraceAttributeDefinitionsByTraceID),
		bindOp(Operation{
			Name:           "getFieldValueCompletions",
			ResultSchema:   "StringList",
			Summary:        "Suggest text completions for a search field.",
			Description:    "Returns distinct display strings. An unknown signal returns -32602. An unsupported field returns -32007.",
			Params:         []string{"signal", "field", "term", "limit"},
			RequiredParams: 4,
			arrow:          (*Handler).arrowFieldValueCompletions,
		}, (*Handler).getFieldValueCompletions),
		{
			Name:           "searchAttributeMatches",
			ResultSchema:   "AttributeMatches",
			Summary:        "Find attribute keys or sample typed values at a selected path, without time bounds.",
			Description:    "Search by key name first. Supply owner and path to search values and receive typed samples. Without a path, sampleValues is empty.",
			Params:         []string{"term", "signal", "owner", "path", "type"},
			RequiredParams: 1,
			call:           (*Handler).searchAttributeMatches,
			arrow:          (*Handler).arrowSearchAttributeMatches,
		},
		bindOp(Operation{
			Name:         "getStats",
			ResultSchema: "Stats",
			Summary:      "Check retained record counts, storage use, and ingestion rejections.",
			Description:  "Counts measure retained records. maxSizeBytes=0 disables the retention cap.\n\nlastReceived uses source timestamps in decimal Unix nanoseconds, or null. It does not measure arrival time:\n- Traces: latest span start.\n- Logs: latest per-record timestamp, falling back to observedTimestamp when timestamp is zero.\n- Metrics: latest datapoint timestamp.\n- Evals: latest run start (or earliest result start, or observedTimestamp).",
		}, (*Handler).getStats),
		bindOp(Operation{
			Name:           "getTraceSpanCount",
			ResultSchema:   "Integer",
			Summary:        "Count stored spans in one trace.",
			Description:    "Returns 0 if the trace has no stored spans.",
			Params:         []string{"traceId"},
			RequiredParams: 1,
		}, (*Handler).getTraceSpanCount),
		bindOp(Operation{
			Name:         "getServiceCount",
			ResultSchema: "Integer",
			Summary:      "Count distinct services across the database.",
			Description:  "Counts typed service identities across retained spans, logs and Metric datapoints. A missing namespace counts as an empty namespace. A missing service name stays distinct.",
		}, (*Handler).getServiceCount),
		bindOp(Operation{
			Name:           "getServiceLabels",
			ResultSchema:   "ServiceLabels",
			Summary:        "Resolve a service reference to its full name and namespace.",
			Description:    "Pass the serviceIdentity from a service summary as serviceRef to get unabridged labels.",
			Params:         []string{"serviceRef"},
			RequiredParams: 1,
		}, (*Handler).getServiceLabels),
		bindOp(Operation{
			Name:         "getEvalAttributeDefinitions",
			ResultSchema: "AttributeDefinitions",
			Summary:      "List attribute keys, types, and scopes indexed for Evals.",
			Description:  "Includes attributes recorded across experiments, cases, results, grades, and steps.",
			arrow:        (*Handler).arrowEvalAttributeDefinitions,
		}, (*Handler).getEvalAttributeDefinitions),
		{
			Name:         "searchEvalRunSummaries",
			ResultSchema: "EvalRunSummaries",
			Summary:      "Find evaluation runs matching time, dataset, and search criteria.",
			Description:  "Returns summarized run metrics, pass rates, token and cost totals, and summary grades. Large case inputs, outputs, and step payloads are omitted.",
			Params:       []string{"startTime", "endTime", "query", "datasets", "limit", "sort"},
			call:         (*Handler).searchEvalRunSummaries,
			arrow:        (*Handler).arrowSearchEvalRunSummaries,
		},
		{
			Name:           "getEvalRunView",
			ResultSchema:   "EvalRunView",
			Summary:        "UI view: Read the lightweight case, result, and grade tree for one evaluation run.",
			Description:    "Returns summary metadata, grader columns, comparable run IDs, and case/result rows with per-result stepCount without full case inputs, result outputs, grade explanations, or collapsed steps. Optional query sets matched per case while returning the full run tree. Use getEvalCase and getEvalStep for steps and full detail.",
			Params:         []string{"runID", "query"},
			RequiredParams: 1,
			call:           (*Handler).getEvalRunView,
			arrow:          (*Handler).arrowEvalRunView,
		},
		{
			Name:           "getEvalCase",
			ResultSchema:   "EvalCaseDetail",
			Summary:        "Read full inputs, targets, results, grades, and step summaries for one test case across one or more runs.",
			Description:    "caseID accepts either the stored case UUID or an unambiguous sourceCaseID or case name.",
			Params:         []string{"runIDs", "caseID"},
			RequiredParams: 2,
			call:           (*Handler).getEvalCase,
			arrow:          (*Handler).arrowEvalCase,
		},
		{
			Name:           "getEvalStep",
			ResultSchema:   "EvalStepResult",
			Summary:        "Read full step inputs, outputs, metadata, and metrics by step ID and optional run ID.",
			Description:    "Supply runID when known. Over JSON-RPC, an unambiguous stepID resolves to found or lists up to limit matching run summaries under ambiguous.",
			Params:         []string{"stepID", "runID", "limit"},
			RequiredParams: 1,
			call:           (*Handler).getEvalStep,
			arrow:          (*Handler).arrowEvalStep,
		},
		{
			Name:         "getEvalDatasetOverview",
			ResultSchema: "EvalDatasetOverview",
			Summary:      "Read dataset-level reliability rollups, repeat metrics, and hardest cases across matching runs.",
			Description:  "Aggregates Pass@1, Pass^k, Pass@k, stored vs computed cost and duration sources, and cross-run task failure summaries grouped by canonicalCaseKey.",
			Params:       []string{"startTime", "endTime", "query", "datasets", "minRuns", "caseLimit", "caseSort"},
			call:         (*Handler).getEvalDatasetOverview,
			arrow:        (*Handler).arrowEvalDatasetOverview,
		},
		{
			Name:           "getEvalDatasetCaseOutcomes",
			ResultSchema:   "EvalDatasetCaseOutcomes",
			Summary:        "Read per-run trial outcomes for one canonical test case across all matching runs.",
			Description:    "Supports datasets with more than 64 runs by returning per-run verdict summaries without step trees or full payloads.",
			Params:         []string{"startTime", "endTime", "query", "datasets", "canonicalCaseKey", "limit"},
			RequiredParams: 5,
			call:           (*Handler).getEvalDatasetCaseOutcomes,
			arrow:          (*Handler).arrowEvalDatasetCaseOutcomes,
		},
		{
			Name:         "getEvalStepErrorFacets",
			ResultSchema: "EvalStepErrorFacets",
			Summary:      "Aggregate failing tools and normalized error patterns over scalar step metadata.",
			Description:  "Reads only eval_step_rows without joining step payloads. Supports run, multi-run compare, and dataset or query scopes, returning ranked failing tools, normalized error pattern buckets, and step matches when runIDs are supplied.",
			Params:       []string{"runIDs", "datasets", "startTime", "endTime", "query", "limit"},
			call:         (*Handler).getEvalStepErrorFacets,
			arrow:        (*Handler).arrowEvalStepErrorFacets,
		},
		bindOp(Operation{
			Name:           "addEvalTag",
			ResultSchema:   "EvalAddTagResult",
			Summary:        "Attach a normalized local tag to an evaluation run or case.",
			Description:    "Normalizes internal and surrounding whitespace, lowercases the tag, and stores it in eval_tags keyed by (scopeKind, evaluation, scopeKey).",
			Params:         []string{"scopeKind", "evaluation", "scopeKey", "tag"},
			RequiredParams: 4,
		}, (*Handler).addEvalTag),
		bindOp(Operation{
			Name:           "removeEvalTag",
			ResultSchema:   "EvalRemoveTagResult",
			Summary:        "Remove a local tag from an evaluation run or case.",
			Description:    "Deletes the normalized tag from eval_tags for the specified target and returns the remaining sorted tags.",
			Params:         []string{"scopeKind", "evaluation", "scopeKey", "tag"},
			RequiredParams: 4,
		}, (*Handler).removeEvalTag),
		bindOp(Operation{
			Name:           "setEvalNote",
			ResultSchema:   "EvalSetNoteResult",
			Summary:        "Set or clear a short local triage note on an evaluation run or case.",
			Description:    "Trims surrounding whitespace and enforces a 2000-rune limit. Saving an empty string removes the stored row from eval_notes.",
			Params:         []string{"scopeKind", "evaluation", "scopeKey", "note"},
			RequiredParams: 4,
		}, (*Handler).setEvalNote),
		bindOp(Operation{
			Name:         "listEvalTags",
			ResultSchema: "EvalTagListResult",
			Summary:      "List local evaluation tags and their usage counts.",
			Description:  "Returns distinct local tags across runs and cases with target counts and last-used timestamps, optionally filtered to one evaluation.",
			Params:       []string{"evaluation"},
		}, (*Handler).listEvalTags),
		bindOp(Operation{
			Name:           "deleteEvalRun",
			ResultSchema:   "EvalDeleteResult",
			Summary:        "Delete one stored evaluation run and its search catalogue entries.",
			Description:    "Removes all recorded chunks for the specified run and prunes orphaned search catalogue entries.",
			Params:         []string{"runID"},
			RequiredParams: 1,
		}, (*Handler).deleteEvalRun),
		bindOp(Operation{
			Name:         "clearEvals",
			ResultSchema: "String",
			Summary:      "Delete all retained evaluation runs.",
			Description:  "Removes all evaluation records, evaluation rejections, and their search catalogue entries.",
		}, (*Handler).clearEvals),
		// Arrow-only operations.
		{
			Name:           "getTraceColumnPreviews",
			Params:         []string{"traceId", "columns"},
			RequiredParams: 2,
			arrow:          (*Handler).arrowTraceColumnPreviews,
		},
		{
			Name:           "getSpanLogs",
			Params:         []string{"spanId", "traceId"},
			RequiredParams: 2,
			arrow:          arrowSpanLookup(logs.SpanLogsArrow),
		},
	}
}
