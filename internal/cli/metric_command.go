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

	"github.com/spf13/cobra"
)

func parseMetricQuantiles(raw string) ([]float64, error) {
	parts := strings.Split(raw, ",")
	quantiles := make([]float64, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			return nil, fmt.Errorf("--quantiles values must be comma-separated numbers between 0 and 1")
		}
		q, err := strconv.ParseFloat(trimmed, 64)
		if err != nil || math.IsNaN(q) || math.IsInf(q, 0) || q < 0 || q > 1 {
			return nil, fmt.Errorf("invalid quantile %q: must be between 0 and 1", trimmed)
		}
		quantiles = append(quantiles, q)
	}
	return quantiles, nil
}

func newMetricCommand(client *http.Client) *cobra.Command {
	var endpoint, seriesRef, service, start, end, quantilesRaw string
	var view, aggregate, allTime, jsonOutput bool
	var buckets int64
	cmd := &cobra.Command{
		Use:   "metric <metric-ref-or-name>",
		Short: "📈 Inspect one Metric, its series datapoints, or computed views",
		Long: "📈 Inspect a Metric descriptor and series catalogue by metricRef or metric name. " +
			"Pass --series for datapoints, or --view or --aggregate for computed rates and quantiles, bounded by --start, --end, or --all-time.",
		Example: "  otel-desktop-viewer metric http.server.duration --service checkout --view\n" +
			"  otel-desktop-viewer metric 018f0000-0000-7000-8000-000000000001\n" +
			"  otel-desktop-viewer metric 018f0000-0000-7000-8000-000000000001 --series 018f0000-0000-7000-8000-000000000002 --start 2026-10-07T08:00:00Z --end 2026-10-07T09:00:00Z --json\n" +
			"  otel-desktop-viewer metric 018f0000-0000-7000-8000-000000000001 --view --quantiles 0.5,0.95",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage, cmd.SilenceErrors = true, true
			rawTarget := strings.TrimSpace(args[0])
			if rawTarget == "" {
				return fmt.Errorf("metric reference or name cannot be empty")
			}
			if cmd.Flags().Changed("service") && strings.TrimSpace(service) == "" {
				return fmt.Errorf("--service cannot be empty")
			}
			if allTime && (cmd.Flags().Changed("start") || cmd.Flags().Changed("end")) {
				return fmt.Errorf("--all-time cannot be combined with --start or --end")
			}
			if buckets < 0 {
				return fmt.Errorf("--buckets must be non-negative")
			}
			if cmd.Flags().Changed("series") && seriesRef == "" {
				return fmt.Errorf("--series requires a nonempty series reference")
			}

			hasTimeBound := cmd.Flags().Changed("start") || cmd.Flags().Changed("end") || allTime
			hasViewOpt := cmd.Flags().Changed("quantiles") || cmd.Flags().Changed("buckets")
			if !view && !aggregate && (hasViewOpt || (hasTimeBound && seriesRef == "")) {
				view = true
			}
			viewMode := view || aggregate

			var quantiles []float64
			var err error
			if cmd.Flags().Changed("quantiles") {
				quantiles, err = parseMetricQuantiles(quantilesRaw)
				if err != nil {
					return err
				}
			}

			var normalizedSeries string
			if seriesRef != "" {
				normalizedSeries, err = normalizeDetailRef(seriesRef, "series")
				if err != nil {
					return err
				}
			}

			bounds := map[string]*uint64{"start": nil, "end": nil}
			for _, bound := range []struct{ flag, value string }{{"start", start}, {"end", end}} {
				if cmd.Flags().Changed(bound.flag) {
					value, err := parseTelemetryTime(bound.value, "--"+bound.flag)
					if err != nil {
						return err
					}
					bounds[bound.flag] = value
				}
			}
			if bounds["start"] != nil && bounds["end"] != nil && *bounds["start"] > *bounds["end"] {
				return fmt.Errorf("--start must not be after --end")
			}

			resolvedEndpoint := resolveCommandEndpoint(cmd, endpoint)
			ref, err := resolveMetricRef(cmd, client, resolvedEndpoint, rawTarget, strings.TrimSpace(service))
			if err != nil {
				return err
			}

			method := "getMetric"
			params := map[string]any{"metricRef": ref}
			if viewMode {
				if view {
					method = "getMetricView"
					params["sparklineBuckets"] = "0"
				} else {
					method = "getMetricAggregateView"
				}
				for _, flag := range []string{"start", "end"} {
					params[flag+"Time"] = nil
					if !allTime && bounds[flag] != nil {
						params[flag+"Time"] = telemetryDecimalString(*bounds[flag])
					}
				}
				effectiveBuckets := buckets
				if effectiveBuckets == 0 {
					effectiveBuckets = 1
				}
				bucketText := strconv.FormatInt(effectiveBuckets, 10)
				params["targetBuckets"] = bucketText
				params["viewBuckets"] = bucketText
				params["tzOffsetNs"] = "0"
				if normalizedSeries != "" {
					params["seriesRefs"] = []string{normalizedSeries}
					params["selectedSeriesRefs"] = []string{normalizedSeries}
				}
				if len(quantiles) > 0 {
					params["quantiles"] = quantiles
				}
			} else if normalizedSeries != "" {
				method = "getMetricSeries"
				params["seriesRef"] = normalizedSeries
				for _, flag := range []string{"start", "end"} {
					params[flag+"Time"] = nil
					if !allTime && bounds[flag] != nil {
						params[flag+"Time"] = telemetryDecimalString(*bounds[flag])
					}
				}
			}

			raw, err := requestViewerRPC(cmd.Context(), client, resolvedEndpoint, method, params)
			if err != nil {
				return err
			}
			if jsonOutput {
				_, err = fmt.Fprintln(cmd.OutOrStdout(), string(raw))
				return err
			}
			var formatted string
			switch method {
			case "getMetricView":
				formatted, err = formatMetricViewResult(raw)
			case "getMetricAggregateView":
				formatted, err = formatMetricAggregateViewResult(raw, normalizedSeries != "")
			default:
				formatted, err = formatMetricDetail(raw, normalizedSeries != "")
			}
			if err != nil {
				return fmt.Errorf("decode viewer %s result: %w", method, err)
			}
			_, err = io.WriteString(cmd.OutOrStdout(), formatted)
			return err
		},
	}
	cmd.Flags().StringVar(&endpoint, "endpoint", defaultViewerEndpoint, "Viewer HTTP URL")
	cmd.Flags().StringVar(&seriesRef, "series", "", "Series reference from the Metric catalogue")
	cmd.Flags().StringVar(&service, "service", "", "Only match this service when resolving a metric name")
	cmd.Flags().BoolVar(&allTime, "all-time", false, "Inspect all stored time")
	cmd.Flags().BoolVar(&view, "view", false, "Return computed series stats, rates, and buckets")
	cmd.Flags().BoolVar(&aggregate, "aggregate", false, "Return only the cross-series aggregate view")
	cmd.Flags().StringVar(&quantilesRaw, "quantiles", "", "Histogram quantiles between 0 and 1 (e.g. 0.5,0.95)")
	cmd.Flags().Int64Var(&buckets, "buckets", 0, "Target chart bucket count (default 1 in view modes)")
	cmd.Flags().StringVar(&start, "start", "", "Inclusive RFC3339 start time")
	cmd.Flags().StringVar(&end, "end", "", "Inclusive RFC3339 end time")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit JSON")
	return cmd
}

