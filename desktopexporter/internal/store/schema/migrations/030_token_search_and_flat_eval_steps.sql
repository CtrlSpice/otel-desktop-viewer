-- Split nested eval_records.steps into eval_step_rows and eval_step_payloads,
-- build app-wide scalar token-trigram search tables, and reclaim duplicated
-- non-attribute prose from search_postings, search_paths, and search_values.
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

insert into eval_step_rows (
    id, experiment_id, result_id, case_id, source_step_id, parent_step_id,
    ordinal, step_order, kind, name, status, error_message, observed_timestamp,
    start_time, end_time, duration, input_tokens, output_tokens,
    cache_tokens, reasoning_tokens, total_tokens, cost, cost_currency,
    trace_id, span_id
)
with latest_result_records as (
    select record_id, r.id as result_id
    from (select record_id, received_order, unnest(results) as r from eval_records) raw_results
    qualify row_number() over(partition by r.id order by received_order desc) = 1
)
select
    u.s.id,
    s_rows.experiment_id,
    u.s.result_id,
    u.s.case_id,
    u.s.source_step_id,
    case
        when variant_type(u.s.extras) = 'OBJECT' and variant_type(u.s.extras['parent_step_id']) = 'VARCHAR'
            then try_cast(u.s.extras['parent_step_id'] as varchar)
        else null::varchar
    end,
    u.s.ordinal,
    (u.step_idx - 1)::uinteger,
    u.s.kind,
    u.s.name,
    u.s.status,
    u.s.error_message,
    u.s.observed_timestamp,
    u.s.start_time,
    u.s.end_time,
    u.s.duration,
    u.s.input_tokens,
    u.s.output_tokens,
    case
        when variant_type(u.s.extras) = 'OBJECT' then case
            when contains(variant_type(u.s.extras['cached_tokens']), 'INT') then try_cast(u.s.extras['cached_tokens'] as ubigint)
            when contains(variant_type(u.s.extras['cache_tokens']), 'INT') then try_cast(u.s.extras['cache_tokens'] as ubigint)
            when contains(variant_type(u.s.extras['cache_read_tokens']), 'INT') then try_cast(u.s.extras['cache_read_tokens'] as ubigint)
            else null::ubigint
        end
        else null::ubigint
    end,
    case
        when variant_type(u.s.extras) = 'OBJECT' and contains(variant_type(u.s.extras['reasoning_tokens']), 'INT')
            then try_cast(u.s.extras['reasoning_tokens'] as ubigint)
        else null::ubigint
    end,
    u.s.total_tokens,
    u.s.cost,
    u.s.cost_currency,
    u.s.trace_id,
    u.s.span_id
from (select id as experiment_id, record_id, steps from eval_records) s_rows
cross join unnest(s_rows.steps) with ordinality u(s, step_idx)
join latest_result_records win
  on win.record_id = s_rows.record_id and win.result_id = u.s.result_id;

insert into eval_step_payloads (experiment_id, step_id, input, output, extras)
with latest_result_records as (
    select record_id, r.id as result_id
    from (select record_id, received_order, unnest(results) as r from eval_records) raw_results
    qualify row_number() over(partition by r.id order by received_order desc) = 1
)
select s_rows.experiment_id, u.s.id, u.s.input, u.s.output, u.s.extras
from (select id as experiment_id, record_id, steps from eval_records) s_rows
cross join unnest(s_rows.steps) u(s)
join latest_result_records win
  on win.record_id = s_rows.record_id and win.result_id = u.s.result_id
where u.s.input is not null or u.s.output is not null or u.s.extras is not null;

alter table eval_records drop column steps;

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
    owner_kind utinyint not null,
    owner_id bigint not null,
    token_id bigint not null
);

