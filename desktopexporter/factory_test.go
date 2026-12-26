package desktopexporter

import (
	"context"
	"database/sql"
	"net"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/duckdbextension"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/metadata"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/config/configoptional"
	"go.opentelemetry.io/collector/exporter"
	"go.opentelemetry.io/collector/exporter/exporterhelper"
	"go.opentelemetry.io/collector/extension"
	"go.opentelemetry.io/collector/extension/extensiontest"
	"go.uber.org/zap"
)

func testExporterSettings(t *testing.T) exporter.Settings {
	t.Helper()
	return exporter.Settings{
		ID:                component.NewID(metadata.Type),
		TelemetrySettings: componenttest.NewNopTelemetrySettings(),
	}
}

func freeLocalAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())
	return addr
}

// extensionHost is the minimal component.Host the exporter needs: an
// extensions map to scan for the store owner.
type extensionHost struct {
	exts map[component.ID]component.Component
}

func (h *extensionHost) GetExtensions() map[component.ID]component.Component {
	return h.exts
}

// startTestExtension builds and starts a duckdb extension on a free port and
// returns a host exposing it, mirroring how the collector presents extensions
// to pipeline components. Cleanup shuts the extension down.
func startTestExtension(t *testing.T) (*extensionHost, string) {
	t.Helper()
	ctx := context.Background()

	factory := duckdbextension.NewFactory()
	cfg := factory.CreateDefaultConfig().(*duckdbextension.Config)
	cfg.Endpoint = freeLocalAddr(t)
	cfg.Db = filepath.Join(t.TempDir(), "test.duckdb")
	cfg.DbMaxSize = "0"

	ext, err := factory.Create(ctx, extensiontest.NewNopSettings(duckdbextension.Type), cfg)
	require.NoError(t, err)
	require.NoError(t, ext.Start(ctx, componenttest.NewNopHost()))
	t.Cleanup(func() { require.NoError(t, ext.Shutdown(context.Background())) })

	host := &extensionHost{exts: map[component.ID]component.Component{
		component.NewID(duckdbextension.Type): ext,
	}}
	return host, cfg.Endpoint
}

func TestCreateExporterNilConfig(t *testing.T) {
	ctx := context.Background()
	set := testExporterSettings(t)

	_, err := createMetricsExporter(ctx, set, nil)
	require.EqualError(t, err, "nil config")

	_, err = createLogsExporter(ctx, set, nil)
	require.EqualError(t, err, "nil config")

	_, err = createTracesExporter(ctx, set, nil)
	require.EqualError(t, err, "nil config")
}

// The exporter is write-only: without a store-owning extension in the host it
// must refuse to start, with an error that says what to add.
func TestExporterStartRequiresExtension(t *testing.T) {
	ctx := context.Background()

	exp, err := createTracesExporter(ctx, testExporterSettings(t), createDefaultConfig())
	require.NoError(t, err)

	err = exp.Start(ctx, componenttest.NewNopHost())
	require.ErrorContains(t, err, "no store extension configured")
	require.NoError(t, exp.Shutdown(ctx))
}

// Two store owners would make the write target fall to map iteration order, so
// it is rejected rather than silently picking one.
func TestExporterStartRejectsMultipleExtensions(t *testing.T) {
	ctx := context.Background()
	hostA, _ := startTestExtension(t)
	hostB, _ := startTestExtension(t)

	both := &extensionHost{exts: map[component.ID]component.Component{}}
	for id, ext := range hostA.exts {
		both.exts[id] = ext
	}
	for _, ext := range hostB.exts {
		both.exts[component.NewIDWithName(duckdbextension.Type, "second")] = ext
	}

	exp, err := createTracesExporter(ctx, testExporterSettings(t), createDefaultConfig())
	require.NoError(t, err)

	err = exp.Start(ctx, both)
	require.ErrorContains(t, err, "exactly one")
	require.NoError(t, exp.Shutdown(ctx))
}

// All three signal exporters resolve the same extension-owned store while its
// viewer is running.
func TestExportersShareExtensionStore(t *testing.T) {
	ctx := context.Background()
	set := testExporterSettings(t)
	host, endpoint := startTestExtension(t)
	cfg := createDefaultConfig()

	var exps []component.Component
	mExp, err := createMetricsExporter(ctx, set, cfg)
	require.NoError(t, err)
	lExp, err := createLogsExporter(ctx, set, cfg)
	require.NoError(t, err)
	tExp, err := createTracesExporter(ctx, set, cfg)
	require.NoError(t, err)
	exps = append(exps, mExp, lExp, tExp)

	for _, exp := range exps {
		require.NoError(t, exp.Start(ctx, host))
	}

	resp, err := http.Get("http://" + endpoint + "/")
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	for _, exp := range exps {
		require.NoError(t, exp.Shutdown(ctx))
	}
}

