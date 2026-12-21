package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

func TestResolveTelemetrySearchWindowsAndErrors(t *testing.T) {
	now := time.Date(2026, 10, 2, 9, 30, 0, 123456789, time.FixedZone("offset", -7*60*60))
	query, err := resolveTelemetrySearch(telemetrySearchOptions{Since: time.Hour, Limit: 25}, false, now)
	require.NoError(t, err)
	assert.Equal(t, strconv.FormatInt(now.Add(-time.Hour).UnixNano(), 10), *query.StartTime)
	assert.Equal(t, strconv.FormatInt(now.UnixNano(), 10), *query.EndTime)

	query, err = resolveTelemetrySearch(telemetrySearchOptions{
		Since: time.Hour, Start: "2026-10-02T08:00:00.000000001Z",
		End: "2026-10-02T09:00:00.999999999+01:00", Limit: 7,
	}, false, now)
	require.NoError(t, err)
	assert.Equal(t, "1790928000000000001", *query.StartTime)
	assert.Equal(t, "1790928000999999999", *query.EndTime)

	allTimeWindow, err := resolveTelemetryWindow(telemetrySearchOptions{AllTime: true, Since: time.Hour, Limit: 25}, telemetryWindowFlags{}, now, nil)
	require.NoError(t, err)
	assert.Nil(t, allTimeWindow.Query.StartTime)
	assert.Nil(t, allTimeWindow.Query.EndTime)
	assert.False(t, allTimeWindow.UsedNowSince)

	latestNs := uint64(1_700_000_000_000_000_000)
	latestWindow, err := resolveTelemetryWindow(telemetrySearchOptions{Since: 30 * time.Minute, Anchor: "latest", Limit: 25}, telemetryWindowFlags{AnchorChanged: true}, now, &latestNs)
	require.NoError(t, err)
	assert.Equal(t, strconv.FormatUint(latestNs-uint64(30*time.Minute), 10), *latestWindow.Query.StartTime)
	assert.Equal(t, strconv.FormatUint(latestNs, 10), *latestWindow.Query.EndTime)
	assert.False(t, latestWindow.UsedNowSince)

	nearEpochNs := uint64(10 * time.Minute)
	clampedWindow, err := resolveTelemetryWindow(telemetrySearchOptions{Since: time.Hour, Anchor: "latest", Limit: 25}, telemetryWindowFlags{AnchorChanged: true}, now, &nearEpochNs)
	require.NoError(t, err)
	assert.Equal(t, "0", *clampedWindow.Query.StartTime)
	assert.Equal(t, strconv.FormatUint(nearEpochNs, 10), *clampedWindow.Query.EndTime)

	emptyLatestWindow, err := resolveTelemetryWindow(telemetrySearchOptions{Since: time.Hour, Anchor: "latest", Limit: 25}, telemetryWindowFlags{AnchorChanged: true}, now, nil)
	require.NoError(t, err)
	assert.Equal(t, strconv.FormatInt(now.Add(-time.Hour).UnixNano(), 10), *emptyLatestWindow.Query.StartTime)
	assert.Equal(t, strconv.FormatInt(now.UnixNano(), 10), *emptyLatestWindow.Query.EndTime)
	assert.False(t, emptyLatestWindow.UsedNowSince)

	zeroLatestNs := uint64(0)
	zeroLatestWindow, err := resolveTelemetryWindow(telemetrySearchOptions{Since: time.Hour, Anchor: "latest", Limit: 25}, telemetryWindowFlags{AnchorChanged: true}, now, &zeroLatestNs)
	require.NoError(t, err)
	assert.Equal(t, "0", *zeroLatestWindow.Query.StartTime)
	assert.Equal(t, "0", *zeroLatestWindow.Query.EndTime)
	assert.False(t, zeroLatestWindow.UsedNowSince)

	preEpochNow := time.Unix(10000, 0).UTC()
	hugeSinceWindow, err := resolveTelemetryWindow(telemetrySearchOptions{Since: 600000 * time.Hour, Limit: 25}, telemetryWindowFlags{SinceChanged: true}, preEpochNow, nil)
	require.NoError(t, err)
	assert.Equal(t, "0", *hugeSinceWindow.Query.StartTime)
	assert.Equal(t, strconv.FormatInt(preEpochNow.UnixNano(), 10), *hugeSinceWindow.Query.EndTime)
	assert.True(t, hugeSinceWindow.UsedNowSince)

	// Shifted anchors: now-<duration> and latest-<duration>.
	nowShift, err := resolveTelemetryWindow(telemetrySearchOptions{Since: 15 * time.Minute, Anchor: "now-30m", Limit: 25}, telemetryWindowFlags{SinceChanged: true, AnchorChanged: true}, now, nil)
	require.NoError(t, err)
	assert.Equal(t, strconv.FormatInt(now.Add(-45*time.Minute).UnixNano(), 10), *nowShift.Query.StartTime)
	assert.Equal(t, strconv.FormatInt(now.Add(-30*time.Minute).UnixNano(), 10), *nowShift.Query.EndTime)
	assert.False(t, nowShift.UsedNowSince)
	assert.True(t, nowShift.HasStart)
	assert.True(t, nowShift.HasEnd)

	latestShift, err := resolveTelemetryWindow(telemetrySearchOptions{Since: 5 * time.Minute, Anchor: "latest-1h", Limit: 25}, telemetryWindowFlags{SinceChanged: true, AnchorChanged: true}, now, &latestNs)
	require.NoError(t, err)
	assert.Equal(t, strconv.FormatUint(latestNs-uint64(65*time.Minute), 10), *latestShift.Query.StartTime)
	assert.Equal(t, strconv.FormatUint(latestNs-uint64(time.Hour), 10), *latestShift.Query.EndTime)
	assert.False(t, latestShift.UsedNowSince)
	assert.True(t, latestShift.HasStart)
	assert.True(t, latestShift.HasEnd)

	// Empty-store fallback on latest-<duration> shifts relative to now.
	emptyLatestShift, err := resolveTelemetryWindow(telemetrySearchOptions{Since: 5 * time.Minute, Anchor: "latest-1h", Limit: 25}, telemetryWindowFlags{SinceChanged: true, AnchorChanged: true}, now, nil)
	require.NoError(t, err)
	assert.Equal(t, strconv.FormatInt(now.Add(-65*time.Minute).UnixNano(), 10), *emptyLatestShift.Query.StartTime)
	assert.Equal(t, strconv.FormatInt(now.Add(-time.Hour).UnixNano(), 10), *emptyLatestShift.Query.EndTime)
	assert.False(t, emptyLatestShift.UsedNowSince)

	// Bare --anchor latest on DefaultUnbounded commands (metric/evals) defaults --since to 1h.
	defaultUnboundedAnchor, err := resolveTelemetryWindow(telemetrySearchOptions{Anchor: "latest", Limit: 25}, telemetryWindowFlags{AnchorChanged: true, DefaultUnbounded: true}, now, &latestNs)
	require.NoError(t, err)
	assert.Equal(t, strconv.FormatUint(latestNs-uint64(time.Hour), 10), *defaultUnboundedAnchor.Query.StartTime)
	assert.Equal(t, strconv.FormatUint(latestNs, 10), *defaultUnboundedAnchor.Query.EndTime)

	// --since combined with --end or --start (and half-open preserved when --since is omitted).
	endTarget := time.Date(2026, 10, 2, 9, 0, 0, 0, time.UTC)
	endWithSince, err := resolveTelemetryWindow(telemetrySearchOptions{Since: 5 * time.Minute, End: endTarget.Format(time.RFC3339), Limit: 25}, telemetryWindowFlags{SinceChanged: true, EndChanged: true}, now, nil)
	require.NoError(t, err)
	assert.Equal(t, strconv.FormatInt(endTarget.Add(-5*time.Minute).UnixNano(), 10), *endWithSince.Query.StartTime)
	assert.Equal(t, strconv.FormatInt(endTarget.UnixNano(), 10), *endWithSince.Query.EndTime)
	assert.True(t, endWithSince.HasStart)
	assert.True(t, endWithSince.HasEnd)

	startTarget := time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC)
	startWithSince, err := resolveTelemetryWindow(telemetrySearchOptions{Since: 5 * time.Minute, Start: startTarget.Format(time.RFC3339), Limit: 25}, telemetryWindowFlags{SinceChanged: true, StartChanged: true}, now, nil)
	require.NoError(t, err)
	assert.Equal(t, strconv.FormatInt(startTarget.UnixNano(), 10), *startWithSince.Query.StartTime)
	assert.Equal(t, strconv.FormatInt(startTarget.Add(5*time.Minute).UnixNano(), 10), *startWithSince.Query.EndTime)
	assert.True(t, startWithSince.HasStart)
	assert.True(t, startWithSince.HasEnd)

	strPtr := func(s string) *string { return &s }
	scopedPayload := statsPayload{
		Storage: &statsStorage{},
		Traces:  &statsTraces{LastReceived: strPtr("100")},
		Logs:    &statsLogs{LastReceived: strPtr("200")},
		Metrics: &statsMetrics{LastReceived: strPtr("0")},
		Evals:   &statsEvals{LastReceived: strPtr("400")},
	}
	gotTrace, err := latestStoredTimestampNs(scopedPayload, latestScopeTraces)
	require.NoError(t, err)
	require.NotNil(t, gotTrace)
	assert.Equal(t, uint64(100), *gotTrace)

	gotLog, err := latestStoredTimestampNs(scopedPayload, latestScopeLogs)
	require.NoError(t, err)
	require.NotNil(t, gotLog)
	assert.Equal(t, uint64(200), *gotLog)

	gotMetric, err := latestStoredTimestampNs(scopedPayload, latestScopeMetrics)
	require.NoError(t, err)
	require.NotNil(t, gotMetric)
	assert.Equal(t, uint64(0), *gotMetric)

	gotEval, err := latestStoredTimestampNs(scopedPayload, latestScopeEvals)
	require.NoError(t, err)
	require.NotNil(t, gotEval)
	assert.Equal(t, uint64(400), *gotEval)

	gotAll, err := latestStoredTimestampNs(scopedPayload, latestScopeAllTelemetry)
	require.NoError(t, err)
	require.NotNil(t, gotAll)
	assert.Equal(t, uint64(200), *gotAll)

	for _, tc := range []struct {
		name    string
		options telemetrySearchOptions
		flags   telemetryWindowFlags
		message string
	}{
		{"since conflict", telemetrySearchOptions{Since: time.Hour, Start: "2026-10-02T08:00:00Z", End: "2026-10-02T09:00:00Z", Limit: 25}, telemetryWindowFlags{SinceChanged: true, StartChanged: true, EndChanged: true}, "cannot be combined with both"},
		{"zero since", telemetrySearchOptions{Limit: 25}, telemetryWindowFlags{}, "greater than zero"},
		{"zero limit", telemetrySearchOptions{Since: time.Hour}, telemetryWindowFlags{}, "greater than zero"},
		{"bad start", telemetrySearchOptions{Since: time.Hour, Start: "yesterday", Limit: 25}, telemetryWindowFlags{StartChanged: true}, "use RFC3339"},
		{"start plus since overflow", telemetrySearchOptions{Since: time.Hour, Start: "2554-07-21T23:34:33Z", Limit: 25}, telemetryWindowFlags{SinceChanged: true, StartChanged: true}, "exceeds the supported nanosecond timestamp range"},
		{"reverse range", telemetrySearchOptions{Since: time.Hour, Start: "2026-10-02T09:00:00Z", End: "2026-10-02T08:00:00Z", Limit: 25}, telemetryWindowFlags{StartChanged: true, EndChanged: true}, "must not be after"},
		{"invalid anchor", telemetrySearchOptions{Since: time.Hour, Anchor: "future", Limit: 25}, telemetryWindowFlags{AnchorChanged: true}, `invalid --anchor "future": use now, latest, now-<duration>, or latest-<duration>`},
		{"empty anchor", telemetrySearchOptions{Since: time.Hour, Anchor: "", Limit: 25}, telemetryWindowFlags{AnchorChanged: true}, `invalid --anchor "": use now, latest, now-<duration>, or latest-<duration>`},
		{"zero anchor offset", telemetrySearchOptions{Since: time.Hour, Anchor: "latest-0s", Limit: 25}, telemetryWindowFlags{AnchorChanged: true}, "offset must be a positive duration"},
		{"negative anchor offset", telemetrySearchOptions{Since: time.Hour, Anchor: "now--5m", Limit: 25}, telemetryWindowFlags{AnchorChanged: true}, "offset must be a positive duration"},
		{"signed positive anchor offset", telemetrySearchOptions{Since: time.Hour, Anchor: "latest-+5m", Limit: 25}, telemetryWindowFlags{AnchorChanged: true}, "offset must be a positive duration"},
		{"space in anchor offset", telemetrySearchOptions{Since: time.Hour, Anchor: "latest- 5m", Limit: 25}, telemetryWindowFlags{AnchorChanged: true}, "offset must be a positive duration"},
		{"missing anchor offset", telemetrySearchOptions{Since: time.Hour, Anchor: "now-", Limit: 25}, telemetryWindowFlags{AnchorChanged: true}, "offset must be a positive duration"},
		{"plus anchor", telemetrySearchOptions{Since: time.Hour, Anchor: "now+5m", Limit: 25}, telemetryWindowFlags{AnchorChanged: true}, "use now, latest, now-<duration>, or latest-<duration>"},
		{"all-time with since", telemetrySearchOptions{AllTime: true, Since: time.Hour, Limit: 25}, telemetryWindowFlags{SinceChanged: true}, "--all-time cannot be combined with --since, --anchor, --start, or --end"},
		{"all-time with anchor", telemetrySearchOptions{AllTime: true, Anchor: "latest", Limit: 25}, telemetryWindowFlags{AnchorChanged: true}, "--all-time cannot be combined with --since, --anchor, --start, or --end"},
		{"all-time with start", telemetrySearchOptions{AllTime: true, Start: "2026-10-02T08:00:00Z", Limit: 25}, telemetryWindowFlags{StartChanged: true}, "--all-time cannot be combined with --since, --anchor, --start, or --end"},
		{"all-time with end", telemetrySearchOptions{AllTime: true, End: "2026-10-02T08:00:00Z", Limit: 25}, telemetryWindowFlags{EndChanged: true}, "--all-time cannot be combined with --since, --anchor, --start, or --end"},
		{"anchor with start", telemetrySearchOptions{Since: time.Hour, Anchor: "latest", Start: "2026-10-02T08:00:00Z", Limit: 25}, telemetryWindowFlags{AnchorChanged: true, StartChanged: true}, "--anchor cannot be combined with --start or --end"},
		{"anchor with end", telemetrySearchOptions{Since: time.Hour, Anchor: "now", End: "2026-10-02T08:00:00Z", Limit: 25}, telemetryWindowFlags{AnchorChanged: true, EndChanged: true}, "--anchor cannot be combined with --start or --end"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := resolveTelemetryWindow(tc.options, tc.flags, now, nil)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.message)
		})
	}
}

