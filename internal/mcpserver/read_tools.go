package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rivo/uniseg"
)

const (
	defaultQueryLimit          uint64 = 25
	maxQueryLimit              uint64 = 500
	defaultQueryTimeout               = 10 * time.Second
	defaultMaxQueryBytes              = 64 * 1024
	maxQueryCellBytes                 = 2048
	defaultDiscoverLimit              = 10
	compactDiscoverLimit              = 5
	compactDiscoverErrorTraces        = 3
	compactDiscoverErrorLogs          = 5
	compactDiscoverEvalRuns           = 3
	maxDiscoverLimit                  = 50
	minServiceFetchLimit              = 50
	maxRecentErrorTraces              = 5
	discoverBoundsSQL                 = "select " +
		"(select min(start_time)::varchar from spans) as spans_min, " +
		"(select max(end_time)::varchar from spans) as spans_max, " +
		"(select min(coalesce(nullif(timestamp, 0), observed_timestamp))::varchar from logs) as logs_min, " +
		"(select max(coalesce(nullif(timestamp, 0), observed_timestamp))::varchar from logs) as logs_max, " +
		"(select min(timestamp)::varchar from metric_datapoints) as metrics_min, " +
		"(select max(timestamp)::varchar from metric_datapoints) as metrics_max"
)

const (
	querySchemaGuideSuffix = "Read resource otel://guide for schema helpers."
	discoverNextLine       = "Next: use search_*/get_* tools for traces, logs, metrics, and evals, query_telemetry for custom SQL (see otel://guide), or draw_telemetry for visuals."
	discoverNextLineNoUI   = "Next: use search_*/get_* tools for traces, logs, metrics, and evals, or query_telemetry for custom SQL (see otel://guide)."
)

type queryColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type queryResult struct {
	Columns   []queryColumn `json:"columns"`
	Rows      [][]any       `json:"rows"`
	Truncated bool          `json:"truncated"`
}

type discoverStatsPayload struct {
	Storage    *discoverStatsStorage    `json:"storage"`
	Traces     *discoverStatsTraces     `json:"traces"`
	Logs       *discoverStatsLogs       `json:"logs"`
	Metrics    *discoverStatsMetrics    `json:"metrics"`
	Evals      *discoverStatsEvals      `json:"evals"`
	Rejections []discoverStatsRejection `json:"rejections"`
}

type discoverStatsStorage struct {
	SizeBytes    uint64 `json:"sizeBytes"`
	MaxSizeBytes uint64 `json:"maxSizeBytes"`
}

type discoverStatsTraces struct {
	TraceCount   uint64  `json:"traceCount"`
	SpanCount    uint64  `json:"spanCount"`
	ServiceCount uint64  `json:"serviceCount"`
	ErrorCount   uint64  `json:"errorCount"`
	LastReceived *string `json:"lastReceived"`
}

type discoverStatsLogs struct {
	LogCount     uint64  `json:"logCount"`
	ErrorCount   uint64  `json:"errorCount"`
	LastReceived *string `json:"lastReceived"`
}

type discoverStatsMetrics struct {
	MetricCount    uint64  `json:"metricCount"`
	DataPointCount uint64  `json:"dataPointCount"`
	LastReceived   *string `json:"lastReceived"`
}

type discoverStatsEvals struct {
	RunCount     uint64  `json:"runCount"`
	CaseCount    uint64  `json:"caseCount"`
	ResultCount  uint64  `json:"resultCount"`
	ErrorCount   uint64  `json:"errorCount"`
	LastReceived *string `json:"lastReceived"`
}

type discoverStatsRejection struct {
	Signal      string `json:"signal"`
	Kind        string `json:"kind"`
	Occurrences uint64 `json:"occurrences"`
}

type discoverTraceSummary struct {
	TraceID     string `json:"traceId"`
	HasRootSpan bool   `json:"hasRootSpan"`
	RootSpan    *struct {
		ServiceName string `json:"serviceName"`
		Name        string `json:"name"`
	} `json:"rootSpan"`
	StartTime  string `json:"startTime"`
	DurationNs string `json:"durationNs"`
	SpanCount  int64  `json:"spanCount"`
	ErrorCount int64  `json:"errorCount"`
}

type discoverMetricSummary struct {
	MetricRef              string `json:"metricRef"`
	Name                   string `json:"name"`
	Unit                   string `json:"unit"`
	MetricType             string `json:"metricType"`
	AggregationTemporality string `json:"aggregationTemporality"`
	ServiceName            string `json:"serviceName"`
	SeriesCount            int64  `json:"seriesCount"`
	DataPointCount         int64  `json:"dataPointCount"`
}

type discoverEvalRunSummary struct {
	ID         string          `json:"id"`
	Evaluation string          `json:"evaluation"`
	Name       string          `json:"name"`
	Model      string          `json:"model"`
	CaseCount  int64           `json:"caseCount"`
	PassRate   json.RawMessage `json:"passRate"`
}

func handleQueryTelemetry(ctx context.Context, ds DataSource, rawArgs json.RawMessage, timeout time.Duration, maxBytes int) *mcp.CallToolResult {
	const argsHint = `expected {"sql": "<read-only SELECT, SHOW, or DESCRIBE>", "limit": 1..500}`
	if timeout <= 0 {
		timeout = defaultQueryTimeout
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxQueryBytes
	}
	if len(bytes.TrimSpace(rawArgs)) == 0 {
		return toolError("invalid query_telemetry arguments: empty input. Hint: " + argsHint)
	}
	var args struct {
		SQL   string  `json:"sql"`
		Limit *uint64 `json:"limit"`
	}
	if err := decodeStrictJSON(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("invalid query_telemetry arguments: %v. Hint: %s", err, argsHint))
	}
	sqlText := strings.TrimSpace(args.SQL)
	if sqlText == "" {
		return toolError("sql must be a non-empty string. Hint: " + argsHint)
	}
	limit := defaultQueryLimit
	if args.Limit != nil {
		limit = *args.Limit
	}
	if limit < 1 || limit > maxQueryLimit {
		return toolError(fmt.Sprintf("limit must be between 1 and %d (got %d). Hint: pass a limit from 1 to %d or omit it for the default (%d)", maxQueryLimit, limit, maxQueryLimit, defaultQueryLimit))
	}

	qCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	raw, err := ds.CallRPC(qCtx, "query", map[string]any{
		"sql":   sqlText,
		"limit": limit,
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(qCtx.Err(), context.DeadlineExceeded) {
			return toolError(fmt.Sprintf(
				"query_telemetry timed out after %s.\nHint: narrow the time range with start_time or timestamp bounds, filter by service_name, or aggregate with GROUP BY and LIMIT.",
				timeout,
			))
		}
		hint := queryToolErrorHint(sqlText, err)
		return toolError(fmt.Sprintf("%s\n%s", err.Error(), hint))
	}
	result, err := decodeQueryResult(raw)
	if err != nil {
		return toolError(fmt.Sprintf("decode query result: %v", err))
	}
	text := formatQueryTableWithLimit(result, maxBytes)
	if len(result.Rows) == 0 {
		if hint := emptyQueryRecoveryHint(ctx, ds, sqlText); hint != "" {
			text = text + "\n" + hint
		}
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: text},
		},
	}
}

type discoverSignalBounds struct {
	spansMin   uint64
	spansMax   uint64
	logsMin    uint64
	logsMax    uint64
	metricsMin uint64
	metricsMax uint64
	ok         bool
}

func (b discoverSignalBounds) anchorMax() uint64 {
	return max(b.spansMax, max(b.logsMax, b.metricsMax))
}

type discoverServiceSummary struct {
	ServiceName      string `json:"serviceName"`
	ServiceNamespace string `json:"serviceNamespace"`
	SpanCount        uint64 `json:"spanCount"`
	ErrorSpanCount   uint64 `json:"errorSpanCount"`
	LogCount         uint64 `json:"logCount"`
	ErrorLogCount    uint64 `json:"errorLogCount"`
	MetricCount      uint64 `json:"metricCount"`
	DataPointCount   uint64 `json:"dataPointCount"`
}

