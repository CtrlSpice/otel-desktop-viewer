package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
	"github.com/spf13/cobra"
)

type serviceSummary struct {
	ServiceIdentity      string            `json:"serviceIdentity"`
	ServiceNamespace     string            `json:"serviceNamespace"`
	ServiceName          string            `json:"serviceName"`
	ServiceNameKind      string            `json:"serviceNameKind,omitempty"`
	ServiceNamespaceKind string            `json:"serviceNamespaceKind,omitempty"`
	TraceCount           uint64            `json:"traceCount"`
	SpanCount            uint64            `json:"spanCount"`
	ErrorSpanCount       uint64            `json:"errorSpanCount"`
	LogCount             uint64            `json:"logCount"`
	ErrorLogCount        uint64            `json:"errorLogCount"`
	LogSeverityCounts    logSeverityCounts `json:"logSeverityCounts"`
	MetricCount          uint64            `json:"metricCount"`
	DataPointCount       uint64            `json:"dataPointCount"`
	ExemplarCount        uint64            `json:"exemplarCount"`
	LastSeen             string            `json:"lastSeen"`
}

type logSeverityCounts struct {
	Trace uint64 `json:"trace"`
	Debug uint64 `json:"debug"`
	Info  uint64 `json:"info"`
	Warn  uint64 `json:"warn"`
	Error uint64 `json:"error"`
	Fatal uint64 `json:"fatal"`
	Other uint64 `json:"other"`
}

type servicesResult struct {
	StartTime *string          `json:"startTime"`
	EndTime   *string          `json:"endTime"`
	Services  []serviceSummary `json:"services"`
	Truncated bool             `json:"truncated"`
}

func newServicesCommand(client *http.Client, now func() time.Time) *cobra.Command {
	options := telemetrySearchOptions{}
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "services",
		Short: "🛎️ Discover services and their telemetry counts",
		Long: "Discover services with spans, logs or Metric datapoints in a running viewer. " +
			"Group by exact typed service.namespace and service.name values, ordered by namespace then name and typed identity. " +
			"Show distinct trace, span/error-span, log/error-log and Metric/datapoint/exemplar counts, plus lastSeen in Unix nanoseconds. " +
			"JSON includes log severity bands; errorLogCount includes Error and Fatal. Exemplars belong to datapoints in the selected window. " +
			"Counts describe stored telemetry, not requests or service health. Defaults to the last hour and 25 services. " +
			"--service matches an exact name across namespaces. Pass serviceIdentity to services connections for incoming and outgoing connections. --json includes window bounds and truncation.",
		Example: "  otel-desktop-viewer services\n" +
			"  otel-desktop-viewer services --service checkout --since 30m\n" +
			"  otel-desktop-viewer services --start 2026-10-02T08:00:00Z --end 2026-10-02T09:00:00Z --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage, cmd.SilenceErrors = true, true
			endpoint := resolveCommandEndpoint(cmd, options.Endpoint)
			window, err := resolveTelemetryWindowForCommand(cmd.Context(), client, endpoint, options, telemetryWindowFlagsFromCommand(cmd, false), now(), latestScopeAllTelemetry)
			if err != nil {
				return err
			}
			_, result, err := requestQuery(cmd.Context(), client, endpoint, servicesSQL(window.Query), uint64(window.Query.Limit))
			if err != nil {
				return err
			}
			services := make([]serviceSummary, 0, len(result.Rows))
			for _, row := range result.Rows {
				if len(row) != 1 || row[0] == nil {
					return fmt.Errorf("decode service summary: expected one non-null entry per row")
				}
				raw, err := json.Marshal(row[0])
				if err != nil {
					return fmt.Errorf("decode service summary: %w", err)
				}
				var summary serviceSummary
				if err := json.Unmarshal(raw, &summary); err != nil {
					return fmt.Errorf("decode service summary: %w", err)
				}
				services = append(services, summary)
			}
			if err := writeServicesResult(cmd.OutOrStdout(), servicesResult{
				StartTime: window.Query.StartTime, EndTime: window.Query.EndTime,
				Services: services, Truncated: result.Truncated,
			}, jsonOutput); err != nil {
				return err
			}
			maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, len(services), latestScopeAllTelemetry, options.Service != "")
			return nil
		},
	}
	addTelemetrySearchFlags(cmd, &options, &jsonOutput)
	cmd.Flags().Lookup("service").Usage = "Only services with this exact name, across namespaces"
	cmd.Flags().Lookup("limit").Usage = "Maximum services to return"
	cmd.Flags().Lookup("json").Usage = "Emit JSON with window bounds and truncation instead of columns"
	cmd.AddCommand(newServiceConnectionsCommand(client, now))
	return cmd
}

func writeServicesResult(writer io.Writer, result servicesResult, jsonOutput bool) error {
	if jsonOutput {
		return json.NewEncoder(writer).Encode(result)
	}
	rows := make([][]any, 0, len(result.Services))
	for _, service := range result.Services {
		rows = append(rows, []any{service.ServiceIdentity, service.ServiceNamespace, service.ServiceNamespaceKind, service.ServiceName, service.ServiceNameKind,
			service.TraceCount, service.SpanCount, service.ErrorSpanCount, service.LogCount, service.ErrorLogCount,
			service.MetricCount, service.DataPointCount, service.ExemplarCount, service.LastSeen})
	}
	_, err := io.WriteString(writer, formatQueryColumns(queryResult{
		Columns: []queryColumn{
			{Name: "serviceIdentity"}, {Name: "serviceNamespace"}, {Name: "namespaceKind"}, {Name: "serviceName"}, {Name: "nameKind"},
			{Name: "traceCount"}, {Name: "spanCount"}, {Name: "errorSpanCount"}, {Name: "logCount"}, {Name: "errorLogCount"},
			{Name: "metricCount"}, {Name: "dataPointCount"}, {Name: "exemplarCount"}, {Name: "lastSeen"},
		},
		Rows: rows, Truncated: result.Truncated,
	}))
	return err
}

// Aggregate each signal independently by service identity. This
// prevents cross-signal joins from multiplying counts and counts a histogram
// datapoint once, irrespective of its received observation count. Original
// Resource attributes retain their received types. Discovery groups exact typed
// values, treating absent and empty-string namespaces as equivalent.
// Only resources with matching records participate in discovery.
func servicesSQL(query telemetrySearchQuery) string {
	var builder discovery.Builder
	return builder.Inline(builder.Services(discoveryQuery(query)))
}
