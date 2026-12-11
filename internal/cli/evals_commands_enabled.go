//go:build evals

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

const cliEvalsBuilt = true

var evalRunSummaryFields = []string{
	"id",
	"evaluation",
	"name",
	"model",
	"source",
	"caseCount",
	"resultCount",
	"passedCount",
	"failedCount",
	"errorCount",
	"passRate",
	"passAt1",
	"passPowK",
	"passAtK",
	"repeatScope",
	"primaryMetricName",
	"primaryMetricMean",
	"totalCost",
	"costCurrency",
	"duration",
}

func writeEvalsRootHelpLines(writer io.Writer) {
	_, _ = io.WriteString(writer, "  evals       🧪 Search evaluation runs in a running viewer\n")
	_, _ = io.WriteString(writer, "  eval        🧪 Inspect, compare, or delete evaluation runs, cases, and steps\n")
}

func evalsCommands(client *http.Client, now func() time.Time) []*cobra.Command {
	return []*cobra.Command{
		newEvalsCommand(client, now),
		newEvalCommand(client),
	}
}

var rawTimestampRunNameRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(?:__|[T ])\d{2}[-:]\d{2}[-:]\d{2}(?:\.\d+)?Z?$`)

func evalRunDisplayName(runMap map[string]any) string {
	rawName, _ := runMap["name"].(string)
	trimmedName := strings.TrimSpace(rawName)
	model, _ := runMap["model"].(string)
	trimmedModel := strings.TrimSpace(model)
	if trimmedName != "" && rawTimestampRunNameRE.MatchString(trimmedName) && trimmedModel != "" {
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

func normalizeEvalUUID(raw, label string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) != 32 && len(trimmed) != 36 {
		return "", fmt.Errorf("invalid %s %q: expected 32-char hex or a dashed UUID", label, raw)
	}
	parsed, err := uuid.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid %s %q: expected 32-char hex or a dashed UUID", label, raw)
	}
	return parsed.String(), nil
}

func parseEvalQueryFlag(raw string) (any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "{") {
		var node any
		if err := decodeExactJSON([]byte(trimmed), &node); err != nil {
			return nil, fmt.Errorf("invalid --query JSON: %w", err)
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

func parseEvalSortFlag(raw string) (map[string]any, error) {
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
		return nil, fmt.Errorf("invalid --sort %q: field name cannot be empty", raw)
	}
	if direction != "asc" && direction != "desc" {
		return nil, fmt.Errorf("invalid --sort direction %q: expected asc or desc", direction)
	}
	return map[string]any{
		"field":     field,
		"direction": direction,
	}, nil
}

func newEvalsCommand(client *http.Client, now func() time.Time) *cobra.Command {
	var (
		endpoint   string
		since      time.Duration
		start      string
		end        string
		allTime    bool
		anchor     string
		queryFlag  string
		datasets   []string
		sortFlag   string
		limit      int64
		jsonOutput bool
	)

	cmd := &cobra.Command{
		Use:   "evals",
		Short: "🧪 Search evaluation runs in a running viewer",
		Long: "🧪 Search stored evaluation runs in the running viewer. " +
			"All times are returned unless --since, --start, or --end is provided. " +
			"Use --anchor latest with --since to look back from the latest stored timestamp. " +
			"--query accepts either a plain text search term or a JSON SearchQuery predicate.",
		Example: "  otel-desktop-viewer evals\n" +
			"  otel-desktop-viewer evals --dataset orca-bench --query sonnet --limit 10\n" +
			"  otel-desktop-viewer evals --sort passPowK:desc --json\n" +
			"  otel-desktop-viewer evals overview --dataset orca-bench\n" +
			"  otel-desktop-viewer evals errors --dataset orca-bench\n" +
			"  otel-desktop-viewer evals tags --dataset orca-bench\n" +
			"  otel-desktop-viewer evals tag add flaky --dataset orca-bench --case oom-task\n" +
			"  otel-desktop-viewer evals note \"Check grader timeout\" --run <run-id>",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true

			options := telemetrySearchOptions{
				Endpoint: endpoint,
				Since:    since,
				Start:    start,
				End:      end,
				AllTime:  allTime,
				Anchor:   anchor,
				Limit:    limit,
			}
			flags := telemetryWindowFlagsFromCommand(cmd, true)
			if _, err := validateTelemetryWindowOptions(options, flags); err != nil {
				return err
			}
			queryNode, err := parseEvalQueryFlag(queryFlag)
			if err != nil {
				return err
			}
			sortSpec, err := parseEvalSortFlag(sortFlag)
			if err != nil {
				return err
			}

			resolvedEndpoint := resolveCommandEndpoint(cmd, endpoint)
			window, err := resolveTelemetryWindowForCommand(cmd.Context(), client, resolvedEndpoint, options, flags, now(), latestScopeEvals)
			if err != nil {
				return err
			}

			params := map[string]any{
				"startTime": window.Query.StartTime,
				"endTime":   window.Query.EndTime,
				"query":     queryNode,
				"limit":     limit + 1,
			}
			if len(datasets) > 0 {
				params["datasets"] = datasets
			}
			if sortSpec != nil {
				params["sort"] = sortSpec
			}

			raw, err := requestViewerRPC(cmd.Context(), client, resolvedEndpoint, "searchEvalRunSummaries", params)
			if err != nil {
				return err
			}
			var summaries []json.RawMessage
			if err := json.Unmarshal(raw, &summaries); err != nil {
				return fmt.Errorf("decode viewer searchEvalRunSummaries result: %w", err)
			}
			truncated := int64(len(summaries)) > limit
			if truncated {
				summaries = summaries[:limit]
			}
			if summaries == nil {
				summaries = []json.RawMessage{}
			}
			rows, err := decodeTelemetryRows(summaries, evalRunSummaryFields)
			if err != nil {
				return fmt.Errorf("decode viewer searchEvalRunSummaries result: %w", err)
			}
			if err := writeTelemetrySearchResult(cmd.OutOrStdout(), telemetrySearchResult{
				Summaries: summaries,
				Rows:      rows,
				Truncated: truncated,
			}, evalRunSummaryFields, jsonOutput); err != nil {
				return err
			}
			maybeWriteEmptyWindowHint(cmd, client, resolvedEndpoint, options, window, len(summaries), latestScopeEvals, len(datasets) > 0 || strings.TrimSpace(queryFlag) != "")
			return nil
		},
	}

	cmd.Flags().StringVar(&endpoint, "endpoint", defaultViewerEndpoint, "Running viewer HTTP endpoint")
	cmd.Flags().DurationVar(&since, "since", 0, "Optional relative lookback window (for example 30m, 6h, or 24h)")
	cmd.Flags().StringVar(&start, "start", "", "Optional inclusive RFC3339 start time")
	cmd.Flags().StringVar(&end, "end", "", "Optional inclusive RFC3339 end time")
	cmd.Flags().BoolVar(&allTime, "all-time", false, "Include all stored time without window bounds")
	cmd.Flags().StringVar(&anchor, "anchor", telemetryDefaultAnchor, "Reference point for --since: now or latest")
	cmd.Flags().StringVar(&queryFlag, "query", "", "Filter text or JSON SearchQuery predicate")
	cmd.Flags().StringArrayVar(&datasets, "dataset", nil, "Exact dataset filter (repeatable)")
	cmd.Flags().StringVar(&sortFlag, "sort", "", "Optional sort as field or field:asc|desc (for example passPowK:desc)")
	cmd.Flags().Int64Var(&limit, "limit", telemetryDefaultLimit, "Maximum run summaries to return")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit matching run summaries as JSON instead of columns")
	cmd.AddCommand(newEvalsOverviewCommand(client, now))
	cmd.AddCommand(newEvalsErrorsCommand(client, now))
	cmd.AddCommand(newEvalsTagsCommand(client))
	cmd.AddCommand(newEvalsTagCommand(client))
	cmd.AddCommand(newEvalsNoteCommand(client))
	return cmd
}

func newEvalsOverviewCommand(client *http.Client, now func() time.Time) *cobra.Command {
	var (
		endpoint   string
		since      time.Duration
		start      string
		end        string
		allTime    bool
		anchor     string
		queryFlag  string
		datasets   []string
		minRuns    int64
		sortFlag   string
		caseSel    string
		limit      int64
		jsonOutput bool
	)

	cmd := &cobra.Command{
		Use:   "overview",
		Short: "🧪 Summarize evaluation runs and hardest cases across matching runs",
		Long: "🧪 Aggregate Pass@1, Pass^k, and Pass@k rollups and rank hardest cases across matching evaluation runs, " +
			"or inspect every run's outcome for one canonical case key via --case.",
		Example: "  otel-desktop-viewer evals overview\n" +
			"  otel-desktop-viewer evals overview --dataset orca-bench --min-runs 2 --sort passPowK:asc\n" +
			"  otel-desktop-viewer evals overview --dataset orca-bench --case oom-task --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true

			options := telemetrySearchOptions{
				Endpoint: endpoint,
				Since:    since,
				Start:    start,
				End:      end,
				AllTime:  allTime,
				Anchor:   anchor,
				Limit:    limit,
			}
			flags := telemetryWindowFlagsFromCommand(cmd, true)
			if _, err := validateTelemetryWindowOptions(options, flags); err != nil {
				return err
			}
			if minRuns < 1 {
				return errors.New("--min-runs must be greater than zero")
			}
			caseKey := strings.TrimSpace(caseSel)
			if caseKey != "" && (cmd.Flags().Changed("min-runs") || strings.TrimSpace(sortFlag) != "") {
				return errors.New("--case cannot be combined with --min-runs or --sort")
			}
			queryNode, err := parseEvalQueryFlag(queryFlag)
			if err != nil {
				return err
			}
			sortSpec, err := parseEvalSortFlag(sortFlag)
			if err != nil {
				return err
			}

			resolvedEndpoint := resolveCommandEndpoint(cmd, endpoint)
			window, err := resolveTelemetryWindowForCommand(cmd.Context(), client, resolvedEndpoint, options, flags, now(), latestScopeEvals)
			if err != nil {
				return err
			}

			hasFilter := len(datasets) > 0 || strings.TrimSpace(queryFlag) != ""
			if caseKey != "" {
				return runEvalsOverviewCaseCommand(cmd, client, resolvedEndpoint, window, datasets, queryNode, caseKey, limit, jsonOutput)
			}
			return runEvalsOverviewSummaryCommand(cmd, client, resolvedEndpoint, options, window, datasets, queryNode, minRuns, sortSpec, limit, hasFilter, jsonOutput)
		},
	}

	cmd.Flags().StringVar(&endpoint, "endpoint", defaultViewerEndpoint, "Running viewer HTTP endpoint")
	cmd.Flags().DurationVar(&since, "since", 0, "Optional relative lookback window (for example 30m, 6h, or 24h)")
	cmd.Flags().StringVar(&start, "start", "", "Optional inclusive RFC3339 start time")
	cmd.Flags().StringVar(&end, "end", "", "Optional inclusive RFC3339 end time")
	cmd.Flags().BoolVar(&allTime, "all-time", false, "Include all stored time without window bounds")
	cmd.Flags().StringVar(&anchor, "anchor", telemetryDefaultAnchor, "Reference point for --since: now or latest")
	cmd.Flags().StringVar(&queryFlag, "query", "", "Filter text or JSON SearchQuery predicate")
	cmd.Flags().StringArrayVar(&datasets, "dataset", nil, "Exact dataset filter (repeatable)")
	cmd.Flags().Int64Var(&minRuns, "min-runs", 1, "Minimum runs covering a case to include in hardest cases")
	cmd.Flags().StringVar(&sortFlag, "sort", "", "Optional hardest-cases sort as field or field:asc|desc (for example passPowK:asc)")
	cmd.Flags().StringVar(&caseSel, "case", "", "Inspect cross-run outcomes for one canonical case key")
	cmd.Flags().Int64Var(&limit, "limit", telemetryDefaultLimit, "Maximum hardest cases or outcomes to return")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit the JSON response instead of formatted sections")
	return cmd
}

func runEvalsOverviewSummaryCommand(
	cmd *cobra.Command,
	client *http.Client,
	endpoint string,
	options telemetrySearchOptions,
	window resolvedTelemetryWindow,
	datasets []string,
	queryNode any,
	minRuns int64,
	sortSpec map[string]any,
	limit int64,
	hasFilter bool,
	jsonOutput bool,
) error {
	params := map[string]any{
		"startTime": window.Query.StartTime,
		"endTime":   window.Query.EndTime,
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

	raw, err := requestViewerRPC(cmd.Context(), client, endpoint, "getEvalDatasetOverview", params)
	if err != nil {
		return err
	}

	var countProbe struct {
		Summary struct {
			RunCount int `json:"runCount"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(raw, &countProbe); err != nil {
		return fmt.Errorf("decode viewer getEvalDatasetOverview result: %w", err)
	}

	if jsonOutput {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\n", raw); err != nil {
			return err
		}
		maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, countProbe.Summary.RunCount, latestScopeEvals, hasFilter)
		return nil
	}

	var payload map[string]any
	if err := decodeExactJSON(raw, &payload); err != nil {
		return fmt.Errorf("decode viewer getEvalDatasetOverview result: %w", err)
	}
	summaryObj, _ := payload["summary"].(map[string]any)
	casesList, _ := payload["cases"].([]any)

	summaryFields := []string{
		"runCount", "modelCount", "distinctCaseCount", "totalResultCount",
		"meanPassAt1", "meanPassPowK", "meanPassAtK",
		"medianRunCost", "costCurrency", "medianRunDuration",
		"partialRepeatRunCount", "ungradedResultCount", "errorResultCount",
		"storedCostRunCount", "computedCostRunCount",
		"storedDurationRunCount", "computedDurationRunCount",
	}
	caseFields := []string{
		"canonicalCaseKey", "caseName", "runCount", "evaluatedRunCount",
		"passedAllRuns", "passedAnyRuns", "failedAllRuns", "errorRuns",
		"passAt1", "passPowK", "passAtK", "meanScore",
		"meanCost", "costCurrency", "meanDuration", "meanToolCalls",
	}

	out := "DATASET SUMMARY\n" + detailTable(summaryFields, [][]any{detailFieldValues(summaryObj, summaryFields)}) +
		fmt.Sprintf("\nHARDEST CASES (%d)\n", len(casesList)) + detailTable(caseFields, rowsFromMaps(casesList, caseFields))
	if _, err := io.WriteString(cmd.OutOrStdout(), out); err != nil {
		return err
	}
	maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, countProbe.Summary.RunCount, latestScopeEvals, hasFilter)
	return nil
}

