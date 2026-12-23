package viewerquery

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseWhereSpecsAndConditions(t *testing.T) {
	specs, err := ParseWhereSpecs(
		[]string{"span.attributes.http.method=GET", "env=prod"},
		"traces",
		[]string{"span", "resource"},
		WhereParseOptions{FlagLabel: "--where", ScopeWord: "attribute scope", ValidLabel: "valid scopes", Example: "--where http.request.method=GET"},
	)
	require.NoError(t, err)
	assert.Equal(t, []WhereSpec{
		{Scope: "span", Key: "http.method", Value: "GET"},
		{Scope: "", Key: "env", Value: "prod"},
	}, specs)

	_, err = ParseWhereSpecs(
		[]string{"log.body=hi"},
		"traces",
		[]string{"span", "resource"},
		WhereParseOptions{FlagLabel: "--where", ScopeWord: "attribute scope", ValidLabel: "valid scopes", Example: "--where http.request.method=GET"},
	)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `invalid --where "log.body=hi": attribute scope "log" is not valid for traces (valid scopes: span, resource)`)

	conds := BuildWhereConditions("mcp", "span", specs)
	require.Len(t, conds, 2)
	assert.Equal(t, "condition", conds[0]["type"])
	assert.Equal(t, "group", conds[1]["type"])

	combined := CombineConditions("mcp-filter-group", BuildServiceCondition("mcp-service", "searchMetricSummaries", "api"), conds[0])
	grp, ok := combined.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "mcp-filter-group", grp["id"])
}
