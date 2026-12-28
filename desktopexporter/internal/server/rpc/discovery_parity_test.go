package rpc

import (
	"bytes"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowread"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/nested"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

var allDiscoveryKeyLocations = []discovery.Location{
	{Signal: "traces", OwnerType: "span"},
	{Signal: "traces", OwnerType: "event"},
	{Signal: "traces", OwnerType: "link"},
	{Signal: "traces", OwnerType: "resource"},
	{Signal: "traces", OwnerType: "scope"},
	{Signal: "logs", OwnerType: "log"},
	{Signal: "logs", OwnerType: "resource"},
	{Signal: "logs", OwnerType: "scope"},
	{Signal: "metrics", OwnerType: "datapoint"},
	{Signal: "metrics", OwnerType: "exemplar"},
	{Signal: "metrics", OwnerType: "metadata"},
	{Signal: "metrics", OwnerType: "resource"},
	{Signal: "metrics", OwnerType: "scope"},
}

func putAllKindsAndEdgeKeys(attrs pcommon.Map, prefix string) {
	attrs.PutEmpty(prefix + "_empty")
	attrs.PutStr(prefix+"_str", "hello")
	attrs.PutInt(prefix+"_int", 42)
	attrs.PutDouble(prefix+"_dbl", 3.25)
	attrs.PutBool(prefix+"_bool", true)
	attrs.PutEmptyBytes(prefix + "_bytes").FromRaw([]byte{0x01, 0x02, 0xff})
	arr := attrs.PutEmptySlice(prefix + "_arr")
	arr.AppendEmpty().SetEmptyMap().PutStr("inner", "nested-arr")
	m := attrs.PutEmptyMap(prefix + "_map")
	m.PutStr("child", "nested-map")

	// Multi-kind key will be added with another kind on a sibling owner.
	attrs.PutStr(prefix+"_multikind", "as-string")

	// Literal dotted key vs nested map with matching segments.
	attrs.PutStr("literal.dot", "flat")
	attrs.PutEmptyMap("literal").PutStr("dot", "nested")

	// Special characters including empty key, quotes, NUL, backslash, unicode, HTML chars.
	attrs.PutStr("", "empty-key")
	attrs.PutStr("a'b\"c", "quotes")
	attrs.PutStr("a\x00b", "nul")
	attrs.PutStr(`a\b`, "backslash")
	attrs.PutStr("雪", "unicode")
	attrs.PutStr("<>&", "html")
}

func putSharedResourceAndScope(res pcommon.Resource, scope pcommon.InstrumentationScope, service string) {
	res.Attributes().PutStr("service.name", service)
	res.Attributes().PutStr("shared.res", "common")
	scope.SetName("shared-scope")
	scope.Attributes().PutStr("shared.scope", "common")
}

func readArrowBytes(t *testing.T, h *Handler, query string, args ...any) []byte {
	t.Helper()
	var buf bytes.Buffer
	err := h.store.WithDBRead(func(db *sql.DB) error {
		res, qErr := arrowread.Read(t.Context(), db, query, args...)
		if qErr != nil {
			return qErr
		}
		defer res.Close()
		return res.Write(t.Context(), &buf)
	})
	require.NoError(t, err)
	return buf.Bytes()
}

func decodeArrowEntries(t *testing.T, data []byte) ([]string, *arrow.Schema) {
	t.Helper()
	reader, err := ipc.NewReader(bytes.NewReader(data))
	require.NoError(t, err)
	defer reader.Release()
	var out []string
	var schema *arrow.Schema
	for reader.Next() {
		batch := reader.RecordBatch()
		schema = batch.Schema()
		col := batch.Column(0)
		for i := 0; i < col.Len(); i++ {
			b, err := json.Marshal(col.GetOneForMarshal(i))
			require.NoError(t, err)
			out = append(out, string(b))
		}
	}
	require.NoError(t, reader.Err())
	return out, schema
}

func readJSONEntries(t *testing.T, h *Handler, query string, args ...any) []string {
	t.Helper()
	var out []string
	err := h.store.WithDBRead(func(db *sql.DB) error {
		rows, qErr := db.QueryContext(t.Context(), "select entry::varchar from ("+query+")", args...)
		if qErr != nil {
			return qErr
		}
		defer rows.Close()
		for rows.Next() {
			var raw string
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			out = append(out, raw)
		}
		return rows.Err()
	})
	require.NoError(t, err)
	return out
}

func assertCatalogueKeysParity(t *testing.T, h *Handler, phase string) {
	t.Helper()
	for _, loc := range allDiscoveryKeyLocations {
		t.Run(fmt.Sprintf("%s/%s/%s", phase, loc.Signal, loc.OwnerType), func(t *testing.T) {
			for _, native := range []bool{false, true} {
				mode := "json"
				if native {
					mode = "native"
				}
				t.Run(mode, func(t *testing.T) {
					query := discovery.Query{Native: native}
					var cb, rb discovery.Builder
					catSQL, err := cb.CatalogueKeys(query, loc)
					require.NoError(t, err)
					recordsSQL, err := rb.KeyRecordsFrom(loc.Signal, loc.OwnerType, query)
					require.NoError(t, err)
					refSQL := rb.Keys(query, loc, recordsSQL)

					if native {
						catBytes := readArrowBytes(t, h, catSQL, cb.Args()...)
						refBytes := readArrowBytes(t, h, refSQL, rb.Args()...)
						catRows, catSchema := decodeArrowEntries(t, catBytes)
						refRows, refSchema := decodeArrowEntries(t, refBytes)
						require.True(t, catSchema.Equal(refSchema), "schema mismatch: got %s want %s", catSchema, refSchema)
						require.Equal(t, refRows, catRows)
					} else {
						catRows := readJSONEntries(t, h, catSQL, cb.Args()...)
						refRows := readJSONEntries(t, h, refSQL, rb.Args()...)
						require.Equal(t, refRows, catRows)
					}
				})
			}
		})
	}
}

func TestCatalogueKeysDifferentialParityAndLiveness(t *testing.T) {
	h := setupHandler(t)
	ctx := t.Context()

	// Traces: 2 traces (one kept, one deleted later), shared + trace-unique resource/scope.
	traces := ptrace.NewTraces()
	addTrace := func(traceID byte, service, uniqueResKey, uniqueScopeKey, spanPrefix string) {
		rs := traces.ResourceSpans().AppendEmpty()
		rs.Resource().Attributes().PutStr(uniqueResKey, "only-this-trace")
		ss := rs.ScopeSpans().AppendEmpty()
		ss.Scope().Attributes().PutStr(uniqueScopeKey, "only-this-trace")
		putSharedResourceAndScope(rs.Resource(), ss.Scope(), service)
		putAllKindsAndEdgeKeys(rs.Resource().Attributes(), "tres")
		putAllKindsAndEdgeKeys(ss.Scope().Attributes(), "tscope")

		s1 := ss.Spans().AppendEmpty()
		s1.SetTraceID(pcommon.TraceID{traceID})
		s1.SetSpanID(pcommon.SpanID{1})
		s1.SetName("root")
		s1.SetStartTimestamp(100)
		s1.SetEndTimestamp(200)
		putAllKindsAndEdgeKeys(s1.Attributes(), spanPrefix)
		ev := s1.Events().AppendEmpty()
		ev.SetName("evt")
		ev.SetTimestamp(120)
		putAllKindsAndEdgeKeys(ev.Attributes(), "ev")
		lk := s1.Links().AppendEmpty()
		lk.SetTraceID(pcommon.TraceID{99})
		lk.SetSpanID(pcommon.SpanID{99})
		putAllKindsAndEdgeKeys(lk.Attributes(), "lk")

		// Sibling span provides second kind for multi-kind key.
		s2 := ss.Spans().AppendEmpty()
		s2.SetTraceID(pcommon.TraceID{traceID})
		s2.SetSpanID(pcommon.SpanID{2})
		s2.SetParentSpanID(pcommon.SpanID{1})
		s2.SetName("child")
		s2.SetStartTimestamp(110)
		s2.SetEndTimestamp(190)
		s2.Attributes().PutInt(spanPrefix+"_multikind", 7)
	}
	addTrace(1, "shared-svc", "trace_kept_res", "trace_kept_scope", "sp")
	addTrace(2, "deleted-trace-svc", "trace_deleted_res", "trace_deleted_scope", "sp_del")
	sealedTraces := redactiontest.SealTraces(t, traces)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(ctx, conn, sealedTraces)
		return err
	}))

	// Logs: attributes + map body + shared/unique resource/scope.
	ld := plog.NewLogs()
	rl := ld.ResourceLogs().AppendEmpty()
	rl.Resource().Attributes().PutStr("log_only_res", "yes")
	sl := rl.ScopeLogs().AppendEmpty()
	sl.Scope().Attributes().PutStr("log_only_scope", "yes")
	putSharedResourceAndScope(rl.Resource(), sl.Scope(), "shared-svc")
	lr1 := sl.LogRecords().AppendEmpty()
	lr1.SetTimestamp(100)
	lr1.Body().SetEmptyMap().PutStr("body_only_key", "nope")
	putAllKindsAndEdgeKeys(lr1.Attributes(), "lg")
	lr2 := sl.LogRecords().AppendEmpty()
	lr2.SetTimestamp(101)
	lr2.Attributes().PutInt("lg_multikind", 99)
	sealedLogs := redactiontest.SealLogs(t, ld)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := logs.IngestReport(ctx, conn, sealedLogs)
		return err
	}))

	// Metrics batch 1: v1 descriptor metadata + datapoint + exemplar + 0-datapoint metric.
	md1 := pmetric.NewMetrics()
	rm1 := md1.ResourceMetrics().AppendEmpty()
	rm1.Resource().Attributes().PutStr("metric_only_res", "yes")
	sm1 := rm1.ScopeMetrics().AppendEmpty()
	sm1.Scope().Attributes().PutStr("metric_only_scope", "yes")
	putSharedResourceAndScope(rm1.Resource(), sm1.Scope(), "shared-svc")

	m1 := sm1.Metrics().AppendEmpty()
	m1.SetName("latency")
	m1.SetUnit("ms")
	m1.SetDescription("latency metric")
	m1.Metadata().PutStr("meta_old", "v1")
	m1.Metadata().PutStr("meta_shared", "v1")
	dp1 := m1.SetEmptyGauge().DataPoints().AppendEmpty()
	dp1.SetTimestamp(100)
	dp1.SetDoubleValue(1.5)
	putAllKindsAndEdgeKeys(dp1.Attributes(), "dp")
	ex1 := dp1.Exemplars().AppendEmpty()
	ex1.SetTimestamp(100)
	ex1.SetDoubleValue(1.5)
	putAllKindsAndEdgeKeys(ex1.FilteredAttributes(), "ex")

	dp2 := m1.Gauge().DataPoints().AppendEmpty()
	dp2.SetTimestamp(101)
	dp2.SetDoubleValue(2.5)
	dp2.Attributes().PutInt("dp_multikind", 11)

	// Zero-datapoint metric: metadata and unique resource/scope must NOT surface.
	rmZero := md1.ResourceMetrics().AppendEmpty()
	rmZero.Resource().Attributes().PutStr("metric_zero_dp_res", "hidden")
	smZero := rmZero.ScopeMetrics().AppendEmpty()
	smZero.Scope().Attributes().PutStr("metric_zero_dp_scope", "hidden")
	rmZero.Resource().Attributes().PutStr("service.name", "zero-dp-svc")
	mZero := smZero.Metrics().AppendEmpty()
	mZero.SetName("empty_metric")
	mZero.Metadata().PutStr("meta_zero_dp", "hidden")
	mZero.SetEmptyGauge()

	// Deletable metric.
	rmDel := md1.ResourceMetrics().AppendEmpty()
	rmDel.Resource().Attributes().PutStr("metric_del_res", "gone")
	smDel := rmDel.ScopeMetrics().AppendEmpty()
	smDel.Scope().Attributes().PutStr("metric_del_scope", "gone")
	rmDel.Resource().Attributes().PutStr("service.name", "del-metric-svc")
	mDel := smDel.Metrics().AppendEmpty()
	mDel.SetName("deletable_metric")
	mDel.Metadata().PutStr("meta_deleted", "gone")
	dpDel := mDel.SetEmptyGauge().DataPoints().AppendEmpty()
	dpDel.SetTimestamp(100)
	dpDel.SetIntValue(1)
	dpDel.Attributes().PutStr("dp_deleted_key", "gone")

	sealedMetrics1 := redactiontest.SealMetrics(t, md1)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := metrics.IngestReport(ctx, conn, sealedMetrics1)
		return err
	}))

	// Metrics batch 2: supersedes v1 descriptor metadata for `latency`.
	md2 := pmetric.NewMetrics()
	rm2 := md2.ResourceMetrics().AppendEmpty()
	sm2 := rm2.ScopeMetrics().AppendEmpty()
	putSharedResourceAndScope(rm2.Resource(), sm2.Scope(), "shared-svc")
	rm2.Resource().Attributes().PutStr("metric_only_res", "yes")
	sm2.Scope().Attributes().PutStr("metric_only_scope", "yes")
	m2 := sm2.Metrics().AppendEmpty()
	m2.SetName("latency")
	m2.SetUnit("ms")
	m2.SetDescription("latency metric")
	putAllKindsAndEdgeKeys(m2.Metadata(), "meta")
	m2.Metadata().PutStr("meta_new", "v2")
	m2.Metadata().PutStr("meta_shared", "v2")
	dp3 := m2.SetEmptyGauge().DataPoints().AppendEmpty()
	dp3.SetTimestamp(102)
	dp3.SetDoubleValue(3.5)
	dp3.Attributes().PutStr("dp_v2", "ok")
	sealedMetrics2 := redactiontest.SealMetrics(t, md2)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := metrics.IngestReport(ctx, conn, sealedMetrics2)
		return err
	}))

	// 1. Differential parity before deletes.
	assertCatalogueKeysParity(t, h, "initial")

	// Confirm specific negative invariants in catalogue keys.
	assertKeysExclude := func(loc discovery.Location, forbidden ...string) {
		t.Helper()
		var cb discovery.Builder
		sqlStr, err := cb.CatalogueKeys(discovery.Query{}, loc)
		require.NoError(t, err)
		rows := strings.Join(readJSONEntries(t, h, sqlStr, cb.Args()...), "\n")
		for _, f := range forbidden {
			require.NotContains(t, rows, f, "location %+v unexpectedly contained %q", loc, f)
		}
	}
	assertKeysExclude(discovery.Location{Signal: "logs", OwnerType: "log"}, `"body_only_key"`)
	assertKeysExclude(discovery.Location{Signal: "metrics", OwnerType: "metadata"}, `"meta_old"`, `"meta_zero_dp"`)
	assertKeysExclude(discovery.Location{Signal: "metrics", OwnerType: "resource"}, `"metric_zero_dp_res"`, `"trace_kept_res"`, `"log_only_res"`)
	assertKeysExclude(discovery.Location{Signal: "metrics", OwnerType: "scope"}, `"metric_zero_dp_scope"`, `"trace_kept_scope"`, `"log_only_scope"`)
	assertKeysExclude(discovery.Location{Signal: "traces", OwnerType: "resource"}, `"log_only_res"`, `"metric_only_res"`)
	assertKeysExclude(discovery.Location{Signal: "logs", OwnerType: "resource"}, `"trace_kept_res"`, `"metric_only_res"`)

	// Verify discoverTelemetry RPC wiring with term, limit, offset (JSON + Native).
	rpcOpts := map[string]any{
		"kind":      "keys",
		"signal":    "traces",
		"ownerType": "span",
		"term":      "sp_",
		"limit":     2,
		"offset":    1,
	}
	raw, err := h.Handle(ctx, createRequest("discoverTelemetry", map[string]any{"options": rpcOpts}))
	require.NoError(t, err)
	var page struct {
		Rows      [][]json.RawMessage `json:"rows"`
		Truncated bool                `json:"truncated"`
	}
	require.NoError(t, json.Unmarshal(raw.(json.RawMessage), &page))
	require.Len(t, page.Rows, 2)
	require.True(t, page.Truncated)
	wire, err := json.Marshal(map[string]any{"options": rpcOpts})
	require.NoError(t, err)
	nativeBatch := readArrowDataset(t, h, "discoverTelemetry", string(wire))
	itemsRaw, err := json.Marshal(nativeBatch.Column(0).GetOneForMarshal(0))
	require.NoError(t, err)
	var nativeItems []json.RawMessage
	require.NoError(t, json.Unmarshal(itemsRaw, &nativeItems))
	require.Len(t, nativeItems, len(page.Rows))
	for i := range page.Rows {
		require.JSONEq(t, string(page.Rows[i][0]), string(nativeItems[i]))
	}
	require.Equal(t, page.Truncated, nativeBatch.Column(1).GetOneForMarshal(0).(bool))

	// 2. Post-delete liveness: delete trace 2, deletable_metric, all logs, and inject stale search_paths row.
	deletedTraceID := pcommon.TraceID{2}.String()
	require.NoError(t, h.store.WithDBWrite(func(db *sql.DB) error {
		return spans.DeleteSpansByTraceIDs(ctx, db, []any{deletedTraceID})
	}))

	var deletableMetricID string
	require.NoError(t, h.store.WithDBRead(func(db *sql.DB) error {
		return db.QueryRowContext(ctx, `select id::varchar from metrics where name = 'deletable_metric'`).Scan(&deletableMetricID)
	}))
	require.NoError(t, h.store.WithDBWrite(func(db *sql.DB) error {
		return nested.DeleteMetric(ctx, db, deletableMetricID)
	}))

	require.NoError(t, h.store.WithDBWrite(func(db *sql.DB) error {
		return logs.Clear(ctx, db)
	}))

	// Inject a synthetic stale search_paths row with no search_postings.
	require.NoError(t, h.store.WithDBWrite(func(db *sql.DB) error {
		_, err := db.ExecContext(ctx, `insert into search_paths (identity, owner, path, kind, key, key_text, attribute_scope, is_attribute)
			values ('synthetic-stale-path', 'span', '["attributes","stale_ghost_key"]'::json, 'string', 'stale_ghost_key', 'stale_ghost_key', 'span', true)`)
		return err
	}))

	assertCatalogueKeysParity(t, h, "post-delete")
	assertKeysExclude(discovery.Location{Signal: "traces", OwnerType: "span"}, `"sp_del_str"`, `"stale_ghost_key"`)
	assertKeysExclude(discovery.Location{Signal: "traces", OwnerType: "resource"}, `"trace_deleted_res"`)
	assertKeysExclude(discovery.Location{Signal: "traces", OwnerType: "scope"}, `"trace_deleted_scope"`)
	assertKeysExclude(discovery.Location{Signal: "metrics", OwnerType: "datapoint"}, `"dp_deleted_key"`)
	assertKeysExclude(discovery.Location{Signal: "metrics", OwnerType: "metadata"}, `"meta_deleted"`)
	assertKeysExclude(discovery.Location{Signal: "metrics", OwnerType: "resource"}, `"metric_del_res"`)
	assertKeysExclude(discovery.Location{Signal: "metrics", OwnerType: "scope"}, `"metric_del_scope"`)
	assertKeysExclude(discovery.Location{Signal: "logs", OwnerType: "log"}, `"lg_str"`)
	assertKeysExclude(discovery.Location{Signal: "logs", OwnerType: "resource"}, `"log_only_res"`)
	assertKeysExclude(discovery.Location{Signal: "logs", OwnerType: "scope"}, `"log_only_scope"`)
}

