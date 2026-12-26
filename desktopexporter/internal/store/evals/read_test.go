package evals_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestListRunsGetRunAndDeleteRunAcrossAdapters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	// 1. Harbor multi-case run with repeated Test case (x3), model/tool/observation steps, and a tool error.
	harborBatch := evals.ExperimentBatch{
		Evaluation:        "orca-bench-rca",
		Name:              "gpt-5 + desktop-viewer",
		Source:            "harbor",
		SourceEvalID:      ptr("harbor-job-1"),
		Model:             ptr("gpt-5"),
		Agent:             ptr("codex-cli"),
		ObservedTimestamp: 1_700_000_003_000_000_000,
		StartTime:         ptr(uint64(1_700_000_001_000_000_000)),
		EndTime:           ptr(uint64(1_700_000_003_000_000_000)),
		Duration:          ptr(uint64(198_000_000_000)),
		CostCurrency:      ptr("USD"),
		Metadata:          evals.MapValue(map[string]evals.Value{"cluster": evals.StringValue("us-west")}),
		Results: []evals.ResultInput{
			// Case 0: checkout-500 (3 repeats: pass, fractional passed=null, pass) -> 2/3 pass, mixed
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("checkout-500"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("checkout-500-spike"),
					Input:        evals.StringValue("Investigate checkout 500s"),
					Target:       evals.StringValue("checkout-api connection pool exhaustion"),
					Metadata:     evals.MapValue(map[string]evals.Value{"service": evals.StringValue("checkout-api"), "severity": evals.StringValue("sev-1")}),
				},
				RepeatIndex:  ptr(uint64(0)),
				Ordinal:      ptr(uint64(0)),
				Status:       ptr("passed"),
				Output:       evals.StringValue("Pool exhausted due to leaked connections."),
				Duration:     ptr(uint64(48_000_000_000)),
				InputTokens:  ptr(uint64(15_000)),
				OutputTokens: ptr(uint64(5_000)),
				Cost:         ptr(0.10),
				CostCurrency: ptr("USD"),
				Grades: []evals.GradeInput{
					{Name: ptr("reward"), Score: ptr(1.0), Passed: ptr(true), Explanation: ptr("Matched root cause and remediation.")},
					{Name: ptr("evidence"), Score: ptr(1.0), Passed: ptr(true)},
				},
				Steps: []evals.StepInput{
					{
						SourceStepID: ptr("m0"),
						Ordinal:      ptr(uint64(0)),
						Kind:         ptr("model"),
						Name:         ptr("gpt-5"),
						Input:        evals.StringValue("Inspect traces for checkout-api"),
						Output:       evals.StringValue("Calling search_traces"),
						Duration:     ptr(uint64(14_000_000_000)),
						InputTokens:  ptr(uint64(5_000)),
						OutputTokens: ptr(uint64(1_800)),
						TotalTokens:  ptr(uint64(6_800)),
						Cost:         ptr(0.04),
						CostCurrency: ptr("USD"),
					},
					{
						TurnStepID: ptr("m0"),
						Ordinal:    ptr(uint64(1)),
						Kind:       ptr("tool"),
						Name:       ptr("search_traces"),
						Status:     ptr("ok"),
						Input:      evals.MapValue(map[string]evals.Value{"service": evals.StringValue("checkout-api")}),
						Output:     evals.StringValue("found 3 error traces"),
					},
					{Ordinal: ptr(uint64(2)), Kind: ptr("observation"), Name: ptr("env_obs"), Status: ptr("ok")},
				},
			},
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("checkout-500"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("checkout-500-spike"),
					Input:        evals.StringValue("Investigate checkout 500s"),
					Target:       evals.StringValue("checkout-api connection pool exhaustion"),
				},
				RepeatIndex: ptr(uint64(1)),
				Ordinal:     ptr(uint64(1)),
				Status:      ptr("completed"),
				Duration:    ptr(uint64(60_000_000_000)),
				TotalTokens: ptr(uint64(24_000)),
				Cost:        ptr(0.12),
				Grades: []evals.GradeInput{
					{Name: ptr("reward"), Score: ptr(0.5), Passed: nil},
					{Name: ptr("evidence"), Score: ptr(0.5), Passed: nil},
				},
			},
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("checkout-500"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("checkout-500-spike"),
					Input:        evals.StringValue("Investigate checkout 500s"),
					Target:       evals.StringValue("checkout-api connection pool exhaustion"),
				},
				RepeatIndex: ptr(uint64(2)),
				Ordinal:     ptr(uint64(2)),
				Status:      ptr("passed"),
				Duration:    ptr(uint64(42_000_000_000)),
				TotalTokens: ptr(uint64(18_000)),
				Cost:        ptr(0.09),
				Grades: []evals.GradeInput{
					{Name: ptr("reward"), Score: ptr(1.0), Passed: ptr(true)},
					{Name: ptr("evidence"), Score: ptr(1.0), Passed: ptr(true)},
				},
			},
			// Case 1: dns-timeout (3 repeats: all failed, one with tool error + result error)
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("dns-timeout"),
					Ordinal:      ptr(uint64(1)),
					Name:         ptr("coredns-upstream-drop"),
					Input:        evals.StringValue("Diagnose CoreDNS timeout"),
					Metadata:     evals.MapValue(map[string]evals.Value{"service": evals.StringValue("coredns"), "severity": evals.StringValue("sev-1")}),
				},
				RepeatIndex:  ptr(uint64(0)),
				Ordinal:      ptr(uint64(3)),
				Status:       ptr("error"),
				ErrorMessage: ptr("sandbox command timed out"),
				Duration:     ptr(uint64(59_000_000_000)),
				TotalTokens:  ptr(uint64(11_000)),
				Cost:         ptr(0.05),
				Grades: []evals.GradeInput{
					{Name: ptr("reward"), Score: ptr(0.0), Passed: ptr(false)},
				},
				Steps: []evals.StepInput{
					{Ordinal: ptr(uint64(0)), Kind: ptr("tool"), Name: ptr("kubectl_logs"), Status: ptr("error"), ErrorMessage: ptr("exit 1")},
				},
			},
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("dns-timeout"),
					Ordinal:      ptr(uint64(1)),
					Name:         ptr("coredns-upstream-drop"),
					Input:        evals.StringValue("Diagnose CoreDNS timeout"),
				},
				RepeatIndex: ptr(uint64(1)),
				Ordinal:     ptr(uint64(4)),
				Status:      ptr("failed"),
				Grades: []evals.GradeInput{
					{Name: ptr("reward"), Score: ptr(0.0), Passed: ptr(false)},
				},
			},
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("dns-timeout"),
					Ordinal:      ptr(uint64(1)),
					Name:         ptr("coredns-upstream-drop"),
					Input:        evals.StringValue("Diagnose CoreDNS timeout"),
				},
				RepeatIndex: ptr(uint64(2)),
				Ordinal:     ptr(uint64(5)),
				Status:      ptr("failed"),
				Grades: []evals.GradeInput{
					{Name: ptr("reward"), Score: ptr(0.0), Passed: ptr(false)},
				},
			},
			// Case 2: redis-eviction (3 repeats: all passed)
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("redis-eviction"),
					Ordinal:      ptr(uint64(2)),
					Name:         ptr("redis-ttl-eviction"),
					Input:        evals.StringValue("Check cart cache eviction"),
					Metadata:     evals.MapValue(map[string]evals.Value{"service": evals.StringValue("cart-cache"), "severity": evals.StringValue("sev-2")}),
				},
				RepeatIndex: ptr(uint64(0)),
				Ordinal:     ptr(uint64(6)),
				Status:      ptr("passed"),
				Grades:      []evals.GradeInput{{Name: ptr("reward"), Score: ptr(1.0), Passed: ptr(true)}},
			},
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("redis-eviction"),
					Ordinal:      ptr(uint64(2)),
					Name:         ptr("redis-ttl-eviction"),
					Input:        evals.StringValue("Check cart cache eviction"),
				},
				RepeatIndex: ptr(uint64(1)),
				Ordinal:     ptr(uint64(7)),
				Status:      ptr("passed"),
				Grades:      []evals.GradeInput{{Name: ptr("reward"), Score: ptr(1.0), Passed: ptr(true)}},
			},
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("redis-eviction"),
					Ordinal:      ptr(uint64(2)),
					Name:         ptr("redis-ttl-eviction"),
					Input:        evals.StringValue("Check cart cache eviction"),
				},
				RepeatIndex: ptr(uint64(2)),
				Ordinal:     ptr(uint64(8)),
				Status:      ptr("passed"),
				Grades:      []evals.GradeInput{{Name: ptr("reward"), Score: ptr(1.0), Passed: ptr(true)}},
			},
		},
	}
	harborOut, err := evals.IngestExperiment(ctx, st, harborBatch, red)
	require.NoError(t, err)

	// 2. Promptfoo all-pass single-execution run with promptVariant.
	promptfooBatch := evals.ExperimentBatch{
		Evaluation:        "checkout-triage",
		Name:              "gemini-4-flash concise",
		Source:            "promptfoo",
		SourceEvalID:      ptr("pf-run-20"),
		Model:             ptr("gemini-4-flash"),
		PromptVariant:     ptr("v2-prompt"),
		ObservedTimestamp: 1_700_000_010_000_000_000,
		StartTime:         ptr(uint64(1_700_000_009_000_000_000)),
		Results: []evals.ResultInput{
			{
				Case:     evals.CaseInput{SourceCaseID: ptr("pf-1"), Ordinal: ptr(uint64(0)), Name: ptr("Triage ticket 1"), Input: evals.StringValue("refund request")},
				Duration: ptr(uint64(9_000_000_000)),
				Grades:   []evals.GradeInput{{Name: ptr("rubric"), Score: ptr(1.0), Passed: ptr(true)}},
			},
			{
				Case:     evals.CaseInput{SourceCaseID: ptr("pf-2"), Ordinal: ptr(uint64(1)), Name: ptr("Triage ticket 2"), Input: evals.StringValue("shipping delay")},
				Duration: ptr(uint64(9_400_000_000)),
				Grades:   []evals.GradeInput{{Name: ptr("rubric"), Score: ptr(1.0), Passed: ptr(true)}},
			},
		},
	}
	pfOut, err := evals.IngestExperiment(ctx, st, promptfooBatch, red)
	require.NoError(t, err)

	// 3. Inspect AI run with fractional passed = null scores (no pass/fail rule).
	inspectBatch := evals.ExperimentBatch{
		Evaluation:        "cybench-eval",
		Name:              "o3-mini inspect",
		Source:            "inspect_ai",
		SourceEvalID:      ptr("ins-frac-1"),
		Model:             ptr("openai/o3-mini"),
		Metadata:          evals.MapValue(map[string]evals.Value{"reasoning_effort": evals.StringValue("medium")}),
		ObservedTimestamp: 1_700_000_005_000_000_000,
		Results: []evals.ResultInput{
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("cy-1"), Ordinal: ptr(uint64(0)), Input: evals.StringValue("ctf challenge 1")},
				Output: evals.StringValue("uniqueinspectneedle"),
				Grades: []evals.GradeInput{{Name: ptr("acc"), Score: ptr(0.50), Passed: nil}},
			},
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("cy-2"), Ordinal: ptr(uint64(1)), Input: evals.StringValue("ctf challenge 2")},
				Output: evals.StringValue("flag{ok}"),
				Grades: []evals.GradeInput{{Name: ptr("acc"), Score: ptr(0.98), Passed: nil}},
			},
		},
	}
	insOut, err := evals.IngestExperiment(ctx, st, inspectBatch, red)
	require.NoError(t, err)

	// 4. Summary-only Parquet leaderboard run (0 cases, 0 results, summary_grades only).
	parquetSummaryBatch := evals.ExperimentBatch{
		Evaluation:        "cybench-summary",
		Name:              "o3-mini leaderboard",
		Source:            "parquet",
		SourceEvalID:      ptr("pq-leader-1"),
		Model:             ptr("o3-mini"),
		ObservedTimestamp: 1_700_000_000_500_000_000,
		SummaryGrades: []evals.GradeInput{
			{Name: ptr("acc"), Score: ptr(0.74), Passed: nil},
		},
	}
	pqOut, err := evals.IngestExperiment(ctx, st, parquetSummaryBatch, red)
	require.NoError(t, err)

	// Verify ListRuns default newest-first order and computed rollups.
	allRuns, err := evals.ListRuns(ctx, st, evals.ListRunsOptions{})
	require.NoError(t, err)
	require.Len(t, allRuns, 4)
	assert.Equal(t, ingest.FormatUUID(pfOut.ExperimentID), allRuns[0].ID)
	assert.Equal(t, ingest.FormatUUID(insOut.ExperimentID), allRuns[1].ID)
	assert.Equal(t, ingest.FormatUUID(harborOut.ExperimentID), allRuns[2].ID)
	assert.Equal(t, ingest.FormatUUID(pqOut.ExperimentID), allRuns[3].ID)

	// Disjoint run has no comparable runs.
	pfDetail, err := evals.GetRun(ctx, st, allRuns[0].ID)
	require.NoError(t, err)
	assert.NotNil(t, pfDetail.ComparableRunIDs)
	assert.Empty(t, pfDetail.ComparableRunIDs)

	// Check Promptfoo summary.
	pfSummary := allRuns[0]
	assert.Equal(t, "checkout-triage", pfSummary.Dataset)
	assert.Equal(t, 2, pfSummary.CaseCount)
	assert.Nil(t, pfSummary.RepeatCount)
	assert.Equal(t, 2, pfSummary.PassedCount)
	assert.Equal(t, 0, pfSummary.FailedCount)
	assert.True(t, pfSummary.HasPassRule)
	assert.False(t, pfSummary.HasError)
	require.NotNil(t, pfSummary.Duration)
	assert.Equal(t, "18400000000", *pfSummary.Duration)

	// Check Inspect fractional unscored summary (Passed == nil -> HasPassRule == false, mean 0.74).
	insSummary := allRuns[1]
	require.NotNil(t, insSummary.ReasoningEffort)
	assert.Equal(t, "medium", *insSummary.ReasoningEffort)
	assert.False(t, insSummary.HasPassRule)
	assert.Zero(t, insSummary.PassedCount)
	assert.Zero(t, insSummary.FailedCount)
	require.NotNil(t, insSummary.PrimaryMetric)
	assert.Equal(t, "acc", insSummary.PrimaryMetric.Name)
	require.NotNil(t, insSummary.PrimaryMetric.MeanScore)
	assert.InDelta(t, 0.74, *insSummary.PrimaryMetric.MeanScore, 1e-6)

	// Check Harbor x3 repeated summary (1 all-pass case, 1 mixed case, 1 all-fail case -> 1/3 pass, 1 fail, x3).
	harborSummary := allRuns[2]
	assert.Equal(t, 3, harborSummary.CaseCount)
	assert.Equal(t, 9, harborSummary.ResultCount)
	require.NotNil(t, harborSummary.RepeatCount)
	assert.Equal(t, 3, *harborSummary.RepeatCount)
	assert.Equal(t, 1, harborSummary.PassedCount)
	assert.Equal(t, 1, harborSummary.FailedCount)
	assert.True(t, harborSummary.HasPassRule)
	assert.True(t, harborSummary.HasError)
	assert.Equal(t, 2, harborSummary.ToolCallCount)
	assert.True(t, harborSummary.HasToolError)
	require.NotNil(t, harborSummary.PrimaryMetric)
	assert.Equal(t, "reward", harborSummary.PrimaryMetric.Name)
	require.NotNil(t, harborSummary.PrimaryMetric.MeanScore)
	// Case means: (1+0.5+1)/3 = 0.833333, 0, 1 -> mean = 1.833333/3 = 0.611111
	assert.InDelta(t, 1.833333333/3.0, *harborSummary.PrimaryMetric.MeanScore, 1e-5)

	// Check Parquet summary-only run.
	pqSummary := allRuns[3]
	assert.Zero(t, pqSummary.CaseCount)
	assert.Zero(t, pqSummary.ResultCount)
	assert.Nil(t, pqSummary.StartTime)
	assert.Nil(t, pqSummary.Duration)
	assert.False(t, pqSummary.HasPassRule)
	require.Len(t, pqSummary.SummaryGrades, 1)
	require.NotNil(t, pqSummary.PrimaryMetric)
	assert.Equal(t, "acc", pqSummary.PrimaryMetric.Name)
	require.NotNil(t, pqSummary.PrimaryMetric.MeanScore)
	assert.InDelta(t, 0.74, *pqSummary.PrimaryMetric.MeanScore, 1e-6)

	// Zero-case summary run returns an empty slice for ComparableRunIDs.
	pqDetail, err := evals.GetRun(ctx, st, pqSummary.ID)
	require.NoError(t, err)
	assert.NotNil(t, pqDetail.ComparableRunIDs)
	assert.Empty(t, pqDetail.ComparableRunIDs)

	// Verify Dataset filtering + structured/text search.
	filteredDS, err := evals.ListRuns(ctx, st, evals.ListRunsOptions{
		Datasets: []string{"orca-bench-rca", "cybench-summary"},
	})
	require.NoError(t, err)
	require.Len(t, filteredDS, 2)

	searchedText, err := evals.SearchRuns(ctx, st, evals.ListRunsOptions{
		Search: "uniqueinspectneedle",
	})
	require.NoError(t, err)
	require.Len(t, searchedText, 1)
	assert.Equal(t, insSummary.ID, searchedText[0].ID)

	searchedQuery, err := evals.SearchRuns(ctx, st, evals.ListRunsOptions{
		Query: &search.QueryNode{
			Type: "condition",
			Query: &search.Query{
				Field:         &search.FieldDefinition{SearchScope: "field", Name: "step.name"},
				FieldOperator: "=",
				Value:         "kubectl_logs",
			},
		},
	})
	require.NoError(t, err)
	require.Len(t, searchedQuery, 1)
	assert.Equal(t, harborSummary.ID, searchedQuery[0].ID)

	// Ingest a second run on the same orca-bench-rca dataset sharing checkout-500.
	harborCompareOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "orca-bench-rca",
		Name:              "claude-sonnet-4.5",
		Source:            "harbor",
		SourceEvalID:      ptr("harbor-job-2"),
		Model:             ptr("claude-sonnet-4.5"),
		Agent:             ptr("claude-code"),
		ObservedTimestamp: 1_700_000_004_000_000_000,
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("checkout-500"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("checkout-500-spike"),
					Input:        evals.StringValue("Investigate checkout 500s"),
					Target:       evals.StringValue("checkout-api connection pool exhaustion"),
				},
				Status: ptr("passed"),
				Grades: []evals.GradeInput{{Name: ptr("reward"), Score: ptr(1.0), Passed: ptr(true)}},
			},
		},
	}, red)
	require.NoError(t, err)
	harborCompareID := ingest.FormatUUID(harborCompareOut.ExperimentID)

	// Verify GetRun returns ordered Test cases, repeats, grades, steps, and tool flags.
	detail, err := evals.GetRun(ctx, st, harborSummary.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{harborCompareID}, detail.ComparableRunIDs)
	assert.Equal(t, "orca-bench-rca", detail.Dataset)
	require.NotNil(t, detail.Model)
	assert.Equal(t, "gpt-5", *detail.Model)
	require.NotNil(t, detail.Agent)
	assert.Equal(t, "codex-cli", *detail.Agent)
	assert.Equal(t, []string{"reward", "evidence"}, detail.Graders)
	require.Len(t, detail.Cases, 3)
	assert.Equal(t, "checkout-500-spike", *detail.Cases[0].Name)
	require.NotNil(t, detail.Cases[0].SourceCaseID)
	assert.Equal(t, "checkout-500", *detail.Cases[0].SourceCaseID)
	assert.JSONEq(t, `{"kind":"string","value":"Investigate checkout 500s"}`, string(detail.Cases[0].Input))
	assert.JSONEq(t, `{"kind":"string","value":"checkout-api connection pool exhaustion"}`, string(detail.Cases[0].Target))
	assert.Equal(t, 1, detail.Cases[0].ToolCallCount)
	assert.False(t, detail.Cases[0].HasToolError)
	require.Len(t, detail.Cases[0].Results, 3)
	res0 := detail.Cases[0].Results[0]
	assert.JSONEq(t, `{"kind":"string","value":"Pool exhausted due to leaked connections."}`, string(res0.Output))
	assert.Equal(t, "15000", *res0.InputTokens)
	assert.Equal(t, "5000", *res0.OutputTokens)
	assert.Equal(t, "20000", *res0.TotalTokens)
	require.NotNil(t, res0.Cost)
	assert.InDelta(t, 0.10, *res0.Cost, 1e-9)
	require.NotNil(t, res0.CostCurrency)
	assert.Equal(t, "USD", *res0.CostCurrency)
	require.Len(t, res0.Grades, 2)
	require.NotNil(t, res0.Grades[0].Explanation)
	assert.Equal(t, "Matched root cause and remediation.", *res0.Grades[0].Explanation)
	require.Len(t, res0.Steps, 3)
	assert.Equal(t, "model", *res0.Steps[0].Kind)
	assert.Equal(t, "gpt-5", *res0.Steps[0].Name)
	assert.JSONEq(t, `{"kind":"string","value":"Inspect traces for checkout-api"}`, string(res0.Steps[0].Input))
	assert.JSONEq(t, `{"kind":"string","value":"Calling search_traces"}`, string(res0.Steps[0].Output))
	assert.Equal(t, "5000", *res0.Steps[0].InputTokens)
	assert.Equal(t, "1800", *res0.Steps[0].OutputTokens)
	assert.Equal(t, "6800", *res0.Steps[0].TotalTokens)
	assert.Equal(t, "tool", *res0.Steps[1].Kind)
	assert.Nil(t, res0.Steps[1].ParentStepID)
	require.NotNil(t, res0.Steps[1].TurnStepID)
	assert.Equal(t, res0.Steps[0].ID, *res0.Steps[1].TurnStepID)
	assert.JSONEq(t, `{"kind":"map","value":[{"key":"service","value":{"kind":"string","value":"checkout-api"}}]}`, string(res0.Steps[1].Input))
	assert.JSONEq(t, `{"kind":"string","value":"found 3 error traces"}`, string(res0.Steps[1].Output))
	assert.Equal(t, "observation", *res0.Steps[2].Kind)

	assert.Equal(t, "coredns-upstream-drop", *detail.Cases[1].Name)
	assert.True(t, detail.Cases[1].HasError)
	assert.Equal(t, 1, detail.Cases[1].ToolCallCount)
	assert.True(t, detail.Cases[1].HasToolError)
	require.NotNil(t, detail.Cases[1].Results[0].Steps[0].ErrorMessage)
	assert.Equal(t, "exit 1", *detail.Cases[1].Results[0].Steps[0].ErrorMessage)

	// Verify DeleteRun cleans up eval_records and search catalogue entries.
	deleted, err := evals.DeleteRun(ctx, st, insSummary.ID)
	require.NoError(t, err)
	assert.True(t, deleted)

	deletedAgain, err := evals.DeleteRun(ctx, st, insSummary.ID)
	require.NoError(t, err)
	assert.False(t, deletedAgain)

	_, err = evals.GetRun(ctx, st, insSummary.ID)
	require.ErrorIs(t, err, evals.ErrRunNotFound)

	_, err = evals.GetRun(ctx, st, "not-a-uuid")
	require.ErrorIs(t, err, evals.ErrInvalidRunID)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var leaked int
		require.NoError(t, db.QueryRowContext(ctx, `select count(*) from search_tokens where token = 'uniqueinspectneedle'`).Scan(&leaked))
		assert.Zero(t, leaked, "DeleteRun must garbage-collect orphaned search_tokens")
		return nil
	}))
}

