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
