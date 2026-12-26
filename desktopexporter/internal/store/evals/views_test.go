package evals_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowread"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	pv "github.com/apache/arrow-go/v18/parquet/variant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func readArrowSingleBatch(t *testing.T, res *arrowread.Result) arrow.RecordBatch {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, res.Write(t.Context(), &buf))
	data := buf.Bytes()
	require.True(t, bytes.HasSuffix(data, []byte{255, 255, 255, 255, 0, 0, 0, 0}))
	reader, err := ipc.NewReader(bytes.NewReader(data))
	require.NoError(t, err)
	defer reader.Release()
	if res.NumRows() == 0 {
		require.False(t, reader.Next())
		require.NoError(t, reader.Err())
		return nil
	}
	require.True(t, reader.Next())
	rec := reader.RecordBatch()
	rec.Retain()
	t.Cleanup(rec.Release)
	return rec
}

func decodeArrowVariant(t *testing.T, col arrow.Array, row int) (pv.Value, bool) {
	t.Helper()
	if col.IsNull(row) {
		return pv.NullValue, false
	}
	if ext, ok := col.(array.ExtensionArray); ok {
		col = ext.Storage()
	}
	st := col.(*array.Struct)
	val, err := pv.New(st.Field(0).(*array.Binary).Value(row), st.Field(1).(*array.Binary).Value(row))
	require.NoError(t, err)
	return val, true
}

func TestSearchRunSummariesRunViewCaseAndStepArrowAndJSON(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	negZero := math.Copysign(0, -1)

	run1Batch := evals.ExperimentBatch{
		Evaluation:        "orca-bench-rca",
		Name:              "gpt-5 + viewer",
		Source:            "harbor",
		SourceEvalID:      ptr("job-1"),
		SourcePath:        ptr("/runs/job-1"),
		Model:             ptr("gpt-5"),
		Agent:             ptr("codex-cli"),
		Config:            evals.MapValue(map[string]evals.Value{"temperature": evals.Float64Value(0)}),
		Metadata:          evals.MapValue(map[string]evals.Value{"env": evals.StringValue("ci")}),
		ObservedTimestamp: 1_700_000_200_000_000_000,
		StartTime:         ptr(uint64(1_700_000_100_000_000_000)),
		EndTime:           ptr(uint64(1_700_000_200_000_000_000)),
		CostCurrency:      ptr("USD"),
		SummaryGrades: []evals.GradeInput{
			{Name: ptr("mean_reward"), Score: ptr(0.5), Passed: ptr(false), Extras: evals.MapValue(map[string]evals.Value{"neg_zero": evals.Float64Value(negZero)})},
		},
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("checkout-500"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("checkout-500-spike"),
					Input:        evals.StringValue("Investigate checkout 500s with long payload"),
					Target:       evals.StringValue("pool exhaustion"),
					Metadata:     evals.MapValue(map[string]evals.Value{"service": evals.StringValue("checkout-api")}),
				},
				SourceResultID: ptr("res-1"),
				RepeatIndex:    ptr(uint64(0)),
				Ordinal:        ptr(uint64(0)),
				Status:         ptr("passed"),
				Output:         evals.MapValue(map[string]evals.Value{"answer": evals.StringValue("pool leaked"), "confidence": evals.Float64Value(0.875)}),
				Extras:         evals.MapValue(map[string]evals.Value{"cache_tokens": evals.Int64Value(300), "reasoning_tokens": evals.Int64Value(45)}),
				Duration:       ptr(uint64(5_000_000_000)),
				InputTokens:    ptr(uint64(1000)),
				OutputTokens:   ptr(uint64(250)),
				Cost:           ptr(0.05),
				CostCurrency:   ptr("USD"),
				Grades: []evals.GradeInput{
					{Name: ptr("reward"), Score: ptr(1.0), Passed: ptr(true), Explanation: ptr("Exact match.")},
				},
				Steps: []evals.StepInput{
					{
						SourceStepID: ptr("step-model-1"),
						Ordinal:      ptr(uint64(0)),
						Kind:         ptr("model"),
						Name:         ptr("gpt-5"),
						Status:       ptr("ok"),
						Input:        evals.NullValue(),
						Output:       evals.StringValue("checking logs"),
						Duration:     ptr(uint64(2_000_000_000)),
						InputTokens:  ptr(uint64(500)),
						OutputTokens: ptr(uint64(100)),
						Extras:       evals.MapValue(map[string]evals.Value{"cached_tokens": evals.Int64Value(120), "reasoning_tokens": evals.Int64Value(45)}),
					},
					{
						SourceStepID: ptr("step-tool-1"),
						Ordinal:      ptr(uint64(1)),
						Kind:         ptr("tool"),
						Name:         ptr("search_traces"),
						Status:       ptr("ok"),
						Input:        evals.MapValue(map[string]evals.Value{"service": evals.StringValue("checkout-api")}),
						Output:       evals.StringValue("2 traces"),
						Duration:     ptr(uint64(1_000_000_000)),
					},
				},
			},
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("dns-timeout"),
					Ordinal:      ptr(uint64(1)),
					Name:         ptr("coredns-drop"),
					Input:        evals.StringValue("Diagnose CoreDNS drop"),
				},
				SourceResultID: ptr("res-2"),
				RepeatIndex:    ptr(uint64(0)),
				Ordinal:        ptr(uint64(1)),
				Status:         ptr("error"),
				ErrorMessage:   ptr("timed out"),
				Duration:       ptr(uint64(8_000_000_000)),
				Grades: []evals.GradeInput{
					{Name: ptr("reward"), Score: ptr(0.0), Passed: ptr(false)},
				},
			},
		},
	}
	run1Out, err := evals.IngestExperiment(ctx, st, run1Batch, red)
	require.NoError(t, err)
	run1ID := ingest.FormatUUID(run1Out.ExperimentID)

	// Second comparable run sharing checkout-500 + third 0-case summary-only run with empty summaryGrades/cases.
	run2Batch := evals.ExperimentBatch{
		Evaluation:        "orca-bench-rca",
		Name:              "claude-sonnet-4",
		Source:            "harbor",
		SourceEvalID:      ptr("job-2"),
		Model:             ptr("claude-sonnet-4"),
		Agent:             ptr("claude-code"),
		ObservedTimestamp: 1_700_000_300_000_000_000,
		StartTime:         ptr(uint64(1_700_000_250_000_000_000)),
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("checkout-500"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("checkout-500-spike"),
					Input:        evals.StringValue("Investigate checkout 500s with long payload"),
					Target:       evals.StringValue("pool exhaustion"),
				},
				SourceResultID: ptr("res-1"),
				Status:         ptr("failed"),
				ErrorMessage:   ptr("wrong hypothesis"),
				Output:         evals.StringValue("bad root cause"),
				Grades: []evals.GradeInput{
					{Name: ptr("reward"), Score: ptr(0.0), Passed: ptr(false), Explanation: ptr("Missed pool leak.")},
				},
			},
		},
	}
	run2Out, err := evals.IngestExperiment(ctx, st, run2Batch, red)
	require.NoError(t, err)
	run2ID := ingest.FormatUUID(run2Out.ExperimentID)

	emptyBatch := evals.ExperimentBatch{
		Evaluation:        "empty-bench",
		Name:              "summary-no-cases",
		Source:            "parquet",
		SourceEvalID:      ptr("empty-1"),
		Model:             ptr("o3-mini"),
		ObservedTimestamp: 1_700_000_050_000_000_000,
	}
	emptyOut, err := evals.IngestExperiment(ctx, st, emptyBatch, red)
	require.NoError(t, err)
	emptyID := ingest.FormatUUID(emptyOut.ExperimentID)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		// 1. SearchRunSummaries JSON + Arrow.
		opts := evals.SearchRunSummariesOptions{}
		jsonRaw, jErr := evals.SearchRunSummariesJSON(ctx, db, opts)
		require.NoError(t, jErr)
		var jsonSummaries []map[string]any
		require.NoError(t, json.Unmarshal(jsonRaw, &jsonSummaries))
		require.Len(t, jsonSummaries, 3)
		assert.Equal(t, run2ID, jsonSummaries[0]["id"])
		assert.Equal(t, run1ID, jsonSummaries[1]["id"])
		assert.Equal(t, emptyID, jsonSummaries[2]["id"])
		assert.Equal(t, "/runs/job-1", jsonSummaries[1]["sourcePath"])
		assert.EqualValues(t, 1, jsonSummaries[1]["errorCount"])
		assert.InDelta(t, 0.5, jsonSummaries[1]["passRate"], 1e-6)
		assert.Nil(t, jsonSummaries[2]["passRate"])

		arrowRes, aErr := evals.SearchRunSummariesArrow(ctx, db, opts)
		require.NoError(t, aErr)
		defer arrowRes.Close()
		assert.Equal(t, int64(3), arrowRes.NumRows())
		rec := readArrowSingleBatch(t, arrowRes)
		idCol := rec.Column(rec.Schema().FieldIndices("id")[0]).(*array.String)
		assert.Equal(t, run2ID, idCol.Value(0))
		assert.Equal(t, run1ID, idCol.Value(1))
		assert.Equal(t, emptyID, idCol.Value(2))

		// Verify Arrow search with time bounds, dataset, limit, and text query matching 0 rows still yields valid typed schema.
		emptyRes, eErr := evals.SearchRunSummariesArrow(ctx, db, evals.SearchRunSummariesOptions{
			Criteria: map[string]any{
				"type":  "text",
				"query": map[string]any{"fieldOperator": "CONTAINS", "value": "no_such_token_xyz"},
			},
		})
		require.NoError(t, eErr)
		defer emptyRes.Close()
		assert.Zero(t, emptyRes.NumRows())
		_ = readArrowSingleBatch(t, emptyRes)

		// Time bound + sort + dataset filter.
		startBound := uint64(1_700_000_090_000_000_000)
		endBound := uint64(1_700_000_210_000_000_000)
		filteredRaw, fErr := evals.SearchRunSummariesJSON(ctx, db, evals.SearchRunSummariesOptions{
			TimeRange: timerange.TimeRange{Start: &startBound, End: &endBound},
			Datasets:  []string{"orca-bench-rca"},
			Options:   search.ResultOptions{Sort: &search.Sort{Field: "duration", Direction: "desc"}},
		})
		require.NoError(t, fErr)
		var filtered []map[string]any
		require.NoError(t, json.Unmarshal(filteredRaw, &filtered))
		require.Len(t, filtered, 1)
		assert.Equal(t, run1ID, filtered[0]["id"])

		// 2. GetRunView Arrow + JSON (both populated run and 0-case empty run).
		viewArrow, vErr := evals.GetRunViewArrow(ctx, db, run1ID, nil)
		require.NoError(t, vErr)
		defer viewArrow.Close()
		require.Equal(t, int64(1), viewArrow.NumRows())
		viewRec := readArrowSingleBatch(t, viewArrow)
		compList := viewRec.Column(viewRec.Schema().FieldIndices("comparableRunIDs")[0]).(*array.List)
		compStr := compList.ListValues().(*array.String)
		require.Equal(t, 1, compStr.Len())
		assert.Equal(t, run2ID, compStr.Value(0))

		// Empty 0-case run preserves full nested Arrow list types cleanly.
		emptyViewArrow, evErr := evals.GetRunViewArrow(ctx, db, emptyID, nil)
		require.NoError(t, evErr)
		defer emptyViewArrow.Close()
		require.Equal(t, int64(1), emptyViewArrow.NumRows())
		_ = readArrowSingleBatch(t, emptyViewArrow)

		viewJSON, vjErr := evals.GetRunViewJSON(ctx, db, run1ID, nil)
		require.NoError(t, vjErr)
		var viewDoc struct {
			Run struct {
				ID         string `json:"id"`
				SourcePath string `json:"sourcePath"`
			} `json:"run"`
			Cases []struct {
				ID           string          `json:"id"`
				HasInput     bool            `json:"hasInput"`
				InputPreview *string         `json:"inputPreview"`
				Metadata     json.RawMessage `json:"metadata"`
				Matched      bool            `json:"matched"`
			} `json:"cases"`
			Results []struct {
				ID              string  `json:"id"`
				CacheTokens     *string `json:"cacheTokens"`
				ReasoningTokens *string `json:"reasoningTokens"`
				StepCount       int64   `json:"stepCount"`
				TurnCount       int64   `json:"turnCount"`
				TurnMask        string  `json:"turnMask"`
			} `json:"results"`
			Grades []map[string]any `json:"grades"`
			Steps  []struct {
				ID            string `json:"id"`
				ToolCallCount int    `json:"toolCallCount"`
			} `json:"steps"`
		}
		require.NoError(t, json.Unmarshal(viewJSON, &viewDoc))
		assert.Equal(t, run1ID, viewDoc.Run.ID)
		assert.Equal(t, "/runs/job-1", viewDoc.Run.SourcePath)
		require.Len(t, viewDoc.Cases, 2)
		assert.True(t, viewDoc.Cases[0].Matched)
		assert.True(t, viewDoc.Cases[1].Matched)
		assert.True(t, viewDoc.Cases[0].HasInput)
		require.NotNil(t, viewDoc.Cases[0].InputPreview)
		assert.Contains(t, *viewDoc.Cases[0].InputPreview, "Investigate checkout 500s")
		require.Len(t, viewDoc.Results, 2)
		assert.Equal(t, int64(2), viewDoc.Results[0].StepCount)
		assert.Equal(t, int64(2), viewDoc.Results[0].TurnCount)
		assert.Equal(t, "ao", viewDoc.Results[0].TurnMask)
		assert.Zero(t, viewDoc.Results[1].StepCount)
		assert.Zero(t, viewDoc.Results[1].TurnCount)
		assert.Empty(t, viewDoc.Results[1].TurnMask)
		assert.Empty(t, viewDoc.Steps)
		require.NotNil(t, viewDoc.Results[0].CacheTokens)
		assert.Equal(t, "300", *viewDoc.Results[0].CacheTokens)
		require.NotNil(t, viewDoc.Results[0].ReasoningTokens)
		assert.Equal(t, "45", *viewDoc.Results[0].ReasoningTokens)
		// Ensure heavy explanation is omitted from compact grades in runView.
		assert.NotContains(t, viewDoc.Grades[0], "explanation")

		// 3. GetCase Arrow + JSON across multiple runs (one present, one tested, plus Variant null vs SQL null).
		caseID := viewDoc.Cases[0].ID
		dnsCaseID := viewDoc.Cases[1].ID

		caseArrow, cErr := evals.GetCaseArrow(ctx, db, []string{run1ID, run2ID}, "checkout-500")
		require.NoError(t, cErr)
		defer caseArrow.Close()
		require.Equal(t, int64(1), caseArrow.NumRows())
		caseRec := readArrowSingleBatch(t, caseArrow)
		runsCol := caseRec.Column(caseRec.Schema().FieldIndices("runs")[0]).(*array.List).ListValues().(*array.Struct)
		require.Equal(t, 2, runsCol.Len())
		caseStepsCol := caseRec.Column(caseRec.Schema().FieldIndices("steps")[0]).(*array.List).ListValues().(*array.Struct)
		caseStepsType := caseStepsCol.DataType().(*arrow.StructType)
		errPatternIdx := caseStepsType.FieldIndices("errorPatternKey")
		require.Len(t, errPatternIdx, 1)
		errPatternArr := caseStepsCol.Field(errPatternIdx[0]).(*array.String)
		inputPreviewIdx := caseStepsType.FieldIndices("inputPreview")
		require.Len(t, inputPreviewIdx, 1)
		inputPreviewArr := caseStepsCol.Field(inputPreviewIdx[0]).(*array.String)
		require.Equal(t, 2, caseStepsCol.Len())
		assert.True(t, errPatternArr.IsNull(0))
		assert.True(t, errPatternArr.IsNull(1))
		assert.True(t, inputPreviewArr.IsNull(0))
		require.False(t, inputPreviewArr.IsNull(1))
		assert.Equal(t, `{service: "checkout-api"}`, inputPreviewArr.Value(1))

		caseJSON, cjErr := evals.GetCaseJSON(ctx, db, []string{run1ID, run2ID}, caseID)
		require.NoError(t, cjErr)
		var caseDoc struct {
			Case struct {
				ID     string          `json:"id"`
				Input  json.RawMessage `json:"input"`
				Target json.RawMessage `json:"target"`
			} `json:"case"`
			Runs []struct {
				RunID     string `json:"runID"`
				CaseFound bool   `json:"caseFound"`
			} `json:"runs"`
			Results []struct {
				RunID     string          `json:"runID"`
				Output    json.RawMessage `json:"output"`
				TurnCount int64           `json:"turnCount"`
				TurnMask  string          `json:"turnMask"`
			} `json:"results"`
			Grades []struct {
				Explanation *string `json:"explanation"`
			} `json:"grades"`
			Steps []struct {
				ID              string  `json:"id"`
				TurnStepID      *string `json:"turnStepID"`
				ErrorPatternKey *string `json:"errorPatternKey"`
				InputPreview    *string `json:"inputPreview"`
				ToolCallCount   int     `json:"toolCallCount"`
			} `json:"steps"`
		}
		require.NoError(t, json.Unmarshal(caseJSON, &caseDoc))
		assert.Equal(t, caseID, caseDoc.Case.ID)
		require.Len(t, caseDoc.Runs, 2)
		assert.True(t, caseDoc.Runs[0].CaseFound)
		assert.True(t, caseDoc.Runs[1].CaseFound)
		require.Len(t, caseDoc.Results, 2)
		assert.Equal(t, int64(2), caseDoc.Results[0].TurnCount)
		assert.Equal(t, "ao", caseDoc.Results[0].TurnMask)
		assert.Zero(t, caseDoc.Results[1].TurnCount)
		assert.Empty(t, caseDoc.Results[1].TurnMask)
		require.Len(t, caseDoc.Grades, 2)
		require.Len(t, caseDoc.Steps, 2)
		assert.Nil(t, caseDoc.Steps[0].TurnStepID)
		assert.Nil(t, caseDoc.Steps[1].TurnStepID)
		assert.Nil(t, caseDoc.Steps[0].ErrorPatternKey)
		assert.Nil(t, caseDoc.Steps[1].ErrorPatternKey)
		assert.Nil(t, caseDoc.Steps[0].InputPreview)
		require.NotNil(t, caseDoc.Steps[1].InputPreview)
		assert.Equal(t, `{service: "checkout-api"}`, *caseDoc.Steps[1].InputPreview)
		require.NotNil(t, caseDoc.Grades[0].Explanation)
		assert.Equal(t, "Exact match.", *caseDoc.Grades[0].Explanation)

		// Compare dns-timeout present in run1 only: run2 reports caseFound=false.
		partialJSON, pErr := evals.GetCaseJSON(ctx, db, []string{run1ID, run2ID}, dnsCaseID)
		require.NoError(t, pErr)
		var partialDoc struct {
			Runs []struct {
				CaseFound bool `json:"caseFound"`
			} `json:"runs"`
		}
		require.NoError(t, json.Unmarshal(partialJSON, &partialDoc))
		require.Len(t, partialDoc.Runs, 2)
		assert.True(t, partialDoc.Runs[0].CaseFound)
		assert.False(t, partialDoc.Runs[1].CaseFound)

		// 4. GetStep Arrow (explicit NullValue exports as Arrow NULL variant while non-empty Variant decodes via pv.Value).
		modelStepID := caseDoc.Steps[0].ID
		stepArrow, sErr := evals.GetStepArrow(ctx, db, modelStepID, &run1ID)
		require.NoError(t, sErr)
		defer stepArrow.Close()
		require.Equal(t, int64(1), stepArrow.NumRows())
		stepRec := readArrowSingleBatch(t, stepArrow)
		outVal, outRecorded := decodeArrowVariant(t, stepRec.Column(stepRec.Schema().FieldIndices("output")[0]), 0)
		require.True(t, outRecorded)
		assert.Equal(t, pv.String, outVal.Type())
		assert.Equal(t, "checking logs", outVal.Value())
		cacheCol := stepRec.Column(stepRec.Schema().FieldIndices("cacheTokens")[0])
		require.False(t, cacheCol.IsNull(0))

		// GetStep without runID succeeds when unique.
		stepArrowNoRun, sErr := evals.GetStepArrow(ctx, db, modelStepID, nil)
		require.NoError(t, sErr)
		stepArrowNoRun.Close()

		// GetStepSummaries finds exactly 1 match.
		sumRaw, matchCount, sumErr := evals.GetStepSummaries(ctx, db, modelStepID, 25)
		require.NoError(t, sumErr)
		assert.Equal(t, int64(1), matchCount)
		assert.Contains(t, string(sumRaw), modelStepID)

		stepRaw, stjErr := evals.GetStepJSON(ctx, db, run1ID, modelStepID)
		require.NoError(t, stjErr)
		require.NotNil(t, stepRaw)
		var stepDoc map[string]any
		require.NoError(t, json.Unmarshal(stepRaw, &stepDoc))
		assert.Equal(t, modelStepID, stepDoc["id"])
		assert.Equal(t, "120", stepDoc["cacheTokens"])
		assert.Equal(t, map[string]any{"kind": "empty", "value": nil}, stepDoc["input"])

		// Validation and not-found sentinel errors.
		_, badRunErr := evals.GetRunViewJSON(ctx, db, "not-a-uuid", nil)
		require.ErrorIs(t, badRunErr, evals.ErrInvalidRunID)
		_, missingRunErr := evals.GetRunViewJSON(ctx, db, "00000000-0000-0000-0000-000000000099", nil)
		require.ErrorIs(t, missingRunErr, evals.ErrRunNotFound)
		_, missingCaseErr := evals.GetCaseJSON(ctx, db, []string{run1ID}, "missing-case")
		require.ErrorIs(t, missingCaseErr, evals.ErrCaseNotFound)
		_, badStepErr := evals.GetStepArrow(ctx, db, "bad-step-id", nil)
		require.ErrorIs(t, badStepErr, evals.ErrInvalidStepID)
		_, missingStepErr := evals.GetStepArrow(ctx, db, "00000000-0000-0000-0000-000000000099", &run1ID)
		require.ErrorIs(t, missingStepErr, evals.ErrStepNotFound)
		return nil
	}))
}

