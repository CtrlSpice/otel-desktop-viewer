package rpc

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
	"golang.org/x/exp/jsonrpc2"
)

const (
	maxCrossServiceGroupBy = 5
	maxCrossServiceGroups  = 50
)

type crossServiceMetricAggregateParams struct {
	name          string
	timeRange     store.TimeRange
	service       string
	where         map[string]string
	groupBy       []string
	targetBuckets int64
	quantiles     []float64
	tzOffsetNs    int64
	tzName        string
}

type crossServiceMetricSummary struct {
	MetricRef              string  `json:"metricRef"`
	Name                   string  `json:"name"`
	Unit                   string  `json:"unit"`
	MetricType             string  `json:"metricType"`
	ServiceName            string  `json:"serviceName"`
	AggregationTemporality *string `json:"aggregationTemporality"`
	IsMonotonic            *bool   `json:"isMonotonic"`
}

type crossServiceRawAttr struct {
	Key   string `json:"key"`
	Value struct {
		Kind  string `json:"kind"`
		Value any    `json:"value"`
	} `json:"value"`
}

type crossServiceMetricDetail struct {
	MetricRef string `json:"metricRef"`
	Resource  struct {
		Attributes []crossServiceRawAttr `json:"attributes"`
	} `json:"resource"`
	Scope struct {
		Attributes []crossServiceRawAttr `json:"attributes"`
	} `json:"scope"`
	Series []struct {
		SeriesRef               string                `json:"seriesRef"`
		Attributes              []crossServiceRawAttr `json:"attributes"`
		FirstDatapointTimestamp string                `json:"firstDatapointTimestamp"`
		LastDatapointTimestamp  string                `json:"lastDatapointTimestamp"`
	} `json:"series"`
}

func parseCrossServiceWhereKey(raw string) (scope, key string) {
	for _, prefix := range []string{"datapoint", "resource", "scope"} {
		if after, ok := strings.CutPrefix(raw, prefix+".attributes."); ok && strings.TrimSpace(after) != "" {
			return prefix, after
		}
		if after, ok := strings.CutPrefix(raw, prefix+"."); ok && strings.TrimSpace(after) != "" {
			return prefix, after
		}
	}
	return "", raw
}

func matchCrossServiceWhere(seriesAttrs, resourceAttrs, scopeAttrs map[string]string, rawKey, want string) bool {
	scope, key := parseCrossServiceWhereKey(rawKey)
	switch scope {
	case "datapoint":
		got, ok := seriesAttrs[key]
		return ok && got == want
	case "resource":
		got, ok := resourceAttrs[key]
		return ok && got == want
	case "scope":
		got, ok := scopeAttrs[key]
		return ok && got == want
	default:
		if got, ok := seriesAttrs[key]; ok && got == want {
			return true
		}
		got, ok := resourceAttrs[key]
		return ok && got == want
	}
}

type crossServiceRawHistogramBucket struct {
	Timestamp   string         `json:"timestamp"`
	BucketStart string         `json:"bucketStart"`
	Count       int64          `json:"count"`
	Sum         any            `json:"sum"`
	Min         any            `json:"min"`
	Max         any            `json:"max"`
	Quantiles   map[string]any `json:"quantiles"`
}

type crossServiceAggregateViewRaw struct {
	Aggregate       []crossServiceRawHistogramBucket `json:"aggregate"`
	ScalarAggregate struct {
		Selected []crossServiceScalarBucket `json:"selected"`
		All      []crossServiceScalarBucket `json:"all"`
	} `json:"scalarAggregate"`
}

func decodeCrossServiceAggregateView(raw json.RawMessage) (crossServiceAggregateViewRaw, []crossServiceHistogramBucket, error) {
	var parsed crossServiceAggregateViewRaw
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		return crossServiceAggregateViewRaw{}, nil, err
	}
	histBuckets := make([]crossServiceHistogramBucket, 0, len(parsed.Aggregate))
	for _, b := range parsed.Aggregate {
		bucketStart := b.BucketStart
		if bucketStart == "" {
			bucketStart = b.Timestamp
		}
		hb := crossServiceHistogramBucket{
			BucketStart: bucketStart,
			Count:       b.Count,
		}
		if v, ok := parseCrossServiceFloat(b.Sum); ok {
			hb.Sum = ptrFloat(v)
		}
		if v, ok := parseCrossServiceFloat(b.Min); ok {
			hb.Min = ptrFloat(v)
		}
		if v, ok := parseCrossServiceFloat(b.Max); ok {
			hb.Max = ptrFloat(v)
		}
		if len(b.Quantiles) > 0 {
			quantiles := make(map[string]float64, len(b.Quantiles))
			for k, rawQ := range b.Quantiles {
				if v, ok := parseCrossServiceFloat(rawQ); ok {
					quantiles[k] = v
				}
			}
			if len(quantiles) > 0 {
				hb.Quantiles = quantiles
			}
		}
		histBuckets = append(histBuckets, hb)
	}
	return parsed, histBuckets, nil
}

