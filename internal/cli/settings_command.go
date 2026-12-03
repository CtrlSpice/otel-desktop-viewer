package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"
	"github.com/spf13/cobra"
)

type settingsCommandOptions struct {
	endpoint                 string
	jsonOutput               bool
	reset                    bool
	host                     string
	httpPort                 int
	grpcPort                 int
	browserPort              int
	openBrowser              bool
	dbMaxSize                string
	dbMaxMemory              string
	selfTelemetryEndpoint    string
	redactKeyPatterns        []string
	clearRedactKeyPatterns   bool
	redactValuePatterns      []string
	clearRedactValuePatterns bool
}

func newSettingsCommand(client *http.Client) *cobra.Command {
	var opts settingsCommandOptions
	cmd := &cobra.Command{
		Use:   "settings",
		Short: "⚙️ Inspect or update viewer settings",
		Long: "⚙️ Inspect or update startup and redaction settings in a running viewer. " +
			"Without update flags, prints effective values, saved overrides, sources, and whether a viewer restart is pending. " +
			"Custom redaction patterns layer onto built-in secret rules and apply immediately to newly received telemetry without restarting. " +
			"Startup fields save to settings.json and apply on the next viewer launch.",
		Example: "  otel-desktop-viewer settings\n" +
			"  otel-desktop-viewer settings --json\n" +
			"  otel-desktop-viewer settings --redact-key-pattern '(?i)^customer_id$' --redact-value-pattern '/Users/alice'\n" +
			"  otel-desktop-viewer settings --clear-redact-value-patterns\n" +
			"  otel-desktop-viewer settings --reset",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage, cmd.SilenceErrors = true, true
			flags := cmd.Flags()
			if opts.clearRedactKeyPatterns && flags.Changed("redact-key-pattern") {
				return errors.New("cannot combine --redact-key-pattern with --clear-redact-key-patterns")
			}
			if opts.clearRedactValuePatterns && flags.Changed("redact-value-pattern") {
				return errors.New("cannot combine --redact-value-pattern with --clear-redact-value-patterns")
			}

			mutating := opts.reset ||
				flags.Changed("host") ||
				flags.Changed("http") ||
				flags.Changed("grpc") ||
				flags.Changed("browser-port") ||
				flags.Changed("open-browser") ||
				flags.Changed("db-max-size") ||
				flags.Changed("db-max-memory") ||
				flags.Changed("self-telemetry-endpoint") ||
				flags.Changed("redact-key-pattern") ||
				opts.clearRedactKeyPatterns ||
				flags.Changed("redact-value-pattern") ||
				opts.clearRedactValuePatterns

			if opts.reset && (flags.Changed("host") ||
				flags.Changed("http") ||
				flags.Changed("grpc") ||
				flags.Changed("browser-port") ||
				flags.Changed("open-browser") ||
				flags.Changed("db-max-size") ||
				flags.Changed("db-max-memory") ||
				flags.Changed("self-telemetry-endpoint") ||
				flags.Changed("redact-key-pattern") ||
				opts.clearRedactKeyPatterns ||
				flags.Changed("redact-value-pattern") ||
				opts.clearRedactValuePatterns) {
				return errors.New("cannot combine --reset with field update flags")
			}

			resolvedEndpoint := resolveCommandEndpoint(cmd, opts.endpoint)
			ctx := cmd.Context()

			if !mutating {
				snapshot, err := fetchSettingsSnapshot(ctx, client, resolvedEndpoint)
				if err != nil {
					return err
				}
				return writeSettingsSnapshot(cmd.OutOrStdout(), snapshot, opts.jsonOutput)
			}

			var next settings.FileValues
			if !opts.reset {
				current, err := fetchSettingsSnapshot(ctx, client, resolvedEndpoint)
				if err != nil {
					return err
				}
				next = settings.NormalizeFileValues(current.Saved)
				defaults := current.Defaults

				if flags.Changed("host") {
					v := strings.TrimSpace(opts.host)
					if v == defaults.Host {
						next.Host = nil
					} else {
						next.Host = &v
					}
				}
				if flags.Changed("http") {
					v := opts.httpPort
					if v == defaults.HTTPPort {
						next.HTTPPort = nil
					} else {
						next.HTTPPort = &v
					}
				}
				if flags.Changed("grpc") {
					v := opts.grpcPort
					if v == defaults.GRPCPort {
						next.GRPCPort = nil
					} else {
						next.GRPCPort = &v
					}
				}
				if flags.Changed("browser-port") {
					v := opts.browserPort
					if v == defaults.BrowserPort {
						next.BrowserPort = nil
					} else {
						next.BrowserPort = &v
					}
				}
				if flags.Changed("open-browser") {
					v := opts.openBrowser
					if v == defaults.OpenBrowser {
						next.OpenBrowser = nil
					} else {
						next.OpenBrowser = &v
					}
				}
				if flags.Changed("db-max-size") {
					v := strings.TrimSpace(opts.dbMaxSize)
					if v == defaults.DBMaxSize {
						next.DBMaxSize = nil
					} else {
						next.DBMaxSize = &v
					}
				}
				if flags.Changed("db-max-memory") {
					v := strings.TrimSpace(opts.dbMaxMemory)
					if v == defaults.DBMaxMemory {
						next.DBMaxMemory = nil
					} else {
						next.DBMaxMemory = &v
					}
				}
				if flags.Changed("self-telemetry-endpoint") {
					v := settings.NormalizeEndpoint(opts.selfTelemetryEndpoint)
					if v == defaults.SelfTelemetryEndpoint {
						next.SelfTelemetryEndpoint = nil
					} else {
						next.SelfTelemetryEndpoint = &v
					}
				}
				if opts.clearRedactKeyPatterns {
					next.BlockedKeyPatterns = nil
				} else if flags.Changed("redact-key-pattern") {
					v := append([]string(nil), opts.redactKeyPatterns...)
					next.BlockedKeyPatterns = &v
				}
				if opts.clearRedactValuePatterns {
					next.BlockedValues = nil
				} else if flags.Changed("redact-value-pattern") {
					v := append([]string(nil), opts.redactValuePatterns...)
					next.BlockedValues = &v
				}
			}

			updated, err := putSettingsSnapshot(ctx, client, resolvedEndpoint, next)
			if err != nil {
				return err
			}
			return writeSettingsSnapshot(cmd.OutOrStdout(), updated, opts.jsonOutput)
		},
	}

	cmd.Flags().SortFlags = false
	cmd.Flags().StringVar(&opts.endpoint, "endpoint", defaultViewerEndpoint, "Running viewer HTTP endpoint")
	cmd.Flags().BoolVar(&opts.jsonOutput, "json", false, "Emit the settings snapshot as JSON")
	cmd.Flags().StringArrayVar(&opts.redactKeyPatterns, "redact-key-pattern", nil, "Set saved blocked key regexes (repeatable)")
	cmd.Flags().BoolVar(&opts.clearRedactKeyPatterns, "clear-redact-key-patterns", false, "Clear saved blocked key regexes")
	cmd.Flags().StringArrayVar(&opts.redactValuePatterns, "redact-value-pattern", nil, "Set saved blocked value regexes (repeatable)")
	cmd.Flags().BoolVar(&opts.clearRedactValuePatterns, "clear-redact-value-patterns", false, "Clear saved blocked value regexes")
	cmd.Flags().StringVar(&opts.host, "host", "", "Set saved viewer/OTLP bind host")
	cmd.Flags().IntVar(&opts.httpPort, "http", 0, "Set saved OTLP HTTP port")
	cmd.Flags().IntVar(&opts.grpcPort, "grpc", 0, "Set saved OTLP gRPC port")
	cmd.Flags().IntVar(&opts.browserPort, "browser-port", 0, "Set saved viewer HTTP port")
	cmd.Flags().BoolVar(&opts.openBrowser, "open-browser", false, "Set saved open-browser preference")
	cmd.Flags().StringVar(&opts.dbMaxSize, "db-max-size", "", "Set saved maximum telemetry-store size")
	cmd.Flags().StringVar(&opts.dbMaxMemory, "db-max-memory", "", "Set saved memory limit for queries and ingestion (minimum 128MB)")
	cmd.Flags().StringVar(&opts.selfTelemetryEndpoint, "self-telemetry-endpoint", "", "Set saved viewer OTLP/gRPC telemetry endpoint (empty disables)")
	cmd.Flags().BoolVar(&opts.reset, "reset", false, "Reset all saved settings to built-in defaults")
	return cmd
}

