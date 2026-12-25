package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

type searchEvalsRequest interface {
	isSearchEvalsRequest()
}

type evalRunsRequest struct {
	Window   timeWindowInput
	Datasets []string
	Query    any
	Sort     map[string]any
	Limit    int
}

func (evalRunsRequest) isSearchEvalsRequest() {}

type evalOverviewRequest struct {
	Window   timeWindowInput
	Datasets []string
	Query    any
	MinRuns  int
	Sort     map[string]any
	Limit    int
}

func (evalOverviewRequest) isSearchEvalsRequest() {}

type evalOverviewCaseRequest struct {
	Window   timeWindowInput
	Datasets []string
	Query    any
	CaseKey  string
	Limit    int
}

func (evalOverviewCaseRequest) isSearchEvalsRequest() {}

type evalErrorsRequest struct {
	RunIDs   []string
	Window   timeWindowInput
	Datasets []string
	Query    any
	Limit    int
}

func (evalErrorsRequest) isSearchEvalsRequest() {}

const searchEvalsArgsHint = `expected optional {"kind": "runs"|"overview"|"errors"|"tags", "datasets": ["..."], "query": "...", "runIds": ["..."], "caseKey": "...", "minRuns": 1, "sort": "field:asc|desc", "startTime": "...", "endTime": "...", "since": "1h", "anchor": "latest", "allTime": bool, "limit": 1..200}`

type evalTagsRequest struct {
	Datasets []string
	Limit    int
}

func (evalTagsRequest) isSearchEvalsRequest() {}

