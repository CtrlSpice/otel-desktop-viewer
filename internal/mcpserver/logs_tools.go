package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const maxFullLogBodyBytes = 16 * 1024

func normalizeMCPLogSeverity(value string) string {
	trimmed := strings.TrimSpace(value)
	switch strings.ToLower(trimmed) {
	case "trace", "debug", "info", "warn", "error", "fatal":
		return strings.ToUpper(trimmed)
	default:
		return trimmed
	}
}

func handleSearchLogs(ctx context.Context, ds DataSource, rawArgs json.RawMessage, maxBytes int) *mcp.CallToolResult {
	const argsHint = `expected optional {"serviceName": "...", "severity": "ERROR", "body": "...", "traceId": "<32-hex>", "spanId": "<16-hex>", "where": ["key=value"], "countOnly": bool, "groupBy": ["service","severity"], "step": "5m", "startTime": "...", "endTime": "...", "since": "1h", "anchor": "latest", "allTime": bool, "limit": 1..200}`
	var args struct {
		ServiceName string   `json:"serviceName"`
		Severity    string   `json:"severity"`
		Body        string   `json:"body"`
		TraceID     string   `json:"traceId"`
		SpanID      string   `json:"spanId"`
		Where       []string `json:"where"`
		CountOnly   bool     `json:"countOnly"`
		GroupBy     []string `json:"groupBy"`
		Step        string   `json:"step"`
		timeWindowInput
		Limit *int `json:"limit"`
	}
	trimmed := bytes.TrimSpace(rawArgs)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := decodeStrictJSON(trimmed, &args); err != nil {
			return toolError(fmt.Sprintf("invalid search_logs arguments: %v. Hint: %s", err, argsHint))
		}
	}

	limit := defaultSearchLimit
	if args.Limit != nil {
		limit = *args.Limit
	}
	if limit < 1 || limit > maxSearchLimit {
		return toolError(fmt.Sprintf("limit must be between 1 and %d (got %d). Hint: %s", maxSearchLimit, limit, argsHint))
	}

	var traceID, spanID string
	if raw := strings.TrimSpace(args.TraceID); raw != "" {
		norm, err := normalizeHexID(raw, 32)
		if err != nil {
			return toolError(fmt.Sprintf("traceId: %v. Hint: %s", err, argsHint))
		}
		traceID = norm
	}
	if raw := strings.TrimSpace(args.SpanID); raw != "" {
		norm, err := normalizeHexID(raw, 16)
		if err != nil {
			return toolError(fmt.Sprintf("spanId: %v. Hint: %s", err, argsHint))
		}
		spanID = norm
	}

	whereSpecs, err := parseWhereSpecs(args.Where, "logs", []string{"log", "resource", "scope"})
	if err != nil {
		return toolError(fmt.Sprintf("%v. Hint: %s", err, argsHint))
	}

	groupBy := make([]string, 0, len(args.GroupBy))
	seen := make(map[string]bool, len(args.GroupBy))
	for _, rawKey := range args.GroupBy {
		k := strings.TrimSpace(rawKey)
		if k == "" {
			return toolError("groupBy keys cannot be empty. Hint: " + argsHint)
		}
		if !seen[k] {
			seen[k] = true
			groupBy = append(groupBy, k)
		}
	}
	if len(groupBy) > 5 {
		return toolError(fmt.Sprintf("groupBy supports at most 5 keys (got %d). Hint: %s", len(groupBy), argsHint))
	}

	var stepNs uint64
	if rawStep := strings.TrimSpace(args.Step); rawStep != "" {
		ns, err := parseDurationOrNs(rawStep)
		if err != nil {
			return toolError(fmt.Sprintf("step: %v. Hint: %s", err, argsHint))
		}
		stepNs = ns
	}

	defaultUnbounded := traceID != "" || spanID != ""
	win, err := resolveWindow(ctx, ds, args.timeWindowInput, scopeLogs, defaultUnbounded, time.Now())
	if err != nil {
		return toolError(fmt.Sprintf("%v. Hint: %s", err, argsHint))
	}

	serviceName := strings.TrimSpace(args.ServiceName)
	severityNorm := normalizeMCPLogSeverity(args.Severity)
	var conds []map[string]any
	if c := buildServiceCondition("searchLogSummaries", serviceName); c != nil {
		conds = append(conds, c)
	}
	if severityNorm != "" {
		conds = append(conds, buildFieldCondition("mcp-severity", "severityText", "=", severityNorm))
	}
	if args.Body != "" {
		conds = append(conds, buildFieldCondition("mcp-body", "body", "CONTAINS", args.Body))
	}
	if traceID != "" {
		conds = append(conds, buildFieldCondition("mcp-trace-id", "traceId", "=", traceID))
	}
	if spanID != "" {
		conds = append(conds, buildFieldCondition("mcp-span-id", "spanId", "=", spanID))
	}
	conds = append(conds, buildWhereConditions("log", whereSpecs)...)
	combinedQuery := combineConditions(conds...)

	if args.CountOnly || len(groupBy) > 0 || stepNs > 0 {
		params := map[string]any{
			"startTime": win.startParam(),
			"endTime":   win.endParam(),
			"query":     combinedQuery,
			"limit":     limit,
		}
		if len(groupBy) > 0 {
			params["groupBy"] = groupBy
		}
		if stepNs > 0 {
			params["stepNs"] = strconv.FormatUint(stepNs, 10)
		}
		raw, err := ds.CallRPC(ctx, "aggregateLogs", params)
		if err != nil {
			return toolError(fmt.Sprintf("search_logs aggregate failed: %v", err))
		}
		var agg struct {
			Total     flexInt64 `json:"total"`
			GroupBy   []string  `json:"groupBy"`
			StepNs    *string   `json:"stepNs"`
			Truncated bool      `json:"truncated"`
			Groups    []struct {
				BucketStart *string           `json:"bucketStart"`
				Values      map[string]string `json:"values"`
				Count       flexInt64         `json:"count"`
			} `json:"groups"`
		}
		if err := json.Unmarshal(raw, &agg); err != nil {
			return toolError(fmt.Sprintf("decode aggregateLogs result: %v", err))
		}
		var cols []queryColumn
		if agg.StepNs != nil {
			cols = append(cols, queryColumn{Name: "bucketStart"})
		}
		for _, k := range agg.GroupBy {
			cols = append(cols, queryColumn{Name: k})
		}
		cols = append(cols, queryColumn{Name: "count"})
		rows := make([][]any, 0, len(agg.Groups))
		for _, g := range agg.Groups {
			row := make([]any, 0, len(cols))
			if agg.StepNs != nil {
				bStr := ""
				if g.BucketStart != nil {
					bStr = *g.BucketStart
					if ns, err := strconv.ParseUint(strings.TrimSpace(bStr), 10, 64); err == nil {
						bStr = formatNsRFC3339(ns)
					}
				}
				row = append(row, bStr)
			}
			for _, k := range agg.GroupBy {
				row = append(row, g.Values[k])
			}
			row = append(row, g.Count)
			rows = append(rows, row)
		}
		var b strings.Builder
		if winLine := formatWindowLine(win); winLine != "" {
			b.WriteString(winLine)
			b.WriteByte('\n')
		}
		if len(cols) == 1 && len(rows) == 0 {
			fmt.Fprintf(&b, "Total: %d", agg.Total)
		} else {
			tableText, _ := formatSearchTableWithLimit(queryResult{Columns: cols, Rows: rows, Truncated: agg.Truncated}, limit, maxSearchLimit, maxBytes)
			b.WriteString(tableText)
			fmt.Fprintf(&b, "\n\nTotal: %d", agg.Total)
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
	}

	params := map[string]any{
		"startTime": win.startParam(),
		"endTime":   win.endParam(),
		"limit":     limit + 1,
	}
	if combinedQuery != nil {
		params["query"] = combinedQuery
	}
	raw, err := ds.CallRPC(ctx, "searchLogSummaries", params)
	if err != nil {
		return toolError(fmt.Sprintf("search_logs failed: %v", err))
	}
	var summaries []struct {
		LogRef         string    `json:"logRef"`
		Timestamp      string    `json:"timestamp"`
		SeverityText   string    `json:"severityText"`
		SeverityNumber flexInt64 `json:"severityNumber"`
		ServiceName    string    `json:"serviceName"`
		BodyPreview    string    `json:"bodyPreview"`
	}
	if err := json.Unmarshal(raw, &summaries); err != nil {
		return toolError(fmt.Sprintf("decode search_logs result: %v", err))
	}
	truncated := len(summaries) > limit
	if truncated {
		summaries = summaries[:limit]
	}

	cols := []queryColumn{
		{Name: "logRef"}, {Name: "timestamp"}, {Name: "severity"}, {Name: "serviceName"}, {Name: "bodyPreview"},
	}
	rows := make([][]any, 0, len(summaries))
	for _, s := range summaries {
		ts := s.Timestamp
		if ns, err := strconv.ParseUint(strings.TrimSpace(s.Timestamp), 10, 64); err == nil {
			ts = formatNsRFC3339(ns)
		}
		rows = append(rows, []any{s.LogRef, ts, s.SeverityText, s.ServiceName, s.BodyPreview})
	}
	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	tableText, byteCapped := formatSearchTableWithLimit(queryResult{Columns: cols, Rows: rows, Truncated: truncated}, limit, maxSearchLimit, maxBytes)
	b.WriteString(tableText)
	if !truncated && len(rows) > 0 {
		noun := "logs"
		if len(rows) == 1 {
			noun = "log"
		}
		fmt.Fprintf(&b, "\n\nMatched: %d %s", len(rows), noun)
	}
	if truncated || byteCapped {
		sep := "\n"
		if !truncated && len(rows) > 0 {
			sep = "\n\n"
		}
		b.WriteString(sep + `Tip: pass countOnly: true or groupBy: ["<attr>"] for exact counts.`)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

func handleGetLog(ctx context.Context, ds DataSource, rawArgs json.RawMessage) *mcp.CallToolResult {
	const argsHint = `expected {"logRef": "<uuid>"}`
	if len(bytes.TrimSpace(rawArgs)) == 0 {
		return toolError("invalid get_log arguments: empty input. Hint: " + argsHint)
	}
	var args struct {
		LogRef string `json:"logRef"`
	}
	if err := decodeStrictJSON(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("invalid get_log arguments: %v. Hint: %s", err, argsHint))
	}
	logRef, err := normalizeUUIDID(args.LogRef)
	if err != nil {
		return toolError(fmt.Sprintf("logRef: %v. Hint: %s", err, argsHint))
	}
	raw, err := ds.CallRPC(ctx, "getLog", map[string]any{"logRef": logRef})
	if err != nil {
		return toolError(fmt.Sprintf("get_log failed: %v", err))
	}
	var doc struct {
		LogRef            string          `json:"logRef"`
		Timestamp         string          `json:"timestamp"`
		ObservedTimestamp string          `json:"observedTimestamp"`
		TraceID           string          `json:"traceId"`
		SpanID            *string         `json:"spanId"`
		SeverityText      string          `json:"severityText"`
		SeverityNumber    json.Number     `json:"severityNumber"`
		EventName         string          `json:"eventName"`
		Body              json.RawMessage `json:"body"`
		Resource          struct {
			Attributes []struct {
				Key   string          `json:"key"`
				Value json.RawMessage `json:"value"`
			} `json:"attributes"`
		} `json:"resource"`
		Scope struct {
			Name       string `json:"name"`
			Version    string `json:"version"`
			Attributes []struct {
				Key   string          `json:"key"`
				Value json.RawMessage `json:"value"`
			} `json:"attributes"`
		} `json:"scope"`
		Attributes []struct {
			Key   string          `json:"key"`
			Value json.RawMessage `json:"value"`
		} `json:"attributes"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return toolError(fmt.Sprintf("decode getLog result: %v", err))
	}

	ts := doc.Timestamp
	if ns, err := strconv.ParseUint(strings.TrimSpace(doc.Timestamp), 10, 64); err == nil {
		ts = formatNsRFC3339(ns)
	}
	obs := doc.ObservedTimestamp
	if ns, err := strconv.ParseUint(strings.TrimSpace(doc.ObservedTimestamp), 10, 64); err == nil {
		obs = formatNsRFC3339(ns)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "LOG %s | %s (%s) | %s\n", doc.LogRef, doc.SeverityText, doc.SeverityNumber.String(), ts)
	if obs != "" && obs != ts {
		fmt.Fprintf(&b, "Observed: %s\n", obs)
	}
	if doc.TraceID != "" && !isZeroTraceID(doc.TraceID) {
		fmt.Fprintf(&b, "Trace: %s", doc.TraceID)
		if doc.SpanID != nil && *doc.SpanID != "" {
			fmt.Fprintf(&b, " | Span: %s", *doc.SpanID)
		}
		b.WriteByte('\n')
	}
	if doc.EventName != "" {
		fmt.Fprintf(&b, "Event: %s\n", doc.EventName)
	}
	b.WriteString("\nBODY\n")
	b.WriteString(truncateUTF8Bytes(string(doc.Body), maxFullLogBodyBytes))
	b.WriteByte('\n')
	if len(doc.Resource.Attributes) > 0 {
		b.WriteString("\nRESOURCE ATTRIBUTES\n")
		for _, a := range doc.Resource.Attributes {
			fmt.Fprintf(&b, "- %s = %s\n", a.Key, string(a.Value))
		}
	}
	if doc.Scope.Name != "" || len(doc.Scope.Attributes) > 0 {
		fmt.Fprintf(&b, "\nSCOPE: %s %s\n", doc.Scope.Name, doc.Scope.Version)
		for _, a := range doc.Scope.Attributes {
			fmt.Fprintf(&b, "- %s = %s\n", a.Key, string(a.Value))
		}
	}
	if len(doc.Attributes) > 0 {
		b.WriteString("\nLOG ATTRIBUTES\n")
		for _, a := range doc.Attributes {
			fmt.Fprintf(&b, "- %s = %s\n", a.Key, string(a.Value))
		}
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimRight(b.String(), "\n")}}}
}
