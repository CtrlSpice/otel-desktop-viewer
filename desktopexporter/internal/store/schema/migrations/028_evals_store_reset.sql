-- Retire the ten legacy OTLP-log-backed Evals cache tables and their indexes,
-- clean up legacy experiment catalogue entries, and create the single-table
-- eval_records root store and views while preserving all OTLP telemetry.
drop index if exists idx_eval_experiments_dataset;
drop index if exists idx_eval_experiment_search_experiment;

drop table if exists eval_experiment_search;
drop table if exists eval_experiment_rows;
drop table if exists eval_experiments;
drop table if exists eval_experiment_indexes;
drop table if exists eval_parts;
drop table if exists eval_transfers;
delete from search_owners where signal = 'log' and root_key in (select log_id::varchar from eval_evidence);
delete from logs where id in (select log_id from eval_evidence);
drop table if exists eval_evidence;
drop table if exists eval_records;
drop table if exists eval_datasets;
drop table if exists eval_imports;

delete from search_owners where signal = 'experiment';
delete from search_owners c where signal = '' and not exists(select 1 from search_owners r where c.ref = r.resource_ref or c.ref = r.scope_ref);
delete from search_service_resources r where not exists(select 1 from search_owners o where o.owner = 'resource' and o.record_key = r.resource_id::varchar);
delete from search_services s where not exists(select 1 from search_service_resources r where r.service_ref = s.ref);
delete from search_postings where owner_id not in(select id from search_owners);
delete from search_paths where id not in(select path_id from search_postings);
delete from search_values where id not in(select value_id from search_postings);

create sequence if not exists eval_record_order;

create table if not exists eval_records (
    id uuid not null,
    record_id uuid primary key,
    received_order bigint not null default nextval('eval_record_order'),
    evaluation varchar not null,
    name varchar not null,
    source varchar not null,
    source_eval_id varchar,
    source_path varchar,
    model varchar,
    agent varchar,
    prompt_variant varchar,
    config variant,
    metadata variant,
    observed_timestamp ubigint not null,
    start_time ubigint,
    end_time ubigint,
    duration ubigint,
    input_tokens ubigint,
    output_tokens ubigint,
    total_tokens ubigint,
    cost double,
    cost_currency varchar,
    trace_id uuid,
    span_id ubigint,
    summary_grades struct(
        id uuid,
        source_grade_id varchar,
        name varchar,
        grader varchar,
        passed boolean,
        score double,
        explanation varchar,
        trace_id uuid,
        span_id ubigint,
        observed_timestamp ubigint,
        extras variant
    )[] not null default [],
    cases struct(
        id uuid,
        source_case_id varchar,
        ordinal ubigint,
        name varchar,
        input variant,
        target variant,
        metadata variant
    )[] not null default [],
    results struct(
        id uuid,
        case_id uuid,
        source_result_id varchar,
        repeat_index ubigint,
        ordinal ubigint,
        status varchar,
        error_message varchar,
        output variant,
        observed_timestamp ubigint,
        start_time ubigint,
        end_time ubigint,
        duration ubigint,
        input_tokens ubigint,
        output_tokens ubigint,
        total_tokens ubigint,
        cost double,
        cost_currency varchar,
        trace_id uuid,
        span_id ubigint,
        extras variant
    )[] not null default [],
    grades struct(
        id uuid,
        result_id uuid,
        case_id uuid,
        source_grade_id varchar,
        name varchar,
        grader varchar,
        passed boolean,
        score double,
        explanation varchar,
        trace_id uuid,
        span_id ubigint,
        observed_timestamp ubigint,
        extras variant
    )[] not null default [],
    steps struct(
        id uuid,
        result_id uuid,
        case_id uuid,
        source_step_id varchar,
        ordinal ubigint,
        kind varchar,
        name varchar,
        status varchar,
        error_message varchar,
        input variant,
        output variant,
        observed_timestamp ubigint,
        start_time ubigint,
        end_time ubigint,
        duration ubigint,
        input_tokens ubigint,
        output_tokens ubigint,
        total_tokens ubigint,
        cost double,
        cost_currency varchar,
        trace_id uuid,
        span_id ubigint,
        extras variant
    )[] not null default []
);

