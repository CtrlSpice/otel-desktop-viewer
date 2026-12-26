package evals_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"math"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.uber.org/zap"
)

func assertZeroCatalogueOrphans(t *testing.T, db *sql.DB, when string) {
	t.Helper()
	var orphanEvalOwners, orphanPostings, orphanPaths, orphanValues, orphanTokenPostings, orphanTokens, nonAttrPaths int
	require.NoError(t, db.QueryRow(`select count(*) from search_owners where signal='experiment' and (
		root_key not in (select id::varchar from eval_experiments) or
		(owner='experiment' and record_key not in (select id::varchar from eval_experiments)) or
		(owner='case' and record_key not in (select experiment_id::varchar||':'||id::varchar from eval_cases)) or
		(owner='result' and record_key not in (select id::varchar from eval_results)) or
		(owner='grade' and record_key not in (select id::varchar from eval_grades)) or
		(owner='step' and record_key not in (select id::varchar from eval_steps))
	)`).Scan(&orphanEvalOwners), when)
	assert.Zero(t, orphanEvalOwners, "%s: orphan eval owners", when)

	require.NoError(t, db.QueryRow(`select count(*) from search_postings where owner_id not in (select id from search_owners)`).Scan(&orphanPostings), when)
	assert.Zero(t, orphanPostings, "%s: orphan postings", when)

	require.NoError(t, db.QueryRow(`select count(*) from search_paths where id not in (select path_id from search_postings)`).Scan(&orphanPaths), when)
	assert.Zero(t, orphanPaths, "%s: orphan paths", when)

	require.NoError(t, db.QueryRow(`select count(*) from search_values where id not in (select value_id from search_postings)`).Scan(&orphanValues), when)
	assert.Zero(t, orphanValues, "%s: orphan values", when)

	require.NoError(t, db.QueryRow(`select count(*) from search_token_postings where token_id not in (select id from search_tokens) or not (
		(signal = 0::utinyint and root_id in (select try_cast(record_key as uuid) from search_owners where signal='' and owner='resource'))
		or (signal = 1::utinyint and root_id in (select try_cast(record_key as uuid) from search_owners where signal='' and owner='scope'))
		or (signal = 2::utinyint and root_id in (select distinct trace_id from spans))
		or (signal = 3::utinyint and root_id in (select id from logs))
		or (signal = 4::utinyint and root_id in (select distinct id from metric_records))
		or (signal = 5::utinyint and root_id in (select distinct id from eval_experiments))
	)`).Scan(&orphanTokenPostings), when)
	assert.Zero(t, orphanTokenPostings, "%s: orphan token postings", when)

	require.NoError(t, db.QueryRow(`select count(*) from search_tokens where id not in (select token_id from search_token_postings)`).Scan(&orphanTokens), when)
	assert.Zero(t, orphanTokens, "%s: orphan tokens", when)

	require.NoError(t, db.QueryRow(`select count(*) from search_paths where not is_attribute`).Scan(&nonAttrPaths), when)
	assert.Zero(t, nonAttrPaths, "%s: non-attribute paths", when)
}

