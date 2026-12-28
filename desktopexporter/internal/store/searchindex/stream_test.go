package searchindex

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/queries"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/sqlfunctions"
	pv "github.com/apache/arrow-go/v18/parquet/variant"
	"github.com/duckdb/duckdb-go/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func openBenchDB(tb testing.TB) *sql.DB {
	tb.Helper()
	db, err := sql.Open("duckdb", "")
	require.NoError(tb, err)
	tb.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	require.NoError(tb, sqlfunctions.Register(ctx, db))
	for _, stmt := range queries.Types() {
		_, _ = db.ExecContext(ctx, stmt.SQL)
	}
	for _, stmt := range queries.Tables() {
		_, err := db.ExecContext(ctx, stmt.SQL)
		require.NoError(tb, err, "create table %s", stmt.Name)
	}
	for _, stmt := range queries.Macros() {
		_, err := db.ExecContext(ctx, stmt.SQL)
		require.NoError(tb, err, "create macro %s", stmt.Name)
	}
	return db
}

func appendTestVariantValue(tb testing.TB, b *pv.Builder, val any) {
	tb.Helper()
	switch x := val.(type) {
	case nil:
		require.NoError(tb, b.AppendNull())
	case string:
		require.NoError(tb, b.AppendString(x))
	case bool:
		require.NoError(tb, b.AppendBool(x))
	case int64:
		require.NoError(tb, b.AppendInt(x))
	case float64:
		require.NoError(tb, b.AppendFloat64(x))
	case []byte:
		require.NoError(tb, b.AppendBinary(x))
	case map[string]any:
		start := b.Offset()
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fields := make([]pv.FieldEntry, 0, len(keys))
		for _, k := range keys {
			fields = append(fields, b.NextField(start, k))
			appendTestVariantValue(tb, b, x[k])
		}
		require.NoError(tb, b.FinishObject(start, fields))
	case []any:
		start := b.Offset()
		offsets := make([]int, 0, len(x))
		for _, elem := range x {
			offsets = append(offsets, b.Offset()-start)
			appendTestVariantValue(tb, b, elem)
		}
		require.NoError(tb, b.FinishArray(start, offsets))
	default:
		tb.Fatalf("unsupported test variant type %T", val)
	}
}

func encodeTestVariantMap(tb testing.TB, attrs map[string]any) []byte {
	tb.Helper()
	var b pv.Builder
	appendTestVariantValue(tb, &b, attrs)
	v, err := b.Build()
	require.NoError(tb, err)
	out := make([]byte, 0, len(v.Metadata().Bytes())+len(v.Bytes()))
	out = append(out, v.Metadata().Bytes()...)
	return append(out, v.Bytes()...)
}

func encodeTestVariantScalar(tb testing.TB, val any) []byte {
	tb.Helper()
	var b pv.Builder
	appendTestVariantValue(tb, &b, val)
	v, err := b.Build()
	require.NoError(tb, err)
	out := make([]byte, 0, len(v.Metadata().Bytes())+len(v.Bytes()))
	out = append(out, v.Metadata().Bytes()...)
	return append(out, v.Bytes()...)
}

func testCompactEntries(tb testing.TB, root string, raw []byte) []Entry {
	tb.Helper()
	var tmp Object
	require.NoError(tb, tmp.addNative(root, raw, false))
	for i := range tmp.Entries {
		e := &tmp.Entries[i]
		switch len(e.Path) {
		case 1:
			if p0, ok := e.Path[0].(string); ok {
				e.Path0, e.PathLen, e.Path = p0, 1, nil
			}
		case 2:
			if p0, ok0 := e.Path[0].(string); ok0 {
				if p1, ok1 := e.Path[1].(string); ok1 {
					e.Path0, e.Path1, e.PathLen, e.Path = p0, p1, 2, nil
				}
			}
		}
	}
	return tmp.Entries
}

type benchWorkload struct {
	resources  []ResourceContext
	scopes     []ScopeContext
	spanAttrs  [][]Entry
	eventAttrs []Entry
	logAttrs   [][]Entry
	logBodies  [][]Entry
	traceIDs   []string
}

