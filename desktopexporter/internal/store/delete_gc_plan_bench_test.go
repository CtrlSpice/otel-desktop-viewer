package store_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/nested"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.uber.org/zap"
)

const (
	fullDeadCtxSQL = `select c.id,
       (case c.owner when 'resource' then 0::utinyint else 1::utinyint end) as signal_code,
       try_cast(c.record_key as uuid) as root_id
from (
    select id, ref, owner, record_key
    from search_owners
    where signal = ''
) c
anti join (
    select resource_ref as ref from search_owners where resource_ref is not null
    union all
    select scope_ref as ref from search_owners where scope_ref is not null
) live on live.ref = c.ref`

	candidateDeadCtxSQL = `select c.id,
       (case c.owner when 'resource' then 0::utinyint else 1::utinyint end) as signal_code,
       try_cast(c.record_key as uuid) as root_id
from (
    select o.id, o.ref, o.owner, o.record_key
    from search_owners o
    join search_gc_cand_ctx cand on cand.ref = o.ref
    where o.signal = ''
) c
anti join (
    select resource_ref as ref from search_owners where resource_ref is not null
    union all
    select scope_ref as ref from search_owners where scope_ref is not null
) live on live.ref = c.ref`

	legacyDeadCtxSQL = `select c.id,
       (case c.owner when 'resource' then 0::utinyint else 1::utinyint end) as signal_code,
       try_cast(c.record_key as uuid) as root_id
from search_owners c
where c.signal='' and not exists(select 1 from search_owners r where c.ref=r.resource_ref or c.ref=r.scope_ref)`

	missingMetricSQL = `select o.id, try_cast(o.root_key as uuid) as root_id
from search_owners o
where o.signal = 'metric' and o.owner = 'metric'
  and not exists (select 1 from metric_records r where r.record_id::varchar = o.record_key)
union all
select o.id, try_cast(o.root_key as uuid) as root_id
from search_owners o
where o.signal = 'metric' and o.owner = 'datapoint'
  and not exists (select 1 from metric_points p where p.id::varchar = o.record_key)
union all
select o.id, try_cast(o.root_key as uuid) as root_id
from search_owners o
where o.signal = 'metric' and o.owner = 'exemplar'
  and not exists (select 1 from exemplars e where e.id::varchar = o.record_key)`

	missingSpanSQL = `select o.id, try_cast(split_part(o.root_key, ':', 1) as uuid) as root_id
from search_owners o
where o.signal = 'span' and o.owner = 'span'
  and not exists (select 1 from spans s where replace(s.trace_id::varchar, '-', '') || ':' || span_id_wire(s.span_id) = o.root_key)
union all
select o.id, try_cast(split_part(o.root_key, ':', 1) as uuid) as root_id
from search_owners o
where o.signal = 'span' and o.owner = 'event'
  and not exists (select 1 from events e where e.id::varchar = o.record_key)
union all
select o.id, try_cast(split_part(o.root_key, ':', 1) as uuid) as root_id
from search_owners o
where o.signal = 'span' and o.owner = 'link'
  and not exists (select 1 from links l where l.id::varchar = o.record_key)`

	deadLogsSQL = `select o.id, try_cast(o.root_key as uuid)::varchar as root_id
from search_owners o
where o.signal = 'log'
  and not exists (select 1 from logs l where l.id::varchar = o.root_key)`
)

var (
	duckDBTotalTimeRe = regexp.MustCompile(`Total Time:\s*([0-9.]+s)`)
	parityTables      = []string{
		"spans",
		"events",
		"links",
		"logs",
		"metric_records",
		"metric_points",
		"exemplars",
		"eval_records",
		"search_owners",
		"search_postings",
		"search_paths",
		"search_values",
		"search_tokens",
		"search_token_postings",
		"search_services",
		"search_service_resources",
	}
	searchTables = []string{
		"search_owners",
		"search_postings",
		"search_paths",
		"search_values",
		"search_tokens",
		"search_token_postings",
		"search_services",
		"search_service_resources",
	}
)

func makeTraceID(idx int) pcommon.TraceID {
	var id pcommon.TraceID
	id[0] = 0xaa
	id[1] = 0xbb
	id[12] = byte(idx >> 24)
	id[13] = byte(idx >> 16)
	id[14] = byte(idx >> 8)
	id[15] = byte(idx)
	return id
}

func makeSpanID(traceIdx, spanIdx int) pcommon.SpanID {
	var id pcommon.SpanID
	id[0] = 0xcc
	id[3] = byte(traceIdx >> 24)
	id[4] = byte(traceIdx >> 16)
	id[5] = byte(traceIdx >> 8)
	id[6] = byte(traceIdx)
	id[7] = byte(spanIdx + 1)
	return id
}

func traceIDToUUIDString(id pcommon.TraceID) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16])
}

func ptrStr(s string) *string     { return &s }
func ptrU64(v uint64) *uint64     { return &v }
func ptrFloat(v float64) *float64 { return &v }
func ptrBool(v bool) *bool        { return &v }

func normalizePlan(plan string) string {
	return strings.ReplaceAll(strings.ToLower(plan), "_", " ")
}

func assertNoNestedLoopJoin(t *testing.T, label, plan string) {
	t.Helper()
	norm := normalizePlan(plan)
	require.NotContains(t, norm, "blockwise nl join", "%s unexpectedly used BLOCKWISE_NL_JOIN:\n%s", label, plan)
	require.NotContains(t, norm, "nested loop", "%s unexpectedly used nested loop join:\n%s", label, plan)
}

func assertHashAntiJoinPlan(t *testing.T, label, plan string) {
	t.Helper()
	assertNoNestedLoopJoin(t, label, plan)
	norm := normalizePlan(plan)
	require.Contains(t, norm, "hash join", "%s missing hash join:\n%s", label, plan)
	require.True(t, strings.Contains(norm, "anti") || strings.Contains(norm, "right anti"),
		"%s missing anti join:\n%s", label, plan)
}

func queryDeadCtxRowsTx(t *testing.T, ctx context.Context, tx *sql.Tx, query string) []string {
	t.Helper()
	rows, err := tx.QueryContext(ctx, query)
	require.NoError(t, err)
	defer rows.Close()

	var out []string
	for rows.Next() {
		var id int64
		var sigCode uint8
		var rootID sql.NullString
		require.NoError(t, rows.Scan(&id, &sigCode, &rootID))
		out = append(out, fmt.Sprintf("%d:%d:%v:%s", id, sigCode, rootID.Valid, rootID.String))
	}
	require.NoError(t, rows.Err())
	slices.Sort(out)
	return out
}

func explainAnalyzeTx(t *testing.T, ctx context.Context, tx *sql.Tx, label, query string, args ...any) (plan string, totalTime string, wall time.Duration) {
	t.Helper()
	start := time.Now()
	rows, err := tx.QueryContext(ctx, "explain analyze "+query, args...)
	require.NoError(t, err, "explain analyze %s", label)
	defer rows.Close()

	var parts []string
	for rows.Next() {
		var key, val string
		require.NoError(t, rows.Scan(&key, &val))
		parts = append(parts, val)
	}
	require.NoError(t, rows.Err())
	wall = time.Since(start)
	plan = strings.Join(parts, "\n")
	if m := duckDBTotalTimeRe.FindStringSubmatch(plan); len(m) == 2 {
		totalTime = m[1]
	} else {
		totalTime = "n/a"
	}
	norm := normalizePlan(plan)
	hasNL := strings.Contains(norm, "blockwise nl join") || strings.Contains(norm, "nested loop")
	hasHashAnti := strings.Contains(norm, "hash join") && strings.Contains(norm, "anti")
	t.Logf("\n=== EXPLAIN ANALYZE: %s ===\nwall=%v  duckdb_total=%s  NESTED_LOOP=%v  HASH_ANTI_JOIN=%v\n%s",
		label, wall, totalTime, hasNL, hasHashAnti, plan)
	return plan, totalTime, wall
}

func explainAnalyze(t *testing.T, ctx context.Context, db *sql.DB, label, query string, args ...any) (plan string, totalTime string, wall time.Duration) {
	t.Helper()
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	return explainAnalyzeTx(t, ctx, tx, label, query, args...)
}

func countQueryRows(t *testing.T, ctx context.Context, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRowContext(ctx, "select count(*) from ("+query+") q", args...).Scan(&n))
	return n
}

func summarizeDurations(ds []time.Duration) (avg, median, minD, maxD time.Duration) {
	if len(ds) == 0 {
		return 0, 0, 0, 0
	}
	sorted := slices.Clone(ds)
	slices.Sort(sorted)
	var sum time.Duration
	for _, d := range sorted {
		sum += d
	}
	avg = sum / time.Duration(len(sorted))
	mid := len(sorted) / 2
	if len(sorted)%2 == 0 {
		median = (sorted[mid-1] + sorted[mid]) / 2
	} else {
		median = sorted[mid]
	}
	return avg, median, sorted[0], sorted[len(sorted)-1]
}

