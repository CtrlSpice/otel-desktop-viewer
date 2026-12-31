package cli

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/collector"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/hostguard"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"
	"github.com/pkg/browser"
	"github.com/spf13/cobra"
	"go.opentelemetry.io/collector/otelcol"
)

const (
	defaultViewerEndpoint  = "http://localhost:8000"
	settingsPathAnnotation = "otel-desktop-viewer/settings-path"
)

type runCollectorFunc func(context.Context, otelcol.CollectorSettings) error
type openURLFunc func(string) error

func runInteractive(set otelcol.CollectorSettings) error {
	return newCommand(set).Execute()
}

func newCommand(set otelcol.CollectorSettings) *cobra.Command {
	return newRootCommand(set, http.DefaultClient, time.Now, runCollector, browser.OpenURL, "")
}

func runCollector(ctx context.Context, set otelcol.CollectorSettings) error {
	collector, err := otelcol.NewCollector(set)
	if err != nil {
		return fmt.Errorf("create viewer: %w", err)
	}
	if err := collector.Run(ctx); err != nil {
		return fmt.Errorf("run viewer: %w", err)
	}
	return nil
}

func newRootCommand(
	set otelcol.CollectorSettings,
	client *http.Client,
	now func() time.Time,
	runViewer runCollectorFunc,
	openURL openURLFunc,
	settingsPath string,
) *cobra.Command {
	return newRootCommandWithDefaults(set, client, now, runViewer, openURL, settingsPath, settings.Defaults())
}

