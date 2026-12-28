package evals_test

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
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
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.uber.org/zap"
	"modernc.org/sqlite"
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

	// Case ID ignores CaseInput.Ordinal, normalizes whitespace-only source IDs to nil,
	// and preserves distinct numeric task IDs ("1001" vs "1002") even when Input matches.
	inVal := evals.StringValue("What is 6 * 7?")
	targetVal := evals.Int64Value(42)
	caseAbsent, err := evals.CaseID(nil, inVal, targetVal)
	require.NoError(t, err)
	caseBlank, err := evals.CaseID(ptr("   "), inVal, targetVal)
	require.NoError(t, err)
	case1001, err := evals.CaseID(ptr("1001"), inVal, targetVal)
	require.NoError(t, err)
	case1002, err := evals.CaseID(ptr("1002"), inVal, targetVal)
	require.NoError(t, err)
	caseNamed, err := evals.CaseID(ptr("math/6x7"), inVal, targetVal)
	require.NoError(t, err)
	assert.Equal(t, caseAbsent, caseBlank)
	assert.NotEqual(t, caseAbsent, case1001)
	assert.NotEqual(t, case1001, case1002)
	assert.NotEqual(t, caseAbsent, caseNamed)
	assert.Nil(t, evals.CleanOptionalID(nil))
	assert.Nil(t, evals.CleanOptionalID(ptr(" \t ")))
	assert.Equal(t, "1001", *evals.CleanOptionalID(ptr(" 1001 ")))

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

	openAIKeyA := "sk-proj-" + strings.Repeat("aA1_", 24)
	openAIKeyB := "sk-proj-" + strings.Repeat("bB2_", 24)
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
			openAIKeyA:       evals.StringValue("first-secret-key-entry"),
			openAIKeyB:       evals.StringValue("second-secret-key-entry"),
			"secret_bytes":   evals.BytesValue([]byte("raw " + openAIKeyA + " end")),
			"binary_bytes":   evals.BytesValue([]byte{0x00, 0xff}),
			"nested": evals.MapValue(map[string]evals.Value{
				"badge": evals.StringValue("ticket CORP-4242"),
			}),
		}),
		Metadata: evals.MapValue(map[string]evals.Value{
			"suite_env": evals.StringValue("staging"),
		}),
		// Planned unrun Case (must be retained alongside executed Cases).
		Cases: []evals.CaseInput{
			{
				SourceCaseID: ptr("planned-unrun"),
				Ordinal:      ptr(uint64(2)),
				Name:         ptr("Unrun refund edge case"),
				Input:        evals.StringValue(`{"json_looking":"stay_string"}`),
				Target:       evals.Unrecorded(),
				Metadata:     evals.MapValue(map[string]evals.Value{"case_tier": evals.StringValue("smoke")}),
			},
		},
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("   "),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("Lookup order total A"),
					Input:        evals.StringValue("Find order with " + openAIKeyA),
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
						Explanation: ptr("Matched target without leaking " + openAIKeyA),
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
			// Distinct secret prompt with no SourceCaseID must not collide with the first Case.
			{
				Case: evals.CaseInput{
					Ordinal: ptr(uint64(1)),
					Name:    ptr("Lookup order total B"),
					Input:   evals.StringValue("Find order with " + openAIKeyB),
					Target:  evals.NullValue(),
				},
				Ordinal: ptr(uint64(1)),
				Status:  ptr("pass"),
				Output:  evals.StringValue("second output"),
			},
		},
	}

	out, err := evals.IngestExperiment(ctx, st, batch, redactor)
	require.NoError(t, err)
	assert.Equal(t, 1, out.WrittenRecords)
	assert.Equal(t, 2, out.WrittenResults)
	assert.Zero(t, out.RejectedResults)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var sourcePath, apiKeyMask, internalMask, keyMask1, keyMask2, nestedKind, badgeText string
		var secretBlob, binaryBlob []byte
		var traceNull, spanNull bool
		var expCost float64
		err := db.QueryRow(`select
			source_path,
			config['api_key']::varchar,
			config['internal_token']::varchar,
			config['**** (1)']::varchar,
			config['**** (2)']::varchar,
			config['secret_bytes']::blob,
			config['binary_bytes']::blob,
			otel_value_kind(config['nested']),
			config['nested']['badge']::varchar,
			trace_id is null,
			span_id is null,
			cost
		from eval_experiments`).Scan(
			&sourcePath, &apiKeyMask, &internalMask, &keyMask1, &keyMask2,
			&secretBlob, &binaryBlob, &nestedKind, &badgeText,
			&traceNull, &spanNull, &expCost,
		)
		require.NoError(t, err)
		assert.Equal(t, "****localhost:5432/evals", sourcePath)
		assert.Equal(t, "****", apiKeyMask)
		assert.Equal(t, "****", internalMask)
		assert.Equal(t, "first-secret-key-entry", keyMask1)
		assert.Equal(t, "second-secret-key-entry", keyMask2)
		assert.Equal(t, []byte("raw **** end"), secretBlob)
		assert.True(t, bytes.Equal([]byte{0x00, 0xff}, binaryBlob))
		assert.Equal(t, "map", nestedKind)
		assert.Equal(t, "ticket ****", badgeText)
		assert.True(t, traceNull)
		assert.True(t, spanNull)
		assert.Equal(t, 0.0, expCost)

		// Planned Case plus both distinct secret Cases survive without colliding (3 total).
		var caseCount, unnamedCount int
		require.NoError(t, db.QueryRow(`select count(*), count(*) filter (where source_case_id is null) from eval_cases`).Scan(&caseCount, &unnamedCount))
		assert.Equal(t, 3, caseCount)
		assert.Equal(t, 2, unnamedCount)

		var plannedInputType string
		var plannedTargetNull bool
		require.NoError(t, db.QueryRow(`select variant_typeof(input), target is null
			from eval_cases where source_case_id = 'planned-unrun'`).Scan(&plannedInputType, &plannedTargetNull))
		assert.Equal(t, "VARCHAR", plannedInputType)
		assert.True(t, plannedTargetNull)

		var execInputText, execTargetKind string
		require.NoError(t, db.QueryRow(`select input::varchar, otel_value_kind(target)
			from eval_cases where source_case_id is null order by ordinal limit 1`).Scan(&execInputText, &execTargetKind))
		assert.Equal(t, "Find order with ****", execInputText)
		assert.Equal(t, "empty", execTargetKind)

		// Experiment and Case metadata keep their own attribute_scope instead of OTLP metric 'metadata'.
		var expMetaScope, caseMetaScope string
		require.NoError(t, db.QueryRow(`select attribute_scope from search_paths where owner = 'experiment' and key = 'suite_env'`).Scan(&expMetaScope))
		require.NoError(t, db.QueryRow(`select attribute_scope from search_paths where owner = 'case' and key = 'case_tier'`).Scan(&caseMetaScope))
		assert.Equal(t, "experiment", expMetaScope)
		assert.Equal(t, "case", caseMetaScope)

		// Results view: empty array preserved as array, trace_id and span_id preserved.
		var outKind, traceStr string
		var spanVal uint64
		require.NoError(t, db.QueryRow(`select otel_value_kind(output), trace_id::varchar, span_id
			from eval_results where ordinal = 0`).Scan(&outKind, &traceStr, &spanVal))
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

		// Search paths, values, and tokens must contain zero unredacted secret substrings.
		var leaked int
		require.NoError(t, db.QueryRow(`select
			(select count(*) from search_values where value like '%sk-proj-%' or value like '%topsecret%' or value like '%CORP-%') +
			(select count(*) from search_paths where key like '%sk-proj-%' or key_text like '%sk-proj-%') +
			(select count(*) from search_tokens where token like '%sk-proj-%' or token like '%topsecret%' or token like '%corp-%')`).Scan(&leaked))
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
	red := redactiontest.Default(t)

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
	sumOut, err := evals.IngestExperiment(ctx, st, summaryRun, red)
	require.NoError(t, err)
	assert.Equal(t, 1, sumOut.WrittenRecords)
	assert.Zero(t, sumOut.WrittenResults)

	// Re-ingesting identical summary-only run writes nothing.
	sumDup, err := evals.IngestExperiment(ctx, st, summaryRun, red)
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
	firstOut, err := evals.IngestExperiment(ctx, st, gradedBatch, red)
	require.NoError(t, err)
	assert.Equal(t, 1, firstOut.WrittenRecords)
	assert.Equal(t, 2, firstOut.WrittenResults)

	dupOut, err := evals.IngestExperiment(ctx, st, gradedBatch, red)
	require.NoError(t, err)
	assert.Zero(t, dupOut.WrittenRecords)
	assert.Equal(t, 2, dupOut.SkippedUnchanged)

	// Update only case-b with final grade, replacing g-b-old with g-b-final while chunk 1 survives for case-a.
	gradedBatch.Results[1].Status = ptr("fail")
	gradedBatch.Results[1].Grades = []evals.GradeInput{
		{SourceGradeID: ptr("g-b-final"), Name: ptr("llm_judge"), Score: ptr(0.0), Passed: ptr(false), Explanation: ptr("finalverdict")},
	}
	revOut, err := evals.IngestExperiment(ctx, st, gradedBatch, red)
	require.NoError(t, err)
	assert.Equal(t, 1, revOut.WrittenRecords)
	assert.Equal(t, 1, revOut.WrittenResults)
	assert.Equal(t, 1, revOut.SkippedUnchanged)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var resultCount, summaryGrades, resultGrades, obsoleteGrades, physicalObsoleteGrades, obsoleteTokens, finalTokens int
		require.NoError(t, db.QueryRow(`select count(*) from eval_results where experiment_id = ?::uuid`,
			ingest.FormatUUID(revOut.ExperimentID)).Scan(&resultCount))
		assert.Equal(t, 2, resultCount)

		require.NoError(t, db.QueryRow(`select count(*) from eval_grades where target_kind = 'experiment'`).Scan(&summaryGrades))
		assert.Equal(t, 1, summaryGrades)
		require.NoError(t, db.QueryRow(`select count(*) from eval_grades where target_kind = 'result'`).Scan(&resultGrades))
		assert.Equal(t, 2, resultGrades)
		require.NoError(t, db.QueryRow(`select count(*) from eval_grades where source_grade_id = 'g-b-old'`).Scan(&obsoleteGrades))
		assert.Zero(t, obsoleteGrades)
		require.NoError(t, db.QueryRow(`select count(*) from (select unnest(grades) as g from eval_records where id = ?::uuid)
			where g.source_grade_id = 'g-b-old' or g.explanation = 'obsoletetoken'`,
			ingest.FormatUUID(revOut.ExperimentID)).Scan(&physicalObsoleteGrades))
		assert.Zero(t, physicalObsoleteGrades, "superseded grade payloads must be stripped from surviving older eval_records chunks")
		require.NoError(t, db.QueryRow(`select count(*) from search_tokens where token = 'obsoletetoken'`).Scan(&obsoleteTokens))
		assert.Zero(t, obsoleteTokens, "superseded grade postings and tokens must be garbage-collected")
		require.NoError(t, db.QueryRow(`select count(*) from search_tokens where token = 'finalverdict'`).Scan(&finalTokens))
		assert.Equal(t, 1, finalTokens)
		return nil
	}))
}

