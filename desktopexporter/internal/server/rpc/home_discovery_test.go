package rpc

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/apache/arrow-go/v18/arrow/array"
	parquetvariant "github.com/apache/arrow-go/v18/parquet/variant"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.uber.org/zap/zaptest"
)

func homePage(t *testing.T, h *Handler, options map[string]any) *homeValuePage {
	t.Helper()
	options["kind"] = "home-values"
	result, err := h.Handle(t.Context(), createRequest("discoverTelemetry", map[string]any{"options": options}))
	require.NoError(t, err)
	return result.(*homeValuePage)
}

func TestHomeDiscoveryGlobalPageAndExactReference(t *testing.T) {
	h := setupHandler(t)
	h.logger = zaptest.NewLogger(t)
	data := ptrace.NewTraces()
	scope := data.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty()
	for i := range 64 {
		span := scope.Spans().AppendEmpty()
		span.SetTraceID(pcommon.TraceID{15: 1})
		span.SetSpanID(pcommon.SpanID{7: byte(i + 1)})
		span.SetStartTimestamp(100)
		span.SetEndTimestamp(101)
		span.Attributes().PutInt("value", int64(i))
	}
	sealedTraces := redactiontest.SealTraces(t, data)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(t.Context(), conn, sealedTraces)
		return err
	}))
	options := map[string]any{"ownerType": "span", "key": "value", "valueKind": "int64", "limit": 25, "sortBy": "name", "sortDirection": "asc"}
	page := homePage(t, h, options)
	require.Len(t, page.Values, 25)
	require.EqualValues(t, 64, page.Total)
	require.EqualValues(t, 64, page.Denominator)
	require.True(t, page.Truncated)
	require.Equal(t, "0", page.Values[0].Preview)
	require.Equal(t, "1", page.Values[1].Preview)
	require.Equal(t, "10", page.Values[2].Preview) // Full name collation, not numeric sort.
	first := page.Values[0].Identity
	require.True(t, strings.HasPrefix(first, "home:"))
	require.Equal(t, first, homePage(t, h, options).Values[0].Identity)
	options["offset"] = 25
	second := homePage(t, h, options)
	require.Len(t, second.Values, 25)
	for _, a := range page.Values {
		for _, b := range second.Values {
			require.NotEqual(t, a.Identity, b.Identity)
		}
	}
	options["offset"] = 50
	last := homePage(t, h, options)
	require.Len(t, last.Values, 14)
	require.False(t, last.Truncated)
	options["offset"] = 100
	require.Empty(t, homePage(t, h, options).Values)

	// Copy resolves the retained received value after its source was removed.
	require.NoError(t, h.store.WithDBRead(func(db *sql.DB) error { _, err := db.ExecContext(t.Context(), "delete from spans"); return err }))
	resolve := map[string]any{"kind": "home-value", "valueRef": page.Values[0].ValueRef}
	exact, err := h.Handle(t.Context(), createRequest("discoverTelemetry", map[string]any{"options": resolve}))
	require.NoError(t, err)
	require.Equal(t, map[string]string{"identity": `{"kind":"int64","value":"0"}`}, exact)
	wire, err := json.Marshal(map[string]any{"options": map[string]any{"kind": "home-value", "valueRef": first}})
	require.NoError(t, err)
	resolved := readArrowDataset(t, h, "discoverTelemetry", string(wire))
	require.Equal(t, `{"kind":"int64","value":"0"}`, resolved.Column(1).(*array.String).Value(0))
	_, err = setupHandler(t).homeValueArrow(t.Context(), discoveryOptions{Kind: "home-value", ValueRef: first})
	require.Error(t, err)
	require.Contains(t, err.Error(), "refresh and select it again")
}

