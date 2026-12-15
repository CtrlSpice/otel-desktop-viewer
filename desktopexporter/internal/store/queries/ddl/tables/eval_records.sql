create sequence if not exists eval_record_order;
-- Each received batch belongs to one Experiment (id) and appends nested Cases,
-- Results, Grades, and Steps. SQL views expose the latest revision per identity.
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
    )[] not null default []
);

create table if not exists eval_step_rows (
    id uuid not null,
    experiment_id uuid not null,
    result_id uuid not null,
    case_id uuid not null,
    source_step_id varchar,
    parent_step_id varchar,
    turn_step_id varchar,
    ordinal ubigint,
    step_order uinteger not null,
    kind varchar,
    name varchar,
    status varchar,
    error_message varchar,
    observed_timestamp ubigint,
    start_time ubigint,
    end_time ubigint,
    duration ubigint,
    input_tokens ubigint,
    output_tokens ubigint,
    cache_tokens ubigint,
    reasoning_tokens ubigint,
    total_tokens ubigint,
    cost double,
    cost_currency varchar,
    trace_id uuid,
    span_id ubigint
);

create table if not exists eval_step_payloads (
    experiment_id uuid not null,
    step_id uuid not null,
    input variant,
    output variant,
    extras variant
);

create or replace view eval_experiments as
select * exclude(record_id, received_order, cases, results, grades)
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
select s.experiment_id,
       s.result_id,
       s.case_id,
       s.id,
       s.source_step_id,
       s.parent_step_id,
       s.turn_step_id,
       s.ordinal,
       s.step_order,
       s.kind,
       s.name,
       s.status,
       s.error_message,
       p.input,
       p.output,
       s.observed_timestamp,
       s.start_time,
       s.end_time,
       s.duration,
       s.input_tokens,
       s.output_tokens,
       s.cache_tokens,
       s.reasoning_tokens,
       s.total_tokens,
       s.cost,
       s.cost_currency,
       s.trace_id,
       s.span_id,
       p.extras
from eval_step_rows s
left join eval_step_payloads p
  on p.experiment_id = s.experiment_id and p.step_id = s.id;
