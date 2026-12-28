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

const (
	defaultSearchLimit = 25
	maxSearchLimit     = 200
	defaultSpanLimit   = 25
	maxSpanLimit       = 100
)

func handleSearchTraces(ctx context.Context, ds DataSource, rawArgs json.RawMessage, maxBytes int) *mcp.CallToolResult {
	const argsHint = `expected optional {"serviceName": "...", "name": "...", "status": "Unset"|"Ok"|"Error", "minDuration": "500ms", "where": ["key=value"], "startTime": "...", "endTime": "...", "since": "1h", "anchor": "latest", "allTime": bool, "limit": 1..200}`
	var args struct {
		ServiceName string   `json:"serviceName"`
		Name        string   `json:"name"`
		Status      string   `json:"status"`
		MinDuration string   `json:"minDuration"`
		Where       []string `json:"where"`
		timeWindowInput
		Limit *int `json:"limit"`
	}
	trimmed := bytes.TrimSpace(rawArgs)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := decodeStrictJSON(trimmed, &args); err != nil {
			return toolError(fmt.Sprintf("invalid search_traces arguments: %v. Hint: %s", err, argsHint))
		}
	}

	limit := defaultSearchLimit
	if args.Limit != nil {
		limit = *args.Limit
	}
	if limit < 1 || limit > maxSearchLimit {
		return toolError(fmt.Sprintf("limit must be between 1 and %d (got %d). Hint: %s", maxSearchLimit, limit, argsHint))
	}

	var statusNorm string
	if s := strings.TrimSpace(args.Status); s != "" {
		switch strings.ToLower(s) {
		case "unset":
			statusNorm = "Unset"
		case "ok":
			statusNorm = "Ok"
		case "error":
			statusNorm = "Error"
		default:
			return toolError(fmt.Sprintf("invalid status %q: expected Unset, Ok, or Error. Hint: %s", args.Status, argsHint))
		}
	}

	var minDurationNs uint64
	if s := strings.TrimSpace(args.MinDuration); s != "" {
		ns, err := parseDurationOrNs(s)
		if err != nil {
			return toolError(fmt.Sprintf("minDuration: %v. Hint: %s", err, argsHint))
		}
		minDurationNs = ns
	}

	whereSpecs, err := parseWhereSpecs(args.Where, "traces", []string{"span", "event", "link", "resource", "scope"})
	if err != nil {
		return toolError(fmt.Sprintf("%v. Hint: %s", err, argsHint))
	}

	win, err := resolveWindow(ctx, ds, args.timeWindowInput, scopeTraces, false, time.Now())
	if err != nil {
		return toolError(fmt.Sprintf("%v. Hint: %s", err, argsHint))
	}

	serviceName := strings.TrimSpace(args.ServiceName)
	spanName := strings.TrimSpace(args.Name)
	var conds []map[string]any
	if c := buildServiceCondition("searchTraceSummaries", serviceName); c != nil {
		conds = append(conds, c)
	}
	if spanName != "" {
		conds = append(conds, buildFieldCondition("mcp-span-name", "name", "=", spanName))
	}
	if statusNorm != "" {
		conds = append(conds, buildFieldCondition("mcp-status-code", "statusCode", "=", statusNorm))
	}
	if minDurationNs > 0 {
		conds = append(conds, buildFieldCondition("mcp-min-duration", "duration", ">=", strconv.FormatUint(minDurationNs, 10)))
	}
	conds = append(conds, buildWhereConditions("span", whereSpecs)...)

	params := map[string]any{
		"startTime": win.startParam(),
		"endTime":   win.endParam(),
		"limit":     limit + 1,
	}
	if q := combineConditions(conds...); q != nil {
		params["query"] = q
	}

	raw, err := ds.CallRPC(ctx, "searchTraceSummaries", params)
	if err != nil {
		return toolError(fmt.Sprintf("search_traces failed: %v", err))
	}
	var summaries []struct {
		TraceID  string `json:"traceId"`
		RootSpan *struct {
			ServiceName string `json:"serviceName"`
			Name        string `json:"name"`
		} `json:"rootSpan"`
		StartTime    string          `json:"startTime"`
		DurationNs   string          `json:"durationNs"`
		SpanCount    flexInt64       `json:"spanCount"`
		ErrorCount   flexInt64       `json:"errorCount"`
		MatchedSpans json.RawMessage `json:"matchedSpans"`
	}
	if err := json.Unmarshal(raw, &summaries); err != nil {
		return toolError(fmt.Sprintf("decode search_traces result: %v", err))
	}
	truncated := len(summaries) > limit
	if truncated {
		summaries = summaries[:limit]
	}

	errorServices := fetchTraceErrorServices(ctx, ds, func() []string {
		ids := make([]string, 0, len(summaries))
		for _, s := range summaries {
			if s.ErrorCount > 0 {
				ids = append(ids, s.TraceID)
			}
		}
		return ids
	}())

	hasFilter := len(conds) > 0
	hasErrorServices := len(errorServices) > 0
	cols := []queryColumn{
		{Name: "traceId"}, {Name: "rootService"}, {Name: "rootSpan"},
		{Name: "startTime"}, {Name: "duration"}, {Name: "spanCount"}, {Name: "errorCount"},
	}
	if hasErrorServices {
		cols = append(cols, queryColumn{Name: "errorServices"})
	}
	if hasFilter {
		cols = append(cols, queryColumn{Name: "matchedSpans"})
	}
	rows := make([][]any, 0, len(summaries))
	for _, s := range summaries {
		svc, root := "", "(no root span)"
		if s.RootSpan != nil {
			svc = s.RootSpan.ServiceName
			if s.RootSpan.Name != "" {
				root = s.RootSpan.Name
			}
		}
		startText := s.StartTime
		if ns, err := strconv.ParseUint(strings.TrimSpace(s.StartTime), 10, 64); err == nil {
			startText = formatNsRFC3339(ns)
		}
		durText := s.DurationNs
		if ns, err := strconv.ParseInt(strings.TrimSpace(s.DurationNs), 10, 64); err == nil && ns >= 0 {
			durText = formatDurationNs(ns)
		}
		row := []any{s.TraceID, svc, root, startText, durText, int64(s.SpanCount), int64(s.ErrorCount)}
		if hasErrorServices {
			key := strings.ToLower(strings.TrimSpace(s.TraceID))
			if norm, err := normalizeHexID(s.TraceID, 32); err == nil {
				key = norm
			}
			if errSvcs := errorServices[key]; errSvcs != "" {
				row = append(row, errSvcs)
			} else {
				row = append(row, nil)
			}
		}
		if hasFilter {
			var m any
			rawMatched := bytes.TrimSpace(s.MatchedSpans)
			if len(rawMatched) > 0 && !bytes.Equal(rawMatched, []byte("null")) {
				if rawMatched[0] == '[' {
					var arr []json.RawMessage
					if json.Unmarshal(rawMatched, &arr) == nil {
						m = len(arr)
					}
				} else {
					var v flexInt64
					if json.Unmarshal(rawMatched, &v) == nil {
						m = int64(v)
					}
				}
			}
			row = append(row, m)
		}
		rows = append(rows, row)
	}

	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	tableText, _ := formatSearchTableWithLimit(queryResult{Columns: cols, Rows: rows, Truncated: truncated}, limit, maxSearchLimit, maxBytes)
	b.WriteString(tableText)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

