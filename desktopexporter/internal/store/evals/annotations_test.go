package evals_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.uber.org/zap"
)

func TestEvalAnnotationNormalizationAndValidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	out, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "harbor/orca-bench",
		Name:              "run-1",
		Source:            "harbor",
		SourceEvalID:      ptr("eval-norm-1"),
		ObservedTimestamp: 1_700_000_000_000_000_000,
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("fix-lock-order"),
					Name:         ptr("Fix Lock Order"),
					Input:        evals.StringValue("prompt"),
				},
				Status: ptr("failed"),
			},
		},
	}, red)
	require.NoError(t, err)
	runID := ingest.FormatUUID(out.ExperimentID)

	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		// Invalid scope errors.
		_, scopeErr := evals.AddTagWithRedactor(ctx, db, "result", "", runID, "flaky", red)
		require.ErrorIs(t, scopeErr, evals.ErrInvalidEvalAnnotationScope)
		_, emptyKeyErr := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeExperiment, "", "   ", "flaky", red)
		require.ErrorIs(t, emptyKeyErr, evals.ErrInvalidEvalAnnotationScope)

		// Missing target errors.
		_, missingRunErr := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeExperiment, "", "00000000-0000-0000-0000-000000000099", "flaky", red)
		require.ErrorIs(t, missingRunErr, evals.ErrAnnotationTargetNotFound)
		_, missingCaseErr := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/orca-bench", "missing-case", "flaky", red)
		require.ErrorIs(t, missingCaseErr, evals.ErrAnnotationTargetNotFound)
		_, wrongEvalErr := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/other", "fix-lock-order", "flaky", red)
		require.ErrorIs(t, wrongEvalErr, evals.ErrAnnotationTargetNotFound)

		// Tag normalization, control-character rejection, and 48-rune boundary.
		for _, badTag := range []string{"", "   ", "bad\ntag", "bad\ttag", "bad\x00tag", strings.Repeat("é", 49)} {
			_, tagErr := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/orca-bench", "fix-lock-order", badTag, red)
			require.ErrorIs(t, tagErr, evals.ErrInvalidEvalTag, "tag=%q", badTag)
		}

		maxTag := strings.Repeat("é", 48)
		resMax, err := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/orca-bench", "fix-lock-order", maxTag, red)
		require.NoError(t, err)
		assert.Equal(t, maxTag, resMax.Tag)

		resNorm, err := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "  harbor/orca-bench  ", "fix-lock-order", "  Bad   Grader ", red)
		require.NoError(t, err)
		assert.Equal(t, "bad grader", resNorm.Tag)
		assert.Equal(t, []string{"bad grader", maxTag}, resNorm.Tags)

		// Idempotent re-add keeps tag set unchanged.
		resDup, err := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/orca-bench", "fix-lock-order", "BAD GRADER", red)
		require.NoError(t, err)
		assert.Equal(t, []string{"bad grader", maxTag}, resDup.Tags)

		// Remove one tag and remove a nonexistent tag cleanly.
		rem1, err := evals.RemoveTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/orca-bench", "fix-lock-order", maxTag, red)
		require.NoError(t, err)
		assert.Equal(t, []string{"bad grader"}, rem1.Tags)
		remMissing, err := evals.RemoveTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/orca-bench", "fix-lock-order", "not-attached", red)
		require.NoError(t, err)
		assert.Equal(t, []string{"bad grader"}, remMissing.Tags)

		// Note normalization, 2000-rune boundary, and empty-note deletion.
		_, tooLongErr := evals.SetNoteWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/orca-bench", "fix-lock-order", strings.Repeat("é", 2001), red)
		require.ErrorIs(t, tooLongErr, evals.ErrEvalNoteTooLong)

		maxNote := strings.Repeat("é", 2000)
		noteRes, err := evals.SetNoteWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/orca-bench", "fix-lock-order", "  "+maxNote+"  ", red)
		require.NoError(t, err)
		assert.Equal(t, maxNote, noteRes.Note)

		updatedNote, err := evals.SetNoteWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/orca-bench", "fix-lock-order", "  line 1\n  line 2  ", red)
		require.NoError(t, err)
		assert.Equal(t, "line 1\n  line 2", updatedNote.Note)

		var noteRows int
		require.NoError(t, db.QueryRow(`select count(*) from eval_notes`).Scan(&noteRows))
		assert.Equal(t, 1, noteRows)

		clearedNote, err := evals.SetNoteWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/orca-bench", "fix-lock-order", "   ", red)
		require.NoError(t, err)
		assert.Equal(t, "", clearedNote.Note)
		require.NoError(t, db.QueryRow(`select count(*) from eval_notes`).Scan(&noteRows))
		assert.Equal(t, 0, noteRows)

		// Experiment scope ignores evaluation and canonicalizes UUID.
		noDashRunID := strings.ReplaceAll(runID, "-", "")
		expTagRes, err := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeExperiment, "ignored-eval", noDashRunID, "Baseline", red)
		require.NoError(t, err)
		assert.Equal(t, evals.AnnotationScopeExperiment, expTagRes.ScopeKind)
		assert.Equal(t, "", expTagRes.Evaluation)
		assert.Equal(t, runID, expTagRes.ScopeKey)
		assert.Equal(t, []string{"baseline"}, expTagRes.Tags)
		return nil
	}))
}

