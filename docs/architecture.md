# Architecture

## Data flow

The viewer is one Go executable containing an OpenTelemetry Collector, DuckDB
and a Svelte frontend. The HTTP server serves the frontend to the browser and
handles its data requests.

```mermaid
flowchart LR
  Source[OTel SDK or Collector] -->|OTLP gRPC or HTTP| Receiver[otlp receiver]
  Receiver --> Batch[batch processor]
  Batch --> Exporter[desktop exporter]
  Exporter -->|redacted Arrow batches| DB[(DuckDB)]
  Frontend[Frontend] <-->|Arrow and JSON-RPC over HTTP| HTTP[HTTP server]
  CLI[CLI] <-->|JSON-RPC over HTTP| HTTP
  MCP[MCP client] <-->|Streamable HTTP /mcp| HTTP
  MCP <-->|stdio| MCPBridge[otel-desktop-viewer mcp]
  MCPBridge <-->|Arrow and JSON-RPC over HTTP| HTTP
  HTTP <-->|SQL queries and results| DB
```

## Code map

Start here when following data through the code.

| Responsibility | Entry points |
| --- | --- |
| Executable entry and release version | [`main.go`](../main.go) |
| CLI commands and helpers | [`internal/cli/`](../internal/cli/), [`root_command.go`](../internal/cli/root_command.go), [`mcp_command.go`](../internal/cli/mcp_command.go) |
| Desktop shell, tray lifecycle, and recovery | [`desktop/`](../desktop/), [`desktop/src/main.ts`](../desktop/src/main.ts) |
| Collector pipelines and components | [`internal/collector/`](../internal/collector/), [`collector_config.go`](../internal/collector/collector_config.go), [`components.go`](../internal/collector/components.go) |
| Database, server and retention lifecycle | [`desktopexporter/duckdbextension/extension.go`](../desktopexporter/duckdbextension/extension.go) |
| Telemetry ingestion | [`desktopexporter/exporter.go`](../desktopexporter/exporter.go) |
| Database access and query packages | [`desktopexporter/internal/store/`](../desktopexporter/internal/store/) |
| HTTP routes | [`desktopexporter/internal/server/server.go`](../desktopexporter/internal/server/server.go), [`mcp.go`](../desktopexporter/internal/server/mcp.go) |
| MCP server and inline visuals | [`internal/mcpserver/`](../internal/mcpserver/) |
| Generated skills and guides | [`skills/`](../skills/) |
| Frontend pages and layout | [`desktopexporter/internal/frontend/src/App.svelte`](../desktopexporter/internal/frontend/src/App.svelte) |
| Interactive MCP App canvas (`mcp-app.html`) | [`desktopexporter/internal/frontend/src/mcp-app/`](../desktopexporter/internal/frontend/src/mcp-app/) |
| Frontend data requests | [`desktopexporter/internal/frontend/src/services/telemetry-service.ts`](../desktopexporter/internal/frontend/src/services/telemetry-service.ts) |

## Ingestion

All OTLP signals use the pipeline shown above. Frontend OTLP file imports use
OTLP HTTP, and evaluation uploads use `POST /api/evals/import`. Both apply the
same [Secret redaction](secret-redaction.md) policy.

- The `duckdb` extension starts the shared store and HTTP server before the
  pipelines. Both stay available until exporter queues drain.
- Exporters convert Collector `pdata` into typed Arrow batches.
  [`arrowbridge`](../desktopexporter/internal/store/arrowbridge/) passes them to
  DuckDB through a statically linked C extension.
- Batch transactions keep each accepted record and its nested data together.

Span and log ingestion live in [`spans/ingest.go`](../desktopexporter/internal/store/spans/ingest.go)
and [`logs/ingest.go`](../desktopexporter/internal/store/logs/ingest.go).
Metric ingestion starts in [`metrics/metrics.go`](../desktopexporter/internal/store/metrics/metrics.go)
and delegates to [`store/nested`](../desktopexporter/internal/store/nested/).