func TestMultiChunkFreshImportReimportDeleteAndClearOrphans(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	// Seed an OTLP span sharing a text token ("shared-catalogue-token") and an owned attribute.
	td := ptrace.NewTraces()
	sp := td.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp.SetTraceID(pcommon.TraceID{15: 42})
	sp.SetSpanID(pcommon.SpanID{7: 42})
	sp.SetName("shared-catalogue-token")
	sp.SetStartTimestamp(100)
	sp.SetEndTimestamp(200)
	sp.Attributes().PutStr("http.route", "/checkout")
	require.NoError(t, st.WithConn(func(conn driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, conn, redactiontest.SealTraces(t, td))
		return ingestErr
	}))

	// 1. Brand-new 755-case run (2 chunks: 512 + 243 results) plus planned unrun case.
	const totalCases = 755
	results755 := make([]evals.ResultInput, totalCases)
	for i := range totalCases {
		cid := fmt.Sprintf("case-%04d", i)
		outText := fmt.Sprintf("unique-out-%04d", i)
		if i == 0 {
			outText = "shared-catalogue-token"
		}
		results755[i] = evals.ResultInput{
			Case: evals.CaseInput{
				SourceCaseID: &cid,
				Ordinal:      ptr(uint64(i)),
				Name:         ptr(fmt.Sprintf("Task %04d", i)),
				Input:        evals.StringValue(fmt.Sprintf("Prompt %04d", i)),
				Metadata:     evals.MapValue(map[string]evals.Value{"shard": evals.Int64Value(int64(i % 4))}),
			},
			SourceResultID: ptr(fmt.Sprintf("res-%04d", i)),
			Status:         ptr("pass"),
			Output:         evals.StringValue(outText),
			Grades: []evals.GradeInput{
				{
					SourceGradeID: ptr(fmt.Sprintf("g-%04d", i)),
					Name:          ptr("reward"),
					Score:         ptr(1.0),
					Passed:        ptr(true),
					Explanation:   ptr(fmt.Sprintf("explain-init-%04d", i)),
				},
			},
			Steps: []evals.StepInput{
				{
					SourceStepID: ptr(fmt.Sprintf("st-%04d", i)),
					Ordinal:      ptr(uint64(0)),
					Kind:         ptr("tool"),
					Name:         ptr("lookup"),
					Output:       evals.StringValue("ok"),
				},
			},
		}
	}
	batch755 := evals.ExperimentBatch{
		Evaluation:        "scale-bench",
		Name:              "run-755",
		Source:            "harbor",
		SourceEvalID:      ptr("run-755-eval"),
		ObservedTimestamp: 1_700_000_000_000_000_000,
		SummaryGrades: []evals.GradeInput{
			{SourceGradeID: ptr("sg-1"), Name: ptr("reward"), Score: ptr(1.0), Passed: ptr(true)},
		},
		Results: results755,
	}

	out755, err := evals.IngestExperiment(ctx, st, batch755, red)
	require.NoError(t, err)
	assert.Equal(t, 2, out755.WrittenRecords)
	assert.Equal(t, totalCases, out755.WrittenResults)

	// Add a second smaller run with a BisectingWrite split (>512 valid results plus 1 bad NaN score in middle).
	const splitTotal = 520
	badScore := math.NaN()
	splitResults := make([]evals.ResultInput, splitTotal+1)
	for i := range splitTotal + 1 {
		cid := fmt.Sprintf("split-%04d", i)
		ri := evals.ResultInput{
			Case:           evals.CaseInput{SourceCaseID: &cid, Input: evals.StringValue("split-in")},
			SourceResultID: ptr(fmt.Sprintf("sres-%04d", i)),
			Output:         evals.StringValue(fmt.Sprintf("split-out-%04d", i)),
			Grades:         []evals.GradeInput{{Name: ptr("acc"), Score: ptr(1.0)}},
		}
		if i == 260 {
			ri.Grades[0].Score = &badScore
		}
		splitResults[i] = ri
	}
	splitOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:   "scale-bench",
		Name:         "run-bisect",
		Source:       "jsonl",
		SourceEvalID: ptr("run-bisect-eval"),
		Results:      splitResults,
	}, red)
	require.NoError(t, err)
	assert.Equal(t, splitTotal, splitOut.WrittenResults)
	assert.Equal(t, 1, splitOut.RejectedResults)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var recordCount, caseCount, resultCount int
		expUUID := ingest.FormatUUID(out755.ExperimentID)
		require.NoError(t, db.QueryRow(`select count(*) from eval_records where id = ?::uuid`, expUUID).Scan(&recordCount))
		require.NoError(t, db.QueryRow(`select count(*) from eval_cases where experiment_id = ?::uuid`, expUUID).Scan(&caseCount))
		require.NoError(t, db.QueryRow(`select count(*) from eval_results where experiment_id = ?::uuid`, expUUID).Scan(&resultCount))
		assert.Equal(t, 2, recordCount)
		assert.Equal(t, totalCases, caseCount)
		assert.Equal(t, totalCases, resultCount)
		assertZeroCatalogueOrphans(t, db, "after fresh 755-case + bisected ingest")
		return nil
	}))

	// 2. Re-import update replacing grades/explanations on subset of 755-case run.
	batch755.Results[1].Status = ptr("fail")
	batch755.Results[1].Output = evals.StringValue("updated-out-0001")
	batch755.Results[1].Grades = []evals.GradeInput{
		{
			SourceGradeID: ptr("g-0001-v2"),
			Name:          ptr("reward"),
			Score:         ptr(0.0),
			Passed:        ptr(false),
			Explanation:   ptr("explain-updated-0001"),
		},
	}
	updOut, err := evals.IngestExperiment(ctx, st, batch755, red)
	require.NoError(t, err)
	assert.Equal(t, 1, updOut.WrittenRecords)
	assert.Equal(t, 1, updOut.WrittenResults)
	assert.Equal(t, totalCases-1, updOut.SkippedUnchanged)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var oldOut, oldExplain, newExplain int
		require.NoError(t, db.QueryRow(`select count(*) from search_tokens where token = 'unique-out-0001'`).Scan(&oldOut))
		require.NoError(t, db.QueryRow(`select count(*) from search_tokens where token = 'explain-init-0001'`).Scan(&oldExplain))
		require.NoError(t, db.QueryRow(`select count(*) from search_tokens where token = 'explain-updated-0001'`).Scan(&newExplain))
		assert.Zero(t, oldOut)
		assert.Zero(t, oldExplain)
		assert.Equal(t, 1, newExplain)
		assertZeroCatalogueOrphans(t, db, "after re-import update")
		return nil
	}))

	// 3. DeleteRun cleans up run-755 without removing OTLP shared token or sibling run-bisect.
	deleted, err := evals.DeleteRun(ctx, st, ingest.FormatUUID(out755.ExperimentID))
	require.NoError(t, err)
	assert.True(t, deleted)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var run755Owners, sharedTok, spanRouteVal, bisectResults int
		require.NoError(t, db.QueryRow(`select count(*) from search_owners where signal = 'experiment' and root_key = ?`, ingest.FormatUUID(out755.ExperimentID)).Scan(&run755Owners))
		require.NoError(t, db.QueryRow(`select count(*) from search_tokens where token = 'shared-catalogue-token'`).Scan(&sharedTok))
		require.NoError(t, db.QueryRow(`select count(*) from search_values where value = '/checkout'`).Scan(&spanRouteVal))
		require.NoError(t, db.QueryRow(`select count(*) from eval_results`).Scan(&bisectResults))
		assert.Zero(t, run755Owners)
		assert.Equal(t, 1, sharedTok, "OTLP span sharing token must keep search_tokens intact")
		assert.Equal(t, 1, spanRouteVal)
		assert.Equal(t, splitTotal, bisectResults)
		assertZeroCatalogueOrphans(t, db, "after DeleteRun")
		return nil
	}))

	// 4. Clear removes remaining evals while leaving OTLP span catalogue intact.
	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		return evals.Clear(ctx, db)
	}))

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var evalOwners, evalRows, spanCount, sharedTok int
		require.NoError(t, db.QueryRow(`select count(*) from search_owners where signal = 'experiment'`).Scan(&evalOwners))
		require.NoError(t, db.QueryRow(`select count(*) from eval_records`).Scan(&evalRows))
		require.NoError(t, db.QueryRow(`select count(*) from spans`).Scan(&spanCount))
		require.NoError(t, db.QueryRow(`select count(*) from search_tokens where token = 'shared-catalogue-token'`).Scan(&sharedTok))
		assert.Zero(t, evalOwners)
		assert.Zero(t, evalRows)
		assert.Equal(t, 1, spanCount)
		assert.Equal(t, 1, sharedTok)
		assertZeroCatalogueOrphans(t, db, "after Clear")
		return nil
	}))
}
