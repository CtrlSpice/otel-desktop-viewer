package settings

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// DefaultDBMaxSize is the default telemetry store size cap as a human-readable string.
const DefaultDBMaxSize = "2GB"

// DefaultDBMaxMemory is the default DuckDB memory limit as a human-readable string.
const DefaultDBMaxMemory = "2GB"

// MinDBMaxMemoryBytes is the minimum non-zero DuckDB memory limit (128MB).
const MinDBMaxMemoryBytes = 128 << 20

// ParseDBMaxMemory parses a DuckDB memory limit string ("2GB", "512MB", "0").
// Non-zero values below 128MB are rejected, while "0" leaves DuckDB's built-in
// default limit in place and an empty string returns -1 (unset).
func ParseDBMaxMemory(s string) (int64, error) {
	bytes, err := ParseByteSize(s)
	if err != nil {
		return 0, err
	}
	if bytes > 0 && bytes < MinDBMaxMemoryBytes {
		return 0, fmt.Errorf("minimum non-zero DuckDB memory limit is 128MB (use 0 for DuckDB's default)")
	}
	return bytes, nil
}

// ParseByteSize converts a human-readable size string ("512MB", "2GB", "0")
// into a byte count. Units are binary (KB = 1024 bytes) and case-insensitive,
// and a bare number is taken as bytes. An empty string returns -1, meaning unset.
func ParseByteSize(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return -1, nil
	}

	units := []struct {
		suffix     string
		multiplier int64
	}{
		{"TB", 1 << 40},
		{"GB", 1 << 30},
		{"MB", 1 << 20},
		{"KB", 1 << 10},
		{"B", 1},
	}

	upper := strings.ToUpper(s)
	multiplier := int64(1)
	digits := upper
	for _, u := range units {
		if strings.HasSuffix(upper, u.suffix) {
			multiplier = u.multiplier
			digits = strings.TrimSpace(strings.TrimSuffix(upper, u.suffix))
			break
		}
	}

	if strings.HasPrefix(digits, "+") {
		return 0, fmt.Errorf("size must not include a '+' sign")
	}
	value, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("expected a size like 512MB or 2GB: %w", err)
	}
	if value < 0 {
		return 0, fmt.Errorf("size must not be negative")
	}
	if multiplier > 1 && value > math.MaxInt64/multiplier {
		return 0, fmt.Errorf("size %q overflows 64-bit byte count", s)
	}
	return value * multiplier, nil
}
