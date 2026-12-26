package logs

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/storetest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
)

func TestAggregateLogsGroupingAndBucketing(t *testing.T) {
	s, ctx := storetest.New(t)

	batch := plog.NewLogs()
	addLog := func(service string, ts pcommon.Timestamp, sevText string, sevNum plog.SeverityNumber, route string) {
		rl := batch.ResourceLogs().AppendEmpty()
		rl.Resource().Attributes().PutStr("service.name", service)
		rec := rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
		rec.SetTimestamp(ts)
		rec.SetSeverityText(sevText)
		rec.SetSeverityNumber(sevNum)
		rec.Body().SetStr("request failed")
		if route != "" {
			rec.Attributes().PutStr("http.route", route)
		}
	}

	const bucket1 = pcommon.Timestamp(1_000_000_000_000)
	const bucket2 = pcommon.Timestamp(1_300_000_000_000)
	addLog("order-service", bucket1+10, "ERROR", plog.SeverityNumberError, "/api/orders")
	addLog("order-service", bucket1+20, "ERROR", plog.SeverityNumberError, "/api/orders")
	addLog("order-service", bucket1+30, "WARN", plog.SeverityNumberWarn, "/api/orders")
	addLog("payment-service", bucket2+10, "", plog.SeverityNumberError, "/api/pay")
	addLog("payment-service", bucket2+20, "INFO", plog.SeverityNumberInfo, "")

	sealed := redactiontest.SealLogs(t, batch)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, err := IngestReport(ctx, conn, sealed)
		return err
	}))

	// 1. Total count with no groupBy
	raw, err := storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
		return Aggregate(ctx, db, timerange.TimeRange{}, nil, AggregateOptions{})
	})
	require.NoError(t, err)
	var totalResp struct {
		Total     int64    `json:"total"`
		GroupBy   []string `json:"groupBy"`
		Truncated bool     `json:"truncated"`
		Groups    []struct {
			BucketStart *string           `json:"bucketStart"`
			Values      map[string]string `json:"values"`
			Count       int64             `json:"count"`
		} `json:"groups"`
	}
	require.NoError(t, json.Unmarshal(raw, &totalResp))
	require.Equal(t, int64(5), totalResp.Total)
	require.False(t, totalResp.Truncated)
	require.Len(t, totalResp.Groups, 1)
	require.Equal(t, int64(5), totalResp.Groups[0].Count)

	// 2. Group by service, severity, and attribute http.route
	raw, err = storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
		return Aggregate(ctx, db, timerange.TimeRange{}, nil, AggregateOptions{
			GroupBy: []string{"service", "severity", "http.route"},
		})
	})
	require.NoError(t, err)
	var groupedResp struct {
		Total  int64 `json:"total"`
		Groups []struct {
			Values map[string]string `json:"values"`
			Count  int64             `json:"count"`
		} `json:"groups"`
	}
	require.NoError(t, json.Unmarshal(raw, &groupedResp))
	require.Equal(t, int64(5), groupedResp.Total)
	require.Len(t, groupedResp.Groups, 4)
	require.Equal(t, int64(2), groupedResp.Groups[0].Count)
	require.Equal(t, "order-service", groupedResp.Groups[0].Values["service"])
	require.Equal(t, "ERROR", groupedResp.Groups[0].Values["severity"])
	require.Equal(t, "/api/orders", groupedResp.Groups[0].Values["http.route"])

	// Verify severity fallback from severityNumber when severityText is empty and '(absent)' attribute
	foundFallback := false
	foundAbsent := false
	for _, g := range groupedResp.Groups {
		if g.Values["service"] == "payment-service" && g.Values["severity"] == "ERROR" && g.Values["http.route"] == "/api/pay" {
			foundFallback = true
		}
		if g.Values["service"] == "payment-service" && g.Values["http.route"] == "(absent)" {
			foundAbsent = true
		}
	}
	require.True(t, foundFallback, "raw=%s", string(raw))
	require.True(t, foundAbsent, "raw=%s", string(raw))

	// 3. Time-stepped bucketing + limit truncation
	step := int64(300_000_000_000)
	raw, err = storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
		return Aggregate(ctx, db, timerange.TimeRange{}, nil, AggregateOptions{
			GroupBy: []string{"service"},
			StepNs:  &step,
			Limit:   1,
		})
	})
	require.NoError(t, err)
	var steppedResp struct {
		Total     int64   `json:"total"`
		StepNs    *string `json:"stepNs"`
		Truncated bool    `json:"truncated"`
		Groups    []struct {
			BucketStart *string           `json:"bucketStart"`
			Values      map[string]string `json:"values"`
			Count       int64             `json:"count"`
		} `json:"groups"`
	}
	require.NoError(t, json.Unmarshal(raw, &steppedResp))
	require.Equal(t, int64(5), steppedResp.Total)
	require.NotNil(t, steppedResp.StepNs)
	require.Equal(t, "300000000000", *steppedResp.StepNs)
	require.True(t, steppedResp.Truncated)
	require.Len(t, steppedResp.Groups, 1)
	require.NotNil(t, steppedResp.Groups[0].BucketStart)
	require.Equal(t, "order-service", steppedResp.Groups[0].Values["service"])
	require.Equal(t, int64(3), steppedResp.Groups[0].Count)
}
