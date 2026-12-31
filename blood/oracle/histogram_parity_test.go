//go:build blood_oracle

package oracle

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

type histogramParityCase struct {
	name           string
	exponential    bool
	expectReset    uint64
	expPoints      []expHistParityDP
	explicitPoints []explicitHistParityDP
}

type expHistParityDP struct {
	startTime     time.Time
	timestamp     time.Time
	scale         int32
	zeroCount     uint64
	zeroThreshold float64
	posOffset     int32
	posCounts     []uint64
	negOffset     int32
	negCounts     []uint64
	count         uint64
	sum           float64
	omitSum       bool
}

type explicitHistParityDP struct {
	startTime time.Time
	timestamp time.Time
	bounds    []float64
	counts    []uint64
	count     uint64
	sum       float64
	omitSum   bool
}

type parityQuantileSpec struct {
	q   float64
	key string
}

var parityQuantiles = []parityQuantileSpec{
	{q: 0.5, key: "0.5"},
	{q: 0.9, key: "0.9"},
	{q: 0.95, key: "0.95"},
	{q: 0.99, key: "0.99"},
}

type bloodMetricDetail struct {
	Name        string             `json:"name"`
	MetricType  string             `json:"metricType"`
	Temporality string             `json:"temporality"`
	Series      []bloodSeriesEntry `json:"series"`
}

type bloodSeriesEntry struct {
	ResetCount     uint64               `json:"resetCount"`
	HistogramCount string               `json:"histogramCount"`
	HistogramSum   *float64             `json:"histogramSum"`
	Extents        *bloodExtents        `json:"extents"`
	Quantiles      []bloodQuantileEntry `json:"quantiles"`
	DensityCells   []bloodDensityCell   `json:"densityCells"`
}