func TestSearchCommandsSummaryContract(t *testing.T) {
	const traceSummary = `{"traceId":"0123456789abcdef0123456789abcdef","hasRootSpan":true,"rootSpan":{"serviceName":"checkout","name":"POST /checkout"},"startTime":"1790928000123456789","durationNs":"9007199254740993","spanCount":4,"errorCount":1}`
	const matchedSpans = `[{"traceId":"0123456789abcdef0123456789abcdef","spanId":"00000000000000a1"},{"traceId":"0123456789abcdef0123456789abcdef","spanId":"00000000000000a2"}]`
	const traceTableOutput = "traceId                           hasRootSpan  rootSpan                                            startTime            durationNs        spanCount  errorCount  matchedSpans (row traceId omitted)                           \n" +
		"--------------------------------  -----------  --------------------------------------------------  -------------------  ----------------  ---------  ----------  -------------------------------------------------------------\n" +
		"0123456789abcdef0123456789abcdef  true         {\"name\":\"POST /checkout\",\"serviceName\":\"checkout\"}  1790928000123456789  9007199254740993  4          1           [{\"spanId\":\"00000000000000a1\"},{\"spanId\":\"00000000000000a2\"}]\n"
	const logSummary = `{"logRef":"018f0000-0000-7000-8000-000000000001","timestamp":"1790928000123456789","severityText":"ERROR","severityNumber":17,"serviceName":"checkout","bodyPreview":"card declined"}`
	const metricSummary = `{"metricRef":"018f0000-0000-7000-8000-000000000002","name":"http.server.duration","unit":"ms","metricType":"Sum","aggregationTemporalityCode":null,"aggregationTemporality":null,"isMonotonic":true,"serviceName":"checkout","seriesCount":3,"seriesCardinality":7,"dataPointCount":9007199254740993,"lastValue":12.500,"lastSeen":"1790928000123456789"}`

	cases := []struct {
		command          string
		method           string
		fields           []string
		fixedNow         time.Time
		serviceField     map[string]any
		serverResult     func(filtered bool) string
		wantJSONFiltered string
		wantJSONAll      string
		wantExactTable   string
		wantTableSubstrs []string
		forbidSubstrs    []string
		twoRows          string
		twoRowsFiltered  string
		wantTrimmedJSON  string
		badArgs          []string
		badErr           string
		helpSubstrs      []string
	}{
		{
			command:      "traces",
			method:       "searchTraceSummaries",
			fields:       traceSummaryFields,
			fixedNow:     time.Date(2026, 10, 2, 9, 0, 0, 0, time.UTC),
			serviceField: map[string]any{"name": "serviceName", "searchScope": "field", "type": "string"},
			serverResult: func(filtered bool) string {
				const serviceBreakdown = `,"serviceBreakdown":[{"key":"service:checkout","label":"checkout","count":4,"other":false}]`
				body := `[` + traceSummary[:len(traceSummary)-1] + serviceBreakdown
				if filtered {
					body += `,"matchedSpans":` + matchedSpans
				}
				return body + `}]`
			},
			wantJSONFiltered: `[` + traceSummary[:len(traceSummary)-1] + `,"matchedSpans":` + matchedSpans + `}]`,
			wantJSONAll:      `[` + traceSummary + `]`,
			wantExactTable:   traceTableOutput,
			twoRows: `[{"traceId":"1","hasRootSpan":false,"rootSpan":null,"startTime":"1","durationNs":null,"spanCount":1,"errorCount":0},` +
				`{"traceId":"2","hasRootSpan":false,"rootSpan":null,"startTime":"2","durationNs":null,"spanCount":1,"errorCount":0}]`,
			twoRowsFiltered: `[{"traceId":"1","hasRootSpan":false,"rootSpan":null,"startTime":"1","durationNs":null,"spanCount":1,"errorCount":0,"matchedSpans":[{"traceId":"1","spanId":"0000000000000001"}]},` +
				`{"traceId":"2","hasRootSpan":false,"rootSpan":null,"startTime":"2","durationNs":null,"spanCount":1,"errorCount":0,"matchedSpans":[{"traceId":"2","spanId":"0000000000000002"}]}]`,
			wantTrimmedJSON: `[{"traceId":"1","hasRootSpan":false,"rootSpan":null,"startTime":"1","durationNs":null,"spanCount":1,"errorCount":0,"matchedSpans":[{"traceId":"1","spanId":"0000000000000001"}]}]`,
			badArgs:         []string{"--limit", "0"},
			badErr:          "--limit must be greater than zero",
			helpSubstrs:     []string{"🧵", "--service", "--status", "--min-duration", "--since", "default 1h0m0s", "--start", "--end", "--limit", "default 25", "--endpoint", "--json", "checkout"},
		},
		{
			command:          "logs",
			method:           "searchLogSummaries",
			fields:           logSummaryFields,
			fixedNow:         time.Date(2026, 10, 2, 9, 0, 0, 987654321, time.UTC),
			serviceField:     map[string]any{"name": "serviceName", "searchScope": "field", "type": "string"},
			serverResult:     func(bool) string { return `[` + logSummary + `]` },
			wantJSONFiltered: `[` + logSummary + `]`,
			wantJSONAll:      `[` + logSummary + `]`,
			wantTableSubstrs: append(append([]string(nil), logSummaryFields...), "1790928000123456789"),
			twoRows: `[{"logRef":"1","timestamp":"1","severityText":"INFO","severityNumber":9,"serviceName":"svc","bodyPreview":"one"},` +
				`{"logRef":"2","timestamp":"2","severityText":"INFO","severityNumber":9,"serviceName":"svc","bodyPreview":"two"}]`,
			badArgs:     []string{"--since", "0s"},
			badErr:      "--since must be greater than zero",
			helpSubstrs: []string{"🪵", "--service", "--severity", "--body", "--since", "default 1h0m0s", "--start", "--end", "--limit", "default 25", "--endpoint", "--json", "checkout"},
		},
		{
			command:          "metrics",
			method:           "searchMetricSummaries",
			fields:           metricSummaryFields,
			fixedNow:         time.Date(2026, 10, 2, 9, 0, 0, 111222333, time.UTC),
			serviceField:     map[string]any{"name": "service.name", "searchScope": "attribute", "attributeScope": "resource", "type": "string"},
			serverResult:     func(bool) string { return `[` + metricSummary + `]` },
			wantJSONFiltered: `[` + metricSummary + `]`,
			wantJSONAll:      `[` + metricSummary + `]`,
			wantTableSubstrs: append(append([]string(nil), metricSummaryFields...), "018f0000-0000-7000-8000-000000000002", "9007199254740993"),
			forbidSubstrs:    []string{"id"},
			twoRows: `[{"metricRef":"1","name":"requests","unit":"1","metricType":"Gauge","aggregationTemporalityCode":null,"aggregationTemporality":null,"isMonotonic":null,"serviceName":"svc","seriesCount":1,"seriesCardinality":1,"dataPointCount":1,"lastValue":1,"lastSeen":"1"},` +
				`{"metricRef":"2","name":"requests","unit":"1","metricType":"Gauge","aggregationTemporalityCode":null,"aggregationTemporality":null,"isMonotonic":null,"serviceName":"svc","seriesCount":1,"seriesCardinality":1,"dataPointCount":1,"lastValue":2,"lastSeen":"2"}]`,
			badArgs:     []string{"--start", "later"},
			badErr:      "use RFC3339",
			helpSubstrs: []string{"📈", "--service", "--since", "default 1h0m0s", "--start", "--end", "--limit", "default 25", "--endpoint", "--json", "checkout", "metricRef"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.command, func(t *testing.T) {
			t.Run("summary fields, service filter, and single clock read", func(t *testing.T) {
				requests := make(chan queryRPCRequest, 3)
				viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var req queryRPCRequest
					require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
					requests <- req
					_, err := w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + tc.serverResult(req.Params["query"] != nil) + `}`))
					require.NoError(t, err)
				}))
				defer viewer.Close()

				clockCalls := 0
				out, _, err := execCLI(t, cliOptions{
					client: viewer.Client(),
					now: func() time.Time {
						clockCalls++
						return tc.fixedNow
					},
					mergeErr: true,
				}, tc.command, "--endpoint", viewer.URL, "--service", "checkout", "--limit", "25")
				require.NoError(t, err)
				assert.Equal(t, 1, clockCalls)
				if tc.wantExactTable != "" {
					assert.Equal(t, tc.wantExactTable, out)
				}
				for _, text := range tc.wantTableSubstrs {
					assert.Contains(t, out, text)
				}
				for _, forbidden := range tc.forbidSubstrs {
					assert.NotContains(t, out, forbidden)
				}

				req := <-requests
				assert.Equal(t, tc.method, req.Method)
				assert.Equal(t, float64(26), req.Params["limit"])
				assert.Equal(t, strconv.FormatInt(tc.fixedNow.Add(-time.Hour).UnixNano(), 10), req.Params["startTime"])
				assert.Equal(t, strconv.FormatInt(tc.fixedNow.UnixNano(), 10), req.Params["endTime"])
				condition := req.Params["query"].(map[string]any)["query"].(map[string]any)
				assert.Equal(t, "checkout", condition["value"])
				assert.Equal(t, tc.serviceField, condition["field"])

				out, _, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(tc.fixedNow), mergeErr: true},
					tc.command, "--endpoint", viewer.URL, "--service", "checkout", "--json")
				require.NoError(t, err)
				assert.Equal(t, tc.wantJSONFiltered+"\n", out)
				<-requests

				out, _, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(tc.fixedNow), mergeErr: true},
					tc.command, "--endpoint", viewer.URL, "--json")
				require.NoError(t, err)
				assert.Equal(t, tc.wantJSONAll+"\n", out)
				for _, forbidden := range tc.forbidSubstrs {
					assert.NotContains(t, out, `"`+forbidden+`"`)
				}
				<-requests
			})

			t.Run("truncation and empty", func(t *testing.T) {
				two := staticRPCServer(t, `{"jsonrpc":"2.0","id":1,"result":`+tc.twoRows+`}`)
				result, err := requestTelemetrySearch(context.Background(), two.Client(), two.URL, tc.method, telemetrySearchQuery{Limit: 1}, tc.fields)
				require.NoError(t, err)
				assert.True(t, result.Truncated)
				assert.Len(t, result.Summaries, 1)

				out, errOut, err := execCLI(t, cliOptions{client: two.Client()}, tc.command, "--endpoint", two.URL, "--limit", "1")
				require.NoError(t, err)
				assert.Contains(t, out, "[1 rows shown; more rows available; use --limit to return more]")
				assert.Equal(t, "Note: truncated at --limit 1. Narrow with filters or raise --limit to see more.\n", errOut)
				if tc.command == "traces" {
					assert.NotContains(t, out, "  2 ")
				}

				if tc.twoRowsFiltered != "" {
					filtered := staticRPCServer(t, `{"jsonrpc":"2.0","id":1,"result":`+tc.twoRowsFiltered+`}`)
					out, errOut, err = execCLI(t, cliOptions{client: filtered.Client()}, tc.command, "--endpoint", filtered.URL, "--service", "checkout", "--limit", "1", "--json")
					require.NoError(t, err)
					assert.Equal(t, tc.wantTrimmedJSON+"\n", out)
					assert.Equal(t, "Note: truncated at --limit 1. Narrow with filters or raise --limit to see more.\n", errOut)
				}

				empty := staticRPCServer(t, `{"jsonrpc":"2.0","id":1,"result":[]}`)
				result, err = requestTelemetrySearch(context.Background(), empty.Client(), empty.URL, tc.method, telemetrySearchQuery{Limit: 25}, tc.fields)
				require.NoError(t, err)
				assert.Empty(t, result.Rows)
				assert.NotNil(t, result.Summaries)
				assert.Empty(t, result.Summaries)
			})

			t.Run("malformed arguments offline", func(t *testing.T) {
				args := append([]string{tc.command}, tc.badArgs...)
				_, _, err := execCLI(t, cliOptions{client: offlineHTTPClient(t)}, args...)
				require.ErrorContains(t, err, tc.badErr)
			})

			t.Run("offline help", func(t *testing.T) {
				out, _, err := execCLI(t, cliOptions{client: offlineHTTPClient(t), mergeErr: true},
					tc.command, "--help", "--endpoint", "http://127.0.0.1:1")
				require.NoError(t, err)
				for _, text := range tc.helpSubstrs {
					assert.Contains(t, out, text)
				}
			})
		})
	}
}

