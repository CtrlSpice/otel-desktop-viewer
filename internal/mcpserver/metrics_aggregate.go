package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func formatMetricSummaryTable(result queryResult, limit *int, maxBytes int) string {
	return formatMetricTable(result, maxBytes, func(shown int) string {
		if limit != nil && *limit >= maxDatapointsLimit {
			return fmt.Sprintf("[%d rows shown (max limit %d). Narrow with where or use a coarser step.]\n", shown, maxDatapointsLimit)
		}
		return fmt.Sprintf("[%d rows shown. Pass a higher limit (up to %d) or narrow with where to see more.]\n", shown, maxDatapointsLimit)
	}, "Narrow with where or lower limit.")
}

func formatCrossServiceGroupsTable(result queryResult, limit *int, hitGroupCeiling, cappedByLimit bool, maxBytes int) string {
	return formatMetricTable(result, maxBytes, func(shown int) string {
		if !cappedByLimit && hitGroupCeiling {
			return fmt.Sprintf("[%d rows shown (capped at %d groups). Narrow with where or serviceName, or use query_telemetry for higher-cardinality groupings.]\n", shown, maxMCPMetricGroups)
		}
		if limit != nil && *limit >= maxDatapointsLimit {
			return fmt.Sprintf("[%d rows shown (max limit %d). Narrow with where, serviceName, or a coarser step.]\n", shown, maxDatapointsLimit)
		}
		return fmt.Sprintf("[%d rows shown. Pass a higher limit (up to %d) or narrow with where to see more.]\n", shown, maxDatapointsLimit)
	}, "Narrow with where or lower limit.")
}

