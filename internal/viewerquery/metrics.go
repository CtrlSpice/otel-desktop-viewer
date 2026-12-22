package viewerquery

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// MaxMetricGroupByGroups caps the number of series groups returned by metric grouping.
const MaxMetricGroupByGroups = 50

// DefaultMetricQuantiles lists the default histogram quantiles.
var DefaultMetricQuantiles = []float64{0.5, 0.95, 0.99}

// MetricSeriesEntry holds one metric series reference and its flattened attributes.
type MetricSeriesEntry struct {
	SeriesRef string
	Attrs     map[string]string
}

// MetricSeriesGroup groups metric series that share identical values for group-by keys.
type MetricSeriesGroup struct {
	Label      string
	Tuple      []string
	SeriesRefs []string
}

// IsHistogramMetricType reports whether metricType is Histogram or ExponentialHistogram.
func IsHistogramMetricType(metricType string) bool {
	return metricType == "Histogram" || metricType == "ExponentialHistogram"
}

// ComputeStepBuckets computes the number of buckets covering spanNs at stepNs, clamped to [1, 1000].
func ComputeStepBuckets(spanNs, stepNs uint64) int64 {
	if stepNs == 0 || spanNs == 0 {
		return 1
	}
	computed := int64((spanNs + stepNs - 1) / stepNs)
	if computed < 1 {
		return 1
	}
	if computed > 1000 {
		return 1000
	}
	return computed
}

// MatchMetricSeriesWhere reports whether entry satisfies a single WhereSpec.
func MatchMetricSeriesWhere(entry MetricSeriesEntry, resourceAttrs, scopeAttrs map[string]string, spec WhereSpec) bool {
	switch spec.Scope {
	case "datapoint":
		val, ok := entry.Attrs[spec.Key]
		return ok && val == spec.Value
	case "resource":
		val, ok := resourceAttrs[spec.Key]
		return ok && val == spec.Value
	case "scope":
		val, ok := scopeAttrs[spec.Key]
		return ok && val == spec.Value
	default:
		if val, ok := entry.Attrs[spec.Key]; ok && val == spec.Value {
			return true
		}
		val, ok := resourceAttrs[spec.Key]
		return ok && val == spec.Value
	}
}