type bloodExtents struct {
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

type bloodQuantileEntry struct {
	Q     float64  `json:"q"`
	Value *float64 `json:"value"`
}

type bloodDensityCell struct {
	Lo       float64 `json:"lo"`
	Hi       float64 `json:"hi"`
	Count    string  `json:"count"`
	Fraction float64 `json:"fraction"`
}

func cumulativeHistogramParityCases() []histogramParityCase {
	base := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	ts1 := base.Add(10 * time.Second)
	ts2 := base.Add(20 * time.Second)
	ts3 := base.Add(30 * time.Second)
	start1 := base
	start2 := base.Add(30 * time.Second)
	ts2Reset := base.Add(40 * time.Second)

	return []histogramParityCase{
		{
			name:        "exp.widen.zero_new",
			exponential: true,
			expectReset: 0,
			expPoints: []expHistParityDP{
				{
					timestamp: ts1, scale: 0,
					zeroCount: 0, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{5},
					count: 5, sum: 7.5,
				},
				{
					timestamp: ts2, scale: 0,
					zeroCount: 5, zeroThreshold: 2.0,
					count: 5, sum: 7.5,
				},
			},
		},
		{
			name:        "exp.widen.pos_new",
			exponential: true,
			expectReset: 0,
			expPoints: []expHistParityDP{
				{
					timestamp: ts1, scale: 0,
					zeroCount: 0, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{5},
					count: 5, sum: 7.5,
				},
				{
					timestamp: ts2, scale: 0,
					zeroCount: 5, zeroThreshold: 2.0,
					posOffset: 1, posCounts: []uint64{3},
					count: 8, sum: 16.5,
				},
			},
		},
		{
			name:        "exp.widen.downscale_pos_neg",
			exponential: true,
			expectReset: 0,
			expPoints: []expHistParityDP{
				{
					timestamp: ts1, scale: 1,
					zeroCount: 0, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{2, 3},
					negOffset: 0, negCounts: []uint64{1, 2},
					count: 8, sum: 2.0,
				},
				{
					timestamp: ts2, scale: 0,
					zeroCount: 8, zeroThreshold: 2.0,
					posOffset: 1, posCounts: []uint64{4},
					negOffset: 1, negCounts: []uint64{1},
					count: 13, sum: 11.0,
				},
			},
		},
		{
			name:        "exp.widen.fine_subbucket",
			exponential: true,
			expectReset: 0,
			expPoints: []expHistParityDP{
				{
					timestamp: ts1, scale: 1,
					zeroCount: 0, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{2, 3},
					count: 5, sum: 7.5,
				},
				{
					timestamp: ts2, scale: 0,
					zeroCount: 2, zeroThreshold: 1.5,
					posOffset: 0, posCounts: []uint64{3},
					count: 5, sum: 7.5,
				},
			},
		},
		{
			name:        "exp.widen.fine_subbucket_pos_neg",
			exponential: true,
			expectReset: 0,
			expPoints: []expHistParityDP{
				{
					timestamp: ts1, scale: 1,
					zeroCount: 0, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{2, 3},
					negOffset: 0, negCounts: []uint64{1, 4},
					count: 10, sum: 3.0,
				},
				{
					timestamp: ts2, scale: 0,
					zeroCount: 3, zeroThreshold: 1.5,
					posOffset: 0, posCounts: []uint64{5},
					negOffset: 0, negCounts: []uint64{6},
					count: 14, sum: 10.0,
				},
			},
		},
		{
			name:        "exp.reset.pos_bucket_drop",
			exponential: true,
			expectReset: 1,
			expPoints: []expHistParityDP{
				{
					timestamp: ts1, scale: 0,
					zeroCount: 0, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{8, 0},
					count: 8, sum: 12.0,
				},
				{
					timestamp: ts2, scale: 0,
					zeroCount: 0, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{2, 8},
					count: 10, sum: 40.0,
				},
			},
		},
		{
			name:        "exp.reset.neg_bucket_drop",
			exponential: true,
			expectReset: 1,
			expPoints: []expHistParityDP{
				{
					timestamp: ts1, scale: 0,
					zeroCount: 0, zeroThreshold: 0,
					negOffset: 0, negCounts: []uint64{8, 0},
					count: 8, sum: -12.0,
				},
				{
					timestamp: ts2, scale: 0,
					zeroCount: 0, zeroThreshold: 0,
					negOffset: 0, negCounts: []uint64{2, 8},
					count: 10, sum: -40.0,
				},
			},
		},
		{
			name:        "exp.reset.zero_count_drop",
			exponential: true,
			expectReset: 1,
			expPoints: []expHistParityDP{
				{
					timestamp: ts1, scale: 0,
					zeroCount: 4, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{4},
					count: 8, sum: 6.0,
				},
				{
					timestamp: ts2, scale: 0,
					zeroCount: 1, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{9},
					count: 10, sum: 18.0,
				},
			},
		},
		{
			name:        "exp.reset.start_time",
			exponential: true,
			expectReset: 1,
			expPoints: []expHistParityDP{
				{
					startTime: start1, timestamp: ts1, scale: 0,
					zeroCount: 1, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{2, 3},
					count: 6, sum: 10.0,
				},
				{
					startTime: start2, timestamp: ts2Reset, scale: 0,
					zeroCount: 2, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{4, 5},
					count: 11, sum: 25.0,
				},
			},
		},
		{
			name:        "hist.reset.bucket_drop",
			exponential: false,
			expectReset: 1,
			explicitPoints: []explicitHistParityDP{
				{
					timestamp: ts1,
					bounds:    []float64{10.0, 20.0},
					counts:    []uint64{8, 0, 0},
					count:     8, sum: 40.0,
				},
				{
					timestamp: ts2,
					bounds:    []float64{10.0, 20.0},
					counts:    []uint64{0, 6, 4},
					count:     10, sum: 170.0,
				},
			},
		},
		{
			name:        "hist.reset.start_time",
			exponential: false,
			expectReset: 1,
			explicitPoints: []explicitHistParityDP{
				{
					startTime: start1, timestamp: ts1,
					bounds: []float64{10.0},
					counts: []uint64{2, 3},
					count:  5, sum: 10.0,
				},
				{
					startTime: start2, timestamp: ts2Reset,
					bounds: []float64{10.0},
					counts: []uint64{4, 5},
					count:  9, sum: 22.0,
				},
			},
		},
		{
			name:        "exp.reset.then_normal_diff",
			exponential: true,
			expectReset: 1,
			expPoints: []expHistParityDP{
				{
					timestamp: ts1, scale: 0,
					zeroCount: 0, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{8, 2},
					count: 10, sum: 18.0,
				},
				{
					timestamp: ts2, scale: 0,
					zeroCount: 0, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{2, 3},
					count: 5, sum: 12.0,
				},
				{
					timestamp: ts3, scale: 0,
					zeroCount: 1, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{5, 7},
					count: 13, sum: 30.0,
				},
			},
		},
		{
			name:        "hist.reset.then_normal_diff",
			exponential: false,
			expectReset: 1,
			explicitPoints: []explicitHistParityDP{
				{
					timestamp: ts1,
					bounds:    []float64{10.0, 20.0},
					counts:    []uint64{6, 4, 2},
					count:     12, sum: 140.0,
				},
				{
					timestamp: ts2,
					bounds:    []float64{10.0, 20.0},
					counts:    []uint64{1, 2, 1},
					count:     4, sum: 55.0,
				},
				{
					timestamp: ts3,
					bounds:    []float64{10.0, 20.0},
					counts:    []uint64{3, 5, 3},
					count:     11, sum: 165.0,
				},
			},
		},
		{
			name:        "exp.nonreset.zero_to_nonzero_start",
			exponential: true,
			expectReset: 0,
			expPoints: []expHistParityDP{
				{
					timestamp: ts1, scale: 0,
					zeroCount: 1, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{2, 3},
					count: 6, sum: 10.0,
				},
				{
					startTime: start2, timestamp: ts2Reset, scale: 0,
					zeroCount: 2, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{4, 5},
					count: 11, sum: 25.0,
				},
			},
		},
		{
			name:        "hist.nonreset.zero_to_nonzero_start",
			exponential: false,
			expectReset: 0,
			explicitPoints: []explicitHistParityDP{
				{
					timestamp: ts1,
					bounds:    []float64{10.0, 20.0},
					counts:    []uint64{2, 3, 1},
					count:     6, sum: 65.0,
				},
				{
					startTime: start2, timestamp: ts2Reset,
					bounds: []float64{10.0, 20.0},
					counts: []uint64{4, 6, 2},
					count:  12, sum: 140.0,
				},
			},
		},
		{
			name:        "exp.reset.count_drop",
			exponential: true,
			expectReset: 1,
			expPoints: []expHistParityDP{
				{
					timestamp: ts1, scale: 0,
					zeroCount: 2, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{4, 6},
					count: 12, sum: 24.0,
				},
				{
					timestamp: ts2, scale: 0,
					zeroCount: 1, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{1, 2},
					count: 4, sum: 8.0,
				},
			},
		},
		{
			name:        "hist.reset.count_drop",
			exponential: false,
			expectReset: 1,
			explicitPoints: []explicitHistParityDP{
				{
					timestamp: ts1,
					bounds:    []float64{10.0, 20.0},
					counts:    []uint64{5, 5, 2},
					count:     12, sum: 150.0,
				},
				{
					timestamp: ts2,
					bounds:    []float64{10.0, 20.0},
					counts:    []uint64{1, 2, 1},
					count:     4, sum: 55.0,
				},
			},
		},
		{
			name:        "exp.reset.shrinking_vector",
			exponential: true,
			expectReset: 1,
			expPoints: []expHistParityDP{
				{
					timestamp: ts1, scale: 0,
					zeroCount: 0, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{5},
					count: 5, sum: 7.5,
				},
				{
					timestamp: ts2, scale: 0,
					zeroCount: 6, zeroThreshold: 0,
					count: 6, sum: 0.0,
				},
			},
		},
		{
			name:        "exp.omitted_sum",
			exponential: true,
			expectReset: 0,
			expPoints: []expHistParityDP{
				{
					timestamp: ts1, scale: 0,
					zeroCount: 1, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{2, 3},
					count: 6, omitSum: true,
				},
				{
					timestamp: ts2, scale: 0,
					zeroCount: 2, zeroThreshold: 0,
					posOffset: 0, posCounts: []uint64{5, 4},
					count: 11, omitSum: true,
				},
			},
		},
		{
			name:        "hist.omitted_sum",
			exponential: false,
			expectReset: 0,
			explicitPoints: []explicitHistParityDP{
				{
					timestamp: ts1,
					bounds:    []float64{10.0, 20.0},
					counts:    []uint64{2, 3, 1},
					count:     6, sum: 65.0,
				},
				{
					timestamp: ts2,
					bounds:    []float64{10.0, 20.0},
					counts:    []uint64{4, 5, 2},
					count:     11, omitSum: true,
				},
			},
		},
		{
			name:        "exp.neg_offset_and_scale",
			exponential: true,
			expectReset: 0,
			expPoints: []expHistParityDP{
				{
					timestamp: ts1, scale: -1,
					zeroCount: 0, zeroThreshold: 0,
					posOffset: -2, posCounts: []uint64{3, 4},
					negOffset: -2, negCounts: []uint64{2, 1},
					count: 10, sum: 1.5,
				},
				{
					timestamp: ts2, scale: -2,
					zeroCount: 6, zeroThreshold: 0.25,
					posOffset: -1, posCounts: []uint64{6},
					negOffset: -1, negCounts: []uint64{3},
					count: 15, sum: 2.5,
				},
			},
		},
	}
}

func uint64sToStrings(vals []uint64) []string {
	out := make([]string, len(vals))
	for i, v := range vals {
		out[i] = strconv.FormatUint(v, 10)
	}
	return out
}

func buildHistogramParityRequest(cases []histogramParityCase) (otlpRequest, error) {
	metricsList := make([]any, 0, len(cases))
	for _, tc := range cases {
		if tc.exponential {
			dps := make([]any, 0, len(tc.expPoints))
			for _, p := range tc.expPoints {
				dp := map[string]any{
					"timeUnixNano":  strconv.FormatInt(p.timestamp.UnixNano(), 10),
					"count":         strconv.FormatUint(p.count, 10),
					"scale":         p.scale,
					"zeroCount":     strconv.FormatUint(p.zeroCount, 10),
					"zeroThreshold": p.zeroThreshold,
				}
				if !p.omitSum {
					dp["sum"] = p.sum
				}
				if !p.startTime.IsZero() {
					dp["startTimeUnixNano"] = strconv.FormatInt(p.startTime.UnixNano(), 10)
				}
				if len(p.posCounts) > 0 || p.posOffset != 0 {
					dp["positive"] = map[string]any{
						"offset":       p.posOffset,
						"bucketCounts": uint64sToStrings(p.posCounts),
					}
				}
				if len(p.negCounts) > 0 || p.negOffset != 0 {
					dp["negative"] = map[string]any{
						"offset":       p.negOffset,
						"bucketCounts": uint64sToStrings(p.negCounts),
					}
				}
				dps = append(dps, dp)
			}
			metricsList = append(metricsList, map[string]any{
				"name": tc.name,
				"exponentialHistogram": map[string]any{
					"aggregationTemporality": 2,
					"dataPoints":             dps,
				},
			})
		} else {
			dps := make([]any, 0, len(tc.explicitPoints))
			for _, p := range tc.explicitPoints {
				dp := map[string]any{
					"timeUnixNano":   strconv.FormatInt(p.timestamp.UnixNano(), 10),
					"count":          strconv.FormatUint(p.count, 10),
					"bucketCounts":   uint64sToStrings(p.counts),
					"explicitBounds": p.bounds,
				}
				if !p.omitSum {
					dp["sum"] = p.sum
				}
				if !p.startTime.IsZero() {
					dp["startTimeUnixNano"] = strconv.FormatInt(p.startTime.UnixNano(), 10)
				}
				dps = append(dps, dp)
			}
			metricsList = append(metricsList, map[string]any{
				"name": tc.name,
				"histogram": map[string]any{
					"aggregationTemporality": 2,
					"dataPoints":             dps,
				},
			})
		}
	}

	payload := map[string]any{
		"resourceMetrics": []any{
			map[string]any{
				"resource": map[string]any{
					"attributes": []kvAttr{strAttr("service.name", "histogram-parity-svc")},
				},
				"scopeMetrics": []any{
					map[string]any{
						"scope":   map[string]any{"name": "histogram.parity.scope"},
						"metrics": metricsList,
					},
				},
			},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return otlpRequest{}, err
	}
	return otlpRequest{
		Signal:      "metrics",
		Name:        "histogram-parity/metrics.json",
		ContentType: "application/json",
		Body:        body,
	}, nil
}

func callGoRPC(ctx context.Context, endpoint, method string, params any) (json.RawMessage, error) {
	reqBody, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal rpc %s: %w", method, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/rpc", bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("post rpc %s: %w", method, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read rpc %s response: %w", method, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("rpc %s returned HTTP %d: %s", method, resp.StatusCode, string(body))
	}

	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&envelope); err != nil {
		return nil, fmt.Errorf("decode rpc %s envelope: %w (body=%s)", method, err, string(body))
	}
	if envelope.Error != nil {
		return nil, fmt.Errorf("rpc %s error %d: %s", method, envelope.Error.Code, envelope.Error.Message)
	}
	return envelope.Result, nil
}

func runBloodMetricDetail(ctx context.Context, bloodBin, bloodDB, ddlDir, metricName string) (bloodMetricDetail, error) {
	cmd := exec.CommandContext(ctx, bloodBin,
		"metrics",
		"--db", bloodDB,
		"--ddl-dir", ddlDir,
		"--name", metricName,
		"--detail",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return bloodMetricDetail{}, fmt.Errorf("blood metrics --detail failed for %s: %w\nstderr: %s\nstdout: %s",
			metricName, err, stderr.String(), stdout.String())
	}
	var detail bloodMetricDetail
	if err := json.Unmarshal(stdout.Bytes(), &detail); err != nil {
		return bloodMetricDetail{}, fmt.Errorf("decode blood metric detail for %s: %w\nstdout: %s",
			metricName, err, stdout.String())
	}
	return detail, nil
}

func parseExactUint64Field(raw any, label string) (uint64, error) {
	switch v := raw.(type) {
	case string:
		u, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%s invalid uint64 string %q: %w", label, v, err)
		}
		return u, nil
	case json.Number:
		u, err := strconv.ParseUint(v.String(), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%s invalid uint64 number %q: %w", label, v.String(), err)
		}
		return u, nil
	default:
		return 0, fmt.Errorf("%s expected uint64 string/number, got %T (%v)", label, raw, raw)
	}
}