func runEvalsOverviewCaseCommand(
	cmd *cobra.Command,
	client *http.Client,
	endpoint string,
	window resolvedTelemetryWindow,
	datasets []string,
	queryNode any,
	caseKey string,
	limit int64,
	jsonOutput bool,
) error {
	params := map[string]any{
		"startTime":        window.Query.StartTime,
		"endTime":          window.Query.EndTime,
		"query":            queryNode,
		"canonicalCaseKey": caseKey,
		"limit":            limit,
	}
	if len(datasets) > 0 {
		params["datasets"] = datasets
	}

	raw, err := requestViewerRPC(cmd.Context(), client, endpoint, "getEvalDatasetCaseOutcomes", params)
	if err != nil {
		return err
	}
	if jsonOutput {
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n", raw)
		return err
	}

	var payload map[string]any
	if err := decodeExactJSON(raw, &payload); err != nil {
		return fmt.Errorf("decode viewer getEvalDatasetCaseOutcomes result: %w", err)
	}
	outcomesList, _ := payload["outcomes"].([]any)

	caseFields := []string{"canonicalCaseKey", "sourceCaseID", "caseName", "inputPreview"}
	outcomeFields := []string{
		"runID", "runName", "model", "agent",
		"trialCount", "passedTrials", "failedTrials", "errorTrials", "ungradedTrials",
		"passedAll", "passedAny", "meanScore",
		"cost", "costCurrency", "duration", "toolCallCount", "firstErrorMessage",
	}

	out := "CASE\n" + detailTable(caseFields, [][]any{detailFieldValues(payload, caseFields)})
	if payload["metadata"] != nil {
		out += "\nMETADATA\n" + formatEvalTaggedValue(payload["metadata"])
	}
	out += fmt.Sprintf("\nOUTCOMES (%d)\n", len(outcomesList)) + detailTable(outcomeFields, rowsFromMaps(outcomesList, outcomeFields))
	_, err = io.WriteString(cmd.OutOrStdout(), out)
	return err
}

