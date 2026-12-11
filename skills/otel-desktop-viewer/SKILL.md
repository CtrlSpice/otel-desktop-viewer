---
name: otel-desktop-viewer
description: Inspect stored OpenTelemetry traces, logs, and Metrics with the OTel Desktop Viewer CLI. Query records with SQL or transfer OTLP JSON.
---

# Inspect telemetry using OTel Desktop Viewer

Use the CLI. Run `otel-desktop-viewer --help` first.

Reuse the user's viewer and leave it running. Start a viewer only if asked. Keep its process handle, then stop it and wait for it to exit when you're done so it doesn't keep running in the background.

- JSON-RPC (`POST /rpc`): `/openrpc/index.json` lists methods. Read one at `/openrpc/{method}.json` or all at `/openrpc.json`.
- HTTP: `/openapi.json` lists routes. Read one at `/openapi/{operationId}.json`.

## Find telemetry

Run `stats` first to check stored record counts, latest timestamps, and rejections:

```sh
otel-desktop-viewer stats
```

`services` lists counts and `serviceIdentity`. `services connections <service-identity>` lists recorded parent-child connections. Follow its next-page hint.

Use `traces`, `logs`, or `metrics` to find records. Searches default to the last hour from now (`--since 1h --anchor now`) and 25 rows:

```sh
otel-desktop-viewer logs --service checkout --since 30m
```

For historical data older than `--since`, pass `--anchor latest` to look back from the newest stored timestamp, or pass `--all-time` to remove time bounds while keeping `--limit`:

```sh
otel-desktop-viewer traces --anchor latest --since 1h
otel-desktop-viewer logs --all-time
```

For a fixed window, use `--start` or `--end` or both instead of `--since`, `--anchor`, or `--all-time`. Check the endpoint and filters before reporting no matches. Increase `--limit` when a result reports truncation and you need more rows.

### Attribute keys and values

Use `attributes keys` to find keys and types. `attributes values <key>` shows values across all signals and owners; `foundOn` lists matching locations. Narrow with `--signal`, `--owner-type`, or both. Each record counts once per value. Percentages use only matching records that carry the key.

## Inspect a record

- `trace <trace-id>` shows spans and trace-linked log previews. `span <trace-id> <span-id>` shows one full span and logs matching both IDs.
- `log <log-ref>` shows the full typed body and context. Use `logRef` from `logs`.
- `metric <metric-ref>` lists series for a `metricRef` from `metrics`. Add `--series <series-ref>` for datapoints and exemplars, or add `--view` or `--aggregate` with `--quantiles` and `--buckets` for computed rates, stats, and quantiles. Use `--start` or `--end` to bound the series; otherwise it returns every retained point.

## Read-only SQL

Use `query` to run DuckDB SQL. Inspect the schema with `show tables` and `describe spans`. Read direct attributes from `attributes`, resource attributes from `resource.attributes`, and scope attributes from `scope.attributes`. Use `otel_value_json(value)` for nested OTel types.

### Record lookup by attribute value

Keep the service, time window, owner, and type from discovery:

```sh
otel-desktop-viewer attributes values http.request.method --owner-type span --service checkout --start 2026-10-02T08:00:00Z --end 2026-10-02T09:00:00Z
otel-desktop-viewer query "
select trace_id_wire(s.trace_id) as trace_id,
       span_id_wire(s.span_id) as span_id, s.service_name, s.name
from spans s
where s.service_name = 'checkout'
  and s.start_time >= 1790928000000000000::ubigint
  and s.start_time <= 1790931600000000000::ubigint
  and otel_value_kind(s.attributes['http.request.method']) = 'string'
  and s.attributes['http.request.method']::varchar = 'POST'
order by s.start_time desc, s.trace_id, s.span_id"
```

## Transfer OTLP JSON

Export a trace, log, or metric from the selected viewer by redirecting its OTLP JSON to a file:

```sh
otel-desktop-viewer export trace <trace-id> --endpoint <viewer-url> > trace.json
otel-desktop-viewer export log <log-ref> --endpoint <viewer-url> > log.json
otel-desktop-viewer export metric <metric-ref> --endpoint <viewer-url> > metric.json
```

When asked to import, use `import <file> --endpoint <viewer-url>`. Receiver acceptance does not confirm storage. Retrying the whole file can duplicate records.

## Settings and redaction

Use `settings --endpoint <viewer-url>` (or `settings --json`) to inspect running and saved viewer settings, including `dbMaxSize` (disk retention) and `dbMaxMemory` (working memory limit, defaulting to 25% of host RAM clamped between `1GB` and `8GB`, `2GB` fallback, with a `128MB` minimum), plus custom `blockedKeyPatterns` and `blockedValues` redaction rules. Update startup settings for the next launch with flags such as `--db-max-memory <size>` (or pass `--db-max-memory` on startup, or edit `Settings > Startup`), and update saved custom redaction rules live with `--redact-key-pattern`, `--redact-value-pattern`, `--clear-redact-key-patterns`, or `--clear-redact-value-patterns`.