func TestGetRunViewAndGetCaseMatchBySourceCaseIDAcrossDistinctCaseUUIDs(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	baseOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "orca-bench/orca-bench",
		Name:              "2026-05-05__04-10-26",
		Source:            "harbor",
		SourceEvalID:      ptr("job-a"),
		Model:             ptr("anthropic-claude-4.6-sonnet"),
		ObservedTimestamp: 1_700_000_100_000_000_000,
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("orca-bench/003c01ccc301d321"),
					Name:         ptr("003c01ccc301d321"),
					Input:        evals.StringValue("agent@54bffaf294cc:/app$"),
				},
				SourceResultID: ptr("res-a"),
				Status:         ptr("completed"),
				Output:         evals.StringValue("sonnet output"),
				Grades: []evals.GradeInput{
					{Name: ptr("rca_accuracy"), Score: ptr(1.0)},
				},
			},
		},
	}, red)
	require.NoError(t, err)
	baseRunID := ingest.FormatUUID(baseOut.ExperimentID)

	targetOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "orca-bench/orca-bench",
		Name:              "2026-05-05__05-47-59",
		Source:            "harbor",
		SourceEvalID:      ptr("job-b"),
		Model:             ptr("deepseek-v4-pro"),
		ObservedTimestamp: 1_700_000_200_000_000_000,
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("orca-bench/003c01ccc301d321"),
					Name:         ptr("003c01ccc301d321"),
					Input:        evals.StringValue("agent@2bbd39251bb5:/app$"),
				},
				SourceResultID: ptr("res-b"),
				Status:         ptr("failed"),
				Output:         evals.StringValue("deepseek output"),
				Grades: []evals.GradeInput{
					{Name: ptr("rca_accuracy"), Score: ptr(0.0)},
				},
			},
		},
	}, red)
	require.NoError(t, err)
	targetRunID := ingest.FormatUUID(targetOut.ExperimentID)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		viewRaw, vErr := evals.GetRunViewJSON(ctx, db, baseRunID, nil)
		require.NoError(t, vErr)
		var viewDoc struct {
			ComparableRunIDs []string `json:"comparableRunIDs"`
			Cases            []struct {
				ID           string `json:"id"`
				SourceCaseID string `json:"sourceCaseID"`
			} `json:"cases"`
		}
		require.NoError(t, json.Unmarshal(viewRaw, &viewDoc))
		assert.Equal(t, []string{targetRunID}, viewDoc.ComparableRunIDs)
		require.Len(t, viewDoc.Cases, 1)
		baseCaseUUID := viewDoc.Cases[0].ID

		targetViewRaw, tvErr := evals.GetRunViewJSON(ctx, db, targetRunID, nil)
		require.NoError(t, tvErr)
		var targetViewDoc struct {
			Cases []struct {
				ID string `json:"id"`
			} `json:"cases"`
		}
		require.NoError(t, json.Unmarshal(targetViewRaw, &targetViewDoc))
		require.Len(t, targetViewDoc.Cases, 1)
		targetCaseUUID := targetViewDoc.Cases[0].ID
		require.NotEqual(t, baseCaseUUID, targetCaseUUID)

		for _, selector := range []string{baseCaseUUID, "orca-bench/003c01ccc301d321"} {
			caseJSON, cErr := evals.GetCaseJSON(ctx, db, []string{baseRunID, targetRunID}, selector)
			require.NoError(t, cErr)
			var doc struct {
				Runs []struct {
					RunID     string  `json:"runID"`
					CaseFound bool    `json:"caseFound"`
					CaseID    *string `json:"caseID"`
				} `json:"runs"`
				Results []struct {
					RunID  string `json:"runID"`
					CaseID string `json:"caseID"`
				} `json:"results"`
			}
			require.NoError(t, json.Unmarshal(caseJSON, &doc))
			require.Len(t, doc.Runs, 2)
			assert.True(t, doc.Runs[0].CaseFound)
			assert.True(t, doc.Runs[1].CaseFound)
			require.NotNil(t, doc.Runs[0].CaseID)
			require.NotNil(t, doc.Runs[1].CaseID)
			assert.Equal(t, baseCaseUUID, *doc.Runs[0].CaseID)
			assert.Equal(t, targetCaseUUID, *doc.Runs[1].CaseID)
			require.Len(t, doc.Results, 2)
			assert.Equal(t, baseCaseUUID, doc.Results[0].CaseID)
			assert.Equal(t, targetCaseUUID, doc.Results[1].CaseID)

			caseArrow, aErr := evals.GetCaseArrow(ctx, db, []string{baseRunID, targetRunID}, selector)
			require.NoError(t, aErr)
			require.Equal(t, int64(1), caseArrow.NumRows())
			rec := readArrowSingleBatch(t, caseArrow)
			runsCol := rec.Column(rec.Schema().FieldIndices("runs")[0]).(*array.List).ListValues().(*array.Struct)
			require.Equal(t, 2, runsCol.Len())
			caseFoundIdx := runsCol.DataType().(*arrow.StructType).FieldIndices("caseFound")[0]
			caseFoundCol := runsCol.Field(caseFoundIdx).(*array.Boolean)
			assert.True(t, caseFoundCol.Value(0))
			assert.True(t, caseFoundCol.Value(1))
			caseArrow.Close()
		}
		return nil
	}))
}