func newEvalsErrorsCommand(client *http.Client, now func() time.Time) *cobra.Command {
	const defaultLimit = int64(25)
	const maxLimit = int64(100)
	const maxRunIDs = 64

	var (
		endpoint   string
		since      time.Duration
		start      string
		end        string
		allTime    bool
		anchor     string
		queryFlag  string
		datasets   []string
		limit      int64
		jsonOutput bool
	)

	cmd := &cobra.Command{
		Use:   "errors [run-id...]",
		Short: "🧪 Aggregate failing tools and normalized error patterns",
		Long: "🧪 Aggregate failing tools and normalized error patterns over scalar step rows without reading payloads. " +
			"Pass 1 to 64 run IDs to include matching step hits, or pass --dataset, --query, and time flags to scope across runs.",
		Example: "  otel-desktop-viewer evals errors --dataset orca-bench\n" +
			"  otel-desktop-viewer evals errors --dataset orca-bench --since 24h --anchor latest\n" +
			"  otel-desktop-viewer evals errors 018f0000-0000-7000-8000-000000000001\n" +
			"  otel-desktop-viewer evals errors <run-id-1> <run-id-2> --limit 10 --json",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true

			if limit < 1 || limit > maxLimit {
				return fmt.Errorf("--limit must be between 1 and %d", maxLimit)
			}
			if len(args) > maxRunIDs {
				return fmt.Errorf("accepts at most %d run IDs", maxRunIDs)
			}

			resolvedEndpoint := resolveCommandEndpoint(cmd, endpoint)

			if len(args) > 0 {
				if len(datasets) > 0 ||
					strings.TrimSpace(queryFlag) != "" ||
					cmd.Flags().Changed("dataset") ||
					cmd.Flags().Changed("query") ||
					cmd.Flags().Changed("since") ||
					cmd.Flags().Changed("start") ||
					cmd.Flags().Changed("end") ||
					cmd.Flags().Changed("all-time") ||
					cmd.Flags().Changed("anchor") {
					return errors.New("cannot combine positional run IDs with --dataset, --query, or window flags")
				}
				runIDs := make([]string, len(args))
				for i, raw := range args {
					id, err := normalizeEvalUUID(raw, "run ID")
					if err != nil {
						return err
					}
					runIDs[i] = id
				}
				return runEvalsErrorsCommand(cmd, client, resolvedEndpoint, runIDs, telemetrySearchOptions{}, resolvedTelemetryWindow{}, nil, nil, limit, false, jsonOutput)
			}

			options := telemetrySearchOptions{
				Endpoint: endpoint,
				Since:    since,
				Start:    start,
				End:      end,
				AllTime:  allTime,
				Anchor:   anchor,
				Limit:    limit,
			}
			flags := telemetryWindowFlagsFromCommand(cmd, true)
			if _, err := validateTelemetryWindowOptions(options, flags); err != nil {
				return err
			}
			queryNode, err := parseEvalQueryFlag(queryFlag)
			if err != nil {
				return err
			}
			window, err := resolveTelemetryWindowForCommand(cmd.Context(), client, resolvedEndpoint, options, flags, now(), latestScopeEvals)
			if err != nil {
				return err
			}
			hasFilter := len(datasets) > 0 || strings.TrimSpace(queryFlag) != ""
			return runEvalsErrorsCommand(cmd, client, resolvedEndpoint, nil, options, window, datasets, queryNode, limit, hasFilter, jsonOutput)
		},
	}

	cmd.Flags().StringVar(&endpoint, "endpoint", defaultViewerEndpoint, "Running viewer HTTP endpoint")
	cmd.Flags().DurationVar(&since, "since", 0, "Optional relative lookback window (for example 30m, 6h, or 24h)")
	cmd.Flags().StringVar(&start, "start", "", "Optional inclusive RFC3339 start time")
	cmd.Flags().StringVar(&end, "end", "", "Optional inclusive RFC3339 end time")
	cmd.Flags().BoolVar(&allTime, "all-time", false, "Include all stored time without window bounds")
	cmd.Flags().StringVar(&anchor, "anchor", telemetryDefaultAnchor, "Reference point for --since: now or latest")
	cmd.Flags().StringVar(&queryFlag, "query", "", "Filter text or JSON SearchQuery predicate")
	cmd.Flags().StringArrayVar(&datasets, "dataset", nil, "Exact dataset filter (repeatable)")
	cmd.Flags().Int64Var(&limit, "limit", defaultLimit, "Maximum failing tools and error patterns to return (1 through 100)")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit the JSON response instead of formatted sections")
	return cmd
}

