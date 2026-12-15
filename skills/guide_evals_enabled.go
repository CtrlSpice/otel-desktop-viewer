//go:build evals

package skills

const evalsGuideSection = `
## Evaluation runs (Evals builds)

` + "`evals`" + ` returns imported runs across all stored time by default (not in-flight, filter with ` + "`--dataset`" + `, ` + "`--query`" + `, ` + "`--sort`" + `, or time flags). On ` + "`evals overview`" + `, ` + "`--query`" + ` narrows runs only and ` + "`--min-runs`" + ` drops rarer cases from hardest-cases:

` + "```sh" + `
otel-desktop-viewer evals
otel-desktop-viewer evals overview --dataset <dataset> --min-runs 2
otel-desktop-viewer evals errors <run-id>
otel-desktop-viewer evals tag add <tag> --dataset <dataset> --case <case-key>
otel-desktop-viewer evals note "Triage note" --run <run-id>
otel-desktop-viewer eval <run-id-1> <run-id-2> --case <case-id>
otel-desktop-viewer eval --step <step-id>
` + "```" + `

For custom subsets, exclusions, or rollups, use ` + "`eval <run-id> --json`" + ` or ` + "`query`" + ` over ` + "`eval_experiments`" + `, ` + "`eval_cases`" + `, ` + "`eval_results`" + `, ` + "`eval_grades`" + `, ` + "`eval_steps`" + ` (` + "`query 'describe <table>'`" + `).

` + "`import <path>`" + ` accepts bare-row or envelope JSON/JSONL, Parquet, Promptfoo SQLite/JSON/JSONL, Inspect ` + "`.eval`" + `/SQLite/JSON, and Harbor directories or trial/trajectory JSON.
`
