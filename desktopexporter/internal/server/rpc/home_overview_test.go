package rpc

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"golang.org/x/exp/jsonrpc2"
)

type homeOverviewWire struct {
	StartTime     *string                  `json:"startTime"`
	EndTime       *string                  `json:"endTime"`
	BucketWidthNs *string                  `json:"bucketWidthNs"`
	Buckets       []homeOverviewBucketWire `json:"buckets"`
}

type homeOverviewBucketWire struct {
	BucketStart          string `json:"bucketStart"`
	ServiceIdentity      string `json:"serviceIdentity"`
	ServiceName          string `json:"serviceName"`
	ServiceNamespace     string `json:"serviceNamespace"`
	TraceCount           int64  `json:"traceCount"`
	MetricDatapointCount int64  `json:"metricDatapointCount"`
	LogCount             int64  `json:"logCount"`
	TotalCount           int64  `json:"totalCount"`
	ErrorSpanCount       int64  `json:"errorSpanCount"`
	ErrorLogCount        int64  `json:"errorLogCount"`
	ErrorCount           int64  `json:"errorCount"`
}

func callHomeOverview(t *testing.T, h *Handler, params any) homeOverviewWire {
	t.Helper()
	res, err := h.Handle(context.Background(), createRequest("getHomeOverview", params))
	require.NoError(t, err)
	var out homeOverviewWire
	require.NoError(t, json.Unmarshal(res.(json.RawMessage), &out))
	return out
}