func TestIncrementalBatchInheritanceAndObservedTimestampUpdates(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	initial := evals.ExperimentBatch{
		Evaluation:        "Incremental Suite",
		Name:              "Run Alpha",
		Source:            "jsonl",
		SourceEvalID:      ptr("inc-alpha"),
		SourcePath:        ptr("/runs/alpha.jsonl"),
		Config:            evals.MapValue(map[string]evals.Value{"temperature": evals.Float64Value(0.2)}),
		Metadata:          evals.MapValue(map[string]evals.Value{"commit": evals.StringValue("abc1234")}),
		ObservedTimestamp: 1_000,
		StartTime:         ptr(uint64(100)),
		EndTime:           ptr(uint64(500)),
		Duration:          ptr(uint64(400)),
		InputTokens:       ptr(uint64(10)),
		OutputTokens:      ptr(uint64(20)),
		TotalTokens:       ptr(uint64(30)),
		Cost:              ptr(0.05),
		CostCurrency:      ptr("USD"),
		TraceID:           ptr("11111111222233334444555566667777"),
		SpanID:            ptr(uint64(77)),
		SummaryGrades: []evals.GradeInput{
			{SourceGradeID: ptr("sg-1"), Name: ptr("overall"), Score: ptr(0.9), ObservedTimestamp: ptr(uint64(1_100))},
		},
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("1001"),
					Ordinal:      ptr(uint64(0)),
					Name:         ptr("Rich Case One"),
					Input:        evals.StringValue("shared prompt"),
					Metadata:     evals.MapValue(map[string]evals.Value{"tier": evals.StringValue("gold")}),
				},
				SourceResultID:    ptr("res-1"),
				Status:            ptr("running"),
				Output:            evals.StringValue("draft"),
				ObservedTimestamp: ptr(uint64(1_200)),
				Grades: []evals.GradeInput{
					{SourceGradeID: ptr("rg-1"), Name: ptr("judge"), Score: ptr(0.5), ObservedTimestamp: ptr(uint64(1_300))},
				},
				Steps: []evals.StepInput{
					{SourceStepID: ptr("st-1"), Kind: ptr("tool"), Name: ptr("search"), ObservedTimestamp: ptr(uint64(1_400))},
				},
			},
		},
	}

	out1, err := evals.IngestExperiment(ctx, st, initial, red)
	require.NoError(t, err)
	assert.Equal(t, 1, out1.WrittenRecords)

	// Re-importing with ObservedTimestamp: 0 inherits stored observed_timestamp and writes 0 rows.
	zeroObsDup := initial
	zeroObsDup.ObservedTimestamp = 0
	dupOut, err := evals.IngestExperiment(ctx, st, zeroObsDup, red)
	require.NoError(t, err)
	assert.Zero(t, dupOut.WrittenRecords)
	assert.Equal(t, 1, dupOut.SkippedUnchanged)

	// Incremental Result batch omits Experiment header fields, SummaryGrades, and Case enrichment fields,
	// and adds numeric SourceCaseID "1002" sharing the same Input text.
	incremental := evals.ExperimentBatch{
		Evaluation:   "Incremental Suite",
		Name:         "Run Alpha",
		Source:       "jsonl",
		SourceEvalID: ptr("inc-alpha"),
		Results: []evals.ResultInput{
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("1001"),
					Input:        evals.StringValue("shared prompt"),
				},
				SourceResultID:    ptr("res-1"),
				Status:            ptr("pass"),
				Output:            evals.StringValue("final"),
				ObservedTimestamp: ptr(uint64(2_200)),
				Grades: []evals.GradeInput{
					{SourceGradeID: ptr("rg-1"), Name: ptr("judge"), Score: ptr(0.5), ObservedTimestamp: ptr(uint64(2_300))},
				},
				Steps: []evals.StepInput{
					{SourceStepID: ptr("st-1"), Kind: ptr("tool"), Name: ptr("search"), ObservedTimestamp: ptr(uint64(2_400))},
				},
			},
			{
				Case: evals.CaseInput{
					SourceCaseID: ptr("1002"),
					Ordinal:      ptr(uint64(1)),
					Name:         ptr("Rich Case Two"),
					Input:        evals.StringValue("shared prompt"),
				},
				SourceResultID: ptr("res-2"),
				Status:         ptr("pass"),
				Output:         evals.StringValue("second result"),
			},
		},
	}
	incOut, err := evals.IngestExperiment(ctx, st, incremental, red)
	require.NoError(t, err)
	assert.Equal(t, 1, incOut.WrittenRecords)
	assert.Equal(t, 2, incOut.WrittenResults)

	// Explicit Experiment ObservedTimestamp update writes a new header revision.
	obsUpdate := evals.ExperimentBatch{
		Evaluation:        "Incremental Suite",
		Name:              "Run Alpha",
		Source:            "jsonl",
		SourceEvalID:      ptr("inc-alpha"),
		ObservedTimestamp: 9_999,
	}
	obsOut, err := evals.IngestExperiment(ctx, st, obsUpdate, red)
	require.NoError(t, err)
	assert.Equal(t, 1, obsOut.WrittenRecords)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var srcPath, commitTag, currency, traceStr string
		var temp, cost float64
		var expObs, startT, endT, dur, inTok, outTok, totTok, spanVal uint64
		require.NoError(t, db.QueryRow(`select
			source_path, config['temperature']::double, metadata['commit']::varchar,
			observed_timestamp, start_time, end_time, duration,
			input_tokens, output_tokens, total_tokens, cost, cost_currency, trace_id::varchar, span_id
			from eval_experiments where id = ?::uuid`, ingest.FormatUUID(out1.ExperimentID)).Scan(
			&srcPath, &temp, &commitTag, &expObs, &startT, &endT, &dur,
			&inTok, &outTok, &totTok, &cost, &currency, &traceStr, &spanVal,
		))
		assert.Equal(t, "/runs/alpha.jsonl", srcPath)
		assert.Equal(t, 0.2, temp)
		assert.Equal(t, "abc1234", commitTag)
		assert.Equal(t, uint64(9_999), expObs)
		assert.Equal(t, uint64(100), startT)
		assert.Equal(t, uint64(500), endT)
		assert.Equal(t, uint64(400), dur)
		assert.Equal(t, uint64(10), inTok)
		assert.Equal(t, uint64(20), outTok)
		assert.Equal(t, uint64(30), totTok)
		assert.Equal(t, 0.05, cost)
		assert.Equal(t, "USD", currency)
		assert.Equal(t, "11111111-2222-3333-4444-555566667777", traceStr)
		assert.Equal(t, uint64(77), spanVal)

		var summaryCount, caseCount int
		require.NoError(t, db.QueryRow(`select count(*) from eval_grades where target_kind = 'experiment'`).Scan(&summaryCount))
		assert.Equal(t, 1, summaryCount, "omitted SummaryGrades must inherit stored summary grades")
		require.NoError(t, db.QueryRow(`select count(*) from eval_cases`).Scan(&caseCount))
		assert.Equal(t, 2, caseCount, "numeric task IDs 1001 and 1002 must stay distinct")

		var c1Name, c1Tier string
		var c1Ord uint64
		require.NoError(t, db.QueryRow(`select ordinal, name, metadata['tier']::varchar
			from eval_cases where source_case_id = '1001'`).Scan(&c1Ord, &c1Name, &c1Tier))
		assert.Equal(t, uint64(0), c1Ord)
		assert.Equal(t, "Rich Case One", c1Name)
		assert.Equal(t, "gold", c1Tier)

		var resObs, gradeObs, stepObs uint64
		require.NoError(t, db.QueryRow(`select observed_timestamp from eval_results where source_result_id = 'res-1'`).Scan(&resObs))
		require.NoError(t, db.QueryRow(`select observed_timestamp from eval_grades where source_grade_id = 'rg-1'`).Scan(&gradeObs))
		require.NoError(t, db.QueryRow(`select observed_timestamp from eval_steps where source_step_id = 'st-1'`).Scan(&stepObs))
		assert.Equal(t, uint64(2_200), resObs)
		assert.Equal(t, uint64(2_300), gradeObs)
		assert.Equal(t, uint64(2_400), stepObs)
		return nil
	}))
}

