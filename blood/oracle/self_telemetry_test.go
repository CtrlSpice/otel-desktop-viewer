//go:build blood_oracle

package oracle

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"
)

const (
	canonicalScopeName   = "github.com/CtrlSpice/otel-desktop-viewer/desktopexporter"
	canonicalServiceName = "otel-desktop-viewer"
)

type recordedSpan struct {
	ServiceName  string
	SDKLanguage  string
	ScopeName    string
	Name         string
	Kind         ptrace.SpanKind
	TraceIDHex   string
	SpanIDHex    string
	ParentIDHex  string
	StatusCode   ptrace.StatusCode
	StatusMsg    string
	Attrs        map[string]any
	EventNames   []string
	ExceptionMsg string
}

type recordedHistogram struct {
	ServiceName       string
	SDKLanguage       string
	ScopeName         string
	Name              string
	Description       string
	Unit              string
	Temporality       pmetric.AggregationTemporality
	StartTimeUnixNano uint64
	TimeUnixNano      uint64
	Count             uint64
	Sum               float64
	Min               float64
	Max               float64
	HasSum            bool
	HasMin            bool
	HasMax            bool
	ExplicitBounds    []float64
	BucketCounts      []uint64
	Attrs             map[string]any
}

type otlpCollectorStub struct {
	server       *httptest.Server
	mu           sync.Mutex
	totalReqs    atomic.Int64
	decodeErrors []string
	spans        []recordedSpan
	histograms   []recordedHistogram
}

func newOTLPCollectorStub(t *testing.T) *otlpCollectorStub {
	t.Helper()
	stub := &otlpCollectorStub{}
	stub.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stub.totalReqs.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			stub.recordError(fmt.Sprintf("read body %s: %v", r.URL.Path, err))
			http.Error(w, "read failed", http.StatusBadRequest)
			return
		}
		if ct := r.Header.Get("Content-Type"); !strings.Contains(ct, "application/x-protobuf") {
			stub.recordError(fmt.Sprintf("unexpected Content-Type on %s: %q", r.URL.Path, ct))
		}
		switch r.URL.Path {
		case "/v1/traces":
			req := ptraceotlp.NewExportRequest()
			if err := req.UnmarshalProto(body); err != nil {
				stub.recordError(fmt.Sprintf("unmarshal traces proto: %v", err))
				http.Error(w, "invalid trace proto", http.StatusBadRequest)
				return
			}
			stub.recordTraces(req.Traces())
			w.WriteHeader(http.StatusOK)
		case "/v1/metrics":
			req := pmetricotlp.NewExportRequest()
			if err := req.UnmarshalProto(body); err != nil {
				stub.recordError(fmt.Sprintf("unmarshal metrics proto: %v", err))
				http.Error(w, "invalid metrics proto", http.StatusBadRequest)
				return
			}
			stub.recordMetrics(req.Metrics())
			w.WriteHeader(http.StatusOK)
		default:
			stub.recordError(fmt.Sprintf("unexpected path %s", r.URL.Path))
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(stub.server.Close)
	return stub
}

func (s *otlpCollectorStub) recordError(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.decodeErrors = append(s.decodeErrors, msg)
}

func attrsToMap(attrs pcommon.Map) map[string]any {
	out := make(map[string]any, attrs.Len())
	attrs.Range(func(k string, v pcommon.Value) bool {
		switch v.Type() {
		case pcommon.ValueTypeStr:
			out[k] = v.Str()
		case pcommon.ValueTypeInt:
			out[k] = v.Int()
		case pcommon.ValueTypeDouble:
			out[k] = v.Double()
		case pcommon.ValueTypeBool:
			out[k] = v.Bool()
		default:
			out[k] = v.AsString()
		}
		return true
	})
	return out
}

func (s *otlpCollectorStub) recordTraces(td ptrace.Traces) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := 0; i < td.ResourceSpans().Len(); i++ {
		rs := td.ResourceSpans().At(i)
		resAttrs := attrsToMap(rs.Resource().Attributes())
		svc, _ := resAttrs["service.name"].(string)
		lang, _ := resAttrs["telemetry.sdk.language"].(string)
		for j := 0; j < rs.ScopeSpans().Len(); j++ {
			ss := rs.ScopeSpans().At(j)
			scopeName := ss.Scope().Name()
			for k := 0; k < ss.Spans().Len(); k++ {
				sp := ss.Spans().At(k)
				tid := sp.TraceID()
				sid := sp.SpanID()
				pid := sp.ParentSpanID()
				parentHex := ""
				if !pid.IsEmpty() {
					parentHex = hex.EncodeToString(pid[:])
				}
				var evNames []string
				excMsg := ""
				for e := 0; e < sp.Events().Len(); e++ {
					ev := sp.Events().At(e)
					evNames = append(evNames, ev.Name())
					if ev.Name() == "exception" {
						if v, ok := ev.Attributes().Get("exception.message"); ok {
							excMsg = v.Str()
						}
					}
				}
				s.spans = append(s.spans, recordedSpan{
					ServiceName:  svc,
					SDKLanguage:  lang,
					ScopeName:    scopeName,
					Name:         sp.Name(),
					Kind:         sp.Kind(),
					TraceIDHex:   hex.EncodeToString(tid[:]),
					SpanIDHex:    hex.EncodeToString(sid[:]),
					ParentIDHex:  parentHex,
					StatusCode:   sp.Status().Code(),
					StatusMsg:    sp.Status().Message(),
					Attrs:        attrsToMap(sp.Attributes()),
					EventNames:   evNames,
					ExceptionMsg: excMsg,
				})
			}
		}
	}
}

