package spans

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.uber.org/zap"
)

const (
	benchTargetTraceSpans     = 500
	benchBackgroundTraceSpans = 4_500
)

func buildWaterfallBenchTraces() (ptrace.Traces, string) {
	td := ptrace.NewTraces()
	base := uint64(1700000000_000_000_000)

	var targetTID [16]byte
	targetTID[15] = 1
	targetTraceID := hex.EncodeToString(targetTID[:])

	populateAttrs := func(s ptrace.Span, idx int) {
		a := s.Attributes()
		a.PutStr("http.request.method", "POST")
		a.PutInt("http.response.status_code", 200+int64(idx%5))
		a.PutStr("url.path", fmt.Sprintf("/api/v1/item/%d", idx%25))
		a.PutStr("url.scheme", "https")
		a.PutStr("server.address", "api.internal")
		a.PutInt("server.port", 8443)
		a.PutStr("network.protocol.version", "1.1")
		a.PutStr("user_agent.original", "bench/1.0")
		a.PutBool("http.request.resend", idx%7 == 0)
		a.PutDouble("http.request.body.size", float64(512+idx%1024))
		a.PutStr("client.address", "10.0.0.1")
		a.PutStr("db.system", "postgresql")
	}

	// Target trace: 500 spans across 4 resources/scopes with 12 span, 4 resource, and 3 scope attrs.
	const targetResources = 4
	for r := range targetResources {
		rs := td.ResourceSpans().AppendEmpty()
		res := rs.Resource().Attributes()
		res.PutStr("service.name", fmt.Sprintf("target-svc-%d", r))
		res.PutStr("service.namespace", "checkout")
		res.PutStr("service.version", "2.1.0")
		res.PutStr("deployment.environment", "bench")

		ss := rs.ScopeSpans().AppendEmpty()
		ss.Scope().SetName(fmt.Sprintf("target.scope.%d", r))
		ss.Scope().SetVersion("1.0.0")
		sa := ss.Scope().Attributes()
		sa.PutStr("scope.component", "rpc")
		sa.PutStr("scope.owner", "platform")
		sa.PutInt("scope.shard", int64(r))

		for i := r; i < benchTargetTraceSpans; i += targetResources {
			s := ss.Spans().AppendEmpty()
			var sid [8]byte
			for b := range 8 {
				sid[b] = byte((i + 1) >> (b * 8))
			}
			s.SetTraceID(targetTID)
			s.SetSpanID(sid)
			if i > 0 {
				var pid [8]byte
				pid[0] = 1
				s.SetParentSpanID(pid)
			}
			s.SetName(fmt.Sprintf("op-%d", i%16))
			s.SetKind(ptrace.SpanKindServer)
			ts := base + uint64(i)*1_000_000
			s.SetStartTimestamp(pcommon.Timestamp(ts))
			s.SetEndTimestamp(pcommon.Timestamp(ts + 5_000_000))
			populateAttrs(s, i)
		}
	}

	// Background spans: 4,500 spans spread across other traces (5,000 total).
	const bgResources = 8
	for r := range bgResources {
		rs := td.ResourceSpans().AppendEmpty()
		res := rs.Resource().Attributes()
		res.PutStr("service.name", fmt.Sprintf("bg-svc-%d", r))
		res.PutStr("service.namespace", "background")
		res.PutStr("service.version", "1.0.0")
		res.PutStr("deployment.environment", "bench")

		ss := rs.ScopeSpans().AppendEmpty()
		ss.Scope().SetName("bg.scope")
		ss.Scope().SetVersion("1.0.0")
		sa := ss.Scope().Attributes()
		sa.PutStr("scope.component", "worker")
		sa.PutStr("scope.owner", "core")
		sa.PutInt("scope.shard", int64(r))

		for i := r; i < benchBackgroundTraceSpans; i += bgResources {
			s := ss.Spans().AppendEmpty()
			traceSeq := i/5 + 2
			var tid [16]byte
			var sid [8]byte
			for b := range 8 {
				tid[b] = byte(traceSeq >> (b * 8))
				sid[b] = byte((benchTargetTraceSpans + i + 1) >> (b * 8))
			}
			s.SetTraceID(tid)
			s.SetSpanID(sid)
			s.SetName("bg-op")
			s.SetKind(ptrace.SpanKindInternal)
			ts := base + uint64(benchTargetTraceSpans+i)*1_000_000
			s.SetStartTimestamp(pcommon.Timestamp(ts))
			s.SetEndTimestamp(pcommon.Timestamp(ts + 2_000_000))
			populateAttrs(s, i)
		}
	}

	return td, targetTraceID
}

