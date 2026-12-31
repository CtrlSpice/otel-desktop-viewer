package collector

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/duckdbextension"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/confmap"
	envprovider "go.opentelemetry.io/collector/confmap/provider/envprovider"
	yamlprovider "go.opentelemetry.io/collector/confmap/provider/yamlprovider"
	"go.opentelemetry.io/collector/otelcol"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/service/telemetry"
	"go.opentelemetry.io/collector/service/telemetry/otelconftelemetry"
	"go.uber.org/zap"
)

func testOptions() ConfigOptions {
	return ConfigOptions{
		Host:        "localhost",
		HTTPPort:    4318,
		GRPCPort:    4317,
		BrowserPort: 8000,
		DB:          "",
		DBMaxSize:   "",
	}
}

// resolveConfig runs the composed URIs through the same providers the binary
// uses and returns the fully validated collector config.
func resolveConfig(t *testing.T, o ConfigOptions) (*otelcol.Config, error) {
	t.Helper()

	provider, err := otelcol.NewConfigProvider(otelcol.ConfigProviderSettings{
		ResolverSettings: confmap.ResolverSettings{
			URIs: URIs(o),
			ProviderFactories: []confmap.ProviderFactory{
				envprovider.NewFactory(),
				yamlprovider.NewFactory(),
			},
			DefaultScheme: "env",
		},
	})
	require.NoError(t, err)

	factories, err := Components()
	require.NoError(t, err)

	return provider.Get(context.Background(), factories)
}

// validateServiceTelemetry unmarshals and validates the service::telemetry
// block specifically.
//
// It is separate from resolveConfig because otelcol.Config.Validate does not
// cover it: service::telemetry stays a raw confmap.Conf until the service
// builds the telemetry component at startup, so resolving and validating the
// collector config says nothing at all about the telemetry block.
//
// This validates the block's shape and enum values. Exporter protocol and
// endpoint values are validated only when the collector starts.
//
//	level: detailed -> level: bogus        caught
//	protocol: grpc  -> protocol: nonsense  NOT caught
func validateServiceTelemetry(t *testing.T, o ConfigOptions) error {
	t.Helper()

	resolver, err := confmap.NewResolver(confmap.ResolverSettings{
		URIs: URIs(o),
		ProviderFactories: []confmap.ProviderFactory{
			envprovider.NewFactory(),
			yamlprovider.NewFactory(),
		},
		DefaultScheme: "env",
	})
	require.NoError(t, err)

	conf, err := resolver.Resolve(context.Background())
	require.NoError(t, err)

	sub, err := conf.Sub("service::telemetry")
	require.NoError(t, err)

	factories, err := Components()
	require.NoError(t, err)

	telCfg := factories.Telemetry.CreateDefaultConfig()
	if err := sub.Unmarshal(telCfg); err != nil {
		return err
	}
	return confmap.Validate(telCfg)
}