func fetchTraceErrorServices(ctx context.Context, ds DataSource, traceIDs []string) map[string]string {
	seen := make(map[string]bool, len(traceIDs))
	validIDs := make([]string, 0, len(traceIDs))
	for _, rawID := range traceIDs {
		norm, err := normalizeHexID(rawID, 32)
		if err != nil || seen[norm] {
			continue
		}
		seen[norm] = true
		validIDs = append(validIDs, norm)
	}
	if len(validIDs) == 0 {
		return nil
	}
	literals := make([]string, len(validIDs))
	for i, id := range validIDs {
		literals[i] = "'" + id + "'::uuid"
	}
	sqlText := fmt.Sprintf(
		"select trace_id_wire(trace_id) as trace_id, string_agg(distinct coalesce(nullif(service_name, ''), '(unknown)'), ', ' order by coalesce(nullif(service_name, ''), '(unknown)')) as error_services from spans where status_code = 2 and trace_id in (%s) group by trace_id",
		strings.Join(literals, ", "),
	)
	qCtx, cancel := context.WithTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	raw, err := ds.CallRPC(qCtx, "query", map[string]any{
		"sql":   sqlText,
		"limit": len(validIDs),
	})
	if err != nil {
		return nil
	}
	result, err := decodeQueryResult(raw)
	if err != nil || len(result.Rows) == 0 {
		return nil
	}
	out := make(map[string]string, len(result.Rows))
	for _, row := range result.Rows {
		if len(row) < 2 || row[0] == nil || row[1] == nil {
			continue
		}
		tID := strings.ToLower(strings.TrimSpace(formatQueryValue(row[0])))
		svcs := strings.TrimSpace(formatQueryValue(row[1]))
		if tID != "" && svcs != "" {
			out[tID] = svcs
		}
	}
	return out
}

