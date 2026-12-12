//go:build evals

package evals

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

// AsString returns the string value when v has KindString.
func (v Value) AsString() (string, bool) {
	if v.kind == KindString {
		return v.str, true
	}
	return "", false
}

// AsBool returns the boolean value when v has KindBool.
func (v Value) AsBool() (bool, bool) {
	if v.kind == KindBool {
		return v.b, true
	}
	return false, false
}

// AsInt64 returns the signed 64-bit integer when v has KindInt64.
func (v Value) AsInt64() (int64, bool) {
	if v.kind == KindInt64 {
		return v.i64, true
	}
	return 0, false
}

// AsFloat64 returns a floating-point number when v has KindFloat64, KindInt64, or KindUint64.
func (v Value) AsFloat64() (float64, bool) {
	switch v.kind {
	case KindFloat64:
		return v.f64, true
	case KindInt64:
		return float64(v.i64), true
	case KindUint64:
		return float64(v.u64), true
	default:
		return 0, false
	}
}

var floatTwoPow64 = math.Ldexp(1, 64)

// AsUint64 returns a non-negative integer when v holds a non-negative integer value.
func (v Value) AsUint64() (uint64, bool) {
	switch v.kind {
	case KindInt64:
		if v.i64 < 0 {
			return 0, false
		}
		return uint64(v.i64), true
	case KindUint64:
		return v.u64, true
	case KindFloat64:
		if math.IsNaN(v.f64) || math.IsInf(v.f64, 0) || v.f64 < 0 || v.f64 >= floatTwoPow64 {
			return 0, false
		}
		u := uint64(v.f64)
		if float64(u) != v.f64 {
			return 0, false
		}
		return u, true
	default:
		return 0, false
	}
}

// AsArray returns a copy of the items when v has KindArray.
func (v Value) AsArray() ([]Value, bool) {
	if v.kind != KindArray {
		return nil, false
	}
	out := make([]Value, len(v.arr))
	copy(out, v.arr)
	return out, true
}

// AsMap returns a shallow copy of the entries when v has KindMap.
func (v Value) AsMap() (map[string]Value, bool) {
	if v.kind != KindMap {
		return nil, false
	}
	out := make(map[string]Value, len(v.obj))
	for k, val := range v.obj {
		out[k] = val
	}
	return out, true
}

// Field returns the first recorded map entry matching one of keys, or Unrecorded().
func (v Value) Field(keys ...string) Value {
	if v.kind != KindMap {
		return Unrecorded()
	}
	for _, k := range keys {
		if child, ok := v.obj[k]; ok && child.IsRecorded() {
			return child
		}
	}
	return Unrecorded()
}

// NonNullField returns the first recorded non-null map entry matching one of keys.
func (v Value) NonNullField(keys ...string) Value {
	if v.kind != KindMap {
		return Unrecorded()
	}
	for _, k := range keys {
		if child, ok := v.obj[k]; ok && child.IsRecorded() && child.kind != KindNull {
			return child
		}
	}
	return Unrecorded()
}

