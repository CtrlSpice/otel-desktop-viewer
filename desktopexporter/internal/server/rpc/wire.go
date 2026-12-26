package rpc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"golang.org/x/exp/jsonrpc2"
)

var (
	// ErrWireSyntax indicates malformed JSON syntax or an unexpected top-level type.
	ErrWireSyntax = errors.New("invalid JSON syntax")
	// ErrWireTrailing indicates extra tokens or trailing data after a JSON value.
	ErrWireTrailing = errors.New("unexpected trailing JSON value")
)

// DecodeWire decodes a single JSON value using json.Number to preserve exact
// 64-bit integers and rejects any trailing tokens.
func DecodeWire(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return ErrWireTrailing
		}
		return err
	}
	return nil
}

// DecodeWireStrict decodes a single JSON value using json.Number, rejects
// unknown struct fields, and rejects any trailing tokens.
func DecodeWireStrict(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return ErrWireTrailing
		}
		return err
	}
	return nil
}

// ValidateWireSingleValue verifies that raw contains exactly one valid JSON
// value with no trailing tokens, decoding numbers as json.Number.
func ValidateWireSingleValue(raw []byte) error {
	var value any
	return DecodeWire(raw, &value)
}

// ScanJSONObject decodes a single top-level JSON object in one token pass,
// recording exact-case keys and any duplicate keys without silent overwrites.
func ScanJSONObject(trimmed []byte) (map[string]json.RawMessage, map[string]bool, error) {
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, nil, ErrWireSyntax
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, nil, ErrWireSyntax
	}
	fields := make(map[string]json.RawMessage)
	var duplicates map[string]bool
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, nil, ErrWireSyntax
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, nil, ErrWireSyntax
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, nil, ErrWireSyntax
		}
		if _, exists := fields[key]; exists {
			if duplicates == nil {
				duplicates = make(map[string]bool)
			}
			duplicates[key] = true
		}
		fields[key] = val
	}
	endTok, err := dec.Token()
	if err != nil {
		return nil, nil, ErrWireSyntax
	}
	if delim, ok := endTok.(json.Delim); !ok || delim != '}' {
		return nil, nil, ErrWireSyntax
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, nil, ErrWireTrailing
	}
	return fields, duplicates, nil
}

// ScanExactObjectFields decodes a single JSON object and rejects duplicate keys
// or trailing tokens so case-folded or repeated keys cannot overwrite silently.
func ScanExactObjectFields(trimmed []byte) (map[string]json.RawMessage, error) {
	fields, duplicates, err := ScanJSONObject(trimmed)
	if err != nil || len(duplicates) > 0 {
		return nil, jsonrpc2.ErrInvalidParams
	}
	return fields, nil
}

func unwrapIntegerWireToken(data []byte, allowNegative, allowLeadingPlusInString bool) (string, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", errors.New("expected integer token, got empty or null")
	}
	var text string
	fromString := trimmed[0] == '"'
	if fromString {
		if err := DecodeWire(trimmed, &text); err != nil {
			return "", err
		}
	} else {
		text = string(trimmed)
	}
	if !isBase10Integer(text, allowNegative, fromString && allowLeadingPlusInString) {
		return "", fmt.Errorf("expected base-10 integer, got %q", text)
	}
	return text, nil
}

func isBase10Integer(text string, allowNegative, allowPlus bool) bool {
	if text == "" {
		return false
	}
	i := 0
	if (allowNegative && text[0] == '-') || (allowPlus && text[0] == '+') {
		i = 1
		if i == len(text) {
			return false
		}
	}
	for ; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return false
		}
	}
	return true
}

// Int64Wire decodes an exact signed 64-bit integer from a base-10 JSON integer
// token or a JSON string containing a base-10 signed integer.
type Int64Wire int64

// Int64 returns the decoded int64 value.
func (v Int64Wire) Int64() int64 { return int64(v) }

// UnmarshalJSON parses raw token bytes directly with strconv.ParseInt to avoid
// float64 rounding and reject floats, exponents, unquoted '+', and null.
// Signed decimal strings match the OpenRPC IntInput pattern (^[+-]?[0-9]+$).
func (v *Int64Wire) UnmarshalJSON(data []byte) error {
	text, err := unwrapIntegerWireToken(data, true, true)
	if err != nil {
		return err
	}
	parsed, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return fmt.Errorf("expected base-10 int64, got %q: %w", text, err)
	}
	*v = Int64Wire(parsed)
	return nil
}

// Uint64Wire decodes an exact unsigned 64-bit integer from a base-10 JSON
// integer token or a JSON string containing a base-10 unsigned integer.
type Uint64Wire uint64

// Uint64 returns the decoded uint64 value.
func (v Uint64Wire) Uint64() uint64 { return uint64(v) }

// UnmarshalJSON parses raw token bytes directly with strconv.ParseUint to avoid
// float64 rounding and reject negatives, floats, exponents, leading '+', and null.
func (v *Uint64Wire) UnmarshalJSON(data []byte) error {
	text, err := unwrapIntegerWireToken(data, false, false)
	if err != nil {
		return err
	}
	parsed, err := strconv.ParseUint(text, 10, 64)
	if err != nil {
		return fmt.Errorf("expected base-10 uint64, got %q: %w", text, err)
	}
	*v = Uint64Wire(parsed)
	return nil
}

// EntityID decodes a 128-bit entity identifier (32-char hex or 36-char dashed
// UUID) from a JSON string and canonicalizes it to lowercase dashed form.
type EntityID string

// String returns the canonical UUID string.
func (id EntityID) String() string { return string(id) }

// UnmarshalJSON validates that data is a JSON string holding a canonicalizable
// 32-char hex or 36-char dashed UUID.
func (id *EntityID) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return errors.New("entity ID must be a JSON string")
	}
	var raw string
	if err := DecodeWire(trimmed, &raw); err != nil {
		return fmt.Errorf("entity ID must be a JSON string: %w", err)
	}
	canonical, err := NormalizeUUID(raw)
	if err != nil {
		return err
	}
	*id = EntityID(canonical)
	return nil
}

// SpanIDHex decodes a 16-character hexadecimal span ID from a JSON string and
// canonicalizes it to lowercase.
type SpanIDHex string

// String returns the lowercase 16-character hex span ID.
func (id SpanIDHex) String() string { return string(id) }

// Uint64 parses the span ID into its uint64 representation.
func (id SpanIDHex) Uint64() (uint64, error) {
	_, value, err := ParseSpanIDHex(string(id))
	return value, err
}

// UnmarshalJSON validates that data is a 16-character hex JSON string.
func (id *SpanIDHex) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return errors.New("span ID must be a 16-character hex JSON string")
	}
	var raw string
	if err := DecodeWire(trimmed, &raw); err != nil {
		return fmt.Errorf("span ID must be a 16-character hex JSON string: %w", err)
	}
	canonical, _, err := ParseSpanIDHex(raw)
	if err != nil {
		return err
	}
	*id = canonical
	return nil
}

// ParseSpanIDHex validates a 16-character hexadecimal span ID and returns its
// lowercase canonical form and uint64 value.
func ParseSpanIDHex(text string) (SpanIDHex, uint64, error) {
	if len(text) != 16 {
		return "", 0, fmt.Errorf("span ID must be 16 hex characters, got %d: %w", len(text), jsonrpc2.ErrInvalidParams)
	}
	parsed, err := strconv.ParseUint(text, 16, 64)
	if err != nil {
		return "", 0, fmt.Errorf("span ID must be hexadecimal: %w", jsonrpc2.ErrInvalidParams)
	}
	return SpanIDHex(strings.ToLower(text)), parsed, nil
}
