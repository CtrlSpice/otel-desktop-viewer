package evals

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func qpPtr[T any](v T) *T { return &v }

type evalPlanFixture struct {
	st     *store.Store
	runIDs []string
}

// buildEvalBenchFixture seeds 5 evaluation runs x 50 cases x 6 steps
// (1,500 eval_step_rows, 1,500 eval_step_payloads), summary grades, case grades,
// errors, tags, and notes across 2 datasets.
func buildEvalBenchFixture(tb testing.TB) evalPlanFixture {
	tb.Helper()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(tb, err)
	tb.Cleanup(func() { _ = st.Close() })
	red := redactiontest.Default(tb)

	datasets := []string{"orca-bench-rca", "orca-bench-rca", "orca-bench-rca", "swe-bench-lite", "swe-bench-lite"}
	models := []string{"gpt-5", "claude-sonnet-4", "gemini-2.5-pro", "gpt-5", "claude-sonnet-4"}
	agents := []string{"codex-cli", "claude-code", "gemini-cli", "codex-cli", "claude-code"}

	runIDs := make([]string, 0, 5)
	for runIdx := 0; runIdx < 5; runIdx++ {
		ds := datasets[runIdx]
		baseTS := uint64(1_700_000_000_000_000_000 + int64(runIdx)*3_600_000_000_000)
		results := make([]ResultInput, 0, 50)
		for caseIdx := 0; caseIdx < 50; caseIdx++ {
			caseKey := fmt.Sprintf("%s-case-%03d", ds, caseIdx)
			caseName := fmt.Sprintf("task %03d", caseIdx)
			status := "passed"
			var errMsg *string
			passed := true
			score := 1.0
			if caseIdx%5 == 0 {
				status = "failed"
				passed = false
				score = 0.25
			}
			if caseIdx%10 == 0 && runIdx%2 == 0 {
				status = "timeout"
				errMsg = qpPtr(fmt.Sprintf("upstream timeout on %s run %d", caseKey, runIdx))
				passed = false
				score = 0.0
			}

			steps := make([]StepInput, 0, 6)
			for stepIdx := 0; stepIdx < 6; stepIdx++ {
				srcStep := fmt.Sprintf("r%d-c%d-s%d", runIdx, caseIdx, stepIdx)
				kind := "model"
				name := models[runIdx]
				var turnID *string
				var parentID *string
				stepStatus := "ok"
				var stepErr *string
				if stepIdx%2 == 1 {
					kind = "tool"
					name = fmt.Sprintf("tool_%d", stepIdx)
					turnID = qpPtr(fmt.Sprintf("r%d-c%d-s%d", runIdx, caseIdx, stepIdx-1))
					if stepIdx == 5 {
						parentID = qpPtr(fmt.Sprintf("r%d-c%d-s%d", runIdx, caseIdx, 3))
					}
					if caseIdx%7 == 0 && stepIdx == 3 {
						stepStatus = "error"
						stepErr = qpPtr(fmt.Sprintf("tool timeout calling service-%d", caseIdx))
					}
				}
				steps = append(steps, StepInput{
					SourceStepID:      qpPtr(srcStep),
					ParentStepID:      parentID,
					TurnStepID:        turnID,
					Ordinal:           qpPtr(uint64(stepIdx)),
					Kind:              qpPtr(kind),
					Name:              qpPtr(name),
					Status:            qpPtr(stepStatus),
					ErrorMessage:      stepErr,
					Input:             MapValue(map[string]Value{"case": StringValue(caseKey), "step": Int64Value(int64(stepIdx))}),
					Output:            StringValue(fmt.Sprintf("step output for %s step %d", caseKey, stepIdx)),
					ObservedTimestamp: qpPtr(baseTS + uint64(caseIdx*10+stepIdx)*1_000_000_000),
					Duration:          qpPtr(uint64(500_000_000 + stepIdx*100_000_000)),
					InputTokens:       qpPtr(uint64(200 + stepIdx*20)),
					OutputTokens:      qpPtr(uint64(80 + stepIdx*10)),
					Cost:              qpPtr(0.002 * float64(stepIdx+1)),
					CostCurrency:      qpPtr("USD"),
				})
			}

			results = append(results, ResultInput{
				Case: CaseInput{
					SourceCaseID: qpPtr(caseKey),
					Ordinal:      qpPtr(uint64(caseIdx)),
					Name:         qpPtr(caseName),
					Input:        StringValue(fmt.Sprintf("Investigate %s failure mode", caseKey)),
					Target:       StringValue(fmt.Sprintf("root cause %03d", caseIdx)),
					Metadata: MapValue(map[string]Value{
						"category":   StringValue(fmt.Sprintf("cat-%d", caseIdx%4)),
						"difficulty": StringValue(fmt.Sprintf("diff-%d", caseIdx%3)),
						"tags":       ArrayValue(StringValue("prod"), StringValue(fmt.Sprintf("tier-%d", caseIdx%2))),
					}),
				},
				SourceResultID:    qpPtr(fmt.Sprintf("res-%d-%d", runIdx, caseIdx)),
				RepeatIndex:       qpPtr(uint64(0)),
				Ordinal:           qpPtr(uint64(caseIdx)),
				Status:            qpPtr(status),
				ErrorMessage:      errMsg,
				Output:            StringValue(fmt.Sprintf("diagnosis for %s", caseKey)),
				ObservedTimestamp: qpPtr(baseTS + uint64(caseIdx)*10_000_000_000),
				StartTime:         qpPtr(baseTS + uint64(caseIdx)*10_000_000_000),
				EndTime:           qpPtr(baseTS + uint64(caseIdx)*10_000_000_000 + 5_000_000_000),
				Duration:          qpPtr(uint64(5_000_000_000)),
				InputTokens:       qpPtr(uint64(1_500 + caseIdx*10)),
				OutputTokens:      qpPtr(uint64(450 + caseIdx*5)),
				Cost:              qpPtr(0.02 + float64(caseIdx)*0.001),
				CostCurrency:      qpPtr("USD"),
				Grades: []GradeInput{
					{
						SourceGradeID: qpPtr(fmt.Sprintf("g-reward-%d-%d", runIdx, caseIdx)),
						Name:          qpPtr("reward"),
						Grader:        qpPtr("llm-judge"),
						Passed:        qpPtr(passed),
						Score:         qpPtr(score),
						Explanation:   qpPtr("primary rubric grade"),
					},
					{
						SourceGradeID: qpPtr(fmt.Sprintf("g-ev-%d-%d", runIdx, caseIdx)),
						Name:          qpPtr("evidence"),
						Grader:        qpPtr("regex-judge"),
						Passed:        qpPtr(caseIdx%2 == 0),
						Score:         qpPtr(0.5 + 0.5*score),
					},
				},
				Steps: steps,
			})
		}

		out, iErr := IngestExperiment(ctx, st, ExperimentBatch{
			Evaluation:        ds,
			Name:              fmt.Sprintf("run-%d-%s", runIdx, models[runIdx]),
			Source:            "harbor",
			SourceEvalID:      qpPtr(fmt.Sprintf("bench-job-%d", runIdx)),
			SourcePath:        qpPtr(fmt.Sprintf("/bench/job-%d", runIdx)),
			Model:             qpPtr(models[runIdx]),
			Agent:             qpPtr(agents[runIdx]),
			PromptVariant:     qpPtr(fmt.Sprintf("v%d", runIdx%2+1)),
			Config:            MapValue(map[string]Value{"reasoning_effort": StringValue("high")}),
			Metadata:          MapValue(map[string]Value{"env": StringValue("bench"), "domain": StringValue("infra")}),
			ObservedTimestamp: baseTS + 600_000_000_000,
			StartTime:         qpPtr(baseTS),
			EndTime:           qpPtr(baseTS + 600_000_000_000),
			CostCurrency:      qpPtr("USD"),
			SummaryGrades: []GradeInput{
				{
					SourceGradeID: qpPtr(fmt.Sprintf("sg-%d", runIdx)),
					Name:          qpPtr("mean_reward"),
					Grader:        qpPtr("aggregator"),
					Passed:        qpPtr(runIdx%2 == 0),
					Score:         qpPtr(0.75 + float64(runIdx)*0.03),
					Explanation:   qpPtr("overall run score"),
				},
			},
			Results: results,
		}, red)
		require.NoError(tb, iErr)
		runIDs = append(runIDs, ingest.FormatUUID(out.ExperimentID))
	}

	require.NoError(tb, st.WithDBWrite(func(db *sql.DB) error {
		for i, id := range runIDs {
			if _, err := AddTagWithRedactor(ctx, db, AnnotationScopeExperiment, "", id, fmt.Sprintf("cohort-%d", i%2), red); err != nil {
				return err
			}
			if _, err := SetNoteWithRedactor(ctx, db, AnnotationScopeExperiment, "", id, fmt.Sprintf("bench note for run %d", i), red); err != nil {
				return err
			}
		}
		for c := 0; c < 10; c++ {
			key := fmt.Sprintf("orca-bench-rca-case-%03d", c)
			if _, err := AddTagWithRedactor(ctx, db, AnnotationScopeCase, "orca-bench-rca", key, "flaky", red); err != nil {
				return err
			}
			if _, err := SetNoteWithRedactor(ctx, db, AnnotationScopeCase, "orca-bench-rca", key, fmt.Sprintf("case note %d", c), red); err != nil {
				return err
			}
		}
		return nil
	}))

	return evalPlanFixture{st: st, runIDs: runIDs}
}

