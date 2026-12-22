package cli

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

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

			resolvedEndpoint := resolveCommandEndpoint(cmd, "")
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

	cmd.Flags().StringVar(&dataset, "dataset", "", "Exact dataset filter")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit JSON")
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
		runFlag    string
		dataset    string
		caseFlag   string
		jsonOutput bool
	)

	rpcMethod := "addEvalTag"
	short := "🧪 Attach a local tag to an evaluation run or case"
	long := "🧪 Attach a local tag stored in DuckDB to an evaluation run (--run) or cross-run case (--dataset and --case)."
	if action == "remove" {
		rpcMethod = "removeEvalTag"
		short = "🧪 Remove a local tag from an evaluation run or case"
		long = "🧪 Remove a local tag stored in DuckDB from an evaluation run (--run) or cross-run case (--dataset and --case)."
	}

	cmd := &cobra.Command{
		Use:   action + " <tag>",
		Short: short,
		Long:  long,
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
			resolvedEndpoint := resolveCommandEndpoint(cmd, "")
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

	addEvalAnnotationFlags(cmd, &runFlag, &dataset, &caseFlag, &jsonOutput)
	return cmd
}

func newEvalsNoteCommand(client *http.Client) *cobra.Command {
	var (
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
			resolvedEndpoint := resolveCommandEndpoint(cmd, "")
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

	addEvalAnnotationFlags(cmd, &runFlag, &dataset, &caseFlag, &jsonOutput)
	cmd.Flags().BoolVar(&clearFlag, "clear", false, "Clear existing triage note")
	return cmd
}
