package rpc

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowread"
)

type discoveryBenchCase struct {
	name string
	opts discoveryOptions
}

type discoveryJSONPage struct {
	Rows      []json.RawMessage `json:"rows"`
	Truncated bool              `json:"truncated"`
}

type discoveryConnectionWire struct {
	Source struct {
		ServiceIdentity string `json:"serviceIdentity"`
		ServiceName     string `json:"serviceName"`
	} `json:"source"`
	Target struct {
		ServiceIdentity string `json:"serviceIdentity"`
		ServiceName     string `json:"serviceName"`
	} `json:"target"`
	SpanCount uint64 `json:"spanCount"`
}

func lookupBenchConnectionIdentities(tb testing.TB, s *store.Store, h *Handler) (svc0, edgeSource, edgeTarget string) {
	tb.Helper()
	ctx := context.Background()

	if err := s.WithDBRead(func(db *sql.DB) error {
		return db.QueryRowContext(ctx, `select ref from search_services where name = 'svc-0' limit 1`).Scan(&svc0)
	}); err != nil {
		tb.Fatalf("lookup svc-0 identity: %v", err)
	}

	raw, err := h.Handle(ctx, createRequest("discoverTelemetry", []any{map[string]any{
		"kind":            "connections",
		"serviceIdentity": svc0,
	}}))
	if err != nil {
		tb.Fatalf("query connections for svc-0: %v", err)
	}
	var page struct {
		Rows [][]discoveryConnectionWire `json:"rows"`
	}
	if err := json.Unmarshal(raw.(json.RawMessage), &page); err != nil {
		tb.Fatalf("decode connections page: %v", err)
	}
	if len(page.Rows) == 0 || len(page.Rows[0]) == 0 {
		tb.Fatalf("expected non-empty connections for svc-0 (%s)", svc0)
	}
	edge := page.Rows[0][0]
	if edge.Source.ServiceIdentity == "" || edge.Target.ServiceIdentity == "" || edge.SpanCount == 0 {
		tb.Fatalf("expected non-empty connection edge, got %+v", edge)
	}
	return svc0, edge.Source.ServiceIdentity, edge.Target.ServiceIdentity
}

func readPathExplainCases(svc0, edgeSource, edgeTarget string) []discoveryBenchCase {
	return []discoveryBenchCase{
		{
			name: "keys_traces_span",
			opts: discoveryOptions{Kind: "keys", Signal: "traces", OwnerType: "span"},
		},
		{
			name: "keys_traces_resource",
			opts: discoveryOptions{Kind: "keys", Signal: "traces", OwnerType: "resource"},
		},
		{
			name: "keys_logs_log",
			opts: discoveryOptions{Kind: "keys", Signal: "logs", OwnerType: "log"},
		},
		{
			name: "connections",
			opts: discoveryOptions{Kind: "connections", ServiceIdentity: &svc0},
		},
		{
			name: "connection_spans",
			opts: discoveryOptions{Kind: "connection-spans", ServiceIdentity: &edgeSource, TargetIdentity: &edgeTarget},
		},
	}
}

func TestExplainReadPathDiscoveryAndConnections(t *testing.T) {
	if os.Getenv("OTEL_EXPLAIN_BENCH") != "1" {
		t.Skip("set OTEL_EXPLAIN_BENCH=1 to dump 20k-row EXPLAIN ANALYZE profiles")
	}
	s, h := setupOverviewBenchStore(t, 20_000, 20_000)
	svc0, edgeSource, edgeTarget := lookupBenchConnectionIdentities(t, s, h)
	t.Logf("using svc-0=%s edge=%s -> %s", svc0, edgeSource, edgeTarget)
	ctx := context.Background()

	for _, tc := range readPathExplainCases(svc0, edgeSource, edgeTarget) {
		for _, mode := range []struct {
			label  string
			native bool
		}{
			{label: "json", native: false},
			{label: "native", native: true},
		} {
			t.Run(tc.name+"/"+mode.label, func(t *testing.T) {
				opts := tc.opts
				plan, err := discoveryPlanFor(opts, mode.native)
				if err != nil {
					t.Fatal(err)
				}

				var elapsed time.Duration
				var rows int64
				if mode.native {
					start := time.Now()
					err = s.WithDBRead(func(db *sql.DB) error {
						res, qErr := arrowread.Read(ctx, db, plan.statement, plan.args...)
						if qErr != nil {
							return qErr
						}
						defer res.Close()
						rows = res.NumRows()
						return nil
					})
					elapsed = time.Since(start)
				} else {
					start := time.Now()
					res, qErr := h.Handle(ctx, createRequest("discoverTelemetry", []any{opts}))
					elapsed = time.Since(start)
					err = qErr
					if err == nil {
						var page discoveryJSONPage
						if uErr := json.Unmarshal(res.(json.RawMessage), &page); uErr != nil {
							t.Fatal(uErr)
						}
						rows = int64(len(page.Rows))
					}
				}
				if err != nil {
					t.Fatal(err)
				}

				var explainPlan string
				err = s.WithDBRead(func(db *sql.DB) error {
					var key string
					return db.QueryRowContext(ctx, "explain analyze "+plan.statement, plan.args...).Scan(&key, &explainPlan)
				})
				if err != nil {
					t.Fatal(err)
				}

				hasDelimJoin := strings.Contains(explainPlan, "DELIM_JOIN") || strings.Contains(explainPlan, "__duckdb_delim")
				if tc.name == "connections" || tc.name == "connection_spans" {
					t.Logf("[%s/%s] wall=%v rows=%d delimJoin=%v", tc.name, mode.label, elapsed.Round(time.Microsecond), rows, hasDelimJoin)
				} else {
					t.Logf("[%s/%s] wall=%v rows=%d", tc.name, mode.label, elapsed.Round(time.Microsecond), rows)
				}
				t.Logf("\n--- EXPLAIN ANALYZE (%s/%s) ---\n%s", tc.name, mode.label, explainPlan)
			})
		}
	}
}

