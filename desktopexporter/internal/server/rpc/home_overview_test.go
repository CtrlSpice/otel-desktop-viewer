package rpc

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/util"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"golang.org/x/exp/jsonrpc2"
)

type homeOverviewWire struct {
	StartTime     *string                  `json:"startTime"`
	EndTime       *string                  `json:"endTime"`
	BucketWidthNs *string                  `json:"bucketWidthNs"`
	Buckets       []homeOverviewBucketWire `json:"buckets"`
}

type homeOverviewBucketWire struct {
	BucketStart          string `json:"bucketStart"`
	ServiceIdentity      string `json:"serviceIdentity"`
	ServiceName          string `json:"serviceName"`
	ServiceNamespace     string `json:"serviceNamespace"`
	TraceCount           int64  `json:"traceCount"`
	MetricDatapointCount int64  `json:"metricDatapointCount"`
	LogCount             int64  `json:"logCount"`
	TotalCount           int64  `json:"totalCount"`
	ErrorSpanCount       int64  `json:"errorSpanCount"`
	ErrorLogCount        int64  `json:"errorLogCount"`
	ErrorCount           int64  `json:"errorCount"`
}

func callHomeOverview(t *testing.T, h *Handler, params any) homeOverviewWire {
	t.Helper()
	res, err := h.Handle(context.Background(), createRequest("getHomeOverview", params))
	require.NoError(t, err)
	var out homeOverviewWire
	require.NoError(t, json.Unmarshal(res.(json.RawMessage), &out))
	return out
}

