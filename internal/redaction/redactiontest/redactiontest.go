// Package redactiontest provides test helpers that seal OTLP payloads through
// the real default Redactor.
package redactiontest

import (
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

// SealTraces redacts and seals td through redaction.Default().
func SealTraces(tb testing.TB, td ptrace.Traces) redaction.RedactedTraces {
	tb.Helper()
	r, err := redaction.Default()
	require.NoError(tb, err)
	sealed, err := r.SealTraces(td)
	require.NoError(tb, err)
	return sealed
}

// SealLogs redacts and seals ld through redaction.Default().
func SealLogs(tb testing.TB, ld plog.Logs) redaction.RedactedLogs {
	tb.Helper()
	r, err := redaction.Default()
	require.NoError(tb, err)
	sealed, err := r.SealLogs(ld)
	require.NoError(tb, err)
	return sealed
}

// SealMetrics redacts and seals md through redaction.Default().
func SealMetrics(tb testing.TB, md pmetric.Metrics) redaction.RedactedMetrics {
	tb.Helper()
	r, err := redaction.Default()
	require.NoError(tb, err)
	sealed, err := r.SealMetrics(md)
	require.NoError(tb, err)
	return sealed
}