func seedRealisticMultiSignalStore(t *testing.T, ctx context.Context, st *store.Store) (sharedTraceIDs, uniqueTraceIDs, evalRunIDs []string) {
	t.Helper()
	const (
		totalTraces      = 4_000 // 4,000 traces x 5 spans = 20,000 spans
		spansPerTrace    = 5
		batchTraces      = 250 // 1,250 spans per IngestReport batch
		distinctContexts = 200
		uniqueCtxTraces  = 5
		totalLogs        = 2_000
		totalMetrics     = 100
		pointsPerMetric  = 20
	)
	baseTS := uint64(1_700_000_000_000_000_000)

	for startTrace := 0; startTrace < totalTraces; startTrace += batchTraces {
		endTrace := min(startTrace+batchTraces, totalTraces)
		td := ptrace.NewTraces()
		for ti := startTrace; ti < endTrace; ti++ {
			isUnique := ti >= totalTraces-uniqueCtxTraces
			rs := td.ResourceSpans().AppendEmpty()
			resAttrs := rs.Resource().Attributes()
			ss := rs.ScopeSpans().AppendEmpty()
			if isUnique {
				resAttrs.PutStr("service.name", fmt.Sprintf("unique-svc-%04d", ti))
				resAttrs.PutStr("k8s.pod.name", fmt.Sprintf("unique-pod-%04d", ti))
				ss.Scope().SetName(fmt.Sprintf("unique-scope-%04d", ti))
				ss.Scope().SetVersion("1.0.0")
				uniqueTraceIDs = append(uniqueTraceIDs, traceIDToUUIDString(makeTraceID(ti)))
			} else {
				ctxIdx := ti % distinctContexts
				resAttrs.PutStr("service.name", fmt.Sprintf("svc-%03d", ctxIdx%20))
				resAttrs.PutStr("k8s.pod.name", fmt.Sprintf("pod-%03d", ctxIdx))
				resAttrs.PutStr("deployment.environment", "prod")
				ss.Scope().SetName(fmt.Sprintf("otel.scope.%03d", ctxIdx))
				ss.Scope().SetVersion("2.1.0")
				if len(sharedTraceIDs) < 10 && ti >= 100 {
					sharedTraceIDs = append(sharedTraceIDs, traceIDToUUIDString(makeTraceID(ti)))
				}
			}

			traceID := makeTraceID(ti)
			for si := 0; si < spansPerTrace; si++ {
				sp := ss.Spans().AppendEmpty()
				sp.SetTraceID(traceID)
				sp.SetSpanID(makeSpanID(ti, si))
				if si > 0 {
					sp.SetParentSpanID(makeSpanID(ti, 0))
				}
				ts := baseTS + uint64(ti*10_000+si*1_000)
				sp.SetStartTimestamp(pcommon.Timestamp(ts))
				sp.SetEndTimestamp(pcommon.Timestamp(ts + 500))
				sp.SetName(fmt.Sprintf("op.%d", si))
				sp.SetKind(ptrace.SpanKindServer)
				sp.Attributes().PutStr("http.method", "GET")
				sp.Attributes().PutStr("http.route", fmt.Sprintf("/api/v1/items/%d", ti%50))
				sp.Attributes().PutInt("http.status_code", 200)
				if si == 0 {
					ev := sp.Events().AppendEmpty()
					ev.SetName("cache.miss")
					ev.SetTimestamp(pcommon.Timestamp(ts + 100))
					ev.Attributes().PutStr("cache.key", fmt.Sprintf("k-%d", ti%100))

					lk := sp.Links().AppendEmpty()
					lk.SetTraceID(makeTraceID((ti + 1) % totalTraces))
					lk.SetSpanID(makeSpanID((ti+1)%totalTraces, 0))
					lk.Attributes().PutStr("link.reason", "retry")
				}
			}
		}
		require.NoError(t, st.WithConn(func(conn driver.Conn) error {
			_, err := spans.IngestReport(ctx, conn, redactiontest.SealTraces(t, td))
			return err
		}))
	}

	const logBatch = 500
	for startLog := 0; startLog < totalLogs; startLog += logBatch {
		endLog := min(startLog+logBatch, totalLogs)
		ld := plog.NewLogs()
		for li := startLog; li < endLog; li++ {
			rl := ld.ResourceLogs().AppendEmpty()
			sl := rl.ScopeLogs().AppendEmpty()
			if li%20 == 0 {
				rl.Resource().Attributes().PutStr("service.name", fmt.Sprintf("log-unique-svc-%04d", li))
				sl.Scope().SetName(fmt.Sprintf("log-unique-scope-%04d", li))
			} else {
				ctxIdx := li % distinctContexts
				rl.Resource().Attributes().PutStr("service.name", fmt.Sprintf("svc-%03d", ctxIdx%20))
				rl.Resource().Attributes().PutStr("k8s.pod.name", fmt.Sprintf("pod-%03d", ctxIdx))
				rl.Resource().Attributes().PutStr("deployment.environment", "prod")
				sl.Scope().SetName(fmt.Sprintf("otel.scope.%03d", ctxIdx))
				sl.Scope().SetVersion("2.1.0")
			}
			lr := sl.LogRecords().AppendEmpty()
			lr.SetTimestamp(pcommon.Timestamp(baseTS + uint64(li*1_000)))
			lr.SetObservedTimestamp(pcommon.Timestamp(baseTS + uint64(li*1_000+50)))
			lr.SetSeverityText("INFO")
			lr.Body().SetStr(fmt.Sprintf("request handled ok id=%d route=/api/v1/items/%d", li, li%50))
			lr.Attributes().PutStr("env", "prod")
			lr.Attributes().PutInt("attempt", int64(li%3+1))
		}
		require.NoError(t, st.WithConn(func(conn driver.Conn) error {
			_, err := logs.IngestReport(ctx, conn, redactiontest.SealLogs(t, ld))
			return err
		}))
	}

	const metricBatch = 25
	for startM := 0; startM < totalMetrics; startM += metricBatch {
		endM := min(startM+metricBatch, totalMetrics)
		md := pmetric.NewMetrics()
		for mi := startM; mi < endM; mi++ {
			rm := md.ResourceMetrics().AppendEmpty()
			sm := rm.ScopeMetrics().AppendEmpty()
			if mi%5 == 0 {
				rm.Resource().Attributes().PutStr("service.name", fmt.Sprintf("metric-unique-svc-%03d", mi))
				sm.Scope().SetName(fmt.Sprintf("metric-unique-scope-%03d", mi))
			} else {
				ctxIdx := mi % distinctContexts
				rm.Resource().Attributes().PutStr("service.name", fmt.Sprintf("svc-%03d", ctxIdx%20))
				rm.Resource().Attributes().PutStr("k8s.pod.name", fmt.Sprintf("pod-%03d", ctxIdx))
				rm.Resource().Attributes().PutStr("deployment.environment", "prod")
				sm.Scope().SetName(fmt.Sprintf("otel.scope.%03d", ctxIdx))
				sm.Scope().SetVersion("2.1.0")
			}
			m := sm.Metrics().AppendEmpty()
			m.SetName(fmt.Sprintf("app.metric.%03d", mi))
			m.SetDescription(fmt.Sprintf("synthetic metric %d", mi))
			m.SetUnit("ms")
			dps := m.SetEmptyGauge().DataPoints()
			for pi := 0; pi < pointsPerMetric; pi++ {
				dp := dps.AppendEmpty()
				dp.SetTimestamp(pcommon.Timestamp(baseTS + uint64(mi*10_000+pi*100)))
				dp.SetDoubleValue(float64(pi) * 1.5)
				dp.Attributes().PutStr("method", "GET")
				dp.Attributes().PutStr("region", fmt.Sprintf("r-%d", pi%4))
				if pi%5 == 0 {
					ex := dp.Exemplars().AppendEmpty()
					ex.SetTimestamp(pcommon.Timestamp(baseTS + uint64(mi*10_000+pi*100)))
					ex.SetDoubleValue(float64(pi) * 1.5)
					ex.SetTraceID(makeTraceID(mi))
					ex.SetSpanID(makeSpanID(mi, 0))
					ex.FilteredAttributes().PutStr("sampled", "true")
				}
			}
		}
		require.NoError(t, st.WithConn(func(conn driver.Conn) error {
			_, err := metrics.IngestReport(ctx, conn, redactiontest.SealMetrics(t, md))
			return err
		}))
	}

	red := redactiontest.Default(t)
	for runIdx := 0; runIdx < 2; runIdx++ {
		results := make([]evals.ResultInput, 20)
		for ci := 0; ci < 20; ci++ {
			steps := make([]evals.StepInput, 4)
			for si := 0; si < 4; si++ {
				steps[si] = evals.StepInput{
					SourceStepID: ptrStr(fmt.Sprintf("step-%02d", si)),
					Ordinal:      ptrU64(uint64(si)),
					Kind:         ptrStr("tool"),
					Name:         ptrStr("exec"),
					Status:       ptrStr("ok"),
					Input:        evals.MapValue(map[string]evals.Value{"cmd": evals.StringValue("go test ./...")}),
					Output:       evals.StringValue(fmt.Sprintf("run-%d case-%02d step-%02d ok", runIdx, ci, si)),
					InputTokens:  ptrU64(50),
					OutputTokens: ptrU64(20),
					TotalTokens:  ptrU64(70),
				}
			}
			results[ci] = evals.ResultInput{
				Case: evals.CaseInput{
					SourceCaseID: ptrStr(fmt.Sprintf("bench/task-%02d", ci)),
					Ordinal:      ptrU64(uint64(ci)),
					Name:         ptrStr(fmt.Sprintf("Task %02d", ci)),
					Input:        evals.StringValue(fmt.Sprintf("Solve task %02d", ci)),
				},
				SourceResultID: ptrStr(fmt.Sprintf("res-%d-%02d", runIdx, ci)),
				Status:         ptrStr("pass"),
				Grades:         []evals.GradeInput{{Name: ptrStr("reward"), Score: ptrFloat(1.0), Passed: ptrBool(true)}},
				Steps:          steps,
			}
		}
		out, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
			Evaluation:        "bench/gc-baseline",
			Name:              fmt.Sprintf("run-%d", runIdx),
			Source:            "harbor",
			SourceEvalID:      ptrStr(fmt.Sprintf("eval-%d", runIdx)),
			ObservedTimestamp: baseTS + uint64(runIdx),
			Results:           results,
		}, red)
		require.NoError(t, err)
		evalRunIDs = append(evalRunIDs, ingest.FormatUUID(out.ExperimentID))
	}

	return sharedTraceIDs, uniqueTraceIDs, evalRunIDs
}

func seedHighContextStore(t *testing.T, ctx context.Context, st *store.Store) (sampleTraceIDs []string) {
	t.Helper()
	const (
		totalContexts = 2_000
		batchSize     = 250
	)
	baseTS := uint64(1_700_000_000_000_000_000)
	for start := 0; start < totalContexts; start += batchSize {
		end := min(start+batchSize, totalContexts)
		td := ptrace.NewTraces()
		for i := start; i < end; i++ {
			rs := td.ResourceSpans().AppendEmpty()
			rs.Resource().Attributes().PutStr("service.name", fmt.Sprintf("hi-svc-%04d", i))
			rs.Resource().Attributes().PutStr("k8s.pod.name", fmt.Sprintf("hi-pod-%04d", i))
			ss := rs.ScopeSpans().AppendEmpty()
			ss.Scope().SetName(fmt.Sprintf("hi.scope.%04d", i))
			sp := ss.Spans().AppendEmpty()
			tid := makeTraceID(100_000 + i)
			sp.SetTraceID(tid)
			sp.SetSpanID(makeSpanID(100_000+i, 0))
			sp.SetStartTimestamp(pcommon.Timestamp(baseTS + uint64(i*1_000)))
			sp.SetEndTimestamp(pcommon.Timestamp(baseTS + uint64(i*1_000+500)))
			sp.SetName("hi.op")
			sp.Attributes().PutStr("idx", fmt.Sprintf("%d", i))
			if len(sampleTraceIDs) < 5 {
				sampleTraceIDs = append(sampleTraceIDs, traceIDToUUIDString(tid))
			}
		}
		require.NoError(t, st.WithConn(func(conn driver.Conn) error {
			_, err := spans.IngestReport(ctx, conn, redactiontest.SealTraces(t, td))
			return err
		}))
	}
	return sampleTraceIDs
}

