package settings

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
)

// DefaultDBMaxSize is the default telemetry store size cap as a human-readable string.
const DefaultDBMaxSize = "2GB"

// FallbackDBMaxMemory is used when host RAM cannot be queried.
const FallbackDBMaxMemory = "2GB"

// FallbackDBMaxMemoryBytes is the fallback DuckDB memory limit in bytes (2 GiB).
const FallbackDBMaxMemoryBytes = 2 << 30

// MinDefaultDBMaxMemoryBytes is the minimum auto-sized default DuckDB memory limit (1 GiB).
const MinDefaultDBMaxMemoryBytes = 1 << 30

// MaxDefaultDBMaxMemoryBytes is the maximum auto-sized default DuckDB memory limit (8 GiB).
const MaxDefaultDBMaxMemoryBytes = 8 << 30

// MinDBMaxMemoryBytes is the minimum DuckDB memory limit (128MB).
const MinDBMaxMemoryBytes = 128 << 20

var detectedHostMemoryBytes = sync.OnceValue(func() uint64 {
	total, ok := queryHostMemoryBytes()
	if !ok {
		return 0
	}
	return total
})

// DefaultDBMaxMemoryBytesForRAM returns 25% of totalRAMBytes rounded to the
// nearest MiB and clamped between 1 GiB and 8 GiB, or 2 GiB when totalRAMBytes is 0.
func DefaultDBMaxMemoryBytesForRAM(totalRAMBytes uint64) int64 {
	const (
		mib           = uint64(1 << 20)
		minDefaultRAM = 4 * uint64(MinDefaultDBMaxMemoryBytes)
		maxDefaultRAM = 4 * uint64(MaxDefaultDBMaxMemoryBytes)
	)
	if totalRAMBytes == 0 {
		return FallbackDBMaxMemoryBytes
	}
	if totalRAMBytes <= minDefaultRAM {
		return MinDefaultDBMaxMemoryBytes
	}
	if totalRAMBytes >= maxDefaultRAM {
		return MaxDefaultDBMaxMemoryBytes
	}
	quarterMiB := (totalRAMBytes + 2*mib) / (4 * mib)
	return int64(quarterMiB * mib)
}

// FormatByteLimit formats a byte count using whole GB or MB units accepted by ParseByteSize.
func FormatByteLimit(bytes int64) string {
	const (
		gib = 1 << 30
		mib = 1 << 20
	)
	if bytes <= 0 {
		return "0"
	}
	if bytes%gib == 0 {
		return fmt.Sprintf("%dGB", bytes/gib)
	}
	mb := (uint64(bytes) + mib/2) / mib
	if mb < 1 {
		mb = 1
	}
	const maxMB = uint64(math.MaxInt64) / mib
	if mb > maxMB {
		mb = maxMB
	}
	return fmt.Sprintf("%dMB", mb)
}

// DefaultDBMaxMemoryForRAM formats DefaultDBMaxMemoryBytesForRAM as a human-readable string.
func DefaultDBMaxMemoryForRAM(totalRAMBytes uint64) string {
	return FormatByteLimit(DefaultDBMaxMemoryBytesForRAM(totalRAMBytes))
}

// DefaultDBMaxMemoryBytes returns the host-derived default DuckDB memory limit in bytes.
func DefaultDBMaxMemoryBytes() int64 {
	return DefaultDBMaxMemoryBytesForRAM(detectedHostMemoryBytes())
}

// DefaultDBMaxMemory returns the host-derived default DuckDB memory limit as a human-readable string.
func DefaultDBMaxMemory() string {
	return DefaultDBMaxMemoryForRAM(detectedHostMemoryBytes())
}

// ParseDBMaxMemory parses a DuckDB memory limit string ("2GB", "512MB").
// Values below 128MB (including "0") are rejected, and an empty string
// returns -1 (unset).
func ParseDBMaxMemory(s string) (int64, error) {
	bytes, err := ParseByteSize(s)
	if err != nil {
		return 0, err
	}
	if bytes >= 0 && bytes < MinDBMaxMemoryBytes {
		return 0, fmt.Errorf("minimum memory limit is 128MB")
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
