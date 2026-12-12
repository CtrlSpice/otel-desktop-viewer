---
name: otel-desktop-viewer
description: Inspect stored OpenTelemetry traces, logs, and Metrics with the OTel Desktop Viewer CLI. Query records with SQL or transfer OTLP JSON.
---

# Inspect telemetry using OTel Desktop Viewer

Run `otel-desktop-viewer --help` first. Reuse the user's viewer and leave it running. Start one only if asked, then stop it and wait for exit.

## Find telemetry

Run `stats` first for counts, latest timestamps, and rejections:

```sh
otel-desktop-viewer stats
```

`services` lists counts and `serviceIdentity` for `services connections <service-identity>`.

Search with `traces`, `logs`, or `metrics`. Pass `--anchor latest` for historical data, `--all-time` for unbounded search, or `--start` and `--end` for fixed bounds:

```sh
otel-desktop-viewer traces --anchor latest --since 1h
otel-desktop-viewer logs --all-time
```

Check `--endpoint` and filters before reporting no matches, and raise `--limit` when truncated. Use `attributes keys` for keys and types, and `attributes values <key>` (with `--signal` or `--owner-type`) to count values across `foundOn` locations.

## Inspect a record

- `trace <trace-id>` lists spans and log previews. `span <trace-id> <span-id>` shows one full span and correlated logs.
- `log <log-ref>` shows the full typed body and context using `logRef` from `logs`.
- `metric <metric-ref>` lists series for `metricRef` from `metrics`. Add `--series <series-ref>` for datapoints, or `--view` or `--aggregate` (`--quantiles`, `--buckets`) for computed views, bounded by `--start` or `--end`.

## Read-only SQL

Run DuckDB SQL with `query` (`show tables`, `describe spans`). Read `attributes`, `resource.attributes`, and `scope.attributes`, using `otel_value_json(value)` for nested OTel types.

### Record lookup by attribute value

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

Redirect `export trace <trace-id>`, `export log <log-ref>`, or `export metric <metric-ref>` to save OTLP JSON. Import with `import <file>` (acceptance does not confirm storage, and retrying can duplicate records).

## Settings and redaction

Inspect or update viewer settings and redaction rules with `settings` (`otel-desktop-viewer settings --help`).

HTTP API specs: `POST /rpc` via `/openrpc/index.json`, `/openrpc/{method}.json`, or `/openrpc.json`, and HTTP routes via `/openapi.json` or `/openapi/{operationId}.json`.
