package logs

import (
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"math"
	"regexp"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/storetest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
)

func TestAggregateLogsGroupingAndBucketing(t *testing.T) {
	s, ctx := storetest.New(t)

	batch := plog.NewLogs()
	addLog := func(service string, ts pcommon.Timestamp, sevText string, sevNum plog.SeverityNumber, route string) {
		rl := batch.ResourceLogs().AppendEmpty()
		rl.Resource().Attributes().PutStr("service.name", service)
		rec := rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
		rec.SetTimestamp(ts)
		rec.SetSeverityText(sevText)
		rec.SetSeverityNumber(sevNum)
		rec.Body().SetStr("request failed")
		if route != "" {
			rec.Attributes().PutStr("http.route", route)
		}
	}

	const bucket1 = pcommon.Timestamp(1_000_000_000_000)
	const bucket2 = pcommon.Timestamp(1_300_000_000_000)
	addLog("order-service", bucket1+10, "ERROR", plog.SeverityNumberError, "/api/orders")
	addLog("order-service", bucket1+20, "ERROR", plog.SeverityNumberError, "/api/orders")
	addLog("order-service", bucket1+30, "WARN", plog.SeverityNumberWarn, "/api/orders")
	addLog("payment-service", bucket2+10, "", plog.SeverityNumberError, "/api/pay")
	addLog("payment-service", bucket2+20, "INFO", plog.SeverityNumberInfo, "")

	sealed := redactiontest.SealLogs(t, batch)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, err := IngestReport(ctx, conn, sealed)
		return err
	}))

	// 1. Total count with no groupBy
	raw, err := storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
		return Aggregate(ctx, db, timerange.TimeRange{}, nil, AggregateOptions{})
	})
	require.NoError(t, err)
	var totalResp struct {
		Total     int64    `json:"total"`
		GroupBy   []string `json:"groupBy"`
		Truncated bool     `json:"truncated"`
		Groups    []struct {
			BucketStart *string           `json:"bucketStart"`
			Values      map[string]string `json:"values"`
			Count       int64             `json:"count"`
		} `json:"groups"`
	}
	require.NoError(t, json.Unmarshal(raw, &totalResp))
	require.Equal(t, int64(5), totalResp.Total)
	require.False(t, totalResp.Truncated)
	require.Len(t, totalResp.Groups, 1)
	require.Equal(t, int64(5), totalResp.Groups[0].Count)

	// 2. Group by service, severity, and attribute http.route
	raw, err = storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
		return Aggregate(ctx, db, timerange.TimeRange{}, nil, AggregateOptions{
			GroupBy: []string{"service", "severity", "http.route"},
		})
	})
	require.NoError(t, err)
	var groupedResp struct {
		Total  int64 `json:"total"`
		Groups []struct {
			Values map[string]string `json:"values"`
			Count  int64             `json:"count"`
		} `json:"groups"`
	}
	require.NoError(t, json.Unmarshal(raw, &groupedResp))
	require.Equal(t, int64(5), groupedResp.Total)
	require.Len(t, groupedResp.Groups, 4)
	require.Equal(t, int64(2), groupedResp.Groups[0].Count)
	require.Equal(t, "order-service", groupedResp.Groups[0].Values["service"])
	require.Equal(t, "ERROR", groupedResp.Groups[0].Values["severity"])
	require.Equal(t, "/api/orders", groupedResp.Groups[0].Values["http.route"])

	// Verify severity fallback from severityNumber when severityText is empty and '(absent)' attribute
	foundFallback := false
	foundAbsent := false
	for _, g := range groupedResp.Groups {
		if g.Values["service"] == "payment-service" && g.Values["severity"] == "ERROR" && g.Values["http.route"] == "/api/pay" {
			foundFallback = true
		}
		if g.Values["service"] == "payment-service" && g.Values["http.route"] == "(absent)" {
			foundAbsent = true
		}
	}
	require.True(t, foundFallback, "raw=%s", string(raw))
	require.True(t, foundAbsent, "raw=%s", string(raw))

	// 3. Time-stepped bucketing + limit truncation
	step := int64(300_000_000_000)
	raw, err = storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
		return Aggregate(ctx, db, timerange.TimeRange{}, nil, AggregateOptions{
			GroupBy: []string{"service"},
			StepNs:  &step,
			Limit:   1,
		})
	})
	require.NoError(t, err)
	var steppedResp struct {
		Total     int64   `json:"total"`
		StepNs    *string `json:"stepNs"`
		Truncated bool    `json:"truncated"`
		Groups    []struct {
			BucketStart *string           `json:"bucketStart"`
			Values      map[string]string `json:"values"`
			Count       int64             `json:"count"`
		} `json:"groups"`
	}
	require.NoError(t, json.Unmarshal(raw, &steppedResp))
	require.Equal(t, int64(5), steppedResp.Total)
	require.NotNil(t, steppedResp.StepNs)
	require.Equal(t, "300000000000", *steppedResp.StepNs)
	require.True(t, steppedResp.Truncated)
	require.Len(t, steppedResp.Groups, 1)
	require.NotNil(t, steppedResp.Groups[0].BucketStart)
	require.Equal(t, "order-service", steppedResp.Groups[0].Values["service"])
	require.Equal(t, int64(3), steppedResp.Groups[0].Count)
}

