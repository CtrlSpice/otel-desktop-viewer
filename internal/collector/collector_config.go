package collector

import (
	"net"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"
	"go.opentelemetry.io/collector/otelcol"
)

// ConfigOptions contains the viewer and receiver settings parsed by the CLI.
type ConfigOptions struct {
	Host           string
	AllowedHosts   []string
	HTTPPort       int
	GRPCPort       int
	BrowserPort    int
	DB             string
	ManagedDir     string
	DBMaxSize      string
	DBMaxMemory    string
	OpenBrowser    *bool
	SettingsFile   string
	SettingSources settings.Sources

	// SelfTelemetryEndpoint turns on the viewer's own instrumentation and sends
	// its traces and metrics to an external OTLP gRPC endpoint. An empty value
	// keeps viewer telemetry off.
	SelfTelemetryEndpoint string

	// BlockedKeyPatterns and BlockedValues layer user redaction rules onto the
	// built-in secret policy.
	BlockedKeyPatterns     []string
	BlockedValues          []string
	FlagBlockedKeyPatterns []string
	FlagBlockedValues      []string
}

// quoteConfmapYAMLString escapes '$' as '$$' before quoting so confmap's
// DefaultScheme="env" resolver never expands ${...} or collapses literal '$$'.
func quoteConfmapYAMLString(s string) string {
	return strconv.Quote(strings.ReplaceAll(s, "$", "$$"))
}

func quoteConfmapYAMLList(items []string) string {
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = quoteConfmapYAMLString(item)
	}
	return "[" + strings.Join(quoted, ",") + "]"
}

// URIs builds the yaml config fragments that stand in for a config
// file. Keys use confmap's "::" delimiter for flat values; the telemetry block
// is a nested document because the declarative-config reader and processor
// schemas are lists of maps.
func URIs(o ConfigOptions) []string {
	endpoint := formatEndpoint(o.Host)
	URIs := []string{
		`yaml:receivers::otlp::protocols::http::cors::allowed_origins: [https://*,http://*]`,
		`yaml:receivers::otlp::protocols::http::endpoint: ` + quoteConfmapYAMLString(endpoint(o.HTTPPort)),
		`yaml:receivers::otlp::protocols::grpc::endpoint: ` + quoteConfmapYAMLString(endpoint(o.GRPCPort)),
		// The duckdb extension owns the store, the viewer server, and
		// retention; the desktop exporter only writes and finds the store
		// through the extension at startup.
		`yaml:extensions::duckdb::endpoint: ` + quoteConfmapYAMLString(endpoint(o.BrowserPort)),
		`yaml:extensions::duckdb::otlp_http_port: ` + strconv.Itoa(o.HTTPPort),
		`yaml:extensions::duckdb::otlp_grpc_port: ` + strconv.Itoa(o.GRPCPort),
		`yaml:extensions::duckdb::db: ` + quoteConfmapYAMLString(o.DB),
		`yaml:extensions::duckdb::managed_dir: ` + quoteConfmapYAMLString(o.ManagedDir),
		`yaml:extensions::duckdb::db_max_size: ` + quoteConfmapYAMLString(o.DBMaxSize),
		`yaml:extensions::duckdb::db_max_memory: ` + quoteConfmapYAMLString(o.DBMaxMemory),
		`yaml:service::extensions: [duckdb]`,
		// Batching happens here rather than in the exporter's sending queue.
		// send_batch_max_size bounds each write; timeout limits display latency
		// when traffic is too light to fill a batch.
		`yaml:processors::batch::send_batch_size: 8192`,
		`yaml:processors::batch::send_batch_max_size: 20000`,
		`yaml:processors::batch::timeout: 1s`,
		// Pipelines require the desktop exporter declaration. An empty map uses
		// its defaults.
		`yaml:exporters::desktop: {}`,
		`yaml:service::pipelines::traces::receivers: [otlp]`,
		`yaml:service::pipelines::traces::processors: [batch]`,
		`yaml:service::pipelines::traces::exporters: [desktop]`,
		`yaml:service::pipelines::metrics::receivers: [otlp]`,
		`yaml:service::pipelines::metrics::processors: [batch]`,
		`yaml:service::pipelines::metrics::exporters: [desktop]`,
		`yaml:service::pipelines::logs::receivers: [otlp]`,
		`yaml:service::pipelines::logs::processors: [batch]`,
		`yaml:service::pipelines::logs::exporters: [desktop]`,
	}
	if len(o.AllowedHosts) > 0 {
		URIs = append(URIs, `yaml:extensions::duckdb::allowed_hosts: `+quoteConfmapYAMLList(o.AllowedHosts))
	}
	if o.SettingsFile != "" {
		URIs = append(URIs, `yaml:extensions::duckdb::settings_file: `+quoteConfmapYAMLString(o.SettingsFile))
	}
	if o.OpenBrowser != nil {
		URIs = append(URIs, `yaml:extensions::duckdb::open_browser: `+strconv.FormatBool(*o.OpenBrowser))
	}
	if len(o.BlockedKeyPatterns) > 0 {
		URIs = append(URIs, `yaml:extensions::duckdb::blocked_key_patterns: `+quoteConfmapYAMLList(o.BlockedKeyPatterns))
	}
	if len(o.BlockedValues) > 0 {
		URIs = append(URIs, `yaml:extensions::duckdb::blocked_values: `+quoteConfmapYAMLList(o.BlockedValues))
	}
	if len(o.FlagBlockedKeyPatterns) > 0 {
		URIs = append(URIs, `yaml:extensions::duckdb::flag_blocked_key_patterns: `+quoteConfmapYAMLList(o.FlagBlockedKeyPatterns))
	}
	if len(o.FlagBlockedValues) > 0 {
		URIs = append(URIs, `yaml:extensions::duckdb::flag_blocked_values: `+quoteConfmapYAMLList(o.FlagBlockedValues))
	}
	for _, entry := range []struct {
		key   string
		value settings.Source
	}{
		{"host", o.SettingSources.Host},
		{"httpPort", o.SettingSources.HTTPPort},
		{"grpcPort", o.SettingSources.GRPCPort},
		{"browserPort", o.SettingSources.BrowserPort},
		{"openBrowser", o.SettingSources.OpenBrowser},
		{"dbMaxSize", o.SettingSources.DBMaxSize},
		{"dbMaxMemory", o.SettingSources.DBMaxMemory},
		{"selfTelemetryEndpoint", o.SettingSources.SelfTelemetryEndpoint},
		{"blockedKeyPatterns", o.SettingSources.BlockedKeyPatterns},
		{"blockedValues", o.SettingSources.BlockedValues},
	} {
		if entry.value != "" {
			URIs = append(URIs, `yaml:extensions::duckdb::setting_sources::`+entry.key+`: `+quoteConfmapYAMLString(string(entry.value)))
		}
	}
	return append(URIs, telemetryURIs(o)...)
}