func runEvalsErrorsCommand(
	cmd *cobra.Command,
	client *http.Client,
	endpoint string,
	runIDs []string,
	options telemetrySearchOptions,
	window resolvedTelemetryWindow,
	datasets []string,
	queryNode any,
	limit int64,
	hasFilter bool,
	jsonOutput bool,
) error {
	params := map[string]any{
		"limit": limit,
	}
	datasetMode := len(runIDs) == 0
	if len(runIDs) > 0 {
		params["runIDs"] = runIDs
	} else {
		params["startTime"] = window.Query.StartTime
		params["endTime"] = window.Query.EndTime
		params["query"] = queryNode
		if len(datasets) > 0 {
			params["datasets"] = datasets
		}
	}

	raw, err := requestViewerRPC(cmd.Context(), client, endpoint, "getEvalStepErrorFacets", params)
	if err != nil {
		return err
	}

	var countProbe struct {
		TotalFailingSteps int `json:"totalFailingSteps"`
	}
	if err := json.Unmarshal(raw, &countProbe); err != nil {
		return fmt.Errorf("decode viewer getEvalStepErrorFacets result: %w", err)
	}

	if jsonOutput {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\n", raw); err != nil {
			return err
		}
		if datasetMode {
			maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, countProbe.TotalFailingSteps, latestScopeEvals, hasFilter)
		}
		return nil
	}

	var payload map[string]any
	if err := decodeExactJSON(raw, &payload); err != nil {
		return fmt.Errorf("decode viewer getEvalStepErrorFacets result: %w", err)
	}
	toolFacets, _ := payload["toolFacets"].([]any)
	errorPatterns, _ := payload["errorPatterns"].([]any)
	matches, _ := payload["matches"].([]any)

	summaryFields := []string{"totalFailingSteps", "totalAffectedCases"}
	toolFields := []string{
		"kind", "name", "stepCount", "resultCount", "caseCount",
		"runCount", "tracedStepCount", "sampleTraceID", "sampleSpanID",
	}
	patternFields := []string{
		"patternKey", "displayPattern", "stepCount", "resultCount", "caseCount",
		"runCount", "tracedStepCount", "sampleMessage",
	}
	matchFields := []string{
		"runID", "caseID", "compareKey", "resultID", "stepKind", "stepName",
		"patternKey", "hitCount", "firstStepID", "firstStepOrder", "firstTraceID", "firstSpanID",
	}

	out := "STEP ERROR SUMMARY\n" + detailTable(summaryFields, [][]any{detailFieldValues(payload, summaryFields)}) +
		fmt.Sprintf("\nFAILING TOOLS (%d)\n", len(toolFacets)) + detailTable(toolFields, rowsFromMaps(toolFacets, toolFields)) +
		fmt.Sprintf("\nERROR PATTERNS (%d)\n", len(errorPatterns)) + detailTable(patternFields, rowsFromMaps(errorPatterns, patternFields))
	if len(runIDs) > 0 {
		out += fmt.Sprintf("\nMATCHES (%d)\n", len(matches)) + detailTable(matchFields, rowsFromMaps(matches, matchFields))
	}
	if _, err := io.WriteString(cmd.OutOrStdout(), out); err != nil {
		return err
	}
	if datasetMode {
		maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, countProbe.TotalFailingSteps, latestScopeEvals, hasFilter)
	}
	return nil
}

func newEvalCommand(client *http.Client) *cobra.Command {
	var (
		endpoint   string
		caseSel    string
		stepSel    string
		limit      int64
		delFlag    bool
		allFlag    bool
		jsonOutput bool
	)

	cmd := &cobra.Command{
		Use:   "eval [run-id...]",
		Short: "🧪 Inspect, compare, or delete evaluation runs, cases, and steps",
		Long: "🧪 Inspect one evaluation run, compare two or more runs, drill into one case (--case) or step (--step), or delete stored runs (--delete). " +
			"A standalone ambiguous --step ID returns bounded summaries instead of guessing.",
		Example: "  otel-desktop-viewer eval 018f0000-0000-7000-8000-000000000001\n" +
			"  otel-desktop-viewer eval run-1 run-2\n" +
			"  otel-desktop-viewer eval run-1 run-2 --case task-42\n" +
			"  otel-desktop-viewer eval --step step-uuid\n" +
			"  otel-desktop-viewer eval --delete --all",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true

			if limit < 1 {
				return errors.New("--limit must be greater than zero")
			}
			if limit == math.MaxInt64 {
				return errors.New("--limit is too large")
			}
			if allFlag && !delFlag {
				return errors.New("--all requires --delete")
			}
			if delFlag && (caseSel != "" || stepSel != "") {
				return errors.New("--delete cannot be combined with --case or --step")
			}
			if caseSel != "" && stepSel != "" {
				return errors.New("--case cannot be combined with --step")
			}

			resolvedEndpoint := resolveCommandEndpoint(cmd, endpoint)

			if delFlag {
				return runEvalDeleteCommand(cmd, client, resolvedEndpoint, args, allFlag, jsonOutput)
			}
			if stepSel != "" {
				if len(args) > 1 {
					return errors.New("--step accepts at most one run ID")
				}
				return runEvalStepCommand(cmd, client, resolvedEndpoint, stepSel, args, limit, jsonOutput)
			}
			if len(args) == 0 {
				return errors.New("accepts at least 1 run ID (or pass --step or --delete --all)")
			}

			runIDs := make([]string, len(args))
			for i, raw := range args {
				id, err := normalizeEvalUUID(raw, "run ID")
				if err != nil {
					return err
				}
				runIDs[i] = id
			}

			if caseSel != "" {
				return runEvalCaseCommand(cmd, client, resolvedEndpoint, runIDs, caseSel, jsonOutput)
			}
			return runEvalViewCommand(cmd, client, resolvedEndpoint, runIDs, jsonOutput)
		},
	}

	cmd.Flags().StringVar(&endpoint, "endpoint", defaultViewerEndpoint, "Running viewer HTTP endpoint")
	cmd.Flags().StringVar(&caseSel, "case", "", "Inspect one case (UUID, sourceCaseID, or name) across the specified run(s)")
	cmd.Flags().StringVar(&stepSel, "step", "", "Inspect one step by UUID (optionally scoped to one run ID)")
	cmd.Flags().Int64Var(&limit, "limit", telemetryDefaultLimit, "Maximum summaries to return when --step is ambiguous")
	cmd.Flags().BoolVar(&delFlag, "delete", false, "Delete the specified evaluation run(s) or combine with --all to clear all evals")
	cmd.Flags().BoolVar(&allFlag, "all", false, "With --delete, clear all stored evaluation runs")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit the JSON response instead of formatted sections")
	return cmd
}

