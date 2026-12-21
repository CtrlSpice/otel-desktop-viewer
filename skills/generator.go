package skills

import (
	"fmt"
	"strings"
)

// GeneratedFile represents one rendered skill or reference markdown file relative to the repo root.
type GeneratedFile struct {
	Path    string
	Content string
}

const (
	CLISkillPath     = "skills/otel-desktop-viewer/SKILL.md"
	MCPSkillPath     = "plugins/otel-desktop-viewer/skills/otel/SKILL.md"
	MCPReferencePath = "plugins/otel-desktop-viewer/skills/otel/references/sql-guide.md"
)

const sharedTablesMarkdown = `| Table | Timestamp | Joins and gotchas |
| --- | --- | --- |
| ` + "`spans`" + ` | ` + "`start_time`, `end_time`" + ` | Duration ` + "`end_time - start_time`" + ` (ns). ` + "`status_code`" + `: ` + "`0`" + ` Unset, ` + "`1`" + ` Ok, ` + "`2`" + ` Error. |
| ` + "`logs`" + ` | ` + "`timestamp`" + ` | Join ` + "`trace_id`, `span_id`" + `. ` + "`body`" + ` is ` + "`VARIANT`" + `. |
| ` + "`metrics`" + ` | none | Descriptor (` + "`id`, `name`, `unit`, `metric_type`, `aggregation_temporality`, `service_name`" + `). |
| ` + "`metric_series`" + ` | none | Join ` + "`metric_id = metrics.id`" + ` (no ` + "`service_name`" + `). |
| ` + "`metric_datapoints`" + ` | ` + "`timestamp`" + ` | Join ` + "`series_id = metric_series.id`, `metric_id = metrics.id`" + `. Scalar: ` + "`coalesce(double_value, int_value::double)`" + `. Hist: ` + "`count`, `sum`, `bucket_counts`, `explicit_bounds`" + `. |`

const sharedHelpersMarkdown = `| Helper | Use when |
| --- | --- |
| ` + "`epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint`" + ` | SQL timestamp bounds |
| ` + "`to_timestamp(ts / 1e9)`" + ` | Readable UTC from ns ` + "`ubigint`" + ` |
| ` + "`otel_value_text(attributes['key'])`" + ` | Read attributes or ` + "`logs.body`" + ` |
| ` + "`json_keys(attributes::json)`" + ` | List attribute keys |
| ` + "`otel_value_json(col)` / `otel_value_kind(col)`" + ` | Nested OTel types or kind |
| ` + "`try_cast(otel_value_text(col) as double)`" + ` | Safe numeric cast |`

const sharedCoreRulesMarkdown = `- **Metrics vs spans:** Use metric counters and histograms (not span counts) for rates, HTTP error shares, and bucketed latency quantiles.
- **Attributes (` + "`--where`" + `):** Repeatable ` + "`key=value`" + ` on ` + "`traces`, `logs`, `metrics`, and `metric`" + ` (prefixes ` + "`span.`/`log.`/`datapoint.`/`resource.`/`scope.`" + `, unprefixed checks primary or ` + "`resource`" + `).
- **Time windows:** Search/discovery default to 1h from ` + "`now`" + ` (` + "`logs --trace-id/--span-id`" + ` default to all time). Use ` + "`--anchor latest --since 5m`" + ` for current rates, ` + "`--anchor latest-1h --since 5m`" + ` or ` + "`--end <time> --since 5m`" + ` for shifted windows (plus ` + "`--start`" + ` + ` + "`--since`" + `, ` + "`--all-time`" + `, single-sided ` + "`--start`" + ` or ` + "`--end`" + ` (both inclusive)). ` + "`metric --view`" + ` counts counter increases in ` + "`[start, end]`" + `. ` + "`query`" + ` bounds time in SQL.
- **Buckets and limits:** ` + "`--step <dur>`" + ` buckets ` + "`metric`" + ` or ` + "`logs`" + ` (multi-bucket ` + "`metric`" + ` adds ` + "`PEAKS`" + `). On ` + "`--limit`" + ` cutoffs, narrow filters or raise ` + "`--limit`" + `. Use ` + "`attributes keys`" + ` and ` + "`attributes values <key>`" + ` for keys, kinds, and counts.`

