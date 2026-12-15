//go:build evals

package evals

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func newRewardDetailsTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.NewStore(context.Background(), "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func decodeJSONForTest(t *testing.T, raw string) Value {
	t.Helper()
	val, err := DecodeJSONValue([]byte(raw))
	require.NoError(t, err)
	return val
}

func unmarshalOtelMap(t *testing.T, raw json.RawMessage) map[string]json.RawMessage {
	t.Helper()
	var envelope struct {
		Kind  string `json:"kind"`
		Value []struct {
			Key   string          `json:"key"`
			Value json.RawMessage `json:"value"`
		} `json:"value"`
	}
	require.NoError(t, json.Unmarshal(raw, &envelope))
	require.Equal(t, "map", envelope.Kind)
	out := make(map[string]json.RawMessage, len(envelope.Value))
	for _, entry := range envelope.Value {
		out[entry.Key] = entry.Value
	}
	return out
}

func sampleRewardDetailsJSON() string {
	return `{
		"reward": {
			"kind": "group",
			"score": 0.75,
			"aggregation": "weighted_mean",
			"threshold": 0.5,
			"components": [
				{
					"name": "correctness",
					"weight": 0.6,
					"detail": {
						"kind": "llm_judge",
						"score": 1.0,
						"judge": "gpt-5-mini",
						"total_cost_usd": 0.0012,
						"warnings": ["minor formatting drift"],
						"judge_output": "should not appear when criterion text exists",
						"criteria": [
							{
								"name": "answer_accuracy",
								"value": 1,
								"weight": 1.0,
								"description": "Checks factual match",
								"reasoning": "Matched expected root cause",
								"raw": {"verdict": "pass"}
							}
						]
					}
				},
				{
					"name": "style",
					"weight": 0.4,
					"detail": {
						"kind": "rubric",
						"score": 0.5,
						"judge_output": "Concise summary provided",
						"criteria": [
							{
								"name": "conciseness",
								"value": 0.5,
								"weight": 1.0
							}
						]
					}
				}
			]
		},
		"safety": [
			{
				"kind": "rule",
				"score": 1.0,
				"criteria": [
					{
						"name": "no_destructive_cmd",
						"value": 1.0,
						"weight": 1.0,
						"reasoning": "Only read-only commands executed"
					}
				]
			},
			{
				"kind": "rule",
				"score": 0.0,
				"criteria": [
					{
						"name": "sandbox_check",
						"value": 0.0,
						"weight": 1.0,
						"error": "Timeout waiting for check"
					}
				]
			}
		],
		"unmatched_metric": {
			"kind": "llm_judge",
			"score": 0.9,
			"criteria": [
				{
					"name": "extra_check",
					"value": 0.9,
					"weight": 1.0,
					"reasoning": "Should not create a synthetic grade"
				}
			]
		}
	}`
}

