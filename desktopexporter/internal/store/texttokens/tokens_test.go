package texttokens

import (
	"crypto/md5"
	"encoding/binary"
	"fmt"
	"math"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	pv "github.com/apache/arrow-go/v18/parquet/variant"
	"github.com/stretchr/testify/require"
)

var (
	refSplitText    = regexp.MustCompile(`[^\p{L}\p{N}_.:/?=&%#@+~-]+`)
	refPlainTokenRe = regexp.MustCompile(`[\p{L}\p{N}]+`)
)

func refSplitWords(value string) []string {
	parts := refSplitText.Split(value, -1)
	words := parts[:0]
	for _, word := range parts {
		if word != "" {
			words = append(words, word)
		}
	}
	return words
}

func refCapTokenBytes(tok string, limit int) string {
	if len(tok) <= limit {
		return tok
	}
	cut := 0
	for i := range tok {
		if i > limit {
			break
		}
		cut = i
	}
	return tok[:cut]
}

func refAppendExtractedTokens(dst []string, seen map[string]struct{}, text string) []string {
	if text == "" {
		return dst
	}
	lower := strings.ToLower(text)
	add := func(tok string) {
		if tok == "" {
			return
		}
		tok = refCapTokenBytes(tok, MaxTokenBytes)
		if tok == "" {
			return
		}
		if _, ok := seen[tok]; ok {
			return
		}
		seen[tok] = struct{}{}
		dst = append(dst, tok)
	}
	for _, tok := range refSplitWords(lower) {
		add(tok)
	}
	for _, tok := range refPlainTokenRe.FindAllString(lower, -1) {
		add(tok)
	}
	return dst
}

func refSignatureMask(lowerTerm string) [4]uint64 {
	var sigs [4]uint64
	if len(lowerTerm) < 3 {
		return sigs
	}
	for i := 0; i+2 < len(lowerTerm); i++ {
		b0 := uint32(lowerTerm[i])
		b1 := uint32(lowerTerm[i+1])
		b2 := uint32(lowerTerm[i+2])
		h1 := ((b0*31+b1)*31 + b2) & 255
		h2 := ((b0*131+b1)*131 + b2) & 255
		sigs[h1>>6] |= uint64(1) << (h1 & 63)
		sigs[h2>>6] |= uint64(1) << (h2 & 63)
	}
	return sigs
}

func refTokenHash(lowerToken string) uint64 {
	sum := md5.Sum([]byte(lowerToken))
	return binary.BigEndian.Uint64(sum[:8])
}

func refComputeTokenMeta(lowerToken string) TokenMeta {
	sigs := refSignatureMask(lowerToken)
	return TokenMeta{
		Token: lowerToken,
		Hash:  refTokenHash(lowerToken),
		Len:   uint32(len(lowerToken)),
		Sig0:  sigs[0],
		Sig1:  sigs[1],
		Sig2:  sigs[2],
		Sig3:  sigs[3],
	}
}

func assertExactTokenParity(t *testing.T, input string) {
	t.Helper()

	wantWords := refSplitWords(input)
	gotWords := SplitWords(input)
	require.Equal(t, wantWords, gotWords, "SplitWords mismatch for %q", input)

	wantTokens := refAppendExtractedTokens(nil, map[string]struct{}{}, input)
	gotTokens := AppendExtractedTokens(nil, map[string]struct{}{}, input)
	require.Equal(t, wantTokens, gotTokens, "AppendExtractedTokens mismatch for %q", input)

	for _, tok := range gotTokens {
		require.Equal(t, refComputeTokenMeta(tok), ComputeTokenMeta(tok), "ComputeTokenMeta mismatch for token %q", tok)
	}
}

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