func parseCrossServiceFloat(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, !math.IsNaN(v) && !math.IsInf(v, 0)
	case json.Number:
		f, err := v.Float64()
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	default:
		return 0, false
	}
}

type crossServiceScalarBucket struct {
	BucketStart string   `json:"bucketStart"`
	SampleCount int64    `json:"sampleCount"`
	Sum         *float64 `json:"sum,omitempty"`
	Avg         *float64 `json:"avg,omitempty"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	Increase    *float64 `json:"increase,omitempty"`
	Rate        *float64 `json:"rate,omitempty"`
	Slope       *float64 `json:"slope,omitempty"`
	HasReset    bool     `json:"hasReset,omitempty"`
}

type crossServiceHistogramBucket struct {
	BucketStart string             `json:"bucketStart"`
	Count       int64              `json:"count"`
	Sum         *float64           `json:"sum,omitempty"`
	Min         *float64           `json:"min,omitempty"`
	Max         *float64           `json:"max,omitempty"`
	Quantiles   map[string]float64 `json:"quantiles,omitempty"`
}

type crossServiceGroupResult struct {
	Values           map[string]string             `json:"values"`
	SeriesCount      int                           `json:"seriesCount"`
	ScalarBuckets    []crossServiceScalarBucket    `json:"scalarBuckets,omitempty"`
	HistogramBuckets []crossServiceHistogramBucket `json:"histogramBuckets,omitempty"`
}

type crossServiceTotalBucket struct {
	BucketStart string   `json:"bucketStart"`
	GroupCount  int      `json:"groupCount"`
	SampleCount int64    `json:"sampleCount,omitempty"`
	SumOfAvgs   *float64 `json:"sumOfAvgs,omitempty"`
	AvgOfAvgs   *float64 `json:"avgOfAvgs,omitempty"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	Increase    *float64 `json:"increase,omitempty"`
	Rate        *float64 `json:"rate,omitempty"`
	Sum         *float64 `json:"sum,omitempty"`
	HasReset    bool     `json:"hasReset,omitempty"`
	Count       int64    `json:"count,omitempty"`
}

type crossServicePeakPoint struct {
	BucketStart string  `json:"bucketStart"`
	Value       float64 `json:"value"`
}

type crossServicePeaks struct {
	MaxSumOfAvgs *crossServicePeakPoint           `json:"maxSumOfAvgs,omitempty"`
	MinSumOfAvgs *crossServicePeakPoint           `json:"minSumOfAvgs,omitempty"`
	MaxAvg       *crossServicePeakPoint           `json:"maxAvg,omitempty"`
	MinAvg       *crossServicePeakPoint           `json:"minAvg,omitempty"`
	MaxRate      *crossServicePeakPoint           `json:"maxRate,omitempty"`
	MaxIncrease  *crossServicePeakPoint           `json:"maxIncrease,omitempty"`
	MaxCount     *crossServicePeakPoint           `json:"maxCount,omitempty"`
	MaxQuantiles map[string]crossServicePeakPoint `json:"maxQuantiles,omitempty"`
}

type crossServiceMetricAggregateResponse struct {
	Name                   string                    `json:"name"`
	Unit                   string                    `json:"unit"`
	MetricType             string                    `json:"metricType"`
	AggregationTemporality *string                   `json:"aggregationTemporality,omitempty"`
	IsMonotonic            *bool                     `json:"isMonotonic,omitempty"`
	Services               []string                  `json:"services"`
	GroupBy                []string                  `json:"groupBy"`
	Groups                 []crossServiceGroupResult `json:"groups"`
	Totals                 []crossServiceTotalBucket `json:"totals"`
	Peaks                  *crossServicePeaks        `json:"peaks"`
	Truncated              bool                      `json:"truncated"`
}

func (h *Handler) getCrossServiceMetricAggregate(ctx context.Context, rawParams json.RawMessage) (any, error) {
	args, err := parseCrossServiceMetricAggregateParams(rawParams)
	if err != nil {
		return nil, err
	}
	result, err := storeRead(h.store, func(db *sql.DB) (json.RawMessage, error) {
		return computeCrossServiceMetricAggregate(ctx, db, args)
	})
	if err != nil {
		if errors.Is(err, jsonrpc2.ErrInvalidParams) {
			return nil, err
		}
		return nil, h.handleStoreError(ctx, err)
	}
	return result, nil
}

