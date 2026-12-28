package evals

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"unicode/utf8"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/util"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	pv "github.com/apache/arrow-go/v18/parquet/variant"
)

// ErrNonFiniteFloat reports NaN or Infinity in a float field or Variant value.
var ErrNonFiniteFloat = errors.New("non-finite floating-point value is not supported")

// ValueKind distinguishes unrecorded fields (SQL NULL) from explicit JSON null
// and typed scalar or composite Variant values.
type ValueKind uint8

const (
	KindUnrecorded ValueKind = iota
	KindNull
	KindString
	KindBool
	KindInt64
	KindFloat64
	KindBytes
	KindArray
	KindMap
	KindUint64
)

// Value represents one typed Evals Variant payload. Zero Value is KindUnrecorded
// (stored as SQL NULL), while NullValue() represents an explicit recorded null.
// JSON-looking strings constructed with StringValue stay strings in DuckDB.
type Value struct {
	kind  ValueKind
	str   string
	b     bool
	i64   int64
	u64   uint64
	f64   float64
	bytes []byte
	arr   []Value
	obj   map[string]Value
}

func Unrecorded() Value            { return Value{kind: KindUnrecorded} }
func NullValue() Value             { return Value{kind: KindNull} }
func StringValue(s string) Value   { return Value{kind: KindString, str: s} }
func BoolValue(b bool) Value       { return Value{kind: KindBool, b: b} }
func Int64Value(n int64) Value     { return Value{kind: KindInt64, i64: n} }
func Float64Value(f float64) Value { return Value{kind: KindFloat64, f64: f} }
func BytesValue(raw []byte) Value  { return Value{kind: KindBytes, bytes: bytes.Clone(raw)} }
func Uint64Value(u uint64) Value {
	if u <= math.MaxInt64 {
		return Value{kind: KindInt64, i64: int64(u)}
	}
	return Value{kind: KindUint64, u64: u}
}
func ArrayValue(items ...Value) Value {
	out := make([]Value, len(items))
	copy(out, items)
	return Value{kind: KindArray, arr: out}
}

func MapValue(entries map[string]Value) Value {
	out := make(map[string]Value, len(entries))
	for k, v := range entries {
		out[k] = v
	}
	return Value{kind: KindMap, obj: out}
}

func (v Value) Kind() ValueKind  { return v.kind }
func (v Value) IsRecorded() bool { return v.kind != KindUnrecorded }

// ErrUnrecordedContainerItem reports an unrecorded Value nested inside a Variant array or map.
var ErrUnrecordedContainerItem = errors.New("nested Variant array or map item cannot be unrecorded")

// RedactedValue wraps a Value minted by Value.Redact with a non-nil Redactor.
// Zero values are unsealed and rejected by EncodeVariant and post-redaction helpers.
type RedactedValue struct {
	val    Value
	sealed bool
}

var (
	_ fmt.Stringer   = RedactedValue{}
	_ fmt.GoStringer = RedactedValue{}
	_ slog.LogValuer = RedactedValue{}
)

// IsSealed reports whether rv was minted by Value.Redact with a non-nil Redactor.
func (rv RedactedValue) IsSealed() bool { return rv.sealed }

// Kind returns the recorded value kind, or KindUnrecorded when unsealed.
func (rv RedactedValue) Kind() ValueKind {
	if !rv.sealed {
		return KindUnrecorded
	}
	return rv.val.kind
}

// IsRecorded reports whether rv is sealed and holds a recorded value.
func (rv RedactedValue) IsRecorded() bool {
	return rv.sealed && rv.val.IsRecorded()
}

// String prevents formatting from dumping the inner payload.
func (RedactedValue) String() string { return "[redacted-value]" }

// GoString prevents %#v formatting from dumping the inner payload.
func (RedactedValue) GoString() string { return "[redacted-value]" }

// LogValue prevents structured logging from dumping the inner payload.
func (RedactedValue) LogValue() slog.Value { return slog.StringValue("[redacted-value]") }

// Redact returns a sealed RedactedValue with secret strings, secret map keys,
// secret bytes, and blocked map keys masked while preserving composite map and
// array types. A nil Redactor fails closed with redaction.ErrNilRedactor.
func (v Value) Redact(r *redaction.Redactor) (RedactedValue, error) {
	if r == nil {
		return RedactedValue{}, redaction.ErrNilRedactor
	}
	return RedactedValue{val: v.redactWith(r), sealed: true}, nil
}

