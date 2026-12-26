package logs_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.uber.org/zap"
)

func createMixedBodyLogsPdata(baseTime int64, n int) plog.Logs {
	ld := plog.NewLogs()
	rl := ld.ResourceLogs().AppendEmpty()
	rl.Resource().Attributes().PutStr("service.name", "bench-service")
	sl := rl.ScopeLogs().AppendEmpty()
	sl.Scope().SetName("bench-scope")

	longText := strings.Repeat("payload-chunk-", 30)
	longBytes := []byte(strings.Repeat("0123456789abcdef", 4))

	for i := range n {
		rec := sl.LogRecords().AppendEmpty()
		rec.SetTimestamp(pcommon.Timestamp(baseTime + int64(i)))
		rec.SetObservedTimestamp(pcommon.Timestamp(baseTime + int64(i)))
		rec.SetSeverityText("INFO")
		rec.SetSeverityNumber(plog.SeverityNumberInfo)

		switch i % 10 {
		case 0:
			rec.Body().SetStr(fmt.Sprintf("plain request %05d completed", i))
		case 1:
			rec.Body().SetStr(fmt.Sprintf("line1\n  line2\t%05d %s", i, longText))
		case 2:
			rec.Body().SetStr(fmt.Sprintf(`{"event":"retry","attempt":%d}`, i%5))
		case 3:
			rec.Body().SetInt(int64(i) * 1000003)
		case 4:
			switch (i / 10) % 4 {
			case 0:
				rec.Body().SetDouble(float64(i) * 0.25)
			case 1:
				rec.Body().SetDouble(math.Copysign(0, -1))
			case 2:
				rec.Body().SetDouble(math.NaN())
			default:
				rec.Body().SetDouble(math.Inf(1))
			}
		case 5:
			rec.Body().SetBool(i%2 == 0)
		case 6:
			if i%20 == 6 {
				rec.Body().SetEmptyBytes().FromRaw([]byte{byte(i), byte(i >> 8), 0x42})
			} else {
				rec.Body().SetEmptyBytes().FromRaw(longBytes)
			}
		case 7:
			// Leave empty (ValueTypeEmpty).
		case 8:
			m := rec.Body().SetEmptyMap()
			m.PutStr("action", fmt.Sprintf("op-%04d", i%997))
			m.PutInt("status", int64(200+(i%5)*100))
			m.PutBool("ok", i%3 != 0)
			nested := m.PutEmptyMap("context")
			for j := range 8 {
				nested.PutStr(fmt.Sprintf("field_%02d", j), fmt.Sprintf("nested-value-%d-%d", i, j))
			}
			tags := m.PutEmptySlice("tags")
			for j := range 6 {
				tags.AppendEmpty().SetStr(fmt.Sprintf("tag-%d", j))
			}
			for j := range 8 {
				m.PutStr(fmt.Sprintf("extra_%02d", j), fmt.Sprintf("extra-payload-%05d-%02d", i, j))
			}
		case 9:
			arr := rec.Body().SetEmptySlice()
			arr.AppendEmpty().SetStr(fmt.Sprintf("item-%05d", i))
			arr.AppendEmpty().SetInt(int64(i))
			childMap := arr.AppendEmpty().SetEmptyMap()
			for j := range 6 {
				childMap.PutStr(fmt.Sprintf("k%d", j), fmt.Sprintf("v%d-%d", i, j))
			}
			for j := range 7 {
				sub := arr.AppendEmpty().SetEmptySlice()
				sub.AppendEmpty().SetStr(fmt.Sprintf("deep-%d-%d", i, j))
				sub.AppendEmpty().SetInt(int64(j))
			}
		}
	}
	return ld
}

func benchLogs(logCount int) plog.Logs {
	ld := plog.NewLogs()
	const resources = 12

	for r := range resources {
		rl := ld.ResourceLogs().AppendEmpty()
		res := rl.Resource().Attributes()
		res.PutStr("service.name", fmt.Sprintf("svc-%d", r))
		res.PutStr("service.version", "1.2.3")
		res.PutStr("deployment.environment", "bench")
		res.PutStr("host.name", fmt.Sprintf("host-%d", r))

		sl := rl.ScopeLogs().AppendEmpty()
		sl.Scope().SetName("bench.scope")
		sl.Scope().SetVersion("1.0.0")

		now := pcommon.NewTimestampFromTime(time.Now())
		for i := r; i < logCount; i += resources {
			rec := sl.LogRecords().AppendEmpty()
			var tid [16]byte
			var sid [8]byte
			for b := range 8 {
				sid[b] = byte(i >> (b * 8))
				tid[b] = byte(i >> (b * 8))
			}
			rec.SetTraceID(tid)
			rec.SetSpanID(sid)
			rec.SetTimestamp(now + pcommon.Timestamp(i))
			rec.SetObservedTimestamp(now + pcommon.Timestamp(i))
			rec.SetSeverityText("INFO")
			rec.SetSeverityNumber(plog.SeverityNumberInfo)
			rec.SetEventName("http.request")
			rec.Body().SetStr(fmt.Sprintf("GET /api/v1/resource %05d completed", i))

			a := rec.Attributes()
			a.PutStr("http.request.method", "GET")
			a.PutInt("http.response.status_code", 200)
			a.PutStr("url.path", "/api/v1/resource")
			a.PutStr("url.scheme", "https")
			a.PutStr("server.address", "example.internal")
			a.PutInt("server.port", 8443)
			a.PutStr("network.protocol.version", "1.1")
			a.PutStr("user_agent.original", "bench/1.0")
			a.PutBool("http.request.resend", false)
			a.PutDouble("http.request.body.size", 1024)
			a.PutStr("client.address", "10.0.0.1")
		}
	}
	return ld
}

