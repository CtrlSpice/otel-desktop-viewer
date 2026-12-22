package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultDiscoverLimit       = 10
	compactDiscoverLimit       = 5
	compactDiscoverErrorTraces = 3
	compactDiscoverErrorLogs   = 5
	compactDiscoverEvalRuns    = 3
	maxDiscoverLimit           = 50
	minServiceFetchLimit       = 50
	maxRecentErrorTraces       = 5
	discoverBoundsSQL          = "select " +
		"(select min(start_time)::varchar from spans) as spans_min, " +
		"(select max(end_time)::varchar from spans) as spans_max, " +
		"(select min(coalesce(nullif(timestamp, 0), observed_timestamp))::varchar from logs) as logs_min, " +
		"(select max(coalesce(nullif(timestamp, 0), observed_timestamp))::varchar from logs) as logs_max, " +
		"(select min(timestamp)::varchar from metric_datapoints) as metrics_min, " +
		"(select max(timestamp)::varchar from metric_datapoints) as metrics_max"
	discoverNextLine     = "Next: use search_*/get_* tools for traces, logs, metrics, and evals, query_telemetry for custom SQL (see otel://guide), or draw_telemetry for visuals."
	discoverNextLineNoUI = "Next: use search_*/get_* tools for traces, logs, metrics, and evals, or query_telemetry for custom SQL (see otel://guide)."
)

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
	return viewerquery.SaturatingSubUint64(a, b)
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

type discoverToolRequest interface {
	isDiscoverToolRequest()
}

type discoverOverviewRequest struct {
	ServiceName     string
	Signals         map[string]bool
	SignalsFiltered bool
	ErrorsOnly      bool
	Limit           int
	LimitSet        bool
	Window          timeWindowInput
}

func (discoverOverviewRequest) isDiscoverToolRequest() {}

type discoverServicesRequest struct {
	ServiceName     string
	Signals         map[string]bool
	SignalsFiltered bool
	Limit           int
	Window          timeWindowInput
}

func (discoverServicesRequest) isDiscoverToolRequest() {}

type discoverConnectionsRequest struct {
	ServiceName string
	Limit       int
	Window      timeWindowInput
}

func (discoverConnectionsRequest) isDiscoverToolRequest() {}

type discoverAttributeKeysRequest struct {
	ServiceName string
	Signal      string
	OwnerType   string
	Limit       int
	Window      timeWindowInput
}

func (discoverAttributeKeysRequest) isDiscoverToolRequest() {}

type discoverAttributeValuesRequest struct {
	ServiceName  string
	Signal       string
	OwnerType    string
	AttributeKey string
	Limit        int
	Window       timeWindowInput
}

func (discoverAttributeValuesRequest) isDiscoverToolRequest() {}

func parseDiscoverToolRequest(rawArgs json.RawMessage) (discoverToolRequest, error) {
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
			return nil, fmt.Errorf("invalid discover_telemetry arguments: %v. Hint: %s", err, argsHint)
		}
	}

	kind := strings.TrimSpace(args.Kind)
	if kind == "" {
		kind = "overview"
	}
	switch kind {
	case "overview", "services", "connections", "attributeKeys", "attributeValues":
	default:
		return nil, fmt.Errorf("invalid kind %q: expected overview, services, connections, attributeKeys, or attributeValues. Hint: %s", kind, argsHint)
	}

	svcName := strings.TrimSpace(args.ServiceName)
	svcAlias := strings.TrimSpace(args.Service)
	if svcName != "" && svcAlias != "" && !strings.EqualFold(svcName, svcAlias) {
		return nil, fmt.Errorf("service and serviceName conflict. Pass only one service filter. Hint: %s", argsHint)
	}
	serviceName := svcName
	if serviceName == "" {
		serviceName = svcAlias
	}

	signalsEnabled, err := parseDiscoverSignals(args.Signals)
	if err != nil {
		return nil, fmt.Errorf("%v. Hint: %s", err, argsHint)
	}

	limit := defaultDiscoverLimit
	if args.Limit != nil {
		limit = *args.Limit
	}
	if limit < 1 || limit > maxDiscoverLimit {
		return nil, fmt.Errorf("limit must be between 1 and %d (got %d). Hint: %s", maxDiscoverLimit, limit, argsHint)
	}

	attrKey := strings.TrimSpace(args.AttributeKey)
	ownerType := strings.TrimSpace(args.OwnerType)
	if attrKey != "" && kind != "attributeValues" {
		return nil, fmt.Errorf(`attributeKey is only valid with kind "attributeValues" (got %q). Hint: %s`, kind, argsHint)
	}
	if ownerType != "" && kind != "attributeKeys" && kind != "attributeValues" {
		return nil, fmt.Errorf(`ownerType is only valid with kind "attributeKeys" or "attributeValues" (got %q). Hint: %s`, kind, argsHint)
	}
	if args.ErrorsOnly && kind != "overview" {
		return nil, fmt.Errorf(`errorsOnly is only valid with kind "overview" (got %q). Hint: %s`, kind, argsHint)
	}

	window := timeWindowInput{
		StartTime: args.StartTime,
		EndTime:   args.EndTime,
		Since:     args.Since,
		Anchor:    args.Anchor,
		AllTime:   args.AllTime,
	}

	switch kind {
	case "services":
		if len(args.Signals) > 0 && signalsEnabled["evals"] {
			return nil, fmt.Errorf("services cover traces, logs, and metrics only (not evals). Hint: %s", argsHint)
		}
		return discoverServicesRequest{
			ServiceName:     serviceName,
			Signals:         signalsEnabled,
			SignalsFiltered: len(args.Signals) > 0,
			Limit:           limit,
			Window:          window,
		}, nil
	case "connections":
		if len(args.Signals) > 0 {
			return nil, fmt.Errorf("connections are derived from trace spans only and do not accept signals. Hint: %s", argsHint)
		}
		return discoverConnectionsRequest{ServiceName: serviceName, Limit: limit, Window: window}, nil
	case "attributeKeys":
		sig, sigErr := resolveDiscoverAttrSignal(args.Signals)
		if sigErr != nil {
			return nil, fmt.Errorf("%v. Hint: %s", sigErr, argsHint)
		}
		return discoverAttributeKeysRequest{ServiceName: serviceName, Signal: sig, OwnerType: ownerType, Limit: limit, Window: window}, nil
	case "attributeValues":
		if attrKey == "" {
			return nil, fmt.Errorf("attributeKey is required when kind is attributeValues. Hint: %s", argsHint)
		}
		sig, sigErr := resolveDiscoverAttrSignal(args.Signals)
		if sigErr != nil {
			return nil, fmt.Errorf("%v. Hint: %s", sigErr, argsHint)
		}
		return discoverAttributeValuesRequest{ServiceName: serviceName, Signal: sig, OwnerType: ownerType, AttributeKey: attrKey, Limit: limit, Window: window}, nil
	default:
		return discoverOverviewRequest{
			ServiceName:     serviceName,
			Signals:         signalsEnabled,
			SignalsFiltered: len(args.Signals) > 0,
			ErrorsOnly:      args.ErrorsOnly,
			Limit:           limit,
			LimitSet:        args.Limit != nil,
			Window:          window,
		}, nil
	}
}

