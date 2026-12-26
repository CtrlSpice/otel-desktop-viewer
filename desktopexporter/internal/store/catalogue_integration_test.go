package store_test

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/attributes"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/nested"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/util"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

func ftsText(value string) search.QueryNode {
	return search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: value}}
}
func ftsAnd(values ...string) *search.QueryNode {
	children := make([]search.QueryNode, len(values))
	for i, v := range values {
		children[i] = ftsText(v)
	}
	return &search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: children}}
}
func ftsTraces() ptrace.Traces {
	traces := ptrace.NewTraces()
	ss := traces.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty()
	for i := byte(1); i <= 2; i++ {
		s := ss.Spans().AppendEmpty()
		s.SetTraceID(pcommon.TraceID{15: i})
		s.SetSpanID(pcommon.SpanID{7: 1})
		s.SetName("rootword")
		s.SetStartTimestamp(pcommon.Timestamp(i * 10))
		s.SetEndTimestamp(pcommon.Timestamp(i*10 + 5))
		if i == 2 {
			s.SetSpanID(pcommon.SpanID{0: 255, 1: 255, 2: 255, 3: 255, 4: 255, 5: 255, 6: 255, 7: 255})
		}
		if i == 1 {
			for _, word := range []string{"alpha", "beta"} {
				e := s.Events().AppendEmpty()
				e.SetName(word)
				e.Attributes().PutStr("exception.type", "example.Exception")
			}
		}
	}
	return traces
}
func ftsMetric(description string, words ...string) pmetric.Metrics {
	m := pmetric.NewMetrics()
	metric := m.ResourceMetrics().AppendEmpty().ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
	metric.SetName("latency")
	metric.SetDescription(description)
	metric.Metadata().PutStr("search.tag", "metaword")
	g := metric.SetEmptyGauge()
	for _, word := range words {
		d := g.DataPoints().AppendEmpty()
		d.SetIntValue(1)
		d.Attributes().PutStr("label", word)
		if word == "alpha" {
			for _, x := range []string{"eone", "etwo"} {
				e := d.Exemplars().AppendEmpty()
				e.SetIntValue(1)
				e.FilteredAttributes().PutStr("exlabel", x)
			}
		}
	}
	return m
}
func ftsSummaryCount(t *testing.T, s *store.Store, signal string, node *search.QueryNode) int {
	t.Helper()
	var result []json.RawMessage
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		var raw json.RawMessage
		var err error
		switch signal {
		case "span":
			raw, err = spans.SearchTraceSummaries(t.Context(), db, store.TimeRange{}, node)
		case "log":
			raw, err = logs.Search(t.Context(), db, store.TimeRange{}, node)
		case "metric":
			raw, err = metrics.SearchSummaries(t.Context(), db, store.TimeRange{}, node)
		}
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, &result)
	}))
	return len(result)
}
func assertFTSIntegrity(t *testing.T, s *store.Store) {
	t.Helper()
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		var orphans int
		require.NoError(t, db.QueryRow(`select count(*) from search_owners d where
		(d.signal='span' and not exists(select 1 from spans s where d.root_key=replace(s.trace_id::varchar,'-','')||':'||span_id_wire(s.span_id)))
		or (d.signal='span' and d.owner='event' and d.record_key not in(select id::varchar from events))
		or (d.signal='span' and d.owner='link' and d.record_key not in(select id::varchar from links))
		or (d.signal='log' and d.root_key not in(select id::varchar from logs))
		or (d.signal='metric' and d.root_key not in(select id::varchar from metrics))
		or (d.signal='metric' and d.owner='datapoint' and d.record_key not in(select id::varchar from metric_datapoints))
		or (d.signal='metric' and d.owner='exemplar' and d.record_key not in(select id::varchar from exemplars))
		or (d.signal='experiment' and d.root_key not in(select id::varchar from eval_experiments))
		or (d.signal='experiment' and d.owner='experiment' and d.record_key not in(select id::varchar from eval_experiments))
		or (d.signal='experiment' and d.owner='case' and d.record_key not in(select experiment_id::varchar||':'||id::varchar from eval_cases))
		or (d.signal='experiment' and d.owner='result' and d.record_key not in(select id::varchar from eval_results))
		or (d.signal='experiment' and d.owner='grade' and d.record_key not in(select id::varchar from eval_grades))
		or (d.signal='experiment' and d.owner='step' and d.record_key not in(select id::varchar from eval_steps))`).Scan(&orphans))
		require.Zero(t, orphans)
		require.NoError(t, db.QueryRow(`select count(*) from search_postings l where not exists(select 1 from search_owners o where o.id=l.owner_id) or not exists(select 1 from search_paths p where p.id=l.path_id) or not exists(select 1 from search_values v where v.id=l.value_id)`).Scan(&orphans))
		require.Zero(t, orphans)
		require.NoError(t, db.QueryRow(`select count(*) from search_token_postings l where
		not exists(select 1 from search_tokens t where t.id=l.token_id)
		or not (
			(l.signal = 0::utinyint and l.root_id in (select try_cast(o.record_key as uuid) from search_owners o where o.signal='' and o.owner='resource'))
			or (l.signal = 1::utinyint and l.root_id in (select try_cast(o.record_key as uuid) from search_owners o where o.signal='' and o.owner='scope'))
			or (l.signal = 2::utinyint and l.root_id in (select distinct trace_id from spans))
			or (l.signal = 3::utinyint and l.root_id in (select id from logs))
			or (l.signal = 4::utinyint and l.root_id in (select distinct id from metric_records))
			or (l.signal = 5::utinyint and l.root_id in (select distinct id from eval_records))
		)`).Scan(&orphans))
		require.Zero(t, orphans)
		require.NoError(t, db.QueryRow(`select count(*) from search_tokens t where not exists(select 1 from search_token_postings l where l.token_id=t.id)`).Scan(&orphans))
		require.Zero(t, orphans)
		require.NoError(t, db.QueryRow(`select count(*) from search_paths where not is_attribute`).Scan(&orphans))
		require.Zero(t, orphans)
		return nil
	}))
}

