package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultQueryLimit      uint64 = 25
	maxQueryLimit          uint64 = 500
	defaultQueryTimeout           = 10 * time.Second
	defaultMaxQueryBytes          = 64 * 1024
	maxQueryCellBytes             = 2048
	querySchemaGuideSuffix        = "Read resource otel://guide for schema helpers."
)

type queryColumn = viewerquery.QueryColumn
type queryResult = viewerquery.QueryResult

type flexInt64 int64

func (f *flexInt64) UnmarshalJSON(b []byte) error {
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = 0
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			*f = 0
			return nil
		}
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return err
		}
		*f = flexInt64(v)
		return nil
	}
	var v int64
	if err := json.Unmarshal(trimmed, &v); err != nil {
		return err
	}
	*f = flexInt64(v)
	return nil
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

func decodeQueryResult(raw json.RawMessage) (queryResult, error) {
	return viewerquery.DecodeQueryResult(raw)
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	return viewerquery.TruncateUTF8Bytes(s, maxBytes)
}

func formatQueryTableWithLimit(result queryResult, maxBytes int) string {
	return viewerquery.FormatTable(result, viewerquery.TableOptions{
		EmptyColumnsText: "(0 rows)",
		EmptyRowsText:    "(0 rows)",
		CellMaxBytes:     maxQueryCellBytes,
		MaxBytes:         maxBytes,
		ByteCappedFooter: func(shown, total, capBytes int) string {
			return fmt.Sprintf("[%d of %d rows shown (%d byte response cap). Project fewer columns, truncate large text or attributes, or aggregate with GROUP BY.]\n", shown, total, capBytes)
		},
		TruncatedFooter: func(shown int) string {
			return fmt.Sprintf("[%d rows shown. Pass a higher limit (up to %d) or narrow with WHERE to see more.]\n", shown, maxQueryLimit)
		},
		TrimTrailingNewline: true,
	})
}

func formatMetricTable(result queryResult, maxBytes int, truncatedFooter func(shown int) string, byteCapAction string) string {
	return viewerquery.FormatTable(result, viewerquery.TableOptions{
		EmptyColumnsText: "(0 rows)",
		EmptyRowsText:    "(0 rows)",
		CellMaxBytes:     maxQueryCellBytes,
		MaxBytes:         maxBytes,
		ByteCappedFooter: func(shown, total, capBytes int) string {
			return fmt.Sprintf("[%d of %d rows shown (%d byte response cap). %s]\n", shown, total, capBytes, byteCapAction)
		},
		TruncatedFooter:     truncatedFooter,
		TrimTrailingNewline: true,
	})
}

func formatBoundedTable(result queryResult, limit, maxLimit, maxBytes int, atMaxAction, belowMaxAction string) (string, bool) {
	text := viewerquery.FormatTable(result, viewerquery.TableOptions{
		EmptyColumnsText: "(0 rows)",
		EmptyRowsText:    "(0 rows)",
		CellMaxBytes:     maxQueryCellBytes,
		MaxBytes:         maxBytes,
		ByteCappedFooter: func(shown, total, capBytes int) string {
			return fmt.Sprintf("[%d of %d rows shown (%d byte response cap). Narrow filters or lower limit.]\n", shown, total, capBytes)
		},
		TruncatedFooter: func(shown int) string {
			if limit >= maxLimit {
				return fmt.Sprintf("[%d rows shown (max limit %d). %s]\n", shown, maxLimit, atMaxAction)
			}
			return fmt.Sprintf("[%d rows shown. Pass a higher limit (up to %d) or %s]\n", shown, maxLimit, belowMaxAction)
		},
		TrimTrailingNewline: true,
	})
	return text, strings.Contains(text, "byte response cap")
}

func formatSearchTableWithLimit(result queryResult, limit, maxLimit, maxBytes int) (string, bool) {
	return formatBoundedTable(result, limit, maxLimit, maxBytes, "Narrow filters to see specific matches.", "narrow filters to see more.")
}

var reEpochNsCall = regexp.MustCompile(`epoch_ns\s*\(`)