func runEvalDeleteCommand(cmd *cobra.Command, client *http.Client, endpoint string, args []string, clearAll, jsonOutput bool) error {
	if clearAll {
		if len(args) != 0 {
			return errors.New("cannot pass run IDs together with --delete --all")
		}
		raw, err := requestViewerRPC(cmd.Context(), client, endpoint, "clearEvals", map[string]any{})
		if err != nil {
			return err
		}
		if jsonOutput {
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n", raw)
			return err
		}
		var message string
		if json.Unmarshal(raw, &message) == nil && message != "" {
			_, err = fmt.Fprintln(cmd.OutOrStdout(), message)
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), "Evals cleared successfully")
		return err
	}

	if len(args) == 0 {
		return errors.New("--delete requires at least one run ID or --all")
	}
	type deleteOutcome struct {
		RunID   string `json:"runID"`
		Deleted bool   `json:"deleted"`
	}
	outcomes := make([]deleteOutcome, 0, len(args))
	for _, arg := range args {
		runID, err := normalizeEvalUUID(arg, "run ID")
		if err != nil {
			return err
		}
		raw, err := requestViewerRPC(cmd.Context(), client, endpoint, "deleteEvalRun", map[string]any{"runID": runID})
		if err != nil {
			return err
		}
		var reply struct {
			Deleted bool `json:"deleted"`
		}
		if err := json.Unmarshal(raw, &reply); err != nil {
			return fmt.Errorf("decode viewer deleteEvalRun result: %w", err)
		}
		outcomes = append(outcomes, deleteOutcome{RunID: runID, Deleted: reply.Deleted})
	}
	if jsonOutput {
		encoded, err := json.Marshal(outcomes)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n", encoded)
		return err
	}
	for _, out := range outcomes {
		if out.Deleted {
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Deleted evaluation run %s\n", out.RunID); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Evaluation run %s was not found\n", out.RunID); err != nil {
				return err
			}
		}
	}
	return nil
}

func runEvalStepCommand(cmd *cobra.Command, client *http.Client, endpoint, stepRaw string, args []string, limit int64, jsonOutput bool) error {
	stepID, err := normalizeEvalUUID(stepRaw, "step ID")
	if err != nil {
		return err
	}
	params := map[string]any{"stepID": stepID}
	if len(args) == 1 {
		runID, runErr := normalizeEvalUUID(args[0], "run ID")
		if runErr != nil {
			return runErr
		}
		params["runID"] = runID
	} else {
		params["limit"] = limit
	}
	raw, err := requestViewerRPC(cmd.Context(), client, endpoint, "getEvalStep", params)
	if err != nil {
		return err
	}
	if jsonOutput {
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n", raw)
		return err
	}
	var res struct {
		Status     string          `json:"status"`
		StepID     string          `json:"stepID"`
		RunID      *string         `json:"runID"`
		MatchCount int64           `json:"matchCount"`
		Summaries  json.RawMessage `json:"summaries"`
		Truncated  bool            `json:"truncated"`
		Step       json.RawMessage `json:"step"`
	}
	if err := decodeExactJSON(raw, &res); err != nil {
		return fmt.Errorf("decode viewer getEvalStep result: %w", err)
	}
	switch res.Status {
	case "notFound":
		if res.RunID == nil {
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Step %s was not found.\n", res.StepID)
			return err
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "Step %s was not found in run %s.\n", res.StepID, *res.RunID)
		return err
	case "ambiguous":
		var summaries []json.RawMessage
		if uErr := json.Unmarshal(res.Summaries, &summaries); uErr != nil {
			return fmt.Errorf("decode step summaries: %w", uErr)
		}
		summaryFields := []string{"runID", "runName", "model", "caseID", "resultID", "stepID", "ordinal", "kind", "name", "status", "duration"}
		rows, rErr := decodeTelemetryRows(summaries, summaryFields)
		if rErr != nil {
			return fmt.Errorf("decode step summaries: %w", rErr)
		}
		table := formatQueryColumns(queryResult{Columns: traceColumns(summaryFields...), Rows: rows, Truncated: res.Truncated})
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "STEP SUMMARIES (%d matches)\n%s", res.MatchCount, table)
		return err
	case "found":
		var step map[string]any
		if uErr := decodeExactJSON(res.Step, &step); uErr != nil {
			return fmt.Errorf("decode eval step detail: %w", uErr)
		}
		identFields := []string{"id", "runID", "caseID", "resultID", "sourceStepID", "ordinal", "parentStepID", "kind", "name", "status", "hasError", "errorMessage", "traceID", "spanID"}
		metricFields := []string{"observedTimestamp", "startTime", "endTime", "duration", "inputTokens", "outputTokens", "cacheTokens", "reasoningTokens", "totalTokens", "cost", "costCurrency"}
		out := "STEP\n" + detailTable(identFields, [][]any{detailFieldValues(step, identFields)}) +
			"\nTIMING AND TOKENS\n" + detailTable(metricFields, [][]any{detailFieldValues(step, metricFields)}) +
			"\nINPUT\n" + formatEvalTaggedValue(step["input"]) +
			"\nOUTPUT\n" + formatEvalTaggedValue(step["output"]) +
			"\nEXTRAS\n" + formatEvalTaggedValue(step["extras"])
		_, err = io.WriteString(cmd.OutOrStdout(), out)
		return err
	default:
		return fmt.Errorf("unknown getEvalStep status %q", res.Status)
	}
}

