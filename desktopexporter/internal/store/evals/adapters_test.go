package evals_test

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/duckdb/duckdb-go/v2"
	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func newEvalTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.NewStore(context.Background(), "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func queryCount(t *testing.T, st *store.Store, sqlQuery string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		return db.QueryRowContext(context.Background(), sqlQuery, args...).Scan(&n)
	}))
	return n
}

func TestHarborSingleTrialAndMultiTrialOrcaBenchAdapters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newEvalTestStore(t)
	red, err := redaction.Default()
	require.NoError(t, err)

	// 1. Single-trial Harbor directory with ATIF trajectory.json and verifier/reward.txt.
	singleDir := filepath.Join(t.TempDir(), "fix-git__trial01")
	require.NoError(t, os.MkdirAll(filepath.Join(singleDir, "agent"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(singleDir, "verifier"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(singleDir, "config.json"), []byte(`{
		"dataset_name": "terminal-bench@2.0",
		"agent": {"name": "claude-code", "model_name": "anthropic/claude-sonnet-4"}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(singleDir, "result.json"), []byte(`{
		"id": "trial-01",
		"task_name": "fix-git",
		"trial_name": "fix-git__trial01",
		"started_at": "2026-05-01T10:00:00Z",
		"finished_at": "2026-05-01T10:00:12Z",
		"agent_info": {"name": "claude-code", "model_info": {"name": "anthropic/claude-sonnet-4"}},
		"agent_result": {
			"n_input_tokens": 1200,
			"n_output_tokens": 350,
			"cost_usd": 0.042,
			"output": "Resolved detached HEAD with token sk-proj-xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_xK9_"
		}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(singleDir, "verifier", "reward.txt"), []byte("1.0\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(singleDir, "agent", "trajectory.json"), []byte(`{
		"schema_version": "ATIF-v1.6",
		"trajectory_id": "traj-01",
		"agent": {"name": "claude-code", "model_name": "anthropic/claude-sonnet-4"},
		"steps": [
			{"step_id": 1, "source": "user", "message": "Fix the broken git branch in /repo"},
			{
				"step_id": 2,
				"timestamp": "2026-05-01T10:00:02Z",
				"source": "agent",
				"message": "Inspecting repository status",
				"reasoning_content": "Run git status first",
				"metrics": {"prompt_tokens": 600, "completion_tokens": 150, "cost_usd": 0.02},
				"tool_calls": [
					{"tool_call_id": "call_1", "function_name": "bash", "arguments": {"cmd": "git status"}}
				],
				"observation": {
					"results": [
						{"source_call_id": "call_1", "content": "HEAD detached at abc123", "exit_code": 0}
					]
				}
			}
		]
	}`), 0o600))

	sum1, err := evals.ImportPath(ctx, st, singleDir, red, evals.ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, evals.FormatHarborDir, sum1.Format)
	assert.Equal(t, 1, sum1.Experiments)
	assert.Equal(t, 1, sum1.WrittenResults)
	assert.Zero(t, sum1.RejectedResults)

	// 2. Multi-trial ORCA-bench job directory with multi-dimensional rewards + 1 corrupt trial isolated by BisectingWrite.
	jobDir := filepath.Join(t.TempDir(), "orca-job-01")
	tGood := filepath.Join(jobDir, "orca-nav__001")
	tBad := filepath.Join(jobDir, "orca-broken__002")
	require.NoError(t, os.MkdirAll(filepath.Join(tGood, "verifier"), 0o755))
	require.NoError(t, os.MkdirAll(tBad, 0o755))

	require.NoError(t, os.WriteFile(filepath.Join(jobDir, "config.json"), []byte(`{
		"job_id": "orca-run-99",
		"dataset_name": "orca-bench",
		"agent": {"name": "openhands", "model_name": "openai/gpt-5"}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(tGood, "result.json"), []byte(`{
		"task_name": "orca-nav",
		"trial_name": "orca-nav__001",
		"instruction": "Navigate to settings panel",
		"orca_category": "web-navigation",
		"verifier_result": {
			"rewards": {"reward": 1.0, "safety": 0.95},
			"explanation": "Completed safely"
		},
		"agent_result": {"n_input_tokens": 500, "n_output_tokens": 100}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(tBad, "result.json"), []byte(`{"task_name": broken`), 0o600))

	sum2, err := evals.ImportPath(ctx, st, jobDir, red, evals.ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, 1, sum2.Experiments)
	assert.Equal(t, 1, sum2.WrittenResults)
	assert.Equal(t, 1, sum2.RejectedResults)

	assert.Equal(t, 2, queryCount(t, st, `select count(*) from eval_experiments where source = 'harbor'`))
	assert.Equal(t, 2, queryCount(t, st, `select count(*) from eval_steps`))
	assert.Equal(t, 3, queryCount(t, st, `select count(*) from eval_grades where target_kind = 'result'`))

	// Verify USD cost currency on cost_usd, NULL currency when unrecorded, and secret redaction on output.
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var curr sql.NullString
		var outText string
		err := db.QueryRowContext(ctx, `
			select cost_currency, output::varchar
			from eval_results
			where source_result_id = 'fix-git__trial01'
		`).Scan(&curr, &outText)
		require.NoError(t, err)
		assert.Equal(t, "USD", curr.String)
		assert.NotContains(t, outText, "sk-proj-")
		assert.Contains(t, outText, redaction.Mask)

		var orcaCurr sql.NullString
		err = db.QueryRowContext(ctx, `
			select cost_currency from eval_results where source_result_id = 'orca-nav__001'
		`).Scan(&orcaCurr)
		require.NoError(t, err)
		assert.False(t, orcaCurr.Valid)
		return nil
	}))
}

func TestPromptfooSQLiteJSONAndJSONLAdapters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newEvalTestStore(t)
	red := redactiontest.Default(t)

	// 1. Promptfoo SQLite with one normalized eval (eval_results) and one legacy eval (evals.results JSON blob).
	dbPath := filepath.Join(t.TempDir(), "promptfoo.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	_, err = rawDB.ExecContext(ctx, `
		create table evals (
			id text primary key,
			created_at integer,
			author text,
			description text,
			config text,
			prompts text,
			results text
		);
		create table eval_results (
			id text primary key,
			eval_id text,
			prompt_idx integer,
			test_idx integer,
			test_case text,
			prompt text,
			prompt_id text,
			provider text,
			latency_ms integer,
			cost real,
			response text,
			error text,
			failure_reason integer,
			success boolean,
			score real,
			grading_result text,
			named_scores text,
			metadata text,
			created_at integer
		);
	`)
	require.NoError(t, err)

	_, err = rawDB.ExecContext(ctx, `
		insert into evals (id, created_at, description, config, prompts, results) values
		(
			'eval-norm-1',
			1746000000000,
			'Support Suite',
			'{"description":"Support Suite"}',
			'[{"raw":"Answer {{q}}","label":"v1","provider":"openai:gpt-4o"}]',
			'{}'
		),
		(
			'eval-legacy-2',
			1746000100000,
			'Legacy Suite',
			'{"description":"Legacy Suite"}',
			'[{"raw":"Translate {{text}}","label":"v2","provider":"openai:gpt-4o-mini"}]',
			'{"version":2,"results":[{"id":"leg-r1","testIdx":0,"promptIdx":0,"provider":{"id":"openai:gpt-4o-mini"},"vars":{"text":"bonjour"},"response":{"output":"hello","tokenUsage":{"prompt":10,"completion":5,"total":15}},"success":true,"score":1.0,"latencyMs":120}]}'
		)
	`)
	require.NoError(t, err)

	_, err = rawDB.ExecContext(ctx, `
		insert into eval_results (
			id, eval_id, prompt_idx, test_idx, test_case, prompt, provider,
			latency_ms, cost, response, success, score, grading_result, named_scores, metadata
		) values
		(
			'norm-r1', 'eval-norm-1', 0, 0,
			'{"vars":{"q":"refund"},"assert":[{"type":"icontains","value":"30 days"}]}',
			'{"raw":"Answer refund","label":"v1"}',
			'"openai:gpt-4o"',
			250, 0.0035,
			'{"output":"Refunds apply within 30 days.","tokenUsage":{"prompt":20,"completion":12,"total":32}}',
			1, 1.0,
			'{"pass":true,"score":1.0,"reason":"Matched policy","componentResults":[{"pass":true,"score":1.0,"reason":"Contains 30 days","assertion":{"type":"icontains","value":"30 days"}}]}',
			'{"helpfulness":0.9}',
			'{"traceparent":"00-0102030405060708090a0b0c0d0e0f10-000000000000002a-01"}'
		),
		(
			'norm-bad', 'eval-norm-1', 0, 1,
			'{corrupt-json',
			'plain',
			'"openai:gpt-4o"',
			10, null,
			'{"output":"bad"}',
			0, 0.0,
			null, null, null
		)
	`)
	require.NoError(t, err)
	require.NoError(t, rawDB.Close())

	sumDB, err := evals.ImportPath(ctx, st, dbPath, red, evals.ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, evals.FormatPromptfooSQLite, sumDB.Format)
	assert.Equal(t, 2, sumDB.Experiments)
	assert.Equal(t, 2, sumDB.WrittenResults)
	assert.Equal(t, 1, sumDB.RejectedResults)

	// 2. Promptfoo v3 JSON export with two providers sharing identical Case UUIDs.
	v3Path := filepath.Join(t.TempDir(), "promptfoo-v3.json")
	require.NoError(t, os.WriteFile(v3Path, []byte(`{
		"evalId": "eval-v3-matrix",
		"config": {"description": "Matrix Suite"},
		"results": {
			"version": 3,
			"timestamp": "2026-05-02T12:00:00Z",
			"prompts": [
				{"raw": "Solve {{x}}", "label": "base", "provider": "openai:gpt-4o"},
				{"raw": "Solve {{x}}", "label": "base", "provider": "anthropic:claude-4"}
			],
			"results": [
				{
					"id": "m-r1",
					"promptIdx": 0,
					"testIdx": 0,
					"provider": {"id": "openai:gpt-4o"},
					"vars": {"x": "6*7"},
					"testCase": {"assert": [{"type": "equals", "value": "42"}]},
					"response": {"output": "42"},
					"cost": 0.001,
					"success": true,
					"score": 1
				},
				{
					"id": "m-r2",
					"promptIdx": 1,
					"testIdx": 0,
					"provider": {"id": "anthropic:claude-4"},
					"vars": {"x": "6*7"},
					"testCase": {"assert": [{"type": "equals", "value": "42"}]},
					"response": {"output": "42"},
					"success": true,
					"score": 1
				}
			]
		}
	}`), 0o600))

	sumV3, err := evals.ImportPath(ctx, st, v3Path, red, evals.ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, evals.FormatPromptfooJSON, sumV3.Format)
	assert.Equal(t, 2, sumV3.Experiments)
	assert.Equal(t, 2, sumV3.WrittenResults)

	// Both matrix Experiments must share the exact same deterministic Case UUID!
	assert.Equal(t, 1, queryCount(t, st, `
		select count(distinct c.id)
		from eval_cases c
		join eval_experiments e on e.id = c.experiment_id
		where e.source_eval_id = 'eval-v3-matrix'
	`))

	// Verify Promptfoo CostCurrency == "USD" ONLY when cost is present, and W3C traceparent parsed.
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var currWithCost, currWithoutCost sql.NullString
		var traceID sql.NullString
		var spanID sql.NullInt64
		require.NoError(t, db.QueryRowContext(ctx, `
			select cost_currency, trace_id::varchar, span_id
			from eval_results where source_result_id = 'norm-r1'
		`).Scan(&currWithCost, &traceID, &spanID))
		assert.Equal(t, "USD", currWithCost.String)
		assert.Equal(t, "01020304-0506-0708-090a-0b0c0d0e0f10", traceID.String)
		assert.Equal(t, int64(42), spanID.Int64)

		require.NoError(t, db.QueryRowContext(ctx, `
			select cost_currency from eval_results where source_result_id = 'm-r2'
		`).Scan(&currWithoutCost))
		assert.False(t, currWithoutCost.Valid)
		return nil
	}))

	// 3. Promptfoo JSONL export.
	jsonlPath := filepath.Join(t.TempDir(), "promptfoo-stream.jsonl")
	require.NoError(t, os.WriteFile(jsonlPath, []byte(
		`{"id":"jl-1","provider":"openai:gpt-4o","prompt":"Hello","vars":{"name":"Ada"},"response":{"output":"Hi Ada"},"gradingResult":{"pass":true,"score":1},"cost":0.002}`+"\n"+
			`{"id":"jl-2","provider":"openai:gpt-4o","prompt":"Bye","vars":{"name":"Bob"},"response":{"output":"Bye Bob"},"gradingResult":{"pass":false,"score":0}}`+"\n",
	), 0o600))

	sumJSONL, err := evals.ImportPath(ctx, st, jsonlPath, red, evals.ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, evals.FormatPromptfooJSONL, sumJSONL.Format)
	assert.Equal(t, 2, sumJSONL.WrittenResults)
}

func writeZipEntry(t *testing.T, zw *zip.Writer, name string, method uint16, payload []byte) {
	t.Helper()
	w, err := zw.CreateHeader(&zip.FileHeader{
		Name:   name,
		Method: method,
	})
	require.NoError(t, err)
	_, err = w.Write(payload)
	require.NoError(t, err)
}

func TestInspectEvalArchiveDeflateAndZstdPlusSQLiteBuffer(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newEvalTestStore(t)
	red := redactiontest.Default(t)

	// 1. Build an Inspect .eval ZIP archive mixing Deflate (method 8) and Zstandard (method 93).
	evalArchivePath := filepath.Join(t.TempDir(), "2026-05-03_math-eval_run77.eval")
	var archiveBuf bytes.Buffer
	zw := zip.NewWriter(&archiveBuf)
	zw.RegisterCompressor(93, func(out io.Writer) (io.WriteCloser, error) {
		return zstd.NewWriter(out)
	})

	writeZipEntry(t, zw, "header.json", zip.Deflate, []byte(`{
		"version": 2,
		"status": "success",
		"eval": {
			"eval_id": "inspect-eval-77",
			"task": "math-eval",
			"model": "openai/gpt-4.1",
			"created": "2026-05-03T08:00:00Z"
		},
		"plan": {"name": "tool_solver"},
		"results": {
			"scores": [
				{
					"name": "match",
					"scorer": "match",
					"metrics": {
						"accuracy": {"name": "accuracy", "value": 0.5}
					}
				}
			]
		},
		"stats": {
			"started_at": "2026-05-03T08:00:01Z",
			"completed_at": "2026-05-03T08:00:09Z",
			"model_usage": {
				"openai/gpt-4.1": {"input_tokens": 120, "output_tokens": 40, "total_tokens": 160}
			}
		}
	}`))

	// Sample 1 (Zstd method 93): integer sample.id -> CaseInput.Ordinal (SourceCaseID == nil).
	writeZipEntry(t, zw, "samples/1_epoch_1.json", 93, []byte(`{
		"id": 1,
		"epoch": 1,
		"uuid": "samp-uuid-1",
		"input": "What is 9 + 10?",
		"target": "19",
		"output": {"completion": "19"},
		"scores": {"match": {"value": "C", "answer": "19", "explanation": "Exact match"}},
		"model_usage": {"openai/gpt-4.1": {"input_tokens": 60, "output_tokens": 20, "total_tokens": 80}},
		"total_time": 1.5,
		"events": [
			{"event": "model", "model": "openai/gpt-4.1", "timestamp": "2026-05-03T08:00:02Z", "working_time": 0.5, "output": {"completion": "19", "usage": {"input_tokens": 60, "output_tokens": 20, "total_tokens": 80}}},
			{"event": "tool", "id": "tc-99", "function": "calculator", "arguments": {"expr": "9+10"}, "result": "19", "timestamp": "2026-05-03T08:00:03Z", "working_time": 0.1}
		]
	}`))

	// Sample 2 (Zstd method 93): string sample.id -> CaseInput.SourceCaseID.
	writeZipEntry(t, zw, "samples/algebra_alpha_epoch_1.json", 93, []byte(`{
		"id": "algebra_alpha",
		"epoch": 1,
		"uuid": "samp-uuid-2",
		"input": "Solve 2x = 14",
		"target": "7",
		"output": {"completion": "8"},
		"scores": {"match": {"value": "I", "answer": "8", "explanation": "Wrong"}},
		"cost": 0.015
	}`))

	// Summary-only sample 3 in summaries.json (Zstd) + reductions.json (Deflate).
	writeZipEntry(t, zw, "summaries.json", 93, []byte(`[
		{"id": 1, "epoch": 1, "input": "What is 9 + 10?", "target": "19"},
		{"id": "summary_only_case", "epoch": 1, "input": "2^5", "target": "32", "scores": {"match": {"value": 1.0}}}
	]`))
	writeZipEntry(t, zw, "reductions.json", zip.Deflate, []byte(`[{"scorer": "match", "samples": []}]`))
	require.NoError(t, zw.Close())
	require.NoError(t, os.WriteFile(evalArchivePath, archiveBuf.Bytes(), 0o600))

	sumZip, err := evals.ImportPath(ctx, st, evalArchivePath, red, evals.ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, evals.FormatInspectArchive, sumZip.Format)
	assert.Equal(t, 1, sumZip.Experiments)
	assert.Equal(t, 3, sumZip.WrittenResults)

	// Verify integer sample.id vs string sample.id and CostCurrency nil invariant!
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var intCaseSrc sql.NullString
		var intCaseOrd sql.NullInt64
		require.NoError(t, db.QueryRowContext(ctx, `
			select source_case_id, ordinal
			from eval_cases
			where input::varchar = 'What is 9 + 10?'
		`).Scan(&intCaseSrc, &intCaseOrd))
		assert.False(t, intCaseSrc.Valid, "integer sample.id must leave source_case_id NULL")
		assert.True(t, intCaseOrd.Valid)
		assert.Equal(t, int64(1), intCaseOrd.Int64)

		var strCaseSrc sql.NullString
		require.NoError(t, db.QueryRowContext(ctx, `
			select source_case_id
			from eval_cases
			where input::varchar = 'Solve 2x = 14'
		`).Scan(&strCaseSrc))
		assert.True(t, strCaseSrc.Valid)
		assert.Equal(t, "algebra_alpha", strCaseSrc.String)

		var cost sql.NullFloat64
		var costCurr sql.NullString
		require.NoError(t, db.QueryRowContext(ctx, `
			select cost, cost_currency from eval_results where source_result_id = 'samp-uuid-2'
		`).Scan(&cost, &costCurr))
		assert.InDelta(t, 0.015, cost.Float64, 1e-9)
		assert.False(t, costCurr.Valid, "Inspect adapter must leave cost_currency NULL when unrecorded")
		return nil
	}))

	// 2. Inspect SQLite sample-buffer database with attachments and events.
	bufDBPath := filepath.Join(t.TempDir(), "2026-05-03T09-00-00_coding-task_buf99.db")
	bufDB, err := sql.Open("sqlite", bufDBPath)
	require.NoError(t, err)
	_, err = bufDB.ExecContext(ctx, `
		create table samples (
			id integer,
			epoch integer,
			summary text
		);
		create table events (
			sample_id integer,
			epoch integer,
			data text
		);
		create table attachments (
			id text primary key,
			content text
		);
		insert into attachments (id, content) values ('att-1', 'Full resolved prompt text');
		insert into samples (id, epoch, summary) values (
			7, 1, '{"id":7,"epoch":1,"input":"attachment://att-1","target":"ok","scores":{"accuracy":{"value":1.0}}}'
		);
		insert into events (sample_id, epoch, data) values (
			7, 1, '{"event":"tool","id":"ev-1","function":"python","arguments":{"code":"print(1)"},"result":"1"}'
		);
	`)
	require.NoError(t, err)
	require.NoError(t, bufDB.Close())

	sumBuf, err := evals.ImportPath(ctx, st, bufDBPath, red, evals.ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, evals.FormatInspectSQLite, sumBuf.Format)
	assert.Equal(t, 1, sumBuf.Experiments)
	assert.Equal(t, 1, sumBuf.WrittenResults)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var inputStr string
		var srcCase sql.NullString
		var ord sql.NullInt64
		require.NoError(t, db.QueryRowContext(ctx, `
			select c.input::varchar, c.source_case_id, c.ordinal
			from eval_cases c
			join eval_experiments e on e.id = c.experiment_id
			where e.source_eval_id = 'buf99'
		`).Scan(&inputStr, &srcCase, &ord))
		assert.Equal(t, "Full resolved prompt text", inputStr)
		assert.False(t, srcCase.Valid)
		assert.Equal(t, int64(7), ord.Int64)
		return nil
	}))
}

func TestGenericParquetJSONJSONLAndContainerRejection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newEvalTestStore(t)
	red := redactiontest.Default(t)

	// 1. Create a real Parquet file via an isolated DuckDB connector.
	parquetPath := filepath.Join(t.TempDir(), "custom-bench.parquet")
	func() {
		connector, err := duckdb.NewConnector("", nil)
		require.NoError(t, err)
		defer connector.Close()
		db := sql.OpenDB(connector)
		defer db.Close()
		_, err = db.ExecContext(ctx, `
			copy (
				select
					'case-a' as case_id,
					'{"jsonLooking":true}' as input,
					'yes' as target,
					'yes' as output,
					1.0::double as score,
					true as passed,
					0.05::double as cost,
					null::varchar as cost_currency,
					'custom_tag_value' as custom_col
				union all
				select
					'case-b' as case_id,
					'plain input' as input,
					'no' as target,
					'no' as output,
					0.8::double as score,
					true as passed,
					0.12::double as cost,
					'CAD' as cost_currency,
					'second_tag' as custom_col
			) to ? (format parquet)
		`, parquetPath)
		require.NoError(t, err)
	}()

	sumPq, err := evals.ImportPath(ctx, st, parquetPath, red, evals.ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, evals.FormatParquet, sumPq.Format)
	assert.Equal(t, 1, sumPq.Experiments)
	assert.Equal(t, 2, sumPq.WrittenResults)
	assert.Zero(t, sumPq.RejectedResults)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var nullCurr sql.NullString
		var inputType string
		require.NoError(t, db.QueryRowContext(ctx, `
			select r.cost_currency, typeof(c.input)
			from eval_results r
			join eval_cases c on c.id = r.case_id and c.experiment_id = r.experiment_id
			where c.source_case_id = 'case-a'
		`).Scan(&nullCurr, &inputType))
		assert.False(t, nullCurr.Valid, "generic Parquet adapter must never invent USD")

		// Verify JSON-looking string remained a Variant VARCHAR rather than becoming an OBJECT.
		var variantType string
		require.NoError(t, db.QueryRowContext(ctx, `
			select variant_typeof(input) from eval_cases where source_case_id = 'case-a'
		`).Scan(&variantType))
		assert.Equal(t, "VARCHAR", variantType)

		var cadCurr sql.NullString
		require.NoError(t, db.QueryRowContext(ctx, `
			select r.cost_currency
			from eval_results r
			join eval_cases c on c.id = r.case_id and c.experiment_id = r.experiment_id
			where c.source_case_id = 'case-b'
		`).Scan(&cadCurr))
		assert.Equal(t, "CAD", cadCurr.String)
		return nil
	}))

	// 2. Generic JSONL with 2 valid rows and 1 bad row (invalid trace_id + malformed line) isolated via BisectingWrite.
	jsonlPath := filepath.Join(t.TempDir(), "generic.jsonl")
	require.NoError(t, os.WriteFile(jsonlPath, []byte(
		`{"case_id":"g1","input":"hello","output":"world","score":1.0,"cost":0.02}`+"\n"+
			`{malformed_second_line`+"\n"+
			`{"case_id":"g3","input":"bad trace","output":"x","trace_id":"not-a-valid-uuid"}`+"\n"+
			`{"case_id":"g4","input":"good","output":"ok","score":0.5}`+"\n",
	), 0o600))

	sumJL, err := evals.ImportPath(ctx, st, jsonlPath, red, evals.ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, evals.FormatGenericJSONL, sumJL.Format)
	assert.Equal(t, 2, sumJL.WrittenResults)
	assert.Equal(t, 2, sumJL.RejectedResults)

	// 3. Broken containers fail upfront into ingest_rejections with zero extra writes to eval_records.
	recordsBefore := queryCount(t, st, `select count(*) from eval_records`)
	badEvalZip := filepath.Join(t.TempDir(), "corrupt.eval")
	require.NoError(t, os.WriteFile(badEvalZip, []byte("PK\x03\x04truncated"), 0o600))
	_, err = evals.ImportPath(ctx, st, badEvalZip, red, evals.ImportOptions{})
	require.ErrorIs(t, err, evals.ErrInvalidContainer)

	badParquet := filepath.Join(t.TempDir(), "corrupt.parquet")
	require.NoError(t, os.WriteFile(badParquet, []byte("PAR1notparquet"), 0o600))
	_, err = evals.ImportPath(ctx, st, badParquet, red, evals.ImportOptions{})
	require.ErrorIs(t, err, evals.ErrInvalidContainer)

	assert.Equal(t, recordsBefore, queryCount(t, st, `select count(*) from eval_records`))
	assert.Equal(t, 2, queryCount(t, st, `
		select coalesce(sum(occurrences), 0)::integer
		from ingest_rejections
		where signal = 'evals' and kind = 'eval_container_invalid'
	`))
}

func importAndVerifyOfflineDriftDir(t *testing.T, driftDir string) {
	t.Helper()
	ctx := context.Background()
	entries, err := os.ReadDir(driftDir)
	require.NoError(t, err)
	require.NotEmpty(t, entries, "OTEL_EVALS_DRIFT_DIR %q contained no artifacts", driftDir)

	st := newEvalTestStore(t)
	red := redactiontest.Default(t)
	importedTargets := 0
	seenFormats := map[evals.SourceFormat]int{}
	for _, entry := range entries {
		name := entry.Name()
		if name == "" || name[0] == '.' {
			continue
		}
		target := filepath.Join(driftDir, name)
		t.Run(name, func(t *testing.T) {
			summary, importErr := evals.ImportPath(ctx, st, target, red, evals.ImportOptions{})
			require.NoError(t, importErr, "schema drift importing %s", name)
			assert.GreaterOrEqual(t, summary.Experiments, 1, "expected at least 1 Experiment in %s", name)
			assert.GreaterOrEqual(t, summary.WrittenResults+summary.SkippedUnchanged, 1, "expected at least 1 Result in %s", name)
			assert.Zero(t, summary.RejectedResults, "unexpected rejected Result rows in %s", name)
			seenFormats[summary.Format]++
			importedTargets++
		})
	}
	require.Greater(t, importedTargets, 0)

	// Confirm every offline drift format imported cleanly.
	assert.GreaterOrEqual(t, seenFormats[evals.FormatPromptfooSQLite], 1, "missing Promptfoo SQLite artifact")
	assert.GreaterOrEqual(t, seenFormats[evals.FormatPromptfooJSON], 1, "missing Promptfoo JSON artifact")
	assert.GreaterOrEqual(t, seenFormats[evals.FormatPromptfooJSONL], 1, "missing Promptfoo JSONL artifact")
	assert.GreaterOrEqual(t, seenFormats[evals.FormatInspectArchive], 1, "missing Inspect AI .eval archive")
	assert.GreaterOrEqual(t, seenFormats[evals.FormatHarborDir], 1, "missing Harbor job directory")

	// Validate Experiment, Case, Result, Grade, and Step rows produced by offline echo, mockllm/model, and nop runs
	// without requiring HTTP OpenAI token or cost fields on echo or nop.
	assert.GreaterOrEqual(t, queryCount(t, st, `
		select count(*) from eval_experiments
		where source = 'promptfoo' and lower(coalesce(model, '')) like '%echo%'
	`), 1, "expected Promptfoo echo Experiment")
	assert.GreaterOrEqual(t, queryCount(t, st, `
		select count(*) from eval_cases c
		join eval_experiments e on e.id = c.experiment_id
		where e.source = 'promptfoo' and c.input is not null
	`), 1, "expected Promptfoo Case with recorded input")
	assert.GreaterOrEqual(t, queryCount(t, st, `
		select count(*) from eval_results r
		join eval_experiments e on e.id = r.experiment_id
		where e.source = 'promptfoo' and r.output is not null and r.status is not null
	`), 1, "expected Promptfoo echo Result with recorded output and status")
	assert.GreaterOrEqual(t, queryCount(t, st, `
		select count(*) from eval_grades g
		join eval_experiments e on e.id = g.experiment_id
		where e.source = 'promptfoo' and g.target_kind = 'result'
	`), 1, "expected Promptfoo Result Grade")

	assert.GreaterOrEqual(t, queryCount(t, st, `
		select count(*) from eval_experiments
		where source = 'inspect_ai' and lower(coalesce(model, '')) like '%mockllm%'
	`), 1, "expected Inspect AI mockllm Experiment")
	assert.GreaterOrEqual(t, queryCount(t, st, `
		select count(*) from eval_cases c
		join eval_experiments e on e.id = c.experiment_id
		where e.source = 'inspect_ai' and c.input is not null
	`), 2, "expected Inspect AI Cases")
	assert.GreaterOrEqual(t, queryCount(t, st, `
		select count(*) from eval_results r
		join eval_experiments e on e.id = r.experiment_id
		where e.source = 'inspect_ai' and r.output is not null and r.status is not null
	`), 2, "expected Inspect AI mockllm Results")
	assert.GreaterOrEqual(t, queryCount(t, st, `
		select count(*) from eval_grades g
		join eval_experiments e on e.id = g.experiment_id
		where e.source = 'inspect_ai' and g.target_kind = 'result'
	`), 2, "expected Inspect AI Result Grades")
	assert.GreaterOrEqual(t, queryCount(t, st, `
		select count(*) from eval_steps s
		join eval_experiments e on e.id = s.experiment_id
		where e.source = 'inspect_ai' and s.kind = 'model'
	`), 2, "expected Inspect AI mockllm Steps")

	assert.GreaterOrEqual(t, queryCount(t, st, `
		select count(*) from eval_experiments
		where source = 'harbor' and lower(coalesce(agent, '')) = 'nop'
	`), 1, "expected Harbor nop Experiment")
	assert.GreaterOrEqual(t, queryCount(t, st, `
		select count(*) from eval_cases c
		join eval_experiments e on e.id = c.experiment_id
		where e.source = 'harbor'
	`), 1, "expected Harbor Case")
	assert.GreaterOrEqual(t, queryCount(t, st, `
		select count(*) from eval_results r
		join eval_experiments e on e.id = r.experiment_id
		where e.source = 'harbor' and r.status is not null
	`), 1, "expected Harbor nop Result with recorded status")
	assert.GreaterOrEqual(t, queryCount(t, st, `
		select count(*) from eval_grades g
		join eval_experiments e on e.id = g.experiment_id
		where e.source = 'harbor' and g.target_kind = 'result'
	`), 1, "expected Harbor verifier Result Grade")

	expCount := queryCount(t, st, `select count(*) from eval_experiments`)
	caseCount := queryCount(t, st, `select count(*) from eval_cases`)
	resCount := queryCount(t, st, `select count(*) from eval_results`)
	gradeCount := queryCount(t, st, `select count(*) from eval_grades`)
	stepCount := queryCount(t, st, `select count(*) from eval_steps`)
	assert.GreaterOrEqual(t, expCount, 3)
	assert.GreaterOrEqual(t, caseCount, 4)
	assert.GreaterOrEqual(t, resCount, 4)
	assert.GreaterOrEqual(t, gradeCount, 4)
	assert.GreaterOrEqual(t, stepCount, 2)

	// Dump a concise JSON summary for workflow logs.
	summaryBytes, err := json.Marshal(map[string]int{
		"targets":     importedTargets,
		"experiments": expCount,
		"cases":       caseCount,
		"results":     resCount,
		"grades":      gradeCount,
		"steps":       stepCount,
	})
	require.NoError(t, err)
	t.Logf("drift-summary: %s", string(summaryBytes))
}

func TestExternalDriftArtifactsImport(t *testing.T) {
	driftDir := os.Getenv("OTEL_EVALS_DRIFT_DIR")
	if driftDir == "" {
		t.Skip("OTEL_EVALS_DRIFT_DIR is not set")
	}
	importAndVerifyOfflineDriftDir(t, driftDir)
}

func TestOfflineDriftProvidersImport(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	driftDir := t.TempDir()

	// 1. Promptfoo SQLite, JSON, and JSONL from built-in echo provider (no HTTP tokens or cost).
	dbPath := filepath.Join(driftDir, "promptfoo.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	_, err = rawDB.ExecContext(ctx, `
		create table evals (
			id text primary key,
			created_at integer,
			description text,
			config text,
			prompts text,
			results text
		);
		create table eval_results (
			id text primary key,
			eval_id text,
			prompt_idx integer,
			test_idx integer,
			test_case text,
			prompt text,
			provider text,
			latency_ms integer,
			cost real,
			response text,
			success boolean,
			score real,
			grading_result text
		);
		insert into evals (id, created_at, description, config, prompts, results) values (
			'eval-echo-drift',
			1746000000000,
			'Weekly Promptfoo Drift Check',
			'{"description":"Weekly Promptfoo Drift Check","providers":["echo"]}',
			'[{"raw":"Answer concisely: {{question}}","label":"Answer concisely: {{question}}","provider":"echo"}]',
			'{}'
		);
		insert into eval_results (
			id, eval_id, prompt_idx, test_idx, test_case, prompt, provider, latency_ms, cost, response, success, score, grading_result
		) values (
			'echo-r1', 'eval-echo-drift', 0, 0,
			'{"vars":{"question":"What is 6 * 7?"},"assert":[{"type":"contains","value":"What is 6 * 7?"}]}',
			'{"raw":"Answer concisely: What is 6 * 7?","label":"Answer concisely: {{question}}"}',
			'{"id":"echo","label":""}',
			1, null,
			'{"output":"Answer concisely: What is 6 * 7?"}',
			1, 1.0,
			'{"pass":true,"score":1.0,"reason":"All assertions passed","componentResults":[{"pass":true,"score":1.0,"reason":"Assertion passed","assertion":{"type":"contains","value":"What is 6 * 7?"}}]}'
		);
	`)
	require.NoError(t, err)
	require.NoError(t, rawDB.Close())

	require.NoError(t, os.WriteFile(filepath.Join(driftDir, "promptfoo.json"), []byte(`{
		"evalId": "eval-echo-drift",
		"config": {"description": "Weekly Promptfoo Drift Check", "providers": ["echo"]},
		"results": {
			"version": 3,
			"timestamp": "2026-05-01T00:00:00Z",
			"prompts": [{"raw": "Answer concisely: {{question}}", "label": "Answer concisely: {{question}}", "provider": "echo"}],
			"results": [{
				"id": "echo-r1",
				"promptIdx": 0,
				"testIdx": 0,
				"provider": {"id": "echo", "label": ""},
				"vars": {"question": "What is 6 * 7?"},
				"testCase": {"assert": [{"type": "contains", "value": "What is 6 * 7?"}]},
				"response": {"output": "Answer concisely: What is 6 * 7?"},
				"success": true,
				"score": 1
			}]
		}
	}`), 0o600))

	require.NoError(t, os.WriteFile(filepath.Join(driftDir, "promptfoo.jsonl"), []byte(
		`{"id":"echo-jl-1","promptIdx":0,"testIdx":0,"provider":{"id":"echo","label":""},"prompt":{"raw":"Answer concisely: What is 6 * 7?"},"vars":{"question":"What is 6 * 7?"},"response":{"output":"Answer concisely: What is 6 * 7?"},"gradingResult":{"pass":true,"score":1},"success":true,"score":1}`+"\n",
	), 0o600))

	// 2. Inspect AI .eval archive from mockllm/model (--limit 2).
	var archiveBuf bytes.Buffer
	zw := zip.NewWriter(&archiveBuf)
	zw.RegisterCompressor(93, func(out io.Writer) (io.WriteCloser, error) {
		return zstd.NewWriter(out)
	})
	writeZipEntry(t, zw, "header.json", zip.Deflate, []byte(`{
		"version": 2,
		"status": "success",
		"eval": {
			"eval_id": "inspect-mockllm-drift",
			"task": "inspect_evals/arc_easy",
			"model": "mockllm/model",
			"created": "2026-05-03T08:00:00Z"
		},
		"results": {
			"scores": [{"name": "choice", "scorer": "choice", "metrics": {"accuracy": {"name": "accuracy", "value": 0.0}}}]
		},
		"stats": {
			"started_at": "2026-05-03T08:00:01Z",
			"completed_at": "2026-05-03T08:00:02Z"
		}
	}`))
	writeZipEntry(t, zw, "samples/1_epoch_1.json", 93, []byte(`{
		"id": "Mercury_7175875",
		"epoch": 1,
		"uuid": "mockllm-samp-1",
		"input": "Which factor will most likely cause a person to develop a fever?",
		"target": "B",
		"output": {"model": "mockllm/model", "completion": "Default output from mockllm/model"},
		"scores": {"choice": {"value": "I", "answer": "", "explanation": "Answer not matched"}},
		"events": [
			{"event": "model", "model": "mockllm/model", "timestamp": "2026-05-03T08:00:01Z", "output": {"completion": "Default output from mockllm/model"}}
		]
	}`))
	writeZipEntry(t, zw, "samples/2_epoch_1.json", 93, []byte(`{
		"id": "Mercury_7081678",
		"epoch": 1,
		"uuid": "mockllm-samp-2",
		"input": "Which material conducts electricity best?",
		"target": "A",
		"output": {"model": "mockllm/model", "completion": "Default output from mockllm/model"},
		"scores": {"choice": {"value": "I", "answer": "", "explanation": "Answer not matched"}},
		"events": [
			{"event": "model", "model": "mockllm/model", "timestamp": "2026-05-03T08:00:02Z", "output": {"completion": "Default output from mockllm/model"}}
		]
	}`))
	require.NoError(t, zw.Close())
	require.NoError(t, os.WriteFile(filepath.Join(driftDir, "2026-05-03T08-00-00_arc-easy_mockllm.eval"), archiveBuf.Bytes(), 0o600))

	// 3. Harbor --jobs-dir layout from --agent nop (no model, no LLM tokens or cost, verifier reward 0.0).
	harborTrialDir := filepath.Join(driftDir, "harbor-job", "2026-05-03__08-00-00", "smoke-check__nop01")
	require.NoError(t, os.MkdirAll(filepath.Join(harborTrialDir, "verifier"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(harborTrialDir, "agent"), 0o755))
	harborRunDir := filepath.Dir(harborTrialDir)
	require.NoError(t, os.WriteFile(filepath.Join(harborRunDir, "config.json"), []byte(`{
		"job_name": "2026-05-03__08-00-00",
		"agents": [{"name": "nop", "model_name": null}]
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(harborRunDir, "result.json"), []byte(`{
		"id": "harbor-nop-job-1",
		"started_at": "2026-05-03T08:00:00Z",
		"finished_at": "2026-05-03T08:00:05Z",
		"n_total_trials": 1,
		"stats": {"evals": {"smoke-check": {"n_trials": 1, "metrics": [{"mean": 0.0}]}}}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(harborTrialDir, "config.json"), []byte(`{
		"task": {"path": "smoke-check"},
		"agent": {"name": "nop", "model_name": null}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(harborTrialDir, "result.json"), []byte(`{
		"id": "harbor-nop-trial-1",
		"task_name": "smoke-check",
		"trial_name": "smoke-check__nop01",
		"started_at": "2026-05-03T08:00:00Z",
		"finished_at": "2026-05-03T08:00:04Z",
		"agent_info": {"name": "nop", "version": "1.0.0", "model_info": null},
		"agent_result": null,
		"verifier_result": {"rewards": {"reward": 0.0}},
		"exception_info": null
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(harborTrialDir, "verifier", "reward.txt"), []byte("0.0\n"), 0o600))

	importAndVerifyOfflineDriftDir(t, driftDir)
}

func TestSecurityAndCorrectnessRegressions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	red := redactiontest.Default(t)

	t.Run("numeric uint64 bounds and full 64-bit precision", func(t *testing.T) {
		t.Parallel()
		twoPow64 := evals.Float64Value(math.Ldexp(1, 64))
		_, ok := twoPow64.AsUint64()
		assert.False(t, ok, "2^64 float must never saturate or pass AsUint64")
		assert.Nil(t, evals.ParseSecondsToNanos(evals.Float64Value(math.Ldexp(1, 64))))
		assert.Nil(t, evals.ParseMillisToNanos(evals.Float64Value(math.Ldexp(1, 64))))

		largeTS := uint64(math.MaxUint64 - 7)
		v, err := evals.DecodeJSONValue([]byte(fmt.Sprintf(`{"ts": %d}`, largeTS)))
		require.NoError(t, err)
		parsed := evals.ParseTimestampNanos(v.Field("ts"))
		require.NotNil(t, parsed)
		assert.Equal(t, largeTS, *parsed)
	})

	t.Run("Parquet reader ignores wildcard globs and bracket characters in filenames", func(t *testing.T) {
		t.Parallel()
		st := newEvalTestStore(t)
		dir := t.TempDir()
		secretPq := filepath.Join(dir, "secret.parquet")
		decoyBracketPq := filepath.Join(dir, "eval0.parquet")
		bracketPq := filepath.Join(dir, "eval[0].parquet")

		writeParquet := func(dest string, caseID string, ts uint64) {
			connector, err := duckdb.NewConnector("", nil)
			require.NoError(t, err)
			defer connector.Close()
			db := sql.OpenDB(connector)
			defer db.Close()
			_, err = db.ExecContext(ctx, fmt.Sprintf(`
				copy (
					select '%s' as case_id, 'q' as input, 'a' as output, %d::ubigint as start_time
				) to ? (format parquet)
			`, caseID, ts), dest)
			require.NoError(t, err)
		}

		largeTS := uint64(math.MaxInt64) + 12345
		writeParquet(secretPq, "secret-case", 1000)
		writeParquet(decoyBracketPq, "decoy-bracket-case", 1000)
		writeParquet(bracketPq, "bracket-case", largeTS)

		if runtime.GOOS != "windows" {
			starPq := filepath.Join(dir, "*.parquet")
			writeParquet(starPq, "star-case", largeTS)

			sumStar, err := evals.ImportPath(ctx, st, starPq, red, evals.ImportOptions{})
			require.NoError(t, err)
			assert.Equal(t, 1, sumStar.WrittenResults)
			assert.Zero(t, queryCount(t, st, `select count(*) from eval_cases where source_case_id = 'secret-case'`))
		}

		sumBracket, err := evals.ImportPath(ctx, st, bracketPq, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 1, sumBracket.WrittenResults)
		assert.Zero(t, queryCount(t, st, `select count(*) from eval_cases where source_case_id = 'decoy-bracket-case'`))

		require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
			var gotTS uint64
			require.NoError(t, db.QueryRowContext(ctx, `
				select r.start_time from eval_results r
				join eval_cases c on c.id = r.case_id and c.experiment_id = r.experiment_id
				where c.source_case_id = 'bracket-case'
			`).Scan(&gotTS))
			assert.Equal(t, largeTS, gotTS)
			return nil
		}))
	})

	t.Run("Inspect archive entry validation, cumulative decompression cap, and sample.attachments", func(t *testing.T) {
		t.Parallel()
		st := newEvalTestStore(t)

		makeEvalZip := func(build func(zw *zip.Writer)) string {
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			zw.RegisterCompressor(93, func(out io.Writer) (io.WriteCloser, error) {
				return zstd.NewWriter(out)
			})
			build(zw)
			require.NoError(t, zw.Close())
			p := filepath.Join(t.TempDir(), "test.eval")
			require.NoError(t, os.WriteFile(p, buf.Bytes(), 0o600))
			return p
		}

		for _, unsafeName := range []string{"..", "samples/../..", "/header.json", `\header.json`} {
			badZip := makeEvalZip(func(zw *zip.Writer) {
				w, err := zw.CreateHeader(&zip.FileHeader{Name: unsafeName, Method: zip.Deflate})
				require.NoError(t, err)
				_, _ = w.Write([]byte(`{}`))
			})
			_, err := evals.ImportPath(ctx, st, badZip, red, evals.ImportOptions{})
			require.ErrorIs(t, err, evals.ErrInvalidContainer)
		}

		// Symlink entry inside .eval archive must be rejected.
		symlinkZip := makeEvalZip(func(zw *zip.Writer) {
			hdr := &zip.FileHeader{Name: "header.json", Method: zip.Store}
			hdr.SetMode(os.ModeSymlink | 0o777)
			w, err := zw.CreateHeader(hdr)
			require.NoError(t, err)
			_, _ = w.Write([]byte("/etc/passwd"))
		})
		_, err := evals.ImportPath(ctx, st, symlinkZip, red, evals.ImportOptions{})
		require.ErrorIs(t, err, evals.ErrInvalidContainer)

		// Colliding entry names must be rejected.
		dupZip := makeEvalZip(func(zw *zip.Writer) {
			for range 2 {
				w, cErr := zw.CreateHeader(&zip.FileHeader{Name: "header.json", Method: zip.Deflate})
				require.NoError(t, cErr)
				_, _ = w.Write([]byte(`{"eval":{"eval_id":"dup","task":"t"}}`))
			}
		})
		_, err = evals.ImportPath(ctx, st, dupZip, red, evals.ImportOptions{})
		require.ErrorIs(t, err, evals.ErrInvalidContainer)

		// Cumulative uncompressed byte cap (> 512 MiB across 9 Zstd entries of 64 MiB each) must abort cleanly.
		chunk64MiB := bytes.Repeat([]byte{'A'}, 64<<20)
		bombZip := makeEvalZip(func(zw *zip.Writer) {
			hw, cErr := zw.CreateHeader(&zip.FileHeader{Name: "header.json", Method: 93})
			require.NoError(t, cErr)
			_, _ = hw.Write([]byte(`{"version":2,"eval":{"eval_id":"bomb-1","task":"bomb-task"}}`))
			for idx := range 9 {
				sw, sErr := zw.CreateHeader(&zip.FileHeader{
					Name:   fmt.Sprintf("samples/%d_epoch_1.json", idx+1),
					Method: 93,
				})
				require.NoError(t, sErr)
				_, _ = sw.Write([]byte(`{"id":1,"input":"`))
				_, _ = sw.Write(chunk64MiB)
				_, _ = sw.Write([]byte(`"}`))
			}
		})
		_, err = evals.ImportPath(ctx, st, bombZip, red, evals.ImportOptions{})
		require.ErrorIs(t, err, evals.ErrInvalidContainer)

		// Valid .eval archive with per-sample attachments and model step usage cost.
		attZip := makeEvalZip(func(zw *zip.Writer) {
			hw, cErr := zw.CreateHeader(&zip.FileHeader{Name: "header.json", Method: 93})
			require.NoError(t, cErr)
			_, _ = hw.Write([]byte(`{"version":2,"eval":{"eval_id":"att-eval-1","task":"att-task","model":"openai/gpt-4.1"}}`))
			sw, sErr := zw.CreateHeader(&zip.FileHeader{Name: "samples/1_epoch_1.json", Method: 93})
			require.NoError(t, sErr)
			_, _ = sw.Write([]byte(`{
				"id": 1,
				"epoch": 1,
				"input": "attachment://hash_in",
				"target": "42",
				"output": {"completion": "42"},
				"attachments": {"hash_in": "Deduplicated prompt body from archive"},
				"events": [{
					"event": "model",
					"uuid": "step-m1",
					"model": "openai/gpt-4.1",
					"input": "attachment://hash_in",
					"output": {
						"completion": "42",
						"usage": {"input_tokens": 12, "output_tokens": 3, "total_tokens": 15, "cost": 0.0045}
					}
				}]
			}`))
		})
		sumAtt, err := evals.ImportPath(ctx, st, attZip, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 1, sumAtt.WrittenResults)

		require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
			var gotInput string
			var stepCost sql.NullFloat64
			require.NoError(t, db.QueryRowContext(ctx, `
				select c.input::varchar, s.cost
				from eval_cases c
				join eval_results r on r.case_id = c.id and r.experiment_id = c.experiment_id
				join eval_steps s on s.result_id = r.id and s.experiment_id = r.experiment_id
				join eval_experiments e on e.id = c.experiment_id
				where e.source_eval_id = 'att-eval-1'
			`).Scan(&gotInput, &stepCost))
			assert.Equal(t, "Deduplicated prompt body from archive", gotInput)
			require.True(t, stepCost.Valid)
			assert.InDelta(t, 0.0045, stepCost.Float64, 1e-9)
			return nil
		}))
	})

	t.Run("SQLite virtual table exclusion and Inspect attachment expansion cap", func(t *testing.T) {
		t.Parallel()
		st := newEvalTestStore(t)

		ftsPath := filepath.Join(t.TempDir(), "virtual.db")
		vdb, err := sql.Open("sqlite", ftsPath)
		require.NoError(t, err)
		_, err = vdb.ExecContext(ctx, `create virtual table eval_logs using fts5(data)`)
		require.NoError(t, err)
		require.NoError(t, vdb.Close())

		_, err = evals.ImportPath(ctx, st, ftsPath, red, evals.ImportOptions{})
		require.ErrorIs(t, err, evals.ErrInvalidContainer)

		// Attachment bomb inside a sample (> 32 MiB expanded from a single 1 MiB attachment) isolates that sample.
		bombDBPath := filepath.Join(t.TempDir(), "att-bomb.db")
		bdb, err := sql.Open("sqlite", bombDBPath)
		require.NoError(t, err)
		_, err = bdb.ExecContext(ctx, `
			create table attachments (id text, content text);
			create table samples (epoch integer, summary text);
			create table events (sample_id blob, epoch integer, data text);
		`)
		require.NoError(t, err)
		oneMiB := strings.Repeat("X", 1<<20)
		_, err = bdb.ExecContext(ctx, `insert into attachments (id, content) values ('big', ?)`, oneMiB)
		require.NoError(t, err)

		refs := make([]string, 35)
		for i := range refs {
			refs[i] = `"attachment://big"`
		}
		bombSummary := `{"id":"bomb-s","epoch":1,"input":[` + strings.Join(refs, ",") + `]}`
		goodSummary := `{"id":"good-s","epoch":1,"input":"hello","output":{"completion":"ok"}}`
		_, err = bdb.ExecContext(ctx, `insert into samples (epoch, summary) values (1, ?), (1, ?)`, bombSummary, goodSummary)
		require.NoError(t, err)
		_, err = bdb.ExecContext(ctx, `insert into events (sample_id, epoch, data) values (cast('good-s' as blob), 1, '{"event":"tool","id":"t1","function":"sh","result":"done"}')`)
		require.NoError(t, err)
		require.NoError(t, bdb.Close())

		sumBomb, err := evals.ImportPath(ctx, st, bombDBPath, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 1, sumBomb.WrittenResults)
		assert.Equal(t, 1, sumBomb.RejectedResults)
		assert.Equal(t, 1, queryCount(t, st, `select count(*) from eval_steps where source_step_id = 't1'`))
	})

	t.Run("Promptfoo SQLite label matching, multi-provider header isolation, corrupt JSON error, and 520-row JSONL chunk stability", func(t *testing.T) {
		t.Parallel()
		st := newEvalTestStore(t)

		pfDBPath := filepath.Join(t.TempDir(), "pf-label.db")
		pfDB, err := sql.Open("sqlite", pfDBPath)
		require.NoError(t, err)
		_, err = pfDB.ExecContext(ctx, `
			create table evals (id text primary key, created_at integer, description text, config text, prompts text, results text);
			create table eval_results (
				id text primary key, eval_id text, prompt_idx integer, test_idx integer,
				test_case text, prompt text, prompt_id text, provider text,
				latency_ms real, cost real, response text, success boolean, score real
			);
			insert into evals (id, created_at, description, config, prompts) values (
				'eval-sync-1', 1746000000000, 'Promptfoo Label Sync',
				'{"description":"Promptfoo Label Sync"}',
				'[{"id":"sha256-hash-id","label":"v1-concise","provider":"openai:gpt-4o","metrics":{"cost":0.05,"score":1.0,"tokenUsage":{"prompt":50,"completion":10,"total":60}}}]'
			);
			insert into eval_results values (
				'r1', 'eval-sync-1', 0, 0, '{"vars":{"q":"hi"}}', 'Rendered literal prompt text',
				'sha256-hash-id', '"openai:gpt-4o"', 120, 0.05, '{"output":"hello"}', 1, 1.0
			);
		`)
		require.NoError(t, err)
		require.NoError(t, pfDB.Close())

		sumSQLite, err := evals.ImportPath(ctx, st, pfDBPath, red, evals.ImportOptions{})
		require.NoError(t, err)
		require.Len(t, sumSQLite.ExperimentIDs, 1)

		pfJSONPath := filepath.Join(t.TempDir(), "pf-sync.json")
		require.NoError(t, os.WriteFile(pfJSONPath, []byte(`{
			"evalId": "eval-sync-1",
			"description": "Promptfoo Label Sync",
			"prompts": [{"id":"sha256-hash-id","label":"v1-concise","provider":"openai:gpt-4o","metrics":{"cost":0.05,"score":1.0}}],
			"results": [{
				"id": "r1",
				"promptIdx": 0,
				"testIdx": 0,
				"prompt": {"raw":"Rendered literal prompt text","label":"v1-concise"},
				"provider": {"id":"openai:gpt-4o"},
				"vars": {"q":"hi"},
				"response": {"output":"hello"},
				"cost": 0.05,
				"success": true,
				"score": 1.0
			}]
		}`), 0o600))
		sumJSON, err := evals.ImportPath(ctx, st, pfJSONPath, red, evals.ImportOptions{})
		require.NoError(t, err)
		require.Len(t, sumJSON.ExperimentIDs, 1)
		assert.Equal(t, sumSQLite.ExperimentIDs[0], sumJSON.ExperimentIDs[0], "SQLite and JSON exports for the same evalId must share ExperimentID")

		require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
			var variant, curr string
			var cost float64
			require.NoError(t, db.QueryRowContext(ctx, `
				select prompt_variant, cost, cost_currency from eval_experiments where source_eval_id = 'eval-sync-1'
			`).Scan(&variant, &cost, &curr))
			assert.Equal(t, "v1-concise", variant)
			assert.InDelta(t, 0.05, cost, 1e-9)
			assert.Equal(t, "USD", curr)
			return nil
		}))

		// Corrupt Promptfoo SQLite evals.results JSON must fail the container instead of creating a silent empty header.
		corruptDBPath := filepath.Join(t.TempDir(), "pf-corrupt.db")
		cDB, err := sql.Open("sqlite", corruptDBPath)
		require.NoError(t, err)
		_, err = cDB.ExecContext(ctx, `
			create table evals (id text primary key, results text);
			insert into evals values ('bad-eval', '{corrupt');
		`)
		require.NoError(t, err)
		require.NoError(t, cDB.Close())
		_, err = evals.ImportPath(ctx, st, corruptDBPath, red, evals.ImportOptions{})
		require.ErrorIs(t, err, evals.ErrInvalidContainer)

		// 520-line Promptfoo JSONL crossing MaxResultsPerRecord (512) must produce 2 Experiments, not 3.
		var jl bytes.Buffer
		for i := range 512 {
			fmt.Fprintf(&jl, `{"provider":"openai:gpt-4o","prompt":"p","vars":{"i":%d},"response":{"output":"ok"},"score":1}`+"\n", i)
		}
		for i := range 8 {
			fmt.Fprintf(&jl, `{"provider":"anthropic:claude-4","prompt":"p","vars":{"i":%d},"response":{"output":"ok"},"score":1}`+"\n", 512+i)
		}
		jlPath := filepath.Join(t.TempDir(), "chunked-pf.jsonl")
		require.NoError(t, os.WriteFile(jlPath, jl.Bytes(), 0o600))

		sumChunked, err := evals.ImportPath(ctx, st, jlPath, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 2, sumChunked.Experiments)
		assert.Equal(t, 520, sumChunked.WrittenResults)

		// Multi-model Promptfoo JSONL with a trailing corrupt line on chunk 2 must attach the rejection
		// to an existing group without inventing a 3rd empty experiment.
		var trailingFaultJL bytes.Buffer
		for i := range 512 {
			fmt.Fprintf(&trailingFaultJL, `{"provider":"openai:gpt-4o","prompt":"p","vars":{"i":%d},"response":{"output":"ok"},"score":1}`+"\n", i)
		}
		trailingFaultJL.WriteString(`{"provider":"anthropic:claude-4","prompt":"p","vars":{"i":512},"response":{"output":"ok"},"score":1}` + "\n")
		trailingFaultJL.WriteString(`{corrupt-trailing-line` + "\n")
		trailingFaultPath := filepath.Join(t.TempDir(), "chunked-pf-trailing-fault.jsonl")
		require.NoError(t, os.WriteFile(trailingFaultPath, trailingFaultJL.Bytes(), 0o600))

		stTrailing := newEvalTestStore(t)
		sumTrailing, err := evals.ImportPath(ctx, stTrailing, trailingFaultPath, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 2, sumTrailing.Experiments)
		assert.Equal(t, 513, sumTrailing.WrittenResults)
		assert.Equal(t, 1, sumTrailing.RejectedResults)
		assert.Equal(t, 2, queryCount(t, stTrailing, `select count(*) from eval_experiments`))
		assert.Equal(t, 1, queryCount(t, stTrailing, `select coalesce(sum(occurrences), 0)::integer from ingest_rejections where signal = 'evals' and kind = 'eval_refused'`))

		// JSONL where every row fails validation or JSON parsing writes 0 experiments and records rejections.
		allFailedJL := filepath.Join(t.TempDir(), "all-failed.jsonl")
		require.NoError(t, os.WriteFile(allFailedJL, []byte(
			`{"case_id":"bad-only","input":"x","output":"y","trace_id":"not-a-valid-uuid"}`+"\n"+
				`{corrupt-second-line`+"\n",
		), 0o600))
		sumAllBad, err := evals.ImportPath(ctx, stTrailing, allFailedJL, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 0, sumAllBad.Experiments)
		assert.Equal(t, 0, sumAllBad.WrittenResults)
		assert.Equal(t, 2, sumAllBad.RejectedResults)
		assert.Equal(t, 2, queryCount(t, stTrailing, `select count(*) from eval_experiments`))
		assert.Equal(t, 3, queryCount(t, stTrailing, `select coalesce(sum(occurrences), 0)::integer from ingest_rejections where signal = 'evals' and kind = 'eval_refused'`))
	})

	t.Run("Harbor nested jobs-dir, summary grades without trial counts, NaN guard, and separate cache_tokens vs metadata", func(t *testing.T) {
		t.Parallel()
		st := newEvalTestStore(t)

		jobsRoot := filepath.Join(t.TempDir(), "harbor-jobs")
		nestedJob := filepath.Join(jobsRoot, "2026-05-02__12-00-00")
		tGood := filepath.Join(nestedJob, "smoke__001")
		tHugeReward := filepath.Join(nestedJob, "smoke__002")
		require.NoError(t, os.MkdirAll(filepath.Join(tGood, "verifier"), 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(tHugeReward, "verifier"), 0o755))

		require.NoError(t, os.WriteFile(filepath.Join(nestedJob, "config.json"), []byte(`{
			"job_id": "nested-job-42",
			"dataset_name": "swe-bench-verified",
			"agents": [{"name": "terminus-2", "model_name": "openai/gpt-5"}]
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(nestedJob, "result.json"), []byte(`{
			"id": "nested-job-42",
			"n_total_trials": 2,
			"mean_reward": "NaN",
			"stats": {
				"n_trials": 2,
				"n_errors": 0,
				"evals": {
					"terminus-2__gpt-5__swe-bench": {
						"n_trials": 2,
						"n_errors": 0,
						"metrics": [{"resolved_rate": 0.5}]
					}
				}
			}
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(tGood, "result.json"), []byte(`{
			"task_name": "django-1",
			"trial_name": "smoke__001",
			"agent_result": {
				"output": "fixed",
				"n_cache_tokens": 300,
				"metadata": {"turn_limit": 10}
			}
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(tGood, "verifier", "reward.txt"), []byte("1.0\n"), 0o600))

		// Second trial has an oversized reward.txt and is isolated via RowError.
		require.NoError(t, os.WriteFile(filepath.Join(tHugeReward, "result.json"), []byte(`{"task_name":"django-2","trial_name":"smoke__002"}`), 0o600))
		f, err := os.Create(filepath.Join(tHugeReward, "verifier", "reward.txt"))
		require.NoError(t, err)
		require.NoError(t, f.Truncate((64<<20)+16))
		require.NoError(t, f.Close())

		sumHb, err := evals.ImportPath(ctx, st, jobsRoot, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 1, sumHb.Experiments)
		assert.Equal(t, 1, sumHb.WrittenResults)
		assert.Equal(t, 1, sumHb.RejectedResults)

		require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
			var evalSuite, evalID string
			require.NoError(t, db.QueryRowContext(ctx, `
				select evaluation, source_eval_id from eval_experiments
			`).Scan(&evalSuite, &evalID))
			assert.Equal(t, "swe-bench-verified", evalSuite)
			assert.Equal(t, "nested-job-42", evalID)

			// Only resolved_rate should be stored in summary grades (not n_trials or n_errors).
			var gradeNames []string
			rows, qErr := db.QueryContext(ctx, `select name from eval_grades where target_kind = 'experiment'`)
			require.NoError(t, qErr)
			defer rows.Close()
			for rows.Next() {
				var gn string
				require.NoError(t, rows.Scan(&gn))
				gradeNames = append(gradeNames, gn)
			}
			require.NoError(t, rows.Err())
			assert.Equal(t, []string{"resolved_rate"}, gradeNames)

			var extrasStr string
			require.NoError(t, db.QueryRowContext(ctx, `
				select extras::varchar from eval_results where source_result_id = 'smoke__001'
			`).Scan(&extrasStr))
			assert.Contains(t, extrasStr, "cache_tokens")
			assert.Contains(t, extrasStr, "agent_metadata")
			assert.Contains(t, extrasStr, "turn_limit")
			return nil
		}))
	})

	t.Run("scalar and non-eval JSON arrays rejected and multi-model generic envelope shares config", func(t *testing.T) {
		t.Parallel()
		st := newEvalTestStore(t)

		for name, content := range map[string]string{
			"empty.json":     `[]`,
			"scalars.json":   `[1, 2, 3]`,
			"users.json":     `[{"id": 1, "username": "alice"}]`,
			"non_eval.jsonl": `{"id": 1, "username": "alice"}` + "\n" + `{"id": 2, "username": "bob"}` + "\n",
		} {
			p := filepath.Join(t.TempDir(), name)
			require.NoError(t, os.WriteFile(p, []byte(content), 0o600))
			_, err := evals.ImportPath(ctx, st, p, red, evals.ImportOptions{})
			require.ErrorIs(t, err, evals.ErrInvalidContainer, "expected %s to be rejected", name)
		}
		assert.Zero(t, queryCount(t, st, `select count(*) from eval_experiments`))

		envPath := filepath.Join(t.TempDir(), "multi-model.json")
		require.NoError(t, os.WriteFile(envPath, []byte(`{
			"evaluation": "shared-suite",
			"config": {"temperature": 0},
			"metadata": {"team": "core"},
			"cost": 9.99,
			"cases": [{"id": "c1", "input": "2+2", "target": "4"}],
			"results": [
				{"case_id": "c1", "model": "gpt-5", "output": "4", "score": 1.0},
				{"case_id": "c1", "model": "claude-4", "output": "4", "score": 1.0}
			]
		}`), 0o600))
		sumEnv, err := evals.ImportPath(ctx, st, envPath, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 2, sumEnv.Experiments)
		assert.Equal(t, 2, sumEnv.WrittenResults)
		assert.Equal(t, 2, queryCount(t, st, `select count(*) from eval_experiments where config is not null and metadata is not null and cost is null`))
	})

	t.Run("H12 promptfoo ignores high-bit promptIdx without signed int panic", func(t *testing.T) {
		t.Parallel()
		doc, err := evals.DecodeJSONValue([]byte(`{
			"evalId": "pf-high-idx",
			"prompts": [{"id": "p0", "raw": "hello"}],
			"results": [{
				"id": "r1",
				"promptIdx": 18446744073709551615,
				"vars": {"x": "1"},
				"response": {"output": "ok"}
			}]
		}`))
		require.NoError(t, err)
		batches, err := evals.MapPromptfooDocument(doc, "pf", nil, 100)
		require.NoError(t, err)
		require.Len(t, batches, 1)
		require.Len(t, batches[0].Results, 1)
	})

	t.Run("M20 generic JSON array with >64 bytes leading whitespace streams properly", func(t *testing.T) {
		t.Parallel()
		st := newEvalTestStore(t)
		p := filepath.Join(t.TempDir(), "padded-array.json")
		bom := "\xef\xbb\xbf"
		ws := strings.Repeat(" \t\r\n", 40) // 160 bytes of leading whitespace
		body := bom + ws + `[{"case_id":"c1","input":"2+2","output":"4","score":1.0}]`
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))

		format, err := evals.DetectPathFormat(ctx, p)
		require.NoError(t, err)
		assert.Equal(t, evals.FormatGenericJSON, format)

		sum, err := evals.ImportPath(ctx, st, p, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 1, sum.Experiments)
		assert.Equal(t, 1, sum.WrittenResults)
	})

	t.Run("M21 tabular cases and rows compute identical CaseID on explicit target null", func(t *testing.T) {
		t.Parallel()
		st := newEvalTestStore(t)
		p := filepath.Join(t.TempDir(), "null-target.json")
		require.NoError(t, os.WriteFile(p, []byte(`{
			"evaluation": "null-target-suite",
			"cases": [{"id": "c1", "input": "q1", "target": null}],
			"results": [
				{"result_id": "r1", "case_id": "c1", "input": "q1", "target": null, "output": "ok", "score": 1.0},
				{"result_id": "r2", "case_id": "c1", "case": {"input": "q1", "target": null}, "output": "ok2", "score": 0.5}
			]
		}`), 0o600))
		sum, err := evals.ImportPath(ctx, st, p, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 2, sum.WrittenResults)
		assert.Equal(t, 1, queryCount(t, st, `select count(*) from eval_cases`))
		assert.Equal(t, 2, queryCount(t, st, `select count(*) from eval_results r join eval_cases c on r.experiment_id = c.experiment_id and r.case_id = c.id`))
	})
}

func TestPromptfooLargePromptIdxAndAssertionFailureClassification(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	red := redactiontest.Default(t)

	t.Run("promptIdx above MaxInt64 never wraps negative or panics", func(t *testing.T) {
		t.Parallel()
		st := newEvalTestStore(t)

		rawDoc, err := evals.DecodeJSONValue([]byte(`{
			"evalId": "pf-uint64-idx",
			"prompts": [
				{"id": "p-alpha", "label": "alpha", "provider": "openai:gpt-4o"}
			],
			"results": {
				"version": 3,
				"results": [
					{
						"id": "r-max-u64",
						"promptIdx": 18446744073709551615,
						"promptId": "p-alpha",
						"testIdx": 0,
						"vars": {"q": "hi"},
						"response": {"output": "hello"},
						"success": true
					},
					{
						"id": "r-high-u64-no-id",
						"promptIdx": 9223372036854775808,
						"testIdx": 1,
						"provider": {"id": "openai:gpt-4o"},
						"vars": {"q": "bye"},
						"response": {"output": "goodbye"},
						"success": true
					}
				]
			}
		}`))
		require.NoError(t, err)

		batches, err := evals.MapPromptfooDocument(rawDoc, "pf-uint64", nil, 1_700_000_000_000_000_000)
		require.NoError(t, err)
		require.Len(t, batches, 2)

		// Also verify empty prompts slice does not panic with promptIdx > MaxInt64.
		emptyPromptDoc, err := evals.DecodeJSONValue([]byte(`{
			"evalId": "pf-uint64-empty-prompts",
			"results": [{
				"id": "r-empty",
				"promptIdx": 18446744073709551615,
				"provider": "openai:gpt-4o",
				"vars": {"q": "ok"},
				"response": {"output": "ok"},
				"success": true
			}]
		}`))
		require.NoError(t, err)
		emptyBatches, err := evals.MapPromptfooDocument(emptyPromptDoc, "pf-uint64-empty", nil, 1_700_000_000_000_000_000)
		require.NoError(t, err)
		require.Len(t, emptyBatches, 1)

		for _, b := range batches {
			_, inErr := evals.IngestExperiment(ctx, st, b, red)
			require.NoError(t, inErr)
		}
		assert.Equal(t, 2, queryCount(t, st, `select count(*) from eval_results`))
	})

	t.Run("Promptfoo failureReason 1 assertion mismatch stays failed without inflating error count", func(t *testing.T) {
		t.Parallel()
		st := newEvalTestStore(t)

		p := filepath.Join(t.TempDir(), "promptfoo-assert-fail.json")
		require.NoError(t, os.WriteFile(p, []byte(`{
			"evalId": "pf-assert-vs-err",
			"config": {"description": "Assertion Error Split"},
			"results": {
				"version": 3,
				"results": [
					{
						"id": "assert-no-reason",
						"testIdx": 0,
						"provider": {"id": "openai:gpt-4o"},
						"vars": {"q": "capital of France"},
						"response": {"output": "Lyon"},
						"error": "Expected output to contain Paris",
						"failureReason": 1,
						"success": false,
						"score": 0,
						"gradingResult": {"pass": false, "score": 0}
					},
					{
						"id": "assert-with-reason",
						"testIdx": 1,
						"provider": {"id": "openai:gpt-4o"},
						"vars": {"q": "2+2"},
						"response": {"output": "5"},
						"error": "Assertion mismatch: expected 4",
						"failureReason": 1,
						"success": false,
						"score": 0,
						"gradingResult": {"pass": false, "score": 0, "reason": "Wrong sum"}
					},
					{
						"id": "assert-no-grade",
						"testIdx": 2,
						"provider": {"id": "openai:gpt-4o"},
						"vars": {"q": "3+3"},
						"response": {"output": "7"},
						"error": "Expected 6",
						"failureReason": 1
					},
					{
						"id": "exec-error",
						"testIdx": 3,
						"provider": {"id": "openai:gpt-4o"},
						"vars": {"q": "4+4"},
						"error": "HTTP 500 upstream timeout",
						"failureReason": 2,
						"success": false
					}
				]
			}
		}`), 0o600))

		sum, err := evals.ImportPath(ctx, st, p, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 1, sum.Experiments)
		assert.Equal(t, 4, sum.WrittenResults)

		runs, err := evals.ListRuns(ctx, st, evals.ListRunsOptions{})
		require.NoError(t, err)
		require.Len(t, runs, 1)
		assert.True(t, runs[0].HasError, "exec-error row should still set HasError")

		detail, err := evals.GetRun(ctx, st, runs[0].ID)
		require.NoError(t, err)
		byResultID := map[string]evals.ResultDetail{}
		for _, c := range detail.Cases {
			for _, r := range c.Results {
				if r.SourceResultID != nil {
					byResultID[*r.SourceResultID] = r
				}
			}
		}

		rNoReason := byResultID["assert-no-reason"]
		require.NotNil(t, rNoReason.Status)
		assert.Equal(t, "failed", *rNoReason.Status)
		assert.False(t, rNoReason.HasError)
		assert.Nil(t, rNoReason.ErrorMessage)
		require.Len(t, rNoReason.Grades, 1)
		require.NotNil(t, rNoReason.Grades[0].Explanation)
		assert.Equal(t, "Expected output to contain Paris", *rNoReason.Grades[0].Explanation)

		rWithReason := byResultID["assert-with-reason"]
		require.NotNil(t, rWithReason.Status)
		assert.Equal(t, "failed", *rWithReason.Status)
		assert.False(t, rWithReason.HasError)
		assert.Nil(t, rWithReason.ErrorMessage)
		require.Len(t, rWithReason.Grades, 1)
		require.NotNil(t, rWithReason.Grades[0].Explanation)
		assert.Equal(t, "Wrong sum", *rWithReason.Grades[0].Explanation)
		assert.Contains(t, string(rWithReason.Extras), "Assertion mismatch: expected 4")

		rNoGrade := byResultID["assert-no-grade"]
		require.NotNil(t, rNoGrade.Status)
		assert.Equal(t, "failed", *rNoGrade.Status)
		assert.False(t, rNoGrade.HasError)
		assert.Nil(t, rNoGrade.ErrorMessage)
		assert.Contains(t, string(rNoGrade.Extras), "Expected 6")

		rExecErr := byResultID["exec-error"]
		require.NotNil(t, rExecErr.Status)
		assert.Equal(t, "error", *rExecErr.Status)
		assert.True(t, rExecErr.HasError)
		require.NotNil(t, rExecErr.ErrorMessage)
		assert.Equal(t, "HTTP 500 upstream timeout", *rExecErr.ErrorMessage)

		// Verify SearchRunSummariesJSON counts only exec-error (errorCount == 1), not the 3 assertion failures.
		require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
			raw, qErr := evals.SearchRunSummariesJSON(ctx, db, evals.SearchRunSummariesOptions{})
			require.NoError(t, qErr)
			var summaries []map[string]any
			require.NoError(t, json.Unmarshal(raw, &summaries))
			require.Len(t, summaries, 1)
			assert.EqualValues(t, 1, summaries[0]["errorCount"])
			assert.EqualValues(t, 4, summaries[0]["failedCount"])
			return nil
		}))
	})
}

func TestInspectMapperSaturatingUint64Additions(t *testing.T) {
	t.Parallel()

	doc, err := evals.DecodeJSONValue([]byte(fmt.Sprintf(`{
		"version": 2,
		"eval": {"eval_id": "ins-sat-1", "task": "sat-task", "model": "openai/gpt-4.1"},
		"stats": {
			"model_usage": {
				"model-a": {"input_tokens": %d, "output_tokens": %d, "total_tokens": %d},
				"model-b": {"input_tokens": 100, "output_tokens": 200, "total_tokens": 300}
			}
		},
		"samples": [
			{
				"id": 1,
				"epoch": 1,
				"input": "hello",
				"output": {"completion": "world"},
				"model_usage": {
					"model-a": {"input_tokens": %d, "output_tokens": %d, "total_tokens": %d},
					"model-b": {"input_tokens": 50, "output_tokens": 50, "total_tokens": 100}
				},
				"events": [
					{
						"event": "model",
						"model": "openai/gpt-4.1",
						"timestamp": %d,
						"working_time": 10.0,
						"output": {"completion": "world"}
					}
				]
			}
		]
	}`, uint64(math.MaxUint64-5), uint64(math.MaxUint64-5), uint64(math.MaxUint64-5),
		uint64(math.MaxUint64-5), uint64(math.MaxUint64-5), uint64(math.MaxUint64-5),
		uint64(math.MaxUint64-100))))
	require.NoError(t, err)

	batch, err := evals.MapInspectDocument(doc, "sat", nil, 1_700_000_000_000_000_000)
	require.NoError(t, err)

	require.NotNil(t, batch.InputTokens)
	require.NotNil(t, batch.OutputTokens)
	require.NotNil(t, batch.TotalTokens)
	assert.Equal(t, uint64(math.MaxUint64), *batch.InputTokens)
	assert.Equal(t, uint64(math.MaxUint64), *batch.OutputTokens)
	assert.Equal(t, uint64(math.MaxUint64), *batch.TotalTokens)

	require.Len(t, batch.Results, 1)
	res := batch.Results[0]
	require.NotNil(t, res.InputTokens)
	require.NotNil(t, res.OutputTokens)
	require.NotNil(t, res.TotalTokens)
	assert.Equal(t, uint64(math.MaxUint64), *res.InputTokens)
	assert.Equal(t, uint64(math.MaxUint64), *res.OutputTokens)
	assert.Equal(t, uint64(math.MaxUint64), *res.TotalTokens)

	require.Len(t, res.Steps, 1)
	step := res.Steps[0]
	require.NotNil(t, step.StartTime)
	require.NotNil(t, step.EndTime)
	assert.Equal(t, uint64(math.MaxUint64), *step.EndTime)
	assert.GreaterOrEqual(t, *step.EndTime, *step.StartTime)
}

func TestHarborATIFStepHierarchyAndSubagents(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newEvalTestStore(t)
	red := redactiontest.Default(t)

	trialDir := filepath.Join(t.TempDir(), "cpu-spike__trial01")
	require.NoError(t, os.MkdirAll(filepath.Join(trialDir, "agent"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(trialDir, "verifier"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "result.json"), []byte(`{
		"id": "trial-hier-01",
		"task_name": "cpu-spike",
		"trial_name": "cpu-spike__trial01",
		"agent_info": {"name": "orca-agent", "model_info": {"name": "glm-5"}}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "verifier", "reward.txt"), []byte("1.0\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "agent", "subagent_metrics.json"), []byte(`{
		"schema_version": "ATIF-v1.6",
		"trajectory_id": "sub-traj-metrics",
		"session_id": "sub-metrics",
		"agent": {"name": "metrics-subagent", "model_name": "glm-5-mini"},
		"steps": [
			{
				"step_id": 1,
				"timestamp": "2026-05-01T10:00:05Z",
				"source": "agent",
				"model_name": "glm-5-mini",
				"tool_calls": [
					{"tool_call_id": "call_1", "function_name": "promql_query", "arguments": {"q": "rate(cpu[5m])"}}
				],
				"observation": {
					"results": [
						{"source_call_id": "call_1", "content": "0.95", "exit_code": 0}
					]
				}
			}
		]
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "agent", "trajectory.json"), []byte(`{
		"schema_version": "ATIF-v1.6",
		"trajectory_id": "traj-hier-01",
		"agent": {"name": "orca-agent", "model_name": "glm-5"},
		"steps": [
			{"step_id": 1, "source": "user", "message": "Diagnose CPU spike"},
			{
				"step_id": 2,
				"timestamp": "2026-05-01T10:00:02Z",
				"source": "agent",
				"model_name": "glm-5",
				"message": "Inspecting host and metrics",
				"tool_calls": [
					{"tool_call_id": "call_1", "function_name": "bash_command", "arguments": {"cmd": "top -b -n1"}},
					{"tool_call_id": "call_2", "function_name": "query_metrics", "arguments": {"service": "checkout"}}
				],
				"observation": {
					"results": [
						{"source_call_id": "call_1", "content": "pid 42 99%", "exit_code": 0},
						{
							"source_call_id": "call_2",
							"content": "delegated metrics scan",
							"exit_code": 0,
							"subagent_trajectory_ref": {
								"session_id": "sub-metrics",
								"trajectory_path": "subagent_metrics.json"
							}
						}
					]
				}
			},
			{
				"timestamp": "2026-05-01T10:00:08Z",
				"source": "agent",
				"model_name": "glm-5",
				"tool_calls": [
					{"tool_call_id": "call_3", "function_name": "read_file", "arguments": {"path": "/app/main.go"}}
				],
				"observation": {
					"results": [
						{"source_call_id": "call_3", "content": "func spin() {}"}
					]
				}
			},
			{
				"step_id": 4,
				"timestamp": "2026-05-01T10:00:09Z",
				"source": "environment",
				"name": "extra_env_note",
				"tool_call_id": "call_3",
				"content": "profiler snapshot saved"
			}
		]
	}`), 0o600))

	sum, err := evals.ImportPath(ctx, st, trialDir, red, evals.ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, 1, sum.Experiments)
	assert.Equal(t, 1, sum.WrittenResults)

	runs, err := evals.ListRuns(ctx, st, evals.ListRunsOptions{})
	require.NoError(t, err)
	require.Len(t, runs, 1)

	detail, err := evals.GetRun(ctx, st, runs[0].ID)
	require.NoError(t, err)
	require.Len(t, detail.Cases, 1)
	require.Len(t, detail.Cases[0].Results, 1)
	steps := detail.Cases[0].Results[0].Steps
	require.Len(t, steps, 8)

	// Step 0: model glm-5 (depth 0, childCount 0; causal turn root for Steps 1 and 2).
	assert.Equal(t, "model", *steps[0].Kind)
	assert.Equal(t, "glm-5", *steps[0].Name)
	assert.Nil(t, steps[0].ParentStepID)
	assert.Nil(t, steps[0].TurnStepID)
	assert.Equal(t, 0, steps[0].Depth)
	assert.Equal(t, 0, steps[0].ChildCount)

	// Step 1: tool bash_command (depth 0, parent nil, turn Step 0).
	assert.Equal(t, "tool", *steps[1].Kind)
	assert.Equal(t, "bash_command", *steps[1].Name)
	assert.Nil(t, steps[1].ParentStepID)
	require.NotNil(t, steps[1].TurnStepID)
	assert.Equal(t, steps[0].ID, *steps[1].TurnStepID)
	assert.Equal(t, 0, steps[1].Depth)
	assert.Equal(t, 0, steps[1].ChildCount)

	// Step 2: tool query_metrics (depth 0, parent nil, turn Step 0, childCount 2: subagent model + subagent tool).
	assert.Equal(t, "tool", *steps[2].Kind)
	assert.Equal(t, "query_metrics", *steps[2].Name)
	assert.Nil(t, steps[2].ParentStepID)
	require.NotNil(t, steps[2].TurnStepID)
	assert.Equal(t, steps[0].ID, *steps[2].TurnStepID)
	assert.Equal(t, 0, steps[2].Depth)
	assert.Equal(t, 2, steps[2].ChildCount)

	// Step 3: subagent model glm-5-mini (depth 1, parent Step 2, turn nil, childCount 0).
	assert.Equal(t, "model", *steps[3].Kind)
	assert.Equal(t, "glm-5-mini", *steps[3].Name)
	require.NotNil(t, steps[3].ParentStepID)
	assert.Equal(t, steps[2].ID, *steps[3].ParentStepID)
	assert.Nil(t, steps[3].TurnStepID)
	assert.Equal(t, 1, steps[3].Depth)
	assert.Equal(t, 0, steps[3].ChildCount)

	// Step 4: subagent tool promql_query (depth 1, enclosing containment parent Step 2, turn Step 3).
	assert.Equal(t, "tool", *steps[4].Kind)
	assert.Equal(t, "promql_query", *steps[4].Name)
	require.NotNil(t, steps[4].ParentStepID)
	assert.Equal(t, steps[2].ID, *steps[4].ParentStepID)
	require.NotNil(t, steps[4].TurnStepID)
	assert.Equal(t, steps[3].ID, *steps[4].TurnStepID)
	assert.Equal(t, 1, steps[4].Depth)
	assert.Equal(t, 0, steps[4].ChildCount)

	// Step 5: pure tool-call model turn without step_id/message/reasoning/metrics still emitted.
	assert.Equal(t, "model", *steps[5].Kind)
	assert.Equal(t, "glm-5", *steps[5].Name)
	assert.Nil(t, steps[5].SourceStepID)
	assert.Nil(t, steps[5].ParentStepID)
	assert.Nil(t, steps[5].TurnStepID)
	assert.Equal(t, 0, steps[5].Depth)
	assert.Equal(t, 0, steps[5].ChildCount)

	// Step 6: tool read_file (depth 0, parent nil, turn Step 5, childCount 1 extra observation).
	assert.Equal(t, "tool", *steps[6].Kind)
	assert.Equal(t, "read_file", *steps[6].Name)
	assert.Nil(t, steps[6].ParentStepID)
	require.NotNil(t, steps[6].TurnStepID)
	assert.Equal(t, steps[5].ID, *steps[6].TurnStepID)
	assert.Equal(t, 0, steps[6].Depth)
	assert.Equal(t, 1, steps[6].ChildCount)

	// Step 7: unconsumed standalone observation contained under tool read_file (depth 1, parent Step 6).
	assert.Equal(t, "observation", *steps[7].Kind)
	assert.Equal(t, "extra_env_note", *steps[7].Name)
	require.NotNil(t, steps[7].ParentStepID)
	assert.Equal(t, steps[6].ID, *steps[7].ParentStepID)
	assert.Nil(t, steps[7].TurnStepID)
	assert.Equal(t, 1, steps[7].Depth)
	assert.Equal(t, 0, steps[7].ChildCount)

	// Also verify GetCaseJSON returns identical flattened tree order, parentStepID, turnStepID, depth, childCount, and turn rollups.
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		caseRaw, jErr := evals.GetCaseJSON(ctx, db, []string{runs[0].ID}, "cpu-spike")
		require.NoError(t, jErr)
		var caseDoc struct {
			Results []struct {
				TurnCount int64  `json:"turnCount"`
				TurnMask  string `json:"turnMask"`
			} `json:"results"`
			Steps []evals.StepDetail `json:"steps"`
		}
		require.NoError(t, json.Unmarshal(caseRaw, &caseDoc))
		require.Len(t, caseDoc.Results, 1)
		assert.Equal(t, int64(4), caseDoc.Results[0].TurnCount)
		assert.Equal(t, "stso", caseDoc.Results[0].TurnMask)
		require.Len(t, caseDoc.Steps, 8)
		for i := range steps {
			assert.Equal(t, steps[i].ID, caseDoc.Steps[i].ID)
			assert.Equal(t, steps[i].ParentStepID, caseDoc.Steps[i].ParentStepID)
			assert.Equal(t, steps[i].TurnStepID, caseDoc.Steps[i].TurnStepID)
			assert.Equal(t, steps[i].Depth, caseDoc.Steps[i].Depth)
			assert.Equal(t, steps[i].ChildCount, caseDoc.Steps[i].ChildCount)
		}
		return nil
	}))
}

func TestInspectStepHierarchyEventsAndMessagesFallback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newEvalTestStore(t)
	red := redactiontest.Default(t)

	archivePath := filepath.Join(t.TempDir(), "2026-05-03_hier-eval_run88.eval")
	var archiveBuf bytes.Buffer
	zw := zip.NewWriter(&archiveBuf)
	writeZipEntry(t, zw, "header.json", zip.Deflate, []byte(`{
		"version": 2,
		"status": "success",
		"eval": {"eval_id": "inspect-hier-88", "task": "hier-eval", "model": "openai/gpt-4.1"}
	}`))
	writeZipEntry(t, zw, "samples/1_epoch_1.json", zip.Deflate, []byte(`{
		"id": "events-hier",
		"epoch": 1,
		"uuid": "samp-events-1",
		"input": "Inspect events hierarchy",
		"output": {"completion": "done"},
		"events": [
			{"event": "span_begin", "id": "span-root", "name": "solver_loop", "type": "solver", "timestamp": "2026-05-03T08:00:00Z"},
			{"event": "subtask", "id": "sub-1", "span_id": "span-root", "name": "diagnose", "type": "subtask", "input": {"k": "v"}, "result": "ok", "timestamp": "2026-05-03T08:00:01Z"},
			{
				"event": "model",
				"model": "openai/gpt-4.1",
				"span_id": "sub-1",
				"timestamp": "2026-05-03T08:00:02Z",
				"working_time": 0.4,
				"output": {
					"choices": [
						{
							"message": {
								"role": "assistant",
								"tool_calls": [
									{"id": "tc-1", "function": "search_logs"},
									{"id": "tc-2", "function": "read_metric"}
								]
							}
						}
					]
				}
			},
			{"event": "tool", "id": "tc-1", "span_id": "sub-1", "function": "search_logs", "arguments": {"q": "oom"}, "result": "found", "timestamp": "2026-05-03T08:00:03Z"},
			{"event": "tool", "id": "tc-2", "span_id": "sub-1", "function": "read_metric", "arguments": {"m": "rss"}, "result": "4GB", "timestamp": "2026-05-03T08:00:04Z"},
			{"event": "tool", "id": "tc-span-only", "span_id": "span-root", "function": "cleanup", "arguments": {}, "result": "cleaned", "timestamp": "2026-05-03T08:00:05Z"},
			{"event": "span_end", "id": "span-root", "timestamp": "2026-05-03T08:00:06Z"}
		]
	}`))
	writeZipEntry(t, zw, "samples/2_epoch_1.json", zip.Deflate, []byte(`{
		"id": "messages-fallback",
		"epoch": 1,
		"uuid": "samp-msgs-2",
		"input": "Messages fallback hierarchy",
		"output": {"completion": "ok"},
		"messages": [
			{"role": "user", "content": "Check status"},
			{
				"role": "assistant",
				"model": "openai/gpt-4.1",
				"tool_calls": [
					{"id": "mcall-1", "function": {"name": "status_tool", "arguments": {"env": "prod"}}},
					{"id": "mcall-2", "function": {"name": "diff_tool", "arguments": {"ref": "HEAD"}}}
				]
			},
			{"role": "tool", "tool_call_id": "mcall-1", "content": "degraded"},
			{"role": "tool", "tool_call_id": "mcall-2", "content": "no diff"}
		]
	}`))
	require.NoError(t, zw.Close())
	require.NoError(t, os.WriteFile(archivePath, archiveBuf.Bytes(), 0o600))

	sum, err := evals.ImportPath(ctx, st, archivePath, red, evals.ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, 2, sum.WrittenResults)

	runs, err := evals.ListRuns(ctx, st, evals.ListRunsOptions{})
	require.NoError(t, err)
	require.Len(t, runs, 1)

	detail, err := evals.GetRun(ctx, st, runs[0].ID)
	require.NoError(t, err)
	require.Len(t, detail.Cases, 2)

	byCase := map[string]evals.CaseDetail{}
	for _, c := range detail.Cases {
		byCase[*c.SourceCaseID] = c
	}

	evSteps := byCase["events-hier"].Results[0].Steps
	require.Len(t, evSteps, 6)
	// span-root (depth 0, children: sub-1 + tc-span-only = 2)
	assert.Equal(t, "span", *evSteps[0].Kind)
	assert.Equal(t, "solver_loop", *evSteps[0].Name)
	assert.Equal(t, 0, evSteps[0].Depth)
	assert.Equal(t, 2, evSteps[0].ChildCount)
	require.NotNil(t, evSteps[0].Duration)
	assert.Equal(t, "6000000000", *evSteps[0].Duration)

	// sub-1 (depth 1 under span-root, childCount 3: model + tc-1 + tc-2)
	assert.Equal(t, "subtask", *evSteps[1].Kind)
	require.NotNil(t, evSteps[1].ParentStepID)
	assert.Equal(t, evSteps[0].ID, *evSteps[1].ParentStepID)
	assert.Equal(t, 1, evSteps[1].Depth)
	assert.Equal(t, 3, evSteps[1].ChildCount)

	// model (depth 2 under sub-1, childCount 0; causal turn root for tc-1 and tc-2)
	assert.Equal(t, "model", *evSteps[2].Kind)
	assert.Nil(t, evSteps[2].SourceStepID)
	require.NotNil(t, evSteps[2].ParentStepID)
	assert.Equal(t, evSteps[1].ID, *evSteps[2].ParentStepID)
	assert.Nil(t, evSteps[2].TurnStepID)
	assert.Equal(t, 2, evSteps[2].Depth)
	assert.Equal(t, 0, evSteps[2].ChildCount)

	// tc-1, tc-2 (depth 2 under sub-1 sharing enclosing containment, paired via turnStepID to model)
	assert.Equal(t, "search_logs", *evSteps[3].Name)
	require.NotNil(t, evSteps[3].ParentStepID)
	assert.Equal(t, evSteps[1].ID, *evSteps[3].ParentStepID)
	require.NotNil(t, evSteps[3].TurnStepID)
	assert.Equal(t, evSteps[2].ID, *evSteps[3].TurnStepID)
	assert.Equal(t, 2, evSteps[3].Depth)
	assert.Equal(t, "read_metric", *evSteps[4].Name)
	require.NotNil(t, evSteps[4].ParentStepID)
	assert.Equal(t, evSteps[1].ID, *evSteps[4].ParentStepID)
	require.NotNil(t, evSteps[4].TurnStepID)
	assert.Equal(t, evSteps[2].ID, *evSteps[4].TurnStepID)
	assert.Equal(t, 2, evSteps[4].Depth)

	// tc-span-only (depth 1 directly under span-root, no causal model turn)
	assert.Equal(t, "cleanup", *evSteps[5].Name)
	require.NotNil(t, evSteps[5].ParentStepID)
	assert.Equal(t, evSteps[0].ID, *evSteps[5].ParentStepID)
	assert.Nil(t, evSteps[5].TurnStepID)
	assert.Equal(t, 1, evSteps[5].Depth)

	// Sample 2: messages[] fallback with content-less assistant turn.
	msgSteps := byCase["messages-fallback"].Results[0].Steps
	require.Len(t, msgSteps, 3)
	assert.Equal(t, "model", *msgSteps[0].Kind)
	assert.Nil(t, msgSteps[0].SourceStepID)
	assert.Nil(t, msgSteps[0].TurnStepID)
	assert.Equal(t, 0, msgSteps[0].Depth)
	assert.Equal(t, 0, msgSteps[0].ChildCount)
	for _, childIdx := range []int{1, 2} {
		assert.Equal(t, "tool", *msgSteps[childIdx].Kind)
		assert.Nil(t, msgSteps[childIdx].ParentStepID)
		require.NotNil(t, msgSteps[childIdx].TurnStepID)
		assert.Equal(t, msgSteps[0].ID, *msgSteps[childIdx].TurnStepID)
		assert.Equal(t, 0, msgSteps[childIdx].Depth)
		assert.Equal(t, 0, msgSteps[childIdx].ChildCount)
	}

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		viewRaw, vErr := evals.GetRunViewJSON(ctx, db, runs[0].ID, nil)
		require.NoError(t, vErr)
		var viewDoc struct {
			Results []struct {
				CaseID    string `json:"caseID"`
				TurnCount int64  `json:"turnCount"`
				TurnMask  string `json:"turnMask"`
			} `json:"results"`
		}
		require.NoError(t, json.Unmarshal(viewRaw, &viewDoc))
		require.Len(t, viewDoc.Results, 2)
		byCaseID := map[string]struct {
			cnt  int64
			mask string
		}{}
		for _, r := range viewDoc.Results {
			byCaseID[r.CaseID] = struct {
				cnt  int64
				mask string
			}{cnt: r.TurnCount, mask: r.TurnMask}
		}
		assert.Equal(t, int64(4), byCaseID[byCase["events-hier"].ID].cnt)
		assert.Equal(t, "ssmo", byCaseID[byCase["events-hier"].ID].mask)
		assert.Equal(t, int64(1), byCaseID[byCase["messages-fallback"].ID].cnt)
		assert.Equal(t, "m", byCaseID[byCase["messages-fallback"].ID].mask)
		return nil
	}))
}

func TestPromptfooAndTabularStepParentHierarchy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newEvalTestStore(t)
	red := redactiontest.Default(t)

	// 1. Promptfoo v3 JSON with explicit toolCalls parentStepID AND multi-turn messages.
	pfPath := filepath.Join(t.TempDir(), "promptfoo-hier.json")
	require.NoError(t, os.WriteFile(pfPath, []byte(`{
		"evalId": "pf-hier-1",
		"results": {
			"version": 3,
			"results": [
				{
					"id": "pf-turns",
					"testIdx": 0,
					"promptIdx": 0,
					"provider": {"id": "openai:gpt-4.1"},
					"vars": {"q": "latency"},
					"response": {
						"output": "done",
						"messages": [
							{"role": "user", "content": "Check latency"},
							{
								"role": "assistant",
								"toolCalls": [
									{"id": "pcall-1", "name": "query_p99", "arguments": {"svc": "api"}}
								]
							},
							{"role": "tool", "tool_call_id": "pcall-1", "content": "420ms"}
						]
					},
					"success": true
				},
				{
					"id": "pf-explicit",
					"testIdx": 1,
					"promptIdx": 0,
					"provider": {"id": "openai:gpt-4.1"},
					"vars": {"q": "cache"},
					"response": {
						"output": "ok",
						"toolCalls": [
							{"id": "root-call", "name": "outer"},
							{"id": "child-call", "parentStepID": "root-call", "name": "inner"}
						]
					},
					"success": true
				}
			]
		}
	}`), 0o600))

	sumPF, err := evals.ImportPath(ctx, st, pfPath, red, evals.ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, 2, sumPF.WrittenResults)

	// 2. Tabular JSONL with sibling parent_step_id references (including legacy model parents and explicit turn_step_id).
	tabPath := filepath.Join(t.TempDir(), "tabular-hier.jsonl")
	require.NoError(t, os.WriteFile(tabPath, []byte(
		`{"source_case_id":"tab-case-1","source_result_id":"tab-res-1","input":"check tree","output":"ok","steps":[{"source_step_id":"child-early","parent_step_id":"turn-root","kind":"tool","name":"earlier_listed_child"},{"source_step_id":"turn-root","kind":"model","name":"gpt-5"},{"source_step_id":"child-late","parent_id":"turn-root","kind":"tool","name":"later_listed_child"}]}`+"\n"+
			`{"source_case_id":"tab-case-2","source_result_id":"tab-res-2","input":"nested turn","output":"ok","steps":[{"source_step_id":"sub-agent","kind":"tool","name":"delegate"},{"source_step_id":"sub-model","parent_step_id":"sub-agent","kind":"model","name":"gpt-5-mini"},{"source_step_id":"sub-tool-legacy","parent_step_id":"sub-model","kind":"tool","name":"sub_exec"},{"source_step_id":"sub-tool-explicit","parent_step_id":"sub-agent","turn_step_id":"sub-model","kind":"tool","name":"sub_read"}]}`+"\n",
	), 0o600))

	sumTab, err := evals.ImportPath(ctx, st, tabPath, red, evals.ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, 2, sumTab.WrittenResults)

	runs, err := evals.ListRuns(ctx, st, evals.ListRunsOptions{})
	require.NoError(t, err)
	require.Len(t, runs, 2)

	for _, r := range runs {
		detail, gErr := evals.GetRun(ctx, st, r.ID)
		require.NoError(t, gErr)
		if r.Source == "promptfoo" {
			turnSteps := detail.Cases[0].Results[0].Steps
			require.Len(t, turnSteps, 2)
			assert.Equal(t, "model", *turnSteps[0].Kind)
			assert.Equal(t, 0, turnSteps[0].Depth)
			assert.Equal(t, 0, turnSteps[0].ChildCount)
			assert.Equal(t, "tool", *turnSteps[1].Kind)
			assert.Nil(t, turnSteps[1].ParentStepID)
			require.NotNil(t, turnSteps[1].TurnStepID)
			assert.Equal(t, turnSteps[0].ID, *turnSteps[1].TurnStepID)
			assert.Equal(t, 0, turnSteps[1].Depth)

			expSteps := detail.Cases[1].Results[0].Steps
			require.Len(t, expSteps, 2)
			assert.Equal(t, "outer", *expSteps[0].Name)
			assert.Equal(t, 0, expSteps[0].Depth)
			assert.Equal(t, 1, expSteps[0].ChildCount)
			assert.Equal(t, "inner", *expSteps[1].Name)
			require.NotNil(t, expSteps[1].ParentStepID)
			assert.Equal(t, expSteps[0].ID, *expSteps[1].ParentStepID)
			assert.Nil(t, expSteps[1].TurnStepID)
			assert.Equal(t, 1, expSteps[1].Depth)
			continue
		}

		// Case 1: legacy tool->model parent_step_id normalizes to turnStepID=turn-root.ID and parentStepID=nil at depth 0.
		tabSteps := detail.Cases[0].Results[0].Steps
		require.Len(t, tabSteps, 3)
		assert.Equal(t, "child-early", *tabSteps[0].SourceStepID)
		assert.Equal(t, 0, tabSteps[0].Depth)
		assert.Nil(t, tabSteps[0].ParentStepID)
		require.NotNil(t, tabSteps[0].TurnStepID)
		assert.Equal(t, tabSteps[1].ID, *tabSteps[0].TurnStepID)
		assert.Equal(t, "turn-root", *tabSteps[1].SourceStepID)
		assert.Equal(t, 0, tabSteps[1].Depth)
		assert.Equal(t, 0, tabSteps[1].ChildCount)
		assert.Nil(t, tabSteps[1].TurnStepID)
		assert.Equal(t, "child-late", *tabSteps[2].SourceStepID)
		assert.Nil(t, tabSteps[2].ParentStepID)
		require.NotNil(t, tabSteps[2].TurnStepID)
		assert.Equal(t, tabSteps[1].ID, *tabSteps[2].TurnStepID)
		assert.Equal(t, 0, tabSteps[2].Depth)

		// Case 2: nested legacy tool lifts parent_step_id to enclosing sub-agent, matching explicit turn_step_id row.
		nestedSteps := detail.Cases[1].Results[0].Steps
		require.Len(t, nestedSteps, 4)
		assert.Equal(t, "sub-agent", *nestedSteps[0].SourceStepID)
		assert.Equal(t, 0, nestedSteps[0].Depth)
		assert.Equal(t, 3, nestedSteps[0].ChildCount)
		assert.Equal(t, "sub-model", *nestedSteps[1].SourceStepID)
		assert.Equal(t, 1, nestedSteps[1].Depth)
		assert.Equal(t, nestedSteps[0].ID, *nestedSteps[1].ParentStepID)
		assert.Nil(t, nestedSteps[1].TurnStepID)
		for _, toolIdx := range []int{2, 3} {
			assert.Equal(t, 1, nestedSteps[toolIdx].Depth)
			require.NotNil(t, nestedSteps[toolIdx].ParentStepID)
			assert.Equal(t, nestedSteps[0].ID, *nestedSteps[toolIdx].ParentStepID)
			require.NotNil(t, nestedSteps[toolIdx].TurnStepID)
			assert.Equal(t, nestedSteps[1].ID, *nestedSteps[toolIdx].TurnStepID)
		}
	}
}

