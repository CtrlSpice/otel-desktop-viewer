package cli

import (
	"fmt"
	"net/http"
	"strings"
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

func metricNameCondition(name string) map[string]any {
	return telemetryFieldCondition("cli-metric-name", "name", "=", name)
}

func newMetricsCommand(client *http.Client, now func() time.Time) *cobra.Command {
	options := telemetrySearchOptions{}
	var name string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "metrics",
		Short: "📈 Search metrics in a running viewer",
		Long: "📈 Search existing metric summaries in the running viewer. " +
			"The default window is the last hour, and output uses aligned columns unless --json is set. " +
			"Filter by --name or --service, then pass the metric name or metricRef to metric.",
		Example: "  otel-desktop-viewer metrics\n" +
			"  otel-desktop-viewer metrics --name http.server.duration --all-time\n" +
			"  otel-desktop-viewer metrics --service checkout --since 30m\n" +
			"  otel-desktop-viewer metrics --start 2026-10-02T08:00:00Z --end 2026-10-02T09:00:00Z --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			if cmd.Flags().Changed("name") && strings.TrimSpace(name) == "" {
				return fmt.Errorf("--name cannot be empty. Try: otel-desktop-viewer metrics --name http.server.duration --all-time")
			}
			endpoint := resolveCommandEndpoint(cmd, options.Endpoint)
			window, err := resolveTelemetryWindowForCommand(cmd.Context(), client, endpoint, options, telemetryWindowFlagsFromCommand(cmd, false), now(), latestScopeMetrics)
			if err != nil {
				return err
			}
			if name != "" {
				window.Query.ExtraConditions = append(window.Query.ExtraConditions, metricNameCondition(name))
			}
			result, err := requestTelemetrySearch(cmd.Context(), client, endpoint, "searchMetricSummaries", window.Query, metricSummaryFields)
			if err != nil {
				return err
			}
			if err := writeProjectedSearchResult(cmd.OutOrStdout(), result, metricSummaryFields, jsonOutput); err != nil {
				return err
			}
			maybeWriteTruncationNote(cmd, len(result.Rows), result.Truncated)
			maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, len(result.Rows), latestScopeMetrics, options.Service != "" || name != "")
			return nil
		},
	}
	addTelemetrySearchFlags(cmd, &options, &jsonOutput)
	cmd.Flags().StringVar(&name, "name", "", "Only summaries matching this metric name")
	return cmd
}