// The exporter finds the store through the storeHost interface, so the
// extension type must keep satisfying it -- and must remain a real extension.
var (
	_ storeHost           = (*duckdbextension.DuckDBExtension)(nil)
	_ extension.Extension = (*duckdbextension.DuckDBExtension)(nil)
)

type storeOnlyExtension struct {
	component.StartFunc
	component.ShutdownFunc
	s *store.Store
}

func (e *storeOnlyExtension) Store() *store.Store { return e.s }

type dynamicStoreHostExtension struct {
	component.StartFunc
	component.ShutdownFunc
	s   *store.Store
	red atomic.Pointer[redaction.Redactor]
}

func (e *dynamicStoreHostExtension) Store() *store.Store           { return e.s }
func (e *dynamicStoreHostExtension) Redactor() *redaction.Redactor { return e.red.Load() }

func TestExporterStartRequiresRedactor(t *testing.T) {
	ctx := context.Background()
	s, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	t.Run("store extension without Redactor method", func(t *testing.T) {
		host := &extensionHost{exts: map[component.ID]component.Component{
			component.NewID(duckdbextension.Type): &storeOnlyExtension{s: s},
		}}
		exp, err := createTracesExporter(ctx, testExporterSettings(t), createDefaultConfig())
		require.NoError(t, err)
		err = exp.Start(ctx, host)
		require.ErrorContains(t, err, "redactor")
		require.NoError(t, exp.Shutdown(ctx))
	})

	t.Run("nil host", func(t *testing.T) {
		exp, err := createTracesExporter(ctx, testExporterSettings(t), createDefaultConfig())
		require.NoError(t, err)
		err = exp.Start(ctx, nil)
		require.ErrorContains(t, err, "no store extension configured")
		require.NoError(t, exp.Shutdown(ctx))
	})

	t.Run("multiple store owners rejected regardless of map order", func(t *testing.T) {
		base, err := redaction.Default()
		require.NoError(t, err)
		valid := &dynamicStoreHostExtension{s: s}
		valid.red.Store(base)

		cases := []struct {
			name   string
			second component.Component
		}{
			{name: "valid plus nil-store owner", second: &storeOnlyExtension{s: nil}},
			{name: "valid plus redactorless owner", second: &storeOnlyExtension{s: s}},
			{name: "two nil-store owners", second: nil},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				exts := map[component.ID]component.Component{
					component.NewID(duckdbextension.Type): valid,
				}
				if tc.second == nil {
					exts[component.NewID(duckdbextension.Type)] = &storeOnlyExtension{s: nil}
					exts[component.NewIDWithName(duckdbextension.Type, "second")] = &storeOnlyExtension{s: nil}
				} else {
					exts[component.NewIDWithName(duckdbextension.Type, "second")] = tc.second
				}
				host := &extensionHost{exts: exts}
				for range 20 {
					exp, err := createTracesExporter(ctx, testExporterSettings(t), createDefaultConfig())
					require.NoError(t, err)
					err = exp.Start(ctx, host)
					require.ErrorContains(t, err, "exactly one")
					require.NoError(t, exp.Shutdown(ctx))
				}
			})
		}
	})

	t.Run("store extension returning nil Redactor", func(t *testing.T) {
		host := &extensionHost{exts: map[component.ID]component.Component{
			component.NewID(duckdbextension.Type): &dynamicStoreHostExtension{s: s},
		}}
		exp, err := createTracesExporter(ctx, testExporterSettings(t), createDefaultConfig())
		require.NoError(t, err)
		err = exp.Start(ctx, host)
		require.ErrorContains(t, err, "redactor")
		require.NoError(t, exp.Shutdown(ctx))
	})
}

