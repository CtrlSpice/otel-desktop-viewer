package duckdbextension

import (
	"fmt"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/hostguard"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"
)

// Config holds settings for the shared DuckDB store and viewer.
type Config struct {
	// Endpoint defines the host and port where we serve our frontend app.
	Endpoint string `mapstructure:"endpoint"`

	// AllowedHosts lists additional hostnames, leading-dot domain suffixes, or
	// IP literals allowed in incoming HTTP Host and Origin headers.
	AllowedHosts []string `mapstructure:"allowed_hosts"`

	// OTLPHTTPPort advertises the co-located receiver to browser file imports.
	// Zero leaves import unavailable when this extension is used without that receiver.
	OTLPHTTPPort int `mapstructure:"otlp_http_port"`

	// OTLPGRPCPort advertises the co-located receiver in the setup guide.
	// Zero means no gRPC receiver port was supplied.
	OTLPGRPCPort int `mapstructure:"otlp_grpc_port"`

	// Db defines the path of an external database file. When empty, the
	// extension uses managed persistent sessions in ManagedDir (or
	// DefaultAppDataDir() when ManagedDir is unset).
	Db string `mapstructure:"db"`

	// ManagedDir overrides the managed session directory (primarily for tests).
	// Mutually exclusive with Db.
	ManagedDir string `mapstructure:"managed_dir"`

	// DbMaxSize caps the size of the telemetry store as a human-readable byte
	// size (e.g. "512MB", "2GB"). "0" disables retention enforcement. An empty
	// string defaults to 2GB.
	DbMaxSize string `mapstructure:"db_max_size"`

	// DbMaxMemory caps DuckDB's working memory as a human-readable byte size
	// (e.g. "512MB", "2GB"). Configured values must be at least 128MB, and an
	// empty string defaults to 25% of host RAM clamped between 1GB and 8GB
	// (2GB fallback if host RAM cannot be queried).
	DbMaxMemory string `mapstructure:"db_max_memory"`

	// Telemetry controls whether the extension instruments its own operation
	// (RPC serving and retention). Any value the desktop exporter accepts is
	// accepted here, so one flag can set both components; the extension only
	// distinguishes "disabled"/"" from the rest -- the ingest-suppressing
	// "self" mode is exporter behavior.
	Telemetry string `mapstructure:"telemetry"`

	// SettingsFile overrides the settings.json file path exposed via /api/settings.
	SettingsFile string `mapstructure:"settings_file"`

	// OpenBrowser records the startup open-browser value resolved by the CLI.
	OpenBrowser *bool `mapstructure:"open_browser"`

	// SelfTelemetryEndpoint records the resolved self-telemetry endpoint for /api/settings.
	SelfTelemetryEndpoint string `mapstructure:"self_telemetry_target"`

	// BlockedKeyPatterns records startup user key redaction regexes.
	BlockedKeyPatterns []string `mapstructure:"blocked_key_patterns"`

	// BlockedValues records startup user value redaction regexes.
	BlockedValues []string `mapstructure:"blocked_values"`

	// FlagBlockedKeyPatterns records CLI --redact-key-pattern rules active for this launch.
	FlagBlockedKeyPatterns []string `mapstructure:"flag_blocked_key_patterns"`

	// FlagBlockedValues records CLI --redact-value-pattern rules active for this launch.
	FlagBlockedValues []string `mapstructure:"flag_blocked_values"`

	// SettingSources records the per-field startup source ("default", "file", or "flag").
	SettingSources map[string]string `mapstructure:"setting_sources"`
}

// Telemetry modes. Shared vocabulary with the desktop exporter's config.
const (
	TelemetryDisabled = "disabled"
	TelemetryEnabled  = "enabled"
	TelemetrySelf     = "self"
)

// SelfTelemetry reports whether the extension should instrument itself.
func (cfg *Config) SelfTelemetry() bool {
	return cfg.Telemetry == TelemetryEnabled || cfg.Telemetry == TelemetrySelf
}

