package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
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

	// 2. evals table with --dataset, --query, --sort, --limit and repeat-aware fields
	out, _, err = execCLI(t, cliOptions{}, "evals", "--endpoint", viewer, "--dataset", "orca-bench", "--query", "sonnet", "--sort", "passPowK:desc", "--limit", "5")
	require.NoError(t, err)
	assert.Contains(t, out, run1)
	assert.Contains(t, out, "passPowK")
	assert.Contains(t, out, "repeatScope")
	assert.NotContains(t, out, run2)

	// 2b. evals overview across matching runs + single canonical case outcomes
	out, _, err = execCLI(t, cliOptions{}, "evals", "overview", "--endpoint", viewer, "--dataset", "orca-bench", "--min-runs", "2", "--sort", "passPowK:asc", "--limit", "5")
	require.NoError(t, err)
	assert.Contains(t, out, "DATASET SUMMARY")
	assert.Contains(t, out, "HARDEST CASES (1)")
	assert.Contains(t, out, "oom-task")

	out, _, err = execCLI(t, cliOptions{}, "evals", "overview", "--endpoint", viewer, "--dataset", "orca-bench", "--json")
	require.NoError(t, err)
	var overviewDoc struct {
		Summary struct {
			RunCount          int     `json:"runCount"`
			DistinctCaseCount int     `json:"distinctCaseCount"`
			MeanPassPowK      float64 `json:"meanPassPowK"`
		} `json:"summary"`
		Cases []struct {
			CanonicalCaseKey string  `json:"canonicalCaseKey"`
			RunCount         int     `json:"runCount"`
			PassPowK         float64 `json:"passPowK"`
		} `json:"cases"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &overviewDoc))
	assert.Equal(t, 2, overviewDoc.Summary.RunCount)
	assert.Equal(t, 1, overviewDoc.Summary.DistinctCaseCount)
	assert.InDelta(t, 0.5, overviewDoc.Summary.MeanPassPowK, 1e-6)
	require.Len(t, overviewDoc.Cases, 1)
	assert.Equal(t, "oom-task", overviewDoc.Cases[0].CanonicalCaseKey)
	assert.Equal(t, 2, overviewDoc.Cases[0].RunCount)

	out, _, err = execCLI(t, cliOptions{}, "evals", "overview", "--endpoint", viewer, "--dataset", "orca-bench", "--case", "oom-task")
	require.NoError(t, err)
	assert.Contains(t, out, "CASE")
	assert.Contains(t, out, "OUTCOMES (2)")
	assert.Contains(t, out, "claude-sonnet-4-6")
	assert.Contains(t, out, "claude-opus-4-7")

	out, _, err = execCLI(t, cliOptions{}, "evals", "overview", "--endpoint", viewer, "--dataset", "orca-bench", "--case", "oom-task", "--json")
	require.NoError(t, err)
	var caseOutcomesDoc struct {
		CanonicalCaseKey string `json:"canonicalCaseKey"`
		Outcomes         []any  `json:"outcomes"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &caseOutcomesDoc))
	assert.Equal(t, "oom-task", caseOutcomesDoc.CanonicalCaseKey)
	assert.Len(t, caseOutcomesDoc.Outcomes, 2)

	_, _, err = execCLI(t, cliOptions{}, "evals", "overview", "--endpoint", viewer, "--case", "does-not-exist")
	require.Error(t, err)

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
	assert.Contains(t, out, "traceId")
	assert.Contains(t, out, "spanId")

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
		{"evals", "--since", "5m", "--start", "2026-10-02T08:00:00Z", "--end", "2026-10-02T09:00:00Z"},
		{"evals", "--limit", "0"},
		{"evals", "--query", "{invalid"},
		{"evals", "--sort", "passRate:sideways"},
		{"evals", "--anchor", "bogus", "--since", "1h"},
		{"evals", "--anchor", "latest-0s"},
		{"evals", "--all-time", "--since", "1h"},
		{"evals", "--all-time", "--anchor", "latest"},
		{"evals", "--all-time", "--start", "2026-10-02T08:00:00Z"},
		{"evals", "--anchor", "latest", "--start", "2026-10-02T08:00:00Z"},
		{"evals", "overview", "--min-runs", "0"},
		{"evals", "overview", "--limit", "0"},
		{"evals", "overview", "--query", "{invalid"},
		{"evals", "overview", "--sort", "passPowK:sideways"},
		{"evals", "overview", "--case", "oom-task", "--min-runs", "2"},
		{"evals", "overview", "--case", "oom-task", "--sort", "passPowK:asc"},
		{"evals", "overview", "--case", ""},
		{"evals", "overview", "--case", "   "},
		{"evals", "overview", "--all-time", "--since", "1h"},
		{"eval"},
		{"eval", "--all"},
		{"eval", "--delete"},
		{"eval", "--delete", "018f0000-0000-7000-8000-000000000001", "not-a-uuid"},
		{"eval", "--delete", "--all", "018f0000-0000-7000-8000-000000000001"},
		{"eval", "--delete", "--case", "c1", "018f0000-0000-7000-8000-000000000001"},
		{"eval", "018f0000-0000-7000-8000-000000000001", "--case", ""},
		{"eval", "018f0000-0000-7000-8000-000000000001", "--case", "   "},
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

func TestEvalDeleteValidatesAllRunIDsBeforeSendingRPC(t *testing.T) {
	t.Parallel()
	rpcCalls := 0
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rpcCalls++
		t.Fatalf("unexpected HTTP request to %s", r.URL)
		return nil, nil
	})}

	_, _, err := execCLI(
		t,
		cliOptions{client: client},
		"eval", "--delete",
		"018f0000-0000-7000-8000-000000000001",
		"not-a-uuid",
	)
	require.Error(t, err)
	assert.Zero(t, rpcCalls, "invalid second run ID must abort before sending any deleteEvalRun RPC")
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

