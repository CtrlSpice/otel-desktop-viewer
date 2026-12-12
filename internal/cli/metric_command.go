package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

const (
	maxMetricGroupByGroups          = 50
	maxMetricViewSeriesBucketTables = 10
)

var defaultMetricQuantiles = []float64{0.5, 0.95, 0.99}

type metricWhereCondition struct {
	Key   string
	Value string
}

type metricSeriesEntry struct {
	SeriesRef string
	Attrs     map[string]string
}

type metricCatalog struct {
	MetricRef     string
	Name          string
	MetricType    string
	Series        []metricSeriesEntry
	AvailableKeys []string
}

type metricSeriesGroup struct {
	Label      string
	Tuple      []string
	SeriesRefs []string
}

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
		key, value, ok := strings.Cut(raw, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, fmt.Errorf("invalid --where %q: use key=value, for example --where status=500", raw)
		}
		conditions = append(conditions, metricWhereCondition{Key: key, Value: value})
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

func newMetricCommand(client *http.Client) *cobra.Command {
	var endpoint, seriesRef, service, start, end, quantilesRaw, byRaw string
	var whereRaw []string
	var view, aggregate, allTime, jsonOutput bool
	var buckets int64
	cmd := &cobra.Command{
		Use:   "metric <metric-ref-or-name>",
		Short: "📈 Inspect one Metric, its series datapoints, or computed views",
		Long: "📈 Inspect a Metric descriptor and series catalogue by metricRef or metric name. " +
			"Pass --series for datapoints, or --view, --aggregate, --where, or --by for computed rates, increases, and quantiles, bounded by --start, --end, or --all-time.",
		Example: "  otel-desktop-viewer metric http.server.duration --service checkout --view --quantiles 0.5,0.95,0.99\n" +
			"  otel-desktop-viewer metric http.server.duration --where method=GET --by route --all-time\n" +
			"  otel-desktop-viewer metric http.server.duration --aggregate --start 2026-10-02T08:00:00Z --end 2026-10-02T09:00:00Z\n" +
			"  otel-desktop-viewer metric http.server.duration --series <series-ref> --json",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage, cmd.SilenceErrors = true, true
			rawTarget := strings.TrimSpace(args[0])
			if rawTarget == "" {
				return fmt.Errorf("metric reference or name cannot be empty")
			}
			if cmd.Flags().Changed("service") && strings.TrimSpace(service) == "" {
				return fmt.Errorf("--service cannot be empty. Try: otel-desktop-viewer metric http.server.duration --service checkout --view")
			}
			if allTime && (cmd.Flags().Changed("start") || cmd.Flags().Changed("end")) {
				return fmt.Errorf("--all-time cannot be combined with --start or --end. Try: otel-desktop-viewer metric http.server.duration --all-time")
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

			hasTimeBound := cmd.Flags().Changed("start") || cmd.Flags().Changed("end") || allTime
			hasViewOpt := cmd.Flags().Changed("quantiles") || cmd.Flags().Changed("buckets") || len(whereConditions) > 0 || len(groupByKeys) > 0
			if !view && !aggregate && (hasViewOpt || (hasTimeBound && seriesRef == "")) {
				view = true
			}
			viewMode := view || aggregate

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
				return fmt.Errorf("--start must not be after --end. Try: otel-desktop-viewer metric %s --start 2026-10-02T08:00:00Z --end 2026-10-02T09:00:00Z", rawTarget)
			}

			resolvedEndpoint := resolveCommandEndpoint(cmd, endpoint)
			ref, err := resolveMetricRef(cmd, client, resolvedEndpoint, rawTarget, strings.TrimSpace(service))
			if err != nil {
				return err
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
					selectedSeries = filterMetricSeries(catalog.Series, whereConditions)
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
					return runMetricGroupedAggregate(cmd, client, resolvedEndpoint, catalog, groupByKeys, groups, bounds, allTime, buckets, quantiles, jsonOutput)
				}
				matchedSeriesRefs = make([]string, len(selectedSeries))
				for i, entry := range selectedSeries {
					matchedSeriesRefs[i] = entry.SeriesRef
				}
			}

			method := "getMetric"
			params := map[string]any{"metricRef": ref}
			if viewMode {
				params = buildMetricViewParams(ref, bounds, allTime, buckets, quantiles)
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
			selectedOnly := normalizedSeries != "" || len(matchedSeriesRefs) > 0 || matchedSubset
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
			_, err = io.WriteString(cmd.OutOrStdout(), formatted)
			return err
		},
	}
	cmd.Flags().StringVar(&endpoint, "endpoint", defaultViewerEndpoint, "Viewer HTTP URL")
	cmd.Flags().StringVar(&seriesRef, "series", "", "Series reference from the Metric catalogue")
	cmd.Flags().StringVar(&service, "service", "", "Only match this service when resolving a metric name")
	cmd.Flags().StringArrayVar(&whereRaw, "where", nil, "Filter series by attribute key=value (repeatable)")
	cmd.Flags().StringVar(&byRaw, "by", "", "Group aggregate view by comma-separated attribute keys")
	cmd.Flags().BoolVar(&allTime, "all-time", false, "Inspect all stored time")
	cmd.Flags().BoolVar(&view, "view", false, "Return computed series stats, rates, and buckets")
	cmd.Flags().BoolVar(&aggregate, "aggregate", false, "Return only the cross-series aggregate view")
	cmd.Flags().StringVar(&quantilesRaw, "quantiles", "", "Histogram quantiles between 0 and 1 (default 0.5,0.95,0.99 in view modes)")
	cmd.Flags().Int64Var(&buckets, "buckets", 0, "Target chart bucket count (default 1 in view modes)")
	cmd.Flags().StringVar(&start, "start", "", "Inclusive RFC3339 start time")
	cmd.Flags().StringVar(&end, "end", "", "Inclusive RFC3339 end time")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit JSON")
	return cmd
}

