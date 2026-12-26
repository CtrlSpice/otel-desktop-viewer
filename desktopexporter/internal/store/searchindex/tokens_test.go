package searchindex

import (
	"database/sql"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	_ "github.com/duckdb/duckdb-go/v2"
	"github.com/stretchr/testify/require"
)

func TestExtractTokensAndCapBoundaries(t *testing.T) {
	t.Parallel()
	tokens := ExtractTokens("/api/v1/payment-service?user=alice_99 雪 café")
	require.Contains(t, tokens, "/api/v1/payment-service?user=alice_99")
	require.Contains(t, tokens, "payment")
	require.Contains(t, tokens, "service")
	require.Contains(t, tokens, "alice")
	require.Contains(t, tokens, "99")
	require.Contains(t, tokens, "雪")
	require.Contains(t, tokens, "café")

	// Multi-byte truncation must stay <= MaxTokenBytes and valid UTF-8.
	longUTF8 := strings.Repeat("雪", 100) // 300 bytes
	capped := ExtractTokens(longUTF8)
	require.Len(t, capped, 1)
	require.LessOrEqual(t, len(capped[0]), MaxTokenBytes)
	require.Equal(t, 255, len(capped[0]))
	require.True(t, utf8.ValidString(capped[0]))

	longASCII := strings.Repeat("a", 400)
	cappedASCII := ExtractTokens(longASCII)
	require.Len(t, cappedASCII, 1)
	require.Equal(t, MaxTokenBytes, len(cappedASCII[0]))
}

func TestIsQuotedTextQuery(t *testing.T) {
	t.Parallel()
	require.True(t, IsQuotedTextQuery(`"payment retry"`))
	require.True(t, IsQuotedTextQuery(`  'payment retry'  `))
	require.True(t, IsQuotedTextQuery(`"a \"quoted\" phrase"`))
	require.False(t, IsQuotedTextQuery(`payment retry`))
	require.False(t, IsQuotedTextQuery(`"a" "b"`))
	require.False(t, IsQuotedTextQuery(`"unclosed`))
	require.False(t, IsQuotedTextQuery(`""`))
	require.False(t, IsQuotedTextQuery(`"`))
}

func TestTokenPredicateSQLModes(t *testing.T) {
	t.Parallel()
	short := TokenPredicateSQL("db", "$1")
	require.Contains(t, short, "token_len = 2")
	require.Contains(t, short, "token_hash =")
	require.Contains(t, short, "token = $1")
	require.NotContains(t, short, "lower(")
	require.NotContains(t, short, "sig0")
	require.NotContains(t, short, "contains(")

	trigram := TokenPredicateSQL("CHECKOUT", "$1")
	require.Contains(t, trigram, "(sig0 &")
	require.Contains(t, trigram, "token_len >= 8")
	require.Contains(t, trigram, "contains(token, $1)")
	require.NotContains(t, trigram, "lower(")

	// Unicode case-folding: CAFÉ -> café, İ -> i\u0307 (matched against Go-lowercased bound param).
	for _, word := range []string{"CAFÉ", "İ"} {
		lower := strings.ToLower(word)
		meta := ComputeTokenMeta(lower)
		pred := TokenPredicateSQL(word, "$1")
		require.NotContains(t, pred, "lower(")

		db, err := sql.Open("duckdb", "")
		require.NoError(t, err)
		var matched int
		err = db.QueryRow(
			`with search_tokens as (
				select ?::varchar as token, ?::varchar::ubigint as token_hash, ?::uinteger as token_len,
				       ?::varchar::ubigint as sig0, ?::varchar::ubigint as sig1, ?::varchar::ubigint as sig2, ?::varchar::ubigint as sig3
			) select count(*) from search_tokens where `+pred,
			meta.Token, strconv.FormatUint(meta.Hash, 10), meta.Len,
			strconv.FormatUint(meta.Sig0, 10), strconv.FormatUint(meta.Sig1, 10),
			strconv.FormatUint(meta.Sig2, 10), strconv.FormatUint(meta.Sig3, 10), lower,
		).Scan(&matched)
		require.NoError(t, db.Close())
		require.NoError(t, err)
		require.Equal(t, 1, matched, "Unicode token predicate must match Go-lowercased token for %q", word)
	}
}

