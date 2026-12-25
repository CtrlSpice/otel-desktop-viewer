# OTel Desktop Viewer MCP SQL Guide

Use `discover_telemetry` for orientation, then run one read-only DuckDB statement (`SELECT`, `WITH...SELECT`, `SHOW`, or `DESCRIBE`) per `query_telemetry` call. Cells truncate at 2 KiB (slice long text with `substr(otel_value_text(col), 2049, 2000)`).

## DuckDB tables and helpers

Also available: `events` and `links` (join `trace_id`, `span_id`), and `exemplars` (join `metric_datapoint_id = metric_datapoints.id`). Run `describe <table>` for exact columns.

| Table | Timestamp | Joins and gotchas |
| --- | --- | --- |
| `spans` | `start_time`, `end_time` | Duration `end_time - start_time` (ns). `status_code`: `0` Unset, `1` Ok, `2` Error. `trace_id` auto-renders hex only when aliased `trace_id` (use `trace_id_wire`/`span_id_wire`). |
| `logs` | `coalesce(nullif(timestamp, 0), observed_timestamp)` | `severity_number >= 17` is Error. Filter `trace_id` directly on `logs` to keep spanless logs. `body` is `VARIANT`. |
| `metrics` | none | Descriptor (`id`, `name`, `unit`, `metric_type`, `aggregation_temporality`, `is_monotonic`, `service_name`). |
| `metric_series` | none | Join `metric_id = metrics.id` (no `service_name`). |
| `metric_datapoints` | `timestamp` | Join `series_id = metric_series.id`, `metric_id = metrics.id`. Scalar: `coalesce(double_value, int_value::double)`. Hist: `count`, `sum`, `bucket_counts`, `explicit_bounds`. ExpHist: `scale`, `zero_count`, `positive_bucket_offset`, `positive_bucket_counts`. |

| Helper | Use when |
| --- | --- |
| `epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint` | SQL timestamp bounds |
| `to_timestamp(ts / 1e9)` | Readable UTC from ns `ubigint` |
| `trace_id_wire(trace_id)` / `span_id_wire(span_id)` | Wire hex for `SELECT`, visuals, and 16-hex `WHERE` filters |
| `otel_value_text(attributes['key'])` | Read record attributes, `resource.attributes['key']`, or `logs.body` |
| `json_keys(attributes::json)` | List keys on map/object columns (check `otel_value_kind(col) = 'map'` on mixed `eval_*` values) |
| `otel_value_json(col)` / `otel_value_kind(col)` | Nested OTel types or kind |
| `try_cast(otel_value_text(col) as double)` | Safe numeric cast |
| `histogram_quantile(q, explicit_bounds, bucket_counts)` | Linear quantile on explicit-bound histograms (matches viewer quantiles) |

For monotonic cumulative counters (`metric_type = 'Sum'`, `aggregation_temporality = 2`, `is_monotonic = true`), run `lag()` per `series_id` before filtering the outer window so boundary deltas stay intact, and treat `val < prev` as a reset. Delta counters (`aggregation_temporality = 1`) use `sum(val)`. For histograms, diff cumulative `bucket_counts`/`sum`/`count` per `series_id` with `coalesce(diff_bucket_vectors(curr, prev), curr)` on reset and compute quantiles with `histogram_quantile(q, explicit_bounds, bucket_counts)` (`sum / count` is the mean, `ExponentialHistogram` leaves `bucket_counts` null and uses `positive_bucket_counts`). Use `quantile_cont` (not `approx_quantile`) only on unbucketed scalar rows (`spans`, `eval_results`), never `quantile_cont(sum / count)`.

### Span lookup by attribute value

```sql
select trace_id_wire(s.trace_id) as trace_id,
       span_id_wire(s.span_id) as span_id, s.service_name, s.name
from spans s
where s.service_name = 'api'
  and s.start_time >= epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint
  and s.start_time <= epoch_ns(timestamptz '2026-10-02T09:00:00Z')::ubigint
  and otel_value_text(s.attributes['http.request.method']) = 'POST'
order by s.start_time desc, s.trace_id, s.span_id
```

