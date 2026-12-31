package duckdbextension

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseByteSize(t *testing.T) {
	tests := []struct {
		input   string
		want    int64
		wantErr bool
	}{
		{input: "", want: -1},
		{input: "  ", want: -1},
		{input: "0", want: 0},
		{input: "1024", want: 1024},
		{input: "512MB", want: 512 << 20},
		{input: "2GB", want: 2 << 30},
		{input: "1TB", want: 1 << 40},
		{input: "10kb", want: 10 << 10},
		{input: "1gB", want: 1 << 30},
		{input: "100 KB", want: 100 << 10},
		{input: "7B", want: 7},
		{input: "banana", wantErr: true},
		{input: "12XB", wantErr: true},
		{input: "-5MB", wantErr: true},
		{input: "1.5GB", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			got, err := parseByteSize(tc.input)
			if tc.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestExtensionConfigValidate(t *testing.T) {
	tests := []struct {
		name    string
		cfg     Config
		wantErr string
	}{
		{
			name: "defaults are valid",
			cfg:  Config{Endpoint: "localhost:8000"},
		},
		{
			name: "valid max size",
			cfg:  Config{Endpoint: "localhost:8000", DbMaxSize: "2GB"},
		},
		{
			name: "zero disables retention",
			cfg:  Config{Endpoint: "localhost:8000", DbMaxSize: "0"},
		},
		{
			name: "custom receiver ports",
			cfg:  Config{OTLPHTTPPort: 50576, OTLPGRPCPort: 50575},
		},
		{
			name:    "invalid grpc port",
			cfg:     Config{OTLPGRPCPort: 65536},
			wantErr: "invalid otlp_grpc_port",
		},
		{
			name: "valid max memory",
			cfg:  Config{Endpoint: "localhost:8000", DbMaxMemory: "2GB"},
		},
		{
			name:    "zero max memory rejected",
			cfg:     Config{Endpoint: "localhost:8000", DbMaxMemory: "0"},
			wantErr: "invalid db_max_memory",
		},
		{
			name:    "invalid max memory",
			cfg:     Config{Endpoint: "localhost:8000", DbMaxMemory: "lots"},
			wantErr: "invalid db_max_memory",
		},
		{
			name:    "below minimum max memory",
			cfg:     Config{Endpoint: "localhost:8000", DbMaxMemory: "64MB"},
			wantErr: "invalid db_max_memory",
		},
		{
			name:    "invalid max size",
			cfg:     Config{Endpoint: "localhost:8000", DbMaxSize: "lots"},
			wantErr: "invalid db_max_size",
		},
		{
			name: "telemetry modes accepted",
			cfg:  Config{Endpoint: "localhost:8000", Telemetry: TelemetrySelf},
		},
		{
			name:    "invalid telemetry",
			cfg:     Config{Endpoint: "localhost:8000", Telemetry: "yes please"},
			wantErr: "invalid telemetry",
		},
		{
			name:    "in-memory mode rejected",
			cfg:     Config{Endpoint: "localhost:8000", Db: ":memory:"},
			wantErr: "in-memory mode",
		},
		{
			name:    "in-memory mode rejected case-insensitively",
			cfg:     Config{Endpoint: "localhost:8000", Db: " :MEMORY: "},
			wantErr: "in-memory mode",
		},
		{
			name:    "blank db rejected",
			cfg:     Config{Endpoint: "localhost:8000", Db: "   "},
			wantErr: "cannot be blank",
		},
		{
			name:    "db with query parameter rejected",
			cfg:     Config{Endpoint: "localhost:8000", Db: "/tmp/a.duckdb?access_mode=read_only"},
			wantErr: "query parameters",
		},
		{
			name:    "db with percent rejected",
			cfg:     Config{Endpoint: "localhost:8000", Db: "/tmp/100%.duckdb"},
			wantErr: "percent",
		},
		{
			name:    "managed_dir with query parameter rejected",
			cfg:     Config{Endpoint: "localhost:8000", ManagedDir: "/tmp/sessions?foo=1"},
			wantErr: "query parameters",
		},
		{
			name:    "managed_dir with percent rejected",
			cfg:     Config{Endpoint: "localhost:8000", ManagedDir: "/tmp/sessions%1"},
			wantErr: "percent",
		},
		{
			name:    "blank managed_dir rejected",
			cfg:     Config{Endpoint: "localhost:8000", ManagedDir: "   "},
			wantErr: "cannot be blank",
		},
		{
			name:    "db and managed_dir mutually exclusive",
			cfg:     Config{Endpoint: "localhost:8000", Db: "/tmp/a.duckdb", ManagedDir: "/tmp/sessions"},
			wantErr: "cannot both be configured",
		},
		{
			name:    "blank settings_file rejected",
			cfg:     Config{Endpoint: "localhost:8000", SettingsFile: "   "},
			wantErr: "invalid settings_file",
		},
		{
			name:    "invalid setting_sources rejected",
			cfg:     Config{Endpoint: "localhost:8000", SettingSources: map[string]string{"host": "env"}},
			wantErr: "invalid setting source",
		},
		{
			name: "valid allowed_hosts accepted",
			cfg: Config{
				Endpoint:     "localhost:8000",
				AllowedHosts: []string{"otel.internal, .ts.net", "192.168.1.50", "[2001:db8::1]"},
			},
		},
		{
			name:    "wildcard allowed_hosts rejected",
			cfg:     Config{Endpoint: "localhost:8000", AllowedHosts: []string{"*"}},
			wantErr: "invalid allowed host",
		},
		{
			name:    "scheme in allowed_hosts rejected",
			cfg:     Config{Endpoint: "localhost:8000", AllowedHosts: []string{"https://otel.internal"}},
			wantErr: "invalid allowed host",
		},
		{
			name:    "port in allowed_hosts rejected",
			cfg:     Config{Endpoint: "localhost:8000", AllowedHosts: []string{"otel.internal:8000"}},
			wantErr: "invalid allowed host",
		},
		{
			name:    "unspecified IP in allowed_hosts rejected",
			cfg:     Config{Endpoint: "localhost:8000", AllowedHosts: []string{"0.0.0.0"}},
			wantErr: "invalid allowed host",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if tc.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

// The extension instruments itself in both "enabled" and "self" -- the ingest
// distinction belongs to the exporter, not here.
func TestExtensionSelfTelemetry(t *testing.T) {
	assert.False(t, (&Config{}).SelfTelemetry())
	assert.False(t, (&Config{Telemetry: TelemetryDisabled}).SelfTelemetry())
	assert.True(t, (&Config{Telemetry: TelemetryEnabled}).SelfTelemetry())
	assert.True(t, (&Config{Telemetry: TelemetrySelf}).SelfTelemetry())
}

func TestViewerReadyURL(t *testing.T) {
	tests := []struct {
		name       string
		configured string
		bound      string
		want       string
	}{
		{
			name:       "preserves localhost hostname with bound port",
			configured: "localhost:8000",
			bound:      "127.0.0.1:8000",
			want:       "http://localhost:8000",
		},
		{
			name:       "replaces ipv4 wildcard with ipv4 loopback",
			configured: "0.0.0.0:8000",
			bound:      "0.0.0.0:8000",
			want:       "http://127.0.0.1:8000",
		},
		{
			name:       "replaces ipv6 wildcard with ipv6 loopback",
			configured: "[::]:8000",
			bound:      "[::]:8000",
			want:       "http://[::1]:8000",
		},
		{
			name:       "replaces empty host with bound ipv6 loopback",
			configured: ":8000",
			bound:      "[::]:8000",
			want:       "http://[::1]:8000",
		},
		{
			name:       "returns empty when both configured and bound ports are empty",
			configured: "",
			bound:      "",
			want:       "",
		},
		{
			name:       "brackets ipv6 loopback with ephemeral port",
			configured: "[::1]:0",
			bound:      "[::1]:54321",
			want:       "http://[::1]:54321",
		},
		{
			name:       "keeps ipv4 loopback with ephemeral port",
			configured: "127.0.0.1:0",
			bound:      "127.0.0.1:51234",
			want:       "http://127.0.0.1:51234",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, viewerReadyURL(tc.configured, tc.bound))
		})
	}
}