func TestAggregateLogsBuiltInIDsAndEventNames(t *testing.T) {
	s, ctx := storetest.New(t)

	var tid [16]byte
	tid[0] = 0xab
	tid[15] = 0xcd
	traceHex := hex.EncodeToString(tid[:])
	var sid [8]byte
	sid[0] = 0x12
	sid[7] = 0x34
	spanHex := hex.EncodeToString(sid[:])

	batch := plog.NewLogs()
	rl := batch.ResourceLogs().AppendEmpty()
	sl := rl.ScopeLogs().AppendEmpty()

	// Log 1: present traceId, spanId, eventName
	r1 := sl.LogRecords().AppendEmpty()
	r1.SetTimestamp(1_000_000_000)
	r1.SetTraceID(tid)
	r1.SetSpanID(sid)
	r1.SetEventName("http.request")
	r1.Body().SetStr("with ids")

	// Log 2: absent traceId, spanId, empty eventName
	r2 := sl.LogRecords().AppendEmpty()
	r2.SetTimestamp(2_000_000_000)
	r2.Body().SetStr("without ids")

	sealed := redactiontest.SealLogs(t, batch)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, err := IngestReport(ctx, conn, sealed)
		return err
	}))

	for _, tc := range []struct {
		key  string
		want map[string]int64
	}{
		{key: "traceId", want: map[string]int64{traceHex: 1, "(absent)": 1}},
		{key: "trace_id", want: map[string]int64{traceHex: 1, "(absent)": 1}},
		{key: "spanId", want: map[string]int64{spanHex: 1, "(absent)": 1}},
		{key: "span_id", want: map[string]int64{spanHex: 1, "(absent)": 1}},
		{key: "event", want: map[string]int64{"http.request": 1, "": 1}},
		{key: "event.name", want: map[string]int64{"http.request": 1, "": 1}},
	} {
		t.Run(tc.key, func(t *testing.T) {
			raw, err := storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
				return Aggregate(ctx, db, timerange.TimeRange{}, nil, AggregateOptions{
					GroupBy: []string{tc.key},
				})
			})
			require.NoError(t, err)
			var resp struct {
				Total  int64 `json:"total"`
				Groups []struct {
					Values map[string]string `json:"values"`
					Count  int64             `json:"count"`
				} `json:"groups"`
			}
			require.NoError(t, json.Unmarshal(raw, &resp))
			require.Equal(t, int64(2), resp.Total)
			got := make(map[string]int64)
			for _, g := range resp.Groups {
				got[g.Values[tc.key]] = g.Count
			}
			require.Equal(t, tc.want, got, "raw=%s", string(raw))
		})
	}
}