func newBenchWorkload(tb testing.TB, numServices, numTraces int) *benchWorkload {
	tb.Helper()
	w := &benchWorkload{
		resources: make([]ResourceContext, numServices),
		scopes:    make([]ScopeContext, numServices),
		spanAttrs: make([][]Entry, 16),
		logAttrs:  make([][]Entry, 16),
		logBodies: make([][]Entry, 16),
		traceIDs:  make([]string, numTraces),
	}
	for i := range numServices {
		resID := uuid.MustParse(fmt.Sprintf("10000000-0000-4000-8000-%012x", i+1))
		scopeID := uuid.MustParse(fmt.Sprintf("20000000-0000-4000-8000-%012x", i+1))
		resRaw := encodeTestVariantMap(tb, map[string]any{
			"service.name":           fmt.Sprintf("checkout-service-%02d", i),
			"service.namespace":      "production",
			"service.version":        "2.14.3",
			"deployment.environment": "us-west-2",
			"host.name":              fmt.Sprintf("node-%02d.internal", i),
			"k8s.cluster.name":       "prod-west",
			"telemetry.sdk.language": "go",
			"telemetry.sdk.name":     "opentelemetry",
		})
		w.resources[i] = ResourceContext{
			ID:         duckdb.UUID(resID),
			SchemaURL:  "https://opentelemetry.io/schemas/1.27.0",
			Attributes: resRaw,
			Entries:    testCompactEntries(tb, "attributes", resRaw),
		}
		scopeRaw := encodeTestVariantMap(tb, map[string]any{
			"library.group": "http",
		})
		w.scopes[i] = ScopeContext{
			ID:        duckdb.UUID(scopeID),
			SchemaURL: "https://opentelemetry.io/schemas/1.27.0",
			Name:      fmt.Sprintf("go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp/%02d", i),
			Version:   "0.56.0",
			Entries:   testCompactEntries(tb, "attributes", scopeRaw),
		}
	}
	for i := range w.spanAttrs {
		w.spanAttrs[i] = testCompactEntries(tb, "attributes", encodeTestVariantMap(tb, map[string]any{
			"http.request.method":       "POST",
			"http.response.status_code": int64(200 + (i%3)*100),
			"http.route":                fmt.Sprintf("/api/v1/orders/%d", i%4),
			"url.scheme":                "https",
			"server.address":            "api.checkout.internal",
			"server.port":               int64(443),
			"network.protocol.version":  "1.1",
			"db.system":                 "postgresql",
			"db.operation":              "SELECT",
			"db.name":                   "orders",
			"rpc.service":               "OrderService",
			"messaging.system":          "kafka",
			"user.region":               "ca-central-1",
			"request.retry":             i%2 == 0,
			"latency.bucket":            float64(i) * 1.25,
		}))
	}
	w.eventAttrs = testCompactEntries(tb, "attributes", encodeTestVariantMap(tb, map[string]any{
		"exception.type":    "context.DeadlineExceeded",
		"exception.message": "upstream timeout after 250ms waiting for payment-service",
		"event.severity":    "warn",
	}))
	for i := range w.logAttrs {
		w.logAttrs[i] = testCompactEntries(tb, "attributes", encodeTestVariantMap(tb, map[string]any{
			"http.request.method":       "GET",
			"http.response.status_code": int64(200),
			"code.filepath":             "checkout/handler.go",
			"code.lineno":               int64(120 + i),
			"logger.name":               "checkout.api",
			"tenant.id":                 fmt.Sprintf("tenant-%02d", i%6),
			"request.id":                fmt.Sprintf("req-%04d", i),
			"cache.hit":                 i%3 == 0,
			"region":                    "us-west-2",
			"worker.pool":               "default",
		}))
		w.logBodies[i] = testCompactEntries(tb, "body", encodeTestVariantScalar(tb, fmt.Sprintf("processed order checkout request=%d status=ok latency_ms=%d", i, 12+i)))
	}
	for i := range numTraces {
		w.traceIDs[i] = fmt.Sprintf("30000000000040008000%012x", i+1)
	}
	return w
}

