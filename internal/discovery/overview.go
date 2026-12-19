package discovery

import (
	"strconv"
	"strings"
)

const (
	DefaultOverviewTargetBuckets = 48
	MinOverviewTargetBuckets     = 1
	MaxOverviewTargetBuckets     = 200
)

// OverviewSources names server-owned relations for overview bucketing.
// Empty names use the stored signal tables.
type OverviewSources struct {
	Spans        string
	Logs         string
	MetricPoints string
}

// HomeOverviewQuery configures the combined service activity overview query.
type HomeOverviewQuery struct {
	StartTime       *string
	EndTime         *string
	TargetBuckets   int
	ServiceName     *string
	Namespace       *string
	ServiceIdentity *string
	Sources         OverviewSources
}

// TracesOverviewQuery configures the per-service trace duration overview query.
type TracesOverviewQuery struct {
	StartTime     *string
	EndTime       *string
	TargetBuckets int
	SpansSource   string
}

// LogsOverviewQuery configures the logs severity-by-time overview query.
type LogsOverviewQuery struct {
	StartTime     *string
	EndTime       *string
	TargetBuckets int
	LogsSource    string
}

// MetricsOverviewQuery configures the metrics activity overview query.
type MetricsOverviewQuery struct {
	StartTime     *string
	EndTime       *string
	TargetBuckets int
	MetricPoints  string
}

// ClampOverviewTargetBuckets bounds targetBuckets to a safe chart range.
func ClampOverviewTargetBuckets(value int) int {
	if value <= 0 {
		return DefaultOverviewTargetBuckets
	}
	if value < MinOverviewTargetBuckets {
		return MinOverviewTargetBuckets
	}
	if value > MaxOverviewTargetBuckets {
		return MaxOverviewTargetBuckets
	}
	return value
}

// BucketStartExpr aligns a nanosecond timestamp to its exact UTC bucket start
// using hugeint integer division so large ubigint values do not lose precision.
func BucketStartExpr(tsExpr, widthExpr string) string {
	return "(((" + tsExpr + ")::hugeint // (" + widthExpr + ")::hugeint) * (" + widthExpr + ")::hugeint)::ubigint"
}

// OverviewWindowCTEs builds reusable window and bucket_width_ns CTEs from a
// relation exposing a nullable ubigint ts column.
func (b *Builder) OverviewWindowCTEs(timestampsCTE string, startTime, endTime *string, targetBuckets int) string {
	minExpr := "min(ts)"
	maxExpr := "max(ts)"
	if startTime != nil {
		minExpr = "coalesce(" + b.Bind(*startTime) + "::ubigint, min(ts))"
	}
	if endTime != nil {
		maxExpr = "coalesce(" + b.Bind(*endTime) + "::ubigint, max(ts))"
	}
	buckets := strconv.Itoa(ClampOverviewTargetBuckets(targetBuckets))
	return "overview_bounds as (" +
		"select " + minExpr + " as start_ns, " + maxExpr + " as end_ns from " + timestampsCTE +
		"), overview_span as (" +
		"select start_ns, end_ns, case " +
		"when start_ns is not null and end_ns is not null and end_ns >= start_ns " +
		"then least(end_ns::hugeint - start_ns::hugeint + 1, 9223372036854775807::hugeint)::bigint " +
		"end as span_ns from overview_bounds" +
		"), overview_width as (" +
		"select start_ns, end_ns, case " +
		"when span_ns is not null then bucket_width_ns(span_ns, " + buckets + "::bigint) " +
		"end as width_ns from overview_span" +
		")"
}

func (b *Builder) overviewServiceFilter(alias string, query HomeOverviewQuery) string {
	var conds []string
	if query.ServiceIdentity != nil {
		conds = append(conds, alias+".ref = "+b.Bind(*query.ServiceIdentity))
	}
	if query.ServiceName != nil {
		conds = append(conds, alias+".name = "+b.Bind(*query.ServiceName))
	}
	if query.Namespace != nil {
		conds = append(conds, alias+".namespace = "+b.Bind(*query.Namespace))
	}
	return joinConditions(conds...)
}