func parseDiscoverSignals(raw []string) (map[string]bool, error) {
	if len(raw) == 0 {
		return map[string]bool{
			"traces":  true,
			"logs":    true,
			"metrics": true,
			"evals":   true,
		}, nil
	}
	out := make(map[string]bool, 4)
	for _, s := range raw {
		norm := strings.ToLower(strings.TrimSpace(s))
		switch norm {
		case "traces", "logs", "metrics", "evals":
			out[norm] = true
		default:
			return nil, fmt.Errorf("invalid signals entry %q: expected traces, logs, metrics, or evals", s)
		}
	}
	return out, nil
}

func fetchDiscoverBounds(ctx context.Context, ds DataSource) discoverSignalBounds {
	raw, err := ds.CallRPC(ctx, "query", map[string]any{
		"sql":   discoverBoundsSQL,
		"limit": uint64(1),
	})
	if err != nil {
		return discoverSignalBounds{}
	}
	res, err := decodeQueryResult(raw)
	if err != nil || len(res.Rows) != 1 || len(res.Rows[0]) != 6 {
		return discoverSignalBounds{}
	}
	parseCell := func(v any) uint64 {
		if v == nil {
			return 0
		}
		s := strings.TrimSpace(formatQueryValue(v))
		ns, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return 0
		}
		return ns
	}
	return discoverSignalBounds{
		spansMin:   parseCell(res.Rows[0][0]),
		spansMax:   parseCell(res.Rows[0][1]),
		logsMin:    parseCell(res.Rows[0][2]),
		logsMax:    parseCell(res.Rows[0][3]),
		metricsMin: parseCell(res.Rows[0][4]),
		metricsMax: parseCell(res.Rows[0][5]),
		ok:         true,
	}
}

func saturatingSubNs(a, b uint64) uint64 {
	if a <= b {
		return 0
	}
	return a - b
}

func formatNsRFC3339(ns uint64) string {
	if ns == 0 {
		return ""
	}
	return time.Unix(int64(ns/uint64(time.Second)), int64(ns%uint64(time.Second))).UTC().Format(time.RFC3339)
}

func sqlStringLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func isZeroTraceID(id string) bool {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return true
	}
	for i := range len(trimmed) {
		if trimmed[i] != '0' {
			return false
		}
	}
	return true
}