func handleDiscoverTelemetry(ctx context.Context, ds DataSource, rawArgs json.RawMessage, supportsUI bool) *mcp.CallToolResult {
	const argsHint = `expected optional {"kind": "overview"|"services"|"connections"|"attributeKeys"|"attributeValues", "serviceName": "...", "signals": ["traces","logs","metrics","evals"], "attributeKey": "...", "ownerType": "...", "startTime": "...", "endTime": "...", "since": "1h", "anchor": "latest", "allTime": bool, "limit": 1..50, "errorsOnly": bool}`
	req, err := parseDiscoverToolRequest(rawArgs)
	if err != nil {
		return toolError(err.Error())
	}

	var overview discoverOverviewRequest
	switch r := req.(type) {
	case discoverServicesRequest:
		win, wErr := resolveWindow(ctx, ds, r.Window, scopeAll, false, time.Now())
		if wErr != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", wErr, argsHint))
		}
		return handleDiscoverServices(ctx, ds, win, r.ServiceName, r.Signals, r.SignalsFiltered, r.Limit)
	case discoverConnectionsRequest:
		win, wErr := resolveWindow(ctx, ds, r.Window, scopeAll, false, time.Now())
		if wErr != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", wErr, argsHint))
		}
		return handleDiscoverConnections(ctx, ds, win, r.ServiceName, r.Limit)
	case discoverAttributeKeysRequest:
		win, wErr := resolveWindow(ctx, ds, r.Window, scopeAll, false, time.Now())
		if wErr != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", wErr, argsHint))
		}
		return handleDiscoverAttributeKeys(ctx, ds, win, r.ServiceName, r.Signal, r.OwnerType, r.Limit)
	case discoverAttributeValuesRequest:
		win, wErr := resolveWindow(ctx, ds, r.Window, scopeAll, false, time.Now())
		if wErr != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", wErr, argsHint))
		}
		return handleDiscoverAttributeValues(ctx, ds, win, r.ServiceName, r.Signal, r.OwnerType, r.AttributeKey, r.Limit)
	case discoverOverviewRequest:
		overview = r
	default:
		return toolError("unsupported discover_telemetry request type")
	}

	win, err := resolveWindow(ctx, ds, overview.Window, scopeAll, false, time.Now())
	if err != nil {
		return toolError(fmt.Sprintf("%v. Hint: %s", err, argsHint))
	}
	serviceName := overview.ServiceName
	signalsEnabled := overview.Signals
	signalsFiltered := overview.SignalsFiltered
	limit := overview.Limit
	args := struct {
		Limit      *int
		ErrorsOnly bool
	}{
		ErrorsOnly: overview.ErrorsOnly,
	}
	if overview.LimitSet {
		args.Limit = &limit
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
