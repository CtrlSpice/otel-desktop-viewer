---
name: otel
description: Inspect stored OpenTelemetry traces, logs, metrics, and evaluation runs with OTel Desktop Viewer MCP tools and render deterministic inline visuals via draw_telemetry.
---

# Inspect and draw telemetry with OTel Desktop Viewer

## Workflow

1. Start with `discover_telemetry` (`overview`, `services`, `connections`, `attributeKeys`, `attributeValues`). Broad OTLP searches default to 1h anchored at `latest`, evals default to all stored time.
2. Pick the matching structured tool:

| Signal | Search or overview | Inspect |
| --- | --- | --- |
| Traces | `search_traces` | `get_trace` (trace or single span) |
| Logs | `search_logs` (filters or counts) | `get_log` |
| Metrics | `search_metrics` | `get_metric` (summary, metadata, datapoints) |
| Evals | `search_evals` (runs, overview, errors, tags) | `get_eval` (run, compare, case, step) |

3. Use `query_telemetry` as the last mile for custom joins, cross-signal queries, or analysis beyond the structured tools (one read-only `SELECT`, `WITH...SELECT`, `SHOW`, or `DESCRIBE` per call).
4. When `draw_telemetry` is available (UI hosts), keep prose, log excerpts, and Markdown tables in chat and read `otel://ir-guide` (or `references/ir-guide.md`) before your first draw call (kinds: `overview_bubble`, `service_map`, `trace_waterfall`, `metric_chart`, `eval_pareto`, `eval_run_tree`, `eval_step_chart`). If `draw_telemetry` is not listed (headless host), answer with prose and Markdown tables only.

## Deep references

- Read `otel://guide` (or `references/sql-guide.md`) before writing custom SQL over metrics, `logs`, or `eval_*` tables.
- Read `otel://ir-guide` (or `references/ir-guide.md`) for `draw_telemetry` JSON specs, optional filters, and overlays.
