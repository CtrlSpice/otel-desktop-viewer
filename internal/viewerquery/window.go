package viewerquery

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// AnchorSpec holds a parsed relative time anchor ("now" or "latest") and optional lookback offset.
type AnchorSpec struct {
	Base   string
	Offset time.Duration
}

// SaturatingSubUint64 subtracts delta from value, clamping at 0 instead of underflowing.
func SaturatingSubUint64(value, delta uint64) uint64 {
	if delta >= value {
		return 0
	}
	return value - delta
}

// ExactUnixNano converts t to unsigned nanoseconds, returning an error if out of uint64 range.
func ExactUnixNano(t time.Time) (uint64, error) {
	seconds := t.Unix()
	if seconds < 0 || uint64(seconds) > (math.MaxUint64-uint64(t.Nanosecond()))/uint64(time.Second) {
		return 0, fmt.Errorf("timestamp is outside the supported nanosecond timestamp range")
	}
	return uint64(seconds)*uint64(time.Second) + uint64(t.Nanosecond()), nil
}

// ParseAnchor parses "now", "latest", "now-<dur>", or "latest-<dur>".
func ParseAnchor(raw string, parseOffset func(string) (time.Duration, error), trimOuter bool) (AnchorSpec, error) {
	s := raw
	if trimOuter {
		s = strings.TrimSpace(raw)
	}
	switch s {
	case "now":
		return AnchorSpec{Base: "now"}, nil
	case "latest":
		return AnchorSpec{Base: "latest"}, nil
	}
	for _, base := range []string{"now", "latest"} {
		prefix := base + "-"
		if !strings.HasPrefix(s, prefix) {
			continue
		}
		offsetText := strings.TrimPrefix(s, prefix)
		if offsetText == "" || offsetText[0] == '+' || offsetText[0] == '-' || strings.TrimSpace(offsetText) != offsetText {
			return AnchorSpec{}, fmt.Errorf("offset must be a positive duration like %s-1h", base)
		}
		offset, err := parseOffset(offsetText)
		if err != nil || offset <= 0 {
			return AnchorSpec{}, fmt.Errorf("offset must be a positive duration like %s-1h", base)
		}
		return AnchorSpec{Base: base, Offset: offset}, nil
	}
	return AnchorSpec{}, fmt.Errorf("use now, latest, now-<duration>, or latest-<duration>")
}