func effectiveMetricBuckets(buckets int64) int64 {
	if buckets == 0 {
		return 1
	}
	return buckets
}

func buildMetricViewParams(metricRef string, bounds map[string]*uint64, allTime bool, buckets int64, quantiles []float64) map[string]any {
	params := map[string]any{"metricRef": metricRef}
	for _, flag := range []string{"start", "end"} {
		params[flag+"Time"] = nil
		if !allTime && bounds[flag] != nil {
			params[flag+"Time"] = telemetryDecimalString(*bounds[flag])
		}
	}
	bucketText := strconv.FormatInt(effectiveMetricBuckets(buckets), 10)
	params["targetBuckets"] = bucketText
	params["viewBuckets"] = bucketText
	params["tzOffsetNs"] = "0"
	if len(quantiles) > 0 {
		params["quantiles"] = quantiles
	}
	return params
}

func extractSeriesAttributeText(rawValue any) string {
	valMap, ok := rawValue.(map[string]any)
	if !ok {
		return formatQueryValue(rawValue)
	}
	kind, _ := valMap["kind"].(string)
	payload := valMap["value"]
	switch kind {
	case "string", "int64", "double", "bool":
		if payload != nil {
			return formatQueryValue(payload)
		}
	}
	encoded, err := json.Marshal(valMap)
	if err != nil {
		return fmt.Sprint(valMap)
	}
	return string(encoded)
}

func fetchMetricSeriesCatalog(ctx context.Context, client *http.Client, endpoint, ref string) (metricCatalog, error) {
	raw, err := requestViewerRPC(ctx, client, endpoint, "getMetric", map[string]any{"metricRef": ref})
	if err != nil {
		return metricCatalog{}, err
	}
	var doc map[string]any
	if err := decodeExactJSON(raw, &doc); err != nil {
		return metricCatalog{}, fmt.Errorf("decode viewer getMetric result: %w", err)
	}
	metricType, ok := doc["metricType"].(string)
	if !ok || metricType == "" {
		return metricCatalog{}, fmt.Errorf("decode viewer getMetric result: missing or invalid metricType")
	}
	seriesList, ok := doc["series"].([]any)
	if !ok {
		return metricCatalog{}, fmt.Errorf("decode viewer getMetric result: missing or invalid series")
	}
	name, _ := doc["name"].(string)
	keySet := make(map[string]bool)
	series := make([]metricSeriesEntry, 0, len(seriesList))
	for _, rawItem := range seriesList {
		entry, ok := rawItem.(map[string]any)
		if !ok {
			return metricCatalog{}, fmt.Errorf("decode viewer getMetric result: invalid series entry")
		}
		rawRef, ok := entry["seriesRef"].(string)
		if !ok {
			return metricCatalog{}, fmt.Errorf("decode viewer getMetric result: missing seriesRef")
		}
		normalized, err := normalizeDetailRef(rawRef, "series")
		if err != nil {
			return metricCatalog{}, fmt.Errorf("decode viewer getMetric result: %w", err)
		}
		rawAttrs, ok := entry["attributes"].([]any)
		if !ok {
			return metricCatalog{}, fmt.Errorf("decode viewer getMetric result: missing series attributes")
		}
		attrs := make(map[string]string, len(rawAttrs))
		for _, rawAttr := range rawAttrs {
			attr, ok := rawAttr.(map[string]any)
			if !ok {
				return metricCatalog{}, fmt.Errorf("decode viewer getMetric result: invalid series attribute")
			}
			key, ok := attr["key"].(string)
			if !ok {
				return metricCatalog{}, fmt.Errorf("decode viewer getMetric result: missing series attribute key")
			}
			attrs[key] = extractSeriesAttributeText(attr["value"])
			keySet[key] = true
		}
		series = append(series, metricSeriesEntry{SeriesRef: normalized, Attrs: attrs})
	}
	return metricCatalog{
		MetricRef:     ref,
		Name:          name,
		MetricType:    metricType,
		Series:        series,
		AvailableKeys: slices.Sorted(maps.Keys(keySet)),
	}, nil
}