func TestEvalsAllTimeAnchorLatestAndEmptyHint(t *testing.T) {
	now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	const evalLastNs = uint64(1_577_836_920_000_000_000)  // 2020-01-01T00:02:00Z
	const traceLastNs = uint64(1_577_836_800_000_000_000) // 2020-01-01T00:00:00Z

	var statsPayloadJSON string
	var seen []rpcRequestEnvelope
	var searchResultJSON string

	viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req rpcRequestEnvelope
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		seen = append(seen, req)
		if req.Method == "getStats" {
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + statsPayloadJSON + `}`))
			return
		}
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + searchResultJSON + `}`))
	}))
	defer viewer.Close()

	// 1. --all-time sends null bounds, enforces limit, and emits stderr truncation note.
	searchResultJSON = `[{"id":"r1","evaluation":"ev","name":"n1","model":"m","source":"harbor","caseCount":1,"resultCount":1,"passedCount":1,"failedCount":0,"errorCount":0,"passRate":1.0,"passAt1":1.0,"passPowK":1.0,"passAtK":1.0,"repeatScope":"single","primaryMetricName":null,"primaryMetricMean":null,"totalCost":null,"costCurrency":null,"duration":null},{"id":"r2","evaluation":"ev","name":"n2","model":"m","source":"harbor","caseCount":1,"resultCount":1,"passedCount":0,"failedCount":1,"errorCount":0,"passRate":0.0,"passAt1":0.0,"passPowK":0.0,"passAtK":0.0,"repeatScope":"single","primaryMetricName":null,"primaryMetricMean":null,"totalCost":null,"costCurrency":null,"duration":null}]`
	out, errOut, err := execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)}, "evals", "--endpoint", viewer.URL, "--all-time", "--limit", "1", "--json")
	require.NoError(t, err)
	assert.Equal(t, "Note: truncated at --limit 1. Narrow with filters or raise --limit to see more.\n", errOut)
	require.Len(t, seen, 1)
	params := seen[0].Params.(map[string]any)
	assert.Nil(t, params["startTime"])
	assert.Nil(t, params["endTime"])
	var summaries []map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &summaries))
	assert.Len(t, summaries, 1)

	// 2. --since 30m --anchor latest includes evals.lastReceived when present.
	seen = nil
	searchResultJSON = `[]`
	statsPayloadJSON = `{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":1,"spanCount":1,"serviceCount":1,"errorCount":0,"lastReceived":"` + strconv.FormatUint(traceLastNs, 10) + `"},"logs":{"logCount":0,"errorCount":0,"lastReceived":null},"metrics":{"metricCount":0,"dataPointCount":0,"lastReceived":null},"evals":{"runCount":1,"lastReceived":"` + strconv.FormatUint(evalLastNs, 10) + `"},"rejections":[]}`
	out, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)}, "evals", "--endpoint", viewer.URL, "--since", "30m", "--anchor", "latest", "--json")
	require.NoError(t, err)
	assert.Equal(t, "[]\n", out)
	assert.Empty(t, errOut)
	require.Len(t, seen, 2)
	params = seen[1].Params.(map[string]any)
	assert.Equal(t, strconv.FormatUint(evalLastNs-uint64(30*time.Minute), 10), params["startTime"])
	assert.Equal(t, strconv.FormatUint(evalLastNs, 10), params["endTime"])

	// 3. Without evals block in getStats, --since 30m --anchor latest ignores traces/logs/metrics and falls back to now.
	seen = nil
	statsPayloadJSON = `{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":1,"spanCount":1,"serviceCount":1,"errorCount":0,"lastReceived":"` + strconv.FormatUint(traceLastNs, 10) + `"},"logs":{"logCount":0,"errorCount":0,"lastReceived":null},"metrics":{"metricCount":0,"dataPointCount":0,"lastReceived":null},"rejections":[]}`
	_, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)}, "evals", "--endpoint", viewer.URL, "--since", "30m", "--anchor", "latest", "--json")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	require.Len(t, seen, 2)
	params = seen[1].Params.(map[string]any)
	assert.Equal(t, strconv.FormatInt(now.Add(-30*time.Minute).UnixNano(), 10), params["startTime"])
	assert.Equal(t, strconv.FormatInt(now.UnixNano(), 10), params["endTime"])

	// 4. Empty-store fallback on --since 30m --anchor latest falls back to now.
	seen = nil
	statsPayloadJSON = `{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":0,"spanCount":0,"serviceCount":0,"errorCount":0,"lastReceived":null},"logs":{"logCount":0,"errorCount":0,"lastReceived":null},"metrics":{"metricCount":0,"dataPointCount":0,"lastReceived":null},"evals":{"runCount":0,"lastReceived":null},"rejections":[]}`
	_, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)}, "evals", "--endpoint", viewer.URL, "--since", "30m", "--anchor", "latest", "--json")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	require.Len(t, seen, 2)
	params = seen[1].Params.(map[string]any)
	assert.Equal(t, strconv.FormatInt(now.Add(-30*time.Minute).UnixNano(), 10), params["startTime"])
	assert.Equal(t, strconv.FormatInt(now.UnixNano(), 10), params["endTime"])

	// 5. evals --since 1h (now-anchored) with 0 results emits stderr hint using evals.lastReceived only (and filter-aware wording). Plain evals (unbounded) does not.
	seen = nil
	statsPayloadJSON = `{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":1,"spanCount":1,"serviceCount":1,"errorCount":0,"lastReceived":"` + strconv.FormatUint(traceLastNs, 10) + `"},"logs":{"logCount":0,"errorCount":0,"lastReceived":null},"metrics":{"metricCount":0,"dataPointCount":0,"lastReceived":null},"evals":{"runCount":1,"lastReceived":"` + strconv.FormatUint(evalLastNs, 10) + `"},"rejections":[]}`
	out, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)}, "evals", "--endpoint", viewer.URL, "--since", "1h", "--json")
	require.NoError(t, err)
	assert.Equal(t, "[]\n", out)
	assert.Equal(t, "Note: no records in the last 1h0m0s from now. Latest stored evaluation runs is 2020-01-01T00:02:00Z. Try --anchor latest or --all-time.\n", errOut)

	_, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)}, "evals", "--endpoint", viewer.URL, "--dataset", "orca-bench", "--since", "1h", "--json")
	require.NoError(t, err)
	assert.Equal(t, "Note: no matching records in the last 1h0m0s from now. Latest stored evaluation runs is 2020-01-01T00:02:00Z. Try --anchor latest or --all-time.\n", errOut)

	// When evals has no stored data while traces has older data, evals --since must not emit a false trace hint.
	statsPayloadJSON = `{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":1,"spanCount":1,"serviceCount":1,"errorCount":0,"lastReceived":"` + strconv.FormatUint(traceLastNs, 10) + `"},"logs":{"logCount":0,"errorCount":0,"lastReceived":null},"metrics":{"metricCount":0,"dataPointCount":0,"lastReceived":null},"evals":{"runCount":0,"lastReceived":null},"rejections":[]}`
	_, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)}, "evals", "--endpoint", viewer.URL, "--since", "1h", "--json")
	require.NoError(t, err)
	assert.Empty(t, errOut)

	// Pre-epoch --since clamps startTime cleanly to "0" without error.
	seen = nil
	_, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)}, "evals", "--endpoint", viewer.URL, "--since", "600000h", "--json")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	require.Len(t, seen, 2)
	assert.Equal(t, "searchEvalRunSummaries", seen[0].Method)
	assert.Equal(t, "getStats", seen[1].Method)
	assert.Equal(t, "0", seen[0].Params.(map[string]any)["startTime"])

	seen = nil
	out, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)}, "evals", "--endpoint", viewer.URL, "--json")
	require.NoError(t, err)
	assert.Equal(t, "[]\n", out)
	assert.Empty(t, errOut)
	require.Len(t, seen, 1, "unbounded evals must not call getStats")

	// 6. evals --help exposes --all-time and --anchor; evals overview --since 1h emits empty hint on 0 runs.
	var overviewResponseJSON string
	overviewServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req rpcRequestEnvelope
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		if req.Method == "getStats" {
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + statsPayloadJSON + `}`))
			return
		}
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + overviewResponseJSON + `}`))
	}))
	defer overviewServer.Close()

	statsPayloadJSON = `{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":1,"spanCount":1,"serviceCount":1,"errorCount":0,"lastReceived":"` + strconv.FormatUint(traceLastNs, 10) + `"},"logs":{"logCount":0,"errorCount":0,"lastReceived":null},"metrics":{"metricCount":0,"dataPointCount":0,"lastReceived":null},"evals":{"runCount":1,"lastReceived":"` + strconv.FormatUint(evalLastNs, 10) + `"},"rejections":[]}`
	overviewResponseJSON = `{"summary":{"runCount":0,"modelCount":0,"distinctCaseCount":0,"totalResultCount":0,"partialRepeatRunCount":0,"ungradedResultCount":0,"errorResultCount":0,"storedCostRunCount":0,"computedCostRunCount":0,"storedDurationRunCount":0,"computedDurationRunCount":0,"meanPassAt1":null,"meanPassPowK":null,"meanPassAtK":null,"medianRunCost":null,"costCurrency":null,"medianRunDuration":null},"cases":[]}`
	_, errOut, err = execCLI(t, cliOptions{client: overviewServer.Client(), now: fixedClock(now)}, "evals", "overview", "--endpoint", overviewServer.URL, "--since", "1h", "--json")
	require.NoError(t, err)
	assert.Equal(t, "Note: no records in the last 1h0m0s from now. Latest stored evaluation runs is 2020-01-01T00:02:00Z. Try --anchor latest or --all-time.\n", errOut)

	help, _, err := execCLI(t, cliOptions{client: offlineHTTPClient(t), mergeErr: true}, "evals", "--help")
	require.NoError(t, err)
	assert.Contains(t, help, "--all-time")
	assert.Contains(t, help, "--anchor")
	assert.Contains(t, help, "errors")
}