func handleDiscoverTelemetry(ctx context.Context, ds DataSource, rawArgs json.RawMessage, supportsUI bool) *mcp.CallToolResult {
	const argsHint = `expected optional {"kind": "overview"|"services"|"connections"|"attributeKeys"|"attributeValues", "serviceName": "...", "signals": ["traces","logs","metrics","evals"], "attributeKey": "...", "ownerType": "...", "startTime": "...", "endTime": "...", "since": "1h", "anchor": "latest", "allTime": bool, "limit": 1..50, "errorsOnly": bool}`
	var args struct {
		Kind         string   `json:"kind"`
		ServiceName  string   `json:"serviceName"`
		Service      string   `json:"service"`
		Signals      []string `json:"signals"`
		AttributeKey string   `json:"attributeKey"`
		OwnerType    string   `json:"ownerType"`
		StartTime    string   `json:"startTime"`
		EndTime      string   `json:"endTime"`
		Since        string   `json:"since"`
		Anchor       string   `json:"anchor"`
		AllTime      bool     `json:"allTime"`
		Limit        *int     `json:"limit"`
		ErrorsOnly   bool     `json:"errorsOnly"`
	}
	trimmed := bytes.TrimSpace(rawArgs)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := decodeStrictJSON(trimmed, &args); err != nil {
			return toolError(fmt.Sprintf("invalid discover_telemetry arguments: %v. Hint: %s", err, argsHint))
		}
	}

	kind := strings.TrimSpace(args.Kind)
	if kind == "" {
		kind = "overview"
	}
	switch kind {
	case "overview", "services", "connections", "attributeKeys", "attributeValues":
	default:
		return toolError(fmt.Sprintf("invalid kind %q: expected overview, services, connections, attributeKeys, or attributeValues. Hint: %s", kind, argsHint))
	}

	svcName := strings.TrimSpace(args.ServiceName)
	svcAlias := strings.TrimSpace(args.Service)
	if svcName != "" && svcAlias != "" && !strings.EqualFold(svcName, svcAlias) {
		return toolError("service and serviceName conflict. Pass only one service filter. Hint: " + argsHint)
	}
	serviceName := svcName
	if serviceName == "" {
		serviceName = svcAlias
	}

	signalsEnabled, err := parseDiscoverSignals(args.Signals)
	if err != nil {
		return toolError(fmt.Sprintf("%v. Hint: %s", err, argsHint))
	}
	signalsFiltered := len(args.Signals) > 0

	limit := defaultDiscoverLimit
	if args.Limit != nil {
		limit = *args.Limit
	}
	if limit < 1 || limit > maxDiscoverLimit {
		return toolError(fmt.Sprintf("limit must be between 1 and %d (got %d). Hint: %s", maxDiscoverLimit, limit, argsHint))
	}

	win, err := resolveWindow(ctx, ds, timeWindowInput{
		StartTime: args.StartTime,
		EndTime:   args.EndTime,
		Since:     args.Since,
		Anchor:    args.Anchor,
		AllTime:   args.AllTime,
	}, scopeAll, false, time.Now())
	if err != nil {
		return toolError(fmt.Sprintf("%v. Hint: %s", err, argsHint))
	}

	switch kind {
	case "services":
		return handleDiscoverServices(ctx, ds, win, serviceName, limit)
	case "connections":
		return handleDiscoverConnections(ctx, ds, win, serviceName, limit)
	case "attributeKeys":
		return handleDiscoverAttributeKeys(ctx, ds, win, serviceName, args.Signals, args.OwnerType, limit)
	case "attributeValues":
		attrKey := strings.TrimSpace(args.AttributeKey)
		if attrKey == "" {
			return toolError("attributeKey is required when kind is attributeValues. Hint: " + argsHint)
		}
		return handleDiscoverAttributeValues(ctx, ds, win, serviceName, args.Signals, args.OwnerType, attrKey, limit)
	}

	bounds := win.Bounds
	startStr := win.StartStr
	endStr := win.EndStr
	anchoredWindow := win.IsDefault1h
	corrStartNs := win.StartNs

	traceLimit := limit
	errTraceCap := maxRecentErrorTraces
	serviceCap := compactDiscoverLimit
	errorLogCap := compactDiscoverErrorLogs
	metricLimit := limit
	evalLimit := limit
	if bounds.ok && args.Limit == nil {
		traceLimit = compactDiscoverLimit
		errTraceCap = compactDiscoverErrorTraces
		metricLimit = compactDiscoverLimit
		evalLimit = compactDiscoverEvalRuns
	} else if args.Limit != nil {
		serviceCap = min(limit, 15)
		errorLogCap = min(limit, 15)
	}

	startParam := win.startParam()
	endParam := win.endParam()
	var evalStartParam, evalEndParam any
	if !anchoredWindow {
		evalStartParam = startParam
		evalEndParam = endParam
	}

	fetchLimit := traceLimit
	metricFetchLimit := metricLimit
	if serviceName != "" {
		fetchLimit = max(traceLimit*4, minServiceFetchLimit)
		metricFetchLimit = max(metricLimit*4, minServiceFetchLimit)
	}

	var b strings.Builder
	anyOK := false
	var firstErr error
	recordErr := func(err error) {
		if firstErr == nil {
			firstErr = err
		}
	}

	// 1. Stored totals via getStats.
	var traceErrorCount uint64
	b.WriteString("Totals:\n")
	if statsRaw, statsErr := ds.CallRPC(ctx, "getStats", []any{}); statsErr == nil {
		var stats discoverStatsPayload
		if decErr := json.Unmarshal(statsRaw, &stats); decErr == nil {
			anyOK = true
			if stats.Traces != nil {
				traceErrorCount = stats.Traces.ErrorCount
			}
			writeStatsSectionWithBounds(&b, stats, bounds)
		} else {
			fmt.Fprintf(&b, "- (unavailable: %v)\n", decErr)
			recordErr(decErr)
		}
	} else {
		if isNotFoundError(statsErr) {
			anyOK = true
			b.WriteString("- (none)\n")
		} else {
			fmt.Fprintf(&b, "- (unavailable: %v)\n", statsErr)
			recordErr(statsErr)
		}
	}

	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteByte('\n')
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	if anchoredWindow {
		var uncovered []string
		if bounds.spansMax > 0 && bounds.spansMax < corrStartNs {
			uncovered = append(uncovered, fmt.Sprintf("traces ends at %s", formatNsRFC3339(bounds.spansMax)))
		}
		if bounds.logsMax > 0 && bounds.logsMax < corrStartNs {
			uncovered = append(uncovered, fmt.Sprintf("logs ends at %s", formatNsRFC3339(bounds.logsMax)))
		}
		if bounds.metricsMax > 0 && bounds.metricsMax < corrStartNs {
			uncovered = append(uncovered, fmt.Sprintf("metrics ends at %s", formatNsRFC3339(bounds.metricsMax)))
		}
		if len(uncovered) > 0 {
			fmt.Fprintf(&b, "Uncovered signals: %s (outside this 1h window, pass startTime and endTime to inspect older data).\n",
				strings.Join(uncovered, ", "))
		}
	}

	// 1b. Services summary (best-effort when query RPC is supported).
	if bounds.ok {
		if svcLines := fetchDiscoverServices(ctx, ds, startStr, endStr, serviceName, serviceCap); len(svcLines) > 0 {
			if serviceName != "" {
				fmt.Fprintf(&b, "\nServices (service: %s):\n", serviceName)
			} else {
				b.WriteString("\nServices:\n")
			}
			for _, line := range svcLines {
				b.WriteString(line)
				b.WriteByte('\n')
			}
		}
	}

	// 2. Recent traces via searchTraceSummaries.
	if signalsEnabled["traces"] {
		b.WriteByte('\n')
		traceHeading := "Recent traces"
		if args.ErrorsOnly {
			traceHeading = "Recent error traces"
		}
		if serviceName != "" {
			fmt.Fprintf(&b, "%s (service: %s):\n", traceHeading, serviceName)
		} else {
			fmt.Fprintf(&b, "%s:\n", traceHeading)
		}
		traceParams := map[string]any{
			"startTime": startParam,
			"endTime":   endParam,
			"limit":     fetchLimit,
		}
		var errCond map[string]any
		if args.ErrorsOnly {
			errCond = errorSpansQuery()
		}
		if q := combineConditions(buildServiceCondition("searchTraceSummaries", serviceName), errCond); q != nil {
			traceParams["query"] = q
		}
		var shownTraces []discoverTraceSummary
		traceFetchOK := false
		traceCount := 0
		if traceRaw, traceErr := ds.CallRPC(ctx, "searchTraceSummaries", traceParams); traceErr == nil {
			var traces []discoverTraceSummary
			if decErr := json.Unmarshal(traceRaw, &traces); decErr == nil {
				anyOK = true
				traceFetchOK = true
				traceCount = len(traces)
				shownTraces = filterTraces(traces, serviceName, traceLimit)
				writeTraceRows(&b, shownTraces)
			} else {
				fmt.Fprintf(&b, "- (unavailable: %v)\n", decErr)
				recordErr(decErr)
			}
		} else {
			if isNotFoundError(traceErr) {
				anyOK = true
				b.WriteString("- (none)\n")
			} else {
				fmt.Fprintf(&b, "- (unavailable: %v)\n", traceErr)
				recordErr(traceErr)
			}
		}

		// Surface failing traces even when recent traces are all OK.
		if !args.ErrorsOnly && traceFetchOK && traceCount > 0 && traceErrorCount > 0 && !hasErrorTrace(shownTraces) {
			errFetchLimit := errTraceCap
			if serviceName != "" {
				errFetchLimit = max(errTraceCap*4, minServiceFetchLimit)
			}
			errParams := map[string]any{
				"startTime": startParam,
				"endTime":   endParam,
				"query":     combineConditions(buildServiceCondition("searchTraceSummaries", serviceName), errorSpansQuery()),
				"limit":     errFetchLimit,
			}
			if errRaw, errCall := ds.CallRPC(ctx, "searchTraceSummaries", errParams); errCall == nil {
				var errTraces []discoverTraceSummary
				if json.Unmarshal(errRaw, &errTraces) == nil {
					filteredErrors := filterTraces(errTraces, serviceName, errTraceCap)
					if len(filteredErrors) > 0 {
						b.WriteByte('\n')
						if serviceName != "" {
							fmt.Fprintf(&b, "Recent error traces (service: %s):\n", serviceName)
						} else {
							b.WriteString("Recent error traces:\n")
						}
						writeTraceRows(&b, filteredErrors)
					}
				}
			}
		}
	}

	// 2b. Recent error logs (best-effort when query RPC is supported).
	if signalsEnabled["logs"] && bounds.ok {
		logLines, logOK := fetchDiscoverErrorLogs(ctx, ds, startStr, endStr, serviceName, errorLogCap)
		if logOK && (len(logLines) > 0 || signalsFiltered) {
			if serviceName != "" {
				fmt.Fprintf(&b, "\nRecent error logs (service: %s):\n", serviceName)
			} else {
				b.WriteString("\nRecent error logs:\n")
			}
			if len(logLines) == 0 {
				b.WriteString("- (none)\n")
			} else {
				for _, line := range logLines {
					b.WriteString(line)
					b.WriteByte('\n')
				}
			}
		}
	}

	// 3. Metrics via searchMetricSummaries.
	if signalsEnabled["metrics"] {
		b.WriteByte('\n')
		if serviceName != "" {
			fmt.Fprintf(&b, "Metrics (service: %s):\n", serviceName)
		} else {
			b.WriteString("Metrics:\n")
		}
		metricParams := map[string]any{
			"startTime": startParam,
			"endTime":   endParam,
			"limit":     metricFetchLimit,
		}
		if q := buildServiceCondition("searchMetricSummaries", serviceName); q != nil {
			metricParams["query"] = q
		}
		if metricRaw, metricErr := ds.CallRPC(ctx, "searchMetricSummaries", metricParams); metricErr == nil {
			var metrics []discoverMetricSummary
			if decErr := json.Unmarshal(metricRaw, &metrics); decErr == nil {
				anyOK = true
				writeMetricSection(&b, metrics, serviceName, metricLimit)
			} else {
				fmt.Fprintf(&b, "- (unavailable: %v)\n", decErr)
				recordErr(decErr)
			}
		} else {
			if isNotFoundError(metricErr) {
				anyOK = true
				b.WriteString("- (none)\n")
			} else {
				fmt.Fprintf(&b, "- (unavailable: %v)\n", metricErr)
				recordErr(metricErr)
			}
		}
	}

	// 4. Evaluation runs via searchEvalRunSummaries (optional section).
	if signalsEnabled["evals"] {
		evalParams := map[string]any{
			"startTime": evalStartParam,
			"endTime":   evalEndParam,
			"limit":     evalLimit,
		}
		if evalRaw, evalErr := ds.CallRPC(ctx, "searchEvalRunSummaries", evalParams); evalErr == nil {
			var runs []discoverEvalRunSummary
			if decErr := json.Unmarshal(evalRaw, &runs); decErr == nil {
				anyOK = true
				if len(runs) > 0 || signalsFiltered {
					b.WriteString("\nEvaluation runs:\n")
					if len(runs) == 0 {
						b.WriteString("- (none)\n")
					} else {
						writeEvalSection(&b, runs, evalLimit)
					}
				}
			} else {
				recordErr(decErr)
			}
		} else if !isNotFoundError(evalErr) {
			recordErr(evalErr)
		} else {
			anyOK = true
		}
	}

	if !anyOK && firstErr != nil {
		return toolError(fmt.Sprintf("discover_telemetry failed: %v", firstErr))
	}

	b.WriteByte('\n')
	if supportsUI {
		b.WriteString(discoverNextLine)
	} else {
		b.WriteString(discoverNextLineNoUI)
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: b.String()},
		},
	}
}

type discoverServiceRecord struct {
	ServiceIdentity  string `json:"serviceIdentity"`
	ServiceName      string `json:"serviceName"`
	ServiceNamespace string `json:"serviceNamespace"`
	TraceCount       uint64 `json:"traceCount"`
	SpanCount        uint64 `json:"spanCount"`
	ErrorSpanCount   uint64 `json:"errorSpanCount"`
	LogCount         uint64 `json:"logCount"`
	ErrorLogCount    uint64 `json:"errorLogCount"`
	MetricCount      uint64 `json:"metricCount"`
	DataPointCount   uint64 `json:"dataPointCount"`
	ExemplarCount    uint64 `json:"exemplarCount"`
}

