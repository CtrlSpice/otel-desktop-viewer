package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
	"github.com/spf13/cobra"
)

const (
	maxMetricGroupByGroups          = viewerquery.MaxMetricGroupByGroups
	maxMetricViewSeriesBucketTables = 10
)

var defaultMetricQuantiles = viewerquery.DefaultMetricQuantiles

type metricWhereCondition = telemetryWhereSpec

type metricSeriesEntry = viewerquery.MetricSeriesEntry

type metricCatalog struct {
	MetricRef     string
	Name          string
	MetricType    string
	Series        []metricSeriesEntry
	ResourceAttrs map[string]string
	ScopeAttrs    map[string]string
	AvailableKeys []string
}

type metricSeriesGroup = viewerquery.MetricSeriesGroup

type metricAggregateGroupRaw struct {
	Group           string          `json:"group"`
	SeriesCount     int             `json:"seriesCount"`
	Aggregate       json.RawMessage `json:"aggregate"`
	ScalarAggregate json.RawMessage `json:"scalarAggregate"`
}

type groupedMetricAggregateJSON struct {
	MetricRef string                    `json:"metricRef"`
	GroupBy   []string                  `json:"groupBy"`
	Groups    []metricAggregateGroupRaw `json:"groups"`
}

type metricAggregateGroupResult struct {
	Group           metricSeriesGroup
	Aggregate       []any
	ScalarAggregate []any
}

func parseMetricWhere(rawValues []string) ([]metricWhereCondition, error) {
	conditions := make([]metricWhereCondition, 0, len(rawValues))
	for _, raw := range rawValues {
		key, _, ok := strings.Cut(raw, "=")
		if !ok || strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("invalid --where %q: use key=value, for example --where status=500", raw)
		}
		specs, err := parseTelemetryWhere([]string{raw}, "metric", []string{"datapoint", "resource", "scope"})
		if err != nil {
			return nil, err
		}
		spec := specs[0]
		conditions = append(conditions, metricWhereCondition{Scope: spec.Scope, Key: spec.Key, Value: spec.Value})
	}
	return conditions, nil
}

func parseMetricGroupBy(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("--by requires comma-separated attribute keys, for example --by route,status")
	}
	parts := strings.Split(raw, ",")
	seen := make(map[string]bool, len(parts))
	keys := make([]string, 0, len(parts))
	for _, part := range parts {
		key := strings.TrimSpace(part)
		if key == "" {
			return nil, fmt.Errorf("invalid --by %q: attribute keys cannot be empty. Try: --by route,status", raw)
		}
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	return keys, nil
}

func dedupeQuantiles(quantiles []float64) []float64 {
	if len(quantiles) <= 1 {
		return quantiles
	}
	seen := make(map[float64]bool, len(quantiles))
	out := make([]float64, 0, len(quantiles))
	for _, q := range quantiles {
		if !seen[q] {
			seen[q] = true
			out = append(out, q)
		}
	}
	return out
}

func parseMetricQuantiles(raw string) ([]float64, error) {
	parts := strings.Split(raw, ",")
	quantiles := make([]float64, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			return nil, fmt.Errorf("--quantiles values must be comma-separated numbers between 0 and 1. Try: --quantiles 0.5,0.95")
		}
		q, err := strconv.ParseFloat(trimmed, 64)
		if err != nil || math.IsNaN(q) || math.IsInf(q, 0) || q < 0 || q > 1 {
			return nil, fmt.Errorf("invalid quantile %q: must be between 0 and 1. Try: --quantiles 0.5,0.95", trimmed)
		}
		quantiles = append(quantiles, q)
	}
	return quantiles, nil
}

