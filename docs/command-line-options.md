# Command-line options

`otel-desktop-viewer [flags]` starts the server in the foreground.

Use `--help` (`-h`) for command help, or `--version` (`-v`) on the root command:

```sh
otel-desktop-viewer --help
otel-desktop-viewer query --help
otel-desktop-viewer --version
```

## Client commands

Client commands connect to a running viewer via `--endpoint` (default `http://localhost:8000`, or the address saved in `settings.json`). Parent commands (`services`, `attributes`, `evals`, `export`) accept `--endpoint` before or after their subcommands.

| Command | Behaviour |
| --- | --- |
| `stats` | Show stored record counts, storage usage, latest timestamps, and rejections. |
| `services` | List services and telemetry counts (`services connections <service-identity>` shows parent-child edges). |
| `traces`, `logs`, `metrics` | Search stored summaries (default last hour from `now`, 25 rows). Supports time window, `--service`, `--where`, `--limit`, `--json`, and signal-specific flags. Run `<command> --help` for full options. |
| `trace`, `span`, `log`, `metric` | Inspect one record by ID or ref (`metric` accepts a metric name or `metricRef` and supports `--service`, `--series`, `--metadata`, `--aggregate`, `--where`, `--by`, `--quantiles`, `--buckets`, `--step`, time flags, and `--json`). |
| `evals` | Search evaluation runs (all stored time by default), summarize dataset rollups and hardest cases (`evals overview`), aggregate failing tools and error patterns (`evals errors`), or manage local tags and notes (`evals tags`, `evals tag`, `evals note`). |
| `eval [run-id...]` | Inspect or compare evaluation runs, drill into a case (`--case`) or step (`--step`), or delete runs (`--delete`, `--all`). |
| `attributes keys`, `attributes values <key>` | List distinct attribute keys and types, or count typed values for one key. |
| `query <sql>` | Run a read-only DuckDB SQL query against stored telemetry tables and evaluation views and tables (`eval_experiments`, `eval_cases`, `eval_results`, `eval_grades`, `eval_steps`, `eval_tags`, `eval_notes`). |
| `export <signal> <id>` | Write one complete stored `trace`, `log`, or `metric` as OTLP JSON to stdout. |
| `import <path> [path...]` | Send OTLP JSON/JSONL files or evaluation inputs (Harbor directories, Inspect `.eval`/SQLite/JSON, Promptfoo SQLite/JSON/JSONL, Parquet, and JSON/JSONL) sequentially to the viewer. |
| `settings` | Inspect or update saved startup settings and live custom redaction rules. |
| `skills` | Print the bundled agent usage guide. |
| `mcp` | Run the stdio MCP server, attaching to a matching local viewer or starting a quiet background viewer automatically. Omit `--endpoint` for autostart. Running viewers also serve Streamable HTTP MCP at `/mcp`. |

For CLI agent workflows and SQL examples, see the [Agent guide](../skills/otel-desktop-viewer/SKILL.md). For MCP tool workflows and inline visuals, see the [MCP plugin skill](../plugins/otel-desktop-viewer/skills/otel/SKILL.md).

## Run the MCP server (`mcp`)

`otel-desktop-viewer mcp [flags]` serves the Model Context Protocol over stdio. Without `--endpoint`, it attaches to a matching running viewer or starts a quiet background viewer (`--open-browser=false`) automatically.

| Option | Default | Behaviour |
| --- | --- | --- |
| `--endpoint <url>` | Omitted | Connect directly to an existing viewer HTTP endpoint and disable autostart. |
| `--db <path>` | Omitted | DuckDB file path for matching or autostarting a viewer (omit for managed sessions). |
| `--host <address>` | Saved or `localhost` | Bind address used when autostarting a local viewer. |
| `--allowed-host <host>` | Omitted | Additional hostname, `.domain` suffix, or IP address allowed in `Host` and `Origin` headers when autostarting a local viewer (repeatable, comma-separated). |
| `--browser-port <port>` | Saved or `8000` | Viewer HTTP port when autostarting a local viewer. |
| `--http <port>` | Saved or `4318` | OTLP HTTP receiver port when autostarting a local viewer. |
| `--grpc <port>` | Saved or `4317` | OTLP gRPC receiver port when autostarting a local viewer. |

Running viewers also expose the same MCP tools over Streamable HTTP at `http://<host>:<browser-port>/mcp`.

## Set addresses and browser behaviour

