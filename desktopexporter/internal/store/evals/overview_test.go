package evals_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestDatasetOverviewRollupsHardestCasesAndSorting(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	// Run 1: uniform k=3, stored cost & duration.
	_, err = evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "o11y-bench",
		Name:              "claude-opus-run",
		Source:            "harbor",
		SourceEvalID:      ptr("run-1"),
		Model:             ptr("claude-opus-4-7"),
		Agent:             ptr("claude-code"),
		ObservedTimestamp: 1_700_000_300_000_000_000,
		StartTime:         ptr(uint64(1_700_000_300_000_000_000)),
		Duration:          ptr(uint64(60_000_000_000)),
		Cost:              ptr(0.50),
		CostCurrency:      ptr("USD"),
		Results: []evals.ResultInput{
			// Hard case: 1/3 pass, 1 fail, 1 error, 2 tool calls on repeat 0.
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("cache-incident"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("Cache Incident Blast Radius"),
					Input:        evals.StringValue("Investigate Redis OOM blast radius"),
					Metadata:     evals.MapValue(map[string]evals.Value{"severity": evals.StringValue("sev-1")}),
				},
				RepeatIndex:  ptr(uint64(0)),
				Status:       ptr("passed"),
				Duration:     ptr(uint64(10_000_000_000)),
				Cost:         ptr(0.10),
				CostCurrency: ptr("USD"),
				Grades:       []evals.GradeInput{{Name: ptr("reward"), Passed: ptr(true), Score: ptr(1.0)}},
				Steps: []evals.StepInput{
					{Kind: ptr("tool"), Name: ptr("query_logs"), Ordinal: ptr(uint64(0))},
					{Kind: ptr("tool"), Name: ptr("query_metrics"), Ordinal: ptr(uint64(1))},
				},
			},
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("cache-incident"), Ordinal: ptr(uint64(0))},
				RepeatIndex:  ptr(uint64(1)),
				Status:       ptr("failed"),
				Duration:     ptr(uint64(20_000_000_000)),
				Cost:         ptr(0.10),
				CostCurrency: ptr("USD"),
				Grades:       []evals.GradeInput{{Name: ptr("reward"), Passed: ptr(false), Score: ptr(0.0)}},
			},
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("cache-incident"), Ordinal: ptr(uint64(0))},
				RepeatIndex:  ptr(uint64(2)),
				Status:       ptr("error"),
				ErrorMessage: ptr("sandbox timed out"),
				Duration:     ptr(uint64(30_000_000_000)),
				Cost:         ptr(0.10),
				CostCurrency: ptr("USD"),
				Grades:       []evals.GradeInput{{Name: ptr("reward"), Passed: ptr(false), Score: ptr(0.0)}},
			},
			// Easy case: 3/3 pass
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("healthcheck-ok"), Ordinal: ptr(uint64(1)), Name: ptr("Healthcheck")},
				RepeatIndex:  ptr(uint64(0)),
				Status:       ptr("passed"),
				Duration:     ptr(uint64(5_000_000_000)),
				Cost:         ptr(0.05),
				CostCurrency: ptr("USD"),
				Grades:       []evals.GradeInput{{Name: ptr("reward"), Passed: ptr(true), Score: ptr(1.0)}},
			},
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("healthcheck-ok"), Ordinal: ptr(uint64(1))},
				RepeatIndex:  ptr(uint64(1)),
				Status:       ptr("passed"),
				Duration:     ptr(uint64(5_000_000_000)),
				Cost:         ptr(0.05),
				CostCurrency: ptr("USD"),
				Grades:       []evals.GradeInput{{Name: ptr("reward"), Passed: ptr(true), Score: ptr(1.0)}},
			},
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("healthcheck-ok"), Ordinal: ptr(uint64(1))},
				RepeatIndex:  ptr(uint64(2)),
				Status:       ptr("passed"),
				Duration:     ptr(uint64(5_000_000_000)),
				Cost:         ptr(0.05),
				CostCurrency: ptr("USD"),
				Grades:       []evals.GradeInput{{Name: ptr("reward"), Passed: ptr(true), Score: ptr(1.0)}},
			},
		},
	}, red)
	require.NoError(t, err)

	// Run 2: partial k=1..2 on same dataset, computed cost & duration, plus 1 ungraded result.
	_, err = evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "o11y-bench",
		Name:              "gpt-5-run",
		Source:            "harbor",
		SourceEvalID:      ptr("run-2"),
		Model:             ptr("gpt-5"),
		Agent:             ptr("codex"),
		ObservedTimestamp: 1_700_000_200_000_000_000,
		StartTime:         ptr(uint64(1_700_000_200_000_000_000)),
		Results: []evals.ResultInput{
			// cache-incident: 0/2 pass
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("cache-incident"), Ordinal: ptr(uint64(0))},
				RepeatIndex:  ptr(uint64(0)),
				Status:       ptr("failed"),
				Duration:     ptr(uint64(10_000_000_000)),
				Cost:         ptr(0.15),
				CostCurrency: ptr("USD"),
				Grades:       []evals.GradeInput{{Name: ptr("reward"), Passed: ptr(false), Score: ptr(0.0)}},
			},
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("cache-incident"), Ordinal: ptr(uint64(0))},
				RepeatIndex:  ptr(uint64(1)),
				Status:       ptr("failed"),
				Duration:     ptr(uint64(10_000_000_000)),
				Cost:         ptr(0.15),
				CostCurrency: ptr("USD"),
				Grades:       []evals.GradeInput{{Name: ptr("reward"), Passed: ptr(false), Score: ptr(0.0)}},
			},
			// healthcheck-ok: 1/1 pass
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("healthcheck-ok"), Ordinal: ptr(uint64(1))},
				RepeatIndex:  ptr(uint64(0)),
				Status:       ptr("passed"),
				Duration:     ptr(uint64(5_000_000_000)),
				Cost:         ptr(0.05),
				CostCurrency: ptr("USD"),
				Grades:       []evals.GradeInput{{Name: ptr("reward"), Passed: ptr(true), Score: ptr(1.0)}},
			},
			// ungraded-only task
			{
				Case:        evals.CaseInput{SourceCaseID: ptr("ungraded-task"), Ordinal: ptr(uint64(2)), Name: ptr("Ungraded Task")},
				RepeatIndex: ptr(uint64(0)),
				Status:      ptr("completed"),
				Duration:    ptr(uint64(5_000_000_000)),
				Grades:      []evals.GradeInput{{Name: ptr("reward"), Passed: nil, Score: ptr(0.5)}},
			},
		},
	}, red)
	require.NoError(t, err)

	// Run 3: summary-only run on same dataset (included in summary rollups, zero cases).
	_, err = evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "o11y-bench",
		Name:              "summary-only-run",
		Source:            "parquet",
		SourceEvalID:      ptr("run-3"),
		Model:             ptr("o3-mini"),
		ObservedTimestamp: 1_700_000_100_000_000_000,
		StartTime:         ptr(uint64(1_700_000_100_000_000_000)),
		SummaryGrades:     []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(true), Score: ptr(1.0)}},
	}, red)
	require.NoError(t, err)

	// Run 4: different dataset so dataset filtering is tested.
	_, err = evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "other-bench",
		Name:              "other-run",
		Source:            "harbor",
		SourceEvalID:      ptr("run-4"),
		Model:             ptr("other-model"),
		ObservedTimestamp: 1_700_000_400_000_000_000,
		Results: []evals.ResultInput{
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("other-case"), Ordinal: ptr(uint64(0))},
				Status: ptr("failed"),
				Grades: []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(false), Score: ptr(0.0)}},
			},
		},
	}, red)
	require.NoError(t, err)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		opts := evals.DatasetOverviewOptions{Datasets: []string{"o11y-bench"}}

		jsonRaw, jErr := evals.GetDatasetOverviewJSON(ctx, db, opts)
		require.NoError(t, jErr)
		var doc struct {
			Summary struct {
				RunCount                 int64    `json:"runCount"`
				ModelCount               int64    `json:"modelCount"`
				DistinctCaseCount        int64    `json:"distinctCaseCount"`
				TotalResultCount         int64    `json:"totalResultCount"`
				PartialRepeatRunCount    int64    `json:"partialRepeatRunCount"`
				UngradedResultCount      int64    `json:"ungradedResultCount"`
				ErrorResultCount         int64    `json:"errorResultCount"`
				StoredCostRunCount       int64    `json:"storedCostRunCount"`
				ComputedCostRunCount     int64    `json:"computedCostRunCount"`
				StoredDurationRunCount   int64    `json:"storedDurationRunCount"`
				ComputedDurationRunCount int64    `json:"computedDurationRunCount"`
				MeanPassAt1              *float64 `json:"meanPassAt1"`
				MeanPassPowK             *float64 `json:"meanPassPowK"`
				MeanPassAtK              *float64 `json:"meanPassAtK"`
				MedianRunCost            *float64 `json:"medianRunCost"`
				CostCurrency             *string  `json:"costCurrency"`
				MedianRunDuration        *string  `json:"medianRunDuration"`
			} `json:"summary"`
			Cases []struct {
				CanonicalCaseKey  string   `json:"canonicalCaseKey"`
				SourceCaseID      *string  `json:"sourceCaseID"`
				CaseName          *string  `json:"caseName"`
				MinOrdinal        *int64   `json:"minOrdinal"`
				RunCount          int64    `json:"runCount"`
				EvaluatedRunCount int64    `json:"evaluatedRunCount"`
				PassedAllRuns     int64    `json:"passedAllRuns"`
				PassedAnyRuns     int64    `json:"passedAnyRuns"`
				FailedAllRuns     int64    `json:"failedAllRuns"`
				ErrorRuns         int64    `json:"errorRuns"`
				TotalTrials       int64    `json:"totalTrials"`
				PassedTrials      int64    `json:"passedTrials"`
				FailedTrials      int64    `json:"failedTrials"`
				ErrorTrials       int64    `json:"errorTrials"`
				UngradedTrials    int64    `json:"ungradedTrials"`
				PassAt1           *float64 `json:"passAt1"`
				PassPowK          *float64 `json:"passPowK"`
				PassAtK           *float64 `json:"passAtK"`
				MeanScore         *float64 `json:"meanScore"`
				MeanCost          *float64 `json:"meanCost"`
				CostCurrency      *string  `json:"costCurrency"`
				MeanDuration      *string  `json:"meanDuration"`
				MeanToolCalls     *float64 `json:"meanToolCalls"`
			} `json:"cases"`
		}
		require.NoError(t, json.Unmarshal(jsonRaw, &doc))

		assert.Equal(t, int64(3), doc.Summary.RunCount)
		assert.Equal(t, int64(3), doc.Summary.ModelCount)
		assert.Equal(t, int64(3), doc.Summary.DistinctCaseCount)
		assert.Equal(t, int64(10), doc.Summary.TotalResultCount)
		assert.Equal(t, int64(1), doc.Summary.PartialRepeatRunCount)
		assert.Equal(t, int64(1), doc.Summary.UngradedResultCount)
		assert.Equal(t, int64(1), doc.Summary.ErrorResultCount)
		assert.Equal(t, int64(1), doc.Summary.StoredCostRunCount)
		assert.Equal(t, int64(1), doc.Summary.ComputedCostRunCount)
		assert.Equal(t, int64(1), doc.Summary.StoredDurationRunCount)
		assert.Equal(t, int64(1), doc.Summary.ComputedDurationRunCount)
		// Run 1: passAt1=(1/3+1)/2=2/3, passPowK=0.5, passAtK=1.0
		// Run 2: passAt1=(0+1)/2=0.5, passPowK=0.5, passAtK=0.5
		// Run 3: summary pass=true -> 1.0 across all
		require.NotNil(t, doc.Summary.MeanPassAt1)
		assert.InDelta(t, (2.0/3.0+0.5+1.0)/3.0, *doc.Summary.MeanPassAt1, 1e-6)
		require.NotNil(t, doc.Summary.MeanPassPowK)
		assert.InDelta(t, (0.5+0.5+1.0)/3.0, *doc.Summary.MeanPassPowK, 1e-6)
		require.NotNil(t, doc.Summary.MeanPassAtK)
		assert.InDelta(t, (1.0+0.5+1.0)/3.0, *doc.Summary.MeanPassAtK, 1e-6)
		// Costs: Run1=0.50, Run2=0.35 -> median=0.425
		require.NotNil(t, doc.Summary.MedianRunCost)
		assert.InDelta(t, 0.425, *doc.Summary.MedianRunCost, 1e-6)
		require.NotNil(t, doc.Summary.CostCurrency)
		assert.Equal(t, "USD", *doc.Summary.CostCurrency)
		// Durations: Run1=60s, Run2=30s -> median=45s
		require.NotNil(t, doc.Summary.MedianRunDuration)
		assert.Equal(t, "45000000000", *doc.Summary.MedianRunDuration)

		// Hardest cases order: passPowK asc (cache-incident 0.0, healthcheck-ok 1.0, ungraded-task null).
		require.Len(t, doc.Cases, 3)
		assert.Equal(t, "cache-incident", doc.Cases[0].CanonicalCaseKey)
		assert.Equal(t, "Cache Incident Blast Radius", *doc.Cases[0].CaseName)
		assert.Equal(t, int64(2), doc.Cases[0].RunCount)
		assert.Equal(t, int64(2), doc.Cases[0].EvaluatedRunCount)
		assert.Equal(t, int64(0), doc.Cases[0].PassedAllRuns)
		assert.Equal(t, int64(1), doc.Cases[0].PassedAnyRuns)
		assert.Equal(t, int64(1), doc.Cases[0].FailedAllRuns)
		assert.Equal(t, int64(1), doc.Cases[0].ErrorRuns)
		assert.Equal(t, int64(5), doc.Cases[0].TotalTrials)
		assert.Equal(t, int64(1), doc.Cases[0].PassedTrials)
		assert.Equal(t, int64(3), doc.Cases[0].FailedTrials)
		assert.Equal(t, int64(1), doc.Cases[0].ErrorTrials)
		assert.Equal(t, int64(0), doc.Cases[0].UngradedTrials)
		assert.InDelta(t, (1.0/3.0+0.0)/2.0, *doc.Cases[0].PassAt1, 1e-6)
		assert.InDelta(t, 0.0, *doc.Cases[0].PassPowK, 1e-6)
		assert.InDelta(t, 0.5, *doc.Cases[0].PassAtK, 1e-6)
		assert.InDelta(t, (0.30+0.30)/2.0, *doc.Cases[0].MeanCost, 1e-6)
		assert.Equal(t, "40000000000", *doc.Cases[0].MeanDuration)
		assert.InDelta(t, 1.0, *doc.Cases[0].MeanToolCalls, 1e-6)

		assert.Equal(t, "healthcheck-ok", doc.Cases[1].CanonicalCaseKey)
		assert.InDelta(t, 1.0, *doc.Cases[1].PassPowK, 1e-6)

		assert.Equal(t, "ungraded-task", doc.Cases[2].CanonicalCaseKey)
		assert.Equal(t, int64(0), doc.Cases[2].EvaluatedRunCount)
		assert.Nil(t, doc.Cases[2].PassPowK)
		assert.Equal(t, int64(1), doc.Cases[2].UngradedTrials)

		// Verify Arrow IPC result parity & nested struct schema.
		arrowRes, aErr := evals.GetDatasetOverviewArrow(ctx, db, opts)
		require.NoError(t, aErr)
		defer arrowRes.Close()
		require.Equal(t, int64(1), arrowRes.NumRows())
		rec := readArrowSingleBatch(t, arrowRes)
		summaryCol := rec.Column(rec.Schema().FieldIndices("summary")[0]).(*array.Struct)
		rcIdx := summaryCol.DataType().(*arrow.StructType).FieldIndices("runCount")[0]
		assert.Equal(t, int64(3), summaryCol.Field(rcIdx).(*array.Int64).Value(0))
		casesList := rec.Column(rec.Schema().FieldIndices("cases")[0]).(*array.List)
		casesStruct := casesList.ListValues().(*array.Struct)
		require.Equal(t, 3, casesStruct.Len())

		// Test minRuns, caseLimit, caseSort, Search criteria, and TimeRange.
		minRuns := int64(2)
		caseLimit := int64(1)
		sortedRaw, sErr := evals.GetDatasetOverviewJSON(ctx, db, evals.DatasetOverviewOptions{
			Datasets:  []string{"o11y-bench"},
			MinRuns:   &minRuns,
			CaseLimit: &caseLimit,
			CaseSort:  &search.Sort{Field: "caseName", Direction: "desc"},
		})
		require.NoError(t, sErr)
		var sortedDoc struct {
			Cases []struct {
				CanonicalCaseKey string `json:"canonicalCaseKey"`
			} `json:"cases"`
		}
		require.NoError(t, json.Unmarshal(sortedRaw, &sortedDoc))
		require.Len(t, sortedDoc.Cases, 1)
		assert.Equal(t, "healthcheck-ok", sortedDoc.Cases[0].CanonicalCaseKey)

		// TimeRange filtering excludes Run 3 (100s) and Run 2 (200s), keeping only Run 1 (300s).
		start := uint64(1_700_000_250_000_000_000)
		end := uint64(1_700_000_350_000_000_000)
		timedRaw, tErr := evals.GetDatasetOverviewJSON(ctx, db, evals.DatasetOverviewOptions{
			Datasets:  []string{"o11y-bench"},
			TimeRange: timerange.TimeRange{Start: &start, End: &end},
		})
		require.NoError(t, tErr)
		var timedDoc struct {
			Summary struct {
				RunCount int64 `json:"runCount"`
			} `json:"summary"`
		}
		require.NoError(t, json.Unmarshal(timedRaw, &timedDoc))
		assert.Equal(t, int64(1), timedDoc.Summary.RunCount)

		// Criteria filtering matching 0 runs preserves 1-row summary (runCount=0) and 23-field typed empty cases list.
		emptyArrow, eErr := evals.GetDatasetOverviewArrow(ctx, db, evals.DatasetOverviewOptions{
			Criteria: map[string]any{
				"type":  "text",
				"query": map[string]any{"fieldOperator": "CONTAINS", "value": "no_such_overview_match_xyz"},
			},
		})
		require.NoError(t, eErr)
		defer emptyArrow.Close()
		require.Equal(t, int64(1), emptyArrow.NumRows())
		emptyRec := readArrowSingleBatch(t, emptyArrow)
		emptyCasesList := emptyRec.Column(emptyRec.Schema().FieldIndices("cases")[0]).(*array.List)
		emptyCasesType := emptyCasesList.DataType().(*arrow.ListType).Elem().(*arrow.StructType)
		assert.Equal(t, 23, emptyCasesType.NumFields(), "empty cases list must preserve full 23-field EvalOverviewCase Arrow schema")
		assert.Zero(t, emptyCasesList.ListValues().Len())

		// Invalid query, limit, and sort return expected sentinel errors.
		_, badQ := evals.GetDatasetOverviewJSON(ctx, db, evals.DatasetOverviewOptions{Criteria: map[string]any{"type": "invalid"}})
		require.ErrorIs(t, badQ, evals.ErrInvalidEvalQuery)
		zero := int64(0)
		_, badMin := evals.GetDatasetOverviewJSON(ctx, db, evals.DatasetOverviewOptions{MinRuns: &zero})
		require.ErrorIs(t, badMin, evals.ErrInvalidEvalLimit)
		_, badLim := evals.GetDatasetOverviewJSON(ctx, db, evals.DatasetOverviewOptions{CaseLimit: &zero})
		require.ErrorIs(t, badLim, evals.ErrInvalidEvalLimit)
		_, badSort := evals.GetDatasetOverviewJSON(ctx, db, evals.DatasetOverviewOptions{CaseSort: &search.Sort{Field: "unknown", Direction: "asc"}})
		require.ErrorIs(t, badSort, search.ErrInvalidSort)
		return nil
	}))
}

