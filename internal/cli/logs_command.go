package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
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

type logAggregateResult struct {
	Total     int64               `json:"total"`
	GroupBy   []string            `json:"groupBy"`
	StepNs    *string             `json:"stepNs"`
	Truncated bool                `json:"truncated"`
	Groups    []logAggregateGroup `json:"groups"`
}

type logAggregateGroup struct {
	BucketStart *string           `json:"bucketStart"`
	Values      map[string]string `json:"values"`
	Count       int64             `json:"count"`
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

func parseLogGroupBy(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, part := range parts {
		key := strings.TrimSpace(part)
		if key == "" {
			return nil, fmt.Errorf("--by keys cannot be empty. Try: otel-desktop-viewer logs --by service,severity --all-time")
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	if len(out) > 5 {
		return nil, fmt.Errorf("--by supports at most 5 keys (got %d)", len(out))
	}
	return out, nil
}

func writeLogAggregateResult(out io.Writer, raw json.RawMessage, jsonOutput bool) (logAggregateResult, error) {
	var parsed logAggregateResult
	if jsonOutput {
		_ = decodeExactJSON(raw, &parsed)
		if _, err := out.Write(raw); err != nil {
			return parsed, err
		}
		_, err := io.WriteString(out, "\n")
		return parsed, err
	}
	if err := decodeExactJSON(raw, &parsed); err != nil {
		return parsed, fmt.Errorf("decoding aggregateLogs response: %w", err)
	}
	cols := make([]queryColumn, 0, len(parsed.GroupBy)+2)
	if parsed.StepNs != nil {
		cols = append(cols, queryColumn{Name: "bucketStart"})
	}
	for _, key := range parsed.GroupBy {
		cols = append(cols, queryColumn{Name: key})
	}
	cols = append(cols, queryColumn{Name: "count"})

	rows := make([][]any, 0, len(parsed.Groups))
	for _, g := range parsed.Groups {
		row := make([]any, 0, len(cols))
		if parsed.StepNs != nil {
			b := ""
			if g.BucketStart != nil {
				b = *g.BucketStart
			}
			row = append(row, b)
		}
		for _, key := range parsed.GroupBy {
			row = append(row, g.Values[key])
		}
		row = append(row, strconv.FormatInt(g.Count, 10))
		rows = append(rows, row)
	}
	if _, err := io.WriteString(out, formatQueryColumns(queryResult{
		Columns: cols,
		Rows:    rows,
	})); err != nil {
		return parsed, err
	}
	_, err := fmt.Fprintf(out, "\nTotal: %d\n", parsed.Total)
	return parsed, err
}

func newLogsCommand(client *http.Client, now func() time.Time) *cobra.Command {
	options := telemetrySearchOptions{}
	var severity string
	var body string
	var traceIDRaw string
	var spanIDRaw string
	var whereRaw []string
	var by string
	var countOnly bool
	var step time.Duration
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "logs",
		Short: "🪵 Search logs in a running viewer",
		Long: "🪵 Search existing log summaries or count grouped logs in the running viewer. " +
			"The default window is the last hour (or all stored time with --trace-id or --span-id), and output uses aligned columns unless --json is set. " +
			"Filter by --service, --severity, --body, --trace-id, --span-id, or --where key=value, and aggregate with --count, --by, or --step.",
		Example: "  otel-desktop-viewer logs\n" +
			"  otel-desktop-viewer logs --service checkout --severity ERROR --body timeout --anchor latest\n" +
			"  otel-desktop-viewer logs --trace-id 0123456789abcdef0123456789abcdef\n" +
			"  otel-desktop-viewer logs --where http.route=/orders --by service,severity --all-time\n" +
			"  otel-desktop-viewer logs --severity ERROR --by service --step 5m --anchor latest --since 30m\n" +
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
			var traceID, spanID string
			var err error
			if cmd.Flags().Changed("trace-id") {
				traceID, err = normalizeTraceID(strings.TrimSpace(traceIDRaw))
				if err != nil {
					return err
				}
			}
			if cmd.Flags().Changed("span-id") {
				spanID, err = normalizeSpanID(strings.TrimSpace(spanIDRaw))
				if err != nil {
					return err
				}
			}
			whereSpecs, err := parseTelemetryWhere(whereRaw, "logs", []string{"log", "resource", "scope"})
			if err != nil {
				return err
			}
			stepChanged := cmd.Flags().Changed("step")
			if stepChanged && step <= 0 {
				return fmt.Errorf("--step must be a positive duration (e.g. --step 5m)")
			}
			groupBy, err := parseLogGroupBy(by)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("by") && len(groupBy) == 0 {
				return fmt.Errorf("--by cannot be empty. Try: otel-desktop-viewer logs --by service,severity --all-time")
			}
			defaultUnbounded := traceID != "" || spanID != ""
			flags := telemetryWindowFlagsFromCommand(cmd, defaultUnbounded)
			if _, err := validateTelemetryWindowOptions(options, flags); err != nil {
				return err
			}

			normalizedSeverity := normalizeLogSeverity(severity)
			endpoint := resolveCommandEndpoint(cmd, options.Endpoint)
			window, err := resolveTelemetryWindowForCommand(cmd.Context(), client, endpoint, options, flags, now(), latestScopeLogs)
			if err != nil {
				return err
			}
			if normalizedSeverity != "" {
				window.Query.ExtraConditions = append(window.Query.ExtraConditions, telemetryFieldCondition("cli-severity", "severityText", "=", normalizedSeverity))
			}
			if body != "" {
				window.Query.ExtraConditions = append(window.Query.ExtraConditions, telemetryFieldCondition("cli-body", "body", "CONTAINS", body))
			}
			if traceID != "" {
				window.Query.ExtraConditions = append(window.Query.ExtraConditions, telemetryFieldCondition("cli-trace-id", "traceId", "=", traceID))
			}
			if spanID != "" {
				window.Query.ExtraConditions = append(window.Query.ExtraConditions, telemetryFieldCondition("cli-span-id", "spanId", "=", spanID))
			}
			for i, spec := range whereSpecs {
				window.Query.ExtraConditions = append(window.Query.ExtraConditions, telemetryWhereCondition(fmt.Sprintf("cli-where-%d", i), "log", spec))
			}
			hasFilter := options.Service != "" || normalizedSeverity != "" || body != "" || traceID != "" || spanID != "" || len(whereSpecs) > 0

			if countOnly || len(groupBy) > 0 || stepChanged {
				params := map[string]any{
					"startTime": window.Query.StartTime,
					"endTime":   window.Query.EndTime,
					"query":     telemetrySearchCriteria("searchLogSummaries", window.Query),
				}
				if cmd.Flags().Changed("limit") {
					params["limit"] = window.Query.Limit
				}
				if len(groupBy) > 0 {
					params["groupBy"] = groupBy
				}
				if stepChanged {
					params["stepNs"] = strconv.FormatInt(step.Nanoseconds(), 10)
				}
				raw, err := requestViewerRPC(cmd.Context(), client, endpoint, "aggregateLogs", params)
				if err != nil {
					return err
				}
				parsed, err := writeLogAggregateResult(cmd.OutOrStdout(), raw, jsonOutput)
				if err != nil {
					return err
				}
				maybeWriteTruncationNote(cmd, len(parsed.Groups), parsed.Truncated)
				if !maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, int(parsed.Total), latestScopeLogs, hasFilter) && parsed.Total == 0 {
					maybeWriteEmptyWhereHint(cmd, client, endpoint, whereSpecs, latestScopeLogs)
				}
				return nil
			}

			result, err := requestTelemetrySearch(cmd.Context(), client, endpoint, "searchLogSummaries", window.Query, logSummaryFields)
			if err != nil {
				return err
			}
			if err := writeTelemetrySearchResult(cmd.OutOrStdout(), result, logSummaryFields, jsonOutput); err != nil {
				return err
			}
			maybeWriteTruncationNote(cmd, len(result.Rows), result.Truncated)
			if !maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, len(result.Rows), latestScopeLogs, hasFilter) && len(result.Rows) == 0 {
				maybeWriteEmptyWhereHint(cmd, client, endpoint, whereSpecs, latestScopeLogs)
			}
			return nil
		},
	}
	addTelemetrySearchFlags(cmd, &options, &jsonOutput)
	cmd.Flags().StringVar(&severity, "severity", "", "Only logs matching severityText (e.g. ERROR, WARN, INFO)")
	cmd.Flags().StringVar(&body, "body", "", "Only logs whose body contains this text")
	cmd.Flags().StringVar(&traceIDRaw, "trace-id", "", "Only logs linked to this 32-hex or UUID trace ID")
	cmd.Flags().StringVar(&spanIDRaw, "span-id", "", "Only logs linked to this 16-hex span ID")
	cmd.Flags().StringArrayVar(&whereRaw, "where", nil, "Filter by attribute key=value (repeatable, prefixes: log., resource., scope.)")
	cmd.Flags().StringVar(&by, "by", "", "Comma-separated fields or attribute keys to group counts by (e.g. service,severity)")
	cmd.Flags().BoolVar(&countOnly, "count", false, "Return exact total count of matching logs instead of log rows")
	cmd.Flags().DurationVar(&step, "step", 0, "Bucket counts by fixed time step (e.g. 1m, 5m)")
	return cmd
}