func resolveMetricRef(ctxCmd *cobra.Command, client *http.Client, endpoint, rawTarget, service string) (string, error) {
	if ref, err := normalizeDetailRef(rawTarget, "metric"); err == nil {
		return ref, nil
	}
	result, err := requestTelemetrySearch(ctxCmd.Context(), client, endpoint, "searchMetricSummaries", telemetrySearchQuery{
		Service:         service,
		ExtraConditions: []map[string]any{metricNameCondition(rawTarget)},
		Limit:           25,
	}, metricSummaryFields)
	if err != nil {
		return "", err
	}
	refIdx := slices.Index(metricSummaryFields, "metricRef")
	serviceIdx := slices.Index(metricSummaryFields, "serviceName")
	switch len(result.Rows) {
	case 0:
		if service != "" {
			return "", fmt.Errorf("metric %q not found for service %q. Run 'otel-desktop-viewer metrics --all-time' to list available metrics", rawTarget, service)
		}
		return "", fmt.Errorf("metric %q not found. Run 'otel-desktop-viewer metrics --all-time' to list available metrics", rawTarget)
	case 1:
		ref, _ := result.Rows[0][refIdx].(string)
		return normalizeDetailRef(ref, "metric")
	default:
		choices := make([]string, 0, len(result.Rows))
		for _, row := range result.Rows {
			ref, _ := row[refIdx].(string)
			svc, _ := row[serviceIdx].(string)
			if svc == "" {
				choices = append(choices, ref)
			} else {
				choices = append(choices, fmt.Sprintf("%s=%s", svc, ref))
			}
		}
		suffix := ""
		if result.Truncated {
			suffix = ", ..."
		}
		return "", fmt.Errorf("metric %q matches multiple series groups (%s%s). Pass --service <name> or a specific metricRef", rawTarget, strings.Join(choices, ", "), suffix)
	}
}

