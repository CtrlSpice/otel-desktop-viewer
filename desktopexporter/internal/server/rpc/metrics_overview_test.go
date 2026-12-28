package rpc

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"golang.org/x/exp/jsonrpc2"
)

type metricsOverviewWire struct {
	StartTime     *string                     `json:"startTime"`
	EndTime       *string                     `json:"endTime"`
	BucketWidthNs *string                     `json:"bucketWidthNs"`
	Buckets       []metricsOverviewBucketWire `json:"buckets"`
}

type metricsOverviewBucketWire struct {
	BucketStart      string `json:"bucketStart"`
	ServiceIdentity  string `json:"serviceIdentity"`
	ServiceName      string `json:"serviceName"`
	ServiceNamespace string `json:"serviceNamespace"`
	MetricCount      int64  `json:"metricCount"`
	DatapointCount   int64  `json:"datapointCount"`
}

func callMetricsOverview(t *testing.T, h *Handler, params any) metricsOverviewWire {
	t.Helper()
	res, err := h.Handle(context.Background(), createRequest("getMetricsOverview", params))
	require.NoError(t, err)
	var out metricsOverviewWire
	require.NoError(t, json.Unmarshal(res.(json.RawMessage), &out))
	return out
}

func TestMetricsOverviewEmptyAndInvalid(t *testing.T) {
	h := setupHandler(t)

	empty := callMetricsOverview(t, h, nil)
	require.Nil(t, empty.StartTime)
	require.Nil(t, empty.EndTime)
	require.Nil(t, empty.BucketWidthNs)
	require.Empty(t, empty.Buckets)

	_, err := h.Handle(context.Background(), createRequest("getMetricsOverview", []any{map[string]any{"unknown": 1}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

	_, err = h.Handle(context.Background(), createRequest("getMetricsOverview", []any{map[string]any{"targetBuckets": -1}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

	_, err = h.Handle(context.Background(), createRequest("getMetricsOverview", []any{map[string]any{"startTime": "not-a-number"}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

	_, err = h.Handle(context.Background(), createRequest("getMetricsOverview", []any{map[string]any{"query": map[string]any{"type": "unknown"}}}))
	require.ErrorIs(t, err, ErrInvalidQuery)

	_, err = h.Handle(context.Background(), createRequest("getMetricsOverview", []any{map[string]any{"query": "not-an-object"}}))
	require.ErrorIs(t, err, ErrInvalidQuery)
}

func TestMetricsOverviewBucketsServicesAndSearchQuery(t *testing.T) {
	h := setupHandler(t)
	ctx := context.Background()
	const base = uint64(1700000000_000_000_000)

	md := pmetric.NewMetrics()
	rmProd := md.ResourceMetrics().AppendEmpty()
	rmProd.Resource().Attributes().PutStr("service.name", "api")
	rmProd.Resource().Attributes().PutStr("service.namespace", "prod")
	smProd := rmProd.ScopeMetrics().AppendEmpty()

	reqMetric := smProd.Metrics().AppendEmpty()
	reqMetric.SetName("http.server.requests")
	reqDps := reqMetric.SetEmptySum().DataPoints()
	dp1 := reqDps.AppendEmpty()
	dp1.SetTimestamp(pcommon.Timestamp(base))
	dp1.SetIntValue(10)
	dp2 := reqDps.AppendEmpty()
	dp2.SetTimestamp(pcommon.Timestamp(base + 100_000))
	dp2.SetIntValue(12)

	cpuMetric := smProd.Metrics().AppendEmpty()
	cpuMetric.SetName("process.cpu.usage")
	cpuDp := cpuMetric.SetEmptyGauge().DataPoints().AppendEmpty()
	cpuDp.SetTimestamp(pcommon.Timestamp(base + 200_000))
	cpuDp.SetDoubleValue(0.42)

	rmStaging := md.ResourceMetrics().AppendEmpty()
	rmStaging.Resource().Attributes().PutStr("service.name", "api")
	rmStaging.Resource().Attributes().PutStr("service.namespace", "staging")
	stagingMetric := rmStaging.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
	stagingMetric.SetName("http.server.requests")
	dp3 := stagingMetric.SetEmptyGauge().DataPoints().AppendEmpty()
	dp3.SetTimestamp(pcommon.Timestamp(base + 300_000))
	dp3.SetDoubleValue(5)

	sealed := redactiontest.SealMetrics(t, md)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := metrics.IngestReport(ctx, conn, sealed)
		return err
	}))

	overview := callMetricsOverview(t, h, map[string]any{"options": map[string]any{"targetBuckets": 10}})
	require.NotNil(t, overview.BucketWidthNs)
	require.Len(t, overview.Buckets, 2)

	prod := overview.Buckets[0]
	staging := overview.Buckets[1]
	require.Equal(t, "prod", prod.ServiceNamespace)
	require.Equal(t, "api", prod.ServiceName)
	require.Equal(t, int64(2), prod.MetricCount)
	require.Equal(t, int64(3), prod.DatapointCount)

	require.Equal(t, "staging", staging.ServiceNamespace)
	require.Equal(t, int64(1), staging.MetricCount)
	require.Equal(t, int64(1), staging.DatapointCount)
	require.NotEqual(t, prod.ServiceIdentity, staging.ServiceIdentity)

	filtered := callMetricsOverview(t, h, []any{map[string]any{
		"targetBuckets": 10,
		"query": map[string]any{
			"id":   "q1",
			"type": "condition",
			"query": map[string]any{
				"field": map[string]any{
					"owner": "metric",
					"path":  []string{"name"},
					"type":  "string",
				},
				"fieldOperator": "=",
				"value":         "process.cpu.usage",
			},
		},
	}})
	require.Len(t, filtered.Buckets, 1)
	require.Equal(t, "prod", filtered.Buckets[0].ServiceNamespace)
	require.Equal(t, int64(1), filtered.Buckets[0].MetricCount)
	require.Equal(t, int64(1), filtered.Buckets[0].DatapointCount)

	inverted := callMetricsOverview(t, h, []any{map[string]any{
		"startTime": "1700000010000000000",
		"endTime":   "1700000000000000000",
	}})
	require.Nil(t, inverted.StartTime)
	require.Nil(t, inverted.EndTime)
	require.Nil(t, inverted.BucketWidthNs)
	require.Empty(t, inverted.Buckets)
}
