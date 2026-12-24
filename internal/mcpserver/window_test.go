package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveWindowAndFormatLine(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	const (
		minNs = "1792425600000000000" // 2026-10-19T16:00:00Z
		maxNs = "1792454400000000000" // 2026-10-20T00:00:00Z
	)
	ds := &dynamicQueryDataSource{
		onQuery: func(sql string, _ uint64) (json.RawMessage, error) {
			return mustJSON(t, map[string]any{
				"columns": []queryColumn{
					{Name: "spans_min", Type: "VARCHAR"}, {Name: "spans_max", Type: "VARCHAR"},
					{Name: "logs_min", Type: "VARCHAR"}, {Name: "logs_max", Type: "VARCHAR"},
					{Name: "metrics_min", Type: "VARCHAR"}, {Name: "metrics_max", Type: "VARCHAR"},
				},
				"rows":      [][]any{{minNs, maxNs, minNs, maxNs, minNs, maxNs}},
				"truncated": false,
			}), nil
		},
	}

	t.Run("default 1h at latest shows stored from nudge", func(t *testing.T) {
		w, err := resolveWindow(ctx, ds, timeWindowInput{}, scopeAll, false, now)
		require.NoError(t, err)
		assert.True(t, w.IsDefault1h)
		assert.Equal(t, "Window: 2026-10-19T23:00:00Z..2026-10-20T00:00:00Z (1h at latest, stored from 2026-10-19T16:00:00Z, pass allTime: true for all)", formatWindowLine(w))
	})

	t.Run("shifted latest-1h with since 5m and canonical casing", func(t *testing.T) {
		w, err := resolveWindow(ctx, ds, timeWindowInput{Anchor: "latest-1h", Since: "5m"}, scopeMetrics, false, now)
		require.NoError(t, err)
		assert.False(t, w.IsDefault1h)
		assert.Equal(t, "Window: 2026-10-19T22:55:00Z..2026-10-19T23:00:00Z (5m at latest-1h)", formatWindowLine(w))

		wUpper, err := resolveWindow(ctx, ds, timeWindowInput{Anchor: " LATEST-1h ", Since: "5m"}, scopeMetrics, false, now)
		require.NoError(t, err)
		assert.Equal(t, "Window: 2026-10-19T22:55:00Z..2026-10-19T23:00:00Z (5m at latest-1h)", formatWindowLine(wUpper))
	})

	t.Run("allTime returns all stored bounds", func(t *testing.T) {
		w, err := resolveWindow(ctx, ds, timeWindowInput{AllTime: true}, scopeAll, false, now)
		require.NoError(t, err)
		assert.False(t, w.HasStart)
		assert.False(t, w.HasEnd)
		assert.Equal(t, "Window: 2026-10-19T16:00:00Z..2026-10-20T00:00:00Z (all stored)", formatWindowLine(w))
	})

	t.Run("redundant combinations normalized cleanly", func(t *testing.T) {
		w, err := resolveWindow(ctx, ds, timeWindowInput{AllTime: true, Since: "5m"}, scopeAll, false, now)
		require.NoError(t, err)
		assert.Equal(t, "Window: 2026-10-19T23:55:00Z..2026-10-20T00:00:00Z (5m at latest)", formatWindowLine(w))

		w, err = resolveWindow(ctx, ds, timeWindowInput{
			AllTime:   true,
			StartTime: "2026-10-19T18:00:00Z",
			EndTime:   "2026-10-19T19:00:00Z",
			Anchor:    " LATEST ",
		}, scopeAll, false, now)
		require.NoError(t, err)
		assert.Equal(t, "Window: 2026-10-19T18:00:00Z..2026-10-19T19:00:00Z", formatWindowLine(w))

		w, err = resolveWindow(ctx, ds, timeWindowInput{
			StartTime: "2026-10-19T18:00:00Z",
			EndTime:   "2026-10-19T19:00:00Z",
			Anchor:    "Now",
		}, scopeAll, false, now)
		require.NoError(t, err)
		assert.Equal(t, "Window: 2026-10-19T18:00:00Z..2026-10-19T19:00:00Z", formatWindowLine(w))

		w, err = resolveWindow(ctx, ds, timeWindowInput{
			AllTime: true,
			Anchor:  "latest",
		}, scopeAll, false, now)
		require.NoError(t, err)
		assert.False(t, w.HasStart)
		assert.False(t, w.HasEnd)
		assert.Equal(t, "Window: 2026-10-19T16:00:00Z..2026-10-20T00:00:00Z (all stored)", formatWindowLine(w))

		w, err = resolveWindow(ctx, ds, timeWindowInput{
			AllTime: true,
			Anchor:  " NOW ",
		}, scopeAll, false, now)
		require.NoError(t, err)
		assert.False(t, w.HasStart)
		assert.False(t, w.HasEnd)
		assert.Equal(t, "Window: 2026-10-19T16:00:00Z..2026-10-20T00:00:00Z (all stored)", formatWindowLine(w))

		hasNarrowingBaseAnchor, err := validateTimeWindowInputSyntax(timeWindowInput{AllTime: true, Anchor: "latest"})
		require.NoError(t, err)
		assert.False(t, hasNarrowingBaseAnchor)

		w, err = resolveWindow(ctx, ds, timeWindowInput{
			Anchor: "2026-10-20T00:00:00Z",
		}, scopeAll, false, now)
		require.NoError(t, err)
		assert.Equal(t, "Window: 2026-10-19T23:00:00Z..2026-10-20T00:00:00Z", formatWindowLine(w))

		w, err = resolveWindow(ctx, ds, timeWindowInput{
			Anchor: "2026-10-20T00:00:00Z",
			Since:  "12h",
		}, scopeAll, false, now)
		require.NoError(t, err)
		assert.Equal(t, "Window: 2026-10-19T12:00:00Z..2026-10-20T00:00:00Z", formatWindowLine(w))

		w, err = resolveWindow(ctx, ds, timeWindowInput{
			EndTime: "2026-10-20T00:00:00Z",
			Anchor:  maxNs,
			Since:   "1h",
		}, scopeAll, false, now)
		require.NoError(t, err)
		assert.Equal(t, "Window: 2026-10-19T23:00:00Z..2026-10-20T00:00:00Z", formatWindowLine(w))

		w, err = resolveWindow(ctx, ds, timeWindowInput{
			EndTime: "2026-10-20T00:00:00Z",
			Since:   "2h",
			Anchor:  "latest",
		}, scopeAll, false, now)
		require.NoError(t, err)
		assert.Equal(t, "Window: 2026-10-19T22:00:00Z..2026-10-20T00:00:00Z", formatWindowLine(w))

		w, err = resolveWindow(ctx, ds, timeWindowInput{
			StartTime: "2026-10-19T18:00:00Z",
			Since:     "2h",
			Anchor:    "NOW",
		}, scopeAll, false, now)
		require.NoError(t, err)
		assert.Equal(t, "Window: 2026-10-19T18:00:00Z..2026-10-19T20:00:00Z", formatWindowLine(w))

		hasNarrowing, err := validateTimeWindowInputSyntax(timeWindowInput{AllTime: true, Since: "15m"})
		require.NoError(t, err)
		assert.True(t, hasNarrowing)
	})

	t.Run("invalid combinations and bad syntax rejected", func(t *testing.T) {
		_, err := resolveWindow(ctx, ds, timeWindowInput{AllTime: true, StartTime: "bogus"}, scopeAll, false, now)
		assert.ErrorContains(t, err, "startTime:")
		_, err = resolveWindow(ctx, ds, timeWindowInput{Anchor: "latest", StartTime: "2026-10-19T18:00:00Z"}, scopeAll, false, now)
		assert.ErrorContains(t, err, "anchor cannot be combined")
		_, err = resolveWindow(ctx, ds, timeWindowInput{
			Anchor:    "latest-1h",
			StartTime: "2026-10-19T18:00:00Z",
			EndTime:   "2026-10-19T19:00:00Z",
		}, scopeAll, false, now)
		assert.ErrorContains(t, err, "anchor cannot be combined")
		_, err = resolveWindow(ctx, ds, timeWindowInput{Since: "5m", StartTime: "2026-10-19T18:00:00Z", EndTime: "2026-10-19T19:00:00Z"}, scopeAll, false, now)
		assert.ErrorContains(t, err, "since cannot be combined with both")
		_, err = resolveWindow(ctx, ds, timeWindowInput{
			EndTime: "2026-10-20T00:00:00Z",
			Anchor:  "2026-10-19T23:00:00Z",
		}, scopeAll, false, now)
		assert.ErrorContains(t, err, "conflicts with endTime")
		_, err = resolveWindow(ctx, ds, timeWindowInput{
			StartTime: "2026-10-19T18:00:00Z",
			Anchor:    "2026-10-19T19:00:00Z",
		}, scopeAll, false, now)
		assert.ErrorContains(t, err, "cannot be combined with startTime")
		_, err = resolveWindow(ctx, ds, timeWindowInput{Anchor: "bogus-anchor"}, scopeAll, false, now)
		assert.ErrorContains(t, err, "RFC3339 or Unix-ns timestamp")

		overflowIn := timeWindowInput{StartTime: "18446744073709551615", Since: "1h"}
		_, syntaxErr := validateTimeWindowInputSyntax(overflowIn)
		_, resolveErr := resolveWindow(ctx, ds, overflowIn, scopeAll, false, now)
		require.Error(t, syntaxErr)
		require.Error(t, resolveErr)
		assert.ErrorContains(t, syntaxErr, "exceeds supported nanosecond range")
		assert.Equal(t, syntaxErr.Error(), resolveErr.Error())
	})
}

