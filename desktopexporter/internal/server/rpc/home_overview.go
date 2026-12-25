package rpc

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
	"golang.org/x/exp/jsonrpc2"
)

type homeOverviewOptions struct {
	StartTime       *string           `json:"startTime,omitempty"`
	EndTime         *string           `json:"endTime,omitempty"`
	TargetBuckets   *int              `json:"targetBuckets,omitempty"`
	ServiceName     *string           `json:"serviceName,omitempty"`
	Namespace       *string           `json:"namespace,omitempty"`
	ServiceIdentity *string           `json:"serviceIdentity,omitempty"`
	Queries         *discoveryQueries `json:"queries,omitempty"`
}

var allowedHomeOverviewFields = discoveryKeySet(
	"startTime",
	"endTime",
	"targetBuckets",
	"serviceName",
	"namespace",
	"serviceIdentity",
	"queries",
)

func decodeHomeOverviewOptions(raw json.RawMessage) (homeOverviewOptions, error) {
	var params []json.RawMessage
	if err := json.Unmarshal(raw, &params); err != nil {
		return homeOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	if len(params) == 0 {
		return homeOverviewOptions{}, nil
	}
	if len(params) != 1 {
		return homeOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	trimmed := bytes.TrimSpace(params[0])
	if bytes.Equal(trimmed, []byte("null")) {
		return homeOverviewOptions{}, nil
	}
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return homeOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	rawFields, err := scanExactObjectFields(trimmed)
	if err != nil {
		return homeOverviewOptions{}, err
	}
	for key := range rawFields {
		if _, ok := allowedHomeOverviewFields[key]; !ok {
			return homeOverviewOptions{}, jsonrpc2.ErrInvalidParams
		}
	}
	if rawQueries, ok := rawFields["queries"]; ok && !bytes.Equal(bytes.TrimSpace(rawQueries), []byte("null")) {
		queryFields, err := scanExactObjectFields(bytes.TrimSpace(rawQueries))
		if err != nil {
			return homeOverviewOptions{}, err
		}
		for key := range queryFields {
			if _, ok := allowedDiscoveryQueries[key]; !ok {
				return homeOverviewOptions{}, jsonrpc2.ErrInvalidParams
			}
		}
	}
	var options homeOverviewOptions
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&options); err != nil {
		return homeOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	if _, err := dec.Token(); err != io.EOF {
		return homeOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	for _, bound := range []*string{options.StartTime, options.EndTime} {
		if bound != nil {
			if _, err := strconv.ParseUint(*bound, 10, 64); err != nil {
				return homeOverviewOptions{}, jsonrpc2.ErrInvalidParams
			}
		}
	}
	if options.ServiceIdentity != nil {
		normalized, err := discovery.NormalizeServiceRef(*options.ServiceIdentity)
		if err != nil {
			return homeOverviewOptions{}, jsonrpc2.ErrInvalidParams
		}
		options.ServiceIdentity = &normalized
	}
	if options.TargetBuckets != nil && *options.TargetBuckets < 0 {
		return homeOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	return options, nil
}

func homeOverviewSearchSources(options homeOverviewOptions) (string, []any, error) {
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

	type signalSpec struct {
		name  string
		sig   string
		query json.RawMessage
		tree  *search.QueryNode
		skip  bool
	}
	signals := []signalSpec{
		{name: "home_spans", sig: "span", query: options.Queries.Traces},
		{name: "home_logs", sig: "log", query: options.Queries.Logs},
		{name: "home_metric_points", sig: "metric", query: options.Queries.Metrics},
	}
	sharedQueries := make([]searchindex.SharedSignalQuery, 0, len(signals))
	for i := range signals {
		trimmed := bytes.TrimSpace(signals[i].query)
		if bytes.Equal(trimmed, []byte("false")) {
			signals[i].skip = true
			continue
		}
		if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
			if err := json.Unmarshal(trimmed, &signals[i].tree); err != nil {
				return "", nil, err
			}
		}
		sharedQueries = append(sharedQueries, searchindex.SharedSignalQuery{
			Signal: signals[i].sig,
			Node:   signals[i].tree,
		})
	}
	shared := searchindex.NewSharedScope(sharedQueries)
	ctes := make([]string, 0, 5)
	var args []any
	if shared != nil {
		ctes = append(ctes, shared.CTEs())
		args = append(args, shared.Args()...)
	}

	// Spans
	if signals[0].skip {
		ctes = append(ctes, "home_spans as (select trace_id, start_time, status_code, resource from spans where false)")
	} else {
		statement, params, err := spans.MatchingColumnsSQLWithScope(signals[0].tree, window, shared, "s.trace_id, s.start_time, s.status_code, s.resource")
		if err != nil {
			return "", nil, err
		}
		if search.HasUntargetedText(signals[0].tree) {
			ctes = append(ctes, "home_spans as materialized ("+search.RebaseParameters(statement, len(args))+")")
		} else {
			ctes = append(ctes, "home_spans as ("+search.RebaseParameters(statement, len(args))+")")
		}
		args = append(args, params...)
	}

	// Logs
	if signals[1].skip {
		ctes = append(ctes, "home_logs as (select timestamp, observed_timestamp, severity_number, resource from logs where false)")
	} else {
		statement, params, err := logs.MatchingColumnsSQLWithScope(signals[1].tree, window, shared, "l.timestamp, l.observed_timestamp, l.severity_number, l.resource")
		if err != nil {
			return "", nil, err
		}
		ctes = append(ctes, "home_logs as ("+search.RebaseParameters(statement, len(args))+")")
		args = append(args, params...)
	}

	// Metric points
	if signals[2].skip {
		ctes = append(ctes, "home_metric_points as (select resource_id, timestamp from metric_points where false)")
	} else {
		var filters []string
		if signals[2].tree != nil {
			candSQL, candParams, err := metrics.CandidateIDsSQLWithScope(signals[2].tree, shared)
			if err != nil {
				return "", nil, err
			}
			ctes = append(ctes, "home_metric_candidates as materialized ("+search.RebaseParameters(candSQL, len(args))+")")
			args = append(args, candParams...)
			filters = append(filters, "d.metric_id in (select id from home_metric_candidates)")
		}
		dpCond, dpParams := search.TimePredicate("d.timestamp", window.Start, window.End)
		if dpCond != "" {
			filters = append([]string{search.RebaseParameters(dpCond, len(args))}, filters...)
			args = append(args, search.Arguments(dpParams)...)
		}
		whereClause := ""
		if len(filters) > 0 {
			whereClause = " where " + strings.Join(filters, " and ")
		}
		ctes = append(ctes, "home_metric_points as (select d.resource_id, d.timestamp from metric_points d"+whereClause+")")
	}

	return "with " + strings.Join(ctes, ", "), args, nil
}

func (h *Handler) getHomeOverview(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	options, err := decodeHomeOverviewOptions(req.Params)
	if err != nil {
		return nil, err
	}
	targetBuckets := discovery.DefaultOverviewTargetBuckets
	if options.TargetBuckets != nil {
		targetBuckets = discovery.ClampOverviewTargetBuckets(*options.TargetBuckets)
	}
	query := discovery.HomeOverviewQuery{
		StartTime:       options.StartTime,
		EndTime:         options.EndTime,
		TargetBuckets:   targetBuckets,
		ServiceName:     options.ServiceName,
		Namespace:       options.Namespace,
		ServiceIdentity: options.ServiceIdentity,
	}
	var prefix string
	var args []any
	if options.Queries != nil {
		var err error
		prefix, args, err = homeOverviewSearchSources(options)
		if err != nil {
			return nil, ErrInvalidQuery
		}
		query.Sources = discovery.OverviewSources{
			Spans:        "home_spans",
			Logs:         "home_logs",
			MetricPoints: "home_metric_points",
		}
	}
	builder := discovery.Builder{Offset: len(args)}
	statement := builder.HomeOverview(query)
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
