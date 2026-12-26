package rpc

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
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

type discoveryOptions struct {
	Kind            string            `json:"kind"`
	Signal          string            `json:"signal,omitempty"`
	OwnerType       string            `json:"ownerType,omitempty"`
	ServiceName     *string           `json:"serviceName,omitempty"`
	Namespace       *string           `json:"namespace,omitempty"`
	ServiceIdentity *string           `json:"serviceIdentity,omitempty"`
	TargetIdentity  *string           `json:"targetIdentity,omitempty"`
	Key             *string           `json:"key,omitempty"`
	StartTime       *string           `json:"startTime,omitempty"`
	EndTime         *string           `json:"endTime,omitempty"`
	Limit           *uint64           `json:"limit,omitempty"`
	Offset          uint64            `json:"offset,omitempty"`
	Term            string            `json:"term,omitempty"`
	SortBy          string            `json:"sortBy,omitempty"`
	SortDirection   string            `json:"sortDirection,omitempty"`
	Queries         *discoveryQueries `json:"queries,omitempty"`
	ValueKind       string            `json:"valueKind,omitempty"`
	ValueRef        string            `json:"valueRef,omitempty"`
	Locale          string            `json:"locale,omitempty"`
}

// A false predicate excludes a signal whose fields cannot satisfy the Home query.
// A null predicate selects all records in the time window.
type discoveryQueries struct {
	Traces  json.RawMessage `json:"traces"`
	Logs    json.RawMessage `json:"logs"`
	Metrics json.RawMessage `json:"metrics"`
}

func (h *Handler) discoverTelemetry(ctx context.Context, rawParams json.RawMessage) (any, error) {
	options, err := decodeDiscoveryOptions(rawParams)
	if err != nil {
		return nil, err
	}
	if isHomeDiscoveryKind(options.Kind) {
		return h.discoverHomeValues(ctx, options)
	}
	plan, err := discoveryPlanFor(options, false)
	if err != nil {
		return nil, err
	}
	return handlerRead(ctx, h, func(db *sql.DB) (json.RawMessage, error) {
		var result []byte
		err := db.QueryRowContext(ctx, plan.statement, plan.args...).Scan(&result)
		return result, err
	})
}

func isHomeDiscoveryKind(kind string) bool {
	return kind == "home-values" || kind == "home-value"
}

type discoveryPlan struct {
	statement string
	args      []any
}

func (h *Handler) getServiceLabels(ctx context.Context, rawParams json.RawMessage) (any, error) {
	ref, err := parseSingleIDParam(rawParams, jsonrpc2.ErrInvalidParams, discovery.NormalizeServiceRef)
	if err != nil {
		return nil, err
	}
	return handlerRead(ctx, h, func(db *sql.DB) (map[string]string, error) {
		var name, namespace string
		err := db.QueryRowContext(ctx, `select name,namespace from search_services where ref=$1`, ref).Scan(&name, &namespace)
		if err == sql.ErrNoRows {
			return nil, ErrHomeValueUnavailable
		}
		return map[string]string{"serviceName": name, "serviceNamespace": namespace}, err
	})
}

func (h *Handler) getServiceCount(ctx context.Context, rawParams json.RawMessage) (any, error) {
	if err := validateNoParams(rawParams); err != nil {
		return nil, err
	}
	return handlerRead(ctx, h, func(db *sql.DB) (int64, error) {
		var count int64
		err := db.QueryRowContext(ctx, discovery.ServiceCount()).Scan(&count)
		return count, err
	})
}

func discoveryKeySet(keys ...string) map[string]struct{} {
	out := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		out[k] = struct{}{}
	}
	return out
}