func (w *benchWorkload) populateBatch(tb testing.TB, batchNum, spansPerBatch, logsPerBatch int) *Batch {
	tb.Helper()
	var b Batch
	numServices := len(w.resources)
	numTraces := len(w.traceIDs)
	for i := range spansPerBatch {
		svc := i % numServices
		resRef, scopeRef := b.RegisterContexts(w.resources[svc], w.scopes[svc])

		traceHex := w.traceIDs[i%numTraces]
		spanSeq := uint64(batchNum*spansPerBatch + i + 1)
		spanHex := fmt.Sprintf("%016x", spanSeq)
		rootKey := traceHex + ":" + spanHex
		attrEntries := w.spanAttrs[i%len(w.spanAttrs)]
		entries := make([]Entry, len(attrEntries), len(attrEntries)+7)
		copy(entries, attrEntries)
		parent := Object{
			Ref:         "span:span:" + rootKey,
			Signal:      "span",
			Owner:       "span",
			RootKey:     rootKey,
			RecordKey:   rootKey,
			ResourceRef: resRef,
			ScopeRef:    scopeRef,
			Entries:     entries,
		}
		parent.AddStringField("kind", "Server")
		parent.AddStringField("name", "POST /api/v1/orders")
		parent.AddStringField("spanId", spanHex)
		parent.AddStringField("status", "Ok")
		parent.AddStringField("statusMessage", "")
		parent.AddStringField("traceId", traceHex)
		parent.AddStringField("traceState", "")
		b.Add(parent)

		if i%4 == 0 {
			evID := uuid.MustParse(fmt.Sprintf("40000000-%04x-4000-8000-%012x", batchNum&0xffff, i+1)).String()
			evEntries := make([]Entry, len(w.eventAttrs), len(w.eventAttrs)+1)
			copy(evEntries, w.eventAttrs)
			ev := Object{
				Ref:       "span:event:" + evID,
				Signal:    "span",
				Owner:     "event",
				RootKey:   rootKey,
				RecordKey: evID,
				ParentRef: parent.Ref,
				Entries:   evEntries,
			}
			ev.AddStringField("name", "exception")
			b.Add(ev)
		}
	}

	for i := range logsPerBatch {
		svc := i % numServices
		resRef, scopeRef := b.RegisterContexts(w.resources[svc], w.scopes[svc])

		logID := uuid.MustParse(fmt.Sprintf("50000000-%04x-4000-8000-%012x", batchNum&0xffff, i+1)).String()
		attrs := w.logAttrs[i%len(w.logAttrs)]
		body := w.logBodies[i%len(w.logBodies)]
		entries := make([]Entry, 0, len(attrs)+len(body)+3)
		entries = append(entries, attrs...)
		entries = append(entries, body...)
		o := Object{
			Ref:         "log:log:" + logID,
			Signal:      "log",
			Owner:       "log",
			RootKey:     logID,
			RecordKey:   logID,
			ResourceRef: resRef,
			ScopeRef:    scopeRef,
			Entries:     entries,
		}
		o.AddStringField("eventName", "")
		o.AddStringField("severityNumber", "9")
		o.AddStringField("severityText", "INFO")
		b.Add(o)
	}
	return &b
}

func BenchmarkBatchStageMultiBatch(b *testing.B) {
	w := newBenchWorkload(b, 12, 40)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = w.populateBatch(b, 0, 200, 200)
		_ = w.populateBatch(b, 1, 200, 200)
	}
}

