package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/duckdbextension"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/config/configoptional"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/exporter"
	"go.opentelemetry.io/collector/exporter/exporterhelper"
	"go.opentelemetry.io/collector/extension/extensiontest"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/plog/plogotlp"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"
	"go.opentelemetry.io/collector/processor"
	"go.opentelemetry.io/collector/processor/batchprocessor"
	"go.opentelemetry.io/collector/receiver/receivertest"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func redactionTestPort(t *testing.T) int {
	t.Helper()
	return redactionTestPorts(t, 1)[0]
}

func redactionTestPorts(t *testing.T, count int) []int {
	t.Helper()
	ports := make([]int, count)
	for i := range ports {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		// Hold every reservation until all ports are chosen, so sibling
		// listeners cannot receive the same ephemeral port.
		defer func() { require.NoError(t, l.Close()) }()
		ports[i] = l.Addr().(*net.TCPAddr).Port
	}
	return ports
}

func startBatchProcessors(t *testing.T, traces consumer.Traces, logs consumer.Logs, metrics consumer.Metrics) (processor.Traces, processor.Logs, processor.Metrics) {
	t.Helper()
	cfg, err := resolveConfig(t, testOptions())
	require.NoError(t, err)
	require.NoError(t, cfg.Validate())
	factories, err := Components()
	require.NoError(t, err)
	id := component.MustNewID("batch")
	factory := factories.Processors[id.Type()]
	batchCfg := cfg.Processors[id].(*batchprocessor.Config)
	batchCfg.Timeout = 10 * time.Millisecond
	set := processor.Settings{ID: id, TelemetrySettings: componenttest.NewNopTelemetrySettings()}
	tp, err := factory.CreateTraces(t.Context(), set, batchCfg, traces)
	require.NoError(t, err)
	lp, err := factory.CreateLogs(t.Context(), set, batchCfg, logs)
	require.NoError(t, err)
	mp, err := factory.CreateMetrics(t.Context(), set, batchCfg, metrics)
	require.NoError(t, err)
	for _, p := range []component.Component{tp, lp, mp} {
		require.NoError(t, p.Start(t.Context(), componenttest.NewNopHost()))
		t.Cleanup(func() { require.NoError(t, p.Shutdown(context.Background())) })
	}
	return tp, lp, mp
}