insert into search_tokens(token_hash, token_len, sig0, sig1, sig2, sig3, token)
with raw_strings as (
    select value as txt from search_values where value is not null and value <> ''
    union
    select key_text as txt from search_paths where is_attribute and key_text is not null and key_text <> ''
),
raw_toks as (
    select unnest(list_concat(
        regexp_extract_all(lower(txt), '[\p{L}\p{N}_.:/?=&%#@+~-]+'),
        regexp_extract_all(lower(txt), '[\p{L}\p{N}]+')
    )) as tok
    from raw_strings
),
capped_toks as (
    select distinct
        case
            when strlen(tok) <= 256 then tok
            when length(tok) = strlen(tok) then left(tok, 256)
            else list_last(list_filter(
                list_transform(range(1, least(length(tok), 256) + 1), lambda k: left(tok, k)),
                lambda sub: strlen(sub) <= 256
            ))
        end as tok
    from raw_toks
    where tok <> ''
),
tok_meta as materialized (
    select
        tok,
        strlen(tok)::uinteger as token_len,
        ('0x' || substr(md5(tok), 1, 16))::ubigint as token_hash,
        hex(encode(tok)) as hx
    from capped_toks
    where tok is not null and tok <> ''
),
tok_bits as (
    select
        tok,
        token_hash,
        token_len,
        case when token_len < 3 then []::integer[] else
            list_concat(
                list_transform(range(1, token_len::bigint - 1), lambda i:
                    ((((('0x' || substr(hx, (i*2 - 1)::int, 2))::integer * 31) + ('0x' || substr(hx, (i*2 + 1)::int, 2))::integer) * 31) + ('0x' || substr(hx, (i*2 + 3)::int, 2))::integer) & 255
                ),
                list_transform(range(1, token_len::bigint - 1), lambda i:
                    ((((('0x' || substr(hx, (i*2 - 1)::int, 2))::integer * 131) + ('0x' || substr(hx, (i*2 + 1)::int, 2))::integer) * 131) + ('0x' || substr(hx, (i*2 + 3)::int, 2))::integer) & 255
                )
            )
        end as bits
    from tok_meta
)
select
    token_hash,
    token_len,
    (list_reduce(list_prepend(0::ubigint, list_transform(list_filter(bits, lambda p: p < 64), lambda p: 1::ubigint << (p & 63))), lambda a, c: a | c))::ubigint,
    (list_reduce(list_prepend(0::ubigint, list_transform(list_filter(bits, lambda p: p >= 64 and p < 128), lambda p: 1::ubigint << (p & 63))), lambda a, c: a | c))::ubigint,
    (list_reduce(list_prepend(0::ubigint, list_transform(list_filter(bits, lambda p: p >= 128 and p < 192), lambda p: 1::ubigint << (p & 63))), lambda a, c: a | c))::ubigint,
    (list_reduce(list_prepend(0::ubigint, list_transform(list_filter(bits, lambda p: p >= 192), lambda p: 1::ubigint << (p & 63))), lambda a, c: a | c))::ubigint,
    tok
from tok_bits;

create or replace temp table _mig30_value_tokens as
with val_raw as (
    select v.id as value_id,
           unnest(list_concat(
               regexp_extract_all(lower(v.value), '[\p{L}\p{N}_.:/?=&%#@+~-]+'),
               regexp_extract_all(lower(v.value), '[\p{L}\p{N}]+')
           )) as raw_tok
    from search_values v
    where v.value is not null and v.value <> ''
),
val_toks as (
    select distinct
        value_id,
        case
            when strlen(raw_tok) <= 256 then raw_tok
            when length(raw_tok) = strlen(raw_tok) then left(raw_tok, 256)
            else list_last(list_filter(
                list_transform(range(1, least(length(raw_tok), 256) + 1), lambda k: left(raw_tok, k)),
                lambda sub: strlen(sub) <= 256
            ))
        end as tok
    from val_raw
    where raw_tok <> ''
)
select vt.value_id, list(t.id) as token_ids
from val_toks vt
join search_tokens t
  on t.token_hash = ('0x' || substr(md5(vt.tok), 1, 16))::ubigint
 and t.token = vt.tok
group by vt.value_id;

create or replace temp table _mig30_path_tokens as
with path_raw as (
    select p.id as path_id,
           unnest(list_concat(
               regexp_extract_all(lower(p.key_text), '[\p{L}\p{N}_.:/?=&%#@+~-]+'),
               regexp_extract_all(lower(p.key_text), '[\p{L}\p{N}]+')
           )) as raw_tok
    from search_paths p
    where p.is_attribute and p.key_text is not null and p.key_text <> ''
),
path_toks as (
    select distinct
        path_id,
        case
            when strlen(raw_tok) <= 256 then raw_tok
            when length(raw_tok) = strlen(raw_tok) then left(raw_tok, 256)
            else list_last(list_filter(
                list_transform(range(1, least(length(raw_tok), 256) + 1), lambda k: left(raw_tok, k)),
                lambda sub: strlen(sub) <= 256
            ))
        end as tok
    from path_raw
    where raw_tok <> ''
)
select pt.path_id, list(t.id) as token_ids
from path_toks pt
join search_tokens t
  on t.token_hash = ('0x' || substr(md5(pt.tok), 1, 16))::ubigint
 and t.token = pt.tok