func parseSearchEvalsRequest(rawArgs json.RawMessage) (searchEvalsRequest, error) {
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
			return nil, fmt.Errorf("invalid search_evals arguments: %v. Hint: %s", err, searchEvalsArgsHint)
		}
	}

	kind := strings.ToLower(strings.TrimSpace(args.Kind))
	if kind == "" {
		kind = "runs"
	}
	switch kind {
	case "runs", "overview", "errors", "tags":
	default:
		return nil, fmt.Errorf("invalid kind %q: expected runs, overview, errors, or tags. Hint: %s", args.Kind, searchEvalsArgsHint)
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
		return nil, fmt.Errorf("limit must be between 1 and %d (got %d). Hint: %s", maxLimit, limit, searchEvalsArgsHint)
	}

	datasets, err := cleanEvalDatasets(args.Datasets)
	if err != nil {
		return nil, fmt.Errorf("%v. Hint: %s", err, searchEvalsArgsHint)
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
		return nil, fmt.Errorf("runIds is only valid with kind: \"errors\". Hint: %s", searchEvalsArgsHint)
	}
	if caseKey != "" && kind != "overview" {
		return nil, fmt.Errorf("caseKey is only valid with kind: \"overview\". Hint: %s", searchEvalsArgsHint)
	}
	if args.MinRuns != nil && kind != "overview" {
		return nil, fmt.Errorf("minRuns is only valid with kind: \"overview\". Hint: %s", searchEvalsArgsHint)
	}
	if args.MinRuns != nil && *args.MinRuns < 1 {
		return nil, fmt.Errorf("minRuns must be at least 1 (got %d). Hint: %s", *args.MinRuns, searchEvalsArgsHint)
	}
	if caseKey != "" && (args.MinRuns != nil || hasSort) {
		return nil, fmt.Errorf("caseKey cannot be combined with minRuns or sort. Hint: %s", searchEvalsArgsHint)
	}
	if hasSort && kind != "runs" && kind != "overview" {
		return nil, fmt.Errorf("sort is only valid with kind: \"runs\" or \"overview\". Hint: %s", searchEvalsArgsHint)
	}

	switch kind {
	case "tags":
		if hasQuery || hasSort || len(args.RunIDs) > 0 || caseKey != "" || args.MinRuns != nil || hasExplicitTime {
			return nil, fmt.Errorf("kind \"tags\" accepts only optional datasets (at most 1) and limit. Hint: %s", searchEvalsArgsHint)
		}
		if len(datasets) > 1 {
			return nil, fmt.Errorf("kind \"tags\" accepts at most 1 dataset. Hint: %s", searchEvalsArgsHint)
		}
		return evalTagsRequest{Datasets: datasets, Limit: limit}, nil

	case "errors":
		if len(args.RunIDs) > 0 {
			if len(datasets) > 0 || hasQuery || hasExplicitTime {
				return nil, fmt.Errorf("cannot combine runIds with datasets, query, or time fields. Hint: %s", searchEvalsArgsHint)
			}
			runIDs, normErr := normalizeUUIDList(args.RunIDs, "runIds", maxEvalErrorRunIDs, evalRunIDHint)
			if normErr != nil {
				return nil, fmt.Errorf("%v. Hint: %s", normErr, searchEvalsArgsHint)
			}
			return evalErrorsRequest{RunIDs: runIDs, Limit: limit}, nil
		}
		queryNode, qErr := parseEvalQueryInput(args.Query)
		if qErr != nil {
			return nil, fmt.Errorf("%v. Hint: %s", qErr, searchEvalsArgsHint)
		}
		return evalErrorsRequest{Window: args.timeWindowInput, Datasets: datasets, Query: queryNode, Limit: limit}, nil

	case "overview":
		queryNode, qErr := parseEvalQueryInput(args.Query)
		if qErr != nil {
			return nil, fmt.Errorf("%v. Hint: %s", qErr, searchEvalsArgsHint)
		}
		if caseKey != "" {
			return evalOverviewCaseRequest{Window: args.timeWindowInput, Datasets: datasets, Query: queryNode, CaseKey: caseKey, Limit: limit}, nil
		}
		sortSpec, sErr := parseEvalSortInput(args.Sort)
		if sErr != nil {
			return nil, fmt.Errorf("%v. Hint: %s", sErr, searchEvalsArgsHint)
		}
		minRuns := 1
		if args.MinRuns != nil {
			minRuns = *args.MinRuns
		}
		return evalOverviewRequest{Window: args.timeWindowInput, Datasets: datasets, Query: queryNode, MinRuns: minRuns, Sort: sortSpec, Limit: limit}, nil

	default: // "runs"
		queryNode, qErr := parseEvalQueryInput(args.Query)
		if qErr != nil {
			return nil, fmt.Errorf("%v. Hint: %s", qErr, searchEvalsArgsHint)
		}
		sortSpec, sErr := parseEvalSortInput(args.Sort)
		if sErr != nil {
			return nil, fmt.Errorf("%v. Hint: %s", sErr, searchEvalsArgsHint)
		}
		return evalRunsRequest{Window: args.timeWindowInput, Datasets: datasets, Query: queryNode, Sort: sortSpec, Limit: limit}, nil
	}
}