func newRootCommandWithDefaults(
	set otelcol.CollectorSettings,
	client *http.Client,
	now func() time.Time,
	runViewer runCollectorFunc,
	openURL openURLFunc,
	settingsPath string,
	defaults settings.Values,
) *cobra.Command {
	options := collector.ConfigOptions{
		Host:        defaults.Host,
		HTTPPort:    defaults.HTTPPort,
		GRPCPort:    defaults.GRPCPort,
		BrowserPort: defaults.BrowserPort,
	}
	openBrowser := defaults.OpenBrowser

	root := &cobra.Command{
		Use:           set.BuildInfo.Command,
		Short:         "View OpenTelemetry data locally or inspect a running viewer.",
		Version:       set.BuildInfo.Version,
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			runOptions := options
			if cmd.Flags().Changed("db") {
				trimmed := strings.TrimSpace(runOptions.DB)
				if trimmed == "" {
					return fmt.Errorf("invalid --db value %q: path cannot be empty (omit --db for managed sessions)", runOptions.DB)
				}
				if strings.EqualFold(trimmed, ":memory:") {
					return fmt.Errorf("in-memory mode (--db %s) is not supported; omit --db for managed sessions or pass a database file path", runOptions.DB)
				}
			}

			if cmd.Flags().Changed("allowed-host") {
				if _, err := hostguard.ParseAllowedHosts(runOptions.AllowedHosts); err != nil {
					return fmt.Errorf("--allowed-host: %w", err)
				}
			}

			resolvedPath := settingsPath
			if resolvedPath == "" {
				var err error
				resolvedPath, err = settings.DefaultFilePath()
				if err != nil {
					return err
				}
			}
			saved, err := settings.LoadFile(resolvedPath)
			if err != nil {
				return err
			}
			overrides := flagOverrides(cmd, runOptions, openBrowser)
			resolved, err := settings.Resolve(saved, overrides)
			if err != nil {
				return err
			}

			var flagKeyPatterns, flagValues []string
			if overrides.BlockedKeyPatterns != nil {
				flagKeyPatterns = append([]string(nil), *overrides.BlockedKeyPatterns...)
			}
			if overrides.BlockedValues != nil {
				flagValues = append([]string(nil), *overrides.BlockedValues...)
			}
			effectiveOpenBrowser := resolved.Effective.OpenBrowser
			collectorSettings := collector.PrepareSettings(set, collector.ConfigOptions{
				Host:                   resolved.Effective.Host,
				AllowedHosts:           append([]string(nil), runOptions.AllowedHosts...),
				HTTPPort:               resolved.Effective.HTTPPort,
				GRPCPort:               resolved.Effective.GRPCPort,
				BrowserPort:            resolved.Effective.BrowserPort,
				DB:                     runOptions.DB,
				DBMaxSize:              resolved.Effective.DBMaxSize,
				DBMaxMemory:            resolved.Effective.DBMaxMemory,
				OpenBrowser:            &effectiveOpenBrowser,
				SettingsFile:           resolvedPath,
				SettingSources:         resolved.Sources,
				SelfTelemetryEndpoint:  resolved.Effective.SelfTelemetryEndpoint,
				BlockedKeyPatterns:     resolved.Effective.BlockedKeyPatterns,
				BlockedValues:          resolved.Effective.BlockedValues,
				FlagBlockedKeyPatterns: flagKeyPatterns,
				FlagBlockedValues:      flagValues,
			})
			runCtx := cmd.Context()
			watchStdin := os.Getenv("OTEL_DESKTOP_WATCH_STDIN") == "1"
			if watchStdin {
				var cancel context.CancelFunc
				runCtx, cancel = watchStdinEOF(runCtx, cmd.InOrStdin())
				defer cancel()
			}
			if effectiveOpenBrowser && !watchStdin {
				go openViewerAfterDelay(runCtx, resolved.Effective.Host, resolved.Effective.BrowserPort, openURL)
			}
			return runViewer(runCtx, collectorSettings)
		},
	}
	root.CompletionOptions.DisableDefaultCmd = true
	if settingsPath != "" {
		root.Annotations = map[string]string{settingsPathAnnotation: settingsPath}
	}
	root.SetHelpFunc(writeRootHelp)
	root.SetUsageFunc(func(cmd *cobra.Command) error {
		writeRootHelpTo(cmd, cmd.ErrOrStderr())
		return nil
	})
	root.PersistentFlags().BoolP("help", "h", false, "Help for this command")
	root.Flags().SortFlags = false
	root.Flags().StringVar(&options.Host, "host", options.Host, "Address used by viewer/OTLP receivers")
	root.Flags().StringArrayVar(&options.AllowedHosts, "allowed-host", nil, "Additional hostname, .domain suffix, or IP allowed in Host/Origin headers (repeatable, comma-separated)")
	root.Flags().IntVar(&options.HTTPPort, "http", options.HTTPPort, "OTLP HTTP port")
	root.Flags().IntVar(&options.GRPCPort, "grpc", options.GRPCPort, "OTLP gRPC port")
	root.Flags().IntVar(&options.BrowserPort, "browser-port", options.BrowserPort, "Viewer HTTP port")
	root.Flags().BoolVar(&openBrowser, "open-browser", openBrowser, "Open viewer after startup")
	root.Flags().StringVar(&options.DB, "db", "", "DuckDB file path (omit for managed sessions)")
	root.Flags().StringVar(&options.DBMaxSize, "db-max-size", "", "Maximum telemetry-store size (default 2GB, 0 disables pruning)")
	root.Flags().StringVar(
		&options.DBMaxMemory,
		"db-max-memory",
		"",
		fmt.Sprintf("Maximum memory for queries and ingestion, minimum 128MB (defaults to %s, 25%% of host RAM from 1GB to 8GB)", defaults.DBMaxMemory),
	)
	root.Flags().StringVar(&options.SelfTelemetryEndpoint, "self-telemetry-endpoint", "", "Export the viewer's own traces and metrics to this OTLP/gRPC endpoint")
	root.Flags().StringArrayVar(&options.BlockedKeyPatterns, "redact-key-pattern", nil, "Additional key regex whose value is masked (repeatable)")
	root.Flags().StringArrayVar(&options.BlockedValues, "redact-value-pattern", nil, "Additional value regex masked in text (repeatable)")

	commands := []*cobra.Command{
		newServicesCommand(client, now),
		newAttributesCommand(client, now),
		newExportCommand(client),
		newImportCommand(client),
		newQueryCommand(client),
		newTracesCommand(client, now),
		newTraceCommand(client),
		newSpanCommand(client),
		newLogsCommand(client, now),
		newLogCommand(client),
		newMetricsCommand(client, now),
		newMetricCommand(client, now),
		newSettingsCommand(client),
		newSkillsCommand(),
		newStatsCommand(client),
		newMCPCommand(client, set.BuildInfo.Version),
	}
	commands = append(commands, evalsCommands(client, now)...)
	for _, command := range commands {
		command.SetHelpFunc(writeCommandHelp)
		command.SetUsageFunc(func(cmd *cobra.Command) error {
			writeCommandHelpTo(cmd, cmd.ErrOrStderr())
			return nil
		})
		root.AddCommand(command)
	}
	root.InitDefaultHelpCmd()
	for _, command := range root.Commands() {
		if command.Name() == "help" {
			command.Hidden = true
		}
	}
	configureCommandErrors(root)
	return root
}