type explainMetrics struct {
	planBytes       int
	evalRecordScans int
	duckdbTotalMS   float64
	wallMS          float64
}

var (
	reTotalTime = regexp.MustCompile(`Total Time:\s*([0-9.]+)s`)
	reEvalScan  = regexp.MustCompile(`eval_records`)
)

func runExplainAnalyze(tb testing.TB, db *sql.DB, query string, args ...any) (explainMetrics, string) {
	tb.Helper()
	ctx := context.Background()
	start := time.Now()
	rows, err := db.QueryContext(ctx, "explain analyze "+query, args...)
	require.NoError(tb, err)
	defer rows.Close()

	var sb strings.Builder
	for rows.Next() {
		var k, v string
		require.NoError(tb, rows.Scan(&k, &v))
		sb.WriteString(v)
		sb.WriteByte('\n')
	}
	require.NoError(tb, rows.Err())
	wallMS := float64(time.Since(start).Microseconds()) / 1000.0
	planText := sb.String()

	var totalMS float64
	if m := reTotalTime.FindStringSubmatch(planText); len(m) == 2 {
		sec, parseErr := strconv.ParseFloat(m[1], 64)
		require.NoError(tb, parseErr)
		totalMS = sec * 1000.0
	}
	// Count SEQ_SCAN blocks referencing eval_records (DuckDB renders table name inside SEQ_SCAN boxes).
	scans := len(reEvalScan.FindAllStringIndex(planText, -1))
	return explainMetrics{
		planBytes:       len(planText),
		evalRecordScans: scans,
		duckdbTotalMS:   totalMS,
		wallMS:          wallMS,
	}, planText
}

