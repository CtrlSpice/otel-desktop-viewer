package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
	"github.com/spf13/cobra"
)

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
		Long: "🧪 Inspect or compare imported evaluation runs, drill into a case (--case) or step (--step), or delete runs (--delete). " +
			"Use --json or query for custom subsets or rollups.",
		Example: "  otel-desktop-viewer eval 018f0000-0000-7000-8000-000000000001\n" +
			"  otel-desktop-viewer eval 018f0000-0000-7000-8000-000000000001 --json\n" +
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
			if cmd.Flags().Changed("case") && strings.TrimSpace(caseSel) == "" {
				return errors.New("--case cannot be empty")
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

			runIDs, err := normalizeEvalRunIDs(args)
			if err != nil {
				return err
			}

			if caseSel != "" {
				return runEvalCaseCommand(cmd, client, resolvedEndpoint, runIDs, caseSel, jsonOutput)
			}
			return runEvalViewCommand(cmd, client, resolvedEndpoint, runIDs, jsonOutput)
		},
	}

	cmd.Flags().StringVar(&endpoint, "endpoint", defaultViewerEndpoint, "Viewer HTTP URL")
	cmd.Flags().StringVar(&caseSel, "case", "", "Case UUID, sourceCaseID, or name")
	cmd.Flags().StringVar(&stepSel, "step", "", "Step UUID (optionally scoped to one run ID)")
	cmd.Flags().Int64Var(&limit, "limit", telemetryDefaultLimit, "Maximum summaries when --step is ambiguous")
	cmd.Flags().BoolVar(&delFlag, "delete", false, "Delete run(s) or combine with --all")
	cmd.Flags().BoolVar(&allFlag, "all", false, "With --delete, clear all evals")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit JSON")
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
		if decodeExactJSON(raw, &message) == nil && message != "" {
			_, err = fmt.Fprintln(cmd.OutOrStdout(), message)
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), "Evals cleared successfully")
		return err
	}

	if len(args) == 0 {
		return errors.New("--delete requires at least one run ID or --all")
	}
	runIDs, err := normalizeEvalRunIDs(args)
	if err != nil {
		return err
	}
	type deleteOutcome struct {
		RunID   string `json:"runID"`
		Deleted bool   `json:"deleted"`
	}
	outcomes := make([]deleteOutcome, 0, len(runIDs))
	for _, runID := range runIDs {
		raw, err := requestViewerRPC(cmd.Context(), client, endpoint, "deleteEvalRun", map[string]any{"runID": runID})
		if err != nil {
			return err
		}
		var reply struct {
			Deleted bool `json:"deleted"`
		}
		if err := decodeExactJSON(raw, &reply); err != nil {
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
		if _, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n", raw); err != nil {
			return err
		}
		var probe struct {
			Status    string            `json:"status"`
			Summaries []json.RawMessage `json:"summaries"`
			Truncated bool              `json:"truncated"`
		}
		if decodeExactJSON(raw, &probe) == nil && probe.Status == "ambiguous" && probe.Truncated {
			maybeWriteTruncationNote(cmd, len(probe.Summaries), true)
		}
		return nil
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
		if uErr := decodeExactJSON(res.Summaries, &summaries); uErr != nil {
			return fmt.Errorf("decode step summaries: %w", uErr)
		}
		summaryFields := []string{"runID", "runName", "model", "caseID", "resultID", "stepID", "ordinal", "kind", "name", "status", "duration"}
		rows, rErr := decodeTelemetryRows(summaries, summaryFields)
		if rErr != nil {
			return fmt.Errorf("decode step summaries: %w", rErr)
		}
		table := formatQueryColumns(queryResult{Columns: traceColumns(summaryFields...), Rows: rows, Truncated: res.Truncated})
		if _, err = fmt.Fprintf(cmd.OutOrStdout(), "STEP SUMMARIES (%d matches)\n%s", res.MatchCount, table); err != nil {
			return err
		}
		maybeWriteTruncationNote(cmd, len(rows), res.Truncated)
		return nil
	case "found":
		var step map[string]any
		if uErr := decodeExactJSON(res.Step, &step); uErr != nil {
			return fmt.Errorf("decode eval step detail: %w", uErr)
		}
		identFields := []string{"id", "runID", "caseID", "resultID", "sourceStepID", "ordinal", "parentStepID", "kind", "name", "status", "hasError", "errorMessage", "traceId", "spanId"}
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
	resultFields := []string{"runID", "id", "repeatIndex", "status", "hasError", "errorMessage", "duration", "inputTokens", "outputTokens", "totalTokens", "cost", "costCurrency", "traceId", "spanId"}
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
	for _, v := range views {
		if runMap, ok := v["run"].(map[string]any); ok {
			runRows = append(runRows, detailFieldValues(runMap, runFields))
		}
	}
	comparison := viewerquery.BuildEvalComparison(views)
	out := fmt.Sprintf("COMPARED RUNS (%d)\n", len(runRows)) + detailTable(runFields, runRows) +
		fmt.Sprintf("\nCASES COMPARISON (%d)\n", len(comparison.Rows)) + detailTable(comparison.Columns, comparison.Rows)
	_, err := io.WriteString(cmd.OutOrStdout(), out)
	return err
}

func summarizeRunCase(caseMap map[string]any, results []map[string]any) string {
	return viewerquery.SummarizeEvalRunCase(caseMap, results)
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
	return viewerquery.CompactEvalTaggedScalar(raw)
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
