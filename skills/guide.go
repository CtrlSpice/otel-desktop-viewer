package skills

import _ "embed"

//go:embed otel-desktop-viewer/SKILL.md
var guide string

//go:embed ir_guide.md
var irGuide string

func Guide() string {
	return guide
}

func MCPIRGuide() string {
	return irGuide
}