var allowedDiscoveryFields = map[string]map[string]struct{}{
	"services":         discoveryKeySet("kind", "startTime", "endTime", "limit", "offset", "term", "serviceName", "namespace", "serviceIdentity", "queries"),
	"connections":      discoveryKeySet("kind", "serviceIdentity", "startTime", "endTime", "limit", "offset", "term", "queries"),
	"connection-spans": discoveryKeySet("kind", "serviceIdentity", "targetIdentity", "startTime", "endTime", "limit", "offset", "term", "queries"),
	"keys":             discoveryKeySet("kind", "signal", "ownerType", "startTime", "endTime", "limit", "offset", "term", "serviceName", "namespace", "serviceIdentity", "queries"),
	"values":           discoveryKeySet("kind", "signal", "ownerType", "key", "startTime", "endTime", "limit", "offset", "term", "serviceName", "namespace", "serviceIdentity", "queries", "sortBy", "sortDirection"),
	"home-values":      discoveryKeySet("kind", "ownerType", "key", "startTime", "endTime", "limit", "offset", "term", "serviceName", "namespace", "serviceIdentity", "queries", "sortBy", "sortDirection", "valueKind", "locale"),
	"home-value":       discoveryKeySet("kind", "valueRef"),
}

var allowedDiscoveryQueries = discoveryKeySet("traces", "logs", "metrics")

// scanExactObjectFields decodes a single JSON object and rejects duplicate keys
// or trailing tokens so case-folded or repeated keys cannot overwrite silently.
func scanExactObjectFields(trimmed []byte) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, jsonrpc2.ErrInvalidParams
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, jsonrpc2.ErrInvalidParams
	}
	fields := make(map[string]json.RawMessage)
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, jsonrpc2.ErrInvalidParams
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, jsonrpc2.ErrInvalidParams
		}
		if _, exists := fields[key]; exists {
			return nil, jsonrpc2.ErrInvalidParams
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, jsonrpc2.ErrInvalidParams
		}
		fields[key] = val
	}
	endTok, err := dec.Token()
	if err != nil {
		return nil, jsonrpc2.ErrInvalidParams
	}
	if delim, ok := endTok.(json.Delim); !ok || delim != '}' {
		return nil, jsonrpc2.ErrInvalidParams
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, jsonrpc2.ErrInvalidParams
	}
	return fields, nil
}

func decodeDiscoveryOptions(raw json.RawMessage) (discoveryOptions, error) {
	var params []json.RawMessage
	if err := json.Unmarshal(raw, &params); err != nil || len(params) != 1 {
		return discoveryOptions{}, jsonrpc2.ErrInvalidParams
	}
	trimmed := bytes.TrimSpace(params[0])
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return discoveryOptions{}, jsonrpc2.ErrInvalidParams
	}
	rawFields, err := scanExactObjectFields(trimmed)
	if err != nil {
		return discoveryOptions{}, err
	}
	var options discoveryOptions
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&options); err != nil {
		return discoveryOptions{}, jsonrpc2.ErrInvalidParams
	}
	allowed, knownKind := allowedDiscoveryFields[options.Kind]
	if !knownKind {
		return discoveryOptions{}, jsonrpc2.ErrInvalidParams
	}
	for field := range rawFields {
		if _, ok := allowed[field]; !ok {
			return discoveryOptions{}, fmt.Errorf("option %q is not valid for kind %q: %w", field, options.Kind, jsonrpc2.ErrInvalidParams)
		}
	}
	if rawQueries, ok := rawFields["queries"]; ok {
		trimmedQueries := bytes.TrimSpace(rawQueries)
		if len(trimmedQueries) > 0 && !bytes.Equal(trimmedQueries, []byte("null")) {
			queryFields, err := scanExactObjectFields(trimmedQueries)
			if err != nil {
				return discoveryOptions{}, err
			}
			for field := range queryFields {
				if _, ok := allowedDiscoveryQueries[field]; !ok {
					return discoveryOptions{}, fmt.Errorf("queries key %q is not valid: %w", field, jsonrpc2.ErrInvalidParams)
				}
			}
		}
	}
	if err := validateDiscoveryStructFields(options); err != nil {
		return discoveryOptions{}, err
	}
	return options, nil
}

