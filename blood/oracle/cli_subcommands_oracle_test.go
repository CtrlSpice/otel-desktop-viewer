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
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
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

func runBloodCLIWithEnv(ctx context.Context, bloodBin string, extraEnv map[string]string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bloodBin, args...)
	env := make([]string, 0, len(os.Environ())+len(extraEnv))
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "OTEL_DESKTOP_ENDPOINT=") {
			continue
		}
		if k, _, ok := strings.Cut(kv, "="); ok {
			if _, override := extraEnv[k]; override {
				continue
			}
		}
		env = append(env, kv)
	}
	for k, v := range extraEnv {
		if v != "" {
			env = append(env, k+"="+v)
		}
	}
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("blood cli %v failed: %w\nstderr: %s\nstdout: %s", args, err, stderr.String(), stdout.String())
	}
	return stdout.Bytes(), nil
}

func runBloodCLI(ctx context.Context, bloodBin string, args ...string) ([]byte, error) {
	return runBloodCLIWithEnv(ctx, bloodBin, nil, args...)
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

func assertOptionalFloatClose(t *testing.T, label string, want, got any, tol float64) {
	t.Helper()
	if want == nil && got == nil {
		return
	}
	if want == nil || got == nil {
		t.Fatalf("%s: nil mismatch: want=%v got=%v", label, want, got)
	}
	assertFloatClose(t, label, asFloat(t, label+" want", want), asFloat(t, label+" got", got), tol)
}

func assertHistogramBucketParity(t *testing.T, label string, goB, blB map[string]any) {
	t.Helper()
	if asString(t, label+".timestamp want", goB["timestamp"]) != asString(t, label+".timestamp got", blB["timestamp"]) {
		t.Fatalf("%s.timestamp mismatch: go=%v bl=%v", label, goB["timestamp"], blB["timestamp"])
	}
	if asInt64(t, label+".count want", goB["count"]) != asInt64(t, label+".count got", blB["count"]) {
		t.Fatalf("%s.count mismatch: go=%v bl=%v", label, goB["count"], blB["count"])
	}
	assertOptionalFloatClose(t, label+".sum", goB["sum"], blB["sum"], 1e-6)
	assertOptionalFloatClose(t, label+".min", goB["min"], blB["min"], 1e-6)
	assertOptionalFloatClose(t, label+".max", goB["max"], blB["max"], 1e-6)
	gq := asMap(t, label+".quantiles want", goB["quantiles"])
	bq := asMap(t, label+".quantiles got", blB["quantiles"])
	if len(gq) != len(bq) {
		t.Fatalf("%s.quantiles len mismatch: go=%v bl=%v", label, gq, bq)
	}
	for k, gv := range gq {
		bv, ok := bq[k]
		if !ok {
			t.Fatalf("%s.quantiles missing key %q in blood: go=%v bl=%v", label, k, gq, bq)
		}
		assertOptionalFloatClose(t, label+".quantiles["+k+"]", gv, bv, 1e-6)
	}
}

func assertHistogramViewParity(t *testing.T, label string, goView, blView map[string]any) {
	t.Helper()
	goAgg := asSlice(t, label+".aggregate want", goView["aggregate"])
	blAgg := asSlice(t, label+".aggregate got", blView["aggregate"])
	if len(goAgg) == 0 || len(goAgg) != len(blAgg) {
		t.Fatalf("%s.aggregate len mismatch: go=%d bl=%d\ngo=%v\nbl=%v", label, len(goAgg), len(blAgg), goAgg, blAgg)
	}
	for i := range goAgg {
		assertHistogramBucketParity(t, fmt.Sprintf("%s.aggregate[%d]", label, i), asMap(t, "go agg", goAgg[i]), asMap(t, "bl agg", blAgg[i]))
	}
	goTS := asSlice(t, label+".timeseries want", goView["timeseries"])
	blTS := asSlice(t, label+".timeseries got", blView["timeseries"])
	if len(goTS) == 0 || len(goTS) != len(blTS) {
		t.Fatalf("%s.timeseries len mismatch: go=%d bl=%d", label, len(goTS), len(blTS))
	}
	blBySeries := make(map[string]map[string]any, len(blTS))
	for _, rawS := range blTS {
		sm := asMap(t, label+" bl series", rawS)
		blBySeries[asString(t, label+" bl seriesRef", sm["seriesRef"])] = sm
	}
	for _, rawS := range goTS {
		gs := asMap(t, label+" go series", rawS)
		sref := asString(t, label+" go seriesRef", gs["seriesRef"])
		bs, ok := blBySeries[sref]
		if !ok {
			t.Fatalf("%s.timeseries missing seriesRef %s in blood", label, sref)
		}
		gDps := asSlice(t, label+" go dps", gs["datapoints"])
		bDps := asSlice(t, label+" bl dps", bs["datapoints"])
		if len(gDps) == 0 || len(gDps) != len(bDps) {
			t.Fatalf("%s.timeseries[%s].datapoints len mismatch: go=%d bl=%d", label, sref, len(gDps), len(bDps))
		}
		bByTS := make(map[string]map[string]any, len(bDps))
		for _, bd := range bDps {
			bm := asMap(t, label+" bl dp", bd)
			bByTS[asString(t, label+" bl dp ts", bm["timestamp"])] = bm
		}
		for _, gd := range gDps {
			gm := asMap(t, label+" go dp", gd)
			ts := asString(t, label+" go dp ts", gm["timestamp"])
			bm, ok := bByTS[ts]
			if !ok {
				t.Fatalf("%s.timeseries[%s] missing bucket timestamp %s in blood: go=%v bl=%v", label, sref, ts, gDps, bDps)
			}
			assertHistogramBucketParity(t, fmt.Sprintf("%s.timeseries[%s][ts=%s]", label, sref, ts), gm, bm)
		}
	}
}

func findAttrValue(t *testing.T, label string, attrs []any, key string) map[string]any {
	t.Helper()
	for _, item := range attrs {
		m := asMap(t, label+" attr", item)
		if asString(t, label+" attr key", m["key"]) == key {
			return asMap(t, label+" attr value", m["value"])
		}
	}
	t.Fatalf("%s: attribute %q not found in %v", label, key, attrs)
	return nil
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
								{"key": "latency.ratio", "value": {"doubleValue": 0.75}},
								{"key": "raw.payload", "value": {"bytesValue": "aGVsbG8="}}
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
									},
									{
										"attributes": [{"key": "route", "value": {"stringValue": "/refund"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"count": "5",
										"sum": 100.0,
										"min": 4.0,
										"max": 60.0,
										"bucketCounts": ["1", "3", "1", "0"],
										"explicitBounds": [10.0, 50.0, 100.0]
									},
									{
										"attributes": [{"key": "route", "value": {"stringValue": "/refund"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"count": "12",
										"sum": 420.0,
										"min": 4.0,
										"max": 95.0,
										"bucketCounts": ["2", "6", "3", "1"],
										"explicitBounds": [10.0, 50.0, 100.0]
									},
									{
										"attributes": [{"key": "route", "value": {"stringValue": "/refund"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"count": "20",
										"sum": 780.0,
										"min": 4.0,
										"max": 110.0,
										"bucketCounts": ["3", "9", "6", "2"],
										"explicitBounds": [10.0, 50.0, 100.0]
									}
								]
							}
						},
						{
							"name": "rpc.server.duration",
							"description": "RPC request duration",
							"unit": "ms",
							"exponentialHistogram": {
								"aggregationTemporality": 2,
								"dataPoints": [
									{
										"attributes": [{"key": "rpc", "value": {"stringValue": "/auth"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"scale": 1,
										"count": "6",
										"sum": 12.0,
										"zeroCount": "1",
										"zeroThreshold": 0.0,
										"positive": {"offset": 0, "bucketCounts": ["2", "2"]},
										"negative": {"offset": 0, "bucketCounts": ["1"]}
									},
									{
										"attributes": [{"key": "rpc", "value": {"stringValue": "/auth"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"scale": 1,
										"count": "14",
										"sum": 38.0,
										"zeroCount": "2",
										"zeroThreshold": 0.0,
										"positive": {"offset": 0, "bucketCounts": ["4", "6"]},
										"negative": {"offset": 0, "bucketCounts": ["2"]}
									},
									{
										"attributes": [{"key": "rpc", "value": {"stringValue": "/auth"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"scale": 1,
										"count": "23",
										"sum": 75.0,
										"zeroCount": "3",
										"zeroThreshold": 0.0,
										"positive": {"offset": 0, "bucketCounts": ["7", "10"]},
										"negative": {"offset": 0, "bucketCounts": ["3"]}
									},
									{
										"attributes": [{"key": "rpc", "value": {"stringValue": "/pay"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"scale": 1,
										"count": "4",
										"sum": 9.0,
										"zeroCount": "0",
										"zeroThreshold": 0.0,
										"positive": {"offset": 0, "bucketCounts": ["1", "3"]},
										"negative": {"offset": 0, "bucketCounts": ["0"]}
									},
									{
										"attributes": [{"key": "rpc", "value": {"stringValue": "/pay"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"scale": 1,
										"count": "11",
										"sum": 33.0,
										"zeroCount": "1",
										"zeroThreshold": 0.0,
										"positive": {"offset": 0, "bucketCounts": ["3", "6"]},
										"negative": {"offset": 0, "bucketCounts": ["1"]}
									},
									{
										"attributes": [{"key": "rpc", "value": {"stringValue": "/pay"}}],
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"scale": 1,
										"count": "19",
										"sum": 64.0,
										"zeroCount": "2",
										"zeroThreshold": 0.0,
										"positive": {"offset": 0, "bucketCounts": ["5", "10"]},
										"negative": {"offset": 0, "bucketCounts": ["2"]}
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

	// Trial 1: passes cleanly with two non-alphabetical graders (`z_primary` grade_ord=1, `a_secondary` grade_ord=2)
	res1 := fmt.Sprintf(`{
		"id": "%s-t1",
		"task_name": "case-pass",
		"trial_name": "case-pass__t1",
		"started_at": "2026-05-01T10:00:00Z",
		"finished_at": "2026-05-01T10:00:04Z",
		"agent_info": {"name": %q, "model_info": {"name": %q}},
		"verifier_result": {"rewards": {"z_primary": {"score": 1.0, "passed": true}}},
		"agent_result": {"n_input_tokens": 500, "n_output_tokens": 120, "cost_usd": 0.015, "output": "ok"}
	}`, jobID, agent, model)
	if err := os.WriteFile(filepath.Join(t1, "result.json"), []byte(res1), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(t1, "verifier", "reward.json"), []byte(`{"a_secondary": {"score": 0.9, "passed": true}}`), 0o600); err != nil {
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

	// Trial 2: fails with normalized error pattern on bash tool (`z_primary` fails, `a_secondary` stays 0.9/true)
	res2 := fmt.Sprintf(`{
		"id": "%s-t2",
		"task_name": "case-fail",
		"trial_name": "case-fail__t1",
		"started_at": "2026-05-01T10:01:00Z",
		"finished_at": "2026-05-01T10:01:06Z",
		"agent_info": {"name": %q, "model_info": {"name": %q}},
		"verifier_result": {"rewards": {"z_primary": {"score": 0.0, "passed": false}}},
		"agent_result": {"n_input_tokens": 800, "n_output_tokens": 200, "cost_usd": 0.025, "output": "failed"}
	}`, jobID, agent, model)
	if err := os.WriteFile(filepath.Join(t2, "result.json"), []byte(res2), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(t2, "verifier", "reward.json"), []byte(`{"a_secondary": {"score": 0.9, "passed": true}}`), 0o600); err != nil {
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
	if asString(t, "protocolVersion", initRes["protocolVersion"]) != "2025-11-25" {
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
	expHistMetricRef := qOne("select id::varchar from metrics where name = 'rpc.server.duration' limit 1")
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

		// 4b. --series raw datapoints (all-time and bounded time window)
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
		goSerWinRaw, err := goSrv.runCLI(ctx, "metric", sumMetricRef, "--series", sumSeriesRef, "--anchor", "latest", "--since", "90s", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go metric --series bounded: %v", err)
		}
		goSerWin := decodeJSONMap(t, "go metric series bounded", goSerWinRaw)
		triSerWin := runBloodAllModes(t, "metric", sumMetricRef, "--series", sumSeriesRef, "--anchor", "latest", "--since", "90s", "--json")
		for mode, raw := range map[string][]byte{"direct": triSerWin.Direct, "endpoint": triSerWin.Endpoint, "autolock": triSerWin.AutoLock} {
			blSerWin := decodeJSONMap(t, "bl metric series bounded "+mode, raw)
			if len(asSlice(t, "bl bounded dps", blSerWin["datapoints"])) != len(asSlice(t, "go bounded dps", goSerWin["datapoints"])) {
				t.Fatalf("metric --series bounded datapoints mismatch (%s): go=%d bl=%d", mode, len(asSlice(t, "go bounded dps", goSerWin["datapoints"])), len(asSlice(t, "bl bounded dps", blSerWin["datapoints"])))
			}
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

		// 4e. Multi-series explicit Histogram with --quantiles 0.5,0.95 --buckets 3 (all-time & bounded window parity)
		goHistRaw, err := goSrv.runCLI(ctx, "metric", histMetricRef, "--all-time", "--quantiles", "0.5,0.95", "--buckets", "3", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go histogram metric: %v", err)
		}
		goHist := decodeJSONMap(t, "go hist", goHistRaw)
		triHist := runBloodAllModes(t, "metric", histMetricRef, "--all-time", "--quantiles", "0.5,0.95", "--buckets", "3", "--json")
		for mode, raw := range map[string][]byte{"direct": triHist.Direct, "endpoint": triHist.Endpoint, "autolock": triHist.AutoLock} {
			assertHistogramViewParity(t, "explicit_hist "+mode, goHist, decodeJSONMap(t, "bl hist "+mode, raw))
		}
		goHistWinRaw, err := goSrv.runCLI(ctx, "metric", histMetricRef, "--anchor", "latest", "--since", "90s", "--quantiles", "0.5,0.95", "--buckets", "3", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go histogram metric bounded: %v", err)
		}
		goHistWin := decodeJSONMap(t, "go hist bounded", goHistWinRaw)
		triHistWin := runBloodAllModes(t, "metric", histMetricRef, "--anchor", "latest", "--since", "90s", "--quantiles", "0.5,0.95", "--buckets", "3", "--json")
		for mode, raw := range map[string][]byte{"direct": triHistWin.Direct, "endpoint": triHistWin.Endpoint, "autolock": triHistWin.AutoLock} {
			assertHistogramViewParity(t, "explicit_hist_bounded "+mode, goHistWin, decodeJSONMap(t, "bl hist bounded "+mode, raw))
		}

		// 4f. Multi-series cumulative ExponentialHistogram with --quantiles 0.5,0.95 --buckets 3 (deep bucket value parity)
		goExpRaw, err := goSrv.runCLI(ctx, "metric", expHistMetricRef, "--all-time", "--quantiles", "0.5,0.95", "--buckets", "3", "--endpoint", goSrv.endpoint, "--json")
		if err != nil {
			t.Fatalf("go exp histogram metric: %v", err)
		}
		goExp := decodeJSONMap(t, "go exp hist", goExpRaw)
		triExp := runBloodAllModes(t, "metric", expHistMetricRef, "--all-time", "--quantiles", "0.5,0.95", "--buckets", "3", "--json")
		for mode, raw := range map[string][]byte{"direct": triExp.Direct, "endpoint": triExp.Endpoint, "autolock": triExp.AutoLock} {
			assertHistogramViewParity(t, "exp_hist "+mode, goExp, decodeJSONMap(t, "bl exp hist "+mode, raw))
		}

		// 4g. Mixed metric_type descriptors sharing a name (Histogram+ExponentialHistogram, Gauge+Histogram)
		// MUST be rejected up front by both Go and Blood with guidance, while narrowing via --service succeeds.
		mixedDB := filepath.Join(tmpDir, "mixed_metric_types.duckdb")
		mixedPorts, err := getFreePorts(3)
		if err != nil {
			t.Fatalf("getFreePorts for mixed metrics: %v", err)
		}
		mixedHTTP, mixedGRPC, mixedBrowser := mixedPorts[0], mixedPorts[1], mixedPorts[2]
		mixedCmd := exec.CommandContext(ctx, goBin,
			"--host", "127.0.0.1",
			"--http", fmt.Sprintf("%d", mixedHTTP),
			"--grpc", fmt.Sprintf("%d", mixedGRPC),
			"--browser-port", fmt.Sprintf("%d", mixedBrowser),
			"--open-browser=false",
			"--db", mixedDB,
			"--db-max-size", "0",
		)
		var mixedOut bytes.Buffer
		mixedCmd.Stdout = &mixedOut
		mixedCmd.Stderr = &mixedOut
		if err := mixedCmd.Start(); err != nil {
			t.Fatalf("start mixed metric viewer: %v", err)
		}
		mixedStopped := false
		stopMixed := func() {
			if !mixedStopped {
				mixedStopped = true
				_ = stopGracefully(mixedCmd)
			}
		}
		defer stopMixed()
		mixedEndpoint := fmt.Sprintf("http://127.0.0.1:%d", mixedBrowser)
		mixedOTLP := fmt.Sprintf("http://127.0.0.1:%d", mixedHTTP)
		if err := waitForGoRPC(ctx, mixedEndpoint, 30*time.Second); err != nil {
			t.Fatalf("mixed metric viewer startup failed: %v\n%s", err, mixedOut.String())
		}
		tBase := int64(1759392000_000_000_000)
		mixedPayload := fmt.Sprintf(`{
			"resourceMetrics": [
				{
					"resource": {"attributes": [{"key": "service.name", "value": {"stringValue": "svc-a"}}]},
					"scopeMetrics": [{
						"scope": {"name": "mixed.meter"},
						"metrics": [
							{
								"name": "mixed.latency",
								"unit": "ms",
								"histogram": {
									"aggregationTemporality": 2,
									"dataPoints": [{
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"count": "2",
										"sum": 30.0,
										"bucketCounts": ["1", "1", "0"],
										"explicitBounds": [10.0, 50.0]
									}]
								}
							},
							{
								"name": "mixed.kind",
								"unit": "1",
								"gauge": {
									"dataPoints": [{
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"asDouble": 4.2
									}]
								}
							}
						]
					}]
				},
				{
					"resource": {"attributes": [{"key": "service.name", "value": {"stringValue": "svc-b"}}]},
					"scopeMetrics": [{
						"scope": {"name": "mixed.meter"},
						"metrics": [
							{
								"name": "mixed.latency",
								"unit": "ms",
								"exponentialHistogram": {
									"aggregationTemporality": 2,
									"dataPoints": [{
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"count": "2",
										"sum": 20.0,
										"scale": 0,
										"zeroCount": "0",
										"positive": {"offset": 0, "bucketCounts": ["2"]}
									}]
								}
							},
							{
								"name": "mixed.kind",
								"unit": "1",
								"histogram": {
									"aggregationTemporality": 2,
									"dataPoints": [{
										"startTimeUnixNano": "%d",
										"timeUnixNano": "%d",
										"count": "1",
										"sum": 5.0,
										"bucketCounts": ["1", "0"],
										"explicitBounds": [10.0]
									}]
								}
							}
						]
					}]
				}
			]
		}`, tBase, tBase+60_000_000_000, tBase, tBase+60_000_000_000, tBase, tBase+60_000_000_000, tBase, tBase+60_000_000_000)
		if err := sendOTLPRequests(ctx, httpClient, mixedOTLP, "mixed", []otlpRequest{
			{Signal: "metrics", Name: "mixed.json", ContentType: "application/json", Body: []byte(mixedPayload)},
		}, 1); err != nil {
			t.Fatalf("seed mixed metrics failed: %v", err)
		}
		for _, mName := range []string{"mixed.latency", "mixed.kind"} {
			goMixedCmd := exec.CommandContext(ctx, goBin, "metric", mName, "--all-time", "--endpoint", mixedEndpoint, "--json")
			if out, err := goMixedCmd.CombinedOutput(); err == nil {
				t.Fatalf("expected Go to reject mixed metric_type for %s, got:\n%s", mName, string(out))
			}
		}
		// Close Go viewer so Blood can open mixedDB directly.
		stopMixed()
		for _, mName := range []string{"mixed.latency", "mixed.kind"} {
			out, err := runBloodCLI(ctx, bloodBin, "metric", "--db", mixedDB, "--ddl-dir", ddlDir, mName, "--all-time", "--json")
			if err == nil {
				t.Fatalf("expected Blood to reject mixed metric_type for %s, got stdout:\n%s", mName, string(out))
			}
			if !strings.Contains(err.Error(), "mixed metric types") ||
				!strings.Contains(err.Error(), "--service") ||
				!strings.Contains(err.Error(), "<metric-ref>") {
				t.Fatalf("expected mixed-type guidance for %s, got: %v", mName, err)
			}
			// Narrowing with --service MUST succeed for each side!
			for _, svc := range []string{"svc-a", "svc-b"} {
				narrowOut, narrowErr := runBloodCLI(ctx, bloodBin, "metric", "--db", mixedDB, "--ddl-dir", ddlDir, mName, "--service", svc, "--all-time", "--json")
				if narrowErr != nil {
					t.Fatalf("expected Blood metric %s --service %s to succeed, got: %v", mName, svc, narrowErr)
				}
				_ = decodeJSONMap(t, "narrow "+mName+" "+svc, narrowOut)
			}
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
			for _, k := range []string{"id", "evaluation", "model", "caseCount", "resultCount", "passedCount", "failedCount", "primaryMetricName"} {
				if fmt.Sprintf("%v", goRun[k]) != fmt.Sprintf("%v", blRun[k]) {
					t.Fatalf("eval.run.%s mismatch (%s): go=%v bl=%v", k, mode, goRun[k], blRun[k])
				}
			}
			if asString(t, "primaryMetricName "+mode, blRun["primaryMetricName"]) != "z_primary" {
				t.Fatalf("expected non-alphabetical primaryMetricName z_primary (%s), got %v", mode, blRun["primaryMetricName"])
			}
			assertFloatClose(t, "eval.run.primaryMetricMean "+mode, asFloat(t, "go primaryMetricMean", goRun["primaryMetricMean"]), asFloat(t, "bl primaryMetricMean", blRun["primaryMetricMean"]), 1e-9)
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

		// 9a. export trace (deep ProtoJSON field parity: traceId, spanId, int64 strings, bytesValue base64)
		findExportSpan := func(t *testing.T, label string, root map[string]any, targetSpanID string) map[string]any {
			t.Helper()
			for _, rsRaw := range asSlice(t, label+" resourceSpans", root["resourceSpans"]) {
				for _, ssRaw := range asSlice(t, label+" scopeSpans", asMap(t, label+" rs", rsRaw)["scopeSpans"]) {
					for _, spRaw := range asSlice(t, label+" spans", asMap(t, label+" ss", ssRaw)["spans"]) {
						sp := asMap(t, label+" span", spRaw)
						if asString(t, label+" spanId", sp["spanId"]) == targetSpanID {
							return sp
						}
					}
				}
			}
			t.Fatalf("%s: span %s not found", label, targetSpanID)
			return nil
		}
		goTrRaw, err := goSrv.runCLI(ctx, "export", "trace", traceID, "--endpoint", goSrv.endpoint)
		if err != nil {
			t.Fatalf("go export trace: %v", err)
		}
		goTr := decodeJSONMap(t, "go export trace", goTrRaw)
		goRootSpan := findExportSpan(t, "go export trace", goTr, "0000000000000001")
		goRootAttrs := asSlice(t, "go root attrs", goRootSpan["attributes"])
		triTr := runBloodAllModes(t, "export", "trace", traceID)
		for mode, raw := range map[string][]byte{"direct": triTr.Direct, "endpoint": triTr.Endpoint, "autolock": triTr.AutoLock} {
			blTr := decodeJSONMap(t, "bl export trace "+mode, raw)
			if len(asSlice(t, "bl resourceSpans", blTr["resourceSpans"])) != len(asSlice(t, "go resourceSpans", goTr["resourceSpans"])) {
				t.Fatalf("export trace resourceSpans mismatch (%s)", mode)
			}
			blRootSpan := findExportSpan(t, "bl export trace "+mode, blTr, "0000000000000001")
			for _, k := range []string{"traceId", "spanId", "name", "startTimeUnixNano", "endTimeUnixNano"} {
				if asString(t, "go "+k, goRootSpan[k]) != asString(t, "bl "+k+" "+mode, blRootSpan[k]) {
					t.Fatalf("export trace span.%s mismatch (%s): go=%v bl=%v", k, mode, goRootSpan[k], blRootSpan[k])
				}
			}
			blRootAttrs := asSlice(t, "bl root attrs "+mode, blRootSpan["attributes"])
			if asString(t, "go intValue", findAttrValue(t, "go", goRootAttrs, "http.status_code")["intValue"]) !=
				asString(t, "bl intValue "+mode, findAttrValue(t, "bl "+mode, blRootAttrs, "http.status_code")["intValue"]) {
				t.Fatalf("export trace int64 string mismatch (%s)", mode)
			}
			if asString(t, "go bytesValue", findAttrValue(t, "go", goRootAttrs, "raw.payload")["bytesValue"]) !=
				asString(t, "bl bytesValue "+mode, findAttrValue(t, "bl "+mode, blRootAttrs, "raw.payload")["bytesValue"]) {
				t.Fatalf("export trace bytesValue base64 mismatch (%s)", mode)
			}
			assertFloatClose(t, "export trace doubleValue "+mode,
				asFloat(t, "go doubleValue", findAttrValue(t, "go", goRootAttrs, "latency.ratio")["doubleValue"]),
				asFloat(t, "bl doubleValue", findAttrValue(t, "bl "+mode, blRootAttrs, "latency.ratio")["doubleValue"]),
				1e-9,
			)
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

		// 9d. export metric (Sum and ExponentialHistogram ProtoJSON field parity)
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

		extractExpHist := func(t *testing.T, label string, root map[string]any) map[string]any {
			t.Helper()
			rm := asMap(t, label+" rm[0]", asSlice(t, label+" resourceMetrics", root["resourceMetrics"])[0])
			sm := asMap(t, label+" sm[0]", asSlice(t, label+" scopeMetrics", rm["scopeMetrics"])[0])
			m := asMap(t, label+" m[0]", asSlice(t, label+" metrics", sm["metrics"])[0])
			return asMap(t, label+" exponentialHistogram", m["exponentialHistogram"])
		}
		goExpMtRaw, err := goSrv.runCLI(ctx, "export", "metric", expHistMetricRef, "--endpoint", goSrv.endpoint)
		if err != nil {
			t.Fatalf("go export exp metric: %v", err)
		}
		goExpMt := extractExpHist(t, "go export exp metric", decodeJSONMap(t, "go export exp", goExpMtRaw))
		goExpDPs := asSlice(t, "go exp dps", goExpMt["dataPoints"])
		triExpMt := runBloodAllModes(t, "export", "metric", expHistMetricRef)
		for mode, raw := range map[string][]byte{"direct": triExpMt.Direct, "endpoint": triExpMt.Endpoint, "autolock": triExpMt.AutoLock} {
			blExpMt := extractExpHist(t, "bl export exp metric "+mode, decodeJSONMap(t, "bl export exp "+mode, raw))
			if asInt64(t, "go temporality", goExpMt["aggregationTemporality"]) != asInt64(t, "bl temporality "+mode, blExpMt["aggregationTemporality"]) {
				t.Fatalf("export exp metric temporality mismatch (%s): go=%v bl=%v", mode, goExpMt["aggregationTemporality"], blExpMt["aggregationTemporality"])
			}
			blExpDPs := asSlice(t, "bl exp dps "+mode, blExpMt["dataPoints"])
			if len(blExpDPs) != len(goExpDPs) || len(blExpDPs) == 0 {
				t.Fatalf("export exp metric dataPoints len mismatch (%s): go=%d bl=%d", mode, len(goExpDPs), len(blExpDPs))
			}
			// Index by (rpc attribute, timeUnixNano) to compare exact ProtoJSON fields independent of order.
			dpKey := func(dp map[string]any) string {
				rpc := asString(t, "rpc attr", findAttrValue(t, "exp dp", asSlice(t, "attrs", dp["attributes"]), "rpc")["stringValue"])
				return rpc + "@" + asString(t, "timeUnixNano", dp["timeUnixNano"])
			}
			blByKey := make(map[string]map[string]any, len(blExpDPs))
			for _, rawDP := range blExpDPs {
				dm := asMap(t, "bl exp dp", rawDP)
				blByKey[dpKey(dm)] = dm
			}
			for _, rawDP := range goExpDPs {
				gm := asMap(t, "go exp dp", rawDP)
				k := dpKey(gm)
				bm, ok := blByKey[k]
				if !ok {
					t.Fatalf("export exp metric missing dp %s (%s)", k, mode)
				}
				if asInt64(t, "scale", gm["scale"]) != asInt64(t, "bl scale", bm["scale"]) ||
					asString(t, "count", gm["count"]) != asString(t, "bl count", bm["count"]) ||
					asString(t, "zeroCount", gm["zeroCount"]) != asString(t, "bl zeroCount", bm["zeroCount"]) {
					t.Fatalf("export exp metric dp[%s] scalar mismatch (%s): go=%v bl=%v", k, mode, gm, bm)
				}
				assertFloatClose(t, "export exp dp sum "+k+" "+mode, asFloat(t, "go sum", gm["sum"]), asFloat(t, "bl sum", bm["sum"]), 1e-9)
				for _, side := range []string{"positive", "negative"} {
					gs := asMap(t, "go "+side, gm[side])
					bs := asMap(t, "bl "+side, bm[side])
					if fmt.Sprintf("%v", gs["offset"]) != fmt.Sprintf("%v", bs["offset"]) ||
						fmt.Sprintf("%v", gs["bucketCounts"]) != fmt.Sprintf("%v", bs["bucketCounts"]) {
						t.Fatalf("export exp metric dp[%s].%s mismatch (%s): go=%v bl=%v", k, side, mode, gs, bs)
					}
				}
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

	// ---- 12. Direct HTTP `otel_viewer/cli` RPC, `HostGuard`, and active MCP session enforcement ----
	t.Run("otel_viewer_cli_rpc_hostguard_and_sessions", func(t *testing.T) {
		const traceID = "0123456789abcdef0123456789abcdef"
		rawClient := &http.Client{
			Timeout: 15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		defer rawClient.CloseIdleConnections()

		doMCP := func(method, hostOverride, originHdr, secFetchSiteHdr, sidHdr, body string) (int, http.Header, []byte) {
			t.Helper()
			var rdr io.Reader
			if body != "" {
				rdr = strings.NewReader(body)
			}
			req, err := http.NewRequestWithContext(ctx, method, bloodEndpoint+"/mcp", rdr)
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			if hostOverride != "" {
				req.Host = hostOverride
			}
			if method == http.MethodPost {
				req.Header.Set("Content-Type", "application/json")
			}
			if originHdr != "" {
				req.Header.Set("Origin", originHdr)
			}
			if secFetchSiteHdr != "" {
				req.Header.Set("Sec-Fetch-Site", secFetchSiteHdr)
			}
			if sidHdr != "" {
				req.Header.Set("Mcp-Session-Id", sidHdr)
			}
			resp, err := rawClient.Do(req)
			if err != nil {
				t.Fatalf("%s /mcp failed: %v", method, err)
			}
			defer resp.Body.Close()
			raw, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatalf("read /mcp response: %v", err)
			}
			return resp.StatusCode, resp.Header, raw
		}

		// 12a. Establish a live MCP session and verify X-Otel-Viewer-Nonce header is returned.
		initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"oracle-cli-rpc","version":"1.0"}}}`
		initStatus, initHdrs, initRaw := doMCP(http.MethodPost, "", "", "", "", initBody)
		if initStatus != http.StatusOK {
			t.Fatalf("initialize status: want 200, got %d (%s)", initStatus, string(initRaw))
		}
		sid := strings.TrimSpace(initHdrs.Get("Mcp-Session-Id"))
		if sid == "" {
			t.Fatalf("initialize missing Mcp-Session-Id header")
		}
		liveNonce := strings.TrimSpace(initHdrs.Get("X-Otel-Viewer-Nonce"))
		if liveNonce == "" {
			t.Fatalf("initialize missing X-Otel-Viewer-Nonce header")
		}

		// 12b. Proxy detail subcommands (`trace`, `metric`, `eval`, `export`) directly over `otel_viewer/cli`.
		callCLIRPC := func(id int, subcmd string, args []string) map[string]any {
			t.Helper()
			payload, err := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      id,
				"method":  "otel_viewer/cli",
				"params": map[string]any{
					"subcmd": subcmd,
					"args":   args,
				},
			})
			if err != nil {
				t.Fatalf("marshal cli rpc: %v", err)
			}
			st, _, raw := doMCP(http.MethodPost, "", "", "", sid, string(payload))
			if st != http.StatusOK {
				t.Fatalf("otel_viewer/cli %s status: want 200, got %d (%s)", subcmd, st, string(raw))
			}
			env := decodeJSONMap(t, "cli rpc "+subcmd, raw)
			res := asMap(t, "cli rpc result "+subcmd, env["result"])
			if asInt64(t, "cli rpc code "+subcmd, res["code"]) != 0 {
				t.Fatalf("otel_viewer/cli %s non-zero code: %v", subcmd, res)
			}
			return decodeJSONMap(t, "cli rpc stdout "+subcmd, []byte(asString(t, "stdout", res["stdout"])))
		}

		traceOut := callCLIRPC(10, "trace", []string{traceID, "--json"})
		if asString(t, "trace.traceId", asMap(t, "trace", traceOut["trace"])["traceId"]) != traceID {
			t.Fatalf("otel_viewer/cli trace unexpected payload: %v", traceOut)
		}
		metricOut := callCLIRPC(11, "metric", []string{sumMetricRef, "--all-time", "--json"})
		if asString(t, "metric.name", metricOut["name"]) != "http.server.requests" {
			t.Fatalf("otel_viewer/cli metric unexpected payload: %v", metricOut)
		}
		evalOut := callCLIRPC(12, "eval", []string{run1ID, "--json"})
		if asString(t, "eval.run.id", asMap(t, "run", evalOut["run"])["id"]) != run1ID {
			t.Fatalf("otel_viewer/cli eval unexpected payload: %v", evalOut)
		}
		exportOut := callCLIRPC(13, "export", []string{"trace", traceID})
		if len(asSlice(t, "export.resourceSpans", exportOut["resourceSpans"])) == 0 {
			t.Fatalf("otel_viewer/cli export trace unexpected payload: %v", exportOut)
		}

		statsRPC := `{"jsonrpc":"2.0","id":20,"method":"otel_viewer/cli","params":{"subcmd":"stats","args":["--json"]}}`

		// 12c. Missing Mcp-Session-Id -> HTTP 400.
		if st, _, raw := doMCP(http.MethodPost, "", "", "", "", statsRPC); st != http.StatusBadRequest {
			t.Fatalf("missing Mcp-Session-Id: want 400, got %d (%s)", st, string(raw))
		}

		// 12d. Unknown/forged Mcp-Session-Id -> HTTP 404.
		if st, _, raw := doMCP(http.MethodPost, "", "", "", "forged-session-id-does-not-exist", statsRPC); st != http.StatusNotFound {
			t.Fatalf("unknown Mcp-Session-Id: want 404, got %d (%s)", st, string(raw))
		}

		// 12e. HostGuard rejects disallowed Host, Origin, and Sec-Fetch-Site: cross-site with 403 even with a valid session.
		if st, _, raw := doMCP(http.MethodPost, "evil.example:4318", "", "", sid, statsRPC); st != http.StatusForbidden {
			t.Fatalf("disallowed Host on otel_viewer/cli: want 403, got %d (%s)", st, string(raw))
		}
		if st, _, raw := doMCP(http.MethodPost, "", "https://evil.example", "", sid, statsRPC); st != http.StatusForbidden {
			t.Fatalf("disallowed Origin on otel_viewer/cli: want 403, got %d (%s)", st, string(raw))
		}
		if st, _, raw := doMCP(http.MethodPost, "", "", "cross-site", sid, statsRPC); st != http.StatusForbidden {
			t.Fatalf("cross-site Sec-Fetch-Site on otel_viewer/cli: want 403, got %d (%s)", st, string(raw))
		}

		// 12f. DELETE /mcp terminates the session (204), and reusing that deleted Mcp-Session-Id -> HTTP 404.
		if st, _, raw := doMCP(http.MethodDelete, "", "", "", sid, ""); st != http.StatusNoContent {
			t.Fatalf("DELETE /mcp: want 204, got %d (%s)", st, string(raw))
		}
		if st, _, raw := doMCP(http.MethodPost, "", "", "", sid, statsRPC); st != http.StatusNotFound {
			t.Fatalf("deleted Mcp-Session-Id on otel_viewer/cli: want 404, got %d (%s)", st, string(raw))
		}
	})

	// ---- 13. Adversarial `.viewer-endpoint` sidecar rejection, CLI bounds, & stdio proxy resilience ----
	t.Run("adversarial_sidecar_and_flag_validation", func(t *testing.T) {
		// Positive control: the live Blood viewer's own sidecar at `<bloodLockedDB>.viewer-endpoint`
		// MUST be 0600 with matching canonical target and live nonce, and auto-lock fallback MUST succeed.
		liveSidecarPath := bloodLockedDB + ".viewer-endpoint"
		liveInfo, err := os.Lstat(liveSidecarPath)
		if err != nil {
			t.Fatalf("stat live sidecar %s: %v", liveSidecarPath, err)
		}
		if liveInfo.Mode().Perm() != 0o600 {
			t.Fatalf("live sidecar permissions: want 0600, got %#o", liveInfo.Mode().Perm())
		}
		liveSidecarBytes, err := os.ReadFile(liveSidecarPath)
		if err != nil {
			t.Fatalf("read live sidecar %s: %v", liveSidecarPath, err)
		}
		liveSidecarObj := decodeJSONMap(t, "live sidecar", liveSidecarBytes)
		liveSidecarNonce := asString(t, "live sidecar nonce", liveSidecarObj["nonce"])
		liveSidecarTarget := asString(t, "live sidecar target", liveSidecarObj["target"])
		posOut, posErr := runBloodCLI(ctx, bloodBin, "status", "--db", bloodLockedDB, "--ddl-dir", ddlDir)
		if posErr != nil {
			t.Fatalf("expected live viewer sidecar at %s to succeed, got: %v", liveSidecarPath, posErr)
		}
		_ = decodeJSONMap(t, "positive-control sidecar status", posOut)

		advDir := filepath.Join(tmpDir, "adv_locked")
		if err := os.MkdirAll(advDir, 0o700); err != nil {
			t.Fatalf("mkdir advDir: %v", err)
		}
		advDB := filepath.Join(advDir, "locked.duckdb")
		if err := copyFileStrict(seedDB, advDB); err != nil {
			t.Fatalf("copy seed db to advDB: %v", err)
		}
		// Hold a real DuckDB exclusive lock using Go viewer (which never writes `.viewer-endpoint`).
		advSrv, err := startViewerServer(ctx, goBin, advDB)
		if err != nil {
			t.Fatalf("start Go lock-holder for advDB: %v", err)
		}
		defer advSrv.stop()

		sidecarPath := advDB + ".viewer-endpoint"
		advCanonicalTarget, err := filepath.EvalSymlinks(advDir)
		if err != nil {
			advCanonicalTarget = advDir
		}
		advCanonicalDB := filepath.Join(advCanonicalTarget, "locked.duckdb")

		// 13a. Mismatched `target` sidecar (even with the real live viewer's URL and nonce!) MUST be rejected.
		mismatchedTargetPayload := fmt.Sprintf(`{"url":%q,"nonce":%q,"pid":1234,"target":%q}`+"\n", bloodEndpoint, liveSidecarNonce, liveSidecarTarget)
		if err := os.WriteFile(sidecarPath, []byte(mismatchedTargetPayload), 0o600); err != nil {
			t.Fatalf("write mismatched-target sidecar: %v", err)
		}
		if out, err := runBloodCLI(ctx, bloodBin, "status", "--db", advDB, "--ddl-dir", ddlDir); err == nil {
			t.Fatalf("expected mismatched-target %s to be rejected, got stdout:\n%s", sidecarPath, string(out))
		}
		_ = os.Remove(sidecarPath)

		// 13b. Reused-port / stale-nonce sidecar (matching `target: advDB`, pointing to `bloodEndpoint` serving `bloodLockedDB`
		// with a stale nonce from a dead viewer) MUST be rejected on live nonce handshake!
		staleNoncePayload := fmt.Sprintf(`{"url":%q,"nonce":"stale-nonce-from-previous-viewer","pid":1234,"target":%q}`+"\n", bloodEndpoint, advCanonicalDB)
		if err := os.WriteFile(sidecarPath, []byte(staleNoncePayload), 0o600); err != nil {
			t.Fatalf("write stale-nonce sidecar: %v", err)
		}
		if out, err := runBloodCLI(ctx, bloodBin, "status", "--db", advDB, "--ddl-dir", ddlDir); err == nil {
			t.Fatalf("expected stale-nonce reused-port sidecar %s to be rejected, got stdout:\n%s", sidecarPath, string(out))
		}
		_ = os.Remove(sidecarPath)

		// 13c. Symlinked `<advDB>.viewer-endpoint` pointing to a 0600 file MUST be rejected.
		validLikePayload := fmt.Sprintf(`{"url":%q,"nonce":%q,"pid":1234,"target":%q}`+"\n", bloodEndpoint, liveSidecarNonce, advCanonicalDB)
		symlinkTarget := filepath.Join(tmpDir, "real_sidecar_target")
		if err := os.WriteFile(symlinkTarget, []byte(validLikePayload), 0o600); err != nil {
			t.Fatalf("write symlinkTarget: %v", err)
		}
		if err := os.Symlink(symlinkTarget, sidecarPath); err != nil {
			t.Fatalf("symlink sidecar: %v", err)
		}
		if out, err := runBloodCLI(ctx, bloodBin, "status", "--db", advDB, "--ddl-dir", ddlDir); err == nil {
			t.Fatalf("expected symlinked %s to be rejected, got stdout:\n%s", sidecarPath, string(out))
		}
		_ = os.Remove(sidecarPath)

		// 13d. Group-readable (0640) AND world-readable (0644) `<advDB>.viewer-endpoint` MUST be rejected.
		for _, perm := range []os.FileMode{0o640, 0o644} {
			if err := os.WriteFile(sidecarPath, []byte(validLikePayload), perm); err != nil {
				t.Fatalf("write %#o sidecar: %v", perm, err)
			}
			if err := os.Chmod(sidecarPath, perm); err != nil {
				t.Fatalf("chmod %#o sidecar: %v", perm, err)
			}
			if out, err := runBloodCLI(ctx, bloodBin, "status", "--db", advDB, "--ddl-dir", ddlDir); err == nil {
				t.Fatalf("expected %#o %s to be rejected, got stdout:\n%s", perm, sidecarPath, string(out))
			}
			_ = os.Remove(sidecarPath)
		}

		// 13e. Oversized (> 4096 bytes) 0600 `<advDB>.viewer-endpoint` MUST be rejected.
		oversizedPayload := fmt.Sprintf(`{"url":%q,"nonce":%q,"pid":1234,"target":%q,"pad":%q}`+"\n",
			bloodEndpoint, liveSidecarNonce, advCanonicalDB, strings.Repeat("x", 4200))
		if err := os.WriteFile(sidecarPath, []byte(oversizedPayload), 0o600); err != nil {
			t.Fatalf("write oversized sidecar: %v", err)
		}
		if out, err := runBloodCLI(ctx, bloodBin, "status", "--db", advDB, "--ddl-dir", ddlDir); err == nil {
			t.Fatalf("expected oversized %s to be rejected, got stdout:\n%s", sidecarPath, string(out))
		}
		_ = os.Remove(sidecarPath)

		// 13f. Non-loopback AND hostname (`localhost`) 0600 sidecars MUST be rejected (numeric loopback only).
		localhostURL := strings.Replace(bloodEndpoint, "127.0.0.1", "localhost", 1)
		for _, badURL := range []string{"http://192.0.2.1:4318", localhostURL} {
			badPayload := fmt.Sprintf(`{"url":%q,"nonce":%q,"pid":1234,"target":%q}`+"\n", badURL, liveSidecarNonce, advCanonicalDB)
			if err := os.WriteFile(sidecarPath, []byte(badPayload), 0o600); err != nil {
				t.Fatalf("write bad-url sidecar: %v", err)
			}
			if out, err := runBloodCLI(ctx, bloodBin, "status", "--db", advDB, "--ddl-dir", ddlDir); err == nil {
				t.Fatalf("expected sidecar URL %q to be rejected, got stdout:\n%s", badURL, string(out))
			}
			_ = os.Remove(sidecarPath)
		}

		// 13g. Local HTTP 302 redirect server MUST NOT be followed by proxy discovery.
		redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, bloodEndpoint+r.URL.Path, http.StatusFound)
		}))
		defer redirSrv.Close()
		redirPayload := fmt.Sprintf(`{"url":%q,"nonce":%q,"pid":1234,"target":%q}`+"\n", redirSrv.URL, liveSidecarNonce, advCanonicalDB)
		if err := os.WriteFile(sidecarPath, []byte(redirPayload), 0o600); err != nil {
			t.Fatalf("write redirect sidecar: %v", err)
		}
		if out, err := runBloodCLI(ctx, bloodBin, "status", "--db", advDB, "--ddl-dir", ddlDir); err == nil {
			t.Fatalf("expected 302 redirect sidecar to be rejected without following redirects, got stdout:\n%s", string(out))
		}
		_ = os.Remove(sidecarPath)

		// Impostor local HTTP server returning 200 on /healthz and wrong serverInfo.name on /mcp,
		// with atomic hit counters proving both zero-traffic loopback rejection (13h) and real probe execution (13i).
		var healthzHits, mcpHits atomic.Int64
		fakeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/healthz" {
				healthzHits.Add(1)
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, "ok")
				return
			}
			mcpHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Otel-Viewer-Nonce", "n-fake")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-03-26","serverInfo":{"name":"impostor-service","version":"0.0.1"}}}`)
		}))
		defer fakeSrv.Close()

		// 13h. Non-loopback OTEL_DESKTOP_ENDPOINT (IP, external hostname, and reachable non-loopback literal `127.1`)
		// MUST be rejected immediately without network traffic.
		fakeNonLoopbackAlias := strings.Replace(fakeSrv.URL, "127.0.0.1", "127.1", 1)
		for _, badEnvEP := range []string{
			"http://192.0.2.1:4318",
			"http://example.com:8000",
			fakeNonLoopbackAlias,
		} {
			if out, err := runBloodCLIWithEnv(ctx, bloodBin, map[string]string{
				"OTEL_DESKTOP_ENDPOINT": badEnvEP,
			}, "status", "--db", advDB, "--ddl-dir", ddlDir); err == nil {
				t.Fatalf("expected non-loopback OTEL_DESKTOP_ENDPOINT=%s to be rejected, got stdout:\n%s", badEnvEP, string(out))
			}
		}
		if healthzHits.Load() != 0 || mcpHits.Load() != 0 {
			t.Fatalf("expected zero HTTP hits for non-loopback OTEL_DESKTOP_ENDPOINT, got healthz=%d mcp=%d", healthzHits.Load(), mcpHits.Load())
		}

		// 13i. Fake local HTTP server returning 200 on /healthz and wrong serverInfo.name on /mcp MUST be probed and rejected.
		fakePayload := fmt.Sprintf(`{"url":%q,"nonce":"n-fake","pid":1234,"target":%q}`+"\n", fakeSrv.URL, advCanonicalDB)
		if err := os.WriteFile(sidecarPath, []byte(fakePayload), 0o600); err != nil {
			t.Fatalf("write fake-server sidecar: %v", err)
		}
		if out, err := runBloodCLI(ctx, bloodBin, "status", "--db", advDB, "--ddl-dir", ddlDir); err == nil {
			t.Fatalf("expected impostor local server to fail viewer identity probe, got stdout:\n%s", string(out))
		}
		if healthzHits.Load() < 1 || mcpHits.Load() < 1 {
			t.Fatalf("expected identity probe to hit impostor server /healthz and /mcp, got healthz=%d mcp=%d", healthzHits.Load(), mcpHits.Load())
		}
		_ = os.Remove(sidecarPath)

		// 13j. Invalid DB flags (--db + --sessions-dir, or --db :memory:) MUST fail immediately
		// even when OTEL_DESKTOP_ENDPOINT and a valid sidecar point at a live Blood viewer!
		envWithLiveViewer := map[string]string{"OTEL_DESKTOP_ENDPOINT": bloodEndpoint}
		for _, badArgs := range [][]string{
			{"status", "--db", bloodLockedDB, "--sessions-dir", tmpDir, "--ddl-dir", ddlDir},
			{"status", "--db", ":memory:", "--ddl-dir", ddlDir},
			{"mcp", "--db", bloodLockedDB, "--sessions-dir", tmpDir, "--ddl-dir", ddlDir},
			{"mcp", "--db", ":memory:", "--ddl-dir", ddlDir},
		} {
			if out, err := runBloodCLIWithEnv(ctx, bloodBin, envWithLiveViewer, badArgs...); err == nil {
				t.Fatalf("expected invalid DB flags %v to fail immediately without fallback, got stdout:\n%s", badArgs, string(out))
			}
		}

		// 13k. CLI bounds validation (buckets, min-runs, limit, conflicting --all-time --anchor latest).
		for _, badBounds := range [][]string{
			{"metric", sumMetricRef, "--db", bloodDirectDB, "--ddl-dir", ddlDir, "--buckets", "0"},
			{"metric", sumMetricRef, "--db", bloodDirectDB, "--ddl-dir", ddlDir, "--buckets", "1001"},
			{"evals", "overview", "--db", bloodDirectDB, "--ddl-dir", ddlDir, "--min-runs", "9223372036854775808"},
			{"services", "--db", bloodDirectDB, "--ddl-dir", ddlDir, "--all-time", "--anchor", "latest"},
			{"services", "--db", bloodDirectDB, "--ddl-dir", ddlDir, "--all-time", "--limit", "10001"},
		} {
			if out, err := runBloodCLI(ctx, bloodBin, badBounds...); err == nil {
				t.Fatalf("expected out-of-bounds CLI args %v to fail, got stdout:\n%s", badBounds, string(out))
			}
		}

		// 13l. Stdio MCP proxy emits JSON-RPC error envelopes (never hanging!) on non-2xx or empty non-202 replies.
		var errCallSeq atomic.Int64
		errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := errCallSeq.Add(1)
			switch n {
			case 1:
				// 500 with empty body and bogus Mcp-Session-Id (must NOT store session ID on non-2xx!).
				w.Header().Set("Mcp-Session-Id", "bogus-from-500")
				w.WriteHeader(http.StatusInternalServerError)
			case 2:
				// 200 with empty body (must emit JSON-RPC error instead of hanging client!).
				w.WriteHeader(http.StatusOK)
			default:
				// 403 plain text error; also verify bogus-from-500 was NOT sent back.
				if r.Header.Get("Mcp-Session-Id") == "bogus-from-500" {
					w.WriteHeader(http.StatusTeapot)
					_, _ = io.WriteString(w, "leaked-non-2xx-session-id")
					return
				}
				w.WriteHeader(http.StatusForbidden)
				_, _ = io.WriteString(w, "access denied")
			}
		}))
		defer errSrv.Close()

		proxyCmd := exec.CommandContext(ctx, bloodBin, "mcp", "--endpoint", errSrv.URL)
		proxyInput := strings.Join([]string{
			`{"jsonrpc":"2.0","id":7,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`,
			`{"jsonrpc":"2.0","id":8,"method":"tools/list","params":{}}`,
			`{"jsonrpc":"2.0","id":9,"method":"tools/list","params":{}}`,
			"",
		}, "\n")
		proxyCmd.Stdin = strings.NewReader(proxyInput)
		var proxyOut, proxyErr bytes.Buffer
		proxyCmd.Stdout = &proxyOut
		proxyCmd.Stderr = &proxyErr
		if err := proxyCmd.Run(); err != nil {
			t.Fatalf("stdio proxy resilience run failed: %v\nstderr: %s\nstdout: %s", err, proxyErr.String(), proxyOut.String())
		}
		var errEnvs []map[string]any
		sc := bufio.NewScanner(&proxyOut)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line != "" {
				errEnvs = append(errEnvs, decodeJSONMap(t, "stdio proxy err line", []byte(line)))
			}
		}
		if len(errEnvs) != 3 {
			t.Fatalf("stdio proxy expected 3 JSON-RPC error envelopes (ids 7,8,9), got %d:\n%s", len(errEnvs), proxyOut.String())
		}
		for idx, wantID := range []int64{7, 8, 9} {
			if asInt64(t, "err env id", errEnvs[idx]["id"]) != wantID {
				t.Fatalf("errEnvs[%d] id: want %d, got %v", idx, wantID, errEnvs[idx]["id"])
			}
			errObj := asMap(t, "err env error", errEnvs[idx]["error"])
			msg := asString(t, "err env message", errObj["message"])
			if strings.Contains(msg, "leaked-non-2xx-session-id") {
				t.Fatalf("stdio proxy leaked Mcp-Session-Id from non-2xx initialize response: %s", msg)
			}
		}
	})
}