func (s *otlpCollectorStub) recordMetrics(md pmetric.Metrics) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := 0; i < md.ResourceMetrics().Len(); i++ {
		rm := md.ResourceMetrics().At(i)
		resAttrs := attrsToMap(rm.Resource().Attributes())
		svc, _ := resAttrs["service.name"].(string)
		lang, _ := resAttrs["telemetry.sdk.language"].(string)
		for j := 0; j < rm.ScopeMetrics().Len(); j++ {
			sm := rm.ScopeMetrics().At(j)
			scopeName := sm.Scope().Name()
			for k := 0; k < sm.Metrics().Len(); k++ {
				m := sm.Metrics().At(k)
				if m.Type() != pmetric.MetricTypeHistogram {
					s.decodeErrors = append(s.decodeErrors, fmt.Sprintf("metric %s had unexpected type %v", m.Name(), m.Type()))
					continue
				}
				h := m.Histogram()
				for p := 0; p < h.DataPoints().Len(); p++ {
					dp := h.DataPoints().At(p)
					bounds := append([]float64(nil), dp.ExplicitBounds().AsRaw()...)
					counts := append([]uint64(nil), dp.BucketCounts().AsRaw()...)
					s.histograms = append(s.histograms, recordedHistogram{
						ServiceName:       svc,
						SDKLanguage:       lang,
						ScopeName:         scopeName,
						Name:              m.Name(),
						Description:       m.Description(),
						Unit:              m.Unit(),
						Temporality:       h.AggregationTemporality(),
						StartTimeUnixNano: uint64(dp.StartTimestamp()),
						TimeUnixNano:      uint64(dp.Timestamp()),
						Count:             dp.Count(),
						Sum:               dp.Sum(),
						Min:               dp.Min(),
						Max:               dp.Max(),
						HasSum:            dp.HasSum(),
						HasMin:            dp.HasMin(),
						HasMax:            dp.HasMax(),
						ExplicitBounds:    bounds,
						BucketCounts:      counts,
						Attrs:             attrsToMap(dp.Attributes()),
					})
				}
			}
		}
	}
}

func (s *otlpCollectorStub) snapshot() (int64, []string, []recordedSpan, []recordedHistogram) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.totalReqs.Load(),
		append([]string(nil), s.decodeErrors...),
		append([]recordedSpan(nil), s.spans...),
		append([]recordedHistogram(nil), s.histograms...)
}

