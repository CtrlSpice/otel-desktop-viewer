//go:build blood_oracle

package oracle

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func copyFileStrict(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func runBloodCLI(ctx context.Context, bloodBin string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bloodBin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("blood cli %v failed: %w\nstderr: %s\nstdout: %s", args, err, stderr.String(), stdout.String())
	}
	return stdout.Bytes(), nil
}

func decodeJSONMap(t *testing.T, label string, raw []byte) map[string]any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		t.Fatalf("%s: decode JSON object failed: %v\nraw:\n%s", label, err, string(raw))
	}
	return m
}

func decodeJSONSlice(t *testing.T, label string, raw []byte) []any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var s []any
	if err := dec.Decode(&s); err != nil {
		t.Fatalf("%s: decode JSON array failed: %v\nraw:\n%s", label, err, string(raw))
	}
	return s
}

func asMap(t *testing.T, label string, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%s: expected JSON object, got %T (%v)", label, v, v)
	}
	return m
}

func asSlice(t *testing.T, label string, v any) []any {
	t.Helper()
	s, ok := v.([]any)
	if !ok {
		t.Fatalf("%s: expected JSON array, got %T (%v)", label, v, v)
	}
	return s
}

func asString(t *testing.T, label string, v any) string {
	t.Helper()
	s, ok := v.(string)
	if !ok {
		t.Fatalf("%s: expected JSON string, got %T (%v)", label, v, v)
	}
	return s
}

func asFloat(t *testing.T, label string, v any) float64 {
	t.Helper()
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			t.Fatalf("%s: parse json.Number %q: %v", label, x, err)
		}
		return f
	case float64:
		return x
	default:
		t.Fatalf("%s: expected JSON number, got %T (%v)", label, v, v)
		return 0
	}
}

func asInt64(t *testing.T, label string, v any) int64 {
	t.Helper()
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		f, err := x.Float64()
		if err != nil {
			t.Fatalf("%s: parse json.Number %q: %v", label, x, err)
		}
		return int64(f)
	case string:
		var n int64
		if _, err := fmt.Sscanf(x, "%d", &n); err != nil {
			t.Fatalf("%s: parse int string %q: %v", label, x, err)
		}
		return n
	default:
		t.Fatalf("%s: expected JSON integer, got %T (%v)", label, v, v)
		return 0
	}
}

func assertFloatClose(t *testing.T, label string, want, got, tol float64) {
	t.Helper()
	if math.Abs(want-got) > tol {
		t.Fatalf("%s: want %.9f, got %.9f (tol %.9f)", label, want, got, tol)
	}
}

