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
	"traceId",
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

func resolveTraceStatus(status string, statusChanged bool, legacy string, legacyChanged bool) (string, error) {
	if !statusChanged && !legacyChanged {
		return "", nil
	}
	var normalizedStatus, normalizedLegacy string
	var err error
	if statusChanged {
		normalizedStatus, err = normalizeTraceStatus("--status", status)
		if err != nil {
			return "", err
		}
	}
	if legacyChanged {
		normalizedLegacy, err = normalizeTraceStatus("--status-code", legacy)
		if err != nil {
			return "", err
		}
	}
	if statusChanged && legacyChanged && normalizedStatus != normalizedLegacy {
		return "", fmt.Errorf("cannot combine --status and --status-code: use --status <Unset|Ok|Error>")
	}
	if statusChanged {
		return normalizedStatus, nil
	}
	return normalizedLegacy, nil
}

func normalizeTraceStatus(flagName, value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "unset":
		return "Unset", nil
	case "ok":
		return "Ok", nil
	case "error":
		return "Error", nil
	default:
		return "", fmt.Errorf("invalid %s %q: use Unset, Ok, or Error. Try: otel-desktop-viewer traces --status Error --all-time", flagName, value)
	}
}

func newTracesCommand(client *http.Client, now func() time.Time) *cobra.Command {
	options := telemetrySearchOptions{}
	var status string
	var legacyStatusCode string
	var name string
	var whereRaw []string
	var minDuration time.Duration
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "traces",
		Short: "🧵 Search traces in a running viewer",
		Long: "🧵 Search existing trace summaries in the running viewer. " +
			"The default window is the last hour, and output uses aligned columns unless --json is set. " +
			"Filter by --service, --name, --status, --min-duration, or --where key=value (which adds matchedSpans to table output).",
		Example: "  otel-desktop-viewer traces\n" +
			"  otel-desktop-viewer traces --service checkout --status Error --min-duration 500ms --anchor latest\n" +
			"  otel-desktop-viewer traces --name \"POST /checkout\" --where http.response.status_code=500 --all-time\n" +
			"  otel-desktop-viewer traces --start 2026-10-02T08:00:00Z --end 2026-10-02T09:00:00Z --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			normalizedStatus, err := resolveTraceStatus(
				status,
				cmd.Flags().Changed("status"),
				legacyStatusCode,
				cmd.Flags().Changed("status-code"),
			)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("name") && strings.TrimSpace(name) == "" {
				return fmt.Errorf("--name cannot be empty. Try: otel-desktop-viewer traces --name \"POST /checkout\" --all-time")
			}
			minDurationChanged := cmd.Flags().Changed("min-duration")
			if minDurationChanged && minDuration <= 0 {
				return fmt.Errorf("--min-duration must be greater than zero. Try: otel-desktop-viewer traces --min-duration 500ms --all-time")
			}
			whereSpecs, err := parseTelemetryWhere(whereRaw, "traces", []string{"span", "event", "link", "resource", "scope"})
			if err != nil {
				return err
			}
			flags := telemetryWindowFlagsFromCommand(cmd, false)
			if _, err := validateTelemetryWindowOptions(options, flags); err != nil {
				return err
			}
			endpoint := resolveCommandEndpoint(cmd, options.Endpoint)
			window, err := resolveTelemetryWindowForCommand(cmd.Context(), client, endpoint, options, flags, now(), latestScopeTraces)
			if err != nil {
				return err
			}
			if name != "" {
				window.Query.ExtraConditions = append(window.Query.ExtraConditions, telemetryFieldCondition("cli-span-name", "name", "=", name))
			}
			if normalizedStatus != "" {
				window.Query.ExtraConditions = append(window.Query.ExtraConditions, telemetryFieldCondition("cli-status-code", "statusCode", "=", normalizedStatus))
			}
			if minDuration > 0 {
				window.Query.ExtraConditions = append(window.Query.ExtraConditions, telemetryFieldCondition("cli-min-duration", "duration", ">=", strconv.FormatInt(minDuration.Nanoseconds(), 10)))
			}
			for i, spec := range whereSpecs {
				window.Query.ExtraConditions = append(window.Query.ExtraConditions, telemetryWhereCondition(fmt.Sprintf("cli-where-%d", i), "span", spec))
			}
			hasFilter := options.Service != "" || name != "" || normalizedStatus != "" || minDurationChanged || len(whereSpecs) > 0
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
				traceColumn := slices.Index(fields, "traceId")
				for _, row := range result.Rows {
					row[matchColumn] = matchedSpansForTable(row[traceColumn], row[matchColumn])
				}
				fields = slices.Clone(fields)
				fields[matchColumn] = "matchedSpans (row traceId omitted)"
			}
			if err := writeProjectedSearchResult(cmd.OutOrStdout(), result, fields, jsonOutput); err != nil {
				return err
			}
			maybeWriteTruncationNote(cmd, len(result.Rows), result.Truncated)
			if !maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, len(result.Rows), latestScopeTraces, hasFilter) && len(result.Rows) == 0 {
				maybeWriteEmptyWhereHint(cmd, client, endpoint, whereSpecs, latestScopeTraces)
			}
			return nil
		},
	}
	addTelemetrySearchFlags(cmd, &options, &jsonOutput)
	cmd.Flags().StringVar(&name, "name", "", "Only traces with spans matching this name")
	cmd.Flags().StringVar(&status, "status", "", "Only traces with spans matching status: Unset, Ok, or Error")
	cmd.Flags().StringVar(&legacyStatusCode, "status-code", "", "Deprecated alias for --status")
	_ = cmd.Flags().MarkHidden("status-code")
	cmd.Flags().DurationVar(&minDuration, "min-duration", 0, "Only traces with spans at least this duration (e.g. 500ms, 2s)")
	cmd.Flags().StringArrayVar(&whereRaw, "where", nil, "Filter by attribute key=value (repeatable, prefixes: span., resource., scope., event., link.)")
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
		if !ok || match["traceId"] != traceID {
			continue
		}
		entry := maps.Clone(match)
		delete(entry, "traceId")
		display[i] = entry
	}
	return display
}