## Storage

Each record keeps its received Resource (telemetry source) and Scope
(instrumentation library), along with its nested data.

| Table | Contents |
| --- | --- |
| `spans` | Span fields, attributes, events and links. |
| `logs` | Log fields, attributes and body. |
| `metric_records` | Received Metric descriptors, metadata, Resource and Scope. |
| `metric_points` | Flat Metric datapoints linked to their received record and logical Metric. |
| `exemplars` | Flat Metric exemplars linked to their datapoint and logical Metric. |
| `eval_records` | Received Evaluation Experiment batches with summary grades, Cases, Results and Grades. |
| `eval_step_rows` | Flat Evaluation Step scalar rows linked to their Experiment, Case and Result. |
| `eval_step_payloads` | On-demand `VARIANT` payloads (`input`, `output`, `extras`) for Evaluation Steps. |
| `eval_tags` | Local tags attached to Evaluation Experiments and Cases. |
| `eval_notes` | Local notes attached to Evaluation Experiments and Cases. |

Views expose children, series and latest revisions as `events`, `links`, `metrics`, `metric_series`, `metric_datapoints`, `eval_experiments`, `eval_cases`, `eval_results`, `eval_grades` and `eval_steps`.
Definitions are in [`queries/ddl`](../desktopexporter/internal/store/queries/ddl/).

Span lookup needs received `traceId` and `spanId`. References can point to spans
that have not arrived or are no longer stored. Logs, metrics, series and
datapoints have opaque, viewer-generated identifiers.

### Metric identity and series

A metric's identity includes Resource and Scope, name, unit, type, and applicable
temporality and monotonicity. Description and metadata stay with received records
but do not affect identity. The `metrics` view selects the latest received
descriptor for each identity.

Within one metric identity, `metric_series` groups datapoints by their attributes.
For example:

| Datapoint attributes | Series |
| --- | --- |
| `{"method": "GET"}` | GET series |
| `{"method": "POST"}` | POST series |

Later datapoints with the same attributes join the same series.

### Values

Storage preserves the types and precision of received values.

- Attributes, log bodies and Metric metadata use `VARIANT` to keep types with
  nested values. JSON-looking strings remain strings.
- Timestamps and histogram counts use unsigned 64-bit integers. Integer
  measurements use signed 64-bit integers.
- Optional fields retain absence, including histogram `sum`, `min` and `max`.
- Each attribute collection or nested map keeps the last received value per key,
  then sorts entries before encoding and hashing. A span's attributes and its
  Resource attributes remain separate.
- Arrays keep their order and repeated values.

### Database access

Queries can run alongside ingestion. `store.Store` controls access:

| Method | Use |
| --- | --- |
| `WithConn` | Ingestion on a dedicated connection, one writer at a time. |
| `WithDBRead` | Concurrent queries through the connection pool. |
| `WithDBWrite` | Deletion, retention and checkpointing, excluding queries and ingestion. |

Each method runs a callback under its lock. Database work must finish before
the callback returns.

[`retention.go`](../desktopexporter/internal/store/retention.go) enforces the
size cap by pruning old OTLP spans, logs and datapoints with their children.
Stored Evaluation Experiments are deleted manually and are never pruned by the size cap.
DuckDB's working memory limit (`--db-max-memory`, defaulting to 25% of host RAM clamped between `1GB` and `8GB` with a `2GB` fallback and a `128MB` minimum) is applied when opening and switching database connections in [`store.go`](../desktopexporter/internal/store/store.go).
Defaults and limits: [Command-line options](command-line-options.md).

## Queries

DuckDB filters and reduces data before sending it to the frontend.