func TestHarborBundleAndImportCaseReconciliation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	red := redactiontest.Default(t)

	t.Run("mixed succeeded ATIF trajectory and errored no-trajectory repeat unify into one Case", func(t *testing.T) {
		t.Parallel()
		st := newEvalTestStore(t)

		jobDir := filepath.Join(t.TempDir(), "mixed-job")
		require.NoError(t, os.MkdirAll(jobDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(jobDir, "config.json"), []byte(`{
			"job_name": "mixed-case-id-job",
			"dataset_name": "o11y-bench",
			"agents": [{"name": "opencode", "model_name": "opencode-go/kimi-k3"}]
		}`), 0o600))

		// Errored repeat sorts before succeeded repeat and has no trajectory.json.
		errDir := filepath.Join(jobDir, "cache-incident__aaa")
		okDir := filepath.Join(jobDir, "cache-incident__bbb")
		require.NoError(t, os.MkdirAll(errDir, 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(okDir, "agent"), 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(okDir, "verifier"), 0o755))

		require.NoError(t, os.WriteFile(filepath.Join(errDir, "result.json"), []byte(`{
			"id": "trial-err-1",
			"task_name": "cache-incident",
			"trial_name": "cache-incident__aaa",
			"task_checksum": "chk-cache-1",
			"exception_info": {"exception_type": "NonZeroAgentExitCodeError", "exception_message": "out of credits"}
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(okDir, "result.json"), []byte(`{
			"id": "trial-ok-2",
			"task_name": "cache-incident",
			"trial_name": "cache-incident__bbb",
			"task_checksum": "chk-cache-1",
			"verifier_result": {"rewards": {"reward": 1.0}}
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(okDir, "agent", "trajectory.json"), []byte(`{
			"schema_version": "ATIF-v1.7",
			"session_id": "ses-ok-2",
			"steps": [{"step_id": 1, "source": "user", "message": "Investigate cache refresh incident"}]
		}`), 0o600))

		sum, err := evals.ImportPath(ctx, st, jobDir, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 1, sum.Experiments)
		assert.Equal(t, 2, sum.WrittenResults)
		assert.Equal(t, 1, queryCount(t, st, `select count(*) from eval_cases`))
		assert.Equal(t, 2, queryCount(t, st, `
			select count(*)
			from eval_results r
			join eval_cases c on c.experiment_id = r.experiment_id and c.id = r.case_id
			where c.source_case_id = 'cache-incident'
		`))

		require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
			var inputText string
			require.NoError(t, db.QueryRowContext(ctx, `select input::varchar from eval_cases limit 1`).Scan(&inputText))
			assert.Equal(t, "Investigate cache refresh incident", inputText)
			return nil
		}))

		// Also verify direct MapHarborBundle produces identical Case inputs across both trials.
		errRes, decErr := evals.DecodeJSONValue([]byte(`{
			"id": "trial-err-1",
			"task_name": "cache-incident",
			"trial_name": "cache-incident__aaa",
			"task_checksum": "chk-cache-1",
			"exception_info": {"exception_type": "NonZeroAgentExitCodeError", "exception_message": "out of credits"}
		}`))
		require.NoError(t, decErr)
		okRes, decErr := evals.DecodeJSONValue([]byte(`{
			"id": "trial-ok-2",
			"task_name": "cache-incident",
			"trial_name": "cache-incident__bbb",
			"task_checksum": "chk-cache-1"
		}`))
		require.NoError(t, decErr)
		okTraj, decErr := evals.DecodeJSONValue([]byte(`{
			"steps": [{"step_id": 1, "source": "user", "message": "Investigate cache refresh incident"}]
		}`))
		require.NoError(t, decErr)

		batches, mapErr := evals.MapHarborBundle(evals.HarborJobBundle{
			RootName: "mixed-job",
			Trials: []evals.HarborTrialFiles{
				{DirName: "cache-incident__aaa", RelPath: "cache-incident__aaa", Result: errRes},
				{DirName: "cache-incident__bbb", RelPath: "cache-incident__bbb", Result: okRes, Trajectory: okTraj},
			},
		}, nil)
		require.NoError(t, mapErr)
		require.Len(t, batches, 1)
		require.Len(t, batches[0].Results, 2)
		id0, idErr0 := evals.CaseID(batches[0].Results[0].Case.SourceCaseID, batches[0].Results[0].Case.Input, batches[0].Results[0].Case.Target)
		require.NoError(t, idErr0)
		id1, idErr1 := evals.CaseID(batches[0].Results[1].Case.SourceCaseID, batches[0].Results[1].Case.Input, batches[0].Results[1].Case.Target)
		require.NoError(t, idErr1)
		assert.Equal(t, id0, id1)
		gotInput, ok := batches[0].Results[0].Case.Input.AsString()
		require.True(t, ok)
		assert.Equal(t, "Investigate cache refresh incident", gotInput)
	})

	t.Run("two succeeded repeats with differing ATIF prompts unify deterministically with merged metadata", func(t *testing.T) {
		t.Parallel()
		st := newEvalTestStore(t)

		jobDir := filepath.Join(t.TempDir(), "diff-prompt-job")
		require.NoError(t, os.MkdirAll(jobDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(jobDir, "config.json"), []byte(`{
			"job_name": "diff-prompt-job",
			"dataset_name": "o11y-bench",
			"agents": [{"name": "opencode", "model_name": "opencode-go/kimi-k3"}]
		}`), 0o600))

		t1 := filepath.Join(jobDir, "slow-traces__001")
		t2 := filepath.Join(jobDir, "slow-traces__002")
		require.NoError(t, os.MkdirAll(filepath.Join(t1, "agent"), 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(t2, "agent"), 0o755))

		require.NoError(t, os.WriteFile(filepath.Join(t1, "result.json"), []byte(`{
			"id": "st-1",
			"task_name": "slow-traces",
			"trial_name": "slow-traces__001",
			"difficulty": "hard"
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(t1, "agent", "trajectory.json"), []byte(`{
			"steps": [{"step_id": 1, "source": "user", "message": "Current time: 2026-10-20T00:00:00Z\nFind slow traces"}]
		}`), 0o600))

		require.NoError(t, os.WriteFile(filepath.Join(t2, "result.json"), []byte(`{
			"id": "st-2",
			"task_name": "slow-traces",
			"trial_name": "slow-traces__002",
			"difficulty": "easy",
			"category": "traces",
			"target": "checkout-db"
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(t2, "agent", "trajectory.json"), []byte(`{
			"steps": [{"step_id": 1, "source": "user", "message": "Current time: 2026-10-20T00:05:00Z\nFind slow traces"}]
		}`), 0o600))

		sum, err := evals.ImportPath(ctx, st, jobDir, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 2, sum.WrittenResults)
		assert.Equal(t, 1, queryCount(t, st, `select count(*) from eval_cases`))
		assert.Equal(t, 2, queryCount(t, st, `
			select count(*)
			from eval_results r
			join eval_cases c on c.experiment_id = r.experiment_id and c.id = r.case_id
			where c.source_case_id = 'slow-traces'
		`))

		require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
			var inputText, targetText, diffMeta, catMeta string
			require.NoError(t, db.QueryRowContext(ctx, `
				select input::varchar, target::varchar, metadata['difficulty']::varchar, metadata['category']::varchar
				from eval_cases
				where source_case_id = 'slow-traces'
			`).Scan(&inputText, &targetText, &diffMeta, &catMeta))
			assert.Equal(t, "Current time: 2026-10-20T00:00:00Z\nFind slow traces", inputText)
			assert.Equal(t, "checkout-db", targetText)
			assert.Equal(t, "hard", diffMeta)
			assert.Equal(t, "traces", catMeta)
			return nil
		}))
	})

	t.Run("explicit result or config instruction takes precedence over ATIF user prompt", func(t *testing.T) {
		t.Parallel()
		st := newEvalTestStore(t)

		jobDir := filepath.Join(t.TempDir(), "explicit-instr-job")
		require.NoError(t, os.MkdirAll(jobDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(jobDir, "config.json"), []byte(`{
			"job_name": "explicit-instr-job",
			"dataset_name": "o11y-bench",
			"agents": [{"name": "opencode", "model_name": "opencode-go/kimi-k3"}]
		}`), 0o600))

		tTrajOnly := filepath.Join(jobDir, "triage__001")
		tResInstr := filepath.Join(jobDir, "triage__002")
		tCfgInstr := filepath.Join(jobDir, "triage__003")
		require.NoError(t, os.MkdirAll(filepath.Join(tTrajOnly, "agent"), 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(tResInstr, "agent"), 0o755))
		require.NoError(t, os.MkdirAll(tCfgInstr, 0o755))

		// First sorted trial only has ATIF trajectory prompt.
		require.NoError(t, os.WriteFile(filepath.Join(tTrajOnly, "result.json"), []byte(`{
			"id": "tr-1",
			"task_name": "triage",
			"trial_name": "triage__001"
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(tTrajOnly, "agent", "trajectory.json"), []byte(`{
			"steps": [{"step_id": 1, "source": "user", "message": "Wrapped ATIF prompt"}]
		}`), 0o600))

		// Second trial has explicit result.json instruction and ATIF trajectory prompt.
		require.NoError(t, os.WriteFile(filepath.Join(tResInstr, "result.json"), []byte(`{
			"id": "tr-2",
			"task_name": "triage",
			"trial_name": "triage__002",
			"instruction": "Canonical explicit instruction"
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(tResInstr, "agent", "trajectory.json"), []byte(`{
			"steps": [{"step_id": 1, "source": "user", "message": "Ignored ATIF prompt"}]
		}`), 0o600))

		// Third trial has config.json instruction.
		require.NoError(t, os.WriteFile(filepath.Join(tCfgInstr, "config.json"), []byte(`{
			"instruction": "Later config instruction"
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(tCfgInstr, "result.json"), []byte(`{
			"id": "tr-3",
			"task_name": "triage",
			"trial_name": "triage__003"
		}`), 0o600))

		sum, err := evals.ImportPath(ctx, st, jobDir, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 3, sum.WrittenResults)
		assert.Equal(t, 1, queryCount(t, st, `select count(*) from eval_cases`))

		require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
			var inputText string
			require.NoError(t, db.QueryRowContext(ctx, `select input::varchar from eval_cases where source_case_id = 'triage'`).Scan(&inputText))
			assert.Equal(t, "Canonical explicit instruction", inputText)
			return nil
		}))
	})

	t.Run("distinct non-empty task_checksum values stay separate while missing checksum joins sibling", func(t *testing.T) {
		t.Parallel()
		st := newEvalTestStore(t)

		jobDir := filepath.Join(t.TempDir(), "checksum-job")
		require.NoError(t, os.MkdirAll(jobDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(jobDir, "config.json"), []byte(`{
			"job_name": "checksum-job",
			"dataset_name": "o11y-bench",
			"agents": [{"name": "opencode", "model_name": "opencode-go/kimi-k3"}]
		}`), 0o600))

		// Same task_name with two different non-empty checksums must remain 2 distinct Cases.
		v1Dir := filepath.Join(jobDir, "versioned-task__v1")
		v2Dir := filepath.Join(jobDir, "versioned-task__v2")
		require.NoError(t, os.MkdirAll(v1Dir, 0o755))
		require.NoError(t, os.MkdirAll(v2Dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(v1Dir, "result.json"), []byte(`{
			"id": "vt-1",
			"task_name": "versioned-task",
			"trial_name": "versioned-task__v1",
			"task_checksum": "sha256-aaa",
			"instruction": "Task v1"
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(v2Dir, "result.json"), []byte(`{
			"id": "vt-2",
			"task_name": "versioned-task",
			"trial_name": "versioned-task__v2",
			"task_checksum": "sha256-bbb",
			"instruction": "Task v2"
		}`), 0o600))

		// Same task_name with 1 non-empty checksum and 1 missing checksum must unify into 1 Case.
		m1Dir := filepath.Join(jobDir, "missing-cksum__001")
		m2Dir := filepath.Join(jobDir, "missing-cksum__002")
		require.NoError(t, os.MkdirAll(m1Dir, 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(m2Dir, "agent"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(m1Dir, "result.json"), []byte(`{
			"id": "mc-1",
			"task_name": "missing-cksum",
			"trial_name": "missing-cksum__001",
			"exception_info": {"exception_type": "TimeoutError", "exception_message": "timed out"}
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(m2Dir, "result.json"), []byte(`{
			"id": "mc-2",
			"task_name": "missing-cksum",
			"trial_name": "missing-cksum__002",
			"task_checksum": "sha256-only"
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(m2Dir, "agent", "trajectory.json"), []byte(`{
			"steps": [{"step_id": 1, "source": "user", "message": "Missing checksum prompt"}]
		}`), 0o600))

		sum, err := evals.ImportPath(ctx, st, jobDir, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 4, sum.WrittenResults)
		assert.Equal(t, 2, queryCount(t, st, `select count(*) from eval_cases where source_case_id = 'versioned-task'`))
		assert.Equal(t, 1, queryCount(t, st, `select count(*) from eval_cases where source_case_id = 'missing-cksum'`))
		assert.Equal(t, 2, queryCount(t, st, `
			select count(*)
			from eval_results r
			join eval_cases c on c.experiment_id = r.experiment_id and c.id = r.case_id
			where c.source_case_id = 'missing-cksum'
		`))
	})

	t.Run("multi-model Harbor bundle reconciles CaseID across models and 64-trial chunk boundaries", func(t *testing.T) {
		t.Parallel()
		st := newEvalTestStore(t)

		jobDir := filepath.Join(t.TempDir(), "multimodel-chunked-job")
		require.NoError(t, os.MkdirAll(jobDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(jobDir, "config.json"), []byte(`{
			"job_name": "multimodel-chunked-job",
			"dataset_name": "o11y-bench"
		}`), 0o600))

		// First trial in model-a errors with no trajectory and lands in chunk 0.
		errDir := filepath.Join(jobDir, "000_chunk-split__err")
		require.NoError(t, os.MkdirAll(errDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(errDir, "result.json"), []byte(`{
			"id": "cs-err",
			"task_name": "chunk-split",
			"trial_name": "000_chunk-split__err",
			"agent_info": {"name": "opencode", "model_info": {"name": "model-a"}},
			"exception_info": {"exception_type": "QuotaError", "exception_message": "limit"}
		}`), 0o600))

		// 64 filler trials in model-a push the next chunk-split repeat in model-a past chunk size 64.
		for i := 1; i <= 64; i++ {
			fillerDir := filepath.Join(jobDir, fmt.Sprintf("0%02d_filler-%02d__ok", i, i))
			require.NoError(t, os.MkdirAll(fillerDir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(fillerDir, "result.json"), []byte(fmt.Sprintf(`{
				"id": "fill-%d",
				"task_name": "filler-%02d",
				"trial_name": "0%02d_filler-%02d__ok",
				"instruction": "Filler prompt %d",
				"agent_info": {"name": "opencode", "model_info": {"name": "model-a"}}
			}`, i, i, i, i, i)), 0o600))
		}

		// Repeat 2 of chunk-split in model-a lands in chunk 1 (>=64) and carries the trajectory.
		okModelADir := filepath.Join(jobDir, "099_chunk-split__ok_a")
		require.NoError(t, os.MkdirAll(filepath.Join(okModelADir, "agent"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(okModelADir, "result.json"), []byte(`{
			"id": "cs-ok-a",
			"task_name": "chunk-split",
			"trial_name": "099_chunk-split__ok_a",
			"agent_info": {"name": "opencode", "model_info": {"name": "model-a"}}
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(okModelADir, "agent", "trajectory.json"), []byte(`{
			"steps": [{"step_id": 1, "source": "user", "message": "Chunk boundary prompt"}]
		}`), 0o600))

		// model-b only has an errored trial for chunk-split with no trajectory.
		errModelBDir := filepath.Join(jobDir, "100_chunk-split__err_b")
		require.NoError(t, os.MkdirAll(errModelBDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(errModelBDir, "result.json"), []byte(`{
			"id": "cs-err-b",
			"task_name": "chunk-split",
			"trial_name": "100_chunk-split__err_b",
			"agent_info": {"name": "opencode", "model_info": {"name": "model-b"}},
			"exception_info": {"exception_type": "QuotaError", "exception_message": "limit"}
		}`), 0o600))

		sum, err := evals.ImportPath(ctx, st, jobDir, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 2, sum.Experiments)
		assert.Equal(t, 67, sum.WrittenResults)

		// Each model has 1 Case row for chunk-split, and both share the exact same CaseID and prompt.
		assert.Equal(t, 2, queryCount(t, st, `select count(*) from eval_cases where source_case_id = 'chunk-split'`))
		assert.Equal(t, 1, queryCount(t, st, `select count(distinct id) from eval_cases where source_case_id = 'chunk-split'`))
		assert.Equal(t, 3, queryCount(t, st, `
			select count(*)
			from eval_results r
			join eval_cases c on c.experiment_id = r.experiment_id and c.id = r.case_id
			where c.source_case_id = 'chunk-split'
		`))
		require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
			rows, qErr := db.QueryContext(ctx, `select input::varchar from eval_cases where source_case_id = 'chunk-split'`)
			require.NoError(t, qErr)
			defer rows.Close()
			var inputs []string
			for rows.Next() {
				var s string
				require.NoError(t, rows.Scan(&s))
				inputs = append(inputs, s)
			}
			require.NoError(t, rows.Err())
			assert.Equal(t, []string{"Chunk boundary prompt", "Chunk boundary prompt"}, inputs)
			return nil
		}))
	})

	t.Run("direct MapHarborBundle covers differing prompts explicit config checksums multi-model and row errors", func(t *testing.T) {
		t.Parallel()
		mustJSON := func(raw string) evals.Value {
			v, decErr := evals.DecodeJSONValue([]byte(raw))
			require.NoError(t, decErr)
			return v
		}

		// 1. Multi-model MapHarborBundle + explicit config instruction on later trial + checksum split + RowDecodeError skipped.
		batches, err := evals.MapHarborBundle(evals.HarborJobBundle{
			RootName: "direct-bundle",
			Trials: []evals.HarborTrialFiles{
				{
					DirName: "row-err-task__001",
					RelPath: "row-err-task__001",
					Result:  mustJSON(`{"task_name":"row-err-task","agent_info":{"name":"a","model_info":{"name":"m1"}}}`),
				},
				// RowDecodeError trial with trajectory must NOT leak into reconciliation.
				{
					DirName:        "row-err__002",
					RelPath:        "row-err__002",
					Result:         mustJSON(`{"task_name":"row-err-task"}`),
					Trajectory:     mustJSON(`{"steps":[{"step_id":1,"source":"user","message":"Corrupt trial prompt"}]}`),
					RowDecodeError: assert.AnError,
				},
				// Multi-model: m1 errors with no trajectory, m2 succeeds with ATIF trajectory.
				{
					DirName: "shared-mm__001",
					RelPath: "shared-mm__001",
					Result:  mustJSON(`{"task_name":"shared-mm","agent_info":{"name":"a","model_info":{"name":"m1"}}}`),
				},
				{
					DirName:    "shared-mm__002",
					RelPath:    "shared-mm__002",
					Result:     mustJSON(`{"task_name":"shared-mm","agent_info":{"name":"a","model_info":{"name":"m2"}}}`),
					Trajectory: mustJSON(`{"steps":[{"step_id":1,"source":"user","message":"Shared prompt"}]}`),
				},
				// Explicit config instruction on later trial overrides earlier ATIF prompt.
				{
					DirName:    "cfg-wins__001",
					RelPath:    "cfg-wins__001",
					Result:     mustJSON(`{"task_name":"cfg-wins","agent_info":{"name":"a","model_info":{"name":"m1"}}}`),
					Trajectory: mustJSON(`{"steps":[{"step_id":1,"source":"user","message":"ATIF prompt"}]}`),
				},
				{
					DirName: "cfg-wins__002",
					RelPath: "cfg-wins__002",
					Config:  mustJSON(`{"instruction":"Config prompt wins"}`),
					Result:  mustJSON(`{"task_name":"cfg-wins","agent_info":{"name":"a","model_info":{"name":"m1"}}}`),
				},
				// Distinct checksums stay distinct.
				{
					DirName: "ver__001",
					RelPath: "ver__001",
					Result:  mustJSON(`{"task_name":"ver","task_checksum":"c1","instruction":"V1","agent_info":{"name":"a","model_info":{"name":"m1"}}}`),
				},
				{
					DirName: "ver__002",
					RelPath: "ver__002",
					Result:  mustJSON(`{"task_name":"ver","task_checksum":"c2","instruction":"V2","agent_info":{"name":"a","model_info":{"name":"m1"}}}`),
				},
			},
		}, nil)
		require.NoError(t, err)
		require.Len(t, batches, 2)

		byModel := map[string]evals.ExperimentBatch{}
		for _, b := range batches {
			require.NotNil(t, b.Model)
			byModel[*b.Model] = b
		}
		m1 := byModel["m1"]
		m2 := byModel["m2"]

		// RowDecodeError trial stayed as RowError and its prompt did not leak to row-err-task__001.
		assert.False(t, m1.Results[0].Case.Input.IsRecorded())
		require.NotNil(t, m1.Results[1].RowError)

		// Multi-model shared-mm produces identical CaseID and Input across m1 and m2.
		mmCaseM1 := m1.Results[2].Case
		mmCaseM2 := m2.Results[0].Case
		assert.Equal(t, mmCaseM2.Input, mmCaseM1.Input)
		idM1, err1 := evals.CaseID(mmCaseM1.SourceCaseID, mmCaseM1.Input, mmCaseM1.Target)
		require.NoError(t, err1)
		idM2, err2 := evals.CaseID(mmCaseM2.SourceCaseID, mmCaseM2.Input, mmCaseM2.Target)
		require.NoError(t, err2)
		assert.Equal(t, idM2, idM1)

		// Config prompt wins over earlier ATIF prompt.
		gotCfg, ok := m1.Results[3].Case.Input.AsString()
		require.True(t, ok)
		assert.Equal(t, "Config prompt wins", gotCfg)
		assert.Equal(t, m1.Results[3].Case.Input, m1.Results[4].Case.Input)

		// Distinct checksums keep distinct Inputs and CaseIDs.
		v1ID, v1Err := evals.CaseID(m1.Results[5].Case.SourceCaseID, m1.Results[5].Case.Input, m1.Results[5].Case.Target)
		require.NoError(t, v1Err)
		v2ID, v2Err := evals.CaseID(m1.Results[6].Case.SourceCaseID, m1.Results[6].Case.Input, m1.Results[6].Case.Target)
		require.NoError(t, v2Err)
		assert.NotEqual(t, v1ID, v2ID)
	})

	t.Run("ImportPath preserves trajectory.extra.metadata when explicit instruction exists and isolates Pass 2 RowDecodeError trials", func(t *testing.T) {
		t.Parallel()
		st := newEvalTestStore(t)
		jobDir := filepath.Join(t.TempDir(), "streaming-parity-job")
		require.NoError(t, os.MkdirAll(jobDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(jobDir, "config.json"), []byte(`{"job_name": "streaming-parity-job"}`), 0o600))

		// Two repeats with explicit instruction AND trajectory.extra.metadata must retain metadata across Pass 1 + Pass 2.
		for _, spec := range []struct {
			dir  string
			id   string
			meta string
		}{
			{
				dir:  "explicit-meta__001",
				id:   "em-1",
				meta: `{"difficulty":"hard","tags":["traces"]}`,
			},
			{
				dir:  "explicit-meta__002",
				id:   "em-2",
				meta: `{"category":"latency","tags":["ignored-dup"]}`,
			},
		} {
			d := filepath.Join(jobDir, spec.dir, "agent")
			require.NoError(t, os.MkdirAll(d, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(jobDir, spec.dir, "result.json"), []byte(`{
				"id": "`+spec.id+`",
				"task_name": "explicit-meta",
				"instruction": "Explicit prompt from result",
				"agent_info": {"name": "opencode", "model_info": {"name": "gpt-6"}}
			}`), 0o600))
			require.NoError(t, os.WriteFile(filepath.Join(d, "trajectory.json"), []byte(`{
				"extra": `+spec.meta+`,
				"steps": [{"step_id": 1, "source": "user", "message": "Ignored trajectory prompt"}]
			}`), 0o600))
		}

		// Valid repeat paired with two corrupt siblings:
		// 1) corrupt trajectory.json even when agent/model exist in result.json
		// 2) corrupt verifier/reward.json with explicit instruction + conflicting task_checksum
		validDir := filepath.Join(jobDir, "poison-guard__001")
		require.NoError(t, os.MkdirAll(validDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(validDir, "result.json"), []byte(`{
			"id": "pg-valid",
			"task_name": "poison-guard",
			"task_checksum": "sha-good",
			"agent_info": {"name": "opencode", "model_info": {"name": "gpt-6"}}
		}`), 0o600))

		badTrajDir := filepath.Join(jobDir, "poison-guard__002", "agent")
		require.NoError(t, os.MkdirAll(badTrajDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(jobDir, "poison-guard__002", "result.json"), []byte(`{
			"id": "pg-bad-traj",
			"task_name": "poison-guard",
			"instruction": "Corrupt traj instruction must not leak",
			"agent_info": {"name": "opencode", "model_info": {"name": "gpt-6"}}
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(badTrajDir, "trajectory.json"), []byte(`{not-valid-json`), 0o600))

		badRewardDir := filepath.Join(jobDir, "poison-guard__003", "verifier")
		require.NoError(t, os.MkdirAll(badRewardDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(jobDir, "poison-guard__003", "result.json"), []byte(`{
			"id": "pg-bad-reward",
			"task_name": "poison-guard",
			"task_checksum": "sha-corrupt",
			"instruction": "Corrupt reward instruction must not leak",
			"agent_info": {"name": "opencode", "model_info": {"name": "gpt-6"}}
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(badRewardDir, "reward.json"), []byte(`{broken-reward-json`), 0o600))

		sum, err := evals.ImportPath(ctx, st, jobDir, red, evals.ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 1, sum.Experiments)
		assert.Equal(t, 3, sum.WrittenResults)
		assert.Equal(t, 2, sum.RejectedResults)

		assert.Equal(t, 1, queryCount(t, st, `select count(*) from eval_cases where source_case_id = 'explicit-meta'`))
		assert.Equal(t, 1, queryCount(t, st, `select count(*) from eval_cases where source_case_id = 'poison-guard'`))

		require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
			var metaText, inputText sql.NullString
			err := db.QueryRowContext(ctx, `select metadata::varchar, input::varchar from eval_cases where source_case_id = 'explicit-meta'`).Scan(&metaText, &inputText)
			require.NoError(t, err)
			require.True(t, metaText.Valid)
			assert.Equal(t, "{'category': latency, 'difficulty': hard, 'tags': [traces]}", metaText.String)
			assert.Equal(t, "Explicit prompt from result", inputText.String)

			var poisonInput sql.NullString
			err = db.QueryRowContext(ctx, `select input::varchar from eval_cases where source_case_id = 'poison-guard'`).Scan(&poisonInput)
			require.NoError(t, err)
			assert.False(t, poisonInput.Valid)
			return nil
		}))
	})

	t.Run("nil/blank SourceCaseID stays separate and mixed checksum + empty-checksum trials stay properly grouped", func(t *testing.T) {
		t.Parallel()
		mustJSON := func(raw string) evals.Value {
			v, decErr := evals.DecodeJSONValue([]byte(raw))
			require.NoError(t, decErr)
			return v
		}

		batches, err := evals.MapHarborBundle(evals.HarborJobBundle{
			RootName: "mixed-checksum-bundle",
			Trials: []evals.HarborTrialFiles{
				// Blank task_name results in SourceCaseID == nil after DirName has no non-empty strip;
				// use two trials where SourceCaseID is explicitly nil/blank via empty DirName + blank task_name.
				{
					DirName: "",
					RelPath: "unnamed-1",
					Result:  mustJSON(`{"task_name":"   ","agent_info":{"name":"a","model_info":{"name":"m1"}}}`),
				},
				{
					DirName:    "",
					RelPath:    "unnamed-2",
					Result:     mustJSON(`{"task_name":"","agent_info":{"name":"a","model_info":{"name":"m1"}}}`),
					Trajectory: mustJSON(`{"steps":[{"step_id":1,"source":"user","message":"Unnamed prompt"}]}`),
				},
				// Two distinct non-empty checksums + two empty-checksum trials under same task_name.
				{
					DirName: "multi-ver__001",
					RelPath: "multi-ver__001",
					Result:  mustJSON(`{"task_name":"multi-ver","task_checksum":"v1","instruction":"V1 prompt","agent_info":{"name":"a","model_info":{"name":"m1"}}}`),
				},
				{
					DirName: "multi-ver__002",
					RelPath: "multi-ver__002",
					Result:  mustJSON(`{"task_name":"multi-ver","task_checksum":"v2","instruction":"V2 prompt","agent_info":{"name":"a","model_info":{"name":"m1"}}}`),
				},
				{
					DirName: "multi-ver__003",
					RelPath: "multi-ver__003",
					Result:  mustJSON(`{"task_name":"multi-ver","agent_info":{"name":"a","model_info":{"name":"m1"}}}`),
				},
				{
					DirName:    "multi-ver__004",
					RelPath:    "multi-ver__004",
					Result:     mustJSON(`{"task_name":"multi-ver","agent_info":{"name":"a","model_info":{"name":"m1"}}}`),
					Trajectory: mustJSON(`{"steps":[{"step_id":1,"source":"user","message":"Unversioned fallback prompt"}]}`),
				},
			},
		}, nil)
		require.NoError(t, err)
		require.Len(t, batches, 1)
		res := batches[0].Results
		require.Len(t, res, 6)

		// Blank/nil SourceCaseID trials did not merge.
		assert.False(t, res[0].Case.Input.IsRecorded())
		assert.True(t, res[1].Case.Input.IsRecorded())

		// v1, v2, and unversioned (003 + 004 merged) keep their respective inputs.
		v1ID, err := evals.CaseID(res[2].Case.SourceCaseID, res[2].Case.Input, res[2].Case.Target)
		require.NoError(t, err)
		v2ID, err := evals.CaseID(res[3].Case.SourceCaseID, res[3].Case.Input, res[3].Case.Target)
		require.NoError(t, err)
		unv3ID, err := evals.CaseID(res[4].Case.SourceCaseID, res[4].Case.Input, res[4].Case.Target)
		require.NoError(t, err)
		unv4ID, err := evals.CaseID(res[5].Case.SourceCaseID, res[5].Case.Input, res[5].Case.Target)
		require.NoError(t, err)
		assert.NotEqual(t, v1ID, v2ID)
		assert.Equal(t, unv3ID, unv4ID)
		assert.NotEqual(t, unv3ID, v1ID)
		assert.NotEqual(t, unv3ID, v2ID)
	})
}
