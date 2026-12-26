package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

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

func evalsCommands(client *http.Client, now func() time.Time) []*cobra.Command {
	return []*cobra.Command{
		newEvalsCommand(client, now),
		newEvalCommand(client),
	}
}

func evalRunDisplayNames(runMaps []map[string]any) []string {
	return viewerquery.EvalRunDisplayNames(runMaps)
}

func evalCompareCaseKey(caseMap map[string]any) string {
	return viewerquery.EvalCompareCaseKey(caseMap)
}

func normalizeEvalRunIDs(args []string) ([]string, error) {
	runIDs := make([]string, len(args))
	for i, raw := range args {
		id, err := normalizeEvalUUID(raw, "run ID")
		if err != nil {
			return nil, err
		}
		runIDs[i] = id
	}
	return runIDs, nil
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
	node, err := viewerquery.ParseEvalQuery(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid --query JSON: %w", err)
	}
	return node, nil
}

func parseEvalSortFlag(raw string) (map[string]any, error) {
	spec, err := viewerquery.ParseEvalSort(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid --sort %w", err)
	}
	return spec, nil
}

func addEvalWindowFilterFlags(cmd *cobra.Command, options *telemetrySearchOptions, queryFlag *string, datasets *[]string) {
	cmd.Flags().DurationVar(&options.Since, "since", 0, "Lookback window (e.g. 30m, 6h)")
	cmd.Flags().StringVar(&options.Start, "start", "", "Inclusive RFC3339 start time")
	cmd.Flags().StringVar(&options.End, "end", "", "Inclusive RFC3339 end time")
	cmd.Flags().BoolVar(&options.AllTime, "all-time", false, "Search all stored time")
	cmd.Flags().StringVar(&options.Anchor, "anchor", telemetryDefaultAnchor, "Anchor for --since: now, latest, now-<duration>, or latest-<duration>")
	cmd.Flags().StringVar(queryFlag, "query", "", "Filter text or SearchQuery JSON")
	cmd.Flags().StringArrayVar(datasets, "dataset", nil, "Exact dataset filter (repeatable)")
}

func addEvalAnnotationFlags(cmd *cobra.Command, runFlag, dataset, caseFlag *string, jsonOutput *bool) {
	cmd.Flags().StringVar(runFlag, "run", "", "Run UUID to annotate")
	cmd.Flags().StringVar(dataset, "dataset", "", "Dataset name (required with --case)")
	cmd.Flags().StringVar(caseFlag, "case", "", "Canonical case key to annotate")
	cmd.Flags().BoolVar(jsonOutput, "json", false, "Emit JSON")
}