func TestContainerFailureAndRowBisectionIntoIngestRejections(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	// 1. Broken Experiment header (NaN cost) fails upfront with zero writes and tallies eval_container_invalid.
	nanVal := math.NaN()
	_, err = evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation: "Broken Run",
		Source:     "parquet",
		Cost:       &nanVal,
		Results: []evals.ResultInput{
			{Case: evals.CaseInput{Input: evals.StringValue("never written")}, Output: evals.StringValue("ok")},
		},
	}, red)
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
	}, red)
	require.NoError(t, err)
	assert.Equal(t, 2, out.WrittenResults)
	assert.Equal(t, 1, out.RejectedResults)

	// 2b. Unseen Experiment batch whose Results all fail writes no phantom empty Run while still tallying eval_refused.
	allBadOut, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation: "All Bad Batch",
		Source:     "json",
		Results: []evals.ResultInput{
			{
				Case:     evals.CaseInput{SourceCaseID: ptr("bad-row-1")},
				RowError: errors.New("corrupt line 1"),
			},
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("bad-row-2")},
				Output: evals.StringValue("A2"),
				Grades: []evals.GradeInput{{Name: ptr("broken"), Score: &infVal}},
			},
		},
	}, red)
	require.NoError(t, err)
	assert.Zero(t, allBadOut.WrittenRecords)
	assert.Zero(t, allBadOut.WrittenResults)
	assert.Equal(t, 2, allBadOut.RejectedResults)
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var phantomCount int
		require.NoError(t, db.QueryRow(`select count(*) from eval_experiments where evaluation = 'All Bad Batch'`).Scan(&phantomCount))
		assert.Zero(t, phantomCount)
		return nil
	}))

	// Record one OTLP traces rejection so evals.Clear can verify signal isolation.
	require.NoError(t, st.WithConn(func(conn driver.Conn) error {
		return ingest.RecordRejections(ctx, conn, []ingest.RejectionRecord{
			{Signal: "traces", Kind: "span_refused", Count: 1},
		})
	}))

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
		require.Len(t, parsed.Rejections, 3)
		byKind := map[string]uint64{}
		for _, r := range parsed.Rejections {
			byKind[r.Kind] = r.Occurrences
		}
		assert.Equal(t, uint64(1), byKind[evals.KindContainerInvalid])
		assert.Equal(t, uint64(3), byKind[evals.KindEvalRefused])
		assert.Equal(t, uint64(1), byKind["span_refused"])
		return nil
	}))

	// evals.Clear wipes stored Experiments, catalogue entries, and evals rejections while keeping OTLP rejections.
	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		return evals.Clear(ctx, db)
	}))
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var evalRows, evalRej, traceRej int
		require.NoError(t, db.QueryRow(`select count(*) from eval_records`).Scan(&evalRows))
		require.NoError(t, db.QueryRow(`select count(*) from ingest_rejections where signal = 'evals'`).Scan(&evalRej))
		require.NoError(t, db.QueryRow(`select count(*) from ingest_rejections where signal = 'traces'`).Scan(&traceRej))
		assert.Zero(t, evalRows)
		assert.Zero(t, evalRej)
		assert.Equal(t, 1, traceRej)
		return nil
	}))
}