func filterMetricSeries(series []metricSeriesEntry, conditions []metricWhereCondition) []metricSeriesEntry {
	matched := make([]metricSeriesEntry, 0, len(series))
	for _, entry := range series {
		keep := true
		for _, cond := range conditions {
			value, ok := entry.Attrs[cond.Key]
			if !ok || value != cond.Value {
				keep = false
				break
			}
		}
		if keep {
			matched = append(matched, entry)
		}
	}
	return matched
}

func noMatchingSeriesError(conditions []metricWhereCondition, catalog metricCatalog, rawTarget string) error {
	parts := make([]string, len(conditions))
	for i, cond := range conditions {
		parts[i] = cond.Key + "=" + cond.Value
	}
	metricLabel := catalog.Name
	if metricLabel == "" {
		metricLabel = rawTarget
	}
	availText := "(none)"
	if len(catalog.AvailableKeys) > 0 {
		availText = strings.Join(catalog.AvailableKeys, ", ")
	}
	valuesHint := metricWhereValuesHint(conditions, catalog)
	return fmt.Errorf("no series match %s on metric %q. Available series attribute keys: %s%s", strings.Join(parts, ", "), metricLabel, availText, valuesHint)
}

func metricWhereValuesHint(conditions []metricWhereCondition, catalog metricCatalog) string {
	var fallbackKey string
	var fallbackVals []string
	for _, cond := range conditions {
		if !slices.Contains(catalog.AvailableKeys, cond.Key) {
			continue
		}
		valSet := make(map[string]bool)
		matchedCond := false
		for _, entry := range catalog.Series {
			val, ok := entry.Attrs[cond.Key]
			if !ok {
				continue
			}
			if val == cond.Value {
				matchedCond = true
			}
			if val != "" {
				valSet[val] = true
			}
		}
		if len(valSet) == 0 {
			continue
		}
		vals := slices.Sorted(maps.Keys(valSet))
		if !matchedCond {
			return formatAvailableWhereValues(cond.Key, vals)
		}
		if fallbackKey == "" {
			fallbackKey = cond.Key
			fallbackVals = vals
		}
	}
	if fallbackKey != "" {
		return formatAvailableWhereValues(fallbackKey, fallbackVals)
	}
	return ""
}

func formatAvailableWhereValues(key string, values []string) string {
	const maxMetricWhereValues = 8
	suffix := ""
	if len(values) > maxMetricWhereValues {
		values = values[:maxMetricWhereValues]
		suffix = ", ..."
	}
	return fmt.Sprintf(". Available values for %s: %s.", key, strings.Join(values, ", ")+suffix)
}