func newEvalsCommand(client *http.Client, now func() time.Time) *cobra.Command {
	var (
		options    telemetrySearchOptions
		queryFlag  string
		datasets   []string
		sortFlag   string
		jsonOutput bool
	)

	cmd := &cobra.Command{
		Use:   "evals",
		Short: "🧪 Search evaluation runs in a running viewer",
		Long: "🧪 Search imported evaluation runs (all stored time by default, not in-flight). " +
			"Filter with --dataset, --query (text or SearchQuery JSON), or time flags. " +
			"Use query or eval --json for custom subsets or rollups.",
		Example: "  otel-desktop-viewer evals\n" +
			"  otel-desktop-viewer evals --dataset orca-bench --query sonnet --limit 10\n" +
			"  otel-desktop-viewer evals --sort passPowK:desc --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true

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

			resolvedEndpoint := resolveCommandEndpoint(cmd, options.Endpoint)
			window, err := resolveTelemetryWindowForCommand(cmd.Context(), client, resolvedEndpoint, options, flags, now(), latestScopeEvals)
			if err != nil {
				return err
			}

			params := map[string]any{
				"startTime": window.Query.StartTime,
				"endTime":   window.Query.EndTime,
				"query":     queryNode,
				"limit":     options.Limit + 1,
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
			if err := decodeExactJSON(raw, &summaries); err != nil {
				return fmt.Errorf("decode viewer searchEvalRunSummaries result: %w", err)
			}
			truncated := int64(len(summaries)) > options.Limit
			if truncated {
				summaries = summaries[:options.Limit]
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
			maybeWriteTruncationNote(cmd, len(summaries), truncated)
			if !maybeWriteEmptyWindowHint(cmd, client, resolvedEndpoint, options, window, len(summaries), latestScopeEvals, len(datasets) > 0 || strings.TrimSpace(queryFlag) != "") && len(summaries) == 0 {
				maybeWriteMissingDatasetHint(cmd, client, resolvedEndpoint, datasets)
			}
			return nil
		},
	}

	cmd.PersistentFlags().StringVar(&options.Endpoint, "endpoint", defaultViewerEndpoint, "Viewer HTTP URL")
	addEvalWindowFilterFlags(cmd, &options, &queryFlag, &datasets)
	cmd.Flags().StringVar(&sortFlag, "sort", "", "Sort as field or field:asc|desc (e.g. passPowK:desc)")
	cmd.Flags().Int64Var(&options.Limit, "limit", telemetryDefaultLimit, "Maximum rows to return")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit JSON")
	cmd.AddCommand(newEvalsOverviewCommand(client, now))
	cmd.AddCommand(newEvalsErrorsCommand(client, now))
	cmd.AddCommand(newEvalsTagsCommand(client))
	cmd.AddCommand(newEvalsTagCommand(client))
	cmd.AddCommand(newEvalsNoteCommand(client))
	return cmd
}

func newEvalsOverviewCommand(client *http.Client, now func() time.Time) *cobra.Command {
	var (
		options    telemetrySearchOptions
		queryFlag  string
		datasets   []string
		minRuns    int64
		sortFlag   string
		caseSel    string
		jsonOutput bool
	)

	cmd := &cobra.Command{
		Use:   "overview",
		Short: "🧪 Summarize evaluation runs and hardest cases across matching runs",
		Long: "🧪 Aggregate Pass@1, Pass^k, and Pass@k rollups and rank hardest cases across matching imported runs, " +
			"or inspect one case with --case. " +
			"--query narrows runs only, and --min-runs drops rarer cases from hardest-cases.",
		Example: "  otel-desktop-viewer evals overview\n" +
			"  otel-desktop-viewer evals overview --dataset orca-bench --min-runs 2 --sort passPowK:asc\n" +
			"  otel-desktop-viewer evals overview --dataset orca-bench --case oom-task --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true

			flags := telemetryWindowFlagsFromCommand(cmd, true)
			if _, err := validateTelemetryWindowOptions(options, flags); err != nil {
				return err
			}
			if minRuns < 1 {
				return errors.New("--min-runs must be greater than zero")
			}
			caseKey := strings.TrimSpace(caseSel)
			if cmd.Flags().Changed("case") && caseKey == "" {
				return errors.New("--case cannot be empty")
			}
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

			resolvedEndpoint := resolveCommandEndpoint(cmd, options.Endpoint)
			window, err := resolveTelemetryWindowForCommand(cmd.Context(), client, resolvedEndpoint, options, flags, now(), latestScopeEvals)
			if err != nil {
				return err
			}

			hasFilter := len(datasets) > 0 || strings.TrimSpace(queryFlag) != ""
			if caseKey != "" {
				return runEvalsOverviewCaseCommand(cmd, client, resolvedEndpoint, window, datasets, queryNode, caseKey, options.Limit, jsonOutput)
			}
			return runEvalsOverviewSummaryCommand(cmd, client, resolvedEndpoint, options, window, datasets, queryNode, minRuns, sortSpec, options.Limit, hasFilter, jsonOutput)
		},
	}

	cmd.PersistentFlags().StringVar(&options.Endpoint, "endpoint", defaultViewerEndpoint, "Viewer HTTP URL")
	addEvalWindowFilterFlags(cmd, &options, &queryFlag, &datasets)
	cmd.Flags().Lookup("query").Usage = "Filter matching runs by text or SearchQuery JSON (runs only)"
	cmd.Flags().Int64Var(&minRuns, "min-runs", 1, "Minimum matching runs covering a case")
	cmd.Flags().StringVar(&sortFlag, "sort", "", "Hardest-cases sort (e.g. passPowK:asc)")
	cmd.Flags().StringVar(&caseSel, "case", "", "Inspect cross-run outcomes for one canonical case key")
	cmd.Flags().Int64Var(&options.Limit, "limit", telemetryDefaultLimit, "Maximum rows to return")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit JSON")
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
	if err := decodeExactJSON(raw, &countProbe); err != nil {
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
		options    telemetrySearchOptions
		queryFlag  string
		datasets   []string
		jsonOutput bool
	)

	cmd := &cobra.Command{
		Use:   "errors [run-id...]",
		Short: "🧪 Aggregate failing tools and normalized error patterns",
		Long: "🧪 Aggregate failing tools and normalized error patterns across step rows. " +
			"Pass 1 to 64 run IDs to include step hits, or scope runs with --dataset, --query, and time flags.",
		Example: "  otel-desktop-viewer evals errors --dataset orca-bench\n" +
			"  otel-desktop-viewer evals errors --dataset orca-bench --since 24h --anchor latest\n" +
			"  otel-desktop-viewer evals errors 018f0000-0000-7000-8000-000000000001\n" +
			"  otel-desktop-viewer evals errors <run-id-1> <run-id-2> --limit 10 --json",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true

			if options.Limit < 1 || options.Limit > maxLimit {
				return fmt.Errorf("--limit must be between 1 and %d", maxLimit)
			}
			if len(args) > maxRunIDs {
				return fmt.Errorf("accepts at most %d run IDs", maxRunIDs)
			}

			resolvedEndpoint := resolveCommandEndpoint(cmd, options.Endpoint)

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
				runIDs, err := normalizeEvalRunIDs(args)
				if err != nil {
					return err
				}
				return runEvalsErrorsCommand(cmd, client, resolvedEndpoint, runIDs, telemetrySearchOptions{}, resolvedTelemetryWindow{}, nil, nil, options.Limit, false, jsonOutput)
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
			return runEvalsErrorsCommand(cmd, client, resolvedEndpoint, nil, options, window, datasets, queryNode, options.Limit, hasFilter, jsonOutput)
		},
	}

	cmd.PersistentFlags().StringVar(&options.Endpoint, "endpoint", defaultViewerEndpoint, "Viewer HTTP URL")
	addEvalWindowFilterFlags(cmd, &options, &queryFlag, &datasets)
	cmd.Flags().Int64Var(&options.Limit, "limit", defaultLimit, "Maximum results to return (1-100)")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit JSON")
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
	if err := decodeExactJSON(raw, &countProbe); err != nil {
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