func TestEvalQueryPlanExplainAnalyze(t *testing.T) {
	fix := buildEvalBenchFixture(t)
	ctx := context.Background()
	targetRun := fix.runIDs[0]

	require.NoError(t, fix.st.WithDBRead(func(db *sql.DB) error {
		// 1. listRunsRollupSQL (unfiltered)
		listAllSQL, listAllArgs := buildRunRollupPlan(runRollupQueryOpts{})
		mListAll, _ := runExplainAnalyze(t, db, listAllSQL, listAllArgs...)
		t.Logf("EXPLAIN listRunsRollupSQL(all):       plan=%d B, eval_records_scans=%d, duckdb_total=%.2f ms, wall=%.2f ms",
			mListAll.planBytes, mListAll.evalRecordScans, mListAll.duckdbTotalMS, mListAll.wallMS)
		assert.Equal(t, 1, mListAll.evalRecordScans, "listRunsRollupSQL(all) should scan eval_records once")

		// 2. listRunsRollupSQL / single run rollup
		listOneSQL, listOneArgs := buildRunRollupPlan(runRollupQueryOpts{singleRunID: targetRun, includeDetailHeader: true})
		mListOne, _ := runExplainAnalyze(t, db, listOneSQL, listOneArgs...)
		t.Logf("EXPLAIN listRunsRollupSQL(single):    plan=%d B, eval_records_scans=%d, duckdb_total=%.2f ms, wall=%.2f ms",
			mListOne.planBytes, mListOne.evalRecordScans, mListOne.duckdbTotalMS, mListOne.wallMS)
		assert.Equal(t, 1, mListOne.evalRecordScans, "listRunsRollupSQL(single) should scan eval_records once")

		// 3. SearchRunSummariesJSON (unfiltered)
		sumSQL, sumArgs, empty, err := buildSearchRunSummariesPlan(ctx, db, SearchRunSummariesOptions{}, false)
		require.NoError(t, err)
		require.False(t, empty)
		mSumJSON, _ := runExplainAnalyze(t, db, sumSQL, sumArgs...)
		t.Logf("EXPLAIN SearchRunSummariesJSON(all):  plan=%d B, eval_records_scans=%d, duckdb_total=%.2f ms, wall=%.2f ms",
			mSumJSON.planBytes, mSumJSON.evalRecordScans, mSumJSON.duckdbTotalMS, mSumJSON.wallMS)
		assert.Equal(t, 1, mSumJSON.evalRecordScans, "SearchRunSummariesJSON should scan eval_records once")

		// 4. SearchRunSummariesArrow (unfiltered)
		sumArrowSQL, sumArrowArgs, empty, err := buildSearchRunSummariesPlan(ctx, db, SearchRunSummariesOptions{}, true)
		require.NoError(t, err)
		require.False(t, empty)
		mSumArrow, _ := runExplainAnalyze(t, db, sumArrowSQL, sumArrowArgs...)
		t.Logf("EXPLAIN SearchRunSummariesArrow(all): plan=%d B, eval_records_scans=%d, duckdb_total=%.2f ms, wall=%.2f ms",
			mSumArrow.planBytes, mSumArrow.evalRecordScans, mSumArrow.duckdbTotalMS, mSumArrow.wallMS)
		assert.Equal(t, 1, mSumArrow.evalRecordScans, "SearchRunSummariesArrow should scan eval_records once")

		// 5. GetRunViewJSON (single run, no criteria)
		rvPlan, err := prepareRunViewPlan(ctx, db, targetRun, nil, false)
		require.NoError(t, err)
		mRV, _ := runExplainAnalyze(t, db, buildRunViewSQL(false, rvPlan.matchCTEs, rvPlan.matchPredicate, rvPlan.literalMatchedExpr), rvPlan.args...)
		t.Logf("EXPLAIN GetRunViewJSON(single):       plan=%d B, eval_records_scans=%d, duckdb_total=%.2f ms, wall=%.2f ms",
			mRV.planBytes, mRV.evalRecordScans, mRV.duckdbTotalMS, mRV.wallMS)
		assert.LessOrEqual(t, mRV.evalRecordScans, 2, "GetRunViewJSON should scan eval_records at most twice (target run + comparable runs)")

		// 6. GetDatasetOverviewJSON (reference baseline)
		ovSQL, ovArgs, err := buildDatasetOverviewPlan(ctx, db, DatasetOverviewOptions{}, false)
		require.NoError(t, err)
		mOv, _ := runExplainAnalyze(t, db, ovSQL, ovArgs...)
		t.Logf("EXPLAIN GetDatasetOverviewJSON(ref):  plan=%d B, eval_records_scans=%d, duckdb_total=%.2f ms, wall=%.2f ms",
			mOv.planBytes, mOv.evalRecordScans, mOv.duckdbTotalMS, mOv.wallMS)

		return nil
	}))
}

