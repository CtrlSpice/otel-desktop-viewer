package mcpserver

import _ "embed"

//go:embed assets/mcp-app.html
var mcpAppHTML string

//go:embed ir_guide.md
var irGuideMarkdown string

// AppHTML returns the embedded single-file MCP App HTML bundle.
func AppHTML() string {
	return mcpAppHTML
}

// IRGuide returns the on-demand authoring guide for illustrate_telemetry.
func IRGuide() string {
	return irGuideMarkdown
}