// Both wire protocols feed the production OTLP receiver -> batch processor ->
// desktop exporter pipeline, where redaction seals payloads at the store door.
// HTTP JSON is also the browser file-import path. Query the actual stored values
// and download reconstructed OTLP, so UI-only masking cannot satisfy this test.
func TestRedactionReceiveStoreExport(t *testing.T) {
	for _, transport := range []string{"http-file-import", "grpc"} {
		t.Run(transport, func(t *testing.T) {
			viewer, te, le, me := startAttributeIntegration(t)
			tp, lp, mp := startBatchProcessors(t, te, le, me)
			o := testOptions()
			o.Host = "127.0.0.1"
			ports := redactionTestPorts(t, 2)
			o.HTTPPort, o.GRPCPort = ports[0], ports[1]
			cfg, err := resolveConfig(t, o)
			require.NoError(t, err)
			factories, err := Components()
			require.NoError(t, err)
			id := component.MustNewID("otlp")
			factory := factories.Receivers[id.Type()]
			set := receivertest.NewNopSettings(id.Type())
			tr, err := factory.CreateTraces(t.Context(), set, cfg.Receivers[id], tp)
			require.NoError(t, err)
			lr, err := factory.CreateLogs(t.Context(), set, cfg.Receivers[id], lp)
			require.NoError(t, err)
			mr, err := factory.CreateMetrics(t.Context(), set, cfg.Receivers[id], mp)
			require.NoError(t, err)
			for _, receiver := range []component.Component{tr, lr, mr} {
				require.NoError(t, receiver.Start(t.Context(), componenttest.NewNopHost()))
				t.Cleanup(func() { require.NoError(t, receiver.Shutdown(context.Background())) })
			}
			traces, logs, metrics := redactionFixture()
			if transport == "grpc" {
				conn, err := grpc.NewClient(formatEndpoint(o.Host)(o.GRPCPort), grpc.WithTransportCredentials(insecure.NewCredentials()))
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, conn.Close()) })
				_, err = ptraceotlp.NewGRPCClient(conn).Export(t.Context(), ptraceotlp.NewExportRequestFromTraces(traces))
				require.NoError(t, err)
				_, err = plogotlp.NewGRPCClient(conn).Export(t.Context(), plogotlp.NewExportRequestFromLogs(logs))
				require.NoError(t, err)
				_, err = pmetricotlp.NewGRPCClient(conn).Export(t.Context(), pmetricotlp.NewExportRequestFromMetrics(metrics))
				require.NoError(t, err)
			} else {
				traceJSON, err := (&ptrace.JSONMarshaler{}).MarshalTraces(traces)
				require.NoError(t, err)
				logJSON, err := (&plog.JSONMarshaler{}).MarshalLogs(logs)
				require.NoError(t, err)
				metricJSON, err := (&pmetric.JSONMarshaler{}).MarshalMetrics(metrics)
				require.NoError(t, err)
				for signal, payload := range map[string][]byte{"traces": traceJSON, "logs": logJSON, "metrics": metricJSON} {
					response, err := http.Post("http://"+formatEndpoint(o.Host)(o.HTTPPort)+"/v1/"+signal, "application/json", bytes.NewReader(payload))
					require.NoError(t, err)
					body, err := io.ReadAll(response.Body)
					require.NoError(t, response.Body.Close())
					require.NoError(t, err)
					require.Equal(t, http.StatusOK, response.StatusCode, string(body))
				}
			}

			// Wait for the batch processor to flush all three signals to DuckDB.
			require.Eventually(t, func() bool {
				_, result, err := requestQuery(t.Context(), http.DefaultClient, viewer,
					`select ((select count(*) from spans) + (select count(*) from logs) + (select count(*) from metrics))::varchar`, 1)
				return err == nil && len(result.Rows) == 1 && result.Rows[0][0] == "3"
			}, 5*time.Second, 20*time.Millisecond)

			_, result, err := requestQuery(t.Context(), http.DefaultClient, viewer, `select count(*)::varchar from (
				select to_json(s)::varchar as v from spans s
				union all select to_json(l)::varchar from logs l
				union all select to_json(m)::varchar from metrics m
				union all select to_json(d)::varchar from metric_datapoints d
				union all select to_json(e)::varchar from events e
				union all select to_json(l)::varchar from links l
				union all select to_json(e)::varchar from exemplars e
			) where contains(v, 'synthetic-secret')`, 1)
			require.NoError(t, err)
			require.Equal(t, "0", result.Rows[0][0], "secrets must never reach stored attributes or log bodies")
			for signal, table := range map[string]string{"traces": "spans", "logs": "logs", "metrics": "metrics"} {
				idColumn := "id::varchar"
				if signal == "traces" {
					idColumn = "trace_id"
				}
				_, result, err := requestQuery(t.Context(), http.DefaultClient, viewer, "select "+idColumn+" from "+table, 1)
				require.NoError(t, err)
				require.Len(t, result.Rows, 1, signal)
				ref, ok := result.Rows[0][0].(string)
				require.True(t, ok)
				response, err := http.Get(viewer + "/export/" + signal + "/" + ref)
				require.NoError(t, err)
				body, err := io.ReadAll(response.Body)
				require.NoError(t, response.Body.Close())
				require.NoError(t, err)
				require.Equal(t, http.StatusOK, response.StatusCode, string(body))
				assert.NotContains(t, string(body), "synthetic-secret", signal)
				assert.Contains(t, string(body), "****", signal)
				assert.Contains(t, string(body), "9223372036854775807", signal)
				assert.Contains(t, string(body), "keep-id", signal)
				if signal == "logs" {
					got, err := (&plog.JSONUnmarshaler{}).UnmarshalLogs(body)
					require.NoError(t, err)
					log := got.ResourceLogs().At(0).ScopeLogs().At(0).LogRecords().At(0)
					assert.Equal(t, "credential created", log.Body().Slice().At(0).Str())
					assert.Contains(t, log.Body().Slice().At(1).Str(), `"integrationID":"keep-integration"`)
					assert.Contains(t, log.Body().Slice().At(1).Str(), `"type":"oauth"`)
					assert.Contains(t, log.Body().Slice().At(1).Str(), `"active":true`)
					exact, ok := log.Body().Slice().At(2).Map().Get("exact")
					require.True(t, ok)
					assert.Equal(t, int64(math.MaxInt64), exact.Int())
				}
			}
		})
	}
}

