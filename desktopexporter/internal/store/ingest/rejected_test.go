package ingest_test

import (
	"errors"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewRejected_Empty(t *testing.T) {
	t.Parallel()
	for _, input := range []map[int]error{nil, {}} {
		r := ingest.NewRejected(input)
		assert.Zero(t, r.Count())
		assert.Nil(t, r.Items)
		assert.Nil(t, r.Reason())
		assert.Empty(t, r.Reasons())
	}
}

func TestNewRejected_OrdersByOrdinalAndSummarizesReasons(t *testing.T) {
	t.Parallel()
	errAlready := errors.New("already stored")
	errBad := errors.New("invalid UTF-8 string")
	errOther := errors.New("missing span id")

	r := ingest.NewRejected(map[int]error{
		7: errAlready,
		1: errBad,
		5: errAlready,
		3: errOther,
	})

	assert.Equal(t, 4, r.Count())
	ordinals := make([]int, len(r.Items))
	for i, item := range r.Items {
		ordinals[i] = item.Ordinal
	}
	assert.Equal(t, []int{1, 3, 5, 7}, ordinals)
	require.ErrorIs(t, r.Reason(), errBad)
	assert.ErrorIs(t, r.Items[1].Reason, errOther)
	assert.ErrorIs(t, r.Items[2].Reason, errAlready)
	assert.ErrorIs(t, r.Items[3].Reason, errAlready)
	assert.Equal(t, map[string]int{
		errAlready.Error(): 2,
		errBad.Error():     1,
		errOther.Error():   1,
	}, r.Reasons())
}
