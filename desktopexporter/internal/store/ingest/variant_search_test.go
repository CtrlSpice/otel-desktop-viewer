package ingest

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/queries"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/sqlfunctions"
	"github.com/duckdb/duckdb-go/v2"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
)

func openSearchTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("duckdb", "")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	require.NoError(t, sqlfunctions.Register(ctx, db))
	for _, stmt := range queries.Types() {
		_, _ = db.ExecContext(ctx, stmt.SQL)
	}
	for _, stmt := range queries.Tables() {
		_, err := db.ExecContext(ctx, stmt.SQL)
		require.NoError(t, err, "create table %s", stmt.Name)
	}
	for _, stmt := range queries.Macros() {
		_, err := db.ExecContext(ctx, stmt.SQL)
		require.NoError(t, err, "create macro %s", stmt.Name)
	}
	return db
}

func assertEntriesMatchReference(t *testing.T, owner, root string, raw []byte, fused []searchindex.Entry, includeRoot bool) {
	t.Helper()
	var refObj searchindex.Object
	refObj.Ref = "test:ref"
	refObj.Signal = "span"
	refObj.Owner = owner
	refObj.RootKey = "10000000000040008000000000000001:0000000000000001"
	refObj.RecordKey = refObj.RootKey
	if includeRoot {
		require.NoError(t, refObj.AddNativeDocument(root, raw))
	} else {
		// Build reference entries via AddNativeDocument and drop the root entry when root is not a document.
		require.NoError(t, refObj.AddNativeDocument(root, raw))
		if !searchindex.IsRootDocument(root) && len(refObj.Entries) > 0 {
			refObj.Entries = refObj.Entries[:len(refObj.Entries)-1]
		}
	}

	require.Len(t, fused, len(refObj.Entries), "entry count mismatch for root=%s", root)
	for i := range refObj.Entries {
		want := refObj.Entries[i]
		got := fused[i]
		require.Equal(t, want.Kind, got.Kind, "entry %d kind", i)
		require.Equal(t, want.Text, got.Text, "entry %d text", i)
		require.Equal(t, want.Container, got.Container, "entry %d container", i)
		require.Equal(t, want.Attribute, got.Attribute, "entry %d attribute", i)
		require.Equal(t, want.KeyText, got.KeyText, "entry %d keyText", i)

		// Compare logical path slice.
		var gotPath []any
		switch got.PathLen {
		case 1:
			gotPath = []any{got.Path0}
		case 2:
			gotPath = []any{got.Path0, got.Path1}
		default:
			gotPath = got.Path
		}
		require.Equal(t, want.Path, gotPath, "entry %d path", i)

		// Verify NativeIdentity contract: empty allowed only on top-level non-root-doc string/int64/bytes.
		if got.NativeIdentity == "" {
			require.False(t, searchindex.IsRootDocument(root), "entry %d root doc must have NativeIdentity", i)
			require.Equal(t, uint8(2), got.PathLen, "entry %d only depth-2 string paths omit NativeIdentity", i)
			require.Contains(t, []string{"string", "int64", "bytes"}, got.Kind, "entry %d kind %s must carry NativeIdentity", i, got.Kind)
		} else {
			require.Equal(t, want.NativeIdentity, got.NativeIdentity, "entry %d identity", i)
		}
	}

	fusedObj := refObj
	fusedObj.Entries = fused
	require.Equal(t, refObj.Fingerprint(), fusedObj.Fingerprint(), "fingerprint mismatch for root=%s", root)
}

