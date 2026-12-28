package spans

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowread"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/queries"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/storetest"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

type decodedPreviewValue struct {
	ValueType string `json:"valueType"`
	Preview   string `json:"preview"`
}

type decodedPreviewRow struct {
	SpanID string
	Source string
	Key    string
	Values []decodedPreviewValue
}

func assertPreviewSchema(t *testing.T, schema *arrow.Schema) {
	t.Helper()
	require.Equal(t, 4, schema.NumFields())
	require.Equal(t, "spanId", schema.Field(0).Name)
	require.True(t, arrow.TypeEqual(arrow.BinaryTypes.String, schema.Field(0).Type), "spanId type=%s", schema.Field(0).Type)
	require.Equal(t, "source", schema.Field(1).Name)
	require.True(t, arrow.TypeEqual(arrow.BinaryTypes.String, schema.Field(1).Type), "source type=%s", schema.Field(1).Type)
	require.Equal(t, "key", schema.Field(2).Name)
	require.True(t, arrow.TypeEqual(arrow.BinaryTypes.String, schema.Field(2).Type), "key type=%s", schema.Field(2).Type)
	require.Equal(t, "values", schema.Field(3).Name)

	listType, ok := schema.Field(3).Type.(*arrow.ListType)
	require.True(t, ok, "values must be list, got %s", schema.Field(3).Type)
	elemType, ok := listType.Elem().(*arrow.StructType)
	require.True(t, ok, "values element must be struct, got %s", listType.Elem())
	require.Equal(t, 2, elemType.NumFields())
	require.Equal(t, "valueType", elemType.Field(0).Name)
	require.True(t, arrow.TypeEqual(arrow.BinaryTypes.String, elemType.Field(0).Type))
	require.Equal(t, "preview", elemType.Field(1).Name)
	require.True(t, arrow.TypeEqual(arrow.BinaryTypes.String, elemType.Field(1).Type))
}

func readPreviewRows(t *testing.T, ctx context.Context, res *arrowread.Result) []decodedPreviewRow {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, res.Write(ctx, &buf))
	reader, err := ipc.NewReader(&buf)
	require.NoError(t, err)
	defer reader.Release()

	var rows []decodedPreviewRow
	for reader.Next() {
		rec := reader.RecordBatch()
		spanIDs := rec.Column(0).(*array.String)
		sources := rec.Column(1).(*array.String)
		keys := rec.Column(2).(*array.String)
		valuesList := rec.Column(3).(*array.List)
		elemStruct := valuesList.ListValues().(*array.Struct)
		valueTypes := elemStruct.Field(0).(*array.String)
		previews := elemStruct.Field(1).(*array.String)

		for i := 0; i < int(rec.NumRows()); i++ {
			require.False(t, valuesList.IsNull(i), "values list must never be null (missing keys must be [])")
			start, end := valuesList.ValueOffsets(i)
			vals := make([]decodedPreviewValue, 0, end-start)
			for j := start; j < end; j++ {
				vals = append(vals, decodedPreviewValue{
					ValueType: valueTypes.Value(int(j)),
					Preview:   previews.Value(int(j)),
				})
			}
			rows = append(rows, decodedPreviewRow{
				SpanID: spanIDs.Value(i),
				Source: sources.Value(i),
				Key:    keys.Value(i),
				Values: vals,
			})
		}
	}
	require.NoError(t, reader.Err())
	return rows
}

