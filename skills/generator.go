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
	CLISkillPath       = "skills/otel-desktop-viewer/SKILL.md"
	MCPSkillPath       = "plugins/otel-desktop-viewer/skills/otel/SKILL.md"
	MCPReferencePath   = "plugins/otel-desktop-viewer/skills/otel/references/sql-guide.md"
	MCPIRReferencePath = "plugins/otel-desktop-viewer/skills/otel/references/ir-guide.md"
)

const sharedTablesMarkdown = `| Table | Timestamp | Joins and gotchas |
| --- | --- | --- |
| ` + "`spans`" + ` | ` + "`start_time`, `end_time`" + ` | Duration ` + "`end_time - start_time`" + ` (ns). ` + "`status_code`" + `: ` + "`0`" + ` Unset, ` + "`1`" + ` Ok, ` + "`2`" + ` Error. ` + "`trace_id`" + ` auto-renders hex only when aliased ` + "`trace_id`" + ` (use ` + "`trace_id_wire`/`span_id_wire`" + `). |
| ` + "`logs`" + ` | ` + "`coalesce(nullif(timestamp, 0), observed_timestamp)`" + ` | ` + "`severity_number >= 17`" + ` is Error. Filter ` + "`trace_id`" + ` directly on ` + "`logs`" + ` to keep spanless logs. ` + "`body`" + ` is ` + "`VARIANT`" + `. |
| ` + "`metrics`" + ` | none | Descriptor (` + "`id`, `name`, `unit`, `metric_type`, `aggregation_temporality`, `is_monotonic`, `service_name`" + `). |
| ` + "`metric_series`" + ` | none | Join ` + "`metric_id = metrics.id`" + ` (no ` + "`service_name`" + `). |
| ` + "`metric_datapoints`" + ` | ` + "`timestamp`" + ` | Join ` + "`series_id = metric_series.id`, `metric_id = metrics.id`" + `. Scalar: ` + "`coalesce(double_value, int_value::double)`" + `. Hist: ` + "`count`, `sum`, `bucket_counts`, `explicit_bounds`" + `. ExpHist: ` + "`scale`, `zero_count`, `positive_bucket_offset`, `positive_bucket_counts`" + `. |`

const sharedHelpersMarkdown = `| Helper | Use when |
| --- | --- |
| ` + "`epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint`" + ` | SQL timestamp bounds |
| ` + "`to_timestamp(ts / 1e9)`" + ` | Readable UTC from ns ` + "`ubigint`" + ` |
| ` + "`trace_id_wire(trace_id)` / `span_id_wire(span_id)`" + ` | Wire hex for ` + "`SELECT`" + `, visuals, and 16-hex ` + "`WHERE`" + ` filters |
| ` + "`otel_value_text(attributes['key'])`" + ` | Read record attributes, ` + "`resource.attributes['key']`" + `, or ` + "`logs.body`" + ` |
| ` + "`json_keys(attributes::json)`" + ` | List keys on map/object columns (check ` + "`otel_value_kind(col) = 'map'`" + ` on mixed ` + "`eval_*`" + ` values) |
| ` + "`otel_value_json(col)` / `otel_value_kind(col)`" + ` | Nested OTel types or kind |
| ` + "`try_cast(otel_value_text(col) as double)`" + ` | Safe numeric cast |
| ` + "`histogram_quantile(q, explicit_bounds, bucket_counts)`" + ` | Linear quantile on explicit-bound histograms (matches viewer quantiles) |`

