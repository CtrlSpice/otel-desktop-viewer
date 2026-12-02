//go:build evals

package evals_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/stats"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.uber.org/zap"
)

func ptr[T any](v T) *T { return &v }

func TestDeterministicIdentitiesAndTraceNormalization(t *testing.T) {
	t.Parallel()

	// Experiment ID ignores display name when source_eval_id is recorded.
	idA := evals.ExperimentID("promptfoo", ptr("run-42"), "RAG Suite", "Label A", ptr("gpt-5"), nil, ptr("v1"))
	idB := evals.ExperimentID("promptfoo", ptr("run-42"), "Renamed Suite", "Label B", ptr("gpt-5"), nil, ptr("v1"))
	idC := evals.ExperimentID("promptfoo", ptr("run-42"), "RAG Suite", "Label A", ptr("claude-4"), nil, ptr("v1"))
	assert.Equal(t, idA, idB)
	assert.NotEqual(t, idA, idC)

	// Case ID skips numeric row positions so shared Cases match across runners.
	inVal := evals.StringValue("What is 6 * 7?")
	targetVal := evals.Int64Value(42)
	caseRow0, err := evals.CaseID(ptr("0"), inVal, targetVal)
	require.NoError(t, err)
	caseRow99, err := evals.CaseID(ptr("99"), inVal, targetVal)
	require.NoError(t, err)
	caseAbsent, err := evals.CaseID(nil, inVal, targetVal)
	require.NoError(t, err)
	caseNamed, err := evals.CaseID(ptr("math/6x7"), inVal, targetVal)
	require.NoError(t, err)
	assert.Equal(t, caseAbsent, caseRow0)
	assert.Equal(t, caseRow0, caseRow99)
	assert.NotEqual(t, caseAbsent, caseNamed)

	// Unrecorded vs explicit null vs JSON-looking string vs object stay distinct.
	cUnrecorded, err := evals.CaseID(nil, evals.Unrecorded(), evals.Unrecorded())
	require.NoError(t, err)
	cNull, err := evals.CaseID(nil, evals.NullValue(), evals.Unrecorded())
	require.NoError(t, err)
	cJSONString, err := evals.CaseID(nil, evals.StringValue(`{"a":1}`), evals.Unrecorded())
	require.NoError(t, err)
	cMap, err := evals.CaseID(nil, evals.MapValue(map[string]evals.Value{"a": evals.Int64Value(1)}), evals.Unrecorded())
	require.NoError(t, err)
	assert.NotEqual(t, cUnrecorded, cNull)
	assert.NotEqual(t, cJSONString, cMap)

	// Result ID prefers source_result_id and falls back to (case_id, repeat_index).
	rSrc := evals.ResultID(idA, ptr("res-1"), caseNamed, ptr(uint64(0)))
	rSrcSame := evals.ResultID(idA, ptr("res-1"), caseNamed, ptr(uint64(5)))
	assert.Equal(t, rSrc, rSrcSame)
	rRep0 := evals.ResultID(idA, nil, caseNamed, nil)
	rRep0Explicit := evals.ResultID(idA, nil, caseNamed, ptr(uint64(0)))
	rRep1 := evals.ResultID(idA, nil, caseNamed, ptr(uint64(1)))
	assert.Equal(t, rRep0, rRep0Explicit)
	assert.NotEqual(t, rRep0, rRep1)

	// All-zero trace_id and span_id normalize to nil.
	tidZero, err := evals.NormalizeTraceID(ptr("00000000000000000000000000000000"))
	require.NoError(t, err)
	assert.Nil(t, tidZero)
	tidUUIDZero, err := evals.NormalizeTraceID(ptr("00000000-0000-0000-0000-000000000000"))
	require.NoError(t, err)
	assert.Nil(t, tidUUIDZero)
	tidValid, err := evals.NormalizeTraceID(ptr("0102030405060708090a0b0c0d0e0f10"))
	require.NoError(t, err)
	require.NotNil(t, tidValid)
	assert.Equal(t, "01020304-0506-0708-090a-0b0c0d0e0f10", ingest.FormatUUID(*tidValid))
	_, err = evals.NormalizeTraceID(ptr("not-a-trace-id"))
	require.Error(t, err)

	sidZero, err := evals.NormalizeSpanID(ptr("0000000000000000"), nil)
	require.NoError(t, err)
	assert.Nil(t, sidZero)
	sidNumZero, err := evals.NormalizeSpanID(nil, ptr(uint64(0)))
	require.NoError(t, err)
	assert.Nil(t, sidNumZero)
	sidValid, err := evals.NormalizeSpanID(ptr("000000000000002a"), nil)
	require.NoError(t, err)
	require.NotNil(t, sidValid)
	assert.Equal(t, uint64(42), *sidValid)
}