func parseCrossServiceMetricAggregateParams(raw json.RawMessage) (crossServiceMetricAggregateParams, error) {
	values, err := decodePositionalParams(raw, 3, 10)
	if err != nil {
		return crossServiceMetricAggregateParams{}, err
	}
	name, ok := values[0].(string)
	if !ok || strings.TrimSpace(name) == "" {
		return crossServiceMetricAggregateParams{}, fmt.Errorf("name must be a non-empty string: %w", jsonrpc2.ErrInvalidParams)
	}
	timeRange, err := parseTimeRange(values[1], values[2])
	if err != nil {
		return crossServiceMetricAggregateParams{}, err
	}
	service, err := parseOptionalString(values, 3)
	if err != nil {
		return crossServiceMetricAggregateParams{}, err
	}
	var where map[string]string
	if len(values) > 4 && values[4] != nil {
		rawWhere, ok := values[4].(map[string]any)
		if !ok {
			return crossServiceMetricAggregateParams{}, fmt.Errorf("where must be an object of string values: %w", jsonrpc2.ErrInvalidParams)
		}
		where = make(map[string]string, len(rawWhere))
		for k, v := range rawWhere {
			str, ok := v.(string)
			if !ok {
				return crossServiceMetricAggregateParams{}, fmt.Errorf("where[%q] must be a string: %w", k, jsonrpc2.ErrInvalidParams)
			}
			where[k] = str
		}
	}
	groupByRaw, err := parseOptionalStringList(values, 5)
	if err != nil {
		return crossServiceMetricAggregateParams{}, err
	}
	groupBy, err := viewerquery.NormalizeMetricGroupByKeys(groupByRaw, maxCrossServiceGroupBy)
	if err != nil {
		return crossServiceMetricAggregateParams{}, fmt.Errorf("%v: %w", err, jsonrpc2.ErrInvalidParams)
	}
	if len(groupBy) == 0 {
		groupBy = []string{"service"}
	}
	targetBuckets, err := parseOptionalNonNegativeInt(values, 6, "targetBuckets")
	if err != nil {
		return crossServiceMetricAggregateParams{}, err
	}
	if targetBuckets > 1000 {
		return crossServiceMetricAggregateParams{}, fmt.Errorf("targetBuckets cannot exceed 1000: %w", jsonrpc2.ErrInvalidParams)
	}
	quantiles, err := parseOptionalQuantiles(values, 7)
	if err != nil {
		return crossServiceMetricAggregateParams{}, err
	}
	tzOffsetNs, err := parseOptionalInt(values, 8, "tzOffsetNs")
	if err != nil {
		return crossServiceMetricAggregateParams{}, err
	}
	tzName, err := parseOptionalString(values, 9)
	if err != nil {
		return crossServiceMetricAggregateParams{}, err
	}
	return crossServiceMetricAggregateParams{
		name:          name,
		timeRange:     timeRange,
		service:       strings.TrimSpace(service),
		where:         where,
		groupBy:       groupBy,
		targetBuckets: targetBuckets,
		quantiles:     quantiles,
		tzOffsetNs:    tzOffsetNs,
		tzName:        tzName,
	}, nil
}

func crossServiceSearchCriteria(name, service string) any {
	nameCond := map[string]any{
		"id":   "cross-service-name",
		"type": "condition",
		"query": map[string]any{
			"field": map[string]any{
				"name":        "name",
				"searchScope": "field",
				"type":        "string",
			},
			"fieldOperator": "=",
			"value":         name,
		},
	}
	if service == "" {
		return nameCond
	}
	serviceCond := map[string]any{
		"id":   "cross-service-svc",
		"type": "condition",
		"query": map[string]any{
			"field": map[string]any{
				"name":           "service.name",
				"searchScope":    "attribute",
				"attributeScope": "resource",
				"type":           "string",
			},
			"fieldOperator": "=",
			"value":         service,
		},
	}
	return map[string]any{
		"id":   "cross-service-and",
		"type": "group",
		"group": map[string]any{
			"logicalOperator": "AND",
			"children":        []any{nameCond, serviceCond},
		},
	}
}

func formatTypedAttrValue(kind string, val any) string {
	if val == nil {
		return ""
	}
	switch v := val.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case json.Number:
		return v.String()
	default:
		encoded, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(encoded)
	}
}