func TestEvalsErrorsCLIEndToEndWithDuckDB(t *testing.T) {
	t.Parallel()
	viewer, _ := startCLIImportIntegration(t)
	tmp := t.TempDir()

	writeHarborErrRun := func(dirName, jobID, dataset, model, toolMsg string, statusOnly bool) string {
		harborDir := filepath.Join(tmp, dirName)
		trialDir := filepath.Join(harborDir, "checkout-fail__t1")
		require.NoError(t, os.MkdirAll(filepath.Join(trialDir, "verifier"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(harborDir, "config.json"), []byte(`{
			"job_id": "`+jobID+`",
			"dataset_name": "`+dataset+`",
			"agent": {"name": "mini-swe", "model_name": "`+model+`"}
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(trialDir, "result.json"), []byte(`{
			"task_name": "checkout-fail",
			"trial_name": "checkout-fail__t1",
			"agent_result": {"output": "tool call failed"}
		}`), 0o600))

		obsResults := `{"source_call_id": "tc-1", "is_error": true, "error": "` + toolMsg + `"}`
		toolCalls := `[{"tool_call_id": "tc-1", "function_name": "grafana_query_prometheus", "arguments": {"expr": "up"}}]`
		if statusOnly {
			toolCalls = `[
				{"tool_call_id": "tc-1", "function_name": "grafana_query_prometheus", "arguments": {"expr": "up"}},
				{"tool_call_id": "tc-2", "function_name": "fetch_token", "arguments": {}}
			]`
			obsResults += `, {"source_call_id": "tc-2", "exit_code": 1}`
		}

		require.NoError(t, os.WriteFile(filepath.Join(trialDir, "agent", "trajectory.json"), []byte(`{
			"schema_version": "ATIF-v1.6",
			"trajectory_id": "traj-`+jobID+`",
			"agent": {"name": "mini-swe", "model_name": "`+model+`"},
			"steps": [{
				"step_id": 1,
				"source": "agent",
				"message": "Querying metrics",
				"tool_calls": `+toolCalls+`,
				"observation": {"results": [`+obsResults+`]}
			}]
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(trialDir, "verifier", "reward.txt"), []byte("0.0\n"), 0o600))
		return harborDir
	}

	// Ensure agent directory exists before writing trajectory.json in Harbor layout.
	require.NoError(t, os.MkdirAll(filepath.Join(tmp, "hb-err-1", "checkout-fail__t1", "agent"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(tmp, "hb-err-2", "checkout-fail__t1", "agent"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(tmp, "hb-err-3", "checkout-fail__t1", "agent"), 0o755))

	dir1 := writeHarborErrRun("hb-err-1", "err-job-1", "o11y-bench", "anthropic/claude-sonnet-4-6", "PromQL timeout after 1500ms at 2026-12-10T10:00:00Z", true)
	dir2 := writeHarborErrRun("hb-err-2", "err-job-2", "o11y-bench", "openai/gpt-5", "PromQL timeout after 2900ms at 2026-12-10T11:00:00Z", false)
	dir3 := writeHarborErrRun("hb-err-3", "err-job-3", "other-bench", "openai/gpt-5", "Other dataset error", false)
	_ = runImportIntegrationCLI(t, viewer, dir1, dir2, dir3)

	out, _, err := execCLI(t, cliOptions{}, "evals", "--endpoint", viewer, "--json")
	require.NoError(t, err)
	var summaries []map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &summaries))
	require.Len(t, summaries, 3)

	var run1, run2 string
	for _, s := range summaries {
		if s["evaluation"] == "o11y-bench" && strings.Contains(s["model"].(string), "sonnet") {
			run1 = s["id"].(string)
		} else if s["evaluation"] == "o11y-bench" {
			run2 = s["id"].(string)
		}
	}
	require.NotEmpty(t, run1)
	require.NotEmpty(t, run2)

	// 1. Single-run text + JSON includes MATCHES.
	out, _, err = execCLI(t, cliOptions{}, "evals", "errors", "--endpoint", viewer, run1)
	require.NoError(t, err)
	assert.Contains(t, out, "STEP ERROR SUMMARY")
	assert.Contains(t, out, "FAILING TOOLS (2)")
	assert.Contains(t, out, "ERROR PATTERNS (2)")
	assert.Contains(t, out, "MATCHES (2)")
	assert.Contains(t, out, "sampleTraceId")
	assert.Contains(t, out, "sampleSpanId")
	assert.Contains(t, out, "firstTraceId")
	assert.Contains(t, out, "firstSpanId")
	assert.Contains(t, out, "grafana_query_prometheus")
	assert.Contains(t, out, "fetch_token")
	assert.Contains(t, out, "PromQL timeout after <dur> at <ts>")
	assert.Contains(t, out, "Status: error")

	out, _, err = execCLI(t, cliOptions{}, "evals", "errors", "--endpoint", viewer, run1, "--json")
	require.NoError(t, err)
	var singleDoc struct {
		TotalFailingSteps  int64            `json:"totalFailingSteps"`
		TotalAffectedCases int64            `json:"totalAffectedCases"`
		ToolFacets         []map[string]any `json:"toolFacets"`
		ErrorPatterns      []map[string]any `json:"errorPatterns"`
		Matches            []map[string]any `json:"matches"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &singleDoc))
	assert.Equal(t, int64(2), singleDoc.TotalFailingSteps)
	assert.Equal(t, int64(1), singleDoc.TotalAffectedCases)
	assert.Len(t, singleDoc.Matches, 2)
	require.NotEmpty(t, singleDoc.ToolFacets)
	assert.Contains(t, singleDoc.ToolFacets[0], "sampleTraceId")
	assert.Contains(t, singleDoc.ToolFacets[0], "sampleSpanId")
	assert.NotContains(t, singleDoc.ToolFacets[0], "sampleTraceID")
	assert.NotContains(t, singleDoc.ToolFacets[0], "sampleSpanID")
	assert.Contains(t, singleDoc.Matches[0], "firstTraceId")
	assert.Contains(t, singleDoc.Matches[0], "firstSpanId")
	assert.NotContains(t, singleDoc.Matches[0], "firstTraceID")
	assert.NotContains(t, singleDoc.Matches[0], "firstSpanID")

	// 2. Compare two runs deduplicates caseCount across runs and emits MATCHES.
	out, _, err = execCLI(t, cliOptions{}, "evals", "errors", "--endpoint", viewer, run1, run2, "--json")
	require.NoError(t, err)
	var compareDoc struct {
		TotalFailingSteps  int64            `json:"totalFailingSteps"`
		TotalAffectedCases int64            `json:"totalAffectedCases"`
		ToolFacets         []map[string]any `json:"toolFacets"`
		Matches            []map[string]any `json:"matches"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &compareDoc))
	assert.Equal(t, int64(3), compareDoc.TotalFailingSteps)
	assert.Equal(t, int64(1), compareDoc.TotalAffectedCases)
	assert.Equal(t, "grafana_query_prometheus", compareDoc.ToolFacets[0]["name"])
	assert.EqualValues(t, 2, compareDoc.ToolFacets[0]["runCount"])
	assert.Len(t, compareDoc.Matches, 3)

	// 3. Dataset + limit + query scope omits MATCHES section in text and returns matches=[] in JSON.
	out, _, err = execCLI(t, cliOptions{}, "evals", "errors", "--endpoint", viewer, "--dataset", "o11y-bench", "--limit", "1")
	require.NoError(t, err)
	assert.Contains(t, out, "STEP ERROR SUMMARY")
	assert.Contains(t, out, "FAILING TOOLS (1)")
	assert.Contains(t, out, "ERROR PATTERNS (1)")
	assert.NotContains(t, out, "MATCHES (")

	out, _, err = execCLI(t, cliOptions{}, "evals", "errors", "--endpoint", viewer, "--dataset", "o11y-bench", "--query", "gpt-5", "--json")
	require.NoError(t, err)
	var dsDoc struct {
		TotalFailingSteps int64            `json:"totalFailingSteps"`
		ToolFacets        []map[string]any `json:"toolFacets"`
		Matches           []any            `json:"matches"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &dsDoc))
	assert.Equal(t, int64(1), dsDoc.TotalFailingSteps)
	assert.Len(t, dsDoc.ToolFacets, 1)
	assert.Empty(t, dsDoc.Matches)
}

func TestEvalsErrorsCLIValidationAndEmptyHint(t *testing.T) {
	t.Parallel()
	client := offlineHTTPClient(t)
	validRun := "018f0000-0000-7000-8000-000000000001"

	badCases := [][]string{
		{"evals", "errors", "--limit", "0"},
		{"evals", "errors", "--limit", "101"},
		{"evals", "errors", "not-a-uuid"},
		{"evals", "errors", validRun, "--dataset", "o11y-bench"},
		{"evals", "errors", validRun, "--query", "timeout"},
		{"evals", "errors", validRun, "--since", "1h"},
		{"evals", "errors", validRun, "--start", "2026-10-02T08:00:00Z"},
		{"evals", "errors", validRun, "--end", "2026-10-02T09:00:00Z"},
		{"evals", "errors", validRun, "--all-time"},
		{"evals", "errors", validRun, "--anchor", "latest"},
		{"evals", "errors", "--since", "5m", "--start", "2026-10-02T08:00:00Z", "--end", "2026-10-02T09:00:00Z"},
		{"evals", "errors", "--anchor", "latest-0s"},
	}
	tooMany := append([]string{"evals", "errors"}, strings.Split(strings.TrimSpace(strings.Repeat(validRun+" ", 65)), " ")...)
	badCases = append(badCases, tooMany)

	for _, args := range badCases {
		_, _, err := execCLI(t, cliOptions{client: client}, args...)
		require.Error(t, err, "args=%v", args)
	}

	// Verify empty window stderr hint fires when totalFailingSteps == 0 and --since misses older stored runs.
	now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	const evalLastNs = uint64(1_577_836_920_000_000_000)
	statsPayload := `{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":0,"spanCount":0,"serviceCount":0,"errorCount":0,"lastReceived":null},"logs":{"logCount":0,"errorCount":0,"lastReceived":null},"metrics":{"metricCount":0,"dataPointCount":0,"lastReceived":null},"evals":{"runCount":1,"lastReceived":"` + strconv.FormatUint(evalLastNs, 10) + `"},"rejections":[]}`
	facetsPayload := `{"totalFailingSteps":0,"totalAffectedCases":0,"toolFacets":[],"errorPatterns":[],"matches":[]}`

	viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req rpcRequestEnvelope
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		if req.Method == "getStats" {
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + statsPayload + `}`))
			return
		}
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + facetsPayload + `}`))
	}))
	defer viewer.Close()

	out, errOut, err := execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)}, "evals", "errors", "--endpoint", viewer.URL, "--since", "1h", "--json")
	require.NoError(t, err)
	assert.Equal(t, facetsPayload+"\n", out)
	assert.Equal(t, "Note: no records in the last 1h0m0s from now. Latest stored evaluation runs is 2020-01-01T00:02:00Z. Try --anchor latest or --all-time.\n", errOut)
}