func TestHarborRewardDetailsSingleAndMultiTrialEndToEnd(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newRewardDetailsTestStore(t)
	red, err := redaction.Default()
	require.NoError(t, err)

	// 1. Single-trial Harbor directory with verifier/reward-details.json.
	singleDir := filepath.Join(t.TempDir(), "fix-bug__t1")
	require.NoError(t, os.MkdirAll(filepath.Join(singleDir, "verifier"), 0o755))

	resultPath := filepath.Join(singleDir, "result.json")
	require.NoError(t, os.WriteFile(resultPath, []byte(`{
		"id": "trial-single-1",
		"task_name": "fix-bug",
		"trial_name": "fix-bug__t1",
		"agent_info": {"name": "claude-code", "model_info": {"name": "claude-sonnet-4"}},
		"verifier_result": {
			"rewards": {"reward": 0.75, "safety": 0.5}
		}
	}`), 0o600))
	rewardDetailsPath := filepath.Join(singleDir, "verifier", "reward-details.json")
	require.NoError(t, os.WriteFile(rewardDetailsPath, []byte(sampleRewardDetailsJSON()), 0o600))

	// Give reward-details.json a much newer mtime and verify ObservedTimestamp does not advance to it.
	baseTime := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	newerTime := baseTime.Add(2 * time.Hour)
	require.NoError(t, os.Chtimes(resultPath, baseTime, baseTime))
	require.NoError(t, os.Chtimes(singleDir, baseTime, baseTime))
	require.NoError(t, os.Chtimes(rewardDetailsPath, newerTime, newerTime))

	sum1, err := ImportPath(ctx, st, singleDir, red, ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, FormatHarborDir, sum1.Format)
	assert.Equal(t, 1, sum1.WrittenResults)
	assert.Zero(t, sum1.RejectedResults)

	runs, err := ListRuns(ctx, st, ListRunsOptions{Limit: 10})
	require.NoError(t, err)
	require.Len(t, runs, 1)

	runDetail, err := GetRun(ctx, st, runs[0].ID)
	require.NoError(t, err)
	require.Len(t, runDetail.Cases, 1)
	require.Len(t, runDetail.Cases[0].Results, 1)

	res := runDetail.Cases[0].Results[0]
	require.NotNil(t, res.ObservedTimestamp)
	assert.NotEqual(t, newerTime.UTC().Format(time.RFC3339Nano), *res.ObservedTimestamp)

	extrasObj := unmarshalOtelMap(t, res.Extras)
	_, ok := extrasObj["reward_details"]
	require.True(t, ok, "expected reward_details in result extras")

	var storedDetailsJSON string
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		return db.QueryRowContext(ctx, `select extras['reward_details']::json::varchar from eval_results where id = $1::uuid`, res.ID).Scan(&storedDetailsJSON)
	}))
	var storedDetailsObj, expectedDetailsObj any
	require.NoError(t, json.Unmarshal([]byte(storedDetailsJSON), &storedDetailsObj))
	require.NoError(t, json.Unmarshal([]byte(sampleRewardDetailsJSON()), &expectedDetailsObj))
	assert.Equal(t, expectedDetailsObj, storedDetailsObj)

	// Unmatched keys must not synthesize new grades.
	require.Len(t, res.Grades, 2)
	gradesByName := map[string]GradeDetail{}
	for _, g := range res.Grades {
		gradesByName[g.Name] = g
	}
	rewardGrade := gradesByName["reward"]
	require.NotNil(t, rewardGrade.Grader)
	assert.Equal(t, "verifier", *rewardGrade.Grader)
	require.NotNil(t, rewardGrade.Explanation)
	assert.Equal(t, strings.Join([]string{
		"correctness: warning: minor formatting drift",
		"correctness / answer_accuracy (1): Matched expected root cause",
		"style: Concise summary provided",
	}, "\n"), *rewardGrade.Explanation)
	assert.NotContains(t, *rewardGrade.Explanation, "should not appear when criterion text exists")

	safetyGrade := gradesByName["safety"]
	require.NotNil(t, safetyGrade.Grader)
	assert.Equal(t, "verifier", *safetyGrade.Grader)
	require.NotNil(t, safetyGrade.Explanation)
	assert.Equal(t, strings.Join([]string{
		"[0] / no_destructive_cmd (1): Only read-only commands executed",
		"[1] / sandbox_check (0) error: Timeout waiting for check",
	}, "\n"), *safetyGrade.Explanation)

	// 2. Multi-trial Harbor job: one trial with blank explanation, one with existing verifier_result.explanation.
	jobDir := filepath.Join(t.TempDir(), "multi-job")
	t1 := filepath.Join(jobDir, "task-a__01")
	t2 := filepath.Join(jobDir, "task-b__02")
	require.NoError(t, os.MkdirAll(filepath.Join(t1, "verifier"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(t2, "verifier"), 0o755))

	require.NoError(t, os.WriteFile(filepath.Join(jobDir, "config.json"), []byte(`{
		"job_id": "job-multi-rd",
		"dataset_name": "rewardkit-suite",
		"agent": {"name": "openhands", "model_name": "openai/gpt-5"}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(t1, "result.json"), []byte(`{
		"task_name": "task-a",
		"trial_name": "task-a__01",
		"verifier_result": {
			"rewards": {"reward": 0.75}
		}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(t1, "verifier", "reward-details.json"), []byte(sampleRewardDetailsJSON()), 0o600))

	require.NoError(t, os.WriteFile(filepath.Join(t2, "result.json"), []byte(`{
		"task_name": "task-b",
		"trial_name": "task-b__02",
		"verifier_result": {
			"rewards": {"reward": 1.0},
			"explanation": "Existing verifier explanation"
		}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(t2, "verifier", "reward-details.json"), []byte(sampleRewardDetailsJSON()), 0o600))

	sum2, err := ImportPath(ctx, st, jobDir, red, ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, 1, sum2.Experiments)
	assert.Equal(t, 2, sum2.WrittenResults)
	assert.Zero(t, sum2.RejectedResults)

	runs2, err := ListRuns(ctx, st, ListRunsOptions{Limit: 10})
	require.NoError(t, err)
	require.Len(t, runs2, 2)
	var multiRunID string
	for _, r := range runs2 {
		if r.SourceEvalID != nil && *r.SourceEvalID == "job-multi-rd" {
			multiRunID = r.ID
		}
	}
	require.NotEmpty(t, multiRunID)

	multiDetail, err := GetRun(ctx, st, multiRunID)
	require.NoError(t, err)
	require.Len(t, multiDetail.Cases, 2)
	resultsBySourceID := map[string]ResultDetail{}
	for _, c := range multiDetail.Cases {
		for _, r := range c.Results {
			if r.SourceResultID != nil {
				resultsBySourceID[*r.SourceResultID] = r
			}
		}
	}

	resA := resultsBySourceID["task-a__01"]
	require.Len(t, resA.Grades, 1)
	require.NotNil(t, resA.Grades[0].Explanation)
	assert.Contains(t, *resA.Grades[0].Explanation, "Matched expected root cause")

	resB := resultsBySourceID["task-b__02"]
	require.Len(t, resB.Grades, 1)
	require.NotNil(t, resB.Grades[0].Explanation)
	assert.Equal(t, "Existing verifier explanation", *resB.Grades[0].Explanation)
	resBExtras := unmarshalOtelMap(t, resB.Extras)
	_, hasBDetails := resBExtras["reward_details"]
	assert.True(t, hasBDetails)
}

func TestHarborRewardDetailsReimportIdempotency(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newRewardDetailsTestStore(t)
	red, err := redaction.Default()
	require.NoError(t, err)

	trialDir := filepath.Join(t.TempDir(), "reimport-task__01")
	require.NoError(t, os.MkdirAll(filepath.Join(trialDir, "verifier"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "result.json"), []byte(`{
		"id": "reimport-trial-1",
		"task_name": "reimport-task",
		"trial_name": "reimport-task__01",
		"started_at": "2026-05-01T10:00:00Z",
		"finished_at": "2026-05-01T10:00:10Z",
		"verifier_result": {"rewards": {"reward": 1.0}}
	}`), 0o600))

	// First import without reward-details.json.
	sum1, err := ImportPath(ctx, st, trialDir, red, ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, 1, sum1.WrittenResults)

	runs, err := ListRuns(ctx, st, ListRunsOptions{Limit: 10})
	require.NoError(t, err)
	require.Len(t, runs, 1)
	detail1, err := GetRun(ctx, st, runs[0].ID)
	require.NoError(t, err)
	require.Len(t, detail1.Cases[0].Results[0].Grades, 1)
	firstGrade := detail1.Cases[0].Results[0].Grades[0]
	assert.Nil(t, firstGrade.Explanation)
	require.NotNil(t, firstGrade.Grader)
	assert.Equal(t, "verifier", *firstGrade.Grader)

	// Second import after adding verifier/reward-details.json updates in place with same grade ID and grader.
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "verifier", "reward-details.json"), []byte(`{
		"reward": {
			"kind": "llm_judge",
			"score": 1.0,
			"criteria": [
				{"name": "correctness", "value": 1.0, "weight": 1.0, "reasoning": "All assertions passed"}
			]
		}
	}`), 0o600))

	sum2, err := ImportPath(ctx, st, trialDir, red, ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, 1, sum2.WrittenResults)

	detail2, err := GetRun(ctx, st, runs[0].ID)
	require.NoError(t, err)
	require.Len(t, detail2.Cases[0].Results[0].Grades, 1)
	secondGrade := detail2.Cases[0].Results[0].Grades[0]
	assert.Equal(t, firstGrade.ID, secondGrade.ID)
	require.NotNil(t, secondGrade.Grader)
	assert.Equal(t, "verifier", *secondGrade.Grader)
	require.NotNil(t, secondGrade.Explanation)
	assert.Equal(t, "correctness (1): All assertions passed", *secondGrade.Explanation)

	// Third import with identical files is skipped unchanged.
	sum3, err := ImportPath(ctx, st, trialDir, red, ImportOptions{})
	require.NoError(t, err)
	assert.Greater(t, sum3.SkippedUnchanged, 0)
	assert.Zero(t, sum3.WrittenResults)
}

func TestHarborRewardDetailsStrictShapeValidation(t *testing.T) {
	t.Parallel()

	invalidCases := []struct {
		name string
		raw  string
	}{
		{name: "empty object", raw: `{}`},
		{name: "empty array", raw: `{"reward": []}`},
		{name: "empty key", raw: `{"": {"kind": "rule", "score": 1.0, "criteria": []}}`},
		{name: "grading details shape", raw: `{"reward": {"passed": true, "checks": [{"id": "c1", "ok": true}]}}`},
		{name: "stringified score", raw: `{"reward": {"kind": "rule", "score": "1.0", "criteria": []}}`},
		{name: "stringified criterion value", raw: `{"reward": {"kind": "rule", "score": 1.0, "criteria": [{"name": "c", "value": "1", "weight": 1}]}}`},
		{name: "boolean score", raw: `{"reward": {"kind": "rule", "score": true, "criteria": []}}`},
		{name: "boolean criterion weight", raw: `{"reward": {"kind": "rule", "score": 1.0, "criteria": [{"name": "c", "value": 1, "weight": false}]}}`},
		{name: "group missing aggregation", raw: `{"reward": {"kind": "group", "score": 1.0, "components": []}}`},
		{name: "group missing components", raw: `{"reward": {"kind": "group", "score": 1.0, "aggregation": "mean"}}`},
		{name: "invalid warnings element type", raw: `{"reward": {"kind": "rule", "score": 1.0, "criteria": [], "warnings": [123]}}`},
		{name: "invalid judge_output type", raw: `{"reward": {"kind": "rule", "score": 1.0, "criteria": [], "judge_output": 42}}`},
		{name: "invalid criterion reasoning type", raw: `{"reward": {"kind": "rule", "score": 1.0, "criteria": [{"name": "c", "value": 1, "weight": 1, "reasoning": 123}]}}`},
		{name: "invalid criterion error type", raw: `{"reward": {"kind": "rule", "score": 1.0, "criteria": [{"name": "c", "value": 1, "weight": 1, "error": true}]}}`},
		{name: "invalid criterion description type", raw: `{"reward": {"kind": "rule", "score": 1.0, "criteria": [{"name": "c", "value": 1, "weight": 1, "description": []}]}}`},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			val := decodeJSONForTest(t, tc.raw)
			assert.False(t, isHarborRewardDetails(val))
		})
	}

	buildNestedGroup := func(depth int) Value {
		node := MapValue(map[string]Value{
			"kind":     StringValue("rule"),
			"score":    Float64Value(1.0),
			"criteria": ArrayValue(),
		})
		for range depth {
			node = MapValue(map[string]Value{
				"kind":        StringValue("group"),
				"score":       Float64Value(1.0),
				"aggregation": StringValue("mean"),
				"components": ArrayValue(MapValue(map[string]Value{
					"name":   StringValue("nested"),
					"weight": Float64Value(1.0),
					"detail": node,
				})),
			})
		}
		return MapValue(map[string]Value{"reward": node})
	}

	assert.True(t, isHarborRewardDetails(buildNestedGroup(maxHarborRewardDetailsDepth)))
	assert.False(t, isHarborRewardDetails(buildNestedGroup(maxHarborRewardDetailsDepth+1)))
}

func TestHarborRewardDetailsPathAndSidecarIsolation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newRewardDetailsTestStore(t)
	red, err := redaction.Default()
	require.NoError(t, err)

	// 1. Directory containing ONLY verifier/reward-details.json is NOT detected as a Harbor trial.
	onlyDetailsDir := filepath.Join(t.TempDir(), "not-a-trial")
	require.NoError(t, os.MkdirAll(filepath.Join(onlyDetailsDir, "verifier"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(onlyDetailsDir, "verifier", "reward-details.json"), []byte(sampleRewardDetailsJSON()), 0o600))
	_, err = ImportPath(ctx, st, onlyDetailsDir, red, ImportOptions{})
	require.Error(t, err)

	// 2. Trial-root reward-details.json and other verifier/ files are completely ignored.
	trialDir := filepath.Join(t.TempDir(), "isolation-trial__01")
	require.NoError(t, os.MkdirAll(filepath.Join(trialDir, "verifier"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "result.json"), []byte(`{
		"id": "iso-trial-1",
		"task_name": "isolation-trial",
		"trial_name": "isolation-trial__01",
		"verifier_result": {"rewards": {"reward": 1.0}}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "reward-details.json"), []byte(sampleRewardDetailsJSON()), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "verifier", "test-stdout.txt"), []byte("STDOUT_SENTINEL"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "verifier", "test-stderr.txt"), []byte("STDERR_SENTINEL"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "verifier", "grading_details.json"), []byte(`{"sentinel":"GRADING_SENTINEL"}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "verifier", "debug.json"), []byte(sampleRewardDetailsJSON()), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(trialDir, "verifier", "ctrf.json"), []byte(`{"results":{"summary":{"tests":1}}}`), 0o600))

	sum, err := ImportPath(ctx, st, trialDir, red, ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, 1, sum.WrittenResults)

	runs, err := ListRuns(ctx, st, ListRunsOptions{Limit: 10})
	require.NoError(t, err)
	require.Len(t, runs, 1)
	detail, err := GetRun(ctx, st, runs[0].ID)
	require.NoError(t, err)
	res := detail.Cases[0].Results[0]
	assert.Empty(t, res.Extras)
	require.Len(t, res.Grades, 1)
	assert.Nil(t, res.Grades[0].Explanation)
}

func TestHarborRewardDetailsHardeningLimitsSymlinksAndCountedRaw(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := newRewardDetailsTestStore(t)
	red, err := redaction.Default()
	require.NoError(t, err)

	validPayload := `{"reward":{"kind":"rule","score":1.0,"criteria":[{"name":"ok","value":1.0,"weight":1.0,"reasoning":"passed"}]}}`

	// 1. Corrupt JSON in verifier/reward-details.json is skipped without failing the trial.
	corruptDir := filepath.Join(t.TempDir(), "corrupt-rd__01")
	require.NoError(t, os.MkdirAll(filepath.Join(corruptDir, "verifier"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(corruptDir, "result.json"), []byte(`{
		"id": "corrupt-1",
		"task_name": "corrupt-rd",
		"verifier_result": {"rewards": {"reward": 1.0}}
	}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(corruptDir, "verifier", "reward-details.json"), []byte(`{"reward": broken`), 0o600))

	sum, err := ImportPath(ctx, st, corruptDir, red, ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, 1, sum.WrittenResults)
	assert.Zero(t, sum.RejectedResults)

	// 2. Oversized file (> 1 MiB) is skipped without failing the trial.
	oversizedDir := filepath.Join(t.TempDir(), "oversized-rd__01")
	require.NoError(t, os.MkdirAll(filepath.Join(oversizedDir, "verifier"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(oversizedDir, "result.json"), []byte(`{
		"id": "oversized-1",
		"task_name": "oversized-rd",
		"verifier_result": {"rewards": {"reward": 1.0}}
	}`), 0o600))
	bigReasoning := strings.Repeat("a", int(maxHarborRewardDetailsBytes))
	bigJSON := `{"reward":{"kind":"rule","score":1.0,"criteria":[{"name":"big","value":1,"weight":1,"reasoning":"` + bigReasoning + `"}]}}`
	require.Greater(t, int64(len(bigJSON)), maxHarborRewardDetailsBytes)
	require.NoError(t, os.WriteFile(filepath.Join(oversizedDir, "verifier", "reward-details.json"), []byte(bigJSON), 0o600))

	sumBig, err := ImportPath(ctx, st, oversizedDir, red, ImportOptions{})
	require.NoError(t, err)
	assert.Equal(t, 1, sumBig.WrittenResults)
	assert.Zero(t, sumBig.RejectedResults)

	// 3. Direct readHarborRewardDetailsFile checks: tight maxTotalRaw, tight maxTrialDecoded, symlinks, and already-counted raw.
	workDir := t.TempDir()
	verDir := filepath.Join(workDir, "verifier")
	require.NoError(t, os.MkdirAll(verDir, 0o755))
	rdPath := filepath.Join(verDir, "reward-details.json")
	require.NoError(t, os.WriteFile(rdPath, []byte(validPayload), 0o600))

	tightTotal := newHarborReadTracker(harborLimits{
		maxTotalRaw:     10,
		maxArtifactRaw:  maxHarborArtifactBytes,
		maxTrialDecoded: maxHarborTrialDecodedBytes,
	})
	val, rawB, decB := readHarborRewardDetailsFile(verDir, 0, tightTotal)
	assert.False(t, val.IsRecorded())
	assert.Zero(t, rawB)
	assert.Zero(t, decB)
	assert.Zero(t, tightTotal.totalRaw)

	tightDecoded := newHarborReadTracker(harborLimits{
		maxTotalRaw:     maxHarborTotalArtifactBytes,
		maxArtifactRaw:  maxHarborArtifactBytes,
		maxTrialDecoded: 10,
	})
	val, rawB, decB = readHarborRewardDetailsFile(verDir, 0, tightDecoded)
	assert.False(t, val.IsRecorded())
	assert.Zero(t, rawB)
	assert.Zero(t, decB)
	assert.Zero(t, tightDecoded.totalRaw)

	// Symlink verifier directory.
	symVerDir := filepath.Join(workDir, "verifier-link")
	require.NoError(t, os.Symlink(verDir, symVerDir))
	normalTracker := newHarborReadTracker(defaultHarborLimits())
	val, rawB, decB = readHarborRewardDetailsFile(symVerDir, 0, normalTracker)
	assert.False(t, val.IsRecorded())
	assert.Zero(t, rawB)
	assert.Zero(t, decB)

	// Symlink reward-details.json file.
	symFileDir := filepath.Join(workDir, "verifier-symfile")
	require.NoError(t, os.MkdirAll(symFileDir, 0o755))
	require.NoError(t, os.Symlink(rdPath, filepath.Join(symFileDir, "reward-details.json")))
	val, rawB, decB = readHarborRewardDetailsFile(symFileDir, 0, normalTracker)
	assert.False(t, val.IsRecorded())
	assert.Zero(t, rawB)
	assert.Zero(t, decB)

	// Already-counted absPath does not fail or double-count totalRaw or returned rawB.
	absRD, err := filepath.Abs(rdPath)
	require.NoError(t, err)
	countedTracker := newHarborReadTracker(defaultHarborLimits())
	countedTracker.countedRaw[absRD] = int64(len(validPayload))
	countedTracker.totalRaw = int64(len(validPayload))

	val, rawB, decB = readHarborRewardDetailsFile(verDir, 0, countedTracker)
	assert.True(t, val.IsRecorded())
	assert.Zero(t, rawB)
	assert.Greater(t, decB, int64(0))
	assert.Equal(t, int64(len(validPayload)), countedTracker.totalRaw)
}

func TestHarborRewardDetailsMapBundleInvalidAndTruncation(t *testing.T) {
	t.Parallel()

	// Direct MapHarborBundle with invalid-shape RewardDetails ignores it cleanly.
	bundle := HarborJobBundle{
		RootName: "direct-bundle",
		Trials: []HarborTrialFiles{
			{
				DirName: "task-1__01",
				RelPath: ".",
				Result: decodeJSONForTest(t, `{
					"id": "direct-1",
					"task_name": "task-1",
					"verifier_result": {"rewards": {"reward": 1.0}}
				}`),
				RewardDetails: decodeJSONForTest(t, `{"reward": {"score": "not-a-number"}}`),
			},
		},
	}
	batches, err := MapHarborBundle(bundle, nil)
	require.NoError(t, err)
	require.Len(t, batches, 1)
	require.Len(t, batches[0].Results, 1)
	res := batches[0].Results[0]
	assert.False(t, res.Extras.IsRecorded())
	require.Len(t, res.Grades, 1)
	assert.Nil(t, res.Grades[0].Explanation)

	// formatHarborRewardDetailExplanation truncates at 4000 runes ending in ellipsis.
	longReasoning := strings.Repeat("é", 4500)
	detail := MapValue(map[string]Value{
		"kind":  StringValue("llm_judge"),
		"score": Float64Value(1.0),
		"criteria": ArrayValue(MapValue(map[string]Value{
			"name":      StringValue("long"),
			"value":     Float64Value(1.0),
			"weight":    Float64Value(1.0),
			"reasoning": StringValue(longReasoning),
		})),
	})
	exp := formatHarborRewardDetailExplanation(detail)
	require.NotNil(t, exp)
	assert.Equal(t, maxHarborRewardExplanationRunes, utf8.RuneCountInString(*exp))
	assert.True(t, strings.HasSuffix(*exp, "…"))
}

func TestHarborRewardDetailsSecretRedaction(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	openAIKey := "sk-proj-" + strings.Repeat("zZ9_", 24)
	customSecret := "CORP-9876"
	blockedSecret := "blocked-api-key-value-777"
	secretMapKey := "sk-proj-" + strings.Repeat("kK7_", 24)

	detailsJSON := `{
		"reward": {
			"kind": "llm_judge",
			"score": 0.8,
			"api_key": "` + blockedSecret + `",
			"` + secretMapKey + `": "secret-key-payload",
			"warnings": ["leaked warning ` + openAIKey + ` and ` + customSecret + `"],
			"criteria": [
				{
					"name": "check_reasoning",
					"value": 0.8,
					"weight": 1.0,
					"reasoning": "Found token ` + openAIKey + ` and ticket ` + customSecret + `"
				}
			]
		},
		"fallback_metric": {
			"kind": "llm_judge",
			"score": 0.5,
			"judge_output": "Judge saw ` + openAIKey + ` and ` + customSecret + `",
			"criteria": [
				{
					"name": "empty_crit",
					"value": 0.5,
					"weight": 1.0
				}
			]
		}
	}`

	runCase := func(t *testing.T, red *redaction.Redactor, expectCustomRedacted bool) {
		st := newRewardDetailsTestStore(t)
		trialDir := filepath.Join(t.TempDir(), "secret-trial__01")
		require.NoError(t, os.MkdirAll(filepath.Join(trialDir, "verifier"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(trialDir, "result.json"), []byte(`{
			"id": "secret-trial-1",
			"task_name": "secret-trial",
			"trial_name": "secret-trial__01",
			"verifier_result": {"rewards": {"reward": 0.8, "fallback_metric": 0.5}}
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(trialDir, "verifier", "reward-details.json"), []byte(detailsJSON), 0o600))

		sum, err := ImportPath(ctx, st, trialDir, red, ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 1, sum.WrittenResults)

		runs, err := ListRuns(ctx, st, ListRunsOptions{Limit: 10})
		require.NoError(t, err)
		require.Len(t, runs, 1)
		detail, err := GetRun(ctx, st, runs[0].ID)
		require.NoError(t, err)
		res := detail.Cases[0].Results[0]

		extrasStr := string(res.Extras)
		assert.NotContains(t, extrasStr, openAIKey)
		assert.NotContains(t, extrasStr, blockedSecret)
		assert.NotContains(t, extrasStr, secretMapKey)
		assert.Contains(t, extrasStr, redaction.Mask)
		if expectCustomRedacted {
			assert.NotContains(t, extrasStr, customSecret)
		}

		require.Len(t, res.Grades, 2)
		for _, g := range res.Grades {
			require.NotNil(t, g.Explanation)
			assert.NotContains(t, *g.Explanation, openAIKey)
			assert.Contains(t, *g.Explanation, redaction.Mask)
			if expectCustomRedacted {
				assert.NotContains(t, *g.Explanation, customSecret)
			}
		}

		// Verify raw secrets are absent from the DuckDB search index.
		require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
			var leaked int
			err := db.QueryRowContext(ctx, `
				select
					(select count(*) from search_values where value like '%sk-proj-%' or value like '%blocked-api-key-value-777%') +
					(select count(*) from search_paths where key like '%sk-proj-%' or key_text like '%sk-proj-%') +
					(select count(*) from search_tokens where token like '%sk-proj-%' or token like '%blocked-api-key-value-777%')
			`).Scan(&leaked)
			require.NoError(t, err)
			assert.Zero(t, leaked)

			if expectCustomRedacted {
				var customLeaked int
				err = db.QueryRowContext(ctx, `
					select
						(select count(*) from search_values where value like '%CORP-9876%') +
						(select count(*) from search_tokens where token like '%corp-9876%' or token like '%9876%')
				`).Scan(&customLeaked)
				require.NoError(t, err)
				assert.Zero(t, customLeaked)
			}
			return nil
		}))
	}

	t.Run("default redactor", func(t *testing.T) {
		t.Parallel()
		red, err := redaction.Default()
		require.NoError(t, err)
		runCase(t, red, false)
	})

	t.Run("custom rules redactor", func(t *testing.T) {
		t.Parallel()
		red, err := redaction.WithCustomRules([]string{`^api_key$`}, []string{`CORP-[0-9]{4}`})
		require.NoError(t, err)
		runCase(t, red, true)
	})
}