func buildSubcommandOracleOTLPRequests() []otlpRequest {
	const (
		t0 = uint64(1_700_000_000_000_000_000)
		ms = uint64(1_000_000)
		m  = uint64(60_000_000_000)
	)
	tracePayload := fmt.Sprintf(`{
		"resourceSpans": [
			{
				"resource": {
					"attributes": [
						{"key": "service.name", "value": {"stringValue": "gateway"}},
						{"key": "service.namespace", "value": {"stringValue": "prod"}}
					]
				},
				"scopeSpans": [{
					"scope": {"name": "gw.tracer", "version": "1.0.0"},
					"spans": [
						{
							"traceId": "0123456789abcdef0123456789abcdef",
							"spanId": "0000000000000001",
							"name": "POST /checkout",
							"kind": 2,
							"startTimeUnixNano": "%d",
							"endTimeUnixNano": "%d",
							"attributes": [
								{"key": "http.method", "value": {"stringValue": "POST"}},
								{"key": "http.status_code", "value": {"intValue": "500"}},
								{"key": "flag.ok", "value": {"boolValue": true}},
								{"key": "latency.ratio", "value": {"doubleValue": 0.75}}
							],
							"events": [{
								"timeUnixNano": "%d",
								"name": "request.validated",
								"attributes": [{"key": "event.stage", "value": {"stringValue": "ingress"}}]
							}],
							"links": [{
								"traceId": "fedcba9876543210fedcba9876543210",
								"spanId": "00000000000000aa",
								"attributes": [{"key": "link.kind", "value": {"stringValue": "retry"}}]
							}],
							"status": {"code": 2, "message": "downstream failure"}
						},
						{
							"traceId": "0123456789abcdef0123456789abcdef",
							"spanId": "00000000000000aa",
							"parentSpanId": "0000000000000001",
							"name": "auth-check",
							"kind": 1,
							"startTimeUnixNano": "%d",
							"endTimeUnixNano": "%d",
							"attributes": [{"key": "http.method", "value": {"stringValue": "POST"}}],
							"status": {"code": 1}
						},
						{
							"traceId": "fedcba9876543210fedcba9876543210",
							"spanId": "00000000000000aa",
							"name": "GET /health",
							"kind": 2,
							"startTimeUnixNano": "%d",
							"endTimeUnixNano": "%d",
							"attributes": [{"key": "http.method", "value": {"stringValue": "GET"}}],
							"status": {"code": 1}
						}
					]
				}]
			},
			{
				"resource": {
					"attributes": [
						{"key": "service.name", "value": {"stringValue": "checkout"}},
						{"key": "service.namespace", "value": {"stringValue": "prod"}}
					]
				},
				"scopeSpans": [{
					"scope": {"name": "checkout.tracer", "version": "1.0.0"},
					"spans": [{
						"traceId": "0123456789abcdef0123456789abcdef",
						"spanId": "0000000000000002",
						"parentSpanId": "0000000000000001",
						"name": "charge-card",
						"kind": 2,
						"startTimeUnixNano": "%d",
						"endTimeUnixNano": "%d",
						"attributes": [{"key": "currency", "value": {"stringValue": "CAD"}}],
						"status": {"code": 1}
					}]
				}]
			},
			{
				"resource": {
					"attributes": [
						{"key": "service.name", "value": {"stringValue": "inventory"}},
						{"key": "service.namespace", "value": {"stringValue": "prod"}}
					]
				},
				"scopeSpans": [{
					"scope": {"name": "inv.tracer", "version": "1.0.0"},
					"spans": [{
						"traceId": "0123456789abcdef0123456789abcdef",
						"spanId": "0000000000000003",
						"parentSpanId": "0000000000000001",
						"name": "reserve-stock",
						"kind": 2,
						"startTimeUnixNano": "%d",
						"endTimeUnixNano": "%d",
						"attributes": [{"key": "sku", "value": {"stringValue": "sku-42"}}],
						"status": {"code": 2, "message": "stock miss"}
					}]
				}]
			},
			{
				"resource": {
					"attributes": [
						{"key": "service.name", "value": {"stringValue": "db"}},
						{"key": "service.namespace", "value": {"stringValue": "prod"}}
					]
				},
				"scopeSpans": [{
					"scope": {"name": "db.tracer", "version": "1.0.0"},
					"spans": [{
						"traceId": "0123456789abcdef0123456789abcdef",
						"spanId": "0000000000000004",
						"parentSpanId": "0000000000000002",
						"name": "INSERT charges",
						"kind": 3,
						"startTimeUnixNano": "%d",
						"endTimeUnixNano": "%d",
						"attributes": [{"key": "db.system", "value": {"stringValue": "duckdb"}}],
						"status": {"code": 1}
					}]
				}]
			}
		]
	}`,
		t0, t0+100*ms,
		t0+5*ms,
		t0+2*ms, t0+8*ms,
		t0+200*ms, t0+210*ms,
		t0+10*ms, t0+60*ms,
		t0+30*ms, t0+80*ms,
		t0+20*ms, t0+40*ms,
	)

	logsPayload := fmt.Sprintf(`{
		"resourceLogs": [
			{
				"resource": {
					"attributes": [
						{"key": "service.name", "value": {"stringValue": "gateway"}},
						{"key": "service.namespace", "value": {"stringValue": "prod"}}
					]
				},
				"scopeLogs": [{
					"scope": {"name": "gw.logger", "version": "1.0.0"},
					"logRecords": [{
						"timeUnixNano": "%d",
						"observedTimeUnixNano": "%d",
						"severityNumber": 9,
						"severityText": "INFO",
						"body": {"stringValue": "checkout started"},
						"attributes": [{"key": "http.method", "value": {"stringValue": "POST"}}],
						"traceId": "0123456789abcdef0123456789abcdef",
						"spanId": "0000000000000001",
						"eventName": "checkout.start"
					}]
				}]
			},
			{
				"resource": {
					"attributes": [
						{"key": "service.name", "value": {"stringValue": "inventory"}},
						{"key": "service.namespace", "value": {"stringValue": "prod"}}
					]
				},
				"scopeLogs": [{
					"scope": {"name": "inv.logger", "version": "1.0.0"},
					"logRecords": [{
						"timeUnixNano": "%d",
						"observedTimeUnixNano": "%d",
						"severityNumber": 17,
						"severityText": "ERROR",
						"body": {"stringValue": "stock miss for sku-42"},
						"attributes": [
							{"key": "sku", "value": {"stringValue": "sku-42"}},
							{"key": "attempt", "value": {"intValue": "2"}}
						],
						"traceId": "0123456789abcdef0123456789abcdef",
						"spanId": "0000000000000003",
						"eventName": "inventory.miss"
					}]
				}]
			}
		]
	}`,
		t0+1*ms, t0+2*ms,
		t0+45*ms, t0+46*ms,
	)

	metricsPayload := fmt.Sprintf(`{
		"resourceMetrics": [
			{
				"resource": {
					"attributes": [
						{"key": "service.name", "value": {"stringValue": "gateway"}},
						{"key": "service.namespace", "value": {"stringValue": "prod"}}
					]
				},
				"scopeMetrics": [{
					"scope": {"name": "gw.meter", "version": "1.0.0"},
					"metrics": [
						{
							"name": "http.server.requests",
							"description": "Total HTTP requests",
							"unit": "1",
							"sum": {
								"aggregationTemporality": 2,
								"isMonotonic": true,
								"dataPoints": [
									{
										"attributes": [{"key": "route", "value": {"stringValue": "/pay"}}, {"key": "status", "value": {"stringValue": "200"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"asInt": "10"
									},
									{
										"attributes": [{"key": "route", "value": {"stringValue": "/pay"}}, {"key": "status", "value": {"stringValue": "200"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"asInt": "25"
									},
									{
										"attributes": [{"key": "route", "value": {"stringValue": "/pay"}}, {"key": "status", "value": {"stringValue": "200"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"asInt": "55"
									},
									{
										"attributes": [{"key": "route", "value": {"stringValue": "/pay"}}, {"key": "status", "value": {"stringValue": "500"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"asInt": "2"
									},
									{
										"attributes": [{"key": "route", "value": {"stringValue": "/pay"}}, {"key": "status", "value": {"stringValue": "500"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"asInt": "8"
									},
									{
										"attributes": [{"key": "route", "value": {"stringValue": "/pay"}}, {"key": "status", "value": {"stringValue": "500"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"asInt": "12"
									}
								]
							}
						},
						{
							"name": "http.server.duration",
							"description": "HTTP request duration",
							"unit": "ms",
							"histogram": {
								"aggregationTemporality": 2,
								"dataPoints": [
									{
										"attributes": [{"key": "route", "value": {"stringValue": "/pay"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"count": "10",
										"sum": 250.0,
										"min": 5.0,
										"max": 80.0,
										"bucketCounts": ["2", "5", "2", "1"],
										"explicitBounds": [10.0, 50.0, 100.0]
									},
									{
										"attributes": [{"key": "route", "value": {"stringValue": "/pay"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"count": "25",
										"sum": 900.0,
										"min": 5.0,
										"max": 120.0,
										"bucketCounts": ["4", "10", "7", "4"],
										"explicitBounds": [10.0, 50.0, 100.0]
									},
									{
										"attributes": [{"key": "route", "value": {"stringValue": "/pay"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"count": "40",
										"sum": 1500.0,
										"min": 5.0,
										"max": 140.0,
										"bucketCounts": ["6", "16", "12", "6"],
										"explicitBounds": [10.0, 50.0, 100.0]
									}
								]
							}
						}
					]
				}]
			},
			{
				"resource": {
					"attributes": [
						{"key": "service.name", "value": {"stringValue": "checkout"}},
						{"key": "service.namespace", "value": {"stringValue": "prod"}}
					]
				},
				"scopeMetrics": [{
					"scope": {"name": "checkout.meter", "version": "1.0.0"},
					"metrics": [{
						"name": "cpu.utilization",
						"description": "CPU ratio",
						"unit": "1",
						"gauge": {
							"dataPoints": [
								{"attributes": [{"key": "core", "value": {"stringValue": "0"}}], "startTimeUnixNano": "%d", "timeUnixNano": "%d", "asDouble": 0.25},
								{"attributes": [{"key": "core", "value": {"stringValue": "0"}}], "startTimeUnixNano": "%d", "timeUnixNano": "%d", "asDouble": 0.85},
								{"attributes": [{"key": "core", "value": {"stringValue": "0"}}], "startTimeUnixNano": "%d", "timeUnixNano": "%d", "asDouble": 0.50}
							]
						}
					}]
				}]
			}
		]
	}`,
		t0, t0+1*m,
		t0, t0+2*m,
		t0, t0+3*m,
		t0, t0+1*m,
		t0, t0+2*m,
		t0, t0+3*m,
		t0, t0+1*m,
		t0, t0+2*m,
		t0, t0+3*m,
		t0, t0+1*m,
		t0, t0+2*m,
		t0, t0+3*m,
	)

	return []otlpRequest{
		{Signal: "traces", Name: "fixture/traces.json", ContentType: "application/json", Body: []byte(tracePayload)},
		{Signal: "logs", Name: "fixture/logs.json", ContentType: "application/json", Body: []byte(logsPayload)},
		{Signal: "metrics", Name: "fixture/metrics.json", ContentType: "application/json", Body: []byte(metricsPayload)},
	}
}