func TestCatalogueProductionBoundariesRollbackRetryAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalogue.duckdb")
	s, err := store.NewStore(t.Context(), path, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	traces := ftsTraces()
	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := spans.IngestReport(t.Context(), c, redactiontest.SealTraces(t, traces))
		return ingestErr
	}))
	require.Equal(t, 1, ftsSummaryCount(t, s, "span", ftsAnd("ffffffffffffffff")), "full unsigned span IDs remain searchable")
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		raw, err := spans.SearchTraceSummaries(t.Context(), db, store.TimeRange{}, ftsAnd("rootword"))
		if err != nil {
			return err
		}
		var ordered []struct {
			TraceID string `json:"traceId"`
		}
		if err := json.Unmarshal(raw, &ordered); err != nil {
			return err
		}
		require.Len(t, ordered, 2)
		require.Equal(t, "00000000000000000000000000000002", ordered[0].TraceID)
		require.Equal(t, "00000000000000000000000000000001", ordered[1].TraceID)
		return nil
	}))
	require.Equal(t, 1, ftsSummaryCount(t, s, "span", ftsAnd("alpha")))
	notAlpha := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: "alpha"}}
	require.Equal(t, 1, ftsSummaryCount(t, s, "span", notAlpha), "NOT CONTAINS excludes a span when any child event matches")
	require.Zero(t, ftsSummaryCount(t, s, "span", ftsAnd("alpha", "beta")), "two different events cannot satisfy free-text AND")
	require.Equal(t, 1, ftsSummaryCount(t, s, "span", ftsAnd("rootword", "alpha")))
	require.Equal(t, 1, ftsSummaryCount(t, s, "span", ftsAnd("alph")), "3+ byte untargeted text matches token trigrams")
	require.Zero(t, ftsSummaryCount(t, s, "span", ftsAnd("al")), "1-2 byte untargeted text requires exact token match")
	selected := &search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Owner: "event", Path: []any{"name"}}, FieldOperator: "CONTAINS", Value: "alph"}}
	require.Equal(t, 1, ftsSummaryCount(t, s, "span", selected), "selected native CONTAINS keeps substring semantics")
	mixed := ftsAnd("alpha")
	mixed.Group.Children = append(mixed.Group.Children, search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Owner: "event", Path: []any{"name"}}, FieldOperator: "=", Value: "beta"}})
	require.Zero(t, ftsSummaryCount(t, s, "span", mixed), "native child predicates cannot pool a text hit from another sibling")
	// A derived-index failure must roll back native rows and be retriable, not
	// misclassified as a bad received row that bisection silently skips.
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error {
		_, err := db.Exec(`alter table search_tokens rename to unavailable_search_tokens`)
		return err
	}))
	more := ptrace.NewTraces()
	p := more.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	p.SetTraceID(pcommon.TraceID{15: 3})
	p.SetSpanID(pcommon.SpanID{7: 1})
	p.SetName("retryword")
	require.Error(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := spans.IngestReport(t.Context(), c, redactiontest.SealTraces(t, more))
		return ingestErr
	}))
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error {
		_, err := db.Exec(`alter table unavailable_search_tokens rename to search_tokens`)
		return err
	}))
	require.Zero(t, ftsSummaryCount(t, s, "span", ftsAnd("retryword")))
	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := spans.IngestReport(t.Context(), c, redactiontest.SealTraces(t, more))
		return ingestErr
	}))
	require.Equal(t, 1, ftsSummaryCount(t, s, "span", ftsAnd("retryword")))
	assertFTSIntegrity(t, s)
	// Reopen a genuinely ingested current-schema capture. Native rows and the
	// derived catalogue must remain in sync without rebuild.
	require.NoError(t, s.Close())
	s, err = store.NewStore(t.Context(), path, nil)
	require.NoError(t, err)
	require.Equal(t, 1, ftsSummaryCount(t, s, "span", ftsAnd("alpha")))
	assertFTSIntegrity(t, s)
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error {
		return spans.DeleteSpansByTraceIDs(t.Context(), db, []any{"00000000000000000000000000000001"})
	}))
	require.Zero(t, ftsSummaryCount(t, s, "span", ftsAnd("alpha")))
	assertFTSIntegrity(t, s)
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error { return spans.Clear(t.Context(), db) }))
	assertFTSIntegrity(t, s)
}

func TestCatalogueMetricContextUpdatesAndRetention(t *testing.T) {
	s, err := store.NewStore(t.Context(), "", nil)
	require.NoError(t, err)
	defer s.Close()
	ingestMetric := func(m pmetric.Metrics) error {
		return s.WithConn(func(c driver.Conn) error {
			_, ingestErr := metrics.IngestReport(t.Context(), c, redactiontest.SealMetrics(t, m))
			return ingestErr
		})
	}
	require.NoError(t, ingestMetric(ftsMetric("oldcontext", "alpha", "beta")))
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", ftsAnd("metaword")))
	require.Zero(t, ftsSummaryCount(t, s, "metric", ftsAnd("alpha", "beta")))
	require.Zero(t, ftsSummaryCount(t, s, "metric", ftsAnd("eone", "etwo")))
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", ftsAnd("alpha", "eone")))
	require.NoError(t, ingestMetric(ftsMetric("newcontext", "gamma")))
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", ftsAnd("oldcontext", "alpha")))
	require.Zero(t, ftsSummaryCount(t, s, "metric", ftsAnd("newcontext", "alpha")), "a received descriptor cannot borrow another record's point")
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", ftsAnd("newcontext", "gamma")))
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error {
		_, err := db.Exec(`alter table search_paths rename to unavailable_search_paths`)
		return err
	}))
	require.Error(t, ingestMetric(ftsMetric("rolledbackcontext", "delta")))
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error {
		_, err := db.Exec(`alter table unavailable_search_paths rename to search_paths`)
		return err
	}))
	require.Zero(t, ftsSummaryCount(t, s, "metric", ftsAnd("rolledbackcontext")))
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", ftsAnd("newcontext", "gamma")))
	assertFTSIntegrity(t, s)
	l := plog.NewLogs()
	l.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().Body().SetStr("logword")
	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := logs.IngestReport(t.Context(), c, redactiontest.SealLogs(t, l))
		return ingestErr
	}))
	require.Equal(t, 1, ftsSummaryCount(t, s, "log", ftsAnd("logword")))
	require.NoError(t, s.EnforceRetention(t.Context(), 1))
	assertFTSIntegrity(t, s)
	require.Zero(t, ftsSummaryCount(t, s, "metric", ftsAnd("oldcontext")))
	require.NoError(t, ingestMetric(ftsMetric("afterretention", "fresh")))
	var id string
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error { return db.QueryRow(`select id::varchar from metrics limit 1`).Scan(&id) }))
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error { return metrics.DeleteMetric(t.Context(), db, strings.ToUpper(id)) }))
	assertFTSIntegrity(t, s)
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error { return logs.Clear(t.Context(), db) }))
	assertFTSIntegrity(t, s)
}