func TestGetRunViewMatchedQueryJSONAndArrow(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	runOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "match-bench",
		Name:              "run-match",
		Source:            "harbor",
		SourceEvalID:      ptr("match-eval-1"),
		Model:             ptr("gpt-5"),
		ObservedTimestamp: 1_700_000_100_000_000_000,
		SummaryGrades: []evals.GradeInput{
			{Name: ptr("mean_reward"), Score: ptr(0.5), Passed: ptr(true)},
		},
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("case-one"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("checkout-latency"),
					Input:        evals.StringValue("Investigate checkout spike"),
					Metadata:     evals.MapValue(map[string]evals.Value{"service": evals.StringValue("checkout")}),
				},
				SourceResultID: ptr("res-one"),
				Status:         ptr("passed"),
				Output:         evals.MapValue(map[string]evals.Value{"answer": evals.StringValue("pool leaked")}),
				Extras:         evals.MapValue(map[string]evals.Value{"resTag": evals.StringValue("res-only")}),
				Grades: []evals.GradeInput{
					{Name: ptr("accuracy"), Passed: ptr(true), Score: ptr(1.0), Extras: evals.MapValue(map[string]evals.Value{"gradeTag": evals.StringValue("grade-only")})},
					{Name: ptr("safety"), Passed: ptr(false), Score: ptr(0.0)},
				},
				Steps: []evals.StepInput{
					{
						SourceStepID: ptr("step-one"),
						Ordinal:      ptr(uint64(0)),
						Kind:         ptr("tool"),
						Name:         ptr("search_traces"),
						Status:       ptr("ok"),
						Input:        evals.MapValue(map[string]evals.Value{"service": evals.StringValue("checkout"), "stepPrompt": evals.StringValue("step-input-val")}),
						Output:       evals.StringValue("checking logs"),
						Extras:       evals.MapValue(map[string]evals.Value{"stepTag": evals.StringValue("step-only")}),
					},
				},
			},
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("case-two"),
					Ordinal:      ptr(uint64(1)),
					Name:         ptr("dns-timeout"),
					Input:        evals.StringValue("Diagnose CoreDNS drop"),
				},
				SourceResultID: ptr("res-two"),
				Status:         ptr("error"),
				Grades: []evals.GradeInput{
					{Name: ptr("accuracy"), Passed: ptr(false), Score: ptr(0.0)},
				},
			},
		},
	}, red)
	require.NoError(t, err)
	runID := ingest.FormatUUID(runOut.ExperimentID)

	emptyOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "match-empty",
		Name:              "empty-run",
		Source:            "harbor",
		SourceEvalID:      ptr("empty-match-1"),
		ObservedTimestamp: 1_700_000_200_000_000_000,
	}, red)
	require.NoError(t, err)
	emptyID := ingest.FormatUUID(emptyOut.ExperimentID)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		readMatchedMap := func(criteria any) map[string]bool {
			t.Helper()
			raw, jErr := evals.GetRunViewJSON(ctx, db, runID, criteria)
			require.NoError(t, jErr)
			var doc struct {
				Cases []struct {
					SourceCaseID string `json:"sourceCaseID"`
					Matched      bool   `json:"matched"`
				} `json:"cases"`
				Results []json.RawMessage `json:"results"`
			}
			require.NoError(t, json.Unmarshal(raw, &doc))
			require.Len(t, doc.Cases, 2)
			require.Len(t, doc.Results, 2, "filtering must keep full run tree")

			ar, aErr := evals.GetRunViewArrow(ctx, db, runID, criteria)
			require.NoError(t, aErr)
			defer ar.Close()
			rec := readArrowSingleBatch(t, ar)
			casesCol := rec.Column(rec.Schema().FieldIndices("cases")[0]).(*array.List).ListValues().(*array.Struct)
			stType := casesCol.DataType().(*arrow.StructType)
			srcIdx := stType.FieldIndices("sourceCaseID")[0]
			matchedIdx := stType.FieldIndices("matched")[0]
			srcCol := casesCol.Field(srcIdx).(*array.String)
			matchedCol := casesCol.Field(matchedIdx).(*array.Boolean)

			out := map[string]bool{}
			for i, c := range doc.Cases {
				out[c.SourceCaseID] = c.Matched
				assert.Equal(t, c.SourceCaseID, srcCol.Value(i))
				assert.Equal(t, c.Matched, matchedCol.Value(i))
			}
			return out
		}

		// Experiment header and summary grade matches mark every case true.
		assert.Equal(t, map[string]bool{"case-one": true, "case-two": true}, readMatchedMap(nil))
		assert.Equal(t, map[string]bool{"case-one": true, "case-two": true}, readMatchedMap(map[string]any{
			"type": "condition",
			"query": map[string]any{
				"field":         map[string]any{"name": "model", "searchScope": "field"},
				"fieldOperator": "=",
				"value":         "gpt-5",
			},
		}))
		assert.Equal(t, map[string]bool{"case-one": true, "case-two": true}, readMatchedMap(map[string]any{
			"type": "condition",
			"query": map[string]any{
				"field":         map[string]any{"name": "grade.name", "searchScope": "field"},
				"fieldOperator": "=",
				"value":         "mean_reward",
			},
		}))

		// Case, result, step scalar, step payload, and quoted phrase match only matching cases.
		assert.Equal(t, map[string]bool{"case-one": false, "case-two": true}, readMatchedMap(map[string]any{
			"type": "condition",
			"query": map[string]any{
				"field":         map[string]any{"name": "result.status", "searchScope": "field"},
				"fieldOperator": "=",
				"value":         "error",
			},
		}))
		assert.Equal(t, map[string]bool{"case-one": true, "case-two": false}, readMatchedMap(map[string]any{
			"type": "condition",
			"query": map[string]any{
				"field":         map[string]any{"owner": "step", "path": []any{"input", "service"}, "searchScope": "field", "type": "string"},
				"fieldOperator": "=",
				"value":         "checkout",
			},
		}))
		assert.Equal(t, map[string]bool{"case-one": true, "case-two": false}, readMatchedMap(map[string]any{
			"type":  "text",
			"query": map[string]any{"fieldOperator": "CONTAINS", "value": `"checking logs"`},
		}))
		assert.Equal(t, map[string]bool{"case-one": true, "case-two": false}, readMatchedMap(map[string]any{
			"type":  "text",
			"query": map[string]any{"fieldOperator": "CONTAINS", "value": "checking"},
		}))
		assert.Equal(t, map[string]bool{"case-one": true, "case-two": false}, readMatchedMap(map[string]any{
			"type":  "text",
			"query": map[string]any{"fieldOperator": "CONTAINS", "value": `"search_traces checking"`},
		}))

		// Negated word and negated phrase exclude only the matching case.
		assert.Equal(t, map[string]bool{"case-one": true, "case-two": false}, readMatchedMap(map[string]any{
			"type":  "text",
			"query": map[string]any{"fieldOperator": "NOT CONTAINS", "value": "CoreDNS"},
		}))
		assert.Equal(t, map[string]bool{"case-one": false, "case-two": true}, readMatchedMap(map[string]any{
			"type":  "text",
			"query": map[string]any{"fieldOperator": "NOT CONTAINS", "value": `"checking logs"`},
		}))

		// Sibling grade boundary correlation prevents Grade 1 (accuracy, true) + Grade 2 (safety, false) cross-match.
		assert.Equal(t, map[string]bool{"case-one": false, "case-two": true}, readMatchedMap(map[string]any{
			"type": "group",
			"group": map[string]any{
				"logicalOperator": "AND",
				"children": []any{
					map[string]any{
						"type": "condition",
						"query": map[string]any{
							"field":         map[string]any{"name": "grade.name", "searchScope": "field"},
							"fieldOperator": "=",
							"value":         "accuracy",
						},
					},
					map[string]any{
						"type": "condition",
						"query": map[string]any{
							"field":         map[string]any{"name": "grade.passed", "searchScope": "field"},
							"fieldOperator": "=",
							"value":         "false",
						},
					},
				},
			},
		}))

		// Compound AND across result and step matches only case-one.
		assert.Equal(t, map[string]bool{"case-one": true, "case-two": false}, readMatchedMap(map[string]any{
			"type": "group",
			"group": map[string]any{
				"logicalOperator": "AND",
				"children": []any{
					map[string]any{
						"type": "condition",
						"query": map[string]any{
							"field":         map[string]any{"name": "result.status", "searchScope": "field"},
							"fieldOperator": "=",
							"value":         "passed",
						},
					},
					map[string]any{
						"type": "condition",
						"query": map[string]any{
							"field":         map[string]any{"name": "step.kind", "searchScope": "field"},
							"fieldOperator": "=",
							"value":         "tool",
						},
					},
				},
			},
		}))

		// Compound AND combining owner filters with quoted phrases across experiment/case/result/step payload via precomputed masks.
		for _, tc := range []struct {
			field  string
			val    string
			phrase string
			want   map[string]bool
		}{
			{field: "model", val: "gpt-5", phrase: `"checkout spike"`, want: map[string]bool{"case-one": true, "case-two": false}},
			{field: "case.name", val: "checkout-latency", phrase: `"pool leaked"`, want: map[string]bool{"case-one": true, "case-two": false}},
			{field: "result.status", val: "passed", phrase: `"checking logs"`, want: map[string]bool{"case-one": true, "case-two": false}},
			{field: "step.kind", val: "tool", phrase: `"checking logs"`, want: map[string]bool{"case-one": true, "case-two": false}},
			{field: "step.kind", val: "tool", phrase: `"checkout spike"`, want: map[string]bool{"case-one": true, "case-two": false}},
		} {
			assert.Equal(t, tc.want, readMatchedMap(map[string]any{
				"type": "group",
				"group": map[string]any{
					"logicalOperator": "AND",
					"children": []any{
						map[string]any{
							"type": "condition",
							"query": map[string]any{
								"field":         map[string]any{"name": tc.field, "searchScope": "field"},
								"fieldOperator": "=",
								"value":         tc.val,
							},
						},
						map[string]any{
							"type":  "text",
							"query": map[string]any{"fieldOperator": "CONTAINS", "value": tc.phrase},
						},
					},
				},
			}), "field=%s phrase=%s", tc.field, tc.phrase)
		}

		// Unscoped dynamic document paths across case, result, grade, and step owners in GetRunView.
		for _, tc := range []struct {
			path []any
			val  string
			want map[string]bool
		}{
			{path: []any{"input", "stepPrompt"}, val: "step-input-val", want: map[string]bool{"case-one": true, "case-two": false}},
			{path: []any{"output", "answer"}, val: "pool leaked", want: map[string]bool{"case-one": true, "case-two": false}},
			{path: []any{"metadata", "service"}, val: "checkout", want: map[string]bool{"case-one": true, "case-two": false}},
			{path: []any{"extras", "resTag"}, val: "res-only", want: map[string]bool{"case-one": true, "case-two": false}},
			{path: []any{"extras", "gradeTag"}, val: "grade-only", want: map[string]bool{"case-one": true, "case-two": false}},
			{path: []any{"extras", "stepTag"}, val: "step-only", want: map[string]bool{"case-one": true, "case-two": false}},
		} {
			assert.Equal(t, tc.want, readMatchedMap(map[string]any{
				"type": "condition",
				"query": map[string]any{
					"field":         map[string]any{"searchScope": "field", "owner": "", "path": tc.path, "type": "string"},
					"fieldOperator": "=",
					"value":         tc.val,
				},
			}), "unscoped path=%v", tc.path)
		}

		// Compound AND with unscoped step payload path plus text verifies role scoping cleanly.
		assert.Equal(t, map[string]bool{"case-one": true, "case-two": false}, readMatchedMap(map[string]any{
			"type": "group",
			"group": map[string]any{
				"logicalOperator": "AND",
				"children": []any{
					map[string]any{
						"type": "condition",
						"query": map[string]any{
							"field":         map[string]any{"searchScope": "field", "owner": "", "path": []any{"input", "stepPrompt"}, "type": "string"},
							"fieldOperator": "=",
							"value":         "step-input-val",
						},
					},
					map[string]any{
						"type":  "text",
						"query": map[string]any{"fieldOperator": "CONTAINS", "value": `"checking logs"`},
					},
				},
			},
		}))

		// Unscoped dynamic field with invalid regex returns ErrInvalidEvalQuery.
		_, badUnscopedErr := evals.GetRunViewJSON(ctx, db, runID, map[string]any{
			"type": "condition",
			"query": map[string]any{
				"field":         map[string]any{"searchScope": "field", "owner": "", "path": []any{"input", "stepPrompt"}, "type": "string"},
				"fieldOperator": "REGEXP",
				"value":         "[",
			},
		})
		require.ErrorIs(t, badUnscopedErr, evals.ErrInvalidEvalQuery)

		// Unquoted multi-word NOT CONTAINS inside AND preserves negation across cases.
		assert.Equal(t, map[string]bool{"case-one": false, "case-two": true}, readMatchedMap(map[string]any{
			"type": "group",
			"group": map[string]any{
				"logicalOperator": "AND",
				"children": []any{
					map[string]any{
						"type": "condition",
						"query": map[string]any{
							"field":         map[string]any{"name": "model", "searchScope": "field"},
							"fieldOperator": "=",
							"value":         "gpt-5",
						},
					},
					map[string]any{
						"type":  "text",
						"query": map[string]any{"fieldOperator": "NOT CONTAINS", "value": "checking logs"},
					},
				},
			},
		}))

		// Negated text predicates nested inside caseOnly queries must not leak res mask joins.
		assert.Equal(t, map[string]bool{"case-one": true, "case-two": false}, readMatchedMap(map[string]any{
			"type": "group",
			"group": map[string]any{
				"logicalOperator": "OR",
				"children": []any{
					map[string]any{
						"type": "condition",
						"query": map[string]any{
							"field":         map[string]any{"searchScope": "field", "owner": "", "path": []any{"input", "service"}, "type": "string"},
							"fieldOperator": "=",
							"value":         "checkout",
						},
					},
					map[string]any{
						"type":  "text",
						"query": map[string]any{"fieldOperator": "NOT CONTAINS", "value": "CoreDNS"},
					},
				},
			},
		}))
		assert.Equal(t, map[string]bool{"case-one": true, "case-two": false}, readMatchedMap(map[string]any{
			"type": "group",
			"group": map[string]any{
				"logicalOperator": "AND",
				"children": []any{
					map[string]any{
						"type": "group",
						"group": map[string]any{
							"logicalOperator": "OR",
							"children": []any{
								map[string]any{
									"type":  "text",
									"query": map[string]any{"fieldOperator": "NOT CONTAINS", "value": `"checking logs"`},
								},
								map[string]any{
									"type": "condition",
									"query": map[string]any{
										"field":         map[string]any{"searchScope": "field", "owner": "", "path": []any{"metadata", "service"}, "type": "string"},
										"fieldOperator": "=",
										"value":         "checkout",
									},
								},
							},
						},
					},
					map[string]any{
						"type":  "text",
						"query": map[string]any{"fieldOperator": "CONTAINS", "value": "pool"},
					},
				},
			},
		}))

		// Zero matching cases keeps all cases in view with matched=false.
		assert.Equal(t, map[string]bool{"case-one": false, "case-two": false}, readMatchedMap(map[string]any{
			"type":  "text",
			"query": map[string]any{"fieldOperator": "CONTAINS", "value": "no_such_case_needle"},
		}))

		// Invalid query fails with ErrInvalidEvalQuery even on a 0-case run.
		badCriteria := map[string]any{
			"type": "condition",
			"query": map[string]any{
				"field":         map[string]any{"name": "unknown.field", "searchScope": "field"},
				"fieldOperator": "=",
				"value":         "x",
			},
		}
		_, badJSONErr := evals.GetRunViewJSON(ctx, db, emptyID, badCriteria)
		require.ErrorIs(t, badJSONErr, evals.ErrInvalidEvalQuery)
		_, badArrowErr := evals.GetRunViewArrow(ctx, db, emptyID, badCriteria)
		require.ErrorIs(t, badArrowErr, evals.ErrInvalidEvalQuery)

		// Valid query on missing run returns ErrRunNotFound.
		_, missJSONErr := evals.GetRunViewJSON(ctx, db, "00000000-0000-0000-0000-000000000099", map[string]any{
			"type":  "text",
			"query": map[string]any{"fieldOperator": "CONTAINS", "value": "needle"},
		})
		require.ErrorIs(t, missJSONErr, evals.ErrRunNotFound)
		return nil
	}))
}