func TestEncodeAttributesParityAndEdgeCases(t *testing.T) {
	nestedDupRaw := []byte(`{"resourceLogs":[{"resource":{"attributes":[
		{"key":"","value":{"stringValue":"first-empty"}},
		{"key":"x","value":{"stringValue":"first"}},
		{"key":"X","value":{"boolValue":false}},
		{"key":"x","value":{"intValue":"1"}},
		{"key":"arr","value":{"arrayValue":{"values":[
			{"kvlistValue":{"values":[
				{"key":"dup","value":{"stringValue":"drop-1"}},
				{"key":"dup","value":{"stringValue":"drop-2"}},
				{"key":"keep","value":{"intValue":"42"}},
				{"key":"dup","value":{"doubleValue":-0.0}}
			]}},
			{"kvlistValue":{"values":[
				{"key":"dup","value":{"boolValue":true}},
				{"key":"dup","value":{"stringValue":"final"}}
			]}}
		]}}},
		{"key":"x","value":{"intValue":"9223372036854775807"}},
		{"key":"","value":{"stringValue":"last-empty"}},
		{"key":"X","value":{"boolValue":true}}
	]}}]}`)
	dupLogs, err := (&plog.JSONUnmarshaler{}).UnmarshalLogs(nestedDupRaw)
	require.NoError(t, err)
	nestedDupMap := dupLogs.ResourceLogs().At(0).Resource().Attributes()

	edgeMap := pcommon.NewMap()
	edgeMap.PutStr("", "empty-key-val")
	edgeMap.PutEmpty("empty_val")
	edgeMap.PutBool("bool_true", true)
	edgeMap.PutBool("bool_false", false)
	edgeMap.PutDouble("neg_zero", math.Copysign(0, -1))
	edgeMap.PutDouble("pos_zero", 0)
	edgeMap.PutDouble("pos_inf", math.Inf(1))
	edgeMap.PutDouble("neg_inf", math.Inf(-1))
	edgeMap.PutDouble("nan_a", math.Float64frombits(0x7ff8000000000042))
	edgeMap.PutDouble("nan_b", math.Float64frombits(0x7ff8000000000099))
	edgeMap.PutEmptyBytes("raw_bytes").FromRaw([]byte{0x00, 0x7f, 0xfe, 0xff})
	edgeMap.PutStr("html<>&\u2028\u2029", "val<>&\u2028\u2029")
	deep := edgeMap.PutEmptyMap("l1")
	arr := deep.PutEmptySlice("l2")
	obj := arr.AppendEmpty().SetEmptyMap()
	obj.PutStr("l4", "deep-leaf")
	arr.AppendEmpty() // ValueTypeEmpty
	arr.AppendEmpty().SetEmptyBytes().FromRaw([]byte{0x00, 0xff, 0xfe})
	deep.PutEmptyMap("empty_nested_map")
	deep.PutEmptySlice("empty_nested_slice")

	cases := []struct {
		name string
		root string
		m    pcommon.Map
	}{
		{"empty_attrs", "attributes", pcommon.NewMap()},
		{"empty_body_map", "body", pcommon.NewMap()},
		{"flat_span", "attributes", benchmarkFlatSpanAttributes()},
		{"nested_genai", "attributes", benchmarkNestedGenAIAttributes()},
		{"duplicate_keys", "attributes", benchmarkDuplicateKeyAttributes(t)},
		{"nested_duplicate_keys", "attributes", nestedDupMap},
		{"edge_values_and_depth", "attributes", edgeMap},
		{"metadata_root", "metadata", edgeMap},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantRaw, err := AttributeBytes(tc.m)
			require.NoError(t, err)

			gotRaw, entries, err := EncodeAttributes(tc.root, tc.m, nil)
			require.NoError(t, err)
			require.Equal(t, wantRaw, gotRaw)
			assertEntriesMatchReference(t, "span", tc.root, wantRaw, entries, searchindex.IsRootDocument(tc.root))

			// Verify NaN payloads stay distinct in Variant bytes while matching canonical digest in entries.
			if tc.name == "edge_values_and_depth" {
				var nanA, nanB string
				for _, e := range entries {
					if e.KeyText == "nan_a" {
						nanA = e.NativeIdentity
					}
					if e.KeyText == "nan_b" {
						nanB = e.NativeIdentity
					}
				}
				require.NotEmpty(t, nanA)
				require.Equal(t, nanA, nanB)
			}
		})
	}
}

