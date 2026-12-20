package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rivo/uniseg"
)

const (
	defaultQueryLimit    uint64 = 25
	maxQueryLimit        uint64 = 500
	defaultQueryTimeout         = 10 * time.Second
	defaultMaxQueryBytes        = 64 * 1024
	maxQueryCellBytes           = 2048
	defaultDiscoverLimit        = 10
	maxDiscoverLimit            = 50
	minServiceFetchLimit        = 50
	maxRecentErrorTraces        = 5
)

const (
	querySchemaGuideSuffix = "Read resource otel://guide for schema helpers."
	discoverNextLine       = "Next: call query_telemetry for read-only DuckDB SQL (see otel://guide) or illustrate_telemetry to render visuals."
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

func handleDiscoverTelemetry(ctx context.Context, ds DataSource, rawArgs json.RawMessage) *mcp.CallToolResult {
	const argsHint = `expected optional {"serviceName": "...", "startTime": "<unix-ns-or-rfc3339>", "endTime": "<unix-ns-or-rfc3339>", "limit": 1..50, "errorsOnly": bool}`
	var args struct {
		ServiceName string `json:"serviceName"`
		StartTime   string `json:"startTime"`
		EndTime     string `json:"endTime"`
		Limit       *int   `json:"limit"`
		ErrorsOnly  bool   `json:"errorsOnly"`
	}
	trimmed := bytes.TrimSpace(rawArgs)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := decodeStrictJSON(trimmed, &args); err != nil {
			return toolError(fmt.Sprintf("invalid discover_telemetry arguments: %v. Hint: %s", err, argsHint))
		}
	}

	limit := defaultDiscoverLimit
	if args.Limit != nil {
		limit = *args.Limit
	}
	if limit < 1 || limit > maxDiscoverLimit {
		return toolError(fmt.Sprintf("limit must be between 1 and %d (got %d). Hint: %s", maxDiscoverLimit, limit, argsHint))
	}

	startStr, startNs, err := normalizeTimestampBound(args.StartTime)
	if err != nil {
		return toolError(fmt.Sprintf("startTime: %v. Hint: %s", err, argsHint))
	}
	endStr, endNs, err := normalizeTimestampBound(args.EndTime)
	if err != nil {
		return toolError(fmt.Sprintf("endTime: %v. Hint: %s", err, argsHint))
	}
	if startStr != "" && endStr != "" && startNs > endNs {
		return toolError("endTime must be greater than or equal to startTime. Hint: " + argsHint)
	}

	var startParam, endParam any
	if startStr != "" {
		startParam = startStr
	}
	if endStr != "" {
		endParam = endStr
	}

	serviceName := strings.TrimSpace(args.ServiceName)
	fetchLimit := limit
	if serviceName != "" {
		fetchLimit = max(limit*4, minServiceFetchLimit)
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
			writeStatsSection(&b, stats)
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

	// 2. Recent traces via searchTraceSummaries.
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
	if args.ErrorsOnly {
		traceParams["query"] = errorSpansQuery()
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
			shownTraces = filterTraces(traces, serviceName, limit)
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
		errFetchLimit := maxRecentErrorTraces
		if serviceName != "" {
			errFetchLimit = max(maxRecentErrorTraces*4, minServiceFetchLimit)
		}
		errParams := map[string]any{
			"startTime": startParam,
			"endTime":   endParam,
			"query":     errorSpansQuery(),
			"limit":     errFetchLimit,
		}
		if errRaw, errCall := ds.CallRPC(ctx, "searchTraceSummaries", errParams); errCall == nil {
			var errTraces []discoverTraceSummary
			if json.Unmarshal(errRaw, &errTraces) == nil {
				filteredErrors := filterTraces(errTraces, serviceName, maxRecentErrorTraces)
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

	// 3. Metrics via searchMetricSummaries.
	b.WriteByte('\n')
	if serviceName != "" {
		fmt.Fprintf(&b, "Metrics (service: %s):\n", serviceName)
	} else {
		b.WriteString("Metrics:\n")
	}
	metricParams := map[string]any{
		"startTime": startParam,
		"endTime":   endParam,
		"limit":     fetchLimit,
	}
	if metricRaw, metricErr := ds.CallRPC(ctx, "searchMetricSummaries", metricParams); metricErr == nil {
		var metrics []discoverMetricSummary
		if decErr := json.Unmarshal(metricRaw, &metrics); decErr == nil {
			anyOK = true
			writeMetricSection(&b, metrics, serviceName, limit)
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

	// 4. Evaluation runs via searchEvalRunSummaries (optional section).
	evalParams := map[string]any{
		"startTime": startParam,
		"endTime":   endParam,
		"limit":     limit,
	}
	if evalRaw, evalErr := ds.CallRPC(ctx, "searchEvalRunSummaries", evalParams); evalErr == nil {
		var runs []discoverEvalRunSummary
		if decErr := json.Unmarshal(evalRaw, &runs); decErr == nil {
			anyOK = true
			if len(runs) > 0 {
				b.WriteString("\nEvaluation runs:\n")
				writeEvalSection(&b, runs, limit)
			}
		} else {
			recordErr(decErr)
		}
	} else if !isNotFoundError(evalErr) {
		recordErr(evalErr)
	} else {
		anyOK = true
	}

	if !anyOK && firstErr != nil {
		return toolError(fmt.Sprintf("discover_telemetry failed: %v", firstErr))
	}

	b.WriteByte('\n')
	b.WriteString(discoverNextLine)
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: b.String()},
		},
	}
}

func writeStatsSection(b *strings.Builder, stats discoverStatsPayload) {
	if stats.Traces != nil {
		fmt.Fprintf(b, "- traces: %d traces, %d spans, %d errors (%d services)",
			stats.Traces.TraceCount, stats.Traces.SpanCount, stats.Traces.ErrorCount, stats.Traces.ServiceCount)
		if latest := formatUnixNanoShort(stats.Traces.LastReceived); latest != "" {
			fmt.Fprintf(b, ", latest %s", latest)
		}
		b.WriteByte('\n')
	}
	if stats.Logs != nil {
		fmt.Fprintf(b, "- logs: %d logs, %d errors", stats.Logs.LogCount, stats.Logs.ErrorCount)
		if latest := formatUnixNanoShort(stats.Logs.LastReceived); latest != "" {
			fmt.Fprintf(b, ", latest %s", latest)
		}
		b.WriteByte('\n')
	}
	if stats.Metrics != nil {
		fmt.Fprintf(b, "- metrics: %d metrics, %d datapoints", stats.Metrics.MetricCount, stats.Metrics.DataPointCount)
		if latest := formatUnixNanoShort(stats.Metrics.LastReceived); latest != "" {
			fmt.Fprintf(b, ", latest %s", latest)
		}
		b.WriteByte('\n')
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

func formatQueryTable(result queryResult) string {
	return formatQueryTableWithLimit(result, defaultMaxQueryBytes)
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
			value = escapeQueryDisplay(value)
			value = truncateUTF8Bytes(value, maxQueryCellBytes)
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
		return "Hint: query_telemetry runs one SELECT, SHOW, or DESCRIBE per call. Run each statement separately. " + querySchemaGuideSuffix
	}
	if strings.Contains(msg, "Catalog Error:") && strings.Contains(msg, "Table") {
		return "Hint: tables are spans, logs, metrics, metric_series, metric_datapoints, exemplars, events, links, eval_experiments, eval_cases, eval_results, eval_grades, eval_steps. " + querySchemaGuideSuffix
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
	if strings.Contains(msg, "Conversion Error:") && strings.Contains(msg, "Could not convert string") &&
		(!strings.Contains(msg, "to UINT64") || strings.Contains(strings.ToLower(statement), "otel_value_text")) {
		return "Hint: use try_cast(otel_value_text(col) as double) or bigint so empty or non-numeric values return null instead of failing. " + querySchemaGuideSuffix
	}
	if strings.Contains(msg, "Binder Error:") &&
		(strings.Contains(msg, "not found") || strings.Contains(msg, "does not have a column")) {
		return "Hint: run query_telemetry with 'describe <table>' for exact columns (spans use end_time - start_time). " + querySchemaGuideSuffix
	}
	if strings.Contains(strings.ToLower(msg), "read-only") || strings.Contains(strings.ToLower(msg), "query rejected") {
		return "Hint: query_telemetry runs one read-only SELECT, SHOW, or DESCRIBE statement. " + querySchemaGuideSuffix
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