func TestParityAgainstRegexOracle(t *testing.T) {
	t.Parallel()

	// Build a string with >20 mixed compound words interleaved with plain words
	// to exercise any fixed-size stack buffer overflow path.
	var manyMixed strings.Builder
	for i := range 24 {
		if i > 0 {
			manyMixed.WriteString(" plainword ")
		}
		manyMixed.WriteString("key_")
		manyMixed.WriteString(strings.Repeat("a", (i%4)+1))
		manyMixed.WriteString(".val-")
		manyMixed.WriteString(strings.Repeat("B", (i%3)+1))
	}

	cases := []struct {
		name  string
		input string
	}{
		{name: "empty", input: ""},
		{name: "spaces_only", input: "   \t\n\r  "},
		{name: "delimiters_only", input: "!$^*()[]{}|\\;,'\"<>`"},
		{name: "separators_only", input: "_.:/?=&%#@+~-"},
		{name: "single_lowercase_word", input: "localhost"},
		{name: "single_uppercase_word", input: "GET"},
		{name: "single_mixed_case_word", input: "CheckoutService"},
		{name: "ascii_identifiers", input: "http.request.method db_system user-id camelCase PascalCase ALL_CAPS_123"},
		{name: "urls", input: "https://user:pass@api.example.com:8443/api/v1/payment-service?user=Alice_99&retry=true%20ok#frag~1+2"},
		{name: "file_paths", input: `/usr/local/bin/otel-desktop-viewer C:\Users\Moya\app\main_test.go ./internal/store/tokens.go`},
		{name: "json_snippet", input: `{"level":"ERROR","service":"checkout","nested":{"user_id":"u_42","ok":true,"count":0,"ratio":-0.25},"tags":["a-1","B_2"]}`},
		{name: "uuids_and_hex", input: "550e8400-e29b-41d4-a716-446655440000 003c01ccc301d321 0AF7651916CD43DD8448EB211C80319C"},
		{name: "stack_trace", input: "java.lang.NullPointerException: Cannot invoke \"com.acme.PaymentService.charge(String)\" because \"this.svc\" is null\n\tat com.acme.CheckoutController.handle(CheckoutController.java:142)\n\tat net.handler.HttpRouter.dispatch(HttpRouter.java:88)"},
		{name: "sql_statement", input: "SELECT o.id, o.user_id FROM order_items o WHERE o.status = 'PENDING' AND o.total >= 100.50 ORDER BY o.created_at DESC"},
		{name: "numbers", input: "0 -0 42 -123 3.14159 1.234e+06 0xdeadbeef 100%"},
		{name: "punctuation_soup", input: "a!b\"c#d$e%f&g'h(i)j*k+l,m-n.o/p:q;r<s=t>u?v@w[x\\y]z^A_B`C{D|E}F~G"},
		{name: "leading_and_trailing_separators", input: "_a b_ ___ -a- /a/b/ .x. :y:"},
		{name: "duplicate_words_and_subtokens", input: "foo_bar foo bar FOO_BAR bar_foo"},
		{name: "cap_ascii_exact_255", input: strings.Repeat("a", 255)},
		{name: "cap_ascii_exact_256", input: strings.Repeat("a", 256)},
		{name: "cap_ascii_257", input: strings.Repeat("a", 257)},
		{name: "cap_ascii_uppercase_300", input: strings.Repeat("A", 300)},
		{name: "cap_plain_straddles_256", input: strings.Repeat("a", 250) + "_" + strings.Repeat("b", 20)},
		{name: "cap_plain_past_256", input: strings.Repeat("a", 256) + "_xyz"},
		{name: "cap_prefix_collision_256", input: strings.Repeat("a", 256) + "_foo " + strings.Repeat("a", 256) + "_bar"},
		{name: "cap_uppercase_plain_past_256", input: strings.Repeat("A", 256) + "_XYZ " + strings.Repeat("B", 250) + "_" + strings.Repeat("C", 20)},
		{name: "cap_utf8_2byte_boundary", input: strings.Repeat("a", 255) + "é" + "_tail"},
		{name: "cap_utf8_3byte_boundary_254", input: strings.Repeat("a", 254) + "雪" + "_tail"},
		{name: "cap_utf8_3byte_boundary_255", input: strings.Repeat("a", 255) + "雪" + "_tail"},
		{name: "cap_utf8_3byte_only", input: strings.Repeat("雪", 100)},
		{name: "cap_utf8_4byte_letter_boundary_253", input: strings.Repeat("a", 253) + "𐐀" + "_ok"},
		{name: "cap_utf8_4byte_letter_boundary_254", input: strings.Repeat("a", 254) + "𐐀" + "_ok"},
		{name: "cap_utf8_4byte_letter_boundary_255", input: strings.Repeat("a", 255) + "𐐀" + "_ok"},
		{name: "cap_utf8_4byte_number_boundary", input: strings.Repeat("𝟡", 70)},
		{name: "cap_emoji_delimiter_mid_word", input: strings.Repeat("a", 254) + "😀" + strings.Repeat("b", 10)},
		{name: "mixed_unicode_scripts", input: "café 雪 こんにちは Привет_Мир שלום مرحبا_123 नमस्ते 안녕²³¹¼½¾"},
		{name: "turkish_and_kelvin_and_german", input: "İSTANBUL I ı i Kelvin_300K Straße_ẞ ΣΟΦΟΣ_ς"},
		{name: "case_fold_byte_expansion_at_256", input: strings.Repeat("a", 254) + "Ⱥ" + "_end " + strings.Repeat("a", 253) + "Ⱦ" + "_end"},
		{name: "case_fold_byte_shrink_at_256", input: strings.Repeat("K", 257) + "_end " + strings.Repeat("İ", 257)},
		{name: "invalid_utf8_isolated", input: "\xff\xfe\x80\xbf"},
		{name: "invalid_utf8_mixed_ascii", input: "hello\xffworld_foo\x80bar/baz\xc3\x28UPPER\xfe_case"},
		{name: "invalid_utf8_mixed_unicode", input: "café\xff雪_test\xfeİ_K"},
		{name: "utf8_replacement_char", input: "foo\ufffdbar_\ufffd_baz"},
		{name: "many_mixed_words_overflow", input: manyMixed.String()},
		{name: "many_mixed_words_overflow_unicode", input: manyMixed.String() + " café_雪_123 " + manyMixed.String()},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assertExactTokenParity(t, tc.input)
		})
	}
}

