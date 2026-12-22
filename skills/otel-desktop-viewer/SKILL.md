---
name: otel-desktop-viewer
description: Inspect stored OpenTelemetry traces, logs, metrics, and evaluation runs with the OTel Desktop Viewer CLI, read-only SQL, and OTLP JSON.
---

# Inspect telemetry using OTel Desktop Viewer

Run `--help` or `<cmd> --help` for flags. Use exact names and refs returned by commands.

## Start here

1. `otel-desktop-viewer stats` for counts, latest timestamps, and rejections.
2. `otel-desktop-viewer services --all-time` for service names and `serviceIdentity`.

| Looking for | List or filter | Inspect |
| --- | --- | --- |
| Rates, quantiles | `metrics` (`--name`, `--where`) | `metric <name>` (`--where`, `--by`, `--step`, `--anchor`, `--since`, `--metadata`) |
| Slow/failing traces | `traces` (`--name`, `--status`, `--min-duration`, `--where`) | `trace <traceId>` (`selfDurationNs`), `span <spanId>` |
| Logs, counts | `logs` (`--severity`, `--body`, `--trace-id`, `--span-id`, `--where`, `--count`, `--by`, `--step`) | `log <logRef>` |
| Evaluation runs | `evals` (`--dataset`, `--query`, `--sort`) | `eval <run-id>`, `evals overview`, `evals errors` |
| Cross-signal SQL | `query` | `query 'describe <table>'` |

## Core rules

- **Metrics vs spans:** Use metric counters and histograms (not span counts) for rates, HTTP error shares, and bucketed latency quantiles.
- **Attributes (`--where`):** Repeatable `key=value` on `traces`, `logs`, `metrics`, and `metric` (prefixes `span.`/`log.`/`datapoint.`/`resource.`/`scope.`, unprefixed checks primary or `resource`).
- **Time windows:** Search/discovery default to 1h from `now` (`logs --trace-id/--span-id` default to all time). Use `--anchor latest --since 5m` for current rates, `--anchor latest-1h --since 5m` or `--end <time> --since 5m` for shifted windows (plus `--start` + `--since`, `--all-time`, single-sided `--start` or `--end` (both inclusive)). `metric` counts counter increases in `[start, end]`. `query` bounds time in SQL.
- **Buckets and limits:** `--step <dur>` buckets `metric` or `logs` (multi-bucket `metric` adds `PEAKS`). On `--limit` cutoffs, narrow filters or raise `--limit`. Use `attributes keys` and `attributes values <key>` for keys, kinds, and counts.

## Read-only SQL

`query` runs one read-only DuckDB query and emits 32-hex `trace_id` (`span_id_wire(span_id)` for span IDs).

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

### Record lookup by attribute value

```sh
otel-desktop-viewer query "
select trace_id_wire(s.trace_id) as trace_id,
       span_id_wire(s.span_id) as span_id, s.service_name, s.name
from spans s
where s.service_name = 'api'
  and s.start_time >= epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint
  and s.start_time <= epoch_ns(timestamptz '2026-10-02T09:00:00Z')::ubigint
  and otel_value_text(s.attributes['http.request.method']) = 'POST'
order by s.start_time desc, s.trace_id, s.span_id"
```

## Evaluation runs

`evals` returns imported runs across all stored time by default (not in-flight, filter with `--dataset`, `--query`, `--sort`, or time flags). On `evals overview`, `--query` narrows runs only and `--min-runs` drops rarer cases from hardest-cases:

```sh
otel-desktop-viewer evals
otel-desktop-viewer evals overview --dataset <dataset> --min-runs 2
otel-desktop-viewer evals errors <run-id>
otel-desktop-viewer evals tag add <tag> --dataset <dataset> --case <case-key>
otel-desktop-viewer evals note "Triage note" --run <run-id>
otel-desktop-viewer eval <run-id-1> <run-id-2> --case <case-id>
otel-desktop-viewer eval --step <step-id>
```

For custom subsets, exclusions, or rollups, use `eval <run-id> --json` or `query` over `eval_experiments`, `eval_cases`, `eval_results`, `eval_grades`, `eval_steps`, `eval_tags`, `eval_notes` (`query 'describe <table>'`).

`import <path>` accepts bare-row or envelope JSON/JSONL, Parquet, Promptfoo SQLite/JSON/JSONL, Inspect `.eval`/SQLite/JSON, and Harbor directories or trial/trajectory JSON.

## Lifecycle, transfer, and settings

- Reuse the running viewer and leave it up. Start only if asked, then stop and wait for exit.
- `export <trace|log|metric> <id>`, `import <path>` (async, retries can duplicate), `settings`, `mcp` (auto-starts a local viewer over stdio), schemas at `/openrpc/index.json`, `/openrpc.json`, `/openapi.json`.