func TestIngestViewsTypesNullSemanticsAndRedaction(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })

	redactor, err := redaction.WithCustomRules([]string{`^internal_token$`}, []string{`CORP-[0-9]{4}`})
	require.NoError(t, err)

	openAIKey := "sk-proj-" + strings.Repeat("xK9_", 24)
	batch := evals.ExperimentBatch{
		Evaluation:        "Checkout Agent Suite",
		Name:              "GPT-5 Baseline",
		Source:            "inspect_ai",
		SourceEvalID:      ptr("inspect-run-1"),
		SourcePath:        ptr("postgres://admin:topsecret@localhost:5432/evals"),
		Model:             ptr("openai/gpt-5"),
		ObservedTimestamp: 1_700_000_000_000_000_000,
		Cost:              ptr(0.0),
		CostCurrency:      ptr("USD"),
		TraceID:           ptr("00000000000000000000000000000000"),
		SpanID:            ptr(uint64(0)),
		Config: evals.MapValue(map[string]evals.Value{
			"api_key":        evals.StringValue("should-mask-key"),
			"internal_token": evals.StringValue("custom-key-secret"),
			"nested": evals.MapValue(map[string]evals.Value{
				"badge": evals.StringValue("ticket CORP-4242"),
			}),
		}),
		// Planned unrun Case (must be retained alongside executed Case).
		Cases: []evals.CaseInput{
			{
				SourceCaseID: ptr("planned-unrun"),
				Ordinal:      ptr(uint64(1)),
				Name:         ptr("Unrun refund edge case"),
				Input:        evals.StringValue(`{"json_looking":"stay_string"}`),
				Target:       evals.Unrecorded(),
			},
		},
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("0"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("Lookup order total"),
					Input:        evals.StringValue("Find order with " + openAIKey),
					Target:       evals.NullValue(),
				},
				Ordinal:      ptr(uint64(0)),
				Status:       ptr("pass"),
				Output:       evals.ArrayValue(),
				InputTokens:  ptr(uint64(120)),
				OutputTokens: ptr(uint64(30)),
				TotalTokens:  ptr(uint64(150)),
				Cost:         ptr(0.0025),
				CostCurrency: ptr("USD"),
				TraceID:      ptr("11111111222233334444555566667777"),
				SpanIDHex:    ptr("00000000000000ff"),
				Grades: []evals.GradeInput{
					{
						Name:        ptr("accuracy"),
						Grader:      ptr("exact_match"),
						Passed:      ptr(true),
						Score:       ptr(1.0),
						Explanation: ptr("Matched target without leaking " + openAIKey),
					},
				},
				Steps: []evals.StepInput{
					{
						Ordinal: ptr(uint64(0)),
						Kind:    ptr("tool"),
						Name:    ptr("lookup_order"),
						Status:  ptr("ok"),
						Input: evals.MapValue(map[string]evals.Value{
							"order_id": evals.Int64Value(9007199254740993),
						}),
						Output: evals.StringValue("ok CORP-9999"),
					},
				},
			},
		},
	}

	out, err := evals.IngestExperiment(ctx, st, batch, redactor)
	require.NoError(t, err)
	assert.Equal(t, 1, out.WrittenRecords)
	assert.Equal(t, 1, out.WrittenResults)
	assert.Zero(t, out.RejectedResults)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		// Experiment view: all-zero trace_id/span_id normalized to NULL, explicit 0.0 cost preserved,
		// secrets masked while nested map structure stays a map.
		var sourcePath, apiKeyMask, internalMask, nestedKind, badgeText string
		var traceNull, spanNull, metaNull bool
		var expCost float64
		err := db.QueryRow(`select
			source_path,
			config['api_key']::varchar,
			config['internal_token']::varchar,
			otel_value_kind(config['nested']),
			config['nested']['badge']::varchar,
			trace_id is null,
			span_id is null,
			metadata is null,
			cost
		from eval_experiments`).Scan(
			&sourcePath, &apiKeyMask, &internalMask, &nestedKind, &badgeText,
			&traceNull, &spanNull, &metaNull, &expCost,
		)
		require.NoError(t, err)
		assert.Equal(t, "****localhost:5432/evals", sourcePath)
		assert.Equal(t, "****", apiKeyMask)
		assert.Equal(t, "****", internalMask)
		assert.Equal(t, "map", nestedKind)
		assert.Equal(t, "ticket ****", badgeText)
		assert.True(t, traceNull)
		assert.True(t, spanNull)
		assert.True(t, metaNull)
		assert.Equal(t, 0.0, expCost)

		// Cases view: both planned unrun Case and executed Case exist, JSON-looking string stays VARCHAR,
		// unrecorded target is SQL NULL while recorded NullValue is non-null empty Variant, numeric "0" ID was skipped.
		var caseCount int
		require.NoError(t, db.QueryRow(`select count(*) from eval_cases`).Scan(&caseCount))
		assert.Equal(t, 2, caseCount)

		var plannedInputType string
		var plannedTargetNull bool
		require.NoError(t, db.QueryRow(`select variant_typeof(input), target is null
			from eval_cases where source_case_id = 'planned-unrun'`).Scan(&plannedInputType, &plannedTargetNull))
		assert.Equal(t, "VARCHAR", plannedInputType)
		assert.True(t, plannedTargetNull)

		var execInputText, execTargetKind string
		var execSourceCaseNull bool
		require.NoError(t, db.QueryRow(`select source_case_id is null, input::varchar, otel_value_kind(target)
			from eval_cases where source_case_id is null`).Scan(&execSourceCaseNull, &execInputText, &execTargetKind))
		assert.True(t, execSourceCaseNull)
		assert.Equal(t, "Find order with ****", execInputText)
		assert.Equal(t, "empty", execTargetKind)

		// Results view: empty array preserved as array, trace_id and span_id preserved.
		var outKind, traceStr string
		var spanVal uint64
		require.NoError(t, db.QueryRow(`select otel_value_kind(output), trace_id::varchar, span_id
			from eval_results`).Scan(&outKind, &traceStr, &spanVal))
		assert.Equal(t, "array", outKind)
		assert.Equal(t, "11111111-2222-3333-4444-555566667777", traceStr)
		assert.Equal(t, uint64(255), spanVal)

		// Grades and Steps views: exact 64-bit integer and redacted text preserved.
		var gradeTargetKind, explanation string
		require.NoError(t, db.QueryRow(`select target_kind, explanation from eval_grades`).Scan(&gradeTargetKind, &explanation))
		assert.Equal(t, "result", gradeTargetKind)
		assert.Equal(t, "Matched target without leaking ****", explanation)

		var exactOrderID, stepOutput string
		require.NoError(t, db.QueryRow(`select input['order_id']::bigint::varchar, output::varchar from eval_steps`).Scan(&exactOrderID, &stepOutput))
		assert.Equal(t, "9007199254740993", exactOrderID)
		assert.Equal(t, "ok ****", stepOutput)

		// Search values table must contain zero unredacted secret substrings.
		var leaked int
		require.NoError(t, db.QueryRow(`select count(*) from search_values
			where value like '%sk-proj-%' or value like '%topsecret%' or value like '%CORP-%'`).Scan(&leaked))
		assert.Zero(t, leaked)
		return nil
	}))
}

