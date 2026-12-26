package redaction

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

var (
	// ErrNilRedactor is returned when sealing is attempted with a nil Redactor.
	ErrNilRedactor = errors.New("redaction: nil redactor")

	// ErrUnsealedPayload is returned when an unsealed or zero-value redacted
	// payload is unwrapped or passed to a store write door.
	ErrUnsealedPayload = errors.New("redaction: unsealed payload")
)

// Provider exposes the active Redactor from a Collector host extension so
// runtime settings updates apply to incoming telemetry without restarting.
type Provider interface {
	Redactor() *Redactor
}

// RedactedTraces wraps a ptrace.Traces payload minted by a non-nil Redactor.
// Zero values are unsealed and rejected at store write doors.
type RedactedTraces struct {
	traces ptrace.Traces
	sealed bool
}

// RedactedLogs wraps a plog.Logs payload minted by a non-nil Redactor.
// Zero values are unsealed and rejected at store write doors.
type RedactedLogs struct {
	logs   plog.Logs
	sealed bool
}

// RedactedMetrics wraps a pmetric.Metrics payload minted by a non-nil Redactor.
// Zero values are unsealed and rejected at store write doors.
type RedactedMetrics struct {
	metrics pmetric.Metrics
	sealed  bool
}

// RedactedString wraps a string minted by a non-nil Redactor.
// Zero values are unsealed and rejected on unwrap or at store write doors.
type RedactedString struct {
	value  string
	sealed bool
}

var (
	_ fmt.Stringer   = RedactedTraces{}
	_ fmt.GoStringer = RedactedTraces{}
	_ slog.LogValuer = RedactedTraces{}
	_ fmt.Stringer   = RedactedLogs{}
	_ fmt.GoStringer = RedactedLogs{}
	_ slog.LogValuer = RedactedLogs{}
	_ fmt.Stringer   = RedactedMetrics{}
	_ fmt.GoStringer = RedactedMetrics{}
	_ slog.LogValuer = RedactedMetrics{}
	_ fmt.Stringer   = RedactedString{}
	_ fmt.GoStringer = RedactedString{}
	_ slog.LogValuer = RedactedString{}
)

// SealTraces redacts td in place and returns a sealed RedactedTraces value.
// A nil receiver fails closed with ErrNilRedactor without modifying td.
func (r *Redactor) SealTraces(td ptrace.Traces) (RedactedTraces, error) {
	if r == nil {
		return RedactedTraces{}, ErrNilRedactor
	}
	r.Traces(td)
	return RedactedTraces{traces: td, sealed: true}, nil
}

// SealLogs redacts ld in place and returns a sealed RedactedLogs value.
// A nil receiver fails closed with ErrNilRedactor without modifying ld.
func (r *Redactor) SealLogs(ld plog.Logs) (RedactedLogs, error) {
	if r == nil {
		return RedactedLogs{}, ErrNilRedactor
	}
	r.Logs(ld)
	return RedactedLogs{logs: ld, sealed: true}, nil
}

// SealMetrics redacts md in place and returns a sealed RedactedMetrics value.
// A nil receiver fails closed with ErrNilRedactor without modifying md.
func (r *Redactor) SealMetrics(md pmetric.Metrics) (RedactedMetrics, error) {
	if r == nil {
		return RedactedMetrics{}, ErrNilRedactor
	}
	r.Metrics(md)
	return RedactedMetrics{metrics: md, sealed: true}, nil
}

// SealString redacts s and returns a sealed RedactedString value.
// A nil receiver fails closed with ErrNilRedactor.
func (r *Redactor) SealString(s string) (RedactedString, error) {
	if r == nil {
		return RedactedString{}, ErrNilRedactor
	}
	return RedactedString{value: r.String(s), sealed: true}, nil
}

// SealOptString redacts optional s and returns a sealed *RedactedString value.
// A nil receiver fails closed with ErrNilRedactor even when s is nil.
func (r *Redactor) SealOptString(s *string) (*RedactedString, error) {
	if r == nil {
		return nil, ErrNilRedactor
	}
	if s == nil {
		return nil, nil
	}
	rs, err := r.SealString(*s)
	if err != nil {
		return nil, err
	}
	return &rs, nil
}

