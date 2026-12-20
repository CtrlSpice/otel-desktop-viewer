# OTel Desktop Viewer Illustration IR (v1)

Use `illustrate_telemetry` to render deterministic visuals backed by DuckDB.
Keep prose, log excerpts, and Markdown tables in chat. Use this tool for visuals text cannot draw.

## Envelope

```json
{
  "version": 1,
  "title": "Checkout latency spike",
  "mode": "stack",
  "blocks": [ ... ]
}
```

- `mode`: `"stack"` (default) or `"tabs"`.
- `blocks`: flat array of 1 to 8 blocks. No nested containers, raw colours, or CSS props.
- Optional per-block fields: `title`, `note` (<= 240 chars), `tone` (`"neutral" | "positive" | "warning" | "danger" | "accent"`).

## Block kinds

### `trace_waterfall`

Render ODV's trace waterfall with optional focus subtree and spotlighted spans:

```json
{
  "kind": "trace_waterfall",
  "title": "Slowest checkout trace",
  "note": "db.query retried twice before timing out",
  "ref": {
    "traceId": "fedcba9876543210fedcba9876543210",
    "includeLogs": true
  },
  "overlay": {
    "focusSpanId": "0123456789abcdef",
    "highlightSpanIds": ["0123456789abcdef", "1122334455667788"],
    "fields": ["error.type", "server.address"]
  }
}
```

- `overlay.focusSpanId` (optional): crops the waterfall to that span's subtree. Omit `focusSpanId` and use `highlightSpanIds` when you want the full trace shown with specific spans spotlighted.
- `overlay.fields` (optional, max 6 keys): strict opt-in attributes or span fields shown inside the clicked span summary below the waterfall. Waterfall table columns stay focused on `name` and timeline bars.

### `metric_chart`

Render ODV's metric chart (`Gauge` and `Sum` time series with `Values` / `Rate` tabs, or `Histogram` and `ExponentialHistogram` with `Heatmap` / `Histogram` tabs):

```json
{
  "kind": "metric_chart",
  "title": "Checkout request latency",
  "ref": {
    "metricRef": "11111111-2222-3333-4444-555555555555",
    "startTime": "2026-10-02T08:00:00Z",
    "endTime": "2026-10-02T08:15:00Z",
    "seriesRefs": ["aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"]
  },
  "overlay": {
    "view": "heatmap"
  }
}
```

- Discover `metricRef` with `otel-desktop-viewer metrics --all-time` (and `seriesRef` via `otel-desktop-viewer metric <name> --json` when scoping specific series).
- `ref.startTime` and `ref.endTime` (optional): unsigned Unix nanoseconds or RFC3339 timestamps. Omit both to show all retained data for the metric.
- `ref.seriesRefs` (optional, max 10 UUIDs): pin specific series to chart. When omitted, scalar metrics chart up to 10 series and histograms merge all series.
- `overlay.view` (optional): initial tab (`"values"` or `"rate"` for scalar metrics, `"heatmap"` or `"histogram"` for histograms).

### `overview_bubble`

Render ODV's overview bubble chart for Home, Traces, Logs, or Metrics without mascot chrome:

```json
{
  "kind": "overview_bubble",
  "title": "Trace latency overview",
  "ref": {
    "signal": "traces",
    "serviceName": "checkout",
    "startTime": "2026-10-02T08:00:00Z",
    "endTime": "2026-10-02T09:00:00Z"
  }
}
```

- `ref.signal` (required): `"home"`, `"traces"`, `"logs"`, or `"metrics"`.
- `ref.serviceName`, `ref.startTime`, and `ref.endTime` are optional. When timestamps are omitted, the block anchors a 1h window at the latest stored telemetry for that signal.

### `service_map`

Render ODV's directed service dependency map from observed cross-service parent/child spans:

```json
{
  "kind": "service_map",
  "title": "Observed service dependencies",
  "ref": {
    "serviceName": "checkout",
    "startTime": "2026-10-02T08:00:00Z",
    "endTime": "2026-10-02T09:00:00Z",
    "maxNodes": 16
  },
  "overlay": {
    "focusService": "checkout",
    "orientation": "lr"
  }
}
```

- All `ref` and `overlay` fields are optional. `ref.maxNodes` accepts 1 to 24 (default 16).
- `overlay.orientation`: `"lr"` (left to right) or `"tb"` (top to bottom). `overlay.focusService` highlights and selects a matching service.

### `eval_pareto`

Render ODV's evaluation Pareto scatter comparing runs across pass metrics and cost, tokens, or duration:

```json
{
  "kind": "eval_pareto",
  "title": "Accuracy vs cost across runs",
  "ref": {
    "datasets": ["orca-bench"],
    "startTime": "2026-10-02T00:00:00Z",
    "endTime": "2026-10-03T00:00:00Z",
    "runIds": ["11111111-1111-1111-1111-111111111111"],
    "limit": 100
  },
  "overlay": {
    "yMetric": "passPowK",
    "xMetric": "cost",
    "xScaleMode": "linear",
    "highlightRunIds": ["11111111-1111-1111-1111-111111111111"],
    "baseRunId": "11111111-1111-1111-1111-111111111111"
  }
}
```

- All `ref` fields are optional. `datasets` allows up to 16 non-empty names, `runIds` allows up to 64 UUIDs, and `limit` is 1 to 200 (default 100).
- `overlay.yMetric`: `"passPowK"`, `"passAt1"`, or `"passAtK"`. `overlay.xMetric`: `"cost"`, `"tokens"`, or `"duration"`. `overlay.xScaleMode`: `"linear"` or `"log"`.

### `eval_run_tree`

Render ODV's single-run or comparison case tree, with click-to-inspect case details via `inspect_eval_case`:

```json
{
  "kind": "eval_run_tree",
  "title": "Baseline vs candidate regressions",
  "ref": {
    "baseRunId": "11111111-1111-1111-1111-111111111111",
    "compareRunIds": ["22222222-2222-2222-2222-222222222222"]
  },
  "overlay": {
    "failedOnly": false,
    "outcomes": ["regressed", "improved"],
    "focusCaseId": "case-shared"
  }
}
```

- `ref.baseRunId` is required. `ref.compareRunIds` is optional (up to 21 deduped UUIDs, excluding `baseRunId`).
- `overlay.outcomes` allows `"regressed"`, `"improved"`, `"all_failed"`, and `"all_passed"`.

### `eval_step_chart`

Render ODV's per-step token or cost chart for one evaluation case across one or more runs:

```json
{
  "kind": "eval_step_chart",
  "title": "Step tokens for case-shared",
  "ref": {
    "runIds": ["11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"],
    "caseId": "case-shared"
  },
  "overlay": {
    "metric": "tokens",
    "activeStepIndex": 0
  }
}
```

- `ref.runIds` requires 1 to 22 UUIDs. `ref.caseId` is required (1 to 256 chars).
- Discover valid eval run UUIDs with `otel-desktop-viewer evals` or MCP tool `discover_telemetry`.