func TestEncodeValueBodyParity(t *testing.T) {
	arrBody := pcommon.NewValueSlice()
	arrBody.Slice().AppendEmpty().SetStr("first")
	arrBody.Slice().AppendEmpty().SetDouble(math.Copysign(0, -1))
	arrBody.Slice().AppendEmpty().SetEmptyMap().PutStr("nested", "val")

	bytesBody := pcommon.NewValueBytes()
	bytesBody.Bytes().FromRaw([]byte{0x00, 0xff, 0xfe})

	cases := []struct {
		name string
		v    pcommon.Value
	}{
		{"null", pcommon.NewValueEmpty()},
		{"scalar_str", pcommon.NewValueStr("hello <world> & \u2028\u2029")},
		{"scalar_int", pcommon.NewValueInt(-99)},
		{"scalar_double_neg_zero", pcommon.NewValueDouble(math.Copysign(0, -1))},
		{"scalar_double_nan", pcommon.NewValueDouble(math.Float64frombits(0x7ff8000000000123))},
		{"scalar_bool", pcommon.NewValueBool(true)},
		{"scalar_bytes", bytesBody},
		{"empty_map", pcommon.NewValueMap()},
		{"empty_slice", pcommon.NewValueSlice()},
		{"nested_map", benchmarkNestedBodyValue()},
		{"root_array", arrBody},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantRaw, err := ValueBytes(tc.v)
			require.NoError(t, err)

			gotRaw, entries, err := EncodeValue("body", tc.v, nil)
			require.NoError(t, err)
			require.Equal(t, wantRaw, gotRaw)
			assertEntriesMatchReference(t, "log", "body", wantRaw, entries, true)

			if tc.name == "root_array" {
				require.Equal(t, []any{"body", uint32(0)}, entries[0].Path)
				require.Zero(t, entries[0].PathLen)
			}
		})
	}
}

func TestEncodeResourceScopeAndDatapointParity(t *testing.T) {
	t.Run("resource_and_scope", func(t *testing.T) {
		res := pcommon.NewResource()
		res.SetDroppedAttributesCount(3)
		attrs := res.Attributes()
		attrs.PutStr("service.name", "old-name")
		attrs.PutStr("service.namespace", "prod")
		attrs.PutStr("service.name", "checkout-api")
		attrs.PutDouble("ratio", math.Copysign(0, -1))
		attrs.PutEmptyBytes("bin").FromRaw([]byte{0x00, 0xff, 0xfe})
		// Inject duplicate service.name via JSON unmarshaler to verify last-value-wins.
		rawJSON := []byte(`{"resourceLogs":[{"resource":{"attributes":[
			{"key":"service.name","value":{"stringValue":"first"}},
			{"key":"service.namespace","value":{"stringValue":"staging"}},
			{"key":"service.name","value":{"stringValue":"final-svc"}},
			{"key":"env","value":{"stringValue":"ca-central-1"}},
			{"key":"html<>&","value":{"stringValue":"a\u2028b"}}
		],"droppedAttributesCount":2},"scopeLogs":[{"scope":{"name":"my.scope","version":"1.2.3","attributes":[
			{"key":"k","value":{"stringValue":"v1"}},
			{"key":"k","value":{"stringValue":"v2"}},
			{"key":"flag","value":{"boolValue":false}}
		],"droppedAttributesCount":1},"schemaUrl":"https://schema.example/scope"}],"schemaUrl":"https://schema.example/res"}]}`)
		logs, err := (&plog.JSONUnmarshaler{}).UnmarshalLogs(rawJSON)
		require.NoError(t, err)
		rl := logs.ResourceLogs().At(0)
		sl := rl.ScopeLogs().At(0)

		wantRes, err := ResourceInput(rl.Resource(), rl.SchemaUrl())
		require.NoError(t, err)
		gotRes, err := EncodeResource(rl.Resource(), rl.SchemaUrl())
		require.NoError(t, err)
		require.Equal(t, "final-svc", gotRes.ServiceName)
		require.Equal(t, wantRes, gotRes.AppenderMap())
		// Calling AppenderMap twice returns the same cached map.
		gotRes.AppenderMap()["_cache_probe"] = true
		require.True(t, gotRes.AppenderMap()["_cache_probe"].(bool))
		delete(gotRes.AppenderMap(), "_cache_probe")
		assertEntriesMatchReference(t, "resource", "attributes", gotRes.Attributes, gotRes.SearchContext.Entries, false)

		wantScope, err := ScopeInput(sl.Scope(), sl.SchemaUrl())
		require.NoError(t, err)
		gotScope, err := EncodeScope(sl.Scope(), sl.SchemaUrl())
		require.NoError(t, err)
		require.Equal(t, wantScope, gotScope.AppenderMap())
		assertEntriesMatchReference(t, "scope", "attributes", gotScope.Attributes, gotScope.SearchContext.Entries, false)

		// Empty resource & scope fast paths.
		emptyRes := pcommon.NewResource()
		wantEmptyRes, err := ResourceInput(emptyRes, "")
		require.NoError(t, err)
		gotEmptyRes, err := EncodeResource(emptyRes, "")
		require.NoError(t, err)
		require.Equal(t, wantEmptyRes, gotEmptyRes.AppenderMap())
		require.Empty(t, gotEmptyRes.ServiceName)
		require.Empty(t, gotEmptyRes.SearchContext.Entries)

		emptyScope := pcommon.NewInstrumentationScope()
		wantEmptyScope, err := ScopeInput(emptyScope, "")
		require.NoError(t, err)
		gotEmptyScope, err := EncodeScope(emptyScope, "")
		require.NoError(t, err)
		require.Equal(t, wantEmptyScope, gotEmptyScope.AppenderMap())
		require.Empty(t, gotEmptyScope.SearchContext.Entries)
	})

	t.Run("datapoint_attributes", func(t *testing.T) {
		m := benchmarkDuplicateKeyAttributes(t)
		wantRaw, err := AttributeBytes(m)
		require.NoError(t, err)
		wantIDs, err := AttributeIdentities(m)
		require.NoError(t, err)
		parts := make([]string, len(wantIDs))
		for i, id := range wantIDs {
			parts[i] = FormatUUID(id)
		}
		wantKey := strings.Join(parts, ",")

		gotRaw, gotKey, entries, err := EncodeDatapointAttributes(m, nil)
		require.NoError(t, err)
		require.Equal(t, wantRaw, gotRaw)
		require.Equal(t, wantKey, gotKey)
		assertEntriesMatchReference(t, "datapoint", "attributes", wantRaw, entries, false)

		emptyRaw, emptyKey, emptyEntries, err := EncodeDatapointAttributes(pcommon.NewMap(), nil)
		require.NoError(t, err)
		require.Equal(t, emptyObjectVariant(), emptyRaw)
		require.Empty(t, emptyKey)
		require.Empty(t, emptyEntries)
	})
}