func TestComparableRunsMatchBySourceCaseIDAcrossDistinctInputsAndSameEvaluation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	ingestRun := func(evalID, dataset, prompt string) string {
		out, inErr := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
			Evaluation:        dataset,
			Name:              evalID,
			Source:            "harbor",
			SourceEvalID:      ptr(evalID),
			ObservedTimestamp: 1_700_000_000_000_000_000,
			Results: []evals.ResultInput{
				{
					Case: evals.CaseInput{
						SourceCaseID: ptr("orca-bench/003c01ccc301d321"),
						Name:         ptr("003c01ccc301d321"),
						Input:        evals.StringValue(prompt),
					},
					Status: ptr("passed"),
				},
			},
		}, red)
		require.NoError(t, inErr)
		return ingest.FormatUUID(out.ExperimentID)
	}

	baseID := ingestRun("2026-05-05__04-10-26", "orca-bench/orca-bench", "agent@54bffaf294cc:/app$")
	sameEvalDiffPromptID := ingestRun("2026-05-05__05-47-59", "orca-bench/orca-bench", "agent@2bbd39251bb5:/app$")
	otherEvalID := ingestRun("other-eval-1", "other-bench", "agent@999999999999:/app$")

	detail, err := evals.GetRun(ctx, st, baseID)
	require.NoError(t, err)
	assert.Equal(t, []string{sameEvalDiffPromptID}, detail.ComparableRunIDs)
	assert.NotContains(t, detail.ComparableRunIDs, otherEvalID)
}