func handleSearchEvals(ctx context.Context, ds DataSource, rawArgs json.RawMessage, maxBytes int) *mcp.CallToolResult {
	req, err := parseSearchEvalsRequest(rawArgs)
	if err != nil {
		return toolError(err.Error())
	}
	switch r := req.(type) {
	case evalTagsRequest:
		return handleSearchEvalTags(ctx, ds, r.Datasets, r.Limit, maxBytes)
	case evalErrorsRequest:
		if len(r.RunIDs) > 0 {
			return handleSearchEvalErrors(ctx, ds, r.RunIDs, resolvedWindow{}, nil, nil, r.Limit, maxBytes)
		}
		win, wErr := resolveWindow(ctx, ds, r.Window, scopeEvals, true, time.Now())
		if wErr != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", wErr, searchEvalsArgsHint))
		}
		return handleSearchEvalErrors(ctx, ds, nil, win, r.Datasets, r.Query, r.Limit, maxBytes)
	case evalOverviewCaseRequest:
		win, wErr := resolveWindow(ctx, ds, r.Window, scopeEvals, true, time.Now())
		if wErr != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", wErr, searchEvalsArgsHint))
		}
		return handleSearchEvalOverviewCase(ctx, ds, win, r.Datasets, r.Query, r.CaseKey, r.Limit, maxBytes)
	case evalOverviewRequest:
		win, wErr := resolveWindow(ctx, ds, r.Window, scopeEvals, true, time.Now())
		if wErr != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", wErr, searchEvalsArgsHint))
		}
		return handleSearchEvalOverview(ctx, ds, win, r.Datasets, r.Query, r.MinRuns, r.Sort, r.Limit, maxBytes)
	case evalRunsRequest:
		win, wErr := resolveWindow(ctx, ds, r.Window, scopeEvals, true, time.Now())
		if wErr != nil {
			return toolError(fmt.Sprintf("%v. Hint: %s", wErr, searchEvalsArgsHint))
		}
		return handleSearchEvalRuns(ctx, ds, win, r.Datasets, r.Query, r.Sort, r.Limit, maxBytes)
	default:
		return toolError("unsupported search_evals request type")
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
	tableText, _ := formatSearchTableWithLimit(mapTableResult(fields, items, truncated), limit, maxSearchLimit, maxBytes)
	b.WriteString(tableText)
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

func handleSearchEvalTags(ctx context.Context, ds DataSource, datasets []string, limit, maxBytes int) *mcp.CallToolResult {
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
	total := len(tagsList)
	truncated := limit > 0 && total > limit
	if truncated {
		tagsList = tagsList[:limit]
	}
	fields := []string{"tag", "scopeKind", "count", "lastUsedAt"}
	header := fmt.Sprintf("LOCAL TAGS (%d)\n", total)
	if truncated {
		header = fmt.Sprintf("LOCAL TAGS (showing %d of %d)\n", len(tagsList), total)
	}
	tableText, _ := formatSearchTableWithLimit(mapTableResult(fields, tagsList, truncated), limit, maxSearchLimit, maxBytes)
	out := header + tableText
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: capMCPText(out, maxBytes)}}}
}

type getEvalRequest interface {
	isGetEvalRequest()
}

type evalGetRunsRequest struct {
	RunIDs []string
}

func (evalGetRunsRequest) isGetEvalRequest() {}

type evalGetCaseRequest struct {
	RunIDs []string
	CaseID string
}

func (evalGetCaseRequest) isGetEvalRequest() {}

type evalGetStepRequest struct {
	StepID string
	RunID  string
	Limit  int
}

func (evalGetStepRequest) isGetEvalRequest() {}