func TestEncodeBatchWriteIntoDuckDB(t *testing.T) {
	db := openSearchTestDB(t)
	ctx := context.Background()
	sqlConn, err := db.Conn(ctx)
	require.NoError(t, err)
	defer sqlConn.Close()

	res := pcommon.NewResource()
	res.Attributes().PutStr("service.name", "payments-api")
	res.Attributes().PutStr("service.namespace", "prod")
	res.Attributes().PutStr("html<>&key", "val\u2028\u2029")
	preparedRes, err := EncodeResource(res, "https://opentelemetry.io/schemas/1.27.0")
	require.NoError(t, err)

	scope := pcommon.NewInstrumentationScope()
	scope.SetName("payments.tracer")
	scope.SetVersion("2.0.0")
	scope.Attributes().PutStr("scope.attr", "ok")
	preparedScope, err := EncodeScope(scope, "")
	require.NoError(t, err)

	spanAttrs := pcommon.NewMap()
	spanAttrs.PutStr("http.request.method", "POST")
	spanAttrs.PutBool("retry", true)
	spanAttrs.PutDouble("latency", -0.0)
	spanAttrs.PutEmpty("note")
	spanAttrs.PutEmptyBytes("raw").FromRaw([]byte{0x00, 0xff, 0xfe})
	nested := spanAttrs.PutEmptyMap("nested")
	nested.PutStr("deep", "findme")
	_, spanEntries, err := EncodeAttributes("attributes", spanAttrs, nil)
	require.NoError(t, err)

	logBody := pcommon.NewValueMap()
	logBody.Map().PutStr("message", "charge settled successfully")
	logBody.Map().PutInt("amount_cents", 4200)
	_, bodyEntries, err := EncodeValue("body", logBody, nil)
	require.NoError(t, err)

	var b searchindex.Batch
	resRef, scopeRef := b.RegisterContexts(preparedRes.SearchContext, preparedScope.SearchContext)

	const traceHex = "a0000000000040008000000000000001"
	const spanHex = "0000000000000001"
	rootKey := traceHex + ":" + spanHex
	sp := searchindex.Object{
		Ref:         "span:span:" + rootKey,
		Signal:      "span",
		Owner:       "span",
		RootKey:     rootKey,
		RecordKey:   rootKey,
		ResourceRef: resRef,
		ScopeRef:    scopeRef,
		Entries:     spanEntries,
	}
	sp.AddStringField("name", "POST /charge")
	sp.AddStringField("traceId", traceHex)
	sp.AddStringField("spanId", spanHex)
	b.Add(sp)

	const logID = "b0000000-0000-4000-8000-000000000001"
	lg := searchindex.Object{
		Ref:         "log:log:" + logID,
		Signal:      "log",
		Owner:       "log",
		RootKey:     logID,
		RecordKey:   logID,
		ResourceRef: resRef,
		ScopeRef:    scopeRef,
		Entries:     bodyEntries,
	}
	lg.AddStringField("severityText", "INFO")
	lg.AddStringField("severityNumber", "9")
	b.Add(lg)

	require.NoError(t, sqlConn.Raw(func(raw any) error {
		return b.Write(ctx, raw.(driver.Conn))
	}))

	// Check search_services, search_paths, search_values, search_postings, search_token_postings.
	var svcName, svcNS string
	require.NoError(t, db.QueryRowContext(ctx, `select name, namespace from search_services`).Scan(&svcName, &svcNS))
	require.Equal(t, "payments-api", svcName)
	require.Equal(t, "prod", svcNS)

	var pathCount, valueCount, postingCount, tokenCount int
	require.NoError(t, db.QueryRowContext(ctx, `select count(*) from search_paths`).Scan(&pathCount))
	require.NoError(t, db.QueryRowContext(ctx, `select count(*) from search_values`).Scan(&valueCount))
	require.NoError(t, db.QueryRowContext(ctx, `select count(*) from search_postings`).Scan(&postingCount))
	require.NoError(t, db.QueryRowContext(ctx, `select count(*) from search_token_postings`).Scan(&tokenCount))
	require.Greater(t, pathCount, 0)
	require.Greater(t, valueCount, 0)
	require.Greater(t, postingCount, 0)
	require.Greater(t, tokenCount, 0)

	// Verify HTML-escaped key identity matches encoding/json.
	wantHTMLPathID := searchindex.Digest("resource", `["attributes","html\u003c\u003e\u0026key"]`, "string")
	var htmlHits int
	require.NoError(t, db.QueryRowContext(ctx, `select count(*) from search_paths where identity = ?`, wantHTMLPathID).Scan(&htmlHits))
	require.Equal(t, 1, htmlHits)

	// Verify nested value and log body tokens landed.
	for _, tok := range []string{"findme", "settled", "payments"} {
		var hits int
		require.NoError(t, db.QueryRowContext(ctx, `select count(*) from search_tokens where token = ?`, tok).Scan(&hits))
		require.Equal(t, 1, hits, "expected token %q", tok)
	}
}