func TestHomeDiscoveryCrossSignalCountsAndBoundedOutput(t *testing.T) {
	h := setupHandler(t)
	h.logger = zaptest.NewLogger(t)
	ctx := context.Background()
	traces, logData, metricData := buildTestTraces(), buildTestLogs(), buildTestMetrics()
	for _, resource := range []pcommon.Resource{traces.ResourceSpans().At(0).Resource(), logData.ResourceLogs().At(0).Resource(), metricData.ResourceMetrics().At(0).Resource()} {
		resource.Attributes().PutStr("service.name", "shared")
		require.NoError(t, resource.Attributes().PutEmpty("deep").FromRaw(map[string]any{"full": strings.Repeat("exact value 雪 ", 3000), "int": int64(9007199254740993)}))
	}
	sealedTraces := redactiontest.SealTraces(t, traces)
	sealedLogs := redactiontest.SealLogs(t, logData)
	sealedMetrics := redactiontest.SealMetrics(t, metricData)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		if _, err := spans.IngestReport(ctx, conn, sealedTraces); err != nil {
			return err
		}
		if _, err := logs.IngestReport(ctx, conn, sealedLogs); err != nil {
			return err
		}
		_, err := metrics.IngestReport(ctx, conn, sealedMetrics)
		return err
	}))
	options := map[string]any{"ownerType": "resource", "key": "deep", "valueKind": "map", "serviceName": "shared"}
	page := homePage(t, h, options)
	require.Len(t, page.Values, 1)
	item := page.Values[0]
	require.Positive(t, item.Counts.Traces)
	require.Positive(t, item.Counts.Logs)
	require.Positive(t, item.Counts.Metrics)
	require.Equal(t, page.Denominators, item.Counts)
	require.Equal(t, page.Denominator, item.Count)
	require.Equal(t, float64(1), item.RelativeFrequency)
	require.Len(t, item.FoundOn, 3)
	wire, err := json.Marshal(page)
	require.NoError(t, err)
	require.Less(t, len(wire), 3000)
	require.NotContains(t, string(wire), strings.Repeat("exact value", 2))
	options["queries"] = map[string]any{"logs": false, "metrics": false}
	filtered := homePage(t, h, options)
	require.EqualValues(t, 0, filtered.Denominators.Logs)
	require.EqualValues(t, 0, filtered.Denominators.Metrics)
	require.Equal(t, item.ColorHash, filtered.Values[0].ColorHash)
	options["term"] = "NOT IN PREVIEW"
	require.Empty(t, homePage(t, h, options).Values)
	options["term"] = "9007199254740993" // Exact full content is searchable even when omitted from preview.
	require.Len(t, homePage(t, h, options).Values, 1)
}

func TestHomeDiscoveryCanonicalNaNsAndReceivedRepresentative(t *testing.T) {
	h := setupHandler(t)
	h.logger = zaptest.NewLogger(t)
	data := ptrace.NewTraces()
	scope := data.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty()
	for i, value := range []float64{math.Float64frombits(0x7ff8000000000001), math.Float64frombits(0x7ff8000000000002), math.Copysign(0, -1), 0, math.Inf(1), math.Inf(-1)} {
		span := scope.Spans().AppendEmpty()
		span.SetTraceID(pcommon.TraceID{15: 1})
		span.SetSpanID(pcommon.SpanID{7: byte(i + 1)})
		span.SetStartTimestamp(100)
		span.SetEndTimestamp(101)
		span.Attributes().PutDouble("number", value)
	}
	sealedTraces := redactiontest.SealTraces(t, data)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(t.Context(), conn, sealedTraces)
		return err
	}))
	page := homePage(t, h, map[string]any{"ownerType": "span", "key": "number", "sortBy": "frequency", "sortDirection": "desc"})
	require.Len(t, page.Values, 5)
	require.EqualValues(t, 2, page.Values[0].Count)
	var entry *homeReference
	require.NoError(t, h.store.WithDBRead(func(db *sql.DB) error {
		var err error
		entry, err = h.homeValues.resolve(db, page.Values[0].Identity)
		return err
	}))
	require.Contains(t, entry.key.identity, "7ff8000000000000")
	native, err := parquetvariant.New(entry.metadata, entry.value)
	require.NoError(t, err)
	require.Equal(t, uint64(0x7ff8000000000001), math.Float64bits(native.Value().(float64)))
	result, err := h.homeValueArrow(t.Context(), discoveryOptions{Kind: "home-value", ValueRef: page.Values[0].Identity})
	require.NoError(t, err)
	result.Close()
}

