package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

func TestStatsCommandFormatsTableAndJSON(t *testing.T) {
	const fullStatsJSON = `{"storage":{"sizeBytes":4096,"maxSizeBytes":2147483648},"traces":{"traceCount":2,"spanCount":5,"serviceCount":3,"errorCount":1,"lastReceived":"1790928000123456789"},"logs":{"logCount":4,"errorCount":2,"lastReceived":"1790928001000000000"},"metrics":{"metricCount":3,"dataPointCount":9,"lastReceived":"1790928002000000000"},"rejections":[]}`

	t.Run("default table and raw JSON output", func(t *testing.T) {
		var sawParams any
		var sawMethod string
		viewer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Method string `json:"method"`
				Params any    `json:"params"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			sawMethod = req.Method
			sawParams = req.Params
			w.Header().Set("Content-Type", "application/json")
			_, err := w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + fullStatsJSON + `}`))
			require.NoError(t, err)
		}))
		defer viewer.Close()

		out, errOut, err := execCLI(t, cliOptions{client: viewer.Client()}, "stats", "--endpoint", viewer.URL)
		require.NoError(t, err)
		assert.Empty(t, errOut)
		assert.Equal(t, "getStats", sawMethod)
		assert.Equal(t, []any{}, sawParams)
		for _, want := range []string{
			"signal", "records", "detail", "errorCount", "lastReceived", "lastReceivedUTC",
			"traces", "5 spans, 3 services", "1790928000123456789", formatUnixNanoUTC(1790928000123456789),
			"logs", "1790928001000000000", formatUnixNanoUTC(1790928001000000000),
			"metrics", "9 datapoints", "1790928002000000000", formatUnixNanoUTC(1790928002000000000),
			"storage: 4096 bytes (max 2147483648 bytes)",
			"rejections: none",
		} {
			assert.Contains(t, out, want)
		}

		jsonOut, errOut, err := execCLI(t, cliOptions{client: viewer.Client()}, "stats", "--endpoint", viewer.URL, "--json")
		require.NoError(t, err)
		assert.Empty(t, errOut)
		assert.Equal(t, fullStatsJSON+"\n", jsonOut)
	})

	t.Run("evals block, rejections, null timestamps, and disabled retention", func(t *testing.T) {
		const statsWithEvalsAndRejections = `{"storage":{"sizeBytes":512,"maxSizeBytes":0},"traces":{"traceCount":0,"spanCount":0,"serviceCount":0,"errorCount":0,"lastReceived":null},"logs":{"logCount":1,"errorCount":0,"lastReceived":"18446744073709551615"},"metrics":{"metricCount":0,"dataPointCount":0,"lastReceived":null},"evals":{"runCount":2,"caseCount":6,"resultCount":12,"errorCount":1,"lastReceived":"1790928005000000000"},"rejections":[{"signal":"traces","kind":"span_already_stored","occurrences":3,"samples":[{"traceID":"0123456789abcdef0123456789abcdef","spanID":"0000000000000001"}],"firstSeen":"1790928000000000000","lastSeen":"1790928001000000000"}]}`
		viewer := staticRPCServer(t, `{"jsonrpc":"2.0","id":1,"result":`+statsWithEvalsAndRejections+`}`)

		out, errOut, err := execCLI(t, cliOptions{client: viewer.Client()}, "stats", "--endpoint", viewer.URL)
		require.NoError(t, err)
		assert.Empty(t, errOut)
		for _, want := range []string{
			"evals", "6 cases, 12 results", "1790928005000000000", formatUnixNanoUTC(1790928005000000000),
			"18446744073709551615", "2554-07-21T23:34:33.709551615Z",
			"NULL",
			"storage: 512 bytes (retention disabled)",
			"rejections: 1",
			"span_already_stored",
		} {
			assert.Contains(t, out, want)
		}

		jsonOut, errOut, err := execCLI(t, cliOptions{client: viewer.Client()}, "stats", "--endpoint", viewer.URL, "--json")
		require.NoError(t, err)
		assert.Empty(t, errOut)
		assert.Equal(t, statsWithEvalsAndRejections+"\n", jsonOut)
	})

	t.Run("invalid payloads and offline help/arguments", func(t *testing.T) {
		help, _, err := execCLI(t, cliOptions{client: offlineHTTPClient(t), mergeErr: true}, "stats", "--help")
		require.NoError(t, err)
		assertGolden(t, "help_stats", help)

		_, _, err = execCLI(t, cliOptions{client: offlineHTTPClient(t)}, "stats", "unexpected")
		require.Error(t, err)

		for _, result := range []string{
			`null`,
			`[]`,
			`{}`,
			`{"storage":{"sizeBytes":0,"maxSizeBytes":0},"traces":{"traceCount":0,"spanCount":0,"serviceCount":0,"errorCount":0,"lastReceived":"not-a-number"},"logs":{"logCount":0,"errorCount":0,"lastReceived":null},"metrics":{"metricCount":0,"dataPointCount":0,"lastReceived":null},"rejections":[]}`,
		} {
			viewer := staticRPCServer(t, `{"jsonrpc":"2.0","id":1,"result":`+result+`}`)
			_, _, err := execCLI(t, cliOptions{client: viewer.Client()}, "stats", "--endpoint", viewer.URL)
			require.Error(t, err, result)
		}
	})
}

func TestStatsCommandThroughProductionServer(t *testing.T) {
	t.Parallel()
	endpoint, te, le, me := startAttributeIntegration(t)
	ctx := context.Background()

	// Empty store works cleanly.
	out, errOut, err := execCLI(t, cliOptions{}, "stats", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, out, "NULL")
	assert.Contains(t, out, "rejections: none")

	const traceTS = uint64(1_577_836_800_000_000_000) // 2020-01-01T00:00:00Z
	const logTS = uint64(1_577_836_860_000_000_000)   // 2020-01-01T00:01:00Z
	const metricTS = uint64(1_577_836_920_000_000_000)

	traces := ptrace.NewTraces()
	rs := traces.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "checkout")
	span := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	span.SetTraceID(pcommon.TraceID{15: 1})
	span.SetSpanID(pcommon.SpanID{7: 1})
	span.SetStartTimestamp(pcommon.Timestamp(traceTS))
	span.SetEndTimestamp(pcommon.Timestamp(traceTS + 1000))
	span.Status().SetCode(ptrace.StatusCodeError)
	require.NoError(t, te.ConsumeTraces(ctx, traces))

	logs := plog.NewLogs()
	rl := logs.ResourceLogs().AppendEmpty()
	rl.Resource().Attributes().PutStr("service.name", "checkout")
	log := rl.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
	log.SetTimestamp(pcommon.Timestamp(logTS))
	log.SetSeverityNumber(plog.SeverityNumberError)
	require.NoError(t, le.ConsumeLogs(ctx, logs))

	metrics := pmetric.NewMetrics()
	rm := metrics.ResourceMetrics().AppendEmpty()
	rm.Resource().Attributes().PutStr("service.name", "checkout")
	m := rm.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
	m.SetName("requests")
	dp := m.SetEmptyGauge().DataPoints().AppendEmpty()
	dp.SetTimestamp(pcommon.Timestamp(metricTS))
	dp.SetIntValue(1)
	require.NoError(t, me.ConsumeMetrics(ctx, metrics))

	out, errOut, err = execCLI(t, cliOptions{}, "stats", "--endpoint", endpoint)
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.Contains(t, out, "1 spans, 1 services")
	assert.Contains(t, out, "1 datapoints")
	assert.Contains(t, out, "2020-01-01T00:00:00Z")
	assert.Contains(t, out, "2020-01-01T00:01:00Z")
	assert.Contains(t, out, "2020-01-01T00:02:00Z")

	jsonOut, errOut, err := execCLI(t, cliOptions{}, "stats", "--endpoint", endpoint, "--json")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	var decoded statsPayload
	require.NoError(t, json.Unmarshal([]byte(jsonOut), &decoded))
	require.NotNil(t, decoded.Traces)
	assert.Equal(t, uint64(1), decoded.Traces.TraceCount)
	assert.Equal(t, "1577836800000000000", *decoded.Traces.LastReceived)
	assert.Equal(t, "1577836860000000000", *decoded.Logs.LastReceived)
	assert.Equal(t, "1577836920000000000", *decoded.Metrics.LastReceived)
}
