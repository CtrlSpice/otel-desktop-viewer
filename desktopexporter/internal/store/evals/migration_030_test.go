package evals_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.uber.org/zap"
)

func TestMigration030EvalsScaleCappedMemoryUpgradeAndReadBench(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "scale-v29.duckdb")
	st, err := store.NewStore(ctx, dbPath, zap.NewNop())
	require.NoError(t, err)
	red := redactiontest.Default(t)

	// 1. Seed OTLP spans, logs, and 200k metric datapoints (~1M+ search_postings).
	td := ptrace.NewTraces()
	sp := td.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp.SetTraceID(pcommon.TraceID{15: 7})
	sp.SetSpanID(pcommon.SpanID{7: 7})
	sp.SetName("orders-gateway payment-retry")
	sp.Attributes().PutStr("http.route", "/v1/pay")
	require.NoError(t, st.WithConn(func(c driver.Conn) error {
		_, ingestErr := spans.IngestReport(ctx, c, redactiontest.SealTraces(t, td))
		return ingestErr
	}))

	ld := plog.NewLogs()
	lr := ld.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
	lr.Body().SetStr("payment retry succeeded on db")
	lr.Attributes().PutStr("env", "staging")
	require.NoError(t, st.WithConn(func(c driver.Conn) error {
		_, ingestErr := logs.IngestReport(ctx, c, redactiontest.SealLogs(t, ld))
		return ingestErr
	}))

	const totalPoints = 200_000
	const batchPoints = 50_000
	for offset := 0; offset < totalPoints; offset += batchPoints {
		m := pmetric.NewMetrics()
		rm := m.ResourceMetrics().AppendEmpty()
		rm.Resource().Attributes().PutStr("service.name", "billing")
		metric := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
		metric.SetName("http.latency")
		metric.SetDescription("gateway latency")
		pts := metric.SetEmptyGauge().DataPoints()
		for i := range batchPoints {
			dp := pts.AppendEmpty()
			dp.SetTimestamp(pcommon.Timestamp(10_000 + offset + i))
			dp.SetDoubleValue(float64(i))
			dp.Attributes().PutStr("method", "POST")
			dp.Attributes().PutStr("region", "us-east")
			dp.Attributes().PutStr("tier", "canary")
			dp.Attributes().PutStr("code", "200")
			dp.Attributes().PutStr("route", "/checkout")
			dp.Attributes().PutStr("req", fmt.Sprintf("req-%05d", (offset+i)%40000))
		}
		require.NoError(t, st.WithConn(func(c driver.Conn) error {
			_, ingestErr := metrics.IngestReport(ctx, c, redactiontest.SealMetrics(t, m))
			return ingestErr
		}))
	}

	// 2. Seed two Evals runs totaling 5,000 steps across 200 cases.
	seedRun := func(runIdx int) evals.IngestOutcome {
		results := make([]evals.ResultInput, 100)
		for ci := range 100 {
			steps := make([]evals.StepInput, 25)
			for si := range 25 {
				outText := fmt.Sprintf("step output run-%d case-%03d step-%02d", runIdx, ci, si)
				var parent *string
				if si == 0 && runIdx == 0 && ci == 0 {
					outText = "payment retry transient backoff ok"
				} else if si == 0 && runIdx == 1 && ci == 0 {
					outText = "payment ok; unrelated retry"
					if si == 0 {
						p := "step-root"
						parent = &p
					}
				}
				extras := evals.MapValue(map[string]evals.Value{
					"cached_tokens":    evals.Int64Value(64),
					"reasoning_tokens": evals.Int64Value(16),
				})
				if parent != nil {
					extras = evals.MapValue(map[string]evals.Value{
						"parent_step_id":   evals.StringValue(*parent),
						"cached_tokens":    evals.Int64Value(64),
						"reasoning_tokens": evals.Int64Value(16),
					})
				}
				steps[si] = evals.StepInput{
					SourceStepID: ptr(fmt.Sprintf("step-%02d", si)),
					Ordinal:      ptr(uint64(si)),
					Kind:         ptr("tool"),
					Name:         ptr("exec"),
					Status:       ptr("ok"),
					Input:        evals.MapValue(map[string]evals.Value{"cmd": evals.StringValue("pytest -q")}),
					Output:       evals.StringValue(outText),
					InputTokens:  ptr(uint64(100)),
					OutputTokens: ptr(uint64(25)),
					TotalTokens:  ptr(uint64(125)),
					Extras:       extras,
				}
			}
			cid := fmt.Sprintf("orca-bench/task-%03d", ci)
			results[ci] = evals.ResultInput{
				Case: evals.CaseInput{
					SourceCaseID: &cid,
					Ordinal:      ptr(uint64(ci)),
					Name:         ptr(fmt.Sprintf("Task %03d", ci)),
					Input:        evals.StringValue(fmt.Sprintf("Solve task %03d", ci)),
				},
				SourceResultID: ptr(fmt.Sprintf("res-%d-%03d", runIdx, ci)),
				Status:         ptr("pass"),
				Grades:         []evals.GradeInput{{Name: ptr("reward"), Score: ptr(1.0), Passed: ptr(true)}},
				Steps:          steps,
			}
		}
		out, inErr := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
			Evaluation:        "orca-bench/orca-bench",
			Name:              fmt.Sprintf("run-%d", runIdx),
			Source:            "harbor",
			SourceEvalID:      ptr(fmt.Sprintf("eval-%d", runIdx)),
			ObservedTimestamp: uint64(1_700_000_000_000_000_000 + runIdx),
			Results:           results,
		}, red)
		require.NoError(t, inErr)
		return out
	}

	out0 := seedRun(0)
	out1 := seedRun(1)
	run0ID := ingest.FormatUUID(out0.ExperimentID)
	run1ID := ingest.FormatUUID(out1.ExperimentID)
	require.NoError(t, st.Close())

	// 3. Rewind the stored database back to authentic v29 shape (nested eval_records.steps,
	// non-attribute search_postings, no search_tokens/eval_step_rows/eval_step_payloads).
	rawDB, err := sql.Open("duckdb", dbPath)
	require.NoError(t, err)
	_, err = rawDB.Exec(`
		drop view if exists eval_steps;
		drop view if exists eval_grades;
		drop view if exists eval_results;
		drop view if exists eval_cases;
		drop view if exists eval_experiments;

		alter table eval_records add column steps struct(
			id uuid, result_id uuid, case_id uuid, source_step_id varchar, ordinal ubigint,
			kind varchar, name varchar, status varchar, error_message varchar,
			input variant, output variant, observed_timestamp ubigint,
			start_time ubigint, end_time ubigint, duration ubigint,
			input_tokens ubigint, output_tokens ubigint, total_tokens ubigint,
			cost double, cost_currency varchar, trace_id uuid, span_id ubigint, extras variant
		)[] not null default [];

		update eval_records rec set steps = coalesce((
			select list(struct_pack(
				id := s.id, result_id := s.result_id, case_id := s.case_id,
				source_step_id := s.source_step_id, ordinal := s.ordinal, kind := s.kind,
				name := s.name, status := s.status, error_message := s.error_message,
				input := p.input, output := p.output, observed_timestamp := s.observed_timestamp,
				start_time := s.start_time, end_time := s.end_time, duration := s.duration,
				input_tokens := s.input_tokens, output_tokens := s.output_tokens, total_tokens := s.total_tokens,
				cost := s.cost, cost_currency := s.cost_currency, trace_id := s.trace_id,
				span_id := s.span_id, extras := p.extras
			) order by s.step_order)
			from eval_step_rows s
			left join eval_step_payloads p on p.experiment_id = s.experiment_id and p.step_id = s.id
			where s.experiment_id = rec.id
		), []);

		drop table eval_step_payloads;
		drop table eval_step_rows;
		drop table eval_notes;
		drop table eval_tags;

		insert into search_paths (identity, owner, path, kind, key, key_text, attribute_scope, is_attribute) values
			('v29-step-out-path', 'step', '["output"]'::json, 'string', 'output', '', 'step', false),
			('v29-case-name-path', 'case', '["name"]'::json, 'string', 'name', '', 'case', false),
			('v29-case-src-path', 'case', '["source_case_id"]'::json, 'string', 'source_case_id', '', 'case', false);

		insert into search_values (identity, kind, value)
		select distinct md5(s.output::varchar), 'string', s.output::varchar
		from (select unnest(steps) as s from eval_records) sub
		where s.output is not null
		  and not exists (select 1 from search_values old where old.identity = md5(s.output::varchar));

		insert into search_values (identity, kind, value)
		select distinct md5(v), 'string', v
		from (
			select c.name as v from (select unnest(cases) as c from eval_records) c_sub where c.name is not null
			union
			select c.source_case_id as v from (select unnest(cases) as c from eval_records) c_sub where c.source_case_id is not null
		) cv
		where not exists (select 1 from search_values old where old.identity = md5(cv.v));

		insert into search_postings
		select o.id, p.id, v.id
		from (select unnest(steps) as s from eval_records) sub
		join search_owners o on o.ref = 'experiment:step:' || s.id::varchar
		join search_paths p on p.identity = 'v29-step-out-path'
		join search_values v on v.identity = md5(s.output::varchar);

		insert into search_postings
		select o.id, p.id, v.id
		from (select id as exp_id, unnest(cases) as c from eval_records) sub
		join search_owners o on o.ref = 'experiment:case:' || sub.exp_id::varchar || ':' || sub.c.id::varchar
		join search_paths p on p.identity = 'v29-case-name-path'
		join search_values v on v.identity = md5(sub.c.name)
		where sub.c.name is not null;

		insert into search_postings
		select o.id, p.id, v.id
		from (select id as exp_id, unnest(cases) as c from eval_records) sub
		join search_owners o on o.ref = 'experiment:case:' || sub.exp_id::varchar || ':' || sub.c.id::varchar
		join search_paths p on p.identity = 'v29-case-src-path'
		join search_values v on v.identity = md5(sub.c.source_case_id)
		where sub.c.source_case_id is not null;

		drop table if exists search_token_postings;
		drop table if exists search_tokens;
		drop sequence if exists search_token_ids;

		update schema_meta set version = 29;
	`)
	require.NoError(t, err)

	var prePostings int64
	require.NoError(t, rawDB.QueryRow(`select count(*) from search_postings`).Scan(&prePostings))
	require.Greater(t, prePostings, int64(1_000_000))
	require.NoError(t, rawDB.Close())

	// 4. Open with tight 192 MiB cap to execute Migration 030 under low memory.
	startMig := time.Now()
	migrated, err := store.NewStore(ctx, dbPath, zap.NewNop(), store.WithMemoryCap(192<<20))
	require.NoError(t, err)
	migElapsed := time.Since(startMig)
	t.Cleanup(func() { require.NoError(t, migrated.Close()) })

	var tokenCount, tokenPostings int64
	require.NoError(t, migrated.WithDBRead(func(db *sql.DB) error {
		require.NoError(t, db.QueryRow(`select count(*) from search_tokens`).Scan(&tokenCount))
		require.NoError(t, db.QueryRow(`select count(*) from search_token_postings`).Scan(&tokenPostings))
		assertZeroCatalogueOrphans(t, db, "after scale v29->v30 migration")
		return nil
	}))
	t.Logf("Migration 030 on %d v29 postings -> %d tokens, %d token postings under 192 MiB cap took %s",
		prePostings, tokenCount, tokenPostings, migElapsed)

	// 5. Verify Evals read endpoints and search semantics on the migrated store.
	startSummary := time.Now()
	allRuns, err := evals.SearchRuns(ctx, migrated, evals.ListRunsOptions{})
	require.NoError(t, err)
	summaryElapsed := time.Since(startSummary)
	require.Len(t, allRuns, 2)

	hitsTrigram, err := evals.SearchRuns(ctx, migrated, evals.ListRunsOptions{Search: "paym"})
	require.NoError(t, err)
	require.Len(t, hitsTrigram, 2)

	quotedSameOwner, err := evals.SearchRuns(ctx, migrated, evals.ListRunsOptions{Search: `"payment transient"`})
	require.NoError(t, err)
	require.Len(t, quotedSameOwner, 1, "quoted multi-word matches single step owner in run0")

	quotedCrossOwner, err := evals.SearchRuns(ctx, migrated, evals.ListRunsOptions{Search: `"task-000 payment"`})
	require.NoError(t, err)
	require.Empty(t, quotedCrossOwner, "quoted multi-word does not cross case/step boundary")

	unquotedCrossOwner, err := evals.SearchRuns(ctx, migrated, evals.ListRunsOptions{Search: "task-000 payment"})
	require.NoError(t, err)
	require.Len(t, unquotedCrossOwner, 2, "unquoted multi-word matches across case+step candidate scope")

	exactShort, err := evals.SearchRuns(ctx, migrated, evals.ListRunsOptions{Search: "ok"})
	require.NoError(t, err)
	require.Len(t, exactShort, 2)

	noFalseShort, err := evals.SearchRuns(ctx, migrated, evals.ListRunsOptions{Search: "re"})
	require.NoError(t, err)
	require.Empty(t, noFalseShort, "2-byte term must not match 'retry'")

	// Lazy run view -> GetCase -> GetStep + Arrow read path timings.
	var viewElapsed, caseElapsed, stepElapsed time.Duration
	require.NoError(t, migrated.WithDBRead(func(db *sql.DB) error {
		sumArrow, sErr := evals.SearchRunSummariesArrow(ctx, db, evals.SearchRunSummariesOptions{})
		if sErr != nil {
			return sErr
		}
		defer sumArrow.Close()
		require.Equal(t, int64(2), sumArrow.NumRows())

		startView := time.Now()
		viewArrow, vErr := evals.GetRunViewArrow(ctx, db, run1ID, nil)
		if vErr != nil {
			return vErr
		}
		defer viewArrow.Close()
		viewElapsed = time.Since(startView)

		viewJSON, vjErr := evals.GetRunViewJSON(ctx, db, run1ID, nil)
		if vjErr != nil {
			return vjErr
		}
		var viewDoc struct {
			Results []struct {
				StepCount int64 `json:"stepCount"`
			} `json:"results"`
			Steps []json.RawMessage `json:"steps"`
		}
		if err := json.Unmarshal(viewJSON, &viewDoc); err != nil {
			return err
		}
		require.Len(t, viewDoc.Results, 100)
		require.Equal(t, int64(25), viewDoc.Results[0].StepCount)
		require.Empty(t, viewDoc.Steps)

		startCase := time.Now()
		caseArrow, cErr := evals.GetCaseArrow(ctx, db, []string{run1ID}, "orca-bench/task-000")
		if cErr != nil {
			return cErr
		}
		defer caseArrow.Close()
		caseElapsed = time.Since(startCase)

		caseJSON, cjErr := evals.GetCaseJSON(ctx, db, []string{run1ID}, "orca-bench/task-000")
		if cjErr != nil {
			return cjErr
		}
		var caseDoc struct {
			Steps []struct {
				ID              string  `json:"id"`
				ParentStepID    *string `json:"parentStepID"`
				CacheTokens     *string `json:"cacheTokens"`
				ReasoningTokens *string `json:"reasoningTokens"`
			} `json:"steps"`
		}
		if err := json.Unmarshal(caseJSON, &caseDoc); err != nil {
			return err
		}
		require.Len(t, caseDoc.Steps, 25)
		require.Equal(t, ptr("step-root"), caseDoc.Steps[0].ParentStepID)
		require.Equal(t, ptr("64"), caseDoc.Steps[0].CacheTokens)
		require.Equal(t, ptr("16"), caseDoc.Steps[0].ReasoningTokens)

		startStep := time.Now()
		stepArrow, stErr := evals.GetStepArrow(ctx, db, caseDoc.Steps[0].ID, &run1ID)
		if stErr != nil {
			return stErr
		}
		defer stepArrow.Close()
		stepElapsed = time.Since(startStep)

		stepJSON, sjErr := evals.GetStepJSON(ctx, db, run1ID, caseDoc.Steps[0].ID)
		if sjErr != nil {
			return sjErr
		}
		require.Contains(t, string(stepJSON), "pytest -q")
		require.Contains(t, string(stepJSON), "payment ok; unrelated retry")

		// Check OTLP signals after migration as well.
		for _, chk := range []string{"span", "log", "metric"} {
			q := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "/v1/pay"}}
			if chk == "log" {
				q.Query.Value = "staging"
			} else if chk == "metric" {
				q.Query.Value = "/checkout"
			}
			var raw json.RawMessage
			switch chk {
			case "span":
				raw, err = spans.SearchTraceSummaries(ctx, db, timerange.TimeRange{}, q)
			case "log":
				raw, err = logs.Search(ctx, db, timerange.TimeRange{}, q)
			case "metric":
				raw, err = metrics.SearchSummaries(ctx, db, timerange.TimeRange{}, q)
			}
			require.NoError(t, err)
			var items []json.RawMessage
			require.NoError(t, json.Unmarshal(raw, &items))
			require.Len(t, items, 1, chk)
		}
		return nil
	}))

	t.Logf("Post-migration Evals read latencies: SearchRuns=%s, GetRunViewArrow=%s, GetCaseArrow=%s, GetStepArrow=%s",
		summaryElapsed, viewElapsed, caseElapsed, stepElapsed)

	// 6. Verify eval_tags/eval_notes exist and work on the migrated store, and DeleteRun leaves zero orphans.
	addTagRes, tagErr := func() (evals.EvalTagMutationResult, error) {
		var res evals.EvalTagMutationResult
		wErr := migrated.WithDBWrite(func(db *sql.DB) error {
			var innerErr error
			res, innerErr = evals.AddTagWithRedactor(ctx, db, evals.AnnotationScopeCase, "orca-bench/orca-bench", "orca-bench/task-000", "Flaky", red)
			return innerErr
		})
		return res, wErr
	}()
	require.NoError(t, tagErr)
	assert.Equal(t, []string{"flaky"}, addTagRes.Tags)

	require.NoError(t, migrated.WithDBWrite(func(db *sql.DB) error {
		_, err := evals.SetNoteWithRedactor(ctx, db, evals.AnnotationScopeCase, "orca-bench/orca-bench", "orca-bench/task-000", "Migrated note", red)
		return err
	}))

	require.NoError(t, migrated.WithDBRead(func(db *sql.DB) error {
		viewJSON, vjErr := evals.GetRunViewJSON(ctx, db, run1ID, nil)
		require.NoError(t, vjErr)
		var viewDoc struct {
			Run struct {
				TaggedCaseCount int64 `json:"taggedCaseCount"`
			} `json:"run"`
			LocalTagFacets []struct {
				Tag   string `json:"tag"`
				Count int64  `json:"count"`
			} `json:"localTagFacets"`
		}
		require.NoError(t, json.Unmarshal(viewJSON, &viewDoc))
		assert.Equal(t, int64(1), viewDoc.Run.TaggedCaseCount)
		require.Len(t, viewDoc.LocalTagFacets, 1)
		assert.Equal(t, "flaky", viewDoc.LocalTagFacets[0].Tag)
		assert.Equal(t, int64(1), viewDoc.LocalTagFacets[0].Count)
		return nil
	}))

	deleted, err := evals.DeleteRun(ctx, migrated, run0ID)
	require.NoError(t, err)
	assert.True(t, deleted)
	require.NoError(t, migrated.WithDBRead(func(db *sql.DB) error {
		assertZeroCatalogueOrphans(t, db, "after DeleteRun on migrated store")
		return nil
	}))
}