func postMCP(ctx context.Context, client *http.Client, baseURL, sessionID, traceparent, body string) (int, string, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/mcp", bytes.NewBufferString(body))
	if err != nil {
		return 0, "", nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	if traceparent != "" {
		req.Header.Set("traceparent", traceparent)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", nil, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("Mcp-Session-Id"), respBody, err
}

func sampleSignalRequests() []otlpRequest {
	return []otlpRequest{
		{
			Signal:      "traces",
			Name:        "sample-traces",
			ContentType: "application/json",
			Body:        []byte(`{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout-svc"}}]},"scopeSpans":[{"spans":[{"traceId":"11111111111111112222222222222222","spanId":"3333333333333333","name":"GET /cart","kind":2,"startTimeUnixNano":"1700000000000000000","endTimeUnixNano":"1700000000010000000"},{"traceId":"11111111111111112222222222222222","spanId":"4444444444444444","parentSpanId":"3333333333333333","name":"db.select","kind":3,"startTimeUnixNano":"1700000000001000000","endTimeUnixNano":"1700000000008000000"}]}]}]}`),
		},
		{
			Signal:      "metrics",
			Name:        "sample-metrics",
			ContentType: "application/json",
			Body:        []byte(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout-svc"}}]},"scopeMetrics":[{"metrics":[{"name":"cart.items","unit":"1","gauge":{"dataPoints":[{"timeUnixNano":"1700000000000000000","asInt":"3"}]}}]}]}]}`),
		},
		{
			Signal:      "logs",
			Name:        "sample-logs",
			ContentType: "application/json",
			Body:        []byte(`{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout-svc"}}]},"scopeLogs":[{"logRecords":[{"timeUnixNano":"1700000000000000000","severityNumber":9,"severityText":"INFO","body":{"stringValue":"cart loaded"}}]}]}]}`),
		},
	}
}

func TestBloodSelfTelemetryOracle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	repoRoot, err := findRepoRoot()
	if err != nil {
		t.Fatalf("find repo root: %v", err)
	}
	goBin, bloodBin, err := resolveBinaries(repoRoot)
	if err != nil {
		t.Fatalf("resolve binaries: %v", err)
	}
	ddlDir := filepath.Join(repoRoot, "desktopexporter", "internal", "store", "queries", "ddl")
	outRoot := filepath.Join(repoRoot, "blood", "oracle", "out", "self-telemetry")
	if err := os.MkdirAll(outRoot, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outRoot, err)
	}

	t.Run("disabled_mode_sends_zero_requests_and_rejects_bad_endpoint", func(t *testing.T) {
		stub := newOTLPCollectorStub(t)
		dbPath := filepath.Join(outRoot, "disabled.duckdb")
		removeDBFiles(dbPath)

		// Invalid endpoint with URL path must fail fast.
		badCmd := exec.CommandContext(ctx, bloodBin,
			"--db", dbPath,
			"--listen", "127.0.0.1:0",
			"--ddl-dir", ddlDir,
			"--self-telemetry-endpoint", "http://127.0.0.1:4318/v1/traces",
		)
		if out, err := badCmd.CombinedOutput(); err == nil {
			t.Fatalf("expected invalid --self-telemetry-endpoint to fail, got exit 0: %s", string(out))
		}

		// Disabled mode (no flag): drive OTLP ingest + MCP + CLI retention -> 0 requests to collector.
		cmd := exec.CommandContext(ctx, bloodBin,
			"--db", dbPath,
			"--listen", "127.0.0.1:0",
			"--ddl-dir", ddlDir,
		)
		baseURL, cleanup, err := startBloodProcess(cmd)
		if err != nil {
			t.Fatalf("start blood disabled: %v", err)
		}
		if err := waitForHTTP(ctx, baseURL+"/healthz", 15*time.Second); err != nil {
			cleanup()
			t.Fatalf("healthz: %v", err)
		}

		client := &http.Client{Timeout: 15 * time.Second}
		for _, r := range sampleSignalRequests() {
			st, body, _, err := postOTLP(ctx, client, baseURL, r)
			if err != nil || st != http.StatusOK {
				cleanup()
				t.Fatalf("POST %s failed: status=%d err=%v body=%s", r.Signal, st, err, string(body))
			}
		}
		st, sid, body, err := postMCP(ctx, client, baseURL, "", "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
		if err != nil || st != http.StatusOK || sid == "" {
			cleanup()
			t.Fatalf("MCP initialize failed: status=%d sid=%q err=%v body=%s", st, sid, err, string(body))
		}
		st, _, body, err = postMCP(ctx, client, baseURL, sid, "", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
		if err != nil || st != http.StatusOK {
			cleanup()
			t.Fatalf("MCP tools/list failed: status=%d err=%v body=%s", st, err, string(body))
		}
		cleanup()

		retCmd := exec.CommandContext(ctx, bloodBin,
			"retention",
			"--db", dbPath,
			"--max-bytes", "1",
			"--ddl-dir", ddlDir,
		)
		if out, err := retCmd.CombinedOutput(); err != nil {
			t.Fatalf("retention disabled failed: %v\n%s", err, string(out))
		}

		reqs, errs, spans, hists := stub.snapshot()
		if reqs != 0 || len(errs) != 0 || len(spans) != 0 || len(hists) != 0 {
			t.Fatalf("expected 0 telemetry requests in Disabled mode, got reqs=%d errs=%v spans=%d hists=%d",
				reqs, errs, len(spans), len(hists))
		}
	})

	t.Run("enabled_mode_exports_canonical_otlp_protobuf_traces_and_histograms", func(t *testing.T) {
		stub := newOTLPCollectorStub(t)
		dbPath := filepath.Join(outRoot, "enabled.duckdb")
		removeDBFiles(dbPath)

		cmd := exec.CommandContext(ctx, bloodBin,
			"--db", dbPath,
			"--listen", "127.0.0.1:0",
			"--ddl-dir", ddlDir,
			"--self-telemetry-endpoint", stub.server.URL,
		)
		baseURL, cleanup, err := startBloodProcess(cmd)
		if err != nil {
			t.Fatalf("start blood enabled: %v", err)
		}
		if err := waitForHTTP(ctx, baseURL+"/healthz", 15*time.Second); err != nil {
			cleanup()
			t.Fatalf("healthz: %v", err)
		}

		client := &http.Client{Timeout: 15 * time.Second}
		// 1. Ingest traces, metrics, and logs.
		for _, r := range sampleSignalRequests() {
			st, body, _, err := postOTLP(ctx, client, baseURL, r)
			if err != nil || st != http.StatusOK {
				cleanup()
				t.Fatalf("POST %s failed: status=%d err=%v body=%s", r.Signal, st, err, string(body))
			}
		}

		// 2. MCP initialize with W3C traceparent header.
		const parentTraceHex = "4bf92f3577b34da6a3ce929d0e0e4736"
		const parentSpanHex = "00f067aa0ba902b7"
		tp := fmt.Sprintf("00-%s-%s-01", parentTraceHex, parentSpanHex)

		st, sid, body, err := postMCP(ctx, client, baseURL, "", tp, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
		if err != nil || st != http.StatusOK || sid == "" {
			cleanup()
			t.Fatalf("MCP initialize failed: status=%d sid=%q err=%v body=%s", st, sid, err, string(body))
		}

		// 3. Successful MCP tool call.
		st, _, body, err = postMCP(ctx, client, baseURL, sid, "", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"discover_telemetry","arguments":{"kind":"overview"}}}`)
		if err != nil || st != http.StatusOK {
			cleanup()
			t.Fatalf("MCP discover_telemetry failed: status=%d err=%v body=%s", st, err, string(body))
		}

		// 4. Error MCP call (unknown JSON-RPC method).
		st, _, body, err = postMCP(ctx, client, baseURL, sid, "", `{"jsonrpc":"2.0","id":3,"method":"no/such"}`)
		if err != nil || st != http.StatusOK {
			cleanup()
			t.Fatalf("MCP unknown method failed: status=%d err=%v body=%s", st, err, string(body))
		}

		// 5. Malformed JSON MCP call -> HTTP 400 JSON-RPC -32700 + fallback "desktopexporter.rpc" error span.
		st, _, _, err = postMCP(ctx, client, baseURL, sid, "", `{not-json`)
		if err != nil || st != http.StatusBadRequest {
			cleanup()
			t.Fatalf("MCP parse error call failed: want 400, got status=%d err=%v", st, err)
		}

		// Graceful shutdown flushes pending server spans and histograms cleanly (exit 0).
		cleanup()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 0 {
			t.Fatalf("expected clean exit code 0 on SIGTERM shutdown, got %v", cmd.ProcessState)
		}

		// 6. Run real CLI retention, db, and clear subcommands with --self-telemetry-endpoint.
		retCmd := exec.CommandContext(ctx, bloodBin,
			"retention",
			"--db", dbPath,
			"--max-bytes", "1",
			"--ddl-dir", ddlDir,
			"--self-telemetry-endpoint", stub.server.URL,
		)
		retOut, err := retCmd.CombinedOutput()
		if err != nil {
			t.Fatalf("CLI retention failed: %v\n%s", err, string(retOut))
		}
		var retJSON struct {
			SizeBeforeBytes int64 `json:"sizeBeforeBytes"`
			SizeAfterBytes  int64 `json:"sizeAfterBytes"`
			BytesReclaimed  int64 `json:"bytesReclaimed"`
		}
		if err := json.Unmarshal(bytes.TrimSpace(retOut), &retJSON); err != nil {
			t.Fatalf("decode retention JSON %q: %v", string(retOut), err)
		}
		if retJSON.SizeBeforeBytes <= 0 {
			t.Fatalf("expected positive sizeBeforeBytes, got %+v", retJSON)
		}

		dbCmd := exec.CommandContext(ctx, bloodBin,
			"db", "list",
			"--db", dbPath,
			"--ddl-dir", ddlDir,
			"--self-telemetry-endpoint", stub.server.URL,
		)
		if dbOut, err := dbCmd.CombinedOutput(); err != nil {
			t.Fatalf("CLI db list failed: %v\n%s", err, string(dbOut))
		}

		clrCmd := exec.CommandContext(ctx, bloodBin,
			"clear", "--signal", "logs",
			"--db", dbPath,
			"--ddl-dir", ddlDir,
			"--self-telemetry-endpoint", stub.server.URL,
		)
		if clrOut, err := clrCmd.CombinedOutput(); err != nil {
			t.Fatalf("CLI clear failed: %v\n%s", err, string(clrOut))
		}

		reqs, errs, spans, hists := stub.snapshot()
		if len(errs) > 0 {
			t.Fatalf("OTLP collector decode errors: %v", errs)
		}
		if reqs == 0 {
			t.Fatalf("expected >0 OTLP HTTP export requests, got 0")
		}

		// Verify resource and scope on every emitted span and histogram.
		for _, sp := range spans {
			if sp.ServiceName != canonicalServiceName {
				t.Errorf("span %q service.name = %q, want %q", sp.Name, sp.ServiceName, canonicalServiceName)
			}
			if sp.SDKLanguage != "blood" {
				t.Errorf("span %q telemetry.sdk.language = %q, want blood", sp.Name, sp.SDKLanguage)
			}
			if sp.ScopeName != canonicalScopeName {
				t.Errorf("span %q scope = %q, want %q", sp.Name, sp.ScopeName, canonicalScopeName)
			}
		}
		for _, h := range hists {
			if h.ServiceName != canonicalServiceName {
				t.Errorf("metric %q service.name = %q, want %q", h.Name, h.ServiceName, canonicalServiceName)
			}
			if h.ScopeName != canonicalScopeName {
				t.Errorf("metric %q scope = %q, want %q", h.Name, h.ScopeName, canonicalScopeName)
			}
			if h.Temporality != pmetric.AggregationTemporalityCumulative {
				t.Errorf("metric %q temporality = %v, want Cumulative", h.Name, h.Temporality)
			}
			if h.StartTimeUnixNano == 0 || h.TimeUnixNano == 0 || h.StartTimeUnixNano > h.TimeUnixNano {
				t.Errorf("metric %q invalid timestamps: start=%d time=%d (want 0 < start <= time)",
					h.Name, h.StartTimeUnixNano, h.TimeUnixNano)
			}
			if h.Count > 0 {
				if !h.HasSum || !h.HasMin || !h.HasMax {
					t.Errorf("metric %q missing sum/min/max presence flags: sum=%v min=%v max=%v", h.Name, h.HasSum, h.HasMin, h.HasMax)
				}
				if h.Min < 0 || h.Max < h.Min || h.Sum < h.Min {
					t.Errorf("metric %q invalid min/max/sum: min=%v max=%v sum=%v count=%d",
						h.Name, h.Min, h.Max, h.Sum, h.Count)
				}
				if h.Name == "desktopexporter.rpc.response_bytes" && h.Min <= 0 {
					t.Errorf("metric %q expected positive response_bytes min, got %v", h.Name, h.Min)
				}
			}
			if len(h.BucketCounts) != len(h.ExplicitBounds)+1 {
				t.Errorf("metric %q bucket_counts len %d != explicit_bounds len %d + 1", h.Name, len(h.BucketCounts), len(h.ExplicitBounds))
			}
			var bsum uint64
			for _, c := range h.BucketCounts {
				bsum += c
			}
			if bsum != h.Count {
				t.Errorf("metric %q bucket sum %d != count %d", h.Name, bsum, h.Count)
			}
		}

		// Check canonical spans.
		ingestSignals := map[string]int64{}
		var initSpan, errRPCSpan, fallbackRPCSpan, retSpan, clearSpan, dbSpan *recordedSpan
		encodeParents := map[string]bool{}
		for i := range spans {
			sp := &spans[i]
			switch sp.Name {
			case "desktopexporter.ingest":
				if sp.Kind != ptrace.SpanKindInternal {
					t.Errorf("ingest span kind = %v, want Internal", sp.Kind)
				}
				if sp.StatusCode != ptrace.StatusCodeUnset {
					t.Errorf("successful ingest span status = %v, want Unset", sp.StatusCode)
				}
				sig, _ := sp.Attrs["signal"].(string)
				items, _ := sp.Attrs["items"].(int64)
				ingestSignals[sig] += items
			case "viewer.rpc initialize":
				initSpan = sp
			case "viewer.rpc no/such":
				errRPCSpan = sp
			case "viewer.rpc cli.clear":
				clearSpan = sp
			case "viewer.rpc cli.db":
				dbSpan = sp
			case "desktopexporter.rpc":
				fallbackRPCSpan = sp
			case "desktopexporter.rpc.encode":
				encodeParents[sp.ParentIDHex] = true
			case "desktopexporter.retention":
				retSpan = sp
			}
		}

		if ingestSignals["traces"] != 2 || ingestSignals["metrics"] != 1 || ingestSignals["logs"] != 1 {
			t.Errorf("unexpected ingest span signal items: %+v (want traces=2, metrics=1, logs=1)", ingestSignals)
		}
		if initSpan == nil {
			t.Fatalf("missing viewer.rpc initialize span")
		}
		if initSpan.Kind != ptrace.SpanKindServer || initSpan.StatusCode != ptrace.StatusCodeUnset {
			t.Errorf("initialize span kind=%v status=%v, want Server/Unset", initSpan.Kind, initSpan.StatusCode)
		}
		if initSpan.TraceIDHex != parentTraceHex || initSpan.ParentIDHex != parentSpanHex {
			t.Errorf("W3C traceparent not propagated: got trace=%s parent=%s, want trace=%s parent=%s",
				initSpan.TraceIDHex, initSpan.ParentIDHex, parentTraceHex, parentSpanHex)
		}
		if !encodeParents[initSpan.SpanIDHex] {
			t.Errorf("missing child desktopexporter.rpc.encode span linked to initialize span %s", initSpan.SpanIDHex)
		}
		if respBytes, _ := initSpan.Attrs["response_bytes"].(int64); respBytes <= 0 {
			t.Errorf("expected positive response_bytes on initialize span, got %v", initSpan.Attrs["response_bytes"])
		}

		if errRPCSpan == nil {
			var names []string
			for _, sp := range spans {
				names = append(names, sp.Name)
			}
			t.Fatalf("missing viewer.rpc no/such error span (received %d spans: %v)", len(spans), names)
		}
		if errRPCSpan.StatusCode != ptrace.StatusCodeError || !strings.Contains(errRPCSpan.ExceptionMsg, "Method not found") {
			t.Errorf("expected Error status + exception event on no/such span, got status=%v exc=%q",
				errRPCSpan.StatusCode, errRPCSpan.ExceptionMsg)
		}

		if fallbackRPCSpan == nil {
			t.Fatalf("missing desktopexporter.rpc fallback span for malformed JSON")
		}
		if fallbackRPCSpan.StatusCode != ptrace.StatusCodeError || !strings.Contains(fallbackRPCSpan.ExceptionMsg, "Parse error") {
			t.Errorf("expected Error status + Parse error exception on fallback span, got status=%v exc=%q",
				fallbackRPCSpan.StatusCode, fallbackRPCSpan.ExceptionMsg)
		}

		if retSpan == nil {
			t.Fatalf("missing desktopexporter.retention span")
		}
		if retSpan.Kind != ptrace.SpanKindInternal || retSpan.StatusCode != ptrace.StatusCodeUnset {
			t.Errorf("retention span kind=%v status=%v, want Internal/Unset", retSpan.Kind, retSpan.StatusCode)
		}
		before, _ := retSpan.Attrs["bytes_before"].(int64)
		after, _ := retSpan.Attrs["bytes_after"].(int64)
		reclaimed, _ := retSpan.Attrs["bytes_reclaimed"].(int64)
		if before <= 0 || reclaimed != before-after {
			t.Errorf("invalid retention attrs: before=%d after=%d reclaimed=%d", before, after, reclaimed)
		}
		if clearSpan == nil || clearSpan.StatusCode != ptrace.StatusCodeUnset {
			t.Errorf("expected viewer.rpc cli.clear span with Unset status, got %+v", clearSpan)
		}
		if dbSpan == nil || dbSpan.StatusCode != ptrace.StatusCodeUnset {
			t.Errorf("expected viewer.rpc cli.db span with Unset status, got %+v", dbSpan)
		}

		// Verify all 4 canonical histograms were exported with positive counts & expected units.
		wantUnits := map[string]string{
			"desktopexporter.ingest.duration":    "ms",
			"desktopexporter.rpc.duration":       "ms",
			"desktopexporter.rpc.response_bytes": "By",
			"desktopexporter.retention.duration": "ms",
		}
		seenHist := map[string]uint64{}
		ingestMetricSignals := map[string]bool{}
		sawUnknownRPCMetric := false
		for _, h := range hists {
			if wantUnit, ok := wantUnits[h.Name]; ok {
				if h.Unit != wantUnit {
					t.Errorf("metric %q unit = %q, want %q", h.Name, h.Unit, wantUnit)
				}
				if h.Count > seenHist[h.Name] {
					seenHist[h.Name] = h.Count
				}
				if !h.HasSum || !h.HasMin || !h.HasMax {
					t.Errorf("metric %q missing sum/min/max presence flags: sum=%v min=%v max=%v", h.Name, h.HasSum, h.HasMin, h.HasMax)
				}
				if h.Name == "desktopexporter.ingest.duration" {
					if sig, ok := h.Attrs["signal"].(string); ok {
						ingestMetricSignals[sig] = true
					}
				}
				if h.Name == "desktopexporter.rpc.duration" || h.Name == "desktopexporter.rpc.response_bytes" {
					if method, ok := h.Attrs["method"].(string); ok {
						if method == "no/such" {
							t.Errorf("metric %q leaked unrecognized method %q into histogram attributes", h.Name, method)
						}
						if method == "<unknown>" {
							sawUnknownRPCMetric = true
						}
					}
				}
			}
		}
		if !sawUnknownRPCMetric {
			t.Errorf("expected unrecognized method no/such to map to <unknown> in RPC histogram attributes")
		}
		for name := range wantUnits {
			if seenHist[name] == 0 {
				t.Errorf("expected positive count for canonical histogram %q, got 0", name)
			}
		}
		for _, sig := range []string{"traces", "metrics", "logs"} {
			if !ingestMetricSignals[sig] {
				t.Errorf("missing desktopexporter.ingest.duration datapoint for signal=%q", sig)
			}
		}
	})

	t.Run("self_export_mode_suppresses_ingest_loop_and_stores_rpc_and_retention_in_own_duckdb", func(t *testing.T) {
		ports, err := getFreePorts(1)
		if err != nil {
			t.Fatalf("getFreePorts: %v", err)
		}
		selfAddr := fmt.Sprintf("127.0.0.1:%d", ports[0])
		selfURL := "http://" + selfAddr
		dbPath := filepath.Join(outRoot, "self_export.duckdb")
		removeDBFiles(dbPath)

		// Point Blood's --self-telemetry-endpoint at its own --listen port with --db-max-size 1
		// so both RPC and retention self-telemetry export back into our own DuckDB cleanly.
		cmd := exec.CommandContext(ctx, bloodBin,
			"--db", dbPath,
			"--listen", selfAddr,
			"--ddl-dir", ddlDir,
			"--self-telemetry-endpoint", selfURL,
			"--db-max-size", "1",
		)
		baseURL, cleanup, err := startBloodProcess(cmd)
		if err != nil {
			t.Fatalf("start blood self-export: %v", err)
		}
		if err := waitForHTTP(ctx, baseURL+"/healthz", 15*time.Second); err != nil {
			cleanup()
			t.Fatalf("healthz: %v", err)
		}

		client := &http.Client{Timeout: 15 * time.Second}
		// Ingest user traces/logs/metrics (must NOT generate desktopexporter.ingest self-spans!).
		for _, r := range sampleSignalRequests() {
			st, body, _, err := postOTLP(ctx, client, baseURL, r)
			if err != nil || st != http.StatusOK {
				cleanup()
				t.Fatalf("POST %s failed: status=%d err=%v body=%s", r.Signal, st, err, string(body))
			}
		}

		// Issue MCP requests with W3C traceparent.
		const selfTraceHex = "0102030405060708090a0b0c0d0e0f10"
		const selfParentHex = "a1b2c3d4e5f60708"
		tp := fmt.Sprintf("00-%s-%s-01", selfTraceHex, selfParentHex)
		st, sid, body, err := postMCP(ctx, client, baseURL, "", tp, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
		if err != nil || st != http.StatusOK || sid == "" {
			cleanup()
			t.Fatalf("MCP initialize failed: status=%d sid=%q err=%v body=%s", st, sid, err, string(body))
		}
		st, _, body, err = postMCP(ctx, client, baseURL, sid, "", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"discover_telemetry","arguments":{"kind":"overview"}}}`)
		if err != nil || st != http.StatusOK {
			cleanup()
			t.Fatalf("MCP discover_telemetry failed: status=%d err=%v body=%s", st, err, string(body))
		}

		// Deterministically poll until periodic background flush + retention tick commit
		// self-telemetry spans and histograms into Blood's own DuckDB (no fixed sleep).
		pollDeadline := time.Now().Add(10 * time.Second)
		pollID := 10
		committed := false
		for time.Now().Before(pollDeadline) {
			pollBody := fmt.Sprintf(
				`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"query_telemetry","arguments":{"sql":"select (select count(*) from spans where name = 'desktopexporter.retention') as ret_spans, (select count(*) from spans where name = 'viewer.rpc initialize') as init_spans, (select count(*) from metric_records where name = 'desktopexporter.retention.duration') as ret_metrics"}}}`,
				pollID,
			)
			pollID++
			pst, _, pbody, perr := postMCP(ctx, client, baseURL, sid, "", pollBody)
			if perr == nil && pst == http.StatusOK {
				var rpcResp struct {
					Result struct {
						StructuredContent struct {
							Rows [][]any `json:"rows"`
						} `json:"structuredContent"`
					} `json:"result"`
				}
				if json.Unmarshal(pbody, &rpcResp) == nil && len(rpcResp.Result.StructuredContent.Rows) == 1 && len(rpcResp.Result.StructuredContent.Rows[0]) == 3 {
					r := rpcResp.Result.StructuredContent.Rows[0]
					if fmt.Sprint(r[0]) != "0" && fmt.Sprint(r[1]) != "0" && fmt.Sprint(r[2]) != "0" {
						committed = true
						break
					}
				}
			}
			time.Sleep(150 * time.Millisecond)
		}
		if !committed {
			cleanup()
			t.Fatalf("timed out waiting for self-export retention and RPC telemetry to commit")
		}
		cleanup()

		// Open Blood's DuckDB with unmodified Go otel-desktop-viewer and inspect stored self-telemetry!
		srv, err := startViewerServer(ctx, goBin, dbPath)
		if err != nil {
			t.Fatalf("open self-export db with go viewer: %v", err)
		}
		defer srv.stop()

		// 1. ZERO ingest self-spans (feedback loop suppressed!).
		ingSpanRes, err := srv.querySQL(ctx, `select count(*)::varchar from spans where name = 'desktopexporter.ingest'`, 10)
		if err != nil || len(ingSpanRes.Rows) != 1 || fmt.Sprint(ingSpanRes.Rows[0][0]) != "0" {
			t.Fatalf("expected 0 desktopexporter.ingest spans in SelfExport mode, got %v (err=%v)", ingSpanRes.Rows, err)
		}

		// 2. ZERO ingest duration metrics (feedback loop suppressed!).
		ingMetRes, err := srv.querySQL(ctx, `select count(*)::varchar from metric_records where name = 'desktopexporter.ingest.duration'`, 10)
		if err != nil || len(ingMetRes.Rows) != 1 || fmt.Sprint(ingMetRes.Rows[0][0]) != "0" {
			t.Fatalf("expected 0 desktopexporter.ingest.duration metrics in SelfExport mode, got %v (err=%v)", ingMetRes.Rows, err)
		}

		// 3. Stored self-telemetry spans include viewer.rpc, rpc.encode, and retention — bounded (no runaway growth!).
		spanRes, err := srv.querySQL(ctx, `select name, count(*)::varchar from spans where scope.name = 'github.com/CtrlSpice/otel-desktop-viewer/desktopexporter' group by name order by name`, 50)
		if err != nil {
			t.Fatalf("query self-telemetry spans: %v", err)
		}
		selfCounts := map[string]int64{}
		var totalSelfSpans int64
		for _, row := range spanRes.Rows {
			name := fmt.Sprint(row[0])
			var cnt int64
			_, _ = fmt.Sscan(fmt.Sprint(row[1]), &cnt)
			selfCounts[name] = cnt
			totalSelfSpans += cnt
		}
		t.Logf("SelfExport stored self-telemetry span counts: %+v", selfCounts)
		if selfCounts["viewer.rpc initialize"] == 0 || selfCounts["desktopexporter.rpc.encode"] == 0 {
			t.Errorf("expected viewer.rpc initialize and desktopexporter.rpc.encode spans in own DuckDB, got %+v", selfCounts)
		}
		if selfCounts["desktopexporter.retention"] == 0 {
			t.Errorf("expected desktopexporter.retention span in own DuckDB, got %+v", selfCounts)
		}
		if totalSelfSpans > 50 {
			t.Errorf("unexpectedly high self-telemetry span count (%d > 50) indicating possible feedback loop: %+v", totalSelfSpans, selfCounts)
		}

		// 4. Verify W3C traceparent trace_id survived into DuckDB.
		tpRes, err := srv.querySQL(ctx, `select count(*)::varchar from spans where name = 'viewer.rpc initialize' and replace(trace_id::varchar, '-', '') = '0102030405060708090a0b0c0d0e0f10'`, 10)
		if err != nil || len(tpRes.Rows) != 1 || fmt.Sprint(tpRes.Rows[0][0]) != "1" {
			t.Fatalf("expected W3C traceparent trace_id stored in DuckDB, got %v (err=%v)", tpRes.Rows, err)
		}

		// 5. Verify canonical RPC + retention histograms stored in metric_records.
		metRes, err := srv.querySQL(ctx, `select distinct name from metric_records where scope.name = 'github.com/CtrlSpice/otel-desktop-viewer/desktopexporter' order by name`, 50)
		if err != nil {
			t.Fatalf("query self-telemetry metrics: %v", err)
		}
		seenMetrics := map[string]bool{}
		for _, row := range metRes.Rows {
			seenMetrics[fmt.Sprint(row[0])] = true
		}
		t.Logf("SelfExport stored self-telemetry metric names: %+v", seenMetrics)
		for _, want := range []string{"desktopexporter.rpc.duration", "desktopexporter.rpc.response_bytes", "desktopexporter.retention.duration"} {
			if !seenMetrics[want] {
				t.Errorf("expected metric %q in own DuckDB, got %+v", want, seenMetrics)
			}
		}
	})

	t.Run("loopback_https_tls13_enforces_root_verification_fail_closed", func(t *testing.T) {
		var tlsConnAttempts atomic.Int64
		var httpReqs atomic.Int64

		tlsSrv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			httpReqs.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		tlsSrv.Config.ConnState = func(_ net.Conn, st http.ConnState) {
			if st == http.StateNew {
				tlsConnAttempts.Add(1)
			}
		}
		tlsSrv.TLS = &tls.Config{
			MinVersion: tls.VersionTLS13,
			MaxVersion: tls.VersionTLS13,
		}
		tlsSrv.StartTLS()
		defer tlsSrv.Close()

		dbPath := filepath.Join(outRoot, "tls13_loopback.duckdb")
		removeDBFiles(dbPath)
		cmd := exec.CommandContext(ctx, bloodBin,
			"--db", dbPath,
			"--listen", "127.0.0.1:0",
			"--ddl-dir", ddlDir,
			"--self-telemetry-endpoint", tlsSrv.URL,
		)
		baseURL, cleanup, err := startBloodProcess(cmd)
		if err != nil {
			t.Fatalf("start blood with loopback https endpoint %s: %v", tlsSrv.URL, err)
		}
		if err := waitForHTTP(ctx, baseURL+"/healthz", 15*time.Second); err != nil {
			cleanup()
			t.Fatalf("healthz under loopback https self-telemetry: %v", err)
		}

		client := &http.Client{Timeout: 10 * time.Second}
		st, sid, _, err := postMCP(ctx, client, baseURL, "", "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
		if err != nil || st != http.StatusOK || sid == "" {
			cleanup()
			t.Fatalf("initialize failed under loopback https self-telemetry: status=%d sid=%q err=%v", st, sid, err)
		}
		// Clean shutdown triggers final flush -> Blood dials https://127.0.0.1:<port> over TLS 1.3 via tls.awslc.
		cleanup()

		if tlsConnAttempts.Load() < 1 {
			t.Fatalf("expected Blood tls.awslc to dial loopback TLS 1.3 server %s at least once, got 0 attempts", tlsSrv.URL)
		}
		if httpReqs.Load() != 0 {
			t.Fatalf("expected Blood tls.awslc to reject untrusted self-signed cert fail-closed (0 HTTP requests), got %d", httpReqs.Load())
		}
	})
}