func TestAggregateLogsBuiltInAliasPairsWithAttribute(t *testing.T) {
	s, ctx := storetest.New(t)

	var tid [16]byte
	tid[0] = 0xde
	tid[15] = 0xad
	traceHex := hex.EncodeToString(tid[:])
	var sid [8]byte
	sid[0] = 0xbe
	sid[7] = 0xef
	spanHex := hex.EncodeToString(sid[:])

	batch := plog.NewLogs()
	rl := batch.ResourceLogs().AppendEmpty()
	rl.Resource().Attributes().PutStr("service.name", "api-svc")
	sl := rl.ScopeLogs().AppendEmpty()

	r1 := sl.LogRecords().AppendEmpty()
	r1.SetTimestamp(1_000_000_000)
	r1.SetTraceID(tid)
	r1.SetSpanID(sid)
	r1.SetEventName("http.request")
	r1.Attributes().PutStr("http.route", "/orders")
	r1.Body().SetStr("with ids")

	r2 := sl.LogRecords().AppendEmpty()
	r2.SetTimestamp(2_000_000_000)
	r2.Body().SetStr("without ids")

	sealed := redactiontest.SealLogs(t, batch)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, err := IngestReport(ctx, conn, sealed)
		return err
	}))

	type respShape struct {
		Total  int64 `json:"total"`
		Groups []struct {
			Values map[string]string `json:"values"`
			Count  int64             `json:"count"`
		} `json:"groups"`
	}

	t.Run("service_and_trace_aliases", func(t *testing.T) {
		raw, err := storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
			return Aggregate(ctx, db, timerange.TimeRange{}, nil, AggregateOptions{
				GroupBy: []string{"service", "service.name", "traceId", "trace_id", "http.route"},
			})
		})
		require.NoError(t, err)
		var resp respShape
		require.NoError(t, json.Unmarshal(raw, &resp))
		require.Equal(t, int64(2), resp.Total)
		require.Len(t, resp.Groups, 2)
		want := []map[string]string{
			{"service": "api-svc", "service.name": "api-svc", "traceId": traceHex, "trace_id": traceHex, "http.route": "/orders"},
			{"service": "api-svc", "service.name": "api-svc", "traceId": "(absent)", "trace_id": "(absent)", "http.route": "(absent)"},
		}
		got := []map[string]string{resp.Groups[0].Values, resp.Groups[1].Values}
		require.ElementsMatch(t, want, got)
	})

	t.Run("event_and_span_aliases", func(t *testing.T) {
		raw, err := storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
			return Aggregate(ctx, db, timerange.TimeRange{}, nil, AggregateOptions{
				GroupBy: []string{"event", "event.name", "spanId", "span_id", "http.route"},
			})
		})
		require.NoError(t, err)
		var resp respShape
		require.NoError(t, json.Unmarshal(raw, &resp))
		require.Equal(t, int64(2), resp.Total)
		require.Len(t, resp.Groups, 2)
		want := []map[string]string{
			{"event": "http.request", "event.name": "http.request", "spanId": spanHex, "span_id": spanHex, "http.route": "/orders"},
			{"event": "", "event.name": "", "spanId": "(absent)", "span_id": "(absent)", "http.route": "(absent)"},
		}
		got := []map[string]string{resp.Groups[0].Values, resp.Groups[1].Values}
		require.ElementsMatch(t, want, got)
	})
}