func TestMatchedSpansForTableKeepsForeignIDsAndRepeatedMatches(t *testing.T) {
	own := map[string]any{"traceId": "parent", "spanId": "a", "count": json.Number("9007199254740993")}
	foreign := map[string]any{"traceId": "other", "spanId": "a"}
	unknown := map[string]any{"traceId": nil, "spanId": "b"}
	matches := []any{own, foreign, unknown, own}
	display := map[string]any{"spanId": "a", "count": json.Number("9007199254740993")}
	assert.Equal(t, []any{display, foreign, unknown, display}, matchedSpansForTable("parent", matches))
	assert.Equal(t, "parent", own["traceId"])
	assert.Equal(t, []any{}, matchedSpansForTable("parent", []any{}))
	assert.Nil(t, matchedSpansForTable("parent", nil))
}

func TestMetricsCommandThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, _, _, metricsExporter := startAttributeIntegration(t)
	data := pmetric.NewMetrics()
	resource := data.ResourceMetrics().AppendEmpty()
	resource.Resource().Attributes().PutStr("service.name", "checkout")
	metrics := resource.ScopeMetrics().AppendEmpty().Metrics()
	for i, description := range []string{"received request duration", ""} {
		metric := metrics.AppendEmpty()
		metric.SetName("duration" + strconv.Itoa(i))
		metric.SetDescription(description)
		metric.SetUnit("ms")
		point := metric.SetEmptyGauge().DataPoints().AppendEmpty()
		point.SetTimestamp(1)
		point.SetIntValue(42)
	}
	require.NoError(t, metricsExporter.ConsumeMetrics(t.Context(), data))

	args := []string{"metrics", "--endpoint", endpoint, "--start", "1970-01-01T00:00:00Z"}
	table, err := runCLI(t, args...)
	require.NoError(t, err)
	assert.NotContains(t, table, "description")

	output, err := runCLI(t, append(args, "--json")...)
	require.NoError(t, err)
	var summaries []map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(output), &summaries))
	require.Len(t, summaries, 2)
	var descriptions []string
	for _, summary := range summaries {
		for _, field := range metricSummaryFields {
			require.Contains(t, summary, field)
		}
		assert.NotContains(t, summary, "description")
		assert.JSONEq(t, `"checkout"`, string(summary["serviceName"]))
		assert.JSONEq(t, `42`, string(summary["lastValue"]))
		var ref string
		require.NoError(t, json.Unmarshal(summary["metricRef"], &ref))
		detail, err := runCLI(t, "metric", ref, "--endpoint", endpoint, "--json")
		require.NoError(t, err)
		var descriptor map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(detail), &descriptor))
		require.Contains(t, descriptor, "description")
		var description string
		require.NoError(t, json.Unmarshal(descriptor["description"], &description))
		descriptions = append(descriptions, description)
	}
	assert.ElementsMatch(t, []string{"received request duration", ""}, descriptions)

	// --name filters exact metric name alone and combined with --service.
	filteredJSON, err := runCLI(t, "metrics", "--endpoint", endpoint, "--all-time", "--name", "duration1", "--json")
	require.NoError(t, err)
	var filtered []map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(filteredJSON), &filtered))
	require.Len(t, filtered, 1)
	assert.JSONEq(t, `"duration1"`, string(filtered[0]["name"]))

	svcFilteredJSON, err := runCLI(t, "metrics", "--endpoint", endpoint, "--all-time", "--service", "checkout", "--name", "duration0", "--json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(svcFilteredJSON), &filtered))
	require.Len(t, filtered, 1)
	assert.JSONEq(t, `"duration0"`, string(filtered[0]["name"]))

	_, _, err = execCLI(t, cliOptions{client: offlineHTTPClient(t)}, "metrics", "--name", "   ")
	require.ErrorContains(t, err, "--name cannot be empty")
}