var discoveryOptionChecks = []struct {
	field string
	isSet func(discoveryOptions) bool
}{
	{"signal", func(o discoveryOptions) bool { return o.Signal != "" }},
	{"ownerType", func(o discoveryOptions) bool { return o.OwnerType != "" }},
	{"serviceName", func(o discoveryOptions) bool { return o.ServiceName != nil }},
	{"namespace", func(o discoveryOptions) bool { return o.Namespace != nil }},
	{"serviceIdentity", func(o discoveryOptions) bool { return o.ServiceIdentity != nil }},
	{"targetIdentity", func(o discoveryOptions) bool { return o.TargetIdentity != nil }},
	{"key", func(o discoveryOptions) bool { return o.Key != nil }},
	{"startTime", func(o discoveryOptions) bool { return o.StartTime != nil }},
	{"endTime", func(o discoveryOptions) bool { return o.EndTime != nil }},
	{"limit", func(o discoveryOptions) bool { return o.Limit != nil }},
	{"offset", func(o discoveryOptions) bool { return o.Offset != 0 }},
	{"term", func(o discoveryOptions) bool { return o.Term != "" }},
	{"sortBy", func(o discoveryOptions) bool { return o.SortBy != "" }},
	{"sortDirection", func(o discoveryOptions) bool { return o.SortDirection != "" }},
	{"queries", func(o discoveryOptions) bool { return o.Queries != nil }},
	{"valueKind", func(o discoveryOptions) bool { return o.ValueKind != "" }},
	{"valueRef", func(o discoveryOptions) bool { return o.ValueRef != "" }},
	{"locale", func(o discoveryOptions) bool { return o.Locale != "" }},
}

func validateDiscoveryStructFields(options discoveryOptions) error {
	allowed, ok := allowedDiscoveryFields[options.Kind]
	if !ok {
		return jsonrpc2.ErrInvalidParams
	}
	for _, check := range discoveryOptionChecks {
		if check.isSet(options) {
			if _, permitted := allowed[check.field]; !permitted {
				return jsonrpc2.ErrInvalidParams
			}
		}
	}
	if options.Kind == "home-value" && options.ValueRef == "" {
		return jsonrpc2.ErrInvalidParams
	}
	return nil
}

type discoveryRangeAndSort struct {
	limit         uint64
	sortDirection string
}

func parseDiscoveryRangeAndSort(options discoveryOptions, defaultLimit, minLimit, maxLimit uint64) (discoveryRangeAndSort, error) {
	if (options.SortBy != "" && options.SortBy != "name" && options.SortBy != "frequency") ||
		(options.SortDirection != "" && options.SortDirection != "asc" && options.SortDirection != "desc") {
		return discoveryRangeAndSort{}, jsonrpc2.ErrInvalidParams
	}
	for _, bound := range []*string{options.StartTime, options.EndTime} {
		if bound != nil {
			if _, err := strconv.ParseUint(*bound, 10, 64); err != nil {
				return discoveryRangeAndSort{}, jsonrpc2.ErrInvalidParams
			}
		}
	}
	limit := defaultLimit
	if options.Limit != nil {
		limit = *options.Limit
	}
	if limit < minLimit || limit > maxLimit || options.Offset > 1_000_000_000 {
		return discoveryRangeAndSort{}, jsonrpc2.ErrInvalidParams
	}
	direction := "desc"
	if options.SortDirection == "asc" || (options.SortDirection == "" && options.SortBy == "name") {
		direction = "asc"
	}
	return discoveryRangeAndSort{limit: limit, sortDirection: direction}, nil
}