func TestGetRunViewGradePassedBoolean(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	runOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "grade-bool-view",
		Name:              "run-grade-bool",
		Source:            "harbor",
		SourceEvalID:      ptr("grade-bool-1"),
		ObservedTimestamp: 1_700_000_300_000_000_000,
		Results: []evals.ResultInput{
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("case-pass"), Ordinal: ptr(uint64(0)), Name: ptr("passing")},
				SourceResultID: ptr("res-pass"),
				Grades:         []evals.GradeInput{{Name: ptr("accuracy"), Passed: ptr(true)}},
			},
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("case-fail"), Ordinal: ptr(uint64(1)), Name: ptr("failing")},
				SourceResultID: ptr("res-fail"),
				Grades:         []evals.GradeInput{{Name: ptr("accuracy"), Passed: ptr(false)}},
			},
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("case-null"), Ordinal: ptr(uint64(2)), Name: ptr("ungraded")},
				SourceResultID: ptr("res-null"),
				Grades:         []evals.GradeInput{{Name: ptr("accuracy"), Passed: nil}},
			},
		},
	}, red)
	require.NoError(t, err)
	runID := ingest.FormatUUID(runOut.ExperimentID)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		readMatched := func(op, value string) map[string]bool {
			t.Helper()
			raw, jErr := evals.GetRunViewJSON(ctx, db, runID, map[string]any{
				"type": "condition",
				"query": map[string]any{
					"field":         map[string]any{"name": "grade.passed", "searchScope": "field"},
					"fieldOperator": op,
					"value":         value,
				},
			})
			require.NoError(t, jErr)
			var doc struct {
				Cases []struct {
					SourceCaseID string `json:"sourceCaseID"`
					Matched      bool   `json:"matched"`
				} `json:"cases"`
			}
			require.NoError(t, json.Unmarshal(raw, &doc))
			out := make(map[string]bool, len(doc.Cases))
			for _, c := range doc.Cases {
				out[c.SourceCaseID] = c.Matched
			}
			return out
		}

		assert.Equal(t, map[string]bool{"case-pass": true, "case-fail": false, "case-null": false}, readMatched("=", "true"))
		assert.Equal(t, map[string]bool{"case-pass": true, "case-fail": false, "case-null": false}, readMatched("=", "TRUE"))
		assert.Equal(t, map[string]bool{"case-pass": false, "case-fail": true, "case-null": false}, readMatched("=", "false"))
		assert.Equal(t, map[string]bool{"case-pass": false, "case-fail": true, "case-null": false}, readMatched("=", "False"))
		assert.Equal(t, map[string]bool{"case-pass": false, "case-fail": true, "case-null": false}, readMatched("!=", "true"))
		assert.Equal(t, map[string]bool{"case-pass": true, "case-fail": true, "case-null": false}, readMatched("IN", `["true","false"]`))
		assert.Equal(t, map[string]bool{"case-pass": false, "case-fail": false, "case-null": true}, readMatched("IS NULL", ""))

		_, badErr := evals.GetRunViewJSON(ctx, db, runID, map[string]any{
			"type": "condition",
			"query": map[string]any{
				"field":         map[string]any{"name": "grade.passed", "searchScope": "field"},
				"fieldOperator": "=",
				"value":         "maybe",
			},
		})
		require.ErrorIs(t, badErr, search.ErrInvalidQuery)
		require.ErrorIs(t, badErr, evals.ErrInvalidEvalQuery)
		return nil
	}))
}

func TestStepTreeRecursiveCTEEdgeCasesAcrossReads(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	// Exercise self-links, external orphans, descendants under orphans, cross-result isolation,
	// legacy un-normalized source_step_id parent pointers, and cyclic parent_step_id salvage.
	batch := evals.ExperimentBatch{
		Evaluation:        "step-tree-edge-cases",
		Name:              "cte-edge-cases",
		Source:            "harbor",
		SourceEvalID:      ptr("cte-edge-1"),
		ObservedTimestamp: 1_700_000_400_000_000_000,
		Results: []evals.ResultInput{
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("tree-case"), Ordinal: ptr(uint64(0))},
				SourceResultID: ptr("res-tree"),
				Steps: []evals.StepInput{
					{SourceStepID: ptr("self-step"), ParentStepID: ptr("self-step"), TurnStepID: ptr("self-step"), Ordinal: ptr(uint64(0)), Kind: ptr("tool"), Name: ptr("self_linked")},
					{SourceStepID: ptr("orphan-root"), ParentStepID: ptr("missing-external-parent"), Ordinal: ptr(uint64(1)), Kind: ptr("subtask"), Name: ptr("orphan_parent")},
					{SourceStepID: ptr("orphan-child"), ParentStepID: ptr("orphan-root"), Ordinal: ptr(uint64(2)), Kind: ptr("tool"), Name: ptr("under_orphan")},
					{SourceStepID: ptr("cyc-a"), ParentStepID: ptr("cyc-c"), Ordinal: ptr(uint64(3)), Kind: ptr("tool"), Name: ptr("cycle_a")},
					{SourceStepID: ptr("cyc-b"), ParentStepID: ptr("cyc-a"), Ordinal: ptr(uint64(4)), Kind: ptr("tool"), Name: ptr("cycle_b")},
					{SourceStepID: ptr("cyc-c"), ParentStepID: ptr("cyc-b"), Ordinal: ptr(uint64(5)), Kind: ptr("tool"), Name: ptr("cycle_c")},
					{SourceStepID: ptr("normal-root"), Ordinal: ptr(uint64(6)), Kind: ptr("subtask"), Name: ptr("normal_root")},
					{SourceStepID: ptr("normal-child"), ParentStepID: ptr("normal-root"), TurnStepID: ptr("turn-model"), Ordinal: ptr(uint64(7)), Kind: ptr("tool"), Name: ptr("normal_child")},
					{SourceStepID: ptr("turn-model"), Ordinal: ptr(uint64(8)), Kind: ptr("model"), Name: ptr("turn_model")},
				},
			},
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("isolated-case"), Ordinal: ptr(uint64(1))},
				SourceResultID: ptr("res-other"),
				Steps: []evals.StepInput{
					// Points to source_step_id belonging to res-tree, NOT res-other -> treated as orphan at depth 0.
					{SourceStepID: ptr("other-step"), ParentStepID: ptr("normal-root"), Ordinal: ptr(uint64(0)), Kind: ptr("tool"), Name: ptr("cross_result_orphan")},
				},
			},
		},
	}

	out, err := evals.IngestExperiment(ctx, st, batch, red)
	require.NoError(t, err)
	runID := ingest.FormatUUID(out.ExperimentID)

	// Rewrite normal-child in DuckDB to store un-normalized source_step_id strings in parent_step_id
	// and turn_step_id to verify the SQL CTEs resolve legacy un-normalized pointers cleanly as well.
	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		_, uErr := db.ExecContext(ctx, `
			update eval_step_rows
			set parent_step_id = 'normal-root',
			    turn_step_id = 'turn-model'
			where experiment_id = $1::uuid and source_step_id = 'normal-child'
		`, runID)
		return uErr
	}))

	detail, err := evals.GetRun(ctx, st, runID)
	require.NoError(t, err)
	require.Len(t, detail.Cases, 2)

	resTreeSteps := detail.Cases[0].Results[0].Steps
	require.Len(t, resTreeSteps, 9, "cyclic steps must be salvaged and zero steps dropped")

	// Normal roots and orphans sort first in DFS order (self-step, orphan-root -> orphan-child, normal-root -> normal-child, turn-model),
	// followed by salvaged cycle (cyc-a -> cyc-b -> cyc-c).
	wantOrder := []struct {
		src        string
		depth      int
		childCount int
	}{
		{"self-step", 0, 0},
		{"orphan-root", 0, 1},
		{"orphan-child", 1, 0},
		{"normal-root", 0, 1},
		{"normal-child", 1, 0},
		{"turn-model", 0, 0},
		{"cyc-a", 0, 1},
		{"cyc-b", 1, 1},
		{"cyc-c", 2, 0},
	}
	for i, w := range wantOrder {
		assert.Equal(t, w.src, *resTreeSteps[i].SourceStepID, "index %d sourceStepID", i)
		assert.Equal(t, w.depth, resTreeSteps[i].Depth, "index %d depth", i)
		assert.Equal(t, w.childCount, resTreeSteps[i].ChildCount, "index %d childCount", i)
	}
	assert.Nil(t, resTreeSteps[0].ParentStepID, "self-parenting must normalize to NULL")
	assert.Nil(t, resTreeSteps[0].TurnStepID, "self-turn linking must normalize to NULL")
	require.NotNil(t, resTreeSteps[1].ParentStepID)
	assert.Equal(t, "missing-external-parent", *resTreeSteps[1].ParentStepID, "orphan parent ID stays inspectable while depth=0")
	require.NotNil(t, resTreeSteps[2].ParentStepID)
	assert.Equal(t, resTreeSteps[1].ID, *resTreeSteps[2].ParentStepID)
	require.NotNil(t, resTreeSteps[4].ParentStepID)
	assert.Equal(t, resTreeSteps[3].ID, *resTreeSteps[4].ParentStepID, "legacy source_step_id parent resolves to canonical UUID")
	require.NotNil(t, resTreeSteps[4].TurnStepID)
	assert.Equal(t, resTreeSteps[5].ID, *resTreeSteps[4].TurnStepID, "legacy source_step_id turn resolves to canonical UUID")

	// Verify cross-result orphan stays depth 0 and preserves raw ref.
	otherSteps := detail.Cases[1].Results[0].Steps
	require.Len(t, otherSteps, 1)
	assert.Equal(t, 0, otherSteps[0].Depth)
	assert.Equal(t, 0, otherSteps[0].ChildCount)
	require.NotNil(t, otherSteps[0].ParentStepID)
	assert.Equal(t, "normal-root", *otherSteps[0].ParentStepID)

	// Verify GetCaseArrow types/values and GetCaseJSON + GetStepJSON parity.
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		caseArrow, aErr := evals.GetCaseArrow(ctx, db, []string{runID}, "tree-case")
		require.NoError(t, aErr)
		defer caseArrow.Close()
		rec := readArrowSingleBatch(t, caseArrow)
		stepsCol := rec.Column(rec.Schema().FieldIndices("steps")[0]).(*array.List).ListValues().(*array.Struct)
		stType := stepsCol.DataType().(*arrow.StructType)
		idIdx := stType.FieldIndices("id")[0]
		parentIdx := stType.FieldIndices("parentStepID")[0]
		turnIdx := stType.FieldIndices("turnStepID")[0]
		depthIdx := stType.FieldIndices("depth")[0]
		childCountIdx := stType.FieldIndices("childCount")[0]

		idArr := stepsCol.Field(idIdx).(*array.String)
		parentArr := stepsCol.Field(parentIdx).(*array.String)
		turnArr := stepsCol.Field(turnIdx).(*array.String)
		depthArr := stepsCol.Field(depthIdx).(*array.Uint32)
		childCountArr := stepsCol.Field(childCountIdx).(*array.Int64)

		require.Equal(t, len(resTreeSteps), stepsCol.Len())
		for i, expected := range resTreeSteps {
			assert.Equal(t, expected.ID, idArr.Value(i))
			if expected.ParentStepID == nil {
				assert.True(t, parentArr.IsNull(i), "row %d parentStepID should be null", i)
			} else {
				require.False(t, parentArr.IsNull(i), "row %d parentStepID should be non-null", i)
				assert.Equal(t, *expected.ParentStepID, parentArr.Value(i))
			}
			if expected.TurnStepID == nil {
				assert.True(t, turnArr.IsNull(i), "row %d turnStepID should be null", i)
			} else {
				require.False(t, turnArr.IsNull(i), "row %d turnStepID should be non-null", i)
				assert.Equal(t, *expected.TurnStepID, turnArr.Value(i))
			}
			assert.Equal(t, uint32(expected.Depth), depthArr.Value(i))
			assert.Equal(t, int64(expected.ChildCount), childCountArr.Value(i))
		}

		// Legacy un-normalized normal-child GetStepJSON must also resolve parentStepID and turnStepID to canonical UUIDs.
		stepJSON, sErr := evals.GetStepJSON(ctx, db, runID, resTreeSteps[4].ID)
		require.NoError(t, sErr)
		var stepDoc map[string]any
		require.NoError(t, json.Unmarshal(stepJSON, &stepDoc))
		assert.Equal(t, resTreeSteps[3].ID, stepDoc["parentStepID"])
		assert.Equal(t, resTreeSteps[5].ID, stepDoc["turnStepID"])

		// Self-step GetStepJSON must normalize self-links to null.
		selfJSON, sjErr := evals.GetStepJSON(ctx, db, runID, resTreeSteps[0].ID)
		require.NoError(t, sjErr)
		var selfDoc map[string]any
		require.NoError(t, json.Unmarshal(selfJSON, &selfDoc))
		assert.Nil(t, selfDoc["parentStepID"])
		assert.Nil(t, selfDoc["turnStepID"])
		return nil
	}))
}

