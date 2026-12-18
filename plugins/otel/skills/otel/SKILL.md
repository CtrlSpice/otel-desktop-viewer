---
name: otel
description: Inspect stored OpenTelemetry traces, logs, metrics, and evaluation runs with OTel Desktop Viewer, and render deterministic trace waterfalls and metric charts inline in chat via illustrate_telemetry.
---

# Inspect and illustrate telemetry with OTel Desktop Viewer

Run `--help` or `<cmd> --help` for flags. Use exact names and refs returned by commands.

## Start here

1. `otel-desktop-viewer stats` for counts, latest timestamps, and rejections.
2. `otel-desktop-viewer services --all-time` for service names and `serviceIdentity`.

When the CLI is not available locally, call MCP tools `discover_telemetry` (totals, recent traces, metrics, and eval runs) and `query_telemetry` (one read-only DuckDB query).

| Looking for | List or filter | Inspect |
| --- | --- | --- |
| Rates, quantiles | `metrics` | `metric <name> --view` (`--where`, `--by`, `--step`, `--anchor`, `--since`) |
| Slow/failing traces | `traces` (`--name`, `--where`, `--status-code`, `--min-duration`) | `trace <traceId>` (`selfDurationNs`), `span <spanId>` |
| Logs, counts | `logs` (`--where`, `--count`, `--by`, `--step`) | `log <logRef>` |
| Evaluation runs | `evals` (`--dataset`, `--query`, `--sort`) | `eval <run-id>`, `evals overview`, `evals errors` |
| Cross-signal SQL | `query` | `query 'describe <table>'` |

## Inline visuals (`illustrate_telemetry`)

Keep prose, log excerpts, and Markdown tables in chat. Call `illustrate_telemetry` (`version: 1`, `mode: "stack" | "tabs"`) when a visual shows structure, timing, or distributions better than text, such as trace waterfalls, rate spikes, latency heatmaps, or before/after tabs.

- Pass `kind: "trace_waterfall"` with `ref: {"traceId": "<32-hex>", "includeLogs": true}`. Use `overlay.highlightSpanIds` to spotlight key spans and optional `overlay.fields` (at most 6 keys) to surface specific span or resource attributes when the user clicks a span.
- Pass `kind: "metric_chart"` with `ref: {"metricRef": "<uuid>", "startTime"?: "<ns-or-rfc3339>", "endTime"?: "<ns-or-rfc3339>", "seriesRefs"?: ["<uuid>"]}` (at most 10 series). Use optional `overlay.view` (`"values"`, `"rate"`, `"heatmap"`, or `"histogram"`) to open directly on the relevant chart tab.
- Pass `kind: "eval_pareto"` with optional `ref: {"datasets"?: ["<name>"], "startTime"?: "<ns-or-rfc3339>", "endTime"?: "<ns-or-rfc3339>", "runIds"?: ["<uuid>"], "limit"?: 1..200}` and optional `overlay: {"yMetric"?: "passPowK"|"passAt1"|"passAtK", "xMetric"?: "cost"|"tokens"|"duration", "xScaleMode"?: "linear"|"log", "highlightRunIds"?: ["<uuid>"], "baseRunId"?: "<uuid>"}`.
- Pass `kind: "eval_run_tree"` with `ref: {"baseRunId": "<uuid>", "compareRunIds"?: ["<uuid>"]}` (up to 21 compare runs) and optional `overlay: {"failedOnly"?: bool, "outcomes"?: ["regressed"|"improved"|"all_failed"|"all_passed"], "focusCaseId"?: "<case-id>"}`.
- Pass `kind: "eval_step_chart"` with `ref: {"runIds": ["<uuid>"], "caseId": "<case-id>"}` (1 to 22 runs) and optional `overlay: {"metric"?: "tokens"|"cost", "activeStepIndex"?: 0..N}`.
- Discover `metricRef` with `otel-desktop-viewer metrics --all-time`, eval run UUIDs with `otel-desktop-viewer evals`, or both with MCP tool `discover_telemetry`. Read MCP resource `otel://ir-guide` when you need the full IR schema.

## Core rules

- **Metrics vs spans:** Use metric counters and histograms (not span counts) for rates, HTTP error shares, and bucketed latency quantiles.
- **Attributes (`--where`):** Repeatable `key=value` on `traces`, `logs`, and `metric` (`traces`/`logs` allow `span.`/`log.`/`resource.`/`scope.`, unprefixed checks primary or `resource`).
- **Time windows:** Search/discovery default to 1h from `now`. Use `--anchor latest --since 5m` for current rates, `--anchor latest-1h --since 5m` or `--end <time> --since 5m` for shifted windows (plus `--start` + `--since`, `--all-time`, half-open `--start`/`--end`). `metric --view` counts counter increases in `[start, end]`. `query` bounds time in SQL.
- **Buckets and limits:** `--step <dur>` buckets `metric` or `logs` (multi-bucket `metric` adds `PEAKS`). On `--limit` cutoffs, narrow filters or raise `--limit`. Use `attributes keys` and `attributes values <key>` for keys, kinds, and counts.

## Read-only SQL

`query` runs one read-only DuckDB query and emits 32-hex `trace_id` (`span_id_wire(span_id)` for span IDs).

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

For custom subsets, exclusions, or rollups, use `eval <run-id> --json` or `query` over `eval_experiments`, `eval_cases`, `eval_results`, `eval_grades`, `eval_steps` (`query 'describe <table>'`).

`import <path>` accepts bare-row or envelope JSON/JSONL, Parquet, Promptfoo SQLite/JSON/JSONL, Inspect `.eval`/SQLite/JSON, and Harbor directories or trial/trajectory JSON.

## Lifecycle, transfer, and settings

- Reuse the running viewer and leave it up. Start only if asked, then stop and wait for exit.
- `export <trace|log|metric> <id>`, `import <path>` (async, retries can duplicate), `settings`, schemas at `/openrpc/index.json`, `/openrpc.json`, `/openapi.json`.