func TestAppendExtractedTokensPrepopulatedSeenAndDst(t *testing.T) {
	t.Parallel()

	// Pre-populate seen with a compound token (without its plain sub-tokens) and
	// a pre-existing token in dst to verify exact deduplication and ordering.
	inputs := []string{
		"GET",
		"http.request.method",
		"ERROR connecting to /api/v1/payment-service?user=Alice_99",
		"GET",
		"café_雪",
		"foo_bar",
		strings.Repeat("a", 256) + "_tail",
	}

	wantDst := []string{"preexisting"}
	wantSeen := map[string]struct{}{
		"preexisting": {},
		"foo_bar":     {},
		"get":         {},
	}
	gotDst := []string{"preexisting"}
	gotSeen := map[string]struct{}{
		"preexisting": {},
		"foo_bar":     {},
		"get":         {},
	}

	for _, in := range inputs {
		wantDst = refAppendExtractedTokens(wantDst, wantSeen, in)
		gotDst = AppendExtractedTokens(gotDst, gotSeen, in)
		require.Equal(t, wantDst, gotDst, "mismatch after input %q", in)
		require.Equal(t, wantSeen, gotSeen, "seen map mismatch after input %q", in)
	}
}

func TestExhaustiveRuneAndByteClassificationParity(t *testing.T) {
	t.Parallel()

	// Verify every single raw byte 0x00..0xFF (including control chars and invalid UTF-8).
	for b := range 256 {
		s := "a" + string([]byte{byte(b)}) + "b"
		wantW := refSplitWords(s)
		gotW := SplitWords(s)
		require.Equal(t, wantW, gotW, "SplitWords mismatch for byte 0x%02x", b)

		wantT := refAppendExtractedTokens(nil, map[string]struct{}{}, s)
		gotT := AppendExtractedTokens(nil, map[string]struct{}{}, s)
		require.Equal(t, wantT, gotT, "AppendExtractedTokens mismatch for byte 0x%02x", b)
	}

	// Verify every valid Unicode scalar value [0, utf8.MaxRune] matches the exact
	// regex character classes for both SplitWords and plainTokenRe.
	for r := rune(0); r <= utf8.MaxRune; r++ {
		if r >= 0xD800 && r <= 0xDFFF {
			continue
		}
		s := string(r)
		wantWord := !refSplitText.MatchString(s)
		gotWords := SplitWords(s)
		gotWord := len(gotWords) == 1 && gotWords[0] == s
		if wantWord != gotWord {
			t.Fatalf("word-rune mismatch at U+%04X (%q): want %v, got %v", r, s, wantWord, gotWord)
		}

		// Wrap with '_' so a plain rune produces both "_<r>" and "<r>", whereas
		// a separator or delimiter produces a different token list.
		wrapped := "_" + s
		wantToks := refAppendExtractedTokens(nil, map[string]struct{}{}, wrapped)
		gotToks := AppendExtractedTokens(nil, map[string]struct{}{}, wrapped)
		if len(wantToks) != len(gotToks) {
			t.Fatalf("token len mismatch at U+%04X (%q): want %q, got %q", r, s, wantToks, gotToks)
		}
		for i := range wantToks {
			if wantToks[i] != gotToks[i] {
				t.Fatalf("token[%d] mismatch at U+%04X (%q): want %q, got %q", i, r, s, wantToks, gotToks)
			}
		}
	}
}

