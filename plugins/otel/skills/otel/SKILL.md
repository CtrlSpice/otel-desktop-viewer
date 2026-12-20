---
name: otel
description: Inspect stored OpenTelemetry traces, logs, metrics, and evaluation runs with OTel Desktop Viewer MCP tools and render deterministic inline visuals via illustrate_telemetry.
---

# Inspect and illustrate telemetry with OTel Desktop Viewer

## Start here

1. Call `discover_telemetry` first. It anchors a shared 1h window at the latest stored telemetry and returns totals, earliest to latest bounds, services, recent traces, error logs with trace links, metrics, and eval runs.
2. Pass optional `service`, `signals` (`traces`, `logs`, `metrics`, `evals`), `startTime`, `endTime`, `limit`, or `errorsOnly: true` to narrow scope.

## Read-only SQL (`query_telemetry`)

Run one read-only DuckDB `SELECT`, `SHOW`, or `DESCRIBE` statement per call (default limit 25, max 500, 10s timeout, 64 KiB cap).

- Core tables: `spans`, `logs`, `metrics`, `metric_series`, `metric_datapoints`, `events`, `links`, `exemplars`.
- Eval tables: `eval_experiments`, `eval_cases`, `eval_results`, `eval_grades`, `eval_steps`.
- Wire IDs: `trace_id_wire(trace_id)` and `span_id_wire(span_id)`.
- VARIANT attributes and `logs.body`: `otel_value_text(attributes['key'])`, `json_keys(attributes::json)`, `try_cast(otel_value_text(col) as double)`.
- Timestamps (`ubigint` ns): `epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint` and `to_timestamp(ts / 1e9)`.
- Metrics vs spans: use metric counters (`lag()` for cumulative temporality 2) and histograms for rates and quantiles rather than counting spans.

## Inline visuals (`illustrate_telemetry`)

Keep prose, log excerpts, and Markdown tables in chat. Call `illustrate_telemetry` (`version: 1`, `mode: "stack" | "tabs"`) with exact IDs from `discover_telemetry` or `query_telemetry`:

- `overview_bubble`: `ref: {"signal": "home"|"traces"|"logs"|"metrics", "serviceName"?, "startTime"?, "endTime"?}`
- `service_map`: `ref: {"serviceName"?, "startTime"?, "endTime"?, "maxNodes"?}`, `overlay: {"focusService"?, "orientation"?: "lr"|"tb"}`
- `trace_waterfall`: `ref: {"traceId": "<32-hex>", "includeLogs"?: true}`, `overlay: {"focusSpanId"?, "highlightSpanIds"?, "fields"?}`
- `metric_chart`: `ref: {"metricRef": "<uuid>", "startTime"?, "endTime"?, "seriesRefs"?}`, `overlay: {"view"?: "values"|"rate"|"heatmap"|"histogram"}`
- `eval_pareto`: `ref: {"datasets"?, "startTime"?, "endTime"?, "runIds"?, "limit"?}`, `overlay: {"yMetric"?, "xMetric"?, "xScaleMode"?, "highlightRunIds"?, "baseRunId"?}`
- `eval_run_tree`: `ref: {"baseRunId": "<uuid>", "compareRunIds"?}`, `overlay: {"failedOnly"?, "outcomes"?, "focusCaseId"?}`
- `eval_step_chart`: `ref: {"runIds": ["<uuid>"], "caseId": "<case-id>"}`, `overlay: {"metric"?: "tokens"|"cost", "activeStepIndex"?}`

## Deep references

- Read MCP resource `otel://ir-guide` for full `illustrate_telemetry` JSON examples.
- Read `references/sql-and-evals.md` for join recipes, cumulative counter rules, evaluation tables, and CLI fallback commands.
- Read MCP resource `otel://guide` for the full CLI guide.