func TestHomeOverviewEmptyAndInvalid(t *testing.T) {
	h := setupHandler(t)

	empty := callHomeOverview(t, h, nil)
	require.Nil(t, empty.StartTime)
	require.Nil(t, empty.EndTime)
	require.Nil(t, empty.BucketWidthNs)
	require.Empty(t, empty.Buckets)

	_, err := h.Handle(context.Background(), createRequest("getHomeOverview", []any{map[string]any{"unknown": 1}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

	_, err = h.Handle(context.Background(), createRequest("getHomeOverview", []any{map[string]any{"targetBuckets": -1}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

	_, err = h.Handle(context.Background(), createRequest("getHomeOverview", []any{map[string]any{"startTime": "not-a-number"}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)
}

func TestHomeOverviewSinglePointAndInvertedWindow(t *testing.T) {
	h := setupHandler(t)
	ctx := context.Background()
	const ts = uint64(1700000000_000_000_000)

	td := ptrace.NewTraces()
	rs := td.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "solo")
	sp := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp.SetTraceID(pcommon.TraceID([16]byte{1}))
	sp.SetSpanID(pcommon.SpanID([8]byte{1}))
	sp.SetName("single")
	sp.SetStartTimestamp(pcommon.Timestamp(ts))
	sp.SetEndTimestamp(pcommon.Timestamp(ts + 10_000_000))
	sealed := redactiontest.SealTraces(t, td)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(ctx, conn, sealed)
		return err
	}))

	single := callHomeOverview(t, h, []any{map[string]any{"targetBuckets": 20}})
	require.NotNil(t, single.BucketWidthNs)
	require.Len(t, single.Buckets, 1)
	require.Equal(t, "solo", single.Buckets[0].ServiceName)
	require.Equal(t, int64(1), single.Buckets[0].TraceCount)
	require.Equal(t, int64(1), single.Buckets[0].TotalCount)

	inverted := callHomeOverview(t, h, []any{map[string]any{
		"startTime": "1700000010000000000",
		"endTime":   "1700000000000000000",
	}})
	require.Nil(t, inverted.StartTime)
	require.Nil(t, inverted.EndTime)
	require.Nil(t, inverted.BucketWidthNs)
	require.Empty(t, inverted.Buckets)
}

func TestHomeOverviewMergesSignalsNamespacesAndErrors(t *testing.T) {
	h := setupHandler(t)
	ctx := context.Background()
	const base = uint64(1700000000_000_000_000)

	// Two spans in trace 1 (one error) for api in prod, plus one span for api in staging.
	td := ptrace.NewTraces()
	rsProd := td.ResourceSpans().AppendEmpty()
	rsProd.Resource().Attributes().PutStr("service.name", "api")
	rsProd.Resource().Attributes().PutStr("service.namespace", "prod")
	sp1 := rsProd.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp1.SetTraceID(pcommon.TraceID([16]byte{1}))
	sp1.SetSpanID(pcommon.SpanID([8]byte{1}))
	sp1.SetStartTimestamp(pcommon.Timestamp(base))
	sp1.SetEndTimestamp(pcommon.Timestamp(base + 1_000_000))
	sp1.Status().SetCode(ptrace.StatusCodeOk)
	sp2 := rsProd.ScopeSpans().At(0).Spans().AppendEmpty()
	sp2.SetTraceID(pcommon.TraceID([16]byte{1}))
	sp2.SetSpanID(pcommon.SpanID([8]byte{2}))
	sp2.SetStartTimestamp(pcommon.Timestamp(base + 500_000))
	sp2.SetEndTimestamp(pcommon.Timestamp(base + 2_000_000))
	sp2.Status().SetCode(ptrace.StatusCodeError)

	rsStaging := td.ResourceSpans().AppendEmpty()
	rsStaging.Resource().Attributes().PutStr("service.name", "api")
	rsStaging.Resource().Attributes().PutStr("service.namespace", "staging")
	sp3 := rsStaging.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp3.SetTraceID(pcommon.TraceID([16]byte{2}))
	sp3.SetSpanID(pcommon.SpanID([8]byte{3}))
	sp3.SetStartTimestamp(pcommon.Timestamp(base + 1_000_000))
	sp3.SetEndTimestamp(pcommon.Timestamp(base + 2_000_000))

	// Log for api in prod with timestamp=0 falling back to observed_timestamp (ERROR severity).
	ld := plog.NewLogs()
	rl := ld.ResourceLogs().AppendEmpty()
	rl.Resource().Attributes().PutStr("service.name", "api")
	rl.Resource().Attributes().PutStr("service.namespace", "prod")
	lr := rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
	lr.SetTimestamp(0)
	lr.SetObservedTimestamp(pcommon.Timestamp(base + 200_000))
	lr.SetSeverityNumber(plog.SeverityNumberError)
	lr.Body().SetStr("boom")

	// Metric datapoint for api in prod in the same bucket.
	md := pmetric.NewMetrics()
	rm := md.ResourceMetrics().AppendEmpty()
	rm.Resource().Attributes().PutStr("service.name", "api")
	rm.Resource().Attributes().PutStr("service.namespace", "prod")
	m := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
	m.SetName("requests")
	dp := m.SetEmptyGauge().DataPoints().AppendEmpty()
	dp.SetTimestamp(pcommon.Timestamp(base + 300_000))
	dp.SetDoubleValue(1)

	sealedTraces := redactiontest.SealTraces(t, td)
	sealedLogs := redactiontest.SealLogs(t, ld)
	sealedMetrics := redactiontest.SealMetrics(t, md)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		if _, err := spans.IngestReport(ctx, conn, sealedTraces); err != nil {
			return err
		}
		if _, err := logs.IngestReport(ctx, conn, sealedLogs); err != nil {
			return err
		}
		_, err := metrics.IngestReport(ctx, conn, sealedMetrics)
		return err
	}))

	overview := callHomeOverview(t, h, []any{map[string]any{"targetBuckets": 10}})
	require.Len(t, overview.Buckets, 2)

	prod := overview.Buckets[0]
	staging := overview.Buckets[1]
	require.Equal(t, "prod", prod.ServiceNamespace)
	require.Equal(t, "api", prod.ServiceName)
	require.Equal(t, int64(1), prod.TraceCount)
	require.Equal(t, int64(1), prod.MetricDatapointCount)
	require.Equal(t, int64(1), prod.LogCount)
	require.Equal(t, int64(3), prod.TotalCount)
	require.Equal(t, int64(1), prod.ErrorSpanCount)
	require.Equal(t, int64(1), prod.ErrorLogCount)
	require.Equal(t, int64(2), prod.ErrorCount)

	require.Equal(t, "staging", staging.ServiceNamespace)
	require.Equal(t, int64(1), staging.TraceCount)
	require.Equal(t, int64(0), staging.ErrorCount)
	require.NotEqual(t, prod.ServiceIdentity, staging.ServiceIdentity)

	// Excluding traces and metrics leaves only the fallback-timestamp error log.
	logsOnly := callHomeOverview(t, h, []any{map[string]any{
		"targetBuckets": 10,
		"queries": map[string]any{
			"traces":  false,
			"metrics": false,
			"logs":    nil,
		},
	}})
	require.Len(t, logsOnly.Buckets, 1)
	require.Equal(t, int64(0), logsOnly.Buckets[0].TraceCount)
	require.Equal(t, int64(0), logsOnly.Buckets[0].MetricDatapointCount)
	require.Equal(t, int64(1), logsOnly.Buckets[0].LogCount)
	require.Equal(t, int64(1), logsOnly.Buckets[0].ErrorLogCount)
}
