create sequence if not exists metric_record_order;
-- Each received Metric owns its descriptor and context. The metrics view
-- exposes the latest descriptor for each logical identity. Resource and Scope
-- payloads are owned by the Metric. Description and metadata are received
-- Metric fields but do not participate in identity. service_name is a derived
-- search/display projection of Resource attributes. metric_type preserves which
-- descriptor fields are present, and zero and false fill fields that do not apply
-- to that Metric type.
create table if not exists metric_records (
	id uuid not null,
	resource_id uuid not null,
	resource_payload_id uuid not null,
	scope_id uuid not null,
	name varchar not null,
	description varchar not null default '',
	unit varchar not null default '',
	metadata variant not null default '{}'::json::variant,
	metric_type varchar not null,
	-- Received OTLP enum number for Sum/Histogram/ExponentialHistogram.
	-- Gauge uses zero, and metric_type makes that non-applicable value explicit.
	aggregation_temporality integer not null default 0,
	is_monotonic boolean not null default false,
	service_name varchar not null default '',
	resource otel_resource not null,
	scope otel_scope not null,
	record_id uuid primary key,
	received_order bigint default nextval('metric_record_order')
);

create or replace view metrics as
select id, resource_id, resource_payload_id, scope_id, name, description,
       unit, metadata, metric_type, aggregation_temporality, is_monotonic,
       service_name, resource, scope
from metric_records
qualify row_number() over(partition by id order by received_order desc)=1;
