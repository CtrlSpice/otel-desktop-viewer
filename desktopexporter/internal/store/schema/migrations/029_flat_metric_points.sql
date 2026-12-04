-- Split nested metric_records.datapoints and exemplars into flat columnar
-- tables metric_points and exemplars while preserving received metric_records.
drop view if exists exemplars;
drop macro if exists metric_points_for;
drop view if exists metric_datapoints;
drop view if exists metric_series;
drop view if exists metrics;

create table if not exists metric_points (
	id uuid not null,
	record_id uuid not null,
	point_ordinal uinteger not null,
	metric_id uuid not null,
	resource_id uuid not null,
	series_id uuid not null,
	timestamp ubigint,
	start_time ubigint,
	flags uinteger,
	double_value double,
	int_value bigint,
	value_type varchar,
	count ubigint,
	sum double,
	min double,
	max double,
	bucket_counts ubigint[],
	explicit_bounds double[],
	scale integer,
	zero_count ubigint,
	zero_threshold double,
	positive_bucket_offset integer,
	positive_bucket_counts ubigint[],
	negative_bucket_offset integer,
	negative_bucket_counts ubigint[],
	attributes variant,
	attribute_key varchar,
	exemplar_count uinteger not null default 0
);

create table if not exists exemplars (
	id uuid not null,
	metric_datapoint_id uuid not null,
	metric_id uuid not null,
	exemplar_ordinal uinteger not null,
	timestamp ubigint,
	double_value double,
	int_value bigint,
	trace_id uuid,
	span_id ubigint,
	attributes variant
);

insert into metric_points (
	id, record_id, point_ordinal, metric_id, resource_id, series_id,
	timestamp, start_time, flags, double_value, int_value, value_type,
	count, sum, min, max, bucket_counts, explicit_bounds,
	scale, zero_count, zero_threshold,
	positive_bucket_offset, positive_bucket_counts,
	negative_bucket_offset, negative_bucket_counts,
	attributes, attribute_key, exemplar_count
)
select
	u.d.id,
	r.record_id,
	(u.i - 1)::uinteger,
	r.id,
	r.resource_id,
	md5(r.id::varchar || ':' || u.d.attribute_key)::uuid,
	u.d.timestamp,
	u.d.start_time,
	u.d.flags,
	u.d.double_value,
	u.d.int_value,
	u.d.value_type,
	u.d.count,
	u.d.sum,
	u.d.min,
	u.d.max,
	u.d.bucket_counts,
	u.d.explicit_bounds,
	u.d.scale,
	u.d.zero_count,
	u.d.zero_threshold,
	u.d.positive_bucket_offset,
	u.d.positive_bucket_counts,
	u.d.negative_bucket_offset,
	u.d.negative_bucket_counts,
	u.d.attributes,
	u.d.attribute_key,
	coalesce(len(u.d.exemplars), 0)::uinteger
from metric_records r, unnest(r.datapoints) with ordinality u(d, i);

insert into exemplars (
	id, metric_datapoint_id, metric_id, exemplar_ordinal,
	timestamp, double_value, int_value, trace_id, span_id, attributes
)
select
	eu.e.id,
	p.point_id,
	p.metric_id,
	(eu.j - 1)::uinteger,
	eu.e.timestamp,
	eu.e.double_value,
	eu.e.int_value,
	eu.e.trace_id,
	eu.e.span_id,
	eu.e.attributes
from (
	select r.id as metric_id, u.d.id as point_id, u.d.exemplars as exs
	from metric_records r, unnest(r.datapoints) u(d)
	where len(u.d.exemplars) > 0
) p, unnest(p.exs) with ordinality eu(e, j);

alter table metric_records drop column datapoints;
alter table metric_records drop column point_time_min;
alter table metric_records drop column point_time_max;

create or replace view metrics as
select id, resource_id, resource_payload_id, scope_id, name, description,
       unit, metadata, metric_type, aggregation_temporality, is_monotonic,
       service_name, resource, scope
from metric_records
qualify row_number() over(partition by id order by received_order desc)=1;

create or replace view metric_datapoints as
select d.id, d.metric_id, d.series_id,
       d.timestamp, d.start_time, d.flags, d.double_value, d.int_value, d.value_type,
       d.count, d.sum, d.min, d.max, d.bucket_counts, d.explicit_bounds,
       d.scale, d.zero_count, d.zero_threshold, d.positive_bucket_offset, d.positive_bucket_counts,
       d.negative_bucket_offset, d.negative_bucket_counts, d.attributes, r.resource, r.scope
from metric_points d
join metric_records r on r.record_id = d.record_id;

create or replace view metric_series as
select d.series_id as id, d.metric_id, d.attribute_key,
       first(d.attributes order by r.received_order, d.id) as attributes
from metric_points d
join metric_records r on r.record_id = d.record_id
group by d.series_id, d.metric_id, d.attribute_key;