func TestSearchIsolationRetentionPreservationAndManualDeletion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	// Ingest one OTLP span and one Eval Experiment with two sibling Results.
	td := ptrace.NewTraces()
	sp := td.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp.SetTraceID(pcommon.TraceID{15: 7})
	sp.SetSpanID(pcommon.SpanID{7: 9})
	sp.SetName("checkout-span")
	sp.SetStartTimestamp(100)
	sp.SetEndTimestamp(200)
	sp.Attributes().PutStr("http.route", "/checkout")
	require.NoError(t, st.WithConn(func(conn driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, conn, redactiontest.SealTraces(t, td))
		return ingestErr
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
		SummaryGrades: []evals.GradeInput{
			{Name: ptr("suite_gate"), Passed: ptr(true), Explanation: ptr("summaryverdict")},
		},
		Results: []evals.ResultInput{
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("c1"), Input: evals.StringValue("prompttext")},
				Output: evals.StringValue("needleoutput"),
				Grades: []evals.GradeInput{
					{Name: ptr("rubric"), Passed: ptr(true), Explanation: ptr("gradealpha")},
				},
				Steps: []evals.StepInput{
					{Kind: ptr("tool"), Name: ptr("lookup"), Output: evals.StringValue("stepalpha")},
				},
			},
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("c2"), Input: evals.StringValue("otherprompt")},
				Output: evals.StringValue("otheroutput"),
				Grades: []evals.GradeInput{
					{Name: ptr("rubric"), Passed: ptr(false), Explanation: ptr("gradebeta")},
				},
				Steps: []evals.StepInput{
					{Kind: ptr("llm"), Name: ptr("draft"), Output: evals.StringValue("stepbeta")},
				},
			},
		},
	}, red)
	require.NoError(t, err)

	evalMapper := search.Resolver("experiment", map[string]search.ValueOwner{
		"experiment": {},
		"case":       {Correlation: "eval_cases c where c.experiment_id = e.id"},
		"result":     {Correlation: "eval_results r where r.experiment_id = e.id"},
		"grade":      {Correlation: "eval_grades g where g.experiment_id = e.id"},
		"step":       {Correlation: "eval_steps st where st.experiment_id = e.id"},
	}, func(f *search.FieldDefinition) (search.ResolvedExpression, error) {
		switch f.Name {
		case "step.kind":
			return search.Text("st.kind"), nil
		case "grade.explanation":
			return search.Text("g.explanation"), nil
		default:
			return search.Text("e.name"), nil
		}
	}, search.RejectUnindexedText)

	countExpSearch := func(db *sql.DB, node *search.QueryNode) int {
		cte, where, args, err := searchindex.BuildSearchSQL(node, evalMapper, "true", nil, "experiment", "search_record.root_key = e.id::varchar")
		require.NoError(t, err)
		var hits int
		require.NoError(t, db.QueryRowContext(ctx, cte+` select count(*) from eval_experiments e where `+where, args...).Scan(&hits))
		return hits
	}

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		otlpKeys, err := searchindex.Discover(ctx, db, searchindex.DiscoveryOptions{Term: "eval_only_attr"})
		require.NoError(t, err)
		assert.JSONEq(t, `[]`, string(otlpKeys))

		evalKeys, err := searchindex.Discover(ctx, db, searchindex.DiscoveryOptions{Signal: "evals", Term: "eval_only_attr"})
		require.NoError(t, err)
		assert.Contains(t, string(evalKeys), `"eval_only_attr"`)

		// Positive text match on Result output.
		assert.Equal(t, 1, countExpSearch(db, &search.QueryNode{
			Type:  "text",
			Query: &search.Query{FieldOperator: "CONTAINS", Value: "needleoutput"},
		}))

		// NOT CONTAINS excludes the Experiment when a child Step or Grade contains the token.
		assert.Zero(t, countExpSearch(db, &search.QueryNode{
			Type:  "text",
			Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: "stepalpha"},
		}))
		assert.Equal(t, 1, countExpSearch(db, &search.QueryNode{
			Type:  "text",
			Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: "absenttoken"},
		}))

		// Step + Grade on the same Result (c1) matches, while Step (c1) + Grade (c2) does not pool across sibling Results.
		assert.Equal(t, 1, countExpSearch(db, &search.QueryNode{
			Type: "group",
			Group: &search.QueryGroup{
				LogicalOperator: "AND",
				Children: []search.QueryNode{
					{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "stepalpha"}},
					{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "gradealpha"}},
				},
			},
		}))
		assert.Zero(t, countExpSearch(db, &search.QueryNode{
			Type: "group",
			Group: &search.QueryGroup{
				LogicalOperator: "AND",
				Children: []search.QueryNode{
					{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "stepalpha"}},
					{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "gradebeta"}},
				},
			},
		}))

		// SummaryGrade + Result on the same Experiment matches.
		assert.Equal(t, 1, countExpSearch(db, &search.QueryNode{
			Type: "group",
			Group: &search.QueryGroup{
				LogicalOperator: "AND",
				Children: []search.QueryNode{
					{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "summaryverdict"}},
					{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "otheroutput"}},
				},
			},
		}))

		// Native child field predicates (step.kind + grade.explanation) respect Result boundaries.
		assert.Equal(t, 1, countExpSearch(db, &search.QueryNode{
			Type: "group",
			Group: &search.QueryGroup{
				LogicalOperator: "AND",
				Children: []search.QueryNode{
					{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{SearchScope: "field", Name: "step.kind"}, FieldOperator: "=", Value: "tool"}},
					{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{SearchScope: "field", Name: "grade.explanation"}, FieldOperator: "=", Value: "gradealpha"}},
				},
			},
		}))
		assert.Zero(t, countExpSearch(db, &search.QueryNode{
			Type: "group",
			Group: &search.QueryGroup{
				LogicalOperator: "AND",
				Children: []search.QueryNode{
					{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{SearchScope: "field", Name: "step.kind"}, FieldOperator: "=", Value: "tool"}},
					{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{SearchScope: "field", Name: "grade.explanation"}, FieldOperator: "=", Value: "gradebeta"}},
				},
			},
		}))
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
		var records, owners, leakedTokens int
		require.NoError(t, db.QueryRow(`select count(*) from eval_records`).Scan(&records))
		assert.Zero(t, records)
		require.NoError(t, db.QueryRow(`select count(*) from search_owners where signal = 'experiment'`).Scan(&owners))
		assert.Zero(t, owners)
		require.NoError(t, db.QueryRow(`select count(*) from search_tokens where token = 'needleoutput'`).Scan(&leakedTokens))
		assert.Zero(t, leakedTokens)
		return nil
	}))

	// Summary-only Experiment with two SummaryGrades matches CONTAINS across both grades,
	// whereas a quoted multi-word phrase matches only within a single owner.
	_, err = evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:   "Summary Only Search Suite",
		Name:         "Summary Gate Run",
		Source:       "harbor",
		SourceEvalID: ptr("summary-only-two-grades"),
		SummaryGrades: []evals.GradeInput{
			{Name: ptr("pass_gate"), Passed: ptr(true), Explanation: ptr("sumgradeone payment")},
			{Name: ptr("latency_gate"), Passed: ptr(true), Explanation: ptr("sumgradetwo retry")},
		},
	}, red)
	require.NoError(t, err)
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		assert.Equal(t, 1, countExpSearch(db, &search.QueryNode{
			Type: "group",
			Group: &search.QueryGroup{
				LogicalOperator: "AND",
				Children: []search.QueryNode{
					{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "sumgradeone"}},
					{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "sumgradetwo"}},
				},
			},
		}))
		assert.Equal(t, 1, countExpSearch(db, &search.QueryNode{
			Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: `"sumgradeone payment"`},
		}), "quoted phrase matches tokens on the same owner")
		assert.Zero(t, countExpSearch(db, &search.QueryNode{
			Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: `"sumgradeone sumgradetwo"`},
		}), "quoted multi-word phrase requires same owner")
		assert.Equal(t, 1, countExpSearch(db, &search.QueryNode{
			Type: "text", Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: `"sumgradeone sumgradetwo"`},
		}), "negated quoted phrase must not exclude when words sit on separate owners")
		assert.Equal(t, 1, countExpSearch(db, &search.QueryNode{
			Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "sumgrade"},
		}), "3+ byte prefix matches via trigram token search")
		assert.Equal(t, 1, countExpSearch(db, &search.QueryNode{
			Type: "group",
			Group: &search.QueryGroup{
				LogicalOperator: "OR",
				Children: []search.QueryNode{
					{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{SearchScope: "field", Name: "grade.explanation"}, FieldOperator: "=", Value: "sumgradeone payment"}},
					{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: `"absent token phrase"`}},
				},
			},
		}), "OR of grade predicate and quoted phrase compiles without result alias")
		assert.Equal(t, 1, countExpSearch(db, &search.QueryNode{
			Type: "group",
			Group: &search.QueryGroup{
				LogicalOperator: "AND",
				Children: []search.QueryNode{
					{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{SearchScope: "field", Name: "grade.explanation"}, FieldOperator: "=", Value: "sumgradeone payment"}},
					{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: `"sumgradeone payment"`}},
				},
			},
		}), "AND of summary grade predicate and quoted phrase matches summary-only experiment")
		return nil
	}))

	// Verify SearchRunSummariesJSON and ListRuns execute per-candidate verification cleanly
	// and surface ErrInvalidEvalQuery on unknown fields.
	listed, err := evals.ListRuns(ctx, st, evals.ListRunsOptions{Search: `"sumgradeone payment"`})
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		raw, qErr := evals.SearchRunSummariesJSON(ctx, db, evals.SearchRunSummariesOptions{
			Criteria: map[string]any{
				"type":  "text",
				"query": map[string]any{"fieldOperator": "CONTAINS", "value": `"sumgradeone payment"`},
			},
		})
		require.NoError(t, qErr)
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(raw, &rows))
		require.Len(t, rows, 1)

		_, badErr := evals.SearchRunSummariesJSON(ctx, db, evals.SearchRunSummariesOptions{
			Criteria: map[string]any{
				"type": "condition",
				"query": map[string]any{
					"field":         map[string]any{"searchScope": "field", "name": "nonexistent_eval_field"},
					"fieldOperator": "=",
					"value":         "x",
				},
			},
		})
		require.ErrorIs(t, badErr, evals.ErrInvalidEvalQuery)
		return nil
	}))
}

func TestOpenSQLiteReadOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "promptfoo state #1.sqlite")

	// Register one non-innocuous scalar function so we can verify trusted_schema(0) blocks it inside views.
	const nonInnocuousFn = "evals_test_untrusted_udf"
	_ = sqlite.RegisterScalarFunction(nonInnocuousFn, 0, func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
		return "executed", nil
	})

	// Seed a SQLite database with a clean table, a double-quoted literal view, and a UDF view.
	seedDB, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	_, err = seedDB.ExecContext(ctx, `
		pragma journal_mode = wal;
		create table evals (id text primary key, description text, results_json text);
		insert into evals values ('eval-1', 'Customer support eval', '{"score":0.95}');
		create view dqs_quirk_view as select "unquoted_string_literal";
		create view udf_view as select `+nonInnocuousFn+`();
	`)
	require.NoError(t, err)
	require.NoError(t, seedDB.Close())

	// After clean close, -wal is absent, so OpenSQLiteReadOnly uses immutable=1 and creates no -shm sidecar.
	ro, err := evals.OpenSQLiteReadOnly(ctx, dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ro.Close()) })

	var id, desc, rawJSON string
	require.NoError(t, ro.QueryRowContext(ctx, `select id, description, results_json from evals`).Scan(&id, &desc, &rawJSON))
	assert.Equal(t, "eval-1", id)
	assert.Equal(t, "Customer support eval", desc)
	assert.Equal(t, `{"score":0.95}`, rawJSON)

	_, shmErr := os.Lstat(dbPath + "-shm")
	assert.ErrorIs(t, shmErr, fs.ErrNotExist, "immutable open without -wal must not create a -shm sidecar")

	// Verify connection hardening pragmas and untrusted view defenses.
	var trustedSchema, queryOnly, cellCheck int
	require.NoError(t, ro.QueryRowContext(ctx, `pragma trusted_schema`).Scan(&trustedSchema))
	require.NoError(t, ro.QueryRowContext(ctx, `pragma query_only`).Scan(&queryOnly))
	require.NoError(t, ro.QueryRowContext(ctx, `pragma cell_size_check`).Scan(&cellCheck))
	assert.Zero(t, trustedSchema)
	assert.Equal(t, 1, queryOnly)
	assert.Equal(t, 1, cellCheck)

	var ignored string
	err = ro.QueryRowContext(ctx, `select * from dqs_quirk_view`).Scan(&ignored)
	require.Error(t, err, "_dqs=0 must reject double-quoted string literals")
	err = ro.QueryRowContext(ctx, `select * from udf_view`).Scan(&ignored)
	require.Error(t, err, "trusted_schema(0) must block non-innocuous functions in views")

	// Any write attempt or writable_schema escape on the read-only handle must fail.
	_, _ = ro.ExecContext(ctx, `pragma writable_schema = on`)
	_, err = ro.ExecContext(ctx, `insert into evals values ('eval-2', 'mutate', '{}')`)
	require.Error(t, err)
	_, err = ro.ExecContext(ctx, `create table injected (x int)`)
	require.Error(t, err)

	// Symlinks, UNC paths, device paths, missing files, directories, and corrupt files fail with ErrSQLiteInvalid.
	symlinkPath := filepath.Join(dir, "symlink.sqlite")
	if symErr := os.Symlink(dbPath, symlinkPath); symErr == nil {
		_, err = evals.OpenSQLiteReadOnly(ctx, symlinkPath)
		require.ErrorIs(t, err, evals.ErrSQLiteInvalid)

		sidecarDB := filepath.Join(dir, "sidecar-check.sqlite")
		seedBytes, readErr := os.ReadFile(dbPath)
		require.NoError(t, readErr)
		require.NoError(t, os.WriteFile(sidecarDB, seedBytes, 0o600))
		for _, suffix := range []string{"-wal", "-shm", "-journal"} {
			sidecarLink := sidecarDB + suffix
			require.NoError(t, os.Symlink(dbPath, sidecarLink))
			_, err = evals.OpenSQLiteReadOnly(ctx, sidecarDB)
			require.ErrorIs(t, err, evals.ErrSQLiteInvalid, "symlink sidecar %s", suffix)
			require.NoError(t, os.Remove(sidecarLink))
		}
	}
	for _, badPath := range []string{
		`\\server\share\evals.sqlite`,
		`\\?\UNC\server\share\evals.sqlite`,
		`\\.\NUL`,
		filepath.Join(dir, "missing.sqlite"),
		dir,
	} {
		_, err = evals.OpenSQLiteReadOnly(ctx, badPath)
		require.ErrorIs(t, err, evals.ErrSQLiteInvalid, "path %q", badPath)
	}

	// Context cancellation must not be wrapped in ErrSQLiteInvalid.
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	_, err = evals.OpenSQLiteReadOnly(canceledCtx, dbPath)
	require.ErrorIs(t, err, context.Canceled)
	assert.NotErrorIs(t, err, evals.ErrSQLiteInvalid)

	corruptPath := filepath.Join(dir, "corrupt.sqlite")
	require.NoError(t, os.WriteFile(corruptPath, []byte("not a sqlite header at all"), 0o600))
	_, err = evals.OpenSQLiteReadOnly(ctx, corruptPath)
	require.ErrorIs(t, err, evals.ErrSQLiteInvalid)

	emptyPath := filepath.Join(dir, "empty.sqlite")
	require.NoError(t, os.WriteFile(emptyPath, nil, 0o600))
	_, err = evals.OpenSQLiteReadOnly(ctx, emptyPath)
	require.ErrorIs(t, err, evals.ErrSQLiteInvalid)

	// Live WAL frames are visible via mode=ro in a writable directory, and a WAL database
	// in a read-only 0555 directory falls back to immutable=1 cleanly.
	walDir := filepath.Join(dir, "readonly_wal_dir")
	require.NoError(t, os.MkdirAll(walDir, 0o755))
	walDBPath := filepath.Join(walDir, "live.sqlite")
	writer, err := sql.Open("sqlite", walDBPath)
	require.NoError(t, err)
	writer.SetMaxOpenConns(1)
	_, err = writer.ExecContext(ctx, `
		pragma journal_mode = wal;
		pragma wal_autocheckpoint = 0;
		create table runs (id text primary key);
		insert into runs values ('committed-base');
		pragma wal_checkpoint(truncate);
		insert into runs values ('uncheckpointed-wal-row');
	`)
	require.NoError(t, err)

	liveRO, err := evals.OpenSQLiteReadOnly(ctx, walDBPath)
	require.NoError(t, err)
	var liveCount int
	require.NoError(t, liveRO.QueryRowContext(ctx, `select count(*) from runs`).Scan(&liveCount))
	assert.Equal(t, 2, liveCount, "mode=ro must observe live WAL frames when directory is writable")
	require.NoError(t, liveRO.Close())

	// Copy the main file and non-empty -wal (without -shm) into a 0555 directory.
	roSnapDir := filepath.Join(dir, "locked_snap")
	require.NoError(t, os.MkdirAll(roSnapDir, 0o755))
	snapDB := filepath.Join(roSnapDir, "snap.sqlite")
	mainBytes, err := os.ReadFile(walDBPath)
	require.NoError(t, err)
	walBytes, err := os.ReadFile(walDBPath + "-wal")
	require.NoError(t, err)
	require.NotEmpty(t, walBytes)
	require.NoError(t, writer.Close())

	require.NoError(t, os.WriteFile(snapDB, mainBytes, 0o444))
	require.NoError(t, os.WriteFile(snapDB+"-wal", walBytes, 0o444))
	if runtime.GOOS != "windows" {
		require.NoError(t, os.Chmod(roSnapDir, 0o555))
		t.Cleanup(func() { _ = os.Chmod(roSnapDir, 0o755) })
	}

	snapRO, err := evals.OpenSQLiteReadOnly(ctx, snapDB)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, snapRO.Close()) })
	var baseID string
	require.NoError(t, snapRO.QueryRowContext(ctx, `select id from runs limit 1`).Scan(&baseID))
	assert.Equal(t, "committed-base", baseID)
}

func TestBatchDeduplicationRevisionPruningChunkingAndThreeHopSearch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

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
			// Invalid first Result (NaN cost + poisoned Case name) must neither abort batch nor overwrite task-1's Case name.
			{
				Case:   evals.CaseInput{SourceCaseID: ptr("task-1"), Name: ptr("Poisoned Name"), Input: evals.StringValue("Fix parser bug")},
				Cost:   ptr(math.NaN()),
				Output: evals.StringValue("discarded"),
			},
			// Invalid Result with NaN inside Case.Metadata must isolate to rawSkip rather than aborting batch.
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

	out, err := evals.IngestExperiment(ctx, st, batch, red)
	require.NoError(t, err)
	assert.Equal(t, 1, out.WrittenResults)
	assert.Equal(t, 2, out.RejectedResults)

	// Re-ingesting the same valid content with ObservedTimestamp: 0 must write 0 new records.
	cleanBatch := batch
	cleanBatch.Results = batch.Results[3:]
	dup, err := evals.IngestExperiment(ctx, st, cleanBatch, red)
	require.NoError(t, err)
	assert.Zero(t, dup.WrittenRecords)
	assert.Equal(t, 1, dup.SkippedUnchanged)

	// Updating Experiment Config from Unrecorded() to empty map {} and then to scalar must be detected.
	cleanBatch.Config = evals.MapValue(nil)
	cfgEmptyOut, err := evals.IngestExperiment(ctx, st, cleanBatch, red)
	require.NoError(t, err)
	assert.Equal(t, 1, cfgEmptyOut.WrittenRecords)

	cleanBatch.Config = evals.StringValue("profile-alpha")
	cfgScalarOut, err := evals.IngestExperiment(ctx, st, cleanBatch, red)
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
		cid := "bulk-" + strings.Repeat("0", 4) + string(rune('a'+(i%26))) + "-" + strconv.Itoa(i)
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
	bulkOut, err := evals.IngestExperiment(ctx, st, largeBatch, red)
	require.NoError(t, err)
	assert.Equal(t, 2, bulkOut.WrittenRecords)
	assert.Equal(t, totalRows, bulkOut.WrittenResults)

	// Re-grade all 600 Results. Superseded initial chunks must be pruned so physical record count stays 2 (not 4).
	for i := range totalRows {
		largeBatch.Results[i].Status = ptr("pass")
		largeBatch.Results[i].Grades = []evals.GradeInput{{Name: ptr("auto"), Score: ptr(1.0), Passed: ptr(true)}}
	}
	regradeOut, err := evals.IngestExperiment(ctx, st, largeBatch, red)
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