group by pt.path_id;

-- Backfill search_token_postings signal by signal (0..4) to bound peak memory.
with sig_owners as materialized (
    select id, (case owner when 'resource' then 0::utinyint else 1::utinyint end) as owner_kind
    from search_owners
    where signal = ''
)
insert into search_token_postings(signal, owner_kind, owner_id, token_id)
select distinct 0::utinyint, o.owner_kind, p.owner_id,
       unnest(list_concat(coalesce(vt.token_ids, []::bigint[]), coalesce(pt.token_ids, []::bigint[])))
from sig_owners o
join search_postings p on p.owner_id = o.id
left join _mig30_value_tokens vt on vt.value_id = p.value_id
left join _mig30_path_tokens pt on pt.path_id = p.path_id
where vt.value_id is not null or pt.path_id is not null;

with sig_owners as materialized (
    select id, (case owner when 'span' then 2::utinyint else 3::utinyint end) as owner_kind
    from search_owners
    where signal = 'span'
)
insert into search_token_postings(signal, owner_kind, owner_id, token_id)
select distinct 1::utinyint, o.owner_kind, p.owner_id,
       unnest(list_concat(coalesce(vt.token_ids, []::bigint[]), coalesce(pt.token_ids, []::bigint[])))
from sig_owners o
join search_postings p on p.owner_id = o.id
left join _mig30_value_tokens vt on vt.value_id = p.value_id
left join _mig30_path_tokens pt on pt.path_id = p.path_id
where vt.value_id is not null or pt.path_id is not null;

with sig_owners as materialized (
    select id, 4::utinyint as owner_kind
    from search_owners
    where signal = 'log'
)
insert into search_token_postings(signal, owner_kind, owner_id, token_id)
select distinct 2::utinyint, o.owner_kind, p.owner_id,
       unnest(list_concat(coalesce(vt.token_ids, []::bigint[]), coalesce(pt.token_ids, []::bigint[])))
from sig_owners o
join search_postings p on p.owner_id = o.id
left join _mig30_value_tokens vt on vt.value_id = p.value_id
left join _mig30_path_tokens pt on pt.path_id = p.path_id
where vt.value_id is not null or pt.path_id is not null;

with sig_owners as materialized (
    select id,
           (case owner
               when 'metric' then 5::utinyint
               when 'datapoint' then 6::utinyint
               else 7::utinyint
           end) as owner_kind
    from search_owners
    where signal = 'metric'
)
insert into search_token_postings(signal, owner_kind, owner_id, token_id)
select distinct 3::utinyint, o.owner_kind, p.owner_id,
       unnest(list_concat(coalesce(vt.token_ids, []::bigint[]), coalesce(pt.token_ids, []::bigint[])))
from sig_owners o
join search_postings p on p.owner_id = o.id
left join _mig30_value_tokens vt on vt.value_id = p.value_id
left join _mig30_path_tokens pt on pt.path_id = p.path_id
where vt.value_id is not null or pt.path_id is not null;

with sig_owners as materialized (
    select id, 8::utinyint as owner_kind
    from search_owners
    where signal = 'experiment'
)
insert into search_token_postings(signal, owner_kind, owner_id, token_id)
select distinct 4::utinyint, o.owner_kind, p.owner_id,
       unnest(list_concat(coalesce(vt.token_ids, []::bigint[]), coalesce(pt.token_ids, []::bigint[])))
from sig_owners o
join search_postings p on p.owner_id = o.id
left join _mig30_value_tokens vt on vt.value_id = p.value_id
left join _mig30_path_tokens pt on pt.path_id = p.path_id
where vt.value_id is not null or pt.path_id is not null;

drop table if exists _mig30_path_tokens;
drop table if exists _mig30_value_tokens;

create or replace temp table _mig30_cand_values as
select distinct p.value_id as id
from search_postings p
join search_paths sp on sp.id = p.path_id
where not sp.is_attribute;

delete from search_postings
where path_id in (select id from search_paths where not is_attribute);

delete from search_paths where not is_attribute;

with live as materialized (
    select distinct p.value_id as id
    from search_postings p
    join _mig30_cand_values c on c.id = p.value_id
)
delete from search_values
where id in (select c.id from _mig30_cand_values c where c.id not in (select id from live));

drop table if exists _mig30_cand_values;
