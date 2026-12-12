package redaction

import (
	"bytes"
	"cmp"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

const (
	// MaxCustomPatterns bounds the number of user-supplied patterns per list.
	MaxCustomPatterns = 64

	// MaxCustomPatternLength bounds the UTF-8 byte length of a single pattern.
	MaxCustomPatternLength = 256
)

// ValidateCustomPatterns checks a slice of user-configured redaction patterns.
func ValidateCustomPatterns(field string, patterns []string) error {
	if len(patterns) > MaxCustomPatterns {
		return fmt.Errorf("%s cannot exceed %d patterns", field, MaxCustomPatterns)
	}
	for i, expr := range patterns {
		if err := ValidateCustomPattern(expr); err != nil {
			return fmt.Errorf("%s[%d]: %w", field, i, err)
		}
	}
	return nil
}

// ValidateCustomPattern checks that a user-configured regular expression is
// non-empty, single-line UTF-8, bounded, valid RE2, and does not match empty text.
func ValidateCustomPattern(expr string) error {
	if !utf8.ValidString(expr) {
		return fmt.Errorf("pattern must be valid UTF-8")
	}
	for _, r := range expr {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("pattern cannot contain newlines or control characters")
		}
	}
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return fmt.Errorf("pattern cannot be empty")
	}
	if len(trimmed) > MaxCustomPatternLength {
		return fmt.Errorf("pattern exceeds %d characters", MaxCustomPatternLength)
	}
	parsed, err := syntax.Parse(trimmed, syntax.Perl)
	if err != nil {
		if strings.Contains(trimmed, `\`) && strings.Contains(err.Error(), "escape") {
			return fmt.Errorf("invalid regular expression %q: %w (double backslashes as \\\\ for literal paths)", trimmed, err)
		}
		return fmt.Errorf("invalid regular expression %q: %w", trimmed, err)
	}
	if canMatchZeroLength(parsed.Simplify()) {
		return fmt.Errorf("pattern %q matches empty text and would mask every value", trimmed)
	}
	if _, err := regexp.Compile(trimmed); err != nil {
		return fmt.Errorf("invalid regular expression %q: %w", trimmed, err)
	}
	return nil
}

func canMatchZeroLength(re *syntax.Regexp) bool {
	switch re.Op {
	case syntax.OpEmptyMatch,
		syntax.OpBeginLine,
		syntax.OpEndLine,
		syntax.OpBeginText,
		syntax.OpEndText,
		syntax.OpWordBoundary,
		syntax.OpNoWordBoundary,
		syntax.OpStar,
		syntax.OpQuest:
		return true
	case syntax.OpLiteral:
		return len(re.Rune) == 0
	case syntax.OpCharClass, syntax.OpAnyCharNotNL, syntax.OpAnyChar, syntax.OpNoMatch:
		return false
	case syntax.OpCapture, syntax.OpPlus:
		return len(re.Sub) == 0 || canMatchZeroLength(re.Sub[0])
	case syntax.OpRepeat:
		return re.Min <= 0 || len(re.Sub) == 0 || canMatchZeroLength(re.Sub[0])
	case syntax.OpConcat:
		for _, sub := range re.Sub {
			if !canMatchZeroLength(sub) {
				return false
			}
		}
		return true
	case syntax.OpAlternate:
		for _, sub := range re.Sub {
			if canMatchZeroLength(sub) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

// Config defines key and value regular expressions for secret masking.
type Config struct {
	BlockedKeyPatterns []string `mapstructure:"blocked_key_patterns" yaml:"blocked_key_patterns"`
	BlockedValues      []string `mapstructure:"blocked_values" yaml:"blocked_values"`
}

// Validate checks that every configured key and value pattern compiles.
func (c *Config) Validate() error {
	if c == nil {
		return fmt.Errorf("nil redaction config")
	}
	_, err := newRedactor(*c)
	return err
}

// Redactor masks secrets matching configured key and value patterns.
type Redactor struct {
	keyPatterns   []*regexp.Regexp
	valuePatterns []*regexp.Regexp
}

func newRedactor(cfg Config) (*Redactor, error) {
	keys := make([]*regexp.Regexp, len(cfg.BlockedKeyPatterns))
	for i, expr := range cfg.BlockedKeyPatterns {
		re, err := regexp.Compile(expr)
		if err != nil {
			return nil, fmt.Errorf("invalid blocked_key_patterns[%d]: %w", i, err)
		}
		keys[i] = re
	}
	values := make([]*regexp.Regexp, len(cfg.BlockedValues))
	for i, expr := range cfg.BlockedValues {
		re, err := regexp.Compile(expr)
		if err != nil {
			return nil, fmt.Errorf("invalid blocked_values[%d]: %w", i, err)
		}
		values[i] = re
	}
	return &Redactor{keyPatterns: keys, valuePatterns: values}, nil
}

// IsBlockedKey reports whether key matches any configured blocked key pattern.
func (r *Redactor) IsBlockedKey(key string) bool {
	if r == nil {
		return false
	}
	for _, re := range r.keyPatterns {
		if re.MatchString(key) {
			return true
		}
	}
	return false
}

type redactInterval struct {
	start int
	end   int
}

func mergeRedactIntervals(intervals []redactInterval) []redactInterval {
	if len(intervals) <= 1 {
		return intervals
	}
	slices.SortFunc(intervals, func(a, b redactInterval) int {
		if a.start != b.start {
			return cmp.Compare(a.start, b.start)
		}
		return cmp.Compare(b.end, a.end)
	})
	merged := intervals[:1]
	for _, next := range intervals[1:] {
		cur := &merged[len(merged)-1]
		if next.start < cur.end || (next.start == cur.end && next.start == next.end) {
			if next.end > cur.end {
				cur.end = next.end
			}
			continue
		}
		merged = append(merged, next)
	}
	return merged
}

func (r *Redactor) matchedIntervals(findAll func(*regexp.Regexp) [][]int) []redactInterval {
	var intervals []redactInterval
	for _, re := range r.valuePatterns {
		for _, loc := range findAll(re) {
			intervals = append(intervals, redactInterval{start: loc[0], end: loc[1]})
		}
	}
	return mergeRedactIntervals(intervals)
}

// String masks any substrings in s matching configured blocked value patterns
// in a single pass against the original string.
func (r *Redactor) String(s string) string {
	if r == nil || s == "" || len(r.valuePatterns) == 0 {
		return s
	}
	intervals := r.matchedIntervals(func(re *regexp.Regexp) [][]int {
		return re.FindAllStringIndex(s, -1)
	})
	if len(intervals) == 0 {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	pos := 0
	for _, iv := range intervals {
		out.WriteString(s[pos:iv.start])
		out.WriteString(Mask)
		pos = iv.end
	}
	out.WriteString(s[pos:])
	return out.String()
}

// Bytes masks any byte slices matching configured blocked value patterns in a
// single pass while preserving arbitrary binary bytes when no pattern matches.
func (r *Redactor) Bytes(b []byte) []byte {
	if len(b) == 0 {
		return bytes.Clone(b)
	}
	if r == nil || len(r.valuePatterns) == 0 {
		return bytes.Clone(b)
	}
	intervals := r.matchedIntervals(func(re *regexp.Regexp) [][]int {
		return re.FindAllIndex(b, -1)
	})
	if len(intervals) == 0 {
		return bytes.Clone(b)
	}
	out := make([]byte, 0, len(b))
	pos := 0
	for _, iv := range intervals {
		out = append(out, b[pos:iv.start]...)
		out = append(out, Mask...)
		pos = iv.end
	}
	out = append(out, b[pos:]...)
	return out
}

// Traces redacts resource, scope, span, event, and link attributes and span
// status messages in place.
func (r *Redactor) Traces(td ptrace.Traces) {
	if r == nil {
		return
	}
	for _, rs := range td.ResourceSpans().All() {
		r.redactMap(rs.Resource().Attributes())
		for _, ss := range rs.ScopeSpans().All() {
			r.redactMap(ss.Scope().Attributes())
			for _, span := range ss.Spans().All() {
				r.redactMap(span.Attributes())
				if msg := span.Status().Message(); msg != "" {
					if masked := r.String(msg); masked != msg {
						span.Status().SetMessage(masked)
					}
				}
				for _, event := range span.Events().All() {
					r.redactMap(event.Attributes())
				}
				for _, link := range span.Links().All() {
					r.redactMap(link.Attributes())
				}
			}
		}
	}
}

// Logs redacts resource, scope, and log attributes and log bodies in place.
func (r *Redactor) Logs(ld plog.Logs) {
	if r == nil {
		return
	}
	for _, rl := range ld.ResourceLogs().All() {
		r.redactMap(rl.Resource().Attributes())
		for _, sl := range rl.ScopeLogs().All() {
			r.redactMap(sl.Scope().Attributes())
			for _, lr := range sl.LogRecords().All() {
				r.redactMap(lr.Attributes())
				r.redactValue(lr.Body())
			}
		}
	}
}

// Metrics redacts resource, scope, metric metadata, datapoint attributes, and
// exemplar filtered attributes in place.
func (r *Redactor) Metrics(md pmetric.Metrics) {
	if r == nil {
		return
	}
	for _, rm := range md.ResourceMetrics().All() {
		r.redactMap(rm.Resource().Attributes())
		for _, sm := range rm.ScopeMetrics().All() {
			r.redactMap(sm.Scope().Attributes())
			for _, m := range sm.Metrics().All() {
				r.redactMap(m.Metadata())
				switch m.Type() {
				case pmetric.MetricTypeGauge:
					for _, dp := range m.Gauge().DataPoints().All() {
						r.redactMap(dp.Attributes())
						r.redactExemplars(dp.Exemplars())
					}
				case pmetric.MetricTypeSum:
					for _, dp := range m.Sum().DataPoints().All() {
						r.redactMap(dp.Attributes())
						r.redactExemplars(dp.Exemplars())
					}
				case pmetric.MetricTypeHistogram:
					for _, dp := range m.Histogram().DataPoints().All() {
						r.redactMap(dp.Attributes())
						r.redactExemplars(dp.Exemplars())
					}
				case pmetric.MetricTypeExponentialHistogram:
					for _, dp := range m.ExponentialHistogram().DataPoints().All() {
						r.redactMap(dp.Attributes())
						r.redactExemplars(dp.Exemplars())
					}
				case pmetric.MetricTypeSummary:
					for _, dp := range m.Summary().DataPoints().All() {
						r.redactMap(dp.Attributes())
					}
				}
			}
		}
	}
}

func (r *Redactor) redactExemplars(exemplars pmetric.ExemplarSlice) {
	for _, ex := range exemplars.All() {
		r.redactMap(ex.FilteredAttributes())
	}
}

// RedactMapKeys maps raw map keys to unique, deterministic masked keys.
// Non-colliding keys keep r.String(k) verbatim, while colliding masked keys
// receive numbered suffixes like "**** (1)" and "**** (2)" so entries never drop.
func (r *Redactor) RedactMapKeys(rawKeys []string) map[string]string {
	sorted := make([]string, len(rawKeys))
	copy(sorted, rawKeys)
	sort.Strings(sorted)

	out := make(map[string]string, len(sorted))
	if r == nil {
		for _, k := range sorted {
			out[k] = k
		}
		return out
	}

	masked := make([]string, len(sorted))
	counts := make(map[string]int, len(sorted))
	used := make(map[string]bool, len(sorted))
	hasChange := false
	for i, k := range sorted {
		rk := r.String(k)
		masked[i] = rk
		counts[rk]++
		if rk == k {
			used[k] = true
		} else {
			hasChange = true
		}
	}
	if !hasChange {
		for _, k := range sorted {
			out[k] = k
		}
		return out
	}

	seq := make(map[string]int)
	for i, k := range sorted {
		rk := masked[i]
		if rk == k {
			out[k] = k
			continue
		}
		if counts[rk] == 1 && !used[rk] {
			used[rk] = true
			out[k] = rk
			continue
		}
		n := seq[rk] + 1
		for {
			candidate := fmt.Sprintf("%s (%d)", rk, n)
			if !used[candidate] {
				seq[rk] = n
				used[candidate] = true
				out[k] = candidate
				break
			}
			n++
		}
	}
	return out
}

func (r *Redactor) redactMap(m pcommon.Map) {
	rawKeys := make([]string, 0, m.Len())
	for k, v := range m.All() {
		if r.IsBlockedKey(k) {
			v.SetStr(Mask)
		} else {
			r.redactValue(v)
		}
		rawKeys = append(rawKeys, k)
	}
	keyMap := r.RedactMapKeys(rawKeys)
	var renamed []string
	for _, k := range rawKeys {
		if keyMap[k] != k {
			renamed = append(renamed, k)
		}
	}
	if len(renamed) == 0 {
		return
	}
	sort.Strings(renamed)
	staged := make([]struct {
		newKey string
		val    pcommon.Value
	}, 0, len(renamed))
	for _, k := range renamed {
		v, ok := m.Get(k)
		if !ok {
			continue
		}
		cp := pcommon.NewValueEmpty()
		v.CopyTo(cp)
		m.Remove(k)
		staged = append(staged, struct {
			newKey string
			val    pcommon.Value
		}{newKey: keyMap[k], val: cp})
	}
	for _, item := range staged {
		item.val.CopyTo(m.PutEmpty(item.newKey))
	}
}

func (r *Redactor) redactValue(v pcommon.Value) {
	switch v.Type() {
	case pcommon.ValueTypeStr:
		s := v.Str()
		if masked := r.String(s); masked != s {
			v.SetStr(masked)
		}
	case pcommon.ValueTypeBytes:
		raw := v.Bytes().AsRaw()
		if masked := r.Bytes(raw); !bytes.Equal(masked, raw) {
			v.Bytes().FromRaw(masked)
		}
	case pcommon.ValueTypeMap:
		r.redactMap(v.Map())
	case pcommon.ValueTypeSlice:
		for _, elem := range v.Slice().All() {
			r.redactValue(elem)
		}
	}
}