func TestCatalogueNativePreparationDoesNotSerializePayloads(t *testing.T) {
	s, err := store.NewStore(t.Context(), "", nil)
	require.NoError(t, err)
	defer s.Close()
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error {
		_, err := db.Exec(`create or replace macro otel_value_json(v) as error('payload serializer must not run during catalogue ingestion')`)
		return err
	}))
	data := ftsTraces()
	for i := 0; i < 2; i++ {
		attrs := data.ResourceSpans().At(0).ScopeSpans().At(0).Spans().At(i).Attributes()
		attrs.PutInt("exact", 9223372036854775807)
		attrs.PutStr("same", "9223372036854775807")
		attrs.PutDouble("zero", 0)
		if i == 1 {
			attrs.PutDouble("zero", math.Copysign(0, -1))
		}
		attrs.PutEmptyBytes("bytes").FromRaw([]byte{0, 255})
		nested := attrs.PutEmptyMap("nested")
		nested.PutStr("", "literal")
		nested.PutEmptySlice("array").AppendEmpty()
	}
	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := spans.IngestReport(t.Context(), c, redactiontest.SealTraces(t, data))
		return ingestErr
	}))
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		var count int
		require.NoError(t, db.QueryRow(`select count(distinct v.id) from search_values v join search_postings l on l.value_id=v.id join search_paths p on p.id=l.path_id where p.key='zero'`).Scan(&count))
		require.Equal(t, 2, count, "signed zeros retain separate typed identities")
		require.NoError(t, db.QueryRow(`select count(*) from search_values where value='9223372036854775807'`).Scan(&count))
		require.Equal(t, 2, count, "exact integer and string are distinct values")
		require.NoError(t, db.QueryRow(`select count(*) from search_owners where owner='resource'`).Scan(&count))
		require.Equal(t, 1, count, "shared context is not copied into every child")
		require.NoError(t, db.QueryRow(`select count(*) from information_schema.tables where table_name='search_values'`).Scan(&count))
		require.Equal(t, 1, count, "distinct values have a shared typed dictionary")
		require.NoError(t, db.QueryRow(`select count(*) from (select owner_id,path_id from search_postings group by all having count(*)>1)`).Scan(&count))
		require.Zero(t, count, "accepted native owners have one value per typed path")
		require.NoError(t, db.QueryRow(`select count(*) from search_values where kind in('map','array') and value<>''`).Scan(&count))
		require.Zero(t, count, "containers retain fingerprints, never payload text")
		return nil
	}))
}

func TestCatalogueMetricReceivedDescriptorsPreserveExactChanges(t *testing.T) {
	s, err := store.NewStore(t.Context(), "", nil)
	require.NoError(t, err)
	defer s.Close()
	ingestMetric := func(m pmetric.Metrics) error {
		return s.WithConn(func(c driver.Conn) error {
			_, ingestErr := metrics.IngestReport(t.Context(), c, redactiontest.SealMetrics(t, m))
			return ingestErr
		})
	}
	makeMetric := func(value float64) pmetric.Metrics {
		m := ftsMetric("samecontext")
		m.ResourceMetrics().At(0).ScopeMetrics().At(0).Metrics().At(0).Metadata().PutDouble("zero", value)
		return m
	}
	require.NoError(t, ingestMetric(makeMetric(0)))
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error {
		_, err := db.Exec(`alter table search_paths rename to unavailable_search_paths`)
		return err
	}))
	require.Error(t, ingestMetric(makeMetric(0)), "each received record needs its own catalogue owner")
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error {
		_, err := db.Exec(`alter table unavailable_search_paths rename to search_paths`)
		return err
	}))
	require.NoError(t, ingestMetric(makeMetric(math.Copysign(0, -1))))
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		var values string
		err := db.QueryRow(`select string_agg(v.value, ',' order by v.value) from search_owners o join search_postings l on l.owner_id=o.id join search_paths p on p.id=l.path_id join search_values v on v.id=l.value_id where o.owner='metric' and p.key='zero' and p.kind='double'`).Scan(&values)
		require.NoError(t, err)
		require.Equal(t, "-0,0", values, "both received descriptors retain their float bits")
		return nil
	}))
}

func TestCatalogueNewOwnerCTERuntimeFailureRollsBackEveryWrite(t *testing.T) {
	s, err := store.NewStore(t.Context(), "", nil)
	require.NoError(t, err)
	defer s.Close()
	data := plog.NewLogs()
	data.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().Body().SetStr("runtime rollback word")
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error {
		_, err := db.Exec(`alter table search_token_postings rename to held_search_token_postings;
		create table search_token_postings(signal utinyint,root_id uuid,token_id bigint check(token_id<0))`)
		return err
	}))
	err = s.WithConn(func(c driver.Conn) error {
		_, ingestErr := logs.IngestReport(t.Context(), c, redactiontest.SealLogs(t, data))
		return ingestErr
	})
	require.ErrorContains(t, err, "CHECK constraint failed")
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		for _, table := range []string{"logs", "search_owners", "search_paths", "search_values", "search_postings", "search_tokens", "search_token_postings"} {
			var count int
			require.NoError(t, db.QueryRow(`select count(*) from `+table).Scan(&count))
			require.Zero(t, count, table)
		}
		return nil
	}))
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error {
		_, err := db.Exec(`drop table search_token_postings;alter table held_search_token_postings rename to search_token_postings`)
		return err
	}))
	for i := 0; i < 2; i++ {
		require.NoError(t, s.WithConn(func(c driver.Conn) error {
			_, ingestErr := logs.IngestReport(t.Context(), c, redactiontest.SealLogs(t, data))
			return ingestErr
		}))
	}
	require.Equal(t, 2, ftsSummaryCount(t, s, "log", ftsAnd("rollback")))
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		var count int
		require.NoError(t, db.QueryRow(`select count(*) from (select owner_id,path_id,value_id from search_postings group by all having count(*)>1)`).Scan(&count))
		require.Zero(t, count, "existing shared contexts must not receive duplicate links")
		require.NoError(t, db.QueryRow(`select count(*) from (select signal,root_id,token_id from search_token_postings group by all having count(*)>1)`).Scan(&count))
		require.Zero(t, count, "existing shared contexts must not receive duplicate token postings")
		require.NoError(t, db.QueryRow(`select count(*) from search_owners where signal=''`).Scan(&count))
		require.Equal(t, 2, count, "one shared Resource and Scope across accepted transactions")
		return nil
	}))
}