const sharedCoreRulesMarkdown = `- **Metrics vs spans:** Use metric counters and histograms (not span counts) for rates, HTTP error shares, and bucketed latency quantiles.
- **Attributes (` + "`--where`" + `):** Repeatable ` + "`key=value`" + ` on ` + "`traces`, `logs`, `metrics`, and `metric`" + ` (prefixes ` + "`span.`/`log.`/`datapoint.`/`resource.`/`scope.`" + `, unprefixed checks primary or ` + "`resource`" + `).
- **Time windows:** Search/discovery default to 1h from ` + "`now`" + ` (` + "`logs --trace-id/--span-id`" + ` default to all time). Use ` + "`--anchor latest --since 5m`" + ` for current rates, ` + "`--anchor latest-1h --since 5m`" + ` or ` + "`--end <time> --since 5m`" + ` for shifted windows (plus ` + "`--start`" + ` + ` + "`--since`" + `, ` + "`--all-time`" + `, single-sided ` + "`--start`" + ` or ` + "`--end`" + ` (both inclusive)). ` + "`metric`" + ` counts counter increases in ` + "`[start, end]`" + `. ` + "`query`" + ` bounds time in SQL.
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

const sharedCounterNote = "For monotonic cumulative counters (`metric_type = 'Sum'`, `aggregation_temporality = 2`, `is_monotonic = true`), run `lag()` per `series_id` before filtering the outer window so boundary deltas stay intact, and treat `val < prev` as a reset. Delta counters (`aggregation_temporality = 1`) use `sum(val)`. For histograms, diff cumulative `bucket_counts`/`sum`/`count` per `series_id` with `coalesce(diff_bucket_vectors(curr, prev), curr)` on reset and compute quantiles with `histogram_quantile(q, explicit_bounds, bucket_counts)` (`sum / count` is the mean, `ExponentialHistogram` leaves `bucket_counts` null and uses `positive_bucket_counts`). Use `quantile_cont` (not `approx_quantile`) only on unbucketed scalar rows (`spans`, `eval_results`), never `quantile_cont(sum / count)`."

const sharedCLITable = `| Looking for | List or filter | Inspect |
| --- | --- | --- |
| Rates, quantiles | ` + "`metrics`" + ` (` + "`--name`, `--where`" + `) | ` + "`metric <name>`" + ` (` + "`--where`, `--by`, `--step`, `--anchor`, `--since`, `--metadata`" + `) |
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
	"         d.timestamp,\n" +
	"         coalesce(d.double_value, d.int_value::double) as val,\n" +
	"         lag(coalesce(d.double_value, d.int_value::double)) over (partition by d.series_id order by d.timestamp) as prev\n" +
	"  from metric_datapoints d\n" +
	"  join metrics m on m.id = d.metric_id\n" +
	"  where m.name = 'http.server.request.count'\n" +
	"    and m.metric_type = 'Sum'\n" +
	"    and m.aggregation_temporality = 2\n" +
	"    and m.is_monotonic = true\n" +
	")\n" +
	"select sum(case when prev is null then 0 when val >= prev then val - prev else val end) as increase\n" +
	"from points\n" +
	"-- add outer window filter here so lag() keeps the prior scrape\n" +
	"```"

// MCPInstructions returns the compact initialize instructions advertised by the MCP server.
func MCPInstructions() string {
	return strings.TrimSpace(`Inspect stored OpenTelemetry traces, logs, metrics, and evals in DuckDB.
1. Start with discover_telemetry (overview, services, connections, attributeKeys, attributeValues). Broad searches default to 1h at latest, evals all time.
2. Prefer structured tools first: search_traces/get_trace, search_logs/get_log, search_metrics/get_metric (reset-safe counter rates, increases, histogram quantiles), search_evals/get_eval.
3. Use query_telemetry as the last mile for custom joins or cross-signal SQL (epoch_ns, to_timestamp(ts/1e9), otel_value_text, trace_id_wire, lag() for cumulative counters).
4. Keep prose/tables in chat. Call draw_telemetry with stored IDs for visuals. Guides: otel://guide, otel://ir-guide.`)
}

// MCPInstructionsNoUI returns the initialize instructions for clients without MCP Apps UI support.
func MCPInstructionsNoUI() string {
	return strings.TrimSpace(`Inspect stored OpenTelemetry traces, logs, metrics, and evals in DuckDB.
1. Start with discover_telemetry (overview, services, connections, attributeKeys, attributeValues). Broad searches default to 1h at latest, evals all time.
2. Prefer structured tools first: search_traces/get_trace, search_logs/get_log, search_metrics/get_metric (reset-safe counter rates, increases, histogram quantiles), search_evals/get_eval.
3. Use query_telemetry as the last mile for custom joins or cross-signal SQL (epoch_ns, to_timestamp(ts/1e9), otel_value_text, trace_id_wire, lag() for cumulative counters).
4. Keep prose/tables in chat. Guide: otel://guide.`)
}

