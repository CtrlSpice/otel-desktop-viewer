package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	maxMCPMetricGroups        = viewerquery.MaxMetricGroupByGroups
	maxDatapointsLimit        = int(maxQueryLimit)
	bareGetMetricFallbackNote = "Note: no metric name or metricRef was provided, listing matching metrics (pass name or metricRef to inspect one metric)."
)

var defaultMCPQuantiles = viewerquery.DefaultMetricQuantiles

type searchMetricsQuery struct {
	ServiceName string
	Name        string
	Where       []whereSpec
	Window      timeWindowInput
	Limit       int
	ArgsHint    string
	PrefixNote  string
}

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

	return runSearchMetrics(ctx, ds, searchMetricsQuery{
		ServiceName: strings.TrimSpace(args.ServiceName),
		Name:        strings.TrimSpace(args.Name),
		Where:       whereSpecs,
		Window:      args.timeWindowInput,
		Limit:       limit,
		ArgsHint:    argsHint,
	}, maxBytes)
}

func runSearchMetrics(ctx context.Context, ds DataSource, q searchMetricsQuery, maxBytes int) *mcp.CallToolResult {
	win, err := resolveWindow(ctx, ds, q.Window, scopeMetrics, false, time.Now())
	if err != nil {
		return toolError(fmt.Sprintf("%v. Hint: %s", err, q.ArgsHint))
	}

	var conds []map[string]any
	if c := buildServiceCondition("searchMetricSummaries", q.ServiceName); c != nil {
		conds = append(conds, c)
	}
	if q.Name != "" {
		conds = append(conds, buildFieldCondition("mcp-metric-name", "name", "=", q.Name))
	}
	conds = append(conds, buildWhereConditions("datapoint", q.Where)...)

	params := map[string]any{
		"startTime": win.startParam(),
		"endTime":   win.endParam(),
		"limit":     q.Limit + 1,
	}
	if query := combineConditions(conds...); query != nil {
		params["query"] = query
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
	truncated := len(summaries) > q.Limit
	if truncated {
		summaries = summaries[:q.Limit]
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
	if q.PrefixNote != "" {
		b.WriteString(q.PrefixNote)
		b.WriteByte('\n')
	}
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	tableText, _ := formatSearchTableWithLimit(queryResult{Columns: cols, Rows: rows, Truncated: truncated}, q.Limit, maxSearchLimit, maxBytes)
	b.WriteString(tableText)
	servicesByName := make(map[string]map[string]bool)
	hasMultiService := false
	for _, s := range summaries {
		svc := strings.TrimSpace(s.ServiceName)
		nm := strings.TrimSpace(s.Name)
		if svc == "" || nm == "" {
			continue
		}
		if servicesByName[nm] == nil {
			servicesByName[nm] = make(map[string]bool)
		}
		servicesByName[nm][svc] = true
		if len(servicesByName[nm]) > 1 {
			hasMultiService = true
		}
	}
	if hasMultiService {
		b.WriteString("\n\nTip: pass name (not metricRef) to get_metric to roll up a multi-service metric across services in one call (supports groupBy: [\"service\", \"<attr>\"]).")
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

type metricToolRequest interface {
	isMetricToolRequest()
	metricName() string
	metricRefID() string
	metricService() string
	metricSeriesRef() string
}

type metricSummaryRequest struct {
	Name        string
	MetricRef   string
	ServiceName string
	SeriesRef   string
	Where       []whereSpec
	GroupBy     []string
	Step        string
	Buckets     *int64
	Quantiles   []float64
	Limit       *int
	Window      timeWindowInput
}

func (metricSummaryRequest) isMetricToolRequest()      {}
func (r metricSummaryRequest) metricName() string      { return r.Name }
func (r metricSummaryRequest) metricRefID() string     { return r.MetricRef }
func (r metricSummaryRequest) metricService() string   { return r.ServiceName }
func (r metricSummaryRequest) metricSeriesRef() string { return r.SeriesRef }

type metricMetadataRequest struct {
	Name          string
	MetricRef     string
	ServiceName   string
	Limit         *int
	HasTimeFilter bool
}

func (metricMetadataRequest) isMetricToolRequest()      {}
func (r metricMetadataRequest) metricName() string      { return r.Name }
func (r metricMetadataRequest) metricRefID() string     { return r.MetricRef }
func (r metricMetadataRequest) metricService() string   { return r.ServiceName }
func (r metricMetadataRequest) metricSeriesRef() string { return "" }

type metricDatapointsRequest struct {
	Name        string
	MetricRef   string
	ServiceName string
	SeriesRef   string
	Limit       *int
	Window      timeWindowInput
}

func (metricDatapointsRequest) isMetricToolRequest()      {}
func (r metricDatapointsRequest) metricName() string      { return r.Name }
func (r metricDatapointsRequest) metricRefID() string     { return r.MetricRef }
func (r metricDatapointsRequest) metricService() string   { return r.ServiceName }
func (r metricDatapointsRequest) metricSeriesRef() string { return r.SeriesRef }

type metricSearchFallbackRequest struct {
	ServiceName string
	Limit       *int
	Window      timeWindowInput
}

func (metricSearchFallbackRequest) isMetricToolRequest()    {}
func (metricSearchFallbackRequest) metricName() string      { return "" }
func (metricSearchFallbackRequest) metricRefID() string     { return "" }
func (r metricSearchFallbackRequest) metricService() string { return r.ServiceName }
func (metricSearchFallbackRequest) metricSeriesRef() string { return "" }

const getMetricArgsHint = `expected {"name": "...", "metricRef": "<uuid>", or "seriesRef": "<uuid>", optional "serviceName", "where": ["k=v"], "groupBy": ["k"], "step": "5m" or "buckets": 1..1000, "quantiles": [0.5,0.95,0.99], "mode": "summary"|"metadata"|"datapoints", "limit": 1..500, time window}`

type missingMetricIdentifierError struct{}

func (missingMetricIdentifierError) Error() string {
	return fmt.Sprintf("provide name, metricRef, or seriesRef (use search_metrics to list available metrics). Hint: %s", getMetricArgsHint)
}

func parseMetricToolRequest(rawArgs json.RawMessage) (metricToolRequest, error) {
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
		Limit       *int      `json:"limit"`
		timeWindowInput
	}
	trimmed := bytes.TrimSpace(rawArgs)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := decodeStrictJSON(trimmed, &args); err != nil {
			return nil, fmt.Errorf("invalid get_metric arguments: %v. Hint: %s", err, getMetricArgsHint)
		}
	}
	if args.Limit != nil && (*args.Limit < 1 || *args.Limit > maxDatapointsLimit) {
		return nil, fmt.Errorf("limit must be between 1 and %d (got %d). Hint: %s", maxDatapointsLimit, *args.Limit, getMetricArgsHint)
	}

	name := strings.TrimSpace(args.Name)
	if args.Name != "" && name == "" {
		return nil, fmt.Errorf("name cannot be whitespace-only. Hint: %s", getMetricArgsHint)
	}
	serviceName := strings.TrimSpace(args.ServiceName)
	var seriesRef string
	if args.SeriesRef != "" {
		norm, err := normalizeUUIDID(args.SeriesRef)
		if err != nil {
			return nil, fmt.Errorf("seriesRef: %v. Hint: %s", err, getMetricArgsHint)
		}
		seriesRef = norm
	}
	var ref string
	if args.MetricRef != "" {
		norm, err := normalizeUUIDID(args.MetricRef)
		if err != nil {
			return nil, fmt.Errorf("metricRef: %v. Hint: %s", err, getMetricArgsHint)
		}
		ref = norm
		if normName, err := normalizeUUIDID(name); err == nil && normName == ref {
			name = ""
		}
	} else if name != "" {
		if norm, err := normalizeUUIDID(name); err == nil {
			ref = norm
			name = ""
		}
	}
	hasIdentifier := name != "" || ref != "" || seriesRef != ""

	groupBy, err := viewerquery.NormalizeMetricGroupByKeys(args.GroupBy, 5)
	if err != nil {
		return nil, fmt.Errorf("%v. Hint: %s", err, getMetricArgsHint)
	}

	whereSpecs, err := parseWhereSpecs(args.Where, "metric", []string{"datapoint", "resource", "scope"})
	if err != nil {
		return nil, fmt.Errorf("%v. Hint: %s", err, getMetricArgsHint)
	}

	step := strings.TrimSpace(args.Step)
	hasSummaryOpt := step != "" || args.Buckets != nil || len(args.Quantiles) > 0 || len(groupBy) > 0 || len(whereSpecs) > 0
	mode := strings.TrimSpace(args.Mode)
	if mode == "" {
		if seriesRef != "" && !hasSummaryOpt {
			mode = "datapoints"
		} else {
			mode = "summary"
		}
	}

	collectSummaryOpts := func() []string {
		var bad []string
		if step != "" {
			bad = append(bad, "step")
		}
		if args.Buckets != nil {
			bad = append(bad, "buckets")
		}
		if len(args.Quantiles) > 0 {
			bad = append(bad, "quantiles")
		}
		if len(groupBy) > 0 {
			bad = append(bad, "groupBy")
		}
		if len(whereSpecs) > 0 {
			bad = append(bad, "where")
		}
		return bad
	}

	switch mode {
	case "series":
		return nil, fmt.Errorf(`invalid mode "series": use mode "metadata" to list series definitions, or mode "summary" (with optional step, buckets, quantiles) for aggregated values and bucketed time series`)
	case "metadata":
		bad := collectSummaryOpts()
		if seriesRef != "" {
			bad = append(bad, "seriesRef")
		}
		if len(bad) > 0 {
			hint := `use mode "summary" for aggregated values and bucketed time series`
			if seriesRef != "" && len(bad) == 1 {
				hint = `use mode "datapoints" to inspect raw datapoints for a seriesRef`
			}
			return nil, fmt.Errorf(`mode "metadata" does not accept %s: %s`, strings.Join(bad, ", "), hint)
		}
		hasTimeFilter, wErr := validateTimeWindowInputSyntax(args.timeWindowInput)
		if wErr != nil {
			return nil, fmt.Errorf("%v. Hint: %s", wErr, getMetricArgsHint)
		}
		if !hasIdentifier {
			return metricSearchFallbackRequest{
				ServiceName: serviceName,
				Limit:       args.Limit,
				Window:      args.timeWindowInput,
			}, nil
		}
		return metricMetadataRequest{
			Name:          name,
			MetricRef:     ref,
			ServiceName:   serviceName,
			Limit:         args.Limit,
			HasTimeFilter: hasTimeFilter,
		}, nil
	case "datapoints":
		if bad := collectSummaryOpts(); len(bad) > 0 {
			return nil, fmt.Errorf(`mode "datapoints" does not accept %s: use mode "summary" for aggregated values and bucketed time series`, strings.Join(bad, ", "))
		}
		if _, wErr := validateTimeWindowInputSyntax(args.timeWindowInput); wErr != nil {
			return nil, fmt.Errorf("%v. Hint: %s", wErr, getMetricArgsHint)
		}
		if !hasIdentifier {
			return nil, missingMetricIdentifierError{}
		}
		return metricDatapointsRequest{
			Name:        name,
			MetricRef:   ref,
			ServiceName: serviceName,
			SeriesRef:   seriesRef,
			Limit:       args.Limit,
			Window:      args.timeWindowInput,
		}, nil
	case "summary":
		if seriesRef != "" && (len(whereSpecs) > 0 || len(groupBy) > 0) {
			return nil, fmt.Errorf("seriesRef cannot be combined with where or groupBy. Hint: %s", getMetricArgsHint)
		}
		if step != "" && args.Buckets != nil {
			return nil, fmt.Errorf("step and buckets cannot be combined. Hint: %s", getMetricArgsHint)
		}
		if step != "" {
			stepNs, sErr := parseDurationOrNs(step)
			if sErr != nil {
				return nil, fmt.Errorf("step: %v. Hint: %s", sErr, getMetricArgsHint)
			}
			if stepNs == 0 {
				return nil, fmt.Errorf("step: duration must be positive. Hint: %s", getMetricArgsHint)
			}
		}
		if args.Buckets != nil && (*args.Buckets < 1 || *args.Buckets > 1000) {
			return nil, fmt.Errorf("buckets must be between 1 and 1000 (got %d)", *args.Buckets)
		}
		quantiles := args.Quantiles
		if len(quantiles) == 0 {
			quantiles = defaultMCPQuantiles
		}
		for _, q := range quantiles {
			if math.IsNaN(q) || math.IsInf(q, 0) || q < 0 || q > 1 {
				return nil, fmt.Errorf("invalid quantile %v: must be between 0 and 1", q)
			}
		}
		if _, wErr := validateTimeWindowInputSyntax(args.timeWindowInput); wErr != nil {
			return nil, fmt.Errorf("%v. Hint: %s", wErr, getMetricArgsHint)
		}
		if !hasIdentifier {
			if hasSummaryOpt {
				return nil, missingMetricIdentifierError{}
			}
			return metricSearchFallbackRequest{
				ServiceName: serviceName,
				Limit:       args.Limit,
				Window:      args.timeWindowInput,
			}, nil
		}
		return metricSummaryRequest{
			Name:        name,
			MetricRef:   ref,
			ServiceName: serviceName,
			SeriesRef:   seriesRef,
			Where:       whereSpecs,
			GroupBy:     groupBy,
			Step:        step,
			Buckets:     args.Buckets,
			Quantiles:   quantiles,
			Limit:       args.Limit,
			Window:      args.timeWindowInput,
		}, nil
	default:
		return nil, fmt.Errorf("invalid mode %q: expected summary, metadata, or datapoints. Hint: %s", mode, getMetricArgsHint)
	}
}

func resolveMetricBuckets(win *resolvedWindow, step string, explicitBuckets *int64) (int64, error) {
	if explicitBuckets != nil {
		return *explicitBuckets, nil
	}
	if step == "" {
		return 1, nil
	}
	stepNs, err := parseDurationOrNs(step)
	if err != nil {
		return 0, fmt.Errorf("step: %v. Hint: %s", err, getMetricArgsHint)
	}
	if stepNs == 0 {
		return 0, fmt.Errorf("step: duration must be positive. Hint: %s", getMetricArgsHint)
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
		return 0, fmt.Errorf("step requires a bounded window or stored metric timestamps")
	}
	spanNs := uint64(0)
	if win.EndNs > win.StartNs {
		spanNs = win.EndNs - win.StartNs
	}
	return viewerquery.ComputeStepBuckets(spanNs, stepNs), nil
}

func formatMetricHeaderLine(name, metricType, temporality, unit string) string {
	var details []string
	for _, item := range []string{metricType, temporality, unit} {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			details = append(details, trimmed)
		}
	}
	trimmedName := strings.TrimSpace(name)
	if len(details) == 0 {
		if trimmedName == "" {
			return "METRIC"
		}
		return "METRIC " + trimmedName
	}
	if trimmedName == "" {
		return fmt.Sprintf("METRIC (%s)", strings.Join(details, ", "))
	}
	return fmt.Sprintf("METRIC %s (%s)", trimmedName, strings.Join(details, ", "))
}

func fetchAvailableMetricNames(ctx context.Context, ds DataSource, maxNames int) []string {
	if ds == nil || maxNames <= 0 {
		return nil
	}
	raw, err := ds.CallRPC(ctx, "searchMetricSummaries", map[string]any{
		"startTime": nil,
		"endTime":   nil,
		"limit":     50,
	})
	if err != nil {
		return nil
	}
	var summaries []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &summaries); err != nil || len(summaries) == 0 {
		return nil
	}
	var names []string
	seen := make(map[string]bool)
	for _, s := range summaries {
		nm := strings.TrimSpace(s.Name)
		if nm == "" || seen[nm] {
			continue
		}
		seen[nm] = true
		names = append(names, nm)
		if len(names) >= maxNames {
			break
		}
	}
	return names
}