func parseExactInt64Field(raw any, label string) (int64, error) {
	switch v := raw.(type) {
	case json.Number:
		n, err := v.Int64()
		if err != nil {
			return 0, fmt.Errorf("%s invalid int64 number %q: %w", label, v.String(), err)
		}
		return n, nil
	case string:
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%s invalid int64 string %q: %w", label, v, err)
		}
		return n, nil
	default:
		return 0, fmt.Errorf("%s expected int64 number, got %T (%v)", label, raw, raw)
	}
}

func parseOptFloatField(raw any, label string) (*float64, error) {
	if raw == nil {
		return nil, nil
	}
	switch v := raw.(type) {
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			return nil, fmt.Errorf("%s invalid float number %q: %w", label, v.String(), err)
		}
		return &f, nil
	case float64:
		return &v, nil
	default:
		return nil, fmt.Errorf("%s expected float number or null, got %T (%v)", label, raw, raw)
	}
}

func parseUint64SliceField(raw any, label string) ([]uint64, error) {
	if raw == nil {
		return []uint64{}, nil
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("%s expected array or null, got %T", label, raw)
	}
	out := make([]uint64, len(arr))
	for i, item := range arr {
		u, err := parseExactUint64Field(item, fmt.Sprintf("%s[%d]", label, i))
		if err != nil {
			return nil, err
		}
		out[i] = u
	}
	return out, nil
}