func discoveryPlanFor(options discoveryOptions, native bool) (*discoveryPlan, error) {
	if err := validateDiscoveryStructFields(options); err != nil {
		return nil, err
	}
	if isHomeDiscoveryKind(options.Kind) {
		return nil, jsonrpc2.ErrInvalidParams
	}
	rangeAndSort, err := parseDiscoveryRangeAndSort(options, 100, 1, 500)
	if err != nil {
		return nil, err
	}
	limit := rangeAndSort.limit
	query := discovery.Query{StartTime: options.StartTime, EndTime: options.EndTime, ServiceName: options.ServiceName, Namespace: options.Namespace, ServiceIdentity: options.ServiceIdentity, Native: native}
	if options.Kind == "connections" || options.Kind == "connection-spans" {
		if options.ServiceIdentity == nil || (options.Kind == "connection-spans" && options.TargetIdentity == nil) {
			return nil, jsonrpc2.ErrInvalidParams
		}
		if options.Queries == nil {
			options.Queries = &discoveryQueries{}
		}
	}
	var prefix string
	var args []any
	if options.Queries != nil {
		var err error
		prefix, args, err = discoverySearchSources(options)
		if err != nil {
			return nil, fmt.Errorf("%v: %w", err, jsonrpc2.ErrInvalidParams)
		}
		if options.Kind == "services" {
			query.Sources = discovery.Sources{Spans: "home_spans", Logs: "home_logs", MetricResources: "home_metric_resources"}
		} else {
			query.Sources = discovery.Sources{Spans: "home_spans", Logs: "home_logs", Metrics: "home_metrics"}
			if options.Kind == "connections" && (len(bytes.TrimSpace(options.Queries.Metrics)) == 0 || bytes.Equal(bytes.TrimSpace(options.Queries.Metrics), []byte("null"))) {
				// Service counts already select the owning points by time. Without
				// a metric search expression there is no additional identity-level
				// eligibility to reconstruct through the latest-descriptor view.
				query.Sources.Metrics = ""
			}
		}
	}
	var statement, search, order string
	builder := discovery.Builder{Offset: len(args)}
	switch options.Kind {
	case "connections":
		statement = builder.ServiceConnections(query)
		search = "entry::varchar"
		order = "json_extract_string(entry, '$.source.serviceIdentity'), json_extract_string(entry, '$.target.serviceIdentity')"
	case "connection-spans":
		statement = builder.ServiceConnectionSpans(query, *options.TargetIdentity)
		search = "json_extract_string(entry, '$.name')"
		order = "json_extract_string(entry, '$.startTime')::ubigint, json_extract_string(entry, '$.traceId'), json_extract_string(entry, '$.spanId')"
	case "services":
		statement = builder.Services(query)
		search = "concat(json_extract_string(entry, '$.serviceNamespace'), ' ', json_extract_string(entry, '$.serviceName'))"
		order = "json_extract_string(entry, '$.serviceNamespace'), json_extract_string(entry, '$.serviceName'), json_extract_string(entry, '$.serviceIdentity')"
	case "keys", "values":
		location := discovery.Location{Signal: options.Signal, OwnerType: options.OwnerType}
		if options.Kind == "keys" {
			records, err := builder.KeyRecordsFrom(options.Signal, options.OwnerType, query)
			if err != nil {
				return nil, fmt.Errorf("%v: %w", err, jsonrpc2.ErrInvalidParams)
			}
			statement = builder.Keys(query, location, records)
			search = "json_extract_string(entry, '$.key')"
			order = "json_extract_string(entry, '$.key'), json_extract_string(entry, '$.kind')"
		} else {
			if options.Key == nil {
				return nil, jsonrpc2.ErrInvalidParams
			}
			records, err := builder.ValueRecordsFrom(options.Signal, options.OwnerType, query)
			if err != nil {
				return nil, fmt.Errorf("%v: %w", err, jsonrpc2.ErrInvalidParams)
			}
			statement = builder.Values(query, location, records, *options.Key)
			search = "json_extract(entry, '$.value')::varchar"
			order = "json_extract(entry, '$.count')::ubigint desc, json_extract(entry, '$.value')::varchar"
			if options.SortBy != "" || options.SortDirection != "" {
				field := "json_extract(entry, '$.count')::ubigint"
				if options.SortBy == "name" {
					field = "coalesce(json_extract_string(entry, '$.value.value'), json_extract(entry, '$.value')::varchar)"
				}
				order = field + " " + rangeAndSort.sortDirection + ", json_extract(entry, '$.value')::varchar"
			}
		}
	default:
		return nil, jsonrpc2.ErrInvalidParams
	}
	if native {
		switch options.Kind {
		case "services":
			search = "(select concat(s.namespace, ' ', s.name) from search_services s where s.ref=entry.serviceIdentity)"
			order = "(select s.namespace from search_services s where s.ref=entry.serviceIdentity),(select s.name from search_services s where s.ref=entry.serviceIdentity),entry.serviceIdentity"
		case "connections":
			// Text filtering retains the established searchable representation,
			// including quoted nanosecond timestamps; output stays native.
			search = `to_json(struct_update(entry,
                source := struct_update(entry.source, lastSeen := entry.source.lastSeen::varchar,
                    serviceName := (select name from search_services where ref=entry.source.serviceIdentity),
                    serviceNamespace := (select namespace from search_services where ref=entry.source.serviceIdentity)),
                target := struct_update(entry.target, lastSeen := entry.target.lastSeen::varchar,
                    serviceName := (select name from search_services where ref=entry.target.serviceIdentity),
                    serviceNamespace := (select namespace from search_services where ref=entry.target.serviceIdentity))))::varchar`
			order = "entry.source.serviceIdentity,entry.target.serviceIdentity"
		case "connection-spans":
			search = "entry.name"
			order = "entry.startTime,entry.traceId,entry.spanId"
		case "keys":
			search = "entry.key"
			order = "entry.key,entry.kind"
		case "values":
			search = "entry.identity"
			order = "entry.count desc,entry.identity"
			if options.SortBy != "" || options.SortDirection != "" {
				field := "entry.count"
				if options.SortBy == "name" {
					field = "coalesce(json_extract_string(entry.identity, '$.value'), entry.identity)"
				}
				order = field + " " + rangeAndSort.sortDirection + ",entry.identity"
			}
		}
	}
	if prefix == "" {
		prefix = "with "
	} else {
		prefix += ", "
	}
	filtered := "select entry from discovered"
	if options.Term != "" {
		filtered += " where contains(lower(" + search + "), lower(" + builder.Bind(options.Term) + "))"
	}
	statement = prefix + "discovered as (" + statement + "), filtered as (" + filtered + "), ordered as (select entry, row_number() over(order by " + order + ") as ordinal from filtered order by " + order + " offset " + strconv.FormatUint(options.Offset, 10) + " limit " + strconv.FormatUint(limit+1, 10) + "), page as (select * from ordered order by ordinal limit " + strconv.FormatUint(limit, 10) + ") "
	totals := options.Queries != nil && options.Kind == "services"
	metricsTotal := "(select coalesce(len(list_distinct(flatten(list(metric_ids)))), 0) from home_metric_resources)"
	if native {
		statement += "select coalesce((select list(entry order by ordinal) from page), []) as items, (select count(*) from ordered)>" + strconv.FormatUint(limit, 10) + " as truncated"
		if totals {
			statement += ", struct_pack(home := (select count(*) from filtered), traces := (select count(distinct trace_id) from home_spans), logs := (select count(*) from home_logs), metrics := " + metricsTotal + ") as totals"
		}
	} else {
		statement += "select json_object('rows', coalesce((select list(json_array(entry) order by ordinal) from page), []), 'truncated', (select count(*) from ordered)>" + strconv.FormatUint(limit, 10)
		if totals {
			statement += ", 'totals', json_object('home', (select count(*) from filtered), 'traces', (select count(distinct trace_id) from home_spans), 'logs', (select count(*) from home_logs), 'metrics', " + metricsTotal + ")"
		}
		statement += ", 'columns', json_array(json_object('name', 'entry', 'type', 'JSON')))::varchar"
	}
	return &discoveryPlan{statement: statement, args: append(args, builder.Args()...)}, nil
}