// Validate checks if the extension configuration is valid.
func (cfg *Config) Validate() error {
	if cfg.OTLPHTTPPort < 0 || cfg.OTLPHTTPPort > 65535 {
		return fmt.Errorf("invalid otlp_http_port %d", cfg.OTLPHTTPPort)
	}
	if cfg.OTLPGRPCPort < 0 || cfg.OTLPGRPCPort > 65535 {
		return fmt.Errorf("invalid otlp_grpc_port %d", cfg.OTLPGRPCPort)
	}
	if cfg.Db != "" && cfg.ManagedDir != "" {
		return fmt.Errorf("db and managed session storage cannot both be configured")
	}
	if cfg.Db != "" {
		trimmed := strings.TrimSpace(cfg.Db)
		if trimmed == "" {
			return fmt.Errorf("invalid db path %q: path cannot be blank", cfg.Db)
		}
		if strings.EqualFold(trimmed, ":memory:") {
			return fmt.Errorf("in-memory mode (%q) is not supported; omit db for managed sessions or pass a database file path", cfg.Db)
		}
		if strings.Contains(cfg.Db, "?") {
			return fmt.Errorf("invalid db path %q: query parameters ('?') are not supported", cfg.Db)
		}
		if strings.Contains(cfg.Db, "%") {
			return fmt.Errorf("invalid db path %q: percent ('%%') characters are not supported", cfg.Db)
		}
	}
	if cfg.ManagedDir != "" {
		if strings.TrimSpace(cfg.ManagedDir) == "" {
			return fmt.Errorf("invalid managed_dir %q: path cannot be blank", cfg.ManagedDir)
		}
		if strings.Contains(cfg.ManagedDir, "?") {
			return fmt.Errorf("invalid managed_dir %q: query parameters ('?') are not supported", cfg.ManagedDir)
		}
		if strings.Contains(cfg.ManagedDir, "%") {
			return fmt.Errorf("invalid managed_dir %q: percent ('%%') characters are not supported", cfg.ManagedDir)
		}
	}
	if _, err := parseByteSize(cfg.DbMaxSize); err != nil {
		return fmt.Errorf("invalid db_max_size %q: %w", cfg.DbMaxSize, err)
	}
	if _, err := parseDBMaxMemory(cfg.DbMaxMemory); err != nil {
		return fmt.Errorf("invalid db_max_memory %q: %w", cfg.DbMaxMemory, err)
	}

	switch cfg.Telemetry {
	case "", TelemetryDisabled, TelemetryEnabled, TelemetrySelf:
	default:
		return fmt.Errorf("invalid telemetry %q: expected %q, %q, or %q",
			cfg.Telemetry, TelemetryDisabled, TelemetryEnabled, TelemetrySelf)
	}
	if cfg.SettingsFile != "" && strings.TrimSpace(cfg.SettingsFile) == "" {
		return fmt.Errorf("invalid settings_file %q: path cannot be blank", cfg.SettingsFile)
	}
	for field, source := range cfg.SettingSources {
		if !settings.ValidSource(settings.Source(source)) {
			return fmt.Errorf("invalid setting source %q for %s", source, field)
		}
	}
	if err := redaction.ValidateCustomPatterns("blocked_key_patterns", cfg.BlockedKeyPatterns); err != nil {
		return err
	}
	if err := redaction.ValidateCustomPatterns("blocked_values", cfg.BlockedValues); err != nil {
		return err
	}
	if err := redaction.ValidateCustomPatterns("flag_blocked_key_patterns", cfg.FlagBlockedKeyPatterns); err != nil {
		return err
	}
	if err := redaction.ValidateCustomPatterns("flag_blocked_values", cfg.FlagBlockedValues); err != nil {
		return err
	}
	if _, err := hostguard.ParseAllowedHosts(cfg.AllowedHosts); err != nil {
		return err
	}

	return nil
}

func parseByteSize(s string) (int64, error) {
	return settings.ParseByteSize(s)
}

func parseDBMaxMemory(s string) (int64, error) {
	return settings.ParseDBMaxMemory(s)
}
