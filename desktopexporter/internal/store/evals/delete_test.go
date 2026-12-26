package evals_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestDeleteRunDeleteExperimentsAndClearAnnotationLifecycle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	ingestRun := func(evalID, name string) string {
		out, inErr := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
			Evaluation:        "orca-bench",
			Name:              name,
			Source:            "harbor",
			SourceEvalID:      ptr(evalID),
			ObservedTimestamp: 1_700_000_000_000_000_000,
			Results: []evals.ResultInput{
				{
					Case: evals.CaseInput{
						SourceCaseID: ptr("shared-task"),
						Input:        evals.StringValue("prompt " + evalID),
					},
					Status: ptr("failed"),
				},
			},
		}, red)
		require.NoError(t, inErr)
		return ingest.FormatUUID(out.ExperimentID)
	}

	run1 := ingestRun("del-1", "run-1")
	run2 := ingestRun("del-2", "run-2")
	run3 := ingestRun("del-3", "run-3")

	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		for _, r := range []string{run1, run2, run3} {
			_, err := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeExperiment, "", r, "exp-tag", red)
			require.NoError(t, err)
			_, err = evals.SetNoteWithRedactor(ctx, db, evals.AnnotationScopeExperiment, "", r, "note for "+r, red)
			require.NoError(t, err)
		}
		_, err := evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "orca-bench", "shared-task", "flaky", red)
		require.NoError(t, err)
		_, err = evals.SetNoteWithRedactor(ctx, db, evals.AnnotationScopeCase, "orca-bench", "shared-task", "shared case note", red)
		require.NoError(t, err)
		return nil
	}))

	// 1. DeleteRun removes run1 experiment annotations while preserving run2/run3 and case annotations.
	deleted, err := evals.DeleteRun(ctx, st, run1)
	require.NoError(t, err)
	require.True(t, deleted)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var run1Tags, run1Notes, otherExpTags, caseTags, caseNotes int
		require.NoError(t, db.QueryRow(`select count(*) from eval_tags where scope_kind = 'experiment' and scope_key = $1`, run1).Scan(&run1Tags))
		require.NoError(t, db.QueryRow(`select count(*) from eval_notes where scope_kind = 'experiment' and scope_key = $1`, run1).Scan(&run1Notes))
		require.NoError(t, db.QueryRow(`select count(*) from eval_tags where scope_kind = 'experiment'`).Scan(&otherExpTags))
		require.NoError(t, db.QueryRow(`select count(*) from eval_tags where scope_kind = 'case'`).Scan(&caseTags))
		require.NoError(t, db.QueryRow(`select count(*) from eval_notes where scope_kind = 'case'`).Scan(&caseNotes))
		assert.Zero(t, run1Tags)
		assert.Zero(t, run1Notes)
		assert.Equal(t, 2, otherExpTags)
		assert.Equal(t, 1, caseTags)
		assert.Equal(t, 1, caseNotes)
		return nil
	}))

	// 2. DeleteExperiments removes run2/run3 experiment annotations while preserving case annotations.
	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		return evals.DeleteExperiments(ctx, db, []string{run2, run3})
	}))

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var expTags, expNotes, caseTags, caseNotes int
		require.NoError(t, db.QueryRow(`select count(*) from eval_tags where scope_kind = 'experiment'`).Scan(&expTags))
		require.NoError(t, db.QueryRow(`select count(*) from eval_notes where scope_kind = 'experiment'`).Scan(&expNotes))
		require.NoError(t, db.QueryRow(`select count(*) from eval_tags where scope_kind = 'case'`).Scan(&caseTags))
		require.NoError(t, db.QueryRow(`select count(*) from eval_notes where scope_kind = 'case'`).Scan(&caseNotes))
		assert.Zero(t, expTags)
		assert.Zero(t, expNotes)
		assert.Equal(t, 1, caseTags)
		assert.Equal(t, 1, caseNotes)
		return nil
	}))

	// Preserved case annotations remain removable even when all runs are gone, and Clear wipes everything.
	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		rem, err := evals.RemoveTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "orca-bench", "shared-task", "flaky", red)
		require.NoError(t, err)
		assert.Empty(t, rem.Tags)

		_, err = evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "orca-bench", "shared-task", "flaky", red)
		// Note: re-adding to a case with 0 remaining runs fails target check; clear all via Clear below.
		require.ErrorIs(t, err, evals.ErrAnnotationTargetNotFound)

		return evals.Clear(ctx, db)
	}))

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var tagCount, noteCount int
		require.NoError(t, db.QueryRow(`select count(*) from eval_tags`).Scan(&tagCount))
		require.NoError(t, db.QueryRow(`select count(*) from eval_notes`).Scan(&noteCount))
		assert.Zero(t, tagCount)
		assert.Zero(t, noteCount)
		return nil
	}))
}
