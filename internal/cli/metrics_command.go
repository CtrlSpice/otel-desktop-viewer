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
	var whereRaw []string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "metrics",
		Short: "📈 Search metrics in a running viewer",
		Long: "📈 Search existing metric summaries in the running viewer. " +
			"The default window is the last hour, and output uses aligned columns unless --json is set. " +
			"Filter by --service, --name, or --where key=value, then pass the metric name or metricRef to metric.",
		Example: "  otel-desktop-viewer metrics\n" +
			"  otel-desktop-viewer metrics --name http.server.duration --all-time\n" +
			"  otel-desktop-viewer metrics --service checkout --where http.request.method=POST --since 30m\n" +
			"  otel-desktop-viewer metrics --start 2026-10-02T08:00:00Z --end 2026-10-02T09:00:00Z --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			if cmd.Flags().Changed("name") && strings.TrimSpace(name) == "" {
				return fmt.Errorf("--name cannot be empty. Try: otel-desktop-viewer metrics --name http.server.duration --all-time")
			}
			whereSpecs, err := parseTelemetryWhere(whereRaw, "metrics", []string{"datapoint", "resource", "scope", "exemplar", "metadata"})
			if err != nil {
				return err
			}
			flags := telemetryWindowFlagsFromCommand(cmd, false)
			if _, err := validateTelemetryWindowOptions(options, flags); err != nil {
				return err
			}
			endpoint := resolveCommandEndpoint(cmd, options.Endpoint)
			window, err := resolveTelemetryWindowForCommand(cmd.Context(), client, endpoint, options, flags, now(), latestScopeMetrics)
			if err != nil {
				return err
			}
			if name != "" {
				window.Query.ExtraConditions = append(window.Query.ExtraConditions, metricNameCondition(name))
			}
			for i, spec := range whereSpecs {
				window.Query.ExtraConditions = append(window.Query.ExtraConditions, telemetryWhereCondition(fmt.Sprintf("cli-where-%d", i), "datapoint", spec))
			}
			hasFilter := options.Service != "" || name != "" || len(whereSpecs) > 0
			result, err := requestTelemetrySearch(cmd.Context(), client, endpoint, "searchMetricSummaries", window.Query, metricSummaryFields)
			if err != nil {
				return err
			}
			if err := writeProjectedSearchResult(cmd.OutOrStdout(), result, metricSummaryFields, jsonOutput); err != nil {
				return err
			}
			maybeWriteTruncationNote(cmd, len(result.Rows), result.Truncated)
			if !maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, len(result.Rows), latestScopeMetrics, hasFilter) && len(result.Rows) == 0 {
				maybeWriteEmptyWhereHint(cmd, client, endpoint, whereSpecs, latestScopeMetrics)
			}
			return nil
		},
	}
	addTelemetrySearchFlags(cmd, &options, &jsonOutput)
	cmd.Flags().StringVar(&name, "name", "", "Only summaries matching this metric name")
	cmd.Flags().StringArrayVar(&whereRaw, "where", nil, "Filter by attribute key=value (repeatable, prefixes: datapoint., resource., scope., exemplar., metadata.)")
	return cmd
}