func parseGetEvalRequest(rawArgs json.RawMessage) (getEvalRequest, error) {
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
			return nil, fmt.Errorf("invalid get_eval arguments: %v. Hint: %s", err, argsHint)
		}
	}

	limit := defaultEvalErrorLimit
	if args.Limit != nil {
		limit = *args.Limit
	}
	if limit < 1 || limit > maxEvalErrorLimit {
		return nil, fmt.Errorf("limit must be between 1 and %d (got %d). Hint: %s", maxEvalErrorLimit, limit, argsHint)
	}

	caseID := strings.TrimSpace(args.CaseID)
	stepID := strings.TrimSpace(args.StepID)
	if caseID != "" && stepID != "" {
		return nil, fmt.Errorf("cannot combine caseId and stepId. Hint: %s", argsHint)
	}

	if stepID != "" {
		if len(args.RunIDs) > 1 {
			return nil, fmt.Errorf("stepId accepts at most 1 runId. Hint: %s", argsHint)
		}
		if len(args.RunIDs) == 1 && args.Limit != nil {
			return nil, fmt.Errorf("limit is only valid when looking up a stepId without runIds. Hint: %s", argsHint)
		}
		normStepID, err := normalizeUUIDID(stepID)
		if err != nil {
			return nil, fmt.Errorf("stepId: %v (expected 32-char hex or dashed UUID). Hint: %s", err, argsHint)
		}
		var normRunID string
		if len(args.RunIDs) == 1 {
			normRunID, err = normalizeUUIDID(args.RunIDs[0])
			if err != nil {
				return nil, fmt.Errorf("runIds[0]: %v (%s). Hint: %s", err, evalRunIDHint, argsHint)
			}
		}
		return evalGetStepRequest{StepID: normStepID, RunID: normRunID, Limit: limit}, nil
	}

	if args.Limit != nil {
		return nil, fmt.Errorf("limit is only valid when looking up a stepId without runIds. Hint: %s", argsHint)
	}

	if len(args.RunIDs) == 0 {
		return nil, fmt.Errorf("provide at least 1 runId (or pass stepId). Hint: %s", argsHint)
	}
	runIDs, err := normalizeUUIDList(args.RunIDs, "runIds", MaxEvalStepChartRunIDs, evalRunIDHint)
	if err != nil {
		return nil, fmt.Errorf("%v. Hint: %s", err, argsHint)
	}

	if caseID != "" {
		if len(caseID) > MaxEvalCaseIDLength {
			return nil, fmt.Errorf("caseId must be 1 to %d characters. Hint: %s", MaxEvalCaseIDLength, argsHint)
		}
		return evalGetCaseRequest{RunIDs: runIDs, CaseID: caseID}, nil
	}
	return evalGetRunsRequest{RunIDs: runIDs}, nil
}

func handleGetEval(ctx context.Context, ds DataSource, rawArgs json.RawMessage, maxBytes int) *mcp.CallToolResult {
	req, err := parseGetEvalRequest(rawArgs)
	if err != nil {
		return toolError(err.Error())
	}
	switch r := req.(type) {
	case evalGetStepRequest:
		params := map[string]any{"stepID": r.StepID}
		if r.RunID != "" {
			params["runID"] = r.RunID
		} else {
			params["limit"] = r.Limit
		}
		return handleGetEvalStep(ctx, ds, params, r.Limit, maxBytes)
	case evalGetCaseRequest:
		return handleGetEvalCase(ctx, ds, r.RunIDs, r.CaseID, maxBytes)
	case evalGetRunsRequest:
		return handleGetEvalRuns(ctx, ds, r.RunIDs, maxBytes)
	default:
		return toolError("unsupported get_eval request type")
	}
}

func handleGetEvalStep(ctx context.Context, ds DataSource, params map[string]any, limit, maxBytes int) *mcp.CallToolResult {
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
		tableText, _ := formatBoundedTable(mapTableResult(fields, res.Summaries, res.Truncated), limit, maxEvalErrorLimit, maxBytes, "Pass runIds to inspect a specific step.", "pass runIds to inspect a specific step.")
		out := fmt.Sprintf("STEP SUMMARIES (%d matches)\n", res.MatchCount) + tableText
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
	comparison := viewerquery.BuildEvalComparison(views)
	compareCols := make([]queryColumn, len(comparison.Columns))
	for i, c := range comparison.Columns {
		compareCols[i] = queryColumn{Name: c}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "COMPARED RUNS (%d)\n", len(comparison.RunMaps))
	b.WriteString(formatQueryTableWithLimit(mapTableResult(runFields, comparison.RunMaps, false), maxBytes))
	fmt.Fprintf(&b, "\n\nCASES COMPARISON (%d)\n", len(comparison.Rows))
	b.WriteString(formatQueryTableWithLimit(queryResult{Columns: compareCols, Rows: comparison.Rows}, maxBytes))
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
	node, err := viewerquery.ParseEvalQuery(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid query JSON: %w", err)
	}
	return node, nil
}

func parseEvalSortInput(raw string) (map[string]any, error) {
	spec, err := viewerquery.ParseEvalSort(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid sort %w", err)
	}
	return spec, nil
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
	return viewerquery.CompactEvalTaggedScalar(raw)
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