create or replace view eval_experiments as
select * exclude(record_id, received_order, cases, results, grades, steps)
from eval_records
qualify row_number() over(partition by id order by received_order desc) = 1;

create or replace view eval_cases as
select experiment_id, c.id, c.source_case_id, c.ordinal, c.name, c.input, c.target, c.metadata
from (
    select id as experiment_id, received_order, unnest(cases) as c
    from eval_records
) raw_cases
qualify row_number() over(partition by experiment_id, c.id order by received_order desc) = 1;

create or replace view eval_results as
select experiment_id, r.id, r.case_id, r.source_result_id, r.repeat_index, r.ordinal,
       r.status, r.error_message, r.output, r.observed_timestamp, r.start_time, r.end_time,
       r.duration, r.input_tokens, r.output_tokens, r.total_tokens, r.cost, r.cost_currency,
       r.trace_id, r.span_id, r.extras
from (
    select id as experiment_id, received_order, unnest(results) as r
    from eval_records
) raw_results
qualify row_number() over(partition by r.id order by received_order desc) = 1;

create or replace view eval_grades as
with latest_experiments as (
    select id as experiment_id, summary_grades
    from eval_records
    qualify row_number() over(partition by id order by received_order desc) = 1
),
latest_result_records as (
    select record_id, r.id as result_id
    from (select record_id, received_order, unnest(results) as r from eval_records) raw_results
    qualify row_number() over(partition by r.id order by received_order desc) = 1
)
select experiment_id,
       'experiment' as target_kind,
       null::uuid as result_id,
       null::uuid as case_id,
       g.id,
       g.source_grade_id,
       g.name,
       g.grader,
       g.passed,
       g.score,
       g.explanation,
       g.trace_id,
       g.span_id,
       g.observed_timestamp,
       g.extras
from (select experiment_id, unnest(summary_grades) as g from latest_experiments) summary
union all
select g_rows.experiment_id,
       'result' as target_kind,
       g_rows.g.result_id,
       g_rows.g.case_id,
       g_rows.g.id,
       g_rows.g.source_grade_id,
       g_rows.g.name,
       g_rows.g.grader,
       g_rows.g.passed,
       g_rows.g.score,
       g_rows.g.explanation,
       g_rows.g.trace_id,
       g_rows.g.span_id,
       g_rows.g.observed_timestamp,
       g_rows.g.extras
from (select id as experiment_id, record_id, unnest(grades) as g from eval_records) g_rows
join latest_result_records win
  on win.record_id = g_rows.record_id and win.result_id = g_rows.g.result_id;

create or replace view eval_steps as
with latest_result_records as (
    select record_id, r.id as result_id
    from (select record_id, received_order, unnest(results) as r from eval_records) raw_results
    qualify row_number() over(partition by r.id order by received_order desc) = 1
)
select s_rows.experiment_id,
       s_rows.s.result_id,
       s_rows.s.case_id,
       s_rows.s.id,
       s_rows.s.source_step_id,
       s_rows.s.ordinal,
       s_rows.s.kind,
       s_rows.s.name,
       s_rows.s.status,
       s_rows.s.error_message,
       s_rows.s.input,
       s_rows.s.output,
       s_rows.s.observed_timestamp,
       s_rows.s.start_time,
       s_rows.s.end_time,
       s_rows.s.duration,
       s_rows.s.input_tokens,
       s_rows.s.output_tokens,
       s_rows.s.total_tokens,
       s_rows.s.cost,
       s_rows.s.cost_currency,
       s_rows.s.trace_id,
       s_rows.s.span_id,
       s_rows.s.extras
from (select id as experiment_id, record_id, unnest(steps) as s from eval_records) s_rows
join latest_result_records win
  on win.record_id = s_rows.record_id and win.result_id = s_rows.s.result_id;
