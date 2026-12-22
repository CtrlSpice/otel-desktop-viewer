package cli

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
)

func formatGroupedMetricAggregate(metricType string, groupByKeys []string, quantiles []float64, multiBucket bool, groups []metricAggregateGroupResult) string {
	heading := fmt.Sprintf("GROUPED AGGREGATE (by %s)\n", strings.Join(groupByKeys, ", "))
	isHistogram := viewerquery.IsHistogramMetricType(metricType)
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
	return viewerquery.LookupQuantileValue(qMap, q)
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
		"\nRESOURCE\n" + detailTable([]string{"schemaUrl", "droppedAttributesCount"}, [][]any{{resource["schemaUrl"], resource["droppedAttributesCount"]}}) +
		"\nRESOURCE ATTRIBUTES\n" + formatDetailAttributes(resource["attributes"].([]any)) +
		"\nSCOPE\n" + detailTable([]string{"name", "version", "schemaUrl", "droppedAttributesCount"}, [][]any{{scope["name"], scope["version"], scope["schemaUrl"], scope["droppedAttributesCount"]}}) +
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
		case hasDPs && len(dps) > 0 && viewerquery.IsHistogramMetricType(kind):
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
	out := heading + detailTable(cols, rows)
	if len(buckets) > 1 {
		if peaks := formatScalarBucketPeaks(buckets); peaks != "" {
			out += peaks
		}
	}
	return out
}

func formatHistogramBucketsSection(heading string, buckets []any) string {
	cols := []string{"timestamp", "count", "sum", "min", "max", "quantiles"}
	rows := make([][]any, 0, len(buckets))
	for _, item := range buckets {
		if entry, ok := item.(map[string]any); ok {
			rows = append(rows, detailFieldValues(entry, cols))
		}
	}
	out := heading + detailTable(cols, rows)
	if len(buckets) > 1 {
		if peaks := formatHistogramBucketPeaks(buckets); peaks != "" {
			out += peaks
		}
	}
	return out
}

func parseAnyFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case int64:
		return float64(n), true
	case int:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case string:
		f, err := strconv.ParseFloat(n, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func sortedQuantileKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		fa, errA := strconv.ParseFloat(a, 64)
		fb, errB := strconv.ParseFloat(b, 64)
		if errA == nil && errB == nil {
			if fa < fb {
				return -1
			}
			if fa > fb {
				return 1
			}
		}
		return strings.Compare(a, b)
	})
	return keys
}

func metricResultDatapointCount(method string, raw json.RawMessage, selectedOnly bool) (int, bool) {
	var doc map[string]any
	if err := decodeExactJSON(raw, &doc); err != nil {
		return 0, false
	}
	switch method {
	case "getMetricView":
		if v, ok := parseAnyFloat(doc["datapointCount"]); ok {
			return int(v), true
		}
		if ts, ok := doc["timeseries"].([]any); ok {
			return len(ts), true
		}
		return 0, false
	case "getMetricAggregateView":
		if agg, ok := doc["aggregate"].([]any); ok && len(agg) > 0 {
			return len(agg), true
		}
		if scalarAgg, ok := doc["scalarAggregate"].(map[string]any); ok {
			poolKey := "all"
			if selectedOnly {
				poolKey = "selected"
			}
			if buckets, ok := scalarAgg[poolKey].([]any); ok {
				return len(buckets), true
			}
		}
		return 0, true
	case "getMetricSeries":
		if dps, ok := doc["datapoints"].([]any); ok {
			return len(dps), true
		}
		return 0, false
	case "getCrossServiceMetricAggregate":
		if totals, ok := doc["totals"].([]any); ok {
			return len(totals), true
		}
		return 0, false
	default:
		return 0, false
	}
}