func TestCollectorURIsResolve(t *testing.T) {
	t.Run("imports advertise the configured HTTP receiver port", func(t *testing.T) {
		o := testOptions()
		o.HTTPPort = 54318
		cfg, err := resolveConfig(t, o)
		require.NoError(t, err)
		ext := cfg.Extensions[component.NewID(duckdbextension.Type)].(*duckdbextension.Config)
		require.Equal(t, o.HTTPPort, ext.OTLPHTTPPort)
	})
	t.Run("telemetry off", func(t *testing.T) {
		cfg, err := resolveConfig(t, testOptions())
		require.NoError(t, err)
		require.NoError(t, cfg.Validate())
	})

	t.Run("telemetry external", func(t *testing.T) {
		o := testOptions()
		o.SelfTelemetryEndpoint = "http://localhost:4327"

		cfg, err := resolveConfig(t, o)
		require.NoError(t, err)
		require.NoError(t, cfg.Validate())
	})

	t.Run("paths with dollar signs and env syntax stay literal", func(t *testing.T) {
		t.Setenv("TEST_DB_DIR", "/should-not-expand")

		for _, path := range []string{
			"/tmp/run$$1.duckdb",
			"/tmp/${TEST_DB_DIR}/session.duckdb",
			"/tmp/${a:b}/${c$d}/session.duckdb",
		} {
			o := testOptions()
			o.DB = path
			cfg, err := resolveConfig(t, o)
			require.NoError(t, err, "DB=%q", path)
			require.NoError(t, cfg.Validate(), "DB=%q", path)
			ext := cfg.Extensions[component.NewID(duckdbextension.Type)].(*duckdbextension.Config)
			assert.Equal(t, path, ext.Db)
		}

		for _, dir := range []string{
			"/tmp/sessions$$1",
			"/tmp/${TEST_DB_DIR}/sessions",
			"/tmp/${a:b}/${c$d}",
		} {
			o := testOptions()
			o.ManagedDir = dir
			cfg, err := resolveConfig(t, o)
			require.NoError(t, err, "ManagedDir=%q", dir)
			require.NoError(t, cfg.Validate(), "ManagedDir=%q", dir)
			ext := cfg.Extensions[component.NewID(duckdbextension.Type)].(*duckdbextension.Config)
			assert.Equal(t, dir, ext.ManagedDir)
		}
	})

	t.Run("resolves settings metadata onto duckdb extension", func(t *testing.T) {
		openBrowser := false
		o := testOptions()
		o.OpenBrowser = &openBrowser
		o.DBMaxMemory = "1GB"
		o.SettingsFile = "/tmp/${TEST}/settings$$1.json"
		o.SelfTelemetryEndpoint = "http://localhost:4327"
		o.SettingSources = settings.Sources{
			Host:                  settings.SourceFile,
			HTTPPort:              settings.SourceDefault,
			GRPCPort:              settings.SourceDefault,
			BrowserPort:           settings.SourceFlag,
			OpenBrowser:           settings.SourceFile,
			DBMaxSize:             settings.SourceDefault,
			DBMaxMemory:           settings.SourceFlag,
			SelfTelemetryEndpoint: settings.SourceFlag,
			BlockedKeyPatterns:    settings.SourceFile,
			BlockedValues:         settings.SourceFlag,
		}
		o.BlockedKeyPatterns = []string{`(?i)^customer_id$`, `^${NOT_ENV}$$`}
		o.BlockedValues = []string{`/Users/moya`, `\bacme_[0-9]{1,4}$`}
		cfg, err := resolveConfig(t, o)
		require.NoError(t, err)
		require.NoError(t, cfg.Validate())
		ext := cfg.Extensions[component.NewID(duckdbextension.Type)].(*duckdbextension.Config)
		assert.Equal(t, o.SettingsFile, ext.SettingsFile)
		require.NotNil(t, ext.OpenBrowser)
		assert.False(t, *ext.OpenBrowser)
		assert.Equal(t, "1GB", ext.DbMaxMemory)
		assert.Equal(t, "http://localhost:4327", ext.SelfTelemetryEndpoint)
		assert.Equal(t, o.BlockedKeyPatterns, ext.BlockedKeyPatterns)
		assert.Equal(t, o.BlockedValues, ext.BlockedValues)
		assert.Equal(t, o.SettingSources.ToMap(), ext.SettingSources)
	})

	t.Run("self telemetry endpoint preserves dollar signs", func(t *testing.T) {
		t.Setenv("TEST_ENDPOINT_HOST", "expanded.example")
		o := testOptions()
		o.SelfTelemetryEndpoint = "http://${TEST_ENDPOINT_HOST}/$$1:4327"
		cfg, err := resolveConfig(t, o)
		require.NoError(t, err)
		require.NoError(t, cfg.Validate())
		ext := cfg.Extensions[component.NewID(duckdbextension.Type)].(*duckdbextension.Config)
		assert.Equal(t, o.SelfTelemetryEndpoint, ext.SelfTelemetryEndpoint)
	})

	t.Run("resolves allowed_hosts onto duckdb extension", func(t *testing.T) {
		o := testOptions()
		o.AllowedHosts = []string{"otel.internal, .ts.net", "192.168.1.50", "[2001:db8::1]"}
		cfg, err := resolveConfig(t, o)
		require.NoError(t, err)
		require.NoError(t, cfg.Validate())
		ext := cfg.Extensions[component.NewID(duckdbextension.Type)].(*duckdbextension.Config)
		assert.Equal(t, o.AllowedHosts, ext.AllowedHosts)
	})
}

// The exporter and service telemetry settings must enable or disable together.
func TestServiceTelemetryValidates(t *testing.T) {
	t.Run("off", func(t *testing.T) {
		require.NoError(t, validateServiceTelemetry(t, testOptions()))
	})

	t.Run("external", func(t *testing.T) {
		o := testOptions()
		o.SelfTelemetryEndpoint = "http://localhost:4327"
		require.NoError(t, validateServiceTelemetry(t, o))
	})
}