func TestHomeDiscoverySummaryAndCancellation(t *testing.T) {
	h := setupHandler(t)
	data := buildTestTraces()
	data.ResourceSpans().At(0).ScopeSpans().At(0).Spans().At(0).Attributes().PutStr("http.method", "GET")
	sealedTraces := redactiontest.SealTraces(t, data)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(t.Context(), conn, sealedTraces)
		return err
	}))
	page := homePage(t, h, map[string]any{"ownerType": "span", "key": "http.method", "limit": 0})
	require.Empty(t, page.Values)
	require.Positive(t, page.Total)
	require.Positive(t, page.Denominator)
	require.Empty(t, h.homeValues.byRef)
	excluded := homePage(t, h, map[string]any{"ownerType": "span", "key": "http.method", "queries": map[string]any{"traces": false, "logs": false, "metrics": false}})
	require.Empty(t, excluded.Values)
	require.Zero(t, excluded.Total)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := h.Handle(ctx, createRequest("discoverTelemetry", map[string]any{"options": map[string]any{"kind": "home-values", "ownerType": "span", "key": "http.method"}}))
	require.ErrorIs(t, err, ErrRequestCanceled)
}

func TestHomeReferenceEvictionNeverReusesTokens(t *testing.T) {
	var cache homeValueReferences
	db := new(sql.DB)
	first, _, err := cache.retain(db, "same", []byte{1}, []byte{2})
	require.NoError(t, err)
	for i := range homeReferenceEntries {
		_, _, err = cache.retain(db, strconv.Itoa(i), []byte{1}, []byte{2})
		require.NoError(t, err)
	}
	_, err = cache.resolve(db, first)
	require.Error(t, err)
	next, _, err := cache.retain(db, "same", []byte{1}, []byte{2})
	require.NoError(t, err)
	require.NotEqual(t, first, next)
}

func TestHomeReferenceSeparatesCanonicalRowsFromReceivedRepresentatives(t *testing.T) {
	var cache homeValueReferences
	db := new(sql.DB)
	first, nativeA, err := cache.retain(db, "canonical NaN", []byte{1}, []byte{2})
	require.NoError(t, err)
	next, nativeB, err := cache.retain(db, "canonical NaN", []byte{1}, []byte{3})
	require.NoError(t, err)
	require.Equal(t, first, next)
	require.NotEqual(t, nativeA, nativeB)
	resolved, err := cache.resolve(db, nativeB)
	require.NoError(t, err)
	require.Equal(t, []byte{3}, resolved.value)
	_, err = cache.resolve(new(sql.DB), nativeB)
	require.ErrorIs(t, err, ErrHomeValueUnavailable)
}

func TestHomeReferencePageProtectsCanonicalAndReceivedReferences(t *testing.T) {
	var cache homeValueReferences
	db := new(sql.DB)
	canonical, _, err := cache.retain(db, "canonical NaN", []byte{1}, []byte{2})
	require.NoError(t, err)
	for i := range homeReferenceEntries - 1 {
		_, _, err = cache.retain(db, strconv.Itoa(i), []byte{1}, []byte{2})
		require.NoError(t, err)
	}
	values := []homeReferenceValue{{"canonical NaN", []byte{1}, []byte{3}}}
	for i := range homeReferenceEntries {
		values = append(values, homeReferenceValue{fmt.Sprintf("new-%d", i), []byte{1}, []byte{2}})
	}
	refs, err := cache.retainPage(db, values)
	require.NoError(t, err)
	// The first row owns two entries: its canonical identity and exact representative.
	require.Len(t, refs, homeReferenceEntries-1)
	require.Equal(t, canonical, refs[0].identity)
	require.NotEqual(t, canonical, refs[0].value)
	for _, ref := range refs {
		_, err = cache.resolve(db, ref.identity)
		require.NoError(t, err)
		_, err = cache.resolve(db, ref.value)
		require.NoError(t, err)
	}
	received, err := cache.resolve(db, refs[0].value)
	require.NoError(t, err)
	require.Equal(t, []byte{3}, received.value)
	require.LessOrEqual(t, cache.bytes, homeReferenceBytes)
	require.LessOrEqual(t, cache.order.Len(), homeReferenceEntries)
}

