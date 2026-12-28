package sqlfunctions

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/texttokens"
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

func TestOTelGoFloatTextPrecisionAndNull(t *testing.T) {
	t.Parallel()
	db, err := sql.Open("duckdb", "")
	require.NoError(t, err)
	defer db.Close()

	ctx := context.Background()
	require.NoError(t, Register(ctx, db))

	var got string
	require.NoError(t, db.QueryRowContext(ctx, `select otel_go_float_text(0.87654321::double)`).Scan(&got))
	require.Equal(t, "0.87654321", got)

	require.NoError(t, db.QueryRowContext(ctx, `select otel_go_float_text(1234567.875::double)`).Scan(&got))
	require.Equal(t, "1.234567875e+06", got)

	var neg bool
	require.NoError(t, db.QueryRowContext(ctx, `select otel_go_float_text(null::double) is null`).Scan(&neg))
	require.True(t, neg)
}

func TestTokenMaskCacheBoundedAndSkipsOversizedSpecs(t *testing.T) {
	// Not parallel because it checks shared package-level tokenMaskTermCache bounds.
	var state texttokens.TermMatchState
	for i := range maxTokenMaskCacheEntries + 64 {
		term := "term" + strconv.Itoa(i)
		spec := `[["` + term + `"]]`
		compiled, err := parseTokenMaskCompiled(spec)
		require.NoError(t, err)
		require.False(t, compiled.Empty())
		state.Reset(compiled)
		state.MatchText(term)
		require.Equal(t, uint64(1), state.Mask())
		require.LessOrEqual(t, tokenMaskTermCache.len(), maxTokenMaskCacheEntries)
	}

	// Build an oversized (>16 KiB) spec and ensure it parses cleanly without polluting cache.
	termsBefore := make([]string, 0, 1200)
	for i := range 1200 {
		termsBefore = append(termsBefore, `["oversized`+strconv.Itoa(i)+`"]`)
	}
	hugeSpec := "[" + strings.Join(termsBefore, ",") + "]"
	require.Greater(t, len(hugeSpec), maxTokenMaskSpecBytes)
	parsed, err := parseTokenMaskCompiled(hugeSpec)
	require.NoError(t, err)
	require.False(t, parsed.Empty())
	state.Reset(parsed)
	state.MatchText("oversized0")
	require.Equal(t, uint64(1), state.Mask())
	_, cached := tokenMaskTermCache.getEntry(hugeSpec)
	require.False(t, cached)
}

func TestOTelTokenMaskParallelDuckDBWorkersRaceFree(t *testing.T) {
	t.Parallel()
	db, err := sql.Open("duckdb", "")
	require.NoError(t, err)
	defer db.Close()

	ctx := context.Background()
	require.NoError(t, Register(ctx, db))
	_, err = db.ExecContext(ctx, `set threads = 4`)
	require.NoError(t, err)

	var hits int
	err = db.QueryRowContext(ctx, `
		select count(*) from range(20000) t(i)
		where (otel_token_mask($1, case when i % 200 = 0 then 'alpha timeout' else 'other payload' end) & 1::ubigint) <> 0::ubigint
	`, `[["timeout"]]`).Scan(&hits)
	require.NoError(t, err)
	require.Equal(t, 100, hits)
}
