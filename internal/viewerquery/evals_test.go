package viewerquery

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEvalHelpers(t *testing.T) {
	names := EvalRunDisplayNames([]map[string]any{
		{"name": "2026-10-01T12:00:00Z", "model": "deepseek"},
		{"name": "2026-10-01T13:00:00Z", "model": "deepseek"},
	})
	assert.Equal(t, []string{"deepseek (2026-10-01T12:00:00Z)", "deepseek (2026-10-01T13:00:00Z)"}, names)

	assert.Equal(t, "src-1", EvalCompareCaseKey(map[string]any{"sourceCaseID": " src-1 ", "id": "uuid-1"}))
	assert.Equal(t, "uuid-1", EvalCompareCaseKey(map[string]any{"id": "uuid-1"}))

	assert.Equal(t, "passed", SummarizeEvalRunCase(nil, []map[string]any{{"status": "passed"}}))
	assert.Equal(t, "2 results (passed,failed)", SummarizeEvalRunCase(nil, []map[string]any{{"status": "passed"}, {"status": "failed"}}))
	assert.Equal(t, "null", CompactEvalTaggedScalar(map[string]any{"kind": "empty"}))
	assert.Equal(t, "ok", CompactEvalTaggedScalar(map[string]any{"kind": "string", "value": "ok"}))

	q, err := ParseEvalQuery("deepseek")
	require.NoError(t, err)
	assert.Equal(t, "text", q.(map[string]any)["type"])

	s, err := ParseEvalSort("passPowK:asc")
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"field": "passPowK", "direction": "asc"}, s)

	cmp := BuildEvalComparison([]map[string]any{
		{
			"run":     map[string]any{"name": "v5"},
			"cases":   []any{map[string]any{"id": "c1", "sourceCaseID": "t1", "name": "Task 1"}},
			"results": []any{map[string]any{"caseID": "c1", "status": "passed"}},
		},
		{
			"run":     map[string]any{"name": "v6"},
			"cases":   []any{map[string]any{"id": "c2", "sourceCaseID": "t1", "name": "Task 1"}},
			"results": []any{map[string]any{"caseID": "c2", "status": "failed"}},
		},
	})
	assert.Equal(t, []string{"caseID", "sourceCaseID", "name", "v5", "v6"}, cmp.Columns)
	require.Len(t, cmp.Rows, 1)
	assert.Equal(t, "passed", cmp.Rows[0][3])
	assert.Equal(t, "failed", cmp.Rows[0][4])
}
