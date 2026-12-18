package cli

import (
	"context"
	"net/http"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/mcpserver"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

func newMCPCommand(client *http.Client, version string) *cobra.Command {
	var endpoint string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run the Model Context Protocol server over stdio",
		Long: "Run the OTel Desktop Viewer Model Context Protocol (MCP) server over stdio, " +
			"proxying Arrow and JSON-RPC reads to a running viewer (local or Docker).",
		Example: "  otel-desktop-viewer mcp\n" +
			"  otel-desktop-viewer mcp --endpoint http://localhost:8000",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			target := resolveCommandEndpoint(cmd, endpoint)
			return runMCPStdio(cmd.Context(), client, target, version, &mcp.StdioTransport{})
		},
	}
	cmd.Flags().StringVar(&endpoint, "endpoint", defaultViewerEndpoint, "Viewer HTTP endpoint")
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
	srv := mcpserver.NewServer(ds, mcpserver.WithVersion(version))
	return srv.Run(ctx, transport)
}