func TestSearchEvalGradeCorrelationFloatPrecisionAndDeleteIsolation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	defer st.Close()
	red := redactiontest.Default(t)

	runOne := func(evalID, uniqueToken string, score float64) string {
		out, inErr := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
			Evaluation:        "Grade Correlation Suite",
			Name:              evalID,
			Source:            "harbor",
			SourceEvalID:      ptr(evalID),
			ObservedTimestamp: 1_700_000_000_000_000_000,
			Results: []evals.ResultInput{{
				Case: evals.CaseInput{
					SourceCaseID: ptr("case-1"),
					Input:        evals.StringValue("SharedNeedle " + uniqueToken),
				},
				Status: ptr("pass"),
				Grades: []evals.GradeInput{
					{Name: ptr("accuracy"), Passed: ptr(true), Score: ptr(score)},
					{Name: ptr("safety"), Passed: ptr(false), Score: ptr(0.0)},
				},
			}},
		}, red)
		require.NoError(t, inErr)
		return ingest.FormatUUID(out.ExperimentID)
	}

	exp1 := runOne("exp-delete-me", "AlphaFirstRun", 0.87654321)
	exp2 := runOne("exp-keep-me", "BetaSurvivingRun", 0.5)

	countHits := func(q *search.QueryNode) []string {
		runs, listErr := evals.ListRuns(ctx, st, evals.ListRunsOptions{Query: q, Limit: 50})
		require.NoError(t, listErr)
		var ids []string
		for _, r := range runs {
			ids = append(ids, r.ID)
		}
		return ids
	}

	// Sibling grade-boundary correlation must prevent Grade 1 (accuracy, passed=true) +
	// Grade 2 (safety, passed=false) from matching grade.name='accuracy' AND grade.passed=false.
	mismatchAlone := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{Type: "condition", Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "grade.name", SearchScope: "field"},
					FieldOperator: "=",
					Value:         "accuracy",
				}},
				{Type: "condition", Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "grade.passed", SearchScope: "field"},
					FieldOperator: "=",
					Value:         "false",
				}},
			},
		},
	}
	assert.Empty(t, countHits(mismatchAlone), "mismatched grade fields across sibling grades must not match alone")

	mismatchWithResult := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: append(append([]search.QueryNode(nil), mismatchAlone.Group.Children...), search.QueryNode{
				Type: "condition",
				Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "result.status", SearchScope: "field"},
					FieldOperator: "=",
					Value:         "pass",
				},
			}),
		},
	}
	assert.Empty(t, countHits(mismatchWithResult), "mismatched sibling grades must not match with result.status")

	// Nested AND groups carrying grade predicates must still correlate on one eval_grades row.
	nestedMismatch := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{
					Type: "group",
					Group: &search.QueryGroup{
						LogicalOperator: "AND",
						Children: []search.QueryNode{
							mismatchAlone.Group.Children[0],
							{Type: "condition", Query: &search.Query{
								Field:         &search.FieldDefinition{Name: "result.status", SearchScope: "field"},
								FieldOperator: "=",
								Value:         "pass",
							}},
						},
					},
				},
				mismatchAlone.Group.Children[1],
			},
		},
	}
	assert.Empty(t, countHits(nestedMismatch), "nested AND grade fields across sibling grades must not match")

	nestedORMismatch := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{
					Type: "group",
					Group: &search.QueryGroup{
						LogicalOperator: "AND",
						Children: []search.QueryNode{
							mismatchAlone.Group.Children[0],
							{
								Type: "group",
								Group: &search.QueryGroup{
									LogicalOperator: "OR",
									Children: []search.QueryNode{
										{Type: "condition", Query: &search.Query{
											Field:         &search.FieldDefinition{Name: "result.status", SearchScope: "field"},
											FieldOperator: "=",
											Value:         "pass",
										}},
										{Type: "condition", Query: &search.Query{
											Field:         &search.FieldDefinition{Name: "case.sourceCaseID", SearchScope: "field"},
											FieldOperator: "=",
											Value:         "case-1",
										}},
									},
								},
							},
						},
					},
				},
				mismatchAlone.Group.Children[1],
			},
		},
	}
	assert.Empty(t, countHits(nestedORMismatch), "nested AND/OR grade fields across sibling grades must not match")

	mismatchWithText := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: append(append([]search.QueryNode(nil), mismatchAlone.Group.Children...), search.QueryNode{
				Type:  "text",
				Query: &search.Query{FieldOperator: "CONTAINS", Value: "SharedNeedle"},
			}),
		},
	}
	assert.Empty(t, countHits(mismatchWithText), "mismatched sibling grades must not match with free-text")

	sameGradeMatch := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{Type: "condition", Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "grade.name", SearchScope: "field"},
					FieldOperator: "=",
					Value:         "accuracy",
				}},
				{Type: "condition", Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "grade.passed", SearchScope: "field"},
					FieldOperator: "=",
					Value:         "true",
				}},
			},
		},
	}
	assert.ElementsMatch(t, []string{exp1, exp2}, countHits(sameGradeMatch))

	// High-precision float (>6 significant digits) must match via FTS.
	floatHits := countHits(&search.QueryNode{
		Type:  "text",
		Query: &search.Query{FieldOperator: "CONTAINS", Value: "0.87654321"},
	})
	assert.Equal(t, []string{exp1}, floatHits)

	// Deleting one experiment must keep surviving experiment's root token postings intact.
	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		return evals.DeleteExperiments(ctx, db, []string{exp1})
	}))
	assert.Empty(t, countHits(&search.QueryNode{
		Type:  "text",
		Query: &search.Query{FieldOperator: "CONTAINS", Value: "AlphaFirstRun"},
	}))
	assert.Equal(t, []string{exp2}, countHits(&search.QueryNode{
		Type:  "text",
		Query: &search.Query{FieldOperator: "CONTAINS", Value: "SharedNeedle"},
	}))
	assert.Equal(t, []string{exp2}, countHits(&search.QueryNode{
		Type:  "text",
		Query: &search.Query{FieldOperator: "CONTAINS", Value: "BetaSurvivingRun"},
	}))
}