func TestEvalsTagsAndNotesCLIEndToEndWithDuckDB(t *testing.T) {
	t.Parallel()
	viewer, _ := startCLIImportIntegration(t)
	tmp := t.TempDir()

	writeHarborRun := func(dirName, jobID, dataset, model, promptText string) string {
		harborDir := filepath.Join(tmp, dirName)
		trialDir := filepath.Join(harborDir, "oom-task__t1")
		require.NoError(t, os.MkdirAll(filepath.Join(trialDir, "verifier"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(harborDir, "config.json"), []byte(`{
			"job_id": "`+jobID+`",
			"dataset_name": "`+dataset+`",
			"agent": {"name": "mini-swe", "model_name": "`+model+`"}
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(trialDir, "result.json"), []byte(`{
			"task_name": "oom-task",
			"trial_name": "oom-task__t1",
			"instruction": "`+promptText+`",
			"agent_result": {"output": "out"}
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(trialDir, "verifier", "reward.txt"), []byte("1.0\n"), 0o600))
		return harborDir
	}

	dir1 := writeHarborRun("hb-tag-1", "tag-job-1", "orca-bench", "anthropic/claude-sonnet-4-6", "Prompt 1")
	dir2 := writeHarborRun("hb-tag-2", "tag-job-2", "orca-bench", "openai/gpt-5", "Prompt 2")
	dir3 := writeHarborRun("hb-tag-3", "tag-job-3", "sql-bench", "openai/gpt-5", "Prompt 3")
	_ = runImportIntegrationCLI(t, viewer, dir1, dir2, dir3)

	out, _, err := execCLI(t, cliOptions{}, "evals", "--endpoint", viewer, "--json")
	require.NoError(t, err)
	var summaries []map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &summaries))
	require.Len(t, summaries, 3)

	var run1, run2 string
	for _, s := range summaries {
		if s["evaluation"] == "orca-bench" && strings.Contains(s["model"].(string), "sonnet") {
			run1 = s["id"].(string)
		} else if s["evaluation"] == "orca-bench" {
			run2 = s["id"].(string)
		}
	}
	require.NotEmpty(t, run1)
	require.NotEmpty(t, run2)

	// 1. Add case tag + case note via CLI, verify hydrated into run2 and isolated from sql-bench.
	out, _, err = execCLI(t, cliOptions{}, "evals", "tag", "add", "  Bad   Grader ", "--endpoint", viewer, "--dataset", "orca-bench", "--case", "oom-task")
	require.NoError(t, err)
	assert.Contains(t, out, "TAG UPDATED")
	assert.Contains(t, out, "bad grader")

	out, _, err = execCLI(t, cliOptions{}, "evals", "tag", "add", "Baseline", "--endpoint", viewer, "--run", run1, "--json")
	require.NoError(t, err)
	var addExpDoc struct {
		ScopeKind string   `json:"scopeKind"`
		ScopeKey  string   `json:"scopeKey"`
		Tags      []string `json:"tags"`
		Tag       string   `json:"tag"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &addExpDoc))
	assert.Equal(t, "experiment", addExpDoc.ScopeKind)
	assert.Equal(t, run1, addExpDoc.ScopeKey)
	assert.Equal(t, []string{"baseline"}, addExpDoc.Tags)
	assert.Equal(t, "baseline", addExpDoc.Tag)

	out, _, err = execCLI(t, cliOptions{}, "evals", "note", "  Verifier times out randomly  ", "--endpoint", viewer, "--dataset", "orca-bench", "--case", "oom-task", "--json")
	require.NoError(t, err)
	var noteDoc struct {
		Note string `json:"note"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &noteDoc))
	assert.Equal(t, "Verifier times out randomly", noteDoc.Note)

	out, _, err = execCLI(t, cliOptions{}, "evals", "note", "Run 1 baseline note", "--endpoint", viewer, "--run", run1)
	require.NoError(t, err)
	assert.Contains(t, out, "NOTE UPDATED")
	assert.Contains(t, out, "Run 1 baseline note")

	// 2. evals tags (filtered and unfiltered, text and JSON).
	out, _, err = execCLI(t, cliOptions{}, "evals", "tags", "--endpoint", viewer)
	require.NoError(t, err)
	assert.Contains(t, out, "LOCAL TAGS (2)")
	assert.Contains(t, out, "bad grader")
	assert.Contains(t, out, "baseline")

	out, _, err = execCLI(t, cliOptions{}, "evals", "tags", "--endpoint", viewer, "--dataset", "sql-bench", "--json")
	require.NoError(t, err)
	var sqlTagsDoc struct {
		Tags []any `json:"tags"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &sqlTagsDoc))
	assert.Empty(t, sqlTagsDoc.Tags)

	// 3. eval <run2> --json and eval <run2> --case oom-task --json see the shared case annotation.
	out, _, err = execCLI(t, cliOptions{}, "eval", "--endpoint", viewer, run2, "--json")
	require.NoError(t, err)
	var run2View struct {
		Run struct {
			TaggedCaseCount int64 `json:"taggedCaseCount"`
		} `json:"run"`
		Cases []struct {
			CompareKey string   `json:"compareKey"`
			LocalTags  []string `json:"localTags"`
			LocalNote  *string  `json:"localNote"`
		} `json:"cases"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &run2View))
	assert.Equal(t, int64(1), run2View.Run.TaggedCaseCount)
	require.Len(t, run2View.Cases, 1)
	assert.Equal(t, "oom-task", run2View.Cases[0].CompareKey)
	assert.Equal(t, []string{"bad grader"}, run2View.Cases[0].LocalTags)
	require.NotNil(t, run2View.Cases[0].LocalNote)
	assert.Equal(t, "Verifier times out randomly", *run2View.Cases[0].LocalNote)

	// 4. Remove tag and clear note.
	out, _, err = execCLI(t, cliOptions{}, "evals", "tag", "remove", "bad grader", "--endpoint", viewer, "--dataset", "orca-bench", "--case", "oom-task", "--json")
	require.NoError(t, err)
	var remDoc struct {
		Tags []string `json:"tags"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &remDoc))
	assert.Empty(t, remDoc.Tags)

	out, _, err = execCLI(t, cliOptions{}, "evals", "note", "--clear", "--endpoint", viewer, "--dataset", "orca-bench", "--case", "oom-task")
	require.NoError(t, err)
	assert.Contains(t, out, "NOTE CLEARED")

	out, _, err = execCLI(t, cliOptions{}, "evals", "note", "--clear", "--endpoint", viewer, "--run", run1, "--json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(out), &noteDoc))
	assert.Equal(t, "", noteDoc.Note)
}

func TestEvalsTagsAndNotesCLIValidationErrors(t *testing.T) {
	t.Parallel()
	client := offlineHTTPClient(t)
	validRun := "018f0000-0000-7000-8000-000000000001"

	badCases := [][]string{
		// Missing target
		{"evals", "tag", "add", "flaky"},
		{"evals", "tag", "remove", "flaky"},
		{"evals", "note", "some note"},
		{"evals", "note", "--clear"},
		// --run vs --case / --dataset mutual exclusion
		{"evals", "tag", "add", "flaky", "--run", validRun, "--case", "c1"},
		{"evals", "tag", "add", "flaky", "--run", validRun, "--dataset", "ds"},
		{"evals", "tag", "remove", "flaky", "--run", validRun, "--dataset", "ds", "--case", "c1"},
		{"evals", "note", "text", "--run", validRun, "--case", "c1"},
		{"evals", "note", "--clear", "--run", validRun, "--dataset", "ds"},
		// --case without --dataset or empty --case / --run
		{"evals", "tag", "add", "flaky", "--case", "c1"},
		{"evals", "tag", "add", "flaky", "--dataset", "", "--case", "c1"},
		{"evals", "tag", "add", "flaky", "--dataset", "ds", "--case", "   "},
		{"evals", "tag", "add", "flaky", "--run", ""},
		{"evals", "tag", "add", "flaky", "--run", "not-a-uuid"},
		// Empty / invalid tag
		{"evals", "tag", "add", "", "--run", validRun},
		{"evals", "tag", "add", "   ", "--run", validRun},
		{"evals", "tag", "add", "bad\ntag", "--run", validRun},
		{"evals", "tag", "add", strings.Repeat("a", 49), "--run", validRun},
		{"evals", "tag", "remove", "   ", "--run", validRun},
		// --clear vs [text] and empty / overlong note
		{"evals", "note", "--run", validRun},
		{"evals", "note", "text", "--clear", "--run", validRun},
		{"evals", "note", "   ", "--run", validRun},
		{"evals", "note", strings.Repeat("a", 2001), "--run", validRun},
		// Unexpected positional args
		{"evals", "tags", "extra"},
		{"evals", "tag", "add", "--run", validRun},
		{"evals", "note", "one", "two", "--run", validRun},
	}

	for _, args := range badCases {
		_, _, err := execCLI(t, cliOptions{client: client}, args...)
		require.Error(t, err, "args=%v", args)
		assert.False(t, strings.Contains(err.Error(), "unexpected HTTP"), "args=%v err=%v", args, err)
	}
}

func TestEvalsHelpFormattingAndImportParity(t *testing.T) {
	t.Parallel()
	client := offlineHTTPClient(t)

	evalsHelp, _, err := execCLI(t, cliOptions{client: client, mergeErr: true}, "evals", "--help")
	require.NoError(t, err)
	assert.NotContains(t, evalsHelp, "otel-desktop-viewer evals overview")
	assert.NotContains(t, evalsHelp, "otel-desktop-viewer evals tag add")
	assert.Contains(t, evalsHelp, "Viewer HTTP URL")
	assert.Contains(t, evalsHelp, "Lookback window (e.g. 30m, 6h)")

	for _, action := range []string{"add", "remove"} {
		tagHelp, _, err := execCLI(t, cliOptions{client: client, mergeErr: true}, "evals", "tag", action, "--help")
		require.NoError(t, err)
		assert.False(t, strings.HasPrefix(tagHelp, "\n"), "tag %s --help must not start with blank line", action)
		assert.Contains(t, tagHelp, "local tag")
	}

	importHelp, _, err := execCLI(t, cliOptions{client: client, mergeErr: true}, "import", "--help")
	require.NoError(t, err)
	for _, want := range []string{"import <path> [path...]", "OTLP", "Parquet", "Promptfoo", "Inspect", "Harbor"} {
		assert.Contains(t, importHelp, want)
	}
}

func TestEvalsUnifiedWindowsAndPersistentEndpoint(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	const evalLastNs = uint64(1_790_942_400_000_000_000) // 2026-10-02T12:00:00Z
	statsJSON := `{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":0,"spanCount":0,"serviceCount":0,"errorCount":0,"lastReceived":null},"logs":{"logCount":0,"errorCount":0,"lastReceived":null},"metrics":{"metricCount":0,"dataPointCount":0,"lastReceived":null},"evals":{"runCount":1,"lastReceived":"` + strconv.FormatUint(evalLastNs, 10) + `"},"rejections":[]}`

	var seen []rpcRequestEnvelope
	var seenHost []string
	viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenHost = append(seenHost, r.Host)
		var req rpcRequestEnvelope
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		seen = append(seen, req)
		switch req.Method {
		case "getStats":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + statsJSON + `}`))
		case "getEvalStepErrorFacets":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"totalFailingSteps":0,"totalAffectedCases":0,"toolFacets":[],"errorPatterns":[],"matches":[]}}`))
		case "getEvalDatasetOverview":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"summary":{"runCount":0,"modelCount":0,"distinctCaseCount":0,"totalResultCount":0,"partialRepeatRunCount":0,"ungradedResultCount":0,"errorResultCount":0,"storedCostRunCount":0,"computedCostRunCount":0,"storedDurationRunCount":0,"computedDurationRunCount":0,"meanPassAt1":null,"meanPassPowK":null,"meanPassAtK":null,"medianRunCost":null,"costCurrency":null,"medianRunDuration":null},"cases":[]}}`))
		case "listEvalTags":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"tags":[]}}`))
		case "addEvalTag":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"scopeKind":"experiment","evaluation":"","scopeKey":"018f0000-0000-7000-8000-000000000001","tags":["flaky"],"tag":"flaky","updatedAt":"1"}}`))
		case "setEvalNote":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"scopeKind":"experiment","evaluation":"","scopeKey":"018f0000-0000-7000-8000-000000000001","note":"ok","updatedAt":"1"}}`))
		default:
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":[]}`))
		}
	}))
	defer viewer.Close()

	// Bare --anchor latest defaults --since to 1h on evals and evals errors.
	_, _, err := execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)}, "evals", "--endpoint", viewer.URL, "--anchor", "latest", "--json")
	require.NoError(t, err)
	require.Len(t, seen, 2)
	p := seen[1].Params.(map[string]any)
	assert.Equal(t, strconv.FormatUint(evalLastNs-uint64(time.Hour), 10), p["startTime"])
	assert.Equal(t, strconv.FormatUint(evalLastNs, 10), p["endTime"])

	// --anchor latest-1h --since 15m shifts window cleanly.
	seen = nil
	_, _, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)}, "evals", "--endpoint", viewer.URL, "--anchor", "latest-1h", "--since", "15m", "--json")
	require.NoError(t, err)
	require.Len(t, seen, 2)
	p = seen[1].Params.(map[string]any)
	assert.Equal(t, strconv.FormatUint(evalLastNs-uint64(75*time.Minute), 10), p["startTime"])
	assert.Equal(t, strconv.FormatUint(evalLastNs-uint64(time.Hour), 10), p["endTime"])

	// --end with --since and --start with --since.
	endTarget := time.Date(2026, 10, 2, 9, 0, 0, 0, time.UTC)
	seen = nil
	_, _, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)}, "evals", "--endpoint", viewer.URL, "--end", endTarget.Format(time.RFC3339), "--since", "5m", "--json")
	require.NoError(t, err)
	p = seen[0].Params.(map[string]any)
	assert.Equal(t, strconv.FormatInt(endTarget.Add(-5*time.Minute).UnixNano(), 10), p["startTime"])
	assert.Equal(t, strconv.FormatInt(endTarget.UnixNano(), 10), p["endTime"])

	startTarget := time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC)
	seen = nil
	_, _, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)}, "evals", "--endpoint", viewer.URL, "--start", startTarget.Format(time.RFC3339), "--since", "5m", "--json")
	require.NoError(t, err)
	p = seen[0].Params.(map[string]any)
	assert.Equal(t, strconv.FormatInt(startTarget.UnixNano(), 10), p["startTime"])
	assert.Equal(t, strconv.FormatInt(startTarget.Add(5*time.Minute).UnixNano(), 10), p["endTime"])

	// Persistent --endpoint before and after every evals subcommand.
	runID := "018f0000-0000-7000-8000-000000000001"
	subCalls := [][]string{
		{"evals", "--endpoint", viewer.URL, "overview", "--json"},
		{"evals", "overview", "--endpoint", viewer.URL, "--json"},
		{"evals", "--endpoint", viewer.URL, "errors", "--json"},
		{"evals", "errors", "--endpoint", viewer.URL, "--json"},
		{"evals", "--endpoint", viewer.URL, "tags", "--json"},
		{"evals", "tags", "--endpoint", viewer.URL, "--json"},
		{"evals", "--endpoint", viewer.URL, "tag", "add", "flaky", "--run", runID, "--json"},
		{"evals", "tag", "--endpoint", viewer.URL, "add", "flaky", "--run", runID, "--json"},
		{"evals", "tag", "add", "flaky", "--run", runID, "--endpoint", viewer.URL, "--json"},
		{"evals", "--endpoint", viewer.URL, "note", "ok", "--run", runID, "--json"},
		{"evals", "note", "ok", "--run", runID, "--endpoint", viewer.URL, "--json"},
	}
	wantHost := strings.TrimPrefix(viewer.URL, "http://")
	for _, args := range subCalls {
		seenHost = nil
		_, _, err := execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)}, args...)
		require.NoError(t, err, "args=%v", args)
		require.NotEmpty(t, seenHost)
		assert.Equal(t, wantHost, seenHost[0], "args=%v", args)
	}

	for _, path := range [][]string{
		{"evals"}, {"evals", "overview"}, {"evals", "errors"},
		{"evals", "tags"}, {"evals", "tag"}, {"evals", "tag", "add"}, {"evals", "note"},
	} {
		helpOut, _, err := execCLI(t, cliOptions{client: offlineHTTPClient(t), mergeErr: true}, append(append([]string(nil), path...), "--help")...)
		require.NoError(t, err)
		assert.Equal(t, 1, strings.Count(helpOut, "--endpoint"), "expected single --endpoint line in:\n%s", helpOut)
	}
}