### Cumulative counter increase (retained data, reset-aware)

Prefer `get_metric` for standard counter rates, increases, and fleet rollups unless writing a custom cross-signal SQL join.

```sql
with points as (
  select d.series_id,
         d.timestamp,
         coalesce(d.double_value, d.int_value::double) as val,
         lag(coalesce(d.double_value, d.int_value::double)) over (partition by d.series_id order by d.timestamp) as prev
  from metric_datapoints d
  join metrics m on m.id = d.metric_id
  where m.name = 'http.server.request.count'
    and m.metric_type = 'Sum'
    and m.aggregation_temporality = 2
    and m.is_monotonic = true
)
select sum(case when prev is null then 0 when val >= prev then val - prev else val end) as increase
from points
-- add outer window filter here so lag() keeps the prior scrape
```

## Evaluation tables

Imported runs span all stored time (not in-flight). Columns `input`, `output`, `target`, `metadata`, `config`, and `extras` are `VARIANT`. Run `describe <table>` for columns.

| Table | Key columns | Joins and gotchas |
| --- | --- | --- |
| `eval_experiments` | `id`, `evaluation`, `name`, `model`, `agent`, `prompt_variant`, `observed_timestamp`, `duration`, `total_tokens`, `cost` | `id::varchar` is the `runId` for visuals. |
| `eval_cases` | `experiment_id`, `id`, `source_case_id`, `ordinal`, `name`, `input`, `target`, `metadata` | `id` repeats across runs. Always join `c.experiment_id = r.experiment_id and c.id = r.case_id`. Match across runs with `coalesce(nullif(trim(c.source_case_id), ''), c.id::varchar)`. |
| `eval_results` | `experiment_id`, `id`, `case_id`, `repeat_index`, `status`, `error_message`, `output`, `duration`, `total_tokens`, `cost` | One row per case repeat per experiment. |
| `eval_grades` | `experiment_id`, `target_kind`, `result_id`, `case_id`, `name`, `grader`, `passed`, `score`, `explanation` | `target_kind = 'experiment'` rows have null `result_id` and `case_id`. Filter `target_kind = 'result'` for per-case pass rates. |
| `eval_steps` | `experiment_id`, `result_id`, `case_id`, `id`, `source_step_id`, `parent_step_id`, `step_order`, `kind`, `name`, `status`, `total_tokens`, `cost` | `parent_step_id` is `varchar` (UUID string or `source_step_id`). Do not blindly cast it to `uuid`. |
| `eval_tags` | `scope_kind`, `evaluation`, `scope_key`, `tag`, `created_at` | `created_at` is `bigint` Unix **ms** (divide by `1e3`). For `'experiment'`: `evaluation = ''` and `scope_key = eval_experiments.id::varchar`. For `'case'`: `evaluation = trim(eval_experiments.evaluation)` and `scope_key = coalesce(nullif(trim(eval_cases.source_case_id), ''), eval_cases.id::varchar)`. |
| `eval_notes` | `scope_kind`, `evaluation`, `scope_key`, `note`, `updated_at` | `updated_at` is `bigint` Unix **ms** (divide by `1e3`). Same `evaluation` and `scope_key` rules as `eval_tags`. |

## ID crosswalk (SQL to `draw_telemetry`)

- `traceId`: `trace_id_wire(spans.trace_id)` (32-hex). `highlightSpanIds` / `focusSpanId`: `span_id_wire(spans.span_id)` (16-hex).
- `metricRef`: `metrics.id::varchar`. `seriesRefs`: `metric_series.id::varchar`.
- `runId` / `baseRunId` / `compareRunIds`: `eval_experiments.id::varchar`. `caseId` / `focusCaseId`: `coalesce(nullif(trim(eval_cases.source_case_id), ''), eval_cases.id::varchar)` (`focusCaseId` ignores `name`).