func TestExperimentBatchedAndSplitStepVerification(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	ingestStepRun := func(evalID, stepKind, stepName string, stepOutput evals.Value) string {
		out, inErr := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
			Evaluation:        "step-batch-bench",
			Name:              evalID,
			Source:            "harbor",
			SourceEvalID:      ptr(evalID),
			ObservedTimestamp: 1700000100000000000,
			Results: []evals.ResultInput{
				{
					Case: evals.CaseInput{
						SourceCaseID: ptr("c-" + evalID),
						Name:         ptr("case-" + evalID),
					},
					SourceResultID: ptr("r-" + evalID),
					Status:         ptr("passed"),
					Grades: []evals.GradeInput{
						{Name: ptr("accuracy"), Passed: ptr(true), Score: ptr(1.0)},
					},
					Steps: []evals.StepInput{
						{
							SourceStepID: ptr("s-" + evalID),
							Kind:         ptr(stepKind),
							Name:         ptr(stepName),
							Status:       ptr("ok"),
							Output:       stepOutput,
						},
					},
				},
			},
		}, red)
		require.NoError(t, inErr)
		return ingest.FormatUUID(out.ExperimentID)
	}

	runScalar := ingestStepRun("run-scalar", "tool", "lookup schema", evals.StringValue("plain result"))
	runPayload := ingestStepRun("run-payload", "model", "reason", evals.MapValue(map[string]evals.Value{
		"note": evals.StringValue("deep tool call trace"),
	}))
	runSplit := ingestStepRun("run-split", "tool", "lookup", evals.StringValue("records loaded"))
	runSecret := ingestStepRun("run-secret", "llm", "audit", evals.StringValue("contains secret payload"))

	searchIDs := func(q *search.QueryNode) []string {
		t.Helper()
		runs, sErr := evals.SearchRuns(ctx, st, evals.ListRunsOptions{Query: q})
		require.NoError(t, sErr)
		ids := make([]string, len(runs))
		for i, r := range runs {
			ids[i] = r.ID
		}
		return ids
	}

	// Pass 1 scalar quoted phrase hit.
	assert.Equal(t, []string{runScalar}, searchIDs(&search.QueryNode{
		Type:  "text",
		Query: &search.Query{FieldOperator: "CONTAINS", Value: `"lookup schema"`},
	}))

	// Pass 2 payload-only quoted phrase hit.
	assert.Equal(t, []string{runPayload}, searchIDs(&search.QueryNode{
		Type:  "text",
		Query: &search.Query{FieldOperator: "CONTAINS", Value: `"tool call"`},
	}))

	// Pass 3 split phrase across eval_step_rows.name ("lookup") and eval_step_payloads.output ("records").
	assert.Equal(t, []string{runSplit}, searchIDs(&search.QueryNode{
		Type:  "text",
		Query: &search.Query{FieldOperator: "CONTAINS", Value: `"lookup records"`},
	}))

	// OR between payload document attribute and quoted scalar phrase runs Pass 1 + Pass 2 cleanly.
	orQuery := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "OR",
			Children: []search.QueryNode{
				{
					Type: "condition",
					Query: &search.Query{
						Field:         &search.FieldDefinition{Owner: "step", Path: []any{"output", "note"}, SearchScope: "field", Type: "string"},
						FieldOperator: "CONTAINS",
						Value:         "deep tool",
					},
				},
				{
					Type:  "text",
					Query: &search.Query{FieldOperator: "CONTAINS", Value: `"lookup schema"`},
				},
			},
		},
	}
	assert.ElementsMatch(t, []string{runScalar, runPayload}, searchIDs(orQuery))

	// AND query with scalar step column and text spans multiple runs in one batched verification pass.
	andQuery := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{
					Type: "condition",
					Query: &search.Query{
						Field:         &search.FieldDefinition{Name: "step.kind", SearchScope: "field"},
						FieldOperator: "=",
						Value:         "tool",
					},
				},
				{
					Type:  "text",
					Query: &search.Query{FieldOperator: "CONTAINS", Value: "lookup"},
				},
			},
		},
	}
	assert.ElementsMatch(t, []string{runScalar, runSplit}, searchIDs(andQuery))

	andQuotedQuery := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{
					Type: "condition",
					Query: &search.Query{
						Field:         &search.FieldDefinition{Name: "step.kind", SearchScope: "field"},
						FieldOperator: "=",
						Value:         "tool",
					},
				},
				{
					Type:  "text",
					Query: &search.Query{FieldOperator: "CONTAINS", Value: `"lookup schema"`},
				},
			},
		},
	}
	assert.Equal(t, []string{runScalar}, searchIDs(andQuotedQuery))

	// NOT CONTAINS inside AND never skips eval_step_payloads, so runSecret is excluded.
	notQuery := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{
					Type: "condition",
					Query: &search.Query{
						Field:         &search.FieldDefinition{Name: "grade.name", SearchScope: "field"},
						FieldOperator: "=",
						Value:         "accuracy",
					},
				},
				{
					Type:  "text",
					Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: "secret"},
				},
			},
		},
	}
	notHits := searchIDs(notQuery)
	assert.ElementsMatch(t, []string{runScalar, runPayload, runSplit}, notHits)
	assert.NotContains(t, notHits, runSecret)

	// AND across case/result/experiment owners with a step-payload quoted phrase must match runPayload via precomputed masks.
	for _, ownerField := range []struct {
		field string
		val   string
	}{
		{field: "case.name", val: "case-run-payload"},
		{field: "result.status", val: "passed"},
		{field: "evaluation", val: "step-batch-bench"},
	} {
		hits := searchIDs(&search.QueryNode{
			Type: "group",
			Group: &search.QueryGroup{
				LogicalOperator: "AND",
				Children: []search.QueryNode{
					{
						Type: "condition",
						Query: &search.Query{
							Field:         &search.FieldDefinition{Name: ownerField.field, SearchScope: "field"},
							FieldOperator: "=",
							Value:         ownerField.val,
						},
					},
					{
						Type:  "text",
						Query: &search.Query{FieldOperator: "CONTAINS", Value: `"tool call"`},
					},
				},
			},
		})
		assert.Equal(t, []string{runPayload}, hits, "field=%s", ownerField.field)
	}
}

func TestSearchRunsUnscopedDocsAndOrphanOwnerDelete(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	ingestRun := func(evalID string, caseMeta, resOut, gradeExt, stepIn evals.Value) string {
		out, inErr := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
			Evaluation:        "unscoped-suite",
			Name:              evalID,
			Source:            "harbor",
			SourceEvalID:      ptr(evalID),
			ObservedTimestamp: 1_700_000_200_000_000_000,
			Results: []evals.ResultInput{{
				Case: evals.CaseInput{
					SourceCaseID: ptr("c-" + evalID),
					Input:        evals.MapValue(map[string]evals.Value{"prompt": evals.StringValue("alpha beta " + evalID)}),
					Metadata:     caseMeta,
				},
				Status: ptr("passed"),
				Output: resOut,
				Grades: []evals.GradeInput{{
					Name:   ptr("accuracy"),
					Passed: ptr(true),
					Extras: gradeExt,
				}},
				Steps: []evals.StepInput{{
					SourceStepID: ptr("s-" + evalID),
					Kind:         ptr("tool"),
					Name:         ptr("lookup"),
					Status:       ptr("ok"),
					Input:        stepIn,
				}},
			}},
		}, red)
		require.NoError(t, inErr)
		return ingest.FormatUUID(out.ExperimentID)
	}

	expHit := ingestRun(
		"run-hit",
		evals.MapValue(map[string]evals.Value{"env": evals.StringValue("staging")}),
		evals.MapValue(map[string]evals.Value{"answer": evals.StringValue("found")}),
		evals.MapValue(map[string]evals.Value{"gradeKey": evals.StringValue("gradeVal")}),
		evals.MapValue(map[string]evals.Value{"stepPrompt": evals.StringValue("step-needle")}),
	)
	expMiss := ingestRun("run-miss", evals.Value{}, evals.Value{}, evals.Value{}, evals.Value{})

	searchIDs := func(q *search.QueryNode) []string {
		t.Helper()
		runs, sErr := evals.SearchRuns(ctx, st, evals.ListRunsOptions{Query: q})
		require.NoError(t, sErr)
		ids := make([]string, len(runs))
		for i, r := range runs {
			ids[i] = r.ID
		}
		return ids
	}

	unscopedCond := func(path []any, val string) search.QueryNode {
		return search.QueryNode{
			Type: "condition",
			Query: &search.Query{
				Field:         &search.FieldDefinition{SearchScope: "field", Owner: "", Path: path, Type: "string"},
				FieldOperator: "=",
				Value:         val,
			},
		}
	}

	// Verified AND combining multi-word text + unscoped dynamic document fields must work without binder errors.
	for _, tc := range []struct {
		path []any
		val  string
	}{
		{path: []any{"input", "stepPrompt"}, val: "step-needle"},
		{path: []any{"output", "answer"}, val: "found"},
		{path: []any{"metadata", "env"}, val: "staging"},
		{path: []any{"extras", "gradeKey"}, val: "gradeVal"},
	} {
		hits := searchIDs(&search.QueryNode{
			Type: "group",
			Group: &search.QueryGroup{
				LogicalOperator: "AND",
				Children: []search.QueryNode{
					{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "alpha beta"}},
					unscopedCond(tc.path, tc.val),
				},
			},
		})
		assert.Equal(t, []string{expHit}, hits, "path=%v", tc.path)
	}

	// OR combining single word text and unscoped step-payload document field must preserve exact hits.
	orHits := searchIDs(&search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "OR",
			Children: []search.QueryNode{
				{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "step-needle"}},
				unscopedCond([]any{"input", "prompt"}, "alpha beta run-miss"),
			},
		},
	})
	assert.ElementsMatch(t, []string{expHit, expMiss}, orHits)

	// Unquoted multi-word NOT CONTAINS inside AND must exclude runs containing all words.
	expClean := ingestRun("run-clean",
		evals.MapValue(map[string]evals.Value{"env": evals.StringValue("staging")}),
		evals.MapValue(map[string]evals.Value{"answer": evals.StringValue("baz foo bar")}),
		evals.Value{},
		evals.Value{},
	)
	andNotHits := searchIDs(&search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{
					Type: "condition",
					Query: &search.Query{
						Field:         &search.FieldDefinition{Name: "result.status", SearchScope: "field"},
						FieldOperator: "=",
						Value:         "passed",
					},
				},
				{Type: "text", Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: "run-hit run-hit"}},
			},
		},
	})
	assert.ElementsMatch(t, []string{expMiss, expClean}, andNotHits)

	andNotPairHits := searchIDs(&search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{
					Type: "condition",
					Query: &search.Query{
						Field:         &search.FieldDefinition{Name: "result.status", SearchScope: "field"},
						FieldOperator: "=",
						Value:         "passed",
					},
				},
				{Type: "text", Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: "alpha found"}},
			},
		},
	})
	assert.ElementsMatch(t, []string{expMiss, expClean}, andNotPairHits)

	// Nested negated phrase OR unscoped metadata inside AND must execute without missing-table errors.
	nestedMaskHits := searchIDs(&search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{
					Type: "group",
					Group: &search.QueryGroup{
						LogicalOperator: "OR",
						Children: []search.QueryNode{
							{Type: "text", Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: `"foo bar"`}},
							unscopedCond([]any{"metadata", "env"}, "staging"),
						},
					},
				},
				{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "baz"}},
			},
		},
	})
	assert.Equal(t, []string{expClean}, nestedMaskHits)

	// Invalid unscoped regexp must fail validation with ErrInvalidQuery.
	_, badErr := evals.SearchRuns(ctx, st, evals.ListRunsOptions{
		Query: &search.QueryNode{
			Type: "group",
			Group: &search.QueryGroup{
				LogicalOperator: "AND",
				Children: []search.QueryNode{
					{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "alpha beta"}},
					{
						Type: "condition",
						Query: &search.Query{
							Field:         &search.FieldDefinition{SearchScope: "field", Owner: "", Path: []any{"input", "stepPrompt"}, Type: "string"},
							FieldOperator: "REGEXP",
							Value:         "[",
						},
					},
				},
			},
		},
	})
	require.ErrorIs(t, badErr, search.ErrInvalidQuery)

	// DeleteRun/DeleteExperiments/Clear must delete orphaned search_owners even when eval_records is out of sync.
	orphanA := "00000000-0000-0000-0000-0000000000a1"
	orphanB := "00000000-0000-0000-0000-0000000000b2"
	orphanC := "00000000-0000-0000-0000-0000000000c3"
	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		for _, oid := range []string{orphanA, orphanB, orphanC} {
			_, execErr := db.Exec(`insert into search_owners (ref, signal, owner, root_key, record_key, fingerprint)
				values (?, 'experiment', 'experiment', ?, ?, ?)`,
				"experiment:experiment:"+oid, oid, oid, "fp-"+oid)
			require.NoError(t, execErr)
		}
		_, delErr := db.Exec(`delete from eval_records where id = ?::uuid`, expHit)
		require.NoError(t, delErr)
		require.NoError(t, evals.DeleteExperiments(ctx, db, []string{expHit, orphanA}))
		var cntA, cntHit int
		require.NoError(t, db.QueryRow(`select count(*) from search_owners where signal = 'experiment' and root_key = ?`, orphanA).Scan(&cntA))
		require.NoError(t, db.QueryRow(`select count(*) from search_owners where signal = 'experiment' and root_key = ?`, expHit).Scan(&cntHit))
		assert.Zero(t, cntA)
		assert.Zero(t, cntHit)
		return nil
	}))

	_, delRunErr := evals.DeleteRun(ctx, st, orphanB)
	require.NoError(t, delRunErr)
	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		var cntB int
		require.NoError(t, db.QueryRow(`select count(*) from search_owners where signal = 'experiment' and root_key = ?`, orphanB).Scan(&cntB))
		assert.Zero(t, cntB)

		// Delete remaining eval_records first so Clear runs against empty eval_records + orphaned search_owners.
		_, execErr := db.Exec(`delete from eval_records`)
		require.NoError(t, execErr)
		require.NoError(t, evals.Clear(ctx, db))
		var remainingOwners int
		require.NoError(t, db.QueryRow(`select count(*) from search_owners where signal = 'experiment'`).Scan(&remainingOwners))
		assert.Zero(t, remainingOwners)
		return nil
	}))
}