func formatMissingMetricIdentifierError(ctx context.Context, ds DataSource) string {
	if names := fetchAvailableMetricNames(ctx, ds, 10); len(names) > 0 {
		return fmt.Sprintf("provide name, metricRef, or seriesRef (available metrics: %s - use search_metrics to filter). Hint: %s", strings.Join(names, ", "), getMetricArgsHint)
	}
	return fmt.Sprintf("provide name, metricRef, or seriesRef (use search_metrics to list available metrics). Hint: %s", getMetricArgsHint)
}

func resolveMetricIDFromSeriesRef(ctx context.Context, ds DataSource, seriesRef string) (string, error) {
	normSeries, err := normalizeUUIDID(seriesRef)
	if err != nil {
		return "", fmt.Errorf("seriesRef: %v", err)
	}
	qCtx, cancel := context.WithTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	sqlText := "select distinct metric_id::varchar from metric_series where id = " + sqlStringLiteral(normSeries) + "::uuid order by metric_id asc"
	raw, err := ds.CallRPC(qCtx, "query", map[string]any{
		"sql":   sqlText,
		"limit": uint64(2),
	})
	if err != nil {
		return "", fmt.Errorf("get_metric seriesRef lookup failed: %v", err)
	}
	res, err := decodeQueryResult(raw)
	if err != nil {
		return "", fmt.Errorf("decode seriesRef lookup: %v", err)
	}
	if len(res.Rows) == 0 || len(res.Rows[0]) == 0 {
		return "", fmt.Errorf("seriesRef %q not found. Call get_metric with mode \"metadata\" or search_metrics to list available series.", normSeries)
	}
	if len(res.Rows) > 1 {
		return "", fmt.Errorf("seriesRef %q matched multiple metrics. Pass metricRef explicitly.", normSeries)
	}
	metricID := strings.TrimSpace(formatQueryValue(res.Rows[0][0]))
	if metricID == "" {
		return "", fmt.Errorf("seriesRef %q not found. Call get_metric with mode \"metadata\" or search_metrics to list available series.", normSeries)
	}
	if normMetric, mErr := normalizeUUIDID(metricID); mErr == nil {
		metricID = normMetric
	}
	return metricID, nil
}