func TestCrossRunHarborKeyingIsolationAndHydrationArrowAndJSON(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	// Two Harbor runs in "harbor/orca-bench" with DIFFERENT input/target digests (thus distinct case.id UUIDs)
	// sharing source_case_id = "fix-lock-order", plus a second evaluation "harbor/sql-bench" with identical source_case_id,
	// plus an evaluation with empty evaluation = "".
	run1Out, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "harbor/orca-bench",
		Name:              "orca-run-1",
		Source:            "harbor",
		SourceEvalID:      ptr("orca-1"),
		ObservedTimestamp: 1_700_000_001_000_000_000,
		Metadata: evals.MapValue(map[string]evals.Value{
			"domain": evals.StringValue("systems"),
		}),
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("fix-lock-order"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("Fix Lock Order"),
					Input:        evals.StringValue("Prompt v1"),
					Target:       evals.StringValue("Target v1"),
					Metadata: evals.MapValue(map[string]evals.Value{
						"difficulty":    evals.StringValue("hard"),
						"orca_category": evals.StringValue("concurrency"),
						"tags":          evals.ArrayValue(evals.StringValue("multi-file"), evals.StringValue("mutex")),
					}),
				},
				Status: ptr("failed"),
			},
			{
				Case: evals.CaseInput{
					SourceCaseID: nil,
					Ordinal:      ptr(uint64(1)),
					Name:         ptr("Unnamed Case"),
					Input:        evals.StringValue("Unnamed prompt"),
					Metadata: evals.MapValue(map[string]evals.Value{
						"category": evals.StringValue("debugging"),
						"tags":     evals.StringValue("single-tag"),
					}),
				},
				Status: ptr("passed"),
			},
		},
	}, red)
	require.NoError(t, err)
	run1ID := ingest.FormatUUID(run1Out.ExperimentID)

	run2Out, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "harbor/orca-bench",
		Name:              "orca-run-2",
		Source:            "harbor",
		SourceEvalID:      ptr("orca-2"),
		ObservedTimestamp: 1_700_000_002_000_000_000,
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("fix-lock-order"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("Fix Lock Order"),
					Input:        evals.StringValue("Prompt v2 updated"),
					Target:       evals.StringValue("Target v2 updated"),
				},
				Status: ptr("passed"),
			},
		},
	}, red)
	require.NoError(t, err)
	run2ID := ingest.FormatUUID(run2Out.ExperimentID)

	sqlBenchOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "harbor/sql-bench",
		Name:              "sql-run-1",
		Source:            "harbor",
		SourceEvalID:      ptr("sql-1"),
		ObservedTimestamp: 1_700_000_003_000_000_000,
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("fix-lock-order"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("SQL Lock Order"),
					Input:        evals.StringValue("SQL prompt"),
				},
				Status: ptr("passed"),
			},
		},
	}, red)
	require.NoError(t, err)
	sqlRunID := ingest.FormatUUID(sqlBenchOut.ExperimentID)

	emptyEvalOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "temp-empty",
		Name:              "unscoped-eval-run",
		Source:            "json",
		SourceEvalID:      ptr("empty-eval-1"),
		ObservedTimestamp: 1_700_000_004_000_000_000,
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("fix-lock-order"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("Empty Eval Case"),
					Input:        evals.StringValue("Empty eval prompt"),
				},
				Status: ptr("passed"),
			},
		},
	}, red)
	require.NoError(t, err)
	emptyEvalRunID := ingest.FormatUUID(emptyEvalOut.ExperimentID)
	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		_, uErr := db.Exec(`update eval_records set evaluation = '' where id = $1::uuid`, emptyEvalRunID)
		return uErr
	}))

	var unnamedCaseUUID string
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		return db.QueryRow(`select id::varchar from eval_cases where experiment_id = $1::uuid and source_case_id is null`, run1ID).Scan(&unnamedCaseUUID)
	}))

	// Verify case.id UUIDs differ between run1 and run2 for "fix-lock-order".
	var c1ID, c2ID string
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		require.NoError(t, db.QueryRow(`select id::varchar from eval_cases where experiment_id = $1::uuid and source_case_id = 'fix-lock-order'`, run1ID).Scan(&c1ID))
		require.NoError(t, db.QueryRow(`select id::varchar from eval_cases where experiment_id = $1::uuid and source_case_id = 'fix-lock-order'`, run2ID).Scan(&c2ID))
		return nil
	}))
	require.NotEqual(t, c1ID, c2ID)

	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		_, err := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/orca-bench", "fix-lock-order", "Flaky", red)
		require.NoError(t, err)
		_, err = evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/orca-bench", "fix-lock-order", "  Bad  Grader ", red)
		require.NoError(t, err)
		_, err = evals.SetNoteWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/orca-bench", "fix-lock-order", "  Intermittent lock race  ", red)
		require.NoError(t, err)

		// Tag unnamed case via its UUID (compareKey fallback) and tag empty-evaluation case.
		_, err = evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/orca-bench", unnamedCaseUUID, "follow up", red)
		require.NoError(t, err)
		_, err = evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "", "fix-lock-order", "unscoped-tag", red)
		require.NoError(t, err)

		// Experiment-level tags and note on run1.
		_, err = evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeExperiment, "", run1ID, "Baseline", red)
		require.NoError(t, err)
		_, err = evals.SetNoteWithRedactor(ctx, db, evals.AnnotationScopeExperiment, "", run1ID, "Primary reference run", red)
		require.NoError(t, err)
		return nil
	}))

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		// 1. SearchRunSummaries JSON & Arrow hydration.
		rawSummaries, err := evals.SearchRunSummariesJSON(ctx, db, evals.SearchRunSummariesOptions{
			Datasets: []string{"harbor/orca-bench"},
		})
		require.NoError(t, err)
		var summaries []struct {
			ID                 string   `json:"id"`
			LocalTags          []string `json:"localTags"`
			LocalNote          *string  `json:"localNote"`
			TaggedCaseCount    int64    `json:"taggedCaseCount"`
			AvailableLocalTags []struct {
				Tag   string `json:"tag"`
				Count int64  `json:"count"`
			} `json:"availableLocalTags"`
		}
		require.NoError(t, json.Unmarshal(rawSummaries, &summaries))
		require.Len(t, summaries, 2)
		// Default sort is descending by time -> run2 first, run1 second.
		assert.Equal(t, run2ID, summaries[0].ID)
		assert.Empty(t, summaries[0].LocalTags)
		assert.Nil(t, summaries[0].LocalNote)
		assert.Equal(t, int64(1), summaries[0].TaggedCaseCount)

		assert.Equal(t, run1ID, summaries[1].ID)
		assert.Equal(t, []string{"baseline"}, summaries[1].LocalTags)
		require.NotNil(t, summaries[1].LocalNote)
		assert.Equal(t, "Primary reference run", *summaries[1].LocalNote)
		assert.Equal(t, int64(2), summaries[1].TaggedCaseCount)
		assert.Equal(t, []struct {
			Tag   string `json:"tag"`
			Count int64  `json:"count"`
		}{
			{Tag: "bad grader", Count: 1},
			{Tag: "baseline", Count: 1},
			{Tag: "flaky", Count: 1},
			{Tag: "follow up", Count: 1},
		}, summaries[1].AvailableLocalTags)

		// Arrow SearchRunSummaries preserves columns and empty list schemas.
		sumArrow, err := evals.SearchRunSummariesArrow(ctx, db, evals.SearchRunSummariesOptions{
			Datasets: []string{"harbor/orca-bench"},
		})
		require.NoError(t, err)
		defer sumArrow.Close()
		sumRec := readArrowSingleBatch(t, sumArrow)
		require.Equal(t, int64(2), sumRec.NumRows())
		taggedCol := sumRec.Column(sumRec.Schema().FieldIndices("taggedCaseCount")[0]).(*array.Int64)
		assert.Equal(t, int64(1), taggedCol.Value(0))
		assert.Equal(t, int64(2), taggedCol.Value(1))
		noteCol := sumRec.Column(sumRec.Schema().FieldIndices("localNote")[0]).(*array.String)
		assert.True(t, noteCol.IsNull(0))
		assert.Equal(t, "Primary reference run", noteCol.Value(1))

		// 2. GetRunView JSON & Arrow hydration on run1 (with storedFacets) and run2 (sees run1's case annotations!).
		view1Raw, err := evals.GetRunViewJSON(ctx, db, run1ID, nil)
		require.NoError(t, err)
		var view1 struct {
			Run struct {
				LocalTags       []string `json:"localTags"`
				LocalNote       *string  `json:"localNote"`
				TaggedCaseCount int64    `json:"taggedCaseCount"`
			} `json:"run"`
			Cases []struct {
				ID         string   `json:"id"`
				CompareKey string   `json:"compareKey"`
				LocalTags  []string `json:"localTags"`
				LocalNote  *string  `json:"localNote"`
			} `json:"cases"`
			StoredFacets []struct {
				Key   string `json:"key"`
				Value string `json:"value"`
				Count int64  `json:"count"`
			} `json:"storedFacets"`
			LocalTagFacets []struct {
				Tag   string `json:"tag"`
				Count int64  `json:"count"`
			} `json:"localTagFacets"`
		}
		require.NoError(t, json.Unmarshal(view1Raw, &view1))
		assert.Equal(t, []string{"baseline"}, view1.Run.LocalTags)
		require.NotNil(t, view1.Run.LocalNote)
		assert.Equal(t, "Primary reference run", *view1.Run.LocalNote)
		assert.Equal(t, int64(2), view1.Run.TaggedCaseCount)
		require.Len(t, view1.Cases, 2)
		assert.Equal(t, "fix-lock-order", view1.Cases[0].CompareKey)
		assert.Equal(t, []string{"bad grader", "flaky"}, view1.Cases[0].LocalTags)
		require.NotNil(t, view1.Cases[0].LocalNote)
		assert.Equal(t, "Intermittent lock race", *view1.Cases[0].LocalNote)
		assert.Equal(t, unnamedCaseUUID, view1.Cases[1].CompareKey)
		assert.Equal(t, []string{"follow up"}, view1.Cases[1].LocalTags)
		assert.Nil(t, view1.Cases[1].LocalNote)

		assert.Equal(t, []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
			Count int64  `json:"count"`
		}{
			{Key: "category", Value: "concurrency", Count: 1},
			{Key: "category", Value: "debugging", Count: 1},
			{Key: "difficulty", Value: "hard", Count: 1},
			{Key: "domain", Value: "systems", Count: 2},
			{Key: "tags", Value: "multi-file", Count: 1},
			{Key: "tags", Value: "mutex", Count: 1},
			{Key: "tags", Value: "single-tag", Count: 1},
		}, view1.StoredFacets)

		assert.Equal(t, []struct {
			Tag   string `json:"tag"`
			Count int64  `json:"count"`
		}{
			{Tag: "bad grader", Count: 1},
			{Tag: "flaky", Count: 1},
			{Tag: "follow up", Count: 1},
		}, view1.LocalTagFacets)

		// Run 2 has a different case UUID (c2ID) but shares source_case_id = "fix-lock-order" in "harbor/orca-bench".
		view2Raw, err := evals.GetRunViewJSON(ctx, db, run2ID, nil)
		require.NoError(t, err)
		var view2 struct {
			Cases []struct {
				ID         string   `json:"id"`
				CompareKey string   `json:"compareKey"`
				LocalTags  []string `json:"localTags"`
				LocalNote  *string  `json:"localNote"`
			} `json:"cases"`
		}
		require.NoError(t, json.Unmarshal(view2Raw, &view2))
		require.Len(t, view2.Cases, 1)
		assert.Equal(t, c2ID, view2.Cases[0].ID)
		assert.Equal(t, "fix-lock-order", view2.Cases[0].CompareKey)
		assert.Equal(t, []string{"bad grader", "flaky"}, view2.Cases[0].LocalTags)
		require.NotNil(t, view2.Cases[0].LocalNote)
		assert.Equal(t, "Intermittent lock race", *view2.Cases[0].LocalNote)

		// GetRunViewArrow schema check on run2 and sql-bench.
		view2Arrow, err := evals.GetRunViewArrow(ctx, db, run2ID, nil)
		require.NoError(t, err)
		defer view2Arrow.Close()
		view2Rec := readArrowSingleBatch(t, view2Arrow)
		storedFacetsCol := view2Rec.Column(view2Rec.Schema().FieldIndices("storedFacets")[0]).(*array.List)
		assert.Equal(t, arrow.LIST, storedFacetsCol.DataType().ID())
		casesCol := view2Rec.Column(view2Rec.Schema().FieldIndices("cases")[0]).(*array.List).ListValues().(*array.Struct)
		casesType := casesCol.DataType().(*arrow.StructType)
		ckIdx := casesType.FieldIndices("compareKey")[0]
		assert.Equal(t, "fix-lock-order", casesCol.Field(ckIdx).(*array.String).Value(0))

		// Second evaluation "harbor/sql-bench" with identical source_case_id = "fix-lock-order" MUST NOT see orca-bench tags.
		sqlViewRaw, err := evals.GetRunViewJSON(ctx, db, sqlRunID, nil)
		require.NoError(t, err)
		var sqlView struct {
			Cases []struct {
				CompareKey string   `json:"compareKey"`
				LocalTags  []string `json:"localTags"`
				LocalNote  *string  `json:"localNote"`
			} `json:"cases"`
			LocalTagFacets []any `json:"localTagFacets"`
		}
		require.NoError(t, json.Unmarshal(sqlViewRaw, &sqlView))
		require.Len(t, sqlView.Cases, 1)
		assert.Equal(t, "fix-lock-order", sqlView.Cases[0].CompareKey)
		assert.Empty(t, sqlView.Cases[0].LocalTags)
		assert.Nil(t, sqlView.Cases[0].LocalNote)
		assert.Empty(t, sqlView.LocalTagFacets)

		// Empty evaluation "" stays isolated to "".
		emptyEvalViewRaw, err := evals.GetRunViewJSON(ctx, db, emptyEvalRunID, nil)
		require.NoError(t, err)
		assert.Contains(t, string(emptyEvalViewRaw), `"unscoped-tag"`)
		assert.NotContains(t, string(emptyEvalViewRaw), `"flaky"`)

		// 3. GetCase JSON & Arrow on run2 returns shared annotations cleanly.
		caseRaw, err := evals.GetCaseJSON(ctx, db, []string{run2ID}, c2ID)
		require.NoError(t, err)
		var caseDoc struct {
			Case struct {
				CompareKey string   `json:"compareKey"`
				LocalTags  []string `json:"localTags"`
				LocalNote  *string  `json:"localNote"`
			} `json:"case"`
		}
		require.NoError(t, json.Unmarshal(caseRaw, &caseDoc))
		assert.Equal(t, "fix-lock-order", caseDoc.Case.CompareKey)
		assert.Equal(t, []string{"bad grader", "flaky"}, caseDoc.Case.LocalTags)
		require.NotNil(t, caseDoc.Case.LocalNote)
		assert.Equal(t, "Intermittent lock race", *caseDoc.Case.LocalNote)

		caseArrow, err := evals.GetCaseArrow(ctx, db, []string{run1ID, run2ID}, "fix-lock-order")
		require.NoError(t, err)
		defer caseArrow.Close()
		caseRec := readArrowSingleBatch(t, caseArrow)
		caseStructCol := caseRec.Column(caseRec.Schema().FieldIndices("case")[0]).(*array.Struct)
		caseStructType := caseStructCol.DataType().(*arrow.StructType)
		assert.Equal(t, "fix-lock-order", caseStructCol.Field(caseStructType.FieldIndices("compareKey")[0]).(*array.String).Value(0))
		assert.Equal(t, "Intermittent lock race", caseStructCol.Field(caseStructType.FieldIndices("localNote")[0]).(*array.String).Value(0))

		// 4. ListTags unfiltered vs dataset-filtered.
		allTags, err := evals.ListTags(ctx, db, "")
		require.NoError(t, err)
		assert.Len(t, allTags.Tags, 5)

		orcaTags, err := evals.ListTags(ctx, db, "harbor/orca-bench")
		require.NoError(t, err)
		assert.Len(t, orcaTags.Tags, 4)
		for _, entry := range orcaTags.Tags {
			assert.NotEqual(t, "unscoped-tag", entry.Tag)
		}
		return nil
	}))
}