func isHistogramMetricType(metricType string) bool {
	return metricType == "Histogram" || metricType == "ExponentialHistogram"
}

type crossServiceGroupSpec struct {
	key            string
	values         map[string]string
	seriesByMetric map[string][]string
	metricOrder    []string
	seriesCount    int
}

func computeCrossServiceMetricAggregate(
	ctx context.Context,
	db *sql.DB,
	args crossServiceMetricAggregateParams,
) (json.RawMessage, error) {
	criteria := crossServiceSearchCriteria(args.name, args.service)
	summariesRaw, err := metrics.SearchSummariesWithOptions(ctx, db, args.timeRange, criteria, search.ResultOptions{})
	if err != nil {
		return nil, err
	}
	var allSummaries []crossServiceMetricSummary
	if err := json.Unmarshal(summariesRaw, &allSummaries); err != nil {
		return nil, err
	}

	matched := make([]crossServiceMetricSummary, 0, len(allSummaries))
	for _, s := range allSummaries {
		if s.Name != args.name {
			continue
		}
		if args.service != "" && s.ServiceName != args.service {
			continue
		}
		matched = append(matched, s)
	}

	if len(matched) == 0 {
		return json.Marshal(crossServiceMetricAggregateResponse{
			Name:     args.name,
			Services: []string{},
			GroupBy:  args.groupBy,
			Groups:   []crossServiceGroupResult{},
			Totals:   []crossServiceTotalBucket{},
			Peaks:    nil,
		})
	}

	metricType := matched[0].MetricType
	unit := matched[0].Unit
	temporality := matched[0].AggregationTemporality
	isMonotonic := matched[0].IsMonotonic
	for _, m := range matched[1:] {
		if m.MetricType != metricType {
			return nil, fmt.Errorf("metric %q has mixed types (%s vs %s) across services: %w", args.name, metricType, m.MetricType, jsonrpc2.ErrInvalidParams)
		}
	}

	sort.Slice(matched, func(i, j int) bool {
		if matched[i].ServiceName != matched[j].ServiceName {
			return matched[i].ServiceName < matched[j].ServiceName
		}
		return matched[i].MetricRef < matched[j].MetricRef
	})

	serviceSet := make(map[string]bool, len(matched))
	services := make([]string, 0, len(matched))
	groupMap := make(map[string]*crossServiceGroupSpec)
	groupOrder := make([]*crossServiceGroupSpec, 0)
	var fleetMinNs, fleetMaxNs uint64
	var hasFleetMin, hasFleetMax bool

	for _, m := range matched {
		if !serviceSet[m.ServiceName] {
			serviceSet[m.ServiceName] = true
			services = append(services, m.ServiceName)
		}
		detailRaw, err := metrics.GetMetric(ctx, db, m.MetricRef)
		if err != nil {
			return nil, err
		}
		var detail crossServiceMetricDetail
		if err := json.Unmarshal(detailRaw, &detail); err != nil {
			return nil, err
		}

		resourceAttrs := make(map[string]string, len(detail.Resource.Attributes)+2)
		for _, a := range detail.Resource.Attributes {
			resourceAttrs[a.Key] = formatTypedAttrValue(a.Value.Kind, a.Value.Value)
		}
		if _, ok := resourceAttrs["service"]; !ok {
			resourceAttrs["service"] = m.ServiceName
		}
		if _, ok := resourceAttrs["service.name"]; !ok {
			resourceAttrs["service.name"] = m.ServiceName
		}
		scopeAttrs := make(map[string]string, len(detail.Scope.Attributes))
		for _, a := range detail.Scope.Attributes {
			scopeAttrs[a.Key] = formatTypedAttrValue(a.Value.Kind, a.Value.Value)
		}

		for _, s := range detail.Series {
			attrs := make(map[string]string, len(s.Attributes)+2)
			for _, a := range s.Attributes {
				attrs[a.Key] = formatTypedAttrValue(a.Value.Kind, a.Value.Value)
			}
			if _, ok := attrs["service"]; !ok {
				if svcName, hasSvcName := attrs["service.name"]; hasSvcName && strings.TrimSpace(svcName) != "" {
					attrs["service"] = svcName
				} else {
					attrs["service"] = m.ServiceName
				}
			}
			if _, ok := attrs["service.name"]; !ok {
				attrs["service.name"] = m.ServiceName
			}

			matchWhere := true
			for k, want := range args.where {
				if !matchCrossServiceWhere(attrs, resourceAttrs, scopeAttrs, k, want) {
					matchWhere = false
					break
				}
			}
			if !matchWhere {
				continue
			}

			if firstNs, pErr := strconv.ParseUint(strings.TrimSpace(s.FirstDatapointTimestamp), 10, 64); pErr == nil {
				if !hasFleetMin || firstNs < fleetMinNs {
					fleetMinNs = firstNs
					hasFleetMin = true
				}
			}
			if lastNs, pErr := strconv.ParseUint(strings.TrimSpace(s.LastDatapointTimestamp), 10, 64); pErr == nil {
				if !hasFleetMax || lastNs > fleetMaxNs {
					fleetMaxNs = lastNs
					hasFleetMax = true
				}
			}

			vals := make(map[string]string, len(args.groupBy))
			keyParts := make([]string, len(args.groupBy))
			for i, gk := range args.groupBy {
				v, ok := attrs[gk]
				if !ok || v == "" {
					v = "(absent)"
				}
				vals[gk] = v
				keyParts[i] = v
			}
			gKey := strings.Join(keyParts, "\x00")
			spec, exists := groupMap[gKey]
			if !exists {
				spec = &crossServiceGroupSpec{
					key:            gKey,
					values:         vals,
					seriesByMetric: make(map[string][]string),
				}
				groupMap[gKey] = spec
				groupOrder = append(groupOrder, spec)
			}
			if _, seenMetric := spec.seriesByMetric[m.MetricRef]; !seenMetric {
				spec.metricOrder = append(spec.metricOrder, m.MetricRef)
			}
			spec.seriesByMetric[m.MetricRef] = append(spec.seriesByMetric[m.MetricRef], s.SeriesRef)
			spec.seriesCount++
		}
	}

	sort.Slice(groupOrder, func(i, j int) bool {
		return groupOrder[i].key < groupOrder[j].key
	})
	truncated := len(groupOrder) > maxCrossServiceGroups
	if truncated {
		groupOrder = groupOrder[:maxCrossServiceGroups]
	}

	effectiveTimeRange := args.timeRange
	if effectiveTimeRange.Start == nil && hasFleetMin {
		if effectiveTimeRange.End == nil || fleetMinNs <= *effectiveTimeRange.End {
			minCopy := fleetMinNs
			effectiveTimeRange.Start = &minCopy
		}
	}
	if effectiveTimeRange.End == nil && hasFleetMax {
		if effectiveTimeRange.Start == nil || fleetMaxNs >= *effectiveTimeRange.Start {
			maxCopy := fleetMaxNs
			effectiveTimeRange.End = &maxCopy
		}
	}

	viewBuckets := args.targetBuckets
	if viewBuckets == 0 {
		viewBuckets = 1
	}

	isHist := isHistogramMetricType(metricType)
	type rawGroupResult struct {
		spec       *crossServiceGroupSpec
		scalarSets [][]crossServiceScalarBucket
		histSets   [][]crossServiceHistogramBucket
	}
	rawGroups := make([]rawGroupResult, 0, len(groupOrder))

	for _, spec := range groupOrder {
		var scalarSets [][]crossServiceScalarBucket
		var histSets [][]crossServiceHistogramBucket

		for _, metricRef := range spec.metricOrder {
			refs := spec.seriesByMetric[metricRef]
			aggRaw, err := metrics.GetMetricAggregateView(
				ctx, db, metricRef, effectiveTimeRange,
				viewBuckets, refs, args.quantiles, args.tzOffsetNs,
				viewBuckets, refs, args.tzName, "",
			)
			if err != nil {
				return nil, err
			}
			agg, histBuckets, err := decodeCrossServiceAggregateView(aggRaw)
			if err != nil {
				return nil, err
			}
			if isHist {
				histSets = append(histSets, histBuckets)
			} else {
				buckets := agg.ScalarAggregate.Selected
				if len(buckets) == 0 {
					buckets = agg.ScalarAggregate.All
				}
				scalarSets = append(scalarSets, buckets)
			}
		}
		rawGroups = append(rawGroups, rawGroupResult{
			spec:       spec,
			scalarSets: scalarSets,
			histSets:   histSets,
		})
	}

	if args.targetBuckets <= 1 {
		var candidates []string
		for i := range rawGroups {
			if isHist {
				for _, list := range rawGroups[i].histSets {
					if len(list) == 1 {
						candidates = append(candidates, list[0].BucketStart)
					}
				}
			} else {
				for _, list := range rawGroups[i].scalarSets {
					if len(list) == 1 {
						candidates = append(candidates, list[0].BucketStart)
					}
				}
			}
		}
		if normStart := minBucketStartString(candidates); normStart != "" {
			for i := range rawGroups {
				if isHist {
					for j := range rawGroups[i].histSets {
						if len(rawGroups[i].histSets[j]) == 1 {
							rawGroups[i].histSets[j][0].BucketStart = normStart
						}
					}
				} else {
					for j := range rawGroups[i].scalarSets {
						if len(rawGroups[i].scalarSets[j]) == 1 {
							rawGroups[i].scalarSets[j][0].BucketStart = normStart
						}
					}
				}
			}
		}
	}

	groups := make([]crossServiceGroupResult, 0, len(rawGroups))
	for _, rg := range rawGroups {
		res := crossServiceGroupResult{
			Values:      rg.spec.values,
			SeriesCount: rg.spec.seriesCount,
		}
		if isHist {
			res.HistogramBuckets = mergeGroupHistogramBuckets(rg.histSets)
		} else {
			res.ScalarBuckets = mergeGroupScalarBuckets(metricType, rg.scalarSets)
		}
		groups = append(groups, res)
	}

	totals := computeCrossServiceTotals(metricType, groups)
	peaks := computeCrossServicePeaks(metricType, groups, totals)

	return json.Marshal(crossServiceMetricAggregateResponse{
		Name:                   args.name,
		Unit:                   unit,
		MetricType:             metricType,
		AggregationTemporality: temporality,
		IsMonotonic:            isMonotonic,
		Services:               services,
		GroupBy:                args.groupBy,
		Groups:                 groups,
		Totals:                 totals,
		Peaks:                  peaks,
		Truncated:              truncated,
	})
}