const sharedEvalsGuidance = "`evals` returns imported runs across all stored time by default (not in-flight, filter with `--dataset`, `--query`, `--sort`, or time flags). On `evals overview`, `--query` narrows runs only and `--min-runs` drops rarer cases from hardest-cases:"

const sharedEvalsCommands = "```sh\n" +
	"otel-desktop-viewer evals\n" +
	"otel-desktop-viewer evals overview --dataset <dataset> --min-runs 2\n" +
	"otel-desktop-viewer evals errors <run-id>\n" +
	"otel-desktop-viewer evals tag add <tag> --dataset <dataset> --case <case-key>\n" +
	"otel-desktop-viewer evals note \"Triage note\" --run <run-id>\n" +
	"otel-desktop-viewer eval <run-id-1> <run-id-2> --case <case-id>\n" +
	"otel-desktop-viewer eval --step <step-id>\n" +
	"```"

const sharedEvalTablesSentence = "For custom subsets, exclusions, or rollups, use `eval <run-id> --json` or `query` over `eval_experiments`, `eval_cases`, `eval_results`, `eval_grades`, `eval_steps`, `eval_tags`, `eval_notes` (`query 'describe <table>'`)."

const sharedImportSentence = "`import <path>` accepts bare-row or envelope JSON/JSONL, Parquet, Promptfoo SQLite/JSON/JSONL, Inspect `.eval`/SQLite/JSON, and Harbor directories or trial/trajectory JSON."

const sharedTraceLookupExample = "```sh\n" +
	"otel-desktop-viewer query \"\n" +
	"select trace_id_wire(s.trace_id) as trace_id,\n" +
	"       span_id_wire(s.span_id) as span_id, s.service_name, s.name\n" +
	"from spans s\n" +
	"where s.service_name = 'api'\n" +
	"  and s.start_time >= epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint\n" +
	"  and s.start_time <= epoch_ns(timestamptz '2026-10-02T09:00:00Z')::ubigint\n" +
	"  and otel_value_text(s.attributes['http.request.method']) = 'POST'\n" +
	"order by s.start_time desc, s.trace_id, s.span_id\"\n" +
	"```"

const sharedCounterNote = "For cumulative counters (`aggregation_temporality = 2`), use `lag()` per series (handling resets) rather than summing raw values. Use `quantile_cont` (not `approx_quantile`) for exact SQL percentiles."

const sharedCLITable = `| Looking for | List or filter | Inspect |
| --- | --- | --- |
| Rates, quantiles | ` + "`metrics`" + ` (` + "`--name`, `--where`" + `) | ` + "`metric <name> --view`" + ` (` + "`--where`, `--by`, `--step`, `--anchor`, `--since`" + `) |
| Slow/failing traces | ` + "`traces`" + ` (` + "`--name`, `--status`, `--min-duration`, `--where`" + `) | ` + "`trace <traceId>`" + ` (` + "`selfDurationNs`" + `), ` + "`span <spanId>`" + ` |
| Logs, counts | ` + "`logs`" + ` (` + "`--severity`, `--body`, `--trace-id`, `--span-id`, `--where`, `--count`, `--by`, `--step`" + `) | ` + "`log <logRef>`" + ` |
| Evaluation runs | ` + "`evals`" + ` (` + "`--dataset`, `--query`, `--sort`" + `) | ` + "`eval <run-id>`, `evals overview`, `evals errors`" + ` |
| Cross-signal SQL | ` + "`query`" + ` | ` + "`query 'describe <table>'`" + ` |`

const sharedPureSQLAttributeLookup = "```sql\n" +
	"select trace_id_wire(s.trace_id) as trace_id,\n" +
	"       span_id_wire(s.span_id) as span_id, s.service_name, s.name\n" +
	"from spans s\n" +
	"where s.service_name = 'api'\n" +
	"  and s.start_time >= epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint\n" +
	"  and s.start_time <= epoch_ns(timestamptz '2026-10-02T09:00:00Z')::ubigint\n" +
	"  and otel_value_text(s.attributes['http.request.method']) = 'POST'\n" +
	"order by s.start_time desc, s.trace_id, s.span_id\n" +
	"```"