func TestSummaryOnlyExperimentDeduplicationAndGradedRevisions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })

	// 1. Summary-only Experiment with empty results.
	summaryRun := evals.ExperimentBatch{
		Evaluation:        "Harbor Terminal Bench",
		Name:              "Agent Summary",
		Source:            "harbor",
		SourceEvalID:      ptr("harbor-sum-1"),
		ObservedTimestamp: 1_700_000_000_000_000_000,
		SummaryGrades: []evals.GradeInput{
			{Name: ptr("pass_rate"), Score: ptr(0.85), Passed: ptr(true)},
		},
	}
	sumOut, err := evals.IngestExperiment(ctx, st, summaryRun, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, sumOut.WrittenRecords)
	assert.Zero(t, sumOut.WrittenResults)

	// Re-ingesting identical summary-only run writes nothing.
	sumDup, err := evals.IngestExperiment(ctx, st, summaryRun, nil)
	require.NoError(t, err)
	assert.Zero(t, sumDup.WrittenRecords)

	// 2. Multi-result Experiment: re-ingest unchanged, then re-ingest with 1 newly graded Result.
	gradedBatch := evals.ExperimentBatch{
		Evaluation:        "Support Suite",
		Name:              "Prompt v1",
		Source:            "promptfoo",
		SourceEvalID:      ptr("pf-rev-1"),
		ObservedTimestamp: 1_700_000_000_100_000_000,
		Results: []evals.ResultInput{
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("case-a"), Input: evals.StringValue("Question A")},
				Status: ptr("pass"),
				Output: evals.StringValue("Answer A"),
				Grades: []evals.GradeInput{
					{SourceGradeID: ptr("g-a1"), Name: ptr("rubric"), Score: ptr(1.0), Passed: ptr(true)},
				},
			},
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("case-b"), Input: evals.StringValue("Question B")},
				Status: ptr("unscored"),
				Output: evals.StringValue("Answer B"),
				Grades: []evals.GradeInput{
					{SourceGradeID: ptr("g-b-old"), Name: ptr("draft"), Score: ptr(0.5), Explanation: ptr("obsoletetoken")},
				},
			},
		},
	}
	firstOut, err := evals.IngestExperiment(ctx, st, gradedBatch, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, firstOut.WrittenRecords)
	assert.Equal(t, 2, firstOut.WrittenResults)

	dupOut, err := evals.IngestExperiment(ctx, st, gradedBatch, nil)
	require.NoError(t, err)
	assert.Zero(t, dupOut.WrittenRecords)
	assert.Equal(t, 2, dupOut.SkippedUnchanged)

	// Update only case-b with final grade, replacing g-b-old with g-b-final.
	gradedBatch.Results[1].Status = ptr("fail")
	gradedBatch.Results[1].Grades = []evals.GradeInput{
		{SourceGradeID: ptr("g-b-final"), Name: ptr("llm_judge"), Score: ptr(0.0), Passed: ptr(false), Explanation: ptr("finalverdict")},
	}
	revOut, err := evals.IngestExperiment(ctx, st, gradedBatch, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, revOut.WrittenRecords)
	assert.Equal(t, 1, revOut.WrittenResults)
	assert.Equal(t, 1, revOut.SkippedUnchanged)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var resultCount, summaryGrades, resultGrades, obsoleteGrades, obsoleteValues int
		require.NoError(t, db.QueryRow(`select count(*) from eval_results where experiment_id = ?::uuid`,
			ingest.FormatUUID(revOut.ExperimentID)).Scan(&resultCount))
		assert.Equal(t, 2, resultCount)

		require.NoError(t, db.QueryRow(`select count(*) from eval_grades where target_kind = 'experiment'`).Scan(&summaryGrades))
		assert.Equal(t, 1, summaryGrades)
		require.NoError(t, db.QueryRow(`select count(*) from eval_grades where target_kind = 'result'`).Scan(&resultGrades))
		assert.Equal(t, 2, resultGrades)
		require.NoError(t, db.QueryRow(`select count(*) from eval_grades where source_grade_id = 'g-b-old'`).Scan(&obsoleteGrades))
		assert.Zero(t, obsoleteGrades)
		require.NoError(t, db.QueryRow(`select count(*) from search_values where value = 'obsoletetoken'`).Scan(&obsoleteValues))
		assert.Zero(t, obsoleteValues, "superseded grade postings and values must be garbage-collected")
		return nil
	}))
}