func waterfallBenchColumns() []WaterfallColumn {
	return []WaterfallColumn{
		// 8 span keys
		{Source: "span", Key: "http.request.method"},
		{Source: "span", Key: "http.response.status_code"},
		{Source: "span", Key: "url.path"},
		{Source: "span", Key: "url.scheme"},
		{Source: "span", Key: "server.address"},
		{Source: "span", Key: "server.port"},
		{Source: "span", Key: "client.address"},
		{Source: "span", Key: "db.system"},
		// 2 resource keys
		{Source: "resource", Key: "service.name"},
		{Source: "resource", Key: "deployment.environment"},
		// 2 scope keys (including 1 missing key)
		{Source: "scope", Key: "scope.component"},
		{Source: "scope", Key: "scope.missing_key"},
	}
}

func setupWaterfallBenchStore(tb testing.TB) (*store.Store, string) {
	tb.Helper()
	ctx := context.Background()
	s, err := store.NewStore(ctx, "", zap.NewNop())
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { s.Close() })

	td, targetTraceID := buildWaterfallBenchTraces()
	sealed := redactiontest.SealTraces(tb, td)
	if err := s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := IngestReport(ctx, conn, sealed)
		return ingestErr
	}); err != nil {
		tb.Fatal(err)
	}
	return s, targetTraceID
}

func TestExplainColumnPreviewsArrow(t *testing.T) {
	if os.Getenv("OTEL_EXPLAIN_BENCH") != "1" {
		t.Skip("set OTEL_EXPLAIN_BENCH=1 to dump ColumnPreviewsArrow EXPLAIN ANALYZE profile")
	}
	s, targetTraceID := setupWaterfallBenchStore(t)
	cols := waterfallBenchColumns()
	ctx := context.Background()

	var rows int64
	start := time.Now()
	err := s.WithDBRead(func(db *sql.DB) error {
		res, qErr := ColumnPreviewsArrow(ctx, db, targetTraceID, cols)
		if qErr != nil {
			return qErr
		}
		defer res.Close()
		rows = res.NumRows()
		return nil
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("[ColumnPreviewsArrow] wall=%v rows=%d traceSpans=%d cols=%d",
		elapsed.Round(time.Microsecond), rows, benchTargetTraceSpans, len(cols))

	stmt, args, err := columnPreviewsSQL(targetTraceID, cols)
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
	t.Logf("\n--- EXPLAIN ANALYZE (ColumnPreviewsArrow) ---\n%s", explainPlan)
}

func BenchmarkColumnPreviewsArrow(b *testing.B) {
	s, targetTraceID := setupWaterfallBenchStore(b)
	cols := waterfallBenchColumns()
	ctx := context.Background()

	// Warmup
	if err := s.WithDBRead(func(db *sql.DB) error {
		res, qErr := ColumnPreviewsArrow(ctx, db, targetTraceID, cols)
		if qErr != nil {
			return qErr
		}
		defer res.Close()
		if res.NumRows() == 0 {
			b.Fatal("empty preview result")
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := s.WithDBRead(func(db *sql.DB) error {
			res, qErr := ColumnPreviewsArrow(ctx, db, targetTraceID, cols)
			if qErr != nil {
				return qErr
			}
			defer res.Close()
			if res.NumRows() != benchTargetTraceSpans*int64(len(cols)) {
				b.Fatalf("unexpected row count: %d", res.NumRows())
			}
			return nil
		}); err != nil {
			b.Fatal(err)
		}
	}
}