const sharedPureSQLCounterRate = "```sql\n" +
	"with points as (\n" +
	"  select d.series_id,\n" +
	"         coalesce(d.double_value, d.int_value::double) as val,\n" +
	"         lag(coalesce(d.double_value, d.int_value::double)) over (partition by d.series_id order by d.timestamp) as prev\n" +
	"  from metric_datapoints d\n" +
	"  join metrics m on m.id = d.metric_id\n" +
	"  where m.name = 'http.server.request.count' and m.metric_type = 'Sum' and m.aggregation_temporality = 2\n" +
	")\n" +
	"select sum(case when prev is null then 0 when val >= prev then val - prev else val end) as increase\n" +
	"from points\n" +
	"```"

// MCPInstructions returns the compact initialize instructions advertised by the MCP server.
func MCPInstructions() string {
	return strings.TrimSpace(`Inspect stored OpenTelemetry traces, logs, metrics, and evals in DuckDB.
1. Call discover_telemetry first for a latest-anchored 1h overview.
2. Query with query_telemetry (one read-only SELECT, SHOW, or DESCRIBE). Use metric counters (lag() per series for aggregation_temporality = 2) and histograms for rates and quantiles rather than counting spans.
3. Timestamps are ubigint ns (epoch_ns, to_timestamp(ts/1e9)). Attributes/body are VARIANT (otel_value_text). Hex IDs use trace_id_wire and span_id_wire.
4. Keep prose/tables in chat. Call draw_telemetry with exact IDs for visuals. Guides: otel://guide, otel://ir-guide.`)
}

// MCPInstructionsNoUI returns the initialize instructions for clients without MCP Apps UI support.
func MCPInstructionsNoUI() string {
	return strings.TrimSpace(`Inspect stored OpenTelemetry traces, logs, metrics, and evals in DuckDB.
1. Call discover_telemetry first for a latest-anchored 1h overview.
2. Query with query_telemetry (one read-only SELECT, SHOW, or DESCRIBE). Use metric counters (lag() per series for aggregation_temporality = 2) and histograms for rates and quantiles rather than counting spans.
3. Timestamps are ubigint ns (epoch_ns, to_timestamp(ts/1e9)). Attributes/body are VARIANT (otel_value_text). Hex IDs use trace_id_wire and span_id_wire.
4. Keep prose/tables in chat. Guide: otel://guide.`)
}

// MCPGuide returns the MCP-native DuckDB schema and SQL guide served at otel://guide.
func MCPGuide() string {
	return fmt.Sprintf(`# OTel Desktop Viewer MCP SQL Guide

Use `+"`discover_telemetry`"+` first, then run one read-only DuckDB statement per `+"`query_telemetry`"+` call.

## DuckDB tables and helpers

Also available: `+"`events`"+`, `+"`links`"+`, and `+"`exemplars`"+`. Run `+"`describe <table>`"+` for exact columns.

%s

%s

%s

### Span lookup by attribute value

%s

### Cumulative counter increase with reset handling

%s

## Evaluation tables

Imported runs span all stored time (not in-flight). Columns `+"`input`"+`, `+"`output`"+`, `+"`target`"+`, `+"`metadata`"+`, `+"`config`"+`, and `+"`extras`"+` are `+"`VARIANT`"+`. Run `+"`describe <table>`"+` for columns.

| Table | Key columns |
| --- | --- |
| `+"`eval_experiments`"+` | `+"`id`, `evaluation`, `name`, `model`, `agent`, `prompt_variant`, `observed_timestamp`, `duration`, `total_tokens`, `cost`"+` |
| `+"`eval_cases`"+` | `+"`experiment_id`, `id`, `source_case_id`, `ordinal`, `name`, `input`, `target`, `metadata`"+` |
| `+"`eval_results`"+` | `+"`experiment_id`, `id`, `case_id`, `repeat_index`, `status`, `error_message`, `output`, `duration`, `total_tokens`, `cost`"+` |
| `+"`eval_grades`"+` | `+"`experiment_id`, `target_kind`, `result_id`, `case_id`, `name`, `grader`, `passed`, `score`, `explanation`"+` |
| `+"`eval_steps`"+` | `+"`experiment_id`, `result_id`, `case_id`, `id`, `parent_step_id`, `step_order`, `kind`, `name`, `status`, `total_tokens`, `cost`"+` |
| `+"`eval_tags`"+` | `+"`scope_kind` (`'experiment'` or `'case'`), `evaluation`, `scope_key`, `tag`, `created_at`"+` |
| `+"`eval_notes`"+` | `+"`scope_kind` (`'experiment'` or `'case'`), `evaluation`, `scope_key`, `note`, `updated_at`"+` |
`,
		sharedTablesMarkdown,
		sharedHelpersMarkdown,
		sharedCounterNote,
		sharedPureSQLAttributeLookup,
		sharedPureSQLCounterRate,
	)
}

