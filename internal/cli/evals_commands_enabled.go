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
			"--query accepts either a plain text search term or a JSON SearchQuery predicate.",
		Example: "  otel-desktop-viewer evals\n" +
			"  otel-desktop-viewer evals --dataset orca-bench --query sonnet --limit 10\n" +
			"  otel-desktop-viewer evals --sort passRate:desc --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true

			if limit < 1 {
				return errors.New("--limit must be greater than zero")
			}
			if limit == math.MaxInt64 {
				return errors.New("--limit is too large")
			}
			sinceChanged := cmd.Flags().Changed("since")
			if sinceChanged && (start != "" || end != "") {
				return errors.New("--since cannot be combined with --start or --end")
			}
			if sinceChanged && since <= 0 {
				return errors.New("--since must be greater than zero")
			}

			var startTime, endTime *string
			if sinceChanged {
				current := now()
				endVal, err := exactTelemetryUnixNano(current, "current time")
				if err != nil {
					return err
				}
				startVal, err := exactTelemetryUnixNano(current.Add(-since), "--since start")
				if err != nil {
					return err
				}
				startTime = telemetryDecimalString(startVal)
				endTime = telemetryDecimalString(endVal)
			} else {
				var startPtr, endPtr *uint64
				var err error
				if start != "" {
					startPtr, err = parseTelemetryTime(start, "--start")
					if err != nil {
						return err
					}
					startTime = telemetryDecimalString(*startPtr)
				}
				if end != "" {
					endPtr, err = parseTelemetryTime(end, "--end")
					if err != nil {
						return err
					}
					endTime = telemetryDecimalString(*endPtr)
				}
				if startPtr != nil && endPtr != nil && *startPtr > *endPtr {
					return errors.New("--start must not be after --end")
				}
			}

			queryNode, err := parseEvalQueryFlag(queryFlag)
			if err != nil {
				return err
			}
			sortSpec, err := parseEvalSortFlag(sortFlag)
			if err != nil {
				return err
			}

			params := map[string]any{
				"startTime": startTime,
				"endTime":   endTime,
				"query":     queryNode,
				"limit":     limit + 1,
			}
			if len(datasets) > 0 {
				params["datasets"] = datasets
			}
			if sortSpec != nil {
				params["sort"] = sortSpec
			}

			raw, err := requestViewerRPC(cmd.Context(), client, resolveCommandEndpoint(cmd, endpoint), "searchEvalRunSummaries", params)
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
			return writeTelemetrySearchResult(cmd.OutOrStdout(), telemetrySearchResult{
				Summaries: summaries,
				Rows:      rows,
				Truncated: truncated,
			}, evalRunSummaryFields, jsonOutput)
		},
	}

	cmd.Flags().StringVar(&endpoint, "endpoint", defaultViewerEndpoint, "Running viewer HTTP endpoint")
	cmd.Flags().DurationVar(&since, "since", 0, "Optional relative lookback window (for example 30m, 6h, or 24h)")
	cmd.Flags().StringVar(&start, "start", "", "Optional inclusive RFC3339 start time")
	cmd.Flags().StringVar(&end, "end", "", "Optional inclusive RFC3339 end time")
	cmd.Flags().StringVar(&queryFlag, "query", "", "Filter text or JSON SearchQuery predicate")
	cmd.Flags().StringArrayVar(&datasets, "dataset", nil, "Exact dataset filter (repeatable)")
	cmd.Flags().StringVar(&sortFlag, "sort", "", "Optional sort as field or field:asc|desc (for example passRate:desc)")
	cmd.Flags().Int64Var(&limit, "limit", telemetryDefaultLimit, "Maximum run summaries to return")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit matching run summaries as JSON instead of columns")
	return cmd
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

	caseFields := []string{"id", "sourceCaseID", "ordinal", "name"}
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

		runFields := []string{"id", "evaluation", "name", "model", "agent", "source", "caseCount", "resultCount", "passedCount", "failedCount", "errorCount", "passRate", "primaryMetricName", "primaryMetricMean", "totalTokens", "totalCost", "costCurrency", "duration"}
		sumGradeFields := []string{"name", "grader", "passed", "score"}
		caseFields := []string{"id", "sourceCaseID", "ordinal", "name", "hasError", "toolCallCount", "hasToolError", "inputPreview"}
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
	runFields := []string{"id", "evaluation", "name", "model", "caseCount", "passedCount", "failedCount", "errorCount", "passRate", "primaryMetricMean", "totalTokens", "totalCost", "duration"}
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
