package rpc

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/exp/jsonrpc2"
)

func TestInt64Wire(t *testing.T) {
	valid := []struct {
		name string
		raw  string
		want int64
	}{
		{"zero number", `0`, 0},
		{"zero string", `"0"`, 0},
		{"leading plus string", `"+5"`, 5},
		{"above float64 exact number", `9007199254740993`, 9_007_199_254_740_993},
		{"above float64 exact string", `"9007199254740993"`, 9_007_199_254_740_993},
		{"negative above float64 exact number", `-9007199254740993`, -9_007_199_254_740_993},
		{"negative above float64 exact string", `"-9007199254740993"`, -9_007_199_254_740_993},
		{"max int64 number", `9223372036854775807`, math.MaxInt64},
		{"max int64 string", `"9223372036854775807"`, math.MaxInt64},
		{"min int64 number", `-9223372036854775808`, math.MinInt64},
		{"min int64 string", `"-9223372036854775808"`, math.MinInt64},
	}
	for _, tc := range valid {
		t.Run("accept_"+tc.name, func(t *testing.T) {
			var v Int64Wire
			require.NoError(t, DecodeWire([]byte(tc.raw), &v))
			assert.Equal(t, tc.want, v.Int64())
		})
	}

	invalid := []struct {
		name string
		raw  string
	}{
		{"null non-pointer", `null`},
		{"empty string", `""`},
		{"float zero fraction", `1.0`},
		{"float fraction", `1.5`},
		{"float string", `"1.5"`},
		{"exponent lower", `1e5`},
		{"exponent upper", `1E5`},
		{"exponent string", `"1e5"`},
		{"leading plus direct", `+5`},
		{"plus only string", `"+"`},
		{"bool", `true`},
		{"array", `[1]`},
		{"object", `{"a":1}`},
		{"overflow positive", `9223372036854775808`},
		{"overflow negative", `-9223372036854775809`},
	}
	for _, tc := range invalid {
		t.Run("reject_"+tc.name, func(t *testing.T) {
			var v Int64Wire
			assert.Error(t, v.UnmarshalJSON([]byte(tc.raw)))
		})
	}

	t.Run("pointer accepts null as nil", func(t *testing.T) {
		var s struct {
			V *Int64Wire `json:"v"`
		}
		require.NoError(t, DecodeWire([]byte(`{"v":null}`), &s))
		assert.Nil(t, s.V)
	})
}

func TestUint64Wire(t *testing.T) {
	valid := []struct {
		name string
		raw  string
		want uint64
	}{
		{"zero number", `0`, 0},
		{"zero string", `"0"`, 0},
		{"above float64 exact number", `9007199254740993`, 9_007_199_254_740_993},
		{"above float64 exact string", `"9007199254740993"`, 9_007_199_254_740_993},
		{"max uint64 number", `18446744073709551615`, math.MaxUint64},
		{"max uint64 string", `"18446744073709551615"`, math.MaxUint64},
	}
	for _, tc := range valid {
		t.Run("accept_"+tc.name, func(t *testing.T) {
			var v Uint64Wire
			require.NoError(t, DecodeWire([]byte(tc.raw), &v))
			assert.Equal(t, tc.want, v.Uint64())
		})
	}

	invalid := []struct {
		name string
		raw  string
	}{
		{"null non-pointer", `null`},
		{"empty string", `""`},
		{"negative number", `-1`},
		{"negative string", `"-1"`},
		{"float zero fraction", `1.0`},
		{"float fraction", `1.5`},
		{"exponent lower", `1e5`},
		{"exponent upper", `1E5`},
		{"leading plus string", `"+5"`},
		{"leading plus direct", `+5`},
		{"bool", `false`},
		{"array", `[]`},
		{"object", `{}`},
		{"overflow", `18446744073709551616`},
	}
	for _, tc := range invalid {
		t.Run("reject_"+tc.name, func(t *testing.T) {
			var v Uint64Wire
			assert.Error(t, v.UnmarshalJSON([]byte(tc.raw)))
		})
	}

	t.Run("pointer accepts null as nil", func(t *testing.T) {
		var s struct {
			V *Uint64Wire `json:"v"`
		}
		require.NoError(t, DecodeWire([]byte(`{"v":null}`), &s))
		assert.Nil(t, s.V)
	})
}