func TestEvalAnnotationsSurviveRetentionPruning(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "retention-annotations.duckdb")
	st, err := store.NewStore(ctx, dbPath, zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })

	// Seed spans so EnforceRetention triggers pruning.
	td := ptrace.NewTraces()
	rs := td.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "billing")
	ss := rs.ScopeSpans().AppendEmpty()
	for i := range 50 {
		sp := ss.Spans().AppendEmpty()
		sp.SetTraceID(pcommon.TraceID{15: byte(i + 1)})
		sp.SetSpanID(pcommon.SpanID{7: byte(i + 1)})
		sp.SetName(strings.Repeat("payload-", 128))
		sp.SetStartTimestamp(pcommon.Timestamp(time.Now().Add(-time.Duration(50-i) * time.Minute).UnixNano()))
		sp.SetEndTimestamp(pcommon.Timestamp(time.Now().Add(-time.Duration(49-i) * time.Minute).UnixNano()))
	}
	require.NoError(t, st.WithConn(func(c driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, c, redactiontest.SealTraces(t, td))
		return ingestErr
	}))

	red := redactiontest.Default(t)
	out, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "orca-bench",
		Name:              "run-ret",
		Source:            "harbor",
		ObservedTimestamp: 1_700_000_000_000_000_000,
		Results: []evals.ResultInput{
			{Case: evals.CaseInput{SourceCaseID: ptr("case-1"), Input: evals.StringValue("in")}, Status: ptr("pass")},
		},
	}, red)
	require.NoError(t, err)
	runID := ingest.FormatUUID(out.ExperimentID)

	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		_, err := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeExperiment, "", runID, "keep-me", red)
		require.NoError(t, err)
		_, err = evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "orca-bench", "case-1", "flaky", red)
		require.NoError(t, err)
		_, err = evals.SetNoteWithRedactor(ctx, db, evals.AnnotationScopeCase, "orca-bench", "case-1", "must survive retention", red)
		return err
	}))

	// Trigger aggressive retention cap (1 byte) to prune spans.
	require.NoError(t, st.EnforceRetention(ctx, 1))

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var spanCount, tagCount, noteCount int
		require.NoError(t, db.QueryRow(`select count(*) from spans`).Scan(&spanCount))
		require.Less(t, spanCount, 50)
		require.NoError(t, db.QueryRow(`select count(*) from eval_tags`).Scan(&tagCount))
		require.Equal(t, 2, tagCount)
		require.NoError(t, db.QueryRow(`select count(*) from eval_notes`).Scan(&noteCount))
		require.Equal(t, 1, noteCount)
		return nil
	}))
}