func minBucketStartString(candidates []string) string {
	var minInt *big.Int
	var minStart string
	var fallbackStart string
	for _, raw := range candidates {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if parsed, ok := new(big.Int).SetString(trimmed, 10); ok {
			if minInt == nil || parsed.Cmp(minInt) < 0 {
				minInt = parsed
				minStart = trimmed
			}
		} else if fallbackStart == "" {
			fallbackStart = trimmed
		}
	}
	if minStart != "" {
		return minStart
	}
	return fallbackStart
}

func sortBucketKeys(keys []string) {
	sort.Slice(keys, func(i, j int) bool {
		bi, oki := new(big.Int).SetString(strings.TrimSpace(keys[i]), 10)
		bj, okj := new(big.Int).SetString(strings.TrimSpace(keys[j]), 10)
		if oki && okj {
			return bi.Cmp(bj) < 0
		}
		return keys[i] < keys[j]
	})
}

func ptrFloat(v float64) *float64 {
	return &v
}

func mergeGroupScalarBuckets(metricType string, sets [][]crossServiceScalarBucket) []crossServiceScalarBucket {
	if len(sets) == 0 {
		return nil
	}
	if len(sets) == 1 {
		return sets[0]
	}
	type acc struct {
		sampleCount int64
		sum         float64
		hasSum      bool
		avgSum      float64
		avgCount    int
		minVal      float64
		hasMin      bool
		maxVal      float64
		hasMax      bool
		increase    float64
		hasIncrease bool
		rate        float64
		hasRate     bool
		hasReset    bool
	}
	byBucket := make(map[string]*acc)
	for _, list := range sets {
		for _, b := range list {
			a, ok := byBucket[b.BucketStart]
			if !ok {
				a = &acc{}
				byBucket[b.BucketStart] = a
			}
			a.sampleCount += b.SampleCount
			if b.Sum != nil {
				a.sum += *b.Sum
				a.hasSum = true
			}
			if b.Avg != nil {
				a.avgSum += *b.Avg
				a.avgCount++
			}
			if b.Min != nil {
				if !a.hasMin || *b.Min < a.minVal {
					a.minVal = *b.Min
					a.hasMin = true
				}
			}
			if b.Max != nil {
				if !a.hasMax || *b.Max > a.maxVal {
					a.maxVal = *b.Max
					a.hasMax = true
				}
			}
			if b.Increase != nil {
				a.increase += *b.Increase
				a.hasIncrease = true
			}
			if b.Rate != nil {
				a.rate += *b.Rate
				a.hasRate = true
			}
			if b.HasReset {
				a.hasReset = true
			}
		}
	}
	keys := make([]string, 0, len(byBucket))
	for k := range byBucket {
		keys = append(keys, k)
	}
	sortBucketKeys(keys)
	out := make([]crossServiceScalarBucket, 0, len(keys))
	for _, k := range keys {
		a := byBucket[k]
		row := crossServiceScalarBucket{
			BucketStart: k,
			SampleCount: a.sampleCount,
			HasReset:    a.hasReset,
		}
		if a.hasSum {
			row.Sum = ptrFloat(a.sum)
		}
		if a.avgCount > 0 {
			if metricType == "Gauge" {
				row.Avg = ptrFloat(a.avgSum / float64(a.avgCount))
			} else {
				row.Avg = ptrFloat(a.avgSum)
			}
		}
		if a.hasMin {
			row.Min = ptrFloat(a.minVal)
		}
		if a.hasMax {
			row.Max = ptrFloat(a.maxVal)
		}
		if a.hasIncrease {
			row.Increase = ptrFloat(a.increase)
		}
		if a.hasRate {
			row.Rate = ptrFloat(a.rate)
		}
		out = append(out, row)
	}
	return out
}

