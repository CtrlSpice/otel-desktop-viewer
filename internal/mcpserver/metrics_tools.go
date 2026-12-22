package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const maxMCPMetricGroups = viewerquery.MaxMetricGroupByGroups

var defaultMCPQuantiles = viewerquery.DefaultMetricQuantiles

func handleSearchMetrics(ctx context.Context, ds DataSource, rawArgs json.RawMessage, maxBytes int) *mcp.CallToolResult {
	const argsHint = `expected optional {"serviceName": "...", "name": "...", "where": ["key=value"], "startTime": "...", "endTime": "...", "since": "1h", "anchor": "latest", "allTime": bool, "limit": 1..200}`
	var args struct {
		ServiceName string   `json:"serviceName"`
		Name        string   `json:"name"`
		Where       []string `json:"where"`
		timeWindowInput
		Limit *int `json:"limit"`
	}
	trimmed := bytes.TrimSpace(rawArgs)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := decodeStrictJSON(trimmed, &args); err != nil {
			return toolError(fmt.Sprintf("invalid search_metrics arguments: %v. Hint: %s", err, argsHint))
		}
	}

	limit := defaultSearchLimit
	if args.Limit != nil {
		limit = *args.Limit
	}
	if limit < 1 || limit > maxSearchLimit {
		return toolError(fmt.Sprintf("limit must be between 1 and %d (got %d). Hint: %s", maxSearchLimit, limit, argsHint))
	}

	whereSpecs, err := parseWhereSpecs(args.Where, "metrics", []string{"datapoint", "resource", "scope", "exemplar", "metadata"})
	if err != nil {
		return toolError(fmt.Sprintf("%v. Hint: %s", err, argsHint))
	}

	win, err := resolveWindow(ctx, ds, args.timeWindowInput, scopeMetrics, false, time.Now())
	if err != nil {
		return toolError(fmt.Sprintf("%v. Hint: %s", err, argsHint))
	}

	var conds []map[string]any
	if c := buildServiceCondition("searchMetricSummaries", strings.TrimSpace(args.ServiceName)); c != nil {
		conds = append(conds, c)
	}
	if n := strings.TrimSpace(args.Name); n != "" {
		conds = append(conds, buildFieldCondition("mcp-metric-name", "name", "=", n))
	}
	conds = append(conds, buildWhereConditions("datapoint", whereSpecs)...)

	params := map[string]any{
		"startTime": win.startParam(),
		"endTime":   win.endParam(),
		"limit":     limit + 1,
	}
	if q := combineConditions(conds...); q != nil {
		params["query"] = q
	}

	raw, err := ds.CallRPC(ctx, "searchMetricSummaries", params)
	if err != nil {
		return toolError(fmt.Sprintf("search_metrics failed: %v", err))
	}
	var summaries []struct {
		MetricRef              string    `json:"metricRef"`
		Name                   string    `json:"name"`
		Unit                   string    `json:"unit"`
		MetricType             string    `json:"metricType"`
		AggregationTemporality *string   `json:"aggregationTemporality"`
		IsMonotonic            *bool     `json:"isMonotonic"`
		ServiceName            string    `json:"serviceName"`
		SeriesCount            flexInt64 `json:"seriesCount"`
		DataPointCount         flexInt64 `json:"dataPointCount"`
		LastValue              any       `json:"lastValue"`
		LastSeen               string    `json:"lastSeen"`
	}
	if err := json.Unmarshal(raw, &summaries); err != nil {
		return toolError(fmt.Sprintf("decode search_metrics result: %v", err))
	}
	truncated := len(summaries) > limit
	if truncated {
		summaries = summaries[:limit]
	}

	cols := []queryColumn{
		{Name: "metricRef"}, {Name: "name"}, {Name: "unit"}, {Name: "metricType"},
		{Name: "temporality"}, {Name: "isMonotonic"}, {Name: "serviceName"},
		{Name: "seriesCount"}, {Name: "dataPointCount"}, {Name: "lastValue"}, {Name: "lastSeen"},
	}
	rows := make([][]any, 0, len(summaries))
	for _, s := range summaries {
		var temp, mono any
		if s.AggregationTemporality != nil {
			temp = *s.AggregationTemporality
		}
		if s.IsMonotonic != nil {
			mono = *s.IsMonotonic
		}
		lastSeen := s.LastSeen
		if ns, err := strconv.ParseUint(strings.TrimSpace(s.LastSeen), 10, 64); err == nil {
			lastSeen = formatNsRFC3339(ns)
		}
		rows = append(rows, []any{s.MetricRef, s.Name, s.Unit, s.MetricType, temp, mono, s.ServiceName, s.SeriesCount, s.DataPointCount, s.LastValue, lastSeen})
	}

	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	b.WriteString(formatQueryTableWithLimit(queryResult{Columns: cols, Rows: rows, Truncated: truncated}, maxBytes))
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