func runEvalCaseCommand(cmd *cobra.Command, client *http.Client, endpoint string, runIDs []string, caseSel string, jsonOutput bool) error {
	raw, err := requestViewerRPC(cmd.Context(), client, endpoint, "getEvalCase", map[string]any{
		"runIDs": runIDs,
		"caseID": caseSel,
	})
	if err != nil {
		return err
	}
	if jsonOutput {
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n", raw)
		return err
	}
	var payload map[string]any
	if err := decodeExactJSON(raw, &payload); err != nil {
		return fmt.Errorf("decode viewer getEvalCase result: %w", err)
	}
	caseObj, _ := payload["case"].(map[string]any)
	runsList, _ := payload["runs"].([]any)
	resultsList, _ := payload["results"].([]any)
	gradesList, _ := payload["grades"].([]any)
	stepsList, _ := payload["steps"].([]any)

	caseFields := []string{"id", "sourceCaseID", "compareKey", "ordinal", "name", "localTags", "localNote"}
	runFields := []string{"runID", "evaluation", "name", "model", "caseFound", "hasError", "toolCallCount", "hasToolError", "duration"}
	resultFields := []string{"runID", "id", "repeatIndex", "status", "hasError", "errorMessage", "duration", "inputTokens", "outputTokens", "totalTokens", "cost", "costCurrency", "traceID", "spanID"}
	gradeFields := []string{"runID", "resultID", "name", "grader", "passed", "score", "explanation"}
	stepFields := []string{"runID", "resultID", "id", "ordinal", "parentStepID", "kind", "name", "status", "hasError", "duration", "totalTokens", "cost"}

	out := "CASE\n" + detailTable(caseFields, [][]any{detailFieldValues(caseObj, caseFields)}) +
		"\nINPUT\n" + formatEvalTaggedValue(caseObj["input"]) +
		"\nTARGET\n" + formatEvalTaggedValue(caseObj["target"]) +
		"\nMETADATA\n" + formatEvalTaggedValue(caseObj["metadata"]) +
		fmt.Sprintf("\nRUNS (%d)\n", len(runsList)) + detailTable(runFields, rowsFromMaps(runsList, runFields)) +
		fmt.Sprintf("\nRESULTS (%d)\n", len(resultsList)) + formatCaseResultsWithOutput(resultsList, resultFields) +
		fmt.Sprintf("\nGRADES (%d)\n", len(gradesList)) + detailTable(gradeFields, rowsFromMaps(gradesList, gradeFields)) +
		fmt.Sprintf("\nSTEPS (%d)\n", len(stepsList)) + detailTable(stepFields, rowsFromMaps(stepsList, stepFields))
	_, err = io.WriteString(cmd.OutOrStdout(), out)
	return err
}

func formatCaseResultsWithOutput(results []any, fields []string) string {
	cols := append(append([]string(nil), fields...), "output")
	rows := make([][]any, 0, len(results))
	for _, entry := range results {
		item, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		row := detailFieldValues(item, fields)
		row = append(row, compactEvalTaggedScalar(item["output"]))
		rows = append(rows, row)
	}
	return detailTable(cols, rows)
}