func TestHomeDiscoveryByteBoundedPagesKeepEveryReturnedValueResolvable(t *testing.T) {
	h := setupHandler(t)
	data := ptrace.NewTraces()
	scope := data.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty()
	for i := range 25 {
		span := scope.Spans().AppendEmpty()
		span.SetTraceID(pcommon.TraceID{15: 1})
		span.SetSpanID(pcommon.SpanID{7: byte(i + 1)})
		span.SetStartTimestamp(100)
		span.SetEndTimestamp(101)
		span.Attributes().PutStr("value", fmt.Sprintf("%03d", i)+strings.Repeat("x", 1_500_000))
	}
	sealedTraces := redactiontest.SealTraces(t, data)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(t.Context(), conn, sealedTraces)
		return err
	}))
	options := map[string]any{"ownerType": "span", "key": "value", "valueKind": "string", "limit": 25, "sortBy": "name", "sortDirection": "asc"}
	// Rebuilding the first page must not repeat the original self-eviction failure.
	for range 2 {
		offset := 0
		for offset < 25 {
			options["offset"] = offset
			page := homePage(t, h, options)
			require.NotEmpty(t, page.Values)
			require.EqualValues(t, 25, page.Total)
			if offset == 0 {
				require.Less(t, len(page.Values), 25)
				require.True(t, page.Truncated)
			}
			require.NoError(t, h.store.WithDBRead(func(db *sql.DB) error {
				for i, value := range page.Values {
					for _, ref := range []string{value.Identity, value.ValueRef} {
						entry, err := h.homeValues.resolve(db, ref)
						require.NoError(t, err)
						native, err := parquetvariant.New(entry.metadata, entry.value)
						require.NoError(t, err)
						require.Equal(t, fmt.Sprintf("%03d", offset+i)+strings.Repeat("x", 1_500_000), native.Value())
					}
				}
				return nil
			}))
			offset += len(page.Values)
			require.Equal(t, offset < 25, page.Truncated)
			require.LessOrEqual(t, h.homeValues.bytes, homeReferenceBytes)
		}
		require.Equal(t, 25, offset)
	}
}

func TestHomeNameSortPreservesStableCanonicalCollationTies(t *testing.T) {
	h := setupHandler(t)
	data := ptrace.NewTraces()
	scope := data.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty()
	for i, text := range []string{"é", "é", "e\u0301"} {
		span := scope.Spans().AppendEmpty()
		span.SetTraceID(pcommon.TraceID{15: 1})
		span.SetSpanID(pcommon.SpanID{7: byte(i + 1)})
		span.SetStartTimestamp(100)
		span.SetEndTimestamp(101)
		span.Attributes().PutStr("letter", text)
	}
	sealedTraces := redactiontest.SealTraces(t, data)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(t.Context(), conn, sealedTraces)
		return err
	}))
	for _, direction := range []string{"asc", "desc"} {
		page := homePage(t, h, map[string]any{"ownerType": "span", "key": "letter", "sortBy": "name", "sortDirection": direction, "locale": "en-US"})
		require.Len(t, page.Values, 2)
		// Both Copy text and canonical identity collate equally. The original
		// stable frontend sort retained the source's descending-frequency order.
		require.Equal(t, "é", page.Values[0].Preview)
		require.EqualValues(t, 2, page.Values[0].Count)
	}
}

func TestServiceNativePairsKeepDistinctIDsAcrossCanonicalNaNs(t *testing.T) {
	h := setupHandler(t)
	data := ptrace.NewTraces()
	for i := range 2 {
		resource := data.ResourceSpans().AppendEmpty()
		resource.Resource().Attributes().PutDouble("service.name", math.Float64frombits(0x7ff8000000000001+uint64(i)))
		span := resource.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
		span.SetTraceID(pcommon.TraceID{15: 1})
		span.SetSpanID(pcommon.SpanID{7: byte(i + 1)})
		span.SetStartTimestamp(100)
		span.SetEndTimestamp(101)
		md := buildTestMetrics()
		md.ResourceMetrics().At(0).Resource().Attributes().PutDouble("service.name", math.Float64frombits(0x7ff8000000000001+uint64(i)))
		md.ResourceMetrics().At(0).ScopeMetrics().At(0).Metrics().At(0).Gauge().DataPoints().At(0).SetTimestamp(pcommon.Timestamp(100 + i))
		sealedMetrics := redactiontest.SealMetrics(t, md)
		require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
			_, err := metrics.IngestReport(t.Context(), conn, sealedMetrics)
			return err
		}))
	}
	sealedTraces := redactiontest.SealTraces(t, data)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(t.Context(), conn, sealedTraces)
		return err
	}))
	result, err := h.Handle(t.Context(), createRequest("discoverTelemetry", map[string]any{"options": map[string]any{"kind": "services"}}))
	require.NoError(t, err)
	var page struct {
		Rows [][]struct{ TraceCount, SpanCount, MetricCount, DataPointCount uint64 }
	}
	require.NoError(t, json.Unmarshal(result.(json.RawMessage), &page))
	require.Len(t, page.Rows, 1)
	counts := page.Rows[0][0]
	require.EqualValues(t, 1, counts.TraceCount)
	require.EqualValues(t, 2, counts.SpanCount)
	require.EqualValues(t, 1, counts.MetricCount)
	require.EqualValues(t, 2, counts.DataPointCount)
}

