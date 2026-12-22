package mcpserver

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
)

type windowScope int

const (
	scopeAll windowScope = iota
	scopeTraces
	scopeLogs
	scopeMetrics
	scopeEvals
)

type timeWindowInput struct {
	StartTime string `json:"startTime"`
	EndTime   string `json:"endTime"`
	Since     string `json:"since"`
	Anchor    string `json:"anchor"`
	AllTime   bool   `json:"allTime"`
}

type resolvedWindow struct {
	StartStr    string
	EndStr      string
	StartNs     uint64
	EndNs       uint64
	HasStart    bool
	HasEnd      bool
	StoredMinNs uint64
	StoredMaxNs uint64
	BoundsOK    bool
	Bounds      discoverSignalBounds
	IsDefault1h bool
	Label       string
}

func (w resolvedWindow) startParam() any {
	if w.StartStr == "" {
		return nil
	}
	return w.StartStr
}

func (w resolvedWindow) endParam() any {
	if w.EndStr == "" {
		return nil
	}
	return w.EndStr
}

func (b discoverSignalBounds) rangeForScope(scope windowScope) (minNs, maxNs uint64) {
	switch scope {
	case scopeTraces:
		return b.spansMin, b.spansMax
	case scopeLogs:
		return b.logsMin, b.logsMax
	case scopeMetrics:
		return b.metricsMin, b.metricsMax
	default:
		minVal := uint64(0)
		for _, v := range []uint64{b.spansMin, b.logsMin, b.metricsMin} {
			if v > 0 && (minVal == 0 || v < minVal) {
				minVal = v
			}
		}
		return minVal, b.anchorMax()
	}
}

func parseMCPDuration(raw string) (time.Duration, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("duration must be non-empty")
	}
	if strings.HasSuffix(s, "d") && len(s) > 1 {
		daysStr := strings.TrimSuffix(s, "d")
		days, err := strconv.ParseInt(daysStr, 10, 64)
		if err != nil || days <= 0 {
			return 0, fmt.Errorf("invalid duration %q: use e.g. 5m, 1h, 24h, or 7d", raw)
		}
		if days > math.MaxInt64/int64(24*time.Hour) {
			return 0, fmt.Errorf("duration %q exceeds supported range", raw)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid duration %q: use a positive duration such as 5m, 1h, or 1d", raw)
	}
	return d, nil
}

func parseAnchor(raw string) (base string, offset time.Duration, err error) {
	spec, err := viewerquery.ParseAnchor(raw, parseMCPDuration, true)
	if err != nil {
		return "", 0, fmt.Errorf("invalid anchor %q: %v", raw, err)
	}
	return spec.Base, spec.Offset, nil
}

func exactTimeUnixNano(t time.Time) uint64 {
	ns, err := viewerquery.ExactUnixNano(t)
	if err != nil {
		return 0
	}
	return ns
}

// validateTimeWindowInputSyntax checks time window field conflicts and syntax
// without making any RPC calls. It reports whether any narrowing time filter was supplied.
func validateTimeWindowInputSyntax(in timeWindowInput) (bool, error) {
	hasStart := strings.TrimSpace(in.StartTime) != ""
	hasEnd := strings.TrimSpace(in.EndTime) != ""
	hasSince := strings.TrimSpace(in.Since) != ""
	hasAnchor := strings.TrimSpace(in.Anchor) != ""
	hasNarrowing := hasStart || hasEnd || hasSince || hasAnchor

	if in.AllTime && hasNarrowing {
		return hasNarrowing, fmt.Errorf("allTime cannot be combined with startTime, endTime, since, or anchor")
	}
	if hasSince && hasStart && hasEnd {
		return hasNarrowing, fmt.Errorf("since cannot be combined with both startTime and endTime")
	}
	if hasAnchor && (hasStart || hasEnd) {
		return hasNarrowing, fmt.Errorf("anchor cannot be combined with startTime or endTime")
	}
	if hasSince {
		if _, err := parseMCPDuration(in.Since); err != nil {
			return hasNarrowing, fmt.Errorf("since: %w", err)
		}
	}
	if hasAnchor {
		if _, _, err := parseAnchor(in.Anchor); err != nil {
			return hasNarrowing, err
		}
	}
	if hasStart {
		if _, _, err := normalizeTimestampBound(in.StartTime); err != nil {
			return hasNarrowing, fmt.Errorf("startTime: %w", err)
		}
	}
	if hasEnd {
		if _, _, err := normalizeTimestampBound(in.EndTime); err != nil {
			return hasNarrowing, fmt.Errorf("endTime: %w", err)
		}
	}
	return hasNarrowing, nil
}