func logTableCounts(t *testing.T, ctx context.Context, db *sql.DB, label string) {
	t.Helper()
	qs := []struct {
		name string
		sql  string
	}{
		{"spans", "select count(*) from spans"},
		{"logs", "select count(*) from logs"},
		{"metric_records", "select count(*) from metric_records"},
		{"metric_points", "select count(*) from metric_points"},
		{"exemplars", "select count(*) from exemplars"},
		{"eval_records", "select count(*) from eval_records"},
		{"search_owners_total", "select count(*) from search_owners"},
		{"search_owners_ctx", "select count(*) from search_owners where signal = ''"},
		{"search_owners_non_ctx", "select count(*) from search_owners where signal <> ''"},
		{"search_postings", "select count(*) from search_postings"},
		{"search_token_postings", "select count(*) from search_token_postings"},
		{"search_tokens", "select count(*) from search_tokens"},
		{"search_paths", "select count(*) from search_paths"},
		{"search_values", "select count(*) from search_values"},
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n=== TABLE COUNTS (%s) ===\n", label)
	for _, q := range qs {
		var n int64
		require.NoError(t, db.QueryRowContext(ctx, q.sql).Scan(&n))
		fmt.Fprintf(&b, "  %-24s %d\n", q.name, n)
	}
	t.Log(b.String())
}

func TestDeleteGCExplainPlansNoNestedLoopJoin(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "gc-after.duckdb")
	st, err := store.NewStore(ctx, dbPath, zap.NewNop())
	require.NoError(t, err)
	defer st.Close()

	seedStart := time.Now()
	sharedTraceIDs, uniqueTraceIDs, evalRunIDs := seedRealisticMultiSignalStore(t, ctx, st)
	t.Logf("seeded realistic multi-signal store in %v", time.Since(seedStart))

	var (
		candidateRefs []string
		logIDs        []string
		metricIDs     []string
	)

	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		logTableCounts(t, ctx, db, "realistic 20k-span store")

		var rRef, sRef sql.NullString
		err := db.QueryRowContext(ctx, `select resource_ref, scope_ref from search_owners where signal = 'span' and resource_ref is not null and scope_ref is not null limit 1`).Scan(&rRef, &sRef)
		require.NoError(t, err)
		if rRef.Valid {
			candidateRefs = append(candidateRefs, rRef.String)
		}
		if sRef.Valid {
			candidateRefs = append(candidateRefs, sRef.String)
		}

		rows, err := db.QueryContext(ctx, `select id::varchar from logs limit 5`)
		require.NoError(t, err)
		for rows.Next() {
			var id string
			require.NoError(t, rows.Scan(&id))
			logIDs = append(logIDs, id)
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())

		mRows, err := db.QueryContext(ctx, `select id::varchar from metric_records limit 5`)
		require.NoError(t, err)
		for mRows.Next() {
			var id string
			require.NoError(t, mRows.Scan(&id))
			metricIDs = append(metricIDs, id)
		}
		require.NoError(t, mRows.Err())
		require.NoError(t, mRows.Close())

		// Verify equivalence with legacy dead-ctx query on empty dead set and on a non-zero dead set.
		require.Equal(t,
			countQueryRows(t, ctx, db, legacyDeadCtxSQL),
			countQueryRows(t, ctx, db, fullDeadCtxSQL),
			"fullDeadCtxSQL row count diverged from legacyDeadCtxSQL",
		)
		{
			eqTx, err := db.BeginTx(ctx, nil)
			require.NoError(t, err)
			_, err = eqTx.ExecContext(ctx, `delete from search_owners where signal = 'span' and try_cast(split_part(root_key, ':', 1) as uuid) = ?::uuid`, uniqueTraceIDs[0])
			require.NoError(t, err)
			legacyRows := queryDeadCtxRowsTx(t, ctx, eqTx, legacyDeadCtxSQL)
			fullRows := queryDeadCtxRowsTx(t, ctx, eqTx, fullDeadCtxSQL)
			require.NoError(t, eqTx.Rollback())
			require.Len(t, fullRows, 2, "expected 2 dead context rows after removing unique-ctx span owners")
			require.Equal(t, legacyRows, fullRows, "fullDeadCtxSQL diverged from legacyDeadCtxSQL on non-zero dead contexts")
		}

		// 1. Full CollectAttributeAndContextGarbage search_gc_dead_ctx plan.
		fullPlan, _, _ := explainAnalyze(t, ctx, db, "AFTER full search_gc_dead_ctx (20k store)", fullDeadCtxSQL)
		assertHashAntiJoinPlan(t, "full search_gc_dead_ctx (20k store)", fullPlan)

		// 1b. Rewritten CollectMissing and DeleteLogs plans must avoid nested loop joins too.
		missingMetricPlan, _, _ := explainAnalyze(t, ctx, db, "AFTER search_gc_missing_metric (20k store)", missingMetricSQL)
		assertNoNestedLoopJoin(t, "search_gc_missing_metric (20k store)", missingMetricPlan)
		missingSpanPlan, _, _ := explainAnalyze(t, ctx, db, "AFTER search_gc_missing_span (20k store)", missingSpanSQL)
		assertNoNestedLoopJoin(t, "search_gc_missing_span (20k store)", missingSpanPlan)
		deadLogsPlan, _, _ := explainAnalyze(t, ctx, db, "AFTER search_gc_dead_logs (20k store)", deadLogsSQL)
		assertNoNestedLoopJoin(t, "search_gc_dead_logs (20k store)", deadLogsPlan)

		// 2. Candidate-filtered deleteTargetOwnersWithContextGC search_gc_dead_ctx plan.
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer tx.Rollback()
		_, err = tx.ExecContext(ctx, `create or replace temp table search_gc_cand_ctx as select unnest(?::varchar[]) as ref`, candidateRefs)
		require.NoError(t, err)
		candPlan, _, _ := explainAnalyzeTx(t, ctx, tx, "AFTER candidate search_gc_dead_ctx (2 refs, 20k store)", candidateDeadCtxSQL)
		assertHashAntiJoinPlan(t, "candidate search_gc_dead_ctx (20k store)", candPlan)
		_ = tx.Rollback()

		// 3. AFTER wall-clock timings on the 20k store.
		timeSeq := func(name string, n int, fn func(i int)) {
			ds := make([]time.Duration, 0, n)
			for i := 0; i < n; i++ {
				start := time.Now()
				fn(i)
				ds = append(ds, time.Since(start))
			}
			avg, med, minD, maxD := summarizeDurations(ds)
			t.Logf("TIMING %-44s n=%d  avg=%v  median=%v  min=%v  max=%v  all=%v",
				name, n, avg, med, minD, maxD, ds)
		}

		timeSeq("CollectAttributeAndContextGarbage (direct)", 5, func(int) {
			require.NoError(t, searchindex.CollectAttributeAndContextGarbage(ctx, db))
		})
		timeSeq("spans.DeleteSpansByTraceIDs (shared ctx)", 5, func(i int) {
			require.NoError(t, spans.DeleteSpansByTraceIDs(ctx, db, []any{sharedTraceIDs[i]}))
		})
		timeSeq("spans.DeleteSpansByTraceIDs (unique ctx)", 5, func(i int) {
			require.NoError(t, spans.DeleteSpansByTraceIDs(ctx, db, []any{uniqueTraceIDs[i]}))
		})
		timeSeq("logs.DeleteLogsByRefs", 5, func(i int) {
			require.NoError(t, logs.DeleteLogsByRefs(ctx, db, []any{logIDs[i]}))
		})
		timeSeq("metrics.DeleteMetric", 5, func(i int) {
			require.NoError(t, metrics.DeleteMetric(ctx, db, metricIDs[i]))
		})

		return nil
	}))

	evalDurations := make([]time.Duration, 0, len(evalRunIDs))
	for _, runID := range evalRunIDs {
		start := time.Now()
		deleted, err := evals.DeleteRun(ctx, st, runID)
		require.NoError(t, err)
		require.True(t, deleted)
		evalDurations = append(evalDurations, time.Since(start))
	}
	eAvg, eMed, eMin, eMax := summarizeDurations(evalDurations)
	t.Logf("TIMING %-44s n=%d  avg=%v  median=%v  min=%v  max=%v  all=%v",
		"evals.DeleteRun (reference baseline)", len(evalDurations), eAvg, eMed, eMin, eMax, evalDurations)

	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		var cutoff uint64
		require.NoError(t, db.QueryRowContext(ctx, `select start_time from spans order by start_time asc offset 499 limit 1`).Scan(&cutoff))
		var beforeSpans, afterSpans int64
		require.NoError(t, db.QueryRowContext(ctx, `select count(*) from spans`).Scan(&beforeSpans))
		start := time.Now()
		err := nested.Mutate(ctx, db, `delete from spans where start_time <= ?::ubigint`, fmt.Sprint(cutoff))
		elapsed := time.Since(start)
		require.NoError(t, err)
		require.NoError(t, db.QueryRowContext(ctx, `select count(*) from spans`).Scan(&afterSpans))
		t.Logf("TIMING %-44s deleted=%d spans (%d -> %d)  elapsed=%v",
			"nested.Mutate (partial ~500 span prune)", beforeSpans-afterSpans, beforeSpans, afterSpans, elapsed)
		return nil
	}))

	t.Run("HighContextScaling2000", func(t *testing.T) {
		hiPath := filepath.Join(t.TempDir(), "gc-high-ctx-after.duckdb")
		hiStore, err := store.NewStore(ctx, hiPath, zap.NewNop())
		require.NoError(t, err)
		defer hiStore.Close()

		hiStart := time.Now()
		sampleTraces := seedHighContextStore(t, ctx, hiStore)
		t.Logf("seeded high-context store (2,000 distinct res+scope pairs) in %v", time.Since(hiStart))

		require.NoError(t, hiStore.WithDBWrite(func(db *sql.DB) error {
			logTableCounts(t, ctx, db, "high-context 2k distinct pairs")

			fullPlan, _, _ := explainAnalyze(t, ctx, db, "AFTER full search_gc_dead_ctx (4k ctx rows)", fullDeadCtxSQL)
			assertHashAntiJoinPlan(t, "full search_gc_dead_ctx (4k ctx rows)", fullPlan)

			var rRef, sRef sql.NullString
			require.NoError(t, db.QueryRowContext(ctx, `select resource_ref, scope_ref from search_owners where signal = 'span' and resource_ref is not null and scope_ref is not null limit 1`).Scan(&rRef, &sRef))
			tx, err := db.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer tx.Rollback()
			_, err = tx.ExecContext(ctx, `create or replace temp table search_gc_cand_ctx as select unnest(?::varchar[]) as ref`, []string{rRef.String, sRef.String})
			require.NoError(t, err)
			candPlan, _, _ := explainAnalyzeTx(t, ctx, tx, "AFTER candidate search_gc_dead_ctx (2 refs, 4k ctx rows)", candidateDeadCtxSQL)
			assertHashAntiJoinPlan(t, "candidate search_gc_dead_ctx (4k ctx rows)", candPlan)
			_ = tx.Rollback()

			ds := make([]time.Duration, 0, len(sampleTraces))
			for _, tid := range sampleTraces {
				start := time.Now()
				require.NoError(t, spans.DeleteSpansByTraceIDs(ctx, db, []any{tid}))
				ds = append(ds, time.Since(start))
			}
			avg, med, minD, maxD := summarizeDurations(ds)
			t.Logf("TIMING %-44s n=%d  avg=%v  median=%v  min=%v  max=%v  all=%v",
				"spans.DeleteSpansByTraceIDs (4k ctx rows)", len(ds), avg, med, minD, maxD, ds)

			start := time.Now()
			require.NoError(t, searchindex.CollectAttributeAndContextGarbage(ctx, db))
			t.Logf("TIMING %-44s elapsed=%v",
				"CollectAttributeAndContextGarbage (4k ctx)", time.Since(start))
			return nil
		}))
	})
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	in, err := os.Open(src)
	require.NoError(t, err)
	defer in.Close()
	out, err := os.Create(dst)
	require.NoError(t, err)
	_, err = io.Copy(out, in)
	require.NoError(t, err)
	require.NoError(t, out.Close())
}