| Option | Default | Behaviour |
| --- | --- | --- |
| `--host <address>` | `localhost` | Hostname or IP address for the viewer HTTP server and both OTLP receivers. |
| `--allowed-host <host>` | Omitted | Additional hostname, `.domain` suffix (matching the bare domain and subdomains), or IP address allowed in HTTP `Host` and `Origin` headers (repeatable, comma-separated, without scheme or port, CLI-only). Scope leading-dot suffixes to your own domain or tailnet, not broad public TLDs such as `.com`. |
| `--browser-port <port>` | `8000` | Web UI, viewer API, and Streamable HTTP MCP (`/mcp`) port. |
| `--http <port>` | `4318` | OTLP HTTP receiver port. |
| `--grpc <port>` | `4317` | OTLP gRPC receiver port. |
| `--open-browser=<bool>` | `true` | Open the web UI or desktop window after startup. `--open-browser=false` (or disabling **Open window on startup** in `Settings > Startup`) keeps the collector running in the background or desktop tray without opening a window immediately. |

Loopback hosts (`localhost`, `*.localhost`, `127.0.0.1`, `[::1]`) and explicit
non-wildcard `--host` addresses are always allowed. Wildcard binds (`0.0.0.0`,
`::`) also allow direct IP addresses for container, pod, and LAN access while
continuing to reject unconfigured domain names. Pass `--allowed-host` when
serving behind a custom hostname, reverse proxy, or Tailscale domain:

```sh
otel-desktop-viewer --host 0.0.0.0 --allowed-host otel.internal --allowed-host .ts.net
```

In the desktop app, closing the window keeps the bundled collector running in the menu bar or system tray (where supported), with menu actions to reopen the window, open the viewer in a browser, open Settings, restart the viewer, or quit.

Application exporters use the OTLP addresses. See [SDK configuration](sdk-configuration.md).
Client commands use `--endpoint` with the viewer HTTP address.

## Choose storage and retention

| Option | Default | Behaviour |
| --- | --- | --- |
| `--db <path>` | Omitted | Open a specific DuckDB file outside managed sessions. Without this option, the viewer persists managed sessions in your OS app-data directory (starting with `current.duckdb`). |
| `--db-max-size <size>` | `2GB` | Set the size threshold for automatic deletion of the oldest telemetry, or `0` to disable automatic deletion. |
| `--db-max-memory <size>` | 25% of host RAM (`1GB` to `8GB`) | Cap DuckDB working memory for queries and ingestion, minimum `128MB` (falls back to `2GB` if host RAM cannot be queried). |

To save telemetry with a custom threshold:

```sh
otel-desktop-viewer --db ./telemetry.duckdb --db-max-size 4GB
```

Reuse the file on later runs to read and add telemetry. Relative paths use the
working directory. See [Database upgrades](database-upgrades.md) before opening
the file with a different viewer version.

Sizes accept non-negative whole numbers with optional, case-insensitive `B`,
`KB`, `MB`, `GB` or `TB` suffixes. Units use powers of 1024, and a bare number means bytes.

With a nonzero threshold, the viewer checks store size every 30 seconds. Usage can
exceed the threshold. The `--db-max-size` measurement covers telemetry storage on
disk, while `--db-max-memory` caps DuckDB working memory in RAM (configurable via
the CLI flag, `otel-desktop-viewer settings --db-max-memory`, or `Settings > Startup`).

## Observe the viewer

| Option | Default | Behaviour |
| --- | --- | --- |
| `--self-telemetry-endpoint <url>` | Omitted | Send the viewer's own traces and metrics to a separate OTLP/gRPC receiver. Omit to keep self-telemetry off. |

Start a monitoring viewer in one terminal:

```sh
otel-desktop-viewer --browser-port 8001 --http 4328 --grpc 4327
```

In another terminal, start the viewer to observe:

```sh
otel-desktop-viewer --self-telemetry-endpoint http://localhost:4327
```

The monitoring UI is at `http://localhost:8001`, and the observed viewer's UI is at
`http://localhost:8000`. Stop the observed viewer and wait for it to exit before
stopping the monitoring viewer.

## Add custom redaction rules

| Option | Default | Behaviour |
| --- | --- | --- |
| `--redact-key-pattern <regex>` | Omitted | Mask the entire value of any matching attribute or map key. Repeat the option to add multiple Go regular expressions on top of built-in and saved rules. |
| `--redact-value-pattern <regex>` | Omitted | Mask matching substrings inside string values, log bodies and status messages. Repeat the option to add multiple Go regular expressions on top of built-in and saved rules. |

Custom patterns layer onto the built-in policy in [Secret redaction](secret-redaction.md)
and reject expressions that match empty text (such as `.*`). Use
`otel-desktop-viewer settings` to inspect or update saved rules in a running
viewer.
