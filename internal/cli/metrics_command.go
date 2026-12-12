package cli

import (
	"net/http"
	"time"

	"github.com/spf13/cobra"
)

var metricSummaryFields = []string{
	"metricRef",
	"name",
	"unit",
	"metricType",
	"aggregationTemporalityCode",
	"aggregationTemporality",
	"isMonotonic",
	"serviceName",
	"seriesCount",
	"seriesCardinality",
	"dataPointCount",
	"lastValue",
	"lastSeen",
}

func newMetricsCommand(client *http.Client, now func() time.Time) *cobra.Command {
	options := telemetrySearchOptions{}
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "metrics",
		Short: "📈 Search metrics in a running viewer",
		Long: "📈 Search existing metric summaries in the running viewer. " +
			"The default window is the last hour; output uses aligned columns unless --json is set. " +
			"Use metricRef to inspect or export a Metric. " +
			"Use query when you need status, text, or attribute filtering.",
		Example: "  otel-desktop-viewer metrics\n" +
			"  otel-desktop-viewer metrics --service checkout --since 30m\n" +
			"  otel-desktop-viewer metrics --start 2026-10-02T08:00:00Z --end 2026-10-02T09:00:00Z --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			endpoint := resolveCommandEndpoint(cmd, options.Endpoint)
			window, err := resolveTelemetryWindowForCommand(cmd.Context(), client, endpoint, options, telemetryWindowFlagsFromCommand(cmd, false), now(), latestScopeMetrics)
			if err != nil {
				return err
			}
			result, err := requestTelemetrySearch(cmd.Context(), client, endpoint, "searchMetricSummaries", window.Query, metricSummaryFields)
			if err != nil {
				return err
			}
			if err := writeProjectedSearchResult(cmd.OutOrStdout(), result, metricSummaryFields, jsonOutput); err != nil {
				return err
			}
			maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, len(result.Rows), latestScopeMetrics, options.Service != "")
			return nil
		},
	}
	addTelemetrySearchFlags(cmd, &options, &jsonOutput)
	return cmd
}