func validateMetricRefDescriptor(catalog mcpMetricCatalog, ref, seriesRef string, callerHadMetricRef bool, wantName, wantService string) error {
	actualName := strings.TrimSpace(catalog.Name)
	actualSvc := strings.TrimSpace(catalog.ServiceName)
	svcDesc := fmt.Sprintf("service %q", actualSvc)
	if actualSvc == "" {
		svcDesc = "an unnamed service"
	}
	displayName := firstNonEmpty(actualName, "(unnamed)")
	subject := fmt.Sprintf("metricRef %s", ref)
	nameGuidance := "Omit metricRef for cross-service rollups or other metrics."
	svcGuidance := "Omit metricRef for cross-service rollups or other services."
	if !callerHadMetricRef && seriesRef != "" {
		subject = fmt.Sprintf("seriesRef %s (metricRef %s)", seriesRef, ref)
		nameGuidance = "Pass a seriesRef from the target metric or omit seriesRef."
		svcGuidance = "Pass a seriesRef from the target service or omit seriesRef for cross-service rollups."
	}
	if wantName != "" && wantName != actualName {
		return fmt.Errorf("%s belongs to metric %q on %s (got name %q). %s", subject, displayName, svcDesc, wantName, nameGuidance)
	}
	if wantService != "" && strings.TrimSpace(wantService) != actualSvc {
		return fmt.Errorf("%s belongs to metric %q on %s (got serviceName %q). %s", subject, displayName, svcDesc, wantService, svcGuidance)
	}
	return nil
}