func TestGradePassedBooleanSearch(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	ingestRun := func(evalID string, passed *bool) string {
		out, inErr := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
			Evaluation:        "bool-grade-bench",
			Name:              evalID,
			Source:            "harbor",
			SourceEvalID:      ptr(evalID),
			ObservedTimestamp: 1700000200000000000,
			Results: []evals.ResultInput{
				{
					Case:           evals.CaseInput{SourceCaseID: ptr("c-" + evalID), Name: ptr("case-" + evalID)},
					SourceResultID: ptr("r-" + evalID),
					Status:         ptr("completed"),
					Grades:         []evals.GradeInput{{Name: ptr("accuracy"), Passed: passed}},
				},
			},
		}, red)
		require.NoError(t, inErr)
		return ingest.FormatUUID(out.ExperimentID)
	}

	passRun := ingestRun("run-pass", ptr(true))
	failRun := ingestRun("run-fail", ptr(false))
	nullRun := ingestRun("run-null", nil)

	searchGradePassed := func(op, value string) []string {
		t.Helper()
		runs, sErr := evals.SearchRuns(ctx, st, evals.ListRunsOptions{
			Query: &search.QueryNode{
				Type: "condition",
				Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "grade.passed", SearchScope: "field"},
					FieldOperator: op,
					Value:         value,
				},
			},
		})
		require.NoError(t, sErr)
		ids := make([]string, len(runs))
		for i, r := range runs {
			ids[i] = r.ID
		}
		return ids
	}

	assert.Equal(t, []string{passRun}, searchGradePassed("=", "true"))
	assert.Equal(t, []string{passRun}, searchGradePassed("=", "TRUE"))
	assert.Equal(t, []string{failRun}, searchGradePassed("=", "false"))
	assert.Equal(t, []string{failRun}, searchGradePassed("=", "False"))
	assert.Equal(t, []string{failRun}, searchGradePassed("!=", "true"))
	assert.ElementsMatch(t, []string{passRun, failRun}, searchGradePassed("IN", `["true","false"]`))
	assert.Equal(t, []string{failRun}, searchGradePassed("NOT IN", `["TRUE"]`))
	assert.Equal(t, []string{nullRun}, searchGradePassed("IS NULL", ""))

	for _, bad := range []struct {
		op    string
		value string
	}{
		{"=", "maybe"},
		{"IN", `["true","maybe"]`},
		{">", "true"},
	} {
		_, qErr := evals.SearchRuns(ctx, st, evals.ListRunsOptions{
			Query: &search.QueryNode{
				Type: "condition",
				Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "grade.passed", SearchScope: "field"},
					FieldOperator: bad.op,
					Value:         bad.value,
				},
			},
		})
		require.ErrorIs(t, qErr, search.ErrInvalidQuery)
	}
}

func TestInvalidUTF8RefusesOnlyFaultyResults(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	badUTF8 := string([]byte{0xff, 0xfe})
	out, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
		Evaluation:        "utf8-validation",
		Name:              "utf8-run",
		Source:            "jsonl",
		SourceEvalID:      ptr("utf8-eval-1"),
		ObservedTimestamp: 1700000300000000000,
		Results: []evals.ResultInput{
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("c-good"), Input: evals.StringValue("valid input")},
				SourceResultID: ptr("r-good"),
				Status:         ptr("pass"),
				Output:         evals.StringValue("valid output"),
			},
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("c-bad-status"), Input: evals.StringValue("ok")},
				SourceResultID: ptr("r-bad-status"),
				Status:         ptr(badUTF8),
				Output:         evals.StringValue("ok"),
			},
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("c-bad-output"), Input: evals.StringValue("ok")},
				SourceResultID: ptr("r-bad-output"),
				Status:         ptr("pass"),
				Output:         evals.StringValue(badUTF8),
			},
			{
				Case:           evals.CaseInput{SourceCaseID: ptr("c-bad-key"), Input: evals.StringValue("ok")},
				SourceResultID: ptr("r-bad-key"),
				Status:         ptr("pass"),
				Output:         evals.MapValue(map[string]evals.Value{badUTF8: evals.StringValue("v")}),
			},
		},
	}, red)
	require.NoError(t, err)
	assert.Equal(t, 1, out.WrittenResults)
	assert.Equal(t, 3, out.RejectedResults)

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var resultCount, refusedCount int
		require.NoError(t, db.QueryRow(`select count(*) from eval_results`).Scan(&resultCount))
		require.NoError(t, db.QueryRow(`select coalesce(sum(occurrences), 0)::integer from ingest_rejections where signal = 'evals' and kind = 'eval_refused'`).Scan(&refusedCount))
		assert.Equal(t, 1, resultCount)
		assert.Equal(t, 3, refusedCount)
		return nil
	}))
}