func TestTelemetryCommandsAllTimeAnchorLatestAndEmptyHint(t *testing.T) {
	now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	const latestTraceNs = uint64(1_577_836_800_000_000_000)  // 2020-01-01T00:00:00Z
	const latestLogNs = uint64(1_577_836_860_000_000_000)    // 2020-01-01T00:01:00Z
	const latestMetricNs = uint64(1_577_840_400_000_000_000) // 2020-01-01T01:00:00Z

	for _, tc := range []struct {
		command        string
		method         string
		signalLabel    string
		signalLatestNs uint64
		twoRows        string
	}{
		{
			command:        "traces",
			method:         "searchTraceSummaries",
			signalLabel:    "trace telemetry",
			signalLatestNs: latestTraceNs,
			twoRows: `[{"traceId":"1","hasRootSpan":false,"rootSpan":null,"startTime":"1","durationNs":null,"spanCount":1,"errorCount":0},` +
				`{"traceId":"2","hasRootSpan":false,"rootSpan":null,"startTime":"2","durationNs":null,"spanCount":1,"errorCount":0}]`,
		},
		{
			command:        "logs",
			method:         "searchLogSummaries",
			signalLabel:    "log telemetry",
			signalLatestNs: latestLogNs,
			twoRows: `[{"logRef":"1","timestamp":"1","severityText":"INFO","severityNumber":9,"serviceName":"svc","bodyPreview":"one"},` +
				`{"logRef":"2","timestamp":"2","severityText":"INFO","severityNumber":9,"serviceName":"svc","bodyPreview":"two"}]`,
		},
		{
			command:        "metrics",
			method:         "searchMetricSummaries",
			signalLabel:    "metric telemetry",
			signalLatestNs: latestMetricNs,
			twoRows: `[{"metricRef":"1","name":"requests","unit":"1","metricType":"Gauge","aggregationTemporalityCode":null,"aggregationTemporality":null,"isMonotonic":null,"serviceName":"svc","seriesCount":1,"seriesCardinality":1,"dataPointCount":1,"lastValue":1,"lastSeen":"1"},` +
				`{"metricRef":"2","name":"requests","unit":"1","metricType":"Gauge","aggregationTemporalityCode":null,"aggregationTemporality":null,"isMonotonic":null,"serviceName":"svc","seriesCount":1,"seriesCardinality":1,"dataPointCount":1,"lastValue":2,"lastSeen":"2"}]`,
		},
	} {
		t.Run(tc.command, func(t *testing.T) {
			t.Run("all-time sends null bounds and keeps limit", func(t *testing.T) {
				var seen queryRPCRequest
				viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					require.NoError(t, json.NewDecoder(r.Body).Decode(&seen))
					_, err := w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + tc.twoRows + `}`))
					require.NoError(t, err)
				}))
				defer viewer.Close()

				out, errOut, err := execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
					tc.command, "--endpoint", viewer.URL, "--all-time", "--limit", "1", "--json")
				require.NoError(t, err)
				assert.Equal(t, "Note: truncated at --limit 1. Narrow with filters or raise --limit to see more.\n", errOut)
				assert.Equal(t, tc.method, seen.Method)
				assert.Nil(t, seen.Params["startTime"])
				assert.Nil(t, seen.Params["endTime"])
				assert.Equal(t, float64(2), seen.Params["limit"])
				var rows []any
				require.NoError(t, json.Unmarshal([]byte(out), &rows))
				assert.Len(t, rows, 1)
			})

			t.Run("anchor latest uses only queried signal lastReceived or falls back to now on empty signal", func(t *testing.T) {
				var statsJSON string
				var seen []rpcRequestEnvelope
				viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var req rpcRequestEnvelope
					require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
					seen = append(seen, req)
					if req.Method == "getStats" {
						_, err := w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + statsJSON + `}`))
						require.NoError(t, err)
						return
					}
					_, err := w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":[]}`))
					require.NoError(t, err)
				}))
				defer viewer.Close()

				// Other signals have much newer timestamps (now - 5m) and must not skew the queried signal anchor.
				recentOther := strconv.FormatInt(now.Add(-5*time.Minute).UnixNano(), 10)
				traceTS := recentOther
				logTS := recentOther
				metricTS := recentOther
				switch tc.command {
				case "traces":
					traceTS = strconv.FormatUint(tc.signalLatestNs, 10)
				case "logs":
					logTS = strconv.FormatUint(tc.signalLatestNs, 10)
				case "metrics":
					metricTS = strconv.FormatUint(tc.signalLatestNs, 10)
				}
				statsJSON = `{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":1,"spanCount":1,"serviceCount":1,"errorCount":0,"lastReceived":"` + traceTS + `"},"logs":{"logCount":1,"errorCount":0,"lastReceived":"` + logTS + `"},"metrics":{"metricCount":1,"dataPointCount":1,"lastReceived":"` + metricTS + `"},"rejections":[]}`
				out, errOut, err := execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
					tc.command, "--endpoint", viewer.URL, "--since", "30m", "--anchor", "latest", "--json")
				require.NoError(t, err)
				assert.Equal(t, "[]\n", out)
				assert.Empty(t, errOut)
				require.Len(t, seen, 2)
				assert.Equal(t, "getStats", seen[0].Method)
				assert.Equal(t, tc.method, seen[1].Method)
				searchParams := seen[1].Params.(map[string]any)
				assert.Equal(t, strconv.FormatUint(tc.signalLatestNs-uint64(30*time.Minute), 10), searchParams["startTime"])
				assert.Equal(t, strconv.FormatUint(tc.signalLatestNs, 10), searchParams["endTime"])

				// If the queried signal is null while other signals have timestamps, fall back to now.
				seen = nil
				switch tc.command {
				case "traces":
					statsJSON = `{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":0,"spanCount":0,"serviceCount":0,"errorCount":0,"lastReceived":null},"logs":{"logCount":1,"errorCount":0,"lastReceived":"` + recentOther + `"},"metrics":{"metricCount":1,"dataPointCount":1,"lastReceived":"` + recentOther + `"},"rejections":[]}`
				case "logs":
					statsJSON = `{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":1,"spanCount":1,"serviceCount":1,"errorCount":0,"lastReceived":"` + recentOther + `"},"logs":{"logCount":0,"errorCount":0,"lastReceived":null},"metrics":{"metricCount":1,"dataPointCount":1,"lastReceived":"` + recentOther + `"},"rejections":[]}`
				case "metrics":
					statsJSON = `{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":1,"spanCount":1,"serviceCount":1,"errorCount":0,"lastReceived":"` + recentOther + `"},"logs":{"logCount":1,"errorCount":0,"lastReceived":"` + recentOther + `"},"metrics":{"metricCount":0,"dataPointCount":0,"lastReceived":null},"rejections":[]}`
				}
				out, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
					tc.command, "--endpoint", viewer.URL, "--since", "30m", "--anchor", "latest", "--json")
				require.NoError(t, err)
				assert.Equal(t, "[]\n", out)
				assert.Empty(t, errOut)
				require.Len(t, seen, 2)
				searchParams = seen[1].Params.(map[string]any)
				assert.Equal(t, strconv.FormatInt(now.Add(-30*time.Minute).UnixNano(), 10), searchParams["startTime"])
				assert.Equal(t, strconv.FormatInt(now.UnixNano(), 10), searchParams["endTime"])
			})

			t.Run("empty-window stderr hint fires only on now-anchored empty queries with older stored telemetry in queried signal", func(t *testing.T) {
				statsStatus := http.StatusOK
				makeStatsForSignal := func(lastReceived *string, otherTS *string) string {
					encodePtr := func(v *string) string {
						if v == nil {
							return "null"
						}
						return `"` + *v + `"`
					}
					traceVal, logVal, metricVal := otherTS, otherTS, otherTS
					switch tc.command {
					case "traces":
						traceVal = lastReceived
					case "logs":
						logVal = lastReceived
					case "metrics":
						metricVal = lastReceived
					}
					return `{"storage":{"sizeBytes":10,"maxSizeBytes":0},"traces":{"traceCount":1,"spanCount":1,"serviceCount":1,"errorCount":0,"lastReceived":` + encodePtr(traceVal) + `},"logs":{"logCount":1,"errorCount":0,"lastReceived":` + encodePtr(logVal) + `},"metrics":{"metricCount":1,"dataPointCount":1,"lastReceived":` + encodePtr(metricVal) + `},"rejections":[]}`
				}
				oldTS := strconv.FormatUint(tc.signalLatestNs, 10)
				statsResult := makeStatsForSignal(&oldTS, nil)
				viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var req rpcRequestEnvelope
					require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
					if req.Method == "getStats" {
						if statsStatus != http.StatusOK {
							w.WriteHeader(statsStatus)
							return
						}
						_, err := w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + statsResult + `}`))
						require.NoError(t, err)
						return
					}
					_, err := w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":[]}`))
					require.NoError(t, err)
				}))
				defer viewer.Close()

				// Emits unfiltered hint to stderr while keeping --json stdout pure.
				out, errOut, err := execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
					tc.command, "--endpoint", viewer.URL, "--json")
				require.NoError(t, err)
				assert.Equal(t, "[]\n", out)
				assert.Equal(t, "Note: no records in the last 1h0m0s from now. Latest stored "+tc.signalLabel+" is "+formatUnixNanoUTC(tc.signalLatestNs)+". Try --anchor latest or --all-time.\n", errOut)

				// Emits filter-aware wording when --service is set.
				out, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
					tc.command, "--endpoint", viewer.URL, "--service", "checkout", "--json")
				require.NoError(t, err)
				assert.Equal(t, "[]\n", out)
				assert.Equal(t, "Note: no matching records in the last 1h0m0s from now. Latest stored "+tc.signalLabel+" is "+formatUnixNanoUTC(tc.signalLatestNs)+". Try --anchor latest or --all-time.\n", errOut)

				// Timestamp "0" is a valid stored timestamp and emits the epoch hint.
				epochZero := "0"
				statsResult = makeStatsForSignal(&epochZero, nil)
				out, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
					tc.command, "--endpoint", viewer.URL, "--json")
				require.NoError(t, err)
				assert.Equal(t, "[]\n", out)
				assert.Equal(t, "Note: no records in the last 1h0m0s from now. Latest stored "+tc.signalLabel+" is 1970-01-01T00:00:00Z. Try --anchor latest or --all-time.\n", errOut)

				// Does not emit when queried signal is null even if another signal has older data.
				statsResult = makeStatsForSignal(nil, &oldTS)
				_, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
					tc.command, "--endpoint", viewer.URL)
				require.NoError(t, err)
				assert.Empty(t, errOut)

				// Does not emit when --all-time or --start is used.
				statsResult = makeStatsForSignal(&oldTS, nil)
				for _, extra := range [][]string{{"--all-time"}, {"--start", "2026-10-02T10:00:00Z"}} {
					out, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
						append([]string{tc.command, "--endpoint", viewer.URL, "--json"}, extra...)...)
					require.NoError(t, err)
					assert.Equal(t, "[]\n", out)
					assert.Empty(t, errOut)
				}

				// Does not emit when lastReceived is within the queried window.
				withinWindowNs := strconv.FormatInt(now.Add(-10*time.Minute).UnixNano(), 10)
				statsResult = makeStatsForSignal(&withinWindowNs, nil)
				_, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
					tc.command, "--endpoint", viewer.URL)
				require.NoError(t, err)
				assert.Empty(t, errOut)

				// Does not emit when store is empty.
				statsResult = makeStatsForSignal(nil, nil)
				_, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
					tc.command, "--endpoint", viewer.URL)
				require.NoError(t, err)
				assert.Empty(t, errOut)

				// Silently ignores failed or non-stats getStats responses.
				statsResult = `[]`
				_, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
					tc.command, "--endpoint", viewer.URL)
				require.NoError(t, err)
				assert.Empty(t, errOut)

				statsStatus = http.StatusInternalServerError
				_, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
					tc.command, "--endpoint", viewer.URL)
				require.NoError(t, err)
				assert.Empty(t, errOut)
			})

			t.Run("flag conflict errors fail offline", func(t *testing.T) {
				for _, bad := range [][]string{
					{"--anchor", "bogus"},
					{"--all-time", "--since", "1h"},
					{"--all-time", "--anchor", "now"},
					{"--all-time", "--start", "2026-10-02T08:00:00Z"},
					{"--anchor", "latest", "--start", "2026-10-02T08:00:00Z"},
				} {
					_, _, err := execCLI(t, cliOptions{client: offlineHTTPClient(t)}, append([]string{tc.command}, bad...)...)
					require.Error(t, err, "%v", bad)
				}
			})
		})
	}
}

func TestTracesLogsMetricsAllTimeAndAnchorLatestThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, te, le, me := startAttributeIntegration(t)
	ctx := context.Background()

	const hist1 = uint64(1_577_836_800_000_000_000) // 2020-01-01T00:00:00Z
	const hist2 = uint64(1_577_836_860_000_000_000) // 2020-01-01T00:01:00Z

	traces := ptrace.NewTraces()
	rs := traces.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "checkout")
	for i, ts := range []uint64{hist1, hist2} {
		sp := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
		sp.SetTraceID(pcommon.TraceID{15: byte(i + 1)})
		sp.SetSpanID(pcommon.SpanID{7: byte(i + 1)})
		sp.SetName("op")
		sp.SetStartTimestamp(pcommon.Timestamp(ts))
		sp.SetEndTimestamp(pcommon.Timestamp(ts + 1000))
	}
	require.NoError(t, te.ConsumeTraces(ctx, traces))

	logs := plog.NewLogs()
	rl := logs.ResourceLogs().AppendEmpty()
	rl.Resource().Attributes().PutStr("service.name", "checkout")
	for _, ts := range []uint64{hist1, hist2} {
		lr := rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
		lr.SetTimestamp(pcommon.Timestamp(ts))
		lr.Body().SetStr("hist-log")
	}
	require.NoError(t, le.ConsumeLogs(ctx, logs))

	metrics := pmetric.NewMetrics()
	rm := metrics.ResourceMetrics().AppendEmpty()
	rm.Resource().Attributes().PutStr("service.name", "checkout")
	for i, ts := range []uint64{hist1, hist2} {
		m := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
		m.SetName("hist.metric." + strconv.Itoa(i))
		dp := m.SetEmptyGauge().DataPoints().AppendEmpty()
		dp.SetTimestamp(pcommon.Timestamp(ts))
		dp.SetIntValue(1)
	}
	require.NoError(t, me.ConsumeMetrics(ctx, metrics))

	laterNow := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		cmdName string
		label   string
	}{
		{cmdName: "traces", label: "trace telemetry"},
		{cmdName: "logs", label: "log telemetry"},
		{cmdName: "metrics", label: "metric telemetry"},
	} {
		// Default now-anchored --since sees 0 rows and prints the stderr hint.
		out, errOut, err := execCLI(t, cliOptions{now: fixedClock(laterNow)}, tc.cmdName, "--endpoint", endpoint, "--json")
		require.NoError(t, err)
		assert.Equal(t, "[]\n", out)
		assert.Contains(t, errOut, "Latest stored "+tc.label+" is 2020-01-01T00:01:00Z. Try --anchor latest or --all-time.")

		// --anchor latest returns both historical items cleanly.
		out, errOut, err = execCLI(t, cliOptions{now: fixedClock(laterNow)}, tc.cmdName, "--endpoint", endpoint, "--anchor", "latest", "--json")
		require.NoError(t, err)
		assert.Empty(t, errOut)
		var rows []any
		require.NoError(t, json.Unmarshal([]byte(out), &rows))
		assert.Len(t, rows, 2)

		// --all-time --limit 1 enforces the limit while returning stored records.
		tableOut, errOut, err := execCLI(t, cliOptions{now: fixedClock(laterNow)}, tc.cmdName, "--endpoint", endpoint, "--all-time", "--limit", "1")
		require.NoError(t, err)
		assert.Equal(t, "Note: truncated at --limit 1. Narrow with filters or raise --limit to see more.\n", errOut)
		assert.Contains(t, tableOut, "[1 rows shown; more rows available; use --limit to return more]")
	}
}