func TestEvalsHelpGuidanceAndQueryExampleSQL(t *testing.T) {
	t.Parallel()

	offline := cliOptions{client: offlineHTTPClient(t), mergeErr: true}

	evalsHelp, _, err := execCLI(t, offline, "evals", "--help")
	require.NoError(t, err)
	assert.Contains(t, evalsHelp, "not in-flight")
	assert.Contains(t, evalsHelp, "query or eval --json")

	overviewHelp, _, err := execCLI(t, offline, "evals", "overview", "--help")
	require.NoError(t, err)
	assert.Contains(t, overviewHelp, "--query narrows runs only")
	assert.Contains(t, overviewHelp, "--min-runs drops rarer cases")

	evalHelp, _, err := execCLI(t, offline, "eval", "--help")
	require.NoError(t, err)
	assert.Contains(t, evalHelp, "imported evaluation runs")
	assert.Contains(t, evalHelp, "--json or query")

	queryHelp, _, err := execCLI(t, offline, "query", "--help")
	require.NoError(t, err)
	for _, want := range []string{
		"eval_experiments",
		"eval_cases",
		"eval_results",
		"eval_grades",
		"eval_steps",
		"describe eval_cases",
	} {
		assert.Contains(t, queryHelp, want)
	}

	skillsOut, _, err := execCLI(t, offline, "skills")
	require.NoError(t, err)
	for _, want := range []string{
		"not in-flight",
		"--query` narrows runs only",
		"--min-runs",
		"eval <run-id> --json",
		"eval_experiments",
		"eval_cases",
		"eval_results",
		"eval_grades",
		"eval_steps",
		"query 'describe <table>'",
	} {
		assert.Contains(t, skillsOut, want)
	}

	// Execute the exact SQL example from query --help against DuckDB.
	viewer, _ := startCLIImportIntegration(t)
	tmp := t.TempDir()
	harborDir := filepath.Join(tmp, "hb-sql")
	trialDir := filepath.Join(harborDir, "oom-task__t1")
	require.NoError(t, os.MkdirAll(filepath.Join(trialDir, "verifier"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(harborDir, "config.json"), []byte(`{
		"job_id": "cli-sql-1",
		"dataset_name": "orca-bench",
		"agent": {"name": "mini-swe", "model_name": "anthropic/claude-sonnet-4-6"}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "result.json"), []byte(`{
		"task_name": "oom-task",
		"trial_name": "oom-task__t1",
		"agent_result": {"output": "Found OOM leak"}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "verifier", "reward.txt"), []byte("1.0\n"), 0o600))
	_ = runImportIntegrationCLI(t, viewer, harborDir)

	const exampleSQL = "select e.model, avg(case when g.passed then 1.0 else 0.0 end) as pass_rate from eval_experiments e join eval_cases c on c.experiment_id = e.id join eval_results r on r.experiment_id = e.id and r.case_id = c.id join eval_grades g on g.experiment_id = e.id and g.result_id = r.id and g.target_kind = 'result' where e.evaluation = 'orca-bench' and c.name not like 'flaky-%' group by e.model"
	assert.Contains(t, queryHelp, exampleSQL)

	out, _, err := execCLI(t, cliOptions{}, "query", exampleSQL, "--endpoint", viewer, "--json")
	require.NoError(t, err)
	assert.Contains(t, out, "anthropic/claude-sonnet-4-6")

	descOut, _, err := execCLI(t, cliOptions{}, "query", "describe eval_cases", "--endpoint", viewer)
	require.NoError(t, err)
	assert.Contains(t, descOut, "experiment_id")

	emptyOut, errOut, err := execCLI(t, cliOptions{}, "evals", "--endpoint", viewer, "--dataset", "missing-bench", "--json")
	require.NoError(t, err)
	assert.Equal(t, "[]\n", emptyOut)
	assert.Contains(t, errOut, `Hint: dataset "missing-bench" not found. Available datasets: orca-bench.`)
	assert.NotContains(t, errOut, ";")
	assert.NotContains(t, errOut, "\u2014")
}