func handleGetTrace(ctx context.Context, ds DataSource, rawArgs json.RawMessage, maxBytes int) *mcp.CallToolResult {
	const argsHint = `expected {"traceId": "<32-hex>"} or {"spanId": "<16-hex>", "traceId": "<optional 32-hex>", "limit": 1..100}`
	var args struct {
		TraceID string `json:"traceId"`
		SpanID  string `json:"spanId"`
		Limit   *int   `json:"limit"`
	}
	if len(bytes.TrimSpace(rawArgs)) == 0 {
		return toolError("invalid get_trace arguments: empty input. Hint: " + argsHint)
	}
	if err := decodeStrictJSON(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("invalid get_trace arguments: %v. Hint: %s", err, argsHint))
	}
	rawTrace := strings.TrimSpace(args.TraceID)
	rawSpan := strings.TrimSpace(args.SpanID)
	if rawTrace == "" && rawSpan == "" {
		return toolError("provide traceId, spanId, or both. Hint: " + argsHint)
	}
	limit := defaultSpanLimit
	if args.Limit != nil {
		limit = *args.Limit
	}
	if limit < 1 || limit > maxSpanLimit {
		return toolError(fmt.Sprintf("limit must be between 1 and %d (got %d). Hint: %s", maxSpanLimit, limit, argsHint))
	}

	var traceID string
	if rawTrace != "" {
		norm, err := normalizeHexID(rawTrace, 32)
		if err != nil {
			return toolError(fmt.Sprintf("traceId: %v. Hint: %s", err, argsHint))
		}
		traceID = norm
	}

	if rawSpan != "" {
		spanID, err := normalizeHexID(rawSpan, 16)
		if err != nil {
			return toolError(fmt.Sprintf("spanId: %v. Hint: %s", err, argsHint))
		}
		return fetchSpanDetail(ctx, ds, spanID, traceID, limit, maxBytes)
	}
	return fetchTraceOverview(ctx, ds, traceID, maxBytes)
}

