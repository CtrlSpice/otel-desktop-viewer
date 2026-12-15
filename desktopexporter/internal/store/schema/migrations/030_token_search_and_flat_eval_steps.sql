-- Split nested eval_records.steps into eval_step_rows and eval_step_payloads,
-- build app-wide scalar token-trigram search tables, and reclaim duplicated
-- non-attribute prose from search_postings, search_paths, and search_values.
-- Heavy row backfill and dictionary reclamation run in bounded batches inside
-- applyMigration030 immediately after this structural DDL.
drop view if exists eval_steps;
drop view if exists eval_grades;
drop view if exists eval_results;
drop view if exists eval_cases;
drop view if exists eval_experiments;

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

create sequence if not exists search_token_ids;

create table if not exists search_tokens (
    id bigint not null default nextval('search_token_ids'),
    token_hash ubigint not null,
    token_len uinteger not null,
    sig0 ubigint not null,
    sig1 ubigint not null,
    sig2 ubigint not null,
    sig3 ubigint not null,
    token varchar not null
);

create table if not exists search_token_postings (
    signal utinyint not null,
    root_id uuid not null,
    token_id bigint not null
);

create table if not exists eval_tags (
    scope_kind varchar not null,
    evaluation varchar not null default '',
    scope_key varchar not null,
    tag varchar not null,
    created_at bigint not null,
    primary key (scope_kind, evaluation, scope_key, tag),
    check (scope_kind in ('experiment', 'case'))
);

create table if not exists eval_notes (
    scope_kind varchar not null,
    evaluation varchar not null default '',
    scope_key varchar not null,
    note varchar not null,
    updated_at bigint not null,
    primary key (scope_kind, evaluation, scope_key),
    check (scope_kind in ('experiment', 'case'))
);