func FuzzAppendExtractedTokens(f *testing.F) {
	seeds := []string{
		"",
		"   ",
		"GET",
		"http.request.method",
		"/api/v1/payment-service?user=Alice_99&mode=FAST#v2",
		"SELECT id, user_id FROM order_items WHERE status = 'PENDING'",
		`{"error":"NullPointerException","code":500,"trace_id":"0af7651916cd43dd"}`,
		"café 雪 İ K こんにちは 𐐀 𝟡 Straße_ẞ",
		strings.Repeat("a", 256) + "_xyz",
		strings.Repeat("雪", 90) + "_end",
		"hello\xffworld\xfe_UPPER\x80café",
		"_.:/?=&%#@+~-",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, input string) {
		wantWords := refSplitWords(input)
		gotWords := SplitWords(input)
		if len(wantWords) != len(gotWords) {
			t.Fatalf("SplitWords len mismatch for %q: want %q, got %q", input, wantWords, gotWords)
		}
		for i := range wantWords {
			if wantWords[i] != gotWords[i] {
				t.Fatalf("SplitWords[%d] mismatch for %q: want %q, got %q", i, input, wantWords, gotWords)
			}
		}

		wantTokens := refAppendExtractedTokens(nil, map[string]struct{}{}, input)
		gotTokens := AppendExtractedTokens(nil, map[string]struct{}{}, input)
		if len(wantTokens) != len(gotTokens) {
			t.Fatalf("AppendExtractedTokens len mismatch for %q: want %q, got %q", input, wantTokens, gotTokens)
		}
		for i := range wantTokens {
			if wantTokens[i] != gotTokens[i] {
				t.Fatalf("AppendExtractedTokens[%d] mismatch for %q: want %q, got %q", i, input, wantTokens, gotTokens)
			}
			wantMeta := refComputeTokenMeta(wantTokens[i])
			gotMeta := ComputeTokenMeta(gotTokens[i])
			if wantMeta != gotMeta {
				t.Fatalf("ComputeTokenMeta mismatch for token %q: want %+v, got %+v", gotTokens[i], wantMeta, gotMeta)
			}
		}

		// Also verify repeated calls sharing dst/seen behave identically.
		wantSeen := map[string]struct{}{}
		gotSeen := map[string]struct{}{}
		w2 := refAppendExtractedTokens(nil, wantSeen, input)
		w2 = refAppendExtractedTokens(w2, wantSeen, strings.ToUpper(input))
		g2 := AppendExtractedTokens(nil, gotSeen, input)
		g2 = AppendExtractedTokens(g2, gotSeen, strings.ToUpper(input))
		if len(w2) != len(g2) {
			t.Fatalf("second-call len mismatch for %q: want %q, got %q", input, w2, g2)
		}
		for i := range w2 {
			if w2[i] != g2[i] {
				t.Fatalf("second-call[%d] mismatch for %q: want %q, got %q", i, input, w2, g2)
			}
		}
	})
}

var (
	benchSinkStrings []string
	benchSinkMeta    TokenMeta
)