func TestRunSummaryRollupsPassAtKAndStoredVsComputed(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	// 1. Uniform k=3 run with stored cost=0.0 and duration=5000 overriding computed trial values.
	uniformOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "rollup-bench",
		Name:              "uniform-k3",
		Source:            "harbor",
		SourceEvalID:      ptr("uniform-1"),
		Model:             ptr("claude-sonnet-4"),
		ObservedTimestamp: 1_700_000_500_000_000_000,
		Duration:          ptr(uint64(5_000_000_000)),
		Cost:              ptr(0.0),
		CostCurrency:      ptr("USD"),
		Results: []evals.ResultInput{
			// Case 1: 3/3 pass
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("case-a"), Ordinal: ptr(uint64(0))},
				RepeatIndex:  ptr(uint64(0)),
				Status:       ptr("passed"),
				Duration:     ptr(uint64(1_000_000_000)),
				Cost:         ptr(0.04),
				CostCurrency: ptr("USD"),
				Grades:       []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(true), Score: ptr(1.0)}},
			},
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("case-a"), Ordinal: ptr(uint64(0))},
				RepeatIndex:  ptr(uint64(1)),
				Status:       ptr("passed"),
				Duration:     ptr(uint64(1_000_000_000)),
				Cost:         ptr(0.04),
				CostCurrency: ptr("USD"),
				Grades:       []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(true), Score: ptr(1.0)}},
			},
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("case-a"), Ordinal: ptr(uint64(0))},
				RepeatIndex:  ptr(uint64(2)),
				Status:       ptr("passed"),
				Duration:     ptr(uint64(1_000_000_000)),
				Cost:         ptr(0.04),
				CostCurrency: ptr("USD"),
				Grades:       []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(true), Score: ptr(1.0)}},
			},
			// Case 2: 2/3 pass, 1/3 fail
			{
				Case:        evals.CaseInput{SourceCaseID: ptr("case-b"), Ordinal: ptr(uint64(1))},
				RepeatIndex: ptr(uint64(0)),
				Status:      ptr("passed"),
				Grades:      []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(true), Score: ptr(1.0)}},
			},
			{
				Case:        evals.CaseInput{SourceCaseID: ptr("case-b"), Ordinal: ptr(uint64(1))},
				RepeatIndex: ptr(uint64(1)),
				Status:      ptr("passed"),
				Grades:      []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(true), Score: ptr(1.0)}},
			},
			{
				Case:        evals.CaseInput{SourceCaseID: ptr("case-b"), Ordinal: ptr(uint64(1))},
				RepeatIndex: ptr(uint64(2)),
				Status:      ptr("failed"),
				Grades:      []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(false), Score: ptr(0.0)}},
			},
			// Case 3: 0/3 pass
			{
				Case:        evals.CaseInput{SourceCaseID: ptr("case-c"), Ordinal: ptr(uint64(2))},
				RepeatIndex: ptr(uint64(0)),
				Status:      ptr("failed"),
				Grades:      []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(false), Score: ptr(0.0)}},
			},
			{
				Case:        evals.CaseInput{SourceCaseID: ptr("case-c"), Ordinal: ptr(uint64(2))},
				RepeatIndex: ptr(uint64(1)),
				Status:      ptr("failed"),
				Grades:      []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(false), Score: ptr(0.0)}},
			},
			{
				Case:        evals.CaseInput{SourceCaseID: ptr("case-c"), Ordinal: ptr(uint64(2))},
				RepeatIndex: ptr(uint64(2)),
				Status:      ptr("failed"),
				Grades:      []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(false), Score: ptr(0.0)}},
			},
		},
	}, red)
	require.NoError(t, err)
	uniformID := ingest.FormatUUID(uniformOut.ExperimentID)

	// 2. Partial k=1..3 run with errored trial, ungraded trial, unrun planned case, and computed cost/duration.
	partialOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "rollup-bench",
		Name:              "partial-k1-3",
		Source:            "harbor",
		SourceEvalID:      ptr("partial-1"),
		Model:             ptr("gpt-5"),
		ObservedTimestamp: 1_700_000_400_000_000_000,
		Cases: []evals.CaseInput{
			{SourceCaseID: ptr("case-unrun"), Ordinal: ptr(uint64(3)), Name: ptr("unrun-case")},
		},
		Results: []evals.ResultInput{
			// Case 1: 3 repeats, all pass
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("case-a"), Ordinal: ptr(uint64(0))},
				RepeatIndex:  ptr(uint64(0)),
				Status:       ptr("passed"),
				Duration:     ptr(uint64(2_000_000_000)),
				Cost:         ptr(0.10),
				CostCurrency: ptr("USD"),
				Grades:       []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(true), Score: ptr(1.0)}},
			},
			{
				Case:        evals.CaseInput{SourceCaseID: ptr("case-a"), Ordinal: ptr(uint64(0))},
				RepeatIndex: ptr(uint64(1)),
				Status:      ptr("passed"),
				Duration:    ptr(uint64(2_000_000_000)),
				Cost:        ptr(0.10),
				Grades:      []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(true), Score: ptr(1.0)}},
			},
			{
				Case:        evals.CaseInput{SourceCaseID: ptr("case-a"), Ordinal: ptr(uint64(0))},
				RepeatIndex: ptr(uint64(2)),
				Status:      ptr("passed"),
				Duration:    ptr(uint64(2_000_000_000)),
				Cost:        ptr(0.10),
				Grades:      []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(true), Score: ptr(1.0)}},
			},
			// Case 2: 2 repeats: 1 pass + 1 errored timeout (no grade)
			{
				Case:        evals.CaseInput{SourceCaseID: ptr("case-b"), Ordinal: ptr(uint64(1))},
				RepeatIndex: ptr(uint64(0)),
				Status:      ptr("passed"),
				Duration:    ptr(uint64(3_000_000_000)),
				Cost:        ptr(0.15),
				Grades:      []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(true), Score: ptr(1.0)}},
			},
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("case-b"), Ordinal: ptr(uint64(1))},
				RepeatIndex:  ptr(uint64(1)),
				Status:       ptr("error"),
				ErrorMessage: ptr("timeout"),
				Duration:     ptr(uint64(4_000_000_000)),
			},
			// Case 3: 1 ungraded repeat (status=completed, passed=nil)
			{
				Case:        evals.CaseInput{SourceCaseID: ptr("case-ungraded"), Ordinal: ptr(uint64(2))},
				RepeatIndex: ptr(uint64(0)),
				Status:      ptr("completed"),
				Grades:      []evals.GradeInput{{Name: ptr("acc"), Passed: nil, Score: ptr(0.5)}},
			},
		},
	}, red)
	require.NoError(t, err)
	partialID := ingest.FormatUUID(partialOut.ExperimentID)

	// 3. Single repeat (k=1) with an unrun case and mixed currencies (computed cost must be null / 'none').
	singleOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "rollup-bench",
		Name:              "single-mixed-currency",
		Source:            "harbor",
		SourceEvalID:      ptr("single-1"),
		ObservedTimestamp: 1_700_000_300_000_000_000,
		Cases: []evals.CaseInput{
			{SourceCaseID: ptr("case-unrun"), Ordinal: ptr(uint64(2))},
		},
		Results: []evals.ResultInput{
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("case-a"), Ordinal: ptr(uint64(0))},
				Status:       ptr("passed"),
				Cost:         ptr(0.10),
				CostCurrency: ptr("USD"),
				Grades:       []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(true)}},
			},
			{
				Case:         evals.CaseInput{SourceCaseID: ptr("case-b"), Ordinal: ptr(uint64(1))},
				Status:       ptr("failed"),
				Cost:         ptr(0.20),
				CostCurrency: ptr("EUR"),
				Grades:       []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(false)}},
			},
		},
	}, red)
	require.NoError(t, err)
	singleID := ingest.FormatUUID(singleOut.ExperimentID)

	// 4. Summary-only run with boolean passed=true vs passed=nil.
	summaryPassOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "rollup-bench",
		Name:              "summary-pass",
		Source:            "parquet",
		SourceEvalID:      ptr("sum-pass"),
		ObservedTimestamp: 1_700_000_200_000_000_000,
		SummaryGrades:     []evals.GradeInput{{Name: ptr("acc"), Passed: ptr(true), Score: ptr(1.0)}},
	}, red)
	require.NoError(t, err)
	summaryPassID := ingest.FormatUUID(summaryPassOut.ExperimentID)

	summaryScoreOnlyOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "rollup-bench",
		Name:              "summary-score-only",
		Source:            "parquet",
		SourceEvalID:      ptr("sum-score"),
		ObservedTimestamp: 1_700_000_100_000_000_000,
		SummaryGrades:     []evals.GradeInput{{Name: ptr("acc"), Passed: nil, Score: ptr(0.8)}},
	}, red)
	require.NoError(t, err)
	summaryScoreOnlyID := ingest.FormatUUID(summaryScoreOnlyOut.ExperimentID)

	// Verify ListRuns / GetRun (read.go).
	listed, err := evals.ListRuns(ctx, st, evals.ListRunsOptions{Datasets: []string{"rollup-bench"}})
	require.NoError(t, err)
	require.Len(t, listed, 5)
	assert.Equal(t, uniformID, listed[0].ID)
	assert.Equal(t, "uniform", listed[0].RepeatScope)
	assert.Equal(t, "stored", listed[0].CostSource)
	assert.Equal(t, "stored", listed[0].DurationSource)
	require.NotNil(t, listed[0].PassAt1)
	assert.InDelta(t, 5.0/9.0, *listed[0].PassAt1, 1e-6)
	require.NotNil(t, listed[0].PassPowK)
	assert.InDelta(t, 1.0/3.0, *listed[0].PassPowK, 1e-6)
	require.NotNil(t, listed[0].PassAtK)
	assert.InDelta(t, 2.0/3.0, *listed[0].PassAtK, 1e-6)

	assert.Equal(t, partialID, listed[1].ID)
	assert.Equal(t, "partial", listed[1].RepeatScope)
	assert.Nil(t, listed[1].RepeatCount)
	require.NotNil(t, listed[1].MinRepeats)
	assert.Equal(t, 1, *listed[1].MinRepeats)
	require.NotNil(t, listed[1].MaxRepeats)
	assert.Equal(t, 3, *listed[1].MaxRepeats)
	assert.Equal(t, 2, listed[1].GradedCaseCount)
	assert.Equal(t, 1, listed[1].UngradedCaseCount)
	assert.Equal(t, 1, listed[1].UnrunCaseCount)
	assert.Equal(t, 4, listed[1].GradedResultCount)
	assert.Equal(t, 1, listed[1].UngradedResultCount)
	assert.Equal(t, 1, listed[1].ErrorResultCount)
	assert.Equal(t, "computed", listed[1].CostSource)
	assert.Equal(t, "computed", listed[1].DurationSource)
	require.NotNil(t, listed[1].PassRate)
	assert.InDelta(t, 0.25, *listed[1].PassRate, 1e-6)
	require.NotNil(t, listed[1].PassAt1)
	assert.InDelta(t, 0.75, *listed[1].PassAt1, 1e-6)
	require.NotNil(t, listed[1].PassPowK)
	assert.InDelta(t, 0.5, *listed[1].PassPowK, 1e-6)
	require.NotNil(t, listed[1].PassAtK)
	assert.InDelta(t, 1.0, *listed[1].PassAtK, 1e-6)

	assert.Equal(t, singleID, listed[2].ID)
	assert.Equal(t, "single", listed[2].RepeatScope)
	assert.Equal(t, "none", listed[2].CostSource)
	assert.Nil(t, listed[2].Cost)
	assert.Nil(t, listed[2].ComputedCost)
	assert.Equal(t, "none", listed[2].DurationSource)

	assert.Equal(t, summaryPassID, listed[3].ID)
	assert.Equal(t, "summary", listed[3].RepeatScope)
	require.NotNil(t, listed[3].PassAt1)
	assert.InDelta(t, 1.0, *listed[3].PassAt1, 1e-6)

	assert.Equal(t, summaryScoreOnlyID, listed[4].ID)
	assert.Equal(t, "none", listed[4].RepeatScope)
	assert.Nil(t, listed[4].PassAt1)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		// Verify SearchRunSummariesJSON + Arrow + GetRunViewJSON parity.
		raw, jErr := evals.SearchRunSummariesJSON(ctx, db, evals.SearchRunSummariesOptions{
			Datasets: []string{"rollup-bench"},
			Options:  search.ResultOptions{Sort: &search.Sort{Field: "passAt1", Direction: "desc"}},
		})
		require.NoError(t, jErr)
		var docs []map[string]any
		require.NoError(t, json.Unmarshal(raw, &docs))
		require.Len(t, docs, 5)
		// Descending passAt1 puts summary-pass (1.0) first, partial (0.75) second, uniform (5/9) third, single (0.5) fourth, score-only (null) last.
		assert.Equal(t, summaryPassID, docs[0]["id"])
		assert.Equal(t, partialID, docs[1]["id"])
		assert.Equal(t, uniformID, docs[2]["id"])
		assert.Equal(t, singleID, docs[3]["id"])
		assert.Equal(t, summaryScoreOnlyID, docs[4]["id"])

		assert.InDelta(t, 0.0, docs[2]["storedCost"], 1e-9)
		assert.InDelta(t, 0.12, docs[2]["computedCost"], 1e-9)
		assert.Equal(t, "stored", docs[2]["costSource"])
		assert.Equal(t, "5000000000", docs[2]["storedDuration"])
		assert.Equal(t, "3000000000", docs[2]["computedDuration"])
		assert.Equal(t, "stored", docs[2]["durationSource"])

		assert.Nil(t, docs[1]["storedCost"])
		assert.InDelta(t, 0.45, docs[1]["computedCost"], 1e-9)
		assert.Equal(t, "computed", docs[1]["costSource"])
		assert.Equal(t, "13000000000", docs[1]["computedDuration"])
		assert.Equal(t, "computed", docs[1]["durationSource"])

		// Verify GetRunViewJSON preserves identical summary fields on run.
		viewRaw, vErr := evals.GetRunViewJSON(ctx, db, partialID, nil)
		require.NoError(t, vErr)
		var viewDoc struct {
			Run map[string]any `json:"run"`
		}
		require.NoError(t, json.Unmarshal(viewRaw, &viewDoc))
		assert.Equal(t, "partial", viewDoc.Run["repeatScope"])
		assert.InDelta(t, 0.75, viewDoc.Run["passAt1"], 1e-6)
		assert.InDelta(t, 0.5, viewDoc.Run["passPowK"], 1e-6)
		assert.InDelta(t, 1.0, viewDoc.Run["passAtK"], 1e-6)
		assert.InDelta(t, 0.25, viewDoc.Run["passRate"], 1e-6)

		// Verify empty SearchRunSummariesArrow keeps all 18 new schema fields in 0-row Arrow batch.
		emptyRes, eErr := evals.SearchRunSummariesArrow(ctx, db, evals.SearchRunSummariesOptions{
			Datasets: []string{"nonexistent-dataset"},
		})
		require.NoError(t, eErr)
		defer emptyRes.Close()
		assert.Zero(t, emptyRes.NumRows())
		var buf bytes.Buffer
		require.NoError(t, emptyRes.Write(ctx, &buf))
		rdr, rErr := ipc.NewReader(bytes.NewReader(buf.Bytes()))
		require.NoError(t, rErr)
		defer rdr.Release()
		for _, field := range []string{
			"passAt1", "passPowK", "passAtK",
			"minRepeats", "maxRepeats", "repeatScope",
			"gradedCaseCount", "ungradedCaseCount", "unrunCaseCount",
			"gradedResultCount", "ungradedResultCount", "errorResultCount",
			"storedCost", "computedCost", "costSource",
			"storedDuration", "computedDuration", "durationSource",
		} {
			assert.NotEmpty(t, rdr.Schema().FieldIndices(field), "missing Arrow schema field %s", field)
		}
		return nil
	}))
}