func formatScalarBucketPeaks(buckets []any) string {
	type peak struct {
		set    bool
		val    float64
		bucket string
	}
	var maxAvg, minAvg, maxRate, maxInc peak
	for _, item := range buckets {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		b, _ := entry["bucketStart"].(string)
		if v, ok := parseAnyFloat(entry["avg"]); ok {
			if !maxAvg.set || v > maxAvg.val {
				maxAvg = peak{true, v, b}
			}
			if !minAvg.set || v < minAvg.val {
				minAvg = peak{true, v, b}
			}
		}
		if v, ok := parseAnyFloat(entry["rate"]); ok {
			if !maxRate.set || v > maxRate.val {
				maxRate = peak{true, v, b}
			}
		}
		if v, ok := parseAnyFloat(entry["increase"]); ok {
			if !maxInc.set || v > maxInc.val {
				maxInc = peak{true, v, b}
			}
		}
	}
	rows := make([][]any, 0, 4)
	if maxAvg.set {
		rows = append(rows, []any{"maxAvg", maxAvg.val, maxAvg.bucket})
	}
	if minAvg.set {
		rows = append(rows, []any{"minAvg", minAvg.val, minAvg.bucket})
	}
	if maxRate.set {
		rows = append(rows, []any{"maxRate", maxRate.val, maxRate.bucket})
	}
	if maxInc.set {
		rows = append(rows, []any{"maxIncrease", maxInc.val, maxInc.bucket})
	}
	if len(rows) == 0 {
		return ""
	}
	return "\nPEAKS\n" + detailTable([]string{"metric", "value", "bucketStart"}, rows)
}

func formatHistogramBucketPeaks(buckets []any) string {
	type peak struct {
		set    bool
		val    float64
		bucket string
	}
	var countPeak peak
	quantilePeaks := make(map[string]peak)
	for _, item := range buckets {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		b, _ := entry["timestamp"].(string)
		if v, ok := parseAnyFloat(entry["count"]); ok {
			if !countPeak.set || v > countPeak.val {
				countPeak = peak{true, v, b}
			}
		}
		if qMap, ok := entry["quantiles"].(map[string]any); ok {
			for k, rawVal := range qMap {
				if v, ok := parseAnyFloat(rawVal); ok {
					cur := quantilePeaks[k]
					if !cur.set || v > cur.val {
						quantilePeaks[k] = peak{true, v, b}
					}
				}
			}
		}
	}
	rows := make([][]any, 0, 1+len(quantilePeaks))
	if countPeak.set {
		rows = append(rows, []any{"maxCount", countPeak.val, countPeak.bucket})
	}
	if len(quantilePeaks) > 0 {
		qAny := make(map[string]any, len(quantilePeaks))
		for k := range quantilePeaks {
			qAny[k] = nil
		}
		for _, k := range sortedQuantileKeys(qAny) {
			p := quantilePeaks[k]
			rows = append(rows, []any{"maxQ" + k, p.val, p.bucket})
		}
	}
	if len(rows) == 0 {
		return ""
	}
	return "\nPEAKS\n" + detailTable([]string{"metric", "value", "bucketStart"}, rows)
}

