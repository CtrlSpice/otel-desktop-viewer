package rpc

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
	"golang.org/x/exp/jsonrpc2"
)

type metricsOverviewOptions struct {
	StartTime     *string         `json:"startTime,omitempty"`
	EndTime       *string         `json:"endTime,omitempty"`
	TargetBuckets *int            `json:"targetBuckets,omitempty"`
	Query         json.RawMessage `json:"query,omitempty"`
}

var allowedMetricsOverviewFields = discoveryKeySet(
	"startTime",
	"endTime",
	"targetBuckets",
	"query",
)

func decodeMetricsOverviewOptions(raw json.RawMessage) (metricsOverviewOptions, error) {
	var params []json.RawMessage
	if err := json.Unmarshal(raw, &params); err != nil {
		return metricsOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	if len(params) == 0 {
		return metricsOverviewOptions{}, nil
	}
	if len(params) != 1 {
		return metricsOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	trimmed := bytes.TrimSpace(params[0])
	if bytes.Equal(trimmed, []byte("null")) {
		return metricsOverviewOptions{}, nil
	}
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return metricsOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	rawFields, err := scanExactObjectFields(trimmed)
	if err != nil {
		return metricsOverviewOptions{}, err
	}
	for key := range rawFields {
		if _, ok := allowedMetricsOverviewFields[key]; !ok {
			return metricsOverviewOptions{}, jsonrpc2.ErrInvalidParams
		}
	}
	var options metricsOverviewOptions
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&options); err != nil {
		return metricsOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	if _, err := dec.Token(); err != io.EOF {
		return metricsOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	for _, bound := range []*string{options.StartTime, options.EndTime} {
		if bound != nil {
			if _, err := strconv.ParseUint(*bound, 10, 64); err != nil {
				return metricsOverviewOptions{}, jsonrpc2.ErrInvalidParams
			}
		}
	}
	if options.TargetBuckets != nil && *options.TargetBuckets < 0 {
		return metricsOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	return options, nil
}

func metricsOverviewSearchSource(options metricsOverviewOptions) (string, []any, error) {
	trimmed := bytes.TrimSpace(options.Query)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", nil, nil
	}
	var tree search.QueryNode
	if err := json.Unmarshal(trimmed, &tree); err != nil {
		return "", nil, err
	}
	if err := search.ValidateQueryTree(&tree); err != nil {
		return "", nil, err
	}
	var window timerange.TimeRange
	for index, bound := range []*string{options.StartTime, options.EndTime} {
		if bound == nil {
			continue
		}
		value, err := strconv.ParseUint(*bound, 10, 64)
		if err != nil {
			return "", nil, err
		}
		if index == 0 {
			window.Start = &value
		} else {
			window.End = &value
		}
	}
	shared := searchindex.NewSharedScope([]searchindex.SharedSignalQuery{{
		Signal: "metric",
		Node:   &tree,
	}})
	var ctes []string
	var args []any
	if shared != nil {
		ctes = append(ctes, shared.CTEs())
		args = append(args, shared.Args()...)
	}
	candSQL, candParams, err := metrics.CandidateIDsSQLWithScope(&tree, shared)
	if err != nil {
		return "", nil, err
	}
	ctes = append(ctes, "overview_metric_candidates as materialized ("+search.RebaseParameters(candSQL, len(args))+")")
	args = append(args, candParams...)

	filters := []string{"d.metric_id in (select id from overview_metric_candidates)"}
	dpCond, dpParams := search.TimePredicate("d.timestamp", window.Start, window.End)
	if dpCond != "" {
		filters = append([]string{search.RebaseParameters(dpCond, len(args))}, filters...)
		args = append(args, search.Arguments(dpParams)...)
	}
	ctes = append(ctes, "overview_metric_points as (select d.metric_id, d.resource_id, d.timestamp from metric_points d where "+strings.Join(filters, " and ")+")")
	return "with " + strings.Join(ctes, ", "), args, nil
}

func (h *Handler) getMetricsOverview(ctx context.Context, rawParams json.RawMessage) (any, error) {
	options, err := decodeMetricsOverviewOptions(rawParams)
	if err != nil {
		return nil, err
	}
	targetBuckets := discovery.DefaultOverviewTargetBuckets
	if options.TargetBuckets != nil {
		targetBuckets = discovery.ClampOverviewTargetBuckets(*options.TargetBuckets)
	}
	query := discovery.MetricsOverviewQuery{
		StartTime:     options.StartTime,
		EndTime:       options.EndTime,
		TargetBuckets: targetBuckets,
	}
	prefix, args, err := metricsOverviewSearchSource(options)
	if err != nil {
		return nil, ErrInvalidQuery
	}
	if prefix != "" {
		query.MetricPoints = "overview_metric_points"
	}
	builder := discovery.Builder{Offset: len(args)}
	statement := builder.MetricsOverview(query)
	if prefix == "" {
		statement = "with " + statement
	} else {
		statement = prefix + ", " + statement
	}
	allArgs := append(args, builder.Args()...)
	return handlerRead(ctx, h, func(db *sql.DB) (json.RawMessage, error) {
		var result []byte
		err := db.QueryRowContext(ctx, statement, allArgs...).Scan(&result)
		return result, err
	})
}
