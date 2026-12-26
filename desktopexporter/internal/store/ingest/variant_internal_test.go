package ingest

import (
	"bytes"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/util"
	pv "github.com/apache/arrow-go/v18/parquet/variant"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
)

// referenceValueBytes uses a fresh arrow-go pv.Builder as an independent oracle
// for byte-for-byte parity tests.
func referenceValueBytes(t testing.TB, value pcommon.Value) []byte {
	t.Helper()
	var b pv.Builder
	require.NoError(t, referenceAppendValue(&b, value))
	v, err := b.Build()
	require.NoError(t, err)
	out := make([]byte, 0, len(v.Metadata().Bytes())+len(v.Bytes()))
	out = append(out, v.Metadata().Bytes()...)
	return append(out, v.Bytes()...)
}

func referenceAttributeBytes(t testing.TB, attributes pcommon.Map) []byte {
	t.Helper()
	var b pv.Builder
	require.NoError(t, referenceAppendMap(&b, attributes))
	v, err := b.Build()
	require.NoError(t, err)
	out := make([]byte, 0, len(v.Metadata().Bytes())+len(v.Bytes()))
	out = append(out, v.Metadata().Bytes()...)
	return append(out, v.Bytes()...)
}

func referenceAppendMap(b *pv.Builder, attributes pcommon.Map) error {
	start := b.Offset()
	latest := util.LastValues(attributes)
	keys := make([]string, 0, len(latest))
	for key := range latest {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	fields := make([]pv.FieldEntry, 0, len(keys))
	for _, key := range keys {
		fields = append(fields, b.NextField(start, key))
		if err := referenceAppendValue(b, latest[key]); err != nil {
			return err
		}
	}
	return b.FinishObject(start, fields)
}

func referenceAppendValue(b *pv.Builder, v pcommon.Value) error {
	switch v.Type() {
	case pcommon.ValueTypeEmpty:
		return b.AppendNull()
	case pcommon.ValueTypeStr:
		return b.AppendString(v.Str())
	case pcommon.ValueTypeInt:
		return b.AppendInt(v.Int())
	case pcommon.ValueTypeDouble:
		return b.AppendFloat64(v.Double())
	case pcommon.ValueTypeBool:
		return b.AppendBool(v.Bool())
	case pcommon.ValueTypeBytes:
		return b.AppendBinary(v.Bytes().AsRaw())
	case pcommon.ValueTypeMap:
		return referenceAppendMap(b, v.Map())
	case pcommon.ValueTypeSlice:
		start := b.Offset()
		offsets := make([]int, 0, v.Slice().Len())
		for _, child := range v.Slice().All() {
			offsets = append(offsets, b.NextElement(start))
			if err := referenceAppendValue(b, child); err != nil {
				return err
			}
		}
		return b.FinishArray(start, offsets)
	default:
		return fmt.Errorf("unsupported OpenTelemetry value kind %d", v.Type())
	}
}

func decodeVariantBlob(t *testing.T, blob []byte) pv.Value {
	t.Helper()
	meta, err := pv.NewMetadata(blob)
	require.NoError(t, err)
	val, err := pv.New(blob[:meta.SizeBytes()], blob[meta.SizeBytes():])
	require.NoError(t, err)
	return val
}

func TestVariantBytesOwnBuilderAndPdataStorage(t *testing.T) {
	v := pcommon.NewValueMap()
	v.Map().PutEmptyBytes("bytes").FromRaw([]byte{0, 255, 128})
	v.Map().PutEmptySlice("array").AppendEmpty().SetInt(9007199254740993)

	var enc variantEncoder
	require.NoError(t, enc.appendValue(v))
	first, err := enc.finish()
	require.NoError(t, err)
	wantFirst := bytes.Clone(first)

	v.Map().Clear()
	enc.reset()

	secondVal := pcommon.NewValueStr("a different value overwrites reused encoder storage")
	require.NoError(t, enc.appendValue(secondVal))
	second, err := enc.finish()
	require.NoError(t, err)

	require.Equal(t, wantFirst, first)
	require.Equal(t, referenceValueBytes(t, secondVal), second)
	decoded := decodeVariantBlob(t, second)
	require.Equal(t, pv.String, decoded.Type())
	require.Equal(t, secondVal.Str(), decoded.Value())
}

func TestVariantEncodingMatchesReferenceBuilder(t *testing.T) {
	scalars := []struct {
		name  string
		build func() pcommon.Value
	}{
		{"empty", func() pcommon.Value { return pcommon.NewValueEmpty() }},
		{"bool_true", func() pcommon.Value { return pcommon.NewValueBool(true) }},
		{"bool_false", func() pcommon.Value { return pcommon.NewValueBool(false) }},
		{"int_min64", func() pcommon.Value { return pcommon.NewValueInt(math.MinInt64) }},
		{"int_min32_minus1", func() pcommon.Value { return pcommon.NewValueInt(math.MinInt32 - 1) }},
		{"int_min32", func() pcommon.Value { return pcommon.NewValueInt(math.MinInt32) }},
		{"int_min16_minus1", func() pcommon.Value { return pcommon.NewValueInt(math.MinInt16 - 1) }},
		{"int_min16", func() pcommon.Value { return pcommon.NewValueInt(math.MinInt16) }},
		{"int_min8_minus1", func() pcommon.Value { return pcommon.NewValueInt(math.MinInt8 - 1) }},
		{"int_min8", func() pcommon.Value { return pcommon.NewValueInt(math.MinInt8) }},
		{"int_zero", func() pcommon.Value { return pcommon.NewValueInt(0) }},
		{"int_max8", func() pcommon.Value { return pcommon.NewValueInt(math.MaxInt8) }},
		{"int_max8_plus1", func() pcommon.Value { return pcommon.NewValueInt(math.MaxInt8 + 1) }},
		{"int_max16", func() pcommon.Value { return pcommon.NewValueInt(math.MaxInt16) }},
		{"int_max16_plus1", func() pcommon.Value { return pcommon.NewValueInt(math.MaxInt16 + 1) }},
		{"int_max32", func() pcommon.Value { return pcommon.NewValueInt(math.MaxInt32) }},
		{"int_max32_plus1", func() pcommon.Value { return pcommon.NewValueInt(math.MaxInt32 + 1) }},
		{"int_max64", func() pcommon.Value { return pcommon.NewValueInt(math.MaxInt64) }},
		{"double_neg_zero", func() pcommon.Value { return pcommon.NewValueDouble(math.Copysign(0, -1)) }},
		{"double_inf", func() pcommon.Value { return pcommon.NewValueDouble(math.Inf(1)) }},
		{"double_neg_inf", func() pcommon.Value { return pcommon.NewValueDouble(math.Inf(-1)) }},
		{"double_nan_payload", func() pcommon.Value { return pcommon.NewValueDouble(math.Float64frombits(0x7ff8000000000042)) }},
		{"str_empty", func() pcommon.Value { return pcommon.NewValueStr("") }},
		{"str_short_boundary", func() pcommon.Value { return pcommon.NewValueStr(strings.Repeat("a", 63)) }},
		{"str_long_boundary", func() pcommon.Value { return pcommon.NewValueStr(strings.Repeat("b", 64)) }},
		{"str_unicode", func() pcommon.Value { return pcommon.NewValueStr("quote\"/雪/🚀") }},
		{"bytes_empty", func() pcommon.Value { return pcommon.NewValueBytes() }},
		{"bytes_raw", func() pcommon.Value {
			v := pcommon.NewValueBytes()
			v.Bytes().FromRaw([]byte{0x00, 0x7f, 0x80, 0xff})
			return v
		}},
		{"empty_map", func() pcommon.Value { return pcommon.NewValueMap() }},
		{"empty_slice", func() pcommon.Value { return pcommon.NewValueSlice() }},
	}

	var reused variantEncoder
	for _, tc := range scalars {
		t.Run("value/"+tc.name, func(t *testing.T) {
			v := tc.build()
			want := referenceValueBytes(t, v)

			got, err := ValueBytes(v)
			require.NoError(t, err)
			require.Equal(t, want, got)
			_ = decodeVariantBlob(t, got)

			require.NoError(t, reused.appendValue(v))
			gotReused, err := reused.finish()
			require.NoError(t, err)
			reused.reset()
			require.Equal(t, want, gotReused)
		})
	}

	// Build complex maps including empty, sorted, unsorted, duplicate keys, deep
	// alternating maps-in-slices-in-maps, and large >255 field/element containers.
	emptyMap := pcommon.NewMap()

	sortedMap := pcommon.NewMap()
	sortedMap.PutStr("a", "first")
	sortedMap.PutInt("b", 2)
	sortedMap.PutBool("c", true)

	deepMap := pcommon.NewMap()
	cur := deepMap
	for depth := range 10 {
		cur.PutStr(fmt.Sprintf("z_before_%d", depth), fmt.Sprintf("val_%d", depth))
		cur.PutInt("a_depth", int64(depth))
		arr := cur.PutEmptySlice("m_branch")
		arr.AppendEmpty().SetStr(fmt.Sprintf("item_%d", depth))
		sibMap := arr.AppendEmpty().SetEmptyMap()
		sibMap.PutStr("shared_key", "sibling")
		sibMap.PutInt("depth", int64(depth))
		innerArr := arr.AppendEmpty().SetEmptySlice()
		innerArr.AppendEmpty().SetInt(int64(depth * 10))
		next := innerArr.AppendEmpty().SetEmptyMap()
		cur.PutBool("b_flag", depth%2 == 0)
		cur = next
	}
	cur.PutStr("leaf", "done")

	wideMap := pcommon.NewMap()
	for i := range 300 {
		wideMap.PutStr(fmt.Sprintf("k_%03d", 299-i), fmt.Sprintf("value_%03d", i))
	}
	wideSlice := wideMap.PutEmptySlice("wide_array")
	for i := range 300 {
		wideSlice.AppendEmpty().SetInt(int64(i))
	}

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

	maps := []struct {
		name string
		m    pcommon.Map
	}{
		{"empty_map", emptyMap},
		{"already_sorted", sortedMap},
		{"flat_span", benchmarkFlatSpanAttributes()},
		{"nested_genai", benchmarkNestedGenAIAttributes()},
		{"duplicate_keys", benchmarkDuplicateKeyAttributes(t)},
		{"nested_duplicate_keys", nestedDupMap},
		{"deep_nested", deepMap},
		{"wide_object_and_array", wideMap},
	}

	for _, tc := range maps {
		t.Run("attrs/"+tc.name, func(t *testing.T) {
			want := referenceAttributeBytes(t, tc.m)

			got, err := AttributeBytes(tc.m)
			require.NoError(t, err)
			require.Equal(t, want, got)
			_ = decodeVariantBlob(t, got)

			// Exercise ValueBytes on the same map wrapped as a ValueTypeMap.
			val := pcommon.NewValueMap()
			tc.m.CopyTo(val.Map())
			gotVal, err := ValueBytes(val)
			require.NoError(t, err)
			require.Equal(t, referenceValueBytes(t, val), gotVal)

			// Exercise direct sequential reuse on the same encoder instance to prove
			// metadata totalDictSize, dict, and scratch stacks reset cleanly.
			require.NoError(t, reused.appendMap(tc.m))
			gotReused, err := reused.finish()
			require.NoError(t, err)
			reused.reset()
			require.Equal(t, want, gotReused)
		})
	}
}

func TestVariantEncoderPoolCapsOversizedBuffers(t *testing.T) {
	t.Run("resets_normal_encoder", func(t *testing.T) {
		enc := &variantEncoder{
			buf:           make([]byte, 12, 256),
			dict:          map[string]uint32{"a": 0},
			dictKeys:      []string{"a"},
			totalDictSize: 1,
			entries:       []variantMapEntry{{key: "a", value: pcommon.NewValueStr("v")}},
			fields:        []variantFieldEntry{{id: 0, offset: 0}},
			offsets:       []int{0},
		}
		enc.reset()
		require.Empty(t, enc.buf)
		require.Empty(t, enc.dict)
		require.Empty(t, enc.dictKeys)
		require.Zero(t, enc.totalDictSize)
		require.Empty(t, enc.entries)
		require.Empty(t, enc.fields)
		require.Empty(t, enc.offsets)
		// Backing array slots must be zeroed so pdata strings/values are not pinned.
		rawEntries := enc.entries[:1]
		require.Empty(t, rawEntries[0].key)
		require.Equal(t, pcommon.Value{}, rawEntries[0].value)
		rawKeys := enc.dictKeys[:1]
		require.Empty(t, rawKeys[0])
	})

	t.Run("drops_oversized_encoder", func(t *testing.T) {
		// Force each cap individually; putVariantEncoder must discard without panic.
		oversized := []*variantEncoder{
			{buf: make([]byte, 0, maxPooledBufCap+1)},
			{dictKeys: make([]string, 0, maxPooledDictKeys+1)},
			{entries: make([]variantMapEntry, 0, maxPooledEntries+1)},
			{fields: make([]variantFieldEntry, 0, maxPooledFields+1)},
			{offsets: make([]int, 0, maxPooledOffsets+1)},
		}
		for _, enc := range oversized {
			putVariantEncoder(enc)
		}
		// Encoding a >64KB payload succeeds and returns exact reference bytes.
		big := pcommon.NewMap()
		big.PutStr("payload", strings.Repeat("x", maxPooledBufCap+1024))
		got, err := AttributeBytes(big)
		require.NoError(t, err)
		require.Equal(t, referenceAttributeBytes(t, big), got)
	})
}

func TestVariantBytesConcurrentRace(t *testing.T) {
	flat := benchmarkFlatSpanAttributes()
	nested := benchmarkNestedGenAIAttributes()
	dups := benchmarkDuplicateKeyAttributes(t)
	empty := pcommon.NewMap()
	body := benchmarkNestedBodyValue()

	wantFlat := referenceAttributeBytes(t, flat)
	wantNested := referenceAttributeBytes(t, nested)
	wantDups := referenceAttributeBytes(t, dups)
	wantEmpty := referenceAttributeBytes(t, empty)
	wantBody := referenceValueBytes(t, body)

	const workers = 16
	const iters = 150
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for w := range workers {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := range iters {
				switch (worker + i) % 5 {
				case 0:
					got, err := AttributeBytes(flat)
					if err != nil || !bytes.Equal(got, wantFlat) {
						errs <- fmt.Errorf("flat mismatch: err=%v", err)
						return
					}
				case 1:
					got, err := AttributeBytes(nested)
					if err != nil || !bytes.Equal(got, wantNested) {
						errs <- fmt.Errorf("nested mismatch: err=%v", err)
						return
					}
				case 2:
					got, err := AttributeBytes(dups)
					if err != nil || !bytes.Equal(got, wantDups) {
						errs <- fmt.Errorf("dups mismatch: err=%v", err)
						return
					}
				case 3:
					got, err := AttributeBytes(empty)
					if err != nil || !bytes.Equal(got, wantEmpty) {
						errs <- fmt.Errorf("empty mismatch: err=%v", err)
						return
					}
				case 4:
					got, err := ValueBytes(body)
					if err != nil || !bytes.Equal(got, wantBody) {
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

var variantBenchSink []byte

func benchmarkFlatSpanAttributes() pcommon.Map {
	m := pcommon.NewMap()
	m.PutStr("http.request.method", "POST")
	m.PutStr("url.scheme", "https")
	m.PutStr("url.path", "/api/v2/checkout/orders/confirm")
	m.PutStr("url.full", "https://checkout.internal.example.com/api/v2/checkout/orders/confirm?currency=CAD&region=ca-central-1")
	m.PutInt("http.response.status_code", 200)
	m.PutInt("http.request.body.size", 4096)
	m.PutInt("http.response.body.size", 18432)
	m.PutStr("network.protocol.version", "1.1")
	m.PutStr("server.address", "checkout.internal.example.com")
	m.PutInt("server.port", 443)
	m.PutStr("user_agent.original", "otel-desktop-viewer-bench/1.0 (Macintosh; arm64)")
	m.PutDouble("checkout.latency_ratio", 0.425)
	m.PutBool("checkout.retry", false)
	m.PutStr("rpc.system", "http")
	m.PutEmptyBytes("trace.fingerprint").FromRaw([]byte{0xde, 0xad, 0xbe, 0xef, 0x01, 0x02, 0x03, 0x04})
	return m
}

func benchmarkNestedGenAIAttributes() pcommon.Map {
	m := pcommon.NewMap()
	m.PutStr("gen_ai.system", "anthropic")
	m.PutStr("gen_ai.request.model", "claude-sonnet-4-6")
	m.PutInt("gen_ai.usage.input_tokens", 12840)
	m.PutInt("gen_ai.usage.output_tokens", 1620)
	m.PutDouble("gen_ai.request.temperature", 0.2)
	m.PutBool("gen_ai.response.cached", true)

	msgs := m.PutEmptySlice("gen_ai.input.messages")
	for i := range 4 {
		msg := msgs.AppendEmpty().SetEmptyMap()
		if i%2 == 0 {
			msg.PutStr("role", "user")
		} else {
			msg.PutStr("role", "assistant")
		}
		parts := msg.PutEmptySlice("parts")
		textPart := parts.AppendEmpty().SetEmptyMap()
		textPart.PutStr("type", "text")
		textPart.PutStr("content", fmt.Sprintf("Message %d: %s", i, strings.Repeat("telemetry context ", 6)))
		if i == 1 {
			toolPart := parts.AppendEmpty().SetEmptyMap()
			toolPart.PutStr("type", "tool_call")
			toolPart.PutStr("id", "call_01")
			toolPart.PutStr("name", "search_spans")
			args := toolPart.PutEmptyMap("arguments")
			args.PutStr("service", "checkout")
			args.PutInt("limit", 50)
			tags := args.PutEmptySlice("tags")
			tags.AppendEmpty().SetStr("http")
			tags.AppendEmpty().SetStr("error")
		}
	}

	meta := m.PutEmptyMap("gen_ai.response.metadata")
	meta.PutStr("stop_reason", "end_turn")
	meta.PutInt("latency_ms", 842)
	meta.PutEmpty("optional_note")
	return m
}

func benchmarkDuplicateKeyAttributes(tb testing.TB) pcommon.Map {
	tb.Helper()
	raw := []byte(`{"resourceLogs":[{"resource":{"attributes":[
		{"key":"service.name","value":{"stringValue":"old-service"}},
		{"key":"http.status_code","value":{"intValue":"500"}},
		{"key":"env","value":{"stringValue":"staging"}},
		{"key":"service.name","value":{"stringValue":"checkout"}},
		{"key":"region","value":{"stringValue":"ca-central-1"}},
		{"key":"http.status_code","value":{"intValue":"200"}},
		{"key":"nested","value":{"kvlistValue":{"values":[
			{"key":"attempt","value":{"intValue":"1"}},
			{"key":"ok","value":{"boolValue":false}},
			{"key":"attempt","value":{"intValue":"2"}},
			{"key":"ok","value":{"boolValue":true}}
		]}}},
		{"key":"env","value":{"stringValue":"prod"}}
	]}}]}`)
	logs, err := (&plog.JSONUnmarshaler{}).UnmarshalLogs(raw)
	require.NoError(tb, err)
	return logs.ResourceLogs().At(0).Resource().Attributes()
}

func benchmarkNestedBodyValue() pcommon.Value {
	v := pcommon.NewValueMap()
	benchmarkNestedGenAIAttributes().CopyTo(v.Map())
	return v
}

func BenchmarkAttributeBytesFlatSpan(b *testing.B) {
	attrs := benchmarkFlatSpanAttributes()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		out, err := AttributeBytes(attrs)
		if err != nil {
			b.Fatal(err)
		}
		variantBenchSink = out
	}
}

func BenchmarkAttributeBytesNestedGenAI(b *testing.B) {
	attrs := benchmarkNestedGenAIAttributes()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		out, err := AttributeBytes(attrs)
		if err != nil {
			b.Fatal(err)
		}
		variantBenchSink = out
	}
}

func BenchmarkAttributeBytesDuplicateKeys(b *testing.B) {
	attrs := benchmarkDuplicateKeyAttributes(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		out, err := AttributeBytes(attrs)
		if err != nil {
			b.Fatal(err)
		}
		variantBenchSink = out
	}
}

func BenchmarkValueBytesNestedBody(b *testing.B) {
	val := benchmarkNestedBodyValue()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		out, err := ValueBytes(val)
		if err != nil {
			b.Fatal(err)
		}
		variantBenchSink = out
	}
}