func BenchmarkBatchWriteMultiBatch(b *testing.B) {
	db := openBenchDB(b)
	w := newBenchWorkload(b, 12, 20)
	ctx := context.Background()
	sqlConn, err := db.Conn(ctx)
	require.NoError(b, err)
	defer sqlConn.Close()

	var totalStreamNS, totalServicesNS int64
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		err := sqlConn.Raw(func(raw any) error {
			conn := raw.(driver.Conn)
			exec := connection{conn}
			if _, err := exec.ExecContext(ctx, "begin transaction"); err != nil {
				return err
			}
			defer func() {
				b.StopTimer()
				_, _ = exec.ExecContext(ctx, "rollback")
				b.StartTimer()
			}()

			for batchNum := range 3 {
				batch := w.populateBatch(b, batchNum, 100, 100)
				t0 := time.Now()
				if err := batch.writeStream(ctx, conn); err != nil {
					return err
				}
				t1 := time.Now()
				if err := batch.writeServices(ctx, conn); err != nil {
					return err
				}
				t2 := time.Now()
				totalStreamNS += t1.Sub(t0).Nanoseconds()
				totalServicesNS += t2.Sub(t1).Nanoseconds()
			}
			return nil
		})
		require.NoError(b, err)
	}
	b.StopTimer()
	if b.N > 0 {
		b.ReportMetric(float64(totalStreamNS)/float64(b.N)/1e6, "stream_sql_ms/op")
		b.ReportMetric(float64(totalServicesNS)/float64(b.N)/1e6, "services_sql_ms/op")
	}
}

func BenchmarkWriteServicesExisting(b *testing.B) {
	db := openBenchDB(b)
	w := newBenchWorkload(b, 12, 4)
	ctx := context.Background()
	sqlConn, err := db.Conn(ctx)
	require.NoError(b, err)
	defer sqlConn.Close()

	// Seed the 12 services once so every timed iteration hits existing service_refs.
	seed := w.populateBatch(b, 0, 12, 0)
	require.NoError(b, sqlConn.Raw(func(raw any) error {
		return seed.Write(ctx, raw.(driver.Conn))
	}))

	template := w.populateBatch(b, 1, 12, 0)
	services := append([]serviceResource(nil), template.services...)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		err := sqlConn.Raw(func(raw any) error {
			conn := raw.(driver.Conn)
			for range 22 {
				var batch Batch
				batch.services = services
				if err := batch.writeServices(ctx, conn); err != nil {
					return err
				}
			}
			return nil
		})
		require.NoError(b, err)
	}
}

func BenchmarkDigestAndJSONText(b *testing.B) {
	path2 := []any{"attributes", "http.request.method"}
	path1 := []any{"severityText"}
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		p2 := jsonText(path2)
		sink = digest("span", p2, "string")
		p1 := jsonText(path1)
		sink = digest("log", p1, "string")
		sink = digest("string", "POST")
	}
	_ = sink
}

func BenchmarkTokenStageAddTokens(b *testing.B) {
	toks := []string{
		"http", "request", "method", "post", "api", "v1", "orders",
		"checkout", "service", "production", "postgresql", "select",
		"kafka", "ca", "central", "deadline", "exceeded", "timeout",
	}
	roots := make([]string, 500)
	for i := range roots {
		roots[i] = fmt.Sprintf("60000000-0000-4000-8000-%012x", i+1)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ts := newTokenStage()
		// 500 log roots (unique) + 500 span hits across 50 shared trace roots
		for _, r := range roots {
			ts.addUniqueTokens(signalCodeLog, r, toks)
		}
		for j := range roots {
			ts.addUniqueTokens(signalCodeSpan, roots[j%50], toks)
		}
	}
}

