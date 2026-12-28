package rpc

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
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.uber.org/zap"
)

func buildOverviewBenchDataset(spanCount, logCount int) (ptrace.Traces, plog.Logs) {
	const services = 12
	const spansPerTrace = 4
	base := uint64(1700000000_000_000_000)

	td := ptrace.NewTraces()
	ld := plog.NewLogs()

	for svc := 0; svc < services; svc++ {
		rs := td.ResourceSpans().AppendEmpty()
		res := rs.Resource().Attributes()
		res.PutStr("service.name", fmt.Sprintf("svc-%d", svc))
		res.PutStr("service.namespace", fmt.Sprintf("ns-%d", svc%3))
		res.PutStr("service.version", "1.2.3")
		res.PutStr("deployment.environment", "bench")
		res.PutStr("host.name", fmt.Sprintf("host-%d", svc))
		ss := rs.ScopeSpans().AppendEmpty()
		ss.Scope().SetName("bench.scope")
		ss.Scope().SetVersion("1.0.0")

		for i := svc; i < spanCount; i += services {
			s := ss.Spans().AppendEmpty()
			traceSeq := i / spansPerTrace
			var tid [16]byte
			var sid [8]byte
			for b := 0; b < 8; b++ {
				tid[b] = byte((traceSeq + 1) >> (b * 8))
				sid[b] = byte((i + 1) >> (b * 8))
			}
			s.SetTraceID(tid)
			s.SetSpanID(sid)
			if i%spansPerTrace != 0 {
				var pid [8]byte
				rootIdx := traceSeq*spansPerTrace + 1
				for b := 0; b < 8; b++ {
					pid[b] = byte(rootIdx >> (b * 8))
				}
				s.SetParentSpanID(pid)
			}
			ts := base + uint64(i)*1_000_000
			s.SetStartTimestamp(pcommon.Timestamp(ts))
			s.SetEndTimestamp(pcommon.Timestamp(ts + 5_000_000))
			s.SetKind(ptrace.SpanKindServer)

			a := s.Attributes()
			a.PutStr("http.request.method", "POST")
			a.PutStr("url.scheme", "https")
			a.PutStr("server.address", "api.internal")
			a.PutInt("server.port", 8443)
			a.PutStr("network.protocol.version", "1.1")
			a.PutStr("user_agent.original", "bench/1.0")
			a.PutBool("http.request.resend", false)
			a.PutDouble("http.request.body.size", 1024)
			a.PutStr("client.address", "10.0.0.1")

			switch {
			case i%100 == 0:
				s.SetName("POST /api/v1/payment")
				s.Status().SetCode(ptrace.StatusCodeError)
				s.Status().SetMessage("upstream timeout waiting for payment gateway")
				a.PutInt("http.response.status_code", 500)
				a.PutStr("url.path", "/api/v1/payment")
				a.PutStr("error.type", "timeout")
			case i%100 == 1:
				s.SetName("POST /api/v1/checkout")
				s.Status().SetCode(ptrace.StatusCodeError)
				s.Status().SetMessage("connection timeout")
				a.PutInt("http.response.status_code", 504)
				a.PutStr("url.path", "/api/v1/checkout")
			case i%100 == 2:
				s.SetName("POST /api/v1/payment")
				s.Status().SetCode(ptrace.StatusCodeOk)
				a.PutInt("http.response.status_code", 200)
				a.PutStr("url.path", "/api/v1/payment")
			case i%200 == 3:
				s.SetName("GET /api/v1/orders")
				s.Status().SetCode(ptrace.StatusCodeOk)
				a.PutInt("http.response.status_code", 200)
				a.PutStr("url.path", "/api/v1/orders")
				ev := s.Events().AppendEmpty()
				ev.SetName("retry.timeout")
				ev.SetTimestamp(pcommon.Timestamp(ts + 1_000_000))
				ev.Attributes().PutStr("reason", "socket timeout")
			default:
				s.SetName("GET /api/v1/orders")
				s.Status().SetCode(ptrace.StatusCodeOk)
				a.PutInt("http.response.status_code", 200)
				a.PutStr("url.path", "/api/v1/orders")
			}
		}

		rl := ld.ResourceLogs().AppendEmpty()
		lres := rl.Resource().Attributes()
		lres.PutStr("service.name", fmt.Sprintf("svc-%d", svc))
		lres.PutStr("service.namespace", fmt.Sprintf("ns-%d", svc%3))
		lres.PutStr("deployment.environment", "bench")
		sl := rl.ScopeLogs().AppendEmpty()
		sl.Scope().SetName("bench.logger")

		for i := svc; i < logCount; i += services {
			lr := sl.LogRecords().AppendEmpty()
			ts := base + uint64(i)*1_000_000
			lr.SetTimestamp(pcommon.Timestamp(ts))
			lr.SetObservedTimestamp(pcommon.Timestamp(ts))
			la := lr.Attributes()
			la.PutStr("http.request.method", "POST")
			switch {
			case i%100 == 0:
				lr.SetSeverityNumber(plog.SeverityNumberError)
				lr.Body().SetStr("payment request timeout after 30s")
				la.PutInt("http.response.status_code", 500)
			case i%100 == 1:
				lr.SetSeverityNumber(plog.SeverityNumberWarn)
				lr.Body().SetStr("retrying after timeout")
				la.PutInt("http.response.status_code", 504)
			case i%100 == 2:
				lr.SetSeverityNumber(plog.SeverityNumberInfo)
				lr.Body().SetStr("payment completed")
				la.PutInt("http.response.status_code", 200)
			default:
				lr.SetSeverityNumber(plog.SeverityNumberInfo)
				lr.Body().SetStr("handled order request successfully")
				la.PutInt("http.response.status_code", 200)
			}
		}
	}

	return td, ld
}