func resolveWindow(
	ctx context.Context,
	ds DataSource,
	in timeWindowInput,
	scope windowScope,
	defaultUnbounded bool,
	now time.Time,
) (resolvedWindow, error) {
	hasStart := strings.TrimSpace(in.StartTime) != ""
	hasEnd := strings.TrimSpace(in.EndTime) != ""
	hasSince := strings.TrimSpace(in.Since) != ""
	hasAnchor := strings.TrimSpace(in.Anchor) != ""

	if in.AllTime && (hasStart || hasEnd || hasSince || hasAnchor) {
		return resolvedWindow{}, fmt.Errorf("allTime cannot be combined with startTime, endTime, since, or anchor")
	}
	if hasSince && hasStart && hasEnd {
		return resolvedWindow{}, fmt.Errorf("since cannot be combined with both startTime and endTime")
	}
	if hasAnchor && (hasStart || hasEnd) {
		return resolvedWindow{}, fmt.Errorf("anchor cannot be combined with startTime or endTime")
	}

	var sinceDur time.Duration
	if hasSince {
		var err error
		sinceDur, err = parseMCPDuration(in.Since)
		if err != nil {
			return resolvedWindow{}, fmt.Errorf("since: %w", err)
		}
	}

	anchorBase := "latest"
	var anchorOffset time.Duration
	anchorRaw := "latest"
	if hasAnchor {
		var err error
		anchorBase, anchorOffset, err = parseAnchor(in.Anchor)
		if err != nil {
			return resolvedWindow{}, err
		}
		anchorRaw = strings.TrimSpace(in.Anchor)
	}

	var startStr, endStr string
	var startNs, endNs uint64
	if hasStart {
		var err error
		startStr, startNs, err = normalizeTimestampBound(in.StartTime)
		if err != nil {
			return resolvedWindow{}, fmt.Errorf("startTime: %w", err)
		}
	}
	if hasEnd {
		var err error
		endStr, endNs, err = normalizeTimestampBound(in.EndTime)
		if err != nil {
			return resolvedWindow{}, fmt.Errorf("endTime: %w", err)
		}
	}

	bounds := fetchDiscoverBounds(ctx, ds)
	storedMin, storedMax := bounds.rangeForScope(scope)

	if in.AllTime || (defaultUnbounded && !hasStart && !hasEnd && !hasSince && !hasAnchor) {
		return resolvedWindow{
			StoredMinNs: storedMin,
			StoredMaxNs: storedMax,
			BoundsOK:    bounds.ok,
			Bounds:      bounds,
			Label:       "all stored",
		}, nil
	}

	if hasStart || hasEnd {
		if hasSince {
			delta := uint64(sinceDur)
			if hasEnd {
				startNs = saturatingSubNs(endNs, delta)
				startStr = strconv.FormatUint(startNs, 10)
				hasStart = true
			} else if hasStart {
				if startNs > math.MaxUint64-delta {
					return resolvedWindow{}, fmt.Errorf("startTime plus since exceeds supported nanosecond range")
				}
				endNs = startNs + delta
				endStr = strconv.FormatUint(endNs, 10)
				hasEnd = true
			}
		}
		if hasStart && hasEnd && startNs > endNs {
			return resolvedWindow{}, fmt.Errorf("endTime must be greater than or equal to startTime")
		}
		return resolvedWindow{
			StartStr:    startStr,
			EndStr:      endStr,
			StartNs:     startNs,
			EndNs:       endNs,
			HasStart:    hasStart,
			HasEnd:      hasEnd,
			StoredMinNs: storedMin,
			StoredMaxNs: storedMax,
			BoundsOK:    bounds.ok,
			Bounds:      bounds,
		}, nil
	}

	isDefault1h := !hasSince && !hasAnchor
	effectiveSince := time.Hour
	sinceLabel := "1h"
	if hasSince {
		effectiveSince = sinceDur
		sinceLabel = strings.TrimSpace(in.Since)
	}

	// Minimal test mocks without query support fall back to unbounded on the default 1h window.
	if isDefault1h && !bounds.ok {
		return resolvedWindow{
			BoundsOK: false,
			Bounds:   bounds,
		}, nil
	}

	var anchorEndNs uint64
	if anchorBase == "latest" && storedMax > 0 {
		anchorEndNs = storedMax
	} else {
		anchorEndNs = exactTimeUnixNano(now)
	}

	endNs = saturatingSubNs(anchorEndNs, uint64(anchorOffset))
	startNs = saturatingSubNs(endNs, uint64(effectiveSince))
	return resolvedWindow{
		StartStr:    strconv.FormatUint(startNs, 10),
		EndStr:      strconv.FormatUint(endNs, 10),
		StartNs:     startNs,
		EndNs:       endNs,
		HasStart:    true,
		HasEnd:      true,
		StoredMinNs: storedMin,
		StoredMaxNs: storedMax,
		BoundsOK:    bounds.ok,
		Bounds:      bounds,
		IsDefault1h: isDefault1h,
		Label:       fmt.Sprintf("%s at %s", sinceLabel, anchorRaw),
	}, nil
}

func formatWindowLine(w resolvedWindow) string {
	if !w.HasStart && !w.HasEnd {
		if w.StoredMinNs > 0 && w.StoredMaxNs > 0 {
			return fmt.Sprintf("Window: %s..%s (all stored)", formatNsRFC3339(w.StoredMinNs), formatNsRFC3339(w.StoredMaxNs))
		}
		if w.Label != "" {
			return fmt.Sprintf("Window: %s", w.Label)
		}
		return ""
	}
	startText := "earliest"
	if w.HasStart {
		startText = formatNsRFC3339(w.StartNs)
	}
	endText := "latest"
	if w.HasEnd {
		endText = formatNsRFC3339(w.EndNs)
	}
	if w.IsDefault1h {
		if w.StoredMinNs > 0 && w.StoredMinNs < w.StartNs {
			return fmt.Sprintf("Window: %s..%s (1h at latest, stored from %s, pass allTime: true for all)",
				startText, endText, formatNsRFC3339(w.StoredMinNs))
		}
		return fmt.Sprintf("Window: %s..%s (1h at latest)", startText, endText)
	}
	if w.Label != "" {
		return fmt.Sprintf("Window: %s..%s (%s)", startText, endText, w.Label)
	}
	return fmt.Sprintf("Window: %s..%s", startText, endText)
}
