package searchindex

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/util"
	"github.com/stretchr/testify/require"
)

func referenceDigest(parts ...string) string {
	h := sha256.New()
	var size [8]byte
	for _, part := range parts {
		binary.LittleEndian.PutUint64(size[:], uint64(len(part)))
		h.Write(size[:])
		h.Write([]byte(part))
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func referenceOwnerFingerprint(o Object) string {
	identities := make([]string, 0, len(o.Entries))
	for _, e := range o.Entries {
		pathSlice := e.Path
		switch e.PathLen {
		case 1:
			pathSlice = []any{e.Path0}
		case 2:
			pathSlice = []any{e.Path0, e.Path1}
		}
		b, _ := json.Marshal(pathSlice)
		pkey := referenceDigest(o.Owner, string(b), e.Kind)
		vkey := e.NativeIdentity
		if vkey == "" {
			vkey = referenceDigest(e.Kind, e.Text)
		}
		identities = append(identities, pkey+vkey)
	}
	sort.Strings(identities)
	return referenceDigest(o.Signal, o.Owner, o.RootKey, o.RecordKey, o.ParentRef, o.ResourceRef, o.ScopeRef, strings.Join(identities, ""))
}

func TestDigestParity(t *testing.T) {
	t.Parallel()
	cases := [][]string{
		{},
		{""},
		{"empty"},
		{"missing"},
		{"string", ""},
		{"string", "POST"},
		{"int64", "42"},
		{"span", `["attributes","http.request.method"]`, "string"},
		{"a", strings.Repeat("x", digestStackLimit-17)}, // exact 511 total bytes
		{"a", strings.Repeat("x", digestStackLimit-16)}, // exact 512 total bytes
		{"a", strings.Repeat("x", digestStackLimit-15)}, // exact 513 total bytes
		{strings.Repeat("y", 1024), strings.Repeat("z", 2048)},
		{strings.Repeat("雪\x00\xff", 4000)},
		{"p1", "p2", "p3", "p4", "p5", "p6", "p7", "p8", "p9", "p10"},
	}
	for i, parts := range cases {
		require.Equal(t, referenceDigest(parts...), digest(parts...), "case %d", i)
	}
	require.Equal(t, referenceDigest("empty"), EmptyDigest)
	require.Equal(t, referenceDigest("bool", "true"), BoolDigest(true))
	require.Equal(t, referenceDigest("bool", "false"), BoolDigest(false))
	require.Equal(t, BoolDigest(true), Digest("bool", "true"))
	require.Equal(t, BoolDigest(false), Digest("bool", "false"))
	for _, v := range []float64{0, math.Copysign(0, -1), 1.5, -42.25, math.Inf(1), math.Inf(-1), math.NaN(), math.Float64frombits(0x7ff8000000000042), math.MaxFloat64, math.SmallestNonzeroFloat64} {
		want := referenceDigest("double", strconv.FormatUint(math.Float64bits(util.CanonicalDouble(v)), 16))
		require.Equal(t, want, DoubleDigest(v), "DoubleDigest(%v)", v)
	}
}

func TestJSONTextParity(t *testing.T) {
	t.Parallel()
	var cases []any
	cases = append(cases,
		nil,
		[]any(nil),
		[]any{},
		[]any{""},
		[]any{"attributes", "http.request.method"},
		[]any{"attributes", "a<b", "c>d", "e&f"},
		[]any{"<script>&"},
		[]any{"attributes", "quote\"slash\\ctrl\x00\x08\x1f\n\r\t"},
		[]any{"attributes", "line\u2028sep"},
		[]any{"attributes", "para\u2029sep"},
		[]any{"\u2028"},
		[]any{"\u2029"},
		[]any{"attributes", "café", "雪", "🚀"},
		[]any{"attributes", "invalid\xff\xfeutf8"},
		[]any{"attributes", "\x7f"},
		[]any{"attributes", uint32(0), "nested"},
		[]any{int64(7)},
		[]any{strings.Repeat("a", 300)},
		[]any{"attributes", strings.Repeat("k", 300)},
		[]any{"attributes", strings.Repeat("k", 150), strings.Repeat("v", 150)},
		map[string]any{"k": "v<1>&2"},
		"plain-scalar",
	)
	// Exercise every single ASCII byte 0x00..0x7f in 1-, 2-, and 3-element paths.
	for b := 0; b < 128; b++ {
		s := "a" + string(byte(b)) + "b"
		cases = append(cases,
			[]any{s},
			[]any{"attributes", s},
			[]any{"attributes", s, "leaf"},
		)
	}
	for i, v := range cases {
		wantBytes, err := json.Marshal(v)
		require.NoError(t, err)
		require.Equal(t, string(wantBytes), jsonText(v), "case %d (%#v)", i, v)
	}
	// Also verify jsonText1 / jsonText2 directly on HTML/separator/long cases.
	for _, s := range []string{"", "simple.key", "a<b", "c>d", "e&f", "x\"y\\z", "\x00", "\x1f", "\x7f", "\u2028", "\u2029", "雪", "\xff", strings.Repeat("q", 200)} {
		b1, _ := json.Marshal([]any{s})
		require.Equal(t, string(b1), jsonText1(s), "jsonText1(%q)", s)
		b2, _ := json.Marshal([]any{"attributes", s})
		require.Equal(t, string(b2), jsonText2("attributes", s), "jsonText2(%q)", s)
	}
}

func TestOwnerFingerprintParity(t *testing.T) {
	t.Parallel()

	small := Object{
		Ref:         "log:log:1",
		Signal:      "log",
		Owner:       "log",
		RootKey:     "10000000-0000-4000-8000-000000000001",
		RecordKey:   "10000000-0000-4000-8000-000000000001",
		ResourceRef: "resource:r1",
		ScopeRef:    "scope:s1",
		Entries: []Entry{
			{Path0: "body", PathLen: 1, Kind: "string", Text: "ok"},
		},
	}
	empty := Object{
		Ref:       "span:span:empty",
		Signal:    "span",
		Owner:     "span",
		RootKey:   "r",
		RecordKey: "k",
	}

	large := Object{
		Ref:         "span:span:large",
		Signal:      "span",
		Owner:       "span",
		RootKey:     "30000000000040008000000000000001:0000000000000001",
		RecordKey:   "30000000000040008000000000000001:0000000000000001",
		ParentRef:   "span:span:parent",
		ResourceRef: "resource:r1",
		ScopeRef:    "scope:s1",
		Entries: []Entry{
			{Path0: "attributes", Path1: "z.key", PathLen: 2, Kind: "string", Text: "v1", NativeIdentity: referenceDigest("string", "v1"), Attribute: true, KeyText: "z.key"},
			{Path0: "attributes", Path1: "a<b&c>d", PathLen: 2, Kind: "string", Text: "v2", NativeIdentity: referenceDigest("string", "v2"), Attribute: true, KeyText: "a<b&c>d"},
			{Path0: "attributes", Path1: "sep\u2028\u2029", PathLen: 2, Kind: "int64", Text: "42", NativeIdentity: referenceDigest("int64", "42"), Attribute: true, KeyText: "sep\u2028\u2029"},
			{Path0: "attributes", Path1: "", PathLen: 2, Kind: "string", Text: "empty-key", Attribute: true, KeyText: ""},
			{Path: []any{"attributes", "nested", uint32(0)}, Kind: "bool", Text: "true", NativeIdentity: referenceDigest("bool", "true"), Attribute: true},
			{Path: []any{"attributes", "dup"}, Kind: "string", Text: "b", NativeIdentity: referenceDigest("string", "b"), Attribute: true, KeyText: "dup"},
			{Path: []any{"attributes", "dup"}, Kind: "string", Text: "a", NativeIdentity: referenceDigest("string", "a"), Attribute: true, KeyText: "dup"},
		},
	}
	require.NoError(t, large.AddStrings(map[string]any{
		"traceId":        "30000000000040008000000000000001",
		"spanId":         "0000000000000001",
		"parentSpanId":   nil,
		"name":           "GET /health",
		"statusMessage":  "",
		"traceState":     "",
		"kind":           "Server",
		"status":         "Ok",
		"severityNumber": "9",
		"customField":    "extra",
	}))

	for _, obj := range []Object{empty, small, large} {
		require.Equal(t, referenceOwnerFingerprint(obj), obj.Fingerprint(), "Fingerprint mismatch for %s", obj.Ref)
	}
}

func TestEncodeStringSliceEdgeCases(t *testing.T) {
	t.Parallel()

	// Empty and nil slices return ok=false (handled by jsonText before calling encodeStringSlice).
	for _, slice := range [][]any{nil, {}} {
		got, ok := encodeStringSlice(slice)
		require.False(t, ok)
		require.Empty(t, got)
	}

	// Non-string and unsafe ASCII elements fall back cleanly.
	for _, slice := range [][]any{
		{"attributes", uint32(0), "leaf"},
		{"attributes", "a<b", "leaf"},
		{"attributes", "quote\"", "leaf"},
		{"attributes", "sep\u2028", "leaf"},
		{"attributes", "café", "leaf"},
	} {
		got, ok := encodeStringSlice(slice)
		require.False(t, ok)
		require.Empty(t, got)
		wantBytes, err := json.Marshal(slice)
		require.NoError(t, err)
		require.Equal(t, string(wantBytes), jsonText(slice))
	}

	// Exact boundary around the 256-byte stack buffer (255, 256, 257 bytes).
	for _, targetLen := range []int{255, 256, 257} {
		// ["a","b","<fill>"] has overhead 12 bytes: ["a","b",""] = 12.
		fill := strings.Repeat("x", targetLen-12)
		slice := []any{"a", "b", fill}
		got, ok := encodeStringSlice(slice)
		require.True(t, ok)
		require.Len(t, got, targetLen)
		wantBytes, err := json.Marshal(slice)
		require.NoError(t, err)
		require.Equal(t, string(wantBytes), got)
	}

	// Cap boundary tests: exact fit succeeds, one byte over falls back cleanly.
	slice3 := []any{"aa", "bb", "cc"} // `["aa","bb","cc"]` = 16 bytes
	got, ok := encodeStringSliceWithCap(slice3, 16)
	require.True(t, ok)
	require.Equal(t, `["aa","bb","cc"]`, got)

	got, ok = encodeStringSliceWithCap(slice3, 15)
	require.False(t, ok)
	require.Empty(t, got)

	// Element count exceeding maxBytes/3 rejects immediately before accumulating.
	got, ok = encodeStringSliceWithCap([]any{"", "", ""}, 8) // 3 > 8/3 (2)
	require.False(t, ok)
	require.Empty(t, got)

	// Tightest valid empty-string slice fits exactly at 3*len + 1 = 10 bytes.
	got, ok = encodeStringSliceWithCap([]any{"", "", ""}, 10)
	require.True(t, ok)
	require.Equal(t, `["","",""]`, got)

	// Single element exceeding maxBytes-2 rejects cleanly.
	got, ok = encodeStringSliceWithCap([]any{strings.Repeat("z", 10)}, 11)
	require.False(t, ok)
	require.Empty(t, got)

	// Non-positive or over-cap maxBytes clamps safely to maxEncodedStringSliceBytes.
	for _, capArg := range []int{0, -1, maxEncodedStringSliceBytes + 1} {
		got, ok = encodeStringSliceWithCap(slice3, capArg)
		require.True(t, ok)
		require.Equal(t, `["aa","bb","cc"]`, got)
	}
}