func runEvalViewCommand(cmd *cobra.Command, client *http.Client, endpoint string, runIDs []string, jsonOutput bool) error {
	rawViews := make([]json.RawMessage, 0, len(runIDs))
	for _, runID := range runIDs {
		raw, err := requestViewerRPC(cmd.Context(), client, endpoint, "getEvalRunView", map[string]any{"runID": runID})
		if err != nil {
			return err
		}
		rawViews = append(rawViews, raw)
	}
	if jsonOutput {
		if len(rawViews) == 1 {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\n", rawViews[0])
			return err
		}
		if _, err := io.WriteString(cmd.OutOrStdout(), "["); err != nil {
			return err
		}
		for i, raw := range rawViews {
			if i > 0 {
				if _, err := io.WriteString(cmd.OutOrStdout(), ","); err != nil {
					return err
				}
			}
			if _, err := cmd.OutOrStdout().Write(raw); err != nil {
				return err
			}
		}
		_, err := io.WriteString(cmd.OutOrStdout(), "]\n")
		return err
	}

	views := make([]map[string]any, len(rawViews))
	for i, raw := range rawViews {
		if err := decodeExactJSON(raw, &views[i]); err != nil {
			return fmt.Errorf("decode viewer getEvalRunView result: %w", err)
		}
	}

	if len(views) == 1 {
		v := views[0]
		runMap, _ := v["run"].(map[string]any)
		casesList, _ := v["cases"].([]any)
		resultsList, _ := v["results"].([]any)
		gradesList, _ := v["grades"].([]any)
		stepsList, _ := v["steps"].([]any)
		sumGradesList, _ := runMap["summaryGrades"].([]any)
		compRuns, _ := v["comparableRunIDs"].([]any)

		runFields := []string{"id", "evaluation", "name", "model", "agent", "source", "caseCount", "resultCount", "passedCount", "failedCount", "errorCount", "passRate", "passAt1", "passPowK", "passAtK", "repeatScope", "primaryMetricName", "primaryMetricMean", "totalTokens", "totalCost", "costCurrency", "duration", "taggedCaseCount", "localTags", "localNote"}
		sumGradeFields := []string{"name", "grader", "passed", "score"}
		caseFields := []string{"id", "sourceCaseID", "compareKey", "ordinal", "name", "hasError", "toolCallCount", "hasToolError", "localTags", "localNote", "inputPreview"}
		resultFields := []string{"id", "caseID", "repeatIndex", "status", "hasError", "errorMessage", "duration", "totalTokens", "cost", "costCurrency", "stepCount"}
		gradeFields := []string{"resultID", "caseID", "name", "passed", "score"}
		stepFields := []string{"id", "resultID", "ordinal", "parentStepID", "kind", "name", "status", "hasError", "duration", "totalTokens", "cost"}

		compRows := make([][]any, 0, len(compRuns))
		for _, id := range compRuns {
			compRows = append(compRows, []any{id})
		}

		out := "RUN\n" + detailTable(runFields, [][]any{detailFieldValues(runMap, runFields)}) +
			fmt.Sprintf("\nSUMMARY GRADES (%d)\n", len(sumGradesList)) + detailTable(sumGradeFields, rowsFromMaps(sumGradesList, sumGradeFields)) +
			fmt.Sprintf("\nCOMPARABLE RUNS (%d)\n", len(compRows)) + detailTable([]string{"runID"}, compRows) +
			fmt.Sprintf("\nCASES (%d)\n", len(casesList)) + detailTable(caseFields, rowsFromMaps(casesList, caseFields)) +
			fmt.Sprintf("\nRESULTS (%d)\n", len(resultsList)) + detailTable(resultFields, rowsFromMaps(resultsList, resultFields)) +
			fmt.Sprintf("\nGRADES (%d)\n", len(gradesList)) + detailTable(gradeFields, rowsFromMaps(gradesList, gradeFields))
		if len(stepsList) > 0 {
			out += fmt.Sprintf("\nSTEPS (%d)\n", len(stepsList)) + detailTable(stepFields, rowsFromMaps(stepsList, stepFields))
		}
		_, err := io.WriteString(cmd.OutOrStdout(), out)
		return err
	}

	// Side-by-side comparison across 2 or more runs.
	runFields := []string{"id", "evaluation", "name", "model", "caseCount", "passedCount", "failedCount", "errorCount", "passRate", "passAt1", "passPowK", "passAtK", "repeatScope", "primaryMetricMean", "totalTokens", "totalCost", "duration"}
	runRows := make([][]any, 0, len(views))
	runMaps := make([]map[string]any, 0, len(views))
	for _, v := range views {
		if runMap, ok := v["run"].(map[string]any); ok {
			runMaps = append(runMaps, runMap)
			runRows = append(runRows, detailFieldValues(runMap, runFields))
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
		if resList, ok := v["results"].([]any); ok {
			for _, rawRes := range resList {
				if rm, ok := rawRes.(map[string]any); ok {
					cid, _ := rm["caseID"].(string)
					resultsByCase[cid] = append(resultsByCase[cid], rm)
				}
			}
		}
		if casesList, ok := v["cases"].([]any); ok {
			for _, rawCase := range casesList {
				cm, ok := rawCase.(map[string]any)
				if !ok {
					continue
				}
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
				runCaseStatus[i][key] = summarizeRunCase(cm, resultsByCase[cid])
			}
		}
	}

	compareCols := []string{"caseID", "sourceCaseID", "name"}
	for i := range views {
		colName := strings.TrimSpace(displayNames[i])
		if colName == "" {
			colName = "run[" + strconv.Itoa(i) + "]"
		}
		compareCols = append(compareCols, colName)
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

	out := fmt.Sprintf("COMPARED RUNS (%d)\n", len(runRows)) + detailTable(runFields, runRows) +
		fmt.Sprintf("\nCASES COMPARISON (%d)\n", len(compareRows)) + detailTable(compareCols, compareRows)
	_, err := io.WriteString(cmd.OutOrStdout(), out)
	return err
}

func summarizeRunCase(caseMap map[string]any, results []map[string]any) string {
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

func rowsFromMaps(items []any, fields []string) [][]any {
	rows := make([][]any, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		rows = append(rows, detailFieldValues(m, fields))
	}
	return rows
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
	val := m["value"]
	if kind == "empty" || kind == "" {
		return "null"
	}
	return formatQueryValue(val)
}

func formatEvalTaggedValue(raw any) string {
	if raw == nil {
		return detailTable([]string{"kind", "value"}, nil)
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return detailTable([]string{"kind", "value"}, [][]any{{"unknown", formatQueryValue(raw)}})
	}
	kind, _ := m["kind"].(string)
	if kind == "map" {
		if entries, ok := m["value"].([]any); ok {
			return formatDetailAttributes(entries)
		}
	}
	encoded, err := json.Marshal(m["value"])
	if err != nil {
		return detailTable([]string{"kind", "value"}, [][]any{{kind, formatQueryValue(m["value"])}})
	}
	return detailTable([]string{"kind", "value"}, [][]any{{kind, string(encoded)}})
}

func resolveEvalAnnotationTarget(cmd *cobra.Command, runFlag, datasetFlag, caseFlag string) (scopeKind, evaluation, scopeKey string, err error) {
	hasRun := cmd.Flags().Changed("run") || strings.TrimSpace(runFlag) != ""
	hasCase := cmd.Flags().Changed("case") || strings.TrimSpace(caseFlag) != ""
	hasDataset := cmd.Flags().Changed("dataset") || strings.TrimSpace(datasetFlag) != ""

	if hasRun && hasCase {
		return "", "", "", errors.New("cannot combine --run with --case")
	}
	if hasRun && hasDataset {
		return "", "", "", errors.New("cannot combine --run with --dataset")
	}
	if !hasRun && !hasCase {
		return "", "", "", errors.New("specify --run <run-id> or --dataset <evaluation> --case <case-key>")
	}
	if hasRun {
		if strings.TrimSpace(runFlag) == "" {
			return "", "", "", errors.New("--run cannot be empty")
		}
		runID, runErr := normalizeEvalUUID(runFlag, "run ID")
		if runErr != nil {
			return "", "", "", runErr
		}
		return "experiment", "", runID, nil
	}

	caseKey := strings.TrimSpace(caseFlag)
	if caseKey == "" {
		return "", "", "", errors.New("--case cannot be empty")
	}
	evalName := strings.TrimSpace(datasetFlag)
	if evalName == "" {
		return "", "", "", errors.New("--case requires a non-empty --dataset")
	}
	return "case", evalName, caseKey, nil
}

func validateEvalTagArg(raw string) error {
	if !utf8.ValidString(raw) {
		return errors.New("tag must be valid UTF-8")
	}
	for _, r := range raw {
		if unicode.IsControl(r) {
			return errors.New("tag cannot contain control characters")
		}
	}
	collapsed := strings.Join(strings.Fields(raw), " ")
	runes := utf8.RuneCountInString(collapsed)
	if runes == 0 {
		return errors.New("tag cannot be empty")
	}
	if runes > 48 {
		return errors.New("tag exceeds maximum length of 48 characters")
	}
	return nil
}

func newEvalsTagsCommand(client *http.Client) *cobra.Command {
	var (
		endpoint   string
		dataset    string
		jsonOutput bool
	)

	cmd := &cobra.Command{
		Use:   "tags",
		Short: "🧪 List local evaluation tags and usage counts",
		Long:  "🧪 List local evaluation tags stored in DuckDB across runs and cases, optionally filtered to one dataset.",
		Example: "  otel-desktop-viewer evals tags\n" +
			"  otel-desktop-viewer evals tags --dataset orca-bench\n" +
			"  otel-desktop-viewer evals tags --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true

			resolvedEndpoint := resolveCommandEndpoint(cmd, endpoint)
			params := map[string]any{}
			if trimmed := strings.TrimSpace(dataset); trimmed != "" {
				params["evaluation"] = trimmed
			}
			raw, err := requestViewerRPC(cmd.Context(), client, resolvedEndpoint, "listEvalTags", params)
			if err != nil {
				return err
			}
			if jsonOutput {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n", raw)
				return err
			}

			var payload map[string]any
			if err := decodeExactJSON(raw, &payload); err != nil {
				return fmt.Errorf("decode viewer listEvalTags result: %w", err)
			}
			tagsList, _ := payload["tags"].([]any)
			fields := []string{"tag", "scopeKind", "count", "lastUsedAt"}
			out := fmt.Sprintf("LOCAL TAGS (%d)\n", len(tagsList)) + detailTable(fields, rowsFromMaps(tagsList, fields))
			_, err = io.WriteString(cmd.OutOrStdout(), out)
			return err
		},
	}

	cmd.Flags().StringVar(&endpoint, "endpoint", defaultViewerEndpoint, "Running viewer HTTP endpoint")
	cmd.Flags().StringVar(&dataset, "dataset", "", "Optional exact dataset filter")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit the JSON response instead of a formatted table")
	return cmd
}

func newEvalsTagCommand(client *http.Client) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tag",
		Short: "🧪 Add or remove local tags on evaluation runs or cases",
		Long:  "🧪 Attach or remove local tags stored in DuckDB on an evaluation run (--run) or cross-run case (--dataset and --case).",
	}
	cmd.AddCommand(newEvalsTagMutationCommand(client, "add"))
	cmd.AddCommand(newEvalsTagMutationCommand(client, "remove"))
	return cmd
}