func TestHomeOverviewEmptyAndInvalid(t *testing.T) {
	h := setupHandler(t)

	empty := callHomeOverview(t, h, nil)
	require.Nil(t, empty.StartTime)
	require.Nil(t, empty.EndTime)
	require.Nil(t, empty.BucketWidthNs)
	require.Empty(t, empty.Buckets)

	_, err := h.Handle(context.Background(), createRequest("getHomeOverview", []any{map[string]any{"unknown": 1}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

	_, err = h.Handle(context.Background(), createRequest("getHomeOverview", []any{map[string]any{"targetBuckets": -1}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)

	_, err = h.Handle(context.Background(), createRequest("getHomeOverview", []any{map[string]any{"startTime": "not-a-number"}}))
	require.ErrorIs(t, err, jsonrpc2.ErrInvalidParams)
}

func TestHomeOverviewSinglePointAndInvertedWindow(t *testing.T) {
	h := setupHandler(t)
	ctx := context.Background()
	const ts = uint64(1700000000_000_000_000)

	td := ptrace.NewTraces()
	rs := td.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "solo")
	sp := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp.SetTraceID(pcommon.TraceID([16]byte{1}))
	sp.SetSpanID(pcommon.SpanID([8]byte{1}))
	sp.SetName("single")
	sp.SetStartTimestamp(pcommon.Timestamp(ts))
	sp.SetEndTimestamp(pcommon.Timestamp(ts + 10_000_000))
	sealed := redactiontest.SealTraces(t, td)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		_, err := spans.IngestReport(ctx, conn, sealed)
		return err
	}))

	single := callHomeOverview(t, h, []any{map[string]any{"targetBuckets": 20}})
	require.NotNil(t, single.BucketWidthNs)
	require.Len(t, single.Buckets, 1)
	require.Equal(t, "solo", single.Buckets[0].ServiceName)
	require.Equal(t, int64(1), single.Buckets[0].TraceCount)
	require.Equal(t, int64(1), single.Buckets[0].TotalCount)

	inverted := callHomeOverview(t, h, []any{map[string]any{
		"startTime": "1700000010000000000",
		"endTime":   "1700000000000000000",
	}})
	require.Nil(t, inverted.StartTime)
	require.Nil(t, inverted.EndTime)
	require.Nil(t, inverted.BucketWidthNs)
	require.Empty(t, inverted.Buckets)
}

func TestHomeOverviewMergesSignalsNamespacesAndErrors(t *testing.T) {
	h := setupHandler(t)
	ctx := context.Background()
	const base = uint64(1700000000_000_000_000)

	// Two spans in trace 1 (one error) for api in prod, plus one span for api in staging.
	td := ptrace.NewTraces()
	rsProd := td.ResourceSpans().AppendEmpty()
	rsProd.Resource().Attributes().PutStr("service.name", "api")
	rsProd.Resource().Attributes().PutStr("service.namespace", "prod")
	sp1 := rsProd.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp1.SetTraceID(pcommon.TraceID([16]byte{1}))
	sp1.SetSpanID(pcommon.SpanID([8]byte{1}))
	sp1.SetStartTimestamp(pcommon.Timestamp(base))
	sp1.SetEndTimestamp(pcommon.Timestamp(base + 1_000_000))
	sp1.Status().SetCode(ptrace.StatusCodeOk)
	sp2 := rsProd.ScopeSpans().At(0).Spans().AppendEmpty()
	sp2.SetTraceID(pcommon.TraceID([16]byte{1}))
	sp2.SetSpanID(pcommon.SpanID([8]byte{2}))
	sp2.SetStartTimestamp(pcommon.Timestamp(base + 500_000))
	sp2.SetEndTimestamp(pcommon.Timestamp(base + 2_000_000))
	sp2.Status().SetCode(ptrace.StatusCodeError)

	rsStaging := td.ResourceSpans().AppendEmpty()
	rsStaging.Resource().Attributes().PutStr("service.name", "api")
	rsStaging.Resource().Attributes().PutStr("service.namespace", "staging")
	sp3 := rsStaging.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp3.SetTraceID(pcommon.TraceID([16]byte{2}))
	sp3.SetSpanID(pcommon.SpanID([8]byte{3}))
	sp3.SetStartTimestamp(pcommon.Timestamp(base + 1_000_000))
	sp3.SetEndTimestamp(pcommon.Timestamp(base + 2_000_000))

	// Log for api in prod with timestamp=0 falling back to observed_timestamp (ERROR severity).
	ld := plog.NewLogs()
	rl := ld.ResourceLogs().AppendEmpty()
	rl.Resource().Attributes().PutStr("service.name", "api")
	rl.Resource().Attributes().PutStr("service.namespace", "prod")
	lr := rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
	lr.SetTimestamp(0)
	lr.SetObservedTimestamp(pcommon.Timestamp(base + 200_000))
	lr.SetSeverityNumber(plog.SeverityNumberError)
	lr.Body().SetStr("boom")

	// Metric datapoint for api in prod in the same bucket.
	md := pmetric.NewMetrics()
	rm := md.ResourceMetrics().AppendEmpty()
	rm.Resource().Attributes().PutStr("service.name", "api")
	rm.Resource().Attributes().PutStr("service.namespace", "prod")
	m := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
	m.SetName("requests")
	dp := m.SetEmptyGauge().DataPoints().AppendEmpty()
	dp.SetTimestamp(pcommon.Timestamp(base + 300_000))
	dp.SetDoubleValue(1)

	sealedTraces := redactiontest.SealTraces(t, td)
	sealedLogs := redactiontest.SealLogs(t, ld)
	sealedMetrics := redactiontest.SealMetrics(t, md)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		if _, err := spans.IngestReport(ctx, conn, sealedTraces); err != nil {
			return err
		}
		if _, err := logs.IngestReport(ctx, conn, sealedLogs); err != nil {
			return err
		}
		_, err := metrics.IngestReport(ctx, conn, sealedMetrics)
		return err
	}))

	overview := callHomeOverview(t, h, []any{map[string]any{"targetBuckets": 10}})
	require.Len(t, overview.Buckets, 2)

	prod := overview.Buckets[0]
	staging := overview.Buckets[1]
	require.Equal(t, "prod", prod.ServiceNamespace)
	require.Equal(t, "api", prod.ServiceName)
	require.Equal(t, int64(1), prod.TraceCount)
	require.Equal(t, int64(1), prod.MetricDatapointCount)
	require.Equal(t, int64(1), prod.LogCount)
	require.Equal(t, int64(3), prod.TotalCount)
	require.Equal(t, int64(1), prod.ErrorSpanCount)
	require.Equal(t, int64(1), prod.ErrorLogCount)
	require.Equal(t, int64(2), prod.ErrorCount)

	require.Equal(t, "staging", staging.ServiceNamespace)
	require.Equal(t, int64(1), staging.TraceCount)
	require.Equal(t, int64(0), staging.ErrorCount)
	require.NotEqual(t, prod.ServiceIdentity, staging.ServiceIdentity)

	// Excluding traces and metrics leaves only the fallback-timestamp error log.
	logsOnly := callHomeOverview(t, h, []any{map[string]any{
		"targetBuckets": 10,
		"queries": map[string]any{
			"traces":  false,
			"metrics": false,
			"logs":    nil,
		},
	}})
	require.Len(t, logsOnly.Buckets, 1)
	require.Equal(t, int64(0), logsOnly.Buckets[0].TraceCount)
	require.Equal(t, int64(0), logsOnly.Buckets[0].MetricDatapointCount)
	require.Equal(t, int64(1), logsOnly.Buckets[0].LogCount)
	require.Equal(t, int64(1), logsOnly.Buckets[0].ErrorLogCount)
}

func unprefilteredSpanFieldMapper() search.FieldMapper {
	return search.Resolver("span", map[string]search.ValueOwner{
		"span":     {Documents: map[string]string{"attributes": "s.attributes"}},
		"resource": {Documents: map[string]string{"attributes": "s.resource.attributes"}},
		"scope":    {Documents: map[string]string{"attributes": "s.scope.attributes"}},
		"event":    {Documents: map[string]string{"attributes": "e.attributes"}, Correlation: "unnest(s.events) as u(e)"},
		"link":     {Documents: map[string]string{"attributes": "l.attributes"}, Correlation: "unnest(s.links) as u(l)"},
	}, func(field *search.FieldDefinition) (search.ResolvedExpression, error) {
		switch field.Name {
		case "statusCode":
			return search.Text(`case s.status_code
				when 0 then 'Unset' when 1 then 'Ok' when 2 then 'Error'
				else 'Unknown (' || s.status_code::varchar || ')' end`), nil
		case "event.name":
			return search.Text("e.name"), nil
		case "link.traceState":
			return search.Text("l.trace_state"), nil
		case "scope.name":
			return search.Text("s.scope.name"), nil
		default:
			return search.Text("s." + util.CamelToSnake(field.Name)), nil
		}
	}, search.RejectUnindexedText)
}

