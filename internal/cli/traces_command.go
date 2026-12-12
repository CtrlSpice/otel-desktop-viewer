package cli

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

var traceSummaryFields = []string{
	"traceID",
	"hasRootSpan",
	"rootSpan",
	"startTime",
	"durationNs",
	"spanCount",
	"errorCount",
}

var filteredTraceSummaryFields = append(
	append([]string(nil), traceSummaryFields...),
	"matchedSpans",
)

func normalizeTraceStatusCode(value string, changed bool) (string, error) {
	if !changed && value == "" {
		return "", nil
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "unset":
		return "Unset", nil
	case "ok":
		return "Ok", nil
	case "error":
		return "Error", nil
	default:
		return "", fmt.Errorf("invalid --status-code %q: use Unset, Ok, or Error. Try: otel-desktop-viewer traces --status-code Error --all-time", value)
	}
}

func newTracesCommand(client *http.Client, now func() time.Time) *cobra.Command {
	options := telemetrySearchOptions{}
	var statusCode string
	var minDuration time.Duration
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "traces",
		Short: "🧵 Search traces in a running viewer",
		Long: "🧵 Search existing trace summaries in the running viewer. " +
			"The default window is the last hour; output uses aligned columns unless --json is set. " +
			"With --service, table output adds matchedSpans without repeating the row traceID, while --json keeps both traceID and spanID on each match. " +
			"Use query when you need status, text, or attribute filtering.",
		Example: "  otel-desktop-viewer traces\n" +
			"  otel-desktop-viewer traces --service checkout --since 30m\n" +
			"  otel-desktop-viewer traces --start 2026-10-02T08:00:00Z --end 2026-10-02T09:00:00Z --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			normalizedStatus, err := normalizeTraceStatusCode(statusCode, cmd.Flags().Changed("status-code"))
			if err != nil {
				return err
			}
			minDurationChanged := cmd.Flags().Changed("min-duration")
			if minDurationChanged && minDuration <= 0 {
				return fmt.Errorf("--min-duration must be greater than zero. Try: otel-desktop-viewer traces --min-duration 500ms --all-time")
			}
			endpoint := resolveCommandEndpoint(cmd, options.Endpoint)
			window, err := resolveTelemetryWindowForCommand(cmd.Context(), client, endpoint, options, telemetryWindowFlagsFromCommand(cmd, false), now(), latestScopeTraces)
			if err != nil {
				return err
			}
			if normalizedStatus != "" {
				window.Query.ExtraConditions = append(window.Query.ExtraConditions, telemetryFieldCondition("cli-status-code", "statusCode", "=", normalizedStatus))
			}
			if minDuration > 0 {
				window.Query.ExtraConditions = append(window.Query.ExtraConditions, telemetryFieldCondition("cli-min-duration", "duration", ">=", strconv.FormatInt(minDuration.Nanoseconds(), 10)))
			}
			hasFilter := options.Service != "" || normalizedStatus != "" || minDurationChanged
			fields := traceSummaryFields
			if hasFilter {
				fields = filteredTraceSummaryFields
			}
			result, err := requestTelemetrySearch(cmd.Context(), client, endpoint, "searchTraceSummaries", window.Query, fields)
			if err != nil {
				return err
			}
			if hasFilter && !jsonOutput {
				matchColumn := slices.Index(fields, "matchedSpans")
				traceColumn := slices.Index(fields, "traceID")
				for _, row := range result.Rows {
					row[matchColumn] = matchedSpansForTable(row[traceColumn], row[matchColumn])
				}
				fields = slices.Clone(fields)
				fields[matchColumn] = "matchedSpans (row traceID omitted)"
			}
			if err := writeProjectedSearchResult(cmd.OutOrStdout(), result, fields, jsonOutput); err != nil {
				return err
			}
			maybeWriteTruncationNote(cmd, len(result.Rows), result.Truncated)
			maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, len(result.Rows), latestScopeTraces, hasFilter)
			return nil
		},
	}
	addTelemetrySearchFlags(cmd, &options, &jsonOutput)
	cmd.Flags().StringVar(&statusCode, "status-code", "", "Only traces with spans matching statusCode: Unset, Ok, or Error")
	cmd.Flags().DurationVar(&minDuration, "min-duration", 0, "Only traces with spans at least this duration (e.g. 500ms, 2s)")
	return cmd
}

// Only an exact match makes a nested trace ID redundant. Keep unfamiliar
// fields and any explicit reference that cannot be recovered from the row.
func matchedSpansForTable(owner, value any) any {
	traceID, ok := owner.(string)
	matches, list := value.([]any)
	if !ok || traceID == "" || !list {
		return value
	}
	display := slices.Clone(matches)
	for i, item := range matches {
		match, ok := item.(map[string]any)
		if !ok || match["traceID"] != traceID {
			continue
		}
		entry := maps.Clone(match)
		delete(entry, "traceID")
		display[i] = entry
	}
	return display
}