func settingsAPIURL(endpoint string) (string, error) {
	base, err := url.Parse(endpoint)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return "", fmt.Errorf("invalid viewer endpoint %q", endpoint)
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/api/settings"
	base.User, base.RawQuery, base.Fragment, base.RawPath = nil, "", "", ""
	return base.String(), nil
}

func fetchSettingsSnapshot(ctx context.Context, client *http.Client, endpoint string) (settings.Snapshot, error) {
	target, err := settingsAPIURL(endpoint)
	if err != nil {
		return settings.Snapshot{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return settings.Snapshot{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return settings.Snapshot{}, fmt.Errorf("contact viewer at %s: %w", target, err)
	}
	defer resp.Body.Close()
	return decodeSettingsResponse(resp)
}

func putSettingsSnapshot(ctx context.Context, client *http.Client, endpoint string, saved settings.FileValues) (settings.Snapshot, error) {
	target, err := settingsAPIURL(endpoint)
	if err != nil {
		return settings.Snapshot{}, err
	}
	body, err := json.Marshal(saved)
	if err != nil {
		return settings.Snapshot{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, bytes.NewReader(body))
	if err != nil {
		return settings.Snapshot{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return settings.Snapshot{}, fmt.Errorf("contact viewer at %s: %w", target, err)
	}
	defer resp.Body.Close()
	return decodeSettingsResponse(resp)
}

func decodeSettingsResponse(resp *http.Response) (settings.Snapshot, error) {
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return settings.Snapshot{}, err
	}
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(raw))
		if msg == "" {
			msg = resp.Status
		}
		return settings.Snapshot{}, errors.New(msg)
	}
	var snap settings.Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return settings.Snapshot{}, fmt.Errorf("decode settings snapshot: %w", err)
	}
	return snap, nil
}