// OptString extracts a trimmed optional string from v, returning nil for null, empty, or non-string values.
func OptString(v Value) *string {
	s, ok := v.AsString()
	if !ok {
		return nil
	}
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// OptBool extracts an optional boolean from v, or nil when absent or non-boolean.
func OptBool(v Value) *bool {
	b, ok := v.AsBool()
	if !ok {
		return nil
	}
	return &b
}

// OptFloat64 extracts an optional float64 from v (preserving NaN/Inf if present so row validation can catch it).
func OptFloat64(v Value) *float64 {
	f, ok := v.AsFloat64()
	if !ok {
		if s, isStr := v.AsString(); isStr {
			trimmed := strings.TrimSpace(s)
			if strings.EqualFold(trimmed, "nan") {
				nan := math.NaN()
				return &nan
			}
			if strings.EqualFold(trimmed, "inf") || strings.EqualFold(trimmed, "+inf") || strings.EqualFold(trimmed, "infinity") {
				inf := math.Inf(1)
				return &inf
			}
			if strings.EqualFold(trimmed, "-inf") || strings.EqualFold(trimmed, "-infinity") {
				ninf := math.Inf(-1)
				return &ninf
			}
		}
		return nil
	}
	return &f
}

// OptUint64 extracts an optional uint64 from v, or nil when absent or negative.
func OptUint64(v Value) *uint64 {
	u, ok := v.AsUint64()
	if !ok {
		return nil
	}
	return &u
}

// DecodeJSONValue parses one complete JSON value into a typed Value while keeping
// JSON-looking strings as KindString and preserving integer vs floating-point precision.
func DecodeJSONValue(raw []byte) (Value, error) {
	trimmed := bytes.TrimSpace(stripUTF8BOM(raw))
	if len(trimmed) == 0 {
		return Unrecorded(), errors.New("empty JSON input")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var parsed any
	if err := dec.Decode(&parsed); err != nil {
		return Unrecorded(), err
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		if err == nil {
			return Unrecorded(), errors.New("unexpected trailing JSON token")
		}
		return Unrecorded(), err
	}
	return ValueFromJSONAny(parsed)
}

// ValueFromJSONAny converts output from encoding/json (with UseNumber enabled) into a Value.
func ValueFromJSONAny(raw any) (Value, error) {
	switch x := raw.(type) {
	case nil:
		return NullValue(), nil
	case bool:
		return BoolValue(x), nil
	case string:
		return StringValue(x), nil
	case json.Number:
		return parseJSONNumber(string(x))
	case int64:
		return Int64Value(x), nil
	case int:
		return Int64Value(int64(x)), nil
	case uint64:
		return Uint64Value(x), nil
	case float64:
		return Float64Value(x), nil
	case []byte:
		return BytesValue(x), nil
	case []any:
		items := make([]Value, 0, len(x))
		for i, elem := range x {
			child, err := ValueFromJSONAny(elem)
			if err != nil {
				return Unrecorded(), fmt.Errorf("[%d]: %w", i, err)
			}
			items = append(items, child)
		}
		return ArrayValue(items...), nil
	case map[string]any:
		entries := make(map[string]Value, len(x))
		for k, elem := range x {
			child, err := ValueFromJSONAny(elem)
			if err != nil {
				return Unrecorded(), fmt.Errorf("%s: %w", k, err)
			}
			entries[k] = child
		}
		return MapValue(entries), nil
	default:
		return Unrecorded(), fmt.Errorf("unsupported JSON value type %T", raw)
	}
}

func parseJSONNumber(s string) (Value, error) {
	if !strings.ContainsAny(s, ".eE") {
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			return Int64Value(i), nil
		}
		if u, err := strconv.ParseUint(s, 10, 64); err == nil {
			return Uint64Value(u), nil
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return Unrecorded(), fmt.Errorf("invalid JSON number %q: %w", s, err)
	}
	return Float64Value(f), nil
}

func stripUTF8BOM(b []byte) []byte {
	if len(b) >= 3 && b[0] == 0xef && b[1] == 0xbb && b[2] == 0xbf {
		return b[3:]
	}
	return b
}

var isoLayoutsWithoutZone = []string{
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05",
}

// ParseTimestampNanos parses an ISO-8601 string or epoch timestamp Value into Unix nanoseconds.
func ParseTimestampNanos(v Value) *uint64 {
	if !v.IsRecorded() || v.kind == KindNull {
		return nil
	}
	if s, ok := v.AsString(); ok {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			return nil
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.999999999-0700", "2006-01-02 15:04:05.999999999-07:00"} {
			if t, err := time.Parse(layout, trimmed); err == nil && t.UnixNano() > 0 {
				ns := uint64(t.UnixNano())
				return &ns
			}
		}
		for _, layout := range isoLayoutsWithoutZone {
			if t, err := time.Parse(layout, trimmed); err == nil && t.UnixNano() > 0 {
				ns := uint64(t.UTC().UnixNano())
				return &ns
			}
		}
		if u, err := strconv.ParseUint(trimmed, 10, 64); err == nil && u > 0 {
			return epochIntToNanos(u)
		}
		if num, err := strconv.ParseFloat(trimmed, 64); err == nil {
			return epochFloatToNanos(num)
		}
		return nil
	}
	if v.kind == KindUint64 {
		if v.u64 == 0 {
			return nil
		}
		return epochIntToNanos(v.u64)
	}
	if i, ok := v.AsInt64(); ok {
		if i <= 0 {
			return nil
		}
		return epochIntToNanos(uint64(i))
	}
	if f, ok := v.AsFloat64(); ok {
		return epochFloatToNanos(f)
	}
	return nil
}

func epochIntToNanos(u uint64) *uint64 {
	var scale uint64 = 1
	switch {
	case u < 100_000_000_000:
		scale = 1_000_000_000
	case u < 100_000_000_000_000:
		scale = 1_000_000
	case u < 100_000_000_000_000_000:
		scale = 1_000
	}
	if u > math.MaxUint64/scale {
		return nil
	}
	ns := u * scale
	return &ns
}

func epochFloatToNanos(f float64) *uint64 {
	if math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
		return nil
	}
	var ns float64
	switch {
	case f < 1e11:
		ns = f * 1e9
	case f < 1e14:
		ns = f * 1e6
	case f < 1e17:
		ns = f * 1e3
	default:
		ns = f
	}
	rounded := math.Round(ns)
	if math.IsNaN(rounded) || math.IsInf(rounded, 0) || rounded <= 0 || rounded >= floatTwoPow64 {
		return nil
	}
	u := uint64(rounded)
	return &u
}