// MCPGuide returns the MCP-native DuckDB schema and SQL guide served at otel://guide.
func MCPGuide() string {
	return fmt.Sprintf(`# OTel Desktop Viewer MCP SQL Guide

Use `+"`discover_telemetry`"+` for orientation, then run one read-only DuckDB statement (`+"`SELECT`"+`, `+"`WITH...SELECT`"+`, `+"`SHOW`"+`, or `+"`DESCRIBE`"+`) per `+"`query_telemetry`"+` call. Cells truncate at 2 KiB (slice long text with `+"`substr(otel_value_text(col), 2049, 2000)`"+`).

## DuckDB tables and helpers

Also available: `+"`events`"+` and `+"`links`"+` (join `+"`trace_id`, `span_id`"+`), and `+"`exemplars`"+` (join `+"`metric_datapoint_id = metric_datapoints.id`"+`). Run `+"`describe <table>`"+` for exact columns.

%s

%s

%s

### Span lookup by attribute value

%s

### Cumulative counter increase (retained data, reset-aware)

Prefer `+"`get_metric`"+` for standard counter rates, increases, and fleet rollups unless writing a custom cross-signal SQL join.

%s

## Evaluation tables

Imported runs span all stored time (not in-flight). Columns `+"`input`"+`, `+"`output`"+`, `+"`target`"+`, `+"`metadata`"+`, `+"`config`"+`, and `+"`extras`"+` are `+"`VARIANT`"+`. Run `+"`describe <table>`"+` for columns.

| Table | Key columns | Joins and gotchas |
| --- | --- | --- |
| `+"`eval_experiments`"+` | `+"`id`, `evaluation`, `name`, `model`, `agent`, `prompt_variant`, `observed_timestamp`, `duration`, `total_tokens`, `cost`"+` | `+"`id::varchar`"+` is the `+"`runId`"+` for visuals. |
| `+"`eval_cases`"+` | `+"`experiment_id`, `id`, `source_case_id`, `ordinal`, `name`, `input`, `target`, `metadata`"+` | `+"`id`"+` repeats across runs. Always join `+"`c.experiment_id = r.experiment_id and c.id = r.case_id`"+`. Match across runs with `+"`coalesce(nullif(trim(c.source_case_id), ''), c.id::varchar)`"+`. |
| `+"`eval_results`"+` | `+"`experiment_id`, `id`, `case_id`, `repeat_index`, `status`, `error_message`, `output`, `duration`, `total_tokens`, `cost`"+` | One row per case repeat per experiment. |
| `+"`eval_grades`"+` | `+"`experiment_id`, `target_kind`, `result_id`, `case_id`, `name`, `grader`, `passed`, `score`, `explanation`"+` | `+"`target_kind = 'experiment'`"+` rows have null `+"`result_id`"+` and `+"`case_id`"+`. Filter `+"`target_kind = 'result'`"+` for per-case pass rates. |
| `+"`eval_steps`"+` | `+"`experiment_id`, `result_id`, `case_id`, `id`, `source_step_id`, `parent_step_id`, `step_order`, `kind`, `name`, `status`, `total_tokens`, `cost`"+` | `+"`parent_step_id`"+` is `+"`varchar`"+` (UUID string or `+"`source_step_id`"+`). Do not blindly cast it to `+"`uuid`"+`. |
| `+"`eval_tags`"+` | `+"`scope_kind`, `evaluation`, `scope_key`, `tag`, `created_at`"+` | `+"`created_at`"+` is `+"`bigint`"+` Unix **ms** (divide by `+"`1e3`"+`). For `+"`'experiment'`"+`: `+"`evaluation = ''`"+` and `+"`scope_key = eval_experiments.id::varchar`"+`. For `+"`'case'`"+`: `+"`evaluation = trim(eval_experiments.evaluation)`"+` and `+"`scope_key = coalesce(nullif(trim(eval_cases.source_case_id), ''), eval_cases.id::varchar)`"+`. |
| `+"`eval_notes`"+` | `+"`scope_kind`, `evaluation`, `scope_key`, `note`, `updated_at`"+` | `+"`updated_at`"+` is `+"`bigint`"+` Unix **ms** (divide by `+"`1e3`"+`). Same `+"`evaluation`"+` and `+"`scope_key`"+` rules as `+"`eval_tags`"+`. |

## ID crosswalk (SQL to `+"`draw_telemetry`"+`)

- `+"`traceId`"+`: `+"`trace_id_wire(spans.trace_id)`"+` (32-hex). `+"`highlightSpanIds`"+` / `+"`focusSpanId`"+`: `+"`span_id_wire(spans.span_id)`"+` (16-hex).
- `+"`metricRef`"+`: `+"`metrics.id::varchar`"+`. `+"`seriesRefs`"+`: `+"`metric_series.id::varchar`"+`.
- `+"`runId`"+` / `+"`baseRunId`"+` / `+"`compareRunIds`"+`: `+"`eval_experiments.id::varchar`"+`. `+"`caseId`"+` / `+"`focusCaseId`"+`: `+"`coalesce(nullif(trim(eval_cases.source_case_id), ''), eval_cases.id::varchar)`"+` (`+"`focusCaseId`"+` ignores `+"`name`"+`).
`,
		sharedTablesMarkdown,
		sharedHelpersMarkdown,
		sharedCounterNote,
		sharedPureSQLAttributeLookup,
		sharedPureSQLCounterRate,
	)
}