func formatCatalogAttrMap(attrs map[string]string) string {
	if len(attrs) == 0 {
		return ""
	}
	var keys []string
	for k := range attrs {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, k+"="+attrs[k])
	}
	return strings.Join(parts, ", ")
}

func formatDatapointsSeriesChoiceError(metricLabel string, series []mcpMetricCatalogEntry) string {
	const maxShown = 10
	shown := min(len(series), maxShown)
	var b strings.Builder
	if len(series) > maxShown {
		fmt.Fprintf(&b, "metric %q has %d series (showing first %d). Pass seriesRef to mode \"datapoints\":\n", metricLabel, len(series), shown)
	} else {
		fmt.Fprintf(&b, "metric %q has %d series. Pass seriesRef to mode \"datapoints\":\n", metricLabel, len(series))
	}
	for i := range shown {
		attrsText := formatCatalogAttrMap(series[i].Attrs)
		if attrsText == "" {
			attrsText = "(no attributes)"
		}
		fmt.Fprintf(&b, "- %s | %s\n", series[i].SeriesRef, attrsText)
	}
	return strings.TrimRight(b.String(), "\n")
}

func handleGetMetric(ctx context.Context, ds DataSource, rawArgs json.RawMessage, maxBytes int) *mcp.CallToolResult {
	req, err := parseMetricToolRequest(rawArgs)
	if err != nil {
		var missingErr missingMetricIdentifierError
		if errors.As(err, &missingErr) {
			return toolError(formatMissingMetricIdentifierError(ctx, ds))
		}
		return toolError(err.Error())
	}

	if fallbackReq, ok := req.(metricSearchFallbackRequest); ok {
		limit := defaultSearchLimit
		if fallbackReq.Limit != nil {
			limit = min(*fallbackReq.Limit, maxSearchLimit)
		}
		return runSearchMetrics(ctx, ds, searchMetricsQuery{
			ServiceName: fallbackReq.ServiceName,
			Window:      fallbackReq.Window,
			Limit:       limit,
			ArgsHint:    getMetricArgsHint,
			PrefixNote:  bareGetMetricFallbackNote,
		}, maxBytes)
	}

	ref := req.metricRefID()
	name := req.metricName()
	serviceName := req.metricService()
	seriesRef := req.metricSeriesRef()
	callerHadMetricRef := ref != ""

	var preloadedCatalog *mcpMetricCatalog
	var preloadedRaw json.RawMessage
	if seriesRef != "" {
		resolvedRef, sErr := resolveMetricIDFromSeriesRef(ctx, ds, seriesRef)
		if sErr != nil {
			return toolError(sErr.Error())
		}
		if ref != "" && ref != resolvedRef {
			return toolError(fmt.Sprintf("seriesRef %s belongs to metricRef %s, not %s.", seriesRef, resolvedRef, ref))
		}
		ref = resolvedRef
	}
	if ref != "" && (name != "" || serviceName != "") {
		cat, rawCat, cErr := fetchMCPMetricCatalog(ctx, ds, ref)
		if cErr != nil {
			return toolError(fmt.Sprintf("get_metric failed: %v", cErr))
		}
		if mErr := validateMetricRefDescriptor(cat, ref, seriesRef, callerHadMetricRef, name, serviceName); mErr != nil {
			return toolError(mErr.Error())
		}
		preloadedCatalog = &cat
		preloadedRaw = rawCat
	}

	const maxDescriptorMatches = 25
	var matches []mcpMetricDescriptorMatch
	var matchesTruncated bool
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
			"limit":     maxDescriptorMatches + 1,
		})
		if err != nil {
			return toolError(fmt.Sprintf("get_metric lookup failed: %v", err))
		}
		if err := json.Unmarshal(matchRaw, &matches); err != nil {
			return toolError(fmt.Sprintf("decode metric lookup: %v", err))
		}
		if len(matches) == 0 {
			return toolError(fmt.Sprintf("metric %q not found. Call search_metrics to list available metrics.", name))
		}
		if len(matches) > maxDescriptorMatches {
			matchesTruncated = true
			matches = matches[:maxDescriptorMatches]
		}
	}

	switch r := req.(type) {
	case metricMetadataRequest:
		if ref == "" {
			if len(matches) > 1 {
				return runMCPMultiDescriptorMetadataCatalog(ctx, ds, name, matches, matchesTruncated, r.HasTimeFilter, r.Limit, maxBytes)
			}
			ref = matches[0].MetricRef
		}
		var rawForRef json.RawMessage
		if preloadedCatalog != nil && preloadedCatalog.MetricRef == ref {
			rawForRef = preloadedRaw
		}
		return runMCPMetricMetadataCatalog(ctx, ds, ref, rawForRef, r.HasTimeFilter, r.Limit, maxBytes)

	case metricDatapointsRequest:
		win, err := resolveWindow(ctx, ds, r.Window, scopeMetrics, true, time.Now())
		if err != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", err, getMetricArgsHint))
		}
		if ref == "" {
			if len(matches) > 1 {
				return toolError(formatMultipleMetricMatchesError(name, matches, matchesTruncated))
			}
			ref = matches[0].MetricRef
		}
		targetSeries := r.SeriesRef
		if targetSeries == "" {
			var cat mcpMetricCatalog
			if preloadedCatalog != nil && preloadedCatalog.MetricRef == ref {
				cat = *preloadedCatalog
			} else {
				var cErr error
				cat, _, cErr = fetchMCPMetricCatalog(ctx, ds, ref)
				if cErr != nil {
					return toolError(fmt.Sprintf("get_metric datapoints failed: %v", cErr))
				}
			}
			metricLabel := firstNonEmpty(cat.Name, name, ref)
			if len(cat.Series) == 0 {
				return toolError(fmt.Sprintf("metric %q has no stored series.", metricLabel))
			}
			if len(cat.Series) > 1 {
				return toolError(formatDatapointsSeriesChoiceError(metricLabel, cat.Series))
			}
			targetSeries = cat.Series[0].SeriesRef
		}
		return runMCPMetricDatapoints(ctx, ds, ref, targetSeries, win, r.Limit, maxBytes)

	case metricSummaryRequest:
		win, err := resolveWindow(ctx, ds, r.Window, scopeMetrics, true, time.Now())
		if err != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", err, getMetricArgsHint))
		}
		buckets, err := resolveMetricBuckets(&win, r.Step, r.Buckets)
		if err != nil {
			return toolError(err.Error())
		}
		if ref == "" {
			distinctSvcs := make(map[string]bool, len(matches))
			for _, m := range matches {
				distinctSvcs[m.ServiceName] = true
			}
			hasServiceGroup := viewerquery.HasServiceGroupByKey(r.GroupBy)
			if r.ServiceName == "" && r.SeriesRef == "" && (len(distinctSvcs) > 1 || hasServiceGroup) {
				return runMCPCrossServiceMetric(ctx, ds, r.Name, matches, r.Where, r.GroupBy, win, buckets, r.Quantiles, r.Limit, maxBytes)
			}
			if len(matches) > 1 {
				return toolError(formatMultipleMetricMatchesError(r.Name, matches, matchesTruncated))
			}
			ref = matches[0].MetricRef
		}
		return runMCPMetricSummary(ctx, ds, ref, r.SeriesRef, preloadedCatalog, r.Where, r.GroupBy, win, buckets, r.Quantiles, r.Limit, maxBytes)

	default:
		return toolError("unsupported get_metric request type")
	}
}