func newMetricCommand(client *http.Client, now func() time.Time) *cobra.Command {
	options := telemetrySearchOptions{Limit: telemetryDefaultLimit}
	var seriesRef, quantilesRaw, byRaw string
	var whereRaw []string
	var view, aggregate, metadata, jsonOutput bool
	var buckets int64
	var step time.Duration
	cmd := &cobra.Command{
		Use:   "metric <metric-ref-or-name>",
		Short: "📈 Inspect one Metric, its computed summary, or series datapoints",
		Long: "📈 Compute rates, increases, quantiles, and peaks for a Metric by metricRef or metric name by default. " +
			"Pass --metadata for only the descriptor and series catalogue, --series for raw datapoints, or --aggregate, --where, --by, or --step for filtered or bucketed rollups, bounded by --since/--anchor, --start/--end, or --all-time. " +
			"Naming a metric emitted by multiple services automatically aggregates across services.",
		Example: "  otel-desktop-viewer metric http.server.duration --service checkout --quantiles 0.5,0.95,0.99\n" +
			"  otel-desktop-viewer metric process.memory.usage --anchor latest --since 30m --step 5m\n" +
			"  otel-desktop-viewer metric http.server.duration --where method=GET --by route --all-time\n" +
			"  otel-desktop-viewer metric http.server.duration --aggregate --start 2026-10-02T08:00:00Z --end 2026-10-02T09:00:00Z\n" +
			"  otel-desktop-viewer metric http.server.duration --metadata --json\n" +
			"  otel-desktop-viewer metric http.server.duration --series <series-ref> --json",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage, cmd.SilenceErrors = true, true
			rawTarget := strings.TrimSpace(args[0])
			if rawTarget == "" {
				return fmt.Errorf("metric reference or name cannot be empty")
			}
			if cmd.Flags().Changed("service") && strings.TrimSpace(options.Service) == "" {
				return fmt.Errorf("--service cannot be empty. Try: otel-desktop-viewer metric http.server.duration --service checkout --view")
			}
			windowFlags := telemetryWindowFlagsFromCommand(cmd, true)
			if _, err := validateTelemetryWindowOptions(options, windowFlags); err != nil {
				return err
			}
			stepChanged := cmd.Flags().Changed("step")
			if stepChanged && step <= 0 {
				return fmt.Errorf("--step must be a positive duration (e.g. --step 1m)")
			}
			if stepChanged && cmd.Flags().Changed("buckets") {
				return fmt.Errorf("--step cannot be combined with --buckets")
			}
			if buckets < 0 {
				return fmt.Errorf("--buckets must be non-negative. Try: otel-desktop-viewer metric http.server.duration --view --buckets 10")
			}
			if cmd.Flags().Changed("series") && seriesRef == "" {
				return fmt.Errorf("--series requires a nonempty series reference. Try: otel-desktop-viewer metric %s", rawTarget)
			}

			whereConditions, err := parseMetricWhere(whereRaw)
			if err != nil {
				return err
			}
			var groupByKeys []string
			if cmd.Flags().Changed("by") {
				groupByKeys, err = parseMetricGroupBy(byRaw)
				if err != nil {
					return err
				}
			}
			if seriesRef != "" && len(whereConditions) > 0 {
				return fmt.Errorf("--where cannot be combined with --series. Try: otel-desktop-viewer metric %s --where key=value --view", rawTarget)
			}
			if seriesRef != "" && len(groupByKeys) > 0 {
				return fmt.Errorf("--by cannot be combined with --series. Try: otel-desktop-viewer metric %s --by key --view", rawTarget)
			}

			hasTimeBound := windowFlags.StartChanged || windowFlags.EndChanged || options.AllTime || windowFlags.SinceChanged || windowFlags.AnchorChanged
			hasViewOpt := cmd.Flags().Changed("quantiles") || cmd.Flags().Changed("buckets") || stepChanged || len(whereConditions) > 0 || len(groupByKeys) > 0
			if metadata {
				if aggregate || view || seriesRef != "" || hasViewOpt || hasTimeBound {
					return fmt.Errorf("--metadata cannot be combined with --aggregate, --series, --where, --by, --step, --buckets, --quantiles, or time bounds")
				}
			}
			if !metadata && !aggregate && (hasViewOpt || view || seriesRef == "") {
				view = true
			}
			viewMode := !metadata && (view || aggregate)

			var quantiles []float64
			if cmd.Flags().Changed("quantiles") {
				quantiles, err = parseMetricQuantiles(quantilesRaw)
				if err != nil {
					return err
				}
			} else if viewMode {
				quantiles = defaultMetricQuantiles
			}

			var normalizedSeries string
			if seriesRef != "" {
				normalizedSeries, err = normalizeDetailRef(seriesRef, "series")
				if err != nil {
					return err
				}
			}

			resolvedEndpoint := resolveCommandEndpoint(cmd, options.Endpoint)
			trimmedService := strings.TrimSpace(options.Service)
			windowOpts := options
			windowOpts.Endpoint = resolvedEndpoint
			windowOpts.Service = trimmedService
			window, err := resolveTelemetryWindowForCommand(cmd.Context(), client, resolvedEndpoint, windowOpts, windowFlags, now(), latestScopeMetrics)
			if err != nil {
				return err
			}
			if stepChanged {
				if options.AllTime || window.Query.StartTime == nil || window.Query.EndTime == nil {
					return fmt.Errorf("--step requires a bounded window (--anchor, --since with --start/--end, or --start and --end)")
				}
				spanNs := window.EndNs - window.StartNs
				stepNs := uint64(step.Nanoseconds())
				buckets = viewerquery.ComputeStepBuckets(spanNs, stepNs)
			}

			var ref string
			hasFilter := trimmedService != "" || len(whereConditions) > 0 || normalizedSeries != ""
			if viewMode && trimmedService == "" && seriesRef == "" {
				if parsedRef, refErr := normalizeDetailRef(rawTarget, "metric"); refErr == nil {
					ref = parsedRef
				} else {
					rows, truncated, err := fetchMetricSummaryMatches(cmd, client, resolvedEndpoint, rawTarget, "")
					if err != nil {
						return err
					}
					if len(rows) == 0 {
						return fmt.Errorf("metric %q not found. Run 'otel-desktop-viewer metrics --all-time' to list available metrics", rawTarget)
					}
					distinctServices := countDistinctMetricServices(rows)
					if distinctServices > 1 || hasServiceGroupByKey(groupByKeys) {
						return runCrossServiceMetricAggregate(cmd, client, resolvedEndpoint, rawTarget, whereConditions, groupByKeys, buckets, quantiles, jsonOutput, windowOpts, window, hasFilter)
					}
					if len(rows) == 1 {
						refIdx := slices.Index(metricSummaryFields, "metricRef")
						rawRef, _ := rows[0][refIdx].(string)
						ref, err = normalizeDetailRef(rawRef, "metric")
						if err != nil {
							return err
						}
					} else {
						return formatAmbiguousMetricsError(rawTarget, rows, truncated, false)
					}
				}
			} else {
				ref, err = resolveMetricRef(cmd, client, resolvedEndpoint, rawTarget, trimmedService, !viewMode && trimmedService == "" && seriesRef == "")
				if err != nil {
					return err
				}
			}

			var matchedSeriesRefs []string
			var matchedSubset bool
			if len(whereConditions) > 0 || len(groupByKeys) > 0 {
				catalog, err := fetchMetricSeriesCatalog(cmd.Context(), client, resolvedEndpoint, ref)
				if err != nil {
					return err
				}
				selectedSeries := catalog.Series
				if len(whereConditions) > 0 {
					selectedSeries = filterMetricSeries(catalog, whereConditions)
					if len(selectedSeries) == 0 {
						return noMatchingSeriesError(whereConditions, catalog, rawTarget)
					}
					matchedSubset = len(selectedSeries) < len(catalog.Series)
				}
				if len(groupByKeys) > 0 {
					groups, err := groupMetricSeries(selectedSeries, groupByKeys)
					if err != nil {
						return err
					}
					return runMetricGroupedAggregate(cmd, client, resolvedEndpoint, catalog, groupByKeys, groups, buckets, quantiles, jsonOutput, windowOpts, window, hasFilter)
				}
				matchedSeriesRefs = make([]string, len(selectedSeries))
				for i, entry := range selectedSeries {
					matchedSeriesRefs[i] = entry.SeriesRef
				}
			}

			method := "getMetric"
			params := map[string]any{"metricRef": ref}
			if viewMode {
				params = buildMetricViewParams(ref, window, buckets, quantiles)
				if aggregate {
					method = "getMetricAggregateView"
				} else {
					method = "getMetricView"
					params["sparklineBuckets"] = "0"
				}
				if normalizedSeries != "" {
					params["seriesRefs"] = []string{normalizedSeries}
					params["selectedSeriesRefs"] = []string{normalizedSeries}
				} else if len(matchedSeriesRefs) > 0 {
					params["seriesRefs"] = matchedSeriesRefs
					params["selectedSeriesRefs"] = matchedSeriesRefs
				}
			} else if normalizedSeries != "" {
				method = "getMetricSeries"
				params["seriesRef"] = normalizedSeries
				params["startTime"] = window.Query.StartTime
				params["endTime"] = window.Query.EndTime
			}

			raw, err := requestViewerRPC(cmd.Context(), client, resolvedEndpoint, method, params)
			if err != nil {
				return err
			}
			selectedOnly := normalizedSeries != "" || len(matchedSeriesRefs) > 0 || matchedSubset
			if jsonOutput {
				if _, err = fmt.Fprintln(cmd.OutOrStdout(), string(raw)); err != nil {
					return err
				}
				if viewMode || normalizedSeries != "" {
					if rowCount, ok := metricResultDatapointCount(method, raw, selectedOnly); ok {
						maybeWriteEmptyWindowHint(cmd, client, resolvedEndpoint, windowOpts, window, rowCount, latestScopeMetrics, hasFilter)
					}
				}
				return nil
			}
			var formatted string
			switch method {
			case "getMetricView":
				formatted, err = formatMetricViewResult(raw, selectedOnly)
			case "getMetricAggregateView":
				formatted, err = formatMetricAggregateViewResult(raw, selectedOnly)
			default:
				formatted, err = formatMetricDetail(raw, normalizedSeries != "")
			}
			if err != nil {
				return fmt.Errorf("decode viewer %s result: %w", method, err)
			}
			if _, err = io.WriteString(cmd.OutOrStdout(), formatted); err != nil {
				return err
			}
			if viewMode || normalizedSeries != "" {
				if rowCount, ok := metricResultDatapointCount(method, raw, selectedOnly); ok {
					maybeWriteEmptyWindowHint(cmd, client, resolvedEndpoint, windowOpts, window, rowCount, latestScopeMetrics, hasFilter)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&options.Endpoint, "endpoint", defaultViewerEndpoint, "Viewer HTTP URL")
	cmd.Flags().StringVar(&seriesRef, "series", "", "Series reference from the Metric catalogue")
	cmd.Flags().StringVar(&options.Service, "service", "", "Only match this service when resolving a metric name")
	cmd.Flags().StringArrayVar(&whereRaw, "where", nil, "Filter series by attribute key=value (repeatable, prefixes: datapoint., resource., scope.)")
	cmd.Flags().StringVar(&byRaw, "by", "", "Group aggregate summary by comma-separated attribute keys")
	cmd.Flags().BoolVar(&options.AllTime, "all-time", false, "Inspect all stored time")
	cmd.Flags().BoolVar(&metadata, "metadata", false, "Return only the metric descriptor, attributes, and series catalogue")
	cmd.Flags().BoolVar(&view, "view", false, "Return computed series stats, rates, and buckets")
	_ = cmd.Flags().MarkHidden("view")
	cmd.Flags().BoolVar(&aggregate, "aggregate", false, "Return only the cross-series aggregate summary")
	cmd.Flags().StringVar(&quantilesRaw, "quantiles", "", "Histogram quantiles between 0 and 1 (default 0.5,0.95,0.99)")
	cmd.Flags().Int64Var(&buckets, "buckets", 0, "Target chart bucket count (default 1)")
	cmd.Flags().DurationVar(&step, "step", 0, "Bucket width for time-series summaries (e.g. 1m, 5m), mutually exclusive with --buckets")
	cmd.Flags().DurationVar(&options.Since, "since", 0, "Lookback window (e.g. 15m, 1h)")
	cmd.Flags().StringVar(&options.Anchor, "anchor", telemetryDefaultAnchor, "Anchor for --since: now, latest, now-<duration>, or latest-<duration>")
	cmd.Flags().StringVar(&options.Start, "start", "", "Inclusive RFC3339 start time")
	cmd.Flags().StringVar(&options.End, "end", "", "Inclusive RFC3339 end time")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit JSON")
	return cmd
}

func effectiveMetricBuckets(buckets int64) int64 {
	if buckets == 0 {
		return 1
	}
	return buckets
}

func buildMetricViewParams(metricRef string, window resolvedTelemetryWindow, buckets int64, quantiles []float64) map[string]any {
	bucketText := strconv.FormatInt(effectiveMetricBuckets(buckets), 10)
	params := map[string]any{
		"metricRef":     metricRef,
		"startTime":     window.Query.StartTime,
		"endTime":       window.Query.EndTime,
		"targetBuckets": bucketText,
		"viewBuckets":   bucketText,
		"tzOffsetNs":    "0",
	}
	if len(quantiles) > 0 {
		params["quantiles"] = quantiles
	}
	return params
}

func fetchMetricSummaryMatches(ctxCmd *cobra.Command, client *http.Client, endpoint, rawTarget, service string) ([][]any, bool, error) {
	result, err := requestTelemetrySearch(ctxCmd.Context(), client, endpoint, "searchMetricSummaries", telemetrySearchQuery{
		Service:         service,
		ExtraConditions: []map[string]any{metricNameCondition(rawTarget)},
		Limit:           25,
	}, metricSummaryFields)
	if err != nil {
		return nil, false, err
	}
	return result.Rows, result.Truncated, nil
}

func countDistinctMetricServices(rows [][]any) int {
	serviceIdx := slices.Index(metricSummaryFields, "serviceName")
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		svc, _ := row[serviceIdx].(string)
		seen[svc] = true
	}
	return len(seen)
}

func hasServiceGroupByKey(keys []string) bool {
	return viewerquery.HasServiceGroupByKey(keys)
}

func formatAmbiguousMetricsError(rawTarget string, rows [][]any, truncated, allowViewHint bool) error {
	refIdx := slices.Index(metricSummaryFields, "metricRef")
	serviceIdx := slices.Index(metricSummaryFields, "serviceName")
	choices := make([]string, 0, len(rows))
	for _, row := range rows {
		ref, _ := row[refIdx].(string)
		svc, _ := row[serviceIdx].(string)
		if svc == "" {
			choices = append(choices, ref)
		} else {
			choices = append(choices, fmt.Sprintf("%s=%s", svc, ref))
		}
	}
	suffix := ""
	if truncated {
		suffix = ", ..."
	}
	if allowViewHint && countDistinctMetricServices(rows) > 1 {
		return fmt.Errorf("metric %q matches multiple metrics (%s%s). Pass --view to aggregate across services, --service <name>, or a specific metricRef", rawTarget, strings.Join(choices, ", "), suffix)
	}
	return fmt.Errorf("metric %q matches multiple metrics (%s%s). Pass --service <name> or a specific metricRef", rawTarget, strings.Join(choices, ", "), suffix)
}

func resolveMetricRef(ctxCmd *cobra.Command, client *http.Client, endpoint, rawTarget, service string, allowViewHint bool) (string, error) {
	if ref, err := normalizeDetailRef(rawTarget, "metric"); err == nil {
		return ref, nil
	}
	rows, truncated, err := fetchMetricSummaryMatches(ctxCmd, client, endpoint, rawTarget, service)
	if err != nil {
		return "", err
	}
	refIdx := slices.Index(metricSummaryFields, "metricRef")
	switch len(rows) {
	case 0:
		if service != "" {
			return "", fmt.Errorf("metric %q not found for service %q. Run 'otel-desktop-viewer metrics --all-time' to list available metrics", rawTarget, service)
		}
		return "", fmt.Errorf("metric %q not found. Run 'otel-desktop-viewer metrics --all-time' to list available metrics", rawTarget)
	case 1:
		ref, _ := rows[0][refIdx].(string)
		return normalizeDetailRef(ref, "metric")
	default:
		return "", formatAmbiguousMetricsError(rawTarget, rows, truncated, allowViewHint)
	}
}

func runCrossServiceMetricAggregate(
	cmd *cobra.Command,
	client *http.Client,
	endpoint string,
	name string,
	whereConditions []metricWhereCondition,
	groupByKeys []string,
	buckets int64,
	quantiles []float64,
	jsonOutput bool,
	windowOpts telemetrySearchOptions,
	window resolvedTelemetryWindow,
	hasFilter bool,
) error {
	params := map[string]any{
		"name":          name,
		"startTime":     window.Query.StartTime,
		"endTime":       window.Query.EndTime,
		"targetBuckets": strconv.FormatInt(effectiveMetricBuckets(buckets), 10),
		"tzOffsetNs":    "0",
	}
	if len(whereConditions) > 0 {
		params["where"] = viewerquery.MetricWhereMap(whereConditions)
	}
	if len(groupByKeys) > 0 {
		params["groupBy"] = groupByKeys
	}
	if len(quantiles) > 0 {
		params["quantiles"] = quantiles
	}

	raw, err := requestViewerRPC(cmd.Context(), client, endpoint, "getCrossServiceMetricAggregate", params)
	if err != nil {
		return err
	}
	if jsonOutput {
		if _, err = fmt.Fprintln(cmd.OutOrStdout(), string(raw)); err != nil {
			return err
		}
		if rowCount, ok := metricResultDatapointCount("getCrossServiceMetricAggregate", raw, false); ok {
			maybeWriteEmptyWindowHint(cmd, client, endpoint, windowOpts, window, rowCount, latestScopeMetrics, hasFilter)
		}
		return nil
	}
	formatted, err := formatCrossServiceMetricAggregate(raw)
	if err != nil {
		return fmt.Errorf("decode viewer getCrossServiceMetricAggregate result: %w", err)
	}
	if _, err = io.WriteString(cmd.OutOrStdout(), formatted); err != nil {
		return err
	}
	if rowCount, ok := metricResultDatapointCount("getCrossServiceMetricAggregate", raw, false); ok {
		maybeWriteEmptyWindowHint(cmd, client, endpoint, windowOpts, window, rowCount, latestScopeMetrics, hasFilter)
	}
	return nil
}