// IsSealed reports whether rt was minted by a non-nil Redactor.
func (rt RedactedTraces) IsSealed() bool {
	return rt.sealed
}

// Traces returns the redacted payload or ErrUnsealedPayload when unsealed.
func (rt RedactedTraces) Traces() (ptrace.Traces, error) {
	if !rt.sealed {
		return ptrace.Traces{}, ErrUnsealedPayload
	}
	return rt.traces, nil
}

// String prevents formatting from dumping the inner payload.
func (RedactedTraces) String() string {
	return "[redacted-traces]"
}

// GoString prevents %#v formatting from dumping the inner payload.
func (RedactedTraces) GoString() string {
	return "[redacted-traces]"
}

// LogValue prevents structured logging from dumping the inner payload.
func (RedactedTraces) LogValue() slog.Value {
	return slog.StringValue("[redacted-traces]")
}

// IsSealed reports whether rl was minted by a non-nil Redactor.
func (rl RedactedLogs) IsSealed() bool {
	return rl.sealed
}

// Logs returns the redacted payload or ErrUnsealedPayload when unsealed.
func (rl RedactedLogs) Logs() (plog.Logs, error) {
	if !rl.sealed {
		return plog.Logs{}, ErrUnsealedPayload
	}
	return rl.logs, nil
}

// String prevents formatting from dumping the inner payload.
func (RedactedLogs) String() string {
	return "[redacted-logs]"
}

// GoString prevents %#v formatting from dumping the inner payload.
func (RedactedLogs) GoString() string {
	return "[redacted-logs]"
}

// LogValue prevents structured logging from dumping the inner payload.
func (RedactedLogs) LogValue() slog.Value {
	return slog.StringValue("[redacted-logs]")
}

// IsSealed reports whether rm was minted by a non-nil Redactor.
func (rm RedactedMetrics) IsSealed() bool {
	return rm.sealed
}

// Metrics returns the redacted payload or ErrUnsealedPayload when unsealed.
func (rm RedactedMetrics) Metrics() (pmetric.Metrics, error) {
	if !rm.sealed {
		return pmetric.Metrics{}, ErrUnsealedPayload
	}
	return rm.metrics, nil
}

// String prevents formatting from dumping the inner payload.
func (RedactedMetrics) String() string {
	return "[redacted-metrics]"
}

// GoString prevents %#v formatting from dumping the inner payload.
func (RedactedMetrics) GoString() string {
	return "[redacted-metrics]"
}

// LogValue prevents structured logging from dumping the inner payload.
func (RedactedMetrics) LogValue() slog.Value {
	return slog.StringValue("[redacted-metrics]")
}

// IsSealed reports whether rs was minted by a non-nil Redactor.
func (rs RedactedString) IsSealed() bool {
	return rs.sealed
}

// Value returns the redacted string or ErrUnsealedPayload when unsealed.
func (rs RedactedString) Value() (string, error) {
	if !rs.sealed {
		return "", ErrUnsealedPayload
	}
	return rs.value, nil
}

// TrimSpace returns a sealed RedactedString with leading and trailing
// whitespace removed, or ErrUnsealedPayload when unsealed.
func (rs RedactedString) TrimSpace() (RedactedString, error) {
	if !rs.sealed {
		return RedactedString{}, ErrUnsealedPayload
	}
	return RedactedString{value: strings.TrimSpace(rs.value), sealed: true}, nil
}

// String prevents formatting from dumping the inner payload.
func (RedactedString) String() string {
	return "[redacted-string]"
}

// GoString prevents %#v formatting from dumping the inner payload.
func (RedactedString) GoString() string {
	return "[redacted-string]"
}

// LogValue prevents structured logging from dumping the inner payload.
func (RedactedString) LogValue() slog.Value {
	return slog.StringValue("[redacted-string]")
}
