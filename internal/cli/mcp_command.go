package cli

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/hostguard"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/mcpserver"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

func newMCPCommand(client *http.Client, version string) *cobra.Command {
	var (
		endpoint     string
		dbPath       string
		host         string
		allowedHosts []string
		browserPort  int
		httpPort     int
		grpcPort     int
	)
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "🔌 Run the Model Context Protocol server over stdio",
		Long: "🔌 Run the OTel Desktop Viewer Model Context Protocol (MCP) server over stdio. " +
			"Without --endpoint, attaches to a matching local viewer or starts one automatically in the background.",
		Example: "  otel-desktop-viewer mcp\n" +
			"  otel-desktop-viewer mcp --db ./capture.duckdb\n" +
			"  otel-desktop-viewer mcp --endpoint http://localhost:8000",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			if cmd.Flags().Changed("allowed-host") {
				if _, err := hostguard.ParseAllowedHosts(allowedHosts); err != nil {
					return fmt.Errorf("--allowed-host: %w", err)
				}
			}
			target := endpoint
			if cmd.Flags().Changed("endpoint") {
				if strings.TrimSpace(endpoint) == "" {
					return fmt.Errorf("invalid --endpoint value %q: URL cannot be empty (omit --endpoint for autostart)", endpoint)
				}
			} else {
				var err error
				target, err = ensureMCPViewer(
					cmd.Context(),
					mcpAutostartOptionsFromCommand(cmd, dbPath, host, allowedHosts, browserPort, httpPort, grpcPort),
				)
				if err != nil {
					return err
				}
			}
			return runMCPStdio(cmd.Context(), client, target, version, &mcp.StdioTransport{})
		},
	}
	cmd.Flags().StringVar(&endpoint, "endpoint", "", "Viewer HTTP endpoint (disables autostart when set)")
	cmd.Flags().StringVar(&dbPath, "db", "", "DuckDB file path for autostarted or matched viewer (omit for managed sessions)")
	cmd.Flags().StringVar(&host, "host", "", "Address used when autostarting a local viewer")
	cmd.Flags().StringArrayVar(&allowedHosts, "allowed-host", nil, "Additional hostname, .domain suffix, or IP allowed when autostarting a local viewer (repeatable, comma-separated)")
	cmd.Flags().IntVar(&browserPort, "browser-port", 0, "Viewer HTTP port when autostarting a local viewer")
	cmd.Flags().IntVar(&httpPort, "http", 0, "OTLP HTTP port when autostarting a local viewer")
	cmd.Flags().IntVar(&grpcPort, "grpc", 0, "OTLP gRPC port when autostarting a local viewer")
	return cmd
}

func runMCPStdio(
	ctx context.Context,
	client *http.Client,
	endpoint string,
	version string,
	transport mcp.Transport,
) error {
	ds := mcpserver.NewHTTPDataSource(endpoint, client)
	srv := mcpserver.NewServer(ds, mcpserver.WithVersion(version), mcpserver.WithLocalTimezone())
	return srv.Run(ctx, transport)
}
