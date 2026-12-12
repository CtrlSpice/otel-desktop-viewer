package cli

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

var logSummaryFields = []string{
	"logRef",
	"timestamp",
	"severityText",
	"severityNumber",
	"serviceName",
	"bodyPreview",
}

func normalizeLogSeverity(value string) string {
	trimmed := strings.TrimSpace(value)
	switch trimmed {
	case "trace", "debug", "info", "warn", "error", "fatal":
		return strings.ToUpper(trimmed)
	default:
		return trimmed
	}
}

func newLogsCommand(client *http.Client, now func() time.Time) *cobra.Command {
	options := telemetrySearchOptions{}
	var severity string
	var body string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "logs",
		Short: "🪵 Search logs in a running viewer",
		Long: "🪵 Search existing log summaries in the running viewer. " +
			"The default window is the last hour, and output uses aligned columns unless --json is set. " +
			"Filter by --service, --severity, or --body, or use query for attribute filtering.",
		Example: "  otel-desktop-viewer logs\n" +
			"  otel-desktop-viewer logs --service checkout --severity ERROR --body timeout --anchor latest\n" +
			"  otel-desktop-viewer logs --start 2026-10-02T08:00:00Z --end 2026-10-02T09:00:00Z --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			if cmd.Flags().Changed("severity") && strings.TrimSpace(severity) == "" {
				return fmt.Errorf("--severity cannot be empty. Try: otel-desktop-viewer logs --severity ERROR --all-time")
			}
			if cmd.Flags().Changed("body") && body == "" {
				return fmt.Errorf("--body cannot be empty. Try: otel-desktop-viewer logs --body timeout --all-time")
			}
			normalizedSeverity := normalizeLogSeverity(severity)
			endpoint := resolveCommandEndpoint(cmd, options.Endpoint)
			window, err := resolveTelemetryWindowForCommand(cmd.Context(), client, endpoint, options, telemetryWindowFlagsFromCommand(cmd, false), now(), latestScopeLogs)
			if err != nil {
				return err
			}
			if normalizedSeverity != "" {
				window.Query.ExtraConditions = append(window.Query.ExtraConditions, telemetryFieldCondition("cli-severity", "severityText", "=", normalizedSeverity))
			}
			if body != "" {
				window.Query.ExtraConditions = append(window.Query.ExtraConditions, telemetryFieldCondition("cli-body", "body", "CONTAINS", body))
			}
			result, err := requestTelemetrySearch(cmd.Context(), client, endpoint, "searchLogSummaries", window.Query, logSummaryFields)
			if err != nil {
				return err
			}
			if err := writeTelemetrySearchResult(cmd.OutOrStdout(), result, logSummaryFields, jsonOutput); err != nil {
				return err
			}
			maybeWriteTruncationNote(cmd, len(result.Rows), result.Truncated)
			maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, len(result.Rows), latestScopeLogs, options.Service != "" || normalizedSeverity != "" || body != "")
			return nil
		},
	}
	addTelemetrySearchFlags(cmd, &options, &jsonOutput)
	cmd.Flags().StringVar(&severity, "severity", "", "Only logs matching severityText (e.g. ERROR, WARN, INFO)")
	cmd.Flags().StringVar(&body, "body", "", "Only logs whose body contains this text")
	return cmd
}