// Updating custom redaction settings on the running DuckDBExtension swaps the
// active Redactor atomically and applies immediately at the desktop exporter
// store door without restarting the collector.
func TestRedactionLiveSettingsSwapThroughExtension(t *testing.T) {
	ctx := context.Background()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	require.NoError(t, listener.Close())

	extFactory := duckdbextension.NewFactory()
	extCfg := extFactory.CreateDefaultConfig().(*duckdbextension.Config)
	extCfg.Endpoint = address
	extCfg.Db = filepath.Join(t.TempDir(), "live-redaction.duckdb")
	extCfg.DbMaxSize = "0"
	extCfg.SettingsFile = settings.FilePath(t.TempDir())
	extCfg.SettingSources = map[string]string{
		"host":        string(settings.SourceFlag),
		"browserPort": string(settings.SourceFlag),
		"dbMaxSize":   string(settings.SourceFlag),
	}
	ext, err := extFactory.Create(ctx, extensiontest.NewNopSettings(duckdbextension.Type), extCfg)
	require.NoError(t, err)
	require.NoError(t, ext.Start(ctx, componenttest.NewNopHost()))
	t.Cleanup(func() { require.NoError(t, ext.Shutdown(context.Background())) })

	expFactory := desktopexporter.NewFactory()
	expCfg := expFactory.CreateDefaultConfig().(*desktopexporter.Config)
	expCfg.SendingQueue = configoptional.None[exporterhelper.QueueBatchConfig]()
	expSet := exporter.Settings{ID: component.NewID(expFactory.Type()), TelemetrySettings: componenttest.NewNopTelemetrySettings()}
	host := attributeIntegrationHost{ext: ext}

	te, err := expFactory.CreateTraces(ctx, expSet, expCfg)
	require.NoError(t, err)
	le, err := expFactory.CreateLogs(ctx, expSet, expCfg)
	require.NoError(t, err)
	me, err := expFactory.CreateMetrics(ctx, expSet, expCfg)
	require.NoError(t, err)
	for _, exp := range []component.Component{te, le, me} {
		require.NoError(t, exp.Start(ctx, host))
		t.Cleanup(func() { require.NoError(t, exp.Shutdown(context.Background())) })
	}

	sendSignals := func(spanByte byte, token string) {
		td := ptrace.NewTraces()
		span := td.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans().AppendEmpty()
		span.SetTraceID(pcommon.TraceID{15: spanByte})
		span.SetSpanID(pcommon.SpanID{7: spanByte})
		span.SetName("live-swap")
		span.Attributes().PutStr("custom_note", token)
		require.NoError(t, te.ConsumeTraces(ctx, td))

		ld := plog.NewLogs()
		ld.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().Body().SetStr(token)
		require.NoError(t, le.ConsumeLogs(ctx, ld))

		md := pmetric.NewMetrics()
		m := md.ResourceMetrics().AppendEmpty().ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
		m.SetName("live.swap")
		dp := m.SetEmptyGauge().DataPoints().AppendEmpty()
		dp.SetIntValue(int64(spanByte))
		dp.Attributes().PutStr("custom_note", token)
		require.NoError(t, me.ConsumeMetrics(ctx, md))
	}

	viewer := "http://" + address
	sendSignals(1, "hot_custom_secret_1111")

	// Update custom redaction rules via the live settings HTTP endpoint.
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, viewer+"/api/settings",
		strings.NewReader(`{"blockedValues":["hot_custom_secret_[0-9]+"]}`))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, resp.Body.Close())
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode, string(body))

	var snap struct {
		RestartRequired bool `json:"restartRequired"`
	}
	require.NoError(t, json.Unmarshal(body, &snap))
	assert.False(t, snap.RestartRequired)

	// Newly ingested signals through the already-running exporters must use the updated rule.
	sendSignals(2, "hot_custom_secret_2222")

	_, beforeRes, err := requestQuery(ctx, http.DefaultClient, viewer, `select count(*)::varchar from (
		select to_json(s)::varchar as v from spans s
		union all select to_json(l)::varchar from logs l
		union all select to_json(d)::varchar from metric_datapoints d
	) where contains(v, 'hot_custom_secret_1111')`, 1)
	require.NoError(t, err)
	assert.Equal(t, "3", beforeRes.Rows[0][0])

	_, afterRes, err := requestQuery(ctx, http.DefaultClient, viewer, `select count(*)::varchar from (
		select to_json(s)::varchar as v from spans s
		union all select to_json(l)::varchar from logs l
		union all select to_json(d)::varchar from metric_datapoints d
	) where contains(v, 'hot_custom_secret_2222')`, 1)
	require.NoError(t, err)
	assert.Equal(t, "0", afterRes.Rows[0][0], "custom rule must apply immediately at the store door without restart")

	_, maskedRes, err := requestQuery(ctx, http.DefaultClient, viewer, `select count(*)::varchar from (
		select to_json(s)::varchar as v from spans s
		union all select to_json(l)::varchar from logs l
		union all select to_json(d)::varchar from metric_datapoints d
	) where contains(v, '****')`, 1)
	require.NoError(t, err)
	assert.Equal(t, "3", maskedRes.Rows[0][0], "second batch must land masked across all three signals")

	_, countRes, err := requestQuery(ctx, http.DefaultClient, viewer,
		`select ((select count(*) from spans) + (select count(*) from logs) + (select count(*) from metric_datapoints))::varchar`, 1)
	require.NoError(t, err)
	assert.Equal(t, "6", countRes.Rows[0][0], "both batches must land across spans, logs, and metric_datapoints")
}
