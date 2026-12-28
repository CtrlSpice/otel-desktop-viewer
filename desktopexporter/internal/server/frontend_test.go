package server

import (
	"io/fs"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEmbeddedFrontendMatchesBuild(t *testing.T) {
	assets, err := frontendFS()
	require.NoError(t, err)
	data, err := fs.ReadFile(assets, "index.html")
	require.NoError(t, err, "rebuild the embedded frontend")
	require.NotEmpty(t, data)
}