func TestCatalogueNewOwnerPathExcludesRejectedDuplicateSpans(t *testing.T) {
	s, err := store.NewStore(t.Context(), "", nil)
	require.NoError(t, err)
	defer s.Close()
	data := ftsTraces()
	ss := data.ResourceSpans().At(0).ScopeSpans().At(0)
	ss.Spans().At(0).CopyTo(ss.Spans().AppendEmpty())
	ss.Spans().At(2).SetName("nevercatalogued")
	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		rejected, err := spans.IngestReport(t.Context(), c, redactiontest.SealTraces(t, data))
		require.Equal(t, 1, rejected.Count())
		return err
	}))
	require.Zero(t, ftsSummaryCount(t, s, "span", ftsAnd("nevercatalogued")))
	require.Equal(t, 2, ftsSummaryCount(t, s, "span", ftsAnd("rootword")))
	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		rejected, err := spans.IngestReport(t.Context(), c, redactiontest.SealTraces(t, data))
		require.Equal(t, 3, rejected.Count())
		return err
	}))
	require.Zero(t, ftsSummaryCount(t, s, "span", ftsAnd("nevercatalogued")))
	assertFTSIntegrity(t, s)
}

func TestCatalogueContainerDiscoverySamplesNativeExactTypes(t *testing.T) {
	s, err := store.NewStore(t.Context(), "", nil)
	require.NoError(t, err)
	defer s.Close()
	data := plog.NewLogs()
	sl := data.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty()
	var expected []json.RawMessage
	for _, zero := range []float64{0, math.Copysign(0, -1)} {
		record := sl.LogRecords().AppendEmpty()
		nested := record.Attributes().PutEmptyMap("nested")
		nested.PutInt("exact", 9223372036854775807)
		nested.PutDouble("zero", zero)
		nested.PutEmptyBytes("bytes").FromRaw([]byte{0, 255})
		nested.PutEmptySlice("array").AppendEmpty()
		value, ok := record.Attributes().Get("nested")
		require.True(t, ok)
		raw, err := util.EncodeValue(value)
		require.NoError(t, err)
		expected = append(expected, raw)
	}
	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := logs.IngestReport(t.Context(), c, redactiontest.SealLogs(t, data))
		return ingestErr
	}))
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		raw, err := attributes.SearchScoped(t.Context(), db, attributes.SearchOptions{Signal: "logs", Owner: "log", Path: []any{"attributes", "nested"}, Kind: "map"})
		require.NoError(t, err)
		var matches []struct {
			Count   int               `json:"matchCount"`
			Samples []json.RawMessage `json:"sampleValues"`
		}
		require.NoError(t, json.Unmarshal(raw, &matches))
		require.Len(t, matches, 1)
		require.Equal(t, 2, matches[0].Count, "container identity includes signed zero and exact types")
		require.ElementsMatch(t, expected, matches[0].Samples)
		return nil
	}))
}

func TestUnscopedDiscoveryAndFiltersKeepOwnerBoundaries(t *testing.T) {
	s, err := store.NewStore(t.Context(), "", nil)
	require.NoError(t, err)
	defer s.Close()
	td := ftsTraces()
	rs := td.ResourceSpans().At(0)
	rs.Resource().Attributes().PutStr("shared", "context")
	p := rs.ScopeSpans().At(0).Spans().At(0)
	p.Events().At(0).Attributes().PutStr("needle", "alpha")
	p.Events().At(1).Attributes().PutStr("other", "beta")
	p.Attributes().PutInt("needle", 7)
	ld := plog.NewLogs()
	ld.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().Attributes().PutStr("needle", "logvalue")
	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := spans.IngestReport(t.Context(), c, redactiontest.SealTraces(t, td))
		return ingestErr
	}))
	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := logs.IngestReport(t.Context(), c, redactiontest.SealLogs(t, ld))
		return ingestErr
	}))
	condition := func(key, value string) search.QueryNode {
		return search.QueryNode{Type: "condition", Query: &search.Query{Field: &search.FieldDefinition{Path: []any{"attributes", key}, Type: "string"}, FieldOperator: "=", Value: value}}
	}
	alpha := condition("needle", "alpha")
	require.Equal(t, 1, ftsSummaryCount(t, s, "span", &alpha))
	missing := condition("missing", "alpha")
	require.Zero(t, ftsSummaryCount(t, s, "span", &missing))
	group := &search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: []search.QueryNode{alpha, condition("other", "beta")}}}
	require.Zero(t, ftsSummaryCount(t, s, "span", group), "different sibling events cannot satisfy one expression")
	group.Group.Children[1] = condition("shared", "context")
	require.Equal(t, 1, ftsSummaryCount(t, s, "span", group), "the candidate can use its resource context")
	group.Group.LogicalOperator = "OR"
	group.Group.Children = []search.QueryNode{alpha, condition("other", "beta")}
	require.Equal(t, 1, ftsSummaryCount(t, s, "span", group))
	for _, operator := range []string{"=", "!=", "NOT CONTAINS", "NOT IN"} {
		q := condition("absent", "alpha")
		q.Query.FieldOperator = operator
		if operator == "NOT IN" {
			q.Query.Value = `["alpha"]`
		}
		require.Zero(t, ftsSummaryCount(t, s, "span", &q), operator)
	}
	typed := condition("needle", "7")
	require.Zero(t, ftsSummaryCount(t, s, "span", &typed), "integer is not a string")
	typed.Query.Field.Type = "int64"
	require.Equal(t, 1, ftsSummaryCount(t, s, "span", &typed))
	for _, legacy := range []bool{false, true} {
		left, right := condition("needle", "alpha"), condition("other", "beta")
		for _, q := range []*search.Query{left.Query, right.Query} {
			if legacy {
				q.Field.Name = q.Field.Path[1].(string)
				q.Field.Path = nil
				q.Field.SearchScope, q.Field.AttributeScope = "attribute", "event"
			} else {
				q.Field.Owner = "event"
			}
		}
		group.Group.LogicalOperator, group.Group.Children = "AND", []search.QueryNode{left, right}
		require.Zero(t, ftsSummaryCount(t, s, "span", group), "explicit event filters cannot pool siblings")
		group.Group.Children[1] = condition("shared", "context")
		require.Equal(t, 1, ftsSummaryCount(t, s, "span", group))
	}
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		decode := func(options attributes.SearchOptions) []struct {
			Owner   string            `json:"owner"`
			Kind    string            `json:"type"`
			Samples []json.RawMessage `json:"sampleValues"`
		} {
			raw, err := attributes.SearchScoped(t.Context(), db, options)
			require.NoError(t, err)
			var got []struct {
				Owner   string            `json:"owner"`
				Kind    string            `json:"type"`
				Samples []json.RawMessage `json:"sampleValues"`
			}
			require.NoError(t, json.Unmarshal(raw, &got))
			return got
		}
		all := decode(attributes.SearchOptions{Path: []any{"attributes", "needle"}})
		require.Len(t, all, 3, "omitted signal/owner includes event, span and log without merging types")
		for _, m := range all {
			require.NotEmpty(t, m.Owner)
			require.NotEmpty(t, m.Kind)
			require.NotEmpty(t, m.Samples)
		}
		scoped := decode(attributes.SearchOptions{Signal: "traces", Path: []any{"attributes", "needle"}, Term: "alpha"})
		require.Len(t, scoped, 1)
		require.Equal(t, "event", scoped[0].Owner)
		explicit := decode(attributes.SearchOptions{Signal: "traces", Owner: "span", Path: []any{"attributes", "needle"}, Term: "alpha"})
		require.Empty(t, explicit, "explicit owner never silently widens")
		return nil
	}))
}

