//go:build evals

package skills

import (
	"testing"

	"github.com/stretchr/testify/assert"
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
