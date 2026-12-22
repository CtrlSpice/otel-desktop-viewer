package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultEvalErrorLimit = 25
	maxEvalErrorLimit     = 100
	maxEvalDatasets       = 16
	maxEvalErrorRunIDs    = 64
)

var evalTimestampRunNameRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(?:__|[T ])\d{2}[-:]\d{2}[-:]\d{2}(?:\.\d+)?Z?$`)

func handleSearchEvals(ctx context.Context, ds DataSource, rawArgs json.RawMessage, maxBytes int) *mcp.CallToolResult {
	const argsHint = `expected optional {"kind": "runs"|"overview"|"errors"|"tags", "datasets": ["..."], "query": "...", "runIds": ["..."], "caseKey": "...", "minRuns": 1, "sort": "field:asc|desc", "startTime": "...", "endTime": "...", "since": "1h", "anchor": "latest", "allTime": bool, "limit": 1..200}`
	var args struct {
		Kind     string   `json:"kind"`
		Datasets []string `json:"datasets"`
		Query    string   `json:"query"`
		RunIDs   []string `json:"runIds"`
		CaseKey  string   `json:"caseKey"`
		MinRuns  *int     `json:"minRuns"`
		Sort     string   `json:"sort"`
		timeWindowInput
		Limit *int `json:"limit"`
	}
	trimmed := bytes.TrimSpace(rawArgs)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := decodeStrictJSON(trimmed, &args); err != nil {
			return toolError(fmt.Sprintf("invalid search_evals arguments: %v. Hint: %s", err, argsHint))
		}
	}

	kind := strings.ToLower(strings.TrimSpace(args.Kind))
	if kind == "" {
		kind = "runs"
	}
	switch kind {
	case "runs", "overview", "errors", "tags":
	default:
		return toolError(fmt.Sprintf("invalid kind %q: expected runs, overview, errors, or tags. Hint: %s", args.Kind, argsHint))
	}

	maxLimit := maxSearchLimit
	if kind == "errors" {
		maxLimit = maxEvalErrorLimit
	}
	limit := defaultSearchLimit
	if args.Limit != nil {
		limit = *args.Limit
	}
	if limit < 1 || limit > maxLimit {
		return toolError(fmt.Sprintf("limit must be between 1 and %d (got %d). Hint: %s", maxLimit, limit, argsHint))
	}

	datasets, err := cleanEvalDatasets(args.Datasets)
	if err != nil {
		return toolError(fmt.Sprintf("%v. Hint: %s", err, argsHint))
	}
	caseKey := strings.TrimSpace(args.CaseKey)
	hasQuery := strings.TrimSpace(args.Query) != ""
	hasSort := strings.TrimSpace(args.Sort) != ""
	hasExplicitTime := strings.TrimSpace(args.StartTime) != "" ||
		strings.TrimSpace(args.EndTime) != "" ||
		strings.TrimSpace(args.Since) != "" ||
		strings.TrimSpace(args.Anchor) != "" ||
		args.AllTime

	if len(args.RunIDs) > 0 && kind != "errors" {
		return toolError(fmt.Sprintf("runIds is only valid with kind: \"errors\". Hint: %s", argsHint))
	}
	if caseKey != "" && kind != "overview" {
		return toolError(fmt.Sprintf("caseKey is only valid with kind: \"overview\". Hint: %s", argsHint))
	}
	if args.MinRuns != nil && kind != "overview" {
		return toolError(fmt.Sprintf("minRuns is only valid with kind: \"overview\". Hint: %s", argsHint))
	}
	if args.MinRuns != nil && *args.MinRuns < 1 {
		return toolError(fmt.Sprintf("minRuns must be at least 1 (got %d). Hint: %s", *args.MinRuns, argsHint))
	}
	if caseKey != "" && (args.MinRuns != nil || hasSort) {
		return toolError(fmt.Sprintf("caseKey cannot be combined with minRuns or sort. Hint: %s", argsHint))
	}
	if hasSort && kind != "runs" && kind != "overview" {
		return toolError(fmt.Sprintf("sort is only valid with kind: \"runs\" or \"overview\". Hint: %s", argsHint))
	}

	switch kind {
	case "tags":
		if hasQuery || hasSort || len(args.RunIDs) > 0 || caseKey != "" || args.MinRuns != nil || hasExplicitTime {
			return toolError(fmt.Sprintf("kind \"tags\" accepts only optional datasets (at most 1) and limit. Hint: %s", argsHint))
		}
		if len(datasets) > 1 {
			return toolError(fmt.Sprintf("kind \"tags\" accepts at most 1 dataset. Hint: %s", argsHint))
		}
		return handleSearchEvalTags(ctx, ds, datasets, maxBytes)

	case "errors":
		if len(args.RunIDs) > 0 {
			if len(datasets) > 0 || hasQuery || hasExplicitTime {
				return toolError(fmt.Sprintf("cannot combine runIds with datasets, query, or time fields. Hint: %s", argsHint))
			}
			runIDs, normErr := normalizeUUIDList(args.RunIDs, "runIds", maxEvalErrorRunIDs, evalRunIDHint)
			if normErr != nil {
				return toolError(fmt.Sprintf("%v. Hint: %s", normErr, argsHint))
			}
			return handleSearchEvalErrors(ctx, ds, runIDs, resolvedWindow{}, nil, nil, limit, maxBytes)
		}
		queryNode, qErr := parseEvalQueryInput(args.Query)
		if qErr != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", qErr, argsHint))
		}
		win, wErr := resolveWindow(ctx, ds, args.timeWindowInput, scopeEvals, true, time.Now())
		if wErr != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", wErr, argsHint))
		}
		return handleSearchEvalErrors(ctx, ds, nil, win, datasets, queryNode, limit, maxBytes)

	case "overview":
		queryNode, qErr := parseEvalQueryInput(args.Query)
		if qErr != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", qErr, argsHint))
		}
		win, wErr := resolveWindow(ctx, ds, args.timeWindowInput, scopeEvals, true, time.Now())
		if wErr != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", wErr, argsHint))
		}
		if caseKey != "" {
			return handleSearchEvalOverviewCase(ctx, ds, win, datasets, queryNode, caseKey, limit, maxBytes)
		}
		sortSpec, sErr := parseEvalSortInput(args.Sort)
		if sErr != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", sErr, argsHint))
		}
		minRuns := 1
		if args.MinRuns != nil {
			minRuns = *args.MinRuns
		}
		return handleSearchEvalOverview(ctx, ds, win, datasets, queryNode, minRuns, sortSpec, limit, maxBytes)

	default: // "runs"
		queryNode, qErr := parseEvalQueryInput(args.Query)
		if qErr != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", qErr, argsHint))
		}
		sortSpec, sErr := parseEvalSortInput(args.Sort)
		if sErr != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", sErr, argsHint))
		}
		win, wErr := resolveWindow(ctx, ds, args.timeWindowInput, scopeEvals, true, time.Now())
		if wErr != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", wErr, argsHint))
		}
		return handleSearchEvalRuns(ctx, ds, win, datasets, queryNode, sortSpec, limit, maxBytes)
	}
}

func handleSearchEvalRuns(ctx context.Context, ds DataSource, win resolvedWindow, datasets []string, queryNode any, sortSpec map[string]any, limit, maxBytes int) *mcp.CallToolResult {
	params := map[string]any{
		"startTime": win.startParam(),
		"endTime":   win.endParam(),
		"query":     queryNode,
		"limit":     limit + 1,
	}
	if len(datasets) > 0 {
		params["datasets"] = datasets
	}
	if sortSpec != nil {
		params["sort"] = sortSpec
	}

	raw, err := ds.CallRPC(ctx, "searchEvalRunSummaries", params)
	if err != nil {
		return toolError(fmt.Sprintf("search_evals failed: %v", err))
	}
	var items []map[string]any
	if err := decodeExactJSON(raw, &items); err != nil {
		return toolError(fmt.Sprintf("decode search_evals result: %v", err))
	}
	truncated := len(items) > limit
	if truncated {
		items = items[:limit]
	}

	fields := []string{
		"id", "evaluation", "name", "model",
		"caseCount", "resultCount", "passedCount", "failedCount", "errorCount",
		"passRate", "passAt1", "passPowK", "passAtK", "repeatScope",
		"totalCost", "costCurrency", "duration",
	}
	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	b.WriteString(formatQueryTableWithLimit(mapTableResult(fields, items, truncated), maxBytes))
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

func handleSearchEvalOverview(ctx context.Context, ds DataSource, win resolvedWindow, datasets []string, queryNode any, minRuns int, sortSpec map[string]any, limit, maxBytes int) *mcp.CallToolResult {
	params := map[string]any{
		"startTime": win.startParam(),
		"endTime":   win.endParam(),
		"query":     queryNode,
		"minRuns":   minRuns,
		"caseLimit": limit,
	}
	if len(datasets) > 0 {
		params["datasets"] = datasets
	}
	if sortSpec != nil {
		params["caseSort"] = sortSpec
	}

	raw, err := ds.CallRPC(ctx, "getEvalDatasetOverview", params)
	if err != nil {
		return toolError(fmt.Sprintf("search_evals overview failed: %v", err))
	}
	var payload map[string]any
	if err := decodeExactJSON(raw, &payload); err != nil {
		return toolError(fmt.Sprintf("decode search_evals overview result: %v", err))
	}
	summaryObj, _ := payload["summary"].(map[string]any)
	casesList := sliceOfMaps(payload["cases"])

	summaryFields := []string{
		"runCount", "modelCount", "distinctCaseCount", "totalResultCount",
		"meanPassAt1", "meanPassPowK", "meanPassAtK",
		"medianRunCost", "costCurrency", "medianRunDuration",
		"partialRepeatRunCount", "ungradedResultCount", "errorResultCount",
	}
	caseFields := []string{
		"canonicalCaseKey", "caseName", "runCount", "evaluatedRunCount",
		"passedAllRuns", "passedAnyRuns", "failedAllRuns", "errorRuns",
		"passAt1", "passPowK", "passAtK", "meanScore",
		"meanCost", "costCurrency", "meanDuration", "meanToolCalls",
	}

	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	b.WriteString("DATASET SUMMARY\n")
	b.WriteString(formatQueryTableWithLimit(mapTableResult(summaryFields, []map[string]any{summaryObj}, false), maxBytes))
	fmt.Fprintf(&b, "\n\nHARDEST CASES (%d)\n", len(casesList))
	b.WriteString(formatQueryTableWithLimit(mapTableResult(caseFields, casesList, false), maxBytes))
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: capMCPText(b.String(), maxBytes)}}}
}

func handleSearchEvalOverviewCase(ctx context.Context, ds DataSource, win resolvedWindow, datasets []string, queryNode any, caseKey string, limit, maxBytes int) *mcp.CallToolResult {
	params := map[string]any{
		"startTime":        win.startParam(),
		"endTime":          win.endParam(),
		"query":            queryNode,
		"canonicalCaseKey": caseKey,
		"limit":            limit,
	}
	if len(datasets) > 0 {
		params["datasets"] = datasets
	}

	raw, err := ds.CallRPC(ctx, "getEvalDatasetCaseOutcomes", params)
	if err != nil {
		return toolError(fmt.Sprintf("search_evals overview case failed: %v", err))
	}
	var payload map[string]any
	if err := decodeExactJSON(raw, &payload); err != nil {
		return toolError(fmt.Sprintf("decode search_evals overview case result: %v", err))
	}
	outcomesList := sliceOfMaps(payload["outcomes"])

	caseFields := []string{"canonicalCaseKey", "sourceCaseID", "caseName", "inputPreview"}
	outcomeFields := []string{
		"runID", "runName", "model", "agent",
		"trialCount", "passedTrials", "failedTrials", "errorTrials", "ungradedTrials",
		"passedAll", "passedAny", "meanScore",
		"cost", "costCurrency", "duration", "toolCallCount", "firstErrorMessage",
	}

	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	b.WriteString("CASE\n")
	b.WriteString(formatQueryTableWithLimit(mapTableResult(caseFields, []map[string]any{payload}, false), maxBytes))
	if payload["metadata"] != nil {
		b.WriteString("\n\nMETADATA\n")
		b.WriteString(formatEvalTaggedBlock(payload["metadata"]))
	}
	fmt.Fprintf(&b, "\n\nOUTCOMES (%d)\n", len(outcomesList))
	b.WriteString(formatQueryTableWithLimit(mapTableResult(outcomeFields, outcomesList, false), maxBytes))
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: capMCPText(b.String(), maxBytes)}}}
}

func handleSearchEvalErrors(ctx context.Context, ds DataSource, runIDs []string, win resolvedWindow, datasets []string, queryNode any, limit, maxBytes int) *mcp.CallToolResult {
	params := map[string]any{"limit": limit}
	datasetMode := len(runIDs) == 0
	if len(runIDs) > 0 {
		params["runIDs"] = runIDs
	} else {
		params["startTime"] = win.startParam()
		params["endTime"] = win.endParam()
		params["query"] = queryNode
		if len(datasets) > 0 {
			params["datasets"] = datasets
		}
	}

	raw, err := ds.CallRPC(ctx, "getEvalStepErrorFacets", params)
	if err != nil {
		return toolError(fmt.Sprintf("search_evals errors failed: %v", err))
	}
	var payload map[string]any
	if err := decodeExactJSON(raw, &payload); err != nil {
		return toolError(fmt.Sprintf("decode search_evals errors result: %v", err))
	}
	toolFacets := sliceOfMaps(payload["toolFacets"])
	errorPatterns := sliceOfMaps(payload["errorPatterns"])
	matches := sliceOfMaps(payload["matches"])

	summaryFields := []string{"totalFailingSteps", "totalAffectedCases"}
	toolFields := []string{
		"kind", "name", "stepCount", "resultCount", "caseCount",
		"runCount", "tracedStepCount", "sampleTraceId", "sampleSpanId",
	}
	patternFields := []string{
		"patternKey", "displayPattern", "stepCount", "resultCount", "caseCount",
		"runCount", "tracedStepCount", "sampleMessage",
	}
	matchFields := []string{
		"runID", "caseID", "compareKey", "resultID", "stepKind", "stepName",
		"patternKey", "hitCount", "firstStepID", "firstStepOrder", "firstTraceId", "firstSpanId",
	}

	var b strings.Builder
	if datasetMode {
		if winLine := formatWindowLine(win); winLine != "" {
			b.WriteString(winLine)
			b.WriteByte('\n')
		}
	}
	b.WriteString("STEP ERROR SUMMARY\n")
	b.WriteString(formatQueryTableWithLimit(mapTableResult(summaryFields, []map[string]any{payload}, false), maxBytes))
	fmt.Fprintf(&b, "\n\nFAILING TOOLS (%d)\n", len(toolFacets))
	b.WriteString(formatQueryTableWithLimit(mapTableResult(toolFields, toolFacets, false), maxBytes))
	fmt.Fprintf(&b, "\n\nERROR PATTERNS (%d)\n", len(errorPatterns))
	b.WriteString(formatQueryTableWithLimit(mapTableResult(patternFields, errorPatterns, false), maxBytes))
	if len(runIDs) > 0 {
		fmt.Fprintf(&b, "\n\nMATCHES (%d)\n", len(matches))
		b.WriteString(formatQueryTableWithLimit(mapTableResult(matchFields, matches, false), maxBytes))
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: capMCPText(b.String(), maxBytes)}}}
}

func handleSearchEvalTags(ctx context.Context, ds DataSource, datasets []string, maxBytes int) *mcp.CallToolResult {
	params := map[string]any{}
	if len(datasets) == 1 {
		params["evaluation"] = datasets[0]
	}
	raw, err := ds.CallRPC(ctx, "listEvalTags", params)
	if err != nil {
		return toolError(fmt.Sprintf("search_evals tags failed: %v", err))
	}
	var payload map[string]any
	if err := decodeExactJSON(raw, &payload); err != nil {
		return toolError(fmt.Sprintf("decode search_evals tags result: %v", err))
	}
	tagsList := sliceOfMaps(payload["tags"])
	fields := []string{"tag", "scopeKind", "count", "lastUsedAt"}
	out := fmt.Sprintf("LOCAL TAGS (%d)\n", len(tagsList)) +
		formatQueryTableWithLimit(mapTableResult(fields, tagsList, false), maxBytes)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: capMCPText(out, maxBytes)}}}
}

func handleGetEval(ctx context.Context, ds DataSource, rawArgs json.RawMessage, maxBytes int) *mcp.CallToolResult {
	const argsHint = `expected {"runIds": ["<uuid>"]} (1 to inspect, 2+ to compare), {"runIds": ["<uuid>"], "caseId": "..."}, or {"stepId": "<uuid>", "runIds": ["<optional uuid>"], "limit": 1..100}`
	var args struct {
		RunIDs []string `json:"runIds"`
		CaseID string   `json:"caseId"`
		StepID string   `json:"stepId"`
		Limit  *int     `json:"limit"`
	}
	trimmed := bytes.TrimSpace(rawArgs)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := decodeStrictJSON(trimmed, &args); err != nil {
			return toolError(fmt.Sprintf("invalid get_eval arguments: %v. Hint: %s", err, argsHint))
		}
	}

	limit := defaultEvalErrorLimit
	if args.Limit != nil {
		limit = *args.Limit
	}
	if limit < 1 || limit > maxEvalErrorLimit {
		return toolError(fmt.Sprintf("limit must be between 1 and %d (got %d). Hint: %s", maxEvalErrorLimit, limit, argsHint))
	}

	caseID := strings.TrimSpace(args.CaseID)
	stepID := strings.TrimSpace(args.StepID)
	if caseID != "" && stepID != "" {
		return toolError(fmt.Sprintf("cannot combine caseId and stepId. Hint: %s", argsHint))
	}

	if stepID != "" {
		if len(args.RunIDs) > 1 {
			return toolError(fmt.Sprintf("stepId accepts at most 1 runId. Hint: %s", argsHint))
		}
		normStepID, err := normalizeUUIDID(stepID)
		if err != nil {
			return toolError(fmt.Sprintf("stepId: %v (expected 32-char hex or dashed UUID). Hint: %s", err, argsHint))
		}
		params := map[string]any{"stepID": normStepID}
		if len(args.RunIDs) == 1 {
			normRunID, rErr := normalizeUUIDID(args.RunIDs[0])
			if rErr != nil {
				return toolError(fmt.Sprintf("runIds[0]: %v (%s). Hint: %s", rErr, evalRunIDHint, argsHint))
			}
			params["runID"] = normRunID
		} else {
			params["limit"] = limit
		}
		return handleGetEvalStep(ctx, ds, params, maxBytes)
	}

	if len(args.RunIDs) == 0 {
		return toolError(fmt.Sprintf("provide at least 1 runId (or pass stepId). Hint: %s", argsHint))
	}
	runIDs, err := normalizeUUIDList(args.RunIDs, "runIds", MaxEvalStepChartRunIDs, evalRunIDHint)
	if err != nil {
		return toolError(fmt.Sprintf("%v. Hint: %s", err, argsHint))
	}

	if caseID != "" {
		if len(caseID) > MaxEvalCaseIDLength {
			return toolError(fmt.Sprintf("caseId must be 1 to %d characters. Hint: %s", MaxEvalCaseIDLength, argsHint))
		}
		return handleGetEvalCase(ctx, ds, runIDs, caseID, maxBytes)
	}
	return handleGetEvalRuns(ctx, ds, runIDs, maxBytes)
}

func handleGetEvalStep(ctx context.Context, ds DataSource, params map[string]any, maxBytes int) *mcp.CallToolResult {
	raw, err := ds.CallRPC(ctx, "getEvalStep", params)
	if err != nil {
		return toolError(fmt.Sprintf("get_eval step failed: %v", err))
	}
	var res struct {
		Status     string           `json:"status"`
		StepID     string           `json:"stepID"`
		RunID      *string          `json:"runID"`
		MatchCount int64            `json:"matchCount"`
		Summaries  []map[string]any `json:"summaries"`
		Truncated  bool             `json:"truncated"`
		Step       map[string]any   `json:"step"`
	}
	if err := decodeExactJSON(raw, &res); err != nil {
		return toolError(fmt.Sprintf("decode get_eval step result: %v", err))
	}
	switch res.Status {
	case "notFound":
		if res.RunID == nil {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf("Step %s was not found.", res.StepID)}}}
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf("Step %s was not found in run %s.", res.StepID, *res.RunID)}}}
	case "ambiguous":
		fields := []string{"runID", "runName", "model", "caseID", "resultID", "stepID", "ordinal", "kind", "name", "status", "duration"}
		out := fmt.Sprintf("STEP SUMMARIES (%d matches)\n", res.MatchCount) +
			formatQueryTableWithLimit(mapTableResult(fields, res.Summaries, res.Truncated), maxBytes)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: capMCPText(out, maxBytes)}}}
	case "found":
		identFields := []string{"id", "runID", "caseID", "resultID", "sourceStepID", "ordinal", "parentStepID", "kind", "name", "status", "hasError", "errorMessage", "traceId", "spanId"}
		metricFields := []string{"observedTimestamp", "startTime", "endTime", "duration", "inputTokens", "outputTokens", "cacheTokens", "reasoningTokens", "totalTokens", "cost", "costCurrency"}
		var b strings.Builder
		b.WriteString("STEP\n")
		b.WriteString(formatQueryTableWithLimit(mapTableResult(identFields, []map[string]any{res.Step}, false), maxBytes))
		b.WriteString("\n\nTIMING AND TOKENS\n")
		b.WriteString(formatQueryTableWithLimit(mapTableResult(metricFields, []map[string]any{res.Step}, false), maxBytes))
		b.WriteString("\n\nINPUT\n")
		b.WriteString(formatEvalTaggedBlock(res.Step["input"]))
		b.WriteString("\n\nOUTPUT\n")
		b.WriteString(formatEvalTaggedBlock(res.Step["output"]))
		b.WriteString("\n\nEXTRAS\n")
		b.WriteString(formatEvalTaggedBlock(res.Step["extras"]))
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: capMCPText(b.String(), maxBytes)}}}
	default:
		return toolError(fmt.Sprintf("unknown getEvalStep status %q", res.Status))
	}
}

func handleGetEvalCase(ctx context.Context, ds DataSource, runIDs []string, caseID string, maxBytes int) *mcp.CallToolResult {
	raw, err := ds.CallRPC(ctx, "getEvalCase", map[string]any{
		"runIDs": runIDs,
		"caseID": caseID,
	})
	if err != nil {
		return toolError(fmt.Sprintf("get_eval case failed: %v", err))
	}
	var payload map[string]any
	if err := decodeExactJSON(raw, &payload); err != nil {
		return toolError(fmt.Sprintf("decode get_eval case result: %v", err))
	}
	caseObj, _ := payload["case"].(map[string]any)
	runsList := sliceOfMaps(payload["runs"])
	resultsList := sliceOfMaps(payload["results"])
	gradesList := sliceOfMaps(payload["grades"])
	stepsList := sliceOfMaps(payload["steps"])

	caseFields := []string{"id", "sourceCaseID", "compareKey", "ordinal", "name", "localTags", "localNote"}
	runFields := []string{"runID", "evaluation", "name", "model", "caseFound", "hasError", "toolCallCount", "hasToolError", "duration"}
	resultFields := []string{"runID", "id", "repeatIndex", "status", "hasError", "errorMessage", "duration", "inputTokens", "outputTokens", "totalTokens", "cost", "costCurrency", "traceId", "spanId"}
	gradeFields := []string{"runID", "resultID", "name", "grader", "passed", "score", "explanation"}
	stepFields := []string{"runID", "resultID", "id", "ordinal", "parentStepID", "kind", "name", "status", "hasError", "duration", "totalTokens", "cost"}

	resultCols := append(append([]string(nil), resultFields...), "output")
	resultRows := make([][]any, 0, len(resultsList))
	for _, rm := range resultsList {
		row := mapRowValues(rm, resultFields)
		row = append(row, compactEvalTaggedScalar(rm["output"]))
		resultRows = append(resultRows, row)
	}
	resCols := make([]queryColumn, len(resultCols))
	for i, c := range resultCols {
		resCols[i] = queryColumn{Name: c}
	}

	var b strings.Builder
	b.WriteString("CASE\n")
	b.WriteString(formatQueryTableWithLimit(mapTableResult(caseFields, []map[string]any{caseObj}, false), maxBytes))
	b.WriteString("\n\nINPUT\n")
	b.WriteString(formatEvalTaggedBlock(caseObj["input"]))
	b.WriteString("\n\nTARGET\n")
	b.WriteString(formatEvalTaggedBlock(caseObj["target"]))
	b.WriteString("\n\nMETADATA\n")
	b.WriteString(formatEvalTaggedBlock(caseObj["metadata"]))
	fmt.Fprintf(&b, "\n\nRUNS (%d)\n", len(runsList))
	b.WriteString(formatQueryTableWithLimit(mapTableResult(runFields, runsList, false), maxBytes))
	fmt.Fprintf(&b, "\n\nRESULTS (%d)\n", len(resultsList))
	b.WriteString(formatQueryTableWithLimit(queryResult{Columns: resCols, Rows: resultRows}, maxBytes))
	fmt.Fprintf(&b, "\n\nGRADES (%d)\n", len(gradesList))
	b.WriteString(formatQueryTableWithLimit(mapTableResult(gradeFields, gradesList, false), maxBytes))
	fmt.Fprintf(&b, "\n\nSTEPS (%d)\n", len(stepsList))
	b.WriteString(formatQueryTableWithLimit(mapTableResult(stepFields, stepsList, false), maxBytes))
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: capMCPText(b.String(), maxBytes)}}}
}

func handleGetEvalRuns(ctx context.Context, ds DataSource, runIDs []string, maxBytes int) *mcp.CallToolResult {
	views := make([]map[string]any, 0, len(runIDs))
	for _, runID := range runIDs {
		raw, err := ds.CallRPC(ctx, "getEvalRunView", map[string]any{"runID": runID})
		if err != nil {
			return toolError(fmt.Sprintf("get_eval run %s failed: %v", runID, err))
		}
		var v map[string]any
		if err := decodeExactJSON(raw, &v); err != nil {
			return toolError(fmt.Sprintf("decode get_eval run %s result: %v", runID, err))
		}
		views = append(views, v)
	}

	if len(views) == 1 {
		v := views[0]
		runMap, _ := v["run"].(map[string]any)
		casesList := sliceOfMaps(v["cases"])
		resultsList := sliceOfMaps(v["results"])
		gradesList := sliceOfMaps(v["grades"])
		stepsList := sliceOfMaps(v["steps"])
		sumGradesList := sliceOfMaps(runMap["summaryGrades"])
		var compRows [][]any
		if compRuns, ok := v["comparableRunIDs"].([]any); ok {
			for _, id := range compRuns {
				compRows = append(compRows, []any{id})
			}
		}

		runFields := []string{"id", "evaluation", "name", "model", "agent", "source", "caseCount", "resultCount", "passedCount", "failedCount", "errorCount", "passRate", "passAt1", "passPowK", "passAtK", "repeatScope", "primaryMetricName", "primaryMetricMean", "totalTokens", "totalCost", "costCurrency", "duration", "taggedCaseCount", "localTags", "localNote"}
		sumGradeFields := []string{"name", "grader", "passed", "score"}
		caseFields := []string{"id", "sourceCaseID", "compareKey", "ordinal", "name", "hasError", "toolCallCount", "hasToolError", "localTags", "localNote", "inputPreview"}
		resultFields := []string{"id", "caseID", "repeatIndex", "status", "hasError", "errorMessage", "duration", "totalTokens", "cost", "costCurrency", "stepCount"}
		gradeFields := []string{"resultID", "caseID", "name", "passed", "score"}
		stepFields := []string{"id", "resultID", "ordinal", "parentStepID", "kind", "name", "status", "hasError", "duration", "totalTokens", "cost"}

		var b strings.Builder
		b.WriteString("RUN\n")
		b.WriteString(formatQueryTableWithLimit(mapTableResult(runFields, []map[string]any{runMap}, false), maxBytes))
		fmt.Fprintf(&b, "\n\nSUMMARY GRADES (%d)\n", len(sumGradesList))
		b.WriteString(formatQueryTableWithLimit(mapTableResult(sumGradeFields, sumGradesList, false), maxBytes))
		fmt.Fprintf(&b, "\n\nCOMPARABLE RUNS (%d)\n", len(compRows))
		b.WriteString(formatQueryTableWithLimit(queryResult{Columns: []queryColumn{{Name: "runID"}}, Rows: compRows}, maxBytes))
		fmt.Fprintf(&b, "\n\nCASES (%d)\n", len(casesList))
		b.WriteString(formatQueryTableWithLimit(mapTableResult(caseFields, casesList, false), maxBytes))
		fmt.Fprintf(&b, "\n\nRESULTS (%d)\n", len(resultsList))
		b.WriteString(formatQueryTableWithLimit(mapTableResult(resultFields, resultsList, false), maxBytes))
		fmt.Fprintf(&b, "\n\nGRADES (%d)\n", len(gradesList))
		b.WriteString(formatQueryTableWithLimit(mapTableResult(gradeFields, gradesList, false), maxBytes))
		if len(stepsList) > 0 {
			fmt.Fprintf(&b, "\n\nSTEPS (%d)\n", len(stepsList))
			b.WriteString(formatQueryTableWithLimit(mapTableResult(stepFields, stepsList, false), maxBytes))
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: capMCPText(b.String(), maxBytes)}}}
	}

	// Side-by-side comparison across 2 or more runs.
	runFields := []string{"id", "evaluation", "name", "model", "caseCount", "passedCount", "failedCount", "errorCount", "passRate", "passAt1", "passPowK", "passAtK", "repeatScope", "primaryMetricMean", "totalTokens", "totalCost", "duration"}
	runMaps := make([]map[string]any, 0, len(views))
	for _, v := range views {
		if runMap, ok := v["run"].(map[string]any); ok {
			runMaps = append(runMaps, runMap)
		} else {
			runMaps = append(runMaps, map[string]any{})
		}
	}
	displayNames := evalRunDisplayNames(runMaps)

	type compareCase struct {
		key          string
		id           string
		sourceCaseID any
		name         any
	}
	var orderedCases []compareCase
	seenCases := make(map[string]bool)
	runCaseStatus := make([]map[string]string, len(views))

	for i, v := range views {
		runCaseStatus[i] = make(map[string]string)
		resultsByCase := make(map[string][]map[string]any)
		for _, rm := range sliceOfMaps(v["results"]) {
			cid, _ := rm["caseID"].(string)
			resultsByCase[cid] = append(resultsByCase[cid], rm)
		}
		for _, cm := range sliceOfMaps(v["cases"]) {
			cid, _ := cm["id"].(string)
			key := evalCompareCaseKey(cm)
			if !seenCases[key] {
				seenCases[key] = true
				orderedCases = append(orderedCases, compareCase{
					key:          key,
					id:           cid,
					sourceCaseID: cm["sourceCaseID"],
					name:         cm["name"],
				})
			}
			runCaseStatus[i][key] = summarizeEvalRunCase(cm, resultsByCase[cid])
		}
	}

	compareCols := []queryColumn{{Name: "caseID"}, {Name: "sourceCaseID"}, {Name: "name"}}
	for i := range views {
		colName := strings.TrimSpace(displayNames[i])
		if colName == "" {
			colName = "run[" + strconv.Itoa(i) + "]"
		}
		compareCols = append(compareCols, queryColumn{Name: colName})
	}
	compareRows := make([][]any, 0, len(orderedCases))
	for _, cc := range orderedCases {
		row := []any{cc.id, cc.sourceCaseID, cc.name}
		for i := range views {
			if st, ok := runCaseStatus[i][cc.key]; ok {
				row = append(row, st)
			} else {
				row = append(row, "missing")
			}
		}
		compareRows = append(compareRows, row)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "COMPARED RUNS (%d)\n", len(runMaps))
	b.WriteString(formatQueryTableWithLimit(mapTableResult(runFields, runMaps, false), maxBytes))
	fmt.Fprintf(&b, "\n\nCASES COMPARISON (%d)\n", len(compareRows))
	b.WriteString(formatQueryTableWithLimit(queryResult{Columns: compareCols, Rows: compareRows}, maxBytes))
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: capMCPText(b.String(), maxBytes)}}}
}

func cleanEvalDatasets(raw []string) ([]string, error) {
	if len(raw) > maxEvalDatasets {
		return nil, fmt.Errorf("datasets accepts at most %d entries (got %d)", maxEvalDatasets, len(raw))
	}
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(raw))
	for i, d := range raw {
		trimmed := strings.TrimSpace(d)
		if trimmed == "" {
			return nil, fmt.Errorf("datasets[%d] cannot be empty", i)
		}
		out = append(out, trimmed)
	}
	return out, nil
}

func parseEvalQueryInput(raw string) (any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "{") {
		var node any
		if err := decodeExactJSON([]byte(trimmed), &node); err != nil {
			return nil, fmt.Errorf("invalid query JSON: %w", err)
		}
		return node, nil
	}
	return map[string]any{
		"type": "text",
		"query": map[string]any{
			"fieldOperator": "CONTAINS",
			"value":         trimmed,
		},
	}, nil
}

func parseEvalSortInput(raw string) (map[string]any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	field := trimmed
	direction := "desc"
	if idx := strings.LastIndexByte(trimmed, ':'); idx >= 0 {
		field = strings.TrimSpace(trimmed[:idx])
		direction = strings.ToLower(strings.TrimSpace(trimmed[idx+1:]))
	}
	if field == "" {
		return nil, fmt.Errorf("invalid sort %q: field name cannot be empty", raw)
	}
	if direction != "asc" && direction != "desc" {
		return nil, fmt.Errorf("invalid sort direction %q: expected asc or desc", direction)
	}
	return map[string]any{
		"field":     field,
		"direction": direction,
	}, nil
}

func evalRunDisplayName(runMap map[string]any) string {
	rawName, _ := runMap["name"].(string)
	trimmedName := strings.TrimSpace(rawName)
	model, _ := runMap["model"].(string)
	trimmedModel := strings.TrimSpace(model)
	if trimmedName != "" && evalTimestampRunNameRE.MatchString(trimmedName) && trimmedModel != "" {
		return trimmedModel
	}
	return rawName
}

func evalRunDisplayNames(runMaps []map[string]any) []string {
	baseNames := make([]string, len(runMaps))
	counts := make(map[string]int, len(runMaps))
	for i, runMap := range runMaps {
		name := evalRunDisplayName(runMap)
		baseNames[i] = name
		counts[name]++
	}
	out := make([]string, len(runMaps))
	for i, runMap := range runMaps {
		rawName, _ := runMap["name"].(string)
		display := baseNames[i]
		if counts[display] > 1 && display != rawName && rawName != "" {
			out[i] = display + " (" + rawName + ")"
		} else {
			out[i] = display
		}
	}
	return out
}

func evalCompareCaseKey(caseMap map[string]any) string {
	if sc, ok := caseMap["sourceCaseID"].(string); ok {
		if trimmed := strings.TrimSpace(sc); trimmed != "" {
			return trimmed
		}
	}
	cid, _ := caseMap["id"].(string)
	return cid
}

func summarizeEvalRunCase(caseMap map[string]any, results []map[string]any) string {
	if len(results) == 0 {
		return "no results"
	}
	parts := make([]string, 0, len(results))
	for _, r := range results {
		status := "ok"
		if hasErr, _ := r["hasError"].(bool); hasErr {
			status = "error"
		} else if s, ok := r["status"].(string); ok && s != "" {
			status = s
		}
		parts = append(parts, status)
	}
	if len(parts) == 1 {
		return parts[0]
	}
	if errFlag, _ := caseMap["hasError"].(bool); errFlag {
		return fmt.Sprintf("%s (%d runs, err)", parts[0], len(parts))
	}
	return fmt.Sprintf("%d results (%s)", len(parts), strings.Join(parts, ","))
}

func sliceOfMaps(raw any) []map[string]any {
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func mapRowValues(m map[string]any, fields []string) []any {
	row := make([]any, len(fields))
	for i, f := range fields {
		if m != nil {
			row[i] = m[f]
		}
	}
	return row
}

func mapTableResult(fields []string, items []map[string]any, truncated bool) queryResult {
	cols := make([]queryColumn, len(fields))
	for i, f := range fields {
		cols[i] = queryColumn{Name: f}
	}
	rows := make([][]any, 0, len(items))
	for _, m := range items {
		if m == nil {
			continue
		}
		rows = append(rows, mapRowValues(m, fields))
	}
	return queryResult{Columns: cols, Rows: rows, Truncated: truncated}
}

func compactEvalTaggedScalar(raw any) string {
	if raw == nil {
		return "null"
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return formatQueryValue(raw)
	}
	kind, _ := m["kind"].(string)
	if kind == "empty" || kind == "" {
		return "null"
	}
	return formatQueryValue(m["value"])
}

func formatEvalTaggedBlock(raw any) string {
	if raw == nil {
		return "(none)"
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return formatQueryValue(raw)
	}
	kind, _ := m["kind"].(string)
	if kind == "empty" || kind == "" {
		return "(none)"
	}
	encoded, err := json.Marshal(m["value"])
	if err != nil {
		return fmt.Sprintf("(%s) %s", kind, formatQueryValue(m["value"]))
	}
	return fmt.Sprintf("(%s) %s", kind, truncateUTF8Bytes(string(encoded), maxQueryCellBytes))
}

func decodeExactJSON(raw []byte, dst any) error {
	return viewerquery.DecodeExactJSON(raw, dst)
}

func capMCPText(text string, maxBytes int) string {
	if maxBytes <= 0 || len(text) <= maxBytes {
		return text
	}
	const notice = "\n\n... truncated (output exceeded response cap)"
	budget := maxBytes - len(notice)
	if budget < 0 {
		budget = 0
	}
	return truncateUTF8Bytes(text, budget) + notice
}
