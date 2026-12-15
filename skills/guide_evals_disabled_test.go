//go:build !evals

package skills

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGuideExcludesEvalsTablesWhenDisabled(t *testing.T) {
	raw, err := os.ReadFile("otel-desktop-viewer/SKILL.md")
	require.NoError(t, err)

	out := Guide()
	assert.Equal(t, string(raw), out)
	for _, forbidden := range []string{
		"eval_experiments",
		"eval_cases",
		"eval_results",
		"eval_grades",
		"eval_steps",
	} {
		assert.NotContains(t, out, forbidden)
	}
}