func TestMetricMultiRecordAndNegatedSearchBoundaries(t *testing.T) {
	s, err := store.NewStore(t.Context(), "", nil)
	require.NoError(t, err)
	defer s.Close()

	ingestMetric := func(svc, desc, metaRev, dpLabel, exLabel, tag string, ts uint64) {
		m := pmetric.NewMetrics()
		rm := m.ResourceMetrics().AppendEmpty()
		rm.Resource().Attributes().PutStr("service.name", svc)
		tags := rm.Resource().Attributes().PutEmptySlice("tags")
		tags.AppendEmpty().SetStr(tag)
		sm := rm.ScopeMetrics().AppendEmpty()
		sm.Scope().SetName("scope.metrics")
		metric := sm.Metrics().AppendEmpty()
		metric.SetName("rpc.latency")
		metric.SetDescription(desc)
		metric.SetUnit("ms")
		metric.Metadata().PutStr("revision", metaRev)
		dp := metric.SetEmptyGauge().DataPoints().AppendEmpty()
		dp.SetTimestamp(pcommon.Timestamp(ts))
		dp.SetDoubleValue(12.5)
		dp.Attributes().PutStr("route", dpLabel)
		ex := dp.Exemplars().AppendEmpty()
		ex.SetTimestamp(pcommon.Timestamp(ts))
		ex.SetDoubleValue(12.5)
		ex.FilteredAttributes().PutStr("sample", exLabel)
		require.NoError(t, s.WithConn(func(c driver.Conn) error {
			_, ingestErr := metrics.IngestReport(t.Context(), c, redactiontest.SealMetrics(t, m))
			return ingestErr
		}))
	}

	// Two received records share logical identity (same resource, scope, name, unit, type).
	ingestMetric("checkout", "first_desc", "rev_one", "route_one", "ex_one", "canary", 100)
	ingestMetric("checkout", "second_desc", "rev_two", "route_two", "ex_two", "canary", 200)
	// A second distinct metric for negation and service filtering checks.
	ingestMetric("payments", "third_desc", "rev_three", "route_three", "ex_three", "stable", 300)

	fieldCond := func(name, op, val string) search.QueryNode {
		return search.QueryNode{Type: "condition", Query: &search.Query{
			Field:         &search.FieldDefinition{Name: name, SearchScope: "field"},
			FieldOperator: op,
			Value:         val,
		}}
	}
	attrCond := func(scope, name, typ, op, val string) search.QueryNode {
		return search.QueryNode{Type: "condition", Query: &search.Query{
			Field:         &search.FieldDefinition{Name: name, SearchScope: "attribute", AttributeScope: scope, Type: typ},
			FieldOperator: op,
			Value:         val,
		}}
	}
	andGroup := func(children ...search.QueryNode) *search.QueryNode {
		return &search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "AND", Children: children}}
	}
	orGroup := func(children ...search.QueryNode) *search.QueryNode {
		return &search.QueryNode{Type: "group", Group: &search.QueryGroup{LogicalOperator: "OR", Children: children}}
	}

	var checkoutRef string
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		return db.QueryRow(`select ref from search_services where name = 'checkout'`).Scan(&checkoutRef)
	}))

	// Single-condition queries find both current and superseded received descriptors.
	svcCheckout := fieldCond("serviceIdentity", "=", checkoutRef)
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", &svcCheckout))
	oldDesc := fieldCond("description", "=", "first_desc")
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", &oldDesc))
	oldMeta := attrCond("metadata", "revision", "string", "=", "rev_one")
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", &oldMeta))
	arrContains := attrCond("resource", "tags", "string[]", "CONTAINS", "canary")
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", &arrContains))

	// Same-record combinations match while cross-record combinations do not pool siblings.
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", andGroup(oldDesc, oldMeta)))
	require.Zero(t, ftsSummaryCount(t, s, "metric", andGroup(oldDesc, attrCond("metadata", "revision", "string", "=", "rev_two"))))
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", andGroup(oldMeta, attrCond("datapoint", "route", "string", "=", "route_one"))))
	require.Zero(t, ftsSummaryCount(t, s, "metric", andGroup(oldMeta, attrCond("datapoint", "route", "string", "=", "route_two"))))
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", andGroup(oldMeta, attrCond("exemplar", "sample", "string", "=", "ex_one"))))
	require.Zero(t, ftsSummaryCount(t, s, "metric", andGroup(oldMeta, attrCond("exemplar", "sample", "string", "=", "ex_two"))))

	// Disjunction and single/multi-token NOT CONTAINS preserve candidate eligibility.
	require.Equal(t, 2, ftsSummaryCount(t, s, "metric", orGroup(svcCheckout, ftsText("payments"))))
	notRouteOne := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: "route_one"}}
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", notRouteOne))
	notCrossRecord := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: "first_desc route_two"}}
	require.Equal(t, 2, ftsSummaryCount(t, s, "metric", notCrossRecord), "cross-record pair never matches so NOT CONTAINS excludes neither metric")
	notSameRecord := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: "first_desc route_one"}}
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", notSameRecord))
	quotedCrossOwner := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: `"first_desc route_one"`}}
	require.Zero(t, ftsSummaryCount(t, s, "metric", quotedCrossOwner), "quoted multi-word text requires same owner_id")
	unquotedCrossOwner := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "first_desc route_one"}}
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", unquotedCrossOwner), "unquoted multi-word text preserves candidate scope")
	blankText := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "   "}}
	require.Zero(t, ftsSummaryCount(t, s, "metric", blankText))
}