func TestAggregateLogsAttributeParityWithOtelValueText(t *testing.T) {
	s, ctx := storetest.New(t)

	type attrCase struct {
		name   string
		setLog func(pcommon.Map)
		setRes func(pcommon.Map)
		key    string
	}

	putVal := func(m pcommon.Map, k string, fn func(pcommon.Value)) {
		fn(m.PutEmpty(k))
	}

	cases := []attrCase{
		{name: "log_empty_string_no_fallback", key: "k", setLog: func(m pcommon.Map) { m.PutStr("k", "") }, setRes: func(m pcommon.Map) { m.PutStr("k", "fallback") }},
		{name: "log_quotes_and_backslash", key: "k", setLog: func(m pcommon.Map) { m.PutStr("k", `a'b"c\d`) }},
		{name: "log_nul_byte", key: "k", setLog: func(m pcommon.Map) { m.PutStr("k", "a\x00b") }},
		{name: "log_unicode", key: "k", setLog: func(m pcommon.Map) { m.PutStr("k", "雪😀") }},
		{name: "log_int_zero", key: "k", setLog: func(m pcommon.Map) { m.PutInt("k", 0) }},
		{name: "log_int_neg", key: "k", setLog: func(m pcommon.Map) { m.PutInt("k", -1) }},
		{name: "log_int_max", key: "k", setLog: func(m pcommon.Map) { m.PutInt("k", math.MaxInt64) }},
		{name: "log_int_min", key: "k", setLog: func(m pcommon.Map) { m.PutInt("k", math.MinInt64) }},
		{name: "log_bool_true", key: "k", setLog: func(m pcommon.Map) { m.PutBool("k", true) }},
		{name: "log_bool_false", key: "k", setLog: func(m pcommon.Map) { m.PutBool("k", false) }},
		{name: "log_double_neg_zero", key: "k", setLog: func(m pcommon.Map) { m.PutDouble("k", math.Copysign(0, -1)) }},
		{name: "log_double_nan", key: "k", setLog: func(m pcommon.Map) { m.PutDouble("k", math.NaN()) }},
		{name: "log_double_pos_inf", key: "k", setLog: func(m pcommon.Map) { m.PutDouble("k", math.Inf(1)) }},
		{name: "log_double_neg_inf", key: "k", setLog: func(m pcommon.Map) { m.PutDouble("k", math.Inf(-1)) }},
		{name: "log_double_1e21", key: "k", setLog: func(m pcommon.Map) { m.PutDouble("k", 1e21) }},
		{name: "log_bytes", key: "k", setLog: func(m pcommon.Map) {
			putVal(m, "k", func(v pcommon.Value) { v.SetEmptyBytes().FromRaw([]byte{0, 1, 255}) })
		}},
		{name: "log_array", key: "k", setLog: func(m pcommon.Map) {
			putVal(m, "k", func(v pcommon.Value) { _ = v.FromRaw([]any{int64(1), "x", nil}) })
		}},
		{name: "log_map", key: "k", setLog: func(m pcommon.Map) {
			putVal(m, "k", func(v pcommon.Value) { _ = v.FromRaw(map[string]any{"b": true, "a": int64(2)}) })
		}},
		{name: "log_variant_null_falls_back_to_res", key: "k", setLog: func(m pcommon.Map) { m.PutEmpty("k") }, setRes: func(m pcommon.Map) { m.PutStr("k", "from-res") }},
		{name: "both_variant_null", key: "k", setLog: func(m pcommon.Map) { m.PutEmpty("k") }, setRes: func(m pcommon.Map) { m.PutEmpty("k") }},
		{name: "both_missing", key: "k"},
		{name: "res_int_max", key: "k", setRes: func(m pcommon.Map) { m.PutInt("k", math.MaxInt64) }},
		{name: "res_bool_false", key: "k", setRes: func(m pcommon.Map) { m.PutBool("k", false) }},
		{name: "res_double_1e21", key: "k", setRes: func(m pcommon.Map) { m.PutDouble("k", 1e21) }},
		{name: "res_bytes", key: "k", setRes: func(m pcommon.Map) {
			putVal(m, "k", func(v pcommon.Value) { v.SetEmptyBytes().FromRaw([]byte{0xde, 0xad}) })
		}},
	}

	batch := plog.NewLogs()
	for i, tc := range cases {
		rl := batch.ResourceLogs().AppendEmpty()
		rl.Resource().Attributes().PutStr("case.name", tc.name)
		if tc.setRes != nil {
			tc.setRes(rl.Resource().Attributes())
		}
		rec := rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
		rec.SetTimestamp(pcommon.Timestamp(1_000_000 + i))
		rec.Body().SetStr(tc.name)
		if tc.setLog != nil {
			tc.setLog(rec.Attributes())
		}
	}

	sealed := redactiontest.SealLogs(t, batch)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, err := IngestReport(ctx, conn, sealed)
		return err
	}))

	// Compute the reference expression via the original otel_value_text macro directly in DuckDB.
	wantByCase := make(map[string]string, len(cases))
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `
			select
				l.resource.attributes['case.name']::varchar as cname,
				coalesce(
					case when l.attributes['k'] is not null and variant_typeof(l.attributes['k']) <> 'VARIANT_NULL' then otel_value_text(l.attributes['k']) end,
					case when l.resource.attributes['k'] is not null and variant_typeof(l.resource.attributes['k']) <> 'VARIANT_NULL' then otel_value_text(l.resource.attributes['k']) end,
					'(absent)'
				) as ref_val
			from logs l
		`)
		require.NoError(t, err)
		defer rows.Close()
		for rows.Next() {
			var cname, val string
			require.NoError(t, rows.Scan(&cname, &val))
			wantByCase[cname] = val
		}
		return rows.Err()
	}))
	require.Len(t, wantByCase, len(cases))
	require.Equal(t, "", wantByCase["log_empty_string_no_fallback"])
	require.Equal(t, "from-res", wantByCase["log_variant_null_falls_back_to_res"])
	require.Equal(t, "(absent)", wantByCase["both_variant_null"])
	require.Equal(t, "(absent)", wantByCase["both_missing"])

	// Group by (case.name, k) using Aggregate and assert exact bit-for-bit equality for every case.
	raw, err := storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
		return Aggregate(ctx, db, timerange.TimeRange{}, nil, AggregateOptions{
			GroupBy: []string{"case.name", "k"},
			Limit:   100,
		})
	})
	require.NoError(t, err)
	var resp struct {
		Total  int64 `json:"total"`
		Groups []struct {
			Values map[string]string `json:"values"`
			Count  int64             `json:"count"`
		} `json:"groups"`
	}
	require.NoError(t, json.Unmarshal(raw, &resp))
	require.Equal(t, int64(len(cases)), resp.Total)
	require.Len(t, resp.Groups, len(cases))
	for _, g := range resp.Groups {
		cname := g.Values["case.name"]
		require.Equal(t, wantByCase[cname], g.Values["k"], "case %s mismatch", cname)
	}
}