func configureCommandErrors(cmd *cobra.Command) {
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	cmd.SetFlagErrorFunc(func(target *cobra.Command, err error) error {
		if err == nil {
			return nil
		}
		if hint := unknownFlagHint(target.Name(), err.Error()); hint != "" {
			return fmt.Errorf("%w\n%s", err, hint)
		}
		return fmt.Errorf("%w\nRun '%s --help' for flags.", err, target.CommandPath())
	})
	if origArgs := cmd.Args; origArgs != nil {
		cmd.Args = func(target *cobra.Command, args []string) error {
			err := origArgs(target, args)
			if err == nil {
				return nil
			}
			if strings.Contains(err.Error(), "--help") {
				return err
			}
			return fmt.Errorf("%w\nRun '%s --help' for usage.", err, target.CommandPath())
		}
	}
	for _, child := range cmd.Commands() {
		configureCommandErrors(child)
	}
}

func parseUnknownFlagName(errMsg string) string {
	const prefix = "unknown flag: --"
	_, rest, ok := strings.Cut(errMsg, prefix)
	if !ok {
		return ""
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func unknownFlagHint(cmdName, errMsg string) string {
	flag := parseUnknownFlagName(errMsg)
	if flag == "" {
		return ""
	}
	switch cmdName {
	case "logs":
		switch flag {
		case "trace":
			return "Hint: use --trace-id <traceId> on 'otel-desktop-viewer logs', or 'otel-desktop-viewer trace <traceId>' for the full trace."
		case "span":
			return "Hint: use --span-id <spanId> on 'otel-desktop-viewer logs', or 'otel-desktop-viewer span <spanId>' for the full span."
		case "search":
			return "Hint: use --body <text> to filter log bodies."
		case "app", "application", "service-name":
			return "Hint: use --service <name> to filter by service.name, or --where <key>=<value> to filter attributes."
		case "label", "tag", "attr", "attribute", "attributes", "filter":
			return "Hint: use --where <key>=<value> to filter attributes, or discover keys with 'otel-desktop-viewer attributes keys --all-time'."
		}
	case "span":
		switch flag {
		case "trace", "trace-id":
			return "Hint: pass the trace ID first as 'otel-desktop-viewer span <traceId> <spanId>' or inspect the whole trace with 'otel-desktop-viewer trace <traceId>'."
		}
	case "traces":
		switch flag {
		case "trace", "trace-id":
			return "Hint: use 'otel-desktop-viewer trace <traceId>' to inspect one trace."
		case "app", "application", "service-name":
			return "Hint: use --service <name> to filter by service.name, or --where <key>=<value> to filter attributes."
		case "label", "tag", "attr", "attribute", "attributes", "filter":
			return "Hint: use --where <key>=<value> to filter attributes, or discover keys with 'otel-desktop-viewer attributes keys --all-time'."
		}
	case "metrics":
		switch flag {
		case "label", "tag", "attr", "attribute", "filter", "app":
			return "Hint: use --service <name> or --where <key>=<value> on 'otel-desktop-viewer metrics', or 'otel-desktop-viewer metric <name> --view' for series rates and quantiles."
		}
	case "metric":
		switch flag {
		case "service-name", "app":
			return "Hint: use --service <name> or --where service.name=<name> on 'otel-desktop-viewer metric <name>' to filter by service."
		}
	case "services":
		switch flag {
		case "where", "filter", "app":
			return "Hint: 'otel-desktop-viewer services' lists services in the time window. Use --service <name> to check one service."
		}
	case "evals":
		switch flag {
		case "where", "filter", "model":
			return "Hint: use --dataset <name> or --query <text> to filter evaluation runs."
		}
	case "trace":
		switch flag {
		case "anchor", "all-time", "since", "start", "end":
			return "Hint: 'otel-desktop-viewer trace <traceId>' inspects the entire trace without time flags."
		}
	case "query":
		switch flag {
		case "anchor", "all-time", "since", "start", "end":
			return "Hint: 'otel-desktop-viewer query' does not accept time flags. Apply timestamp bounds in SQL using epoch_ns(timestamptz '...')::ubigint."
		}
	}
	return ""
}

func flagOverrides(cmd *cobra.Command, options collector.ConfigOptions, openBrowser bool) settings.Overrides {
	flags := cmd.Flags()
	var overrides settings.Overrides
	if flags.Changed("host") {
		v := options.Host
		overrides.Host = &v
	}
	if flags.Changed("http") {
		v := options.HTTPPort
		overrides.HTTPPort = &v
	}
	if flags.Changed("grpc") {
		v := options.GRPCPort
		overrides.GRPCPort = &v
	}
	if flags.Changed("browser-port") {
		v := options.BrowserPort
		overrides.BrowserPort = &v
	}
	if flags.Changed("open-browser") {
		v := openBrowser
		overrides.OpenBrowser = &v
	}
	if flags.Changed("db-max-size") {
		v := options.DBMaxSize
		overrides.DBMaxSize = &v
	}
	if flags.Changed("db-max-memory") {
		v := options.DBMaxMemory
		overrides.DBMaxMemory = &v
	}
	if flags.Changed("self-telemetry-endpoint") {
		v := options.SelfTelemetryEndpoint
		overrides.SelfTelemetryEndpoint = &v
	}
	if flags.Changed("redact-key-pattern") {
		v := append([]string(nil), options.BlockedKeyPatterns...)
		overrides.BlockedKeyPatterns = &v
	}
	if flags.Changed("redact-value-pattern") {
		v := append([]string(nil), options.BlockedValues...)
		overrides.BlockedValues = &v
	}
	return overrides
}

func openViewerAfterDelay(ctx context.Context, host string, port int, openURL openURLFunc) {
	timer := time.NewTimer(300 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
		_ = openURL(viewerEndpointURL(host, port) + "/")
	}
}

// watchStdinEOF cancels the returned context when r hits EOF so desktop shells
// on Windows can request graceful collector shutdown by closing stdin.
func watchStdinEOF(parent context.Context, r io.Reader) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	if r == nil {
		return ctx, cancel
	}
	go func() {
		_, _ = io.Copy(io.Discard, r)
		cancel()
	}()
	return ctx, cancel
}

func viewerEndpointURL(host string, port int) string {
	return "http://" + net.JoinHostPort(browserHostFor(strings.TrimSpace(host)), strconv.Itoa(port))
}

// resolveCommandEndpoint returns the explicit --endpoint flag value when set,
// otherwise derives the viewer URL from settings.json and falls back to
// http://localhost:8000 when settings.json is absent or unreadable.
func resolveCommandEndpoint(cmd *cobra.Command, endpoint string) string {
	if cmd != nil && cmd.Flags().Changed("endpoint") {
		if value, err := cmd.Flags().GetString("endpoint"); err == nil {
			return value
		}
		return endpoint
	}
	var path string
	if cmd != nil {
		if root := cmd.Root(); root != nil && root.Annotations != nil {
			path = root.Annotations[settingsPathAnnotation]
		}
	}
	if path == "" {
		var err error
		path, err = settings.DefaultFilePath()
		if err != nil {
			return defaultViewerEndpoint
		}
	}
	saved, err := settings.LoadFile(path)
	if err != nil {
		return defaultViewerEndpoint
	}
	resolved, err := settings.Resolve(saved, settings.Overrides{})
	if err != nil {
		return defaultViewerEndpoint
	}
	return viewerEndpointURL(resolved.Effective.Host, resolved.Effective.BrowserPort)
}

// browserHostFor replaces wildcard listener addresses with a connectable host.
func browserHostFor(host string) string {
	if addr, err := netip.ParseAddr(host); err == nil && addr.IsUnspecified() {
		return "localhost"
	}
	return host
}

func writeRootHelp(cmd *cobra.Command, _ []string) {
	writeRootHelpTo(cmd, cmd.OutOrStdout())
}

func writeRootHelpTo(cmd *cobra.Command, writer io.Writer) {
	dbMaxMemoryHelp := "Maximum memory for queries and ingestion, minimum 128MB (defaults to 25% of host RAM from 1GB to 8GB)"
	if f := cmd.Flags().Lookup("db-max-memory"); f != nil && f.Usage != "" {
		dbMaxMemoryHelp = f.Usage
	}
	_, _ = fmt.Fprintf(writer, `%s

USAGE
  %s [flags]
  %s <command> [flags]

COMMANDS
`, cmd.CommandPath(), cmd.CommandPath(), cmd.CommandPath())
	writeRootCommandsHelpTo(cmd, writer)
	_, _ = fmt.Fprintf(writer, `
AGENT GUIDE
  Run 'otel-desktop-viewer skills' for the CLI agent guide, or 'otel-desktop-viewer mcp' to start the MCP server.

VIEWER FLAGS
      --host string                         Address used by viewer/OTLP receivers (default "localhost")
      --allowed-host stringArray            Additional hostname, .domain suffix, or IP allowed in Host/Origin headers (repeatable, comma-separated)
      --http int                            OTLP HTTP port (default 4318)
      --grpc int                            OTLP gRPC port (default 4317)
      --browser-port int                    Viewer HTTP port (default 8000)
      --open-browser                        Open viewer after startup (default true)
      --db string                           DuckDB file path (omit for managed sessions)
      --db-max-size string                  Maximum telemetry-store size (default 2GB, 0 disables pruning)
      --db-max-memory string                %s
      --self-telemetry-endpoint string      Export the viewer's own traces and metrics to this OTLP/gRPC endpoint
      --redact-key-pattern stringArray      Additional key regex whose value is masked (repeatable)
      --redact-value-pattern stringArray    Additional value regex masked in text (repeatable)

GLOBAL FLAGS
  -h, --help      Help for this command
  -v, --version   Version for %s
`, dbMaxMemoryHelp, cmd.CommandPath())
}

func writeRootCommandsHelpTo(cmd *cobra.Command, writer io.Writer) {
	byName := make(map[string]*cobra.Command)
	for _, child := range cmd.Commands() {
		if !child.Hidden {
			byName[child.Name()] = child
		}
	}
	order := []string{
		"skills", "stats",
		"logs", "log",
		"metrics", "metric",
		"evals", "eval",
		"traces", "trace", "span",
		"attributes", "services", "query", "export", "import", "settings", "mcp",
	}
	seen := make(map[string]bool, len(order))
	for _, name := range order {
		if child, ok := byName[name]; ok {
			_, _ = fmt.Fprintf(writer, "  %-11s %s\n", child.Name(), child.Short)
			seen[name] = true
		}
	}
	for _, child := range cmd.Commands() {
		if !child.Hidden && !seen[child.Name()] {
			_, _ = fmt.Fprintf(writer, "  %-11s %s\n", child.Name(), child.Short)
		}
	}
}

func writeCommandHelp(cmd *cobra.Command, _ []string) {
	writeCommandHelpTo(cmd, cmd.OutOrStdout())
}

func writeCommandHelpTo(cmd *cobra.Command, writer io.Writer) {
	_, _ = fmt.Fprintln(writer, cmd.Long)
	_, _ = fmt.Fprintf(writer, "\nUSAGE\n  %s\n", cmd.UseLine())
	if cmd.HasAvailableSubCommands() {
		_, _ = fmt.Fprintln(writer, "\nCOMMANDS")
		for _, child := range cmd.Commands() {
			if !child.Hidden {
				_, _ = fmt.Fprintf(writer, "  %-12s %s\n", child.Name(), child.Short)
			}
		}
	}
	if cmd.Example != "" {
		_, _ = fmt.Fprintf(writer, "\nEXAMPLES\n%s\n", cmd.Example)
	}
	if cmd.HasAvailableLocalFlags() {
		localFlags := cmd.LocalNonPersistentFlags()
		if cmd.HasAvailablePersistentFlags() {
			localFlags = cmd.LocalFlags()
		}
		_, _ = fmt.Fprintf(writer, "\nFLAGS\n%s", localFlags.FlagUsages())
	}
	if cmd.HasAvailableInheritedFlags() {
		_, _ = fmt.Fprintf(writer, "\nGLOBAL FLAGS\n%s", cmd.InheritedFlags().FlagUsages())
	}
}
