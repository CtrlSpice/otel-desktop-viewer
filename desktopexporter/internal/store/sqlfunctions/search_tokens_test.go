package sqlfunctions

import (
	"context"
	"database/sql"
	"testing"

	_ "github.com/duckdb/duckdb-go/v2"
	"github.com/stretchr/testify/require"
)

func TestOTelTokenMaskVariadicAndNullHandling(t *testing.T) {
	t.Parallel()
	db, err := sql.Open("duckdb", "")
	require.NoError(t, err)
	defer db.Close()

	ctx := context.Background()
	require.NoError(t, Register(ctx, db))

	spec := `[["alpha"],["beta"],["alpha","beta"],["http","timeout"]]`
	var m0, m1, m2, mNull uint64
	require.NoError(t, db.QueryRowContext(ctx, `select otel_token_mask($1, 'alpha root')`, spec).Scan(&m0))
	require.Equal(t, uint64(0b0001), m0)

	require.NoError(t, db.QueryRowContext(ctx, `select otel_token_mask($1, null, (variant_to_parquet_variant(variant_normalize(('{"http":"ok","nested":{"k":"timeout"}}'::json)::variant)))::struct(metadata blob, value blob))`, spec).Scan(&m1))
	require.Equal(t, uint64(0b1000), m1)

	require.NoError(t, db.QueryRowContext(ctx, `select otel_token_mask($1, 'alpha', null::struct(metadata blob, value blob), (variant_to_parquet_variant(variant_normalize(('{"tag":"beta"}'::json)::variant)))::struct(metadata blob, value blob))`, spec).Scan(&m2))
	require.Equal(t, uint64(0b0111), m2)

	require.NoError(t, db.QueryRowContext(ctx, `select otel_token_mask($1, null, null::struct(metadata blob, value blob))`, spec).Scan(&mNull))
	require.Zero(t, mNull)

	var evMatch bool
	err = db.QueryRowContext(ctx, `
		with s as (
			select 'rootword'::varchar as name,
			       [{'name': 'alpha', 'attributes': ('{"k":"v"}'::json)::variant},
			        {'name': 'beta', 'attributes': ('{}'::json)::variant}] as events
		)
		select len(list_filter(s.events, lambda e: (
			(otel_token_mask($1, s.name) | otel_token_mask($1, e.name,
				case when e.attributes is null or variant_type(e.attributes) = 'VARIANT_NULL' or (variant_type(e.attributes) = 'OBJECT' and len(variant_keys(e.attributes)) = 0)
				     then null::struct(metadata blob, value blob)
				     else variant_to_parquet_variant(variant_normalize(e.attributes))::struct(metadata blob, value blob) end
			)) & 3::ubigint) = 3::ubigint
		)) > 0
		from s`, spec).Scan(&evMatch)
	require.NoError(t, err)
	require.False(t, evMatch, "alpha and beta on separate events must not match together")
}