// RenderSkills renders the full CLI skill, lean MCP skill, and on-demand MCP reference from shared fragments.
func RenderSkills() []GeneratedFile {
	return []GeneratedFile{
		{Path: CLISkillPath, Content: renderCLISkill()},
		{Path: MCPSkillPath, Content: renderMCPSkill()},
		{Path: MCPReferencePath, Content: renderMCPReference()},
	}
}

func renderCLISkill() string {
	return fmt.Sprintf(`---
name: otel-desktop-viewer
description: Inspect stored OpenTelemetry traces, logs, metrics, and evaluation runs with the OTel Desktop Viewer CLI, read-only SQL, and OTLP JSON.
---

# Inspect telemetry using OTel Desktop Viewer

Run `+"`--help`"+` or `+"`<cmd> --help`"+` for flags. Use exact names and refs returned by commands.

## Start here

1. `+"`otel-desktop-viewer stats`"+` for counts, latest timestamps, and rejections.
2. `+"`otel-desktop-viewer services --all-time`"+` for service names and `+"`serviceIdentity`"+`.

%s

## Core rules

%s

## Read-only SQL

`+"`query`"+` runs one read-only DuckDB query and emits 32-hex `+"`trace_id`"+` (`+"`span_id_wire(span_id)`"+` for span IDs).

%s

%s

%s

### Record lookup by attribute value

%s

## Evaluation runs

%s

%s

%s

%s

## Lifecycle, transfer, and settings

- Reuse the running viewer and leave it up. Start only if asked, then stop and wait for exit.
- `+"`export <trace|log|metric> <id>`"+`, `+"`import <path>`"+` (async, retries can duplicate), `+"`settings`"+`, `+"`mcp`"+` (auto-starts a local viewer over stdio), schemas at `+"`/openrpc/index.json`"+`, `+"`/openrpc.json`"+`, `+"`/openapi.json`"+`.
`,
		sharedCLITable,
		sharedCoreRulesMarkdown,
		sharedTablesMarkdown,
		sharedHelpersMarkdown,
		sharedCounterNote,
		sharedTraceLookupExample,
		sharedEvalsGuidance,
		sharedEvalsCommands,
		sharedEvalTablesSentence,
		sharedImportSentence,
	)
}

