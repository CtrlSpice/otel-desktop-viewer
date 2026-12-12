package apidoc

import (
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/features"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStatsOpenRPCSchemaMatchesBuildFeatures(t *testing.T) {
	t.Parallel()
	doc := OpenRPCDocument()
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	statsSchema := schemas["Stats"].(map[string]any)
	props := statsSchema["properties"].(map[string]any)
	req := statsSchema["required"].([]string)

	if features.EvalsBuilt {
		require.Contains(t, props, "evals")
		assert.Contains(t, req, "evals")
		evalsSchema := props["evals"].(map[string]any)
		evalsProps := evalsSchema["properties"].(map[string]any)
		assert.ElementsMatch(t, []string{"runCount", "caseCount", "resultCount", "errorCount", "lastReceived"}, evalsSchema["required"].([]string))
		assert.Equal(t, map[string]any{"type": "integer"}, evalsProps["runCount"])
		assert.Equal(t, map[string]any{"type": "integer"}, evalsProps["caseCount"])
		assert.Equal(t, map[string]any{"type": "integer"}, evalsProps["resultCount"])
		assert.Equal(t, map[string]any{"type": "integer"}, evalsProps["errorCount"])
		assert.Contains(t, evalsProps["lastReceived"], "anyOf")
	} else {
		assert.NotContains(t, props, "evals")
		assert.NotContains(t, req, "evals")
	}
}
