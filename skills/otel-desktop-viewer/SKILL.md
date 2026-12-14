---
name: otel-desktop-viewer
description: Inspect stored OpenTelemetry traces, logs, and Metrics with the OTel Desktop Viewer CLI. Query records with SQL or transfer OTLP JSON.
---

# Inspect telemetry using OTel Desktop Viewer

Run `--help` or `<cmd> --help` for flags. Use exact names and refs returned by commands.

## Start here

1. `otel-desktop-viewer stats` for counts, latest timestamps, and rejections.
2. `otel-desktop-viewer services --all-time` for service names and `serviceIdentity`.

| Looking for | List | Inspect |
| --- | --- | --- |
| Rates, totals, averages, quantiles | `metrics` | `metric <name> --view` (cross-service, `--where`, `--by`, `--step`, `--anchor`, `--since`) |
| Slow/failing requests, trace IDs | `traces` | `trace <traceId>` (with `selfDurationNs`), `span <spanId>` |
| Log messages, severities, counts | `logs` (`--count`, `--by`, `--step`) | `log <logRef>` |
| Custom joins or cross-signal math | `query` | `query 'describe <table>'` |

## Core rules

- **Metrics vs spans:** Use metric counters and histograms (not span counts) for request rates, HTTP error shares, and bucketed latency quantiles.
- **Time windows:** `traces`, `logs`, `metrics`, `services`, `attributes` default to 1h from now. Use `--anchor latest`, `--since`, `--all-time`, or `--start`/`--end`. `metric --view` computes counter increases from datapoints within `[start, end]`. `query` takes no time flags (bound timestamps in SQL).
- **Buckets and limits:** `--step <duration>` (e.g. `--step 5m`) buckets `metric` or `logs` over a bounded window (multi-bucket `metric` includes `PEAKS`). On `--limit` cutoffs, narrow filters or raise `--limit`. Use `attributes keys` and `attributes values <key>` for keys, kinds, and counts.

## Read-only SQL

`query` runs one read-only DuckDB statement and emits 32-hex `trace_id` (`span_id_wire(span_id)` for span IDs).

| Table | Timestamp | Joins and gotchas |
| --- | --- | --- |
| `spans` | `start_time`, `end_time` | Duration `end_time - start_time` (ns). `status_code`: `0` Unset, `1` Ok, `2` Error. |
| `logs` | `timestamp` | Join `trace_id`, `span_id`. `body` is `VARIANT`. |
| `metrics` | none | Descriptor (`id`, `name`, `metric_type`, `service_name`). |
| `metric_series` | none | Join `metric_id = metrics.id` (no `service_name`). |
| `metric_datapoints` | `timestamp` | Join `series_id = metric_series.id`, `metric_id = metrics.id`. Scalar: `coalesce(double_value, int_value::double)`. Histograms: `count`, `sum`. |

| Helper | Use when |
| --- | --- |
| `epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint` | SQL timestamp bounds |
| `to_timestamp(ts / 1e9)` | Readable UTC from ns `ubigint` |
| `otel_value_text(attributes['key'])` | Read `attributes`, `resource.attributes`, `scope.attributes`, or `logs.body` |
| `otel_value_json(col)` / `otel_value_kind(col)` | Nested OTel types (`array`, `map`, `bytes`) or kind |
| `try_cast(otel_value_text(col) as double)` | Safe numeric cast (null on non-numeric) |

For cumulative counters (`aggregation_temporality = 2`), use `lag()` per series (handling resets) instead of summing raw values. Use `quantile_cont` (not `approx_quantile`) for exact SQL percentiles.

### Record lookup by attribute value

```sh
otel-desktop-viewer query "
select trace_id_wire(s.trace_id) as trace_id,
       span_id_wire(s.span_id) as span_id, s.service_name, s.name
from spans s
where s.service_name = 'checkout'
  and s.start_time >= epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint
  and s.start_time <= epoch_ns(timestamptz '2026-10-02T09:00:00Z')::ubigint
  and otel_value_kind(s.attributes['http.request.method']) = 'string'
  and otel_value_text(s.attributes['http.request.method']) = 'POST'
order by s.start_time desc, s.trace_id, s.span_id"
```

## Lifecycle, transfer, and settings

- Reuse the running viewer and leave it up. Start only if asked, then stop and wait for exit.
- `export <trace|log|metric> <id>`, `import <file>` (async, retries can duplicate), `settings`, schemas at `/openrpc/index.json`, `/openrpc.json`, `/openapi.json`.
