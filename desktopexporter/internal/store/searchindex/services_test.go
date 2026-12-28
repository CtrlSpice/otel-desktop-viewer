package searchindex

import (
	"context"
	"database/sql/driver"
	"strings"
	"testing"

	"github.com/duckdb/duckdb-go/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type serviceRow struct {
	ref              string
	name             string
	namespace        string
	nameKind         string
	namespaceKind    string
	namePreview      string
	namespacePreview string
}

func TestWriteServicesParityDeleteAndReingest(t *testing.T) {
	db := openBenchDB(t)
	ctx := context.Background()
	sqlConn, err := db.Conn(ctx)
	require.NoError(t, err)
	defer sqlConn.Close()

	longName := strings.Repeat("a", 310)
	resA1 := uuid.MustParse("70000000-0000-4000-8000-000000000001")
	resA2 := uuid.MustParse("70000000-0000-4000-8000-000000000002") // same service as resA1
	resMissing := uuid.MustParse("70000000-0000-4000-8000-000000000003")
	resNull := uuid.MustParse("70000000-0000-4000-8000-000000000004")
	resLong := uuid.MustParse("70000000-0000-4000-8000-000000000005")
	resTyped := uuid.MustParse("70000000-0000-4000-8000-000000000006")
	scopeID := uuid.MustParse("71000000-0000-4000-8000-000000000001")

	scope := ScopeContext{
		ID:        duckdb.UUID(scopeID),
		SchemaURL: "",
		Name:      "test-scope",
		Version:   "1.0",
	}

	makeRes := func(id uuid.UUID, attrs map[string]any) ResourceContext {
		raw := encodeTestVariantMap(t, attrs)
		return ResourceContext{
			ID:         duckdb.UUID(id),
			SchemaURL:  "",
			Attributes: raw,
			Entries:    testCompactEntries(t, "attributes", raw),
		}
	}

	resInputs := []ResourceContext{
		makeRes(resA1, map[string]any{"service.name": "checkout", "service.namespace": "prod", "extra": "one"}),
		makeRes(resA2, map[string]any{"service.name": "checkout", "service.namespace": "prod", "extra": "two"}),
		makeRes(resMissing, map[string]any{"host.name": "orphan"}),
		makeRes(resNull, map[string]any{"service.name": nil, "service.namespace": "staging"}),
		makeRes(resLong, map[string]any{"service.name": longName}),
		makeRes(resTyped, map[string]any{"service.name": int64(42), "service.namespace": true}),
	}

	writeBatch := func(inputs []ResourceContext) {
		var b Batch
		for i, res := range inputs {
			beforeLen := len(res.Entries)
			resRef, scopeRef := b.RegisterContexts(res, scope)
			require.Len(t, res.Entries, beforeLen, "RegisterContexts must not mutate caller ResourceContext.Entries")
			require.Empty(t, scope.Entries, "RegisterContexts must not mutate caller ScopeContext.Entries")
			logID := uuid.New().String()
			o := Object{
				Ref:         "log:log:" + logID,
				Signal:      "log",
				Owner:       "log",
				RootKey:     logID,
				RecordKey:   logID,
				ResourceRef: resRef,
				ScopeRef:    scopeRef,
			}
			o.AddStringField("eventName", string(rune('a'+i)))
			o.AddStringField("severityText", "INFO")
			b.Add(o)
		}
		require.NoError(t, sqlConn.Raw(func(raw any) error {
			return b.Write(ctx, raw.(driver.Conn))
		}))
	}

	fetchServices := func() map[string]serviceRow {
		rows, err := db.QueryContext(ctx, `select ref, name, namespace, name_kind, namespace_kind, name_preview, namespace_preview from search_services`)
		require.NoError(t, err)
		defer rows.Close()
		out := map[string]serviceRow{}
		for rows.Next() {
			var r serviceRow
			require.NoError(t, rows.Scan(&r.ref, &r.name, &r.namespace, &r.nameKind, &r.namespaceKind, &r.namePreview, &r.namespacePreview))
			out[r.ref] = r
		}
		require.NoError(t, rows.Err())
		return out
	}

	// Batch 1: insert all 5 distinct services across 6 resources.
	writeBatch(resInputs)
	initial := fetchServices()
	require.Len(t, initial, 5)

	checkoutRef := digest(digest("string", "checkout"), digest("string", "prod"))
	missingRef := digest(digest("missing"), digest("string", ""))
	nullRef := digest(digest("empty"), digest("string", "staging"))
	longRef := digest(digest("string", longName), digest("string", ""))
	typedRef := digest(digest("int64", "42"), digest("bool", "true"))

	require.Equal(t, serviceRow{
		ref: checkoutRef, name: "checkout", namespace: "prod",
		nameKind: "string", namespaceKind: "string",
		namePreview: "checkout", namespacePreview: "prod",
	}, initial[checkoutRef])
	require.Equal(t, serviceRow{
		ref: missingRef, name: "", namespace: "",
		nameKind: "missing", namespaceKind: "string",
		namePreview: "", namespacePreview: "",
	}, initial[missingRef])
	require.Equal(t, "empty", initial[nullRef].nameKind)
	require.Equal(t, "staging", initial[nullRef].namespace)
	require.Equal(t, strings.Repeat("a", 299)+"…", initial[longRef].namePreview)
	require.Equal(t, "int64", initial[typedRef].nameKind)
	require.Equal(t, "bool", initial[typedRef].namespaceKind)
	require.Equal(t, "42", initial[typedRef].name)
	require.Equal(t, "true", initial[typedRef].namespace)

	// Verify both resources sharing checkoutRef are mapped in search_service_resources.
	var resCount int
	require.NoError(t, db.QueryRowContext(ctx, `select count(*) from search_service_resources where service_ref = ?`, checkoutRef).Scan(&resCount))
	require.Equal(t, 2, resCount)

	// Batch 2: add a 3rd resource sharing existing checkoutRef — must skip decoding
	// search_services while still mapping the new resource_id.
	resA3 := uuid.MustParse("70000000-0000-4000-8000-000000000007")
	writeBatch([]ResourceContext{
		makeRes(resA3, map[string]any{"service.name": "checkout", "service.namespace": "prod", "extra": "three"}),
	})
	require.NoError(t, db.QueryRowContext(ctx, `select count(*) from search_service_resources where service_ref = ?`, checkoutRef).Scan(&resCount))
	require.Equal(t, 3, resCount)
	require.Equal(t, initial, fetchServices())

	// Delete checkout service (simulating retention / signal deletion + GC).
	_, err = db.ExecContext(ctx, `delete from search_service_resources where service_ref = ?`, checkoutRef)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `delete from search_services where ref = ?`, checkoutRef)
	require.NoError(t, err)
	afterDelete := fetchServices()
	require.Len(t, afterDelete, 4)
	require.NotContains(t, afterDelete, checkoutRef)

	// Batch 3: re-ingest checkout service — stateless check must see it is gone
	// and re-insert exact identical row.
	writeBatch([]ResourceContext{resInputs[0]})
	afterReingest := fetchServices()
	require.Equal(t, initial, afterReingest)
	require.NoError(t, db.QueryRowContext(ctx, `select count(*) from search_service_resources where service_ref = ?`, checkoutRef).Scan(&resCount))
	require.Equal(t, 1, resCount)
}