// ParseSecondsToNanos converts a non-negative duration in seconds into nanoseconds.
func ParseSecondsToNanos(v Value) *uint64 {
	f, ok := v.AsFloat64()
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return nil
	}
	rounded := math.Round(f * 1e9)
	if math.IsNaN(rounded) || math.IsInf(rounded, 0) || rounded < 0 || rounded >= floatTwoPow64 {
		return nil
	}
	u := uint64(rounded)
	return &u
}

// ParseMillisToNanos converts a non-negative duration in milliseconds into nanoseconds.
func ParseMillisToNanos(v Value) *uint64 {
	f, ok := v.AsFloat64()
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return nil
	}
	rounded := math.Round(f * 1e6)
	if math.IsNaN(rounded) || math.IsInf(rounded, 0) || rounded < 0 || rounded >= floatTwoPow64 {
		return nil
	}
	u := uint64(rounded)
	return &u
}

// ComputeDuration returns end - start when both timestamps are recorded and end >= start.
func ComputeDuration(start, end *uint64) *uint64 {
	if start == nil || end == nil || *end < *start {
		return nil
	}
	d := *end - *start
	return &d
}

// optNonEmpty returns a pointer to the trimmed string, or nil when s is blank.
func optNonEmpty(s string) *string {
	t := strings.TrimSpace(s)
	if t == "" {
		return nil
	}
	return &t
}

// firstPresent returns the first recorded Value in vals, preserving an explicit
// KindNull rather than falling through to later candidates.
func firstPresent(vals ...Value) Value {
	for _, v := range vals {
		if v.IsRecorded() {
			return v
		}
	}
	return Unrecorded()
}

// firstRecorded returns the first recorded non-null Value in vals, skipping
// KindNull entries so later fallbacks still apply.
func firstRecorded(vals ...Value) Value {
	for _, v := range vals {
		if v.IsRecorded() && v.Kind() != KindNull {
			return v
		}
	}
	return Unrecorded()
}

// firstString returns the first non-empty trimmed string extracted from vals.
func firstString(vals ...Value) *string {
	for _, v := range vals {
		if s := OptString(v); s != nil {
			return s
		}
	}
	return nil
}