// HomeOverview builds a DuckDB query returning a JSON object with effective
// time window metadata and per-(bucket, serviceIdentity) activity counts across
// traces, metric datapoints, and logs.
func (b *Builder) HomeOverview(query HomeOverviewQuery) string {
	spansTable := source(query.Sources.Spans, "spans")
	logsTable := source(query.Sources.Logs, "logs")
	metricsTable := source(query.Sources.MetricPoints, "metric_points")
	baseQuery := Query{StartTime: query.StartTime, EndTime: query.EndTime}

	spanTime := b.timeWindowCondition("sp.start_time", baseQuery)
	logTime := b.logTimeCondition("lg", baseQuery)
	metricTime := b.timeWindowCondition("mp.timestamp", baseQuery)
	svcFilter := b.overviewServiceFilter("sv", query)

	spanWhere := joinConditions(spanTime, svcFilter)
	logWhere := joinConditions(logTime, svcFilter)
	metricWhere := joinConditions(metricTime, svcFilter)

	ctes := []string{
		"overview_spans as (" +
			"select sp.start_time as ts, sv.ref as service_identity, sp.trace_id, sp.status_code " +
			"from " + spansTable + " sp " +
			"join search_service_resources sr on sr.resource_id = sp.resource.id " +
			"join search_services sv on sv.ref = sr.service_ref " +
			"where " + spanWhere +
			")",
		"overview_logs as (" +
			"select coalesce(nullif(lg.timestamp, 0), lg.observed_timestamp) as ts, sv.ref as service_identity, lg.severity_number " +
			"from " + logsTable + " lg " +
			"join search_service_resources sr on sr.resource_id = lg.resource.id " +
			"join search_services sv on sv.ref = sr.service_ref " +
			"where " + logWhere +
			")",
		"overview_metrics as (" +
			"select mp.timestamp as ts, sv.ref as service_identity " +
			"from " + metricsTable + " mp " +
			"join search_service_resources sr on sr.resource_id = mp.resource_id " +
			"join search_services sv on sv.ref = sr.service_ref " +
			"where " + metricWhere +
			")",
		"overview_timestamps as (" +
			"select ts from overview_spans " +
			"union all select ts from overview_logs " +
			"union all select ts from overview_metrics" +
			")",
		b.OverviewWindowCTEs("overview_timestamps", query.StartTime, query.EndTime, query.TargetBuckets),
		"overview_span_buckets as (" +
			"select " + BucketStartExpr("os.ts", "ow.width_ns") + " as bucket_start, " +
			"os.service_identity, " +
			"count(distinct os.trace_id)::bigint as trace_count, " +
			"count(*) filter (where os.status_code = 2)::bigint as error_span_count " +
			"from overview_spans os " +
			"cross join overview_width ow " +
			"where ow.width_ns is not null " +
			"group by 1, 2" +
			")",
		"overview_log_buckets as (" +
			"select " + BucketStartExpr("ol.ts", "ow.width_ns") + " as bucket_start, " +
			"ol.service_identity, " +
			"count(*)::bigint as log_count, " +
			"count(*) filter (where ol.severity_number between 17 and 24)::bigint as error_log_count " +
			"from overview_logs ol " +
			"cross join overview_width ow " +
			"where ow.width_ns is not null " +
			"group by 1, 2" +
			")",
		"overview_metric_buckets as (" +
			"select " + BucketStartExpr("om.ts", "ow.width_ns") + " as bucket_start, " +
			"om.service_identity, " +
			"count(*)::bigint as metric_datapoint_count " +
			"from overview_metrics om " +
			"cross join overview_width ow " +
			"where ow.width_ns is not null " +
			"group by 1, 2" +
			")",
		"overview_keys as (" +
			"select bucket_start, service_identity from overview_span_buckets " +
			"union select bucket_start, service_identity from overview_log_buckets " +
			"union select bucket_start, service_identity from overview_metric_buckets" +
			")",
		"overview_buckets as (" +
			"select k.bucket_start, k.service_identity, sv.name as service_name, sv.namespace as service_namespace, " +
			"coalesce(sb.trace_count, 0)::bigint as trace_count, " +
			"coalesce(mb.metric_datapoint_count, 0)::bigint as metric_datapoint_count, " +
			"coalesce(lb.log_count, 0)::bigint as log_count, " +
			"(coalesce(sb.trace_count, 0) + coalesce(mb.metric_datapoint_count, 0) + coalesce(lb.log_count, 0))::bigint as total_count, " +
			"coalesce(sb.error_span_count, 0)::bigint as error_span_count, " +
			"coalesce(lb.error_log_count, 0)::bigint as error_log_count, " +
			"(coalesce(sb.error_span_count, 0) + coalesce(lb.error_log_count, 0))::bigint as error_count " +
			"from overview_keys k " +
			"join search_services sv on sv.ref = k.service_identity " +
			"left join overview_span_buckets sb on sb.bucket_start = k.bucket_start and sb.service_identity = k.service_identity " +
			"left join overview_log_buckets lb on lb.bucket_start = k.bucket_start and lb.service_identity = k.service_identity " +
			"left join overview_metric_buckets mb on mb.bucket_start = k.bucket_start and mb.service_identity = k.service_identity" +
			")",
	}

	return strings.Join(ctes, ", ") + " " +
		"select json_object(" +
		"'startTime', case when ow.width_ns is not null then ow.start_ns::varchar end, " +
		"'endTime', case when ow.width_ns is not null then ow.end_ns::varchar end, " +
		"'bucketWidthNs', ow.width_ns::varchar, " +
		"'buckets', coalesce((select list(json_object(" +
		"'bucketStart', b.bucket_start::varchar, " +
		"'serviceIdentity', b.service_identity, " +
		"'serviceName', b.service_name, " +
		"'serviceNamespace', b.service_namespace, " +
		"'traceCount', b.trace_count, " +
		"'metricDatapointCount', b.metric_datapoint_count, " +
		"'logCount', b.log_count, " +
		"'totalCount', b.total_count, " +
		"'errorSpanCount', b.error_span_count, " +
		"'errorLogCount', b.error_log_count, " +
		"'errorCount', b.error_count" +
		") order by b.bucket_start, b.service_namespace, b.service_name, b.service_identity) from overview_buckets b), [])" +
		")::varchar from overview_width ow"
}

