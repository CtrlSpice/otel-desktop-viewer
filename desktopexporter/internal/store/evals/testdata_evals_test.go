package evals_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestCheckoutTriageTestdataImport(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "..", "testdata", "evals", "checkout-triage")
	manifestBytes, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	require.NoError(t, err)

	var manifest struct {
		Files        []string `json:"files"`
		StoredCounts struct {
			Experiments int `json:"experiments"`
			Results     int `json:"results"`
		} `json:"storedCounts"`
	}
	require.NoError(t, json.Unmarshal(manifestBytes, &manifest))

	st, err := store.NewStore(context.Background(), "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	totalExperiments := 0
	totalResults := 0
	for _, name := range manifest.Files {
		summary, err := evals.ImportPath(context.Background(), st, filepath.Join(dir, name), nil, evals.ImportOptions{})
		require.NoError(t, err, name)
		assert.Equal(t, 0, summary.RejectedResults, name)
		totalExperiments += summary.Experiments
		totalResults += summary.WrittenResults
	}
	assert.Equal(t, manifest.StoredCounts.Experiments, totalExperiments)
	assert.Equal(t, manifest.StoredCounts.Results, totalResults)
}
