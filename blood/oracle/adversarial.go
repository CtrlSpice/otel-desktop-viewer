//go:build blood_oracle

package oracle

import (
	"encoding/json"
	"fmt"
)

type kvAttr struct {
	Key   string   `json:"key"`
	Value anyValue `json:"value"`
}

type anyValue struct {
	StringValue *string    `json:"stringValue,omitempty"`
	BoolValue   *bool      `json:"boolValue,omitempty"`
	IntValue    *string    `json:"intValue,omitempty"`
	DoubleValue *float64   `json:"doubleValue,omitempty"`
	ArrayValue  *arrayVal  `json:"arrayValue,omitempty"`
	KvlistValue *kvlistVal `json:"kvlistValue,omitempty"`
}

type arrayVal struct {
	Values []anyValue `json:"values"`
}

type kvlistVal struct {
	Values []kvAttr `json:"values"`
}

func strAttr(k, v string) kvAttr {
	return kvAttr{Key: k, Value: anyValue{StringValue: &v}}
}

func intAttr(k, v string) kvAttr {
	return kvAttr{Key: k, Value: anyValue{IntValue: &v}}
}

func boolAttr(k string, v bool) kvAttr {
	return kvAttr{Key: k, Value: anyValue{BoolValue: &v}}
}

func dblAttr(k string, v float64) kvAttr {
	return kvAttr{Key: k, Value: anyValue{DoubleValue: &v}}
}

func mapAttr(k string, vals ...kvAttr) kvAttr {
	return kvAttr{Key: k, Value: anyValue{KvlistValue: &kvlistVal{Values: vals}}}
}

func arrAttr(k string, vals ...anyValue) kvAttr {
	return kvAttr{Key: k, Value: anyValue{ArrayValue: &arrayVal{Values: vals}}}
}

func sv(v string) anyValue {
	return anyValue{StringValue: &v}
}

func iv(v string) anyValue {
	return anyValue{IntValue: &v}
}