// TracesOverview builds a DuckDB query returning a JSON object with effective
// time window metadata, duration bounds, and per-(bucket, serviceIdentity)
// trace counts, error counts, median durations, and max durations.
func (b *Builder) TracesOverview(query TracesOverviewQuery) string {
	spansTable := source(query.SpansSource, "spans")
	traceIDsWhere := "true"
	if query.SpansSource == "" {
		traceIDsWhere = b.timeWindowCondition("sp.start_time", Query{StartTime: query.StartTime, EndTime: query.EndTime})
	}

	ctes := []string{
		"overview_trace_ids as (" +
			"select distinct sp.trace_id from " + spansTable + " sp where " + traceIDsWhere +
			")",
		"overview_trace_spans as (" +
			"select sp.trace_id, sp.span_id, sp.parent_span_id, sp.start_time, sp.end_time, sp.status_code, sp.resource " +
			"from " + spansTable + " sp " +
			"join overview_trace_ids ti on ti.trace_id = sp.trace_id" +
			")",
		"overview_trace_bounds as (" +
			"select sp.trace_id, " +
			"min(sp.start_time) as min_start_time, " +
			"max(sp.end_time) as max_end_time, " +
			"bool_or(sp.status_code = 2) as has_error " +
			"from overview_trace_spans sp " +
			"group by sp.trace_id" +
			")",
		"overview_trace_roots as (" +
			"select distinct on (sp.trace_id) sp.trace_id, sp.start_time as root_start_time, sv.ref as service_identity " +
			"from overview_trace_spans sp " +
			"join search_service_resources sr on sr.resource_id = sp.resource.id " +
			"join search_services sv on sv.ref = sr.service_ref " +
			"order by sp.trace_id, case when sp.parent_span_id is null then 0 else 1 end, sp.start_time asc nulls last, sp.span_id asc" +
			")",
		"overview_traces as (" +
			"select tb.trace_id, " +
			"coalesce(tr.root_start_time, tb.min_start_time) as ts, " +
			"tr.service_identity, " +
			"coalesce(tb.has_error, false) as has_error, " +
			"case when tb.min_start_time is not null and tb.max_end_time is not null and tb.max_end_time >= tb.min_start_time " +
			"then tb.max_end_time::hugeint - tb.min_start_time::hugeint end as duration_ns " +
			"from overview_trace_bounds tb " +
			"join overview_trace_roots tr on tr.trace_id = tb.trace_id" +
			")",
		"overview_timestamps as (select ts from overview_traces where ts is not null)",
		b.OverviewWindowCTEs("overview_timestamps", query.StartTime, query.EndTime, query.TargetBuckets),
		"overview_trace_buckets as (" +
			"select " + BucketStartExpr("ot.ts", "ow.width_ns") + " as bucket_start, " +
			"ot.service_identity, " +
			"sv.name as service_name, " +
			"sv.namespace as service_namespace, " +
			"count(*)::bigint as trace_count, " +
			"count(*) filter (where ot.has_error)::bigint as error_count, " +
			"round(median(ot.duration_ns))::hugeint as median_duration_ns, " +
			"max(ot.duration_ns)::hugeint as max_duration_ns " +
			"from overview_traces ot " +
			"join search_services sv on sv.ref = ot.service_identity " +
			"cross join overview_width ow " +
			"where ow.width_ns is not null and ot.ts is not null and ot.ts >= ow.start_ns and ot.ts <= ow.end_ns " +
			"group by 1, 2, 3, 4" +
			")",
		"overview_y_bounds as (" +
			"select " +
			"case when count(median_duration_ns) > 0 then 0::hugeint end as y_min_ns, " +
			"max(median_duration_ns) as y_max_ns " +
			"from overview_trace_buckets" +
			")",
	}

	return strings.Join(ctes, ", ") + " " +
		"select json_object(" +
		"'startTime', case when ow.width_ns is not null then ow.start_ns::varchar end, " +
		"'endTime', case when ow.width_ns is not null then ow.end_ns::varchar end, " +
		"'bucketWidthNs', ow.width_ns::varchar, " +
		"'yMinNs', yb.y_min_ns::varchar, " +
		"'yMaxNs', yb.y_max_ns::varchar, " +
		"'buckets', coalesce((select list(json_object(" +
		"'bucketStart', b.bucket_start::varchar, " +
		"'serviceIdentity', b.service_identity, " +
		"'serviceName', b.service_name, " +
		"'serviceNamespace', b.service_namespace, " +
		"'traceCount', b.trace_count, " +
		"'errorCount', b.error_count, " +
		"'medianDurationNs', b.median_duration_ns::varchar, " +
		"'maxDurationNs', b.max_duration_ns::varchar" +
		") order by b.bucket_start, b.service_namespace, b.service_name, b.service_identity) from overview_trace_buckets b), [])" +
		")::varchar from overview_width ow cross join overview_y_bounds yb"
}

