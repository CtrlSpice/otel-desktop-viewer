<h1 style="display: flex; align-items: center; gap: 12px;">
  <img src="assets/lulu/lulu-telescope-loop.gif" alt="Lulu, a pink pixel-art axolotl peering through a telescope" width="56" style="display: inline-block; flex-shrink: 0; margin: 0; vertical-align: middle; image-rendering: pixelated;">
  otel-desktop-viewer
</h1>

`otel-desktop-viewer` is a friendly OpenTelemetry desktop app for traces, metrics, and logs, built for humans and coding agents. It packages an OpenTelemetry Collector, DuckDB, a desktop interface, a queryable CLI, evaluation run analysis, and a built-in Model Context Protocol (MCP) server into one local install.

<p>
  <a href="docs/screenshots/home.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/home-preview.png"><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/home-light-preview.png"><img src="docs/screenshots/home-preview.png" width="100%" alt="Home: service activity bubbles, topology map, and correlated telemetry. Open the full-size screenshot."></picture></a>
  <br>
  <sub><strong>Home</strong> · Service activity bubbles, topology map, and correlated telemetry</sub>
</p>
<p>
  <a href="docs/screenshots/traces.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/traces-preview.png"><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/traces-light-preview.png"><img src="docs/screenshots/traces-preview.png" width="49%" alt="Traces: multi-service agent waterfall with nested attributes and span events. Open the full-size screenshot."></picture></a>&nbsp;&nbsp;<a href="docs/screenshots/metrics.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/metrics-preview.png"><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/metrics-light-preview.png"><img src="docs/screenshots/metrics-preview.png" width="49%" alt="Metrics: exponential histogram latency heatmap, percentile curves, series, and datapoints. Open the full-size screenshot."></picture></a>
  <br>
  <sub><strong>Traces</strong> · Agent waterfall, nested attributes, and events &nbsp;|&nbsp; <strong>Metrics</strong> · Latency heatmap, percentiles, and datapoints</sub>
</p>
<p>
  <a href="docs/screenshots/logs.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/logs-preview.png"><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/logs-light-preview.png"><img src="docs/screenshots/logs-preview.png" width="49%" alt="Logs: severity overview, structured log stream, trace context, and expanded retry details. Open the full-size screenshot."></picture></a>&nbsp;&nbsp;<a href="docs/screenshots/evals.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/evals-preview.png"><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/evals-light-preview.png"><img src="docs/screenshots/evals-preview.png" width="49%" alt="Evals: log-scale cost-versus-pass Pareto frontier, case step barcodes, and trial grading details. Open the full-size screenshot."></picture></a>
  <br>
  <sub><strong>Logs</strong> · Severity overview, trace context, and retries &nbsp;|&nbsp; <strong>Evals</strong> · Cost-versus-pass Pareto, barcodes, and trials</sub>
</p>

## 1. Install the viewer

### Desktop app