func BenchmarkAppendExtractedTokens(b *testing.B) {
	cases := []struct {
		name  string
		input string
	}{
		{
			name:  "AttrKey",
			input: "http.response.status_code",
		},
		{
			name:  "ShortLowerValue",
			input: "checkout-service",
		},
		{
			name:  "ShortUpperValue",
			input: "GET",
		},
		{
			name:  "URL",
			input: "https://api.example.com:8443/api/v1/payment-service/charges?user=Alice_99&trace_id=0af7651916cd43dd8448eb211c80319c#retry",
		},
		{
			name:  "SQL",
			input: "SELECT o.id, o.user_id, o.total_cents FROM order_items o JOIN accounts a ON a.id = o.account_id WHERE o.status = 'PENDING' AND o.created_at >= '2026-12-01T00:00:00Z' ORDER BY o.id DESC LIMIT 50",
		},
		{
			name:  "ErrorMessage",
			input: "rpc error: code = DeadlineExceeded desc = context deadline exceeded calling payment-service.prod.svc.cluster.local:9090 after 5002ms (attempt 3/3, request_id=req-9f8e7d6c-4b3a-4120-8e1f-1a2b3c4d5e6f)",
		},
		{
			name: "StackTrace",
			input: "java.lang.NullPointerException: Cannot invoke \"com.acme.payment.PaymentService.charge(String)\" because \"this.paymentService\" is null\n" +
				"\tat com.acme.checkout.CheckoutController.submitOrder(CheckoutController.java:142)\n" +
				"\tat com.acme.checkout.CheckoutController.handleRequest(CheckoutController.java:89)\n" +
				"\tat com.acme.http.AuthMiddleware.invoke(AuthMiddleware.java:54)\n" +
				"\tat com.acme.http.TracingFilter.doFilter(TracingFilter.java:77)\n" +
				"\tat io.netty.channel.AbstractChannelHandlerContext.invokeChannelRead(AbstractChannelHandlerContext.java:444)\n" +
				"\tat io.netty.channel.DefaultChannelPipeline.fireChannelRead(DefaultChannelPipeline.java:919)",
		},
		{
			name:  "JSONPayload",
			input: `{"timestamp":"2026-12-25T23:12:15.123Z","level":"ERROR","service":"checkout-api","trace_id":"0af7651916cd43dd8448eb211c80319c","span_id":"b7ad6b7169203331","http":{"method":"POST","path":"/api/v2/orders/checkout","status":504},"error":{"type":"TimeoutException","retryable":true,"upstream":"payment-gateway.internal:443"}}`,
		},
		{
			name:  "UnicodeText",
			input: "café 雪 こんにちは payment_retry_service /api/v1/checkout?city=İSTANBUL&temp=300K&user=Μαρία_99",
		},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			seen := make(map[string]struct{}, 64)
			dst := make([]string, 0, 64)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				clear(seen)
				dst = AppendExtractedTokens(dst[:0], seen, tc.input)
			}
			benchSinkStrings = dst
		})
	}

	b.Run("IngestObjectBatch", func(b *testing.B) {
		entries := []string{
			"service.name", "checkout-service",
			"service.version", "2.14.3",
			"http.request.method", "POST",
			"http.response.status_code", "504",
			"url.full", "https://api.example.com/api/v1/payment-service?user=alice_99&attempt=3",
			"net.peer.name", "payment-service.prod.svc.cluster.local",
			"db.system", "postgresql",
			"db.statement", "SELECT id, status FROM orders WHERE account_id = $1 AND status = 'PENDING'",
			"error.type", "DeadlineExceeded",
			"exception.message", "context deadline exceeded calling payment-service after 5002ms",
			"otel.scope.name", "go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp",
			"trace_id", "0af7651916cd43dd8448eb211c80319c",
		}
		seen := make(map[string]struct{}, 128)
		dst := make([]string, 0, 128)
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			clear(seen)
			dst = dst[:0]
			for _, e := range entries {
				dst = AppendExtractedTokens(dst, seen, e)
			}
		}
		benchSinkStrings = dst
	})

	b.Run("ShortUpperAlreadySeen", func(b *testing.B) {
		seen := map[string]struct{}{"get": {}, "error": {}, "http/1.1": {}, "http": {}, "1": {}}
		dst := make([]string, 0, 16)
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			dst = dst[:0]
			dst = AppendExtractedTokens(dst, seen, "GET")
			dst = AppendExtractedTokens(dst, seen, "ERROR")
			dst = AppendExtractedTokens(dst, seen, "HTTP/1.1")
		}
		benchSinkStrings = dst
	})
}

func BenchmarkSplitWords(b *testing.B) {
	queries := []string{
		"payment-service timeout /api/v1/charges status=504",
		"café 雪 İSTANBUL",
	}
	b.ReportAllocs()
	for b.Loop() {
		for _, q := range queries {
			benchSinkStrings = SplitWords(q)
		}
	}
}

func BenchmarkComputeTokenMeta(b *testing.B) {
	tokens := []string{
		"http.response.status_code",
		"/api/v1/payment-service?user=alice_99",
		"0af7651916cd43dd8448eb211c80319c",
		"error",
	}
	b.ReportAllocs()
	for b.Loop() {
		for _, tok := range tokens {
			benchSinkMeta = ComputeTokenMeta(tok)
		}
	}
}