func dumpTableRows(t *testing.T, ctx context.Context, db *sql.DB, table string) []string {
	t.Helper()
	colRows, err := db.QueryContext(ctx, `select column_name from information_schema.columns where table_name = ? order by ordinal_position`, table)
	require.NoError(t, err)
	var cols []string
	for colRows.Next() {
		var name string
		require.NoError(t, colRows.Scan(&name))
		cols = append(cols, fmt.Sprintf("coalesce(\"%s\"::varchar, '<NULL>')", name))
	}
	require.NoError(t, colRows.Err())
	require.NoError(t, colRows.Close())
	require.NotEmpty(t, cols, "table %s had no columns", table)

	q := fmt.Sprintf(`select concat_ws(chr(31), %s) from "%s"`, strings.Join(cols, ", "), table)
	rows, err := db.QueryContext(ctx, q)
	require.NoError(t, err)
	defer rows.Close()

	var out []string
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		out = append(out, s)
	}
	require.NoError(t, rows.Err())
	slices.Sort(out)
	return out
}

func assertDBParity(t *testing.T, ctx context.Context, stA, stB *store.Store, label string) {
	t.Helper()
	for _, table := range parityTables {
		var rowsA, rowsB []string
		require.NoError(t, stA.WithDBRead(func(db *sql.DB) error {
			rowsA = dumpTableRows(t, ctx, db, table)
			return nil
		}))
		require.NoError(t, stB.WithDBRead(func(db *sql.DB) error {
			rowsB = dumpTableRows(t, ctx, db, table)
			return nil
		}))
		require.Equal(t, rowsB, rowsA, "step=%s table=%s diverged (targeted=%d rows, reference=%d rows)", label, table, len(rowsA), len(rowsB))
	}
}

func assertAllSearchTablesEmpty(t *testing.T, ctx context.Context, st *store.Store, label string) {
	t.Helper()
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		for _, table := range searchTables {
			var n int64
			require.NoError(t, db.QueryRowContext(ctx, `select count(*) from "`+table+`"`).Scan(&n))
			require.Zero(t, n, "%s: expected %s to be empty, got %d rows", label, table, n)
		}
		return nil
	}))
}

// legacyFullSweepDelete is an independent reference oracle matching the
// pre-R-4 semantics: delete native rows, remove missing owners, sweep dead
// contexts with the original NOT EXISTS predicate, sweep orphan postings,
// services, paths, values, and token postings/tokens.
func legacyFullSweepDelete(t *testing.T, ctx context.Context, db *sql.DB, stmts ...func(tx *sql.Tx) error) {
	t.Helper()
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	for _, fn := range stmts {
		require.NoError(t, fn(tx))
	}
	for _, q := range []string{
		`delete from search_owners where signal = 'span' and (
			(owner = 'span' and root_key not in (select replace(trace_id::varchar, '-', '') || ':' || span_id_wire(span_id) from spans)) or
			(owner = 'event' and record_key not in (select id::varchar from events)) or
			(owner = 'link' and record_key not in (select id::varchar from links)))`,
		`delete from search_owners where signal = 'log' and root_key not in (select id::varchar from logs)`,
		`delete from search_owners where signal = 'metric' and (
			(owner = 'metric' and record_key not in (select record_id::varchar from metric_records)) or
			(owner = 'datapoint' and record_key not in (select id::varchar from metric_points)) or
			(owner = 'exemplar' and record_key not in (select id::varchar from exemplars)))`,
		`delete from search_owners c where c.signal = '' and not exists (select 1 from search_owners r where c.ref = r.resource_ref or c.ref = r.scope_ref)`,
		`delete from search_service_resources r where not exists (select 1 from search_owners o where o.owner = 'resource' and o.record_key = r.resource_id::varchar)`,
		`delete from search_services s where not exists (select 1 from search_service_resources r where r.service_ref = s.ref)`,
		`delete from search_postings p where not exists (select 1 from search_owners o where o.id = p.owner_id)`,
		`delete from search_paths where id not in (select distinct path_id from search_postings)`,
		`delete from search_values where id not in (select distinct value_id from search_postings)`,
		`delete from search_token_postings tp where not (
			(tp.signal = 0::utinyint and tp.root_id in (select try_cast(o.record_key as uuid) from search_owners o where o.signal = '' and o.owner = 'resource')) or
			(tp.signal = 1::utinyint and tp.root_id in (select try_cast(o.record_key as uuid) from search_owners o where o.signal = '' and o.owner = 'scope')) or
			(tp.signal = 2::utinyint and tp.root_id in (select distinct s.trace_id from spans s)) or
			(tp.signal = 3::utinyint and tp.root_id in (select l.id from logs l)) or
			(tp.signal = 4::utinyint and tp.root_id in (select distinct m.id from metric_records m)) or
			(tp.signal = 5::utinyint and tp.root_id in (select distinct e.id from eval_records e))
		)`,
		`delete from search_tokens where id not in (select distinct token_id from search_token_postings)`,
	} {
		_, err = tx.ExecContext(ctx, q)
		require.NoError(t, err, "legacy oracle stmt: %s", q)
	}
	require.NoError(t, tx.Commit())
}

type parityFixtureIDs struct {
	traceShared1 string
	traceShared2 string
	traceSvcA    string
	traceSvcB    string
	logShared    string
	logUnique    string
	metricShared string
	metricUnique string
	evalRunID    string
}