func TestEntityID(t *testing.T) {
	const want = "550e8400-e29b-41d4-a716-446655440000"
	for _, tc := range []struct {
		name string
		raw  string
	}{
		{"32-char hex lower", `"550e8400e29b41d4a716446655440000"`},
		{"32-char hex upper", `"550E8400E29B41D4A716446655440000"`},
		{"36-char dashed lower", `"550e8400-e29b-41d4-a716-446655440000"`},
		{"36-char dashed upper", `"550E8400-E29B-41D4-A716-446655440000"`},
	} {
		t.Run("accept_"+tc.name, func(t *testing.T) {
			var id EntityID
			require.NoError(t, DecodeWire([]byte(tc.raw), &id))
			assert.Equal(t, want, id.String())
		})
	}

	for _, tc := range []struct {
		name string
		raw  string
	}{
		{"braced uuid", `"{550e8400-e29b-41d4-a716-446655440000}"`},
		{"urn uuid", `"urn:uuid:550e8400-e29b-41d4-a716-446655440000"`},
		{"16-char hex", `"0123456789abcdef"`},
		{"empty string", `""`},
		{"number", `123`},
		{"bool", `true`},
		{"null", `null`},
	} {
		t.Run("reject_"+tc.name, func(t *testing.T) {
			var id EntityID
			assert.Error(t, id.UnmarshalJSON([]byte(tc.raw)))
		})
	}
}

func TestSpanIDHex(t *testing.T) {
	t.Run("accepts and canonicalizes lowercase", func(t *testing.T) {
		var id SpanIDHex
		require.NoError(t, DecodeWire([]byte(`"0123456789ABCDEF"`), &id))
		assert.Equal(t, "0123456789abcdef", id.String())
		v, err := id.Uint64()
		require.NoError(t, err)
		assert.Equal(t, uint64(0x0123456789abcdef), v)
	})

	for _, tc := range []struct {
		name string
		raw  string
	}{
		{"15 chars", `"0123456789abcde"`},
		{"17 chars", `"0123456789abcdef0"`},
		{"0x prefix", `"0x1234567890abcd"`},
		{"plus prefix", `"+1234567890abcde"`},
		{"minus prefix", `"-1234567890abcde"`},
		{"non-hex", `"0123456789abcdeg"`},
		{"number", `1234567890123456`},
		{"null", `null`},
	} {
		t.Run("reject_"+tc.name, func(t *testing.T) {
			var id SpanIDHex
			assert.Error(t, id.UnmarshalJSON([]byte(tc.raw)))
		})
	}
}

func TestWireDecodeHelpers(t *testing.T) {
	t.Run("DecodeWire preserves exact json.Number", func(t *testing.T) {
		var out map[string]any
		require.NoError(t, DecodeWire([]byte(`{"n":9007199254740993}`), &out))
		n, ok := out["n"].(json.Number)
		require.True(t, ok, "expected json.Number, got %T", out["n"])
		assert.Equal(t, "9007199254740993", n.String())
	})

	t.Run("DecodeWire rejects trailing value and malformed trailing bytes", func(t *testing.T) {
		var out map[string]any
		assert.ErrorIs(t, DecodeWire([]byte(`{"a":1} {"b":2}`), &out), ErrWireTrailing)
		assert.Error(t, DecodeWire([]byte(`{"a":1} garbage`), &out))
	})

	t.Run("DecodeWireStrict rejects unknown fields and trailing values", func(t *testing.T) {
		var out struct {
			Known int64 `json:"known"`
		}
		require.NoError(t, DecodeWireStrict([]byte(`{"known":9007199254740993}`), &out))
		assert.Equal(t, int64(9_007_199_254_740_993), out.Known)
		assert.Error(t, DecodeWireStrict([]byte(`{"known":1,"extra":2}`), &out))
		assert.ErrorIs(t, DecodeWireStrict([]byte(`{"known":1} 2`), &out), ErrWireTrailing)
	})

	t.Run("ScanJSONObject detects duplicates and trailing tokens", func(t *testing.T) {
		fields, dupes, err := ScanJSONObject([]byte(`{"a":1,"b":2,"a":3}`))
		require.NoError(t, err)
		assert.True(t, dupes["a"])
		assert.Equal(t, json.RawMessage("3"), fields["a"])

		_, _, err = ScanJSONObject([]byte(`{"a":1} 2`))
		assert.ErrorIs(t, err, ErrWireTrailing)

		_, _, err = ScanJSONObject([]byte(`[1,2]`))
		assert.ErrorIs(t, err, ErrWireSyntax)
	})

	t.Run("ScanExactObjectFields rejects duplicates and trailing tokens", func(t *testing.T) {
		fields, err := ScanExactObjectFields([]byte(`{"a":1,"b":2}`))
		require.NoError(t, err)
		assert.Len(t, fields, 2)

		_, err = ScanExactObjectFields([]byte(`{"a":1,"a":2}`))
		assert.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

		_, err = ScanExactObjectFields([]byte(`{"a":1} []`))
		assert.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)
	})

	t.Run("ValidateWireSingleValue", func(t *testing.T) {
		assert.NoError(t, ValidateWireSingleValue([]byte(`[1, 2, 3]`)))
		assert.NoError(t, ValidateWireSingleValue([]byte(`9007199254740993`)))
		assert.ErrorIs(t, ValidateWireSingleValue([]byte(`[1] [2]`)), ErrWireTrailing)
		assert.Error(t, ValidateWireSingleValue([]byte(`invalid`)))
	})
}
