# Command-line options

`otel-desktop-viewer [flags]` starts the server in the foreground.

Client commands such as `query`, `traces` and `logs` connect to a running viewer
and have their own options. The [Agent guide](../skills/otel-desktop-viewer/SKILL.md)
covers client commands and process management.

Use `--help` (`-h`) for command help, or `--version` (`-v`) on the root command:

```sh
otel-desktop-viewer --help
otel-desktop-viewer query --help
otel-desktop-viewer --version
```

## Set addresses and browser behaviour

| Option | Default | Behaviour |
| --- | --- | --- |
| `--host <address>` | `localhost` | Hostname or IP address for the viewer HTTP server and both OTLP receivers. |
| `--browser-port <port>` | `8000` | Web UI and viewer API port. |
| `--http <port>` | `4318` | OTLP HTTP receiver port. |
| `--grpc <port>` | `4317` | OTLP gRPC receiver port. |
| `--open-browser=<bool>` | `true` | Open the web UI after startup. `--open-browser=false` leaves it available without opening a browser. |

Application exporters use the OTLP addresses; see [SDK configuration](sdk-configuration.md).
Client commands use `--endpoint` with the viewer HTTP address.

## Choose storage and retention

| Option | Default | Behaviour |
| --- | --- | --- |
| `--db <path>` | Omitted | Open a specific DuckDB file outside managed sessions. Without this option, the viewer persists managed sessions in your OS app-data directory (starting with `current.duckdb`). |
| `--db-max-size <size>` | `2GB` | Set the size threshold for automatic deletion of the oldest telemetry; `0` disables automatic deletion. |
| `--db-max-memory <size>` | 25% of host RAM (`1GB` to `8GB`) | Cap DuckDB working memory for queries and ingestion, minimum `128MB` (falls back to `2GB` if host RAM cannot be queried). |

To save telemetry with a custom threshold:

```sh
otel-desktop-viewer --db ./telemetry.duckdb --db-max-size 4GB
```

Reuse the file on later runs to read and add telemetry. Relative paths use the
working directory. See [Database upgrades](database-upgrades.md) before opening
the file with a different viewer version.

Sizes accept non-negative whole numbers with optional, case-insensitive `B`,
`KB`, `MB`, `GB` or `TB` suffixes. Units use powers of 1024; a bare number means bytes.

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

The monitoring UI is at `http://localhost:8001`; the observed viewer's UI is at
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