func TestInvalidUTF8AndMetadataSizeRejection(t *testing.T) {
	badStr := string([]byte{0xff, 0xfe, 0x80})

	badKeyMap := pcommon.NewMap()
	badKeyMap.PutStr(badStr, "ok")

	badValMap := pcommon.NewMap()
	badValMap.PutStr("ok", badStr)

	_, err := AttributeBytes(badKeyMap)
	require.ErrorIs(t, err, ErrInvalidUTF8)
	_, err = AttributeBytes(badValMap)
	require.ErrorIs(t, err, ErrInvalidUTF8)

	_, _, err = EncodeAttributes("attributes", badKeyMap, nil)
	require.ErrorIs(t, err, ErrInvalidUTF8)
	_, _, err = EncodeAttributes("attributes", badValMap, nil)
	require.ErrorIs(t, err, ErrInvalidUTF8)

	_, _, err = EncodeValue("body", pcommon.NewValueStr(badStr), nil)
	require.ErrorIs(t, err, ErrInvalidUTF8)

	res := pcommon.NewResource()
	_, err = EncodeResource(res, badStr)
	require.ErrorIs(t, err, ErrInvalidUTF8)
	res.Attributes().PutStr("k", badStr)
	_, err = EncodeResource(res, "")
	require.ErrorIs(t, err, ErrInvalidUTF8)

	sc := pcommon.NewInstrumentationScope()
	sc.SetName(badStr)
	_, err = EncodeScope(sc, "")
	require.ErrorIs(t, err, ErrInvalidUTF8)
	sc.SetName("ok")
	sc.SetVersion(badStr)
	_, err = EncodeScope(sc, "")
	require.ErrorIs(t, err, ErrInvalidUTF8)
	sc.SetVersion("1.0")
	_, err = EncodeScope(sc, badStr)
	require.ErrorIs(t, err, ErrInvalidUTF8)

	_, _, _, err = EncodeDatapointAttributes(badValMap, nil)
	require.ErrorIs(t, err, ErrInvalidUTF8)

	// Metadata >128 MiB rejected without allocating 128 MiB of key strings.
	var enc variantEncoder
	enc.dictKeys = []string{"a"}
	enc.totalDictSize = variantMetadataMaxSize
	_, err = enc.finish()
	require.Error(t, err)
	require.Contains(t, err.Error(), "metadata size too large")
}

