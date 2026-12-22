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

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const maxMCPMetricGroups = 50

var defaultMCPQuantiles = []float64{0.5, 0.95, 0.99}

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
		MetricRef              string  `json:"metricRef"`
		Name                   string  `json:"name"`
		Unit                   string  `json:"unit"`
		MetricType             string  `json:"metricType"`
		AggregationTemporality *string `json:"aggregationTemporality"`
		IsMonotonic            *bool   `json:"isMonotonic"`
		ServiceName            string  `json:"serviceName"`
		SeriesCount            int64   `json:"seriesCount"`
		DataPointCount         int64   `json:"dataPointCount"`
		LastValue              any     `json:"lastValue"`
		LastSeen               string  `json:"lastSeen"`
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
		computed := int64(1)
		if spanNs > 0 {
			computed = int64((spanNs + stepNs - 1) / stepNs)
		}
		if computed < 1 {
			computed = 1
		}
		if computed > 1000 {
			computed = 1000
		}
		buckets = computed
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
		hasServiceGroup := slices.Contains(groupBy, "service") || slices.Contains(groupBy, "service.name")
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

type mcpMetricCatalogEntry struct {
	SeriesRef string
	Attrs     map[string]string
}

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
		switch sp.Scope {
		case "datapoint":
			if v, ok := entry.Attrs[sp.Key]; !ok || v != sp.Value {
				return false
			}
		case "resource":
			if v, ok := resAttrs[sp.Key]; !ok || v != sp.Value {
				return false
			}
		case "scope":
			if v, ok := scopeAttrs[sp.Key]; !ok || v != sp.Value {
				return false
			}
		default:
			dv, dok := entry.Attrs[sp.Key]
			rv, rok := resAttrs[sp.Key]
			if (!dok || dv != sp.Value) && (!rok || rv != sp.Value) {
				return false
			}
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
			DatapointCount          int64           `json:"datapointCount"`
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
				DatapointCount          int64           `json:"datapointCount"`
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
	isHist := doc.Metric.MetricType == "Histogram" || doc.Metric.MetricType == "ExponentialHistogram"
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

func runMCPCrossServiceMetric(
	ctx context.Context,
	ds DataSource,
	name string,
	whereSpecs []whereSpec,
	groupBy []string,
	win resolvedWindow,
	buckets int64,
	quantiles []float64,
	maxBytes int,
) *mcp.CallToolResult {
	whereMap := make(map[string]string, len(whereSpecs))
	for _, sp := range whereSpecs {
		key := sp.Key
		if sp.Scope != "" {
			key = sp.Scope + "." + sp.Key
		}
		whereMap[key] = sp.Value
	}
	if len(groupBy) == 0 {
		groupBy = []string{"service"}
	}
	params := map[string]any{
		"name":          name,
		"startTime":     win.startParam(),
		"endTime":       win.endParam(),
		"where":         whereMap,
		"groupBy":       groupBy,
		"targetBuckets": strconv.FormatInt(buckets, 10),
		"quantiles":     quantiles,
		"tzOffsetNs":    "0",
	}
	raw, err := ds.CallRPC(ctx, "getCrossServiceMetricAggregate", params)
	if err != nil {
		return toolError(fmt.Sprintf("get_metric cross-service aggregate failed: %v", err))
	}
	var resp struct {
		Name       string   `json:"name"`
		Unit       string   `json:"unit"`
		MetricType string   `json:"metricType"`
		Services   []string `json:"services"`
		GroupBy    []string `json:"groupBy"`
		Groups     []struct {
			Values           map[string]string `json:"values"`
			SeriesCount      int               `json:"seriesCount"`
			ScalarBuckets    []map[string]any  `json:"scalarBuckets"`
			HistogramBuckets []map[string]any  `json:"histogramBuckets"`
		} `json:"groups"`
		Totals    []map[string]any `json:"totals"`
		Peaks     map[string]any   `json:"peaks"`
		Truncated bool             `json:"truncated"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return toolError(fmt.Sprintf("decode cross-service aggregate: %v", err))
	}

	isHist := resp.MetricType == "Histogram" || resp.MetricType == "ExponentialHistogram"
	cols := make([]queryColumn, 0, len(resp.GroupBy)+8)
	for _, g := range resp.GroupBy {
		cols = append(cols, queryColumn{Name: g})
	}
	cols = append(cols, queryColumn{Name: "series"})
	if buckets > 1 {
		cols = append(cols, queryColumn{Name: "bucketStart"})
	}
	if isHist {
		cols = append(cols, queryColumn{Name: "count"}, queryColumn{Name: "sum"}, queryColumn{Name: "min"}, queryColumn{Name: "max"})
		for _, q := range quantiles {
			cols = append(cols, queryColumn{Name: "q" + strconv.FormatFloat(q, 'g', -1, 64)})
		}
	} else {
		cols = append(cols, queryColumn{Name: "sampleCount"}, queryColumn{Name: "sum"}, queryColumn{Name: "avg"}, queryColumn{Name: "increase"}, queryColumn{Name: "rate"}, queryColumn{Name: "hasReset"})
	}
	rows := make([][]any, 0)
	for _, grp := range resp.Groups {
		list := grp.ScalarBuckets
		if isHist {
			list = grp.HistogramBuckets
		}
		for _, entry := range list {
			row := make([]any, 0, len(cols))
			for _, g := range resp.GroupBy {
				row = append(row, grp.Values[g])
			}
			row = append(row, grp.SeriesCount)
			if buckets > 1 {
				row = append(row, formatBucketTimestamp(entry["bucketStart"]))
			}
			if isHist {
				row = append(row, entry["count"], entry["sum"], entry["min"], entry["max"])
				qMap, _ := entry["quantiles"].(map[string]any)
				for _, q := range quantiles {
					row = append(row, lookupMCPQuantile(qMap, q))
				}
			} else {
				row = append(row, entry["sampleCount"], entry["sum"], entry["avg"], entry["increase"], entry["rate"], entry["hasReset"])
			}
			rows = append(rows, row)
		}
	}

	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "METRIC %s (%s, %s) | services: %s\n\nGROUPS\n", resp.Name, resp.MetricType, resp.Unit, strings.Join(resp.Services, ", "))
	b.WriteString(formatQueryTableWithLimit(queryResult{Columns: cols, Rows: rows, Truncated: resp.Truncated}, maxBytes))
	if len(resp.Totals) > 0 {
		b.WriteString("\n\nFLEET TOTAL\n")
		tCols := []queryColumn{{Name: "bucketStart"}, {Name: "sum"}, {Name: "avgOfAvgs"}, {Name: "sumOfAvgs"}, {Name: "increase"}, {Name: "rate"}, {Name: "count"}}
		tRows := make([][]any, 0, len(resp.Totals))
		for _, t := range resp.Totals {
			tRows = append(tRows, []any{formatBucketTimestamp(t["bucketStart"]), t["sum"], t["avgOfAvgs"], t["sumOfAvgs"], t["increase"], t["rate"], t["count"]})
		}
		b.WriteString(formatQueryTableWithLimit(queryResult{Columns: tCols, Rows: tRows}, maxBytes))
	}
	if len(resp.Peaks) > 0 {
		encoded, _ := json.Marshal(resp.Peaks)
		fmt.Fprintf(&b, "\n\nPEAKS: %s", string(encoded))
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

func runMCPMetricSummary(
	ctx context.Context,
	ds DataSource,
	metricRef, seriesRef string,
	whereSpecs []whereSpec,
	groupBy []string,
	win resolvedWindow,
	buckets int64,
	quantiles []float64,
	maxBytes int,
) *mcp.CallToolResult {
	var matchedSeriesRefs []string
	var selectedOnly bool
	var catalog mcpMetricCatalog
	if len(whereSpecs) > 0 || len(groupBy) > 0 {
		var err error
		catalog, _, err = fetchMCPMetricCatalog(ctx, ds, metricRef)
		if err != nil {
			return toolError(fmt.Sprintf("get_metric failed loading series: %v", err))
		}
		selected := make([]mcpMetricCatalogEntry, 0, len(catalog.Series))
		for _, entry := range catalog.Series {
			if matchMCPMetricWhere(entry, catalog.ResourceAttrs, catalog.ScopeAttrs, whereSpecs) {
				selected = append(selected, entry)
			}
		}
		if len(selected) == 0 {
			return toolError(fmt.Sprintf("no series matched where filter for metric %s. Available keys: %s", catalog.Name, strings.Join(catalog.AvailableKeys, ", ")))
		}
		selectedOnly = len(selected) < len(catalog.Series)
		if len(groupBy) > 0 {
			return runMCPGroupedMetricAggregate(ctx, ds, catalog, selected, groupBy, win, buckets, quantiles, maxBytes)
		}
		for _, entry := range selected {
			matchedSeriesRefs = append(matchedSeriesRefs, entry.SeriesRef)
		}
	}

	bucketText := strconv.FormatInt(buckets, 10)
	params := map[string]any{
		"metricRef":        metricRef,
		"startTime":        win.startParam(),
		"endTime":          win.endParam(),
		"targetBuckets":    bucketText,
		"viewBuckets":      bucketText,
		"sparklineBuckets": "0",
		"tzOffsetNs":       "0",
		"quantiles":        quantiles,
	}
	if seriesRef != "" {
		params["seriesRefs"] = []string{seriesRef}
		params["selectedSeriesRefs"] = []string{seriesRef}
		selectedOnly = true
	} else if len(matchedSeriesRefs) > 0 {
		params["seriesRefs"] = matchedSeriesRefs
		params["selectedSeriesRefs"] = matchedSeriesRefs
	}

	raw, err := ds.CallRPC(ctx, "getMetricView", params)
	if err != nil {
		return toolError(fmt.Sprintf("get_metric summary failed: %v", err))
	}
	var doc struct {
		Metric struct {
			Name                   string `json:"name"`
			Unit                   string `json:"unit"`
			MetricType             string `json:"metricType"`
			AggregationTemporality string `json:"aggregationTemporality"`
		} `json:"metric"`
		Aggregate       []map[string]any `json:"aggregate"`
		ScalarAggregate struct {
			Selected []map[string]any `json:"selected"`
			All      []map[string]any `json:"all"`
		} `json:"scalarAggregate"`
		Timeseries []struct {
			SeriesRef string         `json:"seriesRef"`
			Stats     map[string]any `json:"stats"`
			RateStats map[string]any `json:"rateStats"`
		} `json:"timeseries"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return toolError(fmt.Sprintf("decode getMetricView result: %v", err))
	}

	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "METRIC %s (%s, %s, %s)\n", doc.Metric.Name, doc.Metric.MetricType, doc.Metric.AggregationTemporality, doc.Metric.Unit)

	if len(doc.Aggregate) > 0 {
		cols := []queryColumn{{Name: "timestamp"}, {Name: "count"}, {Name: "sum"}, {Name: "min"}, {Name: "max"}}
		for _, q := range quantiles {
			cols = append(cols, queryColumn{Name: "q" + strconv.FormatFloat(q, 'g', -1, 64)})
		}
		rows := make([][]any, 0, len(doc.Aggregate))
		for _, a := range doc.Aggregate {
			row := []any{formatBucketTimestamp(a["timestamp"]), a["count"], a["sum"], a["min"], a["max"]}
			qMap, _ := a["quantiles"].(map[string]any)
			for _, q := range quantiles {
				row = append(row, lookupMCPQuantile(qMap, q))
			}
			rows = append(rows, row)
		}
		b.WriteString("\nHISTOGRAM AGGREGATE\n")
		b.WriteString(formatQueryTableWithLimit(queryResult{Columns: cols, Rows: rows}, maxBytes))
	} else {
		pool := doc.ScalarAggregate.All
		if selectedOnly || len(pool) == 0 {
			pool = doc.ScalarAggregate.Selected
		}
		cols := []queryColumn{{Name: "bucketStart"}, {Name: "sampleCount"}, {Name: "sum"}, {Name: "avg"}, {Name: "increase"}, {Name: "rate"}, {Name: "hasReset"}}
		rows := make([][]any, 0, len(pool))
		for _, s := range pool {
			rows = append(rows, []any{formatBucketTimestamp(s["bucketStart"]), s["sampleCount"], s["sum"], s["avg"], s["increase"], s["rate"], s["hasReset"]})
		}
		b.WriteString("\nSCALAR AGGREGATE\n")
		b.WriteString(formatQueryTableWithLimit(queryResult{Columns: cols, Rows: rows}, maxBytes))
	}
	if len(doc.Timeseries) > 0 {
		b.WriteString("\n\nSERIES\n")
		limit := min(len(doc.Timeseries), 10)
		sCols := []queryColumn{{Name: "seriesRef"}, {Name: "min"}, {Name: "avg"}, {Name: "max"}, {Name: "sum"}, {Name: "maxRate"}}
		sRows := make([][]any, 0, limit)
		for i := range limit {
			ts := doc.Timeseries[i]
			sRows = append(sRows, []any{ts.SeriesRef, ts.Stats["min"], ts.Stats["avg"], ts.Stats["max"], ts.Stats["sum"], ts.RateStats["max"]})
		}
		b.WriteString(formatQueryTableWithLimit(queryResult{Columns: sCols, Rows: sRows}, maxBytes))
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

func runMCPGroupedMetricAggregate(
	ctx context.Context,
	ds DataSource,
	catalog mcpMetricCatalog,
	selected []mcpMetricCatalogEntry,
	groupBy []string,
	win resolvedWindow,
	buckets int64,
	quantiles []float64,
	maxBytes int,
) *mcp.CallToolResult {
	type grp struct {
		label string
		tuple []string
		refs  []string
	}
	byKey := make(map[string]*grp)
	for _, entry := range selected {
		tuple := make([]string, len(groupBy))
		parts := make([]string, len(groupBy))
		for i, k := range groupBy {
			v, ok := entry.Attrs[k]
			if !ok || v == "" {
				v = "(absent)"
			}
			tuple[i] = v
			parts[i] = k + "=" + v
		}
		key := strings.Join(tuple, "\x00")
		g, exists := byKey[key]
		if !exists {
			g = &grp{label: strings.Join(parts, ", "), tuple: tuple}
			byKey[key] = g
		}
		g.refs = append(g.refs, entry.SeriesRef)
	}
	if len(byKey) > maxMCPMetricGroups {
		return toolError(fmt.Sprintf("groupBy matched %d groups (max %d): add a narrower where filter or use query_telemetry", len(byKey), maxMCPMetricGroups))
	}
	groups := make([]*grp, 0, len(byKey))
	for _, g := range byKey {
		groups = append(groups, g)
	}
	slices.SortFunc(groups, func(a, b *grp) int { return slices.Compare(a.tuple, b.tuple) })

	isHist := catalog.MetricType == "Histogram" || catalog.MetricType == "ExponentialHistogram"
	cols := []queryColumn{{Name: "group"}, {Name: "series"}}
	if buckets > 1 {
		cols = append(cols, queryColumn{Name: "bucketStart"})
	}
	if isHist {
		cols = append(cols, queryColumn{Name: "count"}, queryColumn{Name: "sum"}, queryColumn{Name: "min"}, queryColumn{Name: "max"})
		for _, q := range quantiles {
			cols = append(cols, queryColumn{Name: "q" + strconv.FormatFloat(q, 'g', -1, 64)})
		}
	} else {
		cols = append(cols, queryColumn{Name: "sampleCount"}, queryColumn{Name: "sum"}, queryColumn{Name: "avg"}, queryColumn{Name: "increase"}, queryColumn{Name: "rate"}, queryColumn{Name: "hasReset"})
	}

	bucketText := strconv.FormatInt(buckets, 10)
	rows := make([][]any, 0)
	for _, g := range groups {
		raw, err := ds.CallRPC(ctx, "getMetricAggregateView", map[string]any{
			"metricRef":          catalog.MetricRef,
			"startTime":          win.startParam(),
			"endTime":            win.endParam(),
			"targetBuckets":      bucketText,
			"viewBuckets":        bucketText,
			"tzOffsetNs":         "0",
			"quantiles":          quantiles,
			"seriesRefs":         g.refs,
			"selectedSeriesRefs": g.refs,
		})
		if err != nil {
			return toolError(fmt.Sprintf("get_metric group %s failed: %v", g.label, err))
		}
		var doc struct {
			Aggregate       []map[string]any `json:"aggregate"`
			ScalarAggregate struct {
				Selected []map[string]any `json:"selected"`
			} `json:"scalarAggregate"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return toolError(fmt.Sprintf("decode grouped aggregate: %v", err))
		}
		list := doc.ScalarAggregate.Selected
		if isHist {
			list = doc.Aggregate
		}
		for _, entry := range list {
			row := []any{g.label, len(g.refs)}
			if buckets > 1 {
				tsKey := "bucketStart"
				if isHist {
					tsKey = "timestamp"
				}
				row = append(row, formatBucketTimestamp(entry[tsKey]))
			}
			if isHist {
				row = append(row, entry["count"], entry["sum"], entry["min"], entry["max"])
				qMap, _ := entry["quantiles"].(map[string]any)
				for _, q := range quantiles {
					row = append(row, lookupMCPQuantile(qMap, q))
				}
			} else {
				row = append(row, entry["sampleCount"], entry["sum"], entry["avg"], entry["increase"], entry["rate"], entry["hasReset"])
			}
			rows = append(rows, row)
		}
	}

	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "GROUPED AGGREGATE (by %s) | %s\n", strings.Join(groupBy, ", "), catalog.Name)
	b.WriteString(formatQueryTableWithLimit(queryResult{Columns: cols, Rows: rows}, maxBytes))
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

func formatBucketTimestamp(v any) any {
	if v == nil {
		return nil
	}
	s := strings.TrimSpace(formatQueryValue(v))
	if ns, err := strconv.ParseUint(s, 10, 64); err == nil {
		return formatNsRFC3339(ns)
	}
	return s
}

func lookupMCPQuantile(qMap map[string]any, q float64) any {
	if len(qMap) == 0 {
		return nil
	}
	if val, ok := qMap[strconv.FormatFloat(q, 'g', -1, 64)]; ok {
		return val
	}
	for k, val := range qMap {
		if parsed, err := strconv.ParseFloat(k, 64); err == nil && parsed == q {
			return val
		}
	}
	return nil
}