// RenderSkills renders the full CLI skill, lean MCP skill, and on-demand MCP references from shared fragments.
func RenderSkills() []GeneratedFile {
	return []GeneratedFile{
		{Path: CLISkillPath, Content: renderCLISkill()},
		{Path: MCPSkillPath, Content: renderMCPSkill()},
		{Path: MCPReferencePath, Content: renderMCPReference()},
		{Path: MCPIRReferencePath, Content: MCPIRGuide()},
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

## Workflow

1. Start with `+"`discover_telemetry`"+` (`+"`overview`"+`, `+"`services`"+`, `+"`connections`"+`, `+"`attributeKeys`"+`, `+"`attributeValues`"+`). Broad OTLP searches default to 1h anchored at `+"`latest`"+`, evals default to all stored time.
2. Pick the matching structured tool:

| Signal | Search or overview | Inspect |
| --- | --- | --- |
| Traces | `+"`search_traces`"+` | `+"`get_trace`"+` (trace or single span) |
| Logs | `+"`search_logs`"+` (filters or counts) | `+"`get_log`"+` |
| Metrics | `+"`search_metrics`"+` | `+"`get_metric`"+` (summary, metadata, datapoints) |
| Evals | `+"`search_evals`"+` (runs, overview, errors, tags) | `+"`get_eval`"+` (run, compare, case, step) |

3. Use `+"`query_telemetry`"+` as the last mile for custom joins, cross-signal queries, or analysis beyond the structured tools (one read-only `+"`SELECT`"+`, `+"`WITH...SELECT`"+`, `+"`SHOW`"+`, or `+"`DESCRIBE`"+` per call).
4. When `+"`draw_telemetry`"+` is available (UI hosts), keep prose, log excerpts, and Markdown tables in chat and read `+"`otel://ir-guide`"+` (or `+"`references/ir-guide.md`"+`) before your first draw call (kinds: `+"`overview_bubble`"+`, `+"`service_map`"+`, `+"`trace_waterfall`"+`, `+"`metric_chart`"+`, `+"`eval_pareto`"+`, `+"`eval_run_tree`"+`, `+"`eval_step_chart`"+`). If `+"`draw_telemetry`"+` is not listed (headless host), answer with prose and Markdown tables only.

## Deep references

- Read `+"`otel://guide`"+` (or `+"`references/sql-guide.md`"+`) before writing custom SQL over metrics, `+"`logs`"+`, or `+"`eval_*`"+` tables.
- Read `+"`otel://ir-guide`"+` (or `+"`references/ir-guide.md`"+`) for `+"`draw_telemetry`"+` JSON specs, optional filters, and overlays.`) + "\n"
}

func renderMCPReference() string {
	return MCPGuide()
}