func TestContainerFailureAndRowBisectionIntoIngestRejections(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })

	// 1. Broken Experiment header (NaN cost) fails upfront with zero writes and tallies eval_container_invalid.
	nanVal := math.NaN()
	_, err = evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation: "Broken Run",
		Source:     "parquet",
		Cost:       &nanVal,
		Results: []evals.ResultInput{
			{Case: evals.CaseInput{Input: evals.StringValue("never written")}, Output: evals.StringValue("ok")},
		},
	}, nil)
	require.ErrorIs(t, err, evals.ErrInvalidContainer)

	// 2. Single bad Result row (+Inf grade score) is isolated while valid sibling Results commit.
	infVal := math.Inf(1)
	out, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation: "Mixed Batch",
		Source:     "json",
		Results: []evals.ResultInput{
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("good-1"), Input: evals.StringValue("Q1")},
				Output: evals.StringValue("A1"),
			},
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("bad-inf"), Input: evals.StringValue("Q2")},
				Output: evals.StringValue("A2"),
				Grades: []evals.GradeInput{{Name: ptr("broken"), Score: &infVal}},
			},
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("good-2"), Input: evals.StringValue("Q3")},
				Output: evals.StringValue("A3"),
			},
		},
	}, nil)
	require.NoError(t, err)
	assert.Equal(t, 2, out.WrittenResults)
	assert.Equal(t, 1, out.RejectedResults)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var storedResults int
		require.NoError(t, db.QueryRow(`select count(*) from eval_results`).Scan(&storedResults))
		assert.Equal(t, 2, storedResults)

		raw, err := stats.GetStats(ctx, db, 0, 0)
		require.NoError(t, err)
		var parsed struct {
			Rejections []struct {
				Signal      string `json:"signal"`
				Kind        string `json:"kind"`
				Occurrences uint64 `json:"occurrences"`
				Samples     []any  `json:"samples"`
			} `json:"rejections"`
		}
		require.NoError(t, json.Unmarshal(raw, &parsed))
		require.Len(t, parsed.Rejections, 2)
		byKind := map[string]uint64{}
		for _, r := range parsed.Rejections {
			assert.Equal(t, "evals", r.Signal)
			assert.Empty(t, r.Samples)
			byKind[r.Kind] = r.Occurrences
		}
		assert.Equal(t, uint64(1), byKind[evals.KindContainerInvalid])
		assert.Equal(t, uint64(1), byKind[evals.KindEvalRefused])
		return nil
	}))
}