func TestDatasetCaseOutcomes75RunsCrossRunGrouping(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	const totalRuns = 75
	expectedCaseUUIDs := make(map[string]bool, totalRuns)
	for i := 0; i < totalRuns; i++ {
		passed := i%5 == 0
		errored := i%7 == 0 && !passed
		status := "failed"
		var errMsg *string
		if passed {
			status = "passed"
		} else if errored {
			status = "error"
			msg := fmt.Sprintf("timeout in run %d", i)
			errMsg = &msg
		}
		score := 0.0
		if passed {
			score = 1.0
		}
		out, inErr := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
			Evaluation:        "o11y-bench",
			Name:              fmt.Sprintf("model-run-%02d", i),
			Source:            "harbor",
			SourceEvalID:      ptr(fmt.Sprintf("o11y-run-%02d", i)),
			Model:             ptr(fmt.Sprintf("model-%02d", i%24)),
			Agent:             ptr("mini-swe"),
			PromptVariant:     ptr(fmt.Sprintf("v%d", i%3)),
			ObservedTimestamp: uint64(1_700_000_000_000_000_000 + i*1_000_000_000),
			Results: []evals.ResultInput{
				{
					Case: evals.CaseInput{
						SourceCaseID: ptr("cache-incident-blast-radius"),
						Ordinal:      ptr(uint64(0)),
						Name:         ptr("cache-incident-blast-radius"),
						// Distinct container IDs in prompt produce distinct case UUIDs across runs while sharing source_case_id!
						Input:    evals.StringValue(fmt.Sprintf("container-%02d investigate cache", i)),
						Metadata: evals.MapValue(map[string]evals.Value{"tier": evals.StringValue("hard")}),
					},
					RepeatIndex:  ptr(uint64(0)),
					Status:       ptr(status),
					ErrorMessage: errMsg,
					Duration:     ptr(uint64(1_000_000_000 + uint64(i)*100_000_000)),
					Cost:         ptr(0.05),
					CostCurrency: ptr("USD"),
					Grades:       []evals.GradeInput{{Name: ptr("reward"), Passed: ptr(passed), Score: ptr(score)}},
					Steps: []evals.StepInput{
						{Kind: ptr("tool"), Name: ptr("grep_logs"), Ordinal: ptr(uint64(0))},
					},
				},
				{
					Case: evals.CaseInput{
						SourceCaseID: ptr("easy-baseline"),
						Ordinal:      ptr(uint64(1)),
						Name:         ptr("easy-baseline"),
					},
					Status: ptr("passed"),
					Grades: []evals.GradeInput{{Name: ptr("reward"), Passed: ptr(true), Score: ptr(1.0)}},
				},
			},
		}, red)
		require.NoError(t, inErr)
		expectedCaseUUIDs[ingest.FormatUUID(out.ExperimentID)] = true
	}

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		ovRaw, ovErr := evals.GetDatasetOverviewJSON(ctx, db, evals.DatasetOverviewOptions{Datasets: []string{"o11y-bench"}})
		require.NoError(t, ovErr)
		var ovDoc struct {
			Summary struct {
				RunCount          int64 `json:"runCount"`
				ModelCount        int64 `json:"modelCount"`
				DistinctCaseCount int64 `json:"distinctCaseCount"`
			} `json:"summary"`
			Cases []struct {
				CanonicalCaseKey string `json:"canonicalCaseKey"`
				RunCount         int64  `json:"runCount"`
			} `json:"cases"`
		}
		require.NoError(t, json.Unmarshal(ovRaw, &ovDoc))
		assert.Equal(t, int64(totalRuns), ovDoc.Summary.RunCount)
		assert.Equal(t, int64(24), ovDoc.Summary.ModelCount)
		assert.Equal(t, int64(2), ovDoc.Summary.DistinctCaseCount)
		require.Len(t, ovDoc.Cases, 2)
		assert.Equal(t, "cache-incident-blast-radius", ovDoc.Cases[0].CanonicalCaseKey)
		assert.Equal(t, int64(totalRuns), ovDoc.Cases[0].RunCount)

		// GetDatasetCaseOutcomes returns ALL 75 runs (>64 cap) cleanly across JSON and Arrow.
		coRaw, coErr := evals.GetDatasetCaseOutcomesJSON(ctx, db, evals.DatasetCaseOutcomesOptions{
			Datasets:         []string{"o11y-bench"},
			CanonicalCaseKey: "cache-incident-blast-radius",
		})
		require.NoError(t, coErr)
		var coDoc struct {
			CanonicalCaseKey string          `json:"canonicalCaseKey"`
			SourceCaseID     *string         `json:"sourceCaseID"`
			CaseName         *string         `json:"caseName"`
			InputPreview     *string         `json:"inputPreview"`
			Metadata         json.RawMessage `json:"metadata"`
			Outcomes         []struct {
				RunID             string  `json:"runID"`
				RunName           string  `json:"runName"`
				CaseID            string  `json:"caseID"`
				PassedAll         bool    `json:"passedAll"`
				PassedAny         bool    `json:"passedAny"`
				TrialCount        int64   `json:"trialCount"`
				ErrorTrials       int64   `json:"errorTrials"`
				ToolCallCount     int64   `json:"toolCallCount"`
				FirstErrorMessage *string `json:"firstErrorMessage"`
			} `json:"outcomes"`
		}
		require.NoError(t, json.Unmarshal(coRaw, &coDoc))
		assert.Equal(t, "cache-incident-blast-radius", coDoc.CanonicalCaseKey)
		require.NotNil(t, coDoc.SourceCaseID)
		assert.Equal(t, "cache-incident-blast-radius", *coDoc.SourceCaseID)
		require.NotNil(t, coDoc.InputPreview)
		assert.Contains(t, *coDoc.InputPreview, "investigate cache")
		assert.NotEmpty(t, coDoc.Metadata)
		require.Len(t, coDoc.Outcomes, totalRuns)

		// Failing runs sort before passing runs (passedAll=false precedes passedAll=true).
		seenPass := false
		distinctRunIDs := make(map[string]bool, totalRuns)
		distinctCaseIDs := make(map[string]bool, totalRuns)
		for _, o := range coDoc.Outcomes {
			distinctRunIDs[o.RunID] = true
			distinctCaseIDs[o.CaseID] = true
			assert.Equal(t, int64(1), o.ToolCallCount)
			if o.PassedAll {
				seenPass = true
			} else {
				assert.False(t, seenPass, "failing outcomes must sort before passing outcomes")
			}
			if o.ErrorTrials > 0 {
				require.NotNil(t, o.FirstErrorMessage)
				assert.Contains(t, *o.FirstErrorMessage, "timeout in run")
			}
		}
		assert.Len(t, distinctRunIDs, totalRuns)
		assert.Len(t, distinctCaseIDs, totalRuns)

		coArrow, caErr := evals.GetDatasetCaseOutcomesArrow(ctx, db, evals.DatasetCaseOutcomesOptions{
			Datasets:         []string{"o11y-bench"},
			CanonicalCaseKey: "cache-incident-blast-radius",
		})
		require.NoError(t, caErr)
		defer coArrow.Close()
		require.Equal(t, int64(1), coArrow.NumRows())
		rec := readArrowSingleBatch(t, coArrow)
		outcomesCol := rec.Column(rec.Schema().FieldIndices("outcomes")[0]).(*array.List).ListValues().(*array.Struct)
		assert.Equal(t, totalRuns, outcomesCol.Len())

		// Limit bounds outcomes cleanly.
		lim := int64(10)
		limitedRaw, lErr := evals.GetDatasetCaseOutcomesJSON(ctx, db, evals.DatasetCaseOutcomesOptions{
			Datasets:         []string{"o11y-bench"},
			CanonicalCaseKey: "cache-incident-blast-radius",
			Limit:            &lim,
		})
		require.NoError(t, lErr)
		var limitedDoc struct {
			Outcomes []json.RawMessage `json:"outcomes"`
		}
		require.NoError(t, json.Unmarshal(limitedRaw, &limitedDoc))
		assert.Len(t, limitedDoc.Outcomes, 10)

		// Error cases: blank key, missing key, invalid limit.
		_, blankErr := evals.GetDatasetCaseOutcomesJSON(ctx, db, evals.DatasetCaseOutcomesOptions{CanonicalCaseKey: "   "})
		require.ErrorIs(t, blankErr, evals.ErrInvalidCaseID)
		_, missingErr := evals.GetDatasetCaseOutcomesJSON(ctx, db, evals.DatasetCaseOutcomesOptions{CanonicalCaseKey: "missing-key"})
		require.ErrorIs(t, missingErr, evals.ErrCaseNotFound)
		_, missingArrowErr := evals.GetDatasetCaseOutcomesArrow(ctx, db, evals.DatasetCaseOutcomesOptions{CanonicalCaseKey: "missing-key"})
		require.ErrorIs(t, missingArrowErr, evals.ErrCaseNotFound)
		zero := int64(0)
		_, badLimitErr := evals.GetDatasetCaseOutcomesJSON(ctx, db, evals.DatasetCaseOutcomesOptions{CanonicalCaseKey: "cache-incident-blast-radius", Limit: &zero})
		require.ErrorIs(t, badLimitErr, evals.ErrInvalidEvalLimit)
		return nil
	}))
}