func mergeGroupHistogramBuckets(sets [][]crossServiceHistogramBucket) []crossServiceHistogramBucket {
	if len(sets) == 0 {
		return nil
	}
	if len(sets) == 1 {
		return sets[0]
	}
	type acc struct {
		count  int64
		sum    float64
		hasSum bool
		minVal float64
		hasMin bool
		maxVal float64
		hasMax bool
	}
	byBucket := make(map[string]*acc)
	for _, list := range sets {
		for _, b := range list {
			a, ok := byBucket[b.BucketStart]
			if !ok {
				a = &acc{}
				byBucket[b.BucketStart] = a
			}
			a.count += b.Count
			if b.Sum != nil {
				a.sum += *b.Sum
				a.hasSum = true
			}
			if b.Min != nil {
				if !a.hasMin || *b.Min < a.minVal {
					a.minVal = *b.Min
					a.hasMin = true
				}
			}
			if b.Max != nil {
				if !a.hasMax || *b.Max > a.maxVal {
					a.maxVal = *b.Max
					a.hasMax = true
				}
			}
		}
	}
	keys := make([]string, 0, len(byBucket))
	for k := range byBucket {
		keys = append(keys, k)
	}
	sortBucketKeys(keys)
	out := make([]crossServiceHistogramBucket, 0, len(keys))
	for _, k := range keys {
		a := byBucket[k]
		row := crossServiceHistogramBucket{
			BucketStart: k,
			Count:       a.count,
		}
		if a.hasSum {
			row.Sum = ptrFloat(a.sum)
		}
		if a.hasMin {
			row.Min = ptrFloat(a.minVal)
		}
		if a.hasMax {
			row.Max = ptrFloat(a.maxVal)
		}
		out = append(out, row)
	}
	return out
}