func formatMetricDetail(raw json.RawMessage, seriesSelected bool) (string, error) {
	var document map[string]any
	if err := decodeExactJSON(raw, &document); err != nil {
		return "", err
	}
	if err := validateMetricDetail(document, seriesSelected); err != nil {
		return "", err
	}
	kind := document["metricType"].(string)
	resource := document["resource"].(map[string]any)
	scope := document["scope"].(map[string]any)
	fields := []string{"metricRef", "name", "description", "unit", "metricType"}
	switch kind {
	case "Sum":
		fields = append(fields, "aggregationTemporalityCode", "isMonotonic")
	case "Histogram", "ExponentialHistogram":
		fields = append(fields, "aggregationTemporalityCode")
	}
	output := "METRIC\n" + detailTable(fields, [][]any{detailFieldValues(document, fields)}) +
		"\nMETADATA\n" + formatDetailAttributes(document["metadata"].([]any)) +
		"\nRESOURCE\n" + detailTable([]string{"schemaURL", "droppedAttributesCount"}, [][]any{{resource["schemaUrl"], resource["droppedAttributesCount"]}}) +
		"\nRESOURCE ATTRIBUTES\n" + formatDetailAttributes(resource["attributes"].([]any)) +
		"\nSCOPE\n" + detailTable([]string{"name", "version", "schemaURL", "droppedAttributesCount"}, [][]any{{scope["name"], scope["version"], scope["schemaUrl"], scope["droppedAttributesCount"]}}) +
		"\nSCOPE ATTRIBUTES\n" + formatDetailAttributes(scope["attributes"].([]any))
	if !seriesSelected {
		columns := []string{"seriesRef", "attributes", "datapointCount", "firstDatapointTimestamp", "lastDatapointTimestamp"}
		series := document["series"].([]any)
		rows := make([][]any, len(series))
		for i, value := range series {
			entry := value.(map[string]any)
			rows[i] = detailFieldValues(entry, columns)
			rows[i][1] = detailAttributeDocuments(entry["attributes"].([]any))
		}
		return output + fmt.Sprintf("\nSERIES (%d; counts and timestamp bounds are computed)\n", len(rows)) +
			detailTable(columns, rows), nil
	}
	columns := []string{"datapointRef", "timestamp", "startTime", "flags"}
	switch kind {
	case "Gauge", "Sum":
		columns = append(columns, "valueType", "intValue", "doubleValue")
	case "Histogram":
		columns = append(columns, "count", "sum", "min", "max", "bucketCounts", "explicitBounds")
	case "ExponentialHistogram":
		columns = append(columns, "count", "sum", "min", "max", "scale", "zeroCount", "zeroThreshold", "positive", "negative")
	}
	columns = append(columns, "exemplars")
	datapoints := document["datapoints"].([]any)
	rows := make([][]any, len(datapoints))
	for pointIndex, value := range datapoints {
		point := value.(map[string]any)
		row := make([]any, len(columns))
		for i, column := range columns {
			value, ok := point[column]
			if !ok {
				value = "(absent)"
			}
			switch column {
			case "exemplars":
				value = detailExemplarDocuments(value.([]any))
			case "positive", "negative":
				bucket := value.(map[string]any)
				value = map[string]any{"offset": bucket["offset"], "bucketCounts": bucket["bucketCounts"]}
			}
			row[i] = value
		}
		rows[pointIndex] = row
	}
	return output + "\nSERIES\n" + detailTable([]string{"seriesRef"}, [][]any{{document["seriesRef"]}}) +
		"\nDATAPOINT ATTRIBUTES\n" + formatDetailAttributes(document["attributes"].([]any)) +
		fmt.Sprintf("\nDATAPOINTS (%d; special doubles and negative zero use IEEE-754 bit strings)\n", len(rows)) + detailTable(columns, rows), nil
}