func formatMultipleMetricMatchesError(name string, matches []mcpMetricDescriptorMatch, truncated bool) string {
	var b strings.Builder
	if truncated {
		fmt.Fprintf(&b, "Metric %q matched more than %d descriptors (showing first %d). Pass metricRef or serviceName.\n", name, len(matches), len(matches))
	} else {
		fmt.Fprintf(&b, "Metric %q matched %d descriptors. Pass metricRef or serviceName.\n", name, len(matches))
	}
	for _, m := range matches {
		fmt.Fprintf(&b, "- %s | %s | %s\n", m.MetricRef, m.ServiceName, m.MetricType)
	}
	b.WriteString("Tip: omit mode (default summary) with groupBy to compute across all matching services.")
	return b.String()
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
	ServiceName   string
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
	return formatCatalogAttrMap(extractMCPAttrs(raw))
}

func fetchMCPMetricCatalog(ctx context.Context, ds DataSource, metricRef string) (mcpMetricCatalog, json.RawMessage, error) {
	raw, err := ds.CallRPC(ctx, "getMetric", map[string]any{"metricRef": metricRef})
	if err != nil {
		return mcpMetricCatalog{}, nil, err
	}
	var doc struct {
		MetricRef   string `json:"metricRef"`
		Name        string `json:"name"`
		ServiceName string `json:"serviceName"`
		MetricType  string `json:"metricType"`
		Unit        string `json:"unit"`
		Resource    struct {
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
	if resAttrs != nil {
		if _, hasSvc := resAttrs["service"]; !hasSvc {
			if svc, ok := resAttrs["service.name"]; ok && strings.TrimSpace(svc) != "" {
				resAttrs["service"] = svc
			}
		}
	}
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
		MetricRef:     firstNonEmpty(doc.MetricRef, metricRef),
		Name:          doc.Name,
		ServiceName:   firstNonEmpty(doc.ServiceName, resAttrs["service.name"]),
		MetricType:    doc.MetricType,
		Unit:          doc.Unit,
		Series:        entries,
		ResourceAttrs: resAttrs,
		ScopeAttrs:    scopeAttrs,
		AvailableKeys: keys,
	}, raw, nil
}

func formatMetricMetadataTable(result queryResult, limit *int, multiService bool, maxBytes int) string {
	return formatMetricTable(result, maxBytes, func(shown int) string {
		if limit != nil && *limit >= maxDatapointsLimit {
			if multiService {
				return fmt.Sprintf("[%d rows shown (max limit %d). Filter by serviceName or use mode \"summary\" with groupBy.]\n", shown, maxDatapointsLimit)
			}
			return fmt.Sprintf("[%d rows shown (max limit %d). Use mode \"summary\" with groupBy to aggregate across series.]\n", shown, maxDatapointsLimit)
		}
		if multiService {
			return fmt.Sprintf("[%d rows shown. Pass a higher limit (up to %d) or filter by serviceName to see more.]\n", shown, maxDatapointsLimit)
		}
		return fmt.Sprintf("[%d rows shown. Pass a higher limit (up to %d) to see more.]\n", shown, maxDatapointsLimit)
	}, "Lower limit or use mode \"summary\" with groupBy.")
}

func formatMetricDatapointsTable(result queryResult, limit *int, maxBytes int) string {
	return formatMetricTable(result, maxBytes, func(shown int) string {
		if limit != nil && *limit >= maxDatapointsLimit {
			return fmt.Sprintf("[%d rows shown (max limit %d). Narrow the time window to see specific intervals.]\n", shown, maxDatapointsLimit)
		}
		return fmt.Sprintf("[%d rows shown. Pass a higher limit (up to %d) or narrow the time window to see more.]\n", shown, maxDatapointsLimit)
	}, "Narrow the time window or lower limit.")
}

func runMCPMetricMetadataCatalog(ctx context.Context, ds DataSource, metricRef string, preloadedRaw json.RawMessage, hasTimeFilter bool, limit *int, maxBytes int) *mcp.CallToolResult {
	raw := preloadedRaw
	if len(raw) == 0 {
		var err error
		_, raw, err = fetchMCPMetricCatalog(ctx, ds, metricRef)
		if err != nil {
			return toolError(fmt.Sprintf("get_metric metadata failed: %v", err))
		}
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
	truncated := false
	if limit != nil && len(rows) > *limit {
		rows = rows[:*limit]
		truncated = true
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s | ref %s\n", formatMetricHeaderLine(doc.Name, doc.MetricType, "", doc.Unit), doc.MetricRef)
	if hasTimeFilter {
		b.WriteString("Note: series metadata spans all stored time.\n")
	}
	b.WriteString("\nSERIES\n")
	b.WriteString(formatMetricMetadataTable(queryResult{Columns: cols, Rows: rows, Truncated: truncated}, limit, false, maxBytes))
	b.WriteString("\n\nTip: omit mode (default summary) and pass groupBy to compute reset-safe rates, increases, or quantiles.")
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

func runMCPMultiDescriptorMetadataCatalog(ctx context.Context, ds DataSource, name string, matches []mcpMetricDescriptorMatch, truncated, hasTimeFilter bool, limit *int, maxBytes int) *mcp.CallToolResult {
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
			return toolError(fmt.Sprintf("get_metric metadata failed for %s (%s): %v", m.ServiceName, m.MetricRef, err))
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
	totalSeries := len(rows)
	rowsTruncated := false
	if limit != nil && len(rows) > *limit {
		rows = rows[:*limit]
		rowsTruncated = true
	}
	groupExample := `["service"]`
	if len(keysSeen) > 0 {
		keys := make([]string, 0, len(keysSeen))
		for k := range keysSeen {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		groupExample = fmt.Sprintf(`["service", %q]`, keys[0])
	}
	var b strings.Builder
	if truncated {
		fmt.Fprintf(&b, "METRIC %s (%d+ descriptors, %d series shown)\n", name, len(matches), len(rows))
	} else if rowsTruncated {
		fmt.Fprintf(&b, "METRIC %s (%d descriptors, %d of %d series shown)\n", name, len(matches), len(rows), totalSeries)
	} else {
		fmt.Fprintf(&b, "METRIC %s (%d descriptors, %d series)\n", name, len(matches), len(rows))
	}
	if hasTimeFilter {
		b.WriteString("Note: series metadata spans all stored time.\n")
	}
	b.WriteString("\nSERIES\n")
	b.WriteString(formatMetricMetadataTable(queryResult{Columns: cols, Rows: rows, Truncated: rowsTruncated}, limit, true, maxBytes))
	fmt.Fprintf(&b, "\n\nTip: omit mode (default summary) and pass groupBy (e.g. %s) to compute reset-safe rates, increases, or quantiles across all services in one call.", groupExample)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

func runMCPMetricDatapoints(ctx context.Context, ds DataSource, metricRef, seriesRef string, win resolvedWindow, limit *int, maxBytes int) *mcp.CallToolResult {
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
		Name       string `json:"name"`
		MetricType string `json:"metricType"`
		Unit       string `json:"unit"`
		Metric     struct {
			Name       string `json:"name"`
			MetricType string `json:"metricType"`
			Unit       string `json:"unit"`
		} `json:"metric"`
		Datapoints []map[string]any `json:"datapoints"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return toolError(fmt.Sprintf("decode getMetricSeries result: %v", err))
	}
	mName := firstNonEmpty(doc.Name, doc.Metric.Name)
	mType := firstNonEmpty(doc.MetricType, doc.Metric.MetricType)
	mUnit := firstNonEmpty(doc.Unit, doc.Metric.Unit)
	isHist := viewerquery.IsHistogramMetricType(mType)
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
	fmt.Fprintf(&b, "%s | series %s\n\nDATAPOINTS\n", formatMetricHeaderLine(mName, mType, "", mUnit), seriesRef)
	b.WriteString(formatMetricDatapointsTable(queryResult{Columns: cols, Rows: rows, Truncated: truncated}, limit, maxBytes))
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