func TestColumnPreviewsArrowEdgeCasesAndOrdering(t *testing.T) {
	s, ctx := storetest.New(t)

	td := ptrace.NewTraces()
	var traceID [16]byte
	traceID[15] = 0x42
	traceHex := hex.EncodeToString(traceID[:])

	rs := td.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "api")
	rs.Resource().Attributes().PutEmpty("res.null")

	ss := rs.ScopeSpans().AppendEmpty()
	ss.Scope().SetName("scope.a")
	ss.Scope().Attributes().PutInt("scope.ver", 7)

	s1 := ss.Spans().AppendEmpty()
	s1.SetTraceID(traceID)
	s1.SetSpanID([8]byte{0, 0, 0, 0, 0, 0, 0, 0x0b})
	s1.SetName("child")
	s1.SetStartTimestamp(1_000_000)
	s1.SetEndTimestamp(2_000_000)
	s1.Attributes().PutStr("http.method", "POST")
	s1.Attributes().PutEmpty("explicit.null")

	s2 := ss.Spans().AppendEmpty()
	s2.SetTraceID(traceID)
	s2.SetSpanID([8]byte{0, 0, 0, 0, 0, 0, 0, 0x0a})
	s2.SetName("root")
	s2.SetStartTimestamp(500_000)
	s2.SetEndTimestamp(3_000_000)
	s2.Attributes().PutStr("http.method", "GET")
	s2.Attributes().PutBool("flag", true)

	sealed := redactiontest.SealTraces(t, td)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, err := IngestReport(ctx, conn, sealed)
		return err
	}))

	// 1. Empty columns: 0 rows, exact schema
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		res, err := ColumnPreviewsArrow(ctx, db, traceHex, nil)
		require.NoError(t, err)
		defer res.Close()
		assertPreviewSchema(t, res.Schema())
		require.Equal(t, int64(0), res.NumRows())
		return nil
	}))

	// 2. Invalid traceID: 0 rows, no error, exact schema
	cols := []WaterfallColumn{
		{Source: "span", Key: "http.method"},
		{Source: "resource", Key: "service.name"},
	}
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		res, err := ColumnPreviewsArrow(ctx, db, "not-a-trace-id", cols)
		require.NoError(t, err)
		defer res.Close()
		assertPreviewSchema(t, res.Schema())
		require.Equal(t, int64(0), res.NumRows())
		return nil
	}))

	// 3. Single source (no CASE branch)
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		res, err := ColumnPreviewsArrow(ctx, db, traceHex, []WaterfallColumn{{Source: "span", Key: "http.method"}})
		require.NoError(t, err)
		defer res.Close()
		assertPreviewSchema(t, res.Schema())
		rows := readPreviewRows(t, ctx, res)
		require.Len(t, rows, 2)
		require.Equal(t, "000000000000000a", rows[0].SpanID)
		require.Equal(t, []decodedPreviewValue{{ValueType: "string", Preview: "GET"}}, rows[0].Values)
		require.Equal(t, "000000000000000b", rows[1].SpanID)
		require.Equal(t, []decodedPreviewValue{{ValueType: "string", Preview: "POST"}}, rows[1].Values)
		return nil
	}))

	// 4. Mixed span/resource/scope, missing key ([]), explicit VARIANT_NULL, duplicate columns, ordering
	mixed := []WaterfallColumn{
		{Source: "scope", Key: "scope.ver"},
		{Source: "span", Key: "missing.key"},
		{Source: "span", Key: "explicit.null"},
		{Source: "span", Key: "http.method"},
		{Source: "span", Key: "http.method"}, // duplicate preserved
		{Source: "resource", Key: "service.name"},
		{Source: "resource", Key: "res.null"},
	}
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		res, err := ColumnPreviewsArrow(ctx, db, traceHex, mixed)
		require.NoError(t, err)
		defer res.Close()
		assertPreviewSchema(t, res.Schema())
		rows := readPreviewRows(t, ctx, res)
		require.Len(t, rows, 2*len(mixed))

		// Verify strict (spanId, source, key) ascending order.
		for i := 1; i < len(rows); i++ {
			prev, cur := rows[i-1], rows[i]
			require.True(t,
				prev.SpanID < cur.SpanID ||
					(prev.SpanID == cur.SpanID && prev.Source < cur.Source) ||
					(prev.SpanID == cur.SpanID && prev.Source == cur.Source && prev.Key <= cur.Key),
				"rows out of order at %d: %+v > %+v", i, prev, cur,
			)
		}

		// Span 000000000000000a assertions
		byKey := make(map[string][]decodedPreviewValue)
		dupCount := 0
		for _, r := range rows {
			if r.SpanID == "000000000000000a" && r.Source == "span" && r.Key == "http.method" {
				dupCount++
			}
			byKey[r.SpanID+"|"+r.Source+"|"+r.Key] = r.Values
		}
		require.Equal(t, 2, dupCount, "duplicate requested columns must be preserved")
		require.Equal(t, []decodedPreviewValue{{ValueType: "string", Preview: "api"}}, byKey["000000000000000a|resource|service.name"])
		require.Equal(t, []decodedPreviewValue{{ValueType: "empty", Preview: "null"}}, byKey["000000000000000a|resource|res.null"])
		require.Equal(t, []decodedPreviewValue{{ValueType: "int64", Preview: "7"}}, byKey["000000000000000a|scope|scope.ver"])
		require.Equal(t, []decodedPreviewValue{}, byKey["000000000000000a|span|missing.key"])
		require.Equal(t, []decodedPreviewValue{}, byKey["000000000000000a|span|explicit.null"])
		require.Equal(t, []decodedPreviewValue{{ValueType: "empty", Preview: "null"}}, byKey["000000000000000b|span|explicit.null"])
		require.Equal(t, []decodedPreviewValue{{ValueType: "string", Preview: "POST"}}, byKey["000000000000000b|span|http.method"])
		return nil
	}))

	// 5. > 64 columns rejected with ErrInvalidTraceQuery
	tooMany := make([]WaterfallColumn, maxWaterfallColumns+1)
	for i := range tooMany {
		tooMany[i] = WaterfallColumn{Source: "span", Key: fmt.Sprintf("k%d", i)}
	}
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		_, err := ColumnPreviewsArrow(ctx, db, traceHex, tooMany)
		require.ErrorIs(t, err, ErrInvalidTraceQuery)
		return nil
	}))

	// 6. Invalid source rejected with ErrInvalidTraceQuery
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		_, err := ColumnPreviewsArrow(ctx, db, traceHex, []WaterfallColumn{{Source: "event", Key: "k"}})
		require.ErrorIs(t, err, ErrInvalidTraceQuery)
		return nil
	}))
}

