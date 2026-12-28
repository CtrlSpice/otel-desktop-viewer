package rpc

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"golang.org/x/exp/jsonrpc2"
)

type tracesOverviewWire struct {
	StartTime     *string                    `json:"startTime"`
	EndTime       *string                    `json:"endTime"`
	BucketWidthNs *string                    `json:"bucketWidthNs"`
	YMinNs        *string                    `json:"yMinNs"`
	YMaxNs        *string                    `json:"yMaxNs"`
	Buckets       []tracesOverviewBucketWire `json:"buckets"`
}

type tracesOverviewBucketWire struct {
	BucketStart      string  `json:"bucketStart"`
	ServiceIdentity  string  `json:"serviceIdentity"`
	ServiceName      string  `json:"serviceName"`
	ServiceNamespace string  `json:"serviceNamespace"`
	TraceCount       int64   `json:"traceCount"`
	ErrorCount       int64   `json:"errorCount"`
	MedianDurationNs *string `json:"medianDurationNs"`
	MaxDurationNs    *string `json:"maxDurationNs"`
}

func callTracesOverview(t *testing.T, h *Handler, params any) tracesOverviewWire {
	t.Helper()
	res, err := h.Handle(context.Background(), createRequest("getTracesOverview", params))
	require.NoError(t, err)
	var out tracesOverviewWire
	require.NoError(t, json.Unmarshal(res.(json.RawMessage), &out))
	return out
}