func TestParseWhereSpecs(t *testing.T) {
	specs, err := parseWhereSpecs([]string{"http.route=/api/orders", "span.status=500", "resource.attributes.env=prod"}, "traces", []string{"span", "resource", "scope"})
	require.NoError(t, err)
	require.Len(t, specs, 3)
	assert.Equal(t, whereSpec{Key: "http.route", Value: "/api/orders"}, specs[0])
	assert.Equal(t, whereSpec{Scope: "span", Key: "status", Value: "500"}, specs[1])
	assert.Equal(t, whereSpec{Scope: "resource", Key: "env", Value: "prod"}, specs[2])

	_, err = parseWhereSpecs([]string{"log.body=err"}, "traces", []string{"span", "resource"})
	assert.ErrorContains(t, err, "not valid for traces")

	ns, err := parseDurationOrNs("5m")
	require.NoError(t, err)
	assert.Equal(t, uint64(5*time.Minute), ns)
}

func TestDiscoverTelemetryKinds(t *testing.T) {
	ctx := context.Background()
	const svcRef = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	ds := &dynamicQueryDataSource{
		stubDataSource: stubDataSource{
			rpc: map[string]json.RawMessage{
				stubKey("discoverTelemetry", map[string]any{
					"options": map[string]any{
						"kind":            "connections",
						"serviceIdentity": svcRef,
						"limit":           151,
						"offset":          uint64(0),
					},
				}): json.RawMessage(`{
					"rows": [[{
						"source": {"serviceIdentity": "` + svcRef + `", "serviceName": "api"},
						"target": {"serviceIdentity": "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210", "serviceName": "orders"},
						"spanCount": 12,
						"traceCount": 8,
						"errorSpanCount": 2
					}]]
				}`),
				stubKey("discoverTelemetry", map[string]any{
					"options": map[string]any{
						"kind":            "connections",
						"serviceIdentity": svcRef,
						"limit":           11,
						"offset":          uint64(0),
					},
				}): json.RawMessage(`{
					"rows": [[{
						"source": {"serviceIdentity": "` + svcRef + `", "serviceName": "api"},
						"target": {"serviceIdentity": "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210", "serviceName": "orders"},
						"spanCount": 12,
						"traceCount": 8,
						"errorSpanCount": 2
					}]]
				}`),
			},
		},
		onQuery: func(sql string, _ uint64) (json.RawMessage, error) {
			switch {
			case strings.Contains(sql, "spans_min"):
				return mustJSON(t, map[string]any{
					"columns": []queryColumn{
						{Name: "spans_min", Type: "VARCHAR"}, {Name: "spans_max", Type: "VARCHAR"},
						{Name: "logs_min", Type: "VARCHAR"}, {Name: "logs_max", Type: "VARCHAR"},
						{Name: "metrics_min", Type: "VARCHAR"}, {Name: "metrics_max", Type: "VARCHAR"},
					},
					"rows":      [][]any{{nil, nil, nil, nil, nil, nil}},
					"truncated": false,
				}), nil
			case strings.Contains(sql, "serviceIdentity"):
				return mustJSON(t, map[string]any{
					"columns": []queryColumn{{Name: "entry", Type: "JSON"}},
					"rows": [][]any{{map[string]any{
						"serviceIdentity": svcRef, "serviceName": "api", "serviceNamespace": "",
						"traceCount": 8, "spanCount": 12, "errorSpanCount": 2,
						"logCount": 0, "errorLogCount": 0, "metricCount": 1, "dataPointCount": 5,
					}}},
					"truncated": false,
				}), nil
			case strings.Contains(sql, "relativeFrequency"):
				return mustJSON(t, map[string]any{
					"columns": []queryColumn{{Name: "entry", Type: "JSON"}},
					"rows": [][]any{{map[string]any{
						"value": map[string]any{"kind": "string", "value": "POST"}, "count": 9, "relativeFrequency": 0.75,
					}}},
					"truncated": false,
				}), nil
			default:
				return mustJSON(t, map[string]any{
					"columns": []queryColumn{{Name: "entry", Type: "JSON"}},
					"rows": [][]any{{map[string]any{
						"key": "http.method", "kind": "string",
						"foundOn": []map[string]string{{"signal": "traces", "ownerType": "span"}},
					}}},
					"truncated": false,
				}), nil
			}
		},
	}

	svcRes := handleDiscoverTelemetry(ctx, ds, json.RawMessage(`{"kind":"services","allTime":true}`), false)
	assert.False(t, svcRes.IsError)
	assert.Contains(t, textFromCallResult(t, svcRes), "api | 8 traces, 12 spans (2 errors)")

	connRes := handleDiscoverTelemetry(ctx, ds, json.RawMessage(`{"kind":"connections","serviceName":"api","allTime":true}`), false)
	assert.False(t, connRes.IsError)
	assert.Contains(t, textFromCallResult(t, connRes), "api -> orders | 12 spans, 8 traces, 2 errors")

	connHighLimitRes := handleDiscoverTelemetry(ctx, ds, json.RawMessage(`{"kind":"connections","serviceName":"api","limit":150,"allTime":true}`), false)
	assert.False(t, connHighLimitRes.IsError)
	assert.Contains(t, textFromCallResult(t, connHighLimitRes), "api -> orders | 12 spans, 8 traces, 2 errors")

	keysRes := handleDiscoverTelemetry(ctx, ds, json.RawMessage(`{"kind":"attributeKeys","signals":["traces"],"allTime":true}`), false)
	assert.False(t, keysRes.IsError)
	assert.Contains(t, textFromCallResult(t, keysRes), "http.method (string) | traces/span")

	valsRes := handleDiscoverTelemetry(ctx, ds, json.RawMessage(`{"kind":"attributeValues","attributeKey":"http.method","signals":["traces"],"allTime":true}`), false)
	assert.False(t, valsRes.IsError)
	assert.Contains(t, textFromCallResult(t, valsRes), `9 (75.0%)`)

	missingKey := handleDiscoverTelemetry(ctx, ds, json.RawMessage(`{"kind":"attributeValues"}`), false)
	assert.True(t, missingKey.IsError)
	assert.Contains(t, textFromCallResult(t, missingKey), "attributeKey is required")
}