func BenchmarkEvalQueries(b *testing.B) {
	fix := buildEvalBenchFixture(b)
	ctx := context.Background()
	targetRun := fix.runIDs[0]
	timeoutCriteria := map[string]any{
		"type":  "text",
		"query": map[string]any{"fieldOperator": "CONTAINS", "value": "timeout"},
	}

	b.Run("ListRuns_Unfiltered", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			runs, err := ListRuns(ctx, fix.st, ListRunsOptions{})
			if err != nil || len(runs) != 5 {
				b.Fatalf("ListRuns failed: err=%v len=%d", err, len(runs))
			}
		}
	})

	b.Run("ListRuns_SearchTimeout", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			runs, err := ListRuns(ctx, fix.st, ListRunsOptions{Search: "timeout"})
			if err != nil || len(runs) == 0 {
				b.Fatalf("ListRuns(timeout) failed: err=%v len=%d", err, len(runs))
			}
		}
	})

	b.Run("GetRun_Single", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			run, err := GetRun(ctx, fix.st, targetRun)
			if err != nil || run == nil || len(run.Cases) != 50 {
				b.Fatalf("GetRun failed: err=%v", err)
			}
		}
	})

	b.Run("SearchRunSummariesJSON_Unfiltered", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			var raw json.RawMessage
			err := fix.st.WithDBRead(func(db *sql.DB) error {
				var qErr error
				raw, qErr = SearchRunSummariesJSON(ctx, db, SearchRunSummariesOptions{})
				return qErr
			})
			if err != nil || len(raw) == 0 {
				b.Fatalf("SearchRunSummariesJSON failed: err=%v", err)
			}
		}
	})

	b.Run("SearchRunSummariesJSON_SearchTimeout", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			var raw json.RawMessage
			err := fix.st.WithDBRead(func(db *sql.DB) error {
				var qErr error
				raw, qErr = SearchRunSummariesJSON(ctx, db, SearchRunSummariesOptions{Criteria: timeoutCriteria})
				return qErr
			})
			if err != nil || len(raw) == 0 {
				b.Fatalf("SearchRunSummariesJSON(timeout) failed: err=%v", err)
			}
		}
	})

	b.Run("GetRunViewJSON_Single", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			var raw json.RawMessage
			err := fix.st.WithDBRead(func(db *sql.DB) error {
				var qErr error
				raw, qErr = GetRunViewJSON(ctx, db, targetRun, nil)
				return qErr
			})
			if err != nil || len(raw) == 0 {
				b.Fatalf("GetRunViewJSON failed: err=%v", err)
			}
		}
	})

	b.Run("GetRunViewJSON_WithCriteria", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			var raw json.RawMessage
			err := fix.st.WithDBRead(func(db *sql.DB) error {
				var qErr error
				raw, qErr = GetRunViewJSON(ctx, db, targetRun, timeoutCriteria)
				return qErr
			})
			if err != nil || len(raw) == 0 {
				b.Fatalf("GetRunViewJSON(criteria) failed: err=%v", err)
			}
		}
	})

	b.Run("GetDatasetOverviewJSON_Ref", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			var raw json.RawMessage
			err := fix.st.WithDBRead(func(db *sql.DB) error {
				var qErr error
				raw, qErr = GetDatasetOverviewJSON(ctx, db, DatasetOverviewOptions{})
				return qErr
			})
			if err != nil || len(raw) == 0 {
				b.Fatalf("GetDatasetOverviewJSON failed: err=%v", err)
			}
		}
	})
}