// The exporter must enable its own instrumentation as well as the providers.
func TestExternalTelemetrySetsExporterMode(t *testing.T) {
	off := telemetryURIs(testOptions())
	assert.NotContains(t, strings.Join(off, "\n"), "exporters::desktop::telemetry",
		"exporter telemetry should be left at its default when the flag is off")

	o := testOptions()
	o.SelfTelemetryEndpoint = "http://localhost:4327"
	on := strings.Join(telemetryURIs(o), "\n")

	assert.Contains(t, on, "exporters::desktop::telemetry: enabled")
	assert.Contains(t, on, "extensions::duckdb::telemetry: enabled")
}

// Off must keep metrics at level none. Without it the collector's default
// config stands up a Pull (Prometheus) reader, so the default build would open
// a metrics endpoint nobody asked for.
func TestTelemetryOffKeepsMetricsNone(t *testing.T) {
	uris := telemetryURIs(testOptions())
	require.Len(t, uris, 1)
	assert.Equal(t, `yaml:service::telemetry::metrics::level: none`, uris[0])
}

// The batch processor must be present because the sending queue does not batch.
// Redaction happens at the desktop exporter store door rather than in a
// separate pipeline processor.
func TestPipelinesBatch(t *testing.T) {
	joined := strings.Join(URIs(testOptions()), "\n")

	for _, signal := range []string{"traces", "metrics", "logs"} {
		assert.Contains(t, joined,
			"service::pipelines::"+signal+"::processors: [batch]",
			"%s pipeline must use batch processor", signal)
	}
	assert.NotContains(t, joined, "processors::redaction")
	assert.NotContains(t, joined, "redaction:")

	// send_batch_max_size bounds a merged batch, which is what makes the
	// exporter's IngestTimeout a meaningful deadline rather than a guess.
	assert.Contains(t, joined, "processors::batch::send_batch_max_size:")

	cfg, err := resolveConfig(t, testOptions())
	require.NoError(t, err)
	require.NoError(t, cfg.Validate())
}

// The external OTLP target is independent of this viewer's own gRPC receiver.
func TestSelfTelemetryEndpointConfiguresBothSignalsExactly(t *testing.T) {
	o := testOptions()
	o.SelfTelemetryEndpoint = "http://collector.example:4327"
	o.GRPCPort = 15317
	o.Host = "127.0.0.1"

	joined := strings.Join(URIs(o), "\n")
	assert.Contains(t, joined, `receivers::otlp::protocols::grpc::endpoint: "127.0.0.1:15317"`)
	assert.Contains(t, joined, `extensions::duckdb::otlp_grpc_port: 15317`)
	assert.Equal(t, 2, strings.Count(joined, `endpoint: "http://collector.example:4327"`),
		"traces and metrics must use the exact supplied endpoint")
}

