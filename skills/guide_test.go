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
	}
}