// Verify actual default-optimizer plans avoid redundant base-table scans and
// preserve exact distinct-record counts for child owners.
func TestDiscoveryOwnershipPlans(t *testing.T) {
	h := setupHandler(t)
	data := ptrace.NewTraces()
	for i := range 64 {
		resource := data.ResourceSpans().AppendEmpty()
		service := "chosen"
		if i%2 == 1 {
			service = "other"
		}
		resource.Resource().Attributes().PutStr("service.name", service)
		scope := resource.ScopeSpans().AppendEmpty()
		span := scope.Spans().AppendEmpty()
		span.SetTraceID(pcommon.TraceID{15: 1})
		span.SetSpanID(pcommon.SpanID{7: byte(i + 1)})
		span.SetStartTimestamp(100)
		span.SetEndTimestamp(101)
		for j := range 4 {
			event := span.Events().AppendEmpty()
			event.SetTimestamp(pcommon.Timestamp(100 + j))
			event.Attributes().PutInt("value", int64(j%2))
		}
	}
	md := buildTestMetrics()
	point := md.ResourceMetrics().At(0).ScopeMetrics().At(0).Metrics().At(0).Gauge().DataPoints().At(0)
	point.SetTimestamp(100)
	for i := range 4 {
		e := point.Exemplars().AppendEmpty()
		e.SetTimestamp(pcommon.Timestamp(100 + i))
		e.FilteredAttributes().PutInt("value", int64(i%2))
	}
	sealedTraces := redactiontest.SealTraces(t, data)
	sealedMetrics := redactiontest.SealMetrics(t, md)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		if _, err := spans.IngestReport(t.Context(), conn, sealedTraces); err != nil {
			return err
		}
		_, err := metrics.IngestReport(t.Context(), conn, sealedMetrics)
		return err
	}))
	for _, tc := range []struct {
		signal, owner, service, table string
		wantCount                     int
	}{
		{"traces", "event", "chosen", "Table: memory.main.spans", 32},
		{"metrics", "exemplar", "test-svc", "Table: memory.main.metric_records", 1},
	} {
		t.Run(tc.owner, func(t *testing.T) {
			start, end := "101", "102"
			service := tc.service
			query := discovery.Query{StartTime: &start, EndTime: &end, ServiceName: &service}
			location := discovery.Location{Signal: tc.signal, OwnerType: tc.owner}
			require.NoError(t, h.store.WithDBRead(func(db *sql.DB) error {
				var builder discovery.Builder
				records, err := builder.RecordsFrom(tc.signal, tc.owner, query)
				require.NoError(t, err)
				statement := builder.Values(query, location, records, "value")
				var result []byte
				err = db.QueryRowContext(t.Context(), "select coalesce(to_json(list(entry)), '[]')::varchar from ("+statement+")", builder.Args()...).Scan(&result)
				require.NoError(t, err)
				want := fmt.Sprintf(`[
					{"value":{"kind":"int64","value":"0"},"foundOn":[{"signal":%q,"ownerType":%q}],"count":%d,"kindCount":%d,"denominator":%d,"relativeFrequency":1.0},
					{"value":{"kind":"int64","value":"1"},"foundOn":[{"signal":%q,"ownerType":%q}],"count":%d,"kindCount":%d,"denominator":%d,"relativeFrequency":1.0}
				]`, tc.signal, tc.owner, tc.wantCount, tc.wantCount, tc.wantCount, tc.signal, tc.owner, tc.wantCount, tc.wantCount, tc.wantCount)
				require.JSONEq(t, want, string(result))
				var key, plan string
				err = db.QueryRowContext(t.Context(), "explain analyze "+statement, builder.Args()...).Scan(&key, &plan)
				require.NoError(t, err)
				t.Logf("%s\n%s", tc.owner, plan)
				// Child-owner traversal must scan the parent signal table once.
				require.Equal(t, 1, strings.Count(plan, tc.table))
				return nil
			}))
		})
	}
}