// callHomeOverviewUnprefiltered evaluates getHomeOverview with home_spans built
// via SkipAttributeCatalogue (pure native scan, no search_token_postings or
// search_span_candidates prefiltering) as an exact semantic oracle.
func callHomeOverviewUnprefiltered(t *testing.T, h *Handler, params any) homeOverviewWire {
	t.Helper()
	rawParams, err := json.Marshal(params)
	require.NoError(t, err)
	options, err := decodeHomeOverviewOptions(rawParams)
	require.NoError(t, err)

	var window timerange.TimeRange
	for index, bound := range []*string{options.StartTime, options.EndTime} {
		if bound == nil {
			continue
		}
		v, pErr := strconv.ParseUint(*bound, 10, 64)
		require.NoError(t, pErr)
		if index == 0 {
			window.Start = &v
		} else {
			window.End = &v
		}
	}

	var ctes []string
	var args []any
	if options.Queries != nil {
		// Unprefiltered spans oracle.
		trimmedSpans := bytes.TrimSpace(options.Queries.Traces)
		if bytes.Equal(trimmedSpans, []byte("false")) {
			ctes = append(ctes, "home_spans as (select trace_id, start_time, status_code, resource from spans where false)")
		} else {
			var tree *search.QueryNode
			if len(trimmedSpans) > 0 && !bytes.Equal(trimmedSpans, []byte("null")) {
				require.NoError(t, json.Unmarshal(trimmedSpans, &tree))
			}
			timeCond, timeParams := search.TimePredicate("s.start_time", window.Start, window.End)
			cte, where, sArgs, sErr := searchindex.BuildSearchSQLWithOptions(
				tree,
				unprefilteredSpanFieldMapper(),
				timeCond,
				timeParams,
				"span",
				"try_cast(split_part(search_record.root_key,':',1) as uuid)=s.trace_id and try_cast('0x'||split_part(search_record.root_key,':',2) as ubigint)=s.span_id",
				nil,
				searchindex.SearchOptions{SkipAttributeCatalogue: true},
			)
			require.NoError(t, sErr)
			stmt := cte + " select s.trace_id, s.start_time, s.status_code, s.resource from spans s where " + where
			ctes = append(ctes, "home_spans as ("+search.RebaseParameters(stmt, len(args))+")")
			args = append(args, sArgs...)
		}

		// Logs (standard exact path).
		trimmedLogs := bytes.TrimSpace(options.Queries.Logs)
		if bytes.Equal(trimmedLogs, []byte("false")) {
			ctes = append(ctes, "home_logs as (select timestamp, observed_timestamp, severity_number, resource from logs where false)")
		} else {
			var tree *search.QueryNode
			if len(trimmedLogs) > 0 && !bytes.Equal(trimmedLogs, []byte("null")) {
				require.NoError(t, json.Unmarshal(trimmedLogs, &tree))
			}
			stmt, lArgs, lErr := logs.MatchingColumnsSQLWithScope(tree, window, nil, "l.timestamp, l.observed_timestamp, l.severity_number, l.resource")
			require.NoError(t, lErr)
			ctes = append(ctes, "home_logs as ("+search.RebaseParameters(stmt, len(args))+")")
			args = append(args, lArgs...)
		}

		// Metrics (standard exact path).
		trimmedMetrics := bytes.TrimSpace(options.Queries.Metrics)
		if bytes.Equal(trimmedMetrics, []byte("false")) {
			ctes = append(ctes, "home_metric_points as (select resource_id, timestamp from metric_points where false)")
		} else {
			var tree *search.QueryNode
			if len(trimmedMetrics) > 0 && !bytes.Equal(trimmedMetrics, []byte("null")) {
				require.NoError(t, json.Unmarshal(trimmedMetrics, &tree))
			}
			var filters []string
			if tree != nil {
				candSQL, candParams, mErr := metrics.CandidateIDsSQLWithScope(tree, nil)
				require.NoError(t, mErr)
				ctes = append(ctes, "home_metric_candidates as materialized ("+search.RebaseParameters(candSQL, len(args))+")")
				args = append(args, candParams...)
				filters = append(filters, "d.metric_id in (select id from home_metric_candidates)")
			}
			dpCond, dpParams := search.TimePredicate("d.timestamp", window.Start, window.End)
			if dpCond != "" {
				filters = append([]string{search.RebaseParameters(dpCond, len(args))}, filters...)
				args = append(args, search.Arguments(dpParams)...)
			}
			whereClause := ""
			if len(filters) > 0 {
				whereClause = " where " + strings.Join(filters, " and ")
			}
			ctes = append(ctes, "home_metric_points as (select d.resource_id, d.timestamp from metric_points d"+whereClause+")")
		}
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
	prefix := ""
	if len(ctes) > 0 {
		prefix = "with " + strings.Join(ctes, ", ")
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
	allArgs := append(args, builder.Args()...)

	var raw []byte
	require.NoError(t, h.store.WithDBRead(func(db *sql.DB) error {
		return db.QueryRowContext(context.Background(), statement, allArgs...).Scan(&raw)
	}))
	var out homeOverviewWire
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func TestHomeOverviewTokenSearchParityAgainstUnprefiltered(t *testing.T) {
	h := setupHandler(t)
	ctx := context.Background()
	const base = uint64(1700000000_000_000_000)
	const minute = uint64(60_000_000_000)

	td := ptrace.NewTraces()

	// Trace 1 (api/prod, minute 0): 3 spans in the same trace; only span 1b has timeout+500.
	rsAPI := td.ResourceSpans().AppendEmpty()
	rsAPI.Resource().Attributes().PutStr("service.name", "api")
	rsAPI.Resource().Attributes().PutStr("service.namespace", "prod")
	ssAPI := rsAPI.ScopeSpans().AppendEmpty()
	ssAPI.Scope().SetName("api.http")

	sp1a := ssAPI.Spans().AppendEmpty()
	sp1a.SetTraceID(pcommon.TraceID{15: 1})
	sp1a.SetSpanID(pcommon.SpanID{7: 1})
	sp1a.SetName("GET /orders")
	sp1a.SetStartTimestamp(pcommon.Timestamp(base))
	sp1a.SetEndTimestamp(pcommon.Timestamp(base + 1_000_000))
	sp1a.Status().SetCode(ptrace.StatusCodeOk)
	sp1a.Attributes().PutInt("http.response.status_code", 200)

	sp1b := ssAPI.Spans().AppendEmpty()
	sp1b.SetTraceID(pcommon.TraceID{15: 1})
	sp1b.SetSpanID(pcommon.SpanID{7: 2})
	sp1b.SetParentSpanID(pcommon.SpanID{7: 1})
	sp1b.SetName("POST /payment")
	sp1b.SetStartTimestamp(pcommon.Timestamp(base + 100_000))
	sp1b.SetEndTimestamp(pcommon.Timestamp(base + 2_000_000))
	sp1b.Status().SetCode(ptrace.StatusCodeError)
	sp1b.Status().SetMessage("upstream timeout")
	sp1b.Attributes().PutInt("http.response.status_code", 500)
	sp1b.Attributes().PutStr("component", "gateway")

	sp1c := ssAPI.Spans().AppendEmpty()
	sp1c.SetTraceID(pcommon.TraceID{15: 1})
	sp1c.SetSpanID(pcommon.SpanID{7: 3})
	sp1c.SetParentSpanID(pcommon.SpanID{7: 1})
	sp1c.SetName("POST /payment")
	sp1c.SetStartTimestamp(pcommon.Timestamp(base + 200_000))
	sp1c.SetEndTimestamp(pcommon.Timestamp(base + 1_500_000))
	sp1c.Status().SetCode(ptrace.StatusCodeOk)
	sp1c.Attributes().PutInt("http.response.status_code", 200)

	// Trace 2 (api/prod, minute 1): event-only hits, split across two separate events.
	sp2a := ssAPI.Spans().AppendEmpty()
	sp2a.SetTraceID(pcommon.TraceID{15: 2})
	sp2a.SetSpanID(pcommon.SpanID{7: 4})
	sp2a.SetName("worker.run")
	sp2a.SetStartTimestamp(pcommon.Timestamp(base + minute))
	sp2a.SetEndTimestamp(pcommon.Timestamp(base + minute + 3_000_000))
	sp2a.Status().SetCode(ptrace.StatusCodeError)
	sp2a.Attributes().PutInt("http.response.status_code", 500)
	ev0 := sp2a.Events().AppendEmpty()
	ev0.SetName("retry.timeout")
	ev0.SetTimestamp(pcommon.Timestamp(base + minute + 500_000))
	ev0.Attributes().PutStr("reason", "socket")
	ev1 := sp2a.Events().AppendEmpty()
	ev1.SetName("payment.aborted")
	ev1.SetTimestamp(pcommon.Timestamp(base + minute + 900_000))
	ev1.Attributes().PutStr("code", "declined")

	// Trace 3 (billing/prod, minute 1): link-only hits + event/link split.
	rsBilling := td.ResourceSpans().AppendEmpty()
	rsBilling.Resource().Attributes().PutStr("service.name", "billing")
	rsBilling.Resource().Attributes().PutStr("service.namespace", "prod")
	ssBilling := rsBilling.ScopeSpans().AppendEmpty()
	ssBilling.Scope().SetName("billing.sync")

	sp3a := ssBilling.Spans().AppendEmpty()
	sp3a.SetTraceID(pcommon.TraceID{15: 3})
	sp3a.SetSpanID(pcommon.SpanID{7: 5})
	sp3a.SetName("sync")
	sp3a.SetStartTimestamp(pcommon.Timestamp(base + minute + 500_000))
	sp3a.SetEndTimestamp(pcommon.Timestamp(base + minute + 4_000_000))
	sp3a.Status().SetCode(ptrace.StatusCodeOk)
	sp3a.Attributes().PutStr("stage", "init")
	ev3 := sp3a.Events().AppendEmpty()
	ev3.SetName("ev.alpha")
	ev3.Attributes().PutInt("http.response.status_code", 500)
	lk3 := sp3a.Links().AppendEmpty()
	lk3.SetTraceID(pcommon.TraceID{15: 99})
	lk3.SetSpanID(pcommon.SpanID{7: 99})
	lk3.TraceState().FromRaw("linktimeout=1")
	lk3.Attributes().PutStr("kind", "payment_link")
	lk3.Attributes().PutStr("note", "linkedonly")

	// Trace 4 (res-timeout/staging, minute 2): resource-only & scope-only token hits.
	rsRes := td.ResourceSpans().AppendEmpty()
	rsRes.Resource().Attributes().PutStr("service.name", "res-timeout")
	rsRes.Resource().Attributes().PutStr("service.namespace", "staging")
	rsRes.Resource().Attributes().PutStr("deployment.region", "resonly-west")
	ssRes := rsRes.ScopeSpans().AppendEmpty()
	ssRes.Scope().SetName("scope-payment-lib")
	ssRes.Scope().Attributes().PutStr("scope.tag", "scopeonly-v2")

	sp4a := ssRes.Spans().AppendEmpty()
	sp4a.SetTraceID(pcommon.TraceID{15: 4})
	sp4a.SetSpanID(pcommon.SpanID{7: 6})
	sp4a.SetName("health")
	sp4a.SetStartTimestamp(pcommon.Timestamp(base + 2*minute))
	sp4a.SetEndTimestamp(pcommon.Timestamp(base + 2*minute + 1_000_000))
	sp4a.Status().SetCode(ptrace.StatusCodeOk)
	sp4a.Attributes().PutBool("ok", true)
	ev4 := sp4a.Events().AppendEmpty()
	ev4.SetName("ev.note")
	ev4.Attributes().PutStr("evkey", "evval")

	// Trace 5 (clean/prod, minute 2): no matching tokens.
	rsClean := td.ResourceSpans().AppendEmpty()
	rsClean.Resource().Attributes().PutStr("service.name", "clean")
	rsClean.Resource().Attributes().PutStr("service.namespace", "prod")
	sp5a := rsClean.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp5a.SetTraceID(pcommon.TraceID{15: 5})
	sp5a.SetSpanID(pcommon.SpanID{7: 7})
	sp5a.SetName("ping")
	sp5a.SetStartTimestamp(pcommon.Timestamp(base + 2*minute + 500_000))
	sp5a.SetEndTimestamp(pcommon.Timestamp(base + 2*minute + 1_000_000))
	sp5a.Status().SetCode(ptrace.StatusCodeOk)
	sp5a.Attributes().PutInt("http.response.status_code", 200)

	// Logs across services so SharedScope is active on multi-signal overview queries.
	ld := plog.NewLogs()
	rl := ld.ResourceLogs().AppendEmpty()
	rl.Resource().Attributes().PutStr("service.name", "api")
	rl.Resource().Attributes().PutStr("service.namespace", "prod")
	sl := rl.ScopeLogs().AppendEmpty()
	lr1 := sl.LogRecords().AppendEmpty()
	lr1.SetTimestamp(pcommon.Timestamp(base + 50_000))
	lr1.SetSeverityNumber(plog.SeverityNumberError)
	lr1.Body().SetStr("payment timeout on gateway")
	lr1.Attributes().PutInt("http.response.status_code", 500)
	lr2 := sl.LogRecords().AppendEmpty()
	lr2.SetTimestamp(pcommon.Timestamp(base + minute + 50_000))
	lr2.SetSeverityNumber(plog.SeverityNumberInfo)
	lr2.Body().SetStr("routine heartbeat")
	lr2.Attributes().PutInt("http.response.status_code", 200)

	sealedTraces := redactiontest.SealTraces(t, td)
	sealedLogs := redactiontest.SealLogs(t, ld)
	require.NoError(t, h.store.WithConn(func(conn driver.Conn) error {
		if _, err := spans.IngestReport(ctx, conn, sealedTraces); err != nil {
			return err
		}
		_, err := logs.IngestReport(ctx, conn, sealedLogs)
		return err
	}))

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
	unscopedStatus := func(val string) map[string]any {
		return map[string]any{
			"id":   "c_status",
			"type": "condition",
			"query": map[string]any{
				"field":         map[string]any{"path": []string{"attributes", "http.response.status_code"}, "type": "int64"},
				"fieldOperator": "=",
				"value":         val,
			},
		}
	}
	spanStatusCodeOp := func(op, val string) map[string]any {
		return map[string]any{
			"id":   "c_code",
			"type": "condition",
			"query": map[string]any{
				"field":         map[string]any{"name": "statusCode", "searchScope": "field"},
				"fieldOperator": op,
				"value":         val,
			},
		}
	}
	spanStatusCode := func(val string) map[string]any {
		return spanStatusCodeOp("=", val)
	}
	eventName := func(val string) map[string]any {
		return map[string]any{
			"id":   "c_ev",
			"type": "condition",
			"query": map[string]any{
				"field":         map[string]any{"name": "event.name", "searchScope": "field"},
				"fieldOperator": "=",
				"value":         val,
			},
		}
	}
	linkTraceState := func(val string) map[string]any {
		return map[string]any{
			"id":   "c_lk",
			"type": "condition",
			"query": map[string]any{
				"field":         map[string]any{"name": "link.traceState", "searchScope": "field"},
				"fieldOperator": "=",
				"value":         val,
			},
		}
	}
	group := func(op string, children ...any) map[string]any {
		return map[string]any{
			"id":   "g1",
			"type": "group",
			"group": map[string]any{
				"logicalOperator": op,
				"children":        children,
			},
		}
	}
	allSignals := func(q any) []any {
		return []any{map[string]any{
			"targetBuckets": 12,
			"queries": map[string]any{
				"traces":  q,
				"logs":    q,
				"metrics": q,
			},
		}}
	}
	tracesOnly := func(q any) []any {
		return []any{map[string]any{
			"targetBuckets": 12,
			"queries": map[string]any{
				"traces":  q,
				"logs":    false,
				"metrics": false,
			},
		}}
	}

	eventAttr := func(attrKey, val string) map[string]any {
		return map[string]any{
			"id":   "c_ev_attr",
			"type": "condition",
			"query": map[string]any{
				"field": map[string]any{
					"name":           attrKey,
					"searchScope":    "attribute",
					"attributeScope": "event",
					"type":           "string",
				},
				"fieldOperator": "=",
				"value":         val,
			},
		}
	}
	windowedAllSignals := func(q any) []any {
		return []any{map[string]any{
			"startTime":     strconv.FormatUint(base, 10),
			"endTime":       strconv.FormatUint(base+3*minute, 10),
			"targetBuckets": 12,
			"queries": map[string]any{
				"traces":  q,
				"logs":    q,
				"metrics": q,
			},
		}}
	}
	windowedSpanWithDownstream := func(traceQ any) []any {
		return []any{map[string]any{
			"startTime":     strconv.FormatUint(base, 10),
			"endTime":       strconv.FormatUint(base+3*minute, 10),
			"targetBuckets": 12,
			"queries": map[string]any{
				"traces":  traceQ,
				"logs":    textNode("CONTAINS", "timeout"),
				"metrics": textNode("CONTAINS", "timeout"),
			},
		}}
	}

	cases := []struct {
		name   string
		params any
	}{
		{"single_word_shared", allSignals(textNode("CONTAINS", "timeout"))},
		{"single_word_traces_only", tracesOnly(textNode("CONTAINS", "timeout"))},
		{"multi_word_and_shared", allSignals(textNode("CONTAINS", "timeout payment"))},
		{"explicit_and_group", allSignals(group("AND", textNode("CONTAINS", "timeout"), textNode("CONTAINS", "payment")))},
		{"quoted_phrase_same_owner", allSignals(textNode("CONTAINS", `"timeout payment"`))},
		{"or_two_tokens", allSignals(group("OR", textNode("CONTAINS", "timeout"), textNode("CONTAINS", "payment")))},
		{"or_field_and_token", tracesOnly(group("OR", spanStatusCode("Error"), textNode("CONTAINS", "linkedonly")))},
		{"or_event_and_token", tracesOnly(group("OR", eventName("retry.timeout"), textNode("CONTAINS", "resonly")))},
		{"not_single_token", allSignals(textNode("NOT CONTAINS", "timeout"))},
		{"not_multi_word", allSignals(textNode("NOT CONTAINS", "timeout payment"))},
		{"not_quoted_phrase", allSignals(textNode("NOT CONTAINS", `"timeout payment"`))},
		{"attr_and_not_token", allSignals(group("AND", unscopedStatus("500"), textNode("NOT CONTAINS", "timeout")))},
		{"token_or_not_token", allSignals(group("OR", textNode("CONTAINS", "linkedonly"), textNode("NOT CONTAINS", "timeout")))},
		{"attr_and_token_unscoped", allSignals(group("AND", unscopedStatus("500"), textNode("CONTAINS", "timeout")))},
		{"attr_and_link_token_split_must_not_match", allSignals(group("AND", unscopedStatus("500"), textNode("CONTAINS", "linktimeout")))},
		{"event_only_hit", allSignals(textNode("CONTAINS", "socket"))},
		{"event_same_event_and", allSignals(textNode("CONTAINS", "retry socket"))},
		{"event_split_across_events_must_not_match", allSignals(textNode("CONTAINS", "socket declined"))},
		{"event_and_link_split_must_not_match", allSignals(textNode("CONTAINS", "alpha payment_link"))},
		{"link_only_hit", allSignals(textNode("CONTAINS", "linkedonly"))},
		{"resource_only_hit", allSignals(textNode("CONTAINS", "resonly"))},
		{"scope_only_hit", allSignals(textNode("CONTAINS", "scopeonly"))},
		{"resource_plus_scope_and", allSignals(textNode("CONTAINS", "resonly scopeonly"))},
		{"resource_plus_scope_quoted_must_not_match", allSignals(textNode("CONTAINS", `"resonly scopeonly"`))},
		{"resource_plus_span_and", allSignals(textNode("CONTAINS", "resonly health"))},
		{"resource_plus_event_and", allSignals(textNode("CONTAINS", "resonly evval"))},
		{"event_field_and_text", tracesOnly(group("AND", eventName("retry.timeout"), textNode("CONTAINS", "socket")))},
		{"event_field_and_not_text", tracesOnly(group("AND", eventName("ev.alpha"), textNode("NOT CONTAINS", "timeout")))},
		{"root_field_and_text", tracesOnly(group("AND", spanStatusCode("Error"), textNode("CONTAINS", "timeout")))},
		{"and_child_or_group_split_events_must_not_match", tracesOnly(group("AND",
			group("OR", eventName("payment.aborted"), eventAttr("code", "declined")),
			textNode("CONTAINS", "socket"),
		))},
		{"and_child_or_group_same_event_matches", tracesOnly(group("AND",
			group("OR", eventName("retry.timeout"), eventAttr("code", "declined")),
			textNode("CONTAINS", "socket"),
		))},
		{"windowed_single_token", []any{map[string]any{
			"startTime":     strconv.FormatUint(base+minute, 10),
			"endTime":       strconv.FormatUint(base+2*minute+1_000_000, 10),
			"targetBuckets": 12,
			"queries": map[string]any{
				"traces":  textNode("CONTAINS", "timeout"),
				"logs":    textNode("CONTAINS", "timeout"),
				"metrics": textNode("CONTAINS", "timeout"),
			},
		}}},
		{"windowed_const_false_spaces", windowedAllSignals(textNode("CONTAINS", "   "))},
		{"windowed_const_false_delimiters", windowedAllSignals(textNode("CONTAINS", "!!!"))},
		{"windowed_const_false_dashes", windowedAllSignals(textNode("CONTAINS", "---"))},
		{"windowed_and_const_false_spaces_and_timeout", windowedAllSignals(group("AND", textNode("CONTAINS", "   "), textNode("CONTAINS", "timeout")))},
		{"windowed_and_const_false_delimiters_and_timeout", windowedAllSignals(group("AND", textNode("CONTAINS", "!!!"), textNode("CONTAINS", "timeout")))},
		{"windowed_and_dashes_and_timeout", windowedAllSignals(group("AND", textNode("CONTAINS", "---"), textNode("CONTAINS", "timeout")))},
		{"windowed_pruned_and_not_text_event_link", windowedSpanWithDownstream(group("AND", textNode("NOT CONTAINS", "timeout"), eventName("a"), linkTraceState("b")))},
		{"windowed_pruned_or_event_link_not_text_or_status_eq", windowedSpanWithDownstream(group("OR", group("AND", eventName("a"), linkTraceState("b"), textNode("NOT CONTAINS", "timeout")), spanStatusCode("Error")))},
		{"windowed_pruned_or_event_link_pos_text_or_status_neq", windowedSpanWithDownstream(group("OR", group("AND", eventName("a"), linkTraceState("b"), textNode("CONTAINS", "timeout")), spanStatusCodeOp("!=", "Error")))},
		{"windowed_folded_or_and_status_const_false_or_timeout", windowedSpanWithDownstream(group("OR", group("AND", spanStatusCode("Error"), textNode("CONTAINS", "   ")), textNode("CONTAINS", "timeout")))},
		{"windowed_folded_and_or_status_const_true_and_timeout", windowedSpanWithDownstream(group("AND", group("OR", spanStatusCode("Error"), textNode("NOT CONTAINS", "   ")), textNode("CONTAINS", "timeout")))},
		{"no_match_token", allSignals(textNode("CONTAINS", "zzzz_never_present"))},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := callHomeOverview(t, h, tc.params)
			want := callHomeOverviewUnprefiltered(t, h, tc.params)
			require.Equal(t, want, got)
		})
	}

	// Regression test for Bug 3: prefilteredNegTerms must not leak across sibling OR
	// branches in emitSpanSQL when a resource contains the negated token and a sibling
	// span in the same trace satisfies another branch.
	t.Run("or_sibling_negated_term_does_not_leak_across_branches", func(t *testing.T) {
		hNeg := setupHandler(t)
		tdNeg := ptrace.NewTraces()
		rs := tdNeg.ResourceSpans().AppendEmpty()
		rs.Resource().Attributes().PutStr("service.name", "svc-foo")
		rs.Resource().Attributes().PutStr("service.namespace", "prod")
		rs.Resource().Attributes().PutStr("env.tag", "foo bar")
		ss := rs.ScopeSpans().AppendEmpty()

		// Span A (Error): resource has "foo" and "bar"; span itself has neither "foo" nor "qux".
		spanA := ss.Spans().AppendEmpty()
		spanA.SetTraceID(pcommon.TraceID{15: 42})
		spanA.SetSpanID(pcommon.SpanID{7: 1})
		spanA.SetName("span-a")
		spanA.SetStartTimestamp(pcommon.Timestamp(base))
		spanA.SetEndTimestamp(pcommon.Timestamp(base + 1_000_000))
		spanA.Status().SetCode(ptrace.StatusCodeError)

		// Span B (Ok) in the same trace: carries "qux" so it matches the second branch, while Span A must not.
		spanB := ss.Spans().AppendEmpty()
		spanB.SetTraceID(pcommon.TraceID{15: 42})
		spanB.SetSpanID(pcommon.SpanID{7: 2})
		spanB.SetParentSpanID(pcommon.SpanID{7: 1})
		spanB.SetName("span-b")
		spanB.SetStartTimestamp(pcommon.Timestamp(base + minute))
		spanB.SetEndTimestamp(pcommon.Timestamp(base + minute + 1_000_000))
		spanB.Status().SetCode(ptrace.StatusCodeOk)
		spanB.Attributes().PutStr("extra", "qux")

		sealedNeg := redactiontest.SealTraces(t, tdNeg)
		require.NoError(t, hNeg.store.WithConn(func(conn driver.Conn) error {
			_, err := spans.IngestReport(ctx, conn, sealedNeg)
			return err
		}))

		for _, tc := range []struct {
			name  string
			query any
		}{
			{
				name: "or_not_foo_and_or_bar_baz_or_qux_not_foo",
				query: group("OR",
					textNode("NOT CONTAINS", "foo"),
					group("AND",
						group("OR", textNode("CONTAINS", "bar"), textNode("CONTAINS", "baz")),
						group("OR", textNode("CONTAINS", "qux"), textNode("NOT CONTAINS", "foo")),
					),
				),
			},
			{
				name: "or_not_foo_and_root_field_or_qux_not_foo",
				query: group("OR",
					textNode("NOT CONTAINS", "foo"),
					group("AND",
						spanStatusCode("Error"),
						group("OR", textNode("CONTAINS", "qux"), textNode("NOT CONTAINS", "foo")),
					),
				),
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				params := tracesOnly(tc.query)
				got := callHomeOverview(t, hNeg, params)
				want := callHomeOverviewUnprefiltered(t, hNeg, params)
				require.Equal(t, want, got)
				// Span A (Error) must never match: resource contains "foo" and Span A lacks "qux".
				for _, b := range got.Buckets {
					require.Zero(t, b.ErrorSpanCount, "Span A must not falsely match when resource contains negated token")
				}
			})
		}
	})

	// Verify MatchingRowsSQLWithScope ("s.*") excludes internal mask columns cleanly.
	t.Run("matching_rows_star_excludes_internal_cols", func(t *testing.T) {
		node := &search.QueryNode{
			Type:  "text",
			Query: &search.Query{FieldOperator: "CONTAINS", Value: "timeout payment"},
		}
		stmt, args, err := spans.MatchingRowsSQLWithScope(node, timerange.TimeRange{}, nil)
		require.NoError(t, err)
		require.NoError(t, h.store.WithDBRead(func(db *sql.DB) error {
			readColNames := func(q string, qArgs ...any) []string {
				rows, qErr := db.QueryContext(ctx, "select column_name from (describe "+q+")", qArgs...)
				require.NoError(t, qErr)
				defer rows.Close()
				var cols []string
				for rows.Next() {
					var name string
					require.NoError(t, rows.Scan(&name))
					cols = append(cols, name)
				}
				require.NoError(t, rows.Err())
				return cols
			}

			wantCols := readColNames("select * from spans")
			gotCols := readColNames(stmt, args...)
			require.Equal(t, wantCols, gotCols)

			var rowCount int
			require.NoError(t, db.QueryRowContext(ctx, "select count(*) from ("+stmt+")", args...).Scan(&rowCount))
			require.Equal(t, 3, rowCount, "expected span 1b, span 3a (link), and span 4a (resource+scope) to match 'timeout payment'")
			return nil
		}))
	})

	// Verify the generated SQL materializes candidate prefilters before otel_token_mask
	// and avoids duplicate home_spans evaluation across overview_timestamps and buckets.
	t.Run("plan_prefilters_and_materializes_home_spans", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			params   any
			wantCand bool
			maxMask  int
		}{
			{"single_token", allSignals(textNode("CONTAINS", "timeout")), true, 3},
			{"multi_token_and", allSignals(textNode("CONTAINS", "timeout payment")), true, 3},
			{"token_or", allSignals(group("OR", textNode("CONTAINS", "timeout"), textNode("CONTAINS", "payment"))), true, 3},
			{"not_token", allSignals(textNode("NOT CONTAINS", "timeout")), false, 3},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rawParams, err := json.Marshal(tc.params)
				require.NoError(t, err)
				opts, err := decodeHomeOverviewOptions(rawParams)
				require.NoError(t, err)
				prefix, args, err := homeOverviewSearchSources(opts)
				require.NoError(t, err)
				require.Contains(t, prefix, "home_spans as materialized (")

				start := strings.Index(prefix, "home_spans as materialized (")
				end := strings.Index(prefix[start:], "), home_logs as (")
				require.Greater(t, end, 0)
				homeSpansSQL := prefix[start : start+end]
				if tc.wantCand {
					require.Contains(t, homeSpansSQL, "search_span_candidates as materialized (")
				} else {
					require.NotContains(t, homeSpansSQL, "search_span_candidates as materialized (")
				}
				require.LessOrEqual(t, strings.Count(homeSpansSQL, "otel_token_mask"), tc.maxMask)

				// Confirm DuckDB executes EXPLAIN ANALYZE cleanly with materialized CTEs.
				builder := discovery.Builder{Offset: len(args)}
				stmt := prefix + ", " + builder.HomeOverview(discovery.HomeOverviewQuery{
					TargetBuckets: 12,
					Sources: discovery.OverviewSources{
						Spans:        "home_spans",
						Logs:         "home_logs",
						MetricPoints: "home_metric_points",
					},
				})
				allArgs := append(args, builder.Args()...)
				require.NoError(t, h.store.WithDBRead(func(db *sql.DB) error {
					var key, plan string
					require.NoError(t, db.QueryRowContext(ctx, "explain analyze "+stmt, allArgs...).Scan(&key, &plan))
					require.Contains(t, plan, "home_spans")
					if tc.wantCand {
						require.Contains(t, plan, "search_span_candidates")
					}
					return nil
				}))
			})
		}
	})
}
