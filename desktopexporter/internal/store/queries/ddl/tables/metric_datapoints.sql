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

create or replace view metric_datapoints as
select d.id, d.metric_id, d.series_id,
       d.timestamp, d.start_time, d.flags, d.double_value, d.int_value, d.value_type,
       d.count, d.sum, d.min, d.max, d.bucket_counts, d.explicit_bounds,
       d.scale, d.zero_count, d.zero_threshold, d.positive_bucket_offset, d.positive_bucket_counts,
       d.negative_bucket_offset, d.negative_bucket_counts, d.attributes, r.resource, r.scope
from metric_points d
join metric_records r on r.record_id = d.record_id;

create or replace macro metric_points_for(metric_id_, time_start_, time_end_) as table
select d.id, d.metric_id, d.series_id,
       d.timestamp, d.start_time, d.flags, d.double_value, d.int_value, d.value_type,
       d.count, d.sum, d.min, d.max, d.bucket_counts, d.explicit_bounds,
       d.scale, d.zero_count, d.zero_threshold, d.positive_bucket_offset, d.positive_bucket_counts,
       d.negative_bucket_offset, d.negative_bucket_counts, d.attributes, d.exemplar_count
from metric_points d
where d.metric_id = metric_id_
  and (time_start_ is null or d.timestamp >= time_start_)
  and (time_end_ is null or d.timestamp <= time_end_);