- Query builders use templates in [`store/queries`](../desktopexporter/internal/store/queries/)
  and bound parameters. They apply time bounds, sorting and limits. Lists use
  summaries, while selected records load complete values.
  Signal searches live in [`spans/search.go`](../desktopexporter/internal/store/spans/search.go),
  [`logs/search.go`](../desktopexporter/internal/store/logs/search.go) and
  [`metrics/search.go`](../desktopexporter/internal/store/metrics/search.go).
  [`metrics/views.go`](../desktopexporter/internal/store/metrics/views.go) builds
  metric chart and aggregate queries.
- `store/queries` loads SQL templates and ordered schema definitions.
  [`store/sqlfunctions`](../desktopexporter/internal/store/sqlfunctions/) registers
  the Go functions that DuckDB calls for native values, metric labels and sorting.
- [`store/search`](../desktopexporter/internal/store/search/) compiles search
  trees into SQL. Conditions keep the attribute owner, exact key and type.
  Two event conditions joined by AND must match one event. Conditions on its
  span's Resource can match alongside them.
- [`store/searchindex`](../desktopexporter/internal/store/searchindex/) records discovery and search metadata across eight catalogue tables: ownership and service mappings in `search_owners`, `search_services`, and `search_service_resources`; structured attribute metadata in `search_paths`, `search_values`, and `search_postings`; and untargeted word-and-trigram tokens in `search_tokens` and `search_token_postings`. It updates in ingestion, deletion and retention transactions.
- DuckDB computes metric reductions, histogram merges, rates and quantiles.
  [Metric charts](metric-charts.md) defines the calculations and precision.

### Service discovery

Home and the CLI use [`internal/discovery`](../internal/discovery/) to group
services by the type and value of Resource `service.name` and `service.namespace`.

The service map draws parent-to-child service connections from recorded spans
in the same trace. Both spans must match the search and time range. Selecting a
connection shows its child spans.

## Transport

The frontend and CLI query the store through the HTTP server.

[`server.go`](../desktopexporter/internal/server/server.go) handles construction,
lifecycle, route registration, and security middleware backed by
[`internal/hostguard`](../internal/hostguard/) (`hostGuard` enforces loopback,
`*.localhost`, explicit non-wildcard bind-host, wildcard-bind direct IP literal,
or configured `--allowed-host` `Host` headers on every route and method before
CORS handling to prevent DNS rebinding, and `originGuard` and CORS allow
loopback HTTP origins, same-origin requests, and configured `--allowed-host`
reverse-proxy origins while blocking cross-origin requests on `/mcp` and
non-GET/HEAD routes).
[`rpc_http.go`](../desktopexporter/internal/server/rpc_http.go) handles JSON-RPC
over HTTP, [`frontend.go`](../desktopexporter/internal/server/frontend.go) serves
frontend files and the client-side route fallback, and
[`export.go`](../desktopexporter/internal/server/export.go) serves OTLP JSON
downloads.

The server delegates protocol and settings work across these packages:

- [`server/rpc`](../desktopexporter/internal/server/rpc/) owns the unified RPC
  and Arrow operation registry
  ([`registry.go`](../desktopexporter/internal/server/rpc/registry.go)),
  telemetry JSON-RPC dispatch
  ([`handler.go`](../desktopexporter/internal/server/rpc/handler.go)),
  Arrow IPC reads ([`arrow.go`](../desktopexporter/internal/server/rpc/arrow.go)),
  shared parameter normalization and validation
  ([`params.go`](../desktopexporter/internal/server/rpc/params.go)), and signal
  handlers
  ([`traces.go`](../desktopexporter/internal/server/rpc/traces.go),
  [`logs.go`](../desktopexporter/internal/server/rpc/logs.go),
  [`metrics.go`](../desktopexporter/internal/server/rpc/metrics.go),
  [`evals.go`](../desktopexporter/internal/server/rpc/evals.go),
  [`discovery.go`](../desktopexporter/internal/server/rpc/discovery.go),
  [`home_discovery.go`](../desktopexporter/internal/server/rpc/home_discovery.go),
  [`home_overview.go`](../desktopexporter/internal/server/rpc/home_overview.go),
  [`traces_overview.go`](../desktopexporter/internal/server/rpc/traces_overview.go),
  [`logs_overview.go`](../desktopexporter/internal/server/rpc/logs_overview.go),
  [`metrics_overview.go`](../desktopexporter/internal/server/rpc/metrics_overview.go),
  [`attribute_search.go`](../desktopexporter/internal/server/rpc/attribute_search.go),
  and [`query.go`](../desktopexporter/internal/server/rpc/query.go)).