func TestDiscoverTelemetryTruncationFooters(t *testing.T) {
	ctx := context.Background()
	const svcRefA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	const svcRefB = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"

	var manyServices [][]any
	var manyConnRows [][]any
	var manyKeyRows [][]any
	var manyValRows [][]any
	for i := range 201 {
		id := svcRefA
		targetID := svcRefB + "-" + time.Duration(i).String()
		name := "svc-a"
		if i > 0 {
			id = targetID
			name = "svc-b-" + time.Duration(i).String()
		}
		manyServices = append(manyServices, []any{map[string]any{
			"serviceIdentity": id,
			"serviceName":     name,
			"traceCount":      10,
			"spanCount":       20,
		}})
		manyConnRows = append(manyConnRows, []any{map[string]any{
			"source":         map[string]any{"serviceIdentity": svcRefA, "serviceName": "svc-a"},
			"target":         map[string]any{"serviceIdentity": targetID, "serviceName": name},
			"spanCount":      10,
			"traceCount":     5,
			"errorSpanCount": 0,
		}})
		manyKeyRows = append(manyKeyRows, []any{map[string]any{
			"key":     "attr." + name,
			"kind":    "string",
			"foundOn": []map[string]string{{"signal": "traces", "ownerType": "span"}},
		}})
		manyValRows = append(manyValRows, []any{map[string]any{
			"value":             map[string]any{"kind": "string", "value": name},
			"count":             5,
			"relativeFrequency": 0.01,
		}})
	}

	ds := &dynamicQueryDataSource{
		stubDataSource: stubDataSource{
			rpc: map[string]json.RawMessage{
				stubKey("discoverTelemetry", map[string]any{
					"options": map[string]any{
						"kind":            "connections",
						"serviceIdentity": svcRefA,
						"limit":           2,
						"offset":          uint64(0),
					},
				}): mustJSON(t, map[string]any{"rows": manyConnRows[:2]}),
				stubKey("discoverTelemetry", map[string]any{
					"options": map[string]any{
						"kind":            "connections",
						"serviceIdentity": svcRefA,
						"limit":           201,
						"offset":          uint64(0),
					},
				}): mustJSON(t, map[string]any{"rows": manyConnRows}),
			},
		},
		onQuery: func(sql string, limit uint64) (json.RawMessage, error) {
			switch {
			case strings.Contains(sql, "spans_min"):
				return mustJSON(t, map[string]any{
					"columns": []queryColumn{
						{Name: "spans_min", Type: "VARCHAR"}, {Name: "spans_max", Type: "VARCHAR"},
						{Name: "logs_min", Type: "VARCHAR"}, {Name: "logs_max", Type: "VARCHAR"},
						{Name: "metrics_min", Type: "VARCHAR"}, {Name: "metrics_max", Type: "VARCHAR"},
					},
					"rows":      [][]any{{nil, nil, nil, nil, nil, nil}},
					"truncated": false,
				}), nil
			case strings.Contains(sql, "serviceIdentity"):
				rows := manyServices
				if int(limit) < len(rows) {
					rows = rows[:limit]
				}
				return mustJSON(t, map[string]any{
					"columns":   []queryColumn{{Name: "entry", Type: "JSON"}},
					"rows":      rows,
					"truncated": false,
				}), nil
			case strings.Contains(sql, "relativeFrequency"):
				rows := manyValRows
				if int(limit) < len(rows) {
					rows = rows[:limit]
				}
				return mustJSON(t, map[string]any{
					"columns":   []queryColumn{{Name: "entry", Type: "JSON"}},
					"rows":      rows,
					"truncated": false,
				}), nil
			default:
				rows := manyKeyRows
				if int(limit) < len(rows) {
					rows = rows[:limit]
				}
				return mustJSON(t, map[string]any{
					"columns":   []queryColumn{{Name: "entry", Type: "JSON"}},
					"rows":      rows,
					"truncated": false,
				}), nil
			}
		},
	}
	for _, tc := range []struct {
		name string
		raw1 string
		rawM string
	}{
		{
			name: "services",
			raw1: `{"kind":"services","limit":1,"allTime":true}`,
			rawM: `{"kind":"services","limit":200,"allTime":true}`,
		},
		{
			name: "connections",
			raw1: `{"kind":"connections","serviceName":"svc-a","limit":1,"allTime":true}`,
			rawM: `{"kind":"connections","serviceName":"svc-a","limit":200,"allTime":true}`,
		},
		{
			name: "attributeKeys",
			raw1: `{"kind":"attributeKeys","signals":["traces"],"limit":1,"allTime":true}`,
			rawM: `{"kind":"attributeKeys","signals":["traces"],"limit":200,"allTime":true}`,
		},
		{
			name: "attributeValues",
			raw1: `{"kind":"attributeValues","attributeKey":"http.method","signals":["traces"],"limit":1,"allTime":true}`,
			rawM: `{"kind":"attributeValues","attributeKey":"http.method","signals":["traces"],"limit":200,"allTime":true}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res1 := handleDiscoverTelemetry(ctx, ds, json.RawMessage(tc.raw1), false)
			require.False(t, res1.IsError)
			text1 := textFromCallResult(t, res1)
			assert.Contains(t, text1, "Pass a higher limit (up to 200)")

			resMax := handleDiscoverTelemetry(ctx, ds, json.RawMessage(tc.rawM), false)
			require.False(t, resMax.IsError)
			textMax := textFromCallResult(t, resMax)
			assert.Contains(t, textMax, "(max limit 200)")
			assert.NotContains(t, textMax, "Pass a higher limit")
		})
	}
}