func TestScopedSearchStaysWithinMemoryCapOnHighCardinalityDatapoints(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "capped.duckdb")
	s, err := store.NewStore(t.Context(), dbPath, nil)
	require.NoError(t, err)

	const totalPoints = 150_000
	const batchPoints = 25_000
	for offset := 0; offset < totalPoints; offset += batchPoints {
		m := pmetric.NewMetrics()
		rm := m.ResourceMetrics().AppendEmpty()
		rm.Resource().Attributes().PutStr("service.name", "checkout")
		sm := rm.ScopeMetrics().AppendEmpty()
		sm.Scope().SetName("bench.scope")
		metric := sm.Metrics().AppendEmpty()
		metric.SetName("http.server.duration")
		metric.SetDescription("request latency")
		pts := metric.SetEmptyGauge().DataPoints()
		for i := 0; i < batchPoints; i++ {
			idx := offset + i
			dp := pts.AppendEmpty()
			dp.SetTimestamp(pcommon.Timestamp(1_000 + idx))
			dp.SetDoubleValue(float64(idx))
			dp.Attributes().PutStr("http.method", "GET")
			if idx == totalPoints-1 {
				dp.Attributes().PutStr("rare.tag", "needlepoint")
			}
		}
		require.NoError(t, s.WithConn(func(c driver.Conn) error {
			_, ingestErr := metrics.IngestReport(t.Context(), c, redactiontest.SealMetrics(t, m))
			return ingestErr
		}))
	}

	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := spans.IngestReport(t.Context(), c, redactiontest.SealTraces(t, ftsTraces()))
		return ingestErr
	}))
	l := plog.NewLogs()
	lr := l.ResourceLogs().AppendEmpty()
	lr.Resource().Attributes().PutStr("service.name", "checkout")
	lr.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().Body().SetStr("checkout started")
	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := logs.IngestReport(t.Context(), c, redactiontest.SealLogs(t, l))
		return ingestErr
	}))
	require.NoError(t, s.Close())

	// Reopen with a tight 128 MiB cap and no temp spill so full-table
	// search_scope_refs unnesting would blow the ceiling, while scoped search passes.
	s, err = store.NewStore(t.Context(), dbPath, nil, store.WithMemoryCap(128<<20))
	require.NoError(t, err)
	defer s.Close()

	var checkoutRef string
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error {
		if _, err := db.Exec(`set max_temp_directory_size = '0B'`); err != nil {
			return err
		}
		return db.QueryRow(`select ref from search_services where name = 'checkout'`).Scan(&checkoutRef)
	}))

	// Verify the legacy full-table search_scope_refs materialization hits the memory ceiling here.
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		var n int
		legacyErr := db.QueryRowContext(t.Context(), `with search_scope_refs as materialized (
			select c.id candidate_id, unnest([c.ref,c.parent_ref,p.parent_ref,g.parent_ref,c.resource_ref,c.scope_ref,p.resource_ref,p.scope_ref,g.resource_ref,g.scope_ref]) ref
			from search_owners c left join search_owners p on p.ref=c.parent_ref left join search_owners g on g.ref=p.parent_ref where c.signal='metric'),
			search_scope as materialized (select distinct r.candidate_id, o.id owner_id from search_scope_refs r join search_owners o using(ref))
			select count(*) from search_scope`).Scan(&n)
		require.ErrorContains(t, legacyErr, "Out of Memory", "fixture must reproduce legacy full-table search_scope OOM")
		return nil
	}))

	svcFilter := &search.QueryNode{Type: "condition", Query: &search.Query{
		Field:         &search.FieldDefinition{Name: "serviceIdentity", SearchScope: "field"},
		FieldOperator: "=",
		Value:         checkoutRef,
	}}
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", svcFilter))
	svcAndName := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				*svcFilter,
				{Type: "condition", Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "name", SearchScope: "field"},
					FieldOperator: "CONTAINS",
					Value:         "duration",
				}},
			},
		},
	}
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", svcAndName))

	svcAndDatapoint := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				*svcFilter,
				{Type: "condition", Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "http.method", SearchScope: "attribute", AttributeScope: "datapoint", Type: "string"},
					FieldOperator: "=",
					Value:         "GET",
				}},
			},
		},
	}
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", svcAndDatapoint))

	mutablePair := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{Type: "condition", Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "description", SearchScope: "field"},
					FieldOperator: "=",
					Value:         "request latency",
				}},
				{Type: "condition", Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "rare.tag", SearchScope: "attribute", AttributeScope: "datapoint", Type: "string"},
					FieldOperator: "=",
					Value:         "needlepoint",
				}},
			},
		},
	}
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", mutablePair))

	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", ftsAnd("checkout")))
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", ftsAnd("GET")), "single-token text matching all 150k datapoints must stay bounded")
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", ftsAnd("checkout", "needlepoint")))
	require.Equal(t, 1, ftsSummaryCount(t, s, "span", ftsAnd("alpha")))
	require.Equal(t, 1, ftsSummaryCount(t, s, "log", ftsAnd("checkout")))

	// Verify catalogue definitions, search autocomplete, and metric series
	// discovery stay fast and bounded under the 128 MiB cap without temp spill.
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		defsRaw, err := metrics.GetMetricAttributeDefinitions(t.Context(), db)
		require.NoError(t, err)
		var defs []struct {
			Name  string `json:"name"`
			Owner string `json:"owner"`
		}
		require.NoError(t, json.Unmarshal(defsRaw, &defs))
		require.GreaterOrEqual(t, len(defs), 3)

		defsArrowSQL, defsArgs, err := searchindex.DefinitionsArrowSQL("metric", "")
		require.NoError(t, err)
		var explainKey, defsPlan string
		require.NoError(t, db.QueryRowContext(t.Context(), "explain analyze "+defsArrowSQL, defsArgs...).Scan(&explainKey, &defsPlan))
		require.NotContains(t, defsPlan, "record_key")

		keyRaw, err := attributes.SearchScoped(t.Context(), db, attributes.SearchOptions{Signal: "metrics", Term: "http"})
		require.NoError(t, err)
		var keyMatches []struct {
			Name       string `json:"name"`
			MatchCount int    `json:"matchCount"`
		}
		require.NoError(t, json.Unmarshal(keyRaw, &keyMatches))
		require.Len(t, keyMatches, 1)
		require.Equal(t, "http.method", keyMatches[0].Name)
		require.Equal(t, 1, keyMatches[0].MatchCount)

		valRaw, err := attributes.SearchScoped(t.Context(), db, attributes.SearchOptions{
			Signal: "metrics",
			Owner:  "datapoint",
			Path:   []any{"attributes", "http.method"},
			Kind:   "string",
			Term:   "G",
		})
		require.NoError(t, err)
		var valMatches []struct {
			MatchCount   int               `json:"matchCount"`
			SampleValues []json.RawMessage `json:"sampleValues"`
		}
		require.NoError(t, json.Unmarshal(valRaw, &valMatches))
		require.Len(t, valMatches, 1)
		require.Equal(t, 1, valMatches[0].MatchCount)
		require.Len(t, valMatches[0].SampleValues, 1)
		require.JSONEq(t, `{"kind":"string","value":"GET"}`, string(valMatches[0].SampleValues[0]))

		var b discovery.Builder
		dpKeysRecords, err := b.KeyRecordsFrom("metrics", "datapoint", discovery.Query{})
		require.NoError(t, err)
		dpKeysSQL := b.Keys(discovery.Query{}, discovery.Location{Signal: "metrics", OwnerType: "datapoint"}, dpKeysRecords)
		var dpKeysPlan string
		require.NoError(t, db.QueryRowContext(t.Context(), "explain analyze "+dpKeysSQL, b.Args()...).Scan(&explainKey, &dpKeysPlan))
		require.Contains(t, dpKeysPlan, "2 rows", "only the 2 distinct series should enter Variant key decoding")

		var vb discovery.Builder
		dpValRecords, err := vb.ValueRecordsFrom("metrics", "datapoint", discovery.Query{})
		require.NoError(t, err)
		dpValsSQL := vb.Values(discovery.Query{}, discovery.Location{Signal: "metrics", OwnerType: "datapoint"}, dpValRecords, "http.method")
		var entryText string
		require.NoError(t, db.QueryRowContext(t.Context(), "select entry::varchar from ("+dpValsSQL+")", vb.Args()...).Scan(&entryText))
		require.Contains(t, entryText, `"count":150000`)
		require.Contains(t, entryText, `"denominator":150000`)
		return nil
	}))
}