// LogsOverview builds a DuckDB query returning a JSON object with effective
// time window metadata and per-(bucket, serviceIdentity, severityCategory) log
// counts.
func (b *Builder) LogsOverview(query LogsOverviewQuery) string {
	logsTable := source(query.LogsSource, "logs")
	baseQuery := Query{StartTime: query.StartTime, EndTime: query.EndTime}
	logTime := b.logTimeCondition("lg", baseQuery)

	ctes := []string{
		"overview_logs as (" +
			"select coalesce(nullif(lg.timestamp, 0), lg.observed_timestamp) as ts, " +
			"sv.ref as service_identity, " +
			"case " +
			"when lg.severity_number >= 21 then 'FATAL' " +
			"when lg.severity_number between 17 and 20 then 'ERROR' " +
			"when lg.severity_number between 13 and 16 then 'WARN' " +
			"when lg.severity_number between 9 and 12 then 'INFO' " +
			"when lg.severity_number between 5 and 8 then 'DEBUG' " +
			"else 'TRACE' " +
			"end as severity_category " +
			"from " + logsTable + " lg " +
			"join search_service_resources sr on sr.resource_id = lg.resource.id " +
			"join search_services sv on sv.ref = sr.service_ref " +
			"where " + logTime +
			")",
		"overview_timestamps as (select ts from overview_logs)",
		b.OverviewWindowCTEs("overview_timestamps", query.StartTime, query.EndTime, query.TargetBuckets),
		"overview_log_buckets as (" +
			"select " + BucketStartExpr("ol.ts", "ow.width_ns") + " as bucket_start, " +
			"ol.service_identity, " +
			"ol.severity_category, " +
			"count(*)::bigint as log_count, " +
			"count(*) filter (where ol.severity_category in ('ERROR', 'FATAL'))::bigint as error_count " +
			"from overview_logs ol " +
			"cross join overview_width ow " +
			"where ow.width_ns is not null and ol.ts >= ow.start_ns and ol.ts <= ow.end_ns " +
			"group by 1, 2, 3" +
			")",
		"overview_buckets as (" +
			"select lb.bucket_start, lb.service_identity, sv.name as service_name, sv.namespace as service_namespace, " +
			"lb.severity_category, lb.log_count, lb.error_count " +
			"from overview_log_buckets lb " +
			"join search_services sv on sv.ref = lb.service_identity" +
			")",
	}

	return strings.Join(ctes, ", ") + " " +
		"select json_object(" +
		"'startTime', case when ow.width_ns is not null then ow.start_ns::varchar end, " +
		"'endTime', case when ow.width_ns is not null then ow.end_ns::varchar end, " +
		"'bucketWidthNs', ow.width_ns::varchar, " +
		"'buckets', coalesce((select list(json_object(" +
		"'bucketStart', b.bucket_start::varchar, " +
		"'serviceIdentity', b.service_identity, " +
		"'serviceName', b.service_name, " +
		"'serviceNamespace', b.service_namespace, " +
		"'severityCategory', b.severity_category, " +
		"'logCount', b.log_count, " +
		"'errorCount', b.error_count" +
		") order by b.bucket_start, b.service_namespace, b.service_name, b.service_identity, b.severity_category) from overview_buckets b), [])" +
		")::varchar from overview_width ow"
}