func hasRawTimeFilter(lowerSQL string) bool {
	if reEpochNsCall.MatchString(lowerSQL) {
		return false
	}
	idx := -1
	for _, kw := range []string{" where ", "\nwhere ", "\twhere ", " having ", "\nhaving ", "\thaving "} {
		if pos := strings.Index(lowerSQL, kw); pos != -1 && (idx == -1 || pos < idx) {
			idx = pos
		}
	}
	if idx == -1 {
		return false
	}
	clause := lowerSQL[idx:]
	hasCol := strings.Contains(clause, "timestamp") || strings.Contains(clause, "start_time") || strings.Contains(clause, "end_time")
	if !hasCol {
		return false
	}
	for _, op := range []string{">=", "<=", ">", "<", "=", " between "} {
		if strings.Contains(clause, op) {
			return true
		}
	}
	return false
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
	var tracesTS, logsTS, metricsTS string
	var maxLastNs uint64
	var maxTS string
	recordLatest := func(rawTS *string, target *string) {
		latest := formatUnixNanoShort(rawTS)
		if latest == "" {
			return
		}
		*target = latest
		if rawTS != nil {
			if ns, err := strconv.ParseUint(strings.TrimSpace(*rawTS), 10, 64); err == nil && ns >= maxLastNs {
				maxLastNs = ns
				maxTS = latest
			} else if maxTS == "" {
				maxTS = latest
			}
		} else if maxTS == "" {
			maxTS = latest
		}
	}
	if stats.Traces != nil {
		total += stats.Traces.SpanCount
		if stats.Traces.SpanCount > 0 {
			entry := fmt.Sprintf("%d spans", stats.Traces.SpanCount)
			recordLatest(stats.Traces.LastReceived, &tracesTS)
			if tracesTS != "" {
				entry += fmt.Sprintf(" (latest %s)", tracesTS)
			}
			parts = append(parts, entry)
		}
	}
	if stats.Logs != nil {
		total += stats.Logs.LogCount
		if stats.Logs.LogCount > 0 {
			entry := fmt.Sprintf("%d logs", stats.Logs.LogCount)
			recordLatest(stats.Logs.LastReceived, &logsTS)
			if logsTS != "" {
				entry += fmt.Sprintf(" (latest %s)", logsTS)
			}
			parts = append(parts, entry)
		}
	}
	if stats.Metrics != nil {
		total += stats.Metrics.MetricCount
		if stats.Metrics.MetricCount > 0 {
			entry := fmt.Sprintf("%d metrics", stats.Metrics.MetricCount)
			recordLatest(stats.Metrics.LastReceived, &metricsTS)
			if metricsTS != "" {
				entry += fmt.Sprintf(" (latest %s)", metricsTS)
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
	exampleTS := maxTS
	switch {
	case strings.Contains(lower, "logs") && logsTS != "":
		exampleTS = logsTS
	case strings.Contains(lower, "spans") && tracesTS != "":
		exampleTS = tracesTS
	case (strings.Contains(lower, "metric_datapoints") || strings.Contains(lower, "metric_series") || strings.Contains(lower, "metrics")) && metricsTS != "":
		exampleTS = metricsTS
	}
	if exampleTS != "" && hasRawTimeFilter(lower) {
		extra += fmt.Sprintf(" For time filters, use epoch_ns('%s') instead of hand-computed Unix nanoseconds.", exampleTS)
	}
	return fmt.Sprintf("Hint: active database has %s. %s", strings.Join(parts, ", "), extra)
}

func formatQueryValue(value any) string {
	return viewerquery.FormatQueryValue(value)
}

func escapeQueryDisplay(value string) string {
	return viewerquery.EscapeQueryDisplay(value)
}

func queryToolErrorHint(statement string, err error) string {
	msg := viewerquery.DuckDBDiagnosticHeader(err.Error())

	if strings.Contains(msg, "multiple statements") ||
		(strings.Contains(msg, "Expected a single SELECT statement") && viewerquery.HasMultipleSQLStatements(statement)) {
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
	if viewerquery.IsVariantJSONOrMapError(msg) || strings.Contains(msg, "VARIANT") {
		return "Hint: attributes and logs.body are DuckDB VARIANT values, not JSON or MAP. Use otel_value_text(attributes['key']) or otel_value_text(body) before casting or comparing, or json_keys(attributes::json) to list attribute keys. " + querySchemaGuideSuffix
	}
	if viewerquery.IsTimestampMismatchError(statement, msg) {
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