func TestMigration030NormalizesLegacyModelParentsAndPreservesTurnStepID(t *testing.T) {
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "legacy-steps-v29.duckdb")
	st, err := store.NewStore(ctx, dbPath, zap.NewNop())
	require.NoError(t, err)
	require.NoError(t, st.Close())

	rawDB, err := sql.Open("duckdb", dbPath)
	require.NoError(t, err)

	const (
		expID      = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa1"
		recID      = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbb1"
		caseID     = "cccccccc-cccc-cccc-cccc-ccccccccccc1"
		res1ID     = "dddddddd-dddd-dddd-dddd-ddddddddddd1"
		res2ID     = "dddddddd-dddd-dddd-dddd-ddddddddddd2"
		mTopID     = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeee01"
		tTopUUID   = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeee02"
		obsTopSrc  = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeee03"
		subToolID  = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeee04"
		mSubID     = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeee05"
		tSubID     = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeee06"
		tExplicit  = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeee07"
		otherResSt = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeee08"
	)

	_, err = rawDB.Exec(fmt.Sprintf(`
		drop view if exists eval_steps;
		drop view if exists eval_grades;
		drop view if exists eval_results;
		drop view if exists eval_cases;
		drop view if exists eval_experiments;

		alter table eval_records add column steps struct(
			id uuid, result_id uuid, case_id uuid, source_step_id varchar, ordinal ubigint,
			kind varchar, name varchar, status varchar, error_message varchar,
			input variant, output variant, observed_timestamp ubigint,
			start_time ubigint, end_time ubigint, duration ubigint,
			input_tokens ubigint, output_tokens ubigint, total_tokens ubigint,
			cost double, cost_currency varchar, trace_id uuid, span_id ubigint, extras variant
		)[] not null default [];

		drop table eval_step_payloads;
		drop table eval_step_rows;
		drop table eval_notes;
		drop table eval_tags;
		drop table if exists search_token_postings;
		drop table if exists search_tokens;
		drop sequence if exists search_token_ids;

		insert into eval_records (
			id, record_id, evaluation, name, source, observed_timestamp, cases, results, steps
		) values (
			'%s'::uuid, '%s'::uuid, 'mig-hier', 'run-legacy', 'harbor', 100,
			[{'id': '%s'::uuid, 'source_case_id': 'case-hier', 'ordinal': 0, 'name': 'Hier Case', 'input': 'in'::variant, 'target': null::variant, 'metadata': null::variant}],
			[
				{'id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_result_id': 'res-1', 'repeat_index': 0, 'ordinal': 0, 'status': 'passed', 'error_message': null, 'output': 'ok'::variant, 'observed_timestamp': 100, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': null, 'output_tokens': null, 'total_tokens': null, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': null::variant},
				{'id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_result_id': 'res-2', 'repeat_index': 1, 'ordinal': 1, 'status': 'passed', 'error_message': null, 'output': 'ok'::variant, 'observed_timestamp': 101, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': null, 'output_tokens': null, 'total_tokens': null, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': null::variant}
			],
			[
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_step_id': 'm-top-src', 'ordinal': 0, 'kind': 'model', 'name': 'gpt-5', 'status': 'ok', 'error_message': null, 'input': null::variant, 'output': 'calling tools'::variant, 'observed_timestamp': 100, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': null, 'output_tokens': null, 'total_tokens': null, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': null::variant},
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_step_id': 't-top-uuid', 'ordinal': 1, 'kind': 'tool', 'name': 'bash', 'status': 'ok', 'error_message': null, 'input': null::variant, 'output': 'out'::variant, 'observed_timestamp': 100, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': null, 'output_tokens': null, 'total_tokens': null, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': '{"parent_step_id":"%s"}'::json::variant},
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_step_id': 'obs-top-src', 'ordinal': 2, 'kind': 'observation', 'name': 'env_obs', 'status': 'ok', 'error_message': null, 'input': null::variant, 'output': 'note'::variant, 'observed_timestamp': 100, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': null, 'output_tokens': null, 'total_tokens': null, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': '{"parent_step_id":"m-top-src"}'::json::variant},
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_step_id': 'sub-agent-tool', 'ordinal': 3, 'kind': 'tool', 'name': 'delegate', 'status': 'ok', 'error_message': null, 'input': null::variant, 'output': 'delegated'::variant, 'observed_timestamp': 100, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': null, 'output_tokens': null, 'total_tokens': null, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': '{"parent_step_id":"%s"}'::json::variant},
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_step_id': 'm-sub-src', 'ordinal': 4, 'kind': 'model', 'name': 'gpt-5-mini', 'status': 'ok', 'error_message': null, 'input': null::variant, 'output': 'sub reply'::variant, 'observed_timestamp': 100, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': null, 'output_tokens': null, 'total_tokens': null, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': '{"parent_step_id":"%s"}'::json::variant},
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_step_id': 't-sub-src', 'ordinal': 5, 'kind': 'tool', 'name': 'sub_exec', 'status': 'ok', 'error_message': null, 'input': null::variant, 'output': 'ok'::variant, 'observed_timestamp': 100, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': null, 'output_tokens': null, 'total_tokens': null, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': '{"parent_step_id":"m-sub-src"}'::json::variant},
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_step_id': 't-explicit', 'ordinal': 6, 'kind': 'tool', 'name': 'explicit_turn', 'status': 'ok', 'error_message': null, 'input': null::variant, 'output': 'ok'::variant, 'observed_timestamp': 100, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': null, 'output_tokens': null, 'total_tokens': null, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': '{"parent_step_id":"%s","turn_step_id":"%s"}'::json::variant},
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_step_id': 't-cross-res', 'ordinal': 0, 'kind': 'tool', 'name': 'cross_result', 'status': 'ok', 'error_message': null, 'input': null::variant, 'output': 'ok'::variant, 'observed_timestamp': 101, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': null, 'output_tokens': null, 'total_tokens': null, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': '{"parent_step_id":"m-top-src"}'::json::variant}
			]
		);

		update schema_meta set version = 29;
	`,
		expID, recID, caseID,
		res1ID, caseID, res2ID, caseID,
		mTopID, res1ID, caseID,
		tTopUUID, res1ID, caseID, mTopID,
		obsTopSrc, res1ID, caseID,
		subToolID, res1ID, caseID, mTopID,
		mSubID, res1ID, caseID, subToolID,
		tSubID, res1ID, caseID,
		tExplicit, res1ID, caseID, subToolID, mTopID,
		otherResSt, res2ID, caseID,
	))
	require.NoError(t, err)
	require.NoError(t, rawDB.Close())

	migrated, err := store.NewStore(ctx, dbPath, zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, migrated.Close()) })

	type stepLink struct {
		parent *string
		turn   *string
	}
	got := map[string]stepLink{}
	require.NoError(t, migrated.WithDBRead(func(db *sql.DB) error {
		rows, qErr := db.Query(`select id::varchar, parent_step_id, turn_step_id from eval_step_rows`)
		require.NoError(t, qErr)
		defer rows.Close()
		for rows.Next() {
			var id string
			var parent, turn sql.NullString
			require.NoError(t, rows.Scan(&id, &parent, &turn))
			var p, tn *string
			if parent.Valid {
				v := parent.String
				p = &v
			}
			if turn.Valid {
				v := turn.String
				tn = &v
			}
			got[id] = stepLink{parent: p, turn: tn}
		}
		require.NoError(t, rows.Err())

		viewJSON, vErr := evals.GetRunViewJSON(ctx, db, expID, nil)
		require.NoError(t, vErr)
		var viewDoc struct {
			Results []struct {
				ID        string `json:"id"`
				TurnCount int64  `json:"turnCount"`
				TurnMask  string `json:"turnMask"`
			} `json:"results"`
		}
		require.NoError(t, json.Unmarshal(viewJSON, &viewDoc))
		require.Len(t, viewDoc.Results, 2)
		assert.Equal(t, int64(2), viewDoc.Results[0].TurnCount)
		assert.Equal(t, "st", viewDoc.Results[0].TurnMask)
		assert.Equal(t, int64(1), viewDoc.Results[1].TurnCount)
		assert.Equal(t, "o", viewDoc.Results[1].TurnMask)
		return nil
	}))

	// Legacy model parent by UUID -> turn_step_id = mTopID, parent_step_id = nil.
	assert.Nil(t, got[tTopUUID].parent)
	assert.Equal(t, ptr(mTopID), got[tTopUUID].turn)

	// Legacy model parent by source_step_id on observation -> turn_step_id = mTopID, parent_step_id = nil.
	assert.Nil(t, got[obsTopSrc].parent)
	assert.Equal(t, ptr(mTopID), got[obsTopSrc].turn)

	// Subagent tool pointing to top model lifts to parent_step_id = nil, turn_step_id = mTopID.
	assert.Nil(t, got[subToolID].parent)
	assert.Equal(t, ptr(mTopID), got[subToolID].turn)

	// Nested subagent model stays contained under subToolID.
	assert.Equal(t, ptr(subToolID), got[mSubID].parent)
	assert.Nil(t, got[mSubID].turn)

	// Nested subagent tool pointing to m-sub-src normalizes turn_step_id = mSubID and lifts parent_step_id = subToolID.
	assert.Equal(t, ptr(subToolID), got[tSubID].parent)
	assert.Equal(t, ptr(mSubID), got[tSubID].turn)

	// Step with explicit extras['turn_step_id'] preserves both parent_step_id and turn_step_id.
	assert.Equal(t, ptr(subToolID), got[tExplicit].parent)
	assert.Equal(t, ptr(mTopID), got[tExplicit].turn)

	// Cross-result pointer must not bind to another result's model row.
	assert.Equal(t, ptr("m-top-src"), got[otherResSt].parent)
	assert.Nil(t, got[otherResSt].turn)
}