func TestHomeDiscoveryNativePipelinePlan(t *testing.T) {
	h := setupHandler(t)
	key := "value"
	plan, err := homeValuesPlan(discoveryOptions{Kind: "home-values", OwnerType: "span", Key: &key, ValueKind: "int64"})
	require.NoError(t, err)
	t.Logf("HOME_SQL\n%s\nEND_HOME_SQL", plan.statement)
	require.NoError(t, h.store.WithDBRead(func(db *sql.DB) error {
		var key, explain string
		err := db.QueryRowContext(t.Context(), "explain analyze "+plan.statement, plan.args...).Scan(&key, &explain)
		require.NoError(t, err)
		t.Log(explain)
		return nil
	}))
}

func TestDiscoveryMetadataStillUsesLatestLogicalDescriptor(t *testing.T) {
	h := setupHandler(t)
	for i := range 2 {
		md := buildTestMetrics()
		metric := md.ResourceMetrics().At(0).ScopeMetrics().At(0).Metrics().At(0)
		metric.Metadata().PutInt("version", int64(i))
		metric.Gauge().DataPoints().At(0).SetTimestamp(pcommon.Timestamp(100 + i))
		sealedMetrics := redactiontest.SealMetrics(t, md)
		require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
			_, err := metrics.IngestReport(t.Context(), conn, sealedMetrics)
			return err
		}))
	}
	page := homePage(t, h, map[string]any{"ownerType": "metadata", "key": "version"})
	require.Len(t, page.Values, 1)
	require.Equal(t, "1", page.Values[0].Preview)
	require.EqualValues(t, 2, page.Values[0].Count)
	encoded, err := json.Marshal(page)
	require.NoError(t, err)
	require.NotEmpty(t, encoded)
}