// BenchmarkIngestBatch measures wall time to pre-stage and write one OTLP log
// batch, reporting total time and the store-connection lock duration. Sizes
// bracket the sending queue's 8192-item batch threshold.
func BenchmarkIngestBatch(b *testing.B) {
	for _, logCount := range []int{100, 1_000, 8_192, 20_000} {
		b.Run(fmt.Sprintf("logs=%d", logCount), func(b *testing.B) {
			ctx := context.Background()
			sealed := redactiontest.SealLogs(b, benchLogs(logCount))

			var totalElapsed, totalLock time.Duration
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				s, err := store.NewStore(ctx, "", zap.NewNop())
				if err != nil {
					b.Fatal(err)
				}
				b.StartTimer()

				start := time.Now()
				prepared, prepErr := logs.Prepare(ctx, sealed)
				if prepErr != nil {
					b.Fatal(prepErr)
				}
				lockStart := time.Now()
				err = s.WithConn(func(conn driver.Conn) error {
					_, ingestErr := logs.IngestPrepared(ctx, conn, prepared)
					return ingestErr
				})
				lockElapsed := time.Since(lockStart)
				elapsed := time.Since(start)

				b.StopTimer()
				if err != nil {
					b.Fatal(err)
				}
				totalElapsed += elapsed
				totalLock += lockElapsed
				s.Close()
				b.StartTimer()
			}
			b.StopTimer()
			b.ReportMetric(float64(totalElapsed.Nanoseconds())/float64(time.Millisecond)/float64(b.N), "ms/batch")
			b.ReportMetric(float64(totalLock.Nanoseconds())/float64(time.Millisecond)/float64(b.N), "lock-ms/batch")
		})
	}
}

func BenchmarkSearchLogSummariesLimit(b *testing.B) {
	ctx := context.Background()
	s, err := store.NewStore(ctx, "", zap.NewNop())
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	sealed := redactiontest.SealLogs(b, createTestLogsPdataN(time.Now().UnixNano(), 20_000))
	if err := s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := logs.IngestReport(ctx, conn, sealed)
		return ingestErr
	}); err != nil {
		b.Fatal(err)
	}

	limit := int64(100)
	for _, bc := range []struct {
		name string
		sort *search.Sort
	}{
		{name: "Default"},
		{name: "BodyAsc", sort: &search.Sort{Field: "body", Direction: "asc"}},
		{name: "SeverityDesc", sort: &search.Sort{Field: "severity", Direction: "desc"}},
	} {
		b.Run(bc.name, func(b *testing.B) {
			b.ReportAllocs()
			var raw json.RawMessage
			for b.Loop() {
				if err := s.WithDBRead(func(db *sql.DB) error {
					var queryErr error
					raw, queryErr = logs.SearchSummariesWithOptions(ctx, db, store.BoundedTimeRange(0, 1<<63-1), nil, search.ResultOptions{Limit: &limit, Sort: bc.sort})
					return queryErr
				}); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(len(raw)), "result-B")
		})
	}
}

func BenchmarkSearchLogBodySort(b *testing.B) {
	ctx := context.Background()
	s, err := store.NewStore(ctx, "", zap.NewNop())
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	sealed := redactiontest.SealLogs(b, createMixedBodyLogsPdata(time.Now().UnixNano(), 8_000))
	if err := s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := logs.IngestReport(ctx, conn, sealed)
		return ingestErr
	}); err != nil {
		b.Fatal(err)
	}

	window := store.BoundedTimeRange(0, 1<<63-1)
	limit := int64(100)
	for _, bc := range []struct {
		name      string
		direction string
		paged     bool
	}{
		{name: "SummariesAsc", direction: "asc", paged: false},
		{name: "SummariesDesc", direction: "desc", paged: false},
		{name: "PageAsc", direction: "asc", paged: true},
		{name: "PageDesc", direction: "desc", paged: true},
	} {
		b.Run(bc.name, func(b *testing.B) {
			b.ReportAllocs()
			var raw json.RawMessage
			sortOpt := &search.Sort{Field: "body", Direction: bc.direction}
			for b.Loop() {
				if err := s.WithDBRead(func(db *sql.DB) error {
					var queryErr error
					if bc.paged {
						raw, queryErr = logs.SearchPage(ctx, db, window, nil, search.ResultOptions{Sort: sortOpt}, logs.PageOptions{Size: 100, Offset: 0})
					} else {
						raw, queryErr = logs.SearchSummariesWithOptions(ctx, db, window, nil, search.ResultOptions{Limit: &limit, Sort: sortOpt})
					}
					return queryErr
				}); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(len(raw)), "result-B")
		})
	}
}
