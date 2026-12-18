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