func TestEncodeFusedConcurrentRace(t *testing.T) {
	flat := benchmarkFlatSpanAttributes()
	nested := benchmarkNestedGenAIAttributes()
	dups := benchmarkDuplicateKeyAttributes(t)
	body := benchmarkNestedBodyValue()

	wantFlat, err := AttributeBytes(flat)
	require.NoError(t, err)
	wantNested, err := AttributeBytes(nested)
	require.NoError(t, err)
	wantDups, err := AttributeBytes(dups)
	require.NoError(t, err)
	wantBody, err := ValueBytes(body)
	require.NoError(t, err)

	const workers = 12
	const iters = 100
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for w := range workers {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			var entries []searchindex.Entry
			for i := range iters {
				entries = entries[:0]
				switch (worker + i) % 4 {
				case 0:
					raw, _, err := EncodeAttributes("attributes", flat, entries)
					if err != nil || !bytes.Equal(raw, wantFlat) {
						errs <- fmt.Errorf("flat mismatch: err=%v", err)
						return
					}
				case 1:
					raw, _, err := EncodeAttributes("attributes", nested, entries)
					if err != nil || !bytes.Equal(raw, wantNested) {
						errs <- fmt.Errorf("nested mismatch: err=%v", err)
						return
					}
				case 2:
					raw, _, _, err := EncodeDatapointAttributes(dups, entries)
					if err != nil || !bytes.Equal(raw, wantDups) {
						errs <- fmt.Errorf("dups mismatch: err=%v", err)
						return
					}
				case 3:
					raw, _, err := EncodeValue("body", body, entries)
					if err != nil || !bytes.Equal(raw, wantBody) {
						errs <- fmt.Errorf("body mismatch: err=%v", err)
						return
					}
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
}

func TestVariantEncoderPoolResetsFusedScratch(t *testing.T) {
	enc := &variantEncoder{
		buf:       make([]byte, 8, 256),
		dict:      map[string]uint32{"a": 0},
		dictKeys:  []string{"a"},
		entries:   []variantMapEntry{{key: "a", value: pcommon.NewValueStr("v")}},
		fields:    []variantFieldEntry{{id: 0, offset: 0}},
		offsets:   []int{0},
		pathStack: []any{"attributes", "k"},
		digestBuf: []string{"map", "k"},
		attrIDs:   []duckdb.UUID{{1}},
	}
	enc.reset()
	require.Empty(t, enc.pathStack)
	require.Empty(t, enc.digestBuf)
	require.Empty(t, enc.attrIDs)
	require.Nil(t, enc.pathStack[:1][0])
	require.Empty(t, enc.digestBuf[:1][0])

	oversized := []*variantEncoder{
		{pathStack: make([]any, 0, maxPooledPathDepth+1)},
		{digestBuf: make([]string, 0, maxPooledDigestParts+1)},
		{attrIDs: make([]duckdb.UUID, 0, maxPooledEntries+1)},
	}
	for _, o := range oversized {
		putVariantEncoder(o)
	}
}

var searchEntriesBenchSink []searchindex.Entry

func BenchmarkEncodeAttributesFlatSpan(b *testing.B) {
	attrs := benchmarkFlatSpanAttributes()
	entries := make([]searchindex.Entry, 0, 32)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		raw, out, err := EncodeAttributes("attributes", attrs, entries[:0])
		if err != nil {
			b.Fatal(err)
		}
		variantBenchSink = raw
		searchEntriesBenchSink = out
		entries = out
	}
}

func BenchmarkEncodeAttributesNestedGenAI(b *testing.B) {
	attrs := benchmarkNestedGenAIAttributes()
	entries := make([]searchindex.Entry, 0, 128)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		raw, out, err := EncodeAttributes("attributes", attrs, entries[:0])
		if err != nil {
			b.Fatal(err)
		}
		variantBenchSink = raw
		searchEntriesBenchSink = out
		entries = out
	}
}

func BenchmarkEncodeValueNestedBody(b *testing.B) {
	val := benchmarkNestedBodyValue()
	entries := make([]searchindex.Entry, 0, 128)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		raw, out, err := EncodeValue("body", val, entries[:0])
		if err != nil {
			b.Fatal(err)
		}
		variantBenchSink = raw
		searchEntriesBenchSink = out
		entries = out
	}
}