func TestCatalogueRootGrainReachabilityAndPartialRetention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "root-grain.duckdb")
	s, err := store.NewStore(t.Context(), path, nil)
	require.NoError(t, err)
	defer s.Close()

	// Build two traces sharing resource and scope contexts, plus child events,
	// links, and multiple spans in one trace for partial NOT CONTAINS and pruning checks.
	tr := ptrace.NewTraces()
	rs1 := tr.ResourceSpans().AppendEmpty()
	rs1.Resource().Attributes().PutStr("service.name", "edge-gw")
	rs1.Resource().Attributes().PutStr("res.marker", "sharedres")
	ss1 := rs1.ScopeSpans().AppendEmpty()
	ss1.Scope().SetName("edge.scope")
	ss1.Scope().Attributes().PutStr("scope.marker", "sharedscope")

	// Trace 1 Span 1: older span carrying event + link + needleword.
	s1a := ss1.Spans().AppendEmpty()
	s1a.SetTraceID(pcommon.TraceID{15: 1})
	s1a.SetSpanID(pcommon.SpanID{7: 1})
	s1a.SetName("ingress-old")
	s1a.SetStartTimestamp(10)
	s1a.SetEndTimestamp(12)
	s1a.Attributes().PutStr("span.key", "needleword")
	ev := s1a.Events().AppendEmpty()
	ev.SetName("evt-alpha")
	ev.Attributes().PutStr("ev.tag", "evneedle")
	lk := s1a.Links().AppendEmpty()
	lk.SetTraceID(pcommon.TraceID{15: 9})
	lk.SetSpanID(pcommon.SpanID{7: 9})
	lk.TraceState().FromRaw("congo=t61rcWkgMzE")
	lk.Attributes().PutStr("lk.tag", "linkneedle")

	// Trace 1 Span 2: newer sibling span in Trace 1 sharing resource/scope without needleword.
	s1b := ss1.Spans().AppendEmpty()
	s1b.SetTraceID(pcommon.TraceID{15: 1})
	s1b.SetSpanID(pcommon.SpanID{7: 2})
	s1b.SetName("egress-new")
	s1b.SetStartTimestamp(50)
	s1b.SetEndTimestamp(60)
	s1b.Attributes().PutStr("span.key", "cleanword")

	// Trace 2: reuses exact same shared resource/scope and has its own span + event.
	s2 := ss1.Spans().AppendEmpty()
	s2.SetTraceID(pcommon.TraceID{15: 2})
	s2.SetSpanID(pcommon.SpanID{7: 3})
	s2.SetName("worker-op")
	s2.SetStartTimestamp(100)
	s2.SetEndTimestamp(110)

	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		_, ingestErr := spans.IngestReport(t.Context(), c, redactiontest.SealTraces(t, tr))
		return ingestErr
	}))

	// Verify shared resource, scope, event, link, and span tokens all reach root-grain postings.
	for _, term := range []string{"sharedres", "sharedscope", "evneedle", "linkneedle", "t61rcwkgmze", "cleanword"} {
		expectedCount := 1
		if term == "sharedres" || term == "sharedscope" {
			expectedCount = 2
		}
		if term == "t61rcwkgmze" {
			// Verify original link traceState text is matched case-insensitively.
			term = "t61rcWkgMzE"
		}
		require.Equal(t, expectedCount, ftsSummaryCount(t, s, "span", ftsAnd(term)), "term=%s", term)
	}

	// Partial-trace NOT CONTAINS must keep Trace 1 because sibling span s1b lacks needleword,
	// and GetTraceView + SearchTraceSummaries matchedSpans must agree on only non-matching spans.
	notNeedle := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: "needleword"}}
	limit := int64(10)
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		raw, err := spans.SearchTraceSummariesWithOptions(t.Context(), db, store.TimeRange{}, notNeedle, search.ResultOptions{
			Limit: &limit,
		})
		require.NoError(t, err)
		var summaries []struct {
			TraceID      string `json:"traceId"`
			MatchedSpans []struct {
				SpanID string `json:"spanId"`
			} `json:"matchedSpans"`
		}
		require.NoError(t, json.Unmarshal(raw, &summaries))
		require.Len(t, summaries, 2)
		var t1Matches []string
		for _, sm := range summaries {
			if sm.TraceID == "00000000000000000000000000000001" {
				for _, ms := range sm.MatchedSpans {
					t1Matches = append(t1Matches, ms.SpanID)
				}
			}
		}
		require.Equal(t, []string{"0000000000000002"}, t1Matches)

		extractMatchedViewSpans := func(raw json.RawMessage) []string {
			var doc struct {
				Spans []struct {
					SpanData struct {
						SpanID string `json:"spanId"`
					} `json:"spanData"`
					Matched bool `json:"matched"`
				} `json:"spans"`
			}
			require.NoError(t, json.Unmarshal(raw, &doc))
			var matched []string
			for _, sp := range doc.Spans {
				if sp.Matched {
					matched = append(matched, sp.SpanData.SpanID)
				}
			}
			return matched
		}

		viewRaw, err := spans.GetTraceView(t.Context(), db, "00000000000000000000000000000001", notNeedle)
		require.NoError(t, err)
		require.Equal(t, []string{"0000000000000002"}, extractMatchedViewSpans(viewRaw))

		// Quoted phrase inside GetTraceView highlights only the matching span + event/link owner.
		phraseQ := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: `"ingress-old sharedres"`}}
		phraseView, err := spans.GetTraceView(t.Context(), db, "00000000000000000000000000000001", phraseQ)
		require.NoError(t, err)
		require.Empty(t, extractMatchedViewSpans(phraseView), "quoted multi-word must not cross span and resource owners in GetTraceView")

		sameOwnerQ := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: `"evt-alpha evneedle"`}}
		sameView, err := spans.GetTraceView(t.Context(), db, "00000000000000000000000000000001", sameOwnerQ)
		require.NoError(t, err)
		require.Equal(t, []string{"0000000000000001"}, extractMatchedViewSpans(sameView))
		return nil
	}))

	// Verify metric negated quoted phrase and mixed metadata + datapoint attribute + text
	// do not false-exclude or drop bound SQL parameters.
	metricBatch := func(desc, rev, label string, ts uint64) pmetric.Metrics {
		m := pmetric.NewMetrics()
		rm := m.ResourceMetrics().AppendEmpty()
		rm.Resource().Attributes().PutStr("service.name", "edge-gw")
		rm.Resource().Attributes().PutStr("res.marker", "sharedres")
		sm := rm.ScopeMetrics().AppendEmpty()
		sm.Scope().SetName("edge.scope")
		mt := sm.Metrics().AppendEmpty()
		mt.SetName("req.latency")
		mt.SetDescription(desc)
		mt.Metadata().PutStr("revision", rev)
		pt := mt.SetEmptyGauge().DataPoints().AppendEmpty()
		pt.SetTimestamp(pcommon.Timestamp(ts))
		pt.SetIntValue(int64(ts))
		pt.Attributes().PutStr("route", label)
		ex := pt.Exemplars().AppendEmpty()
		ex.SetTimestamp(pcommon.Timestamp(ts))
		ex.SetIntValue(1)
		ex.FilteredAttributes().PutStr("exid", "ex-"+label)
		return m
	}
	require.NoError(t, s.WithConn(func(c driver.Conn) error {
		if _, err := metrics.IngestReport(t.Context(), c, redactiontest.SealMetrics(t, metricBatch("desc_alpha", "rev_one", "route_one", 10))); err != nil {
			return err
		}
		_, ingestErr := metrics.IngestReport(t.Context(), c, redactiontest.SealMetrics(t, metricBatch("desc_beta", "rev_two", "route_two", 50)))
		return ingestErr
	}))

	notCrossQuoted := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "NOT CONTAINS", Value: `"desc_alpha route_two"`}}
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", notCrossQuoted))

	mixedMetaDatapointText := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{Type: "condition", Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "revision", SearchScope: "attribute", AttributeScope: "metadata", Type: "string"},
					FieldOperator: "=",
					Value:         "rev_one",
				}},
				{Type: "condition", Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "route", SearchScope: "attribute", AttributeScope: "datapoint", Type: "string"},
					FieldOperator: "=",
					Value:         "route_one",
				}},
				ftsText("ex-route_one"),
			},
		},
	}
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", mixedMetaDatapointText))

	// Mixed metadata from record 1 must not combine with datapoint+text from record 2.
	crossRecordMixed := &search.QueryNode{
		Type: "group",
		Group: &search.QueryGroup{
			LogicalOperator: "AND",
			Children: []search.QueryNode{
				{Type: "condition", Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "revision", SearchScope: "attribute", AttributeScope: "metadata", Type: "string"},
					FieldOperator: "=",
					Value:         "rev_one",
				}},
				{Type: "condition", Query: &search.Query{
					Field:         &search.FieldDefinition{Name: "route", SearchScope: "attribute", AttributeScope: "datapoint", Type: "string"},
					FieldOperator: "=",
					Value:         "route_two",
				}},
				ftsText("ex-route_two"),
			},
		},
	}
	require.Zero(t, ftsSummaryCount(t, s, "metric", crossRecordMixed))

	// Prune the older span of Trace 1 and the older datapoint of the metric:
	// removed child tokens vanish while surviving sibling tokens stay searchable.
	require.NoError(t, s.WithDBWrite(func(db *sql.DB) error {
		if err := nested.Mutate(t.Context(), db, `delete from spans where start_time <= 20`); err != nil {
			return err
		}
		return nested.PrunePoints(t.Context(), db, 20)
	}))
	assertFTSIntegrity(t, s)
	require.Zero(t, ftsSummaryCount(t, s, "span", ftsAnd("evneedle")))
	require.Zero(t, ftsSummaryCount(t, s, "span", ftsAnd("linkneedle")))
	require.Equal(t, 1, ftsSummaryCount(t, s, "span", ftsAnd("cleanword")))
	require.Equal(t, 2, ftsSummaryCount(t, s, "span", ftsAnd("sharedres")))
	require.Zero(t, ftsSummaryCount(t, s, "metric", ftsAnd("route_one")))
	require.Equal(t, 1, ftsSummaryCount(t, s, "metric", ftsAnd("route_two")))
}