func TestDatasetOverviewMixedCurrenciesAndUnrunMeanToolCalls(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	// Run 1 (USD): shared-task (2 tool calls) + usd-only-task (1 tool call).
	_, err = evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "currency-bench",
		Name:              "usd-run",
		Source:            "harbor",
		SourceEvalID:      ptr("usd-run"),
		Model:             ptr("model-usd"),
		ObservedTimestamp: 1_700_000_100_000_000_000,
		Cost:              ptr(1.20),
		CostCurrency:      ptr("USD"),
		Results: []evals.ResultInput{
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("shared-task"), Ordinal: ptr(uint64(0)), Name: ptr("Shared Task")},
				Status:       ptr("failed"),
				Cost:         ptr(0.40),
				CostCurrency: ptr("USD"),
				Grades:       []evals.GradeInput{{Name: ptr("reward"), Passed: ptr(false), Score: ptr(0.0)}},
				Steps: []evals.StepInput{
					{Kind: ptr("tool"), Name: ptr("tool_a"), Ordinal: ptr(uint64(0))},
					{Kind: ptr("tool"), Name: ptr("tool_b"), Ordinal: ptr(uint64(1))},
				},
			},
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("usd-only-task"), Ordinal: ptr(uint64(1)), Name: ptr("USD Only Task")},
				Status:       ptr("passed"),
				Cost:         ptr(0.80),
				CostCurrency: ptr("USD"),
				Grades:       []evals.GradeInput{{Name: ptr("reward"), Passed: ptr(true), Score: ptr(1.0)}},
				Steps: []evals.StepInput{
					{Kind: ptr("tool"), Name: ptr("tool_c"), Ordinal: ptr(uint64(0))},
				},
			},
		},
	}, red)
	require.NoError(t, err)

	// Run 2 (EUR): shared-task (0 tool calls) + unrun planned usd-only-task + unrun-only-task.
	_, err = evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "currency-bench",
		Name:              "eur-run",
		Source:            "harbor",
		SourceEvalID:      ptr("eur-run"),
		Model:             ptr("model-eur"),
		ObservedTimestamp: 1_700_000_200_000_000_000,
		Cost:              ptr(0.90),
		CostCurrency:      ptr("EUR"),
		Cases: []evals.CaseInput{
			{SourceCaseID: ptr("usd-only-task"), Ordinal: ptr(uint64(1)), Name: ptr("USD Only Task")},
			{SourceCaseID: ptr("unrun-only-task"), Ordinal: ptr(uint64(2)), Name: ptr("Unrun Only Task")},
		},
		Results: []evals.ResultInput{
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("shared-task"), Ordinal: ptr(uint64(0)), Name: ptr("Shared Task")},
				Status:       ptr("passed"),
				Cost:         ptr(0.90),
				CostCurrency: ptr("EUR"),
				Grades:       []evals.GradeInput{{Name: ptr("reward"), Passed: ptr(true), Score: ptr(1.0)}},
			},
		},
	}, red)
	require.NoError(t, err)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		raw, gErr := evals.GetDatasetOverviewJSON(ctx, db, evals.DatasetOverviewOptions{
			Datasets: []string{"currency-bench"},
		})
		require.NoError(t, gErr)
		var doc struct {
			Summary struct {
				RunCount      int64    `json:"runCount"`
				MedianRunCost *float64 `json:"medianRunCost"`
				CostCurrency  *string  `json:"costCurrency"`
			} `json:"summary"`
			Cases []struct {
				CanonicalCaseKey string   `json:"canonicalCaseKey"`
				RunCount         int64    `json:"runCount"`
				MeanCost         *float64 `json:"meanCost"`
				CostCurrency     *string  `json:"costCurrency"`
				MeanToolCalls    *float64 `json:"meanToolCalls"`
			} `json:"cases"`
		}
		require.NoError(t, json.Unmarshal(raw, &doc))
		assert.Equal(t, int64(2), doc.Summary.RunCount)
		assert.Nil(t, doc.Summary.MedianRunCost)
		assert.Nil(t, doc.Summary.CostCurrency)

		byKey := make(map[string]int, len(doc.Cases))
		for i, c := range doc.Cases {
			byKey[c.CanonicalCaseKey] = i
		}
		require.Contains(t, byKey, "shared-task")
		require.Contains(t, byKey, "usd-only-task")
		require.Contains(t, byKey, "unrun-only-task")

		// shared-task mixes USD and EUR -> meanCost and costCurrency are both suppressed.
		shared := doc.Cases[byKey["shared-task"]]
		assert.Equal(t, int64(2), shared.RunCount)
		assert.Nil(t, shared.MeanCost)
		assert.Nil(t, shared.CostCurrency)
		require.NotNil(t, shared.MeanToolCalls)
		assert.InDelta(t, 1.0, *shared.MeanToolCalls, 1e-6)

		// usd-only-task has one run with USD cost + 1 tool call and one unrun planned run -> unrun run is excluded from meanToolCalls.
		usdOnly := doc.Cases[byKey["usd-only-task"]]
		assert.Equal(t, int64(2), usdOnly.RunCount)
		require.NotNil(t, usdOnly.MeanCost)
		assert.InDelta(t, 0.80, *usdOnly.MeanCost, 1e-6)
		require.NotNil(t, usdOnly.CostCurrency)
		assert.Equal(t, "USD", *usdOnly.CostCurrency)
		require.NotNil(t, usdOnly.MeanToolCalls)
		assert.InDelta(t, 1.0, *usdOnly.MeanToolCalls, 1e-6)

		// unrun-only-task has trial_count == 0 -> meanToolCalls is null.
		unrunOnly := doc.Cases[byKey["unrun-only-task"]]
		assert.Equal(t, int64(1), unrunOnly.RunCount)
		assert.Nil(t, unrunOnly.MeanToolCalls)

		// Arrow parity: summary medianRunCost & costCurrency and shared-task meanCost & costCurrency are null.
		arrowRes, aErr := evals.GetDatasetOverviewArrow(ctx, db, evals.DatasetOverviewOptions{
			Datasets: []string{"currency-bench"},
		})
		require.NoError(t, aErr)
		defer arrowRes.Close()
		rec := readArrowSingleBatch(t, arrowRes)
		summaryCol := rec.Column(rec.Schema().FieldIndices("summary")[0]).(*array.Struct)
		summaryType := summaryCol.DataType().(*arrow.StructType)
		assert.True(t, summaryCol.Field(summaryType.FieldIndices("medianRunCost")[0]).IsNull(0))
		assert.True(t, summaryCol.Field(summaryType.FieldIndices("costCurrency")[0]).IsNull(0))

		casesStruct := rec.Column(rec.Schema().FieldIndices("cases")[0]).(*array.List).ListValues().(*array.Struct)
		casesType := casesStruct.DataType().(*arrow.StructType)
		keyCol := casesStruct.Field(casesType.FieldIndices("canonicalCaseKey")[0]).(*array.String)
		meanCostCol := casesStruct.Field(casesType.FieldIndices("meanCost")[0]).(*array.Float64)
		caseCurrCol := casesStruct.Field(casesType.FieldIndices("costCurrency")[0]).(*array.String)
		meanToolsCol := casesStruct.Field(casesType.FieldIndices("meanToolCalls")[0]).(*array.Float64)
		for i := 0; i < casesStruct.Len(); i++ {
			switch keyCol.Value(i) {
			case "shared-task":
				assert.True(t, meanCostCol.IsNull(i))
				assert.True(t, caseCurrCol.IsNull(i))
			case "usd-only-task":
				assert.False(t, meanCostCol.IsNull(i))
				assert.InDelta(t, 0.80, meanCostCol.Value(i), 1e-6)
				assert.Equal(t, "USD", caseCurrCol.Value(i))
				assert.False(t, meanToolsCol.IsNull(i))
				assert.InDelta(t, 1.0, meanToolsCol.Value(i), 1e-6)
			case "unrun-only-task":
				assert.True(t, meanToolsCol.IsNull(i))
			}
		}

		// Filtering to the USD run restores summary medianRunCost and costCurrency.
		usdRaw, uErr := evals.GetDatasetOverviewJSON(ctx, db, evals.DatasetOverviewOptions{
			Datasets: []string{"currency-bench"},
			Criteria: map[string]any{
				"type":  "text",
				"query": map[string]any{"fieldOperator": "CONTAINS", "value": "model-usd"},
			},
		})
		require.NoError(t, uErr)
		var usdDoc struct {
			Summary struct {
				RunCount      int64    `json:"runCount"`
				MedianRunCost *float64 `json:"medianRunCost"`
				CostCurrency  *string  `json:"costCurrency"`
			} `json:"summary"`
		}
		require.NoError(t, json.Unmarshal(usdRaw, &usdDoc))
		assert.Equal(t, int64(1), usdDoc.Summary.RunCount)
		require.NotNil(t, usdDoc.Summary.MedianRunCost)
		assert.InDelta(t, 1.20, *usdDoc.Summary.MedianRunCost, 1e-6)
		require.NotNil(t, usdDoc.Summary.CostCurrency)
		assert.Equal(t, "USD", *usdDoc.Summary.CostCurrency)
		return nil
	}))
}
