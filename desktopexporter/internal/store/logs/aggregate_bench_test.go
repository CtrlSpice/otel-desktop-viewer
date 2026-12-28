package logs

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.uber.org/zap"
)

func buildAggregateBenchLogs(logCount int) plog.Logs {
	ld := plog.NewLogs()
	const resources = 12
	base := uint64(1700000000_000_000_000)
	methods := []string{"GET", "POST", "PUT", "DELETE"}
	statuses := []int64{200, 201, 400, 404, 500, 504}
	envs := []string{"prod", "staging", "bench"}
	severities := []struct {
		num  plog.SeverityNumber
		text string
	}{
		{plog.SeverityNumberInfo, "INFO"},
		{plog.SeverityNumberWarn, "WARN"},
		{plog.SeverityNumberError, "ERROR"},
		{plog.SeverityNumberDebug, "DEBUG"},
	}

	for r := range resources {
		rl := ld.ResourceLogs().AppendEmpty()
		res := rl.Resource().Attributes()
		res.PutStr("service.name", fmt.Sprintf("svc-%d", r))
		res.PutStr("service.version", "1.2.3")
		res.PutStr("deployment.environment", envs[r%len(envs)])
		res.PutStr("host.name", fmt.Sprintf("host-%d", r))

		sl := rl.ScopeLogs().AppendEmpty()
		sl.Scope().SetName("bench.scope")
		sl.Scope().SetVersion("1.0.0")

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
			// 1 second spacing puts 20,000 logs across ~67 five-minute buckets.
			ts := base + uint64(i)*1_000_000_000
			rec.SetTimestamp(pcommon.Timestamp(ts))
			rec.SetObservedTimestamp(pcommon.Timestamp(ts))
			sev := severities[i%len(severities)]
			rec.SetSeverityText(sev.text)
			rec.SetSeverityNumber(sev.num)
			rec.SetEventName("http.request")
			rec.Body().SetStr(fmt.Sprintf("GET /api/v1/resource %05d completed", i))

			a := rec.Attributes()
			a.PutStr("http.request.method", methods[i%len(methods)])
			a.PutInt("http.response.status_code", statuses[i%len(statuses)])
			a.PutStr("url.path", "/api/v1/resource")
			a.PutStr("url.scheme", "https")
			a.PutStr("server.address", "example.internal")
			a.PutInt("server.port", 8443)
			a.PutStr("network.protocol.version", "1.1")
			a.PutStr("user_agent.original", "bench/1.0")
			a.PutBool("http.request.resend", i%5 == 0)
			a.PutDouble("http.request.body.size", 1024)
			a.PutStr("client.address", "10.0.0.1")
		}
	}
	return ld
}

func setupAggregateBenchStore(tb testing.TB) *store.Store {
	tb.Helper()
	ctx := context.Background()
	s, err := store.NewStore(ctx, "", zap.NewNop())
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { s.Close() })

	sealed := redactiontest.SealLogs(tb, buildAggregateBenchLogs(20_000))
	if err := s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := IngestReport(ctx, conn, sealed)
		return ingestErr
	}); err != nil {
		tb.Fatal(err)
	}
	return s
}

func aggregateBenchCases() []struct {
	name string
	opts AggregateOptions
} {
	step := int64(5 * time.Minute)
	return []struct {
		name string
		opts AggregateOptions
	}{
		{
			name: "AllFive_5m",
			opts: AggregateOptions{
				GroupBy: []string{"service", "severity", "http.request.method", "http.response.status_code", "deployment.environment"},
				StepNs:  &step,
			},
		},
		{
			name: "BuiltInOnly_5m",
			opts: AggregateOptions{
				GroupBy: []string{"service", "severity"},
				StepNs:  &step,
			},
		},
	}
}

func TestExplainAggregateLogs(t *testing.T) {
	if os.Getenv("OTEL_EXPLAIN_BENCH") != "1" {
		t.Skip("set OTEL_EXPLAIN_BENCH=1 to dump AggregateLogs EXPLAIN ANALYZE profile")
	}
	s := setupAggregateBenchStore(t)
	ctx := context.Background()
	window := store.BoundedTimeRange(0, 1<<63-1)

	for _, tc := range aggregateBenchCases() {
		t.Run(tc.name, func(t *testing.T) {
			var raw json.RawMessage
			start := time.Now()
			err := s.WithDBRead(func(db *sql.DB) error {
				var qErr error
				raw, qErr = Aggregate(ctx, db, window, nil, tc.opts)
				return qErr
			})
			elapsed := time.Since(start)
			if err != nil {
				t.Fatal(err)
			}
			var decoded struct {
				Total     int64             `json:"total"`
				Truncated bool              `json:"truncated"`
				Groups    []json.RawMessage `json:"groups"`
			}
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatal(err)
			}
			t.Logf("[AggregateLogs/%s] wall=%v bytes=%d total=%d groups=%d truncated=%v",
				tc.name, elapsed.Round(time.Microsecond), len(raw), decoded.Total, len(decoded.Groups), decoded.Truncated)

			stmt, args, _, _, err := buildAggregateQuery(window, nil, tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			var explainPlan string
			err = s.WithDBRead(func(db *sql.DB) error {
				var key string
				return db.QueryRowContext(ctx, "explain analyze "+stmt, args...).Scan(&key, &explainPlan)
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("\n--- EXPLAIN ANALYZE (AggregateLogs/%s) ---\n%s", tc.name, explainPlan)
		})
	}
}

func BenchmarkAggregateLogs(b *testing.B) {
	s := setupAggregateBenchStore(b)
	ctx := context.Background()
	window := store.BoundedTimeRange(0, 1<<63-1)

	for _, tc := range aggregateBenchCases() {
		b.Run(tc.name, func(b *testing.B) {
			if err := s.WithDBRead(func(db *sql.DB) error {
				raw, qErr := Aggregate(ctx, db, window, nil, tc.opts)
				if qErr != nil {
					return qErr
				}
				if len(raw) == 0 {
					b.Fatal("empty aggregate response")
				}
				return nil
			}); err != nil {
				b.Fatal(err)
			}

			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if err := s.WithDBRead(func(db *sql.DB) error {
					raw, qErr := Aggregate(ctx, db, window, nil, tc.opts)
					if qErr != nil {
						return qErr
					}
					if len(raw) == 0 {
						b.Fatal("empty aggregate response")
					}
					return nil
				}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