func TestTracesAndLogsFilterValidationOffline(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{name: "empty status", args: []string{"traces", "--status", ""}, want: `invalid --status "": use Unset, Ok, or Error`},
		{name: "invalid status", args: []string{"traces", "--status", "500"}, want: `invalid --status "500": use Unset, Ok, or Error`},
		{name: "conflicting status aliases", args: []string{"traces", "--status", "Ok", "--status-code", "Error"}, want: "cannot combine --status and --status-code"},
		{name: "empty status-code", args: []string{"traces", "--status-code", ""}, want: `invalid --status-code "": use Unset, Ok, or Error`},
		{name: "blank status-code", args: []string{"traces", "--status-code", "   "}, want: `invalid --status-code "   ": use Unset, Ok, or Error`},
		{name: "invalid status-code", args: []string{"traces", "--status-code", "500"}, want: `invalid --status-code "500": use Unset, Ok, or Error`},
		{name: "invalid logs trace-id", args: []string{"logs", "--trace-id", "bad"}, want: "invalid trace ID"},
		{name: "invalid logs span-id", args: []string{"logs", "--span-id", "bad"}, want: "invalid span ID"},
		{name: "metrics where missing =", args: []string{"metrics", "--where", "nope"}, want: "use key=value"},
		{name: "metrics where span scope", args: []string{"metrics", "--where", "span.foo=v"}, want: `attribute scope "span" is not valid for metrics`},
		{name: "empty trace name", args: []string{"traces", "--name", "   "}, want: "--name cannot be empty"},
		{name: "traces where missing =", args: []string{"traces", "--where", "nope"}, want: "use key=value"},
		{name: "traces where empty key", args: []string{"traces", "--where", "=v"}, want: "use key=value"},
		{name: "traces where empty after prefix", args: []string{"traces", "--where", "resource.=v"}, want: "attribute key cannot be empty"},
		{name: "traces where empty after explicit prefix", args: []string{"traces", "--where", "span.attributes.=v"}, want: "attribute key cannot be empty"},
		{name: "traces where log scope", args: []string{"traces", "--where", "log.foo=v"}, want: `attribute scope "log" is not valid for traces`},
		{name: "traces where log.attributes scope", args: []string{"traces", "--where", "log.attributes.foo=v"}, want: `attribute scope "log" is not valid for traces`},
		{name: "zero min-duration", args: []string{"traces", "--min-duration", "0"}, want: "--min-duration must be greater than zero"},
		{name: "negative min-duration", args: []string{"traces", "--min-duration", "-1s"}, want: "--min-duration must be greater than zero"},
		{name: "empty severity", args: []string{"logs", "--severity", ""}, want: "--severity cannot be empty"},
		{name: "blank severity", args: []string{"logs", "--severity", "   "}, want: "--severity cannot be empty"},
		{name: "empty body", args: []string{"logs", "--body", ""}, want: "--body cannot be empty"},
		{name: "logs where missing =", args: []string{"logs", "--where", "nope"}, want: "use key=value"},
		{name: "logs where span scope", args: []string{"logs", "--where", "span.foo=v"}, want: `attribute scope "span" is not valid for logs`},
		{name: "logs where event scope", args: []string{"logs", "--where", "event.foo=v"}, want: `attribute scope "event" is not valid for logs`},
		{name: "logs where link scope", args: []string{"logs", "--where", "link.foo=v"}, want: `attribute scope "link" is not valid for logs`},
		{name: "logs where empty after prefix", args: []string{"logs", "--where", "scope.attributes.=v"}, want: "attribute key cannot be empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := execCLI(t, cliOptions{client: offlineHTTPClient(t)}, tc.args...)
			require.ErrorContains(t, err, tc.want)
		})
	}

	for _, tc := range []struct {
		input string
		want  string
	}{
		{input: "trace", want: "TRACE"},
		{input: "debug", want: "DEBUG"},
		{input: "info", want: "INFO"},
		{input: "warn", want: "WARN"},
		{input: "error", want: "ERROR"},
		{input: "fatal", want: "FATAL"},
		{input: "WARN", want: "WARN"},
		{input: "ERROR", want: "ERROR"},
		{input: " error ", want: "ERROR"},
		{input: " ERROR ", want: "ERROR"},
		{input: "Warning", want: "Warning"},
		{input: " Warning ", want: "Warning"},
		{input: "Error", want: "Error"},
	} {
		assert.Equal(t, tc.want, normalizeLogSeverity(tc.input))
	}

	now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	const oldTS = "1577836800000000000"
	const statsJSON = `{"storage":{"sizeBytes":10,"maxSizeBytes":0},"traces":{"traceCount":1,"spanCount":1,"serviceCount":1,"errorCount":0,"lastReceived":"` + oldTS + `"},"logs":{"logCount":1,"errorCount":0,"lastReceived":"` + oldTS + `"},"metrics":{"metricCount":0,"dataPointCount":0,"lastReceived":null},"rejections":[]}`
	viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req rpcRequestEnvelope
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		if req.Method == "getStats" {
			_, err := w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + statsJSON + `}`))
			require.NoError(t, err)
			return
		}
		_, err := w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":[]}`))
		require.NoError(t, err)
	}))
	defer viewer.Close()

	for _, args := range [][]string{
		{"traces", "--status-code", "error"},
		{"traces", "--min-duration", "500ms"},
		{"logs", "--severity", "error"},
		{"logs", "--body", "timeout"},
	} {
		out, errOut, err := execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
			append(append([]string(nil), args...), "--endpoint", viewer.URL, "--json")...)
		require.NoError(t, err)
		assert.Equal(t, "[]\n", out)
		assert.Contains(t, errOut, "Note: no matching records in the last 1h0m0s from now.")
	}
}

func TestTracesAndLogsFiltersThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, te, le, _ := startAttributeIntegration(t)
	ctx := context.Background()

	const baseTS = uint64(1_700_000_000_000_000_000)
	traceCheckoutMixed := "00000000000000000000000000000001"
	traceCheckoutUnset := "00000000000000000000000000000002"
	tracePaymentsError := "00000000000000000000000000000003"
	traceCheckoutFast := "00000000000000000000000000000004"

	traces := ptrace.NewTraces()
	addSpan := func(service string, traceByte byte, spanByte byte, status ptrace.StatusCode, dur time.Duration) {
		rs := traces.ResourceSpans().AppendEmpty()
		rs.Resource().Attributes().PutStr("service.name", service)
		sp := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
		sp.SetTraceID(pcommon.TraceID{15: traceByte})
		sp.SetSpanID(pcommon.SpanID{7: spanByte})
		sp.SetName("op-" + strconv.Itoa(int(spanByte)))
		sp.SetStartTimestamp(pcommon.Timestamp(baseTS))
		sp.SetEndTimestamp(pcommon.Timestamp(baseTS + uint64(dur)))
		sp.Status().SetCode(status)
	}
	addSpan("checkout", 1, 0x11, ptrace.StatusCodeOk, 200*time.Millisecond)
	addSpan("checkout", 1, 0x12, ptrace.StatusCodeError, 600*time.Millisecond)
	addSpan("checkout", 2, 0x21, ptrace.StatusCodeUnset, time.Second)
	addSpan("payments", 3, 0x31, ptrace.StatusCodeError, 750*time.Millisecond)
	addSpan("checkout", 4, 0x41, ptrace.StatusCodeOk, 100*time.Millisecond)
	require.NoError(t, te.ConsumeTraces(ctx, traces))

	type traceRow struct {
		TraceID      string `json:"traceId"`
		MatchedSpans []struct {
			TraceID string `json:"traceId"`
			SpanID  string `json:"spanId"`
		} `json:"matchedSpans"`
	}
	decodeTraces := func(raw string) []traceRow {
		var rows []traceRow
		require.NoError(t, json.Unmarshal([]byte(raw), &rows))
		return rows
	}

	out, err := runCLI(t, "traces", "--endpoint", endpoint, "--all-time", "--status-code", "error", "--json")
	require.NoError(t, err)
	errorRows := decodeTraces(out)
	require.Len(t, errorRows, 2)
	assert.ElementsMatch(t, []string{traceCheckoutMixed, tracePaymentsError}, []string{errorRows[0].TraceID, errorRows[1].TraceID})
	for _, row := range errorRows {
		require.Len(t, row.MatchedSpans, 1)
		assert.Equal(t, row.TraceID, row.MatchedSpans[0].TraceID)
		if row.TraceID == traceCheckoutMixed {
			assert.Equal(t, "0000000000000012", row.MatchedSpans[0].SpanID)
		} else {
			assert.Equal(t, "0000000000000031", row.MatchedSpans[0].SpanID)
		}
	}

	tableOut, err := runCLI(t, "traces", "--endpoint", endpoint, "--all-time", "--status-code", "error")
	require.NoError(t, err)
	assert.Contains(t, tableOut, "matchedSpans (row traceId omitted)")
	assert.Contains(t, tableOut, `[{"spanId":"0000000000000012"}]`)

	out, err = runCLI(t, "traces", "--endpoint", endpoint, "--all-time", "--status-code", "Ok", "--json")
	require.NoError(t, err)
	okRows := decodeTraces(out)
	require.Len(t, okRows, 2)
	assert.ElementsMatch(t, []string{traceCheckoutMixed, traceCheckoutFast}, []string{okRows[0].TraceID, okRows[1].TraceID})

	out, err = runCLI(t, "traces", "--endpoint", endpoint, "--all-time", "--status-code", "Unset", "--json")
	require.NoError(t, err)
	unsetRows := decodeTraces(out)
	require.Len(t, unsetRows, 1)
	assert.Equal(t, traceCheckoutUnset, unsetRows[0].TraceID)

	out, err = runCLI(t, "traces", "--endpoint", endpoint, "--all-time", "--min-duration", "500ms", "--json")
	require.NoError(t, err)
	slowRows := decodeTraces(out)
	require.Len(t, slowRows, 3)
	assert.ElementsMatch(t, []string{traceCheckoutMixed, traceCheckoutUnset, tracePaymentsError}, []string{slowRows[0].TraceID, slowRows[1].TraceID, slowRows[2].TraceID})
	for _, row := range slowRows {
		if row.TraceID == traceCheckoutMixed {
			require.Len(t, row.MatchedSpans, 1)
			assert.Equal(t, "0000000000000012", row.MatchedSpans[0].SpanID)
		}
	}

	out, err = runCLI(t, "traces", "--endpoint", endpoint, "--all-time", "--service", "checkout", "--status-code", "error", "--min-duration", "500ms", "--json")
	require.NoError(t, err)
	combinedTraceRows := decodeTraces(out)
	require.Len(t, combinedTraceRows, 1)
	assert.Equal(t, traceCheckoutMixed, combinedTraceRows[0].TraceID)
	require.Len(t, combinedTraceRows[0].MatchedSpans, 1)
	assert.Equal(t, traceCheckoutMixed, combinedTraceRows[0].MatchedSpans[0].TraceID)
	assert.Equal(t, "0000000000000012", combinedTraceRows[0].MatchedSpans[0].SpanID)

	logs := plog.NewLogs()
	addLog := func(i uint64, service, severityText, bodyText string) {
		rl := logs.ResourceLogs().AppendEmpty()
		rl.Resource().Attributes().PutStr("service.name", service)
		lr := rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
		lr.SetTimestamp(pcommon.Timestamp(baseTS + i))
		lr.SetSeverityText(severityText)
		lr.Body().SetStr(bodyText)
	}
	addLog(1, "checkout", "ERROR", "card declined for order 42")
	addLog(2, "checkout", "WARN", "retrying card charge")
	addLog(3, "checkout", "Warning", "custom warning casing")
	addLog(4, "payments", "ERROR", "card declined downstream")
	addLog(5, "checkout", "INFO", "health check ok")
	require.NoError(t, le.ConsumeLogs(ctx, logs))

	type logRow struct {
		SeverityText string `json:"severityText"`
		ServiceName  string `json:"serviceName"`
		BodyPreview  string `json:"bodyPreview"`
	}
	decodeLogs := func(raw string) []logRow {
		var rows []logRow
		require.NoError(t, json.Unmarshal([]byte(raw), &rows))
		return rows
	}

	out, err = runCLI(t, "logs", "--endpoint", endpoint, "--all-time", "--severity", "error", "--json")
	require.NoError(t, err)
	errorLogs := decodeLogs(out)
	require.Len(t, errorLogs, 2)
	assert.ElementsMatch(t, []string{"checkout", "payments"}, []string{errorLogs[0].ServiceName, errorLogs[1].ServiceName})
	for _, row := range errorLogs {
		assert.Equal(t, "ERROR", row.SeverityText)
	}

	out, err = runCLI(t, "logs", "--endpoint", endpoint, "--all-time", "--severity", "WARN", "--json")
	require.NoError(t, err)
	warnLogs := decodeLogs(out)
	require.Len(t, warnLogs, 1)
	assert.Equal(t, "WARN", warnLogs[0].SeverityText)
	assert.Equal(t, "retrying card charge", warnLogs[0].BodyPreview)

	out, err = runCLI(t, "logs", "--endpoint", endpoint, "--all-time", "--severity", "Warning", "--json")
	require.NoError(t, err)
	customWarnLogs := decodeLogs(out)
	require.Len(t, customWarnLogs, 1)
	assert.Equal(t, "Warning", customWarnLogs[0].SeverityText)
	assert.Equal(t, "custom warning casing", customWarnLogs[0].BodyPreview)

	out, err = runCLI(t, "logs", "--endpoint", endpoint, "--all-time", "--body", "card declined", "--json")
	require.NoError(t, err)
	bodyLogs := decodeLogs(out)
	require.Len(t, bodyLogs, 2)
	assert.ElementsMatch(t, []string{"card declined for order 42", "card declined downstream"}, []string{bodyLogs[0].BodyPreview, bodyLogs[1].BodyPreview})

	out, err = runCLI(t, "logs", "--endpoint", endpoint, "--all-time", "--service", "checkout", "--severity", "error", "--body", "card declined", "--json")
	require.NoError(t, err)
	combinedLogs := decodeLogs(out)
	require.Len(t, combinedLogs, 1)
	assert.Equal(t, "checkout", combinedLogs[0].ServiceName)
	assert.Equal(t, "ERROR", combinedLogs[0].SeverityText)
	assert.Equal(t, "card declined for order 42", combinedLogs[0].BodyPreview)
}