func formatCrossServiceMetricAggregate(raw json.RawMessage) (string, error) {
	var doc map[string]any
	if err := decodeExactJSON(raw, &doc); err != nil {
		return "", err
	}
	var out strings.Builder
	name, _ := doc["name"].(string)
	metricType, _ := doc["metricType"].(string)
	unit, _ := doc["unit"].(string)
	servicesList, _ := doc["services"].([]any)
	services := make([]string, 0, len(servicesList))
	for _, s := range servicesList {
		if str, ok := s.(string); ok {
			services = append(services, str)
		}
	}
	out.WriteString("METRIC\n")
	out.WriteString(detailTable([]string{"name", "metricType", "unit", "services"}, [][]any{{name, metricType, unit, strings.Join(services, ", ")}}))

	groupByList, _ := doc["groupBy"].([]any)
	groupBy := make([]string, 0, len(groupByList))
	for _, k := range groupByList {
		if str, ok := k.(string); ok {
			groupBy = append(groupBy, str)
		}
	}

	totalsList, _ := doc["totals"].([]any)
	multiBucket := len(totalsList) > 1
	isHist := viewerquery.IsHistogramMetricType(metricType)

	if groupsList, ok := doc["groups"].([]any); ok && len(groupsList) > 0 {
		cols := append([]string{}, groupBy...)
		if multiBucket {
			cols = append(cols, "bucketStart")
		}
		var metricCols []string
		if isHist {
			metricCols = []string{"count", "sum", "min", "max"}
			if hasHistogramGroupQuantiles(groupsList) {
				metricCols = append(metricCols, "quantiles")
			}
		} else if metricType == "Gauge" {
			metricCols = []string{"sampleCount", "avg", "min", "max"}
		} else {
			metricCols = []string{"sampleCount", "sum", "increase", "rate", "hasReset"}
		}
		cols = append(cols, metricCols...)
		rows := make([][]any, 0)
		for _, gItem := range groupsList {
			gMap, ok := gItem.(map[string]any)
			if !ok {
				continue
			}
			vals, _ := gMap["values"].(map[string]any)
			var bucketSlice []any
			if isHist {
				bucketSlice, _ = gMap["histogramBuckets"].([]any)
			} else {
				bucketSlice, _ = gMap["scalarBuckets"].([]any)
			}
			for _, bItem := range bucketSlice {
				bMap, ok := bItem.(map[string]any)
				if !ok {
					continue
				}
				row := make([]any, 0, len(cols))
				for _, gk := range groupBy {
					row = append(row, vals[gk])
				}
				if multiBucket {
					row = append(row, bMap["bucketStart"])
				}
				for _, mc := range metricCols {
					row = append(row, bMap[mc])
				}
				rows = append(rows, row)
			}
		}
		out.WriteString("\nGROUPS\n")
		out.WriteString(detailTable(cols, rows))
	}

	if len(totalsList) > 0 {
		var tCols []string
		if isHist {
			tCols = []string{"bucketStart", "groupCount", "count", "sum", "min", "max"}
		} else if metricType == "Gauge" {
			tCols = []string{"bucketStart", "groupCount", "sampleCount", "sumOfAvgs", "avgOfAvgs", "min", "max"}
		} else {
			tCols = []string{"bucketStart", "groupCount", "sampleCount", "sum", "increase", "rate", "hasReset"}
		}
		rows := make([][]any, 0, len(totalsList))
		for _, tItem := range totalsList {
			if tMap, ok := tItem.(map[string]any); ok {
				rows = append(rows, detailFieldValues(tMap, tCols))
			}
		}
		out.WriteString("\nFLEET TOTAL\n")
		out.WriteString(detailTable(tCols, rows))
	}

	if multiBucket {
		if peaksMap, ok := doc["peaks"].(map[string]any); ok && len(peaksMap) > 0 {
			rows := make([][]any, 0)
			for _, key := range []string{"maxSumOfAvgs", "minSumOfAvgs", "maxAvg", "minAvg", "maxRate", "maxIncrease", "maxCount"} {
				if p, ok := peaksMap[key].(map[string]any); ok {
					rows = append(rows, []any{key, p["value"], p["bucketStart"]})
				}
			}
			if maxQuantiles, ok := peaksMap["maxQuantiles"].(map[string]any); ok && len(maxQuantiles) > 0 {
				for _, qKey := range sortedQuantileKeys(maxQuantiles) {
					if p, ok := maxQuantiles[qKey].(map[string]any); ok {
						rows = append(rows, []any{"maxQ" + qKey, p["value"], p["bucketStart"]})
					}
				}
			}
			if len(rows) > 0 {
				out.WriteString("\nPEAKS\n")
				out.WriteString(detailTable([]string{"metric", "value", "bucketStart"}, rows))
			}
		}
	}

	if truncated, _ := doc["truncated"].(bool); truncated {
		out.WriteString("\nNote: groups truncated to 50. Use --service or --where to narrow results.\n")
	}
	return out.String(), nil
}

func hasHistogramGroupQuantiles(groupsList []any) bool {
	for _, gItem := range groupsList {
		gMap, ok := gItem.(map[string]any)
		if !ok {
			continue
		}
		bucketSlice, _ := gMap["histogramBuckets"].([]any)
		for _, bItem := range bucketSlice {
			bMap, ok := bItem.(map[string]any)
			if !ok {
				continue
			}
			if qMap, ok := bMap["quantiles"].(map[string]any); ok && len(qMap) > 0 {
				return true
			}
		}
	}
	return false
}