func TestHarborReasoningEffortExtractionFromConfig(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	jobOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "harbor-reasoning-bench",
		Name:              "qwen-medium-job",
		Source:            "harbor",
		SourceEvalID:      ptr("job-agents-kwargs"),
		Model:             ptr("opencode-go/qwen3.8-flash"),
		Agent:             ptr("opencode"),
		ObservedTimestamp: 1_700_000_300_000_000_000,
		Config: evals.MapValue(map[string]evals.Value{
			"agents": evals.ArrayValue(
				evals.MapValue(map[string]evals.Value{
					"name":       evals.StringValue("opencode"),
					"model_name": evals.StringValue("opencode-go/qwen3.8-flash"),
					"kwargs": evals.MapValue(map[string]evals.Value{
						"reasoning_effort": evals.StringValue("medium"),
					}),
				}),
			),
		}),
	}, red)
	require.NoError(t, err)
	jobID := ingest.FormatUUID(jobOut.ExperimentID)

	trialOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "harbor-reasoning-bench",
		Name:              "qwen-high-trial",
		Source:            "harbor",
		SourceEvalID:      ptr("trial-agent-kwargs"),
		Model:             ptr("opencode-go/qwen3.8-flash"),
		Agent:             ptr("opencode"),
		ObservedTimestamp: 1_700_000_200_000_000_000,
		Config: evals.MapValue(map[string]evals.Value{
			"agent": evals.MapValue(map[string]evals.Value{
				"kwargs": evals.MapValue(map[string]evals.Value{
					"reasoning_effort": evals.StringValue("high"),
				}),
			}),
		}),
	}, red)
	require.NoError(t, err)
	trialID := ingest.FormatUUID(trialOut.ExperimentID)

	emptyAgentsOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "harbor-reasoning-bench",
		Name:              "empty-agents-array",
		Source:            "harbor",
		SourceEvalID:      ptr("job-empty-agents"),
		ObservedTimestamp: 1_700_000_100_000_000_000,
		Config: evals.MapValue(map[string]evals.Value{
			"agents": evals.ArrayValue(),
		}),
	}, red)
	require.NoError(t, err)
	emptyID := ingest.FormatUUID(emptyAgentsOut.ExperimentID)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		sumJSON, sErr := evals.SearchRunSummariesJSON(ctx, db, evals.SearchRunSummariesOptions{})
		require.NoError(t, sErr)
		var docs []struct {
			ID              string  `json:"id"`
			ReasoningEffort *string `json:"reasoningEffort"`
		}
		require.NoError(t, json.Unmarshal(sumJSON, &docs))
		require.Len(t, docs, 3)

		byID := make(map[string]*string, len(docs))
		for _, doc := range docs {
			byID[doc.ID] = doc.ReasoningEffort
		}
		require.NotNil(t, byID[jobID])
		assert.Equal(t, "medium", *byID[jobID])
		require.NotNil(t, byID[trialID])
		assert.Equal(t, "high", *byID[trialID])
		assert.Nil(t, byID[emptyID])

		for id, want := range map[string]string{jobID: "medium", trialID: "high"} {
			viewJSON, vErr := evals.GetRunViewJSON(ctx, db, id, nil)
			require.NoError(t, vErr)
			var view struct {
				Run struct {
					ReasoningEffort *string `json:"reasoningEffort"`
				} `json:"run"`
			}
			require.NoError(t, json.Unmarshal(viewJSON, &view))
			require.NotNil(t, view.Run.ReasoningEffort)
			assert.Equal(t, want, *view.Run.ReasoningEffort)
		}
		return nil
	}))
}