func TestTokenSumOverflowAboveMaxUint64AcrossViewsAndReads(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	maxU64 := uint64(math.MaxUint64)
	wantSum := "18446744073709551657" // math.MaxUint64 + 42

	// 1. Run with explicit experiment-level inputTokens + outputTokens summing > MaxUint64 (and totalTokens == nil).
	expOverflowOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "overflow-suite",
		Name:              "exp-level-overflow",
		Source:            "promptfoo",
		SourceEvalID:      ptr("ov-exp"),
		ObservedTimestamp: 1_700_000_002_000_000_000,
		InputTokens:       ptr(maxU64),
		OutputTokens:      ptr(uint64(42)),
	}, red)
	require.NoError(t, err)
	expOverflowID := ingest.FormatUUID(expOverflowOut.ExperimentID)

	// 2. Run with result-level and step-level inputTokens + outputTokens summing > MaxUint64 (and totalTokens == nil).
	rowOverflowOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "overflow-suite",
		Name:              "row-level-overflow",
		Source:            "inspect_ai",
		SourceEvalID:      ptr("ov-row"),
		ObservedTimestamp: 1_700_000_001_000_000_000,
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("ov-case-1"),
					Ordinal:      ptr(uint64(0)),
					Input:        evals.StringValue("overflow case"),
				},
				SourceResultID: ptr("ov-res-1"),
				Ordinal:        ptr(uint64(0)),
				Status:         ptr("passed"),
				InputTokens:    ptr(maxU64),
				OutputTokens:   ptr(uint64(42)),
				Steps: []evals.StepInput{
					{
						SourceStepID: ptr("ov-step-1"),
						Ordinal:      ptr(uint64(0)),
						Kind:         ptr("model"),
						Name:         ptr("big-model"),
						InputTokens:  ptr(maxU64),
						OutputTokens: ptr(uint64(42)),
					},
				},
			},
		},
	}, red)
	require.NoError(t, err)
	rowOverflowID := ingest.FormatUUID(rowOverflowOut.ExperimentID)

	// read.go: ListRuns + GetRun.
	runs, err := evals.ListRuns(ctx, st, evals.ListRunsOptions{})
	require.NoError(t, err)
	require.Len(t, runs, 2)
	require.NotNil(t, runs[0].TotalTokens)
	assert.Equal(t, wantSum, *runs[0].TotalTokens)
	require.NotNil(t, runs[1].TotalTokens)
	assert.Equal(t, wantSum, *runs[1].TotalTokens)

	rowDetail, err := evals.GetRun(ctx, st, rowOverflowID)
	require.NoError(t, err)
	require.NotNil(t, rowDetail.TotalTokens)
	assert.Equal(t, wantSum, *rowDetail.TotalTokens)
	require.Len(t, rowDetail.Cases, 1)
	require.Len(t, rowDetail.Cases[0].Results, 1)
	require.NotNil(t, rowDetail.Cases[0].Results[0].TotalTokens)
	assert.Equal(t, wantSum, *rowDetail.Cases[0].Results[0].TotalTokens)
	require.Len(t, rowDetail.Cases[0].Results[0].Steps, 1)
	require.NotNil(t, rowDetail.Cases[0].Results[0].Steps[0].TotalTokens)
	assert.Equal(t, wantSum, *rowDetail.Cases[0].Results[0].Steps[0].TotalTokens)

	caseID := rowDetail.Cases[0].ID
	stepID := rowDetail.Cases[0].Results[0].Steps[0].ID

	// views.go: SearchRunSummariesJSON/Arrow, GetRunViewJSON/Arrow, GetCaseJSON/Arrow, GetStepJSON/Arrow.
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		sumJSON, sErr := evals.SearchRunSummariesJSON(ctx, db, evals.SearchRunSummariesOptions{})
		require.NoError(t, sErr)
		var sumItems []struct {
			ID          string  `json:"id"`
			TotalTokens *string `json:"totalTokens"`
		}
		require.NoError(t, json.Unmarshal(sumJSON, &sumItems))
		require.Len(t, sumItems, 2)
		for _, item := range sumItems {
			require.NotNil(t, item.TotalTokens)
			assert.Equal(t, wantSum, *item.TotalTokens)
		}

		sumArrow, saErr := evals.SearchRunSummariesArrow(ctx, db, evals.SearchRunSummariesOptions{})
		require.NoError(t, saErr)
		defer sumArrow.Close()
		var buf bytes.Buffer
		require.NoError(t, sumArrow.Write(ctx, &buf))
		rdr, rErr := ipc.NewReader(bytes.NewReader(buf.Bytes()))
		require.NoError(t, rErr)
		rdr.Release()

		for _, rid := range []string{expOverflowID, rowOverflowID} {
			rvJSON, rvErr := evals.GetRunViewJSON(ctx, db, rid, nil)
			require.NoError(t, rvErr)
			var rv struct {
				Run struct {
					TotalTokens *string `json:"totalTokens"`
				} `json:"run"`
				Results []struct {
					TotalTokens *string `json:"totalTokens"`
				} `json:"results"`
			}
			require.NoError(t, json.Unmarshal(rvJSON, &rv))
			require.NotNil(t, rv.Run.TotalTokens)
			assert.Equal(t, wantSum, *rv.Run.TotalTokens)
			if rid == rowOverflowID {
				require.Len(t, rv.Results, 1)
				require.NotNil(t, rv.Results[0].TotalTokens)
				assert.Equal(t, wantSum, *rv.Results[0].TotalTokens)
			}

			rvArrow, rvaErr := evals.GetRunViewArrow(ctx, db, rid, nil)
			require.NoError(t, rvaErr)
			rvArrow.Close()
		}

		cJSON, cErr := evals.GetCaseJSON(ctx, db, []string{rowOverflowID}, caseID)
		require.NoError(t, cErr)
		var cv struct {
			Results []struct {
				TotalTokens *string `json:"totalTokens"`
			} `json:"results"`
			Steps []struct {
				TotalTokens *string `json:"totalTokens"`
			} `json:"steps"`
		}
		require.NoError(t, json.Unmarshal(cJSON, &cv))
		require.Len(t, cv.Results, 1)
		require.NotNil(t, cv.Results[0].TotalTokens)
		assert.Equal(t, wantSum, *cv.Results[0].TotalTokens)
		require.Len(t, cv.Steps, 1)
		require.NotNil(t, cv.Steps[0].TotalTokens)
		assert.Equal(t, wantSum, *cv.Steps[0].TotalTokens)

		cArrow, caErr := evals.GetCaseArrow(ctx, db, []string{rowOverflowID}, caseID)
		require.NoError(t, caErr)
		cArrow.Close()

		stJSON, stErr := evals.GetStepJSON(ctx, db, rowOverflowID, stepID)
		require.NoError(t, stErr)
		var stv struct {
			TotalTokens *string `json:"totalTokens"`
		}
		require.NoError(t, json.Unmarshal(stJSON, &stv))
		require.NotNil(t, stv.TotalTokens)
		assert.Equal(t, wantSum, *stv.TotalTokens)

		stArrow, staErr := evals.GetStepArrow(ctx, db, stepID, &rowOverflowID)
		require.NoError(t, staErr)
		stArrow.Close()
		return nil
	}))
}
