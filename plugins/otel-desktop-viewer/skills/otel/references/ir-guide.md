# OTel Desktop Viewer Draw Spec (v1)

Use `draw_telemetry` to render deterministic visuals backed by DuckDB.
Keep prose, log excerpts, and Markdown tables in chat. Pass stored IDs and filters, never inline datapoints.

## Envelope

```json
{
  "version": 1,
  "title": "Slowest API trace",
  "mode": "stack",
  "blocks": [
    {
      "kind": "trace_waterfall",
      "ref": {
        "traceId": "fedcba9876543210fedcba9876543210",
        "includeLogs": true
      },
      "overlay": {
        "highlightSpanIds": ["0123456789abcdef"]
      }
    }
  ]
}
```

- `mode`: `"stack"` (default) or `"tabs"`.
- `blocks`: flat array of 1 to 8 blocks. No nested containers, raw colours, or CSS props.
- Optional per-block fields: `title`, `note` (<= 240 chars), `tone` (`"neutral" | "positive" | "warning" | "danger" | "accent"`).
- `ref` is required on every block even when empty (`"ref": {}`).

## Block kinds

### `trace_waterfall`

```json
{
  "kind": "trace_waterfall",
  "ref": {
    "traceId": "fedcba9876543210fedcba9876543210",
    "includeLogs": true
  },
  "overlay": {
    "highlightSpanIds": ["0123456789abcdef", "1122334455667788"],
    "fields": ["error.type", "server.address"]
  }
}
```

- `ref.traceId` (required): 32-hex wire trace ID (`trace_id_wire(spans.trace_id)`). `ref.includeLogs` (optional bool).
- `overlay.highlightSpanIds` (optional): 16-hex span IDs (`span_id_wire(spans.span_id)`) spotlighted in the full trace.
- `overlay.focusSpanId` (optional): 16-hex span ID that **crops the waterfall to that span's subtree**. Omit it when you want the full trace shown with parent context.
- `overlay.fields` (optional, max 6 keys): opt-in attribute keys or built-in span fields (`kind`, `traceId`, `spanId`, `parentSpanId`, `traceState`, `flags`) shown in the clicked span summary below the waterfall.

### `metric_chart`

```json
{
  "kind": "metric_chart",
  "ref": {
    "metricRef": "11111111-2222-3333-4444-555555555555"
  },
  "overlay": {
    "view": "heatmap"
  }
}
```

- Discover `metricRef` via `discover_telemetry` (or query `metrics.id::varchar`), and `seriesRefs` via `select id::varchar from metric_series where metric_id = '<metricRef>'::uuid`.
- `ref.startTime` and `ref.endTime` (optional): unsigned Unix nanoseconds or RFC3339 timestamps. Omitting both shows **all retained data** for the metric (unlike `discover_telemetry`'s 1h window).
- `ref.seriesRefs` (optional, max 10 UUIDs): pin specific series. When omitted, scalar metrics chart up to 10 series and histograms merge all series.
- `overlay.view` (optional): initial tab (`"values"` or `"rate"` for scalar metrics, `"heatmap"` or `"histogram"` for histograms).

### `overview_bubble`

```json
{
  "kind": "overview_bubble",
  "ref": {
    "signal": "traces"
  }
}
```

- `ref.signal` (required): `"home"`, `"traces"`, `"logs"`, or `"metrics"`.
- Optional `ref.serviceName`, `ref.startTime`, and `ref.endTime` (RFC3339 or Unix ns). When timestamps are omitted, anchors a 1h window at the latest stored telemetry for that signal.

### `service_map`

```json
{
  "kind": "service_map",
  "ref": {}
}
```

- `ref` is required even when empty (`{}`). Optional `ref.serviceName`, `ref.startTime`, `ref.endTime` (default 1h anchored at latest stored telemetry), and `ref.maxNodes` (1 to 24, default 16).
- Optional `overlay.orientation` (`"lr"` or `"tb"`) and `overlay.focusService`.

### `eval_pareto`

```json
{
  "kind": "eval_pareto",
  "ref": {
    "datasets": ["eval-suite"]
  }
}
```

- `ref` is required even when empty (`{}`). Optional `ref.datasets` (up to 16 names), `ref.startTime`/`ref.endTime`, `ref.limit` (1 to 200, default 100), and `ref.runIds` (up to 64 UUIDs).
- `ref.runIds` **crops** the plotted set and filters after `ref.limit` is applied, so older runs beyond `limit` require raising `limit` or adding `datasets`/`startTime`/`endTime`.
- Use `overlay.highlightRunIds` and `overlay.baseRunId` to spotlight specific runs on the full frontier without cropping it.
- Optional `overlay.yMetric` (`"passPowK"`, `"passAt1"`, `"passAtK"`), `overlay.xMetric` (`"cost"`, `"tokens"`, `"duration"`), and `overlay.xScaleMode` (`"linear"`, `"log"`).

### `eval_run_tree`

```json
{
  "kind": "eval_run_tree",
  "ref": {
    "baseRunId": "11111111-1111-1111-1111-111111111111",
    "compareRunIds": ["22222222-2222-2222-2222-222222222222"]
  }
}
```

- `ref.baseRunId` is required (`eval_experiments.id::varchar`). `ref.compareRunIds` is optional (up to 21 deduped UUIDs, excluding `baseRunId`).
- `overlay.failedOnly` applies only in single-run mode (when `compareRunIds` is omitted).
- `overlay.outcomes` (`"regressed"`, `"improved"`, `"all_failed"`, `"all_passed"`) applies only in compare mode.
- `overlay.focusCaseId` matches `eval_cases.id` or `eval_cases.source_case_id` (not `name`).

### `eval_step_chart`

```json
{
  "kind": "eval_step_chart",
  "ref": {
    "runIds": ["11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"],
    "caseId": "case-1"
  }
}
```

- `ref.runIds` requires 1 to 22 UUIDs (`eval_experiments.id::varchar`). `ref.caseId` is required (1 to 256 chars), discovered via `eval_cases.source_case_id` or `eval_cases.id::varchar` in `query_telemetry`.
- Optional `overlay.metric` (`"tokens"` or `"cost"`) and `overlay.activeStepIndex` (0-based).