func fetchDiscoverServiceRecords(ctx context.Context, ds DataSource, startStr, endStr, serviceName string, limit int) ([]discoverServiceRecord, error) {
	var q discovery.Query
	if startStr != "" {
		q.StartTime = &startStr
	}
	if endStr != "" {
		q.EndTime = &endStr
	}
	if serviceName != "" {
		q.Service = serviceName
	}
	var builder discovery.Builder
	sqlText := builder.Inline(builder.Services(q))
	raw, err := ds.CallRPC(ctx, "query", map[string]any{
		"sql":   sqlText,
		"limit": uint64(max(limit, 50)),
	})
	if err != nil {
		return nil, err
	}
	res, err := decodeQueryResult(raw)
	if err != nil {
		return nil, err
	}
	services := make([]discoverServiceRecord, 0, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) != 1 || row[0] == nil {
			continue
		}
		entryRaw, err := json.Marshal(row[0])
		if err != nil {
			continue
		}
		var svc discoverServiceRecord
		if json.Unmarshal(entryRaw, &svc) != nil {
			continue
		}
		services = append(services, svc)
	}
	sort.Slice(services, func(i, j int) bool {
		errI := services[i].ErrorSpanCount + services[i].ErrorLogCount
		errJ := services[j].ErrorSpanCount + services[j].ErrorLogCount
		if errI != errJ {
			return errI > errJ
		}
		totI := services[i].SpanCount + services[i].LogCount + services[i].DataPointCount
		totJ := services[j].SpanCount + services[j].LogCount + services[j].DataPointCount
		if totI != totJ {
			return totI > totJ
		}
		return services[i].ServiceName < services[j].ServiceName
	})
	return services, nil
}

func handleDiscoverServices(ctx context.Context, ds DataSource, win resolvedWindow, serviceName string, limit int) *mcp.CallToolResult {
	services, err := fetchDiscoverServiceRecords(ctx, ds, win.StartStr, win.EndStr, serviceName, limit)
	if err != nil {
		return toolError(fmt.Sprintf("discover_telemetry services failed: %v", err))
	}
	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	if len(services) == 0 {
		b.WriteString("Services: (none)")
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
	}
	if len(services) > limit {
		services = services[:limit]
	}
	b.WriteString("Services:\n")
	for _, s := range services {
		label := strings.TrimSpace(s.ServiceName)
		if label == "" {
			label = "(unnamed)"
		}
		if ns := strings.TrimSpace(s.ServiceNamespace); ns != "" {
			label = ns + "/" + label
		}
		fmt.Fprintf(&b, "- %s | %d traces, %d spans (%d errors), %d logs (%d errors), %d metrics (%d datapoints)",
			escapeQueryDisplay(label), s.TraceCount, s.SpanCount, s.ErrorSpanCount, s.LogCount, s.ErrorLogCount, s.MetricCount, s.DataPointCount)
		if s.ServiceIdentity != "" {
			fmt.Fprintf(&b, " | id=%s", s.ServiceIdentity)
		}
		b.WriteByte('\n')
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimRight(b.String(), "\n")}}}
}