func TestTracesOverviewEmptyAndInvalid(t *testing.T) {
	h := setupHandler(t)

	empty := callTracesOverview(t, h, nil)
	require.Nil(t, empty.StartTime)
	require.Nil(t, empty.EndTime)
	require.Nil(t, empty.BucketWidthNs)
	require.Nil(t, empty.YMinNs)
	require.Nil(t, empty.YMaxNs)
	require.Empty(t, empty.Buckets)

	_, err := h.Handle(context.Background(), createRequest("getTracesOverview", []any{map[string]any{"unknown": 1}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

	_, err = h.Handle(context.Background(), createRequest("getTracesOverview", []any{map[string]any{"targetBuckets": -1}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

	_, err = h.Handle(context.Background(), createRequest("getTracesOverview", []any{map[string]any{"startTime": "bad"}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)
}

func TestTracesOverviewRootsOrphansErrorsAndQuery(t *testing.T) {
	h := setupHandler(t)
	ctx := context.Background()
	const base = uint64(1700000000_000_000_000)

	td := ptrace.NewTraces()
	// Trace 1: root on api/prod (10ms) with error child on db/prod (end at +30ms).
	rsAPI := td.ResourceSpans().AppendEmpty()
	rsAPI.Resource().Attributes().PutStr("service.name", "api")
	rsAPI.Resource().Attributes().PutStr("service.namespace", "prod")
	sp1 := rsAPI.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp1.SetTraceID(pcommon.TraceID([16]byte{1}))
	sp1.SetSpanID(pcommon.SpanID([8]byte{1}))
	sp1.SetName("GET /orders")
	sp1.SetStartTimestamp(pcommon.Timestamp(base))
	sp1.SetEndTimestamp(pcommon.Timestamp(base + 10_000_000))
	sp1.Status().SetCode(ptrace.StatusCodeOk)

	rsDB := td.ResourceSpans().AppendEmpty()
	rsDB.Resource().Attributes().PutStr("service.name", "db")
	rsDB.Resource().Attributes().PutStr("service.namespace", "prod")
	sp2 := rsDB.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp2.SetTraceID(pcommon.TraceID([16]byte{1}))
	sp2.SetSpanID(pcommon.SpanID([8]byte{2}))
	sp2.SetParentSpanID(pcommon.SpanID([8]byte{1}))
	sp2.SetName("select orders")
	sp2.SetStartTimestamp(pcommon.Timestamp(base + 2_000_000))
	sp2.SetEndTimestamp(pcommon.Timestamp(base + 30_000_000))
	sp2.Status().SetCode(ptrace.StatusCodeError)

	// Trace 2: root on api/prod (10ms), healthy.
	sp3 := rsAPI.ScopeSpans().At(0).Spans().AppendEmpty()
	sp3.SetTraceID(pcommon.TraceID([16]byte{2}))
	sp3.SetSpanID(pcommon.SpanID([8]byte{3}))
	sp3.SetName("GET /health")
	sp3.SetStartTimestamp(pcommon.Timestamp(base + 100_000))
	sp3.SetEndTimestamp(pcommon.Timestamp(base + 10_100_000))
	sp3.Status().SetCode(ptrace.StatusCodeOk)

	// Trace 3: orphan span on worker with no root (50ms).
	rsWorker := td.ResourceSpans().AppendEmpty()
	rsWorker.Resource().Attributes().PutStr("service.name", "worker")
	sp4 := rsWorker.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp4.SetTraceID(pcommon.TraceID([16]byte{3}))
	sp4.SetSpanID(pcommon.SpanID([8]byte{4}))
	sp4.SetParentSpanID(pcommon.SpanID([8]byte{99}))
	sp4.SetName("job")
	sp4.SetStartTimestamp(pcommon.Timestamp(base + 200_000))
	sp4.SetEndTimestamp(pcommon.Timestamp(base + 50_200_000))

	sealed := redactiontest.SealTraces(t, td)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(ctx, conn, sealed)
		return err
	}))

	overview := callTracesOverview(t, h, map[string]any{"options": map[string]any{"targetBuckets": 10}})
	require.NotNil(t, overview.BucketWidthNs)
	require.Equal(t, "0", *overview.YMinNs)
	require.Equal(t, "50000000", *overview.YMaxNs)
	require.Len(t, overview.Buckets, 2)

	worker := overview.Buckets[0]
	api := overview.Buckets[1]
	require.Equal(t, "worker", worker.ServiceName)
	require.Equal(t, int64(1), worker.TraceCount)
	require.Equal(t, int64(0), worker.ErrorCount)
	require.Equal(t, "50000000", *worker.MedianDurationNs)
	require.Equal(t, "50000000", *worker.MaxDurationNs)

	require.Equal(t, "api", api.ServiceName)
	require.Equal(t, "prod", api.ServiceNamespace)
	require.Equal(t, int64(2), api.TraceCount)
	require.Equal(t, int64(1), api.ErrorCount)
	require.Equal(t, "20000000", *api.MedianDurationNs)
	require.Equal(t, "30000000", *api.MaxDurationNs)

	// Filtering on a child span's status expands to the full owning trace.
	filtered := callTracesOverview(t, h, map[string]any{
		"options": map[string]any{
			"targetBuckets": 10,
			"query": map[string]any{
				"id":   "err-cond",
				"type": "condition",
				"query": map[string]any{
					"field":         map[string]any{"owner": "span", "path": []string{"statusCode"}, "type": "string"},
					"fieldOperator": "=",
					"value":         "Error",
				},
			},
		},
	})
	require.Len(t, filtered.Buckets, 1)
	require.Equal(t, "api", filtered.Buckets[0].ServiceName)
	require.Equal(t, int64(1), filtered.Buckets[0].TraceCount)
	require.Equal(t, int64(1), filtered.Buckets[0].ErrorCount)
	require.Equal(t, "30000000", *filtered.Buckets[0].MedianDurationNs)
	require.Equal(t, "30000000", *filtered.Buckets[0].MaxDurationNs)

	// Inverted window returns null bounds and empty buckets.
	inverted := callTracesOverview(t, h, map[string]any{
		"options": map[string]any{
			"startTime": "1700000010000000000",
			"endTime":   "1700000000000000000",
		},
	})
	require.Nil(t, inverted.StartTime)
	require.Nil(t, inverted.EndTime)
	require.Nil(t, inverted.BucketWidthNs)
	require.Nil(t, inverted.YMinNs)
	require.Nil(t, inverted.YMaxNs)
	require.Empty(t, inverted.Buckets)
}