func TestMetricSeriesPreAggregationPreservesCountsNaNsAndMultiOwnerDeduplication(t *testing.T) {
	h := setupHandler(t)
	md := buildTestMetrics()
	rm := md.ResourceMetrics().At(0)
	rm.Resource().Attributes().PutStr("service.name", "cart")
	rm.Resource().Attributes().PutStr("service.namespace", "shop")
	rm.Resource().Attributes().PutStr("shared", "same")
	sm := rm.ScopeMetrics().At(0)
	sm.Scope().Attributes().PutStr("shared", "same")
	metric := sm.Metrics().At(0)
	metric.Metadata().PutStr("shared", "same")
	pts := metric.Gauge().DataPoints()
	pts.RemoveIf(func(_ pmetric.NumberDataPoint) bool { return true })
	for i := range 6 {
		dp := pts.AppendEmpty()
		dp.SetTimestamp(pcommon.Timestamp(100 + i))
		dp.SetDoubleValue(float64(i))
		dp.Attributes().PutStr("shared", "same")
		if i < 4 {
			nanBits := uint64(0x7ff8000000000001)
			if i%2 == 1 {
				nanBits = 0x7ff8000000000002
			}
			dp.Attributes().PutDouble("nan_series", math.Float64frombits(nanBits))
		} else {
			dp.Attributes().PutDouble("nan_series", 42.5)
		}
	}
	sealedMetrics := redactiontest.SealMetrics(t, md)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := metrics.IngestReport(t.Context(), conn, sealedMetrics)
		return err
	}))

	// Single-owner Home and RPC discovery across datapoint, resource, scope, and metadata.
	for _, owner := range []string{"datapoint", "resource", "scope", "metadata"} {
		page := homePage(t, h, map[string]any{
			"ownerType": owner, "key": "shared", "serviceName": "cart", "namespace": "shop",
		})
		require.Len(t, page.Values, 1)
		require.EqualValues(t, 6, page.Values[0].Count)
		require.EqualValues(t, 6, page.Denominator)

		raw, err := h.Handle(t.Context(), createRequest("discoverTelemetry", map[string]any{
			"options": map[string]any{
				"kind": "values", "signal": "metrics", "ownerType": owner, "key": "shared",
				"serviceName": "cart", "namespace": "shop",
			},
		}))
		require.NoError(t, err, owner)
		require.Contains(t, string(raw.(json.RawMessage)), `"count":6`)
		require.Contains(t, string(raw.(json.RawMessage)), `"denominator":6`)

		keysRaw, err := h.Handle(t.Context(), createRequest("discoverTelemetry", map[string]any{
			"options": map[string]any{
				"kind": "keys", "signal": "metrics", "ownerType": owner,
				"serviceName": "cart", "namespace": "shop",
			},
		}))
		require.NoError(t, err, owner)
		require.Contains(t, string(keysRaw.(json.RawMessage)), `"shared"`)
	}

	// NaN series representative retains deterministic min(d.id) native bits and exact datapoint count (4 of 6).
	nanPage := homePage(t, h, map[string]any{"ownerType": "datapoint", "key": "nan_series", "sortBy": "frequency", "sortDirection": "desc"})
	require.Len(t, nanPage.Values, 2)
	require.EqualValues(t, 4, nanPage.Values[0].Count)
	require.EqualValues(t, 6, nanPage.Denominator)

	// Multi-owner AttributeValues across datapoint + resource + scope + metadata must deduplicate the 6 datapoints, not sum to 24.
	require.NoError(t, h.store.WithDBRead(func(db *sql.DB) error {
		var expectedMinBits uint64
		var rawMeta, rawVal []byte
		require.NoError(t, db.QueryRowContext(t.Context(), `
			select p.parts.metadata, p.parts.value from (
				select d.id, variant_to_parquet_variant(d.attributes['nan_series'])::struct(metadata blob, value blob) as parts
				from metric_points d where isnan(try_cast(d.attributes['nan_series'] as double))
				order by d.id limit 1
			) p`).Scan(&rawMeta, &rawVal))
		expectedVariant, err := parquetvariant.New(rawMeta, rawVal)
		require.NoError(t, err)
		expectedMinBits = math.Float64bits(expectedVariant.Value().(float64))

		entry, err := h.homeValues.resolve(db, nanPage.Values[0].ValueRef)
		require.NoError(t, err)
		gotVariant, err := parquetvariant.New(entry.metadata, entry.value)
		require.NoError(t, err)
		require.Equal(t, expectedMinBits, math.Float64bits(gotVariant.Value().(float64)))

		var multi discovery.Builder
		start, end := "100", "105"
		scopedQuery := discovery.Query{StartTime: &start, EndTime: &end, Service: "cart"}
		records, err := multi.AttributeRecords(scopedQuery, "", "")
		require.NoError(t, err)
		sqlText := multi.Inline(multi.AttributeValues(scopedQuery, records, "shared"))
		var entryJSON string
		require.NoError(t, db.QueryRowContext(t.Context(), "select entry::varchar from ("+sqlText+")").Scan(&entryJSON))
		require.Contains(t, entryJSON, `"count":6`)
		require.Contains(t, entryJSON, `"denominator":6`)

		var multiKeys discovery.Builder
		keyRecords, err := multiKeys.AttributeKeyRecords(scopedQuery, "", "")
		require.NoError(t, err)
		keysSQL := multiKeys.Inline(multiKeys.AttributeKeys(scopedQuery, keyRecords))
		var keysJSON string
		require.NoError(t, db.QueryRowContext(t.Context(), "select coalesce(to_json(list(entry)), '[]')::varchar from ("+keysSQL+")").Scan(&keysJSON))
		require.Contains(t, keysJSON, `"shared"`)
		return nil
	}))
}

func TestHomeDiscoveryRejectsDisallowedStructFieldsDirect(t *testing.T) {
	key := "k"
	_, err := homeValuesPlan(discoveryOptions{Kind: "home-values", Signal: "traces", OwnerType: "span", Key: &key})
	require.Error(t, err)

	_, err = homeValuesPlan(discoveryOptions{Kind: "home-values", ValueRef: "ref-1", OwnerType: "span", Key: &key})
	require.Error(t, err)
}
