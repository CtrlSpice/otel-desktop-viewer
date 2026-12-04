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