func seedParityFixture(t *testing.T, ctx context.Context, dbPath string, includeEval bool) parityFixtureIDs {
	t.Helper()
	st, err := store.NewStore(ctx, dbPath, zap.NewNop())
	require.NoError(t, err)
	defer st.Close()

	baseTS := uint64(1_700_000_000_000_000_000)
	t1 := makeTraceID(1)
	t2 := makeTraceID(2)
	t3 := makeTraceID(3)
	t4 := makeTraceID(4)

	addSharedResScope := func(resAttrs pcommon.Map, scope pcommon.InstrumentationScope) {
		resAttrs.PutStr("service.name", "shared-api")
		resAttrs.PutStr("service.namespace", "core")
		resAttrs.PutStr("host.name", "shared-host")
		scope.SetName("shared.scope")
		scope.SetVersion("1.0")
	}

	td := ptrace.NewTraces()
	// T1 & T2 share R_shared + S_shared (each has 2 spans with event + link).
	for ti, tid := range []pcommon.TraceID{t1, t2} {
		rs := td.ResourceSpans().AppendEmpty()
		ss := rs.ScopeSpans().AppendEmpty()
		addSharedResScope(rs.Resource().Attributes(), ss.Scope())
		for si := 0; si < 2; si++ {
			sp := ss.Spans().AppendEmpty()
			sp.SetTraceID(tid)
			sp.SetSpanID(makeSpanID(ti+1, si))
			if si > 0 {
				sp.SetParentSpanID(makeSpanID(ti+1, 0))
			}
			sp.SetStartTimestamp(pcommon.Timestamp(baseTS + uint64(ti*1000+si*100)))
			sp.SetEndTimestamp(pcommon.Timestamp(baseTS + uint64(ti*1000+si*100+50)))
			sp.SetName(fmt.Sprintf("shared-span-%d-%d", ti+1, si))
			sp.Attributes().PutStr("route", "/shared")
			if si == 0 {
				ev := sp.Events().AppendEmpty()
				ev.SetName("ev.shared")
				ev.SetTimestamp(pcommon.Timestamp(baseTS + uint64(ti*1000+10)))
				ev.Attributes().PutStr("ev.k", fmt.Sprintf("ev-%d", ti+1))
				lk := sp.Links().AppendEmpty()
				lk.SetTraceID(t2)
				lk.SetSpanID(makeSpanID(2, 0))
				lk.Attributes().PutStr("lk.k", fmt.Sprintf("lk-%d", ti+1))
			}
		}
	}

	// T3 has R_svc_a (service shared-svc/ns, host h1), unique scope, and sharedtok123 in BOTH span and resource!
	{
		rs := td.ResourceSpans().AppendEmpty()
		rs.Resource().Attributes().PutStr("service.name", "shared-svc")
		rs.Resource().Attributes().PutStr("service.namespace", "ns")
		rs.Resource().Attributes().PutStr("host.name", "h1")
		rs.Resource().Attributes().PutStr("note", "sharedtok123")
		ss := rs.ScopeSpans().AppendEmpty()
		ss.Scope().SetName("scope.svc.a")
		ss.Scope().SetVersion("1.1")
		for si := 0; si < 2; si++ {
			sp := ss.Spans().AppendEmpty()
			sp.SetTraceID(t3)
			sp.SetSpanID(makeSpanID(3, si))
			if si > 0 {
				sp.SetParentSpanID(makeSpanID(3, 0))
			}
			sp.SetStartTimestamp(pcommon.Timestamp(baseTS + uint64(3000+si*100)))
			sp.SetEndTimestamp(pcommon.Timestamp(baseTS + uint64(3000+si*100+50)))
			sp.SetName(fmt.Sprintf("svc-a-op sharedtok123 %d", si))
			sp.Attributes().PutStr("only.a", fmt.Sprintf("val-a-%d", si))
			if si == 0 {
				ev := sp.Events().AppendEmpty()
				ev.SetName("ev.a")
				ev.SetTimestamp(pcommon.Timestamp(baseTS + 3010))
				ev.Attributes().PutStr("ev.a.attr", "unique-ev-a")
				lk := sp.Links().AppendEmpty()
				lk.SetTraceID(t4)
				lk.SetSpanID(makeSpanID(4, 0))
				lk.Attributes().PutStr("lk.a.attr", "unique-lk-a")
			}
		}
	}

	// T4 has R_svc_b (same service.name + service.namespace as T3, different host.name h2) + unique scope.
	{
		rs := td.ResourceSpans().AppendEmpty()
		rs.Resource().Attributes().PutStr("service.name", "shared-svc")
		rs.Resource().Attributes().PutStr("service.namespace", "ns")
		rs.Resource().Attributes().PutStr("host.name", "h2")
		ss := rs.ScopeSpans().AppendEmpty()
		ss.Scope().SetName("scope.svc.b")
		ss.Scope().SetVersion("1.2")
		sp := ss.Spans().AppendEmpty()
		sp.SetTraceID(t4)
		sp.SetSpanID(makeSpanID(4, 0))
		sp.SetStartTimestamp(pcommon.Timestamp(baseTS + 4000))
		sp.SetEndTimestamp(pcommon.Timestamp(baseTS + 4050))
		sp.SetName("svc-b-op")
		sp.Attributes().PutStr("only.b", "val-b")
	}

	require.NoError(t, st.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(ctx, conn, redactiontest.SealTraces(t, td))
		return err
	}))

	// Logs: L1 shares R_shared + S_shared, L2 has unique resource + scope.
	ld := plog.NewLogs()
	{
		rl := ld.ResourceLogs().AppendEmpty()
		sl := rl.ScopeLogs().AppendEmpty()
		addSharedResScope(rl.Resource().Attributes(), sl.Scope())
		lr := sl.LogRecords().AppendEmpty()
		lr.SetTimestamp(pcommon.Timestamp(baseTS + 5000))
		lr.SetSeverityText("INFO")
		lr.Body().SetStr("log-shared-body")
		lr.Attributes().PutStr("log.kind", "shared")
	}
	{
		rl := ld.ResourceLogs().AppendEmpty()
		rl.Resource().Attributes().PutStr("service.name", "log-only-svc")
		rl.Resource().Attributes().PutStr("host.name", "log-host")
		sl := rl.ScopeLogs().AppendEmpty()
		sl.Scope().SetName("log.only.scope")
		lr := sl.LogRecords().AppendEmpty()
		lr.SetTimestamp(pcommon.Timestamp(baseTS + 6000))
		lr.SetSeverityText("WARN")
		lr.Body().SetStr("log-unique-body")
		lr.Attributes().PutStr("log.kind", "unique")
	}
	require.NoError(t, st.WithConn(func(conn driver.Conn) error {
		_, err := logs.IngestReport(ctx, conn, redactiontest.SealLogs(t, ld))
		return err
	}))

	// Metrics: M1 ingested in 2 revisions (shares R_shared + S_shared), M2 unique with datapoints + exemplars.
	for rev := 0; rev < 2; rev++ {
		md := pmetric.NewMetrics()
		rm := md.ResourceMetrics().AppendEmpty()
		sm := rm.ScopeMetrics().AppendEmpty()
		addSharedResScope(rm.Resource().Attributes(), sm.Scope())
		m := sm.Metrics().AppendEmpty()
		m.SetName("shared.metric")
		m.SetDescription(fmt.Sprintf("shared metric rev %d", rev))
		m.SetUnit("ms")
		dp := m.SetEmptyGauge().DataPoints().AppendEmpty()
		dp.SetTimestamp(pcommon.Timestamp(baseTS + uint64(7000+rev*100)))
		dp.SetDoubleValue(float64(rev + 1))
		dp.Attributes().PutStr("m.rev", fmt.Sprintf("r%d", rev))
		ex := dp.Exemplars().AppendEmpty()
		ex.SetTimestamp(pcommon.Timestamp(baseTS + uint64(7000+rev*100)))
		ex.SetDoubleValue(float64(rev + 1))
		ex.SetTraceID(t1)
		ex.SetSpanID(makeSpanID(1, 0))
		ex.FilteredAttributes().PutStr("ex.tag", fmt.Sprintf("shared-ex-%d", rev))
		require.NoError(t, st.WithConn(func(conn driver.Conn) error {
			_, err := metrics.IngestReport(ctx, conn, redactiontest.SealMetrics(t, md))
			return err
		}))
	}
	for rev := 0; rev < 2; rev++ {
		md := pmetric.NewMetrics()
		rm := md.ResourceMetrics().AppendEmpty()
		rm.Resource().Attributes().PutStr("service.name", "metric-only-svc")
		rm.Resource().Attributes().PutStr("host.name", "metric-host")
		sm := rm.ScopeMetrics().AppendEmpty()
		sm.Scope().SetName("metric.only.scope")
		m := sm.Metrics().AppendEmpty()
		m.SetName("unique.metric")
		m.SetDescription(fmt.Sprintf("unique metric rev %d", rev))
		m.SetUnit("bytes")
		dp := m.SetEmptyGauge().DataPoints().AppendEmpty()
		dp.SetTimestamp(pcommon.Timestamp(baseTS + uint64(8000+rev*100)))
		dp.SetDoubleValue(float64(rev + 10))
		dp.Attributes().PutStr("m.unique", fmt.Sprintf("u%d", rev))
		ex := dp.Exemplars().AppendEmpty()
		ex.SetTimestamp(pcommon.Timestamp(baseTS + uint64(8000+rev*100)))
		ex.SetDoubleValue(float64(rev + 10))
		ex.FilteredAttributes().PutStr("ex.uniq", fmt.Sprintf("uex-%d", rev))
		require.NoError(t, st.WithConn(func(conn driver.Conn) error {
			_, err := metrics.IngestReport(ctx, conn, redactiontest.SealMetrics(t, md))
			return err
		}))
	}

	var ids parityFixtureIDs
	ids.traceShared1 = traceIDToUUIDString(t1)
	ids.traceShared2 = traceIDToUUIDString(t2)
	ids.traceSvcA = traceIDToUUIDString(t3)
	ids.traceSvcB = traceIDToUUIDString(t4)

	if includeEval {
		out, err := evals.IngestExperiment(ctx, st, evals.ExperimentBatch{
			Evaluation:        "parity/eval",
			Name:              "run-0",
			Source:            "harbor",
			SourceEvalID:      ptrStr("eval-parity-0"),
			ObservedTimestamp: baseTS + 9000,
			Results: []evals.ResultInput{{
				Case: evals.CaseInput{
					SourceCaseID: ptrStr("case-0"),
					Ordinal:      ptrU64(0),
					Name:         ptrStr("Case 0"),
					Input:        evals.StringValue("hello"),
				},
				SourceResultID: ptrStr("res-0"),
				Status:         ptrStr("pass"),
				Grades:         []evals.GradeInput{{Name: ptrStr("score"), Score: ptrFloat(1.0), Passed: ptrBool(true)}},
				Steps: []evals.StepInput{{
					SourceStepID: ptrStr("step-0"),
					Ordinal:      ptrU64(0),
					Kind:         ptrStr("tool"),
					Name:         ptrStr("exec"),
					Status:       ptrStr("ok"),
					Input:        evals.StringValue("in"),
					Output:       evals.StringValue("out"),
				}},
			}},
		}, redactiontest.Default(t))
		require.NoError(t, err)
		ids.evalRunID = ingest.FormatUUID(out.ExperimentID)
	}

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		require.NoError(t, db.QueryRowContext(ctx, `select id::varchar from logs where body::varchar like '%log-shared-body%'`).Scan(&ids.logShared))
		require.NoError(t, db.QueryRowContext(ctx, `select id::varchar from logs where body::varchar like '%log-unique-body%'`).Scan(&ids.logUnique))
		require.NoError(t, db.QueryRowContext(ctx, `select distinct id::varchar from metric_records where name = 'shared.metric'`).Scan(&ids.metricShared))
		require.NoError(t, db.QueryRowContext(ctx, `select distinct id::varchar from metric_records where name = 'unique.metric'`).Scan(&ids.metricUnique))
		return nil
	}))
	return ids
}