func discoverySearchSources(options discoveryOptions) (string, []any, error) {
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
		name    string
		signal  string
		table   string
		columns string
		query   json.RawMessage
		build   func(*search.QueryNode, timerange.TimeRange, *searchindex.SharedScope) (string, []any, error)
		tree    *search.QueryNode
		skip    bool
	}
	serviceColumns := options.Kind == "services"
	signals := []signalSpec{
		{
			name:   "home_spans",
			signal: "span",
			table:  "spans",
			query:  options.Queries.Traces,
			build: func(node *search.QueryNode, tr timerange.TimeRange, shared *searchindex.SharedScope) (string, []any, error) {
				if serviceColumns {
					return spans.MatchingColumnsSQLWithScope(node, tr, shared, "s.trace_id, s.start_time, s.status_code, s.resource")
				}
				return spans.MatchingRowsSQLWithScope(node, tr, shared)
			},
		},
		{
			name:   "home_logs",
			signal: "log",
			table:  "logs",
			query:  options.Queries.Logs,
			build: func(node *search.QueryNode, tr timerange.TimeRange, shared *searchindex.SharedScope) (string, []any, error) {
				if serviceColumns {
					return logs.MatchingColumnsSQLWithScope(node, tr, shared, "l.timestamp, l.observed_timestamp, l.severity_number, l.resource")
				}
				return logs.MatchingRowsSQLWithScope(node, tr, shared)
			},
		},
		{
			name:   "home_metrics",
			signal: "metric",
			table:  "metrics",
			query:  options.Queries.Metrics,
			build:  metrics.MatchingRowsSQLWithScope,
		},
	}
	if serviceColumns {
		signals[0].columns = "trace_id, start_time, status_code, resource"
		signals[1].columns = "timestamp, observed_timestamp, severity_number, resource"
	}
	sharedQueries := make([]searchindex.SharedSignalQuery, 0, len(signals))
	for i := range signals {
		if bytes.Equal(bytes.TrimSpace(signals[i].query), []byte("false")) {
			signals[i].skip = true
			continue
		}
		if len(signals[i].query) > 0 && !bytes.Equal(bytes.TrimSpace(signals[i].query), []byte("null")) {
			if err := json.Unmarshal(signals[i].query, &signals[i].tree); err != nil {
				return "", nil, err
			}
		}
		sharedQueries = append(sharedQueries, searchindex.SharedSignalQuery{
			Signal: signals[i].signal,
			Node:   signals[i].tree,
		})
	}
	shared := searchindex.NewSharedScope(sharedQueries)
	ctes := make([]string, 0, len(signals)+2)
	var args []any
	if shared != nil {
		ctes = append(ctes, shared.CTEs())
		args = append(args, shared.Args()...)
	}
	for _, signal := range signals {
		if serviceColumns && signal.signal == "metric" {
			metricCTEs, metricArgs, err := serviceMetricSourceCTEs(signal.tree, signal.skip, window, shared, len(args))
			if err != nil {
				return "", nil, err
			}
			ctes = append(ctes, metricCTEs...)
			args = append(args, metricArgs...)
			continue
		}
		if signal.skip {
			cols := "*"
			if signal.columns != "" {
				cols = signal.columns
			}
			ctes = append(ctes, signal.name+" as (select "+cols+" from "+signal.table+" where false)")
			continue
		}
		statement, params, err := signal.build(signal.tree, window, shared)
		if err != nil {
			return "", nil, err
		}
		ctes = append(ctes, signal.name+" as ("+search.RebaseParameters(statement, len(args))+")")
		args = append(args, params...)
	}
	return "with " + strings.Join(ctes, ", "), args, nil
}