func TestEvalAnnotationRedaction(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	out, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "harbor/redact-bench",
		Name:              "run-redact",
		Source:            "harbor",
		SourceEvalID:      ptr("eval-redact-1"),
		ObservedTimestamp: 1_700_000_000_000_000_000,
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("case-redact"),
					Name:         ptr("Case Redact"),
					Input:        evals.StringValue("prompt"),
				},
				Status: ptr("failed"),
			},
		},
	}, red)
	require.NoError(t, err)
	runID := ingest.FormatUUID(out.ExperimentID)

	customRedactor, err := redaction.WithCustomRules(nil, []string{`\bcorp_secret_[0-9]+\b`})
	require.NoError(t, err)

	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		// Default redactor masks overlong OpenAI keys into "****" before 48-rune check.
		longKey := "sk-proj-" + strings.Repeat("aB1_", 20)
		resLong, err := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/redact-bench", "case-redact", longKey, red)
		require.NoError(t, err)
		assert.Equal(t, redaction.Mask, resLong.Tag)
		assert.Equal(t, []string{redaction.Mask}, resLong.Tags)

		// Case-sensitive Basic and Bearer credentials are masked before lowercasing.
		resBasic, err := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/redact-bench", "case-redact", "Basic dXNlcjpwYXNz", red)
		require.NoError(t, err)
		assert.Equal(t, redaction.Mask, resBasic.Tag)

		resBearer, err := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/redact-bench", "case-redact", "Bearer SecretTok123", red)
		require.NoError(t, err)
		assert.Equal(t, redaction.Mask, resBearer.Tag)

		// Custom redactor masks custom secret patterns in tags.
		resCustom, err := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/redact-bench", "case-redact", "prefix corp_secret_42", customRedactor)
		require.NoError(t, err)
		assert.Equal(t, "prefix ****", resCustom.Tag)
		assert.Equal(t, []string{redaction.Mask, "prefix ****"}, resCustom.Tags)

		// Control characters and multiline PEM keys are rejected before redaction without storing.
		pemTag := "-----BEGIN PRIVATE KEY-----\nabc123\n-----END PRIVATE KEY-----"
		_, pemErr := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeExperiment, "", runID, pemTag, red)
		require.ErrorIs(t, pemErr, evals.ErrInvalidEvalTag)
		_, ctrlErr := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeExperiment, "", runID, "api_key=abc\tdef", red)
		require.ErrorIs(t, ctrlErr, evals.ErrInvalidEvalTag)
		var expTagCount int
		require.NoError(t, db.QueryRow(`select count(*) from eval_tags where scope_kind = 'experiment' and scope_key = $1`, runID).Scan(&expTagCount))
		assert.Equal(t, 0, expTagCount)

		// RemoveTagWithRedactor deletes "****" when passed "****".
		remMask, err := evals.RemoveTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/redact-bench", "case-redact", redaction.Mask, red)
		require.NoError(t, err)
		assert.Equal(t, []string{"prefix ****"}, remMask.Tags)

		// Re-add "****" and remove it by passing "api_key=secret".
		_, err = evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/redact-bench", "case-redact", "api_key=secret", red)
		require.NoError(t, err)
		remByRaw, err := evals.RemoveTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/redact-bench", "case-redact", "api_key=secret", red)
		require.NoError(t, err)
		assert.Equal(t, []string{"prefix ****"}, remByRaw.Tags)

		// Legacy pre-existing unredacted tag is removed without touching a separate "****" tag on the same target.
		_, err = evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeExperiment, "", runID, redaction.Mask, red)
		require.NoError(t, err)
		_, err = db.Exec(`
			insert into eval_tags (scope_kind, evaluation, scope_key, tag, created_at)
			values ('experiment', '', $1, 'api_key=legacy', 1)`, runID)
		require.NoError(t, err)

		remLegacy, err := evals.RemoveTagWithRedactor(ctx, db, evals.AnnotationScopeExperiment, "", runID, "api_key=legacy", red)
		require.NoError(t, err)
		assert.Equal(t, []string{redaction.Mask}, remLegacy.Tags)

		// SetNoteWithRedactor masks default and custom secrets, preserves multiline notes, and clears on whitespace.
		noteDefault, err := evals.SetNoteWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/redact-bench", "case-redact", "header Authorization: Bearer tok123", red)
		require.NoError(t, err)
		assert.Equal(t, "header****", noteDefault.Note)

		noteCustom, err := evals.SetNoteWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/redact-bench", "case-redact", "line 1 corp_secret_99\nline 2 ok", customRedactor)
		require.NoError(t, err)
		assert.Equal(t, "line 1 ****\nline 2 ok", noteCustom.Note)

		noteCleared, err := evals.SetNoteWithRedactor(ctx, db, evals.AnnotationScopeCase, "harbor/redact-bench", "case-redact", "   \n  ", customRedactor)
		require.NoError(t, err)
		assert.Equal(t, "", noteCleared.Note)
		var noteCount int
		require.NoError(t, db.QueryRow(`select count(*) from eval_notes`).Scan(&noteCount))
		assert.Equal(t, 0, noteCount)
		return nil
	}))
}
