package texttokens

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMatchesWordAndMask(t *testing.T) {
	t.Parallel()
	tokens := ExtractTokens("HTTP/2 200 status=error alpha-beta_v1")
	require.Equal(t, uint64(0b01011), MatchTermsMask(tokens, [][]string{
		{"status"},
		{"alph"},
		{"al"},
		{"beta", "200"},
	}))
}