func TestAggregateLogsTruncationOrderAndCombinedParams(t *testing.T) {
	s, ctx := storetest.New(t)

	batch := plog.NewLogs()
	add := func(svc, sev string, ts pcommon.Timestamp, env string) {
		rl := batch.ResourceLogs().AppendEmpty()
		rl.Resource().Attributes().PutStr("service.name", svc)
		if env != "" {
			rl.Resource().Attributes().PutStr("deployment.environment", env)
		}
		rec := rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
		rec.SetTimestamp(ts)
		rec.SetSeverityText(sev)
		rec.Body().SetStr("entry")
	}

	const b1 = pcommon.Timestamp(10_000)
	const b2 = pcommon.Timestamp(20_000)
	// Bucket 1: beta(2), alpha(2) -> tie broken by g_0 asc => alpha, beta; gamma(1)
	add("beta", "INFO", b1+1, "prod")
	add("beta", "INFO", b1+2, "prod")
	add("alpha", "INFO", b1+3, "prod")
	add("alpha", "INFO", b1+4, "prod")
	add("gamma", "INFO", b1+5, "prod")
	// Bucket 2: delta(1)
	add("delta", "INFO", b2+1, "prod")
	// Filtered out by criteria
	add("other", "ERROR", b1+6, "staging")

	sealed := redactiontest.SealLogs(t, batch)
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, err := IngestReport(ctx, conn, sealed)
		return err
	}))

	criteria := map[string]any{
		"id":   "n1",
		"type": "condition",
		"query": map[string]any{
			"field": map[string]any{
				"name":           "deployment.environment",
				"searchScope":    "attribute",
				"attributeScope": "resource",
				"type":           "string",
			},
			"fieldOperator": "=",
			"value":         "prod",
		},
	}
	step := int64(10_000)
	start, end := uint64(10_000), uint64(25_000)
	window := store.BoundedTimeRange(start, end)

	// Exact boundary: 4 groups, limit=4 -> truncated=false
	rawExact, err := storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
		return Aggregate(ctx, db, window, criteria, AggregateOptions{
			GroupBy: []string{"service"},
			StepNs:  &step,
			Limit:   4,
		})
	})
	require.NoError(t, err)
	var exactResp struct {
		Total     int64 `json:"total"`
		Truncated bool  `json:"truncated"`
		Groups    []struct {
			BucketStart string            `json:"bucketStart"`
			Values      map[string]string `json:"values"`
			Count       int64             `json:"count"`
		} `json:"groups"`
	}
	require.NoError(t, json.Unmarshal(rawExact, &exactResp))
	require.Equal(t, int64(6), exactResp.Total)
	require.False(t, exactResp.Truncated)
	require.Len(t, exactResp.Groups, 4)
	require.Equal(t, []string{"alpha", "beta", "gamma", "delta"}, []string{
		exactResp.Groups[0].Values["service"],
		exactResp.Groups[1].Values["service"],
		exactResp.Groups[2].Values["service"],
		exactResp.Groups[3].Values["service"],
	})

	// Boundary + 1: 4 groups, limit=3 -> truncated=true, total still 6
	rawTrunc, err := storetest.Read(s, func(db *sql.DB) (json.RawMessage, error) {
		return Aggregate(ctx, db, window, criteria, AggregateOptions{
			GroupBy: []string{"service"},
			StepNs:  &step,
			Limit:   3,
		})
	})
	require.NoError(t, err)
	var truncResp struct {
		Total     int64             `json:"total"`
		Truncated bool              `json:"truncated"`
		Groups    []json.RawMessage `json:"groups"`
	}
	require.NoError(t, json.Unmarshal(rawTrunc, &truncResp))
	require.Equal(t, int64(6), truncResp.Total)
	require.True(t, truncResp.Truncated)
	require.Len(t, truncResp.Groups, 3)

	// Verify pure positional $N parameters and no filtered_base / single logs scan.
	sqlQuery, args, _, _, err := buildAggregateQuery(window, criteria, AggregateOptions{
		GroupBy: []string{"service", "deployment.environment"},
		StepNs:  &step,
		Limit:   3,
	})
	require.NoError(t, err)
	require.NotContains(t, sqlQuery, "?")
	require.NotContains(t, sqlQuery, "filtered_base")

	var explainKey, plan string
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		return db.QueryRowContext(ctx, "explain analyze "+sqlQuery, args...).Scan(&explainKey, &plan)
	}))
	logsTableRe := regexp.MustCompile(`Table:\s+(?:\S+\.)?logs\b`)
	require.Equal(t, 1, len(logsTableRe.FindAllString(plan, -1)), "expected single scan of logs:\n%s", plan)
}