func TestTokenMetaAndRegexMatchDuckDBSQLBitForBit(t *testing.T) {
	t.Parallel()
	db, err := sql.Open("duckdb", "")
	require.NoError(t, err)
	defer db.Close()

	inputs := []string{
		"hello_world-123 /checkout?mode=fast#v2 café 雪 -0",
		"payment_retry_service a b db ok 003c01ccc301d321",
	}

	const sqlExpr = `
	with raw_toks as (
	  select unnest(list_concat(
	    regexp_extract_all(lower($1), '[\p{L}\p{N}_.:/?=&%#@+~-]+'),
	    regexp_extract_all(lower($1), '[\p{L}\p{N}]+')
	  )) as tok
	),
	toks as materialized (
	  select distinct tok, strlen(tok)::uinteger as token_len, hex(encode(tok)) as hx
	  from raw_toks where tok <> ''
	),
	tok_bits as materialized (
	  select
	    tok,
	    token_len,
	    ('0x' || substr(md5(tok), 1, 16))::ubigint as token_hash,
	    case when token_len < 3 then []::integer[] else
	      list_concat(
	        list_transform(range(1, token_len::bigint - 1), lambda i:
	          ((((('0x' || substr(hx, (i*2 - 1)::int, 2))::integer * 31) + ('0x' || substr(hx, (i*2 + 1)::int, 2))::integer) * 31) + ('0x' || substr(hx, (i*2 + 3)::int, 2))::integer) & 255
	        ),
	        list_transform(range(1, token_len::bigint - 1), lambda i:
	          ((((('0x' || substr(hx, (i*2 - 1)::int, 2))::integer * 131) + ('0x' || substr(hx, (i*2 + 1)::int, 2))::integer) * 131) + ('0x' || substr(hx, (i*2 + 3)::int, 2))::integer) & 255
	        )
	      )
	    end as bits
	  from toks
	)
	select
	  tok,
	  token_hash,
	  token_len,
	  (list_reduce(list_prepend(0::ubigint, list_transform(list_filter(bits, lambda p: p < 64), lambda p: 1::ubigint << (p & 63))), lambda a, c: a | c))::ubigint as sig0,
	  (list_reduce(list_prepend(0::ubigint, list_transform(list_filter(bits, lambda p: p >= 64 and p < 128), lambda p: 1::ubigint << (p & 63))), lambda a, c: a | c))::ubigint as sig1,
	  (list_reduce(list_prepend(0::ubigint, list_transform(list_filter(bits, lambda p: p >= 128 and p < 192), lambda p: 1::ubigint << (p & 63))), lambda a, c: a | c))::ubigint as sig2,
	  (list_reduce(list_prepend(0::ubigint, list_transform(list_filter(bits, lambda p: p >= 192), lambda p: 1::ubigint << (p & 63))), lambda a, c: a | c))::ubigint as sig3
	from tok_bits
	order by tok`

	for _, input := range inputs {
		goTokens := ExtractTokens(input)
		goMap := make(map[string]TokenMeta, len(goTokens))
		for _, tok := range goTokens {
			goMap[tok] = ComputeTokenMeta(tok)
		}

		rows, qErr := db.Query(sqlExpr, input)
		require.NoError(t, qErr)
		sqlTokens := make([]string, 0, len(goTokens))
		for rows.Next() {
			var got TokenMeta
			require.NoError(t, rows.Scan(&got.Token, &got.Hash, &got.Len, &got.Sig0, &got.Sig1, &got.Sig2, &got.Sig3))
			want, exists := goMap[got.Token]
			require.True(t, exists, "SQL produced unexpected token %q", got.Token)
			require.Equal(t, want, got, "token metadata mismatch for %q", got.Token)
			sqlTokens = append(sqlTokens, got.Token)
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
		require.ElementsMatch(t, goTokens, sqlTokens)
	}
}

func TestTokenStageInterningAndDeduplication(t *testing.T) {
	t.Parallel()
	ts := newTokenStage()
	logRoot := "a0000000-0000-4000-8000-000000000001"
	traceHex := "B0000000000040008000000000000001"
	traceCanon := "b0000000-0000-4000-8000-000000000001"

	// CanonicalRootUUID fast path vs uppercase / compact hex / invalid.
	got, err := CanonicalRootUUID("log", logRoot, logRoot)
	require.NoError(t, err)
	require.Equal(t, logRoot, got)
	got, err = CanonicalRootUUID("span", traceHex+":0000000000000001", "")
	require.NoError(t, err)
	require.Equal(t, traceCanon, got)
	_, err = CanonicalRootUUID("log", "not-a-uuid", "not-a-uuid")
	require.Error(t, err)

	// Single-visit log root with duplicate words in object entries must deduplicate
	// without allocating postSeen.
	logVal := "alpha beta alpha"
	require.NoError(t, ts.addObjectTokens(Object{
		Signal:    "log",
		Owner:     "log",
		RootKey:   logRoot,
		RecordKey: logRoot,
		Entries: []Entry{
			{KeyText: "alpha", NativeText: &logVal},
		},
	}))
	require.Len(t, ts.postings, 2)
	require.Nil(t, ts.postSeen, "single-visit roots should not allocate postSeen")

	// Direct addUniqueTokens on a second unique root still leaves postSeen nil,
	// and a repeat call on the same root backfills and deduplicates.
	logRoot2 := "a0000000-0000-4000-8000-000000000002"
	ts.addUniqueTokens(signalCodeLog, logRoot2, []string{"alpha", "zeta"})
	require.Nil(t, ts.postSeen, "distinct single-visit roots should not allocate postSeen")
	ts.addUniqueTokens(signalCodeLog, logRoot2, []string{"zeta", "omega"})
	require.NotNil(t, ts.postSeen)

	// Multi-object trace sharing the same root across spans must backfill and deduplicate.
	val1, val2 := "alpha gamma", "beta gamma delta"
	require.NoError(t, ts.addObjectTokens(Object{
		Signal:  "span",
		Owner:   "span",
		RootKey: traceHex + ":0000000000000001",
		Entries: []Entry{
			{KeyText: "http.method", NativeText: &val1},
		},
	}))
	require.NoError(t, ts.addObjectTokens(Object{
		Signal:  "span",
		Owner:   "span",
		RootKey: traceHex + ":0000000000000002",
		Entries: []Entry{
			{KeyText: "http.method", NativeText: &val2},
		},
	}))

	// Collect postings per (signal, rootID) and ensure exact uniqueness.
	byRoot := map[string][]string{}
	for _, packed := range ts.postings {
		r := ts.roots[packed>>32]
		tok := ts.tokens[uint32(packed)].Token
		k := strconv.Itoa(int(r.signal)) + ":" + r.rootID
		byRoot[k] = append(byRoot[k], tok)
	}
	require.ElementsMatch(t, []string{"alpha", "beta"}, byRoot["3:"+logRoot])
	require.ElementsMatch(t, []string{"alpha", "zeta", "omega"}, byRoot["3:"+logRoot2])
	require.ElementsMatch(t, []string{"http.method", "http", "method", "alpha", "gamma", "beta", "delta"}, byRoot["2:"+traceCanon])
}