// FilterMetricSeries returns entries matching all specs.
func FilterMetricSeries(series []MetricSeriesEntry, resourceAttrs, scopeAttrs map[string]string, specs []WhereSpec) []MetricSeriesEntry {
	matched := make([]MetricSeriesEntry, 0, len(series))
	for _, entry := range series {
		keep := true
		for _, spec := range specs {
			if !MatchMetricSeriesWhere(entry, resourceAttrs, scopeAttrs, spec) {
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

// GroupMetricSeries groups series by keys and sorts groups lexicographically by tuple.
// When maxGroups > 0 and distinct groups exceed maxGroups, it returns the group count in an error.
func GroupMetricSeries(series []MetricSeriesEntry, keys []string, absentOnEmpty bool, maxGroups int) ([]MetricSeriesGroup, int, error) {
	return GroupMetricSeriesWithResource(series, nil, keys, absentOnEmpty, maxGroups)
}

// GroupMetricSeriesWithResource groups series by keys, falling back to resourceAttrs for
// service keys ("service" / "service.name") when absent on individual datapoints.
func GroupMetricSeriesWithResource(series []MetricSeriesEntry, resourceAttrs map[string]string, keys []string, absentOnEmpty bool, maxGroups int) ([]MetricSeriesGroup, int, error) {
	byTuple := make(map[string]*MetricSeriesGroup)
	for _, entry := range series {
		tuple := make([]string, len(keys))
		parts := make([]string, len(keys))
		for i, key := range keys {
			val, ok := entry.Attrs[key]
			if (!ok || (absentOnEmpty && val == "")) && (key == "service" || key == "service.name") {
				altKey := "service.name"
				if key == "service.name" {
					altKey = "service"
				}
				if av, aok := entry.Attrs[altKey]; aok && (!absentOnEmpty || av != "") {
					val, ok = av, true
				} else if len(resourceAttrs) > 0 {
					if rv, rok := resourceAttrs["service"]; rok && (!absentOnEmpty || rv != "") {
						val, ok = rv, true
					} else if rv, rok := resourceAttrs["service.name"]; rok && (!absentOnEmpty || rv != "") {
						val, ok = rv, true
					}
				}
			}
			if !ok || (absentOnEmpty && val == "") {
				val = "(absent)"
			}
			tuple[i] = val
			parts[i] = key + "=" + val
		}
		mapKey := strings.Join(tuple, "\x00")
		group, exists := byTuple[mapKey]
		if !exists {
			group = &MetricSeriesGroup{
				Label: strings.Join(parts, ", "),
				Tuple: tuple,
			}
			byTuple[mapKey] = group
		}
		group.SeriesRefs = append(group.SeriesRefs, entry.SeriesRef)
	}
	if maxGroups > 0 && len(byTuple) > maxGroups {
		return nil, len(byTuple), fmt.Errorf("matched %d groups (max %d)", len(byTuple), maxGroups)
	}
	groups := make([]MetricSeriesGroup, 0, len(byTuple))
	for _, group := range byTuple {
		groups = append(groups, *group)
	}
	slices.SortFunc(groups, func(a, b MetricSeriesGroup) int {
		return slices.Compare(a.Tuple, b.Tuple)
	})
	return groups, len(groups), nil
}

// MetricWhereMap flattens WhereSpecs into the RPC map format expected by cross-service aggregation.
func MetricWhereMap(specs []WhereSpec) map[string]string {
	out := make(map[string]string, len(specs))
	for _, spec := range specs {
		k := spec.Key
		if spec.Scope != "" {
			k = spec.Scope + "." + spec.Key
		}
		out[k] = spec.Value
	}
	return out
}

// NormalizeMetricGroupByKey trims raw and maps common service attribute aliases to "service".
func NormalizeMetricGroupByKey(raw string) string {
	key := strings.TrimSpace(raw)
	switch key {
	case "service.name", "service_name", "serviceName", "resource.service.name", "resource.service_name":
		return "service"
	default:
		return key
	}
}

// NormalizeMetricGroupByKeys trims, normalizes service aliases, rejects empty keys,
// deduplicates preserving order, and enforces maxKeys when maxKeys > 0.
func NormalizeMetricGroupByKeys(raw []string, maxKeys int) ([]string, error) {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		key := NormalizeMetricGroupByKey(item)
		if key == "" {
			return nil, fmt.Errorf("groupBy keys cannot be empty")
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	if maxKeys > 0 && len(out) > maxKeys {
		return nil, fmt.Errorf("groupBy supports at most %d keys (got %d)", maxKeys, len(out))
	}
	return out, nil
}

// HasServiceGroupByKey reports whether keys includes "service", "service.name", or a normalized alias.
func HasServiceGroupByKey(keys []string) bool {
	for _, key := range keys {
		norm := NormalizeMetricGroupByKey(key)
		if norm == "service" || norm == "service.name" {
			return true
		}
	}
	return false
}

// LookupQuantileValue looks up target inside a JSON-decoded quantile map.
func LookupQuantileValue(qMap map[string]any, target float64) any {
	if len(qMap) == 0 {
		return nil
	}
	if val, ok := qMap[strconv.FormatFloat(target, 'g', -1, 64)]; ok {
		return val
	}
	if target == math.Trunc(target) {
		if val, ok := qMap[fmt.Sprintf("%.1f", target)]; ok {
			return val
		}
	}
	for k, val := range qMap {
		if parsed, err := strconv.ParseFloat(k, 64); err == nil && parsed == target {
			return val
		}
	}
	return nil
}