func TestExporterLiveRedactorHotSwapAndNilFailClosed(t *testing.T) {
	ctx := context.Background()
	s, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	base, err := redaction.Default()
	require.NoError(t, err)
	custom, err := redaction.WithCustomRules(nil, []string{`acme_live_[0-9]+`})
	require.NoError(t, err)

	ext := &dynamicStoreHostExtension{s: s}
	ext.red.Store(base)
	host := &extensionHost{exts: map[component.ID]component.Component{
		component.NewID(duckdbextension.Type): ext,
	}}

	cfg := createDefaultConfig().(*Config)
	cfg.SendingQueue = configoptional.None[exporterhelper.QueueBatchConfig]()
	set := testExporterSettings(t)

	tExp, err := createTracesExporter(ctx, set, cfg)
	require.NoError(t, err)
	lExp, err := createLogsExporter(ctx, set, cfg)
	require.NoError(t, err)
	mExp, err := createMetricsExporter(ctx, set, cfg)
	require.NoError(t, err)
	for _, exp := range []component.Component{tExp, lExp, mExp} {
		require.NoError(t, exp.Start(ctx, host))
		t.Cleanup(func() { require.NoError(t, exp.Shutdown(context.Background())) })
	}

	// Before hot-swap, built-in secrets are redacted while custom token passes through.
	td1 := traceBatch("svc", 0, 1)
	td1.ResourceSpans().At(0).ScopeSpans().At(0).Spans().At(0).Attributes().PutStr("note", "acme_live_111 Bearer builtin-secret-1")
	require.NoError(t, tExp.ConsumeTraces(ctx, td1))

	ld1 := logBatch("svc", 1)
	ld1.ResourceLogs().At(0).ScopeLogs().At(0).LogRecords().At(0).Body().SetStr("acme_live_111 Bearer builtin-secret-1")
	require.NoError(t, lExp.ConsumeLogs(ctx, ld1))

	md1 := metricBatch("svc", 1)
	md1.ResourceMetrics().At(0).ScopeMetrics().At(0).Metrics().At(0).Gauge().DataPoints().At(0).Attributes().PutStr("note", "acme_live_111 Bearer builtin-secret-1")
	require.NoError(t, mExp.ConsumeMetrics(ctx, md1))

	// Hot-swap to custom rule without restarting exporters.
	ext.red.Store(custom)

	td2 := traceBatch("svc", 1, 1)
	td2.ResourceSpans().At(0).ScopeSpans().At(0).Spans().At(0).Attributes().PutStr("note", "acme_live_222")
	require.NoError(t, tExp.ConsumeTraces(ctx, td2))

	ld2 := logBatch("svc", 1)
	ld2.ResourceLogs().At(0).ScopeLogs().At(0).LogRecords().At(0).Body().SetStr("acme_live_222")
	require.NoError(t, lExp.ConsumeLogs(ctx, ld2))

	md2 := metricBatch("svc", 1)
	md2.ResourceMetrics().At(0).ScopeMetrics().At(0).Metrics().At(0).Gauge().DataPoints().At(0).Attributes().PutStr("note", "acme_live_222")
	require.NoError(t, mExp.ConsumeMetrics(ctx, md2))

	// If provider ever returns nil at runtime, every signal fails closed and writes 0 rows.
	ext.red.Store(nil)
	require.ErrorIs(t, tExp.ConsumeTraces(ctx, traceBatch("svc", 2, 1)), redaction.ErrNilRedactor)
	require.ErrorIs(t, lExp.ConsumeLogs(ctx, logBatch("svc", 1)), redaction.ErrNilRedactor)
	require.ErrorIs(t, mExp.ConsumeMetrics(ctx, metricBatch("svc", 1)), redaction.ErrNilRedactor)

	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		var spanCount, logCount, pointCount int
		require.NoError(t, db.QueryRow(`select count(*) from spans`).Scan(&spanCount))
		require.NoError(t, db.QueryRow(`select count(*) from logs`).Scan(&logCount))
		require.NoError(t, db.QueryRow(`select count(*) from metric_datapoints`).Scan(&pointCount))
		assert.Equal(t, 2, spanCount)
		assert.Equal(t, 2, logCount)
		assert.Equal(t, 2, pointCount)

		var leakedBuiltin, leakedAfterSwap, keptBeforeSwap int
		require.NoError(t, db.QueryRow(`select count(*) from (
			select to_json(s)::varchar as v from spans s
			union all select to_json(l)::varchar from logs l
			union all select to_json(d)::varchar from metric_datapoints d
		) where contains(v, 'builtin-secret-1')`).Scan(&leakedBuiltin))
		assert.Zero(t, leakedBuiltin)

		require.NoError(t, db.QueryRow(`select count(*) from (
			select to_json(s)::varchar as v from spans s
			union all select to_json(l)::varchar from logs l
			union all select to_json(d)::varchar from metric_datapoints d
		) where contains(v, 'acme_live_222')`).Scan(&leakedAfterSwap))
		assert.Zero(t, leakedAfterSwap)

		require.NoError(t, db.QueryRow(`select count(*) from (
			select to_json(s)::varchar as v from spans s
			union all select to_json(l)::varchar from logs l
			union all select to_json(d)::varchar from metric_datapoints d
		) where contains(v, 'acme_live_111')`).Scan(&keptBeforeSwap))
		assert.Equal(t, 3, keptBeforeSwap)
		return nil
	}))
}