func runMCPCrossServiceMetric(
	ctx context.Context,
	ds DataSource,
	name string,
	matches []mcpMetricDescriptorMatch,
	whereSpecs []whereSpec,
	groupBy []string,
	win resolvedWindow,
	buckets int64,
	quantiles []float64,
	limit *int,
	maxBytes int,
) *mcp.CallToolResult {
	whereMap := viewerquery.MetricWhereMap(whereSpecs)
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
		Name                   string   `json:"name"`
		Unit                   string   `json:"unit"`
		MetricType             string   `json:"metricType"`
		AggregationTemporality string   `json:"aggregationTemporality"`
		Services               []string `json:"services"`
		GroupBy                []string `json:"groupBy"`
		Groups                 []struct {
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

	isHist := viewerquery.IsHistogramMetricType(resp.MetricType)
	isGauge := resp.MetricType == "Gauge"
	var cols []queryColumn
	for _, g := range resp.GroupBy {
		cols = append(cols, queryColumn{Name: g})
	}
	cols = append(cols, queryColumn{Name: "series"})
	if buckets > 1 {
		cols = append(cols, queryColumn{Name: "bucketStart"})
	}
	switch {
	case isHist:
		cols = append(cols, queryColumn{Name: "count"}, queryColumn{Name: "sum"}, queryColumn{Name: "min"}, queryColumn{Name: "max"})
		for _, q := range quantiles {
			cols = append(cols, queryColumn{Name: "q" + strconv.FormatFloat(q, 'g', -1, 64)})
		}
	case isGauge:
		cols = append(cols, queryColumn{Name: "sampleCount"}, queryColumn{Name: "avg"}, queryColumn{Name: "min"}, queryColumn{Name: "max"})
	default:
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
			switch {
			case isHist:
				row = append(row, intOrZero(entry["count"]), entry["sum"], entry["min"], entry["max"])
				qMap, _ := entry["quantiles"].(map[string]any)
				for _, q := range quantiles {
					row = append(row, lookupMCPQuantile(qMap, q))
				}
			case isGauge:
				row = append(row, intOrZero(entry["sampleCount"]), entry["avg"], entry["min"], entry["max"])
			default:
				row = append(row, intOrZero(entry["sampleCount"]), entry["sum"], entry["avg"], entry["increase"], entry["rate"], boolOrFalse(entry["hasReset"]))
			}
			rows = append(rows, row)
		}
	}

	cappedByLimit := false
	if limit != nil && len(rows) > *limit {
		rows = rows[:*limit]
		cappedByLimit = true
	}
	truncated := resp.Truncated || cappedByLimit

	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "%s | services: %s\n\nGROUPS\n",
		formatMetricHeaderLine(resp.Name, resp.MetricType, resp.AggregationTemporality, resp.Unit),
		strings.Join(resp.Services, ", "))
	b.WriteString(formatCrossServiceGroupsTable(queryResult{Columns: cols, Rows: rows, Truncated: truncated}, limit, resp.Truncated, cappedByLimit, maxBytes))
	if len(resp.Totals) > 0 {
		b.WriteString("\n\nFLEET TOTAL\n")
		type fleetColSpec struct {
			col string
			key string
			fn  func(any) any
		}
		var spec []fleetColSpec
		switch {
		case isHist:
			spec = []fleetColSpec{
				{"bucketStart", "bucketStart", formatBucketTimestamp},
				{"groupCount", "groupCount", intOrZero},
				{"count", "count", intOrZero},
				{"sum", "sum", nil},
				{"min", "min", nil},
				{"max", "max", nil},
			}
		case isGauge:
			spec = []fleetColSpec{
				{"bucketStart", "bucketStart", formatBucketTimestamp},
				{"groupCount", "groupCount", intOrZero},
				{"sampleCount", "sampleCount", intOrZero},
				{"fleetTotal", "sumOfAvgs", nil},
				{"perServiceAvg", "avgOfAvgs", nil},
				{"min", "min", nil},
				{"max", "max", nil},
			}
		default:
			spec = []fleetColSpec{
				{"bucketStart", "bucketStart", formatBucketTimestamp},
				{"groupCount", "groupCount", intOrZero},
				{"sampleCount", "sampleCount", intOrZero},
				{"sum", "sum", nil},
				{"increase", "increase", nil},
				{"rate", "rate", nil},
				{"hasReset", "hasReset", boolOrFalse},
			}
		}
		tCols := make([]queryColumn, len(spec))
		for i, s := range spec {
			tCols[i] = queryColumn{Name: s.col}
		}
		tRows := make([][]any, 0, len(resp.Totals))
		for _, t := range resp.Totals {
			row := make([]any, len(spec))
			for i, s := range spec {
				v := t[s.key]
				if s.fn != nil {
					v = s.fn(v)
				}
				row[i] = v
			}
			tRows = append(tRows, row)
		}
		b.WriteString(formatQueryTableWithLimit(queryResult{Columns: tCols, Rows: tRows}, maxBytes))
	}
	if len(resp.Totals) > 1 && len(resp.Peaks) > 0 {
		encoded, _ := json.Marshal(formatCrossServicePeaks(resp.MetricType, resp.Peaks))
		fmt.Fprintf(&b, "\n\nPEAKS: %s", string(encoded))
	}
	if absentKeys := findAbsentGroupByKeys(resp.GroupBy, resp.Groups); len(absentKeys) > 0 {
		availKeys, partial := lookupMetricDatapointKeys(ctx, ds, matches, absentKeys)
		if len(availKeys) > 0 {
			suffix := ""
			if partial {
				suffix = " (from first 10 descriptors)"
			}
			fmt.Fprintf(&b, "\n\nTip: groupBy key %s matched no attributes. Available keys%s: %s.", strings.Join(absentKeys, ", "), suffix, strings.Join(availKeys, ", "))
		} else {
			fmt.Fprintf(&b, "\n\nTip: groupBy key %s matched no attributes.", strings.Join(absentKeys, ", "))
		}
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

func findAbsentGroupByKeys(groupBy []string, groups []struct {
	Values           map[string]string `json:"values"`
	SeriesCount      int               `json:"seriesCount"`
	ScalarBuckets    []map[string]any  `json:"scalarBuckets"`
	HistogramBuckets []map[string]any  `json:"histogramBuckets"`
}) []string {
	if len(groups) == 0 || len(groupBy) == 0 {
		return nil
	}
	var absent []string
	for _, key := range groupBy {
		allAbsent := true
		for _, grp := range groups {
			val := strings.TrimSpace(grp.Values[key])
			if val != "" && val != "(absent)" {
				allAbsent = false
				break
			}
		}
		if allAbsent {
			absent = append(absent, key)
		}
	}
	return absent
}

func lookupMetricDatapointKeys(ctx context.Context, ds DataSource, matches []mcpMetricDescriptorMatch, absentKeys []string) ([]string, bool) {
	hasNamedService := false
	for _, m := range matches {
		if strings.TrimSpace(m.ServiceName) != "" {
			hasNamedService = true
			break
		}
	}
	var out []string
	if hasNamedService && !slices.Contains(absentKeys, "service") {
		out = append(out, "service")
	}
	seen := make(map[string]bool)
	partial := len(matches) > 10
	limit := min(len(matches), 10)
	for _, m := range matches[:limit] {
		catalog, _, err := fetchMCPMetricCatalog(ctx, ds, m.MetricRef)
		if err != nil {
			continue
		}
		for _, k := range catalog.AvailableKeys {
			if k != "" && k != "service" && !seen[k] {
				seen[k] = true
			}
		}
	}
	if len(seen) == 0 {
		return out, partial
	}
	attrs := make([]string, 0, len(seen))
	for k := range seen {
		attrs = append(attrs, k)
	}
	slices.Sort(attrs)
	return append(out, attrs...), partial
}

func runMCPMetricSummary(
	ctx context.Context,
	ds DataSource,
	metricRef, seriesRef string,
	preloadedCatalog *mcpMetricCatalog,
	whereSpecs []whereSpec,
	groupBy []string,
	win resolvedWindow,
	buckets int64,
	quantiles []float64,
	limit *int,
	maxBytes int,
) *mcp.CallToolResult {
	var matchedSeriesRefs []string
	var selectedOnly bool
	var catalog mcpMetricCatalog
	if len(whereSpecs) > 0 || len(groupBy) > 0 {
		if preloadedCatalog != nil && preloadedCatalog.MetricRef == metricRef {
			catalog = *preloadedCatalog
		} else {
			var err error
			catalog, _, err = fetchMCPMetricCatalog(ctx, ds, metricRef)
			if err != nil {
				return toolError(fmt.Sprintf("get_metric failed loading series: %v", err))
			}
		}
		selected := viewerquery.FilterMetricSeries(catalog.Series, catalog.ResourceAttrs, catalog.ScopeAttrs, whereSpecs)
		if len(selected) == 0 {
			return toolError(fmt.Sprintf("no series matched where filter for metric %s. Available keys: %s", catalog.Name, strings.Join(catalog.AvailableKeys, ", ")))
		}
		selectedOnly = len(selected) < len(catalog.Series)
		if len(groupBy) > 0 {
			return runMCPGroupedMetricAggregate(ctx, ds, catalog, selected, groupBy, win, buckets, quantiles, limit, maxBytes)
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
		Name                   string `json:"name"`
		Unit                   string `json:"unit"`
		MetricType             string `json:"metricType"`
		AggregationTemporality string `json:"aggregationTemporality"`
		Metric                 struct {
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
	header := formatMetricHeaderLine(
		firstNonEmpty(doc.Name, doc.Metric.Name),
		firstNonEmpty(doc.MetricType, doc.Metric.MetricType),
		firstNonEmpty(doc.AggregationTemporality, doc.Metric.AggregationTemporality),
		firstNonEmpty(doc.Unit, doc.Metric.Unit),
	)
	fmt.Fprintf(&b, "%s\n", header)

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
		seriesCap := 10
		if limit != nil {
			seriesCap = *limit
		}
		shown := min(len(doc.Timeseries), seriesCap)
		sCols := []queryColumn{{Name: "seriesRef"}, {Name: "min"}, {Name: "avg"}, {Name: "max"}, {Name: "sum"}, {Name: "maxRate"}}
		sRows := make([][]any, 0, shown)
		for i := range shown {
			ts := doc.Timeseries[i]
			sRows = append(sRows, []any{ts.SeriesRef, ts.Stats["min"], ts.Stats["avg"], ts.Stats["max"], ts.Stats["sum"], ts.RateStats["max"]})
		}
		b.WriteString(formatMetricSummaryTable(queryResult{Columns: sCols, Rows: sRows, Truncated: len(doc.Timeseries) > shown}, limit, maxBytes))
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
	limit *int,
	maxBytes int,
) *mcp.CallToolResult {
	groups, count, err := viewerquery.GroupMetricSeriesWithResource(selected, catalog.ResourceAttrs, groupBy, true, maxMCPMetricGroups)
	if err != nil {
		return toolError(fmt.Sprintf("groupBy matched %d groups (max %d): add a narrower where filter or use query_telemetry", count, maxMCPMetricGroups))
	}

	isHist := viewerquery.IsHistogramMetricType(catalog.MetricType)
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
			"seriesRefs":         g.SeriesRefs,
			"selectedSeriesRefs": g.SeriesRefs,
		})
		if err != nil {
			return toolError(fmt.Sprintf("get_metric group %s failed: %v", g.Label, err))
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
			row := []any{g.Label, len(g.SeriesRefs)}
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

	truncated := false
	if limit != nil && len(rows) > *limit {
		rows = rows[:*limit]
		truncated = true
	}

	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "GROUPED AGGREGATE (by %s) | %s\n", strings.Join(groupBy, ", "), catalog.Name)
	b.WriteString(formatMetricSummaryTable(queryResult{Columns: cols, Rows: rows, Truncated: truncated}, limit, maxBytes))
	if len(groups) > 0 {
		var absentKeys []string
		for idx, key := range groupBy {
			allAbsent := true
			for _, g := range groups {
				if idx < len(g.Tuple) && g.Tuple[idx] != "" && g.Tuple[idx] != "(absent)" {
					allAbsent = false
					break
				}
			}
			if allAbsent {
				absentKeys = append(absentKeys, key)
			}
		}
		if len(absentKeys) > 0 {
			var avail []string
			if strings.TrimSpace(catalog.ResourceAttrs["service"]) != "" && !slices.Contains(absentKeys, "service") {
				avail = append(avail, "service")
			}
			for _, k := range catalog.AvailableKeys {
				if k != "" && k != "service" {
					avail = append(avail, k)
				}
			}
			if len(avail) > 0 {
				fmt.Fprintf(&b, "\n\nTip: groupBy key %s matched no attributes. Available keys: %s.", strings.Join(absentKeys, ", "), strings.Join(avail, ", "))
			} else {
				fmt.Fprintf(&b, "\n\nTip: groupBy key %s matched no attributes.", strings.Join(absentKeys, ", "))
			}
		}
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

func boolOrFalse(v any) any {
	if v == nil {
		return false
	}
	return v
}

func intOrZero(v any) any {
	if v == nil {
		return 0
	}
	return v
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

func formatPeakValue(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := make(map[string]any, len(m))
	for k, val := range m {
		if k == "bucketStart" {
			out[k] = formatBucketTimestamp(val)
		} else {
			out[k] = formatPeakValue(val)
		}
	}
	return out
}

func formatCrossServicePeaks(metricType string, peaks map[string]any) map[string]any {
	out := make(map[string]any, len(peaks))
	for k, v := range peaks {
		outKey := k
		if metricType == "Gauge" {
			switch k {
			case "maxSumOfAvgs":
				outKey = "maxFleetTotal"
			case "minSumOfAvgs":
				outKey = "minFleetTotal"
			case "maxAvg":
				outKey = "maxPerServiceAvg"
			case "minAvg":
				outKey = "minPerServiceAvg"
			}
		}
		out[outKey] = formatPeakValue(v)
	}
	return out
}

func lookupMCPQuantile(qMap map[string]any, q float64) any {
	return viewerquery.LookupQuantileValue(qMap, q)
}