func handleGetMetric(ctx context.Context, ds DataSource, rawArgs json.RawMessage, maxBytes int) *mcp.CallToolResult {
	const argsHint = `expected {"name": "..." or "metricRef": "<uuid>", optional "serviceName", "where": ["k=v"], "groupBy": ["k"], "step": "5m" or "buckets": 1..1000, "quantiles": [0.5,0.95,0.99], "seriesRef": "<uuid>", "mode": "summary"|"series"|"datapoints", time window}`
	if len(bytes.TrimSpace(rawArgs)) == 0 {
		return toolError("invalid get_metric arguments: empty input. Hint: " + argsHint)
	}
	var args struct {
		Name        string    `json:"name"`
		MetricRef   string    `json:"metricRef"`
		ServiceName string    `json:"serviceName"`
		Where       []string  `json:"where"`
		GroupBy     []string  `json:"groupBy"`
		Step        string    `json:"step"`
		Buckets     *int64    `json:"buckets"`
		Quantiles   []float64 `json:"quantiles"`
		SeriesRef   string    `json:"seriesRef"`
		Mode        string    `json:"mode"`
		timeWindowInput
	}
	if err := decodeStrictJSON(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("invalid get_metric arguments: %v. Hint: %s", err, argsHint))
	}

	name := strings.TrimSpace(args.Name)
	ref := strings.TrimSpace(args.MetricRef)
	if name == "" && ref == "" {
		return toolError("provide name or metricRef. Hint: " + argsHint)
	}
	if ref != "" {
		norm, err := normalizeUUIDID(ref)
		if err != nil {
			return toolError(fmt.Sprintf("metricRef: %v. Hint: %s", err, argsHint))
		}
		ref = norm
	} else if norm, err := normalizeUUIDID(name); err == nil {
		ref = norm
		name = ""
	}

	serviceName := strings.TrimSpace(args.ServiceName)
	seriesRef := strings.TrimSpace(args.SeriesRef)
	if seriesRef != "" {
		norm, err := normalizeUUIDID(seriesRef)
		if err != nil {
			return toolError(fmt.Sprintf("seriesRef: %v. Hint: %s", err, argsHint))
		}
		seriesRef = norm
	}

	groupBy := make([]string, 0, len(args.GroupBy))
	seenGroup := make(map[string]bool, len(args.GroupBy))
	for _, g := range args.GroupBy {
		k := strings.TrimSpace(g)
		if k == "" {
			return toolError("groupBy keys cannot be empty. Hint: " + argsHint)
		}
		if !seenGroup[k] {
			seenGroup[k] = true
			groupBy = append(groupBy, k)
		}
	}
	if len(groupBy) > 5 {
		return toolError(fmt.Sprintf("groupBy supports at most 5 keys (got %d). Hint: %s", len(groupBy), argsHint))
	}

	whereSpecs, err := parseWhereSpecs(args.Where, "metric", []string{"datapoint", "resource", "scope"})
	if err != nil {
		return toolError(fmt.Sprintf("%v. Hint: %s", err, argsHint))
	}

	if args.Step != "" && args.Buckets != nil {
		return toolError("step and buckets cannot be combined. Hint: " + argsHint)
	}
	if args.Buckets != nil && (*args.Buckets < 1 || *args.Buckets > 1000) {
		return toolError(fmt.Sprintf("buckets must be between 1 and 1000 (got %d)", *args.Buckets))
	}

	mode := strings.TrimSpace(args.Mode)
	if mode == "" {
		hasSummaryOpt := args.Step != "" || args.Buckets != nil || len(args.Quantiles) > 0 || len(groupBy) > 0 || len(whereSpecs) > 0
		if seriesRef != "" && !hasSummaryOpt {
			mode = "datapoints"
		} else {
			mode = "summary"
		}
	}
	switch mode {
	case "summary", "series", "datapoints":
	default:
		return toolError(fmt.Sprintf("invalid mode %q: expected summary, series, or datapoints. Hint: %s", mode, argsHint))
	}
	if mode == "datapoints" && seriesRef == "" {
		return toolError("seriesRef is required when mode is datapoints. Hint: " + argsHint)
	}

	quantiles := args.Quantiles
	if len(quantiles) == 0 && mode == "summary" {
		quantiles = defaultMCPQuantiles
	}
	for _, q := range quantiles {
		if math.IsNaN(q) || math.IsInf(q, 0) || q < 0 || q > 1 {
			return toolError(fmt.Sprintf("invalid quantile %v: must be between 0 and 1", q))
		}
	}

	win, err := resolveWindow(ctx, ds, args.timeWindowInput, scopeMetrics, true, time.Now())
	if err != nil {
		return toolError(fmt.Sprintf("%v. Hint: %s", err, argsHint))
	}

	var buckets int64 = 1
	if args.Buckets != nil {
		buckets = *args.Buckets
	} else if strings.TrimSpace(args.Step) != "" {
		stepNs, err := parseDurationOrNs(args.Step)
		if err != nil {
			return toolError(fmt.Sprintf("step: %v. Hint: %s", err, argsHint))
		}
		if !win.HasStart && win.StoredMinNs > 0 {
			win.StartNs = win.StoredMinNs
			win.StartStr = strconv.FormatUint(win.StoredMinNs, 10)
			win.HasStart = true
		}
		if !win.HasEnd && win.StoredMaxNs > 0 {
			win.EndNs = win.StoredMaxNs
			win.EndStr = strconv.FormatUint(win.StoredMaxNs, 10)
			win.HasEnd = true
		}
		if !win.HasStart || !win.HasEnd {
			return toolError("step requires a bounded window or stored metric timestamps")
		}
		spanNs := uint64(0)
		if win.EndNs > win.StartNs {
			spanNs = win.EndNs - win.StartNs
		}
		buckets = viewerquery.ComputeStepBuckets(spanNs, stepNs)
	}

	if ref == "" {
		var conds []map[string]any
		if c := buildServiceCondition("searchMetricSummaries", serviceName); c != nil {
			conds = append(conds, c)
		}
		conds = append(conds, buildFieldCondition("mcp-metric-name", "name", "=", name))
		matchRaw, err := ds.CallRPC(ctx, "searchMetricSummaries", map[string]any{
			"startTime": nil,
			"endTime":   nil,
			"query":     combineConditions(conds...),
			"limit":     25,
		})
		if err != nil {
			return toolError(fmt.Sprintf("get_metric lookup failed: %v", err))
		}
		var matches []mcpMetricDescriptorMatch
		if err := json.Unmarshal(matchRaw, &matches); err != nil {
			return toolError(fmt.Sprintf("decode metric lookup: %v", err))
		}
		if len(matches) == 0 {
			return toolError(fmt.Sprintf("metric %q not found. Call search_metrics to list available metrics.", name))
		}
		distinctSvcs := make(map[string]bool, len(matches))
		for _, m := range matches {
			distinctSvcs[m.ServiceName] = true
		}
		hasServiceGroup := viewerquery.HasServiceGroupByKey(groupBy)
		if mode == "summary" && serviceName == "" && seriesRef == "" && (len(distinctSvcs) > 1 || hasServiceGroup) {
			return runMCPCrossServiceMetric(ctx, ds, name, whereSpecs, groupBy, win, buckets, quantiles, maxBytes)
		}
		if mode == "series" && len(matches) > 1 {
			return runMCPMultiDescriptorSeriesCatalog(ctx, ds, name, matches, maxBytes)
		}
		if len(matches) > 1 {
			var b strings.Builder
			fmt.Fprintf(&b, "Metric %q matched %d descriptors. Pass metricRef or serviceName.\n", name, len(matches))
			for _, m := range matches {
				fmt.Fprintf(&b, "- %s | %s | %s\n", m.MetricRef, m.ServiceName, m.MetricType)
			}
			b.WriteString("Tip: omit mode (default summary) with groupBy to compute across all matching services.")
			return toolError(b.String())
		}
		ref = matches[0].MetricRef
	}

	switch mode {
	case "series":
		return runMCPMetricSeriesCatalog(ctx, ds, ref, maxBytes)
	case "datapoints":
		return runMCPMetricDatapoints(ctx, ds, ref, seriesRef, win, maxBytes)
	default:
		return runMCPMetricSummary(ctx, ds, ref, seriesRef, whereSpecs, groupBy, win, buckets, quantiles, maxBytes)
	}
}