func groupMetricSeries(series []metricSeriesEntry, keys []string) ([]metricSeriesGroup, error) {
	byTuple := make(map[string]*metricSeriesGroup)
	for _, entry := range series {
		tuple := make([]string, len(keys))
		parts := make([]string, len(keys))
		for i, key := range keys {
			val, ok := entry.Attrs[key]
			if !ok {
				val = "(absent)"
			}
			tuple[i] = val
			parts[i] = key + "=" + val
		}
		mapKey := strings.Join(tuple, "\x00")
		group, exists := byTuple[mapKey]
		if !exists {
			group = &metricSeriesGroup{
				Label: strings.Join(parts, ", "),
				Tuple: tuple,
			}
			byTuple[mapKey] = group
		}
		group.SeriesRefs = append(group.SeriesRefs, entry.SeriesRef)
	}
	if len(byTuple) > maxMetricGroupByGroups {
		return nil, fmt.Errorf("--by %s matched %d groups (max %d): add a narrower --where filter or use 'otel-desktop-viewer query' with SQL GROUP BY", strings.Join(keys, ","), len(byTuple), maxMetricGroupByGroups)
	}
	groups := make([]metricSeriesGroup, 0, len(byTuple))
	for _, group := range byTuple {
		groups = append(groups, *group)
	}
	slices.SortFunc(groups, func(a, b metricSeriesGroup) int {
		return slices.Compare(a.Tuple, b.Tuple)
	})
	return groups, nil
}

func runMetricGroupedAggregate(
	cmd *cobra.Command,
	client *http.Client,
	endpoint string,
	catalog metricCatalog,
	groupByKeys []string,
	groups []metricSeriesGroup,
	bounds map[string]*uint64,
	allTime bool,
	buckets int64,
	quantiles []float64,
	jsonOutput bool,
) error {
	rawResults := make([]json.RawMessage, len(groups))
	for i, group := range groups {
		params := buildMetricViewParams(catalog.MetricRef, bounds, allTime, buckets, quantiles)
		params["seriesRefs"] = group.SeriesRefs
		params["selectedSeriesRefs"] = group.SeriesRefs
		raw, err := requestViewerRPC(cmd.Context(), client, endpoint, "getMetricAggregateView", params)
		if err != nil {
			return err
		}
		rawResults[i] = raw
	}
	if jsonOutput {
		payload := groupedMetricAggregateJSON{
			MetricRef: catalog.MetricRef,
			GroupBy:   groupByKeys,
			Groups:    make([]metricAggregateGroupRaw, 0, len(groups)),
		}
		for i, group := range groups {
			var envelope struct {
				Aggregate       json.RawMessage `json:"aggregate"`
				ScalarAggregate json.RawMessage `json:"scalarAggregate"`
			}
			if err := json.Unmarshal(rawResults[i], &envelope); err != nil {
				return fmt.Errorf("decode viewer getMetricAggregateView result: %w", err)
			}
			if len(envelope.Aggregate) == 0 || len(envelope.ScalarAggregate) == 0 {
				return fmt.Errorf("decode viewer getMetricAggregateView result: expected aggregate and scalarAggregate fields")
			}
			payload.Groups = append(payload.Groups, metricAggregateGroupRaw{
				Group:           group.Label,
				SeriesCount:     len(group.SeriesRefs),
				Aggregate:       envelope.Aggregate,
				ScalarAggregate: envelope.ScalarAggregate,
			})
		}
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), string(encoded))
		return err
	}

	decoded := make([]metricAggregateGroupResult, 0, len(groups))
	multiBucket := effectiveMetricBuckets(buckets) > 1
	for i, group := range groups {
		var doc map[string]any
		if err := decodeExactJSON(rawResults[i], &doc); err != nil {
			return fmt.Errorf("decode viewer getMetricAggregateView result: %w", err)
		}
		aggRaw, hasAgg := doc["aggregate"]
		scalarRaw, hasScalar := doc["scalarAggregate"]
		if !hasAgg || !hasScalar {
			return fmt.Errorf("decode viewer getMetricAggregateView result: expected aggregate and scalarAggregate fields")
		}
		var aggBuckets []any
		if list, ok := aggRaw.([]any); ok {
			aggBuckets = list
		}
		var scalarBuckets []any
		if scalarMap, ok := scalarRaw.(map[string]any); ok {
			if list, ok := scalarMap["selected"].([]any); ok {
				scalarBuckets = list
			}
		}
		if len(aggBuckets) > 1 || len(scalarBuckets) > 1 {
			multiBucket = true
		}
		decoded = append(decoded, metricAggregateGroupResult{
			Group:           group,
			Aggregate:       aggBuckets,
			ScalarAggregate: scalarBuckets,
		})
	}
	formatted := formatGroupedMetricAggregate(catalog.MetricType, groupByKeys, quantiles, multiBucket, decoded)
	_, err := io.WriteString(cmd.OutOrStdout(), formatted)
	return err
}