func TestWaterfallColumnsArrowMatchesColumnPreviews(t *testing.T) {
	s, ctx := storetest.New(t)

	td := ptrace.NewTraces()
	var traceID [16]byte
	traceID[15] = 0x77
	traceHex := hex.EncodeToString(traceID[:])

	rs := td.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "checkout")
	rs.Resource().Attributes().PutStr("deployment.environment", "prod")
	ss := rs.ScopeSpans().AppendEmpty()
	ss.Scope().SetName("http.server")
	ss.Scope().Attributes().PutStr("scope.team", "core")

	sp := ss.Spans().AppendEmpty()
	sp.SetTraceID(traceID)
	sp.SetSpanID([8]byte{0, 0, 0, 0, 0, 0, 0, 0x01})
	sp.SetName("handle")
	sp.SetStartTimestamp(pcommon.Timestamp(1_000_000))
	sp.SetEndTimestamp(pcommon.Timestamp(2_000_000))
	sp.Attributes().PutStr("http.method", "DELETE")
	sp.Attributes().PutInt("http.status_code", 204)
	sp.Attributes().PutEmpty("empty.attr")

	sealed := redactiontest.SealTraces(t, td)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, err := IngestReport(ctx, conn, sealed)
		return err
	}))

	cols := []WaterfallColumn{
		{Source: "span", Key: "http.method"},
		{Source: "span", Key: "http.status_code"},
		{Source: "span", Key: "empty.attr"},
		{Source: "span", Key: "absent.attr"},
		{Source: "resource", Key: "service.name"},
		{Source: "resource", Key: "deployment.environment"},
		{Source: "scope", Key: "scope.team"},
	}

	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		res, err := WaterfallColumnsArrow(ctx, db, traceHex, nil, cols)
		require.NoError(t, err)
		defer res.Close()

		var buf bytes.Buffer
		require.NoError(t, res.Write(ctx, &buf))
		reader, err := ipc.NewReader(&buf)
		require.NoError(t, err)
		defer reader.Release()
		require.True(t, reader.Next())
		rec := reader.RecordBatch()
		spansIdx := rec.Schema().FieldIndices("spans")[0]
		spansList := rec.Column(spansIdx).(*array.List)
		nodeStruct := spansList.ListValues().(*array.Struct)
		spanData := nodeStruct.Field(0).(*array.Struct)
		cvIdx := -1
		st := spanData.DataType().(*arrow.StructType)
		for i := 0; i < st.NumFields(); i++ {
			if st.Field(i).Name == "columnValues" {
				cvIdx = i
				break
			}
		}
		require.GreaterOrEqual(t, cvIdx, 0)
		cvList := spanData.Field(cvIdx).(*array.List)
		start, end := cvList.ValueOffsets(0)
		require.Equal(t, int64(len(cols)), end-start)
		cvStruct := cvList.ListValues().(*array.Struct)
		srcCol := cvStruct.Field(0).(*array.String)
		keyCol := cvStruct.Field(1).(*array.String)
		valsCol := cvStruct.Field(2).(*array.List)
		valStruct := valsCol.ListValues().(*array.Struct)
		vtCol := valStruct.Field(0).(*array.String)
		pvCol := valStruct.Field(1).(*array.String)

		got := make(map[string][]decodedPreviewValue)
		for i := int(start); i < int(end); i++ {
			vs, ve := valsCol.ValueOffsets(i)
			vals := []decodedPreviewValue{}
			for j := int(vs); j < int(ve); j++ {
				vals = append(vals, decodedPreviewValue{ValueType: vtCol.Value(j), Preview: pvCol.Value(j)})
			}
			got[srcCol.Value(i)+"|"+keyCol.Value(i)] = vals
		}

		// Compare with ColumnPreviewsArrow
		prevRes, err := ColumnPreviewsArrow(ctx, db, traceHex, cols)
		require.NoError(t, err)
		defer prevRes.Close()
		prevRows := readPreviewRows(t, ctx, prevRes)
		require.Len(t, prevRows, len(cols))
		for _, r := range prevRows {
			k := r.Source + "|" + r.Key
			require.Equal(t, r.Values, got[k], "mismatch for %s", k)
		}

		// Verify SQL shape uses preview_tree materialized and exactly one variant_to_parquet_variant per requested source.
		q, _, err := traceQueryColumns(queries.GetTraceView, traceHex, nil, true, true, cols)
		require.NoError(t, err)
		require.Contains(t, q, "preview_tree as materialized")
		require.Equal(t, 3, strings.Count(q, "variant_to_parquet_variant"), "expected 1 normalization per requested source (span, resource, scope)")

		// Empty columns must NOT emit preview_tree.
		emptyQ, _, err := traceQueryColumns(queries.GetTraceView, traceHex, nil, true, true, nil)
		require.NoError(t, err)
		require.NotContains(t, emptyQ, "preview_tree")
		require.NotContains(t, emptyQ, "variant_to_parquet_variant")
		return nil
	}))
}