func setupOverviewBenchStore(tb testing.TB, spanCount, logCount int) (*store.Store, *Handler) {
	tb.Helper()
	ctx := context.Background()
	s, err := store.NewStore(ctx, "", zap.NewNop())
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { s.Close() })

	td, ld := buildOverviewBenchDataset(spanCount, logCount)
	sealedTraces := redactiontest.SealTraces(tb, td)
	sealedLogs := redactiontest.SealLogs(tb, ld)
	if err := s.WithConn(func(conn driver.Conn) error {
		if _, err := spans.IngestReport(ctx, conn, sealedTraces); err != nil {
			return err
		}
		_, err := logs.IngestReport(ctx, conn, sealedLogs)
		return err
	}); err != nil {
		tb.Fatal(err)
	}
	return s, NewHandler(s, zap.NewNop())
}

type homeOverviewBenchCase struct {
	name   string
	params any
}

func homeOverviewBenchCases() []homeOverviewBenchCase {
	textNode := func(op, val string) map[string]any {
		return map[string]any{
			"id":   "t1",
			"type": "text",
			"query": map[string]any{
				"fieldOperator": op,
				"value":         val,
			},
		}
	}
	allSignals := func(q any) []any {
		return []any{map[string]any{
			"targetBuckets": 48,
			"queries": map[string]any{
				"traces":  q,
				"logs":    q,
				"metrics": q,
			},
		}}
	}
	statusAndTimeout := map[string]any{
		"id":   "g1",
		"type": "group",
		"group": map[string]any{
			"logicalOperator": "AND",
			"children": []any{
				map[string]any{
					"id":   "c1",
					"type": "condition",
					"query": map[string]any{
						"field": map[string]any{
							"path": []string{"attributes", "http.response.status_code"},
							"type": "int64",
						},
						"fieldOperator": "=",
						"value":         "500",
					},
				},
				textNode("CONTAINS", "timeout"),
			},
		},
	}
	orQuery := map[string]any{
		"id":   "g2",
		"type": "group",
		"group": map[string]any{
			"logicalOperator": "OR",
			"children": []any{
				textNode("CONTAINS", "timeout"),
				textNode("CONTAINS", "payment"),
			},
		},
	}
	return []homeOverviewBenchCase{
		{name: "NoQuery", params: []any{map[string]any{"targetBuckets": 48}}},
		{name: "SingleToken_timeout", params: allSignals(textNode("CONTAINS", "timeout"))},
		{name: "MultiTokenAND_timeout_payment", params: allSignals(textNode("CONTAINS", "timeout payment"))},
		{name: "Status500_AND_timeout", params: allSignals(statusAndTimeout)},
		{name: "NotToken_timeout", params: allSignals(textNode("NOT CONTAINS", "timeout"))},
		{name: "TokenOR_timeout_or_payment", params: allSignals(orQuery)},
		{name: "ResourceHit_bench_20k", params: allSignals(textNode("CONTAINS", "bench"))},
		{name: "NotMultiToken_timeout_payment", params: allSignals(textNode("NOT CONTAINS", "timeout payment"))},
	}
}