func renderMCPSkill() string {
	return strings.TrimSpace(`---
name: otel
description: Inspect stored OpenTelemetry traces, logs, metrics, and evaluation runs with OTel Desktop Viewer MCP tools and render deterministic inline visuals via draw_telemetry.
---

# Inspect and draw telemetry with OTel Desktop Viewer

## Start here

1. Call `+"`discover_telemetry`"+` first. It anchors a shared 1h window at the latest stored telemetry and returns totals, earliest to latest bounds, services, recent traces, error logs with trace links, metrics, and eval runs.
2. Pass optional `+"`serviceName`"+`, `+"`signals`"+` (`+"`traces`, `logs`, `metrics`, `evals`"+`), `+"`startTime`"+`, `+"`endTime`"+`, `+"`limit`"+`, or `+"`errorsOnly: true`"+` to narrow scope.

## Read-only SQL (`+"`query_telemetry`"+`)

Run one read-only DuckDB `+"`SELECT`"+`, `+"`SHOW`"+`, or `+"`DESCRIBE`"+` statement per call (default limit 25, max 500, 10s timeout, 64 KiB cap).

- Core tables: `+"`spans`, `logs`, `metrics`, `metric_series`, `metric_datapoints`, `events`, `links`, `exemplars`"+`.
- Eval tables: `+"`eval_experiments`, `eval_cases`, `eval_results`, `eval_grades`, `eval_steps`, `eval_tags`, `eval_notes`"+`.
- Wire IDs: `+"`trace_id_wire(trace_id)`"+` and `+"`span_id_wire(span_id)`"+`.
- VARIANT attributes and `+"`logs.body`"+`: `+"`otel_value_text(attributes['key'])`"+`, `+"`json_keys(attributes::json)`"+`, `+"`try_cast(otel_value_text(col) as double)`"+`.
- Timestamps (`+"`ubigint`"+` ns): `+"`epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint`"+` and `+"`to_timestamp(ts / 1e9)`"+`.
- Metrics vs spans: use metric counters (`+"`lag()`"+` for cumulative temporality 2) and histograms for rates and quantiles rather than counting spans.

## Inline visuals (`+"`draw_telemetry`"+`)

Keep prose, log excerpts, and Markdown tables in chat. Call `+"`draw_telemetry`"+` (`+"`version: 1`, `mode: \"stack\" | \"tabs\"`"+`) with exact IDs from `+"`discover_telemetry`"+` or `+"`query_telemetry`"+`:

- `+"`overview_bubble`"+`: `+"`ref: {\"signal\": \"home\"|\"traces\"|\"logs\"|\"metrics\", \"serviceName\"?, \"startTime\"?, \"endTime\"?}`"+`
- `+"`service_map`"+`: `+"`ref: {\"serviceName\"?, \"startTime\"?, \"endTime\"?, \"maxNodes\"?}`"+`, `+"`overlay: {\"focusService\"?, \"orientation\"?: \"lr\"|\"tb\"}`"+`
- `+"`trace_waterfall`"+`: `+"`ref: {\"traceId\": \"<32-hex>\", \"includeLogs\"?: true}`"+`, `+"`overlay: {\"focusSpanId\"?, \"highlightSpanIds\"?, \"fields\"?}`"+`
- `+"`metric_chart`"+`: `+"`ref: {\"metricRef\": \"<uuid>\", \"startTime\"?, \"endTime\"?, \"seriesRefs\"?}`"+`, `+"`overlay: {\"view\"?: \"values\"|\"rate\"|\"heatmap\"|\"histogram\"}`"+`
- `+"`eval_pareto`"+`: `+"`ref: {\"datasets\"?, \"startTime\"?, \"endTime\"?, \"runIds\"?, \"limit\"?}`"+`, `+"`overlay: {\"yMetric\"?, \"xMetric\"?, \"xScaleMode\"?, \"highlightRunIds\"?, \"baseRunId\"?}`"+`
- `+"`eval_run_tree`"+`: `+"`ref: {\"baseRunId\": \"<uuid>\", \"compareRunIds\"?}`"+`, `+"`overlay: {\"failedOnly\"?, \"outcomes\"?, \"focusCaseId\"?}`"+`
- `+"`eval_step_chart`"+`: `+"`ref: {\"runIds\": [\"<uuid>\"], \"caseId\": \"<case-id>\"}`"+`, `+"`overlay: {\"metric\"?: \"tokens\"|\"cost\", \"activeStepIndex\"?}`"+`

## Deep references

- Read `+"`otel://guide`"+` (or `+"`references/sql-guide.md`"+`) for table joins, cumulative counter `+"`lag()`"+` SQL, and `+"`eval_*`"+` schemas.
- Read `+"`otel://ir-guide`"+` for full `+"`draw_telemetry`"+` JSON examples.`) + "\n"
}

func renderMCPReference() string {
	return MCPGuide()
}