// TestEvalQueryPlanParity verifies exact output across multi-revision experiments
// (both re-ingested and raw unstripped older rows), multi-attempt cases, unrun cases,
// summary-only and empty runs, errors, mixed currencies, tags/notes, dataset/text/structured/time
// filters, and every sort field in ASC and DESC directions.
func TestEvalQueryPlanParity(t *testing.T) {
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })
	red := redactiontest.Default(t)

	// Run 1 (rev 1 -> rev 2): multi-revision experiment with uniform/partial repeats,
	// planned unrun case, multi-grader results, summary grades, and steps.
	run1Rev1 := ExperimentBatch{
		Evaluation:        "orca-bench",
		Name:              "run-1-old-name",
		Source:            "harbor",
		SourceEvalID:      qpPtr("parity-run-1"),
		SourcePath:        qpPtr("/runs/parity-1"),
		Model:             qpPtr("gpt-5"),
		Agent:             qpPtr("codex-cli"),
		PromptVariant:     qpPtr("v1"),
		Config:            MapValue(map[string]Value{"reasoning_effort": StringValue("medium")}),
		Metadata:          MapValue(map[string]Value{"env": StringValue("ci"), "category": StringValue("networking")}),
		ObservedTimestamp: 1_700_001_000_000_000_000,
		StartTime:         qpPtr(uint64(1_700_000_900_000_000_000)),
		EndTime:           qpPtr(uint64(1_700_001_000_000_000_000)),
		CostCurrency:      qpPtr("USD"),
		SummaryGrades: []GradeInput{
			{SourceGradeID: qpPtr("sg-old"), Name: qpPtr("mean_reward"), Score: qpPtr(0.1), Passed: qpPtr(false)},
		},
		Cases: []CaseInput{
			{
				SourceCaseID: qpPtr("planned-unrun"),
				Ordinal:      qpPtr(uint64(2)),
				Name:         qpPtr("planned-unrun-case"),
				Input:        StringValue("Planned case without results"),
			},
		},
		Results: []ResultInput{
			{
				Case: CaseInput{
					SourceCaseID: qpPtr("case-alpha"),
					Ordinal:      qpPtr(uint64(0)),
					Name:         qpPtr("alpha-old-title"),
					Input:        StringValue("Diagnose alpha timeout"),
					Target:       StringValue("fix alpha"),
					Metadata:     MapValue(map[string]Value{"difficulty": StringValue("hard"), "tags": ArrayValue(StringValue("k8s"), StringValue("dns"))}),
				},
				SourceResultID: qpPtr("alpha-r0"),
				RepeatIndex:    qpPtr(uint64(0)),
				Ordinal:        qpPtr(uint64(0)),
				Status:         qpPtr("failed"),
				Duration:       qpPtr(uint64(4_000_000_000)),
				InputTokens:    qpPtr(uint64(100)),
				OutputTokens:   qpPtr(uint64(50)),
				Cost:           qpPtr(0.01),
				CostCurrency:   qpPtr("USD"),
				Grades: []GradeInput{
					{SourceGradeID: qpPtr("g-a0-old"), Name: qpPtr("reward"), Score: qpPtr(0.0), Passed: qpPtr(false)},
				},
				Steps: []StepInput{
					{SourceStepID: qpPtr("s0"), Ordinal: qpPtr(uint64(0)), Kind: qpPtr("model"), Name: qpPtr("gpt-5"), Status: qpPtr("ok"), Output: StringValue("first try")},
				},
			},
			{
				Case: CaseInput{
					SourceCaseID: qpPtr("case-beta"),
					Ordinal:      qpPtr(uint64(1)),
					Name:         qpPtr("beta-stays-from-rev1"),
					Input:        StringValue("Diagnose beta latency"),
				},
				SourceResultID: qpPtr("beta-r0"),
				RepeatIndex:    qpPtr(uint64(0)),
				Ordinal:        qpPtr(uint64(1)),
				Status:         qpPtr("timeout"),
				ErrorMessage:   qpPtr("rpc timeout exceeded"),
				Duration:       qpPtr(uint64(9_000_000_000)),
				TotalTokens:    qpPtr(uint64(700)),
				Cost:           qpPtr(0.03),
				CostCurrency:   qpPtr("USD"),
				Grades: []GradeInput{
					{SourceGradeID: qpPtr("g-b0"), Name: qpPtr("reward"), Score: qpPtr(0.0), Passed: qpPtr(false)},
					{SourceGradeID: qpPtr("g-b1"), Name: qpPtr("evidence"), Score: qpPtr(0.5), Passed: nil},
				},
				Steps: []StepInput{
					{SourceStepID: qpPtr("bs0"), Ordinal: qpPtr(uint64(0)), Kind: qpPtr("model"), Name: qpPtr("gpt-5"), Status: qpPtr("ok")},
					{SourceStepID: qpPtr("bs1"), TurnStepID: qpPtr("bs0"), Ordinal: qpPtr(uint64(1)), Kind: qpPtr("tool"), Name: qpPtr("kubectl"), Status: qpPtr("error"), ErrorMessage: qpPtr("timeout connecting")},
				},
			},
		},
	}
	r1Out1, err := IngestExperiment(ctx, st, run1Rev1, red)
	require.NoError(t, err)
	run1ID := ingest.FormatUUID(r1Out1.ExperimentID)

	// Re-ingest Run 1 with updated header, updated alpha-r0, new alpha-r1 repeat (leaving beta-r0 in rev 1 record!).
	run1Rev2 := ExperimentBatch{
		Evaluation:        "orca-bench",
		Name:              "run-1-updated-name",
		Source:            "harbor",
		SourceEvalID:      qpPtr("parity-run-1"),
		SourcePath:        qpPtr("/runs/parity-1-v2"),
		Model:             qpPtr("gpt-5"),
		Agent:             qpPtr("codex-cli"),
		PromptVariant:     qpPtr("v1"),
		Config:            MapValue(map[string]Value{"reasoning_effort": StringValue("high")}),
		Metadata:          MapValue(map[string]Value{"env": StringValue("ci"), "category": StringValue("networking")}),
		ObservedTimestamp: 1_700_001_500_000_000_000,
		StartTime:         qpPtr(uint64(1_700_000_900_000_000_000)),
		EndTime:           qpPtr(uint64(1_700_001_500_000_000_000)),
		CostCurrency:      qpPtr("USD"),
		SummaryGrades: []GradeInput{
			{SourceGradeID: qpPtr("sg-new"), Name: qpPtr("mean_reward"), Score: qpPtr(0.65), Passed: qpPtr(true), Explanation: qpPtr("updated summary")},
		},
		Results: []ResultInput{
			{
				Case: CaseInput{
					SourceCaseID: qpPtr("case-alpha"),
					Ordinal:      qpPtr(uint64(0)),
					Name:         qpPtr("alpha-updated-title"),
					Input:        StringValue("Diagnose alpha timeout"),
					Target:       StringValue("fix alpha"),
					Metadata:     MapValue(map[string]Value{"difficulty": StringValue("hard"), "tags": ArrayValue(StringValue("k8s"), StringValue("dns"))}),
				},
				SourceResultID: qpPtr("alpha-r0"),
				RepeatIndex:    qpPtr(uint64(0)),
				Ordinal:        qpPtr(uint64(0)),
				Status:         qpPtr("passed"),
				Duration:       qpPtr(uint64(6_000_000_000)),
				InputTokens:    qpPtr(uint64(300)),
				OutputTokens:   qpPtr(uint64(120)),
				Cost:           qpPtr(0.02),
				CostCurrency:   qpPtr("USD"),
				Grades: []GradeInput{
					{SourceGradeID: qpPtr("g-a0-new"), Name: qpPtr("reward"), Score: qpPtr(1.0), Passed: qpPtr(true), Explanation: qpPtr("now passing")},
					{SourceGradeID: qpPtr("g-a0-ev"), Name: qpPtr("evidence"), Score: qpPtr(0.9), Passed: qpPtr(true)},
				},
				Steps: []StepInput{
					{SourceStepID: qpPtr("s0"), Ordinal: qpPtr(uint64(0)), Kind: qpPtr("model"), Name: qpPtr("gpt-5"), Status: qpPtr("ok"), Output: StringValue("second try")},
					{SourceStepID: qpPtr("s1"), TurnStepID: qpPtr("s0"), Ordinal: qpPtr(uint64(1)), Kind: qpPtr("tool"), Name: qpPtr("trace_query"), Status: qpPtr("ok")},
				},
			},
			{
				Case: CaseInput{
					SourceCaseID: qpPtr("case-alpha"),
					Ordinal:      qpPtr(uint64(0)),
					Name:         qpPtr("alpha-updated-title"),
					Input:        StringValue("Diagnose alpha timeout"),
					Target:       StringValue("fix alpha"),
				},
				SourceResultID: qpPtr("alpha-r1"),
				RepeatIndex:    qpPtr(uint64(1)),
				Ordinal:        qpPtr(uint64(2)),
				Status:         qpPtr("completed"),
				Duration:       qpPtr(uint64(5_000_000_000)),
				TotalTokens:    qpPtr(uint64(500)),
				Cost:           qpPtr(0.025),
				CostCurrency:   qpPtr("USD"),
				Grades: []GradeInput{
					{SourceGradeID: qpPtr("g-a1"), Name: qpPtr("reward"), Score: qpPtr(0.5), Passed: nil},
				},
			},
		},
	}
	_, err = IngestExperiment(ctx, st, run1Rev2, red)
	require.NoError(t, err)

	// Also inject an unstripped older eval_records row for Run 1 (received_order = -10)
	// containing superseded header/case/result/grade values so qualify row_number()
	// deduplication is directly exercised on overlapping records.
	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		staleRecordID := uuid.NewSHA1(uuid.NameSpaceOID, []byte("parity-run-1-stale-record")).String()
		_, execErr := db.ExecContext(ctx, `
			insert into eval_records
			select id,
			       $2::uuid as record_id,
			       -10::bigint as received_order,
			       evaluation,
			       'STALE_SHOULD_NOT_WIN' as name,
			       source,
			       source_eval_id,
			       source_path,
			       'stale-model' as model,
			       agent,
			       prompt_variant,
			       config,
			       metadata,
			       observed_timestamp,
			       start_time,
			       end_time,
			       999999::ubigint as duration,
			       input_tokens,
			       output_tokens,
			       total_tokens,
			       999.0::double as cost,
			       cost_currency,
			       trace_id,
			       span_id,
			       summary_grades,
			       cases,
			       results,
			       grades
			from eval_records
			where id = $1::uuid
			order by received_order desc
			limit 1`, run1ID, staleRecordID)
		return execErr
	}))

	// Run 2: comparable run in same dataset with uniform repeats (k=2), stored duration/cost.
	run2Out, err := IngestExperiment(ctx, st, ExperimentBatch{
		Evaluation:        "orca-bench",
		Name:              "run-2-uniform",
		Source:            "harbor",
		SourceEvalID:      qpPtr("parity-run-2"),
		Model:             qpPtr("claude-sonnet-4"),
		Agent:             qpPtr("claude-code"),
		ObservedTimestamp: 1_700_002_000_000_000_000,
		StartTime:         qpPtr(uint64(1_700_001_900_000_000_000)),
		EndTime:           qpPtr(uint64(1_700_002_000_000_000_000)),
		Duration:          qpPtr(uint64(12_000_000_000)),
		InputTokens:       qpPtr(uint64(2_000)),
		OutputTokens:      qpPtr(uint64(800)),
		Cost:              qpPtr(0.15),
		CostCurrency:      qpPtr("USD"),
		Results: []ResultInput{
			{
				Case: CaseInput{
					SourceCaseID: qpPtr("case-alpha"),
					Ordinal:      qpPtr(uint64(0)),
					Name:         qpPtr("alpha-updated-title"),
					Input:        StringValue("Diagnose alpha timeout"),
					Target:       StringValue("fix alpha"),
				},
				SourceResultID: qpPtr("r2-a0"),
				RepeatIndex:    qpPtr(uint64(0)),
				Status:         qpPtr("passed"),
				Grades:         []GradeInput{{Name: qpPtr("reward"), Score: qpPtr(1.0), Passed: qpPtr(true)}},
			},
			{
				Case: CaseInput{
					SourceCaseID: qpPtr("case-alpha"),
					Ordinal:      qpPtr(uint64(0)),
					Name:         qpPtr("alpha-updated-title"),
					Input:        StringValue("Diagnose alpha timeout"),
					Target:       StringValue("fix alpha"),
				},
				SourceResultID: qpPtr("r2-a1"),
				RepeatIndex:    qpPtr(uint64(1)),
				Status:         qpPtr("passed"),
				Grades:         []GradeInput{{Name: qpPtr("reward"), Score: qpPtr(1.0), Passed: qpPtr(true)}},
			},
		},
	}, red)
	require.NoError(t, err)
	run2ID := ingest.FormatUUID(run2Out.ExperimentID)

	// Run 3: summary-only run (0 cases, has summary grades).
	run3Out, err := IngestExperiment(ctx, st, ExperimentBatch{
		Evaluation:        "summary-only-ds",
		Name:              "run-3-summary",
		Source:            "parquet",
		SourceEvalID:      qpPtr("parity-run-3"),
		Model:             qpPtr("o3-mini"),
		ObservedTimestamp: 1_700_000_500_000_000_000,
		SummaryGrades: []GradeInput{
			{SourceGradeID: qpPtr("sg3-1"), Name: qpPtr("accuracy"), Score: qpPtr(0.88), Passed: qpPtr(true)},
			{SourceGradeID: qpPtr("sg3-2"), Name: qpPtr("f1"), Score: qpPtr(0.84), Passed: qpPtr(true)},
		},
	}, red)
	require.NoError(t, err)
	run3ID := ingest.FormatUUID(run3Out.ExperimentID)

	// Run 4: completely empty run (0 cases, 0 summary grades).
	run4Out, err := IngestExperiment(ctx, st, ExperimentBatch{
		Evaluation:        "empty-ds",
		Name:              "run-4-empty",
		Source:            "csv",
		SourceEvalID:      qpPtr("parity-run-4"),
		ObservedTimestamp: 1_700_000_100_000_000_000,
	}, red)
	require.NoError(t, err)
	run4ID := ingest.FormatUUID(run4Out.ExperimentID)

	// Run 5: mixed-currency results (computed cost must be null) + ungraded result without pass rule.
	run5Out, err := IngestExperiment(ctx, st, ExperimentBatch{
		Evaluation:        "mixed-ds",
		Name:              "run-5-mixed-currency",
		Source:            "promptfoo",
		SourceEvalID:      qpPtr("parity-run-5"),
		Model:             qpPtr("gemini-2.5-pro"),
		ObservedTimestamp: 1_700_003_000_000_000_000,
		Results: []ResultInput{
			{
				Case:           CaseInput{SourceCaseID: qpPtr("m-1"), Ordinal: qpPtr(uint64(0)), Input: StringValue("q1")},
				SourceResultID: qpPtr("m-r1"),
				Status:         qpPtr("completed"),
				Cost:           qpPtr(0.05),
				CostCurrency:   qpPtr("USD"),
				Grades:         []GradeInput{{Name: qpPtr("rubric"), Score: qpPtr(0.7)}},
			},
			{
				Case:           CaseInput{SourceCaseID: qpPtr("m-2"), Ordinal: qpPtr(uint64(1)), Input: StringValue("q2")},
				SourceResultID: qpPtr("m-r2"),
				Status:         qpPtr("completed"),
				Cost:           qpPtr(0.04),
				CostCurrency:   qpPtr("EUR"),
				Grades:         []GradeInput{{Name: qpPtr("rubric"), Score: qpPtr(0.9)}},
			},
		},
	}, red)
	require.NoError(t, err)
	run5ID := ingest.FormatUUID(run5Out.ExperimentID)

	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		for _, tag := range []string{"multi-rev", "priority"} {
			if _, err := AddTagWithRedactor(ctx, db, AnnotationScopeExperiment, "", run1ID, tag, red); err != nil {
				return err
			}
		}
		if _, err := SetNoteWithRedactor(ctx, db, AnnotationScopeExperiment, "", run1ID, "updated run 1 note", red); err != nil {
			return err
		}
		if _, err := AddTagWithRedactor(ctx, db, AnnotationScopeCase, "orca-bench", "case-alpha", "flaky", red); err != nil {
			return err
		}
		if _, err := SetNoteWithRedactor(ctx, db, AnnotationScopeCase, "orca-bench", "case-beta", "investigate timeout", red); err != nil {
			return err
		}
		return nil
	}))

	// Collect every query result into a deterministic map for both assertions and snapshot comparison.
	snapshot := map[string]json.RawMessage{}
	putJSON := func(key string, v any) {
		b, mErr := json.Marshal(v)
		require.NoError(t, mErr)
		snapshot[key] = json.RawMessage(b)
	}

	// 1. ListRuns variants
	allRuns, err := ListRuns(ctx, st, ListRunsOptions{})
	require.NoError(t, err)
	require.Len(t, allRuns, 5)
	putJSON("list_runs_all", allRuns)

	dsRuns, err := ListRuns(ctx, st, ListRunsOptions{Datasets: []string{"orca-bench"}})
	require.NoError(t, err)
	require.Len(t, dsRuns, 2)
	putJSON("list_runs_dataset", dsRuns)

	searchRuns, err := ListRuns(ctx, st, ListRunsOptions{Search: "timeout"})
	require.NoError(t, err)
	require.NotEmpty(t, searchRuns)
	putJSON("list_runs_timeout", searchRuns)

	limitRuns, err := ListRuns(ctx, st, ListRunsOptions{Limit: 2})
	require.NoError(t, err)
	require.Len(t, limitRuns, 2)
	putJSON("list_runs_limit2", limitRuns)

	// Verify multi-revision winning header/values on Run 1.
	for _, r := range allRuns {
		if r.ID == run1ID {
			assert.Equal(t, "run-1-updated-name", r.Name)
			require.NotNil(t, r.Model)
			assert.Equal(t, "gpt-5", *r.Model)
			assert.Equal(t, 3, r.CaseCount)
			assert.Equal(t, 3, r.ResultCount)
			assert.Equal(t, 1, r.UnrunCaseCount)
			assert.Equal(t, "partial", r.RepeatScope)
			require.Len(t, r.SummaryGrades, 1)
			assert.Equal(t, "mean_reward", r.SummaryGrades[0].Name)
			require.NotNil(t, r.SummaryGrades[0].Score)
			assert.InDelta(t, 0.65, *r.SummaryGrades[0].Score, 1e-9)
		}
		if r.ID == run5ID {
			assert.Nil(t, r.Cost)
			assert.Equal(t, "none", r.CostSource)
		}
	}

	// 2. GetRun on every single run (multi-rev, comparable, summary-only, empty, mixed-currency)
	for i, id := range []string{run1ID, run2ID, run3ID, run4ID, run5ID} {
		detail, gErr := GetRun(ctx, st, id)
		require.NoError(t, gErr)
		putJSON(fmt.Sprintf("get_run_%d", i+1), detail)
		if id == run1ID {
			assert.Equal(t, []string{run2ID}, detail.ComparableRunIDs)
			assert.Equal(t, "run-1-updated-name", detail.Name)
			assert.Len(t, detail.Cases, 3)
		}
	}

	// 3. SearchRunSummariesJSON & Arrow across filters and EVERY sort field x direction
	sortFields := []string{
		"started", "startTime", "observedTimestamp", "duration", "dataset",
		"evaluation", "name", "source", "model", "caseCount", "resultCount",
		"passedCount", "failedCount", "errorCount", "passRate", "passAt1",
		"passPowK", "passAtK", "totalCost", "cost", "totalTokens", "toolCallCount",
	}
	timeoutCriteria := map[string]any{
		"type":  "text",
		"query": map[string]any{"fieldOperator": "CONTAINS", "value": "timeout"},
	}

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		// Default sort + Arrow row count check
		rawDefault, err := SearchRunSummariesJSON(ctx, db, SearchRunSummariesOptions{})
		require.NoError(t, err)
		snapshot["summaries_default"] = rawDefault

		arrowRes, err := SearchRunSummariesArrow(ctx, db, SearchRunSummariesOptions{})
		require.NoError(t, err)
		var arrowBuf bytes.Buffer
		require.NoError(t, arrowRes.Write(ctx, &arrowBuf))
		arrowReader, err := ipc.NewReader(bytes.NewReader(arrowBuf.Bytes()))
		require.NoError(t, err)
		require.True(t, arrowReader.Next())
		assert.Equal(t, int64(5), arrowReader.RecordBatch().NumRows())
		arrowReader.Release()

		// Dataset + text + time range + limit filters
		rawDS, err := SearchRunSummariesJSON(ctx, db, SearchRunSummariesOptions{Datasets: []string{"orca-bench"}})
		require.NoError(t, err)
		snapshot["summaries_dataset"] = rawDS

		rawTimeout, err := SearchRunSummariesJSON(ctx, db, SearchRunSummariesOptions{Criteria: timeoutCriteria})
		require.NoError(t, err)
		snapshot["summaries_timeout"] = rawTimeout

		startTS := uint64(1_700_000_800_000_000_000)
		endTS := uint64(1_700_002_500_000_000_000)
		rawTime, err := SearchRunSummariesJSON(ctx, db, SearchRunSummariesOptions{
			TimeRange: timerange.TimeRange{Start: &startTS, End: &endTS},
		})
		require.NoError(t, err)
		snapshot["summaries_timerange"] = rawTime

		lim := int64(2)
		rawLimit, err := SearchRunSummariesJSON(ctx, db, SearchRunSummariesOptions{
			Options: search.ResultOptions{Limit: &lim},
		})
		require.NoError(t, err)
		snapshot["summaries_limit2"] = rawLimit

		// Every sort field in asc and desc
		for _, field := range sortFields {
			for _, dir := range []string{"asc", "desc"} {
				rawSorted, sErr := SearchRunSummariesJSON(ctx, db, SearchRunSummariesOptions{
					Options: search.ResultOptions{
						Sort: &search.Sort{Field: field, Direction: dir},
					},
				})
				require.NoError(t, sErr, "field=%s dir=%s", field, dir)
				snapshot[fmt.Sprintf("summaries_sort_%s_%s", field, dir)] = rawSorted
			}
		}

		// 4. GetRunViewJSON & Arrow on every run (nil criteria + with criteria on run 1)
		for i, id := range []string{run1ID, run2ID, run3ID, run4ID, run5ID} {
			rvRaw, rvErr := GetRunViewJSON(ctx, db, id, nil)
			require.NoError(t, rvErr)
			snapshot[fmt.Sprintf("run_view_%d", i+1)] = rvRaw

			rvArrow, rvAErr := GetRunViewArrow(ctx, db, id, nil)
			require.NoError(t, rvAErr)
			assert.Equal(t, int64(1), rvArrow.NumRows())
			rvArrow.Close()
		}

		rvCrit, err := GetRunViewJSON(ctx, db, run1ID, timeoutCriteria)
		require.NoError(t, err)
		snapshot["run_view_1_criteria_timeout"] = rvCrit

		rvCritArrow, err := GetRunViewArrow(ctx, db, run1ID, timeoutCriteria)
		require.NoError(t, err)
		assert.Equal(t, int64(1), rvCritArrow.NumRows())
		rvCritArrow.Close()

		return nil
	}))

	// Verify key Run 1 summary + run-view JSON semantics directly.
	var defaultSummaries []map[string]any
	require.NoError(t, json.Unmarshal(snapshot["summaries_default"], &defaultSummaries))
	require.Len(t, defaultSummaries, 5)
	for _, s := range defaultSummaries {
		if s["id"] == run1ID {
			assert.Equal(t, "run-1-updated-name", s["name"])
			assert.Equal(t, "high", s["reasoningEffort"])
			assert.Equal(t, float64(2), s["taggedCaseCount"])
			assert.Equal(t, "updated run 1 note", s["localNote"])
			assert.Equal(t, []any{"multi-rev", "priority"}, s["localTags"])
		}
	}

	var run1View map[string]any
	require.NoError(t, json.Unmarshal(snapshot["run_view_1"], &run1View))
	assert.Equal(t, []any{run2ID}, run1View["comparableRunIDs"])
	assert.Equal(t, []any{"reward", "evidence"}, run1View["graders"])
	assert.Len(t, run1View["cases"], 3)
	assert.Len(t, run1View["results"], 3)

	var run3View map[string]any
	require.NoError(t, json.Unmarshal(snapshot["run_view_3"], &run3View))
	assert.Equal(t, []any{"accuracy", "f1"}, run3View["graders"])
	assert.Empty(t, run3View["cases"])
}
