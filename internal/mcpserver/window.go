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

func parseAnchor(raw string) (base string, offset time.Duration, canonical string, err error) {
	trimmed := strings.TrimSpace(raw)
	switch {
	case strings.EqualFold(trimmed, "now"):
		trimmed = "now"
	case strings.EqualFold(trimmed, "latest"):
		trimmed = "latest"
	case len(trimmed) > 4 && strings.EqualFold(trimmed[:4], "now-"):
		trimmed = "now-" + trimmed[4:]
	case len(trimmed) > 7 && strings.EqualFold(trimmed[:7], "latest-"):
		trimmed = "latest-" + trimmed[7:]
	}
	spec, err := viewerquery.ParseAnchor(trimmed, parseMCPDuration, true)
	if err != nil {
		return "", 0, "", fmt.Errorf("invalid anchor %q: %v (or pass an RFC3339 or Unix-ns timestamp)", raw, err)
	}
	canonical = spec.Base
	if spec.Offset > 0 {
		offsetPart := strings.TrimSpace(trimmed[len(spec.Base)+1:])
		canonical = spec.Base + "-" + offsetPart
	}
	return spec.Base, spec.Offset, canonical, nil
}

func exactTimeUnixNano(t time.Time) uint64 {
	ns, err := viewerquery.ExactUnixNano(t)
	if err != nil {
		return 0
	}
	return ns
}

type normalizedTimeWindowInput struct {
	hasNarrowing bool
	allTime      bool
	hasStart     bool
	startStr     string
	startNs      uint64
	hasEnd       bool
	endStr       string
	endNs        uint64
	hasSince     bool
	sinceDur     time.Duration
	sinceLabel   string
	hasAnchor    bool
	anchorBase   string
	anchorOffset time.Duration
	anchorRaw    string
}

func normalizeTimeWindowInput(in timeWindowInput) (normalizedTimeWindowInput, error) {
	rawStart := strings.TrimSpace(in.StartTime)
	rawEnd := strings.TrimSpace(in.EndTime)
	rawSince := strings.TrimSpace(in.Since)
	rawAnchor := strings.TrimSpace(in.Anchor)

	out := normalizedTimeWindowInput{
		hasStart:   rawStart != "",
		hasEnd:     rawEnd != "",
		hasSince:   rawSince != "",
		hasAnchor:  rawAnchor != "",
		allTime:    in.AllTime,
		anchorBase: "latest",
		anchorRaw:  "latest",
	}
	out.hasNarrowing = out.hasStart || out.hasEnd || out.hasSince || out.hasAnchor

	if out.hasStart {
		var err error
		out.startStr, out.startNs, err = normalizeTimestampBound(rawStart)
		if err != nil {
			return out, fmt.Errorf("startTime: %w", err)
		}
	}
	if out.hasEnd {
		var err error
		out.endStr, out.endNs, err = normalizeTimestampBound(rawEnd)
		if err != nil {
			return out, fmt.Errorf("endTime: %w", err)
		}
	}
	if out.hasSince {
		var err error
		out.sinceDur, err = parseMCPDuration(rawSince)
		if err != nil {
			return out, fmt.Errorf("since: %w", err)
		}
		out.sinceLabel = rawSince
	}
	if out.hasAnchor {
		base, offset, canonical, aErr := parseAnchor(rawAnchor)
		if aErr == nil {
			out.anchorBase = base
			out.anchorOffset = offset
			out.anchorRaw = canonical
		} else {
			tsStr, tsNs, tsErr := normalizeTimestampBound(rawAnchor)
			if tsErr != nil {
				return out, aErr
			}
			switch {
			case !out.hasStart && !out.hasEnd:
				out.hasEnd = true
				out.endStr = tsStr
				out.endNs = tsNs
				out.hasAnchor = false
				if !out.hasSince {
					out.hasSince = true
					out.sinceDur = time.Hour
					out.sinceLabel = "1h"
				}
			case out.hasEnd && tsNs == out.endNs:
				out.hasAnchor = false
			case out.hasEnd:
				return out, fmt.Errorf("anchor timestamp %q conflicts with endTime %q", rawAnchor, rawEnd)
			default:
				return out, fmt.Errorf("anchor timestamp %q cannot be combined with startTime without matching endTime", rawAnchor)
			}
		}
	}

	if out.allTime && !out.hasStart && !out.hasEnd && !out.hasSince && out.hasAnchor && out.anchorOffset == 0 {
		out.hasAnchor = false
		out.hasNarrowing = false
	}

	if out.hasSince && out.hasStart && out.hasEnd {
		return out, fmt.Errorf("since cannot be combined with both startTime and endTime")
	}
	if out.hasAnchor && (out.hasStart || out.hasEnd) {
		if out.anchorOffset == 0 && ((out.hasStart && out.hasEnd && !out.hasSince) || (out.hasSince && (out.hasStart != out.hasEnd))) {
			out.hasAnchor = false
		} else {
			return out, fmt.Errorf("anchor cannot be combined with startTime or endTime")
		}
	}
	if (out.hasStart || out.hasEnd) && out.hasSince {
		delta := uint64(out.sinceDur)
		if out.hasEnd {
			out.startNs = saturatingSubNs(out.endNs, delta)
			out.startStr = strconv.FormatUint(out.startNs, 10)
			out.hasStart = true
		} else if out.hasStart {
			if out.startNs > math.MaxUint64-delta {
				return out, fmt.Errorf("startTime plus since exceeds supported nanosecond range")
			}
			out.endNs = out.startNs + delta
			out.endStr = strconv.FormatUint(out.endNs, 10)
			out.hasEnd = true
		}
	}
	if out.hasStart && out.hasEnd && out.startNs > out.endNs {
		return out, fmt.Errorf("endTime must be greater than or equal to startTime")
	}
	if out.allTime && out.hasNarrowing {
		out.allTime = false
	}
	return out, nil
}

// validateTimeWindowInputSyntax checks time window field conflicts and syntax
// without making any RPC calls. It reports whether any narrowing time filter was supplied.
func validateTimeWindowInputSyntax(in timeWindowInput) (bool, error) {
	norm, err := normalizeTimeWindowInput(in)
	return norm.hasNarrowing, err
}

func resolveWindow(
	ctx context.Context,
	ds DataSource,
	in timeWindowInput,
	scope windowScope,
	defaultUnbounded bool,
	now time.Time,
) (resolvedWindow, error) {
	norm, err := normalizeTimeWindowInput(in)
	if err != nil {
		return resolvedWindow{}, err
	}

	hasStart := norm.hasStart
	hasEnd := norm.hasEnd
	hasSince := norm.hasSince
	hasAnchor := norm.hasAnchor
	startStr, startNs := norm.startStr, norm.startNs
	endStr, endNs := norm.endStr, norm.endNs
	sinceDur := norm.sinceDur
	anchorBase := norm.anchorBase
	anchorOffset := norm.anchorOffset
	anchorRaw := norm.anchorRaw

	bounds := fetchDiscoverBounds(ctx, ds)
	storedMin, storedMax := bounds.rangeForScope(scope)

	if norm.allTime || (defaultUnbounded && !hasStart && !hasEnd && !hasSince && !hasAnchor) {
		return resolvedWindow{
			StoredMinNs: storedMin,
			StoredMaxNs: storedMax,
			BoundsOK:    bounds.ok,
			Bounds:      bounds,
			Label:       "all stored",
		}, nil
	}

	if hasStart || hasEnd {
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
		sinceLabel = norm.sinceLabel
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