func sumUint64s(vals []uint64) uint64 {
	var total uint64
	for _, v := range vals {
		total += v
	}
	return total
}

func assertNear(t *testing.T, label string, want, got, tol float64) {
	t.Helper()
	if math.IsNaN(want) || math.IsNaN(got) || math.Abs(want-got) > tol {
		t.Errorf("%s mismatch: go=%v blood=%v (diff=%v, tol=%v)", label, want, got, math.Abs(want-got), tol)
	}
}

func assertOptFloatNear(t *testing.T, label string, want, got *float64, tol float64) {
	t.Helper()
	switch {
	case want == nil && got == nil:
		return
	case want == nil:
		t.Errorf("%s mismatch: go=null blood=%v", label, *got)
	case got == nil:
		t.Errorf("%s mismatch: go=%v blood=null", label, *want)
	default:
		assertNear(t, label, *want, *got, tol)
	}
}

func TestOracleCumulativeHistogramParity(t *testing.T) {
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
	outDir := filepath.Join(repoRoot, "blood", "oracle", "out", "histogram-parity")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outDir, err)
	}

	cases := cumulativeHistogramParityCases()
	req, err := buildHistogramParityRequest(cases)
	if err != nil {
		t.Fatalf("build histogram parity request: %v", err)
	}

	goDB := filepath.Join(outDir, "oracle_go.duckdb")
	bloodDB := filepath.Join(outDir, "actual_blood.duckdb")

	if _, err := runGoIngest(ctx, goBin, goDB, []otlpRequest{req}); err != nil {
		t.Fatalf("go ingest failed: %v", err)
	}
	if _, err := runBloodIngest(ctx, bloodBin, bloodDB, ddlDir, []otlpRequest{req}); err != nil {
		t.Fatalf("blood ingest failed: %v", err)
	}

	for _, chk := range checkBloodPureCatalog(ctx, bloodDB) {
		if chk.Pass {
			t.Logf("[PASS] %s", chk.Name)
		} else {
			t.Errorf("[FAIL] %s: %s", chk.Name, chk.Detail)
		}
	}

	goSrv, err := startViewerServer(ctx, goBin, goDB)
	if err != nil {
		t.Fatalf("start go viewer on %s: %v", goDB, err)
	}
	defer goSrv.stop()

	maxNano := strconv.FormatInt(1<<63-1, 10)
	summaryRaw, err := callGoRPC(ctx, goSrv.endpoint, "searchMetricSummaries", []any{"0", maxNano})
	if err != nil {
		t.Fatalf("searchMetricSummaries failed: %v", err)
	}
	var summaries []struct {
		MetricRef string `json:"metricRef"`
		Name      string `json:"name"`
	}
	if err := json.Unmarshal(summaryRaw, &summaries); err != nil {
		t.Fatalf("decode searchMetricSummaries: %v (raw=%s)", err, string(summaryRaw))
	}
	metricRefs := make(map[string]string, len(summaries))
	for _, s := range summaries {
		metricRefs[s.Name] = s.MetricRef
	}

	qs := make([]float64, len(parityQuantiles))
	for i, spec := range parityQuantiles {
		qs[i] = spec.q
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			metricRef, ok := metricRefs[tc.name]
			if !ok {
				t.Fatalf("metric %q not found in Go searchMetricSummaries", tc.name)
			}

			viewRaw, err := callGoRPC(ctx, goSrv.endpoint, "getMetricView", []any{
				metricRef, nil, nil, 1, nil, qs,
			})
			if err != nil {
				t.Fatalf("getMetricView failed for %s: %v", tc.name, err)
			}
			var view map[string]any
			dec := json.NewDecoder(bytes.NewReader(viewRaw))
			dec.UseNumber()
			if err := dec.Decode(&view); err != nil {
				t.Fatalf("decode getMetricView for %s: %v", tc.name, err)
			}
			tsArr, ok := view["timeseries"].([]any)
			if !ok || len(tsArr) != 1 {
				t.Fatalf("expected 1 timeseries from Go, got %v", view["timeseries"])
			}
			tsMap, ok := tsArr[0].(map[string]any)
			if !ok {
				t.Fatalf("expected timeseries[0] object, got %T", tsArr[0])
			}
			dps, ok := tsMap["datapoints"].([]any)
			if !ok || len(dps) != 1 {
				t.Fatalf("expected 1 reduced datapoint from Go, got %v", tsMap["datapoints"])
			}
			dp, ok := dps[0].(map[string]any)
			if !ok {
				t.Fatalf("expected datapoints[0] object, got %T", dps[0])
			}

			blDetail, err := runBloodMetricDetail(ctx, bloodBin, bloodDB, ddlDir, tc.name)
			if err != nil {
				t.Fatalf("%v", err)
			}
			if len(blDetail.Series) != 1 {
				t.Fatalf("expected 1 series from Blood, got %d", len(blDetail.Series))
			}
			blSeries := blDetail.Series[0]

			if blSeries.ResetCount != tc.expectReset {
				t.Errorf("resetCount mismatch: want=%d blood=%d", tc.expectReset, blSeries.ResetCount)
			}

			goCount, err := parseExactUint64Field(dp["count"], "go.count")
			if err != nil {
				t.Fatal(err)
			}
			blCount, err := parseExactUint64Field(blSeries.HistogramCount, "blood.histogramCount")
			if err != nil {
				t.Fatal(err)
			}
			if goCount != blCount {
				t.Errorf("count mismatch: go=%d blood=%d", goCount, blCount)
			}

			goSum, err := parseOptFloatField(dp["sum"], "go.sum")
			if err != nil {
				t.Fatal(err)
			}
			assertOptFloatNear(t, "sum", goSum, blSeries.HistogramSum, 1e-9)

			goMin, err := parseOptFloatField(dp["min"], "go.min")
			if err != nil {
				t.Fatal(err)
			}
			goMax, err := parseOptFloatField(dp["max"], "go.max")
			if err != nil {
				t.Fatal(err)
			}
			if goCount == 0 {
				if goMin != nil || goMax != nil {
					t.Errorf("expected Go extents null when count==0, got min=%v max=%v", goMin, goMax)
				}
				if blSeries.Extents != nil {
					t.Errorf("expected Blood extents absent when count==0, got %+v", *blSeries.Extents)
				}
			} else {
				if goMin == nil || goMax == nil {
					t.Errorf("expected Go extents present when count>0, got min=%v max=%v", goMin, goMax)
				}
				if blSeries.Extents == nil {
					t.Errorf("expected Blood extents present when count>0, got nil")
				}
				if goMin != nil && goMax != nil && blSeries.Extents != nil {
					assertNear(t, "extents.min", *goMin, blSeries.Extents.Min, 1e-9)
					assertNear(t, "extents.max", *goMax, blSeries.Extents.Max, 1e-9)
				}
			}

			goQuantiles, ok := dp["quantiles"].(map[string]any)
			if !ok {
				t.Fatalf("expected Go quantiles object, got %T (%v)", dp["quantiles"], dp["quantiles"])
			}
			// Go's metric_datapoint_view_json applies RFC 7386 json_merge_patch('{}', quantiles),
			// which omits NULL quantile keys when count == 0 and keeps every requested key when count > 0.
			wantGoQuantileLen := len(parityQuantiles)
			if goCount == 0 {
				wantGoQuantileLen = 0
			}
			if len(goQuantiles) != wantGoQuantileLen {
				t.Errorf("Go quantiles count mismatch: want=%d got=%d (%v)", wantGoQuantileLen, len(goQuantiles), goQuantiles)
			}
			if len(blSeries.Quantiles) != len(parityQuantiles) {
				t.Errorf("Blood quantiles count mismatch: want=%d got=%d (%+v)", len(parityQuantiles), len(blSeries.Quantiles), blSeries.Quantiles)
			}
			for _, spec := range parityQuantiles {
				rawGoQ, hasGo := goQuantiles[spec.key]
				var goQ *float64
				if hasGo {
					var err error
					goQ, err = parseOptFloatField(rawGoQ, "go.quantiles."+spec.key)
					if err != nil {
						t.Error(err)
						continue
					}
				} else if goCount > 0 {
					t.Errorf("Go missing quantile key %q", spec.key)
					continue
				}
				var blQ *float64
				foundBl := false
				for _, entry := range blSeries.Quantiles {
					if math.Abs(entry.Q-spec.q) <= 1e-12 {
						blQ = entry.Value
						foundBl = true
						break
					}
				}
				if !foundBl {
					t.Errorf("Blood missing quantile q=%v", spec.q)
					continue
				}
				assertOptFloatNear(t, "quantile["+spec.key+"]", goQ, blQ, 1e-9)
			}

			var blBucketSum uint64
			var blFracSum float64
			blCounts := make([]uint64, len(blSeries.DensityCells))
			for i, cell := range blSeries.DensityCells {
				c, err := parseExactUint64Field(cell.Count, fmt.Sprintf("blood.densityCells[%d].count", i))
				if err != nil {
					t.Fatal(err)
				}
				blCounts[i] = c
				blBucketSum += c
				wantFrac := 0.0
				if blCount > 0 {
					wantFrac = float64(c) / float64(blCount)
				}
				assertNear(t, fmt.Sprintf("blood.densityCells[%d].fraction", i), wantFrac, cell.Fraction, 1e-12)
				blFracSum += cell.Fraction
			}
			if blCount != blBucketSum {
				t.Errorf("Blood mass conservation failed: histogramCount=%d sum(densityCells)=%d", blCount, blBucketSum)
			}
			wantFracSum := 0.0
			if blCount > 0 {
				wantFracSum = 1.0
			}
			assertNear(t, "blood.densityCells.fractionSum", wantFracSum, blFracSum, 1e-12)

			if tc.exponential {
				goScale, err := parseExactInt64Field(dp["scale"], "go.scale")
				if err != nil {
					t.Fatal(err)
				}
				goZero, err := parseExactUint64Field(dp["zeroCount"], "go.zeroCount")
				if err != nil {
					t.Fatal(err)
				}
				goPosOffset, err := parseExactInt64Field(dp["positiveBucketOffset"], "go.positiveBucketOffset")
				if err != nil {
					t.Fatal(err)
				}
				goPosCounts, err := parseUint64SliceField(dp["positiveBucketCounts"], "go.positiveBucketCounts")
				if err != nil {
					t.Fatal(err)
				}
				goNegOffset, err := parseExactInt64Field(dp["negativeBucketOffset"], "go.negativeBucketOffset")
				if err != nil {
					t.Fatal(err)
				}
				goNegCounts, err := parseUint64SliceField(dp["negativeBucketCounts"], "go.negativeBucketCounts")
				if err != nil {
					t.Fatal(err)
				}

				goBucketSum := goZero + sumUint64s(goPosCounts) + sumUint64s(goNegCounts)
				if goCount != goBucketSum {
					t.Errorf("Go mass conservation failed: count=%d zero+pos+neg=%d", goCount, goBucketSum)
				}

				// Blood emits negative (ascending CDF order), zero, then positive.
				var negCells, zeroCells, posCells []bloodDensityCell
				var negCellCounts, zeroCellCounts, posCellCounts []uint64
				phase := 0
				for i, cell := range blSeries.DensityCells {
					switch {
					case cell.Hi < 0:
						if phase > 0 {
							t.Errorf("Blood densityCells[%d] negative bucket appeared out of order: %+v", i, cell)
						}
						negCells = append(negCells, cell)
						negCellCounts = append(negCellCounts, blCounts[i])
					case cell.Lo == 0 && cell.Hi == 0:
						if phase > 1 {
							t.Errorf("Blood densityCells[%d] zero bucket appeared out of order: %+v", i, cell)
						}
						phase = 1
						zeroCells = append(zeroCells, cell)
						zeroCellCounts = append(zeroCellCounts, blCounts[i])
					case cell.Lo > 0:
						phase = 2
						posCells = append(posCells, cell)
						posCellCounts = append(posCellCounts, blCounts[i])
					default:
						t.Errorf("Blood densityCells[%d] has unexpected bounds: %+v", i, cell)
					}
				}

				if len(zeroCells) != 1 {
					t.Errorf("expected exactly 1 Blood zero bucket, got %d (%+v)", len(zeroCells), zeroCells)
				} else if zeroCellCounts[0] != goZero {
					t.Errorf("zeroCount mismatch: go=%d blood=%d", goZero, zeroCellCounts[0])
				}

				baseExp := math.Exp2(float64(-goScale))
				if len(negCells) != len(goNegCounts) {
					t.Errorf("negative bucket len mismatch: go=%d (%v) blood=%d (%+v)",
						len(goNegCounts), goNegCounts, len(negCells), negCells)
				} else {
					for i, cell := range negCells {
						revIdx := len(goNegCounts) - 1 - i
						bucketIdx := goNegOffset + int64(revIdx)
						wantLo := -math.Exp2(baseExp * float64(bucketIdx+1))
						wantHi := -math.Exp2(baseExp * float64(bucketIdx))
						if negCellCounts[i] != goNegCounts[revIdx] {
							t.Errorf("negative bucket[%d] count mismatch (go[%d]): go=%d blood=%d",
								i, revIdx, goNegCounts[revIdx], negCellCounts[i])
						}
						assertNear(t, fmt.Sprintf("negative bucket[%d].lo", i), wantLo, cell.Lo, 1e-12)
						assertNear(t, fmt.Sprintf("negative bucket[%d].hi", i), wantHi, cell.Hi, 1e-12)
					}
				}

				if len(posCells) != len(goPosCounts) {
					t.Errorf("positive bucket len mismatch: go=%d (%v) blood=%d (%+v)",
						len(goPosCounts), goPosCounts, len(posCells), posCells)
				} else {
					for i, cell := range posCells {
						bucketIdx := goPosOffset + int64(i)
						wantLo := math.Exp2(baseExp * float64(bucketIdx))
						wantHi := math.Exp2(baseExp * float64(bucketIdx+1))
						if posCellCounts[i] != goPosCounts[i] {
							t.Errorf("positive bucket[%d] count mismatch: go=%d blood=%d",
								i, goPosCounts[i], posCellCounts[i])
						}
						assertNear(t, fmt.Sprintf("positive bucket[%d].lo", i), wantLo, cell.Lo, 1e-12)
						assertNear(t, fmt.Sprintf("positive bucket[%d].hi", i), wantHi, cell.Hi, 1e-12)
					}
				}
			} else {
				goBucketCounts, err := parseUint64SliceField(dp["bucketCounts"], "go.bucketCounts")
				if err != nil {
					t.Fatal(err)
				}
				goBucketSum := sumUint64s(goBucketCounts)
				if goCount != goBucketSum {
					t.Errorf("Go mass conservation failed: count=%d sum(bucketCounts)=%d", goCount, goBucketSum)
				}
				if len(blCounts) != len(goBucketCounts) {
					t.Errorf("explicit bucket len mismatch: go=%d (%v) blood=%d (%v)",
						len(goBucketCounts), goBucketCounts, len(blCounts), blCounts)
				} else {
					for i := range goBucketCounts {
						if blCounts[i] != goBucketCounts[i] {
							t.Errorf("explicit bucket[%d] count mismatch: go=%d blood=%d",
								i, goBucketCounts[i], blCounts[i])
						}
					}
				}
			}
		})
	}
}
