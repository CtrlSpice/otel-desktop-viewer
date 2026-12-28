package viewerquery

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWindowPrimitives(t *testing.T) {
	assert.Equal(t, uint64(0), SaturatingSubUint64(5, 10))
	assert.Equal(t, uint64(5), SaturatingSubUint64(15, 10))

	ts := time.Date(2026, 10, 2, 8, 0, 0, 123, time.UTC)
	ns, err := ExactUnixNano(ts)
	require.NoError(t, err)
	assert.Equal(t, uint64(ts.Unix())*1e9+123, ns)

	_, err = ExactUnixNano(time.Date(1969, 1, 1, 0, 0, 0, 0, time.UTC))
	assert.Error(t, err)

	a, err := ParseAnchor(" latest-1h ", time.ParseDuration, true)
	require.NoError(t, err)
	assert.Equal(t, AnchorSpec{Base: "latest", Offset: time.Hour}, a)

	_, err = ParseAnchor(" latest-1h ", time.ParseDuration, false)
	assert.Error(t, err)

	_, err = ParseAnchor("latest--1h", time.ParseDuration, true)
	assert.Error(t, err)
}