func TestConnectionsNoDelimJoinAndMissingServiceResourceParity(t *testing.T) {
	h := setupHandler(t)
	ctx := t.Context()

	data := ptrace.NewTraces()
	add := func(service string, trace, id, parent byte, start uint64) {
		r := data.ResourceSpans().AppendEmpty()
		r.Resource().Attributes().PutStr("service.name", service)
		s := r.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
		s.SetTraceID(pcommon.TraceID{trace})
		s.SetSpanID(pcommon.SpanID{id})
		if parent != 0 {
			s.SetParentSpanID(pcommon.SpanID{parent})
		}
		s.SetName(service + "-span")
		s.SetStartTimestamp(pcommon.Timestamp(start))
		s.SetEndTimestamp(pcommon.Timestamp(start + 10))
	}
	add("frontend", 1, 1, 0, 100)
	add("backend", 1, 2, 1, 110)
	add("orphan-svc", 1, 3, 2, 120) // its search_service_resources row will be deleted
	sealed := redactiontest.SealTraces(t, data)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(ctx, conn, sealed)
		return err
	}))

	// Remove orphan-svc from search_service_resources to simulate a missing mapping row.
	require.NoError(t, h.store.WithDBWrite(func(db *sql.DB) error {
		_, err := db.ExecContext(ctx, `delete from search_service_resources where service_ref in (select ref from search_services where name = 'orphan-svc')`)
		return err
	}))

	var frontendID, backendID string
	require.NoError(t, h.store.WithDBRead(func(db *sql.DB) error {
		if err := db.QueryRowContext(ctx, `select ref from search_services where name = 'frontend'`).Scan(&frontendID); err != nil {
			return err
		}
		return db.QueryRowContext(ctx, `select ref from search_services where name = 'backend'`).Scan(&backendID)
	}))

	for _, tc := range []struct {
		name string
		opts discoveryOptions
	}{
		{name: "connections", opts: discoveryOptions{Kind: "connections", ServiceIdentity: &frontendID}},
		{name: "connection-spans", opts: discoveryOptions{Kind: "connection-spans", ServiceIdentity: &frontendID, TargetIdentity: &backendID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, native := range []bool{false, true} {
				mode := "json"
				if native {
					mode = "native"
				}
				t.Run(mode, func(t *testing.T) {
					plan, err := discoveryPlanFor(tc.opts, native)
					require.NoError(t, err)
					var explainPlan string
					require.NoError(t, h.store.WithDBRead(func(db *sql.DB) error {
						var key string
						return db.QueryRowContext(ctx, "explain analyze "+plan.statement, plan.args...).Scan(&key, &explainPlan)
					}))
					require.NotContains(t, explainPlan, "DELIM_JOIN")
					require.NotContains(t, explainPlan, "__duckdb_delim")
				})
			}

			// Verify orphan-svc is cleanly dropped and JSON + Native agree on counts and fields.
			raw, err := h.Handle(ctx, createRequest("discoverTelemetry", map[string]any{"options": tc.opts}))
			require.NoError(t, err)
			var page struct {
				Rows [][]json.RawMessage `json:"rows"`
			}
			require.NoError(t, json.Unmarshal(raw.(json.RawMessage), &page))
			require.Len(t, page.Rows, 1)

			wire, err := json.Marshal(map[string]any{"options": tc.opts})
			require.NoError(t, err)
			nativeBatch := readArrowDataset(t, h, "discoverTelemetry", string(wire))
			var nativePayload struct {
				Items []json.RawMessage
			}
			// Verify native row count via JSON marshaling of list column.
			itemsRaw, err := json.Marshal(nativeBatch.Column(0).GetOneForMarshal(0))
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(itemsRaw, &nativePayload.Items))
			require.Len(t, nativePayload.Items, len(page.Rows))

			if tc.opts.Kind == "connections" {
				type edgeSummary struct {
					Source struct {
						ServiceIdentity string `json:"serviceIdentity"`
					} `json:"source"`
					Target struct {
						ServiceIdentity string `json:"serviceIdentity"`
					} `json:"target"`
					SpanCount      uint64 `json:"spanCount"`
					TraceCount     uint64 `json:"traceCount"`
					ErrorSpanCount uint64 `json:"errorSpanCount"`
				}
				var jsonEdge, nativeEdge edgeSummary
				require.NoError(t, json.Unmarshal(page.Rows[0][0], &jsonEdge))
				require.NoError(t, json.Unmarshal(nativePayload.Items[0], &nativeEdge))
				require.Equal(t, frontendID, jsonEdge.Source.ServiceIdentity)
				require.Equal(t, backendID, jsonEdge.Target.ServiceIdentity)
				require.Equal(t, jsonEdge, nativeEdge)
			} else {
				var jsonSpan, nativeSpan struct {
					TraceID    string `json:"traceId"`
					SpanID     string `json:"spanId"`
					Name       string `json:"name"`
					StatusCode int    `json:"statusCode"`
				}
				require.NoError(t, json.Unmarshal(page.Rows[0][0], &jsonSpan))
				require.NoError(t, json.Unmarshal(nativePayload.Items[0], &nativeSpan))
				require.Equal(t, "backend-span", jsonSpan.Name)
				require.Equal(t, jsonSpan, nativeSpan)
			}
		})
	}
}
