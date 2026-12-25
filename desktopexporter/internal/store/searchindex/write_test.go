package searchindex

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"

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
		b, _ := json.Marshal(e.Path)
		pkey := referenceDigest(o.Owner, string(b), e.Kind)
		vkey := e.NativeIdentity
		if vkey == "" {
			val := ""
			if e.NativeText != nil {
				val = *e.NativeText
			}
			vkey = referenceDigest(e.Kind, val)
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
	strPtr := func(s string) *string { return &s }

	small := Object{
		Ref:         "log:log:1",
		Signal:      "log",
		Owner:       "log",
		RootKey:     "10000000-0000-4000-8000-000000000001",
		RecordKey:   "10000000-0000-4000-8000-000000000001",
		ResourceRef: "resource:r1",
		ScopeRef:    "scope:s1",
		Entries: []Entry{
			{Path: []any{"body"}, Kind: "string", NativeText: strPtr("ok")},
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
			{Path: []any{"attributes", "z.key"}, Kind: "string", NativeText: strPtr("v1"), NativeIdentity: referenceDigest("string", "v1"), Attribute: true, KeyText: "z.key"},
			{Path: []any{"attributes", "a<b&c>d"}, Kind: "string", NativeText: strPtr("v2"), NativeIdentity: referenceDigest("string", "v2"), Attribute: true, KeyText: "a<b&c>d"},
			{Path: []any{"attributes", "sep\u2028\u2029"}, Kind: "int64", NativeText: strPtr("42"), NativeIdentity: referenceDigest("int64", "42"), Attribute: true, KeyText: "sep\u2028\u2029"},
			{Path: []any{"attributes", "nested", uint32(0)}, Kind: "bool", NativeText: strPtr("true"), NativeIdentity: referenceDigest("bool", "true"), Attribute: true},
			{Path: []any{"attributes", "dup"}, Kind: "string", NativeText: strPtr("b"), NativeIdentity: referenceDigest("string", "b"), Attribute: true, KeyText: "dup"},
			{Path: []any{"attributes", "dup"}, Kind: "string", NativeText: strPtr("a"), NativeIdentity: referenceDigest("string", "a"), Attribute: true, KeyText: "dup"},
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
