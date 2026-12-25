package texttokens

import (
	"fmt"
	"math"
	"strings"
	"testing"

	pv "github.com/apache/arrow-go/v18/parquet/variant"
	"github.com/stretchr/testify/require"
)

func TestMatchesWordAndMask(t *testing.T) {
	t.Parallel()
	tokens := ExtractTokens("HTTP/2 200 status=error alpha-beta_v1")
	require.Equal(t, uint64(0b01011), MatchTermsMask(tokens, [][]string{
		{"status"},
		{"alph"},
		{"al"},
		{"beta", "200"},
	}))
}

func TestCompiledTermsStreamingParity(t *testing.T) {
	t.Parallel()
	longPrefix := strings.Repeat("a", MaxTokenBytes+12)
	longUTF8 := strings.Repeat("é", MaxTokenBytes) // 512 bytes, multi-byte rune boundary

	inputs := []string{
		"",
		"HTTP/2 200 status=error alpha-beta_v1",
		"POST /api/v1/payment?retry=1&mode=fast#frag",
		"upstream timeout waiting for payment gateway",
		longPrefix + "_timeout",
		longPrefix + "tailonly",
		"München Straße İstanbul Ωmega ٣٤٥ café_timeout",
		longUTF8 + "_needle",
		"...---...",
		"a.b c/d -123 1.234567e+06",
	}

	termSets := [][][]string{
		{},
		{{}},
		{{""}, {"timeout"}},
		{
			{"status"},
			{"alph"},
			{"al"},
			{"beta", "200"},
			{"timeout"},
			{"tailonly"},
			{"münchen"},
			{"straße"},
			{"needle"},
			{"a"},
			{"b"},
			{"123"},
			{"-123"},
			{"1.234567e+06"},
			{"payment", "timeout"},
			{"nonexistent"},
		},
	}

	// Add a >64-unique-word term set to test the wide path.
	wideTerms := make([][]string, 0, 64)
	for i := range 40 {
		wideTerms = append(wideTerms, []string{
			fmt.Sprintf("w%02da", i),
			fmt.Sprintf("w%02db", i),
		})
	}
	wideTerms = append(wideTerms, []string{"timeout", "payment"})
	termSets = append(termSets, wideTerms)

	var state TermMatchState
	for ti, terms := range termSets {
		ct := CompileTerms(terms)
		for ii, input := range inputs {
			want := MatchTermsMask(ExtractTokens(input), terms)
			state.Reset(ct)
			state.MatchText(input)
			got := state.Mask()
			require.Equal(t, want, got, "termSet=%d input=%d (%q)", ti, ii, input)
		}
	}
}

func buildTestVariant(t *testing.T, fn func(b *pv.Builder)) pv.Value {
	t.Helper()
	var b pv.Builder
	fn(&b)
	v, err := b.Build()
	require.NoError(t, err)
	return v
}

func TestCompiledTermsVariantParity(t *testing.T) {
	t.Parallel()
	v := buildTestVariant(t, func(b *pv.Builder) {
		root := b.Offset()
		var fields []pv.FieldEntry
		add := func(k string, fn func() error) {
			fields = append(fields, b.NextField(root, k))
			require.NoError(t, fn())
		}
		add("http.response.status_code", func() error { return b.AppendInt(int64(500)) })
		add("negative.num", func() error { return b.AppendInt(int64(-42)) })
		add("ratio", func() error { return b.AppendFloat64(1.234567875e6) })
		add("retry", func() error { return b.AppendBool(true) })
		add("empty", func() error { return b.AppendBool(false) })
		add("zero", func() error { return b.AppendNull() })
		add("bytes", func() error { return b.AppendBinary([]byte("hello-world")) })
		add("nested", func() error {
			nStart := b.Offset()
			var nFields []pv.FieldEntry
			nFields = append(nFields, b.NextField(nStart, "reason"))
			require.NoError(t, b.AppendString("socket timeout"))
			nFields = append(nFields, b.NextField(nStart, "items"))
			aStart := b.Offset()
			var elems []int
			elems = append(elems, b.NextElement(aStart))
			require.NoError(t, b.AppendString("alpha"))
			elems = append(elems, b.NextElement(aStart))
			require.NoError(t, b.AppendInt(99))
			elems = append(elems, b.NextElement(aStart))
			require.NoError(t, b.AppendNull())
			elems = append(elems, b.NextElement(aStart))
			require.NoError(t, b.AppendString("München"))
			require.NoError(t, b.FinishArray(aStart, elems))
			return b.FinishObject(nStart, nFields)
		})
		require.NoError(t, b.FinishObject(root, fields))
	})

	terms := [][]string{
		{"500"},
		{"-42"},
		{"42"},
		{"1.234567875e+06"},
		{"true"},
		{"false"},
		{"null"},
		{"aGVsbG8td29ybGQ="}, // uppercase should not match lowercase query contract
		{"agvsbg8td29ybgq="},
		{"timeout", "500"},
		{"münchen"},
		{"99"},
		{"http.response.status_code"},
		{"missing"},
	}

	seen := map[string]struct{}{}
	toks, err := AppendVariantValueTokens(nil, seen, v, false)
	require.NoError(t, err)
	want := MatchTermsMask(toks, terms)

	ct := CompileTerms(terms)
	var state TermMatchState
	state.Reset(ct)
	require.NoError(t, state.MatchVariantValue(v, false))
	require.Equal(t, want, state.Mask())

	// Special floats (NaN, +Inf, -Inf) parity check.
	for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		fv := buildTestVariant(t, func(b *pv.Builder) {
			root := b.Offset()
			fields := []pv.FieldEntry{b.NextField(root, "f")}
			require.NoError(t, b.AppendFloat64(f))
			require.NoError(t, b.FinishObject(root, fields))
		})
		seen = map[string]struct{}{}
		ftoks, err := AppendVariantValueTokens(nil, seen, fv, false)
		require.NoError(t, err)
		fterms := [][]string{{"nan"}, {"+inf"}, {"-inf"}, {"inf"}}
		state.Reset(CompileTerms(fterms))
		require.NoError(t, state.MatchVariantValue(fv, false))
		require.Equal(t, MatchTermsMask(ftoks, fterms), state.Mask())
	}
}