func writeHarborFixtureDir(t *testing.T, baseDir, jobID, model, agent, errMsg string) string {
	t.Helper()
	jobDir := filepath.Join(baseDir, jobID)
	t1 := filepath.Join(jobDir, "case-pass__t1")
	t2 := filepath.Join(jobDir, "case-fail__t1")
	for _, d := range []string{
		filepath.Join(t1, "agent"), filepath.Join(t1, "verifier"),
		filepath.Join(t2, "agent"), filepath.Join(t2, "verifier"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	cfg := fmt.Sprintf(`{"job_id": %q, "dataset_name": "cli-parity-bench", "agent": {"name": %q, "model_name": %q}}`, jobID, agent, model)
	if err := os.WriteFile(filepath.Join(jobDir, "config.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	// Trial 1: passes cleanly
	res1 := fmt.Sprintf(`{
		"id": "%s-t1",
		"task_name": "case-pass",
		"trial_name": "case-pass__t1",
		"started_at": "2026-05-01T10:00:00Z",
		"finished_at": "2026-05-01T10:00:04Z",
		"agent_info": {"name": %q, "model_info": {"name": %q}},
		"agent_result": {"n_input_tokens": 500, "n_output_tokens": 120, "cost_usd": 0.015, "output": "ok"}
	}`, jobID, agent, model)
	if err := os.WriteFile(filepath.Join(t1, "result.json"), []byte(res1), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(t1, "verifier", "reward.txt"), []byte("1.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	traj1 := fmt.Sprintf(`{
		"schema_version": "ATIF-v1.6",
		"trajectory_id": "%s-traj-1",
		"agent": {"name": %q, "model_name": %q},
		"steps": [
			{"step_id": 1, "source": "user", "message": "Solve case-pass"},
			{
				"step_id": 2,
				"timestamp": "2026-05-01T10:00:02Z",
				"source": "agent",
				"message": "Running check",
				"tool_calls": [{"tool_call_id": "call_ok", "function_name": "bash", "arguments": {"cmd": "echo ok"}}],
				"observation": {"results": [{"source_call_id": "call_ok", "content": "ok", "exit_code": 0}]}
			}
		]
	}`, jobID, agent, model)
	if err := os.WriteFile(filepath.Join(t1, "agent", "trajectory.json"), []byte(traj1), 0o600); err != nil {
		t.Fatal(err)
	}

	// Trial 2: fails with normalized error pattern on bash tool
	res2 := fmt.Sprintf(`{
		"id": "%s-t2",
		"task_name": "case-fail",
		"trial_name": "case-fail__t1",
		"started_at": "2026-05-01T10:01:00Z",
		"finished_at": "2026-05-01T10:01:06Z",
		"agent_info": {"name": %q, "model_info": {"name": %q}},
		"agent_result": {"n_input_tokens": 800, "n_output_tokens": 200, "cost_usd": 0.025, "output": "failed"}
	}`, jobID, agent, model)
	if err := os.WriteFile(filepath.Join(t2, "result.json"), []byte(res2), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(t2, "verifier", "reward.txt"), []byte("0.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	traj2 := fmt.Sprintf(`{
		"schema_version": "ATIF-v1.6",
		"trajectory_id": "%s-traj-2",
		"agent": {"name": %q, "model_name": %q},
		"steps": [
			{"step_id": 1, "source": "user", "message": "Solve case-fail"},
			{
				"step_id": 2,
				"timestamp": "2026-05-01T10:01:02Z",
				"source": "agent",
				"message": "Calling remote tool",
				"tool_calls": [{"tool_call_id": "call_err", "function_name": "bash", "arguments": {"cmd": "curl backend"}}],
				"observation": {"results": [{"source_call_id": "call_err", "content": %q, "exit_code": 1, "is_error": true}]}
			}
		]
	}`, jobID, agent, model, errMsg)
	if err := os.WriteFile(filepath.Join(t2, "agent", "trajectory.json"), []byte(traj2), 0o600); err != nil {
		t.Fatal(err)
	}
	return jobDir
}

func runMcpStdioExchange(t *testing.T, ctx context.Context, bloodBin string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(ctx, bloodBin, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("mcp stdin pipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("mcp stdout pipe: %v", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start blood mcp %v: %v", args, err)
	}

	msgs := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"oracle","version":"1.0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"discover_telemetry","arguments":{"kind":"overview"}}}`,
	}
	go func() {
		for _, m := range msgs {
			_, _ = io.WriteString(stdin, m+"\n")
		}
		_ = stdin.Close()
	}()

	var responses []map[string]any
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		responses = append(responses, decodeJSONMap(t, "mcp stdio resp", []byte(line)))
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("blood mcp %v failed: %v\nstderr: %s", args, err, stderr.String())
	}
	if len(responses) != 3 {
		t.Fatalf("blood mcp %v: expected 3 responses (init, tools/list, tools/call), got %d\nstderr: %s", args, len(responses), stderr.String())
	}
	initRes := asMap(t, "mcp init result", responses[0]["result"])
	if asString(t, "protocolVersion", initRes["protocolVersion"]) != "2025-03-26" {
		t.Fatalf("unexpected protocolVersion: %v", initRes["protocolVersion"])
	}
	toolsRes := asMap(t, "mcp tools/list result", responses[1]["result"])
	if len(asSlice(t, "tools", toolsRes["tools"])) < 5 {
		t.Fatalf("expected >=5 MCP tools, got %v", toolsRes["tools"])
	}
	callRes := asMap(t, "mcp tools/call result", responses[2]["result"])
	scObj := asMap(t, "discover structuredContent", callRes["structuredContent"])
	counts := asMap(t, "discover counts", scObj["counts"])
	if asInt64(t, "discover spans", counts["spans"]) != 6 {
		t.Fatalf("mcp proxy discover spans: want 6, got %v", counts["spans"])
	}
}

func TestOracleCLISubcommandsAndProxyParity(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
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
	tmpDir := t.TempDir()

	// 1. Seed a shared fixture DuckDB via Go viewer on free ephemeral ports (never port 8000).
	seedDB := filepath.Join(tmpDir, "seed.duckdb")
	ports, err := getFreePorts(3)
	if err != nil {
		t.Fatalf("getFreePorts: %v", err)
	}
	httpPort, grpcPort, browserPort := ports[0], ports[1], ports[2]
	seedCmd := exec.CommandContext(ctx, goBin,
		"--host", "127.0.0.1",
		"--http", fmt.Sprintf("%d", httpPort),
		"--grpc", fmt.Sprintf("%d", grpcPort),
		"--browser-port", fmt.Sprintf("%d", browserPort),
		"--open-browser=false",
		"--db", seedDB,
		"--db-max-size", "0",
	)
	var seedOut bytes.Buffer
	seedCmd.Stdout = &seedOut
	seedCmd.Stderr = &seedOut
	if err := seedCmd.Start(); err != nil {
		t.Fatalf("start seed viewer: %v", err)
	}
	seedBrowser := fmt.Sprintf("http://127.0.0.1:%d", browserPort)
	seedOTLP := fmt.Sprintf("http://127.0.0.1:%d", httpPort)
	if err := waitForGoRPC(ctx, seedBrowser, 30*time.Second); err != nil {
		_ = stopGracefully(seedCmd)
		t.Fatalf("seed viewer startup failed: %v\n%s", err, seedOut.String())
	}

	httpClient := newPooledHTTPClient(2)
	defer httpClient.CloseIdleConnections()
	if err := sendOTLPRequests(ctx, httpClient, seedOTLP, "seed", buildSubcommandOracleOTLPRequests(), 1); err != nil {
		_ = stopGracefully(seedCmd)
		t.Fatalf("seed OTLP failed: %v", err)
	}

	harbor1 := writeHarborFixtureDir(
		t, tmpDir, "job-run-1", "openai/gpt-5", "codex",
		"2026-05-01T10:01:02Z dial tcp 10.0.0.5:8080 failed after 250ms req 018f0000-0000-7000-8000-000000000001 pid 12345",
	)
	harbor2 := writeHarborFixtureDir(
		t, tmpDir, "job-run-2", "anthropic/claude-sonnet-4", "claude-code",
		"2026-06-09T14:22:33Z dial tcp 192.168.1.9:9090 failed after 99ms req ffffffff-ffff-4fff-8fff-ffffffffffff pid 54321",
	)
	for _, hdir := range []string{harbor1, harbor2} {
		icmd := exec.CommandContext(ctx, goBin, "import", "--endpoint", seedBrowser, hdir)
		if out, err := icmd.CombinedOutput(); err != nil {
			_ = stopGracefully(seedCmd)
			t.Fatalf("seed eval import %s failed: %v\n%s", hdir, err, string(out))
		}
	}
	if err := stopGracefully(seedCmd); err != nil {
		t.Logf("seed viewer shutdown note: %v", err)
	}

	// 2. Clone the seeded DuckDB into 3 isolated copies:
	//    - goDB: served by Go viewer (oracle reference)
	//    - bloodDirectDB: read directly by Blood CLI `--db`
	//    - bloodLockedDB: held locked by a running Blood `serve` process for `--endpoint` AND auto-fallback proxy tests
	goDB := filepath.Join(tmpDir, "go_oracle.duckdb")
	bloodDirectDB := filepath.Join(tmpDir, "blood_direct.duckdb")
	bloodLockedDB := filepath.Join(tmpDir, "blood_locked.duckdb")
	for _, dst := range []string{goDB, bloodDirectDB, bloodLockedDB} {
		if err := copyFileStrict(seedDB, dst); err != nil {
			t.Fatalf("copy seed db to %s: %v", dst, err)
		}
	}

	goSrv, err := startViewerServer(ctx, goBin, goDB)
	if err != nil {
		t.Fatalf("start Go oracle viewer: %v", err)
	}
	defer goSrv.stop()

	bloodSrvCmd := exec.CommandContext(ctx, bloodBin, "serve",
		"--db", bloodLockedDB,
		"--listen", "127.0.0.1:0",
		"--ddl-dir", ddlDir,
	)
	bloodEndpoint, stopBloodSrv, err := startBloodProcess(bloodSrvCmd)
	if err != nil {
		t.Fatalf("start Blood live server: %v", err)
	}
	defer stopBloodSrv()
	if err := waitForHTTP(ctx, bloodEndpoint+"/healthz", 15*time.Second); err != nil {
		t.Fatalf("blood /healthz failed: %v", err)
	}

	// Discover seeded UUIDs (logRef, metricRefs, seriesRef, eval runIDs, stepID, gateway serviceIdentity) via Go SQL.
	qOne := func(sql string) string {
		res, err := goSrv.querySQL(ctx, sql, 1)
		if err != nil || len(res.Rows) == 0 || len(res.Rows[0]) == 0 {
			t.Fatalf("seed lookup %q failed: err=%v rows=%v", sql, err, res.Rows)
		}
		return fmt.Sprintf("%v", res.Rows[0][0])
	}
	logRef := qOne("select id::varchar from logs where event_name = 'inventory.miss' limit 1")
	sumMetricRef := qOne("select id::varchar from metrics where name = 'http.server.requests' limit 1")
	sumSeriesRef := qOne("select series_id::varchar from metric_points where metric_id = '" + sumMetricRef + "'::uuid order by series_id asc limit 1")
	histMetricRef := qOne("select id::varchar from metrics where name = 'http.server.duration' limit 1")
	run1ID := qOne("select id::varchar from eval_experiments where model = 'openai/gpt-5' limit 1")
	run2ID := qOne("select id::varchar from eval_experiments where model = 'anthropic/claude-sonnet-4' limit 1")
	failStepID := qOne("select id::varchar from eval_step_rows where experiment_id = '" + run1ID + "'::uuid and lower(coalesce(kind,'')) = 'tool' and (error_message is not null and trim(error_message) <> '') limit 1")
	gatewayIdentity := qOne("select ref from search_services where name = 'gateway' limit 1")

	// Helper running the same subcommand across all 3 Blood modes:
	//   1) direct `--db bloodDirectDB`
	//   2) explicit `--endpoint bloodEndpoint`
	//   3) automatic locked-DB sidecar fallback `--db bloodLockedDB` (NO `--endpoint`!)
	type bloodTriplet struct {
		Direct   []byte
		Endpoint []byte
		AutoLock []byte
	}
	runBloodAllModes := func(t *testing.T, subcmd string, tailArgs ...string) bloodTriplet {
		t.Helper()
		directArgs := append([]string{subcmd, "--db", bloodDirectDB, "--ddl-dir", ddlDir}, tailArgs...)
		epArgs := append([]string{subcmd, "--endpoint", bloodEndpoint}, tailArgs...)
		lockArgs := append([]string{subcmd, "--db", bloodLockedDB, "--ddl-dir", ddlDir}, tailArgs...)
		dOut, err := runBloodCLI(ctx, bloodBin, directArgs...)
		if err != nil {
			t.Fatalf("[%s direct] %v", subcmd, err)
		}
		eOut, err := runBloodCLI(ctx, bloodBin, epArgs...)
		if err != nil {
			t.Fatalf("[%s --endpoint] %v", subcmd, err)
		}
		lOut, err := runBloodCLI(ctx, bloodBin, lockArgs...)
		if err != nil {
			t.Fatalf("[%s locked-DB auto-fallback] %v", subcmd, err)
		}
		return bloodTriplet{Direct: dOut, Endpoint: eOut, AutoLock: lOut}
	}

	// ---- 1. trace <trace-id> ----
	t.Run("trace", func(t *testing.T) {
		const traceID = "0123456789abcdef0123456789abcdef"
		goRaw, err := goSrv.runCLI(ctx, "trace", traceID, "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go trace: %v", err)
		}
		goObj := decodeJSONMap(t, "go trace", goRaw)
		goTrace := asMap(t, "go trace.trace", goObj["trace"])
		goSpans := asSlice(t, "go trace.spans", goObj["spans"])
		goLogs := asSlice(t, "go trace.logs", goObj["logs"])

		tri := runBloodAllModes(t, "trace", traceID, "--json")
		for mode, raw := range map[string][]byte{"direct": tri.Direct, "endpoint": tri.Endpoint, "autolock": tri.AutoLock} {
			blObj := decodeJSONMap(t, "blood trace "+mode, raw)
			blTrace := asMap(t, "bl trace.trace", blObj["trace"])
			if asString(t, "traceId", blTrace["traceId"]) != asString(t, "traceId", goTrace["traceId"]) ||
				asInt64(t, "spanCount", blTrace["spanCount"]) != asInt64(t, "spanCount", goTrace["spanCount"]) ||
				asInt64(t, "logCount", blTrace["logCount"]) != asInt64(t, "logCount", goTrace["logCount"]) ||
				asString(t, "durationNs", blTrace["durationNs"]) != asString(t, "durationNs", goTrace["durationNs"]) {
				t.Fatalf("trace summary mismatch (%s): go=%v blood=%v", mode, goTrace, blTrace)
			}
			blSpans := asSlice(t, "bl trace.spans", blObj["spans"])
			if len(blSpans) != len(goSpans) {
				t.Fatalf("trace spans len mismatch (%s): go=%d blood=%d", mode, len(goSpans), len(blSpans))
			}
			for i := range goSpans {
				gs := asMap(t, "go span", goSpans[i])
				bs := asMap(t, "bl span", blSpans[i])
				for _, k := range []string{"spanId", "service", "name", "statusCode", "startOffsetNs", "durationNs", "selfDurationNs"} {
					if fmt.Sprintf("%v", gs[k]) != fmt.Sprintf("%v", bs[k]) {
						t.Fatalf("trace span[%d].%s mismatch (%s): go=%v blood=%v", i, k, mode, gs[k], bs[k])
					}
				}
			}
			blLogs := asSlice(t, "bl trace.logs", blObj["logs"])
			if len(blLogs) != len(goLogs) {
				t.Fatalf("trace logs len mismatch (%s): go=%d blood=%d", mode, len(goLogs), len(blLogs))
			}
		}
		// Human formatting check
		humanOut, err := runBloodCLI(ctx, bloodBin, "trace", "--endpoint", bloodEndpoint, traceID)
		if err != nil || !strings.Contains(string(humanOut), "SPANS") || !strings.Contains(string(humanOut), "TRACE LOGS") {
			t.Fatalf("blood trace human output unexpected: err=%v out=%s", err, string(humanOut))
		}
	})

	// ---- 2. span (found, ambiguous, disambiguated, notFound) ----
	t.Run("span", func(t *testing.T) {
		const traceID = "0123456789abcdef0123456789abcdef"
		// 2a. Found (unique span with correlated log)
		goFoundRaw, err := goSrv.runCLI(ctx, "span", "0000000000000003", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go span found: %v", err)
		}
		goFound := decodeJSONMap(t, "go span found", goFoundRaw)
		tri := runBloodAllModes(t, "span", "0000000000000003", "--json")
		for mode, raw := range map[string][]byte{"direct": tri.Direct, "endpoint": tri.Endpoint, "autolock": tri.AutoLock} {
			bl := decodeJSONMap(t, "bl span found "+mode, raw)
			if asString(t, "status", bl["status"]) != "found" {
				t.Fatalf("span found status (%s): got %v", mode, bl["status"])
			}
			gsp := asMap(t, "go span", goFound["span"])
			bsp := asMap(t, "bl span", bl["span"])
			for _, k := range []string{"traceId", "spanId", "name", "kind", "statusCode", "statusMessage", "startTime", "endTime"} {
				if fmt.Sprintf("%v", gsp[k]) != fmt.Sprintf("%v", bsp[k]) {
					t.Fatalf("span.%s mismatch (%s): go=%v bl=%v", k, mode, gsp[k], bsp[k])
				}
			}
			if len(asSlice(t, "bl span logs", bl["logs"])) != len(asSlice(t, "go span logs", goFound["logs"])) {
				t.Fatalf("span correlated logs len mismatch (%s)", mode)
			}
		}

		// 2b. Ambiguous standalone span ID
		goAmbRaw, err := goSrv.runCLI(ctx, "span", "00000000000000aa", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go span ambiguous: %v", err)
		}
		goAmb := decodeJSONMap(t, "go span amb", goAmbRaw)
		triAmb := runBloodAllModes(t, "span", "00000000000000aa", "--json")
		for mode, raw := range map[string][]byte{"direct": triAmb.Direct, "endpoint": triAmb.Endpoint, "autolock": triAmb.AutoLock} {
			bl := decodeJSONMap(t, "bl span amb "+mode, raw)
			if asString(t, "status", bl["status"]) != asString(t, "status", goAmb["status"]) ||
				asInt64(t, "matchCount", bl["matchCount"]) != asInt64(t, "matchCount", goAmb["matchCount"]) {
				t.Fatalf("span ambiguous mismatch (%s): go=%v bl=%v", mode, goAmb, bl)
			}
		}

		// 2c. Disambiguated `<trace-id> <span-id>`
		triDis := runBloodAllModes(t, "span", traceID, "00000000000000aa", "--json")
		blDis := decodeJSONMap(t, "bl span disamb", triDis.Endpoint)
		if asString(t, "status", blDis["status"]) != "found" || asString(t, "traceId", blDis["traceId"]) != traceID {
			t.Fatalf("span disambiguated failed: %v", blDis)
		}

		// 2d. NotFound
		triNF := runBloodAllModes(t, "span", "ffffffffffffffff", "--json")
		blNF := decodeJSONMap(t, "bl span nf", triNF.Endpoint)
		if asString(t, "status", blNF["status"]) != "notFound" {
			t.Fatalf("span notFound expected status=notFound, got %v", blNF)
		}
	})

	// ---- 3. log <log-ref> ----
	t.Run("log", func(t *testing.T) {
		goRaw, err := goSrv.runCLI(ctx, "log", logRef, "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go log: %v", err)
		}
		goObj := decodeJSONMap(t, "go log", goRaw)
		tri := runBloodAllModes(t, "log", logRef, "--json")
		for mode, raw := range map[string][]byte{"direct": tri.Direct, "endpoint": tri.Endpoint, "autolock": tri.AutoLock} {
			blObj := decodeJSONMap(t, "bl log "+mode, raw)
			for _, k := range []string{"logRef", "timestamp", "observedTimestamp", "traceId", "spanId", "severityText", "severityNumber", "eventName"} {
				if fmt.Sprintf("%v", goObj[k]) != fmt.Sprintf("%v", blObj[k]) {
					t.Fatalf("log.%s mismatch (%s): go=%v bl=%v", k, mode, goObj[k], blObj[k])
				}
			}
			gb := asMap(t, "go body", goObj["body"])
			bb := asMap(t, "bl body", blObj["body"])
			if gb["kind"] != bb["kind"] || gb["value"] != bb["value"] {
				t.Fatalf("log.body mismatch (%s): go=%v bl=%v", mode, gb, bb)
			}
		}
	})

	// ---- 4. metric (--metadata, --series, --step/PEAKS, --where, --by, Histogram quantiles) ----
	t.Run("metric", func(t *testing.T) {
		// 4a. --metadata
		goMetaRaw, err := goSrv.runCLI(ctx, "metric", sumMetricRef, "--metadata", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go metric --metadata: %v", err)
		}
		goMeta := decodeJSONMap(t, "go metric meta", goMetaRaw)
		triMeta := runBloodAllModes(t, "metric", sumMetricRef, "--metadata", "--json")
		for mode, raw := range map[string][]byte{"direct": triMeta.Direct, "endpoint": triMeta.Endpoint, "autolock": triMeta.AutoLock} {
			blMeta := decodeJSONMap(t, "bl metric meta "+mode, raw)
			for _, k := range []string{"metricRef", "name", "description", "unit", "metricType", "isMonotonic"} {
				if fmt.Sprintf("%v", goMeta[k]) != fmt.Sprintf("%v", blMeta[k]) {
					t.Fatalf("metric --metadata.%s mismatch (%s): go=%v bl=%v", k, mode, goMeta[k], blMeta[k])
				}
			}
			if len(asSlice(t, "bl series", blMeta["series"])) != len(asSlice(t, "go series", goMeta["series"])) {
				t.Fatalf("metric --metadata series count mismatch (%s)", mode)
			}
		}

		// 4b. --series raw datapoints
		goSerRaw, err := goSrv.runCLI(ctx, "metric", sumMetricRef, "--series", sumSeriesRef, "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go metric --series: %v", err)
		}
		goSer := decodeJSONMap(t, "go metric series", goSerRaw)
		triSer := runBloodAllModes(t, "metric", sumMetricRef, "--series", sumSeriesRef, "--json")
		blSer := decodeJSONMap(t, "bl metric series", triSer.Endpoint)
		if len(asSlice(t, "bl dps", blSer["datapoints"])) != len(asSlice(t, "go dps", goSer["datapoints"])) {
			t.Fatalf("metric --series datapoints count mismatch: go=%d bl=%d", len(asSlice(t, "go dps", goSer["datapoints"])), len(asSlice(t, "bl dps", blSer["datapoints"])))
		}

		// 4c. Computed Sum view with bounded --step 1m + PEAKS (human & JSON), plus --all-time --step rejection parity
		if _, err := goSrv.runCLI(ctx, "metric", "http.server.requests", "--all-time", "--step", "1m", "--endpoint", goSrv.endpoint, "--json"); err == nil {
			t.Fatalf("expected Go to reject --all-time --step 1m")
		}
		if _, err := runBloodCLI(ctx, bloodBin, "metric", "--endpoint", bloodEndpoint, "http.server.requests", "--all-time", "--step", "1m", "--json"); err == nil {
			t.Fatalf("expected Blood to reject --all-time --step 1m")
		}
		goStepRaw, err := goSrv.runCLI(ctx, "metric", "http.server.requests", "--anchor", "latest", "--since", "5m", "--step", "1m", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go metric --step 1m: %v", err)
		}
		goStep := decodeJSONMap(t, "go metric step", goStepRaw)
		triStep := runBloodAllModes(t, "metric", "http.server.requests", "--anchor", "latest", "--since", "5m", "--step", "1m", "--json")
		for mode, raw := range map[string][]byte{"direct": triStep.Direct, "endpoint": triStep.Endpoint, "autolock": triStep.AutoLock} {
			blStep := decodeJSONMap(t, "bl metric step "+mode, raw)
			if asString(t, "name", blStep["name"]) != "http.server.requests" ||
				len(asSlice(t, "timeseries", blStep["timeseries"])) != len(asSlice(t, "go timeseries", goStep["timeseries"])) {
				t.Fatalf("metric --step mismatch (%s): go=%v bl=%v", mode, goStep, blStep)
			}
			blAgg := asMap(t, "scalarAggregate", blStep["scalarAggregate"])
			if len(asSlice(t, "scalarAggregate.all", blAgg["all"])) < 2 {
				t.Fatalf("metric --step expected multi-bucket scalarAggregate (%s): %v", mode, blAgg)
			}
		}
		humanPeaks, err := runBloodCLI(ctx, bloodBin, "metric", "--endpoint", bloodEndpoint, "http.server.requests", "--anchor", "latest", "--since", "5m", "--step", "1m")
		if err != nil || !strings.Contains(string(humanPeaks), "PEAKS") {
			t.Fatalf("blood metric --step 1m human output missing PEAKS: err=%v\n%s", err, string(humanPeaks))
		}

		// 4d. --where & --by
		goByRaw, err := goSrv.runCLI(ctx, "metric", "http.server.requests", "--all-time", "--by", "status", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go metric --by status: %v", err)
		}
		goBy := decodeJSONMap(t, "go metric --by", goByRaw)
		triBy := runBloodAllModes(t, "metric", "http.server.requests", "--all-time", "--by", "status", "--json")
		blBy := decodeJSONMap(t, "bl metric --by", triBy.Endpoint)
		if len(asSlice(t, "bl groups", blBy["groups"])) != len(asSlice(t, "go groups", goBy["groups"])) {
			t.Fatalf("metric --by status group count mismatch: go=%v bl=%v", goBy, blBy)
		}

		// 4e. Histogram with --quantiles 0.5,0.95 --buckets 3
		goHistRaw, err := goSrv.runCLI(ctx, "metric", histMetricRef, "--all-time", "--quantiles", "0.5,0.95", "--buckets", "3", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go histogram metric: %v", err)
		}
		goHist := decodeJSONMap(t, "go hist", goHistRaw)
		triHist := runBloodAllModes(t, "metric", histMetricRef, "--all-time", "--quantiles", "0.5,0.95", "--buckets", "3", "--json")
		blHist := decodeJSONMap(t, "bl hist", triHist.Endpoint)
		goHBuckets := asSlice(t, "go hist agg", goHist["aggregate"])
		blHBuckets := asSlice(t, "bl hist agg", blHist["aggregate"])
		if len(blHBuckets) == 0 || len(goHBuckets) == 0 {
			t.Fatalf("expected non-empty histogram aggregate buckets: go=%v bl=%v", goHBuckets, blHBuckets)
		}
	})

	// ---- 5. eval, evals overview, evals errors ----
	t.Run("eval_and_evals", func(t *testing.T) {
		// 5a. eval <run1>
		goRunRaw, err := goSrv.runCLI(ctx, "eval", run1ID, "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go eval run1: %v", err)
		}
		goRun := asMap(t, "go eval.run", decodeJSONMap(t, "go eval", goRunRaw)["run"])
		triRun := runBloodAllModes(t, "eval", run1ID, "--json")
		for mode, raw := range map[string][]byte{"direct": triRun.Direct, "endpoint": triRun.Endpoint, "autolock": triRun.AutoLock} {
			blRun := asMap(t, "bl eval.run "+mode, decodeJSONMap(t, "bl eval "+mode, raw)["run"])
			for _, k := range []string{"id", "evaluation", "model", "caseCount", "resultCount", "passedCount", "failedCount"} {
				if fmt.Sprintf("%v", goRun[k]) != fmt.Sprintf("%v", blRun[k]) {
					t.Fatalf("eval.run.%s mismatch (%s): go=%v bl=%v", k, mode, goRun[k], blRun[k])
				}
			}
			assertFloatClose(t, "eval.run.passAt1 "+mode, asFloat(t, "go passAt1", goRun["passAt1"]), asFloat(t, "bl passAt1", blRun["passAt1"]), 1e-9)
		}

		// 5b. eval <run1> <run2> comparison
		triCmp := runBloodAllModes(t, "eval", run1ID, run2ID, "--json")
		blCmp := decodeJSONSlice(t, "bl eval compare", triCmp.Endpoint)
		if len(blCmp) != 2 {
			t.Fatalf("eval compare expected 2 runs, got %d", len(blCmp))
		}

		// 5c. eval <run1> --case case-fail
		triCase := runBloodAllModes(t, "eval", run1ID, "--case", "case-fail", "--json")
		blCase := decodeJSONMap(t, "bl eval --case", triCase.Endpoint)
		if asString(t, "case sourceCaseID", asMap(t, "case", blCase["case"])["sourceCaseID"]) != "case-fail" {
			t.Fatalf("eval --case mismatch: %v", blCase)
		}

		// 5d. eval <run1> --step <failStepID>
		goStepRaw, err := goSrv.runCLI(ctx, "eval", run1ID, "--step", failStepID, "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go eval --step: %v", err)
		}
		goStep := decodeJSONMap(t, "go eval step", goStepRaw)
		triStep := runBloodAllModes(t, "eval", run1ID, "--step", failStepID, "--json")
		blStep := decodeJSONMap(t, "bl eval step", triStep.Endpoint)
		if asString(t, "step status", blStep["status"]) != asString(t, "go step status", goStep["status"]) {
			t.Fatalf("eval --step status mismatch: go=%v bl=%v", goStep, blStep)
		}

		// 5e. evals overview (summary + hardest cases + --case outcomes)
		goOvRaw, err := goSrv.runCLI(ctx, "evals", "overview", "--all-time", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go evals overview: %v", err)
		}
		goOv := decodeJSONMap(t, "go evals overview", goOvRaw)
		goSum := asMap(t, "go overview summary", goOv["summary"])
		triOv := runBloodAllModes(t, "evals", "overview", "--all-time", "--json")
		for mode, raw := range map[string][]byte{"direct": triOv.Direct, "endpoint": triOv.Endpoint, "autolock": triOv.AutoLock} {
			blOv := decodeJSONMap(t, "bl evals overview "+mode, raw)
			blSum := asMap(t, "bl overview summary", blOv["summary"])
			for _, k := range []string{"runCount", "modelCount", "distinctCaseCount", "totalResultCount"} {
				if asInt64(t, "go "+k, goSum[k]) != asInt64(t, "bl "+k, blSum[k]) {
					t.Fatalf("evals overview.summary.%s mismatch (%s): go=%v bl=%v", k, mode, goSum[k], blSum[k])
				}
			}
			assertFloatClose(t, "overview meanPassAt1 "+mode, asFloat(t, "go meanPassAt1", goSum["meanPassAt1"]), asFloat(t, "bl meanPassAt1", blSum["meanPassAt1"]), 1e-9)
			assertFloatClose(t, "overview meanPassPowK "+mode, asFloat(t, "go meanPassPowK", goSum["meanPassPowK"]), asFloat(t, "bl meanPassPowK", blSum["meanPassPowK"]), 1e-9)
			if len(asSlice(t, "bl overview cases", blOv["cases"])) != len(asSlice(t, "go overview cases", goOv["cases"])) {
				t.Fatalf("evals overview cases count mismatch (%s)", mode)
			}
		}

		// 5f. evals overview --case case-fail
		goCOvRaw, err := goSrv.runCLI(ctx, "evals", "overview", "--all-time", "--case", "case-fail", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go evals overview --case: %v", err)
		}
		goCOv := decodeJSONMap(t, "go evals overview --case", goCOvRaw)
		triCOv := runBloodAllModes(t, "evals", "overview", "--all-time", "--case", "case-fail", "--json")
		blCOv := decodeJSONMap(t, "bl evals overview --case", triCOv.Endpoint)
		if len(asSlice(t, "bl outcomes", blCOv["outcomes"])) != len(asSlice(t, "go outcomes", goCOv["outcomes"])) {
			t.Fatalf("evals overview --case outcomes mismatch: go=%v bl=%v", goCOv, blCOv)
		}

		// 5g. evals errors (validation parity + dataset-wide mode + explicit run1+run2 mode with matches)
		if _, err := goSrv.runCLI(ctx, "evals", "errors", run1ID, "--all-time", "--endpoint", goSrv.endpoint, "--json"); err == nil {
			t.Fatalf("expected Go to reject evals errors <run-id> --all-time")
		}
		if _, err := runBloodCLI(ctx, bloodBin, "evals", "errors", run1ID, "--all-time", "--endpoint", bloodEndpoint, "--json"); err == nil {
			t.Fatalf("expected Blood to reject evals errors <run-id> --all-time")
		}
		goDatasetErrRaw, err := goSrv.runCLI(ctx, "evals", "errors", "--all-time", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go evals errors --all-time: %v", err)
		}
		goDatasetErr := decodeJSONMap(t, "go evals errors --all-time", goDatasetErrRaw)
		triDatasetErr := runBloodAllModes(t, "evals", "errors", "--all-time", "--json")
		blDatasetErr := decodeJSONMap(t, "bl evals errors --all-time", triDatasetErr.Endpoint)
		if asInt64(t, "dataset totalFailingSteps", blDatasetErr["totalFailingSteps"]) != asInt64(t, "go dataset totalFailingSteps", goDatasetErr["totalFailingSteps"]) {
			t.Fatalf("evals errors --all-time totals mismatch: go=%v bl=%v", goDatasetErr, blDatasetErr)
		}

		goErrRaw, err := goSrv.runCLI(ctx, "evals", "errors", run1ID, run2ID, "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go evals errors: %v", err)
		}
		goErr := decodeJSONMap(t, "go evals errors", goErrRaw)
		triErr := runBloodAllModes(t, "evals", "errors", run1ID, run2ID, "--json")
		for mode, raw := range map[string][]byte{"direct": triErr.Direct, "endpoint": triErr.Endpoint, "autolock": triErr.AutoLock} {
			blErr := decodeJSONMap(t, "bl evals errors "+mode, raw)
			if asInt64(t, "totalFailingSteps", blErr["totalFailingSteps"]) != asInt64(t, "go totalFailingSteps", goErr["totalFailingSteps"]) ||
				asInt64(t, "totalAffectedCases", blErr["totalAffectedCases"]) != asInt64(t, "go totalAffectedCases", goErr["totalAffectedCases"]) {
				t.Fatalf("evals errors totals mismatch (%s): go=%v bl=%v", mode, goErr, blErr)
			}
			goPats := asSlice(t, "go errorPatterns", goErr["errorPatterns"])
			blPats := asSlice(t, "bl errorPatterns", blErr["errorPatterns"])
			if len(goPats) != len(blPats) || len(blPats) == 0 {
				t.Fatalf("evals errors pattern count mismatch (%s): go=%d bl=%d", mode, len(goPats), len(blPats))
			}
			gp0 := asMap(t, "go pat[0]", goPats[0])
			bp0 := asMap(t, "bl pat[0]", blPats[0])
			for _, k := range []string{"patternKey", "normalizedPattern", "displayPattern", "stepCount", "runCount"} {
				if fmt.Sprintf("%v", gp0[k]) != fmt.Sprintf("%v", bp0[k]) {
					t.Fatalf("evals errors pattern[0].%s mismatch (%s): go=%v bl=%v", k, mode, gp0[k], bp0[k])
				}
			}
			if len(asSlice(t, "bl matches", blErr["matches"])) != len(asSlice(t, "go matches", goErr["matches"])) {
				t.Fatalf("evals errors matches len mismatch (%s)", mode)
			}
		}
	})

	// ---- 6. attributes keys & attributes values ----
	t.Run("attributes", func(t *testing.T) {
		goKeysRaw, err := goSrv.runCLI(ctx, "attributes", "keys", "--signal", "traces", "--owner-type", "span", "--all-time", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go attributes keys: %v", err)
		}
		goKeys := asSlice(t, "go keys", decodeJSONMap(t, "go attr keys", goKeysRaw)["keys"])
		triKeys := runBloodAllModes(t, "attributes", "keys", "--signal", "traces", "--owner-type", "span", "--all-time", "--json")
		for mode, raw := range map[string][]byte{"direct": triKeys.Direct, "endpoint": triKeys.Endpoint, "autolock": triKeys.AutoLock} {
			blKeys := asSlice(t, "bl keys "+mode, decodeJSONMap(t, "bl attr keys "+mode, raw)["keys"])
			if len(blKeys) != len(goKeys) {
				t.Fatalf("attributes keys len mismatch (%s): go=%d bl=%d\ngo=%v\nbl=%v", mode, len(goKeys), len(blKeys), goKeys, blKeys)
			}
			for i := range goKeys {
				gk := asMap(t, "go key", goKeys[i])
				bk := asMap(t, "bl key", blKeys[i])
				if gk["key"] != bk["key"] || gk["kind"] != bk["kind"] {
					t.Fatalf("attributes keys[%d] mismatch (%s): go=%v bl=%v", i, mode, gk, bk)
				}
			}
		}

		goValsRaw, err := goSrv.runCLI(ctx, "attributes", "values", "http.method", "--signal", "traces", "--all-time", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go attributes values: %v", err)
		}
		goVals := asSlice(t, "go values", decodeJSONMap(t, "go attr vals", goValsRaw)["values"])
		triVals := runBloodAllModes(t, "attributes", "values", "http.method", "--signal", "traces", "--all-time", "--json")
		for mode, raw := range map[string][]byte{"direct": triVals.Direct, "endpoint": triVals.Endpoint, "autolock": triVals.AutoLock} {
			blVals := asSlice(t, "bl values "+mode, decodeJSONMap(t, "bl attr vals "+mode, raw)["values"])
			if len(blVals) != len(goVals) {
				t.Fatalf("attributes values len mismatch (%s): go=%d bl=%d", mode, len(goVals), len(blVals))
			}
			for i := range goVals {
				gv := asMap(t, "go val", goVals[i])
				bv := asMap(t, "bl val", blVals[i])
				if asInt64(t, "count", bv["count"]) != asInt64(t, "go count", gv["count"]) ||
					asInt64(t, "denom", bv["denominator"]) != asInt64(t, "go denom", gv["denominator"]) {
					t.Fatalf("attributes values[%d] count mismatch (%s): go=%v bl=%v", i, mode, gv, bv)
				}
				assertFloatClose(t, "relativeFrequency "+mode, asFloat(t, "go rf", gv["relativeFrequency"]), asFloat(t, "bl rf", bv["relativeFrequency"]), 1e-9)
			}
		}
	})

	// ---- 7. services & services connections ----
	t.Run("services_and_connections", func(t *testing.T) {
		goSvcRaw, err := goSrv.runCLI(ctx, "services", "--all-time", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go services: %v", err)
		}
		goSvcs := asSlice(t, "go services", decodeJSONMap(t, "go services", goSvcRaw)["services"])
		triSvc := runBloodAllModes(t, "services", "--all-time", "--json")
		for mode, raw := range map[string][]byte{"direct": triSvc.Direct, "endpoint": triSvc.Endpoint, "autolock": triSvc.AutoLock} {
			blSvcs := asSlice(t, "bl services "+mode, decodeJSONMap(t, "bl services "+mode, raw)["services"])
			if len(blSvcs) != len(goSvcs) {
				t.Fatalf("services count mismatch (%s): go=%d bl=%d", mode, len(goSvcs), len(blSvcs))
			}
			for i := range goSvcs {
				gs := asMap(t, "go svc", goSvcs[i])
				bs := asMap(t, "bl svc", blSvcs[i])
				for _, k := range []string{"serviceIdentity", "serviceNamespace", "serviceName", "traceCount", "spanCount", "errorSpanCount", "logCount", "errorLogCount", "metricCount", "dataPointCount"} {
					if fmt.Sprintf("%v", gs[k]) != fmt.Sprintf("%v", bs[k]) {
						t.Fatalf("services[%d].%s mismatch (%s): go=%v bl=%v", i, k, mode, gs[k], bs[k])
					}
				}
			}
		}

		goConnRaw, err := goSrv.runCLI(ctx, "services", "connections", gatewayIdentity, "--all-time", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go services connections: %v", err)
		}
		goConns := asSlice(t, "go connections", decodeJSONMap(t, "go conns", goConnRaw)["connections"])
		triConn := runBloodAllModes(t, "services", "connections", gatewayIdentity, "--all-time", "--json")
		for mode, raw := range map[string][]byte{"direct": triConn.Direct, "endpoint": triConn.Endpoint, "autolock": triConn.AutoLock} {
			blConns := asSlice(t, "bl conns "+mode, decodeJSONMap(t, "bl conns "+mode, raw)["connections"])
			if len(blConns) != len(goConns) || len(blConns) == 0 {
				t.Fatalf("services connections len mismatch (%s): go=%d bl=%d", mode, len(goConns), len(blConns))
			}
			for i := range goConns {
				gc := asMap(t, "go conn", goConns[i])
				bc := asMap(t, "bl conn", blConns[i])
				if asString(t, "go src", asMap(t, "src", gc["source"])["serviceIdentity"]) != asString(t, "bl src", asMap(t, "src", bc["source"])["serviceIdentity"]) ||
					asString(t, "go dst", asMap(t, "dst", gc["target"])["serviceIdentity"]) != asString(t, "bl dst", asMap(t, "dst", bc["target"])["serviceIdentity"]) ||
					asInt64(t, "spanCount", bc["spanCount"]) != asInt64(t, "go spanCount", gc["spanCount"]) ||
					asInt64(t, "errorSpanCount", bc["errorSpanCount"]) != asInt64(t, "go errorSpanCount", gc["errorSpanCount"]) {
					t.Fatalf("services connections[%d] mismatch (%s): go=%v bl=%v", i, mode, gc, bc)
				}
			}
		}
	})

	// ---- 8. stats ----
	t.Run("stats", func(t *testing.T) {
		goRaw, err := goSrv.runCLI(ctx, "stats", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go stats: %v", err)
		}
		goObj := decodeJSONMap(t, "go stats", goRaw)
		tri := runBloodAllModes(t, "stats", "--json")
		for mode, raw := range map[string][]byte{"direct": tri.Direct, "endpoint": tri.Endpoint, "autolock": tri.AutoLock} {
			blObj := decodeJSONMap(t, "bl stats "+mode, raw)
			for _, section := range []string{"traces", "logs", "metrics", "evals"} {
				gs := asMap(t, "go stats."+section, goObj[section])
				bs := asMap(t, "bl stats."+section, blObj[section])
				for k, gv := range gs {
					if fmt.Sprintf("%v", gv) != fmt.Sprintf("%v", bs[k]) {
						t.Fatalf("stats.%s.%s mismatch (%s): go=%v bl=%v", section, k, mode, gv, bs[k])
					}
				}
			}
		}
	})

	// ---- 9. export trace | span | log | metric (OTLP JSON) ----
	t.Run("export_otlp_json", func(t *testing.T) {
		const traceID = "0123456789abcdef0123456789abcdef"

		// 9a. export trace
		goTrRaw, err := goSrv.runCLI(ctx, "export", "trace", traceID, "--endpoint", goSrv.endpoint)
		if err != nil {
			t.Fatalf("go export trace: %v", err)
		}
		goTr := decodeJSONMap(t, "go export trace", goTrRaw)
		triTr := runBloodAllModes(t, "export", "trace", traceID)
		for mode, raw := range map[string][]byte{"direct": triTr.Direct, "endpoint": triTr.Endpoint, "autolock": triTr.AutoLock} {
			blTr := decodeJSONMap(t, "bl export trace "+mode, raw)
			if len(asSlice(t, "bl resourceSpans", blTr["resourceSpans"])) != len(asSlice(t, "go resourceSpans", goTr["resourceSpans"])) {
				t.Fatalf("export trace resourceSpans mismatch (%s)", mode)
			}
		}

		// 9b. export span
		triSp := runBloodAllModes(t, "export", "span", traceID, "0000000000000003")
		for mode, raw := range map[string][]byte{"direct": triSp.Direct, "endpoint": triSp.Endpoint, "autolock": triSp.AutoLock} {
			blSp := decodeJSONMap(t, "bl export span "+mode, raw)
			rs := asSlice(t, "resourceSpans", blSp["resourceSpans"])
			if len(rs) != 1 {
				t.Fatalf("export span expected 1 resourceSpan (%s), got %d", mode, len(rs))
			}
			ss := asSlice(t, "scopeSpans", asMap(t, "rs[0]", rs[0])["scopeSpans"])
			spans := asSlice(t, "spans", asMap(t, "ss[0]", ss[0])["spans"])
			if len(spans) != 1 || asString(t, "spanId", asMap(t, "sp[0]", spans[0])["spanId"]) != "0000000000000003" {
				t.Fatalf("export span unexpected payload (%s): %v", mode, blSp)
			}
		}

		// 9c. export log
		goLgRaw, err := goSrv.runCLI(ctx, "export", "log", logRef, "--endpoint", goSrv.endpoint)
		if err != nil {
			t.Fatalf("go export log: %v", err)
		}
		goLg := decodeJSONMap(t, "go export log", goLgRaw)
		triLg := runBloodAllModes(t, "export", "log", logRef)
		for mode, raw := range map[string][]byte{"direct": triLg.Direct, "endpoint": triLg.Endpoint, "autolock": triLg.AutoLock} {
			blLg := decodeJSONMap(t, "bl export log "+mode, raw)
			if len(asSlice(t, "bl resourceLogs", blLg["resourceLogs"])) != len(asSlice(t, "go resourceLogs", goLg["resourceLogs"])) {
				t.Fatalf("export log resourceLogs mismatch (%s)", mode)
			}
		}

		// 9d. export metric
		goMtRaw, err := goSrv.runCLI(ctx, "export", "metric", sumMetricRef, "--endpoint", goSrv.endpoint)
		if err != nil {
			t.Fatalf("go export metric: %v", err)
		}
		goMt := decodeJSONMap(t, "go export metric", goMtRaw)
		triMt := runBloodAllModes(t, "export", "metric", sumMetricRef)
		for mode, raw := range map[string][]byte{"direct": triMt.Direct, "endpoint": triMt.Endpoint, "autolock": triMt.AutoLock} {
			blMt := decodeJSONMap(t, "bl export metric "+mode, raw)
			if len(asSlice(t, "bl resourceMetrics", blMt["resourceMetrics"])) != len(asSlice(t, "go resourceMetrics", goMt["resourceMetrics"])) {
				t.Fatalf("export metric resourceMetrics mismatch (%s)", mode)
			}
		}
	})

	// ---- 10. skills (exact parity with Go `skills`) ----
	t.Run("skills", func(t *testing.T) {
		goRaw, err := goSrv.runCLI(ctx, "skills")
		if err != nil {
			t.Fatalf("go skills: %v", err)
		}
		blRaw, err := runBloodCLI(ctx, bloodBin, "skills")
		if err != nil {
			t.Fatalf("blood skills: %v", err)
		}
		if strings.TrimSpace(string(goRaw)) != strings.TrimSpace(string(blRaw)) {
			t.Fatalf("skills output diverged from Go:\n--- go len=%d ---\n--- blood len=%d ---", len(goRaw), len(blRaw))
		}
	})

	// ---- 11. Running-viewer HTTP proxy for existing CLI read commands & `mcp` stdio ----
	t.Run("proxy_existing_reads_and_mcp_stdio", func(t *testing.T) {
		// Existing `status` and `query` over explicit --endpoint and automatic locked-DB fallback.
		for label, args := range map[string][]string{
			"status --endpoint": {"status", "--endpoint", bloodEndpoint},
			"status autolock":   {"status", "--db", bloodLockedDB, "--ddl-dir", ddlDir},
			"query --endpoint":  {"query", "--endpoint", bloodEndpoint, "--sql", "select count(*) from spans"},
			"query autolock":    {"query", "--db", bloodLockedDB, "--ddl-dir", ddlDir, "--sql", "select count(*) from spans"},
		} {
			out, err := runBloodCLI(ctx, bloodBin, args...)
			if err != nil {
				t.Fatalf("%s failed: %v", label, err)
			}
			_ = decodeJSONMap(t, label, out)
		}

		// `mcp` stdio proxied via explicit `--endpoint` AND via automatic locked-DB sidecar fallback!
		runMcpStdioExchange(t, ctx, bloodBin, "mcp", "--endpoint", bloodEndpoint)
		runMcpStdioExchange(t, ctx, bloodBin, "mcp", "--db", bloodLockedDB, "--ddl-dir", ddlDir)
	})
}
