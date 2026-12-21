# OTel Desktop Viewer MCP SQL Guide

Use `discover_telemetry` first, then run one read-only DuckDB statement per `query_telemetry` call.

## DuckDB tables and helpers

Also available: `events`, `links`, and `exemplars`. Run `describe <table>` for exact columns.

| Table | Timestamp | Joins and gotchas |
| --- | --- | --- |
| `spans` | `start_time`, `end_time` | Duration `end_time - start_time` (ns). `status_code`: `0` Unset, `1` Ok, `2` Error. |
| `logs` | `timestamp` | Join `trace_id`, `span_id`. `body` is `VARIANT`. |
| `metrics` | none | Descriptor (`id`, `name`, `metric_type`, `service_name`). |
| `metric_series` | none | Join `metric_id = metrics.id` (no `service_name`). |
| `metric_datapoints` | `timestamp` | Join `series_id = metric_series.id`, `metric_id = metrics.id`. Scalar: `coalesce(double_value, int_value::double)`. Hist: `count`, `sum`. |

| Helper | Use when |
| --- | --- |
| `epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint` | SQL timestamp bounds |
| `to_timestamp(ts / 1e9)` | Readable UTC from ns `ubigint` |
| `otel_value_text(attributes['key'])` | Read attributes or `logs.body` |
| `otel_value_json(col)` / `otel_value_kind(col)` | Nested OTel types or kind |
| `try_cast(otel_value_text(col) as double)` | Safe numeric cast |

For cumulative counters (`aggregation_temporality = 2`), use `lag()` per series (handling resets) rather than summing raw values. Use `quantile_cont` (not `approx_quantile`) for exact SQL percentiles.

### Span lookup by attribute value

```sql
select trace_id_wire(s.trace_id) as trace_id,
       span_id_wire(s.span_id) as span_id, s.service_name, s.name
from spans s
where s.service_name = 'checkout'
  and s.start_time >= epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint
  and s.start_time <= epoch_ns(timestamptz '2026-10-02T09:00:00Z')::ubigint
  and otel_value_kind(s.attributes['http.request.method']) = 'string'
  and otel_value_text(s.attributes['http.request.method']) = 'POST'
order by s.start_time desc, s.trace_id, s.span_id
```

### Cumulative counter increase with reset handling

```sql
with points as (
  select d.series_id,
         coalesce(d.double_value, d.int_value::double) as val,
         lag(coalesce(d.double_value, d.int_value::double)) over (partition by d.series_id order by d.timestamp) as prev
  from metric_datapoints d
  join metrics m on m.id = d.metric_id
  where m.name = 'http.server.request.duration' and m.aggregation_temporality = 2
)
select sum(case when prev is null then 0 when val >= prev then val - prev else val end) as increase
from points
```

## Evaluation tables

Imported runs span all stored time (not in-flight). Query `eval_experiments`, `eval_cases`, `eval_results`, `eval_grades`, and `eval_steps` (run `describe <table>` for columns).