func TestTargetedDeletesPostStateParity(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	seedPath := filepath.Join(tmp, "seed.duckdb")
	ids := seedParityFixture(t, ctx, seedPath, true)

	openPair := func(name string) (*store.Store, *store.Store) {
		pathA := filepath.Join(tmp, name+"-targeted.duckdb")
		pathB := filepath.Join(tmp, name+"-legacy.duckdb")
		copyFile(t, seedPath, pathA)
		copyFile(t, seedPath, pathB)
		stA, err := store.NewStore(ctx, pathA, zap.NewNop())
		require.NoError(t, err)
		stB, err := store.NewStore(ctx, pathB, zap.NewNop())
		require.NoError(t, err)
		return stA, stB
	}

	t.Run("SequentialTargetedDeletes", func(t *testing.T) {
		stA, stB := openPair("seq")
		defer stA.Close()
		defer stB.Close()
		assertDBParity(t, ctx, stA, stB, "initial")

		nonExistent := "00000000-0000-0000-0000-00000000dead"

		// Edge cases: empty slices, non-existent IDs, invalid metric UUID.
		require.NoError(t, stA.WithDBWrite(func(db *sql.DB) error {
			require.NoError(t, spans.DeleteSpansByTraceIDs(ctx, db, []any{}))
			require.NoError(t, logs.DeleteLogsByRefs(ctx, db, []any{}))
			require.NoError(t, spans.DeleteSpansByTraceIDs(ctx, db, []any{nonExistent}))
			require.NoError(t, logs.DeleteLogsByRefs(ctx, db, []any{nonExistent}))
			require.NoError(t, metrics.DeleteMetric(ctx, db, nonExistent))
			err := metrics.DeleteMetric(ctx, db, "not-a-uuid")
			require.Error(t, err)
			return nil
		}))
		assertDBParity(t, ctx, stA, stB, "after-edge-noops-and-invalid-uuid")

		// 1. Delete T1 (shared ctx must survive with T2, L1, M1).
		require.NoError(t, stA.WithDBWrite(func(db *sql.DB) error {
			return spans.DeleteSpansByTraceIDs(ctx, db, []any{ids.traceShared1})
		}))
		require.NoError(t, stB.WithDBWrite(func(db *sql.DB) error {
			legacyFullSweepDelete(t, ctx, db, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `delete from spans where trace_id in (select id from uuid_list(?))`, []string{ids.traceShared1})
				return err
			})
			return nil
		}))
		assertDBParity(t, ctx, stA, stB, "delete-trace-shared-1")

		// 2. Delete T3 via dashless trace ID (R_svc_a + service_resources removed; shared-svc stays via R_svc_b; sharedtok123 pruned).
		dashlessT3 := strings.ReplaceAll(ids.traceSvcA, "-", "")
		require.NoError(t, stA.WithDBWrite(func(db *sql.DB) error {
			return spans.DeleteSpansByTraceIDs(ctx, db, []any{dashlessT3})
		}))
		require.NoError(t, stB.WithDBWrite(func(db *sql.DB) error {
			legacyFullSweepDelete(t, ctx, db, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `delete from spans where trace_id in (select id from uuid_list(?))`, []string{ids.traceSvcA})
				return err
			})
			return nil
		}))
		assertDBParity(t, ctx, stA, stB, "delete-trace-svc-a-dashless")
		require.NoError(t, stA.WithDBRead(func(db *sql.DB) error {
			var svcCnt, tokCnt int
			require.NoError(t, db.QueryRowContext(ctx, `select count(*) from search_services where name = 'shared-svc'`).Scan(&svcCnt))
			require.Equal(t, 1, svcCnt, "shared-svc must survive while traceSvcB still references it")
			require.NoError(t, db.QueryRowContext(ctx, `select count(*) from search_tokens where token = 'sharedtok123'`).Scan(&tokCnt))
			require.Zero(t, tokCnt, "sharedtok123 must be pruned once both span and resource context vanish")
			return nil
		}))

		// 3. Delete T4 with duplicate IDs (R_svc_b + last shared-svc search_services row removed).
		require.NoError(t, stA.WithDBWrite(func(db *sql.DB) error {
			return spans.DeleteSpansByTraceIDs(ctx, db, []any{ids.traceSvcB, ids.traceSvcB})
		}))
		require.NoError(t, stB.WithDBWrite(func(db *sql.DB) error {
			legacyFullSweepDelete(t, ctx, db, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `delete from spans where trace_id in (select id from uuid_list(?))`, []string{ids.traceSvcB})
				return err
			})
			return nil
		}))
		assertDBParity(t, ctx, stA, stB, "delete-trace-svc-b-dup")
		require.NoError(t, stA.WithDBRead(func(db *sql.DB) error {
			var svcCnt int
			require.NoError(t, db.QueryRowContext(ctx, `select count(*) from search_services where name = 'shared-svc'`).Scan(&svcCnt))
			require.Zero(t, svcCnt, "shared-svc must be deleted once last resource vanishes")
			return nil
		}))

		// 4. Delete T2 (R_shared + S_shared survive via L1 and M1).
		require.NoError(t, stA.WithDBWrite(func(db *sql.DB) error {
			return spans.DeleteSpansByTraceIDs(ctx, db, []any{ids.traceShared2})
		}))
		require.NoError(t, stB.WithDBWrite(func(db *sql.DB) error {
			legacyFullSweepDelete(t, ctx, db, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `delete from spans where trace_id in (select id from uuid_list(?))`, []string{ids.traceShared2})
				return err
			})
			return nil
		}))
		assertDBParity(t, ctx, stA, stB, "delete-trace-shared-2")

		// 5. Delete L1 (R_shared + S_shared survive via M1).
		require.NoError(t, stA.WithDBWrite(func(db *sql.DB) error {
			return logs.DeleteLogsByRefs(ctx, db, []any{ids.logShared, ids.logShared})
		}))
		require.NoError(t, stB.WithDBWrite(func(db *sql.DB) error {
			legacyFullSweepDelete(t, ctx, db, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `delete from logs where id in (select id from uuid_list(?))`, []string{ids.logShared})
				return err
			})
			return nil
		}))
		assertDBParity(t, ctx, stA, stB, "delete-log-shared")

		// 6. Delete L2 (unique log context disappears).
		require.NoError(t, stA.WithDBWrite(func(db *sql.DB) error {
			return logs.DeleteLogsByRefs(ctx, db, []any{ids.logUnique})
		}))
		require.NoError(t, stB.WithDBWrite(func(db *sql.DB) error {
			legacyFullSweepDelete(t, ctx, db, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `delete from logs where id in (select id from uuid_list(?))`, []string{ids.logUnique})
				return err
			})
			return nil
		}))
		assertDBParity(t, ctx, stA, stB, "delete-log-unique")

		// 7. Delete M2 using uppercase UUID (multi-revision metric + unique context).
		require.NoError(t, stA.WithDBWrite(func(db *sql.DB) error {
			return metrics.DeleteMetric(ctx, db, strings.ToUpper(ids.metricUnique))
		}))
		require.NoError(t, stB.WithDBWrite(func(db *sql.DB) error {
			legacyFullSweepDelete(t, ctx, db, func(tx *sql.Tx) error {
				for _, q := range []string{
					`delete from exemplars where metric_id = ?::uuid`,
					`delete from metric_points where metric_id = ?::uuid`,
					`delete from metric_records where id = ?::uuid`,
				} {
					if _, err := tx.ExecContext(ctx, q, ids.metricUnique); err != nil {
						return err
					}
				}
				return nil
			})
			return nil
		}))
		assertDBParity(t, ctx, stA, stB, "delete-metric-unique-upper")

		// 8. Delete M1 (last owner of R_shared + S_shared; only eval remains).
		require.NoError(t, stA.WithDBWrite(func(db *sql.DB) error {
			return metrics.DeleteMetric(ctx, db, ids.metricShared)
		}))
		require.NoError(t, stB.WithDBWrite(func(db *sql.DB) error {
			legacyFullSweepDelete(t, ctx, db, func(tx *sql.Tx) error {
				for _, q := range []string{
					`delete from exemplars where metric_id = ?::uuid`,
					`delete from metric_points where metric_id = ?::uuid`,
					`delete from metric_records where id = ?::uuid`,
				} {
					if _, err := tx.ExecContext(ctx, q, ids.metricShared); err != nil {
						return err
					}
				}
				return nil
			})
			return nil
		}))
		assertDBParity(t, ctx, stA, stB, "delete-metric-shared-eval-remains")

		// Verify eval survived intact.
		require.NoError(t, stA.WithDBRead(func(db *sql.DB) error {
			var n int
			require.NoError(t, db.QueryRowContext(ctx, `select count(*) from eval_records`).Scan(&n))
			require.Positive(t, n)
			return nil
		}))
	})

	t.Run("ClearAllSignalsEmptiesSearchTables", func(t *testing.T) {
		noEvalSeed := filepath.Join(tmp, "seed-no-eval.duckdb")
		seedParityFixture(t, ctx, noEvalSeed, false)

		pathA := filepath.Join(tmp, "clear-targeted.duckdb")
		pathB := filepath.Join(tmp, "clear-legacy.duckdb")
		copyFile(t, noEvalSeed, pathA)
		copyFile(t, noEvalSeed, pathB)
		stA, err := store.NewStore(ctx, pathA, zap.NewNop())
		require.NoError(t, err)
		defer stA.Close()
		stB, err := store.NewStore(ctx, pathB, zap.NewNop())
		require.NoError(t, err)
		defer stB.Close()

		require.NoError(t, stA.WithDBWrite(func(db *sql.DB) error {
			require.NoError(t, spans.Clear(ctx, db))
			return nil
		}))
		require.NoError(t, stB.WithDBWrite(func(db *sql.DB) error {
			legacyFullSweepDelete(t, ctx, db, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `delete from spans`)
				return err
			})
			return nil
		}))
		assertDBParity(t, ctx, stA, stB, "clear-spans")

		require.NoError(t, stA.WithDBWrite(func(db *sql.DB) error {
			require.NoError(t, logs.Clear(ctx, db))
			return nil
		}))
		require.NoError(t, stB.WithDBWrite(func(db *sql.DB) error {
			legacyFullSweepDelete(t, ctx, db, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `delete from logs`)
				return err
			})
			return nil
		}))
		assertDBParity(t, ctx, stA, stB, "clear-logs")

		require.NoError(t, stA.WithDBWrite(func(db *sql.DB) error {
			require.NoError(t, metrics.Clear(ctx, db))
			return nil
		}))
		require.NoError(t, stB.WithDBWrite(func(db *sql.DB) error {
			legacyFullSweepDelete(t, ctx, db, func(tx *sql.Tx) error {
				for _, q := range []string{`delete from exemplars`, `delete from metric_points`, `delete from metric_records`} {
					if _, err := tx.ExecContext(ctx, q); err != nil {
						return err
					}
				}
				return nil
			})
			return nil
		}))
		assertDBParity(t, ctx, stA, stB, "clear-metrics")
		assertAllSearchTablesEmpty(t, ctx, stA, "after clearing all signals")
	})

	t.Run("RetentionPruneParity", func(t *testing.T) {
		stA, stB := openPair("retention")
		defer stA.Close()
		defer stB.Close()

		// Partial span prune via nested.Mutate (CollectMissing rewrite).
		require.NoError(t, stA.WithDBWrite(func(db *sql.DB) error {
			return nested.Mutate(ctx, db, `delete from spans where trace_id = ?::uuid`, ids.traceSvcA)
		}))
		require.NoError(t, stB.WithDBWrite(func(db *sql.DB) error {
			legacyFullSweepDelete(t, ctx, db, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `delete from spans where trace_id = ?::uuid`, ids.traceSvcA)
				return err
			})
			return nil
		}))
		assertDBParity(t, ctx, stA, stB, "retention-span-prune")

		// Partial log prune via ingest.DeleteLogs (search_gc_dead_logs rewrite).
		require.NoError(t, stA.WithDBWrite(func(db *sql.DB) error {
			return ingest.DeleteLogs(ctx, db, `delete from logs where id = ?::uuid`, ids.logUnique)
		}))
		require.NoError(t, stB.WithDBWrite(func(db *sql.DB) error {
			legacyFullSweepDelete(t, ctx, db, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `delete from logs where id = ?::uuid`, ids.logUnique)
				return err
			})
			return nil
		}))
		assertDBParity(t, ctx, stA, stB, "retention-log-prune")

		// Partial metric prune via nested.Mutate (CollectMissing metric rewrite).
		require.NoError(t, stA.WithDBWrite(func(db *sql.DB) error {
			return nested.Mutate(ctx, db, `delete from metric_records where id = ?::uuid`, ids.metricUnique)
		}))
		require.NoError(t, stB.WithDBWrite(func(db *sql.DB) error {
			legacyFullSweepDelete(t, ctx, db, func(tx *sql.Tx) error {
				for _, q := range []string{
					`delete from exemplars where metric_id = ?::uuid`,
					`delete from metric_points where metric_id = ?::uuid`,
					`delete from metric_records where id = ?::uuid`,
				} {
					if _, err := tx.ExecContext(ctx, q, ids.metricUnique); err != nil {
						return err
					}
				}
				return nil
			})
			return nil
		}))
		assertDBParity(t, ctx, stA, stB, "retention-metric-prune")
	})

	t.Run("RollbackAtomicity", func(t *testing.T) {
		rbPath := filepath.Join(tmp, "rollback.duckdb")
		copyFile(t, seedPath, rbPath)
		stC, err := store.NewStore(ctx, rbPath, zap.NewNop())
		require.NoError(t, err)
		defer stC.Close()

		var beforeCounts map[string]int64
		snapCounts := func() map[string]int64 {
			m := make(map[string]int64)
			require.NoError(t, stC.WithDBRead(func(db *sql.DB) error {
				for _, tbl := range []string{"spans", "logs", "metric_records", "metric_points", "exemplars", "search_owners"} {
					var n int64
					require.NoError(t, db.QueryRowContext(ctx, `select count(*) from "`+tbl+`"`).Scan(&n))
					m[tbl] = n
				}
				return nil
			}))
			return m
		}
		beforeCounts = snapCounts()

		require.NoError(t, stC.WithDBWrite(func(db *sql.DB) error {
			_, err := db.ExecContext(ctx, `alter table search_postings rename to search_postings_tmp`)
			require.NoError(t, err)
			require.Error(t, spans.DeleteSpansByTraceIDs(ctx, db, []any{ids.traceSvcA}))
			require.Error(t, logs.DeleteLogsByRefs(ctx, db, []any{ids.logUnique}))
			require.Error(t, metrics.DeleteMetric(ctx, db, ids.metricUnique))
			_, err = db.ExecContext(ctx, `alter table search_postings_tmp rename to search_postings`)
			require.NoError(t, err)
			return nil
		}))
		require.Equal(t, beforeCounts, snapCounts(), "failed targeted deletes must roll back all native and search rows")

		// Confirm deletes succeed cleanly once table is restored.
		require.NoError(t, stC.WithDBWrite(func(db *sql.DB) error {
			require.NoError(t, spans.DeleteSpansByTraceIDs(ctx, db, []any{ids.traceSvcA}))
			require.NoError(t, logs.DeleteLogsByRefs(ctx, db, []any{ids.logUnique}))
			require.NoError(t, metrics.DeleteMetric(ctx, db, ids.metricUnique))
			return nil
		}))
	})
}