func TestSearchIsolationRetentionPreservationAndManualDeletion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })

	// Ingest one OTLP span and one Eval Experiment.
	td := ptrace.NewTraces()
	sp := td.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp.SetTraceID(pcommon.TraceID{15: 7})
	sp.SetSpanID(pcommon.SpanID{7: 9})
	sp.SetName("checkout-span")
	sp.SetStartTimestamp(100)
	sp.SetEndTimestamp(200)
	sp.Attributes().PutStr("http.route", "/checkout")
	require.NoError(t, st.WithConn(func(conn driver.Conn) error {
		return spans.Ingest(ctx, conn, td)
	}))

	out, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "Retention Safe Suite",
		Name:              "Baseline Experiment",
		Source:            "promptfoo",
		SourceEvalID:      ptr("keep-baseline"),
		ObservedTimestamp: 50,
		Metadata: evals.MapValue(map[string]evals.Value{
			"eval_only_attr": evals.StringValue("uniqueword"),
		}),
		Results: []evals.ResultInput{
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("c1"), Input: evals.StringValue("prompttext")},
				Output: evals.StringValue("needleoutput"),
			},
		},
	}, nil)
	require.NoError(t, err)

	// Unscoped OTLP discovery excludes Evals attributes, while Signal="evals" discovers them.
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		otlpKeys, err := searchindex.Discover(ctx, db, searchindex.DiscoveryOptions{Term: "eval_only_attr"})
		require.NoError(t, err)
		assert.JSONEq(t, `[]`, string(otlpKeys))

		evalKeys, err := searchindex.Discover(ctx, db, searchindex.DiscoveryOptions{Signal: "evals", Term: "eval_only_attr"})
		require.NoError(t, err)
		assert.Contains(t, string(evalKeys), `"eval_only_attr"`)

		// Full-text search over signal="experiment" finds scalar Variant text in Result output.
		node := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "needleoutput"}}
		cte, where, args, err := searchindex.BuildSearchSQL(node, nil, "true", nil, "experiment", "search_record.root_key = e.id::varchar")
		require.NoError(t, err)
		var hits int
		require.NoError(t, db.QueryRowContext(ctx, cte+` select count(*) from eval_experiments e where `+where, args...).Scan(&hits))
		assert.Equal(t, 1, hits)
		return nil
	}))

	// EnforceRetention (db_max_size) never auto-deletes Experiments.
	require.NoError(t, st.EnforceRetention(ctx, 1))
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var expCount int
		require.NoError(t, db.QueryRow(`select count(*) from eval_experiments`).Scan(&expCount))
		assert.Equal(t, 1, expCount)
		return nil
	}))

	// Manual DeleteExperiments removes Experiment, Results, and search_owners cleanly.
	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		return evals.DeleteExperiments(ctx, db, []string{ingest.FormatUUID(out.ExperimentID)})
	}))
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var records, owners, leakedValues int
		require.NoError(t, db.QueryRow(`select count(*) from eval_records`).Scan(&records))
		assert.Zero(t, records)
		require.NoError(t, db.QueryRow(`select count(*) from search_owners where signal = 'experiment'`).Scan(&owners))
		assert.Zero(t, owners)
		require.NoError(t, db.QueryRow(`select count(*) from search_values where value = 'needleoutput'`).Scan(&leakedValues))
		assert.Zero(t, leakedValues)
		return nil
	}))
}

func TestOpenSQLiteReadOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "promptfoo state #1.sqlite")

	// Seed a WAL-mode external SQLite database using the pure-Go driver.
	seedDB, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	_, err = seedDB.ExecContext(ctx, `
		pragma journal_mode = wal;
		create table evals (id text primary key, description text, results_json text);
		insert into evals values ('eval-1', 'Customer support eval', '{"score":0.95}');
	`)
	require.NoError(t, err)
	require.NoError(t, seedDB.Close())

	ro, err := evals.OpenSQLiteReadOnly(ctx, dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ro.Close()) })

	var id, desc, rawJSON string
	require.NoError(t, ro.QueryRowContext(ctx, `select id, description, results_json from evals`).Scan(&id, &desc, &rawJSON))
	assert.Equal(t, "eval-1", id)
	assert.Equal(t, "Customer support eval", desc)
	assert.Equal(t, `{"score":0.95}`, rawJSON)

	// Any write attempt on the read-only handle must fail.
	_, err = ro.ExecContext(ctx, `insert into evals values ('eval-2', 'mutate', '{}')`)
	require.Error(t, err)
	_, err = ro.ExecContext(ctx, `create table injected (x int)`)
	require.Error(t, err)

	// Missing files, directories, and corrupt non-SQLite files fail with ErrSQLiteInvalid.
	_, err = evals.OpenSQLiteReadOnly(ctx, filepath.Join(dir, "missing.sqlite"))
	require.ErrorIs(t, err, evals.ErrSQLiteInvalid)
	_, err = evals.OpenSQLiteReadOnly(ctx, dir)
	require.ErrorIs(t, err, evals.ErrSQLiteInvalid)

	corruptPath := filepath.Join(dir, "corrupt.sqlite")
	require.NoError(t, os.WriteFile(corruptPath, []byte("not a sqlite header at all"), 0o600))
	_, err = evals.OpenSQLiteReadOnly(ctx, corruptPath)
	require.ErrorIs(t, err, evals.ErrSQLiteInvalid)

	emptyPath := filepath.Join(dir, "empty.sqlite")
	require.NoError(t, os.WriteFile(emptyPath, nil, 0o600))
	_, err = evals.OpenSQLiteReadOnly(ctx, emptyPath)
	require.ErrorIs(t, err, evals.ErrSQLiteInvalid)
}

