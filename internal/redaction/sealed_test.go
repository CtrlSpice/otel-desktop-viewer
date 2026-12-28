package redaction

import (
	"bytes"
	"fmt"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

func TestSealRedactsAndMarksPayloadsSealed(t *testing.T) {
	r, err := Default()
	require.NoError(t, err)

	t.Run("traces", func(t *testing.T) {
		td := ptrace.NewTraces()
		span := td.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans().AppendEmpty()
		span.Attributes().PutStr("api_key", "raw-trace-secret")

		sealed, err := r.SealTraces(td)
		require.NoError(t, err)
		assert.True(t, sealed.IsSealed())

		unwrapped, err := sealed.Traces()
		require.NoError(t, err)
		assert.Equal(t, Mask, unwrapped.ResourceSpans().At(0).ScopeSpans().At(0).Spans().At(0).Attributes().AsRaw()["api_key"])
	})

	t.Run("logs", func(t *testing.T) {
		ld := plog.NewLogs()
		lr := ld.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
		lr.Body().SetStr("Authorization: Bearer raw-log-secret")

		sealed, err := r.SealLogs(ld)
		require.NoError(t, err)
		assert.True(t, sealed.IsSealed())

		unwrapped, err := sealed.Logs()
		require.NoError(t, err)
		assert.Equal(t, Mask, unwrapped.ResourceLogs().At(0).ScopeLogs().At(0).LogRecords().At(0).Body().Str())
	})

	t.Run("metrics", func(t *testing.T) {
		md := pmetric.NewMetrics()
		dp := md.ResourceMetrics().AppendEmpty().ScopeMetrics().AppendEmpty().Metrics().AppendEmpty().SetEmptyGauge().DataPoints().AppendEmpty()
		dp.Attributes().PutStr("password", "raw-metric-secret")

		sealed, err := r.SealMetrics(md)
		require.NoError(t, err)
		assert.True(t, sealed.IsSealed())

		unwrapped, err := sealed.Metrics()
		require.NoError(t, err)
		assert.Equal(t, Mask, unwrapped.ResourceMetrics().At(0).ScopeMetrics().At(0).Metrics().At(0).Gauge().DataPoints().At(0).Attributes().AsRaw()["password"])
	})

	t.Run("string", func(t *testing.T) {
		sealed, err := r.SealString("  Authorization: Bearer raw-string-secret  ")
		require.NoError(t, err)
		assert.True(t, sealed.IsSealed())

		unwrapped, err := sealed.Value()
		require.NoError(t, err)
		assert.Equal(t, " "+Mask+"  ", unwrapped)

		trimmed, err := sealed.TrimSpace()
		require.NoError(t, err)
		assert.True(t, trimmed.IsSealed())
		trimmedVal, err := trimmed.Value()
		require.NoError(t, err)
		assert.Equal(t, Mask, trimmedVal)
	})

	t.Run("optional string", func(t *testing.T) {
		optNil, err := r.SealOptString(nil)
		require.NoError(t, err)
		assert.Nil(t, optNil)

		raw := "Bearer raw-opt-secret"
		optSealed, err := r.SealOptString(&raw)
		require.NoError(t, err)
		require.NotNil(t, optSealed)
		assert.True(t, optSealed.IsSealed())
		unwrapped, err := optSealed.Value()
		require.NoError(t, err)
		assert.Equal(t, Mask, unwrapped)
	})
}

func TestNilRedactorSealFailsClosedWithoutMutatingInput(t *testing.T) {
	var nilRedactor *Redactor

	td := ptrace.NewTraces()
	span := td.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	span.Attributes().PutStr("password", "untouched-trace-secret")
	sealedTraces, err := nilRedactor.SealTraces(td)
	require.ErrorIs(t, err, ErrNilRedactor)
	assert.False(t, sealedTraces.IsSealed())
	assert.Equal(t, "untouched-trace-secret", span.Attributes().AsRaw()["password"])

	ld := plog.NewLogs()
	lr := ld.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
	lr.Body().SetStr("Bearer untouched-log-secret")
	sealedLogs, err := nilRedactor.SealLogs(ld)
	require.ErrorIs(t, err, ErrNilRedactor)
	assert.False(t, sealedLogs.IsSealed())
	assert.Equal(t, "Bearer untouched-log-secret", lr.Body().Str())

	md := pmetric.NewMetrics()
	dp := md.ResourceMetrics().AppendEmpty().ScopeMetrics().AppendEmpty().Metrics().AppendEmpty().SetEmptyGauge().DataPoints().AppendEmpty()
	dp.Attributes().PutStr("api_key", "untouched-metric-secret")
	sealedMetrics, err := nilRedactor.SealMetrics(md)
	require.ErrorIs(t, err, ErrNilRedactor)
	assert.False(t, sealedMetrics.IsSealed())
	assert.Equal(t, "untouched-metric-secret", dp.Attributes().AsRaw()["api_key"])

	sealedStr, err := nilRedactor.SealString("Bearer untouched-string-secret")
	require.ErrorIs(t, err, ErrNilRedactor)
	assert.False(t, sealedStr.IsSealed())

	optNil, err := nilRedactor.SealOptString(nil)
	require.ErrorIs(t, err, ErrNilRedactor)
	assert.Nil(t, optNil)

	rawOpt := "Bearer untouched-opt-secret"
	optVal, err := nilRedactor.SealOptString(&rawOpt)
	require.ErrorIs(t, err, ErrNilRedactor)
	assert.Nil(t, optVal)
	assert.Equal(t, "Bearer untouched-opt-secret", rawOpt)
}

func TestZeroValueRedactedPayloadsRejectUnwrap(t *testing.T) {
	var rt RedactedTraces
	assert.False(t, rt.IsSealed())
	_, err := rt.Traces()
	require.ErrorIs(t, err, ErrUnsealedPayload)

	var rl RedactedLogs
	assert.False(t, rl.IsSealed())
	_, err = rl.Logs()
	require.ErrorIs(t, err, ErrUnsealedPayload)

	var rm RedactedMetrics
	assert.False(t, rm.IsSealed())
	_, err = rm.Metrics()
	require.ErrorIs(t, err, ErrUnsealedPayload)

	var rs RedactedString
	assert.False(t, rs.IsSealed())
	_, err = rs.Value()
	require.ErrorIs(t, err, ErrUnsealedPayload)
	trimmed, err := rs.TrimSpace()
	require.ErrorIs(t, err, ErrUnsealedPayload)
	assert.False(t, trimmed.IsSealed())
}

func TestSealedPayloadFormattingAndLoggingHideInnerPayload(t *testing.T) {
	r, err := Default()
	require.NoError(t, err)

	td := ptrace.NewTraces()
	td.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans().AppendEmpty().SetName("sensitive-trace-marker")
	rt, err := r.SealTraces(td)
	require.NoError(t, err)

	ld := plog.NewLogs()
	ld.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().Body().SetStr("sensitive-log-marker")
	rl, err := r.SealLogs(ld)
	require.NoError(t, err)

	md := pmetric.NewMetrics()
	md.ResourceMetrics().AppendEmpty().ScopeMetrics().AppendEmpty().Metrics().AppendEmpty().SetName("sensitive-metric-marker")
	rm, err := r.SealMetrics(md)
	require.NoError(t, err)

	rs, err := r.SealString("sensitive-string-marker")
	require.NoError(t, err)

	cases := []struct {
		name   string
		val    any
		marker string
		want   string
	}{
		{name: "traces value", val: rt, marker: "sensitive-trace-marker", want: "[redacted-traces]"},
		{name: "traces ptr", val: &rt, marker: "sensitive-trace-marker", want: "[redacted-traces]"},
		{name: "traces zero", val: RedactedTraces{}, marker: "sensitive-trace-marker", want: "[redacted-traces]"},
		{name: "logs value", val: rl, marker: "sensitive-log-marker", want: "[redacted-logs]"},
		{name: "logs ptr", val: &rl, marker: "sensitive-log-marker", want: "[redacted-logs]"},
		{name: "logs zero", val: RedactedLogs{}, marker: "sensitive-log-marker", want: "[redacted-logs]"},
		{name: "metrics value", val: rm, marker: "sensitive-metric-marker", want: "[redacted-metrics]"},
		{name: "metrics ptr", val: &rm, marker: "sensitive-metric-marker", want: "[redacted-metrics]"},
		{name: "metrics zero", val: RedactedMetrics{}, marker: "sensitive-metric-marker", want: "[redacted-metrics]"},
		{name: "string value", val: rs, marker: "sensitive-string-marker", want: "[redacted-string]"},
		{name: "string ptr", val: &rs, marker: "sensitive-string-marker", want: "[redacted-string]"},
		{name: "string zero", val: RedactedString{}, marker: "sensitive-string-marker", want: "[redacted-string]"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, fmt.Sprint(tc.val))
			assert.Equal(t, tc.want, fmt.Sprintf("%#v", tc.val))

			var buf bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&buf, nil))
			logger.Info("payload", "data", tc.val)
			out := buf.String()
			assert.Contains(t, out, tc.want)
			assert.NotContains(t, out, tc.marker)
		})
	}
}