- [`server`](../desktopexporter/internal/server/) also handles viewer app
  controls (`/api/import-config`, `/api/databases`, `/api/databases/active`,
  `/api/settings`, `/api/changes`, `/api/import-target/{signal}`,
  `/api/evals/import`).
- [`internal/settings`](../internal/settings/) resolves startup settings with
  `default -> file -> flag` precedence from `settings/settings.json` inside the
  private app-data directory. Saved startup settings take effect after
  restarting the viewer, while saved custom redaction rules apply immediately to
  newly received telemetry.
- [`server/apidoc`](../desktopexporter/internal/server/apidoc/) builds and
  serves `/openrpc.json`, `/openrpc/index.json`, `/openrpc/{method}.json`,
  `/openapi.json`, `/openapi/{operationId}.json`, and `/llms.txt`.
- [`evals.go`](../desktopexporter/internal/server/evals.go),
  [`evals_import.go`](../desktopexporter/internal/server/evals_import.go), and
  [`store/evals`](../desktopexporter/internal/store/evals/) own the `/evals`
  route, `POST /api/evals/import`, `eval_records` ingestion and read-only SQLite
  access.

| Route | Purpose |
| --- | --- |
| `POST /api/data/{method}` | JSON parameters in, Arrow IPC datasets out. |
| `POST /rpc` | Telemetry JSON-RPC for the CLI and frontend. |
| `GET / POST / DELETE /mcp` | Stateful Streamable HTTP Model Context Protocol endpoint. |
| `GET /llms.txt` | Bundled CLI agent usage guide. |
| `GET /api/import-config` | OTLP receiver port discovery for CLI and UI imports. |
| `GET / POST /api/databases`, `PUT /api/databases/active` | Managed session database listing, creation, and switching. |
| `GET / PUT /api/settings` | Running, saved, and default startup settings plus restart state. |
| `GET /api/changes`, `POST /api/import-target/{signal}` | Live change SSE stream and import destination lookup. |
| `POST /api/evals/import` | Multipart or raw upload endpoint for evaluation runs and Harbor directories. |
| `GET /export/{signal}/{id}` | OTLP JSON downloads. |
| `GET /` | Frontend files, with fallback for client-side routes. |

Arrow requests contain parameters directly, and RPC requests use a JSON-RPC envelope.
Both share parameter validation and query builders. DuckDB tables and views use
`snake_case` (`trace_id`, `span_id`, `schema_url`), Go symbols keep Go
initialisms (`TraceID`, `SpanID`, `SchemaURL`), and wire JSON, Arrow, CLI output,
and search fields use OTLP camelCase (`traceId`, `spanId`, `parentSpanId`,
`schemaUrl`).

- **Arrow** carries frontend lists, details, charts and most discovery.
  `arrowbridge` reads native DuckDB batches.
  [`arrowread`](../desktopexporter/internal/store/arrowread/) retains their schema
  and writes those batches as binary IPC. `VARIANT` uses the
  `arrow.parquet.variant` extension: a struct with `metadata` and `value` binary
  fields. Nesting inside a value does not deepen the Arrow schema.
  The frontend checks stream completion and row count, keeps the buffers and
  uses [`arrow-variant.ts`](../desktopexporter/internal/frontend/src/services/arrow/arrow-variant.ts)
  to read values on demand. It validates a container's offset table when opened
  and decodes text and child values when requested. It keeps 64-bit integers as
  `bigint`.