func seedBenchmarkTargets(b *testing.B, ctx context.Context, st *store.Store, traceCount, logCount, metricCount int) (sharedTraces, uniqueTraces, logIDs, metricIDs []string) {
	b.Helper()
	const distinctContexts = 200
	baseTS := uint64(1_700_000_000_000_000_000)

	// Shared traces (sharing 200 contexts) + unique traces (1 unique context each).
	const batch = 250
	for start := 0; start < traceCount; start += batch {
		end := min(start+batch, traceCount)
		td := ptrace.NewTraces()
		for ti := start; ti < end; ti++ {
			rs := td.ResourceSpans().AppendEmpty()
			ss := rs.ScopeSpans().AppendEmpty()
			ctxIdx := ti % distinctContexts
			rs.Resource().Attributes().PutStr("service.name", fmt.Sprintf("svc-%03d", ctxIdx%20))
			rs.Resource().Attributes().PutStr("k8s.pod.name", fmt.Sprintf("pod-%03d", ctxIdx))
			ss.Scope().SetName(fmt.Sprintf("otel.scope.%03d", ctxIdx))
			tid := makeTraceID(ti)
			sharedTraces = append(sharedTraces, traceIDToUUIDString(tid))
			for si := 0; si < 5; si++ {
				sp := ss.Spans().AppendEmpty()
				sp.SetTraceID(tid)
				sp.SetSpanID(makeSpanID(ti, si))
				sp.SetStartTimestamp(pcommon.Timestamp(baseTS + uint64(ti*1000+si*100)))
				sp.SetEndTimestamp(pcommon.Timestamp(baseTS + uint64(ti*1000+si*100+50)))
				sp.SetName(fmt.Sprintf("op.%d", si))
				sp.Attributes().PutStr("http.method", "GET")
			}
		}
		require.NoError(b, st.WithConn(func(conn driver.Conn) error {
			_, err := spans.IngestReport(ctx, conn, redactiontest.SealTraces(b, td))
			return err
		}))
	}

	const uniqueStart = 50_000
	const uniqueCount = 50
	{
		td := ptrace.NewTraces()
		for ui := 0; ui < uniqueCount; ui++ {
			rs := td.ResourceSpans().AppendEmpty()
			rs.Resource().Attributes().PutStr("service.name", fmt.Sprintf("uniq-svc-%03d", ui))
			rs.Resource().Attributes().PutStr("k8s.pod.name", fmt.Sprintf("uniq-pod-%03d", ui))
			ss := rs.ScopeSpans().AppendEmpty()
			ss.Scope().SetName(fmt.Sprintf("uniq.scope.%03d", ui))
			tid := makeTraceID(uniqueStart + ui)
			uniqueTraces = append(uniqueTraces, traceIDToUUIDString(tid))
			for si := 0; si < 5; si++ {
				sp := ss.Spans().AppendEmpty()
				sp.SetTraceID(tid)
				sp.SetSpanID(makeSpanID(uniqueStart+ui, si))
				sp.SetStartTimestamp(pcommon.Timestamp(baseTS + uint64((uniqueStart+ui)*1000+si*100)))
				sp.SetEndTimestamp(pcommon.Timestamp(baseTS + uint64((uniqueStart+ui)*1000+si*100+50)))
				sp.SetName(fmt.Sprintf("uniq.op.%d", si))
			}
		}
		require.NoError(b, st.WithConn(func(conn driver.Conn) error {
			_, err := spans.IngestReport(ctx, conn, redactiontest.SealTraces(b, td))
			return err
		}))
	}

	ld := plog.NewLogs()
	for li := 0; li < logCount; li++ {
		rl := ld.ResourceLogs().AppendEmpty()
		sl := rl.ScopeLogs().AppendEmpty()
		ctxIdx := li % distinctContexts
		rl.Resource().Attributes().PutStr("service.name", fmt.Sprintf("svc-%03d", ctxIdx%20))
		rl.Resource().Attributes().PutStr("k8s.pod.name", fmt.Sprintf("pod-%03d", ctxIdx))
		sl.Scope().SetName(fmt.Sprintf("otel.scope.%03d", ctxIdx))
		lr := sl.LogRecords().AppendEmpty()
		lr.SetTimestamp(pcommon.Timestamp(baseTS + uint64(li*1000)))
		lr.Body().SetStr(fmt.Sprintf("bench log %d", li))
	}
	require.NoError(b, st.WithConn(func(conn driver.Conn) error {
		_, err := logs.IngestReport(ctx, conn, redactiontest.SealLogs(b, ld))
		return err
	}))

	md := pmetric.NewMetrics()
	for mi := 0; mi < metricCount; mi++ {
		rm := md.ResourceMetrics().AppendEmpty()
		sm := rm.ScopeMetrics().AppendEmpty()
		ctxIdx := mi % distinctContexts
		rm.Resource().Attributes().PutStr("service.name", fmt.Sprintf("svc-%03d", ctxIdx%20))
		rm.Resource().Attributes().PutStr("k8s.pod.name", fmt.Sprintf("pod-%03d", ctxIdx))
		sm.Scope().SetName(fmt.Sprintf("otel.scope.%03d", ctxIdx))
		m := sm.Metrics().AppendEmpty()
		m.SetName(fmt.Sprintf("bench.metric.%03d", mi))
		dp := m.SetEmptyGauge().DataPoints().AppendEmpty()
		dp.SetTimestamp(pcommon.Timestamp(baseTS + uint64(mi*1000)))
		dp.SetDoubleValue(float64(mi))
	}
	require.NoError(b, st.WithConn(func(conn driver.Conn) error {
		_, err := metrics.IngestReport(ctx, conn, redactiontest.SealMetrics(b, md))
		return err
	}))

	require.NoError(b, st.WithDBRead(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `select id::varchar from logs`)
		require.NoError(b, err)
		for rows.Next() {
			var id string
			require.NoError(b, rows.Scan(&id))
			logIDs = append(logIDs, id)
		}
		require.NoError(b, rows.Err())
		require.NoError(b, rows.Close())

		mRows, err := db.QueryContext(ctx, `select id::varchar from metric_records`)
		require.NoError(b, err)
		for mRows.Next() {
			var id string
			require.NoError(b, mRows.Scan(&id))
			metricIDs = append(metricIDs, id)
		}
		require.NoError(b, mRows.Err())
		require.NoError(b, mRows.Close())
		return nil
	}))
	return sharedTraces, uniqueTraces, logIDs, metricIDs
}