// MetricsOverview builds a DuckDB query returning a JSON object with effective
// time window metadata and per-(bucket, serviceIdentity) metric and datapoint counts.
func (b *Builder) MetricsOverview(query MetricsOverviewQuery) string {
	metricsTable := source(query.MetricPoints, "metric_points")
	baseQuery := Query{StartTime: query.StartTime, EndTime: query.EndTime}
	metricWhere := b.timeWindowCondition("mp.timestamp", baseQuery)

	ctes := []string{
		"overview_metrics as (" +
			"select mp.timestamp as ts, mp.metric_id, sv.ref as service_identity " +
			"from " + metricsTable + " mp " +
			"join search_service_resources sr on sr.resource_id = mp.resource_id " +
			"join search_services sv on sv.ref = sr.service_ref " +
			"where " + metricWhere +
			")",
		"overview_timestamps as (select ts from overview_metrics)",
		b.OverviewWindowCTEs("overview_timestamps", query.StartTime, query.EndTime, query.TargetBuckets),
		"overview_metric_buckets as (" +
			"select " + BucketStartExpr("om.ts", "ow.width_ns") + " as bucket_start, " +
			"om.service_identity, " +
			"count(distinct om.metric_id)::bigint as metric_count, " +
			"count(*)::bigint as datapoint_count " +
			"from overview_metrics om " +
			"cross join overview_width ow " +
			"where ow.width_ns is not null and om.ts >= ow.start_ns and om.ts <= ow.end_ns " +
			"group by 1, 2" +
			")",
	}

	return strings.Join(ctes, ", ") + " " +
		"select json_object(" +
		"'startTime', case when ow.width_ns is not null then ow.start_ns::varchar end, " +
		"'endTime', case when ow.width_ns is not null then ow.end_ns::varchar end, " +
		"'bucketWidthNs', ow.width_ns::varchar, " +
		"'buckets', coalesce((select list(json_object(" +
		"'bucketStart', b.bucket_start::varchar, " +
		"'serviceIdentity', b.service_identity, " +
		"'serviceName', sv.name, " +
		"'serviceNamespace', sv.namespace, " +
		"'metricCount', b.metric_count, " +
		"'datapointCount', b.datapoint_count" +
		") order by b.bucket_start, sv.namespace, sv.name, b.service_identity) " +
		"from overview_metric_buckets b " +
		"join search_services sv on sv.ref = b.service_identity), [])" +
		")::varchar from overview_width ow"
}