func TestTurnRollupsTurnCountAndTurnMaskParity(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	batch := evals.ExperimentBatch{
		Evaluation:        "turn-rollup-bench",
		Name:              "turn-mask-coverage",
		Source:            "harbor",
		SourceEvalID:      ptr("turn-mask-eval"),
		ObservedTimestamp: 1_700_000_600_000_000_000,
		Results: []evals.ResultInput{
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("all-mask-codes"), Ordinal: ptr(uint64(0))},
				SourceResultID: ptr("res-mask"),
				Status:         ptr("failed"),
				Steps: []evals.StepInput{
					// Turn 0 ('a'): standalone model step, 0 tools.
					{SourceStepID: ptr("m-alone"), Ordinal: ptr(uint64(0)), Kind: ptr("model"), Name: ptr("gpt-5"), Status: ptr("ok")},
					// Turn 1 ('t'): model + 1 ok tool via turn_step_id.
					{SourceStepID: ptr("m-single"), Ordinal: ptr(uint64(1)), Kind: ptr("model"), Name: ptr("gpt-5"), Status: ptr("ok")},
					{SourceStepID: ptr("t-single"), TurnStepID: ptr("m-single"), Ordinal: ptr(uint64(2)), Kind: ptr("tool"), Name: ptr("bash"), Status: ptr("ok")},
					// Turn 2 ('m'): model + 2 ok tools via turn_step_id.
					{SourceStepID: ptr("m-multi"), Ordinal: ptr(uint64(3)), Kind: ptr("model"), Name: ptr("gpt-5"), Status: ptr("ok")},
					{SourceStepID: ptr("t-multi-1"), TurnStepID: ptr("m-multi"), Ordinal: ptr(uint64(4)), Kind: ptr("tool"), Name: ptr("read"), Status: ptr("ok")},
					{SourceStepID: ptr("t-multi-2"), TurnStepID: ptr("m-multi"), Ordinal: ptr(uint64(5)), Kind: ptr("tool"), Name: ptr("grep"), Status: ptr("ok")},
					// Turn 3 ('E'): ok model + ok tool + failed observation via turn_step_id.
					{SourceStepID: ptr("m-err-child"), Ordinal: ptr(uint64(6)), Kind: ptr("model"), Name: ptr("gpt-5"), Status: ptr("ok")},
					{SourceStepID: ptr("t-ok-in-err"), TurnStepID: ptr("m-err-child"), Ordinal: ptr(uint64(7)), Kind: ptr("tool"), Name: ptr("delegate"), Status: ptr("ok")},
					{SourceStepID: ptr("obs-err"), TurnStepID: ptr("m-err-child"), Ordinal: ptr(uint64(8)), Kind: ptr("observation"), Name: ptr("env"), Status: ptr("error"), ErrorMessage: ptr("boom")},
					// Nested child inside t-ok-in-err still gets its own turn ('o') without falsely marking 'E' on turn 3 via containment alone,
					// wait: turn 3 is already 'E' because obs-err is attached via turn_step_id; let's also cover 's' -> 't' separately!
					{SourceStepID: ptr("m-sub-parent"), Ordinal: ptr(uint64(9)), Kind: ptr("model"), Name: ptr("gpt-5"), Status: ptr("ok")},
					{SourceStepID: ptr("t-sub-container"), TurnStepID: ptr("m-sub-parent"), Ordinal: ptr(uint64(10)), Kind: ptr("tool"), Name: ptr("subagent"), Status: ptr("ok")},
					// Turn 5 ('t'): subagent inner turn nested inside t-sub-container via parent_step_id.
					{SourceStepID: ptr("m-sub-inner"), ParentStepID: ptr("t-sub-container"), Ordinal: ptr(uint64(11)), Kind: ptr("model"), Name: ptr("gpt-5-mini"), Status: ptr("ok")},
					{SourceStepID: ptr("t-sub-inner"), ParentStepID: ptr("t-sub-container"), TurnStepID: ptr("m-sub-inner"), Ordinal: ptr(uint64(12)), Kind: ptr("tool"), Name: ptr("promql"), Status: ptr("ok")},
					// Turn 6 ('E'): standalone model step with error.
					{SourceStepID: ptr("m-self-err"), Ordinal: ptr(uint64(13)), Kind: ptr("model"), Name: ptr("gpt-5"), Status: ptr("failed")},
					// Turn 7 ('o'): standalone non-model step.
					{SourceStepID: ptr("obs-alone"), Ordinal: ptr(uint64(14)), Kind: ptr("observation"), Name: ptr("final_note"), Status: ptr("ok")},
				},
			},
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("empty-steps-case"), Ordinal: ptr(uint64(1))},
				SourceResultID: ptr("res-empty"),
				Status:         ptr("passed"),
			},
		},
	}

	out, err := evals.IngestExperiment(ctx, st, batch, red)
	require.NoError(t, err)
	runID := ingest.FormatUUID(out.ExperimentID)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		viewJSON, vjErr := evals.GetRunViewJSON(ctx, db, runID, nil)
		require.NoError(t, vjErr)
		var viewDoc struct {
			Results []struct {
				SourceResultID string `json:"sourceResultID"`
				TurnCount      int64  `json:"turnCount"`
				TurnMask       string `json:"turnMask"`
			} `json:"results"`
		}
		require.NoError(t, json.Unmarshal(viewJSON, &viewDoc))
		require.Len(t, viewDoc.Results, 2)
		bySrc := map[string]struct {
			cnt  int64
			mask string
		}{}
		for _, r := range viewDoc.Results {
			bySrc[r.SourceResultID] = struct {
				cnt  int64
				mask string
			}{cnt: r.TurnCount, mask: r.TurnMask}
		}
		assert.Equal(t, int64(8), bySrc["res-mask"].cnt)
		assert.Equal(t, "atmEstEo", bySrc["res-mask"].mask)
		assert.Equal(t, int64(0), bySrc["res-empty"].cnt)
		assert.Equal(t, "", bySrc["res-empty"].mask)

		viewArrow, vaErr := evals.GetRunViewArrow(ctx, db, runID, nil)
		require.NoError(t, vaErr)
		defer viewArrow.Close()
		vRec := readArrowSingleBatch(t, viewArrow)
		resStruct := vRec.Column(vRec.Schema().FieldIndices("results")[0]).(*array.List).ListValues().(*array.Struct)
		resType := resStruct.DataType().(*arrow.StructType)
		srcResCol := resStruct.Field(resType.FieldIndices("sourceResultID")[0]).(*array.String)
		tcCol := resStruct.Field(resType.FieldIndices("turnCount")[0]).(*array.Int64)
		tmCol := resStruct.Field(resType.FieldIndices("turnMask")[0]).(*array.String)
		require.Equal(t, 2, resStruct.Len())
		arrowBySrc := map[string]struct {
			cnt  int64
			mask string
		}{}
		for i := range resStruct.Len() {
			arrowBySrc[srcResCol.Value(i)] = struct {
				cnt  int64
				mask string
			}{cnt: tcCol.Value(i), mask: tmCol.Value(i)}
		}
		assert.Equal(t, int64(8), arrowBySrc["res-mask"].cnt)
		assert.Equal(t, "atmEstEo", arrowBySrc["res-mask"].mask)
		assert.Equal(t, int64(0), arrowBySrc["res-empty"].cnt)
		assert.Equal(t, "", arrowBySrc["res-empty"].mask)

		stepsCol := vRec.Column(vRec.Schema().FieldIndices("steps")[0]).(*array.List).ListValues().(*array.Struct)
		stepsType := stepsCol.DataType().(*arrow.StructType)
		require.NotEmpty(t, stepsType.FieldIndices("turnStepID"))

		caseJSON, cjErr := evals.GetCaseJSON(ctx, db, []string{runID}, "all-mask-codes")
		require.NoError(t, cjErr)
		var caseDoc struct {
			Results []struct {
				TurnCount int64  `json:"turnCount"`
				TurnMask  string `json:"turnMask"`
			} `json:"results"`
			Steps []evals.StepDetail `json:"steps"`
		}
		require.NoError(t, json.Unmarshal(caseJSON, &caseDoc))
		require.Len(t, caseDoc.Results, 1)
		assert.Equal(t, int64(8), caseDoc.Results[0].TurnCount)
		assert.Equal(t, "atmEstEo", caseDoc.Results[0].TurnMask)
		require.Len(t, caseDoc.Steps, 15)

		caseArrow, caErr := evals.GetCaseArrow(ctx, db, []string{runID}, "all-mask-codes")
		require.NoError(t, caErr)
		defer caseArrow.Close()
		cRec := readArrowSingleBatch(t, caseArrow)
		cResStruct := cRec.Column(cRec.Schema().FieldIndices("results")[0]).(*array.List).ListValues().(*array.Struct)
		cResType := cResStruct.DataType().(*arrow.StructType)
		assert.Equal(t, int64(8), cResStruct.Field(cResType.FieldIndices("turnCount")[0]).(*array.Int64).Value(0))
		assert.Equal(t, "atmEstEo", cResStruct.Field(cResType.FieldIndices("turnMask")[0]).(*array.String).Value(0))
		return nil
	}))
}

func TestGetCaseProjectsToolInputPreviewOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	batch := evals.ExperimentBatch{
		Evaluation:        "orca-preview",
		Name:              "preview-run",
		Source:            "harbor",
		SourceEvalID:      ptr("job-preview"),
		ObservedTimestamp: 1_700_000_000_000_000_000,
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("case-preview"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("Preview Case"),
					Input:        evals.StringValue("Investigate"),
				},
				SourceResultID: ptr("res-preview"),
				Status:         ptr("passed"),
				Steps: []evals.StepInput{
					{
						SourceStepID: ptr("m-1"),
						Ordinal:      ptr(uint64(0)),
						Kind:         ptr("model"),
						Name:         ptr("gpt-5"),
						Input: evals.MapValue(map[string]evals.Value{
							"prompt": evals.StringValue("full model conversation history that should stay null in case steps"),
						}),
					},
					{
						SourceStepID: ptr("t-1"),
						TurnStepID:   ptr("m-1"),
						Ordinal:      ptr(uint64(1)),
						Kind:         ptr("TOOL"),
						Name:         ptr("bash"),
						Input: evals.MapValue(map[string]evals.Value{
							"command": evals.StringValue("otel-desktop-viewer stats"),
						}),
					},
					{
						SourceStepID: ptr("t-empty"),
						TurnStepID:   ptr("m-1"),
						Ordinal:      ptr(uint64(2)),
						Kind:         ptr("tool"),
						Name:         ptr("pwd"),
						Input:        evals.NullValue(),
					},
				},
			},
		},
	}
	out, inErr := evals.IngestExperiment(ctx, st, batch, red)
	require.NoError(t, inErr)
	runID := ingest.FormatUUID(out.ExperimentID)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var expectedPreview string
		err := db.QueryRowContext(ctx, `select native_body_preview(p.input) from eval_step_rows s join eval_step_payloads p on p.experiment_id = s.experiment_id and p.step_id = s.id where s.experiment_id = $1::uuid and s.source_step_id = 't-1'`, runID).Scan(&expectedPreview)
		require.NoError(t, err)
		assert.Equal(t, `{command: "otel-desktop-viewer stats"}`, expectedPreview)

		var mediumPreview, longPreview string
		mediumCmd := `otel-desktop-viewer query "select timestamp, service_name, name, duration_ms from spans where status_code = 2 limit 20"`
		err = db.QueryRowContext(ctx, `select native_body_preview(json_object('command', $1::varchar)::variant)`, mediumCmd).Scan(&mediumPreview)
		require.NoError(t, err)
		assert.Equal(t, `{command: "otel-desktop-viewer query \"select timestamp, service_name, name, duration_ms from spans where status_code = 2 limit 20\""}`, mediumPreview)
		longCmd := strings.Repeat("x", 240)
		err = db.QueryRowContext(ctx, `select native_body_preview(json_object('command', $1::varchar)::variant)`, longCmd).Scan(&longPreview)
		require.NoError(t, err)
		assert.Equal(t, `{command: "`+strings.Repeat("x", 200)+`…"}`, longPreview)

		caseJSON, cjErr := evals.GetCaseJSON(ctx, db, []string{runID}, "case-preview")
		require.NoError(t, cjErr)
		var doc struct {
			Steps []struct {
				SourceStepID *string `json:"sourceStepID"`
				InputPreview *string `json:"inputPreview"`
			} `json:"steps"`
		}
		require.NoError(t, json.Unmarshal(caseJSON, &doc))
		require.Len(t, doc.Steps, 3)
		assert.Nil(t, doc.Steps[0].InputPreview)
		require.NotNil(t, doc.Steps[1].InputPreview)
		assert.Equal(t, expectedPreview, *doc.Steps[1].InputPreview)
		assert.Nil(t, doc.Steps[2].InputPreview)

		caseArrow, caErr := evals.GetCaseArrow(ctx, db, []string{runID}, "case-preview")
		require.NoError(t, caErr)
		defer caseArrow.Close()
		rec := readArrowSingleBatch(t, caseArrow)
		stepsCol := rec.Column(rec.Schema().FieldIndices("steps")[0]).(*array.List).ListValues().(*array.Struct)
		stepsType := stepsCol.DataType().(*arrow.StructType)
		previewCol := stepsCol.Field(stepsType.FieldIndices("inputPreview")[0]).(*array.String)
		require.Equal(t, 3, stepsCol.Len())
		assert.True(t, previewCol.IsNull(0))
		require.False(t, previewCol.IsNull(1))
		assert.Equal(t, expectedPreview, previewCol.Value(1))
		assert.True(t, previewCol.IsNull(2))
		return nil
	}))
}