func BenchmarkTargetedDeletes(b *testing.B) {
	ctx := context.Background()
	dbPath := filepath.Join(b.TempDir(), "bench.duckdb")
	st, err := store.NewStore(ctx, dbPath, zap.NewNop())
	require.NoError(b, err)
	defer st.Close()

	sharedTraces, uniqueTraces, logIDs, metricIDs := seedBenchmarkTargets(b, ctx, st, 2_000, 500, 100)

	baseTS := uint64(1_700_000_000_000_000_000)
	const distinctContexts = 200

	sharedQueue := sharedTraces
	uniqueQueue := uniqueTraces
	logQueue := logIDs
	metricQueue := metricIDs
	nextSharedSeq := 0
	nextUniqueSeq := 0
	nextLogSeq := 0
	nextMetricSeq := 0

	reseedSharedTraceBatch := func() []string {
		const count = 250
		out := make([]string, 0, count)
		td := ptrace.NewTraces()
		for j := 0; j < count; j++ {
			seq := nextSharedSeq
			nextSharedSeq++
			ctxIdx := seq % distinctContexts
			rs := td.ResourceSpans().AppendEmpty()
			rs.Resource().Attributes().PutStr("service.name", fmt.Sprintf("svc-%03d", ctxIdx%20))
			rs.Resource().Attributes().PutStr("k8s.pod.name", fmt.Sprintf("pod-%03d", ctxIdx))
			ss := rs.ScopeSpans().AppendEmpty()
			ss.Scope().SetName(fmt.Sprintf("otel.scope.%03d", ctxIdx))
			tid := makeTraceID(300_000 + seq)
			out = append(out, traceIDToUUIDString(tid))
			for si := 0; si < 5; si++ {
				sp := ss.Spans().AppendEmpty()
				sp.SetTraceID(tid)
				sp.SetSpanID(makeSpanID(300_000+seq, si))
				sp.SetStartTimestamp(pcommon.Timestamp(baseTS + uint64(seq*100+si)))
				sp.SetEndTimestamp(pcommon.Timestamp(baseTS + uint64(seq*100+si+10)))
				sp.SetName(fmt.Sprintf("op.%d", si))
				sp.Attributes().PutStr("http.method", "GET")
			}
		}
		require.NoError(b, st.WithConn(func(conn driver.Conn) error {
			_, err := spans.IngestReport(ctx, conn, redactiontest.SealTraces(b, td))
			return err
		}))
		return out
	}

	reseedUniqueTraceBatch := func() []string {
		const count = 50
		out := make([]string, 0, count)
		td := ptrace.NewTraces()
		for j := 0; j < count; j++ {
			seq := nextUniqueSeq
			nextUniqueSeq++
			rs := td.ResourceSpans().AppendEmpty()
			rs.Resource().Attributes().PutStr("service.name", fmt.Sprintf("bench-uniq-svc-%d", seq))
			rs.Resource().Attributes().PutStr("k8s.pod.name", fmt.Sprintf("bench-uniq-pod-%d", seq))
			ss := rs.ScopeSpans().AppendEmpty()
			ss.Scope().SetName(fmt.Sprintf("bench.uniq.scope.%d", seq))
			tid := makeTraceID(200_000 + seq)
			out = append(out, traceIDToUUIDString(tid))
			for si := 0; si < 5; si++ {
				sp := ss.Spans().AppendEmpty()
				sp.SetTraceID(tid)
				sp.SetSpanID(makeSpanID(200_000+seq, si))
				sp.SetStartTimestamp(pcommon.Timestamp(baseTS + uint64(seq*100+si)))
				sp.SetEndTimestamp(pcommon.Timestamp(baseTS + uint64(seq*100+si+10)))
				sp.SetName(fmt.Sprintf("op.%d", si))
			}
		}
		require.NoError(b, st.WithConn(func(conn driver.Conn) error {
			_, err := spans.IngestReport(ctx, conn, redactiontest.SealTraces(b, td))
			return err
		}))
		return out
	}

	reseedLogBatch := func() []string {
		const count = 250
		startSeq := nextLogSeq
		startTS := baseTS + 1_000_000_000 + uint64(startSeq)*1_000
		endTS := startTS + uint64(count)*1_000
		ld := plog.NewLogs()
		for j := 0; j < count; j++ {
			seq := nextLogSeq
			nextLogSeq++
			ctxIdx := seq % distinctContexts
			rl := ld.ResourceLogs().AppendEmpty()
			rl.Resource().Attributes().PutStr("service.name", fmt.Sprintf("svc-%03d", ctxIdx%20))
			rl.Resource().Attributes().PutStr("k8s.pod.name", fmt.Sprintf("pod-%03d", ctxIdx))
			sl := rl.ScopeLogs().AppendEmpty()
			sl.Scope().SetName(fmt.Sprintf("otel.scope.%03d", ctxIdx))
			lr := sl.LogRecords().AppendEmpty()
			lr.SetTimestamp(pcommon.Timestamp(startTS + uint64(j)*1_000))
			lr.Body().SetStr(fmt.Sprintf("reseed log %d", seq))
		}
		require.NoError(b, st.WithConn(func(conn driver.Conn) error {
			_, err := logs.IngestReport(ctx, conn, redactiontest.SealLogs(b, ld))
			return err
		}))
		var out []string
		require.NoError(b, st.WithDBRead(func(db *sql.DB) error {
			rows, err := db.QueryContext(ctx, `select id::varchar from logs where timestamp >= ?::ubigint and timestamp < ?::ubigint`, fmt.Sprint(startTS), fmt.Sprint(endTS))
			require.NoError(b, err)
			defer rows.Close()
			for rows.Next() {
				var id string
				require.NoError(b, rows.Scan(&id))
				out = append(out, id)
			}
			require.NoError(b, rows.Err())
			return nil
		}))
		require.Len(b, out, count)
		return out
	}

	reseedMetricBatch := func() []string {
		const count = 100
		batchID := nextMetricSeq / count
		prefix := fmt.Sprintf("bench.reseed.%d.", batchID)
		md := pmetric.NewMetrics()
		for j := 0; j < count; j++ {
			seq := nextMetricSeq
			nextMetricSeq++
			ctxIdx := seq % distinctContexts
			rm := md.ResourceMetrics().AppendEmpty()
			rm.Resource().Attributes().PutStr("service.name", fmt.Sprintf("svc-%03d", ctxIdx%20))
			rm.Resource().Attributes().PutStr("k8s.pod.name", fmt.Sprintf("pod-%03d", ctxIdx))
			sm := rm.ScopeMetrics().AppendEmpty()
			sm.Scope().SetName(fmt.Sprintf("otel.scope.%03d", ctxIdx))
			m := sm.Metrics().AppendEmpty()
			m.SetName(fmt.Sprintf("%s%03d", prefix, j))
			dp := m.SetEmptyGauge().DataPoints().AppendEmpty()
			dp.SetTimestamp(pcommon.Timestamp(baseTS + 1_000_000_000 + uint64(seq)*1_000))
			dp.SetDoubleValue(float64(seq))
		}
		require.NoError(b, st.WithConn(func(conn driver.Conn) error {
			_, err := metrics.IngestReport(ctx, conn, redactiontest.SealMetrics(b, md))
			return err
		}))
		var out []string
		require.NoError(b, st.WithDBRead(func(db *sql.DB) error {
			rows, err := db.QueryContext(ctx, `select id::varchar from metric_records where name like ?`, prefix+"%")
			require.NoError(b, err)
			defer rows.Close()
			for rows.Next() {
				var id string
				require.NoError(b, rows.Scan(&id))
				out = append(out, id)
			}
			require.NoError(b, rows.Err())
			return nil
		}))
		require.Len(b, out, count)
		return out
	}

	b.Run("DeleteSingleTrace_SharedCtx", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if len(sharedQueue) == 0 {
				b.StopTimer()
				sharedQueue = reseedSharedTraceBatch()
				b.StartTimer()
			}
			tid := sharedQueue[0]
			sharedQueue = sharedQueue[1:]
			require.NoError(b, st.WithDBWrite(func(db *sql.DB) error {
				return spans.DeleteSpansByTraceIDs(ctx, db, []any{tid})
			}))
		}
	})

	b.Run("DeleteSingleTrace_UniqueCtx", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if len(uniqueQueue) == 0 {
				b.StopTimer()
				uniqueQueue = reseedUniqueTraceBatch()
				b.StartTimer()
			}
			tid := uniqueQueue[0]
			uniqueQueue = uniqueQueue[1:]
			require.NoError(b, st.WithDBWrite(func(db *sql.DB) error {
				return spans.DeleteSpansByTraceIDs(ctx, db, []any{tid})
			}))
		}
	})

	b.Run("DeleteSingleLog", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if len(logQueue) == 0 {
				b.StopTimer()
				logQueue = reseedLogBatch()
				b.StartTimer()
			}
			lid := logQueue[0]
			logQueue = logQueue[1:]
			require.NoError(b, st.WithDBWrite(func(db *sql.DB) error {
				return logs.DeleteLogsByRefs(ctx, db, []any{lid})
			}))
		}
	})

	b.Run("DeleteSingleMetric", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if len(metricQueue) == 0 {
				b.StopTimer()
				metricQueue = reseedMetricBatch()
				b.StartTimer()
			}
			mid := metricQueue[0]
			metricQueue = metricQueue[1:]
			require.NoError(b, st.WithDBWrite(func(db *sql.DB) error {
				return metrics.DeleteMetric(ctx, db, mid)
			}))
		}
	})

	b.Run("CollectAttributeAndContextGarbage", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			require.NoError(b, st.WithDBWrite(func(db *sql.DB) error {
				return searchindex.CollectAttributeAndContextGarbage(ctx, db)
			}))
		}
	})
}