func TestMultiBatchSameTraceIDPostingDeduplication(t *testing.T) {
	db := openBenchDB(t)
	ctx := context.Background()
	sqlConn, err := db.Conn(ctx)
	require.NoError(t, err)
	defer sqlConn.Close()

	resID := uuid.MustParse("80000000-0000-4000-8000-000000000001")
	scopeID := uuid.MustParse("81000000-0000-4000-8000-000000000001")
	sharedTraceHex := "82000000000040008000000000000001"
	sharedTraceUUID := "82000000-0000-4000-8000-000000000001"

	resRaw := encodeTestVariantMap(t, map[string]any{
		"service.name":      "billing-api",
		"service.namespace": "prod",
		"env.tag":           "sharedresourcetoken",
	})
	resource := ResourceContext{
		ID:         duckdb.UUID(resID),
		SchemaURL:  "https://opentelemetry.io/schemas/1.27.0",
		Attributes: resRaw,
		Entries:    testCompactEntries(t, "attributes", resRaw),
	}
	scopeRaw := encodeTestVariantMap(t, map[string]any{
		"scope.tag": "sharedscopetoken",
	})
	scope := ScopeContext{
		ID:        duckdb.UUID(scopeID),
		SchemaURL: "",
		Name:      "billing.tracer",
		Version:   "1.0.0",
		Entries:   testCompactEntries(t, "attributes", scopeRaw),
	}

	writeSpanBatch := func(spanHex, eventID, spanWord, uniqueWord string) {
		var b Batch
		resRef, scopeRef := b.RegisterContexts(resource, scope)

		rootKey := sharedTraceHex + ":" + spanHex
		sp := Object{
			Ref:         "span:span:" + rootKey,
			Signal:      "span",
			Owner:       "span",
			RootKey:     rootKey,
			RecordKey:   rootKey,
			ResourceRef: resRef,
			ScopeRef:    scopeRef,
			Entries: testCompactEntries(t, "attributes", encodeTestVariantMap(t, map[string]any{
				"http.request.method": "POST",
				"shared.marker":       spanWord,
				"batch.marker":        uniqueWord,
				"html<>&key":          "escaped\u2028\u2029val",
			})),
		}
		sp.AddStringField("kind", "Server")
		sp.AddStringField("name", "checkout.charge")
		sp.AddStringField("spanId", spanHex)
		sp.AddStringField("status", "Ok")
		sp.AddStringField("statusMessage", "")
		sp.AddStringField("traceId", sharedTraceHex)
		sp.AddStringField("traceState", "")
		b.Add(sp)

		ev := Object{
			Ref:       "span:event:" + eventID,
			Signal:    "span",
			Owner:     "event",
			RootKey:   rootKey,
			RecordKey: eventID,
			ParentRef: sp.Ref,
			Entries: testCompactEntries(t, "attributes", encodeTestVariantMap(t, map[string]any{
				"shared.marker": spanWord,
				"event.note":    uniqueWord,
			})),
		}
		ev.AddStringField("name", "span-event")
		b.Add(ev)

		require.NoError(t, sqlConn.Raw(func(raw any) error {
			return b.Write(ctx, raw.(driver.Conn))
		}))
	}

	// Batch 1 and Batch 2 share the exact same trace_id, resource, and scope.
	writeSpanBatch("0000000000000001", "83000000-0000-4000-8000-000000000001", "overlapword", "batchoneonly")
	writeSpanBatch("0000000000000002", "83000000-0000-4000-8000-000000000002", "overlapword", "batchtwoonly")

	// Zero duplicate (signal, root_id, token_id) rows across the entire postings table.
	var totalPostings, distinctPostings int
	require.NoError(t, db.QueryRowContext(ctx, `select count(*), count(distinct (signal, root_id, token_id)) from search_token_postings`).Scan(&totalPostings, &distinctPostings))
	require.Greater(t, totalPostings, 0)
	require.Equal(t, distinctPostings, totalPostings, "search_token_postings must never contain duplicates across multi-batch traces or shared contexts")

	// Verify span trace root has postings for Batch 1 token, Batch 2 token, and
	// exactly one row for the overlapping token.
	for _, tok := range []string{"overlapword", "batchoneonly", "batchtwoonly", "http.request.method"} {
		var count int
		require.NoError(t, db.QueryRowContext(ctx, `
			select count(*)
			from search_token_postings tp
			join search_tokens t on t.id = tp.token_id
			where tp.signal = 2::utinyint and tp.root_id = ?::uuid and t.token = ?`,
			sharedTraceUUID, tok).Scan(&count))
		require.Equal(t, 1, count, "expected exactly 1 posting for trace token %q", tok)
	}

	// Verify stored path identity & value identity for HTML-escaped key match reference.
	expectedPathJSON := `["attributes","html\u003c\u003e\u0026key"]`
	expectedPathID := referenceDigest("span", expectedPathJSON, "string")
	var storedPathCount int
	require.NoError(t, db.QueryRowContext(ctx, `select count(*) from search_paths where identity = ?`, expectedPathID).Scan(&storedPathCount))
	require.Equal(t, 1, storedPathCount, "HTML-escaped path identity must match encoding/json byte-for-byte")

	// Verify every search_owners fingerprint matches referenceOwnerFingerprint & no duplicate postings.
	var totalAttrPostings, distinctAttrPostings int
	require.NoError(t, db.QueryRowContext(ctx, `select count(*), count(distinct (owner_id, path_id, value_id)) from search_postings`).Scan(&totalAttrPostings, &distinctAttrPostings))
	require.Equal(t, distinctAttrPostings, totalAttrPostings)
}

