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
