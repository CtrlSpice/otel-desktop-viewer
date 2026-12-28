package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
	"github.com/spf13/cobra"
)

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
	resourceAttrs := extractDocAttributes(doc["resource"])
	if _, hasService := resourceAttrs["service"]; !hasService {
		if serviceName, ok := resourceAttrs["service.name"]; ok && serviceName != "" {
			resourceAttrs["service"] = serviceName
		}
	}
	scopeAttrs := extractDocAttributes(doc["scope"])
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
		ResourceAttrs: resourceAttrs,
		ScopeAttrs:    scopeAttrs,
		AvailableKeys: slices.Sorted(maps.Keys(keySet)),
	}, nil
}

func extractDocAttributes(rawOwner any) map[string]string {
	owner, ok := rawOwner.(map[string]any)
	if !ok {
		return nil
	}
	rawAttrs, ok := owner["attributes"].([]any)
	if !ok || len(rawAttrs) == 0 {
		return nil
	}
	out := make(map[string]string, len(rawAttrs))
	for _, rawAttr := range rawAttrs {
		attr, ok := rawAttr.(map[string]any)
		if !ok {
			continue
		}
		key, ok := attr["key"].(string)
		if !ok {
			continue
		}
		out[key] = extractSeriesAttributeText(attr["value"])
	}
	return out
}

func matchMetricSeriesCondition(entry metricSeriesEntry, catalog metricCatalog, cond metricWhereCondition) bool {
	return viewerquery.MatchMetricSeriesWhere(entry, catalog.ResourceAttrs, catalog.ScopeAttrs, cond)
}

func filterMetricSeries(catalog metricCatalog, conditions []metricWhereCondition) []metricSeriesEntry {
	return viewerquery.FilterMetricSeries(catalog.Series, catalog.ResourceAttrs, catalog.ScopeAttrs, conditions)
}

func noMatchingSeriesError(conditions []metricWhereCondition, catalog metricCatalog, rawTarget string) error {
	parts := make([]string, len(conditions))
	for i, cond := range conditions {
		if cond.Scope != "" {
			parts[i] = cond.Scope + "." + cond.Key + "=" + cond.Value
		} else {
			parts[i] = cond.Key + "=" + cond.Value
		}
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

func groupMetricSeries(series []metricSeriesEntry, resourceAttrs map[string]string, keys []string) ([]metricSeriesGroup, error) {
	groups, count, err := viewerquery.GroupMetricSeriesWithResource(series, resourceAttrs, keys, false, maxMetricGroupByGroups)
	if err != nil {
		return nil, fmt.Errorf("--by %s matched %d groups (max %d): add a narrower --where filter or use 'otel-desktop-viewer query' with SQL GROUP BY", strings.Join(keys, ","), count, maxMetricGroupByGroups)
	}
	return groups, nil
}

func runMetricGroupedAggregate(
	cmd *cobra.Command,
	client *http.Client,
	endpoint string,
	catalog metricCatalog,
	groupByKeys []string,
	groups []metricSeriesGroup,
	buckets int64,
	quantiles []float64,
	jsonOutput bool,
	windowOpts telemetrySearchOptions,
	window resolvedTelemetryWindow,
	hasFilter bool,
) error {
	rawResults := make([]json.RawMessage, len(groups))
	for i, group := range groups {
		params := buildMetricViewParams(catalog.MetricRef, window, buckets, quantiles)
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
		totalBuckets := 0
		for i, group := range groups {
			var envelope struct {
				Aggregate       json.RawMessage `json:"aggregate"`
				ScalarAggregate json.RawMessage `json:"scalarAggregate"`
			}
			if err := decodeExactJSON(rawResults[i], &envelope); err != nil {
				return fmt.Errorf("decode viewer getMetricAggregateView result: %w", err)
			}
			if len(envelope.Aggregate) == 0 || len(envelope.ScalarAggregate) == 0 {
				return fmt.Errorf("decode viewer getMetricAggregateView result: expected aggregate and scalarAggregate fields")
			}
			if n, ok := metricResultDatapointCount("getMetricAggregateView", rawResults[i], true); ok {
				totalBuckets += n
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
		if _, err = fmt.Fprintln(cmd.OutOrStdout(), string(encoded)); err != nil {
			return err
		}
		maybeWriteEmptyWindowHint(cmd, client, endpoint, windowOpts, window, totalBuckets, latestScopeMetrics, hasFilter)
		return nil
	}

	decoded := make([]metricAggregateGroupResult, 0, len(groups))
	multiBucket := effectiveMetricBuckets(buckets) > 1
	totalBuckets := 0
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
		totalBuckets += len(aggBuckets) + len(scalarBuckets)
		decoded = append(decoded, metricAggregateGroupResult{
			Group:           group,
			Aggregate:       aggBuckets,
			ScalarAggregate: scalarBuckets,
		})
	}
	formatted := formatGroupedMetricAggregate(catalog.MetricType, groupByKeys, quantiles, multiBucket, decoded)
	if _, err := io.WriteString(cmd.OutOrStdout(), formatted); err != nil {
		return err
	}
	maybeWriteEmptyWindowHint(cmd, client, endpoint, windowOpts, window, totalBuckets, latestScopeMetrics, hasFilter)
	return nil
}