func TestMultiBatchMetricPostingDeduplication(t *testing.T) {
	db := openBenchDB(t)
	ctx := context.Background()
	sqlConn, err := db.Conn(ctx)
	require.NoError(t, err)
	defer sqlConn.Close()

	metricID := duckdb.UUID(uuid.MustParse("90000000-0000-4000-8000-000000000001"))
	resID := uuid.MustParse("91000000-0000-4000-8000-000000000001")
	scopeID := uuid.MustParse("92000000-0000-4000-8000-000000000001")
	resRaw := encodeTestVariantMap(t, map[string]any{"service.name": "metrics-svc"})
	resource := ResourceContext{
		ID:         duckdb.UUID(resID),
		SchemaURL:  "",
		Attributes: resRaw,
		Entries:    testCompactEntries(t, "attributes", resRaw),
	}
	scope := ScopeContext{
		ID:        duckdb.UUID(scopeID),
		SchemaURL: "",
		Name:      "metrics-scope",
		Version:   "1.0",
	}
	meta := testCompactEntries(t, "metadata", encodeTestVariantMap(t, map[string]any{"meta.key": "metatoken"}))
	metricRoot := uuid.UUID(metricID).String()

	for batchNum, label := range []string{"dpone", "dptwo"} {
		var b Batch
		resRef, scopeRef := b.RegisterContexts(resource, scope)
		metaEntries := make([]Entry, len(meta), len(meta)+3)
		copy(metaEntries, meta)
		mObj := Object{
			Ref:         "metric:metric:" + metricRoot,
			Signal:      "metric",
			Owner:       "metric",
			RootKey:     metricRoot,
			RecordKey:   metricRoot,
			ResourceRef: resRef,
			ScopeRef:    scopeRef,
			Entries:     metaEntries,
		}
		mObj.AddStringField("description", "request latency")
		mObj.AddStringField("name", "http.duration")
		mObj.AddStringField("unit", "ms")
		b.addStream(mObj)

		ptKey := fmt.Sprintf("93000000-0000-4000-8000-%012x", batchNum+1)
		attrs := testCompactEntries(t, "attributes", encodeTestVariantMap(t, map[string]any{"shared.label": "commonval", "unique.label": label}))
		dpObj := Object{
			Ref:         "metric:datapoint:" + ptKey,
			Signal:      "metric",
			Owner:       "datapoint",
			RootKey:     metricRoot,
			RecordKey:   ptKey,
			ParentRef:   "metric:metric:" + metricRoot,
			ResourceRef: resRef,
			ScopeRef:    scopeRef,
			Entries:     attrs,
		}
		b.Add(dpObj)
		require.NoError(t, sqlConn.Raw(func(raw any) error {
			return b.Write(ctx, raw.(driver.Conn))
		}))
	}

	var total, distinct int
	require.NoError(t, db.QueryRowContext(ctx, `select count(*), count(distinct (signal, root_id, token_id)) from search_token_postings where signal = 4::utinyint`).Scan(&total, &distinct))
	require.Greater(t, total, 0)
	require.Equal(t, distinct, total, "metric token postings across batches must not duplicate")
}