func handleDiscoverConnections(ctx context.Context, ds DataSource, win resolvedWindow, serviceName string, limit int) *mcp.CallToolResult {
	var refs []string
	if serviceName != "" {
		if norm, err := discovery.NormalizeServiceRef(serviceName); err == nil {
			refs = []string{norm}
		} else {
			svcs, svcErr := fetchDiscoverServiceRecords(ctx, ds, win.StartStr, win.EndStr, serviceName, 50)
			if svcErr != nil {
				return toolError(fmt.Sprintf("discover_telemetry connections failed resolving service %q: %v", serviceName, svcErr))
			}
			for _, s := range svcs {
				if s.ServiceIdentity != "" && (strings.EqualFold(s.ServiceName, serviceName) || strings.EqualFold(s.ServiceNamespace+"/"+s.ServiceName, serviceName)) {
					refs = append(refs, s.ServiceIdentity)
				}
			}
		}
	} else {
		svcs, svcErr := fetchDiscoverServiceRecords(ctx, ds, win.StartStr, win.EndStr, "", 16)
		if svcErr != nil {
			return toolError(fmt.Sprintf("discover_telemetry connections failed: %v", svcErr))
		}
		for i, s := range svcs {
			if i >= 16 {
				break
			}
			if s.ServiceIdentity != "" {
				refs = append(refs, s.ServiceIdentity)
			}
		}
	}

	type connEdge struct {
		SourceName     string
		TargetName     string
		SpanCount      uint64
		TraceCount     uint64
		ErrorSpanCount uint64
	}
	seen := make(map[string]bool)
	var edges []connEdge
	for _, ref := range refs {
		opts := map[string]any{
			"kind":            "connections",
			"serviceIdentity": ref,
			"limit":           min(limit, 50),
			"offset":          uint64(0),
		}
		if win.StartStr != "" {
			opts["startTime"] = win.StartStr
		}
		if win.EndStr != "" {
			opts["endTime"] = win.EndStr
		}
		raw, err := ds.CallRPC(ctx, "discoverTelemetry", map[string]any{"options": opts})
		if err != nil {
			return toolError(fmt.Sprintf("discover_telemetry connections failed: %v", err))
		}
		var page struct {
			Rows [][]json.RawMessage `json:"rows"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return toolError(fmt.Sprintf("decode connections: %v", err))
		}
		for _, row := range page.Rows {
			if len(row) != 1 {
				continue
			}
			var edge struct {
				Source struct {
					ServiceIdentity string `json:"serviceIdentity"`
					ServiceName     string `json:"serviceName"`
				} `json:"source"`
				Target struct {
					ServiceIdentity string `json:"serviceIdentity"`
					ServiceName     string `json:"serviceName"`
				} `json:"target"`
				SpanCount      uint64 `json:"spanCount"`
				TraceCount     uint64 `json:"traceCount"`
				ErrorSpanCount uint64 `json:"errorSpanCount"`
			}
			if json.Unmarshal(row[0], &edge) != nil {
				continue
			}
			key := edge.Source.ServiceIdentity + "->" + edge.Target.ServiceIdentity
			if seen[key] {
				continue
			}
			seen[key] = true
			edges = append(edges, connEdge{
				SourceName:     edge.Source.ServiceName,
				TargetName:     edge.Target.ServiceName,
				SpanCount:      edge.SpanCount,
				TraceCount:     edge.TraceCount,
				ErrorSpanCount: edge.ErrorSpanCount,
			})
		}
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].ErrorSpanCount != edges[j].ErrorSpanCount {
			return edges[i].ErrorSpanCount > edges[j].ErrorSpanCount
		}
		return edges[i].SpanCount > edges[j].SpanCount
	})
	if len(edges) > limit {
		edges = edges[:limit]
	}

	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	if len(edges) == 0 {
		b.WriteString("Connections: (none)")
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
	}
	b.WriteString("Connections:\n")
	for _, e := range edges {
		fmt.Fprintf(&b, "- %s -> %s | %d spans, %d traces, %d errors\n",
			escapeQueryDisplay(e.SourceName), escapeQueryDisplay(e.TargetName), e.SpanCount, e.TraceCount, e.ErrorSpanCount)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimRight(b.String(), "\n")}}}
}

func resolveDiscoverAttrSignal(signals []string) (string, error) {
	if len(signals) == 0 {
		return "", nil
	}
	if len(signals) > 1 {
		return "", fmt.Errorf("pass at most one signal for attribute discovery")
	}
	s := strings.ToLower(strings.TrimSpace(signals[0]))
	switch s {
	case "traces", "logs", "metrics":
		return s, nil
	default:
		return "", fmt.Errorf("invalid attribute signal %q: expected traces, logs, or metrics", signals[0])
	}
}

func handleDiscoverAttributeKeys(ctx context.Context, ds DataSource, win resolvedWindow, serviceName string, signals []string, ownerType string, limit int) *mcp.CallToolResult {
	signal, err := resolveDiscoverAttrSignal(signals)
	if err != nil {
		return toolError(err.Error())
	}
	q := discovery.Query{StartTime: stringPtrIfNonEmpty(win.StartStr), EndTime: stringPtrIfNonEmpty(win.EndStr), Service: serviceName}
	var builder discovery.Builder
	records, err := builder.AttributeKeyRecords(q, signal, strings.TrimSpace(ownerType))
	if err != nil {
		return toolError(err.Error())
	}
	sqlText := builder.Inline(builder.AttributeKeys(q, records))
	raw, err := ds.CallRPC(ctx, "query", map[string]any{"sql": sqlText, "limit": uint64(limit)})
	if err != nil {
		return toolError(fmt.Sprintf("discover_telemetry attributeKeys failed: %v", err))
	}
	res, err := decodeQueryResult(raw)
	if err != nil {
		return toolError(fmt.Sprintf("decode attributeKeys: %v", err))
	}
	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	if len(res.Rows) == 0 {
		b.WriteString("Attribute keys: (none)")
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
	}
	b.WriteString("Attribute keys:\n")
	for _, row := range res.Rows {
		if len(row) != 1 || row[0] == nil {
			continue
		}
		entryRaw, _ := json.Marshal(row[0])
		var entry struct {
			Key     string `json:"key"`
			Kind    string `json:"kind"`
			FoundOn []struct {
				Signal    string `json:"signal"`
				OwnerType string `json:"ownerType"`
			} `json:"foundOn"`
		}
		if json.Unmarshal(entryRaw, &entry) != nil {
			continue
		}
		locs := make([]string, 0, len(entry.FoundOn))
		for _, loc := range entry.FoundOn {
			locs = append(locs, loc.Signal+"/"+loc.OwnerType)
		}
		fmt.Fprintf(&b, "- %s (%s) | %s\n", escapeQueryDisplay(entry.Key), escapeQueryDisplay(entry.Kind), strings.Join(locs, ", "))
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimRight(b.String(), "\n")}}}
}

func handleDiscoverAttributeValues(ctx context.Context, ds DataSource, win resolvedWindow, serviceName string, signals []string, ownerType, attrKey string, limit int) *mcp.CallToolResult {
	signal, err := resolveDiscoverAttrSignal(signals)
	if err != nil {
		return toolError(err.Error())
	}
	q := discovery.Query{StartTime: stringPtrIfNonEmpty(win.StartStr), EndTime: stringPtrIfNonEmpty(win.EndStr), Service: serviceName}
	var builder discovery.Builder
	records, err := builder.AttributeRecords(q, signal, strings.TrimSpace(ownerType))
	if err != nil {
		return toolError(err.Error())
	}
	sqlText := builder.Inline(builder.AttributeValues(q, records, attrKey))
	raw, err := ds.CallRPC(ctx, "query", map[string]any{"sql": sqlText, "limit": uint64(limit)})
	if err != nil {
		return toolError(fmt.Sprintf("discover_telemetry attributeValues failed: %v", err))
	}
	res, err := decodeQueryResult(raw)
	if err != nil {
		return toolError(fmt.Sprintf("decode attributeValues: %v", err))
	}
	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	if len(res.Rows) == 0 {
		fmt.Fprintf(&b, "Attribute values for %s: (none)", escapeQueryDisplay(attrKey))
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
	}
	fmt.Fprintf(&b, "Attribute values for %s:\n", escapeQueryDisplay(attrKey))
	for _, row := range res.Rows {
		if len(row) != 1 || row[0] == nil {
			continue
		}
		entryRaw, _ := json.Marshal(row[0])
		var entry struct {
			Value             json.RawMessage `json:"value"`
			Count             uint64          `json:"count"`
			RelativeFrequency float64         `json:"relativeFrequency"`
		}
		if json.Unmarshal(entryRaw, &entry) != nil {
			continue
		}
		fmt.Fprintf(&b, "- %s | %d (%.1f%%)\n", escapeQueryDisplay(string(entry.Value)), entry.Count, entry.RelativeFrequency*100)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimRight(b.String(), "\n")}}}
}

func stringPtrIfNonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func fetchDiscoverServices(ctx context.Context, ds DataSource, startStr, endStr, serviceName string, cap int) []string {
	var q discovery.Query
	if startStr != "" {
		q.StartTime = &startStr
	}
	if endStr != "" {
		q.EndTime = &endStr
	}
	if serviceName != "" {
		q.Service = serviceName
	}
	var builder discovery.Builder
	sqlText := builder.Inline(builder.Services(q))
	raw, err := ds.CallRPC(ctx, "query", map[string]any{
		"sql":   sqlText,
		"limit": uint64(50),
	})
	if err != nil {
		return nil
	}
	res, err := decodeQueryResult(raw)
	if err != nil || len(res.Rows) == 0 {
		return nil
	}
	services := make([]discoverServiceSummary, 0, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) != 1 || row[0] == nil {
			continue
		}
		entryRaw, err := json.Marshal(row[0])
		if err != nil {
			continue
		}
		var svc discoverServiceSummary
		if json.Unmarshal(entryRaw, &svc) != nil {
			continue
		}
		services = append(services, svc)
	}
	if len(services) == 0 {
		return nil
	}
	sort.Slice(services, func(i, j int) bool {
		errI := services[i].ErrorSpanCount + services[i].ErrorLogCount
		errJ := services[j].ErrorSpanCount + services[j].ErrorLogCount
		if errI != errJ {
			return errI > errJ
		}
		totI := services[i].SpanCount + services[i].LogCount + services[i].DataPointCount
		totJ := services[j].SpanCount + services[j].LogCount + services[j].DataPointCount
		if totI != totJ {
			return totI > totJ
		}
		return services[i].ServiceName < services[j].ServiceName
	})
	if len(services) > cap {
		services = services[:cap]
	}
	lines := make([]string, 0, len(services))
	for _, s := range services {
		label := strings.TrimSpace(s.ServiceName)
		if label == "" {
			label = "(unnamed)"
		}
		if ns := strings.TrimSpace(s.ServiceNamespace); ns != "" {
			label = ns + "/" + label
		}
		lines = append(lines, fmt.Sprintf("- %s | %d spans (%d errors), %d logs (%d errors), %d metrics",
			escapeQueryDisplay(label), s.SpanCount, s.ErrorSpanCount, s.LogCount, s.ErrorLogCount, s.MetricCount))
	}
	return lines
}

func fetchDiscoverErrorLogs(ctx context.Context, ds DataSource, startStr, endStr, serviceName string, cap int) ([]string, bool) {
	where := []string{"(severity_number >= 17 or upper(severity_text) in ('ERROR', 'FATAL', 'CRITICAL'))"}
	if startStr != "" {
		where = append(where, "coalesce(nullif(timestamp, 0), observed_timestamp) >= "+startStr+"::ubigint")
	}
	if endStr != "" {
		where = append(where, "coalesce(nullif(timestamp, 0), observed_timestamp) <= "+endStr+"::ubigint")
	}
	if serviceName != "" {
		where = append(where, "lower(service_name) = lower("+sqlStringLiteral(serviceName)+")")
	}
	sqlText := "select id::varchar, service_name, severity_text, coalesce(otel_value_text(body), ''), coalesce(trace_id_wire(trace_id), '') " +
		"from logs where " + strings.Join(where, " and ") +
		" order by coalesce(nullif(timestamp, 0), observed_timestamp) desc"
	raw, err := ds.CallRPC(ctx, "query", map[string]any{
		"sql":   sqlText,
		"limit": uint64(cap),
	})
	if err != nil {
		return nil, false
	}
	res, err := decodeQueryResult(raw)
	if err != nil {
		return nil, false
	}
	lines := make([]string, 0, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) < 5 {
			continue
		}
		id := formatQueryValue(row[0])
		svc := strings.TrimSpace(formatQueryValue(row[1]))
		if svc == "" {
			svc = "unknown"
		}
		sev := strings.TrimSpace(formatQueryValue(row[2]))
		if sev == "" {
			sev = "ERROR"
		}
		body := truncateUTF8Bytes(formatQueryValue(row[3]), 80)
		body = escapeQueryDisplay(body)
		traceID := strings.TrimSpace(formatQueryValue(row[4]))
		parts := []string{id, escapeQueryDisplay(svc), escapeQueryDisplay(sev), body}
		if !isZeroTraceID(traceID) {
			parts = append(parts, "traceId="+traceID)
		}
		lines = append(lines, "- "+strings.Join(parts, " | "))
	}
	return lines, true
}

func writeStatsSectionWithBounds(b *strings.Builder, stats discoverStatsPayload, bounds discoverSignalBounds) {
	formatSpan := func(minNs, maxNs uint64, fallback *string) string {
		if minNs > 0 && maxNs > 0 {
			return fmt.Sprintf(", earliest %s to latest %s", formatNsRFC3339(minNs), formatNsRFC3339(maxNs))
		}
		if latest := formatUnixNanoShort(fallback); latest != "" {
			return fmt.Sprintf(", latest %s", latest)
		}
		return ""
	}
	if stats.Traces != nil {
		fmt.Fprintf(b, "- traces: %d traces, %d spans, %d errors (%d services)%s\n",
			stats.Traces.TraceCount, stats.Traces.SpanCount, stats.Traces.ErrorCount, stats.Traces.ServiceCount,
			formatSpan(bounds.spansMin, bounds.spansMax, stats.Traces.LastReceived))
	}
	if stats.Logs != nil {
		fmt.Fprintf(b, "- logs: %d logs, %d errors%s\n",
			stats.Logs.LogCount, stats.Logs.ErrorCount,
			formatSpan(bounds.logsMin, bounds.logsMax, stats.Logs.LastReceived))
	}
	if stats.Metrics != nil {
		fmt.Fprintf(b, "- metrics: %d metrics, %d datapoints%s\n",
			stats.Metrics.MetricCount, stats.Metrics.DataPointCount,
			formatSpan(bounds.metricsMin, bounds.metricsMax, stats.Metrics.LastReceived))
	}
	if stats.Evals != nil && (stats.Evals.RunCount > 0 || stats.Evals.CaseCount > 0 || stats.Evals.ResultCount > 0) {
		fmt.Fprintf(b, "- evals: %d runs, %d cases", stats.Evals.RunCount, stats.Evals.CaseCount)
		if stats.Evals.ErrorCount > 0 {
			fmt.Fprintf(b, ", %d errors", stats.Evals.ErrorCount)
		}
		if latest := formatUnixNanoShort(stats.Evals.LastReceived); latest != "" {
			fmt.Fprintf(b, ", latest %s", latest)
		}
		b.WriteByte('\n')
	}
	if len(stats.Rejections) > 0 {
		parts := make([]string, 0, len(stats.Rejections))
		for _, rej := range stats.Rejections {
			parts = append(parts, fmt.Sprintf("%s/%s (%d)", rej.Signal, rej.Kind, rej.Occurrences))
		}
		fmt.Fprintf(b, "- rejections: %s\n", strings.Join(parts, ", "))
	}
	if stats.Traces == nil && stats.Logs == nil && stats.Metrics == nil && stats.Evals == nil && len(stats.Rejections) == 0 {
		b.WriteString("- (none)\n")
	}
}

func errorSpansQuery() map[string]any {
	return map[string]any{
		"id":   "mcp-error-spans",
		"type": "condition",
		"query": map[string]any{
			"field": map[string]any{
				"name":        "statusCode",
				"searchScope": "field",
				"type":        "string",
			},
			"fieldOperator": "=",
			"value":         "Error",
		},
	}
}

func filterTraces(traces []discoverTraceSummary, serviceName string, limit int) []discoverTraceSummary {
	out := make([]discoverTraceSummary, 0, min(len(traces), limit))
	for _, tr := range traces {
		svc := ""
		if tr.RootSpan != nil {
			svc = strings.TrimSpace(tr.RootSpan.ServiceName)
		}
		if serviceName != "" && !strings.EqualFold(svc, serviceName) {
			continue
		}
		out = append(out, tr)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func hasErrorTrace(traces []discoverTraceSummary) bool {
	for _, tr := range traces {
		if tr.ErrorCount > 0 {
			return true
		}
	}
	return false
}

func writeTraceRows(b *strings.Builder, traces []discoverTraceSummary) {
	if len(traces) == 0 {
		b.WriteString("- (none)\n")
		return
	}
	for _, tr := range traces {
		svc := ""
		rootName := ""
		if tr.RootSpan != nil {
			svc = strings.TrimSpace(tr.RootSpan.ServiceName)
			rootName = strings.TrimSpace(tr.RootSpan.Name)
		}
		if svc == "" {
			svc = "unknown"
		}
		if rootName == "" {
			rootName = "(no root span)"
		}
		details := make([]string, 0, 3)
		if dur, err := strconv.ParseInt(tr.DurationNs, 10, 64); err == nil && dur >= 0 {
			details = append(details, formatDurationNs(dur))
		}
		details = append(details, pluralize(tr.SpanCount, "span", "spans"))
		details = append(details, pluralize(tr.ErrorCount, "error", "errors"))
		fmt.Fprintf(b, "- %s | %s | %s | %s\n", tr.TraceID, escapeQueryDisplay(svc), escapeQueryDisplay(rootName), strings.Join(details, ", "))
	}
}

func writeMetricSection(b *strings.Builder, metrics []discoverMetricSummary, serviceName string, limit int) {
	shown := 0
	for _, m := range metrics {
		svc := strings.TrimSpace(m.ServiceName)
		if serviceName != "" && !strings.EqualFold(svc, serviceName) {
			continue
		}
		qualifiers := make([]string, 0, 3)
		if m.MetricType != "" {
			qualifiers = append(qualifiers, m.MetricType)
		}
		if m.AggregationTemporality != "" {
			qualifiers = append(qualifiers, m.AggregationTemporality)
		}
		if m.Unit != "" {
			qualifiers = append(qualifiers, m.Unit)
		}
		label := escapeQueryDisplay(m.Name)
		if len(qualifiers) > 0 {
			label = fmt.Sprintf("%s (%s)", label, strings.Join(qualifiers, ", "))
		}
		parts := []string{m.MetricRef, label}
		if svc != "" {
			parts = append(parts, escapeQueryDisplay(svc))
		}
		parts = append(parts, fmt.Sprintf("%d series, %s", m.SeriesCount, pluralize(m.DataPointCount, "datapoint", "datapoints")))
		fmt.Fprintf(b, "- %s\n", strings.Join(parts, " | "))
		shown++
		if shown >= limit {
			break
		}
	}
	if shown == 0 {
		b.WriteString("- (none)\n")
	}
}

func writeEvalSection(b *strings.Builder, runs []discoverEvalRunSummary, limit int) {
	shown := 0
	for _, run := range runs {
		labelParts := make([]string, 0, 2)
		if run.ID != "" {
			labelParts = append(labelParts, run.ID)
		}
		if ds := strings.TrimSpace(run.Evaluation); ds != "" {
			labelParts = append(labelParts, escapeQueryDisplay(ds))
		}
		name := strings.TrimSpace(run.Name)
		model := strings.TrimSpace(run.Model)
		switch {
		case name != "" && model != "" && name != model:
			labelParts = append(labelParts, fmt.Sprintf("%s (%s)", escapeQueryDisplay(name), escapeQueryDisplay(model)))
		case name != "":
			labelParts = append(labelParts, escapeQueryDisplay(name))
		case model != "":
			labelParts = append(labelParts, escapeQueryDisplay(model))
		}
		stats := []string{pluralize(run.CaseCount, "case", "cases")}
		if rate := formatPassRate(run.PassRate); rate != "" {
			stats = append(stats, rate+" pass")
		}
		labelParts = append(labelParts, strings.Join(stats, ", "))
		fmt.Fprintf(b, "- %s\n", strings.Join(labelParts, " | "))
		shown++
		if shown >= limit {
			break
		}
	}
}

func pluralize(n int64, singular, plural string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", singular)
	}
	return fmt.Sprintf("%d %s", n, plural)
}

func formatUnixNanoShort(raw *string) string {
	if raw == nil {
		return ""
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return ""
	}
	ns, err := strconv.ParseUint(trimmed, 10, 64)
	if err != nil {
		return ""
	}
	return time.Unix(int64(ns/uint64(time.Second)), int64(ns%uint64(time.Second))).UTC().Format(time.RFC3339)
}

func formatPassRate(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var rate float64
	if err := json.Unmarshal(trimmed, &rate); err != nil {
		return ""
	}
	if math.IsNaN(rate) || math.IsInf(rate, 0) {
		return ""
	}
	return fmt.Sprintf("%.1f%%", rate*100)
}

func decodeQueryResult(raw json.RawMessage) (queryResult, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return queryResult{}, err
	}
	if fields == nil {
		return queryResult{}, errors.New("result must be an object")
	}

	columnsRaw, ok := fields["columns"]
	if !ok {
		return queryResult{}, errors.New("missing columns")
	}
	if isJSONNull(columnsRaw) {
		return queryResult{}, errors.New("columns must be an array")
	}
	var columnValues []json.RawMessage
	if err := json.Unmarshal(columnsRaw, &columnValues); err != nil {
		return queryResult{}, fmt.Errorf("decode columns: %w", err)
	}
	columns := make([]queryColumn, len(columnValues))
	for i, rawColumn := range columnValues {
		var columnFields map[string]json.RawMessage
		if err := json.Unmarshal(rawColumn, &columnFields); err != nil || columnFields == nil {
			return queryResult{}, fmt.Errorf("decode columns[%d]: must be an object", i)
		}
		name, nameOK := columnFields["name"]
		columnType, typeOK := columnFields["type"]
		if !nameOK || !typeOK {
			return queryResult{}, fmt.Errorf("decode columns[%d]: missing name or type", i)
		}
		if isJSONNull(name) || isJSONNull(columnType) {
			return queryResult{}, fmt.Errorf("decode columns[%d]: name and type must be strings", i)
		}
		if err := json.Unmarshal(name, &columns[i].Name); err != nil {
			return queryResult{}, fmt.Errorf("decode columns[%d].name: %w", i, err)
		}
		if err := json.Unmarshal(columnType, &columns[i].Type); err != nil {
			return queryResult{}, fmt.Errorf("decode columns[%d].type: %w", i, err)
		}
	}

	rowsRaw, ok := fields["rows"]
	if !ok {
		return queryResult{}, errors.New("missing rows")
	}
	if isJSONNull(rowsRaw) {
		return queryResult{}, errors.New("rows must be an array")
	}
	var rowValues []json.RawMessage
	if err := json.Unmarshal(rowsRaw, &rowValues); err != nil {
		return queryResult{}, fmt.Errorf("decode rows: %w", err)
	}
	rows := make([][]any, len(rowValues))
	for i, rawRow := range rowValues {
		if isJSONNull(rawRow) {
			return queryResult{}, fmt.Errorf("decode rows[%d]: must be an array", i)
		}
		dec := json.NewDecoder(bytes.NewReader(rawRow))
		dec.UseNumber()
		if err := dec.Decode(&rows[i]); err != nil {
			return queryResult{}, fmt.Errorf("decode rows[%d]: %w", i, err)
		}
		if len(rows[i]) != len(columns) {
			return queryResult{}, fmt.Errorf("decode rows[%d]: got %d values for %d columns", i, len(rows[i]), len(columns))
		}
	}

	truncatedRaw, ok := fields["truncated"]
	if !ok {
		return queryResult{}, errors.New("missing truncated")
	}
	if isJSONNull(truncatedRaw) {
		return queryResult{}, errors.New("truncated must be a boolean")
	}
	var truncated bool
	if err := json.Unmarshal(truncatedRaw, &truncated); err != nil {
		return queryResult{}, fmt.Errorf("decode truncated: %w", err)
	}

	return queryResult{Columns: columns, Rows: rows, Truncated: truncated}, nil
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "...[truncated]"
}

func formatQueryTableWithLimit(result queryResult, maxBytes int) string {
	if len(result.Columns) == 0 {
		return "(0 rows)"
	}

	widths := make([]int, len(result.Columns))
	headers := make([]string, len(result.Columns))
	for i, column := range result.Columns {
		headers[i] = escapeQueryDisplay(column.Name)
		widths[i] = uniseg.StringWidth(headers[i])
	}

	rows := make([][]string, len(result.Rows))
	for rowIndex, row := range result.Rows {
		rows[rowIndex] = make([]string, len(result.Columns))
		for columnIndex := range result.Columns {
			value := "NULL"
			if columnIndex < len(row) && row[columnIndex] != nil {
				value = formatQueryValue(row[columnIndex])
			}
			value = truncateUTF8Bytes(value, maxQueryCellBytes)
			value = escapeQueryDisplay(value)
			rows[rowIndex][columnIndex] = value
			widths[columnIndex] = max(widths[columnIndex], uniseg.StringWidth(value))
		}
	}

	formatLine := func(values []string) string {
		var line strings.Builder
		for i, value := range values {
			if i > 0 {
				line.WriteString("  ")
			}
			line.WriteString(value)
			line.WriteString(strings.Repeat(" ", widths[i]-uniseg.StringWidth(value)))
		}
		line.WriteByte('\n')
		return line.String()
	}

	var output strings.Builder
	output.WriteString(formatLine(headers))
	underlines := make([]string, len(widths))
	for i, width := range widths {
		underlines[i] = strings.Repeat("-", width)
	}
	output.WriteString(formatLine(underlines))
	if len(rows) == 0 {
		output.WriteString("(0 rows)")
		return output.String()
	}
	shown := 0
	byteCapped := false
	for _, row := range rows {
		line := formatLine(row)
		if maxBytes > 0 && shown > 0 && output.Len()+len(line) > maxBytes {
			byteCapped = true
			break
		}
		output.WriteString(line)
		shown++
	}
	if byteCapped {
		fmt.Fprintf(&output, "[%d of %d rows shown (%d byte response cap). Project fewer columns, truncate large text or attributes, or aggregate with GROUP BY.]\n", shown, len(rows), maxBytes)
	} else if result.Truncated {
		fmt.Fprintf(&output, "[%d rows shown. Pass a higher limit (up to %d) or narrow with WHERE to see more.]\n", shown, maxQueryLimit)
	}
	return strings.TrimRight(output.String(), "\n")
}

func emptyQueryRecoveryHint(ctx context.Context, ds DataSource, sqlText string) string {
	raw, err := ds.CallRPC(ctx, "getStats", []any{})
	if err != nil {
		return ""
	}
	var stats discoverStatsPayload
	if json.Unmarshal(raw, &stats) != nil {
		return ""
	}
	var parts []string
	var total uint64
	if stats.Traces != nil {
		total += stats.Traces.SpanCount
		if stats.Traces.SpanCount > 0 {
			entry := fmt.Sprintf("%d spans", stats.Traces.SpanCount)
			if latest := formatUnixNanoShort(stats.Traces.LastReceived); latest != "" {
				entry += fmt.Sprintf(" (latest %s)", latest)
			}
			parts = append(parts, entry)
		}
	}
	if stats.Logs != nil {
		total += stats.Logs.LogCount
		if stats.Logs.LogCount > 0 {
			entry := fmt.Sprintf("%d logs", stats.Logs.LogCount)
			if latest := formatUnixNanoShort(stats.Logs.LastReceived); latest != "" {
				entry += fmt.Sprintf(" (latest %s)", latest)
			}
			parts = append(parts, entry)
		}
	}
	if stats.Metrics != nil {
		total += stats.Metrics.MetricCount
		if stats.Metrics.MetricCount > 0 {
			entry := fmt.Sprintf("%d metrics", stats.Metrics.MetricCount)
			if latest := formatUnixNanoShort(stats.Metrics.LastReceived); latest != "" {
				entry += fmt.Sprintf(" (latest %s)", latest)
			}
			parts = append(parts, entry)
		}
	}
	if stats.Evals != nil {
		total += stats.Evals.RunCount
		if stats.Evals.RunCount > 0 {
			parts = append(parts, fmt.Sprintf("%d eval runs", stats.Evals.RunCount))
		}
	}
	if total == 0 {
		return "Hint: no telemetry is stored in the active database yet."
	}
	lower := strings.ToLower(sqlText)
	extra := "Call discover_telemetry to inspect available service names, time bounds, and IDs."
	if strings.Contains(lower, "attributes[") || strings.Contains(lower, "otel_value_text") {
		extra = "Verify exact service_name and attribute keys with discover_telemetry or json_keys(attributes::json)."
	}
	return fmt.Sprintf("Hint: active database has %s. %s", strings.Join(parts, ", "), extra)
}

func formatQueryValue(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case bool:
		return strconv.FormatBool(value)
	case json.Number:
		return value.String()
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			return fmt.Sprint(value)
		}
		return string(encoded)
	}
}

func escapeQueryDisplay(value string) string {
	var escaped strings.Builder
	for _, r := range value {
		switch r {
		case '\n':
			escaped.WriteString(`\n`)
		case '\r':
			escaped.WriteString(`\r`)
		case '\t':
			escaped.WriteString(`\t`)
		case '\x1b':
			escaped.WriteString(`\u001b`)
		default:
			if unicode.IsControl(r) {
				fmt.Fprintf(&escaped, `\u%04x`, r)
			} else {
				escaped.WriteRune(r)
			}
		}
	}
	return escaped.String()
}

func queryToolErrorHint(statement string, err error) string {
	msg := duckDBDiagnosticHeader(err.Error())

	if strings.Contains(msg, "multiple statements") ||
		(strings.Contains(msg, "Expected a single SELECT statement") && hasMultipleSQLStatements(statement)) {
		return "Hint: query_telemetry runs one SELECT, SHOW, or DESCRIBE per call. Run each statement separately."
	}
	if strings.Contains(strings.ToLower(statement), "within group") || strings.Contains(msg, "WITHIN GROUP") {
		return "Hint: DuckDB uses quantile_cont(expr, 0.95) instead of WITHIN GROUP (do not use approx_quantile for exact quantiles). " + querySchemaGuideSuffix
	}
	if strings.Contains(msg, "Catalog Error:") && strings.Contains(msg, "Table") {
		return "Hint: tables are spans, logs, metrics, metric_series, metric_datapoints, exemplars, events, links, eval_experiments, eval_cases, eval_results, eval_grades, eval_steps, eval_tags, eval_notes. " + querySchemaGuideSuffix
	}
	if strings.Contains(msg, "Catalog Error:") && strings.Contains(msg, "Scalar Function") {
		if strings.Contains(msg, "parent_span_id_wire") {
			return "Hint: use span_id_wire(parent_span_id) for 16-hex span IDs. " + querySchemaGuideSuffix
		}
		if strings.Contains(msg, "date_bin") {
			return "Hint: DuckDB uses time_bucket(interval '5 minutes', ts) instead of date_bin. " + querySchemaGuideSuffix
		}
		if strings.Contains(msg, "otel_value_int") {
			return "Hint: use try_cast(otel_value_text(col) as bigint) instead of otel_value_int. " + querySchemaGuideSuffix
		}
	}
	if isVariantJSONOrMapError(msg) || strings.Contains(msg, "VARIANT") {
		return "Hint: attributes and logs.body are DuckDB VARIANT values, not JSON or MAP. Use otel_value_text(attributes['key']) or otel_value_text(body) before casting or comparing, or json_keys(attributes::json) to list attribute keys. " + querySchemaGuideSuffix
	}
	if isTimestampMismatchError(statement, msg) {
		return "Hint: timestamps are ubigint nanoseconds. Use epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint. " + querySchemaGuideSuffix
	}
	lower := strings.ToLower(statement)
	if strings.Contains(msg, "Conversion Error:") && strings.Contains(msg, "to UINT64") &&
		(strings.Contains(lower, "span_id") || strings.Contains(lower, "parent_span_id")) {
		return "Hint: span_id and parent_span_id are ubigint. Filter 16-hex IDs with span_id_wire(span_id) = '<16-hex>'. " + querySchemaGuideSuffix
	}
	if strings.Contains(msg, "Conversion Error:") && strings.Contains(msg, "Could not convert string") &&
		(!strings.Contains(msg, "to UINT64") || strings.Contains(strings.ToLower(statement), "otel_value_text")) {
		return "Hint: use try_cast(otel_value_text(col) as double) or bigint so empty or non-numeric values return null instead of failing. " + querySchemaGuideSuffix
	}
	if strings.Contains(msg, "Binder Error:") && strings.Contains(msg, "service_name") && strings.Contains(strings.ToLower(statement), "metric_series") {
		return "Hint: metric_series has no service_name column. Join metrics m on m.id = metric_series.metric_id. " + querySchemaGuideSuffix
	}
	if strings.Contains(msg, "Binder Error:") &&
		(strings.Contains(msg, "not found") || strings.Contains(msg, "does not have a column")) {
		return "Hint: run query_telemetry with 'describe <table>' for exact columns (spans use end_time - start_time). " + querySchemaGuideSuffix
	}
	if strings.Contains(strings.ToLower(msg), "read-only") || strings.Contains(strings.ToLower(msg), "query rejected") {
		return "Hint: query_telemetry runs one read-only SELECT, SHOW, or DESCRIBE statement."
	}
	return "Hint: " + querySchemaGuideSuffix
}

func isVariantJSONOrMapError(msg string) bool {
	if strings.Contains(msg, "Malformed JSON") {
		return true
	}
	if (strings.Contains(msg, "Function") || strings.Contains(msg, "Scalar Function") || strings.Contains(msg, "No function matches")) &&
		(strings.Contains(msg, "json_keys") || strings.Contains(msg, "json_extract") || strings.Contains(msg, "map_keys")) {
		return true
	}
	return strings.Contains(msg, "VARIANT") && (strings.Contains(msg, "UNNEST") || strings.Contains(msg, "unnest"))
}

func duckDBDiagnosticHeader(errMsg string) string {
	header, _, _ := strings.Cut(errMsg, "\nLINE ")
	return header
}

func hasMultipleSQLStatements(statement string) bool {
	sawSemicolon := false
	blockCommentDepth := 0
	for i := 0; i < len(statement); i++ {
		ch := statement[i]
		if blockCommentDepth > 0 {
			if ch == '/' && i+1 < len(statement) && statement[i+1] == '*' {
				blockCommentDepth++
				i++
			} else if ch == '*' && i+1 < len(statement) && statement[i+1] == '/' {
				blockCommentDepth--
				i++
			}
			continue
		}
		if ch == '-' && i+1 < len(statement) && statement[i+1] == '-' {
			for i+1 < len(statement) && statement[i+1] != '\n' {
				i++
			}
			continue
		}
		if ch == '/' && i+1 < len(statement) && statement[i+1] == '*' {
			blockCommentDepth++
			i++
			continue
		}
		if ch == '\'' || ch == '"' {
			quote := ch
			for i++; i < len(statement); i++ {
				if statement[i] == quote {
					if i+1 < len(statement) && statement[i+1] == quote {
						i++
						continue
					}
					break
				}
			}
			if sawSemicolon {
				return true
			}
			continue
		}
		if ch == ';' {
			sawSemicolon = true
			continue
		}
		if sawSemicolon && !unicode.IsSpace(rune(ch)) {
			return true
		}
	}
	return false
}

func isTimestampMismatchError(statement, msg string) bool {
	if strings.Contains(msg, "epoch_ns(") {
		return true
	}
	if strings.Contains(msg, "Epoch seconds out of range for TIMESTAMP") {
		return true
	}
	if strings.Contains(msg, "UBIGINT") &&
		(strings.Contains(msg, "TIMESTAMP") || strings.Contains(msg, "DATE") || strings.Contains(msg, "INTERVAL")) {
		return true
	}
	if strings.Contains(msg, "Conversion Error:") && strings.Contains(msg, "to UINT64") {
		return mentionsTimestampColumn(statement) || containsTimestampLiteral(msg)
	}
	return false
}

func mentionsTimestampColumn(statement string) bool {
	lower := strings.ToLower(statement)
	for _, col := range []string{"start_time", "end_time", "timestamp", "observed_timestamp"} {
		if strings.Contains(lower, col) {
			return true
		}
	}
	return false
}

func containsTimestampLiteral(msg string) bool {
	const prefix = "Could not convert string '"
	_, rest, ok := strings.Cut(msg, prefix)
	if !ok {
		return false
	}
	literal, _, ok := strings.Cut(rest, "'")
	if !ok || len(literal) < 10 {
		return false
	}
	return literal[4] == '-' && literal[7] == '-' &&
		literal[0] >= '0' && literal[0] <= '9' &&
		literal[1] >= '0' && literal[1] <= '9' &&
		literal[2] >= '0' && literal[2] <= '9' &&
		literal[3] >= '0' && literal[3] <= '9'
}