func writeSettingsSnapshot(writer io.Writer, snap settings.Snapshot, jsonOutput bool) error {
	if jsonOutput {
		return json.NewEncoder(writer).Encode(snap)
	}
	formatOptStr := func(p *string) string {
		if p == nil {
			return "(default)"
		}
		if *p == "" {
			return "(off)"
		}
		return *p
	}
	formatOptInt := func(p *int) string {
		if p == nil {
			return "(default)"
		}
		return strconv.Itoa(*p)
	}
	formatOptBool := func(p *bool) string {
		if p == nil {
			return "(default)"
		}
		return strconv.FormatBool(*p)
	}
	formatList := func(v []string) string {
		if len(v) == 0 {
			return "(none)"
		}
		return strings.Join(v, ", ")
	}
	formatOptList := func(p *[]string) string {
		if p == nil {
			return "(default)"
		}
		return formatList(*p)
	}
	effEndpoint := snap.Effective.SelfTelemetryEndpoint
	if effEndpoint == "" {
		effEndpoint = "(off)"
	}
	status := func(field string) string {
		if slices.Contains(snap.RestartRequiredFields, field) {
			return "restart required"
		}
		return "active"
	}

	rows := [][]any{
		{"host", snap.Effective.Host, formatOptStr(snap.Saved.Host), string(snap.Sources.Host), status("host")},
		{"browserPort", snap.Effective.BrowserPort, formatOptInt(snap.Saved.BrowserPort), string(snap.Sources.BrowserPort), status("browserPort")},
		{"httpPort", snap.Effective.HTTPPort, formatOptInt(snap.Saved.HTTPPort), string(snap.Sources.HTTPPort), status("httpPort")},
		{"grpcPort", snap.Effective.GRPCPort, formatOptInt(snap.Saved.GRPCPort), string(snap.Sources.GRPCPort), status("grpcPort")},
		{"openBrowser", snap.Effective.OpenBrowser, formatOptBool(snap.Saved.OpenBrowser), string(snap.Sources.OpenBrowser), status("openBrowser")},
		{"dbMaxSize", snap.Effective.DBMaxSize, formatOptStr(snap.Saved.DBMaxSize), string(snap.Sources.DBMaxSize), status("dbMaxSize")},
		{"dbMaxMemory", snap.Effective.DBMaxMemory, formatOptStr(snap.Saved.DBMaxMemory), string(snap.Sources.DBMaxMemory), status("dbMaxMemory")},
		{"selfTelemetryEndpoint", effEndpoint, formatOptStr(snap.Saved.SelfTelemetryEndpoint), string(snap.Sources.SelfTelemetryEndpoint), status("selfTelemetryEndpoint")},
		{"blockedKeyPatterns", formatList(snap.Effective.BlockedKeyPatterns), formatOptList(snap.Saved.BlockedKeyPatterns), string(snap.Sources.BlockedKeyPatterns), status("blockedKeyPatterns")},
		{"blockedValues", formatList(snap.Effective.BlockedValues), formatOptList(snap.Saved.BlockedValues), string(snap.Sources.BlockedValues), status("blockedValues")},
	}
	_, err := io.WriteString(writer, detailTable([]string{"SETTING", "EFFECTIVE", "SAVED", "SOURCE", "STATUS"}, rows))
	return err
}