func TestResolveCaseAcrossRunsWithMissingBaseAndTargetUUID(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	baseOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "sparse-compare",
		Name:              "base-run",
		Source:            "harbor",
		SourceEvalID:      ptr("sparse-base"),
		ObservedTimestamp: 1_700_000_500_000_000_000,
		Results: []evals.ResultInput{
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("shared-case"), Ordinal: ptr(uint64(0))},
				SourceResultID: ptr("b-shared"),
				Status:         ptr("passed"),
			},
		},
	}, red)
	require.NoError(t, err)
	baseRunID := ingest.FormatUUID(baseOut.ExperimentID)

	t2Out, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "sparse-compare",
		Name:              "target2-run",
		Source:            "harbor",
		SourceEvalID:      ptr("sparse-t2"),
		ObservedTimestamp: 1_700_000_501_000_000_000,
		Results: []evals.ResultInput{
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("shared-case"), Ordinal: ptr(uint64(0))},
				SourceResultID: ptr("t2-shared"),
				Status:         ptr("passed"),
			},
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("t2-only-case"), Ordinal: ptr(uint64(1))},
				SourceResultID: ptr("t2-only"),
				Status:         ptr("passed"),
			},
		},
	}, red)
	require.NoError(t, err)
	t2RunID := ingest.FormatUUID(t2Out.ExperimentID)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var t2SharedUUID, t2OnlyUUID string
		qErr := db.QueryRowContext(ctx, `
			select c.id::varchar
			from eval_records er, unnest(er.cases) as t(c)
			where er.id = $1::uuid and c.source_case_id = 'shared-case'
		`, t2RunID).Scan(&t2SharedUUID)
		require.NoError(t, qErr)
		qErr = db.QueryRowContext(ctx, `
			select c.id::varchar
			from eval_records er, unnest(er.cases) as t(c)
			where er.id = $1::uuid and c.source_case_id = 't2-only-case'
		`, t2RunID).Scan(&t2OnlyUUID)
		require.NoError(t, qErr)

		// Present target UUID joins matching base case by source_case_id.
		sharedJSON, sjErr := evals.GetCaseJSON(ctx, db, []string{baseRunID, t2RunID}, t2SharedUUID)
		require.NoError(t, sjErr)
		var sharedDoc struct {
			Runs []struct {
				RunID     string `json:"runID"`
				CaseFound bool   `json:"caseFound"`
			} `json:"runs"`
		}
		require.NoError(t, json.Unmarshal(sharedJSON, &sharedDoc))
		require.Len(t, sharedDoc.Runs, 2)
		assert.True(t, sharedDoc.Runs[0].CaseFound)
		assert.True(t, sharedDoc.Runs[1].CaseFound)

		// Absent from baseRun, present in target2: resolves target2 cleanly by target2 UUID.
		onlyJSON, ojErr := evals.GetCaseJSON(ctx, db, []string{baseRunID, t2RunID}, t2OnlyUUID)
		require.NoError(t, ojErr)
		var onlyDoc struct {
			Runs []struct {
				RunID     string `json:"runID"`
				CaseFound bool   `json:"caseFound"`
			} `json:"runs"`
		}
		require.NoError(t, json.Unmarshal(onlyJSON, &onlyDoc))
		require.Len(t, onlyDoc.Runs, 2)
		assert.False(t, onlyDoc.Runs[0].CaseFound)
		assert.True(t, onlyDoc.Runs[1].CaseFound)

		onlyArrow, oaErr := evals.GetCaseArrow(ctx, db, []string{baseRunID, t2RunID}, t2OnlyUUID)
		require.NoError(t, oaErr)
		onlyArrow.Close()
		return nil
	}))
}

func TestIngestAndViewsBreakTurnStepIDCyclesWithTails(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	// Part 1: IngestExperiment breaks 2-node and 3-node turnStepID cycles + tails at ingest time.
	ingestOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "turn-cycle-ingest",
		Name:              "cycle-ingest-run",
		Source:            "harbor",
		SourceEvalID:      ptr("cycle-ingest-1"),
		ObservedTimestamp: 1_700_000_600_000_000_000,
		Results: []evals.ResultInput{
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("c-ingest-cyc"), Ordinal: ptr(uint64(0))},
				SourceResultID: ptr("r-ingest-cyc"),
				Status:         ptr("failed"),
				Steps: []evals.StepInput{
					// 2-node cycle (c2-a <-> c2-b) plus tail (t2 -> c2-b). Earliest cycle member c2-a becomes root ('t').
					{SourceStepID: ptr("t2"), TurnStepID: ptr("c2-b"), Ordinal: ptr(uint64(0)), Kind: ptr("observation"), Name: ptr("tail2"), Status: ptr("ok")},
					{SourceStepID: ptr("c2-a"), TurnStepID: ptr("c2-b"), Ordinal: ptr(uint64(1)), Kind: ptr("model"), Name: ptr("m2"), Status: ptr("ok")},
					{SourceStepID: ptr("c2-b"), TurnStepID: ptr("c2-a"), Ordinal: ptr(uint64(2)), Kind: ptr("tool"), Name: ptr("bash"), Status: ptr("ok")},
					// 3-node cycle (c3-a -> c3-b -> c3-c -> c3-a) plus error tail (t3 -> c3-b). Earliest cycle member c3-a becomes root ('E').
					{SourceStepID: ptr("t3"), TurnStepID: ptr("c3-b"), Ordinal: ptr(uint64(3)), Kind: ptr("tool"), Name: ptr("grep"), Status: ptr("error"), ErrorMessage: ptr("tail boom")},
					{SourceStepID: ptr("c3-a"), TurnStepID: ptr("c3-b"), Ordinal: ptr(uint64(4)), Kind: ptr("model"), Name: ptr("m3"), Status: ptr("ok")},
					{SourceStepID: ptr("c3-b"), TurnStepID: ptr("c3-c"), Ordinal: ptr(uint64(5)), Kind: ptr("tool"), Name: ptr("read"), Status: ptr("ok")},
					{SourceStepID: ptr("c3-c"), TurnStepID: ptr("c3-a"), Ordinal: ptr(uint64(6)), Kind: ptr("observation"), Name: ptr("obs3"), Status: ptr("ok")},
				},
			},
		},
	}, red)
	require.NoError(t, err)
	ingestRunID := ingest.FormatUUID(ingestOut.ExperimentID)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		viewJSON, vjErr := evals.GetRunViewJSON(ctx, db, ingestRunID, nil)
		require.NoError(t, vjErr)
		var viewDoc struct {
			Results []struct {
				TurnCount int64  `json:"turnCount"`
				TurnMask  string `json:"turnMask"`
			} `json:"results"`
		}
		require.NoError(t, json.Unmarshal(viewJSON, &viewDoc))
		require.Len(t, viewDoc.Results, 1)
		assert.Equal(t, int64(2), viewDoc.Results[0].TurnCount)
		assert.Equal(t, "tE", viewDoc.Results[0].TurnMask)

		caseJSON, cjErr := evals.GetCaseJSON(ctx, db, []string{ingestRunID}, "c-ingest-cyc")
		require.NoError(t, cjErr)
		var caseDoc struct {
			Steps []struct {
				SourceStepID *string `json:"sourceStepID"`
				TurnStepID   *string `json:"turnStepID"`
			} `json:"steps"`
		}
		require.NoError(t, json.Unmarshal(caseJSON, &caseDoc))
		require.Len(t, caseDoc.Steps, 7)
		turnBySrc := map[string]*string{}
		for _, s := range caseDoc.Steps {
			require.NotNil(t, s.SourceStepID)
			turnBySrc[*s.SourceStepID] = s.TurnStepID
		}
		assert.Nil(t, turnBySrc["c2-a"])
		assert.NotNil(t, turnBySrc["c2-b"])
		assert.NotNil(t, turnBySrc["t2"])
		assert.Nil(t, turnBySrc["c3-a"])
		assert.NotNil(t, turnBySrc["c3-b"])
		assert.NotNil(t, turnBySrc["c3-c"])
		assert.NotNil(t, turnBySrc["t3"])
		return nil
	}))

	// Part 2: Inject raw 2-node and 3-node turn_step_id cycles directly in eval_step_rows to test SQL CTEs.
	rawOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "turn-cycle-sql",
		Name:              "cycle-sql-run",
		Source:            "harbor",
		SourceEvalID:      ptr("cycle-sql-1"),
		ObservedTimestamp: 1_700_000_601_000_000_000,
		Results: []evals.ResultInput{
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("c-sql-cyc"), Ordinal: ptr(uint64(0))},
				SourceResultID: ptr("r-sql-cyc"),
				Status:         ptr("failed"),
				Steps: []evals.StepInput{
					// Tail step has lower step_order than cycle members, must attach without becoming cycle root.
					{SourceStepID: ptr("sql-t2"), Ordinal: ptr(uint64(0)), Kind: ptr("tool"), Name: ptr("tail_tool"), Status: ptr("ok")},
					{SourceStepID: ptr("sql-c2-a"), Ordinal: ptr(uint64(1)), Kind: ptr("model"), Name: ptr("m2"), Status: ptr("ok")},
					{SourceStepID: ptr("sql-c2-b"), Ordinal: ptr(uint64(2)), Kind: ptr("tool"), Name: ptr("bash"), Status: ptr("ok")},
					// 3-node cycle + error tail -> minimum cycle member sql-c3-a becomes root with 'E' turnMask.
					{SourceStepID: ptr("sql-t3"), Ordinal: ptr(uint64(3)), Kind: ptr("observation"), Name: ptr("obs_err"), Status: ptr("error"), ErrorMessage: ptr("sql cycle tail error")},
					{SourceStepID: ptr("sql-c3-a"), Ordinal: ptr(uint64(4)), Kind: ptr("model"), Name: ptr("m3"), Status: ptr("ok")},
					{SourceStepID: ptr("sql-c3-b"), Ordinal: ptr(uint64(5)), Kind: ptr("tool"), Name: ptr("read"), Status: ptr("ok")},
					{SourceStepID: ptr("sql-c3-c"), Ordinal: ptr(uint64(6)), Kind: ptr("tool"), Name: ptr("grep"), Status: ptr("ok")},
				},
			},
		},
	}, red)
	require.NoError(t, err)
	rawRunID := ingest.FormatUUID(rawOut.ExperimentID)

	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		_, uErr := db.ExecContext(ctx, `
			update eval_step_rows
			set turn_step_id = case source_step_id
				when 'sql-t2' then 'sql-c2-b'
				when 'sql-c2-a' then 'sql-c2-b'
				when 'sql-c2-b' then 'sql-c2-a'
				when 'sql-t3' then 'sql-c3-b'
				when 'sql-c3-a' then 'sql-c3-b'
				when 'sql-c3-b' then 'sql-c3-c'
				when 'sql-c3-c' then 'sql-c3-a'
				else turn_step_id
			end
			where experiment_id = $1::uuid
		`, rawRunID)
		return uErr
	}))

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		viewJSON, vjErr := evals.GetRunViewJSON(ctx, db, rawRunID, nil)
		require.NoError(t, vjErr)
		var viewDoc struct {
			Results []struct {
				TurnCount int64  `json:"turnCount"`
				TurnMask  string `json:"turnMask"`
			} `json:"results"`
		}
		require.NoError(t, json.Unmarshal(viewJSON, &viewDoc))
		require.Len(t, viewDoc.Results, 1)
		assert.Equal(t, int64(2), viewDoc.Results[0].TurnCount)
		assert.Equal(t, "mE", viewDoc.Results[0].TurnMask)

		viewArrow, vaErr := evals.GetRunViewArrow(ctx, db, rawRunID, nil)
		require.NoError(t, vaErr)
		defer viewArrow.Close()
		vRec := readArrowSingleBatch(t, viewArrow)
		resStruct := vRec.Column(vRec.Schema().FieldIndices("results")[0]).(*array.List).ListValues().(*array.Struct)
		resType := resStruct.DataType().(*arrow.StructType)
		assert.Equal(t, int64(2), resStruct.Field(resType.FieldIndices("turnCount")[0]).(*array.Int64).Value(0))
		assert.Equal(t, "mE", resStruct.Field(resType.FieldIndices("turnMask")[0]).(*array.String).Value(0))

		caseJSON, cjErr := evals.GetCaseJSON(ctx, db, []string{rawRunID}, "c-sql-cyc")
		require.NoError(t, cjErr)
		var caseDoc struct {
			Results []struct {
				TurnCount int64  `json:"turnCount"`
				TurnMask  string `json:"turnMask"`
			} `json:"results"`
			Steps []struct {
				SourceStepID *string `json:"sourceStepID"`
				TurnStepID   *string `json:"turnStepID"`
			} `json:"steps"`
		}
		require.NoError(t, json.Unmarshal(caseJSON, &caseDoc))
		require.Len(t, caseDoc.Results, 1)
		assert.Equal(t, int64(2), caseDoc.Results[0].TurnCount)
		assert.Equal(t, "mE", caseDoc.Results[0].TurnMask)
		require.Len(t, caseDoc.Steps, 7)

		turnBySrc := map[string]*string{}
		for _, s := range caseDoc.Steps {
			require.NotNil(t, s.SourceStepID)
			turnBySrc[*s.SourceStepID] = s.TurnStepID
		}
		assert.Nil(t, turnBySrc["sql-c2-a"])
		assert.NotNil(t, turnBySrc["sql-c2-b"])
		assert.NotNil(t, turnBySrc["sql-t2"])
		assert.Nil(t, turnBySrc["sql-c3-a"])
		assert.NotNil(t, turnBySrc["sql-c3-b"])
		assert.NotNil(t, turnBySrc["sql-c3-c"])
		assert.NotNil(t, turnBySrc["sql-t3"])

		caseArrow, caErr := evals.GetCaseArrow(ctx, db, []string{rawRunID}, "c-sql-cyc")
		require.NoError(t, caErr)
		defer caseArrow.Close()
		cRec := readArrowSingleBatch(t, caseArrow)
		cResStruct := cRec.Column(cRec.Schema().FieldIndices("results")[0]).(*array.List).ListValues().(*array.Struct)
		cResType := cResStruct.DataType().(*arrow.StructType)
		assert.Equal(t, int64(2), cResStruct.Field(cResType.FieldIndices("turnCount")[0]).(*array.Int64).Value(0))
		assert.Equal(t, "mE", cResStruct.Field(cResType.FieldIndices("turnMask")[0]).(*array.String).Value(0))
		return nil
	}))
}
