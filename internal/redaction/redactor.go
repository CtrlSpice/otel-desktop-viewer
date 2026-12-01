package redaction

import (
	"fmt"
	"regexp"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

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
	_, err := New(*c)
	return err
}

// Redactor applies compiled key and value masking rules without flattening
// nested containers or altering numeric types and IEEE float bit patterns.
type Redactor struct {
	keyPatterns   []*regexp.Regexp
	valuePatterns []*regexp.Regexp
}

// New compiles a Redactor from the supplied key and value patterns.
func New(cfg Config) (*Redactor, error) {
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

// IsBlockedKey reports whether key matches any blocked key pattern.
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

// String masks all blocked value matches in s with Mask.
func (r *Redactor) String(s string) string {
	if r == nil || s == "" {
		return s
	}
	out := s
	for _, re := range r.valuePatterns {
		out = re.ReplaceAllString(out, Mask)
	}
	return out
}

// Traces redacts resource, scope, span, event, and link attributes plus span
// status messages in place while preserving nested container types.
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

// Logs redacts resource, scope, and log attributes plus log bodies in place
// while preserving nested container types.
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
// exemplar filtered attributes in place while preserving nested container types.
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

func (r *Redactor) redactMap(m pcommon.Map) {
	for k, v := range m.All() {
		if r.IsBlockedKey(k) {
			v.SetStr(Mask)
			continue
		}
		r.redactValue(v)
	}
}

func (r *Redactor) redactValue(v pcommon.Value) {
	switch v.Type() {
	case pcommon.ValueTypeStr:
		s := v.Str()
		if masked := r.String(s); masked != s {
			v.SetStr(masked)
		}
	case pcommon.ValueTypeMap:
		r.redactMap(v.Map())
	case pcommon.ValueTypeSlice:
		for _, elem := range v.Slice().All() {
			r.redactValue(elem)
		}
	}
}
