---
name: otel-desktop-viewer
description: Inspect stored OpenTelemetry traces, logs, and Metrics with the OTel Desktop Viewer CLI. Query records with SQL or transfer OTLP JSON.
---

# Inspect telemetry using OTel Desktop Viewer

Run `otel-desktop-viewer --help` for commands and `otel-desktop-viewer <command> --help` for flags and examples. Use exact names and refs returned by command output.

## Start here

1. Run `otel-desktop-viewer stats` for stored counts, latest timestamps, and rejections.
2. Run `otel-desktop-viewer services` for exact service names and `serviceIdentity` values.

| Looking for | List | Inspect |
| --- | --- | --- |
| Rates, totals, averages, quantiles | `metrics` | `metric <name> --view` (aggregates across services automatically, supports `--where`, `--by`, `--step`, `--anchor`, `--since`) |
| Slow or failing requests, trace IDs | `traces` | `trace <traceId>` (includes `selfDurationNs`), `span <spanId>` |
| Log messages, severities, counts | `logs` (add `--count`, `--by`, `--step` to group) | `log <logRef>` |
| Custom joins or cross-signal math | `query` | `query 'describe <table>'` |

## Core rules

- **Time windows:** `traces`, `logs`, `metrics`, and `metric` accept `--anchor latest`, `--since`, `--all-time`, or `--start` and `--end` (defaulting to the last hour from now on search commands). `query` does not accept time flags, so apply timestamp bounds in SQL.
- **Multi-bucket views:** Pass `--step <duration>` (for example `--step 5m`) with a bounded window on `metric` or `logs` to bucket over time. Multi-bucket `metric` views include a `PEAKS` summary automatically.
- **Truncation:** When output hits a `--limit` cutoff, narrow with filters or raise `--limit` to see the rest.
- **Attributes:** Use `attributes keys` and `attributes values <key>` to discover exact keys, received kinds, and value counts.

## Read-only SQL

`query` runs one read-only DuckDB statement per call and formats `trace_id` columns as 32-char hex automatically (use `span_id_wire(span_id)` for hex span IDs).

| Table | Timestamp | Joins and gotchas |
| --- | --- | --- |
| `spans` | `start_time`, `end_time` | Duration is `end_time - start_time` (ns). `status_code` is `0` Unset, `1` Ok, `2` Error. |
| `logs` | `timestamp` | Correlate via `trace_id` and `span_id`. `body` is `VARIANT`. |
| `metrics` | none | Descriptor view (`id`, `name`, `metric_type`, `service_name`). |
| `metric_series` | none | Join `metric_id = metrics.id`. No `service_name` column. |
| `metric_datapoints` | `timestamp` | Join `series_id = metric_series.id` and `metric_id = metrics.id`. Scalar value is `coalesce(double_value, int_value::double)`, histograms use `count` and `sum`. |

| Helper | Use when |
| --- | --- |
| `epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint` | Writing any timestamp bound in SQL |
| `to_timestamp(ts / 1e9)` | Formatting a nanosecond `ubigint` timestamp as readable UTC |
| `otel_value_text(attributes['key'])` | Read text from `attributes`, `resource.attributes`, `scope.attributes`, or `logs.body` |
| `otel_value_json(col)` | Inspecting exact nested OTel types (`array`, `map`, `bytes`) |
| `otel_value_kind(col)` | Checking the received OTel kind (`string`, `int64`, `double`, `bool`) |
| `try_cast(otel_value_text(col) as double)` | Converting attributes to numbers safely without failing on non-numeric values |

For cumulative counters (`aggregation_temporality = 2`), compute increases per series with `lag()` (treating drops where the value decreases as counter resets) rather than summing raw datapoint values.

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

## Viewer lifecycle, transfer, and settings

- Reuse the user's running viewer and leave it up. Start one only if asked, then stop it and wait for exit.
- Export OTLP JSON with `export <trace|log|metric> <id>` or import with `import <file>` (`import` is async, and retries can duplicate records).
- Manage settings and redaction with `settings`, or read schemas at `/openrpc/index.json`, `/openrpc.json`, and `/openapi.json`.