func (v Value) redactWith(r *redaction.Redactor) Value {
	switch v.kind {
	case KindString:
		return StringValue(r.String(v.str))
	case KindArray:
		out := make([]Value, len(v.arr))
		for i, item := range v.arr {
			out[i] = item.redactWith(r)
		}
		return Value{kind: KindArray, arr: out}
	case KindMap:
		keys := make([]string, 0, len(v.obj))
		for k := range v.obj {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		keyMap := r.RedactMapKeys(keys)
		out := make(map[string]Value, len(v.obj))
		for _, k := range keys {
			child := v.obj[k]
			rk := keyMap[k]
			if r.IsBlockedKey(k) {
				out[rk] = StringValue(redaction.Mask)
				continue
			}
			out[rk] = child.redactWith(r)
		}
		return Value{kind: KindMap, obj: out}
	case KindBytes:
		return BytesValue(r.Bytes(v.bytes))
	default:
		return v
	}
}

// Validate checks that v and all nested children contain only recorded items,
// valid UTF-8 strings and map keys, and finite numbers.
func (v Value) Validate() error {
	switch v.kind {
	case KindUnrecorded, KindNull, KindBool, KindInt64, KindUint64, KindBytes:
		return nil
	case KindString:
		if !utf8.ValidString(v.str) {
			return ingest.ErrInvalidUTF8
		}
		return nil
	case KindFloat64:
		if math.IsNaN(v.f64) || math.IsInf(v.f64, 0) {
			return fmt.Errorf("%w: %v", ErrNonFiniteFloat, v.f64)
		}
		return nil
	case KindArray:
		for i, child := range v.arr {
			if !child.IsRecorded() {
				return fmt.Errorf("[%d]: %w", i, ErrUnrecordedContainerItem)
			}
			if err := child.Validate(); err != nil {
				return fmt.Errorf("[%d]: %w", i, err)
			}
		}
		return nil
	case KindMap:
		for k, child := range v.obj {
			if !utf8.ValidString(k) {
				return fmt.Errorf("map key: %w", ingest.ErrInvalidUTF8)
			}
			if !child.IsRecorded() {
				return fmt.Errorf("map entry: %w", ErrUnrecordedContainerItem)
			}
			if err := child.Validate(); err != nil {
				return fmt.Errorf("map entry: %w", err)
			}
		}
		return nil
	default:
		return fmt.Errorf("unsupported Evals value kind %d", v.kind)
	}
}

// CanonicalDigest returns a deterministic SHA-256 hex digest over the typed
// structure of v without serializing to JSON.
func (v Value) CanonicalDigest() (string, error) {
	if err := v.Validate(); err != nil {
		return "", err
	}
	switch v.kind {
	case KindUnrecorded:
		return sha256Hex("unrecorded"), nil
	case KindNull:
		return sha256Hex("null"), nil
	case KindString:
		return sha256Hex("string", v.str), nil
	case KindBool:
		return sha256Hex("bool", strconv.FormatBool(v.b)), nil
	case KindInt64:
		return sha256Hex("int64", strconv.FormatInt(v.i64, 10)), nil
	case KindUint64:
		return sha256Hex("uint64", strconv.FormatUint(v.u64, 10)), nil
	case KindFloat64:
		f := util.CanonicalDouble(v.f64)
		if f == 0 {
			f = 0
		}
		bits := strconv.FormatUint(math.Float64bits(f), 16)
		return sha256Hex("float64", bits), nil
	case KindBytes:
		return sha256Hex("bytes", string(v.bytes)), nil
	case KindArray:
		parts := make([]string, 0, len(v.arr)+1)
		parts = append(parts, "array")
		for _, child := range v.arr {
			d, err := child.CanonicalDigest()
			if err != nil {
				return "", err
			}
			parts = append(parts, d)
		}
		return sha256Hex(parts...), nil
	case KindMap:
		keys := make([]string, 0, len(v.obj))
		for k := range v.obj {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, 2*len(keys)+1)
		parts = append(parts, "map")
		for _, k := range keys {
			d, err := v.obj[k].CanonicalDigest()
			if err != nil {
				return "", err
			}
			parts = append(parts, k, d)
		}
		return sha256Hex(parts...), nil
	default:
		return "", fmt.Errorf("unsupported Evals value kind %d", v.kind)
	}
}

// EncodeVariant encodes a sealed RedactedValue into Parquet Variant metadata +
// value bytes for variant_bytes_to_variant. Unsealed values fail closed with
// redaction.ErrUnsealedPayload. Sealed KindUnrecorded returns nil so Arrow writes SQL NULL.
func (rv RedactedValue) EncodeVariant() ([]byte, error) {
	if !rv.sealed {
		return nil, redaction.ErrUnsealedPayload
	}
	if err := rv.val.Validate(); err != nil {
		return nil, err
	}
	if rv.val.kind == KindUnrecorded {
		return nil, nil
	}
	var b pv.Builder
	if err := rv.val.appendVariant(&b); err != nil {
		return nil, err
	}
	built, err := b.Build()
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(built.Metadata().Bytes())+len(built.Bytes()))
	out = append(out, built.Metadata().Bytes()...)
	return append(out, built.Bytes()...), nil
}

func (v Value) appendVariant(b *pv.Builder) error {
	switch v.kind {
	case KindNull:
		return b.AppendNull()
	case KindString:
		return b.AppendString(v.str)
	case KindBool:
		return b.AppendBool(v.b)
	case KindInt64:
		return b.AppendInt(v.i64)
	case KindUint64:
		return b.AppendString(strconv.FormatUint(v.u64, 10))
	case KindFloat64:
		return b.AppendFloat64(v.f64)
	case KindBytes:
		return b.AppendBinary(v.bytes)
	case KindArray:
		start := b.Offset()
		offsets := make([]int, 0, len(v.arr))
		for _, child := range v.arr {
			offsets = append(offsets, b.NextElement(start))
			if err := child.appendVariant(b); err != nil {
				return err
			}
		}
		return b.FinishArray(start, offsets)
	case KindMap:
		start := b.Offset()
		keys := make([]string, 0, len(v.obj))
		for k := range v.obj {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fields := make([]pv.FieldEntry, 0, len(keys))
		for _, k := range keys {
			child := v.obj[k]
			fields = append(fields, b.NextField(start, k))
			if err := child.appendVariant(b); err != nil {
				return err
			}
		}
		return b.FinishObject(start, fields)
	default:
		return fmt.Errorf("unsupported Evals value kind %d", v.kind)
	}
}

func sha256Hex(parts ...string) string {
	sum := sha256Bytes(parts...)
	return fmt.Sprintf("%x", sum[:])
}

func sha256Bytes(parts ...string) [32]byte {
	h := sha256.New()
	var size [8]byte
	for _, part := range parts {
		binary.LittleEndian.PutUint64(size[:], uint64(len(part)))
		h.Write(size[:])
		h.Write([]byte(part))
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}