- **JSON-RPC** serves CLI queries and frontend statistics, deletion, some
  discovery and SQL lookups. SQL templates can construct JSON, which Go forwards
  without re-encoding. The `query` RPC accepts read-only SQL.
- **OTLP JSON** reconstructs records with their Resource and Scope, subject to
  [reconstruction limits](telemetry-files.md#reconstruction-limits).

API contracts are served at `/openrpc.json`, `/openrpc/index.json`,
`/openrpc/{method}.json`, `/openapi.json`, and `/openapi/{operationId}.json`,
including numeric representations and the remaining HTTP routes.

## Frontend

Each Svelte 5/TypeScript page loads its data and tracks the selected records.

[`services/telemetry-service.ts`](../desktopexporter/internal/frontend/src/services/telemetry-service.ts)
exposes `telemetryAPI` and handles statistics and import-configuration calls.
Request groups live in [`trace-service.ts`](../desktopexporter/internal/frontend/src/services/signals/trace-service.ts),
[`log-service.ts`](../desktopexporter/internal/frontend/src/services/signals/log-service.ts),
[`metric-service.ts`](../desktopexporter/internal/frontend/src/services/signals/metric-service.ts),
[`eval-service.ts`](../desktopexporter/internal/frontend/src/services/signals/eval-service.ts),
[`discovery-service.ts`](../desktopexporter/internal/frontend/src/services/discovery/discovery-service.ts) and
[`attribute-search-service.ts`](../desktopexporter/internal/frontend/src/services/discovery/attribute-search-service.ts).
[`telemetry-request.ts`](../desktopexporter/internal/frontend/src/services/telemetry-request.ts)
shares request encoding, RPC/Arrow wrappers and cancellation handling.
[`services/reads/`](../desktopexporter/internal/frontend/src/services/reads/)
provides `Read`, `ReadGroup`, and `ReadMap` for cancellation, late responses,
and keeping displayed records bound during refreshes.

- One `WorkspaceShell` keeps pane containers mounted across routes.
  [`PageLayout`](../desktopexporter/internal/frontend/src/components/shared/Layout/PageLayout.svelte)
  and the [workspace context](../desktopexporter/internal/frontend/src/contexts/workspace-context.svelte.ts)
  fill three panes: List for lists and supporting controls, Main for charts,
  tables, timelines or service maps, and Details for selected records or connections.
  Side-pane widths and open/closed states are shared across signals.
- Route context handles navigation. Time context tracks the selected range.
- The waterfall loads its tree and previews separately from full span Details.
  [`waterfall-layout.ts`](../desktopexporter/internal/frontend/src/features/traces/Waterfall/waterfall-layout.ts)
  calculates trace bounds, bar geometry and rows, including colour lookups.
  [`waterfall-tree.ts`](../desktopexporter/internal/frontend/src/features/traces/Waterfall/waterfall-tree.ts)
  contains tree helpers and metadata calculations.
  [`WaterfallView.svelte`](../desktopexporter/internal/frontend/src/features/traces/Waterfall/WaterfallView.svelte)
  handles selection, collapse state, keyboard navigation and column resizing.
  Charts lay out server-computed data and handle series visibility and selection.
- Shared components handle disclosure, resizing and record inspection. Generated
  themes supply colours. Formatting and collapsed sections do not change stored
  or copied values.
- Copy and Download controls use complete stored values, including redactions
  applied during ingestion.

## Development

The [Makefile](../Makefile) builds the unified frontend assets into
`desktopexporter/internal/server/static/` and the MCP App bundle into
`internal/mcpserver/assets/mcp-app.html` via `make build-ts` for Go to embed.
After editing `skills/generator.go`, run `make generate-skills`.
Startup checks the [database schema and migration chain](database-upgrades.md)
before ingestion.

The [Contributor guide](CONTRIBUTING.md) covers setup, generated assets and checks.
