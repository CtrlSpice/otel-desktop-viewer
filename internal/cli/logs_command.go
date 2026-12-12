package cli

import (
	"net/http"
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

func newLogsCommand(client *http.Client, now func() time.Time) *cobra.Command {
	options := telemetrySearchOptions{}
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "logs",
		Short: "🪵 Search logs in a running viewer",
		Long: "🪵 Search existing log summaries in the running viewer. " +
			"The default window is the last hour; output uses aligned columns unless --json is set. " +
			"Use query when you need status, text, or attribute filtering.",
		Example: "  otel-desktop-viewer logs\n" +
			"  otel-desktop-viewer logs --service checkout --since 30m\n" +
			"  otel-desktop-viewer logs --start 2026-10-02T08:00:00Z --end 2026-10-02T09:00:00Z --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			endpoint := resolveCommandEndpoint(cmd, options.Endpoint)
			window, err := resolveTelemetryWindowForCommand(cmd.Context(), client, endpoint, options, telemetryWindowFlagsFromCommand(cmd, false), now(), latestScopeLogs)
			if err != nil {
				return err
			}
			result, err := requestTelemetrySearch(cmd.Context(), client, endpoint, "searchLogSummaries", window.Query, logSummaryFields)
			if err != nil {
				return err
			}
			if err := writeTelemetrySearchResult(cmd.OutOrStdout(), result, logSummaryFields, jsonOutput); err != nil {
				return err
			}
			maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, len(result.Rows), latestScopeLogs, options.Service != "")
			return nil
		},
	}
	addTelemetrySearchFlags(cmd, &options, &jsonOutput)
	return cmd
}