func serviceMetricSourceCTEs(tree *search.QueryNode, skip bool, window timerange.TimeRange, shared *searchindex.SharedScope, argOffset int) ([]string, []any, error) {
	const aggSelect = "select d.resource_id, list(distinct d.metric_id) as metric_ids, count(*) as data_point_count, coalesce(sum(d.exemplar_count), 0) as exemplar_count, max(d.timestamp) as last_seen from metric_points d"
	if skip {
		return []string{"home_metric_resources as materialized (" + aggSelect + " where false group by d.resource_id)"}, nil, nil
	}
	var ctes []string
	var args []any
	var filters []string
	if tree != nil {
		candSQL, candParams, err := metrics.CandidateIDsSQLWithScope(tree, shared)
		if err != nil {
			return nil, nil, err
		}
		ctes = append(ctes, "home_metric_candidates as materialized ("+search.RebaseParameters(candSQL, argOffset)+")")
		args = append(args, candParams...)
		filters = append(filters, "d.metric_id in (select id from home_metric_candidates)")
	}
	dpCond, dpParams := search.TimePredicate("d.timestamp", window.Start, window.End)
	if dpCond != "" {
		filters = append([]string{search.RebaseParameters(dpCond, argOffset+len(args))}, filters...)
		args = append(args, search.Arguments(dpParams)...)
	}
	whereClause := ""
	if len(filters) > 0 {
		whereClause = " where " + strings.Join(filters, " and ")
	}
	ctes = append(ctes, "home_metric_resources as materialized ("+aggSelect+whereClause+" group by d.resource_id)")
	return ctes, args, nil
}