func TestSelfTelemetryEndpointFormatsAndTLSConfig(t *testing.T) {
	cases := []struct {
		name         string
		input        string
		wantDisplay  string
		wantExporter string
		wantInsecure bool
	}{
		{
			name:         "bare host:port uses plaintext gRPC",
			input:        "localhost:4327",
			wantDisplay:  "localhost:4327",
			wantExporter: "http://localhost:4327",
			wantInsecure: true,
		},
		{
			name:         "http URL uses plaintext gRPC",
			input:        "http://localhost:4327",
			wantDisplay:  "http://localhost:4327",
			wantExporter: "http://localhost:4327",
			wantInsecure: true,
		},
		{
			name:         "uppercase HTTP URL normalizes scheme and uses plaintext gRPC",
			input:        "HTTP://localhost:4327",
			wantDisplay:  "http://localhost:4327",
			wantExporter: "http://localhost:4327",
			wantInsecure: true,
		},
		{
			name:         "bare bracketed IPv6 uses plaintext gRPC",
			input:        "[::1]:4327",
			wantDisplay:  "[::1]:4327",
			wantExporter: "http://[::1]:4327",
			wantInsecure: true,
		},
		{
			name:         "https URL uses TLS gRPC",
			input:        "https://otel.example.com:4317",
			wantDisplay:  "https://otel.example.com:4317",
			wantExporter: "https://otel.example.com:4317",
			wantInsecure: false,
		},
		{
			name:         "uppercase HTTPS URL with root slash normalizes and uses TLS gRPC",
			input:        "HTTPS://otel.example.com:4317/",
			wantDisplay:  "https://otel.example.com:4317",
			wantExporter: "https://otel.example.com:4317",
			wantInsecure: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := testOptions()
			o.SelfTelemetryEndpoint = tc.input

			cfg, err := resolveConfig(t, o)
			require.NoError(t, err)
			require.NoError(t, cfg.Validate())

			ext := cfg.Extensions[component.NewID(duckdbextension.Type)].(*duckdbextension.Config)
			assert.Equal(t, tc.wantDisplay, ext.SelfTelemetryEndpoint)

			resolver, err := confmap.NewResolver(confmap.ResolverSettings{
				URIs: URIs(o),
				ProviderFactories: []confmap.ProviderFactory{
					envprovider.NewFactory(),
					yamlprovider.NewFactory(),
				},
				DefaultScheme: "env",
			})
			require.NoError(t, err)
			conf, err := resolver.Resolve(context.Background())
			require.NoError(t, err)
			sub, err := conf.Sub("service::telemetry")
			require.NoError(t, err)

			factories, err := Components()
			require.NoError(t, err)
			telCfg := factories.Telemetry.CreateDefaultConfig().(*otelconftelemetry.Config)
			require.NoError(t, sub.Unmarshal(telCfg))
			require.NoError(t, confmap.Validate(telCfg))
			assert.False(t, telCfg.Metrics.MigratedFromV02)
			assert.False(t, telCfg.Traces.MigratedFromV02)

			require.Len(t, telCfg.Metrics.Readers, 1)
			metricOTLP := telCfg.Metrics.Readers[0].Periodic.Exporter.OTLP
			require.NotNil(t, metricOTLP)
			require.NotNil(t, metricOTLP.Endpoint)
			require.NotNil(t, metricOTLP.Insecure)
			assert.Equal(t, tc.wantExporter, *metricOTLP.Endpoint)
			assert.Equal(t, tc.wantInsecure, *metricOTLP.Insecure)

			require.Len(t, telCfg.Traces.Processors, 1)
			traceOTLP := telCfg.Traces.Processors[0].Batch.Exporter.OTLP
			require.NotNil(t, traceOTLP)
			require.NotNil(t, traceOTLP.Endpoint)
			require.NotNil(t, traceOTLP.Insecure)
			assert.Equal(t, tc.wantExporter, *traceOTLP.Endpoint)
			assert.Equal(t, tc.wantInsecure, *traceOTLP.Insecure)

			ctx := context.Background()
			res := pcommon.NewResource()
			mp, err := factories.Telemetry.CreateMeterProvider(ctx, telemetry.MeterSettings{
				Settings: telemetry.Settings{Resource: &res},
				Logger:   zap.NewNop(),
			}, telCfg)
			require.NoError(t, err)

			tp, err := factories.Telemetry.CreateTracerProvider(ctx, telemetry.TracerSettings{
				Settings: telemetry.Settings{Resource: &res},
				Logger:   zap.NewNop(),
			}, telCfg)
			require.NoError(t, err)

			canceledCtx, cancel := context.WithCancel(ctx)
			cancel()
			_ = mp.Shutdown(canceledCtx)
			_ = tp.Shutdown(canceledCtx)
		})
	}
}

// TestComponentModuleVersionsMatchGoMod checks reported component versions
// against the dependency versions the binary uses.
func TestComponentModuleVersionsMatchGoMod(t *testing.T) {
	gomod, err := os.ReadFile("../../go.mod")
	require.NoError(t, err)

	// module path -> version, from the require blocks.
	pinned := map[string]string{}
	for _, line := range strings.Split(string(gomod), "\n") {
		fields := strings.Fields(strings.TrimSuffix(strings.TrimSpace(line), " // indirect"))
		if len(fields) == 2 && strings.HasPrefix(fields[1], "v") {
			pinned[fields[0]] = fields[1]
		}
	}
	require.NotEmpty(t, pinned, "parsed no module versions out of go.mod")

	factories, err := Components()
	require.NoError(t, err)

	// Every collector module the binary advertises must name the pinned version.
	reported := map[component.Type]string{}
	for k, v := range factories.ReceiverModules {
		reported[k] = v
	}
	for k, v := range factories.ProcessorModules {
		reported[k] = v
	}
	for k, v := range factories.ExporterModules {
		reported[k] = v
	}
	for k, v := range factories.ExtensionModules {
		reported[k] = v
	}
	require.NotEmpty(t, reported)

	checked := 0
	for typ, decl := range reported {
		path, version, found := strings.Cut(decl, " ")
		if !found {
			// Our own modules are declared without a version, which is correct:
			// they are this repo, not a dependency.
			continue
		}
		want, ok := pinned[path]
		if !ok {
			continue
		}
		assert.Equalf(t, want, version,
			"component %q reports %s at %s, but go.mod pins %s", typ, path, version, want)
		checked++
	}
	assert.Positive(t, checked, "no versioned collector modules were compared")
}
