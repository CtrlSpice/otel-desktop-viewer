//go:build evals

package skills

const evalsGuideSection = `
## Evaluation runs (Evals builds)

` + "`evals`" + ` returns all stored time by default (filter with ` + "`--dataset`" + `, ` + "`--query`" + `, ` + "`--sort`" + `, or time flags):

` + "```sh" + `
otel-desktop-viewer evals
otel-desktop-viewer evals overview --dataset <dataset> --min-runs 2
otel-desktop-viewer evals errors <run-id>
otel-desktop-viewer evals tag add <tag> --dataset <dataset> --case <case-key>
otel-desktop-viewer evals note "Triage note" --run <run-id>
otel-desktop-viewer eval <run-id-1> <run-id-2> --case <case-id>
otel-desktop-viewer eval --step <step-id>
` + "```" + `

` + "`import <path>`" + ` accepts bare-row or envelope JSON/JSONL, Parquet, Promptfoo SQLite/JSON/JSONL, Inspect ` + "`.eval`" + `/SQLite/JSON, and Harbor directories or trial/trajectory JSON.
`