func TestBatchDeduplicationRevisionPruningChunkingAndThreeHopSearch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })

	// 1. Intra-batch duplicate ResultID (last received wins), parallel Steps at same ordinal,
	// and planned Case metadata merged with inline Result Case without ping-ponging on re-ingest.
	batch := evals.ExperimentBatch{
		Evaluation:   "Agentic Coding Suite",
		Name:         "FrontierModelRun",
		Source:       "jsonl",
		SourceEvalID: ptr("jsonl-stream-1"),
		Config:       evals.Unrecorded(),
		Cases: []evals.CaseInput{
			{
				SourceCaseID: ptr("task-1"),
				Name:         ptr("Canonical Case Title"),
				Input:        evals.StringValue("Fix parser bug"),
				Metadata:     evals.MapValue(map[string]evals.Value{"difficulty": evals.StringValue("hard")}),
			},
			{
				SourceCaseID: ptr("unrun-planned"),
				Name:         ptr("Planned even when first result fails"),
				Input:        evals.StringValue("Unrun prompt"),
			},
		},
		Results: []evals.ResultInput{
			// Invalid first Result (NaN cost + poisoned Case name) must neither abort batch nor overwrite task-1's Case name!
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("task-1"), Name: ptr("Poisoned Name"), Input: evals.StringValue("Fix parser bug")},
				Cost:   ptr(math.NaN()),
				Output: evals.StringValue("discarded"),
			},
			// Invalid Result with NaN inside Case.Metadata must isolate to rawSkip rather than aborting batch!
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("bad-case-meta"),
					Input:        evals.StringValue("meta check"),
					Metadata:     evals.MapValue(map[string]evals.Value{"bad": evals.Float64Value(math.NaN())}),
				},
				Output: evals.StringValue("discarded"),
			},
			// Early in-progress line for res-dup (carrying stale Case name that final line overrides).
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("task-1"), Name: ptr("Stale Early Name"), Input: evals.StringValue("Fix parser bug")},
				SourceResultID: ptr("res-dup"),
				Status:         ptr("running"),
				Output:         evals.StringValue("draft answer"),
				Grades: []evals.GradeInput{
					{SourceGradeID: ptr("g-1"), Score: ptr(0.1), Explanation: ptr("stalegrade")},
				},
			},
			// Final completed line for res-dup (must win cleanly) with two parallel tool steps at ordinal 0.
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("task-1"), Input: evals.StringValue("Fix parser bug")},
				SourceResultID: ptr("res-dup"),
				Status:         ptr("pass"),
				Output:         evals.StringValue("verified patch"),
				Grades: []evals.GradeInput{
					{SourceGradeID: ptr("g-1"), Score: ptr(0.5), Explanation: ptr("overwritten")},
					{SourceGradeID: ptr("g-1"), Score: ptr(1.0), Explanation: ptr("deepjudgehit")},
				},
				Steps: []evals.StepInput{
					{Ordinal: ptr(uint64(0)), Kind: ptr("tool"), Name: ptr("bash"), Output: evals.StringValue("first tool output")},
					{Ordinal: ptr(uint64(0)), Kind: ptr("tool"), Name: ptr("bash"), Output: evals.StringValue("secondparallelstep")},
				},
			},
		},
	}

	out, err := evals.IngestExperiment(ctx, st, batch, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, out.WrittenResults)
	assert.Equal(t, 2, out.RejectedResults)

	// Re-ingesting the same valid content must write 0 new records (no Case divergence ping-pong).
	cleanBatch := batch
	cleanBatch.Results = batch.Results[3:]
	dup, err := evals.IngestExperiment(ctx, st, cleanBatch, nil)
	require.NoError(t, err)
	assert.Zero(t, dup.WrittenRecords)
	assert.Equal(t, 1, dup.SkippedUnchanged)

	// Updating Experiment Config from Unrecorded() to empty map {} and then to scalar must be detected.
	cleanBatch.Config = evals.MapValue(nil)
	cfgEmptyOut, err := evals.IngestExperiment(ctx, st, cleanBatch, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, cfgEmptyOut.WrittenRecords)

	cleanBatch.Config = evals.StringValue("profile-alpha")
	cfgScalarOut, err := evals.IngestExperiment(ctx, st, cleanBatch, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, cfgScalarOut.WrittenRecords)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var resStatus, caseName, cfgText string
		var caseCount, gradeCount, stepCount int
		require.NoError(t, db.QueryRow(`select status from eval_results where source_result_id = 'res-dup'`).Scan(&resStatus))
		assert.Equal(t, "pass", resStatus)
		require.NoError(t, db.QueryRow(`select name from eval_cases where source_case_id = 'task-1'`).Scan(&caseName))
		assert.Equal(t, "Canonical Case Title", caseName)
		require.NoError(t, db.QueryRow(`select count(*) from eval_cases where experiment_id = ?::uuid`,
			ingest.FormatUUID(out.ExperimentID)).Scan(&caseCount))
		assert.Equal(t, 2, caseCount)
		require.NoError(t, db.QueryRow(`select count(*) from eval_grades where experiment_id = ?::uuid`,
			ingest.FormatUUID(out.ExperimentID)).Scan(&gradeCount))
		assert.Equal(t, 1, gradeCount)
		require.NoError(t, db.QueryRow(`select count(*) from eval_steps where experiment_id = ?::uuid`,
			ingest.FormatUUID(out.ExperimentID)).Scan(&stepCount))
		assert.Equal(t, 2, stepCount)
		require.NoError(t, db.QueryRow(`select config::varchar from eval_experiments where id = ?::uuid`,
			ingest.FormatUUID(out.ExperimentID)).Scan(&cfgText))
		assert.Equal(t, "profile-alpha", cfgText)

		// 3-hop ancestor chains: (experiment + grade) and (experiment + step).
		for _, leafToken := range []string{"deepjudgehit", "secondparallelstep"} {
			node := &search.QueryNode{
				Type: "group",
				Group: &search.QueryGroup{
					LogicalOperator: "AND",
					Children: []search.QueryNode{
						{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "FrontierModelRun"}},
						{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: leafToken}},
					},
				},
			}
			cte, where, args, err := searchindex.BuildSearchSQL(node, nil, "true", nil, "experiment", "search_record.root_key = e.id::varchar")
			require.NoError(t, err)
			var hits int
			require.NoError(t, db.QueryRowContext(ctx, cte+` select count(*) from eval_experiments e where `+where, args...).Scan(&hits))
			assert.Equal(t, 1, hits, "3-hop parent chain must connect %s up to experiment", leafToken)
		}
		return nil
	}))

	// 2. Large (>512) multi-chunk Experiment + full re-grade pruning superseded eval_records rows.
	const totalRows = 600
	largeResults := make([]evals.ResultInput, totalRows)
	for i := range totalRows {
		cid := "bulk-" + strings.Repeat("0", 4) + string(rune('a'+(i%26))) + "-" + jsonNumber(i)
		largeResults[i] = evals.ResultInput{
			Case:   evals.CaseInput{SourceCaseID: &cid, Input: evals.Int64Value(int64(i))},
			Status: ptr("unscored"),
			Output: evals.StringValue("initial output"),
		}
	}
	largeBatch := evals.ExperimentBatch{
		Evaluation:   "Bulk Chunk Suite",
		Name:         "Chunked Run",
		Source:       "parquet",
		SourceEvalID: ptr("bulk-600"),
		Results:      largeResults,
	}
	bulkOut, err := evals.IngestExperiment(ctx, st, largeBatch, nil)
	require.NoError(t, err)
	assert.Equal(t, 2, bulkOut.WrittenRecords)
	assert.Equal(t, totalRows, bulkOut.WrittenResults)

	// Re-grade all 600 Results. Superseded initial chunks must be pruned so physical record count stays 2 (not 4).
	for i := range totalRows {
		largeBatch.Results[i].Status = ptr("pass")
		largeBatch.Results[i].Grades = []evals.GradeInput{{Name: ptr("auto"), Score: ptr(1.0), Passed: ptr(true)}}
	}
	regradeOut, err := evals.IngestExperiment(ctx, st, largeBatch, nil)
	require.NoError(t, err)
	assert.Equal(t, 2, regradeOut.WrittenRecords)
	assert.Equal(t, totalRows, regradeOut.WrittenResults)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var physicalRecords, maxChunkCases, viewCases, viewResults, viewGrades int
		require.NoError(t, db.QueryRow(`select count(*), max(len(cases)) from eval_records where id = ?::uuid`,
			ingest.FormatUUID(bulkOut.ExperimentID)).Scan(&physicalRecords, &maxChunkCases))
		assert.Equal(t, 2, physicalRecords, "superseded batches must be pruned on full re-grade")
		assert.LessOrEqual(t, maxChunkCases, evals.MaxResultsPerRecord, "cases must stream per bounded chunk")
		require.NoError(t, db.QueryRow(`select count(*) from eval_cases where experiment_id = ?::uuid`,
			ingest.FormatUUID(bulkOut.ExperimentID)).Scan(&viewCases))
		assert.Equal(t, totalRows, viewCases)
		require.NoError(t, db.QueryRow(`select count(*) from eval_results where experiment_id = ?::uuid and status = 'pass'`,
			ingest.FormatUUID(bulkOut.ExperimentID)).Scan(&viewResults))
		assert.Equal(t, totalRows, viewResults)
		require.NoError(t, db.QueryRow(`select count(*) from eval_grades where experiment_id = ?::uuid`,
			ingest.FormatUUID(bulkOut.ExperimentID)).Scan(&viewGrades))
		assert.Equal(t, totalRows, viewGrades)
		return nil
	}))
}

func jsonNumber(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
