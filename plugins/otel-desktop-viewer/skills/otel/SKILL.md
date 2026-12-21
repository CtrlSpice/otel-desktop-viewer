---
name: otel
description: Inspect stored OpenTelemetry traces, logs, metrics, and evaluation runs with OTel Desktop Viewer MCP tools and render deterministic inline visuals via draw_telemetry.
---

# Inspect and draw telemetry with OTel Desktop Viewer

## Workflow

1. Start with `discover_telemetry` for broad investigations (1h window anchored at latest stored telemetry, narrow with `serviceName`, `signals`, `startTime`, `endTime`, `limit`, or `errorsOnly`). Skip it when you already have an exact ID or query.
2. Use `query_telemetry` when you need custom joins, filters, or aggregations (one read-only `SELECT`, `WITH...SELECT`, `SHOW`, or `DESCRIBE` per call). Prefer metric counters and histograms over span counts for rates and quantiles.
3. When `draw_telemetry` is available (UI hosts), keep prose, log excerpts, and Markdown tables in chat and read `otel://ir-guide` (or `references/ir-guide.md`) before your first draw call:
   - `overview_bubble` for a signal timeline overview
   - `service_map` for parent-child service dependencies
   - `trace_waterfall` for one trace and its correlated logs
   - `metric_chart` for scalar series or histogram heatmaps
   - `eval_pareto`, `eval_run_tree`, and `eval_step_chart` for evaluation comparisons
   If `draw_telemetry` is not listed (headless host), answer with prose and Markdown tables only.

## Deep references

- Read `otel://guide` (or `references/sql-guide.md`) before writing metric aggregations, `logs` filters, or `eval_*` joins.
- Read `otel://ir-guide` (or `references/ir-guide.md`) for `draw_telemetry` JSON specs, optional filters, and overlays.