func newEvalsTagMutationCommand(client *http.Client, action string) *cobra.Command {
	var (
		endpoint   string
		runFlag    string
		dataset    string
		caseFlag   string
		jsonOutput bool
	)

	rpcMethod := "addEvalTag"
	short := "🧪 Attach a local tag to an evaluation run or case"
	if action == "remove" {
		rpcMethod = "removeEvalTag"
		short = "🧪 Remove a local tag from an evaluation run or case"
	}

	cmd := &cobra.Command{
		Use:   action + " <tag>",
		Short: short,
		Example: fmt.Sprintf("  otel-desktop-viewer evals tag %s flaky --dataset orca-bench --case oom-task\n", action) +
			fmt.Sprintf("  otel-desktop-viewer evals tag %s baseline --run <run-id>", action),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true

			if err := validateEvalTagArg(args[0]); err != nil {
				return err
			}
			scopeKind, evaluation, scopeKey, err := resolveEvalAnnotationTarget(cmd, runFlag, dataset, caseFlag)
			if err != nil {
				return err
			}
			resolvedEndpoint := resolveCommandEndpoint(cmd, endpoint)
			raw, err := requestViewerRPC(cmd.Context(), client, resolvedEndpoint, rpcMethod, map[string]any{
				"scopeKind":  scopeKind,
				"evaluation": evaluation,
				"scopeKey":   scopeKey,
				"tag":        args[0],
			})
			if err != nil {
				return err
			}
			if jsonOutput {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n", raw)
				return err
			}

			var payload map[string]any
			if err := decodeExactJSON(raw, &payload); err != nil {
				return fmt.Errorf("decode viewer %s result: %w", rpcMethod, err)
			}
			fields := []string{"scopeKind", "evaluation", "scopeKey", "tags", "updatedAt"}
			out := "TAG UPDATED\n" + detailTable(fields, [][]any{detailFieldValues(payload, fields)})
			_, err = io.WriteString(cmd.OutOrStdout(), out)
			return err
		},
	}

	cmd.Flags().StringVar(&endpoint, "endpoint", defaultViewerEndpoint, "Running viewer HTTP endpoint")
	cmd.Flags().StringVar(&runFlag, "run", "", "Evaluation run UUID to annotate")
	cmd.Flags().StringVar(&dataset, "dataset", "", "Evaluation dataset name (required with --case)")
	cmd.Flags().StringVar(&caseFlag, "case", "", "Canonical case key to annotate")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit the JSON response instead of a formatted table")
	return cmd
}

func newEvalsNoteCommand(client *http.Client) *cobra.Command {
	var (
		endpoint   string
		runFlag    string
		dataset    string
		caseFlag   string
		clearFlag  bool
		jsonOutput bool
	)

	cmd := &cobra.Command{
		Use:   "note [text]",
		Short: "🧪 Set or clear a local triage note on an evaluation run or case",
		Long:  "🧪 Save or clear a short local triage note stored in DuckDB on an evaluation run (--run) or cross-run case (--dataset and --case).",
		Example: "  otel-desktop-viewer evals note \"Flaky lock race\" --dataset orca-bench --case oom-task\n" +
			"  otel-desktop-viewer evals note --clear --dataset orca-bench --case oom-task\n" +
			"  otel-desktop-viewer evals note \"Baseline reference\" --run <run-id>",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true

			if clearFlag && len(args) > 0 {
				return errors.New("cannot combine --clear with note text")
			}
			if !clearFlag && len(args) == 0 {
				return errors.New("provide note text or pass --clear")
			}

			noteText := ""
			if !clearFlag {
				if !utf8.ValidString(args[0]) {
					return errors.New("note text must be valid UTF-8")
				}
				trimmed := strings.TrimSpace(args[0])
				if trimmed == "" {
					return errors.New("note text cannot be empty (pass --clear to remove a note)")
				}
				if utf8.RuneCountInString(trimmed) > 2000 {
					return errors.New("note exceeds maximum length of 2000 characters")
				}
				noteText = args[0]
			}

			scopeKind, evaluation, scopeKey, err := resolveEvalAnnotationTarget(cmd, runFlag, dataset, caseFlag)
			if err != nil {
				return err
			}
			resolvedEndpoint := resolveCommandEndpoint(cmd, endpoint)
			raw, err := requestViewerRPC(cmd.Context(), client, resolvedEndpoint, "setEvalNote", map[string]any{
				"scopeKind":  scopeKind,
				"evaluation": evaluation,
				"scopeKey":   scopeKey,
				"note":       noteText,
			})
			if err != nil {
				return err
			}
			if jsonOutput {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n", raw)
				return err
			}

			var payload map[string]any
			if err := decodeExactJSON(raw, &payload); err != nil {
				return fmt.Errorf("decode viewer setEvalNote result: %w", err)
			}
			header := "NOTE UPDATED\n"
			if clearFlag {
				header = "NOTE CLEARED\n"
			}
			fields := []string{"scopeKind", "evaluation", "scopeKey", "note", "updatedAt"}
			out := header + detailTable(fields, [][]any{detailFieldValues(payload, fields)})
			_, err = io.WriteString(cmd.OutOrStdout(), out)
			return err
		},
	}

	cmd.Flags().StringVar(&endpoint, "endpoint", defaultViewerEndpoint, "Running viewer HTTP endpoint")
	cmd.Flags().StringVar(&runFlag, "run", "", "Evaluation run UUID to annotate")
	cmd.Flags().StringVar(&dataset, "dataset", "", "Evaluation dataset name (required with --case)")
	cmd.Flags().StringVar(&caseFlag, "case", "", "Canonical case key to annotate")
	cmd.Flags().BoolVar(&clearFlag, "clear", false, "Clear the existing triage note")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit the JSON response instead of a formatted table")
	return cmd
}