func computeCrossServiceTotals(metricType string, groups []crossServiceGroupResult) []crossServiceTotalBucket {
	type acc struct {
		groupCount  int
		sampleCount int64
		sumOfAvgs   float64
		avgCount    int
		minVal      float64
		hasMin      bool
		maxVal      float64
		hasMax      bool
		increase    float64
		hasIncrease bool
		rate        float64
		hasRate     bool
		sum         float64
		hasSum      bool
		hasReset    bool
		count       int64
	}
	byBucket := make(map[string]*acc)
	isHist := isHistogramMetricType(metricType)
	for _, g := range groups {
		if isHist {
			for _, b := range g.HistogramBuckets {
				a, ok := byBucket[b.BucketStart]
				if !ok {
					a = &acc{}
					byBucket[b.BucketStart] = a
				}
				a.groupCount++
				a.count += b.Count
				if b.Sum != nil {
					a.sum += *b.Sum
					a.hasSum = true
				}
				if b.Min != nil && (!a.hasMin || *b.Min < a.minVal) {
					a.minVal = *b.Min
					a.hasMin = true
				}
				if b.Max != nil && (!a.hasMax || *b.Max > a.maxVal) {
					a.maxVal = *b.Max
					a.hasMax = true
				}
			}
			continue
		}
		for _, b := range g.ScalarBuckets {
			a, ok := byBucket[b.BucketStart]
			if !ok {
				a = &acc{}
				byBucket[b.BucketStart] = a
			}
			a.groupCount++
			a.sampleCount += b.SampleCount
			if b.Avg != nil && !math.IsNaN(*b.Avg) && !math.IsInf(*b.Avg, 0) {
				a.sumOfAvgs += *b.Avg
				a.avgCount++
			}
			if b.Min != nil && (!a.hasMin || *b.Min < a.minVal) {
				a.minVal = *b.Min
				a.hasMin = true
			}
			if b.Max != nil && (!a.hasMax || *b.Max > a.maxVal) {
				a.maxVal = *b.Max
				a.hasMax = true
			}
			if b.Increase != nil && !math.IsNaN(*b.Increase) && !math.IsInf(*b.Increase, 0) {
				a.increase += *b.Increase
				a.hasIncrease = true
			}
			if b.Rate != nil && !math.IsNaN(*b.Rate) && !math.IsInf(*b.Rate, 0) {
				a.rate += *b.Rate
				a.hasRate = true
			}
			if b.Sum != nil && !math.IsNaN(*b.Sum) && !math.IsInf(*b.Sum, 0) {
				a.sum += *b.Sum
				a.hasSum = true
			}
			if b.HasReset {
				a.hasReset = true
			}
		}
	}

	keys := make([]string, 0, len(byBucket))
	for k := range byBucket {
		keys = append(keys, k)
	}
	sortBucketKeys(keys)

	out := make([]crossServiceTotalBucket, 0, len(keys))
	for _, k := range keys {
		a := byBucket[k]
		row := crossServiceTotalBucket{
			BucketStart: k,
			GroupCount:  a.groupCount,
		}
		if isHist {
			row.Count = a.count
			if a.hasSum {
				row.Sum = ptrFloat(a.sum)
			}
			if a.hasMin {
				row.Min = ptrFloat(a.minVal)
			}
			if a.hasMax {
				row.Max = ptrFloat(a.maxVal)
			}
		} else if metricType == "Gauge" {
			row.SampleCount = a.sampleCount
			if a.avgCount > 0 {
				row.SumOfAvgs = ptrFloat(a.sumOfAvgs)
				row.AvgOfAvgs = ptrFloat(a.sumOfAvgs / float64(a.avgCount))
			}
			if a.hasMin {
				row.Min = ptrFloat(a.minVal)
			}
			if a.hasMax {
				row.Max = ptrFloat(a.maxVal)
			}
		} else {
			row.SampleCount = a.sampleCount
			row.HasReset = a.hasReset
			if a.hasIncrease {
				row.Increase = ptrFloat(a.increase)
			}
			if a.hasRate {
				row.Rate = ptrFloat(a.rate)
			}
			if a.hasSum {
				row.Sum = ptrFloat(a.sum)
			}
		}
		out = append(out, row)
	}
	return out
}