func TestResolveTelemetryWindowTracksStartAndEndBounds(t *testing.T) {
	now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)

	startOnly, err := resolveTelemetryWindow(telemetrySearchOptions{Start: "2026-10-02T08:00:00Z", Limit: 25}, telemetryWindowFlags{StartChanged: true}, now, nil)
	require.NoError(t, err)
	assert.True(t, startOnly.HasStart)
	assert.False(t, startOnly.HasEnd)
	assert.Equal(t, uint64(1790928000000000000), startOnly.StartNs)
	assert.Zero(t, startOnly.EndNs)

	endOnly, err := resolveTelemetryWindow(telemetrySearchOptions{End: "2026-10-02T09:00:00Z", Limit: 25}, telemetryWindowFlags{EndChanged: true}, now, nil)
	require.NoError(t, err)
	assert.False(t, endOnly.HasStart)
	assert.True(t, endOnly.HasEnd)
	assert.Zero(t, endOnly.StartNs)
	assert.Equal(t, uint64(1790931600000000000), endOnly.EndNs)

	both, err := resolveTelemetryWindow(telemetrySearchOptions{Start: "2026-10-02T08:00:00Z", End: "2026-10-02T09:00:00Z", Limit: 25}, telemetryWindowFlags{StartChanged: true, EndChanged: true}, now, nil)
	require.NoError(t, err)
	assert.True(t, both.HasStart)
	assert.True(t, both.HasEnd)
	assert.Equal(t, uint64(1790928000000000000), both.StartNs)
	assert.Equal(t, uint64(1790931600000000000), both.EndNs)
}

func TestFlagRejectionErrorsIncludeTryExamples(t *testing.T) {
	client := offlineHTTPClient(t)
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"traces", "--anchor", "future"}, []string{`invalid --anchor "future": use now, latest, now-<duration>, or latest-<duration>`, "Try:"}},
		{[]string{"traces", "--anchor", "latest-0s"}, []string{"offset must be a positive duration"}},
		{[]string{"traces", "--all-time", "--since", "1h"}, []string{"--all-time cannot be combined", "Try:"}},
		{[]string{"traces", "--since", "1h", "--start", "2026-10-02T08:00:00Z", "--end", "2026-10-02T09:00:00Z"}, []string{"--since cannot be combined with both", "Try:"}},
		{[]string{"traces", "--anchor", "latest", "--start", "2026-10-02T08:00:00Z"}, []string{"--anchor cannot be combined", "Try:"}},
		{[]string{"traces", "--start", "2026-10-02T09:00:00Z", "--end", "2026-10-02T08:00:00Z"}, []string{"--start must not be after --end", "Try:"}},
		{[]string{"traces", "--status-code", "500"}, []string{`invalid --status-code "500": use Unset, Ok, or Error`, "Try:"}},
		{[]string{"traces", "--min-duration", "0"}, []string{"--min-duration must be greater than zero", "Try:"}},
		{[]string{"logs", "--severity", ""}, []string{"--severity cannot be empty", "Try:"}},
		{[]string{"logs", "--body", ""}, []string{"--body cannot be empty", "Try:"}},
		{[]string{"metrics", "--name", "  "}, []string{"--name cannot be empty", "Try:"}},
		{[]string{"attributes", "keys", "--signal", "bad"}, []string{"no attribute locations match --signal", "Try:"}},
		{[]string{"attributes", "keys", "--signal", ""}, []string{"--signal cannot be empty", "Try:"}},
		{[]string{"attributes", "values", "http.method", "--signal", "logs", "--owner-type", "span"}, []string{"no attribute locations match --signal", "Try:"}},
	} {
		_, _, err := execCLI(t, cliOptions{client: client}, tc.args...)
		require.Error(t, err, "%v", tc.args)
		for _, sub := range tc.want {
			assert.Contains(t, err.Error(), sub, "%v", tc.args)
		}
		assert.NotContains(t, err.Error(), "\u2014", "%v", tc.args)
		assert.NotContains(t, err.Error(), ";", "%v", tc.args)
	}
}

func TestEmptyWindowExtendedHintsUnit(t *testing.T) {
	now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)

	t.Run("lists up to 8 services and skips hint when truncated", func(t *testing.T) {
		var queryTruncated bool
		var serviceRows [][]any
		for i := 1; i <= 9; i++ {
			serviceRows = append(serviceRows, []any{"svc-" + strconv.Itoa(i)})
		}
		viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req rpcRequestEnvelope
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			if req.Method == "getStats" {
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":1,"spanCount":1,"serviceCount":9,"errorCount":0,"lastReceived":"1577836800000000000"},"logs":{"logCount":0,"errorCount":0,"lastReceived":null},"metrics":{"metricCount":0,"dataPointCount":0,"lastReceived":null},"rejections":[]}}`))
				return
			}
			if req.Method == "query" {
				payload, err := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      1,
					"result": map[string]any{
						"columns":   []queryColumn{{Name: "entry", Type: "JSON"}},
						"rows":      serviceRows,
						"truncated": queryTruncated,
					},
				})
				require.NoError(t, err)
				_, _ = w.Write(payload)
				return
			}
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":[]}`))
		}))
		defer viewer.Close()

		out, errOut, err := execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
			"traces", "--endpoint", viewer.URL, "--anchor", "latest", "--service", "missing", "--json")
		require.NoError(t, err)
		assert.Equal(t, "[]\n", out)
		assert.Equal(t, `Hint: service "missing" not found. Available services: svc-1, svc-2, svc-3, svc-4, svc-5, svc-6, svc-7, svc-8, ...`+".\n", errOut)

		queryTruncated = true
		_, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
			"traces", "--endpoint", viewer.URL, "--anchor", "latest", "--service", "missing", "--json")
		require.NoError(t, err)
		assert.Empty(t, errOut)
	})

	t.Run("reports out-of-range bounds for non-overlapping start/end and skips overlapping windows", func(t *testing.T) {
		viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req rpcRequestEnvelope
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			if req.Method == "getStats" {
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":1,"spanCount":1,"serviceCount":9,"errorCount":0,"lastReceived":"1577836800000000000"},"logs":{"logCount":0,"errorCount":0,"lastReceived":null},"metrics":{"metricCount":0,"dataPointCount":0,"lastReceived":null},"rejections":[]}}`))
				return
			}
			if req.Method == "query" {
				// Stored span: 2020-01-01T00:00:00Z .. 2020-01-01T00:01:00Z
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"columns":[{"name":"min_ns","type":"VARCHAR"},{"name":"max_ns","type":"VARCHAR"}],"rows":[["1577836800000000000","1577836860000000000"]],"truncated":false}}`))
				return
			}
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":[]}`))
		}))
		defer viewer.Close()

		// --end before stored min
		out, errOut, err := execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
			"traces", "--endpoint", viewer.URL, "--end", "2019-12-31T23:59:59Z", "--json")
		require.NoError(t, err)
		assert.Equal(t, "[]\n", out)
		assert.Equal(t, "Hint: no matching records in requested window. Stored trace telemetry spans 2020-01-01T00:00:00Z to 2020-01-01T00:01:00Z. Try --all-time or adjust --start or --end.\n", errOut)

		// --start after stored max
		_, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
			"traces", "--endpoint", viewer.URL, "--start", "2020-01-01T00:02:00Z", "--json")
		require.NoError(t, err)
		assert.Equal(t, "Hint: no matching records in requested window. Stored trace telemetry spans 2020-01-01T00:00:00Z to 2020-01-01T00:01:00Z. Try --all-time or adjust --start or --end.\n", errOut)

		// Overlapping window produces no false out-of-range hint
		_, errOut, err = execCLI(t, cliOptions{client: viewer.Client(), now: fixedClock(now)},
			"traces", "--endpoint", viewer.URL, "--start", "2020-01-01T00:00:30Z", "--end", "2020-01-01T00:02:00Z", "--json")
		require.NoError(t, err)
		assert.Empty(t, errOut)
	})
}

func TestEmptyWindowExtendedHintsThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, te, le, me := startAttributeIntegration(t)
	ctx := context.Background()

	const ts1 = uint64(1_577_836_800_000_000_000) // 2020-01-01T00:00:00Z
	const ts2 = uint64(1_577_836_860_000_000_000) // 2020-01-01T00:01:00Z

	traces := ptrace.NewTraces()
	for i, svc := range []string{"checkout", "payments"} {
		rs := traces.ResourceSpans().AppendEmpty()
		rs.Resource().Attributes().PutStr("service.name", svc)
		sp := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
		sp.SetTraceID(pcommon.TraceID{15: byte(i + 1)})
		sp.SetSpanID(pcommon.SpanID{7: byte(i + 1)})
		sp.SetName("op")
		sp.SetStartTimestamp(pcommon.Timestamp(ts1))
		sp.SetEndTimestamp(pcommon.Timestamp(ts2))
	}
	require.NoError(t, te.ConsumeTraces(ctx, traces))

	logs := plog.NewLogs()
	for _, svc := range []string{"checkout", "payments"} {
		rl := logs.ResourceLogs().AppendEmpty()
		rl.Resource().Attributes().PutStr("service.name", svc)
		lr := rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
		lr.SetTimestamp(pcommon.Timestamp(ts1))
		lr.Body().SetStr("entry")
	}
	require.NoError(t, le.ConsumeLogs(ctx, logs))

	metrics := pmetric.NewMetrics()
	for _, svc := range []string{"checkout", "payments"} {
		rm := metrics.ResourceMetrics().AppendEmpty()
		rm.Resource().Attributes().PutStr("service.name", svc)
		m := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
		m.SetName("req." + svc)
		dp := m.SetEmptyGauge().DataPoints().AppendEmpty()
		dp.SetTimestamp(pcommon.Timestamp(ts2))
		dp.SetIntValue(1)
	}
	require.NoError(t, me.ConsumeMetrics(ctx, metrics))

	for _, tc := range []struct {
		cmdName   string
		wantSpan  string
		emptyJSON string
	}{
		{cmdName: "traces", wantSpan: "trace telemetry spans 2020-01-01T00:00:00Z to 2020-01-01T00:01:00Z", emptyJSON: "[]\n"},
		{cmdName: "logs", wantSpan: "log telemetry spans 2020-01-01T00:00:00Z to 2020-01-01T00:00:00Z", emptyJSON: "[]\n"},
		{cmdName: "metrics", wantSpan: "metric telemetry spans 2020-01-01T00:01:00Z to 2020-01-01T00:01:00Z", emptyJSON: "[]\n"},
		{cmdName: "services", wantSpan: "telemetry spans 2020-01-01T00:00:00Z to 2020-01-01T00:01:00Z"},
	} {
		t.Run(tc.cmdName, func(t *testing.T) {
			// Unknown --service with --all-time prints available services on stderr while keeping --json valid.
			out, errOut, err := execCLI(t, cliOptions{}, tc.cmdName, "--endpoint", endpoint, "--all-time", "--service", "unknown-svc", "--json")
			require.NoError(t, err)
			if tc.emptyJSON != "" {
				assert.Equal(t, tc.emptyJSON, out)
			} else {
				assert.True(t, json.Valid([]byte(out)))
			}
			assert.Equal(t, "Hint: service \"unknown-svc\" not found. Available services: checkout, payments.\n", errOut)

			// Out-of-range --start/--end (even with a valid --service) prints stored bounds on stderr.
			out, errOut, err = execCLI(t, cliOptions{}, tc.cmdName, "--endpoint", endpoint, "--service", "checkout", "--start", "2026-01-01T00:00:00Z", "--end", "2026-01-01T01:00:00Z", "--json")
			require.NoError(t, err)
			if tc.emptyJSON != "" {
				assert.Equal(t, tc.emptyJSON, out)
			} else {
				assert.True(t, json.Valid([]byte(out)))
			}
			assert.Equal(t, "Hint: no matching records in requested window. Stored "+tc.wantSpan+". Try --all-time or adjust --start or --end.\n", errOut)
		})
	}

	// Verify services within recent now-anchored window also triggers missing-service hint when UsedNowSince does not fire.
	recentTS := uint64(time.Date(2026, 10, 2, 11, 50, 0, 0, time.UTC).UnixNano())
	recentTraces := ptrace.NewTraces()
	rs := recentTraces.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "checkout")
	sp := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp.SetTraceID(pcommon.TraceID{14: 2, 15: 1})
	sp.SetSpanID(pcommon.SpanID{7: 2})
	sp.SetName("recent")
	sp.SetStartTimestamp(pcommon.Timestamp(recentTS))
	sp.SetEndTimestamp(pcommon.Timestamp(recentTS + 1000))
	require.NoError(t, te.ConsumeTraces(ctx, recentTraces))

	now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	out, errOut, err := execCLI(t, cliOptions{now: fixedClock(now)}, "traces", "--endpoint", endpoint, "--service", "typo-svc", "--json")
	require.NoError(t, err)
	assert.Equal(t, "[]\n", out)
	assert.True(t, strings.HasPrefix(errOut, `Hint: service "typo-svc" not found. Available services: checkout, payments.`))
}