func BenchmarkDiscoveryKeysUnfiltered(b *testing.B) {
	s, h := setupOverviewBenchStore(b, 20_000, 20_000)
	ctx := context.Background()

	cases := []discoveryBenchCase{
		{name: "traces/span", opts: discoveryOptions{Kind: "keys", Signal: "traces", OwnerType: "span"}},
		{name: "traces/resource", opts: discoveryOptions{Kind: "keys", Signal: "traces", OwnerType: "resource"}},
		{name: "logs/log", opts: discoveryOptions{Kind: "keys", Signal: "logs", OwnerType: "log"}},
	}

	for _, tc := range cases {
		b.Run(tc.name+"/JSON", func(b *testing.B) {
			req := createRequest("discoverTelemetry", []any{tc.opts})
			if _, err := h.Handle(ctx, req); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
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

		b.Run(tc.name+"/Native", func(b *testing.B) {
			plan, err := discoveryPlanFor(tc.opts, true)
			if err != nil {
				b.Fatal(err)
			}
			if err := s.WithDBRead(func(db *sql.DB) error {
				res, qErr := arrowread.Read(ctx, db, plan.statement, plan.args...)
				if qErr != nil {
					return qErr
				}
				res.Close()
				return nil
			}); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if err := s.WithDBRead(func(db *sql.DB) error {
					res, qErr := arrowread.Read(ctx, db, plan.statement, plan.args...)
					if qErr != nil {
						return qErr
					}
					defer res.Close()
					if res.NumRows() == 0 {
						b.Fatal("empty arrow result")
					}
					return nil
				}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkServiceConnections(b *testing.B) {
	s, h := setupOverviewBenchStore(b, 20_000, 20_000)
	svc0, edgeSource, edgeTarget := lookupBenchConnectionIdentities(b, s, h)
	ctx := context.Background()

	cases := []discoveryBenchCase{
		{name: "connections", opts: discoveryOptions{Kind: "connections", ServiceIdentity: &svc0}},
		{name: "connection-spans", opts: discoveryOptions{Kind: "connection-spans", ServiceIdentity: &edgeSource, TargetIdentity: &edgeTarget}},
	}

	for _, tc := range cases {
		b.Run(tc.name+"/JSON", func(b *testing.B) {
			req := createRequest("discoverTelemetry", []any{tc.opts})
			if _, err := h.Handle(ctx, req); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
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

		b.Run(tc.name+"/Native", func(b *testing.B) {
			plan, err := discoveryPlanFor(tc.opts, true)
			if err != nil {
				b.Fatal(err)
			}
			if err := s.WithDBRead(func(db *sql.DB) error {
				res, qErr := arrowread.Read(ctx, db, plan.statement, plan.args...)
				if qErr != nil {
					return qErr
				}
				res.Close()
				return nil
			}); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if err := s.WithDBRead(func(db *sql.DB) error {
					res, qErr := arrowread.Read(ctx, db, plan.statement, plan.args...)
					if qErr != nil {
						return qErr
					}
					defer res.Close()
					if res.NumRows() == 0 {
						b.Fatal("empty arrow result")
					}
					return nil
				}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