type mcpMetricDescriptorMatch struct {
	MetricRef   string `json:"metricRef"`
	ServiceName string `json:"serviceName"`
	MetricType  string `json:"metricType"`
}

type mcpMetricCatalogEntry = viewerquery.MetricSeriesEntry

type mcpMetricCatalog struct {
	MetricRef     string
	Name          string
	MetricType    string
	Unit          string
	Series        []mcpMetricCatalogEntry
	ResourceAttrs map[string]string
	ScopeAttrs    map[string]string
	AvailableKeys []string
}

func extractMCPAttrs(raw json.RawMessage) map[string]string {
	var list []struct {
		Key   string `json:"key"`
		Value struct {
			Kind  string `json:"kind"`
			Value any    `json:"value"`
		} `json:"value"`
	}
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	out := make(map[string]string, len(list))
	for _, item := range list {
		if item.Value.Value != nil {
			out[item.Key] = formatQueryValue(item.Value.Value)
		}
	}
	return out
}

func formatMCPAttrMap(raw json.RawMessage) string {
	attrs := extractMCPAttrs(raw)
	if len(attrs) == 0 {
		return ""
	}
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+attrs[k])
	}
	return strings.Join(parts, ", ")
}

func fetchMCPMetricCatalog(ctx context.Context, ds DataSource, metricRef string) (mcpMetricCatalog, json.RawMessage, error) {
	raw, err := ds.CallRPC(ctx, "getMetric", map[string]any{"metricRef": metricRef})
	if err != nil {
		return mcpMetricCatalog{}, nil, err
	}
	var doc struct {
		MetricRef  string `json:"metricRef"`
		Name       string `json:"name"`
		MetricType string `json:"metricType"`
		Unit       string `json:"unit"`
		Resource   struct {
			Attributes json.RawMessage `json:"attributes"`
		} `json:"resource"`
		Scope struct {
			Attributes json.RawMessage `json:"attributes"`
		} `json:"scope"`
		Series []struct {
			SeriesRef  string          `json:"seriesRef"`
			Attributes json.RawMessage `json:"attributes"`
		} `json:"series"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return mcpMetricCatalog{}, nil, err
	}
	resAttrs := extractMCPAttrs(doc.Resource.Attributes)
	scopeAttrs := extractMCPAttrs(doc.Scope.Attributes)
	keysSeen := make(map[string]bool)
	entries := make([]mcpMetricCatalogEntry, 0, len(doc.Series))
	for _, s := range doc.Series {
		attrs := extractMCPAttrs(s.Attributes)
		for k := range attrs {
			keysSeen[k] = true
		}
		entries = append(entries, mcpMetricCatalogEntry{SeriesRef: s.SeriesRef, Attrs: attrs})
	}
	keys := make([]string, 0, len(keysSeen))
	for k := range keysSeen {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return mcpMetricCatalog{
		MetricRef:     doc.MetricRef,
		Name:          doc.Name,
		MetricType:    doc.MetricType,
		Unit:          doc.Unit,
		Series:        entries,
		ResourceAttrs: resAttrs,
		ScopeAttrs:    scopeAttrs,
		AvailableKeys: keys,
	}, raw, nil
}

func matchMCPMetricWhere(entry mcpMetricCatalogEntry, resAttrs, scopeAttrs map[string]string, specs []whereSpec) bool {
	for _, sp := range specs {
		if !viewerquery.MatchMetricSeriesWhere(entry, resAttrs, scopeAttrs, sp) {
			return false
		}
	}
	return true
}

func runMCPMetricSeriesCatalog(ctx context.Context, ds DataSource, metricRef string, maxBytes int) *mcp.CallToolResult {
	_, raw, err := fetchMCPMetricCatalog(ctx, ds, metricRef)
	if err != nil {
		return toolError(fmt.Sprintf("get_metric series failed: %v", err))
	}
	var doc struct {
		MetricRef  string `json:"metricRef"`
		Name       string `json:"name"`
		MetricType string `json:"metricType"`
		Unit       string `json:"unit"`
		Series     []struct {
			SeriesRef               string          `json:"seriesRef"`
			Attributes              json.RawMessage `json:"attributes"`
			DatapointCount          flexInt64       `json:"datapointCount"`
			FirstDatapointTimestamp string          `json:"firstDatapointTimestamp"`
			LastDatapointTimestamp  string          `json:"lastDatapointTimestamp"`
		} `json:"series"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return toolError(fmt.Sprintf("decode getMetric result: %v", err))
	}
	cols := []queryColumn{{Name: "seriesRef"}, {Name: "attributes"}, {Name: "datapoints"}, {Name: "firstSeen"}, {Name: "lastSeen"}}
	rows := make([][]any, 0, len(doc.Series))
	for _, s := range doc.Series {
		first, last := s.FirstDatapointTimestamp, s.LastDatapointTimestamp
		if ns, err := strconv.ParseUint(strings.TrimSpace(first), 10, 64); err == nil {
			first = formatNsRFC3339(ns)
		}
		if ns, err := strconv.ParseUint(strings.TrimSpace(last), 10, 64); err == nil {
			last = formatNsRFC3339(ns)
		}
		rows = append(rows, []any{s.SeriesRef, formatMCPAttrMap(s.Attributes), s.DatapointCount, first, last})
	}
	var b strings.Builder
	fmt.Fprintf(&b, "METRIC %s | %s (%s, %s)\n\nSERIES\n", doc.MetricRef, doc.Name, doc.MetricType, doc.Unit)
	b.WriteString(formatQueryTableWithLimit(queryResult{Columns: cols, Rows: rows}, maxBytes))
	b.WriteString("\n\nTip: omit mode (default summary) and pass groupBy to compute reset-safe rates, increases, or quantiles.")
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

func runMCPMultiDescriptorSeriesCatalog(ctx context.Context, ds DataSource, name string, matches []mcpMetricDescriptorMatch, maxBytes int) *mcp.CallToolResult {
	cols := []queryColumn{
		{Name: "serviceName"},
		{Name: "metricRef"},
		{Name: "seriesRef"},
		{Name: "attributes"},
		{Name: "datapoints"},
		{Name: "firstSeen"},
		{Name: "lastSeen"},
	}
	var rows [][]any
	keysSeen := make(map[string]bool)
	for _, m := range matches {
		raw, err := ds.CallRPC(ctx, "getMetric", map[string]any{"metricRef": m.MetricRef})
		if err != nil {
			return toolError(fmt.Sprintf("get_metric series failed for %s (%s): %v", m.ServiceName, m.MetricRef, err))
		}
		var doc struct {
			Series []struct {
				SeriesRef               string          `json:"seriesRef"`
				Attributes              json.RawMessage `json:"attributes"`
				DatapointCount          flexInt64       `json:"datapointCount"`
				FirstDatapointTimestamp string          `json:"firstDatapointTimestamp"`
				LastDatapointTimestamp  string          `json:"lastDatapointTimestamp"`
			} `json:"series"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return toolError(fmt.Sprintf("decode getMetric result for %s: %v", m.MetricRef, err))
		}
		for _, s := range doc.Series {
			for k := range extractMCPAttrs(s.Attributes) {
				keysSeen[k] = true
			}
			first, last := s.FirstDatapointTimestamp, s.LastDatapointTimestamp
			if ns, err := strconv.ParseUint(strings.TrimSpace(first), 10, 64); err == nil {
				first = formatNsRFC3339(ns)
			}
			if ns, err := strconv.ParseUint(strings.TrimSpace(last), 10, 64); err == nil {
				last = formatNsRFC3339(ns)
			}
			rows = append(rows, []any{m.ServiceName, m.MetricRef, s.SeriesRef, formatMCPAttrMap(s.Attributes), s.DatapointCount, first, last})
		}
	}
	groupExample := `["service.name"]`
	if len(keysSeen) > 0 {
		keys := make([]string, 0, len(keysSeen))
		for k := range keysSeen {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		groupExample = fmt.Sprintf(`["service.name", %q]`, keys[0])
	}
	var b strings.Builder
	fmt.Fprintf(&b, "METRIC %s (%d descriptors, %d series)\n\nSERIES\n", name, len(matches), len(rows))
	b.WriteString(formatQueryTableWithLimit(queryResult{Columns: cols, Rows: rows}, maxBytes))
	fmt.Fprintf(&b, "\n\nTip: omit mode (default summary) and pass groupBy (e.g. %s) to compute reset-safe rates, increases, or quantiles across all services in one call.", groupExample)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

func runMCPMetricDatapoints(ctx context.Context, ds DataSource, metricRef, seriesRef string, win resolvedWindow, maxBytes int) *mcp.CallToolResult {
	raw, err := ds.CallRPC(ctx, "getMetricSeries", map[string]any{
		"metricRef": metricRef,
		"seriesRef": seriesRef,
		"startTime": win.startParam(),
		"endTime":   win.endParam(),
	})
	if err != nil {
		return toolError(fmt.Sprintf("get_metric datapoints failed: %v", err))
	}
	var doc struct {
		Metric struct {
			Name       string `json:"name"`
			MetricType string `json:"metricType"`
			Unit       string `json:"unit"`
		} `json:"metric"`
		Datapoints []map[string]any `json:"datapoints"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return toolError(fmt.Sprintf("decode getMetricSeries result: %v", err))
	}
	isHist := viewerquery.IsHistogramMetricType(doc.Metric.MetricType)
	cols := []queryColumn{{Name: "timestamp"}}
	if isHist {
		cols = append(cols, queryColumn{Name: "count"}, queryColumn{Name: "sum"}, queryColumn{Name: "min"}, queryColumn{Name: "max"})
	} else {
		cols = append(cols, queryColumn{Name: "valueType"}, queryColumn{Name: "intValue"}, queryColumn{Name: "doubleValue"})
	}
	rows := make([][]any, 0, len(doc.Datapoints))
	for _, dp := range doc.Datapoints {
		ts := formatQueryValue(dp["timestamp"])
		if ns, err := strconv.ParseUint(strings.TrimSpace(ts), 10, 64); err == nil {
			ts = formatNsRFC3339(ns)
		}
		if isHist {
			rows = append(rows, []any{ts, dp["count"], dp["sum"], dp["min"], dp["max"]})
		} else {
			rows = append(rows, []any{ts, dp["valueType"], dp["intValue"], dp["doubleValue"]})
		}
	}
	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "METRIC %s (%s, %s) | series %s\n\nDATAPOINTS\n", doc.Metric.Name, doc.Metric.MetricType, doc.Metric.Unit, seriesRef)
	b.WriteString(formatQueryTableWithLimit(queryResult{Columns: cols, Rows: rows}, maxBytes))
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}