func TestEmptyWindowLogObservedTimestampBoundsThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, _, le, _ := startAttributeIntegration(t)
	ctx := context.Background()

	const observedTS = uint64(1_577_836_800_000_000_000) // 2020-01-01T00:00:00Z
	logs := plog.NewLogs()
	rl := logs.ResourceLogs().AppendEmpty()
	rl.Resource().Attributes().PutStr("service.name", "checkout")
	lr := rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
	lr.SetTimestamp(0)
	lr.SetObservedTimestamp(pcommon.Timestamp(observedTS))
	lr.Body().SetStr("observed-only")
	require.NoError(t, le.ConsumeLogs(ctx, logs))

	for _, tc := range []struct {
		cmdName  string
		wantSpan string
		wantOut  string
	}{
		{
			cmdName:  "logs",
			wantSpan: "log telemetry spans 2020-01-01T00:00:00Z to 2020-01-01T00:00:00Z",
			wantOut:  "[]\n",
		},
		{
			cmdName:  "services",
			wantSpan: "telemetry spans 2020-01-01T00:00:00Z to 2020-01-01T00:00:00Z",
		},
	} {
		out, errOut, err := execCLI(t, cliOptions{}, tc.cmdName, "--endpoint", endpoint, "--service", "checkout", "--start", "2026-01-01T00:00:00Z", "--end", "2026-01-01T01:00:00Z", "--json")
		require.NoError(t, err)
		if tc.wantOut != "" {
			assert.Equal(t, tc.wantOut, out)
		} else {
			assert.True(t, json.Valid([]byte(out)))
		}
		assert.Equal(t, "Hint: no matching records in requested window. Stored "+tc.wantSpan+". Try --all-time or adjust --start or --end.\n", errOut)
	}
}

