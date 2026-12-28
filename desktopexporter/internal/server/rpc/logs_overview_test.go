package rpc

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"golang.org/x/exp/jsonrpc2"
)

type logsOverviewWire struct {
	StartTime     *string                  `json:"startTime"`
	EndTime       *string                  `json:"endTime"`
	BucketWidthNs *string                  `json:"bucketWidthNs"`
	Buckets       []logsOverviewBucketWire `json:"buckets"`
}

type logsOverviewBucketWire struct {
	BucketStart      string `json:"bucketStart"`
	ServiceIdentity  string `json:"serviceIdentity"`
	ServiceName      string `json:"serviceName"`
	ServiceNamespace string `json:"serviceNamespace"`
	SeverityCategory string `json:"severityCategory"`
	LogCount         int64  `json:"logCount"`
	ErrorCount       int64  `json:"errorCount"`
}

func callLogsOverview(t *testing.T, h *Handler, params any) logsOverviewWire {
	t.Helper()
	res, err := h.Handle(context.Background(), createRequest("getLogsOverview", params))
	require.NoError(t, err)
	var out logsOverviewWire
	require.NoError(t, json.Unmarshal(res.(json.RawMessage), &out))
	return out
}

func TestLogsOverviewEmptyAndInvalid(t *testing.T) {
	h := setupHandler(t)

	empty := callLogsOverview(t, h, nil)
	require.Nil(t, empty.StartTime)
	require.Nil(t, empty.EndTime)
	require.Nil(t, empty.BucketWidthNs)
	require.Empty(t, empty.Buckets)

	_, err := h.Handle(context.Background(), createRequest("getLogsOverview", []any{map[string]any{"unknown": 1}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

	_, err = h.Handle(context.Background(), createRequest("getLogsOverview", []any{map[string]any{"targetBuckets": -1}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

	_, err = h.Handle(context.Background(), createRequest("getLogsOverview", []any{map[string]any{"startTime": "not-a-number"}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

	_, err = h.Handle(context.Background(), createRequest("getLogsOverview", []any{map[string]any{"query": false}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

	_, err = h.Handle(context.Background(), createRequest("getLogsOverview", []any{map[string]any{"query": map[string]any{"type": "unknown"}}}))
	require.ErrorIs(t, err, ErrInvalidQuery)
}

func TestLogsOverviewBucketsSeverityCategoriesAndQueries(t *testing.T) {
	h := setupHandler(t)
	ctx := context.Background()
	const base = uint64(1700000000_000_000_000)

	ld := plog.NewLogs()
	appendLog := func(service, namespace string, ts, obs uint64, severity plog.SeverityNumber, body string) {
		rl := ld.ResourceLogs().AppendEmpty()
		rl.Resource().Attributes().PutStr("service.name", service)
		if namespace != "" {
			rl.Resource().Attributes().PutStr("service.namespace", namespace)
		}
		lr := rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
		lr.SetTimestamp(pcommon.Timestamp(ts))
		lr.SetObservedTimestamp(pcommon.Timestamp(obs))
		lr.SetSeverityNumber(severity)
		lr.Body().SetStr(body)
	}

	// Cover every severity category, timestamp=0 fallback, and two namespaces for one service.
	appendLog("api", "prod", base, base, plog.SeverityNumberFatal, "fatal boom")
	appendLog("api", "prod", 0, base+100_000, plog.SeverityNumberError, "error boom")
	appendLog("api", "prod", base+200_000, base+200_000, plog.SeverityNumberWarn, "warn notice")
	appendLog("api", "staging", base+300_000, base+300_000, plog.SeverityNumberInfo, "info ok")
	appendLog("worker", "", base+400_000, base+400_000, plog.SeverityNumberDebug, "debug trace")
	appendLog("worker", "", base+500_000, base+500_000, plog.SeverityNumberTrace, "trace low")
	appendLog("worker", "", base+600_000, base+600_000, plog.SeverityNumberUnspecified, "unspecified maps to trace")

	sealed := redactiontest.SealLogs(t, ld)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := logs.IngestReport(ctx, conn, sealed)
		return err
	}))

	overview := callLogsOverview(t, h, map[string]any{
		"options": map[string]any{"targetBuckets": 10},
	})
	require.NotNil(t, overview.StartTime)
	require.NotNil(t, overview.EndTime)
	require.NotNil(t, overview.BucketWidthNs)

	counts := map[string]struct{ logCount, errorCount int64 }{}
	identities := map[string]string{}
	for _, b := range overview.Buckets {
		key := b.ServiceNamespace + "/" + b.ServiceName + ":" + b.SeverityCategory
		entry := counts[key]
		entry.logCount += b.LogCount
		entry.errorCount += b.ErrorCount
		counts[key] = entry
		identities[b.ServiceNamespace+"/"+b.ServiceName] = b.ServiceIdentity
	}

	require.Equal(t, int64(1), counts["prod/api:FATAL"].logCount)
	require.Equal(t, int64(1), counts["prod/api:FATAL"].errorCount)
	require.Equal(t, int64(1), counts["prod/api:ERROR"].logCount)
	require.Equal(t, int64(1), counts["prod/api:ERROR"].errorCount)
	require.Equal(t, int64(1), counts["prod/api:WARN"].logCount)
	require.Equal(t, int64(0), counts["prod/api:WARN"].errorCount)
	require.Equal(t, int64(1), counts["staging/api:INFO"].logCount)
	require.Equal(t, int64(0), counts["staging/api:INFO"].errorCount)
	require.Equal(t, int64(1), counts["/worker:DEBUG"].logCount)
	require.Equal(t, int64(0), counts["/worker:DEBUG"].errorCount)
	require.Equal(t, int64(2), counts["/worker:TRACE"].logCount)
	require.Equal(t, int64(0), counts["/worker:TRACE"].errorCount)
	require.NotEqual(t, identities["prod/api"], identities["staging/api"])

	// Text search filters the overview using logs.MatchingColumnsSQLWithScope.
	filtered := callLogsOverview(t, h, []any{map[string]any{
		"targetBuckets": 10,
		"query": map[string]any{
			"id":   "root",
			"type": "text",
			"query": map[string]any{
				"fieldOperator": "CONTAINS",
				"value":         "boom",
			},
		},
	}})
	var totalLogs, totalErrors int64
	for _, b := range filtered.Buckets {
		totalLogs += b.LogCount
		totalErrors += b.ErrorCount
	}
	require.Equal(t, int64(2), totalLogs)
	require.Equal(t, int64(2), totalErrors)

	// Inverted window returns null bounds and empty buckets.
	inverted := callLogsOverview(t, h, []any{map[string]any{
		"startTime": "1700000010000000000",
		"endTime":   "1700000000000000000",
	}})
	require.Nil(t, inverted.StartTime)
	require.Nil(t, inverted.EndTime)
	require.Nil(t, inverted.BucketWidthNs)
	require.Empty(t, inverted.Buckets)
}