func TestColumnPreviewsSQLSingleScanExplain(t *testing.T) {
	s, targetTraceID := setupWaterfallBenchStore(t)
	cols := waterfallBenchColumns()
	ctx := context.Background()

	stmt, args, err := columnPreviewsSQL(targetTraceID, cols)
	require.NoError(t, err)

	var explainKey, plan string
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		return db.QueryRowContext(ctx, "explain analyze "+stmt, args...).Scan(&explainKey, &plan)
	}))

	// DuckDB's EXPLAIN ANALYZE plan prints a scan operator per scan of spans (e.g. "Table: memory.main.spans").
	spansTableRe := regexp.MustCompile(`Table:\s+(?:\S+\.)?spans\b`)
	scanCount := len(spansTableRe.FindAllString(plan, -1))
	require.Equal(t, 1, scanCount, "expected exactly 1 scan of spans for %d mixed columns, got %d:\n%s", len(cols), scanCount, plan)

	// Verify WaterfallColumnsArrow EXPLAIN ANALYZE materializes preview_tree with 1 parts column per requested source.
	tvQuery, tvArgs, err := traceQueryColumns(queries.GetTraceView, targetTraceID, nil, true, true, cols)
	require.NoError(t, err)
	require.Equal(t, 3, strings.Count(tvQuery, "variant_to_parquet_variant"), "expected 1 variant_to_parquet_variant per requested source in SQL")
	var tvPlan string
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		return db.QueryRowContext(ctx, "explain analyze "+tvQuery, tvArgs...).Scan(&explainKey, &tvPlan)
	}))
	require.Equal(t, 1, strings.Count(tvPlan, "CTE Name: preview_tree"), "expected materialized preview_tree CTE in WaterfallColumnsArrow plan:\n%s", tvPlan)
	// DuckDB prints 3 occurrences per source: 1 projection in preview_tree plus 1 CSE'd metadata/value struct_extract pair.
	require.Equal(t, 1, strings.Count(tvPlan, "struct_extract(span_parts, 'metadata')"), "expected span_parts metadata extracted once:\n%s", tvPlan)
	require.Equal(t, 1, strings.Count(tvPlan, "struct_extract(resource_parts, 'metadata')"), "expected resource_parts metadata extracted once:\n%s", tvPlan)
	require.Equal(t, 1, strings.Count(tvPlan, "struct_extract(scope_parts, 'metadata')"), "expected scope_parts metadata extracted once:\n%s", tvPlan)
}

func TestTraceQueryColumnsSkipsPreviewArgsWhenUnused(t *testing.T) {
	traceID := "00000000000000000000000000000077"
	cols := []WaterfallColumn{
		{Source: "span", Key: "http.method"},
		{Source: "resource", Key: "service.name"},
	}
	cases := []struct {
		name        string
		native      bool
		lightweight bool
	}{
		{name: "native non-lightweight", native: true, lightweight: false},
		{name: "json lightweight", native: false, lightweight: true},
		{name: "json non-lightweight", native: false, lightweight: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q, args, err := traceQueryColumns(queries.GetTraceView, traceID, nil, tc.native, tc.lightweight, cols)
			require.NoError(t, err)
			require.Equal(t, []any{traceID}, args)
			require.NotContains(t, q, "preview_tree")
			require.NotContains(t, q, "$2")

			_, _, err = traceQueryColumns(queries.GetTraceView, traceID, nil, tc.native, tc.lightweight, []WaterfallColumn{
				{Source: "event", Key: "k"},
			})
			require.ErrorIs(t, err, ErrInvalidTraceQuery)
		})
	}
}