func updateMaxPeak(cur **crossServicePeakPoint, bucket string, val float64) {
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return
	}
	if *cur == nil || val > (*cur).Value {
		*cur = &crossServicePeakPoint{BucketStart: bucket, Value: val}
	}
}

func updateMinPeak(cur **crossServicePeakPoint, bucket string, val float64) {
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return
	}
	if *cur == nil || val < (*cur).Value {
		*cur = &crossServicePeakPoint{BucketStart: bucket, Value: val}
	}
}

func computeCrossServicePeaks(metricType string, groups []crossServiceGroupResult, totals []crossServiceTotalBucket) *crossServicePeaks {
	if len(totals) == 0 {
		return nil
	}
	peaks := &crossServicePeaks{}
	isHist := isHistogramMetricType(metricType)
	for _, t := range totals {
		if isHist {
			updateMaxPeak(&peaks.MaxCount, t.BucketStart, float64(t.Count))
		} else if metricType == "Gauge" {
			if t.SumOfAvgs != nil {
				updateMaxPeak(&peaks.MaxSumOfAvgs, t.BucketStart, *t.SumOfAvgs)
				updateMinPeak(&peaks.MinSumOfAvgs, t.BucketStart, *t.SumOfAvgs)
			}
			if t.AvgOfAvgs != nil {
				updateMaxPeak(&peaks.MaxAvg, t.BucketStart, *t.AvgOfAvgs)
				updateMinPeak(&peaks.MinAvg, t.BucketStart, *t.AvgOfAvgs)
			}
		} else {
			if t.Rate != nil {
				updateMaxPeak(&peaks.MaxRate, t.BucketStart, *t.Rate)
			}
			if t.Increase != nil {
				updateMaxPeak(&peaks.MaxIncrease, t.BucketStart, *t.Increase)
			}
		}
	}
	if isHist {
		for _, g := range groups {
			for _, b := range g.HistogramBuckets {
				for q, v := range b.Quantiles {
					if math.IsNaN(v) || math.IsInf(v, 0) {
						continue
					}
					if peaks.MaxQuantiles == nil {
						peaks.MaxQuantiles = make(map[string]crossServicePeakPoint)
					}
					cur, ok := peaks.MaxQuantiles[q]
					if !ok || v > cur.Value {
						peaks.MaxQuantiles[q] = crossServicePeakPoint{BucketStart: b.BucketStart, Value: v}
					}
				}
			}
		}
	}
	return peaks
}