func formatGroupedMetricAggregate(metricType string, groupByKeys []string, quantiles []float64, multiBucket bool, groups []metricAggregateGroupResult) string {
	heading := fmt.Sprintf("GROUPED AGGREGATE (by %s)\n", strings.Join(groupByKeys, ", "))
	isHistogram := metricType == "Histogram" || metricType == "ExponentialHistogram"
	if metricType == "" {
		for _, g := range groups {
			if len(g.Aggregate) > 0 {
				isHistogram = true
				break
			}
		}
	}

	cols := []string{"group", "series"}
	if multiBucket {
		cols = append(cols, "bucketStart")
	}
	var uniqueQuantiles []float64
	if isHistogram {
		cols = append(cols, "count", "sum", "min", "max")
		uniqueQuantiles = dedupeQuantiles(quantiles)
		for _, q := range uniqueQuantiles {
			cols = append(cols, "q"+strconv.FormatFloat(q, 'g', -1, 64))
		}
	} else {
		cols = append(cols, "sampleCount", "sum", "avg", "increase", "rate", "hasReset")
	}

	var rows [][]any
	for _, g := range groups {
		buckets := g.ScalarAggregate
		if isHistogram {
			buckets = g.Aggregate
		}
		for _, item := range buckets {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			row := []any{g.Group.Label, len(g.Group.SeriesRefs)}
			if isHistogram {
				if multiBucket {
					row = append(row, entry["timestamp"])
				}
				row = append(row, entry["count"], entry["sum"], entry["min"], entry["max"])
				qMap, _ := entry["quantiles"].(map[string]any)
				for _, q := range uniqueQuantiles {
					row = append(row, lookupQuantileValue(qMap, q))
				}
			} else {
				if multiBucket {
					row = append(row, entry["bucketStart"])
				}
				row = append(row, detailFieldValues(entry, []string{"sampleCount", "sum", "avg", "increase", "rate", "hasReset"})...)
			}
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		return heading + "(empty)\n"
	}
	return heading + detailTable(cols, rows)
}

func lookupQuantileValue(qMap map[string]any, q float64) any {
	if len(qMap) == 0 {
		return nil
	}
	if val, ok := qMap[strconv.FormatFloat(q, 'g', -1, 64)]; ok {
		return val
	}
	if q == math.Trunc(q) {
		if val, ok := qMap[fmt.Sprintf("%.1f", q)]; ok {
			return val
		}
	}
	for k, val := range qMap {
		if parsed, err := strconv.ParseFloat(k, 64); err == nil && parsed == q {
			return val
		}
	}
	return nil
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
		return "", fmt.Errorf("metric %q matches multiple metrics (%s%s). Pass --service <name> or a specific metricRef", rawTarget, strings.Join(choices, ", "), suffix)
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

func formatMetricViewResult(raw json.RawMessage, selectedOnly bool) (string, error) {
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
	out += formatAggregateSections(doc, selectedOnly)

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

	kind, _ := doc["metricType"].(string)
	renderedBucketTables := 0
	omittedBucketTables := 0
	for _, entry := range timeseries {
		ts := entry.(map[string]any)
		ref, _ := ts["seriesRef"].(string)
		views, hasViews := ts["views"].([]any)
		dps, hasDPs := ts["datapoints"].([]any)
		switch {
		case hasViews && len(views) > 0:
			if renderedBucketTables < maxMetricViewSeriesBucketTables {
				out += formatScalarBucketsSection(fmt.Sprintf("\nSERIES VIEWS (%s)\n", ref), views)
				renderedBucketTables++
			} else {
				omittedBucketTables++
			}
		case hasDPs && len(dps) > 0 && (kind == "Histogram" || kind == "ExponentialHistogram"):
			if renderedBucketTables < maxMetricViewSeriesBucketTables {
				out += formatHistogramBucketsSection(fmt.Sprintf("\nSERIES BUCKETS (%s)\n", ref), dps)
				renderedBucketTables++
			} else {
				omittedBucketTables++
			}
		}
	}
	if omittedBucketTables > 0 {
		out += fmt.Sprintf("\n[%d more per-series bucket tables omitted. Filter with --where, group with --by, or pass --series <ref>]\n", omittedBucketTables)
	}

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
	cols := []string{"bucketStart", "sampleCount", "sum", "avg", "increase", "rate", "slope", "hasReset"}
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