func formatMetricViewResult(raw json.RawMessage) (string, error) {
	var doc map[string]any
	if err := decodeExactJSON(raw, &doc); err != nil {
		return "", err
	}
	if err := checkDetailFields(doc, map[string]func(any) bool{
		"metricRef": detailRef, "name": detailString, "unit": detailString, "metricType": detailString,
	}); err != nil {
		return "", err
	}
	timeseries, ok := doc["timeseries"].([]any)
	if !ok {
		return "", fmt.Errorf("missing or invalid timeseries")
	}

	metricFields := []string{"metricRef", "name", "metricType", "unit", "datapointCount", "lastSeenNs"}
	out := "METRIC\n" + detailTable(metricFields, [][]any{detailFieldValues(doc, metricFields)})

	seriesRows := make([][]any, 0, len(timeseries))
	for _, entry := range timeseries {
		ts, ok := entry.(map[string]any)
		if !ok {
			return "", fmt.Errorf("invalid timeseries entry")
		}
		stats, _ := ts["stats"].(map[string]any)
		rateStats, _ := ts["rateStats"].(map[string]any)
		seriesRows = append(seriesRows, []any{
			ts["seriesRef"],
			ts["datapointCount"],
			stats["count"],
			stats["min"],
			stats["avg"],
			stats["max"],
			stats["sum"],
			rateStats["min"],
			rateStats["avg"],
			rateStats["max"],
			ts["labelPreviews"],
		})
	}
	out += fmt.Sprintf("\nSERIES (%d)\n", len(seriesRows)) +
		detailTable([]string{"seriesRef", "datapoints", "count", "min", "avg", "max", "sum", "rateMin", "rateAvg", "rateMax", "labels"}, seriesRows)

	for _, entry := range timeseries {
		ts := entry.(map[string]any)
		ref, _ := ts["seriesRef"].(string)
		if views, ok := ts["views"].([]any); ok && len(views) > 0 {
			out += formatScalarBucketsSection(fmt.Sprintf("\nSERIES VIEWS (%s)\n", ref), views)
		} else if dps, ok := ts["datapoints"].([]any); ok && len(dps) > 0 {
			if kind, _ := doc["metricType"].(string); kind == "Histogram" || kind == "ExponentialHistogram" {
				out += formatHistogramBucketsSection(fmt.Sprintf("\nSERIES BUCKETS (%s)\n", ref), dps)
			}
		}
	}

	out += formatAggregateSections(doc, false)
	return out, nil
}

func formatMetricAggregateViewResult(raw json.RawMessage, selectedOnly bool) (string, error) {
	var doc map[string]any
	if err := decodeExactJSON(raw, &doc); err != nil {
		return "", err
	}
	_, hasAgg := doc["aggregate"]
	_, hasScalar := doc["scalarAggregate"]
	if !hasAgg || !hasScalar {
		return "", fmt.Errorf("expected aggregate and scalarAggregate fields")
	}
	out := formatAggregateSections(doc, selectedOnly)
	if out == "" {
		return "AGGREGATE\n(empty)\n", nil
	}
	return strings.TrimPrefix(out, "\n"), nil
}

func formatAggregateSections(doc map[string]any, selectedOnly bool) string {
	var out strings.Builder
	if agg, ok := doc["aggregate"].([]any); ok && len(agg) > 0 {
		out.WriteString(formatHistogramBucketsSection("\nHISTOGRAM AGGREGATE\n", agg))
	}
	if scalarAgg, ok := doc["scalarAggregate"].(map[string]any); ok {
		poolKey := "all"
		if selectedOnly {
			poolKey = "selected"
		}
		if buckets, ok := scalarAgg[poolKey].([]any); ok && len(buckets) > 0 {
			out.WriteString(formatScalarBucketsSection("\nSCALAR AGGREGATE\n", buckets))
		}
	}
	return out.String()
}

func formatScalarBucketsSection(heading string, buckets []any) string {
	cols := []string{"bucketStart", "sampleCount", "sum", "avg", "rate", "slope", "hasReset"}
	rows := make([][]any, 0, len(buckets))
	for _, item := range buckets {
		if entry, ok := item.(map[string]any); ok {
			rows = append(rows, detailFieldValues(entry, cols))
		}
	}
	return heading + detailTable(cols, rows)
}

func formatHistogramBucketsSection(heading string, buckets []any) string {
	cols := []string{"timestamp", "count", "sum", "min", "max", "quantiles"}
	rows := make([][]any, 0, len(buckets))
	for _, item := range buckets {
		if entry, ok := item.(map[string]any); ok {
			rows = append(rows, detailFieldValues(entry, cols))
		}
	}
	return heading + detailTable(cols, rows)
}
