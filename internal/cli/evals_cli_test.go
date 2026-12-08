//go:build evals

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEvalsAndEvalCLIEndToEndWithDuckDBExtension(t *testing.T) {
	t.Parallel()
	viewer, _ := startCLIImportIntegration(t)
	tmp := t.TempDir()

	writeHarborRun := func(dirName, jobID, model, outputText string, reward string) string {
		harborDir := filepath.Join(tmp, dirName)
		trialDir := filepath.Join(harborDir, "oom-task__t1")
		require.NoError(t, os.MkdirAll(filepath.Join(trialDir, "verifier"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(harborDir, "config.json"), []byte(`{
			"job_id": "`+jobID+`",
			"dataset_name": "orca-bench",
			"agent": {"name": "mini-swe", "model_name": "`+model+`"}
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(trialDir, "result.json"), []byte(`{
			"task_name": "oom-task",
			"trial_name": "oom-task__t1",
			"agent_result": {"output": "`+outputText+`", "n_input_tokens": 120, "n_output_tokens": 40, "cost_usd": 0.015}
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(trialDir, "trajectory.json"), []byte(`{
			"schema_version": "ATIF-v1.5",
			"session_id": "sess-`+jobID+`",
			"agent": {"name": "mini-swe", "model_name": "`+model+`"},
			"steps": [{
				"step_id": 1,
				"source": "agent",
				"message": "Checked memory metrics",
				"tool_calls": [{"tool_call_id": "tc-1", "function_name": "grep_logs", "arguments": {"pattern": "OOMKilled"}}],
				"observation": {"results": [{"source_call_id": "tc-1", "content": "Pod OOMKilled"}]}
			}]
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(trialDir, "verifier", "reward.txt"), []byte(reward+"\n"), 0o600))
		return harborDir
	}

	dir1 := writeHarborRun("hb-sonnet", "cli-hb-1", "anthropic/claude-sonnet-4-6", "Found OOM leak", "1.0")
	dir2 := writeHarborRun("hb-opus", "cli-hb-2", "anthropic/claude-opus-4-7", "Missed root cause", "0.0")

	_ = runImportIntegrationCLI(t, viewer, dir1, dir2)

	// 1. evals --json (default unbounded)
	out, _, err := execCLI(t, cliOptions{now: fixedClock(time.Unix(1_700_000_000, 0))}, "evals", "--endpoint", viewer, "--json")
	require.NoError(t, err)
	var summaries []map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &summaries))
	require.Len(t, summaries, 2)

	var run1, run2 string
	for _, s := range summaries {
		if strings.Contains(s["model"].(string), "sonnet") {
			run1 = s["id"].(string)
		} else {
			run2 = s["id"].(string)
		}
	}
	require.NotEmpty(t, run1)
	require.NotEmpty(t, run2)

	// 2. evals table with --dataset, --query, --sort, --limit
	out, _, err = execCLI(t, cliOptions{}, "evals", "--endpoint", viewer, "--dataset", "orca-bench", "--query", "sonnet", "--sort", "passRate:desc", "--limit", "5")
	require.NoError(t, err)
	assert.Contains(t, out, run1)
	assert.NotContains(t, out, run2)

	// 3. evals with JSON predicate query
	out, _, err = execCLI(t, cliOptions{}, "evals", "--endpoint", viewer, "--query", `{"type":"condition","query":{"field":{"name":"model","searchScope":"field","type":"string"},"fieldOperator":"CONTAINS","value":"opus"}}`, "--json")
	require.NoError(t, err)
	var opusList []map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &opusList))
	require.Len(t, opusList, 1)
	assert.Equal(t, run2, opusList[0]["id"])

	// 4. eval <run-id> (single run text + JSON)
	out, _, err = execCLI(t, cliOptions{}, "eval", "--endpoint", viewer, run1)
	require.NoError(t, err)
	assert.Contains(t, out, "RUN")
	assert.Contains(t, out, "oom-task")
	assert.Contains(t, out, "stepCount")

	out, _, err = execCLI(t, cliOptions{}, "eval", "--endpoint", viewer, run1, "--json")
	require.NoError(t, err)
	var runView struct {
		Run              map[string]any   `json:"run"`
		ComparableRunIDs []string         `json:"comparableRunIDs"`
		Cases            []map[string]any `json:"cases"`
		Results          []map[string]any `json:"results"`
		Steps            []map[string]any `json:"steps"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &runView))
	assert.Equal(t, []string{run2}, runView.ComparableRunIDs)
	require.NotEmpty(t, runView.Cases)
	require.NotEmpty(t, runView.Results)
	assert.GreaterOrEqual(t, int(runView.Results[0]["stepCount"].(float64)), 2)
	assert.Empty(t, runView.Steps)
	caseID := runView.Cases[0]["id"].(string)

	// 5. eval <run-id-1> <run-id-2> (comparison text + JSON)
	out, _, err = execCLI(t, cliOptions{}, "eval", "--endpoint", viewer, run1, run2)
	require.NoError(t, err)
	assert.Contains(t, out, "COMPARED RUNS (2)")
	assert.Contains(t, out, "CASES COMPARISON (1)")

	out, _, err = execCLI(t, cliOptions{}, "eval", "--endpoint", viewer, run1, run2, "--json")
	require.NoError(t, err)
	var compared []map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &compared))
	require.Len(t, compared, 2)

	// 6. eval <run-id-1> <run-id-2> --case <caseID or sourceCaseID>
	out, _, err = execCLI(t, cliOptions{}, "eval", "--endpoint", viewer, run1, run2, "--case", caseID)
	require.NoError(t, err)
	assert.Contains(t, out, "CASE")
	assert.Contains(t, out, "grep_logs")
	assert.Contains(t, out, "Found OOM leak")
	assert.Contains(t, out, "Missed root cause")

	out, _, err = execCLI(t, cliOptions{}, "eval", "--endpoint", viewer, run1, "--case", "oom-task", "--json")
	require.NoError(t, err)
	var caseDetail struct {
		Results []any            `json:"results"`
		Steps   []map[string]any `json:"steps"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &caseDetail))
	assert.Len(t, caseDetail.Results, 1)
	require.NotEmpty(t, caseDetail.Steps)
	stepID := caseDetail.Steps[0]["id"].(string)

	// 7. eval --step <stepID>
	out, _, err = execCLI(t, cliOptions{}, "eval", "--endpoint", viewer, "--step", stepID)
	require.NoError(t, err)
	assert.Contains(t, out, "STEP")
	assert.Contains(t, out, stepID)

	out, _, err = execCLI(t, cliOptions{}, "eval", "--endpoint", viewer, "--step", "00000000-0000-0000-0000-000000000099")
	require.NoError(t, err)
	assert.Contains(t, out, "was not found")

	// 8. eval --delete <run-id> & eval --delete --all
	out, _, err = execCLI(t, cliOptions{}, "eval", "--endpoint", viewer, run1, "--delete", "--json")
	require.NoError(t, err)
	assert.Contains(t, out, `"deleted":true`)

	out, _, err = execCLI(t, cliOptions{}, "eval", "--endpoint", viewer, "--delete", "--all")
	require.NoError(t, err)
	assert.Contains(t, out, "Evals cleared successfully")

	out, _, err = execCLI(t, cliOptions{}, "evals", "--endpoint", viewer, "--json")
	require.NoError(t, err)
	assert.Equal(t, "[]\n", out)
}

func TestEvalsAndEvalCLIValidationErrors(t *testing.T) {
	t.Parallel()
	client := offlineHTTPClient(t)

	cases := [][]string{
		{"evals", "--since", "5m", "--start", "2026-10-02T08:00:00Z"},
		{"evals", "--limit", "0"},
		{"evals", "--query", "{invalid"},
		{"evals", "--sort", "passRate:sideways"},
		{"eval"},
		{"eval", "--all"},
		{"eval", "--delete"},
		{"eval", "--delete", "--all", "018f0000-0000-7000-8000-000000000001"},
		{"eval", "--delete", "--case", "c1", "018f0000-0000-7000-8000-000000000001"},
		{"eval", "--case", "c1", "--step", "018f0000-0000-7000-8000-000000000001", "018f0000-0000-7000-8000-000000000002"},
		{"eval", "--step", "018f0000-0000-7000-8000-000000000001", "018f0000-0000-7000-8000-000000000002", "018f0000-0000-7000-8000-000000000003"},
		{"eval", "not-a-uuid"},
	}

	for _, args := range cases {
		_, _, err := execCLI(t, cliOptions{client: client}, args...)
		require.Error(t, err, "args=%v", args)
		assert.False(t, strings.Contains(err.Error(), "unexpected HTTP"), "args=%v err=%v", args, err)
	}
}

func TestEvalCLIComparesHarborRunsWithDistinctCaseUUIDsAndTimestampNames(t *testing.T) {
	t.Parallel()
	viewer, _ := startCLIImportIntegration(t)
	tmp := t.TempDir()

	writeHarborRun := func(dirName, jobName, model, containerHost, reward string) string {
		harborDir := filepath.Join(tmp, dirName)
		trialDir := filepath.Join(harborDir, "003c01ccc301d321__t1")
		require.NoError(t, os.MkdirAll(filepath.Join(trialDir, "verifier"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(harborDir, "config.json"), []byte(`{
			"job_name": "`+jobName+`",
			"dataset_name": "orca-bench/orca-bench",
			"agent": {"name": "terminus-2", "model_name": "`+model+`"}
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(trialDir, "result.json"), []byte(`{
			"task_name": "orca-bench/003c01ccc301d321",
			"trial_name": "003c01ccc301d321__t1",
			"agent_result": {"output": "output-from-`+model+`"}
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(trialDir, "trajectory.json"), []byte(`{
			"schema_version": "ATIF-v1.5",
			"session_id": "sess-`+jobName+`",
			"agent": {"name": "terminus-2", "model_name": "`+model+`"},
			"steps": [{
				"step_id": 1,
				"source": "user",
				"message": "Investigate cluster issue\nagent@`+containerHost+`:/app$"
			}]
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(trialDir, "verifier", "reward.txt"), []byte(reward+"\n"), 0o600))
		return harborDir
	}

	dir1 := writeHarborRun("hb-1", "2026-05-05__04-10-26", "anthropic-claude-4.6-sonnet", "54bffaf294cc", "1.0")
	dir2 := writeHarborRun("hb-2", "2026-05-05__05-47-59", "deepseek-v4-pro", "2bbd39251bb5", "0.0")
	_ = runImportIntegrationCLI(t, viewer, dir1, dir2)

	out, _, err := execCLI(t, cliOptions{}, "evals", "--endpoint", viewer, "--json")
	require.NoError(t, err)
	var summaries []map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &summaries))
	require.Len(t, summaries, 2)

	var sonnetID, deepseekID string
	for _, s := range summaries {
		if s["model"] == "anthropic-claude-4.6-sonnet" {
			sonnetID = s["id"].(string)
		} else {
			deepseekID = s["id"].(string)
		}
	}
	require.NotEmpty(t, sonnetID)
	require.NotEmpty(t, deepseekID)

	cmpOut, _, err := execCLI(t, cliOptions{}, "eval", "--endpoint", viewer, sonnetID, deepseekID)
	require.NoError(t, err)
	assert.Contains(t, cmpOut, "CASES COMPARISON (1)")
	assert.Contains(t, cmpOut, "anthropic-claude-4.6-sonnet")
	assert.Contains(t, cmpOut, "deepseek-v4-pro")
	assert.NotContains(t, cmpOut, "missing")

	caseOut, _, err := execCLI(t, cliOptions{}, "eval", "--endpoint", viewer, sonnetID, deepseekID, "--case", "orca-bench/003c01ccc301d321")
	require.NoError(t, err)
	assert.Contains(t, caseOut, "output-from-anthropic-claude-4.6-sonnet")
	assert.Contains(t, caseOut, "output-from-deepseek-v4-pro")
}
