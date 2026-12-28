package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGuideIncludesEvalsGuidanceAndViews(t *testing.T) {
	out := Guide()
	for _, want := range []string{
		"not in-flight",
		"evals overview",
		"`--query` narrows runs only",
		"--min-runs",
		"eval <run-id> --json",
		"eval_experiments",
		"eval_cases",
		"eval_results",
		"eval_grades",
		"eval_steps",
		"query 'describe <table>'",
	} {
		assert.Contains(t, out, want)
	}
}

func TestGeneratedSkillsStayInSync(t *testing.T) {
	repoRoot := filepath.Clean("..")
	for _, expected := range RenderSkills() {
		fullPath := filepath.Join(repoRoot, expected.Path)
		diskBytes, err := os.ReadFile(fullPath)
		require.NoError(t, err, "missing %s, run 'make generate-skills'", expected.Path)
		diskContent := strings.ReplaceAll(string(diskBytes), "\r\n", "\n")
		assert.Equal(t, expected.Content, diskContent, "%s is out of date, run 'make generate-skills'", expected.Path)
		assert.NotContains(t, expected.Content, "\u2014", "%s must not contain em dashes", expected.Path)
		if strings.HasPrefix(expected.Path, "plugins/otel-desktop-viewer/") {
			assert.NotContains(t, expected.Content, "otel-desktop-viewer ", "%s must not contain CLI invocations", expected.Path)
		}
	}
}

func TestMCPInstructionsAndGuideStayLeanAndClean(t *testing.T) {
	instructions := MCPInstructions()
	assert.NotEmpty(t, instructions)
	assert.Less(t, len(instructions), 900, "MCP initialize instructions must stay compact")
	for _, want := range []string{"discover_telemetry", "search_traces", "get_trace", "search_logs", "get_log", "search_metrics", "get_metric", "search_evals", "get_eval", "query_telemetry", "lag()", "epoch_ns", "otel_value_text", "trace_id_wire"} {
		assert.Contains(t, instructions, want)
	}
	assert.NotContains(t, instructions, "otel-desktop-viewer ")
	assert.NotContains(t, instructions, "\u2014")
	assert.NotContains(t, instructions, ";")

	guide := MCPGuide()
	for _, want := range []string{"metric_datapoints", "lag()", "histogram_quantile", "eval_experiments"} {
		assert.Contains(t, guide, want)
	}
	assert.NotContains(t, guide, "otel-desktop-viewer ")
	assert.NotContains(t, guide, "\u2014")
	assert.NotContains(t, guide, ";")

	noUI := MCPInstructionsNoUI()
	assert.NotEmpty(t, noUI)
	assert.Less(t, len(noUI), 900, "MCP headless initialize instructions must stay compact")
	for _, want := range []string{"discover_telemetry", "search_traces", "get_trace", "search_logs", "get_log", "search_metrics", "get_metric", "search_evals", "get_eval", "query_telemetry", "otel://guide"} {
		assert.Contains(t, noUI, want)
	}
	assert.NotContains(t, noUI, "draw_telemetry")
	assert.NotContains(t, noUI, "otel://ir-guide")
	assert.NotContains(t, noUI, "\u2014")
	assert.NotContains(t, noUI, ";")

	irGuide := MCPIRGuide()
	assert.NotEmpty(t, irGuide)
	assert.NotContains(t, irGuide, "otel-desktop-viewer ")
	assert.NotContains(t, irGuide, "\u2014")
	assert.NotContains(t, irGuide, ";")
}