// buildAdversarialRequests builds a multi-batch adversarial corpus exercising:
//   - Secret redaction matching internal/redaction/policy.yaml (blocked keys, blocked values,
//     overlapping/adjacent secrets, map key collision disambiguation, blocked key overwriting
//     int/bool/map values, safe lookalike keys preserved)
//   - > 2^53 64-bit nanosecond timestamps and int64 boundary attributes
//   - Multi-batch same-trace_id spans with overlapping tokens
//   - All 4 metric types (gauge, sum, histogram + exemplar, exponential histogram)
//   - Rich log bodies
func buildAdversarialRequests() ([]otlpRequest, error) {
	// Nanosecond timestamps clearly above 2^53 (9007199254740992).
	const (
		tsRootStart = "1795000000000000123"
		tsRootEnd   = "1795000000500000987"
		tsChildS    = "1795000000100000333"
		tsChildE    = "1795000000400000777"
		tsEvent     = "1795000000200000555"
		tsLog       = "1795000000250000666"
		tsLogObs    = "1795000000250000777"
		tsMetricS   = "1795000000000000001"
		tsMetric    = "1795000000600000999"
		tsExemplar  = "1795000000550000888"

		sharedTraceID = "11223344556677889900aabbccddeeff"
		rootSpanID    = "0102030405060708"
		childSpanID   = "1112131415161718"
		linkTraceID   = "ffeeddccbbaa99887766554433221100"
		linkSpanID    = "8877665544332211"

		openAIKey   = "sk-proj-abcdefghijklmnopqrstuvwxyz0123456789"
		awsKey      = "AKIAIOSFODNN7EXAMPLE"
		jwtSample   = "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U"
		credURL     = "postgres://alice:hunter2@db.local:5432/app"
		bearerVal   = "Bearer secret-bearer-123456"
		basicVal    = "Basic dXNlcjpwYXNzMTIzNA=="
		pemKey      = "-----BEGIN PRIVATE KEY-----\nMIIBVQIBADANBgkqhkiG9w0\n-----END PRIVATE KEY-----"
		adjacentVal = "prefix " + bearerVal + " " + credURL + " " + openAIKey + " suffix"
		overlapVal  = "authorization: Bearer abc123def456 Bearer xyz789ghi012"
		scalarAssgn = "debug password=\"s3cr3t!\" token=tok_value_999 done"
		nestedAssgn = `payload {"api_key": {"nested": "should-mask"}}`
	)

	resourceAttrs := []kvAttr{
		strAttr("service.name", "adv-svc"),
		strAttr("service.namespace", "oracle"),
		strAttr("deployment.environment", "test"),
		strAttr("api_key", "res-secret-key-001"),
		strAttr("request.id", "req-safe-001"),
	}
	scopeAttrs := []kvAttr{
		strAttr("scope.note", "shared_token_alpha"),
		strAttr("client_secret", "scope-secret-002"),
	}

	// Batch 1: root span with redaction, >2^53 int64 attributes, map collisions, events, links.
	tracesBatch1 := map[string]any{
		"resourceSpans": []any{
			map[string]any{
				"resource": map[string]any{"attributes": resourceAttrs},
				"scopeSpans": []any{
					map[string]any{
						"scope": map[string]any{
							"name":       "adv.tracer",
							"version":    "1.2.3",
							"attributes": scopeAttrs,
						},
						"spans": []any{
							map[string]any{
								"traceId":           sharedTraceID,
								"spanId":            rootSpanID,
								"traceState":        "congo=t61rcWkgMzE",
								"name":              "POST /checkout/order",
								"kind":              2,
								"startTimeUnixNano": tsRootStart,
								"endTimeUnixNano":   tsRootEnd,
								"flags":             257,
								"attributes": []kvAttr{
									// Safe lookalikes that must remain unredacted
									strAttr("http.route", "/checkout/order"),
									strAttr("token.note", "shared_token_alpha"),
									intAttr("gen_ai.usage.input_tokens", "1234"),
									intAttr("gen_ai.usage.output_tokens", "567"),
									strAttr("accessibility.mode", "high-contrast"),
									strAttr("session.label", "not-a-secret"),
									// Blocked keys over diverse value types -> "****"
									strAttr("authorization", bearerVal),
									strAttr("proxy_authorization", basicVal),
									strAttr("api_key", "raw-api-key"),
									strAttr("userPassword", "hunter2"),
									strAttr("dbApiKey", "db-secret"),
									strAttr("access", "acc-val"),
									strAttr("refresh", "ref-val"),
									strAttr("set-cookie", "sid=xyz"),
									intAttr("password", "9007199254740993"),
									boolAttr("client_secret", true),
									dblAttr("signing_key", 42.5),
									mapAttr("encryption_key", strAttr("k", "v"), intAttr("ver", "2")),
									arrAttr("auth_token", sv("a"), sv("b")),
									// Blocked value patterns inside safe keys
									strAttr("note.bearer", bearerVal),
									strAttr("note.basic", basicVal),
									strAttr("note.url", credURL),
									strAttr("note.openai", openAIKey),
									strAttr("note.aws", awsKey),
									strAttr("note.jwt", jwtSample),
									strAttr("note.pem", pemKey),
									strAttr("note.adjacent", adjacentVal),
									strAttr("note.overlap", overlapVal),
									strAttr("note.scalar", scalarAssgn),
									strAttr("note.nested", nestedAssgn),
									// Map key collision disambiguation (case variants + blocked key inside map)
									mapAttr("http.request.headers",
										strAttr("authorization", "Bearer map-lower"),
										strAttr("Authorization", "Bearer map-title"),
										strAttr("x-custom", "visible-value"),
										intAttr("api_key", "12345"),
									),
									// > 2^53 and int64 boundary values
									intAttr("big.pos", "9007199254740993"),
									intAttr("big.neg", "-9007199254740993"),
									intAttr("big.max", "9223372036854775807"),
									intAttr("big.min", "-9223372036854775808"),
									arrAttr("big.array", iv("9007199254740993"), iv("-9223372036854775808"), sv("clean")),
								},
								"events": []any{
									map[string]any{
										"timeUnixNano": tsEvent,
										"name":         "payment.attempt",
										"attributes": []kvAttr{
											strAttr("event.note", "shared_token_alpha "+credURL),
											strAttr("api_key", "event-secret"),
											intAttr("event.big", "9007199254740993"),
										},
									},
								},
								"links": []any{
									map[string]any{
										"traceId":    linkTraceID,
										"spanId":     linkSpanID,
										"traceState": "rojo=00f067aa0ba902b7",
										"flags":      1,
										"attributes": []kvAttr{
											strAttr("link.note", bearerVal),
											strAttr("password", "link-secret"),
										},
									},
								},
								"status": map[string]any{
									"code":    2,
									"message": "upstream failed with " + openAIKey,
								},
							},
						},
					},
				},
			},
		},
	}

	// Batch 2: child span with SAME trace_id and overlapping tokens (must NOT create duplicate search_token_postings).
	tracesBatch2 := map[string]any{
		"resourceSpans": []any{
			map[string]any{
				"resource": map[string]any{"attributes": resourceAttrs},
				"scopeSpans": []any{
					map[string]any{
						"scope": map[string]any{
							"name":       "adv.tracer",
							"version":    "1.2.3",
							"attributes": scopeAttrs,
						},
						"spans": []any{
							map[string]any{
								"traceId":           sharedTraceID,
								"spanId":            childSpanID,
								"parentSpanId":      rootSpanID,
								"name":              "DB query order",
								"kind":              3,
								"startTimeUnixNano": tsChildS,
								"endTimeUnixNano":   tsChildE,
								"flags":             1,
								"attributes": []kvAttr{
									strAttr("http.route", "/checkout/order"),
									strAttr("token.note", "shared_token_alpha"),
									strAttr("child.marker", "child_only_beta"),
									strAttr("db.system", "postgresql"),
									strAttr("db.dsn", credURL),
									intAttr("db.row_id", "9223372036854775807"),
								},
								"status": map[string]any{"code": 1},
							},
						},
					},
				},
			},
		},
	}

	logsBatch := map[string]any{
		"resourceLogs": []any{
			map[string]any{
				"resource": map[string]any{"attributes": resourceAttrs},
				"scopeLogs": []any{
					map[string]any{
						"scope": map[string]any{
							"name":       "adv.logger",
							"version":    "0.9.0",
							"attributes": scopeAttrs,
						},
						"logRecords": []any{
							map[string]any{
								"timeUnixNano":         tsLog,
								"observedTimeUnixNano": tsLogObs,
								"severityNumber":       17,
								"severityText":         "ERROR",
								"traceId":              sharedTraceID,
								"spanId":               rootSpanID,
								"eventName":            "auth.failure",
								"flags":                1,
								"body": map[string]any{
									"stringValue": "auth error: " + bearerVal + " url=" + credURL,
								},
								"attributes": []kvAttr{
									strAttr("userPassword", "log-secret"),
									intAttr("log.big", "-9007199254740993"),
									strAttr("log.note", "shared_token_alpha"),
								},
							},
							map[string]any{
								"timeUnixNano":         tsLogObs,
								"observedTimeUnixNano": tsLogObs,
								"severityNumber":       9,
								"severityText":         "INFO",
								"body": map[string]any{
									"kvlistValue": map[string]any{
										"values": []kvAttr{
											strAttr("msg", "structured log"),
											strAttr("api_key", "nested-log-secret"),
											intAttr("count", "9007199254740993"),
											strAttr("url", credURL),
										},
									},
								},
								"attributes": []kvAttr{
									strAttr("safe.key", "plain"),
									strAttr("cookie", "abc=123"),
								},
							},
						},
					},
				},
			},
		},
	}

	metricsBatch := map[string]any{
		"resourceMetrics": []any{
			map[string]any{
				"resource": map[string]any{"attributes": resourceAttrs},
				"scopeMetrics": []any{
					map[string]any{
						"scope": map[string]any{
							"name":       "adv.meter",
							"version":    "2.0.0",
							"attributes": scopeAttrs,
						},
						"metrics": []any{
							map[string]any{
								"name":        "adv.queue.depth",
								"description": "current depth",
								"unit":        "{items}",
								"metadata": []kvAttr{
									strAttr("owner", "platform"),
									strAttr("api_key", "meta-secret"),
								},
								"gauge": map[string]any{
									"dataPoints": []any{
										map[string]any{
											"startTimeUnixNano": tsMetricS,
											"timeUnixNano":      tsMetric,
											"asInt":             "9007199254740993",
											"attributes": []kvAttr{
												strAttr("queue", "orders"),
												strAttr("secret", "dp-secret"),
											},
										},
									},
								},
							},
							map[string]any{
								"name":        "adv.requests.total",
								"description": "total requests",
								"unit":        "{request}",
								"sum": map[string]any{
									"aggregationTemporality": 2,
									"isMonotonic":            true,
									"dataPoints": []any{
										map[string]any{
											"startTimeUnixNano": tsMetricS,
											"timeUnixNano":      tsMetric,
											"asDouble":          123.5,
											"attributes": []kvAttr{
												strAttr("http.route", "/checkout/order"),
											},
										},
									},
								},
							},
							map[string]any{
								"name":        "adv.request.duration",
								"description": "request latency",
								"unit":        "ms",
								"histogram": map[string]any{
									"aggregationTemporality": 2,
									"dataPoints": []any{
										map[string]any{
											"startTimeUnixNano": tsMetricS,
											"timeUnixNano":      tsMetric,
											"count":             "3",
											"sum":               150.0,
											"min":               10.0,
											"max":               100.0,
											"bucketCounts":      []string{"1", "1", "1", "0"},
											"explicitBounds":    []float64{20.0, 60.0, 120.0},
											"attributes": []kvAttr{
												strAttr("method", "POST"),
											},
											"exemplars": []any{
												map[string]any{
													"timeUnixNano": tsExemplar,
													"asDouble":     42.25,
													"traceId":      sharedTraceID,
													"spanId":       rootSpanID,
													"filteredAttributes": []kvAttr{
														strAttr("token", "ex-secret"),
														strAttr("note", bearerVal),
														intAttr("ex.big", "9223372036854775807"),
													},
												},
											},
										},
									},
								},
							},
							map[string]any{
								"name":        "adv.payload.size",
								"description": "exponential histogram",
								"unit":        "By",
								"exponentialHistogram": map[string]any{
									"aggregationTemporality": 1,
									"dataPoints": []any{
										map[string]any{
											"startTimeUnixNano": tsMetricS,
											"timeUnixNano":      tsMetric,
											"count":             "5",
											"sum":               55.5,
											"min":               1.0,
											"max":               25.0,
											"scale":             2,
											"zeroCount":         "1",
											"zeroThreshold":     0.001,
											"positive": map[string]any{
												"offset":       0,
												"bucketCounts": []string{"2", "1"},
											},
											"negative": map[string]any{
												"offset":       -1,
												"bucketCounts": []string{"1"},
											},
											"attributes": []kvAttr{
												strAttr("kind", "exp"),
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	b1, err := json.Marshal(tracesBatch1)
	if err != nil {
		return nil, err
	}
	b2, err := json.Marshal(tracesBatch2)
	if err != nil {
		return nil, err
	}
	bl, err := json.Marshal(logsBatch)
	if err != nil {
		return nil, err
	}
	bm, err := json.Marshal(metricsBatch)
	if err != nil {
		return nil, err
	}

	return []otlpRequest{
		{Signal: "traces", Name: "adversarial/traces-batch1.json", ContentType: "application/json", Body: b1},
		{Signal: "traces", Name: "adversarial/traces-batch2.json", ContentType: "application/json", Body: b2},
		{Signal: "logs", Name: "adversarial/logs.json", ContentType: "application/json", Body: bl},
		{Signal: "metrics", Name: "adversarial/metrics.json", ContentType: "application/json", Body: bm},
	}, nil
}

// buildPartialSuccessBatch builds a trace batch with 1 valid span,
// 1 all-zero traceId span, and 1 all-zero spanId span.
func buildPartialSuccessBatch() (otlpRequest, string, string, error) {
	const (
		validTrace = "abcdef0123456789abcdef0123456789"
		validSpan  = "0011223344556677"
		zeroTrace  = "00000000000000000000000000000000"
		zeroSpan   = "0000000000000000"
	)
	payload := map[string]any{
		"resourceSpans": []any{
			map[string]any{
				"resource": map[string]any{
					"attributes": []kvAttr{strAttr("service.name", "partial-svc")},
				},
				"scopeSpans": []any{
					map[string]any{
						"scope": map[string]any{"name": "partial.scope"},
						"spans": []any{
							map[string]any{
								"traceId":           validTrace,
								"spanId":            validSpan,
								"name":              "valid-span",
								"kind":              1,
								"startTimeUnixNano": "1795000000000000001",
								"endTimeUnixNano":   "1795000000000001001",
							},
							map[string]any{
								"traceId":           zeroTrace,
								"spanId":            "1111222233334444",
								"name":              "zero-trace-id-span",
								"kind":              1,
								"startTimeUnixNano": "1795000000000000002",
								"endTimeUnixNano":   "1795000000000001002",
							},
							map[string]any{
								"traceId":           "22223333444455556666777788889999",
								"spanId":            zeroSpan,
								"name":              "zero-span-id-span",
								"kind":              1,
								"startTimeUnixNano": "1795000000000000003",
								"endTimeUnixNano":   "1795000000000001003",
							},
						},
					},
				},
			},
		},
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return otlpRequest{}, "", "", err
	}
	return otlpRequest{
		Signal:      "traces",
		Name:        "partial-success/traces.json",
		ContentType: "application/json",
		Body:        b,
	}, fmt.Sprintf("%s-%s-%s-%s-%s", validTrace[:8], validTrace[8:12], validTrace[12:16], validTrace[16:20], validTrace[20:]), validSpan, nil
}