Download the latest desktop installer from [GitHub Releases](https://github.com/CtrlSpice/otel-desktop-viewer/releases/latest):

| Platform | Architecture | Installer |
| --- | --- | --- |
| macOS | Apple Silicon | `OTel-Desktop-Viewer-*-mac-arm64.dmg` (or Homebrew Cask below) |
| Windows | x64 | `OTel-Desktop-Viewer-Setup-*-windows-x64.exe` |
| Linux | x86_64, arm64 | `OTel-Desktop-Viewer-*.AppImage` |

On macOS Apple Silicon, **Homebrew Cask** installs both **OTel Desktop Viewer.app** and the `otel-desktop-viewer` CLI binary (on Linux it installs the CLI binary):

```bash
brew tap ctrlspice/otel-desktop-viewer
brew install --cask otel-desktop-viewer
```

### CLI and container options

<details>
<summary><img src="https://cdn.simpleicons.org/github/888888" width="16" height="16" alt="" style="display: inline-block; vertical-align: middle; margin: 0;"> GitHub Releases (CLI binaries)</summary>

Download the latest CLI archive for your platform:

| Platform | Architecture | Download |
| --- | --- | --- |
| macOS | Apple Silicon | [tar.gz](https://github.com/CtrlSpice/otel-desktop-viewer/releases/latest/download/otel-desktop-viewer_darwin_arm64.tar.gz) |
| Linux | x86_64 | [tar.gz](https://github.com/CtrlSpice/otel-desktop-viewer/releases/latest/download/otel-desktop-viewer_linux_amd64.tar.gz) |
| Linux | arm64 | [tar.gz](https://github.com/CtrlSpice/otel-desktop-viewer/releases/latest/download/otel-desktop-viewer_linux_arm64.tar.gz) |
| Windows | x86_64 | [zip](https://github.com/CtrlSpice/otel-desktop-viewer/releases/latest/download/otel-desktop-viewer_windows_amd64.zip) |

See [Releases](https://github.com/CtrlSpice/otel-desktop-viewer/releases) for release notes and older versions. Linux binaries require glibc 2.35 or newer.

Extract the downloaded archive, then open a terminal in the extracted directory.
On macOS/Linux, run `./otel-desktop-viewer`, and in Windows PowerShell run
`.\otel-desktop-viewer.exe`. Use that local path in place of
`otel-desktop-viewer` in the examples below.

</details>

<details>
<summary><img src="https://cdn.simpleicons.org/docker/2496ED" width="16" height="16" alt="" style="display: inline-block; vertical-align: middle; margin: 0;"> Docker</summary>

```sh
docker run -p 8000:8000 -p 4317:4317 -p 4318:4318 ghcr.io/ctrlspice/otel-desktop-viewer:latest
```

See the [Docker guide](docs/docker-guide.md) for ports, persistent storage, Docker Compose and image options.

</details>

<details>
<summary><img src="https://cdn.simpleicons.org/go/00ADD8" width="16" height="16" alt="" style="display: inline-block; vertical-align: middle; margin: 0;"> <code>go install</code></summary>

Building the current source requires Go 1.26 and CGO. DuckDB 2 is statically
linked into the executable; a separate DuckDB installation is not required.

```bash
go version
go env CGO_ENABLED   # should print 1
gcc --version        # or cc --version
```

**On Windows**: Use a MinGW64 GCC toolchain compatible with DuckDB's prebuilt
static library. CI uses `C:\mingw64\bin`. Put the compatible toolchain first in
`PATH` and verify which compiler CGO will find. For that installation, in PowerShell:

```powershell
$env:PATH = "C:\mingw64\bin;$env:PATH"
(Get-Command gcc).Source
gcc --version
g++ --version
```

See the [Contributor guide](docs/CONTRIBUTING.md#run-locally) to run from a
checkout. Prebuilt release binaries do not need a compiler.

**On Linux/macOS**: the checks above are sufficient.

`@latest` resolves to the newest **stable** tag on the Go module proxy, not an alpha or beta release. Pin a version such as `@v0.10.1`, or use a [GitHub Release](https://github.com/CtrlSpice/otel-desktop-viewer/releases) binary to avoid compiling locally.

```bash
# install the CLI tool
go install github.com/CtrlSpice/otel-desktop-viewer@latest

# run it!
$(go env GOPATH)/bin/otel-desktop-viewer

# if you have $GOPATH/bin added to your $PATH you can call it directly!
otel-desktop-viewer

# if not you can add it to your $PATH by running this or adding it to
# your startup script (usually ~/.bashrc or ~/.zshrc)
export PATH="$(go env GOPATH)/bin:$PATH"
```

</details>

<details>
<summary><img src="https://cdn.simpleicons.org/debian/A81D33" width="16" height="16" alt="" style="display: inline-block; vertical-align: middle; margin: 0;"> <img src="https://cdn.simpleicons.org/fedora/51A2DA" width="16" height="16" alt="" style="display: inline-block; vertical-align: middle; margin: 0;"> apt / dnf</summary>

Stable releases include `.deb` and `.rpm` packages on [GemFury](https://gemfury.com/).

**Debian / Ubuntu:**

```bash
curl -fsSL https://apt.fury.io/ctrlspice/gpg.key | sudo gpg --dearmor -o /usr/share/keyrings/fury.gpg
echo "deb [signed-by=/usr/share/keyrings/fury.gpg] https://apt.fury.io/ctrlspice/ * *" \
  | sudo tee /etc/apt/sources.list.d/fury.list
sudo apt update
sudo apt install otel-desktop-viewer
```

**Fedora / RHEL:**

```bash
sudo tee /etc/yum.repos.d/fury.repo <<EOF
[fury]
name=Gemfury Repo
baseurl=https://yum.fury.io/ctrlspice/
enabled=1
gpgcheck=0
EOF
sudo dnf install otel-desktop-viewer
```

</details>

## 2. Configure your exporter

Your application needs OpenTelemetry instrumentation and an OTLP exporter. If its SDK supports environment variables, choose one of the following configurations before starting the application.

For OTLP over HTTP:

```sh
export OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318
export OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf
```

For OTLP over gRPC:

```sh
export OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317
export OTEL_EXPORTER_OTLP_PROTOCOL=grpc
```

See [SDK configuration](docs/sdk-configuration.md) for more options and examples.

## 3. Start the viewer

Launch **OTel Desktop Viewer** from Applications (macOS), the Start menu (Windows), or your AppImage (Linux). Where a menu bar or system tray is available, closing the window leaves the bundled collector running in the background so you can reopen the window, open the viewer in a browser, open Settings, restart the viewer, or quit from the tray icon. Turn off **Open window on startup** in `Settings > Startup` (or pass `--open-browser=false`) to start quietly in the background without opening a window.

You can also start the CLI directly from a terminal, which opens your browser at `http://localhost:8000`:

```sh
otel-desktop-viewer
```

By default, the viewer stores persistent managed sessions in your app-data directory (starting with `current.duckdb`, a `2GB` disk retention cap, and a DuckDB working memory limit of 25% of host RAM clamped between `1GB` and `8GB`, or `2GB` if unknown) and receives OTLP on `localhost:4317` (gRPC) and `localhost:4318` (HTTP). Pass `--db-max-memory` (minimum `128MB`), run `otel-desktop-viewer settings --db-max-memory`, or open `Settings > Startup` to adjust the memory limit.

Use the session switcher in the toolbar to switch captures or start a new one. Pass `--db` to open a specific DuckDB file outside managed sessions:

```sh
otel-desktop-viewer --db ./telemetry.duckdb
```

## 4. Use the viewer

### 🧑‍💻 For humans

Open the desktop app (or <http://localhost:8000> when running the CLI) to view telemetry as it arrives from your application, or drop OTLP JSON files or evaluation runs (Harbor folders, Inspect `.eval` archives, Promptfoo files, Parquet, or JSON and JSONL) onto the window to inspect saved data.

**Cross-signal correlation**

<p><a href="docs/screenshots/walkthrough-correlation.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/walkthrough-correlation.png"><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/walkthrough-correlation-light.png"><img src="docs/screenshots/walkthrough-correlation.png" width="100%" alt="Annotated checkout trace waterfall showing three timed-out payment retries, centered timeline markers, span events, and the correlated ERROR log."></picture></a></p>

<p><em>Trace retry spans, timeline markers, span events, and correlated error logs in one view.</em></p>

**Evaluation comparison**

<p><a href="docs/screenshots/walkthrough-evals.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/walkthrough-evals.png"><source media="(prefers-color-scheme: light)" srcset="docs/screenshots/walkthrough-evals-light.png"><img src="docs/screenshots/walkthrough-evals.png" width="100%" alt="Annotated Evals comparison view showing the log-scale Pareto frontier, multi-run step barcodes, and side-by-side Pass versus Fail trial outputs."></picture></a></p>

<p><em>Compare runs on the cost-versus-pass Pareto frontier and drill into failing trials and grader explanations.</em></p>

### 🤖 For agents

Connect an MCP client directly to the built-in Model Context Protocol server over stdio (`otel-desktop-viewer mcp`, which attaches to a matching local viewer or starts a quiet background viewer automatically) or over Streamable HTTP at <http://localhost:8000/mcp>:

```sh
otel-desktop-viewer mcp
```

The MCP server exposes 10 read-only telemetry tools (`discover_telemetry`, `search_traces`, `get_trace`, `search_logs`, `get_log`, `search_metrics`, `get_metric`, `search_evals`, `get_eval`, and `query_telemetry`) plus `draw_telemetry` for live DuckDB-backed inline visuals in hosts that advertise MCP Apps UI support (`io.modelcontextprotocol/ui`). See the [MCP plugin skill](plugins/otel-desktop-viewer/skills/otel/SKILL.md) for the recommended tool workflow.

Agents can also inspect stored telemetry through the CLI:

1. Read CLI help for available commands and options:

   ```sh
   otel-desktop-viewer --help
   otel-desktop-viewer query --help
   ```

2. Read the bundled CLI agent guide (also served at <http://localhost:8000/llms.txt> while the viewer is running):

   ```sh
   otel-desktop-viewer skills
   ```

3. **Optional:** Install the [CLI agent skill](skills/otel-desktop-viewer/SKILL.md):

   ```sh
   npx skills add CtrlSpice/otel-desktop-viewer --skill otel-desktop-viewer
   ```

## 5. Learn more

- [Command-line options](docs/command-line-options.md): viewer flags, defaults, storage and ports.
- [Telemetry files](docs/telemetry-files.md): OTLP JSON and evaluation run imports and downloads.
- [Database upgrades](docs/database-upgrades.md): compatibility and migrations.
- [Secret redaction](docs/secret-redaction.md): masking rules, coverage and limits.
- [All documentation](docs/README.md).

## What's with the axolotl?

<img src="assets/lulu/lulu-and-crab.gif" alt="An orange crab raises his claws for uppies. Lulu squats to pick him up, lifts him to the telescope, then sets him down for head pats before he scuttles away with hearts." width="336">

Her name is **Lulu**. She is very pink, and I love her. She's been our [mascot](assets/lulu/README.md) since 2023, back when I really wanted to call the app AxolOtel. Now, [Lulu](https://github.com/CtrlSpice/lulu) belongs to the people. She's public domain under [CC0](https://github.com/CtrlSpice/lulu/blob/main/LICENSE). The animation is just me playing with pixels. If you have so much as a modicum of artistic or design chops and want to take a crack at her artwork or animation, that would be awesome.

## Contribute

Bug reports and ideas are welcome in GitHub issues, though I only review pull requests for issues we have agreed on first. See the [Contributor guide](docs/CONTRIBUTING.md) and our [Code of Conduct](docs/CODE_OF_CONDUCT.md) before participating.

## Code signing policy

Free code signing provided by [SignPath.io](https://signpath.io), certificate by [SignPath Foundation](https://signpath.org).

- **Committers and reviewers:** [CtrlSpice](https://github.com/CtrlSpice)
- **Approvers:** [CtrlSpice](https://github.com/CtrlSpice)
- **Privacy policy:** This program will not transfer any information to other networked systems unless specifically requested by the user or the person installing or operating it (such as when an external `--self-telemetry-endpoint` is explicitly configured).

## License

Apache 2.0, see LICENSE