func buildHomeOverviewStatement(t testing.TB, params any) (string, []any) {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	options, err := decodeHomeOverviewOptions(raw)
	if err != nil {
		t.Fatal(err)
	}
	targetBuckets := discovery.DefaultOverviewTargetBuckets
	if options.TargetBuckets != nil {
		targetBuckets = discovery.ClampOverviewTargetBuckets(*options.TargetBuckets)
	}
	query := discovery.HomeOverviewQuery{
		StartTime:       options.StartTime,
		EndTime:         options.EndTime,
		TargetBuckets:   targetBuckets,
		ServiceName:     options.ServiceName,
		Namespace:       options.Namespace,
		ServiceIdentity: options.ServiceIdentity,
	}
	var prefix string
	var args []any
	if options.Queries != nil {
		prefix, args, err = homeOverviewSearchSources(options)
		if err != nil {
			t.Fatal(err)
		}
		query.Sources = discovery.OverviewSources{
			Spans:        "home_spans",
			Logs:         "home_logs",
			MetricPoints: "home_metric_points",
		}
	}
	builder := discovery.Builder{Offset: len(args)}
	statement := builder.HomeOverview(query)
	if prefix == "" {
		statement = "with " + statement
	} else {
		statement = prefix + ", " + statement
	}
	return statement, append(args, builder.Args()...)
}

func TestExplainHomeOverviewSearch(t *testing.T) {
	if os.Getenv("OTEL_EXPLAIN_BENCH") != "1" {
		t.Skip("set OTEL_EXPLAIN_BENCH=1 to dump 20k-span EXPLAIN ANALYZE profiles")
	}
	s, h := setupOverviewBenchStore(t, 20_000, 20_000)
	ctx := context.Background()

	for _, tc := range homeOverviewBenchCases() {
		t.Run(tc.name, func(t *testing.T) {
			stmt, args := buildHomeOverviewStatement(t, tc.params)
			start := time.Now()
			res, err := h.Handle(ctx, createRequest("getHomeOverview", tc.params))
			elapsed := time.Since(start)
			if err != nil {
				t.Fatal(err)
			}
			var out homeOverviewWire
			if err := json.Unmarshal(res.(json.RawMessage), &out); err != nil {
				t.Fatal(err)
			}
			var tracesTotal, logsTotal, errSpansTotal int64
			for _, b := range out.Buckets {
				tracesTotal += b.TraceCount
				logsTotal += b.LogCount
				errSpansTotal += b.ErrorSpanCount
			}
			t.Logf("[%s] wall=%v buckets=%d traceSum=%d errSpanSum=%d logSum=%d",
				tc.name, elapsed.Round(time.Microsecond), len(out.Buckets), tracesTotal, errSpansTotal, logsTotal)

			err = s.WithDBRead(func(db *sql.DB) error {
				var key, plan string
				if qErr := db.QueryRowContext(ctx, "explain analyze "+stmt, args...).Scan(&key, &plan); qErr != nil {
					return qErr
				}
				t.Logf("\n--- SQL (%s) ---\n%s\n--- EXPLAIN ANALYZE (%s) ---\n%s", tc.name, stmt, tc.name, plan)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func BenchmarkHomeOverviewSearch(b *testing.B) {
	s, h := setupOverviewBenchStore(b, 20_000, 20_000)
	_ = s
	ctx := context.Background()

	for _, tc := range homeOverviewBenchCases() {
		b.Run(tc.name, func(b *testing.B) {
			req := createRequest("getHomeOverview", tc.params)
			// Warmup one call
			if _, err := h.Handle(ctx, req); err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			for b.Loop() {
				res, err := h.Handle(ctx, req)
				if err != nil {
					b.Fatal(err)
				}
				if len(res.(json.RawMessage)) == 0 {
					b.Fatal("empty response")
				}
			}
		})
	}
}
