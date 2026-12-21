package mcpserver

import (
	_ "embed"

	"github.com/CtrlSpice/otel-desktop-viewer/skills"
)

//go:embed assets/mcp-app.html
var mcpAppHTML string

// AppHTML returns the embedded single-file MCP App HTML bundle.
func AppHTML() string {
	return mcpAppHTML
}

// IRGuide returns the on-demand authoring guide for draw_telemetry.
func IRGuide() string {
	return skills.MCPIRGuide()
}