func fetchTraceOverview(ctx context.Context, ds DataSource, traceID string, maxBytes int) *mcp.CallToolResult {
	raw, err := ds.CallRPC(ctx, "getTraceOverview", map[string]any{"traceId": traceID})
	if err != nil {
		return toolError(fmt.Sprintf("get_trace failed: %v", err))
	}
	var res struct {
		Trace struct {
			TraceID    string    `json:"traceId"`
			SpanCount  flexInt64 `json:"spanCount"`
			LogCount   flexInt64 `json:"logCount"`
			StartTime  string    `json:"startTime"`
			DurationNs string    `json:"durationNs"`
		} `json:"trace"`
		Spans []struct {
			SpanID         string  `json:"spanId"`
			ParentSpanID   *string `json:"parentSpanId"`
			Service        string  `json:"service"`
			Name           string  `json:"name"`
			StatusCode     string  `json:"statusCode"`
			StartOffsetNs  string  `json:"startOffsetNs"`
			DurationNs     string  `json:"durationNs"`
			SelfDurationNs *string `json:"selfDurationNs"`
		} `json:"spans"`
		Logs []struct {
			Timestamp string  `json:"timestamp"`
			SpanID    *string `json:"spanId"`
			Severity  string  `json:"severity"`
			Service   string  `json:"service"`
			EventName string  `json:"eventName"`
			Body      string  `json:"body"`
		} `json:"logs"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return toolError(fmt.Sprintf("decode getTraceOverview result: %v", err))
	}

	fmtNs := func(s string) string {
		if ns, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil && ns >= 0 {
			return formatDurationNs(ns)
		}
		return s
	}
	startRFC := res.Trace.StartTime
	if ns, err := strconv.ParseUint(strings.TrimSpace(res.Trace.StartTime), 10, 64); err == nil {
		startRFC = formatNsRFC3339(ns)
	}

	spanRows := make([][]any, 0, len(res.Spans))
	for _, sp := range res.Spans {
		var parent, self any
		if sp.ParentSpanID != nil {
			parent = *sp.ParentSpanID
		}
		if sp.SelfDurationNs != nil {
			self = fmtNs(*sp.SelfDurationNs)
		}
		spanRows = append(spanRows, []any{sp.SpanID, parent, sp.Service, sp.Name, sp.StatusCode, fmtNs(sp.StartOffsetNs), fmtNs(sp.DurationNs), self})
	}
	logRows := make([][]any, 0, len(res.Logs))
	for _, lg := range res.Logs {
		ts := lg.Timestamp
		if ns, err := strconv.ParseUint(strings.TrimSpace(lg.Timestamp), 10, 64); err == nil {
			ts = formatNsRFC3339(ns)
		}
		var spID any
		if lg.SpanID != nil {
			spID = *lg.SpanID
		}
		logRows = append(logRows, []any{ts, spID, lg.Severity, lg.Service, lg.EventName, lg.Body})
	}

	var b strings.Builder
	fmt.Fprintf(&b, "TRACE %s | %d spans, %d logs | start %s | duration %s\n",
		res.Trace.TraceID, res.Trace.SpanCount, res.Trace.LogCount, startRFC, fmtNs(res.Trace.DurationNs))
	b.WriteString("\nSPANS\n")
	b.WriteString(formatQueryTableWithLimit(queryResult{
		Columns: []queryColumn{{Name: "spanId"}, {Name: "parentSpanId"}, {Name: "service"}, {Name: "name"}, {Name: "statusCode"}, {Name: "startOffset"}, {Name: "duration"}, {Name: "selfDuration"}},
		Rows:    spanRows,
	}, maxBytes))
	if len(logRows) > 0 {
		b.WriteString("\n\nTRACE LOGS\n")
		b.WriteString(formatQueryTableWithLimit(queryResult{
			Columns: []queryColumn{{Name: "timestamp"}, {Name: "spanId"}, {Name: "severity"}, {Name: "service"}, {Name: "eventName"}, {Name: "body"}},
			Rows:    logRows,
		}, maxBytes))
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

func fetchSpanDetail(ctx context.Context, ds DataSource, spanID, traceID string, limit, maxBytes int) *mcp.CallToolResult {
	params := map[string]any{"spanId": spanID}
	if traceID != "" {
		params["traceId"] = traceID
	} else {
		params["limit"] = limit
	}
	raw, err := ds.CallRPC(ctx, "getSpan", params)
	if err != nil {
		return toolError(fmt.Sprintf("get_trace span failed: %v", err))
	}
	var res struct {
		Status     string    `json:"status"`
		SpanID     string    `json:"spanId"`
		TraceID    *string   `json:"traceId"`
		MatchCount flexInt64 `json:"matchCount"`
		Summaries  []struct {
			TraceID      string  `json:"traceId"`
			SpanID       string  `json:"spanId"`
			ParentSpanID *string `json:"parentSpanId"`
			Service      string  `json:"service"`
			Name         string  `json:"name"`
			StartTime    string  `json:"startTime"`
			DurationNs   string  `json:"durationNs"`
		} `json:"summaries"`
		Truncated bool            `json:"truncated"`
		Span      json.RawMessage `json:"span"`
		Logs      []struct {
			LogRef       string          `json:"logRef"`
			Timestamp    string          `json:"timestamp"`
			SeverityText string          `json:"severityText"`
			Body         json.RawMessage `json:"body"`
		} `json:"logs"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return toolError(fmt.Sprintf("decode getSpan result: %v", err))
	}

	switch res.Status {
	case "notFound":
		if res.TraceID != nil {
			return toolError(fmt.Sprintf("span %s was not found in trace %s", res.SpanID, *res.TraceID))
		}
		return toolError(fmt.Sprintf("span %s was not found", res.SpanID))
	case "ambiguous":
		rows := make([][]any, 0, len(res.Summaries))
		for _, s := range res.Summaries {
			var p any
			if s.ParentSpanID != nil {
				p = *s.ParentSpanID
			}
			rows = append(rows, []any{s.TraceID, s.SpanID, p, s.Service, s.Name, s.StartTime, s.DurationNs})
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Span ID %s matched %d spans. Pass traceId to inspect one.\n\n", res.SpanID, res.MatchCount)
		tableText, _ := formatBoundedTable(queryResult{
			Columns:   []queryColumn{{Name: "traceId"}, {Name: "spanId"}, {Name: "parentSpanId"}, {Name: "service"}, {Name: "name"}, {Name: "startTime"}, {Name: "durationNs"}},
			Rows:      rows,
			Truncated: res.Truncated,
		}, limit, maxSpanLimit, maxBytes, "Pass traceId to inspect a specific span.", "pass traceId to inspect a specific span.")
		b.WriteString(tableText)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
	case "found":
		var sp struct {
			TraceID       string  `json:"traceId"`
			SpanID        string  `json:"spanId"`
			ParentSpanID  *string `json:"parentSpanId"`
			Name          string  `json:"name"`
			Kind          string  `json:"kind"`
			StartTime     string  `json:"startTime"`
			EndTime       string  `json:"endTime"`
			StatusCode    string  `json:"statusCode"`
			StatusMessage string  `json:"statusMessage"`
			Attributes    []struct {
				Key   string          `json:"key"`
				Value json.RawMessage `json:"value"`
			} `json:"attributes"`
			Resource struct {
				Attributes []struct {
					Key   string          `json:"key"`
					Value json.RawMessage `json:"value"`
				} `json:"attributes"`
			} `json:"resource"`
			Scope struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"scope"`
			Events []struct {
				Name       string `json:"name"`
				Timestamp  string `json:"timestamp"`
				Attributes []struct {
					Key   string          `json:"key"`
					Value json.RawMessage `json:"value"`
				} `json:"attributes"`
			} `json:"events"`
			Links []struct {
				TraceID *string `json:"traceId"`
				SpanID  *string `json:"spanId"`
			} `json:"links"`
		}
		if err := json.Unmarshal(res.Span, &sp); err != nil {
			return toolError(fmt.Sprintf("decode span detail: %v", err))
		}
		var b strings.Builder
		parentStr := "(root)"
		if sp.ParentSpanID != nil && *sp.ParentSpanID != "" {
			parentStr = *sp.ParentSpanID
		}
		fmt.Fprintf(&b, "SPAN %s (trace %s, parent %s)\n", sp.SpanID, sp.TraceID, parentStr)
		fmt.Fprintf(&b, "Name: %s | Kind: %s | Status: %s", sp.Name, sp.Kind, sp.StatusCode)
		if sp.StatusMessage != "" {
			fmt.Fprintf(&b, " (%s)", sp.StatusMessage)
		}
		b.WriteByte('\n')
		startText, endText := sp.StartTime, sp.EndTime
		var durText string
		if sNs, err1 := strconv.ParseUint(strings.TrimSpace(sp.StartTime), 10, 64); err1 == nil {
			startText = formatNsRFC3339(sNs)
			if eNs, err2 := strconv.ParseUint(strings.TrimSpace(sp.EndTime), 10, 64); err2 == nil {
				endText = formatNsRFC3339(eNs)
				if eNs >= sNs {
					durText = formatDurationNs(int64(eNs - sNs))
				}
			}
		}
		fmt.Fprintf(&b, "Time: %s..%s", startText, endText)
		if durText != "" {
			fmt.Fprintf(&b, " (%s)", durText)
		}
		b.WriteByte('\n')
		if len(sp.Resource.Attributes) > 0 {
			b.WriteString("\nRESOURCE ATTRIBUTES\n")
			for _, a := range sp.Resource.Attributes {
				fmt.Fprintf(&b, "- %s = %s\n", a.Key, string(a.Value))
			}
		}
		if sp.Scope.Name != "" {
			fmt.Fprintf(&b, "\nSCOPE: %s %s\n", sp.Scope.Name, sp.Scope.Version)
		}
		if len(sp.Attributes) > 0 {
			b.WriteString("\nSPAN ATTRIBUTES\n")
			for _, a := range sp.Attributes {
				fmt.Fprintf(&b, "- %s = %s\n", a.Key, string(a.Value))
			}
		}
		if len(sp.Events) > 0 {
			b.WriteString("\nEVENTS\n")
			for _, ev := range sp.Events {
				fmt.Fprintf(&b, "- %s (%s)\n", ev.Name, ev.Timestamp)
			}
		}
		if len(sp.Links) > 0 {
			b.WriteString("\nLINKS\n")
			for _, lk := range sp.Links {
				tID, sID := "", ""
				if lk.TraceID != nil {
					tID = *lk.TraceID
				}
				if lk.SpanID != nil {
					sID = *lk.SpanID
				}
				fmt.Fprintf(&b, "- traceId=%s spanId=%s\n", tID, sID)
			}
		}
		if len(res.Logs) > 0 {
			b.WriteString("\nCORRELATED LOGS\n")
			for _, lg := range res.Logs {
				ts := lg.Timestamp
				if ns, err := strconv.ParseUint(strings.TrimSpace(lg.Timestamp), 10, 64); err == nil {
					ts = formatNsRFC3339(ns)
				}
				fmt.Fprintf(&b, "- %s | %s | %s | %s\n", lg.LogRef, ts, lg.SeverityText, truncateUTF8Bytes(string(lg.Body), 200))
			}
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimRight(b.String(), "\n")}}}
	default:
		return toolError(fmt.Sprintf("unexpected getSpan status %q", res.Status))
	}
}
