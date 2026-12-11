//go:build evals

package skills

const evalsGuideSection = `
## Evaluation runs (Evals builds)

Use ` + "`evals`" + ` to search stored evaluation runs (all stored time by default, or use ` + "`--since`" + `, ` + "`--anchor latest`" + `, ` + "`--all-time`" + `, ` + "`--start`" + `, ` + "`--end`" + `, ` + "`--dataset`" + `, ` + "`--query`" + `, ` + "`--sort`" + `, and ` + "`--limit`" + `):

` + "```sh" + `
otel-desktop-viewer evals --anchor latest --since 24h
otel-desktop-viewer evals overview --dataset <dataset> --min-runs 2
otel-desktop-viewer evals overview --case <case-key>
otel-desktop-viewer evals errors --dataset <dataset>
otel-desktop-viewer evals errors <run-id>
otel-desktop-viewer evals tags --dataset <dataset>
otel-desktop-viewer evals tag add <tag> --dataset <dataset> --case <case-key>
otel-desktop-viewer evals tag remove <tag> --run <run-id>
otel-desktop-viewer evals note "Triage note" --dataset <dataset> --case <case-key>
otel-desktop-viewer evals note --clear --run <run-id>
otel-desktop-viewer eval <run-id>
otel-desktop-viewer eval <run-id-1> <run-id-2> --case <case-id>
otel-desktop-viewer eval --step <step-id>
` + "```" + `

` + "`import <path>`" + ` also accepts Evals inputs (bare-row or envelope JSON and JSONL/NDJSON, Parquet, Promptfoo SQLite/JSON/JSONL, Inspect ` + "`.eval`" + `/SQLite/JSON, and Harbor directories or trial JSON).
`