func TestLogsAggregateFlagsAndOutput(t *testing.T) {
	t.Run("ValidationOffline", func(t *testing.T) {
		_, _, err := execCLI(t, cliOptions{}, "logs", "--step", "0s", "--all-time")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "--step must be a positive duration")

		_, _, err = execCLI(t, cliOptions{}, "logs", "--by", "a,b,c,d,e,f", "--all-time")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "at most 5")
	})

	t.Run("GroupedAndStepped", func(t *testing.T) {
		var gotMethod string
		var gotParams map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			gotMethod = req.Method
			gotParams = req.Params
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"total":42,"groupBy":["service","severity"],"stepNs":"300000000000","truncated":false,"groups":[{"bucketStart":"900000000000","values":{"service":"checkout","severity":"ERROR"},"count":30},{"bucketStart":"1200000000000","values":{"service":"checkout","severity":"WARN"},"count":12}]}}`))
		}))
		defer server.Close()

		out, errOut, err := execCLI(t, cliOptions{}, "logs", "--endpoint", server.URL, "--all-time", "--service", "checkout", "--by", "service,severity", "--step", "5m")
		require.NoError(t, err)
		assert.Empty(t, errOut)
		assert.Equal(t, "aggregateLogs", gotMethod)
		assert.Equal(t, "300000000000", gotParams["stepNs"])
		_, hasLimit := gotParams["limit"]
		assert.False(t, hasLimit, "default aggregation must omit search 25-row limit so server applies defaultLogAggLimit (100)")
		assert.Contains(t, out, "bucketStart")
		assert.Contains(t, out, "service")
		assert.Contains(t, out, "severity")
		assert.Contains(t, out, "count")
		assert.Contains(t, out, "checkout")
		assert.Contains(t, out, "30")
		assert.Contains(t, out, "Total: 42")

		_, _, err = execCLI(t, cliOptions{}, "logs", "--endpoint", server.URL, "--all-time", "--by", "service", "--limit", "15")
		require.NoError(t, err)
		assert.Equal(t, float64(15), gotParams["limit"], "explicit --limit must be preserved on aggregateLogs")

		jsonOut, _, err := execCLI(t, cliOptions{}, "logs", "--endpoint", server.URL, "--all-time", "--count", "--json")
		require.NoError(t, err)
		assert.True(t, json.Valid([]byte(jsonOut)))
		assert.Contains(t, jsonOut, `"total":42`)
	})

	t.Run("DefaultAggLimitExceedsPreviewDefaultThroughProductionServer", func(t *testing.T) {
		t.Parallel()
		endpoint, _, le, _ := startAttributeIntegration(t)
		ctx := context.Background()

		logs := plog.NewLogs()
		for i := range 30 {
			rl := logs.ResourceLogs().AppendEmpty()
			rl.Resource().Attributes().PutStr("service.name", fmt.Sprintf("svc-%02d", i))
			lr := rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
			lr.SetTimestamp(pcommon.Timestamp(1_700_000_000_000_000_000 + uint64(i)))
			lr.SetSeverityText("INFO")
			lr.Body().SetStr("ok")
		}
		require.NoError(t, le.ConsumeLogs(ctx, logs))

		out, errOut, err := execCLI(t, cliOptions{}, "logs", "--endpoint", endpoint, "--all-time", "--by", "service", "--json")
		require.NoError(t, err)
		assert.Empty(t, errOut)
		var agg struct {
			Total     int64 `json:"total"`
			Truncated bool  `json:"truncated"`
			Groups    []any `json:"groups"`
		}
		require.NoError(t, json.Unmarshal([]byte(out), &agg))
		assert.Equal(t, int64(30), agg.Total)
		assert.False(t, agg.Truncated)
		assert.Len(t, agg.Groups, 30)

		limitedOut, limitedErr, err := execCLI(t, cliOptions{}, "logs", "--endpoint", endpoint, "--all-time", "--by", "service", "--limit", "10", "--json")
		require.NoError(t, err)
		assert.Contains(t, limitedErr, "Note: truncated at --limit 10")
		require.NoError(t, json.Unmarshal([]byte(limitedOut), &agg))
		assert.Equal(t, int64(30), agg.Total)
		assert.True(t, agg.Truncated)
		assert.Len(t, agg.Groups, 10)
	})
}

func TestShiftedAnchorsAndSinceCombinationsThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, te, le, me := startAttributeIntegration(t)
	ctx := context.Background()

	// Three points 1 hour apart: 08:00, 09:00, 10:00 UTC on 2026-10-02.
	t0 := uint64(time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC).UnixNano())
	t1 := uint64(time.Date(2026, 10, 2, 9, 0, 0, 0, time.UTC).UnixNano())
	t2 := uint64(time.Date(2026, 10, 2, 10, 0, 0, 0, time.UTC).UnixNano())

	traces := ptrace.NewTraces()
	logs := plog.NewLogs()
	metrics := pmetric.NewMetrics()
	for i, ts := range []uint64{t0, t1, t2} {
		rs := traces.ResourceSpans().AppendEmpty()
		rs.Resource().Attributes().PutStr("service.name", "svc")
		sp := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
		sp.SetTraceID(pcommon.TraceID{15: byte(i + 1)})
		sp.SetSpanID(pcommon.SpanID{7: byte(i + 1)})
		sp.SetName(fmt.Sprintf("span-t%d", i))
		sp.SetStartTimestamp(pcommon.Timestamp(ts))
		sp.SetEndTimestamp(pcommon.Timestamp(ts + 1000))

		rl := logs.ResourceLogs().AppendEmpty()
		rl.Resource().Attributes().PutStr("service.name", "svc")
		lr := rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
		lr.SetTimestamp(pcommon.Timestamp(ts))
		lr.Body().SetStr(fmt.Sprintf("log-t%d", i))

		rm := metrics.ResourceMetrics().AppendEmpty()
		rm.Resource().Attributes().PutStr("service.name", "svc")
		m := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
		m.SetName(fmt.Sprintf("m.t%d", i))
		dp := m.SetEmptyGauge().DataPoints().AppendEmpty()
		dp.SetTimestamp(pcommon.Timestamp(ts))
		dp.SetIntValue(int64(i + 1))
	}
	require.NoError(t, te.ConsumeTraces(ctx, traces))
	require.NoError(t, le.ConsumeLogs(ctx, logs))
	require.NoError(t, me.ConsumeMetrics(ctx, metrics))

	nowAt11 := fixedClock(time.Date(2026, 10, 2, 11, 0, 0, 0, time.UTC))

	// --anchor latest-1h --since 5m hits t1 (09:00 UTC) across traces, logs, and metrics.
	out, _, err := execCLI(t, cliOptions{now: nowAt11}, "traces", "--endpoint", endpoint, "--anchor", "latest-1h", "--since", "5m", "--json")
	require.NoError(t, err)
	assert.Contains(t, out, "span-t1")
	assert.NotContains(t, out, "span-t0")
	assert.NotContains(t, out, "span-t2")

	// --anchor now-2h --since 5m at 11:00 UTC hits t1 (09:00 UTC).
	out, _, err = execCLI(t, cliOptions{now: nowAt11}, "logs", "--endpoint", endpoint, "--anchor", "now-2h", "--since", "5m", "--json")
	require.NoError(t, err)
	assert.Contains(t, out, "log-t1")
	assert.NotContains(t, out, "log-t0")
	assert.NotContains(t, out, "log-t2")

	// --end <t1+1m> --since 5m hits only t1.
	out, _, err = execCLI(t, cliOptions{now: nowAt11}, "metrics", "--endpoint", endpoint, "--end", "2026-10-02T09:01:00Z", "--since", "5m", "--json")
	require.NoError(t, err)
	assert.Contains(t, out, "m.t1")
	assert.NotContains(t, out, "m.t0")
	assert.NotContains(t, out, "m.t2")

	// --start <t1-1m> --since 5m hits only t1.
	out, _, err = execCLI(t, cliOptions{now: nowAt11}, "traces", "--endpoint", endpoint, "--start", "2026-10-02T08:59:00Z", "--since", "5m", "--json")
	require.NoError(t, err)
	assert.Contains(t, out, "span-t1")
	assert.NotContains(t, out, "span-t0")
	assert.NotContains(t, out, "span-t2")

	// Half-open --start t1 (omitting --since) returns t1 and t2.
	out, _, err = execCLI(t, cliOptions{now: nowAt11}, "traces", "--endpoint", endpoint, "--start", "2026-10-02T09:00:00Z", "--json")
	require.NoError(t, err)
	assert.Contains(t, out, "span-t1")
	assert.Contains(t, out, "span-t2")
	assert.NotContains(t, out, "span-t0")

	// Half-open --end t1 (omitting --since) returns t0 and t1.
	out, _, err = execCLI(t, cliOptions{now: nowAt11}, "traces", "--endpoint", endpoint, "--end", "2026-10-02T09:00:00Z", "--json")
	require.NoError(t, err)
	assert.Contains(t, out, "span-t0")
	assert.Contains(t, out, "span-t1")
	assert.NotContains(t, out, "span-t2")
}

func TestTracesWhereAndNameThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, te, _, _ := startAttributeIntegration(t)
	ctx := context.Background()

	const baseTS = uint64(1_700_000_000_000_000_000)
	trace1 := "00000000000000000000000000000101"
	trace2 := "00000000000000000000000000000102"
	trace3 := "00000000000000000000000000000103"

	traces := ptrace.NewTraces()

	// Trace 1: resource env=prod-res, span http.method=POST, status=500, retry=false, latency=12.5, event + link + scope attrs.
	rs1 := traces.ResourceSpans().AppendEmpty()
	rs1.Resource().Attributes().PutStr("service.name", "checkout")
	rs1.Resource().Attributes().PutStr("deployment.environment", "staging")
	rs1.Resource().Attributes().PutStr("env", "prod-res")
	ss1 := rs1.ScopeSpans().AppendEmpty()
	ss1.Scope().Attributes().PutStr("library.tier", "core")
	sp1 := ss1.Spans().AppendEmpty()
	sp1.SetTraceID(pcommon.TraceID{14: 1, 15: 1})
	sp1.SetSpanID(pcommon.SpanID{7: 0x01})
	sp1.SetName("POST /checkout")
	sp1.SetStartTimestamp(pcommon.Timestamp(baseTS))
	sp1.SetEndTimestamp(pcommon.Timestamp(baseTS + uint64(600*time.Millisecond)))
	sp1.Status().SetCode(ptrace.StatusCodeError)
	sp1.Attributes().PutStr("http.request.method", "POST")
	sp1.Attributes().PutInt("http.response.status_code", 500)
	sp1.Attributes().PutBool("cache.hit", false)
	sp1.Attributes().PutDouble("latency.ms", 12.5)
	ev := sp1.Events().AppendEmpty()
	ev.SetName("exception")
	ev.SetTimestamp(pcommon.Timestamp(baseTS + 1000))
	ev.Attributes().PutStr("exception.type", "TimeoutError")
	lk := sp1.Links().AppendEmpty()
	lk.SetTraceID(pcommon.TraceID{14: 9, 15: 9})
	lk.SetSpanID(pcommon.SpanID{7: 0x09})
	lk.Attributes().PutStr("role", "retry")

	// Trace 2: span env=prod-span, deployment.environment=staging (on span, not resource), GET /health.
	rs2 := traces.ResourceSpans().AppendEmpty()
	rs2.Resource().Attributes().PutStr("service.name", "checkout")
	ss2 := rs2.ScopeSpans().AppendEmpty()
	ss2.Scope().Attributes().PutStr("library.tier", "edge")
	sp2 := ss2.Spans().AppendEmpty()
	sp2.SetTraceID(pcommon.TraceID{14: 1, 15: 2})
	sp2.SetSpanID(pcommon.SpanID{7: 0x02})
	sp2.SetName("GET /health")
	sp2.SetStartTimestamp(pcommon.Timestamp(baseTS))
	sp2.SetEndTimestamp(pcommon.Timestamp(baseTS + uint64(50*time.Millisecond)))
	sp2.Attributes().PutStr("deployment.environment", "staging")
	sp2.Attributes().PutStr("env", "prod-span")
	sp2.Attributes().PutStr("http.request.method", "GET")
	sp2.Attributes().PutInt("http.response.status_code", 200)

	// Trace 3: other service.
	rs3 := traces.ResourceSpans().AppendEmpty()
	rs3.Resource().Attributes().PutStr("service.name", "payments")
	sp3 := rs3.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp3.SetTraceID(pcommon.TraceID{14: 1, 15: 3})
	sp3.SetSpanID(pcommon.SpanID{7: 0x03})
	sp3.SetName("POST /checkout")
	sp3.SetStartTimestamp(pcommon.Timestamp(baseTS))
	sp3.SetEndTimestamp(pcommon.Timestamp(baseTS + uint64(100*time.Millisecond)))
	sp3.Attributes().PutStr("http.request.method", "POST")

	require.NoError(t, te.ConsumeTraces(ctx, traces))

	traceIDs := func(args ...string) []string {
		out, _, err := execCLI(t, cliOptions{}, append([]string{"traces", "--endpoint", endpoint, "--all-time", "--json"}, args...)...)
		require.NoError(t, err, "args=%v", args)
		var rows []struct {
			TraceID string `json:"traceId"`
		}
		require.NoError(t, json.Unmarshal([]byte(out), &rows))
		ids := make([]string, len(rows))
		for i, r := range rows {
			ids[i] = r.TraceID
		}
		return ids
	}

	assert.ElementsMatch(t, []string{trace1, trace3}, traceIDs("--name", "POST /checkout"))
	assert.ElementsMatch(t, []string{trace1}, traceIDs("--name", "POST /checkout", "--service", "checkout"))

	// Unprefixed matches either span or resource attribute via OR.
	assert.ElementsMatch(t, []string{trace1, trace2}, traceIDs("--where", "deployment.environment=staging"))
	assert.ElementsMatch(t, []string{trace1}, traceIDs("--where", "env=prod-res"))
	assert.ElementsMatch(t, []string{trace2}, traceIDs("--where", "env=prod-span"))

	// Explicit and shorthand prefixes disambiguate scopes.
	assert.ElementsMatch(t, []string{trace1}, traceIDs("--where", "resource.deployment.environment=staging"))
	assert.ElementsMatch(t, []string{trace1}, traceIDs("--where", "resource.attributes.env=prod-res"))
	assert.Empty(t, traceIDs("--where", "span.env=prod-res"))
	assert.ElementsMatch(t, []string{trace2}, traceIDs("--where", "span.env=prod-span"))
	assert.ElementsMatch(t, []string{trace2}, traceIDs("--where", "span.attributes.deployment.environment=staging"))
	assert.ElementsMatch(t, []string{trace1}, traceIDs("--where", "scope.library.tier=core"))
	assert.ElementsMatch(t, []string{trace2}, traceIDs("--where", "scope.attributes.library.tier=edge"))
	assert.ElementsMatch(t, []string{trace1}, traceIDs("--where", "event.exception.type=TimeoutError"))
	assert.ElementsMatch(t, []string{trace1}, traceIDs("--where", "event.attributes.exception.type=TimeoutError"))
	assert.ElementsMatch(t, []string{trace1}, traceIDs("--where", "link.role=retry"))
	assert.ElementsMatch(t, []string{trace1}, traceIDs("--where", "link.attributes.role=retry"))

	// Untyped comparisons work for int64, bool, and double.
	assert.ElementsMatch(t, []string{trace1}, traceIDs("--where", "http.response.status_code=500"))
	assert.ElementsMatch(t, []string{trace1}, traceIDs("--where", "cache.hit=false"))
	assert.ElementsMatch(t, []string{trace1}, traceIDs("--where", "latency.ms=12.5"))

	// Repeatable --where composes with AND and includes matchedSpans in table output.
	assert.ElementsMatch(t, []string{trace1}, traceIDs("--where", "http.request.method=POST", "--where", "deployment.environment=staging"))
	tableOut, _, err := execCLI(t, cliOptions{}, "traces", "--endpoint", endpoint, "--all-time", "--name", "POST /checkout", "--where", "http.response.status_code=500")
	require.NoError(t, err)
	assert.Contains(t, tableOut, "matchedSpans (row traceId omitted)")
	assert.Contains(t, tableOut, trace1)
}

func TestLogsWhereAndAggregateThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, _, le, _ := startAttributeIntegration(t)
	ctx := context.Background()

	const ts1 = uint64(1_700_000_000_000_000_000)
	const ts2 = uint64(1_700_000_300_000_000_000)

	logs := plog.NewLogs()
	// Log 1: resource deployment.environment=prod, log attributes + literal log.file.path + scope attr.
	rl1 := logs.ResourceLogs().AppendEmpty()
	rl1.Resource().Attributes().PutStr("service.name", "checkout")
	rl1.Resource().Attributes().PutStr("deployment.environment", "prod")
	rl1.Resource().Attributes().PutStr("env", "res-val")
	sl1 := rl1.ScopeLogs().AppendEmpty()
	sl1.Scope().Attributes().PutStr("logger.kind", "audit")
	lr1 := sl1.LogRecords().AppendEmpty()
	lr1.SetTimestamp(pcommon.Timestamp(ts1))
	lr1.SetSeverityText("ERROR")
	lr1.Body().SetStr("order failed")
	lr1.Attributes().PutStr("http.route", "/orders")
	lr1.Attributes().PutStr("log.file.path", "/var/log/app.log")
	lr1.Attributes().PutInt("status", 500)
	lr1.Attributes().PutBool("sampled", true)
	lr1.Attributes().PutDouble("score", 0.75)

	// Log 2: log-level env=log-val (not on resource), severity WARN.
	rl2 := logs.ResourceLogs().AppendEmpty()
	rl2.Resource().Attributes().PutStr("service.name", "payments")
	lr2 := rl2.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
	lr2.SetTimestamp(pcommon.Timestamp(ts2))
	lr2.SetSeverityText("WARN")
	lr2.Body().SetStr("payment retry")
	lr2.Attributes().PutStr("env", "log-val")
	lr2.Attributes().PutStr("http.route", "/pay")
	lr2.Attributes().PutInt("status", 500)

	require.NoError(t, le.ConsumeLogs(ctx, logs))

	logBodies := func(args ...string) []string {
		out, _, err := execCLI(t, cliOptions{}, append([]string{"logs", "--endpoint", endpoint, "--all-time", "--json"}, args...)...)
		require.NoError(t, err, "args=%v", args)
		var rows []struct {
			BodyPreview string `json:"bodyPreview"`
		}
		require.NoError(t, json.Unmarshal([]byte(out), &rows))
		bodies := make([]string, len(rows))
		for i, r := range rows {
			bodies[i] = r.BodyPreview
		}
		return bodies
	}

	assert.Equal(t, []string{"order failed"}, logBodies("--where", "deployment.environment=prod"))
	assert.Equal(t, []string{"order failed"}, logBodies("--where", "env=res-val"))
	assert.Equal(t, []string{"payment retry"}, logBodies("--where", "env=log-val"))
	assert.Equal(t, []string{"order failed"}, logBodies("--where", "resource.env=res-val"))
	assert.Equal(t, []string{"order failed"}, logBodies("--where", "resource.attributes.deployment.environment=prod"))
	assert.Equal(t, []string{"payment retry"}, logBodies("--where", "log.env=log-val"))
	assert.Equal(t, []string{"order failed"}, logBodies("--where", "log.attributes.log.file.path=/var/log/app.log"))
	assert.Equal(t, []string{"order failed"}, logBodies("--where", "scope.logger.kind=audit"))
	assert.Equal(t, []string{"order failed"}, logBodies("--where", "scope.attributes.logger.kind=audit"))
	assert.ElementsMatch(t, []string{"order failed", "payment retry"}, logBodies("--where", "status=500"))
	assert.Equal(t, []string{"order failed"}, logBodies("--where", "sampled=true", "--where", "score=0.75"))

	// Combined with --count, --by, and --step.
	countOut, _, err := execCLI(t, cliOptions{}, "logs", "--endpoint", endpoint, "--all-time", "--where", "deployment.environment=prod", "--count", "--json")
	require.NoError(t, err)
	var agg struct {
		Total  int64 `json:"total"`
		Groups []struct {
			Values map[string]string `json:"values"`
			Count  int64             `json:"count"`
		} `json:"groups"`
	}
	require.NoError(t, json.Unmarshal([]byte(countOut), &agg))
	assert.Equal(t, int64(1), agg.Total)

	byStepOut, _, err := execCLI(t, cliOptions{}, "logs", "--endpoint", endpoint, "--anchor", "latest", "--since", "10m", "--step", "5m", "--by", "service", "--where", "status=500", "--json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(byStepOut), &agg))
	assert.Equal(t, int64(2), agg.Total)
	assert.Len(t, agg.Groups, 2)

	// Missing --where attribute key emits a concise stderr recovery hint without breaking --json stdout.
	emptyOut, errOut, err := execCLI(t, cliOptions{}, "logs", "--endpoint", endpoint, "--all-time", "--where", "app=user-service", "--json")
	require.NoError(t, err)
	assert.Equal(t, "[]\n", emptyOut)
	assert.Contains(t, errOut, `Hint: attribute key "app" not found`)
	assert.Contains(t, errOut, "Available services:")
	assert.Contains(t, errOut, "Sample attribute keys:")
	assert.NotContains(t, errOut, ";")
	assert.NotContains(t, errOut, "\u2014")

	// traces --status matches hidden --status-code alias.
	statusOut, _, err := execCLI(t, cliOptions{}, "traces", "--endpoint", endpoint, "--all-time", "--status", "Error", "--json")
	require.NoError(t, err)
	legacyOut, _, err := execCLI(t, cliOptions{}, "traces", "--endpoint", endpoint, "--all-time", "--status-code", "Error", "--json")
	require.NoError(t, err)
	assert.Equal(t, statusOut, legacyOut)
}