// telemetryURIs composes the service::telemetry block and enables the viewer's
// own instrumentation when an external endpoint is configured.
//
// Off is the default and keeps metrics at level "none", which is what stops the
// collector standing up a metrics pipeline for a tool nobody asked to observe.
//
// An endpoint points both the metric readers and the span processors at the
// same external OTLP gRPC receiver.
// The explicit readers list replaces the default Prometheus reader so metrics
// are sent to the configured OTLP endpoint.
func telemetryURIs(o ConfigOptions) []string {
	displayTarget, exporterEndpoint, insecure := resolveOTLPGRPCTarget(o.SelfTelemetryEndpoint)
	if displayTarget == "" {
		return []string{`yaml:service::telemetry::metrics::level: none`}
	}
	quotedDisplay := quoteConfmapYAMLString(displayTarget)
	quotedEndpoint := quoteConfmapYAMLString(exporterEndpoint)
	insecureStr := strconv.FormatBool(insecure)
	return []string{
		`yaml:exporters::desktop::telemetry: enabled`,
		`yaml:extensions::duckdb::telemetry: enabled`,
		`yaml:extensions::duckdb::self_telemetry_target: ` + quotedDisplay,
		"yaml:" + `
service:
  telemetry:
    metrics:
      level: detailed
      readers:
        - periodic:
            exporter:
              otlp:
                protocol: grpc
                endpoint: ` + quotedEndpoint + `
                insecure: ` + insecureStr + `
    traces:
      processors:
        - batch:
            exporter:
              otlp:
                protocol: grpc
                endpoint: ` + quotedEndpoint + `
                insecure: ` + insecureStr + `
`,
	}
}

// resolveOTLPGRPCTarget normalizes a self-telemetry endpoint for both settings
// reporting and otelconftelemetry's OTLP gRPC exporter schema. Bare host:port
// and http:// targets export plaintext gRPC with insecure=true, while https://
// targets export TLS gRPC with insecure=false.
func resolveOTLPGRPCTarget(raw string) (displayTarget string, exporterEndpoint string, insecure bool) {
	normalized := settings.NormalizeEndpoint(raw)
	if normalized == "" {
		return "", "", false
	}
	if scheme, rest, ok := strings.Cut(normalized, "://"); ok {
		if strings.EqualFold(scheme, "https") {
			return "https://" + rest, "https://" + rest, false
		}
		if strings.EqualFold(scheme, "http") {
			return "http://" + rest, "http://" + rest, true
		}
	}
	return normalized, "http://" + normalized, true
}

// PrepareSettings installs the composed configuration in the supplied settings.
func PrepareSettings(set otelcol.CollectorSettings, options ConfigOptions) otelcol.CollectorSettings {
	set.ConfigProviderSettings.ResolverSettings.URIs = URIs(options)
	set.ConfigProviderSettings.ResolverSettings.DefaultScheme = "env"
	return set
}

// formatEndpoint returns a function that produces a properly formatted
// host:port string for the given host. IPv6 addresses are wrapped in
// brackets so that net.Dial / net.Listen can parse them correctly.
func formatEndpoint(host string) func(port int) string {
	return func(port int) string {
		return net.JoinHostPort(host, strconv.Itoa(port))
	}
}
